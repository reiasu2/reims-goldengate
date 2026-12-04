package workflow

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

type Workflow struct {
	host          sidecar.Client
	manifest      goldengate.Manifest
	validateBuild func(goldengate.BuildOptions) error
	assemble      func(context.Context, sidecar.DonorSSH, string, string) error

	mu                      sync.Mutex
	active                  *operation
	lastImportedOperationID string
}

func New(host sidecar.Transport) *Workflow {
	return &Workflow{
		host: sidecar.Client{Transport: host}, manifest: goldengate.DefaultManifest(),
		validateBuild: goldengate.ValidateBuildOptions, assemble: assembleOverSSH,
	}
}

type operationState struct {
	OperationID string               `json:"operationId"`
	TaskID      string               `json:"taskId"`
	Mode        string               `json:"mode"`
	VMName      string               `json:"vmName"`
	Status      string               `json:"status"`
	Step        goldengate.BuildStep `json:"step"`
	Progress    int                  `json:"progress"`
	Message     string               `json:"message"`
	Cancelable  bool                 `json:"cancelable"`
	Error       string               `json:"error"`
	ErrorDetail string               `json:"errorDetail"`
	Result      *buildResult         `json:"result"`
}

type operation struct {
	state     operationState
	cancel    context.CancelFunc
	sessionID string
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
	switch {
	case id == "" || w.active == nil || w.active.state.OperationID != id:
		return cancelResult{}, errors.New("operation is not available")
	case w.active.state.Status == "canceled":
		return cancelResult{OK: true, OperationID: id, Status: "canceled"}, nil
	case w.active.state.Status != "running":
		return cancelResult{}, errors.New("operation has already finished")
	}
	w.active.state.Cancelable = false
	w.active.cancel()
	return cancelResult{OK: true, OperationID: id, Status: "canceling"}, nil
}

func (w *Workflow) run(parent context.Context, mode string, args hardwareArgs,
	run func(context.Context, *operation) (sidecar.VMImportResult, error),
) (result buildResult, err error) {
	id := args.OperationID
	if id == "" {
		id = "op-" + rand.Text()
	}
	step := goldengate.StepPrepare
	if mode == "build" {
		step = goldengate.StepDownload
	}
	message := "Preparing Golden Gate " + mode
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	op := &operation{state: operationState{
		OperationID: id, Mode: mode, VMName: args.Name, Status: "running", Step: step,
		Message: message, Cancelable: true,
	}, cancel: cancel}
	w.mu.Lock()
	if w.active != nil && w.active.state.Status == "running" {
		w.mu.Unlock()
		return result, errors.New("a Golden Gate operation is already running")
	}
	w.active = op
	w.mu.Unlock()
	var started sidecar.OperationStartResult
	defer func() {
		registered := result.Registered()
		if registered && err != nil {
			fmt.Fprintln(os.Stderr, "Complete Golden Gate import:", err)
			err = nil
		} else if canceled := ctx.Err(); err != nil && canceled != nil && !errors.Is(err, canceled) {
			err = errors.Join(canceled, err)
		}
		if started.OperationID != "" {
			cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
			defer stop()
			if err != nil && op.sessionID != "" {
				_, stopErr := w.host.StopDonorSession(cleanupCtx, sidecar.DonorSessionStopRequest{SessionID: op.sessionID, Outcome: "cancel"})
				err = errors.Join(err, stopErr)
			}
			finishErr := w.finish(cleanupCtx, id, err)
			if registered && finishErr != nil {
				fmt.Fprintln(os.Stderr, finishErr)
			} else {
				err = errors.Join(err, finishErr)
			}
		}
		status, message := finishStatus(err)
		w.mu.Lock()
		defer w.mu.Unlock()
		op.state.Status, op.state.Message, op.state.Cancelable = status, message, false
		if registered {
			w.lastImportedOperationID = id
			op.state.Step, op.state.Progress, op.state.Result = goldengate.StepComplete, 100, &result
		}
		if err != nil {
			op.state.Error, op.state.ErrorDetail = message, err.Error()
		}
	}()
	progress := float64(0)
	started, err = w.host.StartOperation(parent, sidecar.OperationStartRequest{
		OperationID: id, Title: "Golden Gate " + mode + ": " + args.Name,
		OperationProgress: sidecar.OperationProgress{Step: string(step), Progress: &progress, Message: message},
	})
	if err != nil {
		return result, err
	}
	w.mu.Lock()
	op.state.TaskID = started.TaskID
	w.mu.Unlock()
	go w.monitor(ctx, op)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	imported, err := run(ctx, op)
	if !imported.Registered() {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return result, err
		}
	}
	w.progress(ctx, op, goldengate.StepComplete, 100, "Golden Gate operation complete")
	return buildResult{OperationID: id, TaskID: started.TaskID, Name: imported.Ref.Name, VMImportResult: imported}, err
}

func (w *Workflow) monitor(ctx context.Context, op *operation) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			status, err := w.host.OperationStatus(ctx, sidecar.OperationIDRequest{OperationID: op.state.OperationID})
			if err == nil && status.Canceled {
				op.cancel()
				return
			}
		}
	}
}

func (w *Workflow) progress(ctx context.Context, op *operation, step goldengate.BuildStep, percent int, message string) {
	w.mu.Lock()
	state := &op.state
	if percent < state.Progress || percent == state.Progress && step == state.Step && (message == "" || message == state.Message) {
		w.mu.Unlock()
		return
	}
	state.Step, state.Progress = step, percent
	if message != "" {
		state.Message = message
	}
	current := *state
	w.mu.Unlock()
	value := float64(current.Progress)
	_, _ = w.host.UpdateOperation(ctx, sidecar.OperationUpdateRequest{
		OperationID:       current.OperationID,
		OperationProgress: sidecar.OperationProgress{Step: string(current.Step), Progress: &value, Message: current.Message},
	})
}

func (w *Workflow) finish(ctx context.Context, id string, err error) error {
	status, message := finishStatus(err)
	req := sidecar.OperationFinishRequest{OperationID: id, Status: status, Message: message}
	if status == "error" {
		req.Error = err.Error()
	}
	_, finishErr := w.host.FinishOperation(ctx, req)
	if finishErr != nil {
		return fmt.Errorf("finish host operation: %w", finishErr)
	}
	return nil
}

func finishStatus(err error) (status, message string) {
	switch {
	case err == nil:
		return "done", "Golden Gate operation complete"
	case errors.Is(err, context.Canceled):
		return "canceled", "Golden Gate operation canceled"
	default:
		return "error", "Golden Gate operation failed"
	}
}

// A locally canceled RPC cannot interrupt work the host already started.
func hostWork[T interface{}](ctx context.Context, w *Workflow, op *operation, work func(context.Context) (T, error)) (T, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, err
	}
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(canceled)
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_, _ = w.host.CancelOperation(cleanup, sidecar.OperationIDRequest{OperationID: op.state.OperationID})
	})
	result, err := work(context.WithoutCancel(ctx))
	if !stop() {
		<-canceled
	}
	return result, err
}
