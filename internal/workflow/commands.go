package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

const macOSDriver = "builtin.driver.reims-macos"

type hardwareArgs struct {
	Name           string     `json:"name"`
	OperationID    string     `json:"operationId"`
	TargetDirID    string     `json:"targetDirId"`
	IPSWID         string     `json:"ipswId"`
	CPUs           integerArg `json:"cpus"`
	Memory         string     `json:"memory"`
	Resolution     string     `json:"resolution"`
	GPU            string     `json:"gpu"`
	InjectReimsGPU boolArg    `json:"injectReimsGPU"`
	Start          boolArg    `json:"start"`
}

func (args hardwareArgs) importRequest(id string) sidecar.VMImportRequest {
	return sidecar.VMImportRequest{
		OperationID: id, Name: args.Name, TargetDirID: args.TargetDirID, CPUs: int(args.CPUs),
		Memory: args.Memory, Resolution: args.Resolution, GPU: args.GPU,
		InjectReimsGPU: bool(args.InjectReimsGPU), Start: bool(args.Start),
		CustomOpenCoreKind: "goldengate-" + goldengate.DefaultBuild,
		MacOSVersion:       goldengate.DefaultMacOSVersion, Build: goldengate.DefaultBuild,
	}
}

type buildArgs struct {
	hardwareArgs
	DonorRef             sidecar.VMRef `json:"donorRef"`
	DonorName            string        `json:"donorName"`
	SSHUser              string        `json:"sshUser"`
	DownloadIPSW         boolArg       `json:"downloadIPSW"`
	KDKID                string        `json:"kdkId"`
	ReleaseManifestID    string        `json:"releaseManifestId"`
	ReleaseSigID         string        `json:"releaseSigId"`
	AllowUnsignedRelease boolArg       `json:"allowUnsignedRelease"`
	DiskSizeGiB          *integerArg   `json:"diskSizeGiB"`
	WorkDirID            string        `json:"workDirId"`
}

type importArgs struct {
	hardwareArgs
	DiskID     string `json:"diskId"`
	OpenCoreID string `json:"openCoreId"`
	EFIDirID   string `json:"efiDirId"`
	OVMFDirID  string `json:"ovmfDirId"`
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
		return &sidecar.RPCError{Code: -32602, Message: err.Error()}
	}
	return nil
}

type buildResult struct {
	OperationID string `json:"operationId"`
	TaskID      string `json:"taskId"`
	Name        string `json:"name"`
	sidecar.VMImportResult
}

type donor struct {
	Ref          sidecar.VMRef `json:"ref"`
	Name         string        `json:"name"`
	State        string        `json:"state"`
	SSHUser      string        `json:"sshUser"`
	MacOSVersion string        `json:"macOSVersion"`
}

type statusResult struct {
	sidecar.RuntimeCapabilities
	TargetVersion   string          `json:"targetVersion"`
	TargetBuild     string          `json:"targetBuild"`
	DonorBuild      string          `json:"donorBuild"`
	MinDiskSizeGiB  int             `json:"minDiskSizeGiB"`
	MinFreeSpaceGiB int             `json:"minFreeSpaceGiB"`
	Donors          []donor         `json:"donors"`
	ActiveOperation *operationState `json:"activeOperation"`
}

type ipswResult struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Version   string `json:"version"`
	Build     string `json:"build"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason"`
}

type retryResult struct {
	OK      bool   `json:"ok"`
	Started bool   `json:"started"`
	Error   string `json:"error"`
}

func (w *Workflow) Invoke(ctx context.Context, command string, raw json.RawMessage) (interface{}, error) {
	switch command {
	case "status":
		return w.status(ctx)
	case "inspect-ipsw":
		var args struct {
			IPSWID string `json:"ipswId"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		return w.inspect(ctx, args.IPSWID)
	case "build":
		var args buildArgs
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if args.DonorRef.Name == "" {
			args.DonorRef = sidecar.VMRef{DriverID: macOSDriver, Name: args.DonorName}
		}
		args.DonorRef = canonicalRef(args.DonorRef)
		return w.run(ctx, "build", args.hardwareArgs, func(ctx context.Context, op *operation) (sidecar.VMImportResult, error) {
			return w.build(ctx, op, args)
		})
	case "import":
		var args importArgs
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		return w.run(ctx, "import", args.hardwareArgs, func(ctx context.Context, op *operation) (sidecar.VMImportResult, error) {
			return w.importVM(ctx, op, args)
		})
	case "operation-status":
		var args sidecar.OperationIDRequest
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		return struct {
			Operation *operationState `json:"operation"`
		}{w.snapshot(args.OperationID)}, nil
	case "cancel":
		var args sidecar.OperationIDRequest
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		return w.cancel(args.OperationID)
	case "retry-start":
		var args struct {
			Ref         sidecar.VMRef `json:"ref"`
			OperationID string        `json:"operationId"`
		}
		if err := commandArgs(raw, &args); err != nil {
			return nil, err
		}
		if args.Ref.Name == "" || args.Ref.DriverID == "" {
			return nil, errors.New("a VM ref is required")
		}
		ref := canonicalRef(args.Ref)
		if args.OperationID == "" {
			w.mu.Lock()
			args.OperationID = w.lastImportedOperationID
			w.mu.Unlock()
		}
		imported, err := w.host.StartImportedVM(ctx, args.OperationID, ref)
		if err == nil {
			return retryResult{OK: imported.Started, Started: imported.Started}, nil
		}
		if rpc, ok := errors.AsType[*sidecar.RPCError](err); ok && rpc.Code == sidecar.MethodNotFound {
			legacy, err := w.host.StartVM(ctx, ref)
			if err != nil {
				return retryResult{Error: err.Error()}, nil
			}
			return retryResult{OK: legacy.OK, Started: legacy.OK}, nil
		}
		return retryResult{Error: err.Error()}, nil
	default:
		return nil, &sidecar.RPCError{Code: sidecar.MethodNotFound, Message: "unknown Golden Gate command: " + command}
	}
}

func canonicalRef(ref sidecar.VMRef) sidecar.VMRef {
	if ref.DriverID == "macos" {
		ref.DriverID = macOSDriver
	}
	return ref
}

func (w *Workflow) status(ctx context.Context) (statusResult, error) {
	capabilities, err := w.host.RuntimeCapabilities(ctx)
	if err != nil {
		return statusResult{}, err
	}
	vms, err := w.host.ListVMs(ctx)
	if err != nil {
		if rpc, ok := errors.AsType[*sidecar.RPCError](err); !ok || rpc.Code != sidecar.MethodNotFound {
			return statusResult{}, err
		}
	}
	donors := make([]donor, 0, len(vms.VMs))
	for _, vm := range vms.VMs {
		if canonicalRef(vm.VMRef).DriverID == macOSDriver && vm.State == "stopped" && vm.Authorized {
			donors = append(donors, donor{Ref: vm.VMRef, Name: vm.Name, State: vm.State, SSHUser: vm.SSHUser, MacOSVersion: vm.MacOSVersion})
		}
	}
	return statusResult{
		RuntimeCapabilities: capabilities, TargetVersion: goldengate.DefaultMacOSVersion, TargetBuild: goldengate.DefaultBuild,
		DonorBuild: goldengate.DefaultDonorBuild, MinDiskSizeGiB: goldengate.MinTargetDiskGiB, MinFreeSpaceGiB: goldengate.MinBuildFreeGiB,
		Donors: donors, ActiveOperation: w.snapshot(""),
	}, nil
}

func (w *Workflow) inspect(ctx context.Context, id string) (result ipswResult, err error) {
	if id == "" {
		return result, errors.New("ipswId is required")
	}
	started, err := w.host.StartOperation(ctx, sidecar.OperationStartRequest{Title: "Inspect Golden Gate IPSW"})
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, w.finish(ctx, started.OperationID, err)) }()
	file, err := w.host.ResolvePickedFile(ctx, sidecar.ResolvePickedFileRequest{ID: id, OperationID: started.OperationID})
	if err != nil {
		return result, err
	}
	if file.IsDir {
		return result, errors.New("ipswId must reference a file")
	}
	info, err := goldengate.InspectIPSW(file.Path)
	if err != nil {
		return result, err
	}
	return ipswResult{
		Name: filepath.Base(file.Path), SizeBytes: info.SizeBytes, Version: info.ProductVersion, Build: info.ProductBuild,
		Supported: info.Supported, Reason: info.Reason,
	}, nil
}

func (w *Workflow) importVM(ctx context.Context, op *operation, args importArgs) (sidecar.VMImportResult, error) {
	req := args.importRequest(op.state.OperationID)
	req.DiskID, req.OpenCoreID, req.EFIDirID, req.OVMFDirID = args.DiskID, args.OpenCoreID, args.EFIDirID, args.OVMFDirID
	if args.IPSWID != "" {
		file, err := w.host.ResolvePickedFile(ctx, sidecar.ResolvePickedFileRequest{ID: args.IPSWID, OperationID: req.OperationID})
		if err != nil {
			return sidecar.VMImportResult{}, err
		}
		info, err := goldengate.InspectIPSW(file.Path)
		if err != nil {
			return sidecar.VMImportResult{}, err
		}
		if !info.Supported {
			return sidecar.VMImportResult{}, errors.New(info.Reason)
		}
		req.SourceIPSWName = filepath.Base(file.Path)
	}
	if strings.TrimSpace(req.DiskID) == "" {
		return sidecar.VMImportResult{}, errors.New("diskId is required")
	}
	w.progress(ctx, op, goldengate.StepUpload, 90, "Importing Golden Gate disk and OpenCore")
	return hostWork(ctx, w, op, func(ctx context.Context) (sidecar.VMImportResult, error) {
		return w.host.ImportVM(ctx, req)
	})
}
