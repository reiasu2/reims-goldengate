package reimsenv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type ImportRequest struct {
	Name, TargetDir, DiskPath, OpenCorePath, EFIDir, OVMFDir, IPSWPath string
	Memory, Resolution, GPU, DonorName, DiskController                 string
	CPUs                                                               int
	InjectReimsGPU, Start                                              bool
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
		sourceIPSW = filepath.Base(info.Path)
	}
	target := req.TargetDir
	if target == "" {
		parent := filepath.Join(r.DataDir, "vms")
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return result, err
		}
		target = filepath.Join(parent, req.Name)
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return result, err
	}
	target = filepath.Join(parent, filepath.Base(target))
	original, err := emptyTarget(target)
	if err != nil {
		return result, err
	}
	for _, input := range []string{req.DiskPath, req.OpenCorePath, req.EFIDir, req.OVMFDir, req.IPSWPath} {
		if input == "" {
			continue
		}
		path, err := filepath.EvalSymlinks(input)
		if err != nil {
			return result, err
		}
		if pathInside(target, path) || pathInside(path, target) {
			return result, errors.New("the VM target overlaps an import input")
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
	disk := req.DiskPath
	if req.DonorName == "" {
		subdir := filepath.Join(stage, "source")
		if err := os.Mkdir(subdir, 0o700); err != nil {
			return result, err
		}
		disk = filepath.Join(subdir, filepath.Base(req.DiskPath))
		if err := copyFile(ctx, req.DiskPath, disk); err != nil {
			return result, err
		}
	}
	format, err := inspectDisk(ctx, r, disk, false)
	if err != nil {
		return result, err
	}
	if format != "qcow2" {
		converted := filepath.Join(stage, "system.qcow2")
		if _, err := r.Tool(ctx, stage, r.QemuImg, "convert", "-f", format, "-O", "qcow2", disk, converted); err != nil {
			return result, err
		}
		disk = converted
	}
	boot, efi, err := r.prepareOpenCore(ctx, req, stage, goldengate.ValidateEFITree)
	if err != nil {
		return result, err
	}
	vmDir := filepath.Join(stage, "vm")
	isolated := r
	isolated.RegistryDir = filepath.Join(stage, "registry")
	isolated.Env = ApplyEnvChanges(r.Env, map[string]string{"REIMS_CTL_CONFIG_DIR": isolated.RegistryDir}, nil)
	args := []string{"create", req.Name, "--dir", vmDir, "--disk", disk, "--disk-mode", "copy", "--opencore", boot}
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
	if _, err := isolated.Control(ctx, args...); err != nil {
		return result, err
	}
	controller := req.DiskController
	if controller == "" {
		controller = "nvme"
	}
	var unsupportedController bool
	if err := isolated.setDiskController(ctx, req.Name, controller); err != nil {
		if ctx.Err() != nil || !unknownDiskControllerFlag.MatchString(err.Error()) {
			return result, err
		}
		unsupportedController = true
	}
	detail, err := isolated.findVM(ctx, req.Name)
	if err != nil {
		return result, err
	}
	if !sameFilePath(detail.Dir, vmDir) || detail.Disk == "" || detail.OpenCore == "" {
		return result, errors.New("runtime did not register the staged VM")
	}
	diskName, diskErr := filepath.Rel(vmDir, detail.Disk)
	bootName, bootErr := filepath.Rel(vmDir, detail.OpenCore)
	if diskErr != nil || bootErr != nil || !filepath.IsLocal(diskName) || !filepath.IsLocal(bootName) {
		return result, errors.New("the staged VM must own its disk and OpenCore image")
	}
	if err := os.Rename(boot, detail.OpenCore); err != nil {
		return result, err
	}
	meta := CustomOpenCoreMeta{
		Schema: 1, Locked: true, Kind: "goldengate-" + goldengate.DefaultBuild, Build: goldengate.DefaultBuild,
		CreatedAt: time.Now().UTC().Format(time.RFC3339), Injected: req.InjectReimsGPU, IPSW: sourceIPSW,
	}
	if req.InjectReimsGPU {
		meta.RuntimeCommit = r.Commit
	}
	if req.DonorName != "" {
		meta.Donor = macOSDriver + ":" + req.DonorName
	}
	if err := meta.stageOpenCoreBackup(ctx, detail.OpenCore, vmDir); err != nil {
		return result, err
	}
	for name, body := range map[string][]byte{
		".reims-go-macos":  []byte(goldengate.DefaultMacOSVersion + "\n"),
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
		savedEFI = filepath.Join(target, openCoreEFI)
	}
	if err := r.commitImport(ctx, req, target, stage, vmDir, original); err != nil {
		return result, err
	}
	var fallback string
	if unsupportedController {
		if detail.DiskController != "" && detail.DiskController != controller {
			fallback = fmt.Sprintf("This reims-ctl does not support --disk-controller; requested %s, using %s.", controller, detail.DiskController)
		}
	} else if detail.DiskController == "" {
		detail.DiskController = controller
	}
	detail.Graphics = graphics
	result = goldengate.BuildResult{
		VMHardware: detail.VMHardware, DiskControllerFallback: fallback, ReimsGPUInjected: req.InjectReimsGPU,
		Name: req.Name, Dir: target, DiskPath: filepath.Join(target, diskName),
		OpenCorePath: filepath.Join(target, bootName), EFIPath: savedEFI,
	}
	if req.Start {
		unlock, err := lockVMOperation(result.Dir)
		if err != nil {
			result.StartError = err.Error()
			return result, nil
		}
		defer unlock()
		detail.Dir, detail.Disk, detail.OpenCore = result.Dir, result.DiskPath, result.OpenCorePath
		if err := r.startLockedOpenCore(ctx, detail, meta, new(bool), new(bool)); err != nil {
			result.StartError = err.Error()
		}
	}
	return result, nil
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
