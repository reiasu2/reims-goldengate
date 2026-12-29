package workflow

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

type hardwareArgs struct {
	DiskController   string     `json:"diskController"`
	Name             string     `json:"name"`
	OperationID      string     `json:"operationId"`
	DataRoot         string     `json:"dataRoot"`
	TargetDir        string     `json:"targetDir"`
	TargetBuild      string     `json:"targetBuild"`
	IPSWPath         string     `json:"ipswPath"`
	CPUs             integerArg `json:"cpus"`
	Memory           string     `json:"memory"`
	Resolution       string     `json:"resolution"`
	GPU              string     `json:"gpu"`
	InjectReimsGPU   boolArg    `json:"injectReimsGPU"`
	FixedDisplayMode boolArg    `json:"fixedDisplayMode"`
	LogsEnabled      boolArg    `json:"logsEnabled"`
	ShowBootMenu     *boolArg   `json:"showBootMenu"`
	Start            boolArg    `json:"start"`
	Wait             boolArg    `json:"wait"`
}

func (args hardwareArgs) importRequest() reimsenv.ImportRequest {
	return reimsenv.ImportRequest{
		Name: args.Name, TargetDir: args.TargetDir, TargetBuild: args.TargetBuild, IPSWPath: args.IPSWPath,
		CPUs: int(args.CPUs), Memory: args.Memory, Resolution: args.Resolution, GPU: args.GPU,
		InjectReimsGPU: bool(args.InjectReimsGPU), Start: bool(args.Start), DiskController: args.DiskController,
		FixedDisplayMode: bool(args.FixedDisplayMode), LogsEnabled: bool(args.LogsEnabled),
		ShowBootMenu: (*bool)(args.ShowBootMenu),
	}
}

type buildArgs struct {
	hardwareArgs
	DonorName            string      `json:"donorName"`
	SSHUser              string      `json:"sshUser"`
	SSHKeyPath           string      `json:"sshKeyPath"`
	DownloadIPSW         boolArg     `json:"downloadIPSW"`
	KDKPath              string      `json:"kdkPath"`
	ReleaseManifestPath  string      `json:"releaseManifestPath"`
	ReleaseSignaturePath string      `json:"releaseSigPath"`
	AllowUnsignedRelease boolArg     `json:"allowUnsignedRelease"`
	DiskSizeGiB          *integerArg `json:"diskSizeGiB"`
	WorkDir              string      `json:"workDir"`
}

type importArgs struct {
	hardwareArgs
	DiskPath     string `json:"diskPath"`
	OpenCorePath string `json:"openCorePath"`
	EFIDir       string `json:"efiDir"`
	OVMFDir      string `json:"ovmfDir"`
}

type donor struct {
	Name         string `json:"name"`
	State        string `json:"state"`
	SSHUser      string `json:"sshUser"`
	MacOSVersion string `json:"macOSVersion"`
}

type lockedVM struct {
	goldengate.VMHardware
	Name                    string `json:"name"`
	State                   string `json:"state"`
	Suspended               bool   `json:"suspended"`
	CanChangeDiskController bool   `json:"canChangeDiskController"`
	CanChangeDisplayMode    bool   `json:"canChangeDisplayMode"`
	FixedDisplayMode        bool   `json:"fixedDisplayMode"`
	LogsEnabled             *bool  `json:"logsEnabled,omitempty"`
	CanChangeLogging        bool   `json:"canChangeLogging"`
	ShowBootMenu            *bool  `json:"showBootMenu,omitempty"`
	CanChangeBootMenu       bool   `json:"canChangeBootMenu"`
	Dir                     string `json:"dir"`
	Build                   string `json:"build"`
	Kind                    string `json:"kind"`
	BackupReady             bool   `json:"backupReady"`
	OpenCoreTampered        bool   `json:"opencoreTampered"`
	ReimsKextsInjected      bool   `json:"reimsKextsInjected"`
	RuntimeCommit           string `json:"runtimeCommit"`
	GPUSyncNeeded           bool   `json:"gpuSyncNeeded"`
}

type statusResult struct {
	CacheSummary goldengate.CacheSummary `json:"cacheSummary"`
	SpaceBudget  goldengate.SpaceBudget  `json:"spaceBudget"`
	goldengate.InputInspection
	Supported                 bool            `json:"supported"`
	Reason                    string          `json:"reason"`
	DataRoot                  string          `json:"dataRoot"`
	RuntimeCommit             string          `json:"runtimeCommit"`
	DisplayFixedModeSupported bool            `json:"displayFixedModeSupported"`
	PrebuiltKextsReady        bool            `json:"prebuiltKextsReady"`
	PrebuiltKextsReason       string          `json:"prebuiltKextsReason"`
	TargetVersion             string          `json:"targetVersion"`
	TargetBuild               string          `json:"targetBuild"`
	DonorBuild                string          `json:"donorBuild"`
	MinDiskSizeGiB            int             `json:"minDiskSizeGiB"`
	MinFreeSpaceGiB           int             `json:"minFreeSpaceGiB"`
	Host                      reimsenv.Host   `json:"host"`
	Donors                    []donor         `json:"donors"`
	LockedVMs                 []lockedVM      `json:"lockedVMs"`
	ActiveOperation           *operationState `json:"activeOperation"`
}

func (w *Workflow) Invoke(ctx context.Context, command string, raw json.RawMessage) (interface{}, error) {
	switch command {
	case "status":
		var args struct {
			DataRoot     string  `json:"dataRoot"`
			TargetBuild  string  `json:"targetBuild"`
			VMStatesOnly boolArg `json:"vmStatesOnly"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if args.VMStatesOnly {
			return w.lockedVMStates(ctx, args.DataRoot)
		}
		if active := w.LocalOperation(""); args.TargetBuild == "" && active != nil && active.Mode == "build" {
			args.TargetBuild = active.TargetBuild
		}
		manifest, err := w.manifest(args.TargetBuild)
		if err != nil {
			return nil, invalidArguments(err)
		}
		result, protectedDirs := w.status(ctx, args.DataRoot, manifest)
		cache, err := w.cacheStatus(protectedDirs)
		result.CacheSummary = cache
		result.SpaceBudget = goldengate.DefaultSpaceBudget(cache.CacheDir, manifest)
		if err != nil && result.Reason == "" {
			result.Reason = err.Error()
		}
		return result, nil
	case "clear-cache":
		var args struct {
			Scopes json.RawMessage `json:"scopes"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		var scopes []string
		if len(args.Scopes) > 0 && args.Scopes[0] == '"' {
			var list string
			if err := commandArgs(args.Scopes, &list); err != nil {
				return nil, err
			}
			for scope := range strings.SplitSeq(list, ",") {
				scopes = append(scopes, strings.TrimSpace(scope))
			}
		} else if err := commandArgs(args.Scopes, &scopes); err != nil {
			return nil, err
		}
		return w.clearCache(ctx, scopes)
	case "set-vm-disk-controller":
		var args struct {
			Name           string `json:"name"`
			DiskController string `json:"diskController"`
			DataRoot       string `json:"dataRoot"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if !goldengate.ValidVMName(args.Name) {
			return nil, invalidArguments(fmt.Errorf("invalid VM name %q", args.Name))
		}
		if !goldengate.ValidDiskController(args.DiskController) {
			return nil, invalidArguments(fmt.Errorf("invalid diskController %q", args.DiskController))
		}
		rt, _, err := w.runtime(args.DataRoot)
		if err != nil {
			return nil, err
		}
		return rt.SetDiskController(ctx, args.Name, args.DiskController)
	case "set-vm-display-mode", "set-vm-logging":
		var args struct {
			Name             string   `json:"name"`
			DataRoot         string   `json:"dataRoot"`
			FixedDisplayMode *boolArg `json:"fixedDisplayMode"`
			LogsEnabled      *boolArg `json:"logsEnabled"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if !goldengate.ValidVMName(args.Name) {
			return nil, invalidArguments(fmt.Errorf("invalid VM name %q", args.Name))
		}
		if command == "set-vm-display-mode" && args.FixedDisplayMode == nil {
			return nil, invalidArguments(errors.New("provide fixedDisplayMode"))
		}
		if command == "set-vm-logging" && args.LogsEnabled == nil {
			return nil, invalidArguments(errors.New("provide logsEnabled"))
		}
		rt, _, err := w.runtime(args.DataRoot)
		if err != nil {
			return nil, err
		}
		if command == "set-vm-display-mode" {
			return rt.SetDisplayMode(ctx, args.Name, bool(*args.FixedDisplayMode))
		}
		return rt.SetLogging(ctx, args.Name, bool(*args.LogsEnabled))
	case "set-vm-boot-menu":
		var args struct {
			Name         string   `json:"name"`
			DataRoot     string   `json:"dataRoot"`
			ShowBootMenu *boolArg `json:"showBootMenu"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if !goldengate.ValidVMName(args.Name) {
			return nil, invalidArguments(fmt.Errorf("invalid VM name %q", args.Name))
		}
		if args.ShowBootMenu == nil {
			return nil, invalidArguments(errors.New("provide showBootMenu"))
		}
		data := w.dataDir()
		store, err := newOperationStore(data)
		if err != nil {
			return nil, err
		}
		if err := w.checkOperationStore(data, store, args.DataRoot); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(store.dir, 0o755); err != nil {
			return nil, err
		}
		writer, err := store.lock()
		if err != nil {
			return nil, err
		}
		defer writer.Close()
		rt, _, err := w.runtime(args.DataRoot)
		if err != nil {
			return nil, err
		}
		return rt.SetBootMenu(ctx, args.Name, bool(*args.ShowBootMenu))
	case "pick-path":
		var args reimsenv.PickRequest
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if args.Kind != "file" && args.Kind != "dir" {
			return nil, invalidArguments(errors.New("pick-path kind must be file or dir"))
		}
		picked, err := w.pick(ctx, args)
		if err != nil || picked.Canceled || !args.ImportDisk || args.Kind != "file" {
			return picked, err
		}
		picked.Import, err = reimsenv.DetectImportFiles(picked.Path)
		return picked, err
	case "inspect-ipsw":
		var args struct {
			IPSWPath string  `json:"ipswPath"`
			Verify   boolArg `json:"verify"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if args.IPSWPath == "" {
			return nil, invalidArguments(errors.New("choose an IPSW path"))
		}
		info, err := goldengate.InspectIPSW(args.IPSWPath)
		if err != nil {
			return nil, err
		}
		var digest string
		if args.Verify {
			digest, err = info.Verify(ctx)
			if err != nil {
				return nil, err
			}
		}
		return struct {
			Name      string `json:"name"`
			SizeBytes int64  `json:"sizeBytes"`
			Version   string `json:"version"`
			Build     string `json:"build"`
			Supported bool   `json:"supported"`
			Reason    string `json:"reason"`
			CanBuild  bool   `json:"canBuild"`
			SHA256    string `json:"sha256,omitempty"`
		}{
			Name: filepath.Base(info.Path), SizeBytes: info.SizeBytes, Version: info.ProductVersion, Build: info.ProductBuild,
			Supported: info.Supported, Reason: info.Reason, CanBuild: info.Supported, SHA256: digest,
		}, nil
	case "build":
		var args buildArgs
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if err := args.validate(); err != nil {
			return nil, invalidArguments(err)
		}
		manifest, err := w.manifest(args.TargetBuild)
		if err != nil {
			return nil, invalidArguments(err)
		}
		return w.run(ctx, "build", args.hardwareArgs, func(ctx context.Context, op *operation) (goldengate.BuildResult, error) {
			return w.build(ctx, op, args, manifest)
		})
	case "import":
		var args importArgs
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if err := args.hardwareArgs.validate(); err != nil {
			return nil, invalidArguments(err)
		}
		if args.DiskPath == "" || args.EFIDir == "" && args.OpenCorePath == "" {
			return nil, invalidArguments(errors.New("provide a disk and an OpenCore image or the EFI directory"))
		}
		for _, path := range []*string{&args.DiskPath, &args.OpenCorePath, &args.EFIDir, &args.OVMFDir, &args.TargetDir, &args.IPSWPath} {
			if err := absolutePath(path); err != nil {
				return nil, err
			}
		}
		return w.run(ctx, "import", args.hardwareArgs, func(ctx context.Context, op *operation) (goldengate.BuildResult, error) {
			rt, _, err := w.runtime(args.DataRoot)
			if err != nil {
				return goldengate.BuildResult{}, err
			}
			if err := rt.Check(ctx); err != nil {
				return goldengate.BuildResult{}, err
			}
			req := args.importRequest()
			req.DiskPath, req.OpenCorePath, req.EFIDir, req.OVMFDir = args.DiskPath, args.OpenCorePath, args.EFIDir, args.OVMFDir
			w.progress(op, goldengate.StepPrepare, 10, "Preparing Golden Gate disk and OpenCore")
			return rt.Import(ctx, req)
		})
	case "operation-status", "cancel":
		var args struct {
			OperationID string `json:"operationId"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if command == "cancel" {
			return w.cancel(args.OperationID)
		}
		state, err := w.operationStatus(args.OperationID)
		return struct {
			Operation *operationState `json:"operation"`
		}{state}, err
	case "launch-vm":
		var args struct {
			Name             string   `json:"name"`
			DataRoot         string   `json:"dataRoot"`
			FixedDisplayMode *boolArg `json:"fixedDisplayMode"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if !goldengate.ValidVMName(args.Name) {
			return nil, invalidArguments(fmt.Errorf("invalid VM name %q", args.Name))
		}
		rt, _, err := w.runtime(args.DataRoot)
		if err != nil {
			return nil, err
		}
		restored, gpuSynced, fixedDisplayModeApplied, err := rt.StartLockedOpenCore(ctx, args.Name, (*bool)(args.FixedDisplayMode))
		if err != nil {
			return nil, err
		}
		return struct {
			OK                      bool   `json:"ok"`
			Started                 bool   `json:"started"`
			Name                    string `json:"name"`
			Error                   string `json:"error"`
			Restored                bool   `json:"restored"`
			GPUSynced               bool   `json:"gpuSynced"`
			FixedDisplayModeApplied bool   `json:"fixedDisplayModeApplied"`
		}{OK: true, Started: true, Name: args.Name, Restored: restored, GPUSynced: gpuSynced, FixedDisplayModeApplied: fixedDisplayModeApplied}, nil
	case "repair-opencore":
		var args struct {
			Name           string  `json:"name"`
			OpenCorePath   string  `json:"openCorePath"`
			EFIDir         string  `json:"efiDir"`
			InjectReimsGPU boolArg `json:"injectReimsGPU"`
			DataRoot       string  `json:"dataRoot"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if !goldengate.ValidVMName(args.Name) {
			return nil, invalidArguments(fmt.Errorf("invalid VM name %q", args.Name))
		}
		for _, path := range []*string{&args.OpenCorePath, &args.EFIDir} {
			if err := absolutePath(path); err != nil {
				return nil, err
			}
		}
		rt, _, err := w.runtime(args.DataRoot)
		if err != nil {
			return nil, err
		}
		return rt.RepairOpenCore(ctx, args.Name, args.OpenCorePath, args.EFIDir, bool(args.InjectReimsGPU))
	default:
		return nil, &sidecar.RPCError{Code: sidecar.MethodNotFound, Message: "unknown Golden Gate command: " + command}
	}
}

func (w *Workflow) runtime(explicit string) (reimsenv.Runtime, reimsenv.Settings, error) {
	root, settings, err := reimsenv.Locate(w.dataDir(), explicit)
	if err != nil {
		return reimsenv.Runtime{}, settings, err
	}
	rt, err := w.resolveRuntime(root)
	if err == nil {
		err = os.MkdirAll(rt.TempDir, 0o755)
	}
	return rt, settings, err
}

func (w *Workflow) resolveRuntime(root string) (reimsenv.Runtime, error) {
	rt, err := w.resolve(root)
	rt.HostDataRoot = root
	if data := w.dataDir(); data != "" {
		rt.KextCacheDir = filepath.Join(data, "runtime-kexts")
	}
	return rt, err
}

// Panel polling only needs the inventory, not host probes, image hashes or the build cache.
func (w *Workflow) lockedVMStates(ctx context.Context, explicit string) (map[string]map[string]string, error) {
	rt, _, err := w.runtime(explicit)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	list, err := rt.List(ctx)
	if err != nil {
		return nil, err
	}
	states := make(map[string]string)
	for _, vm := range list {
		if meta, err := vm.LockMeta(); err == nil && meta.Locked {
			states[vm.Name] = vm.State
		}
	}
	return map[string]map[string]string{"vmStates": states}, nil
}

func (w *Workflow) status(ctx context.Context, explicit string, manifest goldengate.Manifest) (statusResult, []string) {
	host := make(chan reimsenv.Host, 1)
	go func() { host <- reimsenv.InspectHost(ctx) }()
	result := statusResult{
		InputInspection: goldengate.InspectInputs(w.dataDir(), manifest),
		TargetVersion:   manifest.MacOSVersion, TargetBuild: manifest.Build, DonorBuild: manifest.DonorBuild,
		MinDiskSizeGiB: goldengate.MinTargetDiskGiB, MinFreeSpaceGiB: goldengate.MinBuildFreeGiB,
		Donors: []donor{}, LockedVMs: []lockedVM{},
	}
	result.Host = <-host
	root, settings, err := reimsenv.Locate(w.dataDir(), explicit)
	result.DataRoot = root
	var protectedDirs []string
	if err != nil {
		result.Reason, result.PrebuiltKextsReason = err.Error(), "No active macOS runtime"
	} else {
		protectedDirs = w.runtimeStatus(ctx, root, settings, &result)
	}
	result.ActiveOperation = w.LocalOperation("")
	return result, protectedDirs
}

func (w *Workflow) runtimeStatus(ctx context.Context, root string, settings reimsenv.Settings, result *statusResult) []string {
	rt, err := w.resolveRuntime(root)
	if err != nil {
		result.Reason, result.PrebuiltKextsReason = err.Error(), err.Error()
		return nil
	}
	if err := os.MkdirAll(rt.TempDir, 0o755); err != nil {
		result.Reason = err.Error()
		return nil
	}
	result.RuntimeCommit = rt.Commit
	result.DisplayFixedModeSupported = rt.DisplayFixedModeSupported
	if err := rt.CheckKexts(ctx); err != nil {
		result.PrebuiltKextsReason = err.Error()
	} else {
		result.PrebuiltKextsReady = true
	}
	probe := make(chan error, 1)
	go func() {
		probeCtx, stop := context.WithTimeout(ctx, 18*time.Second)
		defer stop()
		probe <- rt.Check(probeCtx)
	}()
	defer func() {
		if err := <-probe; err != nil {
			result.Reason = err.Error()
		}
		result.Supported = result.Reason == ""
	}()
	inventory, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	list, err := rt.List(inventory)
	if err != nil {
		if result.Reason == "" {
			result.Reason = err.Error()
		}
		return nil
	}
	for _, vm := range list {
		boot, err := vm.LockedOpenCoreStatus(inventory)
		if meta := boot.Meta; err == nil && meta.Locked {
			detail, showErr := rt.Show(inventory, vm)
			if showErr != nil {
				detail = vm.ConfiguredDetail()
			}
			suspended, canChange := detail.DiskControllerEligibility()
			var logsEnabled *bool
			if detail.LogsKnown {
				val := detail.LogsEnabled
				logsEnabled = &val
			}
			result.LockedVMs = append(result.LockedVMs, lockedVM{
				VMHardware: detail.VMHardware,
				Name:       vm.Name, State: vm.State, Dir: vm.Dir, Build: meta.Build, Kind: meta.Kind,
				Suspended: suspended, CanChangeDiskController: canChange, CanChangeDisplayMode: canChange && meta.IsGoldenGate(),
				FixedDisplayMode: meta.FixedDisplayMode, LogsEnabled: logsEnabled, CanChangeLogging: canChange,
				ShowBootMenu: boot.ShowBootMenu, CanChangeBootMenu: canChange && meta.IsGoldenGate() && boot.HasBootConfig,
				BackupReady: boot.BackupReady, OpenCoreTampered: boot.Tampered,
				ReimsKextsInjected: meta.Injected, RuntimeCommit: meta.RuntimeCommit,
				GPUSyncNeeded: result.PrebuiltKextsReady && (!meta.Injected || meta.RuntimeCommit == "" || meta.RuntimeCommit != result.RuntimeCommit),
			})
			continue
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) || vm.State != "stopped" || vm.PID != nil {
			continue
		}
		detail, err := rt.Show(inventory, vm)
		if err != nil || detail.CheckDonor() != nil {
			continue
		}
		user, _ := settings.SSHUser(vm, "")
		version, _ := vm.MacOSVersion()
		result.Donors = append(result.Donors, donor{vm.Name, vm.State, user, version})
	}
	return registeredVMDirs(list)
}

var memoryArg = regexp.MustCompile(`(?i)^[1-9][0-9]*[MG]$`)
var resolutionArg = regexp.MustCompile(`^[1-9][0-9]*x[1-9][0-9]*$`)

func (args *hardwareArgs) validate() error {
	switch {
	case args.DiskController != "" && !goldengate.ValidDiskController(args.DiskController):
		return fmt.Errorf("invalid diskController %q", args.DiskController)
	case !goldengate.ValidVMName(args.Name):
		return fmt.Errorf("invalid VM name %q", args.Name)
	case args.CPUs < 0 || args.CPUs > 65535:
		return errors.New("invalid CPU count")
	case args.Memory != "" && !memoryArg.MatchString(args.Memory):
		return errors.New("memory must be expressed in MiB or GiB, e.g. 8G")
	case args.Resolution != "" && !resolutionArg.MatchString(args.Resolution):
		return errors.New("resolution must be WIDTHxHEIGHT")
	}
	if args.IPSWPath != "" {
		info, err := goldengate.InspectIPSW(args.IPSWPath)
		if err != nil {
			return fmt.Errorf("GG_IPSW_HASH: %w", err)
		}
		if !info.Supported {
			return fmt.Errorf("GG_IPSW_HASH: %s", info.Reason)
		}
		if args.TargetBuild != "" && args.TargetBuild != info.ProductBuild {
			return fmt.Errorf("GG_IPSW_HASH: targetBuild %q does not match IPSW build %q", args.TargetBuild, info.ProductBuild)
		}
		args.TargetBuild = info.ProductBuild
		return nil
	}
	args.TargetBuild = cmp.Or(args.TargetBuild, goldengate.DefaultBuild)
	if _, ok := goldengate.VersionForBuild(args.TargetBuild); !ok {
		return fmt.Errorf("unsupported targetBuild %q", args.TargetBuild)
	}
	return nil
}

func (args *buildArgs) validate() error {
	if args.DownloadIPSW && args.IPSWPath != "" {
		return errors.New("choose a local IPSW or a download")
	}
	if err := args.hardwareArgs.validate(); err != nil {
		return err
	}
	if !goldengate.ValidVMName(args.DonorName) || strings.EqualFold(args.Name, args.DonorName) {
		return fmt.Errorf("invalid donor VM name %q", args.DonorName)
	}
	if args.DiskSizeGiB != nil && (*args.DiskSizeGiB < goldengate.MinTargetDiskGiB || *args.DiskSizeGiB > (1<<63-1)>>30) {
		return fmt.Errorf("target disk size must be at least %d GiB", goldengate.MinTargetDiskGiB)
	}
	if args.ReleaseManifestPath != "" && args.TargetBuild == goldengate.Build273 {
		return errors.New("releaseManifestPath is only supported for macOS 27.2.1 (26B131)")
	}
	if args.ReleaseManifestPath != "" && !args.AllowUnsignedRelease && args.ReleaseSignaturePath == "" {
		return errors.New("provide a release signature or explicitly allow an unsigned release manifest")
	}
	return nil
}

func absolutePath(path *string) error {
	if *path == "" {
		return nil
	}
	full, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	*path = full
	return nil
}

type integerArg int64

func (a *integerArg) UnmarshalJSON(raw []byte) error {
	if raw[0] != '"' {
		return json.Unmarshal(raw, (*int64)(a))
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return err
	}
	*a = integerArg(n)
	return nil
}

type boolArg bool

func (a *boolArg) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		return errors.New("expected a boolean")
	}
	if raw[0] != '"' {
		return json.Unmarshal(raw, (*bool)(a))
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	flag, err := strconv.ParseBool(value)
	if err != nil {
		return err
	}
	*a = boolArg(flag)
	return nil
}

func commandArgs(raw json.RawMessage, args interface{}) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, args); err != nil {
		return invalidArguments(err)
	}
	return nil
}

func invalidArguments(err error) error {
	return &sidecar.RPCError{Code: -32602, Message: err.Error()}
}
