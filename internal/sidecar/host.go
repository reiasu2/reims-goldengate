package sidecar

import "context"

type ResolvePickedFileRequest struct {
	ID          string `json:"id"`
	OperationID string `json:"operationId"`
}

type PickedFile struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"isDir"`
	Purpose string `json:"purpose"`
}

type OperationIDRequest struct {
	OperationID string `json:"operationId"`
}

type OperationProgress struct {
	Step     string   `json:"step,omitempty"`
	Progress *float64 `json:"progress,omitempty"`
	Message  string   `json:"message,omitempty"`
}

type OperationStartRequest struct {
	OperationID string `json:"operationId,omitempty"`
	Title       string `json:"title"`
	OperationProgress
}

type OperationStartResult struct {
	OperationID string `json:"operationId"`
	TaskID      string `json:"taskId"`
}

type OperationUpdateRequest struct {
	OperationID string `json:"operationId"`
	OperationProgress
}

type OperationFinishRequest struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message,omitempty"`
	Error       string `json:"error,omitempty"`
}

type OperationStatus struct {
	OperationStartResult
	OperationProgress
	Status   string `json:"status"`
	Canceled bool   `json:"canceled"`
}

type HostOK struct {
	OK bool `json:"ok"`
}

type RuntimeCapabilitiesRequest struct{}

type RuntimeGPU struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Compat string `json:"compat,omitempty"`
}

type RuntimeHost struct {
	OS          string       `json:"os"`
	Arch        string       `json:"arch"`
	LogicalCPUs int          `json:"logicalCPUs"`
	TotalRAMGB  float64      `json:"totalRAMGB"`
	GPUs        []RuntimeGPU `json:"gpus"`
}

type RuntimeCapabilities struct {
	Supported           bool        `json:"supported"`
	Reason              string      `json:"reason"`
	RuntimeCommit       string      `json:"runtimeCommit"`
	PrebuiltKextsReady  bool        `json:"prebuiltKextsReady"`
	PrebuiltKextsReason string      `json:"prebuiltKextsReason"`
	Host                RuntimeHost `json:"host"`
}

type BuildOpenCoreRequest struct {
	OperationID    string `json:"operationId"`
	EFIDirID       string `json:"efiDirId,omitempty"`
	EFIPath        string `json:"efiPath,omitempty"`
	OVMFDirID      string `json:"ovmfDirId,omitempty"`
	InjectReimsGPU bool   `json:"injectReimsGPU"`
}

type BuildOpenCoreResult struct {
	ArtifactID         string `json:"artifactId"`
	OpenCoreFileName   string `json:"openCoreFileName"`
	ReimsKextsInjected bool   `json:"reimsKextsInjected"`
}

type DonorSessionStartRequest struct {
	OperationID string `json:"operationId"`
	Ref         VMRef  `json:"ref"`
	SizeGiB     int64  `json:"sizeGiB"`
	WorkDirID   string `json:"workDirId,omitempty"`
	SSHUser     string `json:"sshUser,omitempty"`
}

type DonorSessionStatusRequest struct {
	SessionID string `json:"sessionId"`
}

type DonorSessionStopRequest struct {
	SessionID string `json:"sessionId"`
	Outcome   string `json:"outcome"`
}

type DonorSSH struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
}

type DonorSessionStartResult struct {
	SessionID string   `json:"sessionId"`
	State     string   `json:"state"`
	TaskID    string   `json:"taskId"`
	SSH       DonorSSH `json:"ssh"`
}

type DonorSessionStatus struct {
	SessionID string    `json:"sessionId"`
	State     string    `json:"state"`
	SSH       *DonorSSH `json:"ssh,omitempty"`
	Error     string    `json:"error,omitempty"`
}

type DonorSessionStopResult struct {
	SessionID      string `json:"sessionId"`
	State          string `json:"state"`
	DiskID         string `json:"diskId,omitempty"`
	DiskArtifactID string `json:"diskArtifactId,omitempty"`
}

type VMImportRequest struct {
	OperationID        string `json:"operationId,omitempty"`
	Name               string `json:"name"`
	TargetDirID        string `json:"targetDirId,omitempty"`
	DiskID             string `json:"diskId,omitempty"` // Picked file or disk artifact in this operation.
	DiskArtifactID     string `json:"diskArtifactId,omitempty"`
	OpenCoreID         string `json:"openCoreId,omitempty"` // Picked file or OpenCore artifact in this operation.
	OpenCoreArtifactID string `json:"openCoreArtifactId,omitempty"`
	EFIDirID           string `json:"efiDirId,omitempty"`
	EFIPath            string `json:"efiPath,omitempty"`
	OVMFDirID          string `json:"ovmfDirId,omitempty"`
	CPUs               int    `json:"cpus,omitempty"`
	Memory             string `json:"memory,omitempty"`
	Resolution         string `json:"resolution,omitempty"`
	GPU                string `json:"gpu,omitempty"`
	InjectReimsGPU     bool   `json:"injectReimsGPU,omitempty"`
	MacOSVersion       string `json:"macOSVersion,omitempty"`
	Build              string `json:"build,omitempty"`
	CustomOpenCoreKind string `json:"customOpenCoreKind,omitempty"`
	SourceIPSWName     string `json:"sourceIPSWName,omitempty"`
	DonorRef           *VMRef `json:"donorRef,omitempty"`
	Start              bool   `json:"start"`
}

type VMImportResult struct {
	Ref          VMRef  `json:"ref"`
	Dir          string `json:"dir"`
	DiskPath     string `json:"diskPath"`
	OpenCorePath string `json:"openCorePath"`
	EFIPath      string `json:"efiPath"`
	StartError   string `json:"startError"`
}

func (v VMImportResult) Registered() bool {
	return v.Dir != "" || v.Ref.Name != ""
}

func (s Client) ResolvePickedFile(ctx context.Context, req ResolvePickedFileRequest) (PickedFile, error) {
	return callVMImportHost[PickedFile](s, ctx, "host/fs.resolvePickedFile", req)
}

func (s Client) StartOperation(ctx context.Context, req OperationStartRequest) (OperationStartResult, error) {
	return callVMImportHost[OperationStartResult](s, ctx, "host/operation.start", req)
}

func (s Client) UpdateOperation(ctx context.Context, req OperationUpdateRequest) (HostOK, error) {
	return callVMImportHost[HostOK](s, ctx, "host/operation.update", req)
}

func (s Client) FinishOperation(ctx context.Context, req OperationFinishRequest) (HostOK, error) {
	return callVMImportHost[HostOK](s, ctx, "host/operation.finish", req)
}

func (s Client) OperationStatus(ctx context.Context, req OperationIDRequest) (OperationStatus, error) {
	return callVMImportHost[OperationStatus](s, ctx, "host/operation.status", req)
}

func (s Client) CancelOperation(ctx context.Context, req OperationIDRequest) (HostOK, error) {
	return callVMImportHost[HostOK](s, ctx, "host/operation.cancel", req)
}

func (s Client) RuntimeCapabilities(ctx context.Context) (RuntimeCapabilities, error) {
	return callVMImportHost[RuntimeCapabilities](s, ctx, "host/macos.runtimeCapabilities", RuntimeCapabilitiesRequest{})
}

func (s Client) BuildOpenCore(ctx context.Context, req BuildOpenCoreRequest) (BuildOpenCoreResult, error) {
	return callVMImportHost[BuildOpenCoreResult](s, ctx, "host/macos.buildOpenCore", req)
}

func (s Client) StartDonorSession(ctx context.Context, req DonorSessionStartRequest) (DonorSessionStartResult, error) {
	return callVMImportHost[DonorSessionStartResult](s, ctx, "host/vm.donorSession.start", req)
}

func (s Client) DonorSessionStatus(ctx context.Context, req DonorSessionStatusRequest) (DonorSessionStatus, error) {
	return callVMImportHost[DonorSessionStatus](s, ctx, "host/vm.donorSession.status", req)
}

func (s Client) StopDonorSession(ctx context.Context, req DonorSessionStopRequest) (DonorSessionStopResult, error) {
	return callVMImportHost[DonorSessionStopResult](s, ctx, "host/vm.donorSession.stop", req)
}

func (s Client) ImportVM(ctx context.Context, req VMImportRequest) (VMImportResult, error) {
	return callVMImportHost[VMImportResult](s, ctx, "host/vm.import", req)
}

func callVMImportHost[T interface{}](s Client, ctx context.Context, method string, req interface{}) (T, error) {
	var result T
	err := s.CallHost(ctx, method, req, &result)
	return result, err
}

type Transport interface {
	CallHost(context.Context, string, interface{}, interface{}) error
	DataDir() string
}

type Client struct{ Transport }

type VMRef struct {
	DriverID string `json:"driver_id"`
	Name     string `json:"name"`
}

type VMList struct {
	VMs []VMListItem `json:"vms"`
}

type VMListItem struct {
	VMRef
	State        string `json:"state"`
	Authorized   bool   `json:"authorized"`
	SSHUser      string `json:"ssh_username"`
	MacOSVersion string `json:"macOSVersion"`
}

func (s Client) ListVMs(ctx context.Context) (VMList, error) {
	return callVMImportHost[VMList](s, ctx, "host/vm.list", struct{}{})
}

func (s Client) StartVM(ctx context.Context, ref VMRef) (HostOK, error) {
	return callVMImportHost[HostOK](s, ctx, "host/vm.start", struct {
		VM string `json:"vm"`
	}{ref.DriverID + ":" + ref.Name})
}

type StartImportedVMResult struct {
	Started bool `json:"started"`
}

func (s Client) StartImportedVM(ctx context.Context, operationID string, ref VMRef) (StartImportedVMResult, error) {
	return callVMImportHost[StartImportedVMResult](s, ctx, "host/vm.startImported", struct {
		OperationID string `json:"operationId"`
		Ref         VMRef  `json:"ref"`
	}{operationID, ref})
}
