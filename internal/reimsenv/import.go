package reimsenv

import (
	"bytes"
	"cmp"
	"context"
	"debug/macho"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

// ImportFiles contains suggestions from the selected disk's directory. Import
// still validates the staged disk and boot files before registering a VM.
type ImportFiles struct {
	Build        string `json:"build,omitempty"`
	OpenCorePath string `json:"openCorePath,omitempty"`
	EFIDir       string `json:"efiDir,omitempty"`
	OVMFDir      string `json:"ovmfDir,omitempty"`
}

func DetectImportFiles(disk string) (*ImportFiles, error) {
	if _, err := diskFormat(disk, false); err != nil {
		return nil, err
	}
	dir := filepath.Dir(disk)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Only probe fixed sibling paths. Never follow file paths from VM metadata.
	present := func(name string) bool {
		f, err := openRuntimeRelativeFile(root, name)
		if err != nil {
			return false
		}
		defer f.Close()
		info, err := f.Stat()
		return err == nil && info.Size() > 0
	}
	var files ImportFiles
	if present(firmwareFiles[0]) && present(firmwareFiles[1]) {
		files.OVMFDir = dir
	}
	bootNames := []string{openCoreImage, "opencore.img", "opencore.raw"}
	basename := strings.ToLower(filepath.Base(disk))
	if slices.Contains(bootNames, basename) || basename == openCoreBackup {
		return nil, errors.New("select the macOS system disk instead of the OpenCore boot image")
	}
	for _, name := range bootNames {
		if present(name) {
			files.OpenCorePath = filepath.Join(dir, name)
			break
		}
	}
	if files.OpenCorePath == "" || files.OVMFDir == "" {
		for _, parent := range []string{openCoreEFI, "."} {
			if present(filepath.Join(parent, "EFI", "OC", "config.plist")) {
				files.EFIDir = filepath.Join(dir, parent)
				files.OpenCorePath = ""
				break
			}
		}
	}
	readMarker := func(name string) []byte {
		f, err := openRuntimeRelativeFile(root, name)
		if err != nil {
			return nil
		}
		defer f.Close()
		const limit = 16 << 10
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil || len(data) > limit {
			return nil
		}
		return data
	}
	version := strings.TrimSpace(string(readMarker(".reims-go-macos")))
	if data := readMarker(customOpenCoreFile); len(data) != 0 {
		var meta CustomOpenCoreMeta
		if json.Unmarshal(data, &meta) != nil || !meta.IsGoldenGate() || meta.Kind != "goldengate-"+meta.Build {
			return &files, nil
		}
		if v, ok := goldengate.VersionForBuild(meta.Build); ok && (version == "" || version == v) {
			files.Build = meta.Build
		}
		return &files, nil
	}
	for _, build := range []string{goldengate.Build273, goldengate.DefaultBuild} {
		if v, _ := goldengate.VersionForBuild(build); v == version {
			files.Build = build
			break
		}
	}
	return &files, nil
}

type ImportRequest struct {
	Name, TargetDir, DiskPath, OpenCorePath, EFIDir, OVMFDir, IPSWPath string
	TargetBuild                                                        string
	Memory, Resolution, GPU, DonorName, DiskController                 string
	CPUs                                                               int
	InjectReimsGPU, Start                                              bool
	FixedDisplayMode, LogsEnabled                                      bool
	ShowBootMenu                                                       *bool
	OwnedBuiltDisk                                                     bool        `json:"-"`
	BuiltDiskSizeGiB                                                   int64       `json:"-"`
	RuntimeKexts                                                       *KextSource `json:"-"`
}

func (r Runtime) Import(ctx context.Context, req ImportRequest) (result goldengate.BuildResult, err error) {
	var sourceIPSW string
	if req.IPSWPath != "" {
		info, err := goldengate.InspectIPSW(req.IPSWPath)
		if err != nil {
			return result, err
		}
		if !info.Supported {
			return result, errors.New(info.Reason)
		}
		if req.TargetBuild != "" && req.TargetBuild != info.ProductBuild {
			return result, fmt.Errorf("targetBuild %q does not match IPSW build %q", req.TargetBuild, info.ProductBuild)
		}
		req.TargetBuild = info.ProductBuild
		sourceIPSW = filepath.Base(info.Path)
	}
	build := cmp.Or(req.TargetBuild, goldengate.DefaultBuild)
	version, ok := goldengate.VersionForBuild(build)
	if !ok {
		return result, fmt.Errorf("unsupported targetBuild %q", build)
	}
	target := req.TargetDir
	if target == "" {
		parent := filepath.Join(r.DataDir, "vms")
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return result, err
		}
		target = filepath.Join(parent, req.Name)
	}
	parent, err := resolvedImportPath(filepath.Dir(target))
	if err != nil {
		return result, err
	}
	target = filepath.Join(parent, filepath.Base(target))
	original, err := emptyTarget(target)
	if err != nil {
		return result, err
	}
	disk := req.DiskPath
	for _, input := range []string{req.DiskPath, req.OpenCorePath, req.EFIDir, req.OVMFDir, req.IPSWPath} {
		if input == "" {
			continue
		}
		path, err := resolvedImportPath(input)
		if err != nil {
			return result, err
		}
		if pathInside(target, path) || pathInside(path, target) {
			return result, errors.New("the VM target overlaps an import input")
		}
		if req.OwnedBuiltDisk && input == req.DiskPath {
			disk = path
		}
	}
	unlock, err := r.lockRegistration(req.Name)
	if err != nil {
		return result, err
	}
	defer unlock()
	if err := r.checkImportTarget(ctx, req, target); err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(parent, ".goldengate-import-")
	if err != nil {
		return result, err
	}
	defer func() {
		if result.Name == "" && exists(filepath.Join(stage, "previous")) {
			return
		}
		if cleanup := os.RemoveAll(stage); cleanup != nil {
			if result.Name != "" {
				log.Printf("clean up Golden Gate import workspace: %v", cleanup)
			} else {
				err = errors.Join(err, cleanup)
			}
		}
	}()
	var source *KextSource
	if req.InjectReimsGPU {
		source = req.RuntimeKexts
		if source == nil {
			kexts, err := r.PrepareKexts(ctx)
			if err != nil {
				return result, err
			}
			source = &kexts
		}
	}
	boot, efi, err := r.prepareOpenCore(ctx, req, stage, source, req.validateEFI)
	if err != nil {
		return result, err
	}
	stagedCopy := !req.OwnedBuiltDisk && req.DonorName == ""
	if stagedCopy {
		subdir := filepath.Join(stage, "source")
		if err := os.Mkdir(subdir, 0o700); err != nil {
			return result, err
		}
		disk = filepath.Join(subdir, filepath.Base(req.DiskPath))
		if err := copyFile(ctx, req.DiskPath, disk); err != nil {
			return result, err
		}
	}
	image, err := inspectDiskMetadata(ctx, r, disk, false)
	if err != nil {
		return result, err
	}
	if image.Format != "qcow2" {
		converted := filepath.Join(stage, "system.qcow2")
		if _, err := r.Tool(ctx, "", r.QemuImg, "convert", "-f", image.Format, "-O", "qcow2", disk, converted); err != nil {
			return result, err
		}
		disk = converted
	}
	if err := r.prepareImportFirmware(ctx, req, stage); err != nil {
		return result, err
	}
	vmDir := filepath.Join(stage, "vm")
	isolated := r
	isolated.RegistryDir = filepath.Join(stage, "registry")
	isolated.Env = ApplyEnvChanges(r.Env, map[string]string{"REIMS_CTL_CONFIG_DIR": isolated.RegistryDir}, nil)
	args := []string{"create", req.Name, "--dir", vmDir, "--opencore", boot}
	graphics := "vmware-svga"
	if req.InjectReimsGPU {
		graphics = "reims-vgpu"
	}
	args = append(args, "--graphics", graphics)
	if req.CPUs > 0 {
		args = append(args, "--cpus", strconv.Itoa(req.CPUs))
	}
	for _, opt := range [][2]string{{"--memory", req.Memory}, {"--resolution", req.Resolution}, {"--gpu", req.GPU}} {
		if opt[1] != "" {
			args = append(args, opt[0], opt[1])
		}
	}
	controller := req.DiskController
	if controller == "" {
		controller = "nvme"
	}
	var staged stagedVM
	var takeoverErr error
	// A regular import already copied the user's disk into this staging directory.
	// Only that copy or a disk built by this operation may replace the placeholder.
	takenOver := false
	sizeGiB := image.Size >> 30
	ownedBuild := req.OwnedBuiltDisk && req.BuiltDiskSizeGiB > 0 && sizeGiB == uint64(req.BuiltDiskSizeGiB)
	if (stagedCopy || ownedBuild) && image.Format == "qcow2" && sizeGiB > 0 &&
		image.Size%(1<<30) == 0 && goldengate.SameVolume(disk, stage) {
		placeholder := filepath.Join(stage, "placeholder.qcow2")
		_, takeoverErr = r.Tool(ctx, "", r.QemuImg, "create", "-f", "qcow2", placeholder, fmt.Sprintf("%dG", sizeGiB))
		if takeoverErr == nil {
			staged, takeoverErr = isolated.stageImportVM(ctx, req, vmDir, controller,
				append(args, "--disk", placeholder, "--disk-mode", "copy"))
		}
		if takeoverErr == nil {
			takeoverErr = staged.checkPlaceholder(vmDir)
		}
		if takeoverErr == nil {
			takeoverErr = os.Remove(placeholder)
		}
		if takeoverErr == nil {
			takeoverErr = os.Rename(disk, staged.detail.Disk)
			if takeoverErr != nil {
				source, err := os.Open(disk)
				if err != nil {
					return result, errors.Join(takeoverErr, err)
				}
				_ = source.Close()
			}
		}
		takenOver = takeoverErr == nil
		if !takenOver {
			if ctx.Err() != nil {
				return result, errors.Join(ctx.Err(), takeoverErr)
			}
			if cleanup := errors.Join(os.RemoveAll(vmDir), os.RemoveAll(isolated.RegistryDir)); cleanup != nil {
				return result, errors.Join(takeoverErr, cleanup)
			}
		}
	}
	if !takenOver {
		if req.OwnedBuiltDisk {
			if err := goldengate.CheckDonorCopySpace(parent, disk); err != nil {
				return result, errors.Join(takeoverErr, err)
			}
		}
		staged, err = isolated.stageImportVM(ctx, req, vmDir, controller, append(args, "--disk", disk, "--disk-mode", "copy"))
		if err != nil {
			return result, errors.Join(takeoverErr, err)
		}
	}
	detail := staged.detail
	if err := os.Rename(boot, detail.OpenCore); err != nil {
		return result, err
	}
	meta := CustomOpenCoreMeta{
		Schema: 1, Locked: true, Kind: "goldengate-" + build, Build: build,
		CreatedAt: time.Now().UTC().Format(time.RFC3339), Injected: req.InjectReimsGPU, IPSW: sourceIPSW,
		FixedDisplayMode: req.FixedDisplayMode,
	}
	if req.ShowBootMenu != nil {
		meta.ShowBootMenu = req.ShowBootMenu
	} else if efi != "" {
		if show, err := readOpenCoreBootMenu(efi); err == nil {
			meta.ShowBootMenu = &show
		}
	}
	if req.InjectReimsGPU {
		meta.RuntimeCommit = r.Commit
	}
	if req.DonorName != "" {
		meta.Donor = macOSDriver + ":" + req.DonorName
	}
	if err := meta.stageOpenCoreBackup(ctx, detail.OpenCore, vmDir, efi); err != nil {
		return result, err
	}
	for name, body := range map[string][]byte{
		".reims-go-macos":  []byte(version + "\n"),
		".reims-go-driver": []byte(macOSDriver + "\n"),
	} {
		if err := os.WriteFile(filepath.Join(vmDir, name), body, 0o600); err != nil {
			return result, err
		}
	}
	var savedEFI string
	if efi != "" {
		if err := os.Rename(efi, filepath.Join(vmDir, openCoreEFI)); err != nil {
			return result, err
		}
		savedEFI = comparablePath(filepath.Join(target, openCoreEFI))
	}
	if err := r.commitImport(ctx, req, target, stage, vmDir, original); err != nil {
		return result, err
	}
	var fallback string
	if staged.unsupportedController {
		if detail.DiskController != "" && detail.DiskController != controller {
			fallback = fmt.Sprintf("This reims-ctl does not support --disk-controller; requested %s, using %s.", controller, detail.DiskController)
		}
	} else if detail.DiskController == "" {
		detail.DiskController = controller
	}
	detail.Graphics = graphics
	result = goldengate.BuildResult{
		VMHardware: detail.VMHardware, DiskControllerFallback: fallback, ReimsGPUInjected: req.InjectReimsGPU,
		FixedDisplayMode: meta.FixedDisplayMode, LogsEnabled: detail.LogsEnabled, ZeroCopyTakeover: takenOver && ownedBuild,
		ShowBootMenu: meta.ShowBootMenu, Build: build,
		Name: req.Name, Dir: comparablePath(target), DiskPath: comparablePath(filepath.Join(target, staged.diskName)),
		OpenCorePath: comparablePath(filepath.Join(target, staged.bootName)), EFIPath: savedEFI,
	}
	if req.Start {
		unlock, err := lockVMOperation(target)
		if err != nil {
			result.StartError = err.Error()
			return result, nil
		}
		defer unlock()
		detail.Dir, detail.Disk, detail.OpenCore = target, filepath.Join(target, staged.diskName), filepath.Join(target, staged.bootName)
		if err := r.startLockedOpenCore(ctx, detail, meta, new(bool), new(bool), new(bool)); err != nil {
			result.StartError = err.Error()
		}
	}
	return result, nil
}

func (req ImportRequest) validateEFI(efi string) error {
	if err := goldengate.ValidateEFITree(efi); err != nil {
		return err
	}
	if req.TargetBuild != goldengate.Build273 {
		return nil
	}
	kext, err := macho.Open(filepath.Join(efi, "EFI", "OC", "Kexts", "HaoExec.kext", "Contents", "MacOS", "HaoExec"))
	if err != nil {
		return fmt.Errorf("26C62 requires a kernel-bound HaoExec.kext: %w", err)
	}
	defer kext.Close()
	const mhKextBundle = 0xb
	if kext.Magic != macho.Magic64 || kext.Cpu != macho.CpuAmd64 || kext.Type != mhKextBundle {
		return errors.New("26C62 requires an x86_64 HaoExec kernel extension")
	}
	section := kext.Section("__hao_identity")
	if section == nil || section.Seg != "__DATA" {
		return errors.New("26C62 HaoExec is missing __DATA,__hao_identity")
	}
	var header struct {
		Magic   [4]byte
		Version uint32
		UUID    [16]byte
	}
	reader := section.Open()
	if err := binary.Read(reader, binary.LittleEndian, &header); err != nil {
		return fmt.Errorf("read 26C62 HaoExec identity: %w", err)
	}
	if string(header.Magic[:]) != "HAOI" || header.Version != 3 {
		return errors.New("26C62 requires a HaoExec HAOI v3 identity")
	}
	if header.UUID == [16]byte{} {
		return errors.New("HaoExec is not bound to a kernel, expected 26C62")
	}
	const kernelUUID = goldengate.KernelUUID273
	if hex.EncodeToString(header.UUID[:]) != kernelUUID {
		return fmt.Errorf("HaoExec kernel UUID %x does not match 26C62 (%s)", header.UUID, kernelUUID)
	}
	// HAOI v3 requires the kernel header, printf, activation table, three activators
	// and three slide checks. The exec-fd extension can be zero.
	var binding struct {
		Addresses [9]uint64
		_         [80]byte
	}
	if err := binary.Read(reader, binary.LittleEndian, &binding); err != nil {
		return fmt.Errorf("read 26C62 HaoExec kernel binding: %w", err)
	}
	if slices.Contains(binding.Addresses[:], 0) {
		return errors.New("HaoExec has an incomplete 26C62 kernel binding")
	}
	return nil
}

type stagedVM struct {
	detail                VMDetail
	diskName, bootName    string
	unsupportedController bool
}

func (r Runtime) stageImportVM(ctx context.Context, req ImportRequest, vmDir, controller string, args []string) (stagedVM, error) {
	if _, err := r.Control(ctx, args...); err != nil {
		return stagedVM{}, err
	}
	unsupportedController := false
	if err := r.setDiskController(ctx, req.Name, controller); err != nil {
		if ctx.Err() != nil || !unknownDiskControllerFlag.MatchString(err.Error()) {
			return stagedVM{}, err
		}
		unsupportedController = true
	}
	if err := r.setLogging(ctx, req.Name, req.LogsEnabled); err != nil {
		if ctx.Err() != nil || !unknownLogsFlag.MatchString(err.Error()) {
			return stagedVM{}, err
		}
	}
	detail, err := r.findVM(ctx, req.Name)
	if err != nil {
		return stagedVM{}, err
	}
	if !sameFilePath(detail.Dir, vmDir) || detail.Disk == "" || detail.OpenCore == "" {
		return stagedVM{}, errors.New("runtime did not register the staged VM")
	}
	diskName, diskErr := filepath.Rel(comparablePath(vmDir), comparablePath(detail.Disk))
	bootName, bootErr := filepath.Rel(comparablePath(vmDir), comparablePath(detail.OpenCore))
	if diskErr != nil || bootErr != nil || !filepath.IsLocal(diskName) || !filepath.IsLocal(bootName) {
		return stagedVM{}, errors.New("the staged VM must own its disk and OpenCore image")
	}
	detail.Dir, detail.Disk, detail.OpenCore = vmDir, filepath.Join(vmDir, diskName), filepath.Join(vmDir, bootName)
	return stagedVM{detail, diskName, bootName, unsupportedController}, nil
}

var stagedFile = regexp.MustCompile(`^["']([^"'/\\:<>|?*\x00-\x1f]+)["']$`)

func (vm stagedVM) checkPlaceholder(dir string) error {
	// reims-ctl writes the disk fields as root scalars before arrays and tables.
	// Anything outside that layout goes through the regular copy import.
	raw, err := readVMMetadata(filepath.Join(dir, "vm.toml"))
	if err != nil {
		return err
	}
	var disk, format string
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		field := vmConfigScalar.FindStringSubmatch(line)
		if field == nil {
			break
		}
		switch field[1] {
		case "disk":
			if disk != "" {
				return errors.New("the staged VM has duplicate disk settings")
			}
			disk = field[2]
		case "disk_format":
			if format != "" {
				return errors.New("the staged VM has duplicate disk format settings")
			}
			format = field[2]
		}
	}
	name := stagedFile.FindStringSubmatch(disk)
	if name == nil || !filepath.IsLocal(name[1]) || strings.TrimRight(name[1], " .") != name[1] ||
		!sameDonorPath(filepath.Join(dir, name[1]), vm.detail.Disk) ||
		(format != `"qcow2"` && format != "'qcow2'") || sameFilePath(vm.detail.OpenCore, vm.detail.Disk) {
		return errors.New("the staged VM does not have a relative QCOW2 placeholder")
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	info, err := os.Lstat(vm.detail.Disk)
	if err != nil {
		return err
	}
	if !dirInfo.IsDir() || !info.Mode().IsRegular() {
		return errors.New("the staged QCOW2 placeholder is not a regular VM file")
	}
	return nil
}

func emptyTarget(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("the VM target is not a directory: %s", path)
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if _, err := dir.Readdirnames(1); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("the VM target directory is not empty: %s", path)
		}
		return nil, err
	}
	return info, nil
}

func (r Runtime) checkImportTarget(ctx context.Context, req ImportRequest, target string) error {
	list, err := r.List(ctx)
	if err != nil {
		return err
	}
	for _, vm := range list {
		if strings.EqualFold(vm.Name, req.Name) || sameFilePath(vm.Dir, target) {
			return fmt.Errorf("a VM is already registered at %s or with the name %s", target, req.Name)
		}
		if vm.PID == nil && vm.State != "running" {
			continue
		}
		detail, err := r.Show(ctx, vm)
		if err != nil {
			return err
		}
		if sameFilePath(detail.Disk, req.DiskPath) || req.OpenCorePath != "" && sameFilePath(detail.OpenCore, req.OpenCorePath) {
			return fmt.Errorf("stop %s before importing a disk it is using", vm.Name)
		}
	}
	return nil
}

func (r Runtime) commitImport(ctx context.Context, req ImportRequest, target, stage, vmDir string, original os.FileInfo) (err error) {
	release, err := r.lockRegistration(":registry-write")
	if err != nil {
		return err
	}
	defer release()
	registry := filepath.Join(r.RegistryDir, "vms.toml")
	snapshot, err := registryBytes(registry)
	if err != nil {
		return err
	}
	if err := r.checkImportTarget(ctx, req, target); err != nil {
		return err
	}
	current, err := emptyTarget(target)
	if err != nil {
		return err
	}
	if (original == nil) != (current == nil) || original != nil && !os.SameFile(original, current) {
		return errors.New("the import target changed during staging")
	}

	// reims-ctl writes an array of [[vm]] entries, or vm = [] for an empty registry.
	raw := snapshot
	if bytes.Equal(bytes.TrimSpace(raw), []byte("vm = []")) {
		raw = nil
	}
	entry := fmt.Sprintf("\n[[vm]]\nname = %s\ndir = %s\n", tomlString(req.Name), tomlString(target))
	temp, err := os.CreateTemp(r.RegistryDir, "goldengate-vms-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(append(bytes.Clone(raw), entry...))
	if err == nil {
		err = temp.Sync()
	}
	if err := errors.Join(err, temp.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if current != nil {
		backup := filepath.Join(stage, "previous")
		if err := os.Rename(target, backup); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				err = errors.Join(err, os.Rename(backup, target))
			}
		}()
	}
	if err := os.Rename(vmDir, target); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Rename(target, filepath.Join(stage, "rollback")))
		}
	}()
	latest, err := registryBytes(registry)
	if err != nil {
		return err
	}
	if !bytes.Equal(snapshot, latest) {
		return errors.New("the VM registry changed during import")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// The VM already has its lock marker when the live registry first sees it.
	return os.Rename(temp.Name(), registry)
}

func registryBytes(path string) ([]byte, error) {
	raw, err := readVMMetadata(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func tomlString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
