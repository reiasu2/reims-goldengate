package workflow

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

type Workflow struct {
	dataDir       func() string
	manifest      goldengate.Manifest
	validateBuild func(goldengate.BuildOptions) error
	assemble      func(context.Context, reimsenv.DonorSSH, string, string) error
	pick          func(context.Context, reimsenv.PickRequest) (reimsenv.PickResult, error)

	mu     sync.Mutex
	active *operation
	closed bool
}

func New(dataDir func() string) *Workflow {
	return &Workflow{
		dataDir: dataDir, manifest: goldengate.DefaultManifest(),
		validateBuild: goldengate.ValidateBuildOptions, assemble: assembleOverSSH, pick: reimsenv.PickPath,
	}
}

type operationState struct {
	OperationID string                  `json:"operationId"`
	Mode        string                  `json:"mode"`
	VMName      string                  `json:"vmName"`
	Status      string                  `json:"status"`
	Step        goldengate.BuildStep    `json:"step"`
	Progress    int                     `json:"progress"`
	Message     string                  `json:"message"`
	Cancelable  bool                    `json:"cancelable"`
	Error       string                  `json:"error"`
	ErrorDetail string                  `json:"errorDetail"`
	Result      *goldengate.BuildResult `json:"result"`
}

type operation struct {
	state  operationState
	cancel context.CancelFunc
	done   chan struct{}
}

type startResult struct {
	OperationID string         `json:"operationId"`
	Status      string         `json:"status"`
	Operation   operationState `json:"operation"`
}

type cancelResult struct {
	OK          bool   `json:"ok"`
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
}

func (w *Workflow) snapshot(id string) *operationState {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active == nil || id != "" && id != w.active.state.OperationID {
		return nil
	}
	state := w.active.state
	return &state
}

func (w *Workflow) cancel(id string) (cancelResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if id == "" || w.active == nil || w.active.state.OperationID != id {
		return cancelResult{}, errors.New("operation is not available")
	}
	switch w.active.state.Status {
	case "canceled":
		return cancelResult{OK: true, OperationID: id, Status: "canceled"}, nil
	case "canceling":
		return cancelResult{OK: true, OperationID: id, Status: "canceling"}, nil
	case "running":
		w.active.state.Status, w.active.state.Cancelable = "canceling", false
		w.active.cancel()
		return cancelResult{OK: true, OperationID: id, Status: "canceling"}, nil
	default:
		return cancelResult{}, errors.New("operation has already finished")
	}
}

func (w *Workflow) run(parent context.Context, mode string, args hardwareArgs,
	run func(context.Context, *operation) (goldengate.BuildResult, error),
) (startResult, error) {
	id := args.OperationID
	if id == "" {
		id = "op-" + rand.Text()
	}
	step := goldengate.StepPrepare
	if mode == "build" {
		step = goldengate.StepDownload
	}
	initial := operationState{
		OperationID: id, Mode: mode, VMName: args.Name, Status: "running", Step: step,
		Message: "Preparing Golden Gate " + mode, Cancelable: true,
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || parent.Err() != nil {
		return startResult{}, errors.New("the sidecar is shutting down")
	}
	if w.active != nil && (w.active.state.Status == "running" || w.active.state.Status == "canceling") {
		return startResult{}, errors.New("a Golden Gate operation is already running")
	}
	ctx, cancel := context.WithCancel(parent)
	op := &operation{state: initial, cancel: cancel, done: make(chan struct{})}
	w.active = op
	go func() {
		defer cancel()
		result, err := run(ctx, op)
		w.mu.Lock()
		defer w.mu.Unlock()
		op.state.Cancelable = false
		switch {
		case result.Name != "":
			op.state.Status, op.state.Step, op.state.Progress = "done", goldengate.StepComplete, 100
			op.state.Message, op.state.Result = "Golden Gate VM registered", &result
		case ctx.Err() != nil:
			op.state.Status, op.state.Message = "canceled", "Golden Gate operation canceled"
			if err != nil {
				op.state.ErrorDetail = err.Error()
			}
		default:
			op.state.Status, op.state.Message = "error", "Golden Gate operation failed"
			op.state.Error, op.state.ErrorDetail = err.Error(), err.Error()
		}
		close(op.done)
	}()
	return startResult{OperationID: id, Status: initial.Status, Operation: initial}, nil
}

func (w *Workflow) progress(op *operation, step goldengate.BuildStep, percent int, message string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if op.state.Status == "running" {
		op.state.Step, op.state.Progress = step, max(op.state.Progress, clampPercent(percent))
		if message != "" {
			op.state.Message = message
		}
	}
}

func (w *Workflow) Close() {
	w.mu.Lock()
	w.closed = true
	op := w.active
	w.mu.Unlock()
	if op != nil {
		op.cancel()
		<-op.done
	}
}
