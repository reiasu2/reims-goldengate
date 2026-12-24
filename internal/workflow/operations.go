package workflow

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

type Workflow struct {
	dataDir       func() string
	resolve       func(string) (reimsenv.Runtime, error)
	manifest      func(string) (goldengate.Manifest, error)
	validateBuild func(goldengate.BuildOptions) error
	assemble      func(context.Context, reimsenv.DonorSSH, string, string, func(string)) error
	pick          func(context.Context, reimsenv.PickRequest) (reimsenv.PickResult, error)

	mu            sync.Mutex
	starting      chan struct{}
	active        *operation
	recent        *operation
	storageFailed map[string]*operation
	closed        bool
}

func New(dataDir func() string) *Workflow {
	return &Workflow{
		dataDir: dataDir, resolve: reimsenv.Resolve, manifest: goldengate.ManifestForBuild,
		validateBuild: goldengate.ValidateBuildOptions, assemble: assembleOverSSH, pick: reimsenv.PickPath,
	}
}

type StepTiming struct {
	Step            goldengate.BuildStep `json:"step"`
	Label           string               `json:"label"`
	DurationSeconds int64                `json:"durationSeconds"`
}

type operationState struct {
	Substep        string                        `json:"substep,omitempty"`
	ElapsedSeconds int64                         `json:"elapsedSeconds,omitempty"`
	Timings        []StepTiming                  `json:"timings,omitempty"`
	OperationID    string                        `json:"operationId"`
	Mode           string                        `json:"mode"`
	VMName         string                        `json:"vmName"`
	TargetBuild    string                        `json:"targetBuild,omitempty"`
	Status         string                        `json:"status"`
	Step           goldengate.BuildStep          `json:"step"`
	Progress       int                           `json:"progress"`
	Message        string                        `json:"message"`
	Cancelable     bool                          `json:"cancelable"`
	Error          string                        `json:"error"`
	ErrorDetail    string                        `json:"errorDetail"`
	FinalBinder    *goldengate.FinalBinderRecord `json:"finalBinder,omitempty"`
	ToolProvenance *goldengate.ToolProvenance    `json:"toolProvenance,omitempty"`
	Result         *goldengate.BuildResult       `json:"result"`
	PID            int                           `json:"pid"`
	StartedAt      time.Time                     `json:"startedAt"`
	UpdatedAt      time.Time                     `json:"updatedAt"`
}

func (state operationState) inProgress() bool {
	return state.Status == "running" || state.Status == "canceling"
}

type operation struct {
	id           string
	store        operationStore
	ctx          context.Context
	cancel       context.CancelCauseFunc
	stopWatching func() bool
	done         chan struct{}

	mu            sync.Mutex
	record        operationRecord
	stepStartedAt time.Time
	storageErr    error
	dirty         bool
}

type OperationResult struct {
	OperationID string         `json:"operationId"`
	Status      string         `json:"status"`
	Operation   operationState `json:"operation"`
	op          *operation
}

func operationEnvelope(state operationState) OperationResult {
	return OperationResult{OperationID: state.OperationID, Status: state.Status, Operation: state}
}

// Wait completes a start receipt in the calling process.
func (result OperationResult) Wait() (OperationResult, error) {
	if result.op == nil {
		return result, nil
	}
	<-result.op.done
	state, storageErr := result.op.snapshot()
	final := operationEnvelope(state)
	if storageErr != nil {
		return final, storageErr
	}
	if state.Status != "done" {
		message := fmt.Sprintf("Golden Gate operation %q %s: %s", state.OperationID, state.Status, state.Message)
		if state.ErrorDetail != "" {
			message += " (" + state.ErrorDetail + ")"
		}
		return final, &sidecar.RPCError{Code: -32000, Message: message}
	}
	return final, nil
}

type cancelResult struct {
	OK          bool   `json:"ok"`
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
}

func (w *Workflow) localOperation(id string) *operation {
	w.mu.Lock()
	defer w.mu.Unlock()
	if id == "" {
		return w.active
	}
	if w.active != nil && strings.EqualFold(w.active.id, id) {
		return w.active
	}
	if w.recent != nil && strings.EqualFold(w.recent.id, id) {
		return w.recent
	}
	return w.storageFailed[strings.ToLower(id)]
}

func (op *operation) snapshot() (operationState, error) {
	op.mu.Lock()
	defer op.mu.Unlock()
	state := op.record.operationState
	if state.inProgress() {
		state.ElapsedSeconds = int64(time.Since(state.StartedAt) / time.Second)
	}
	return state, op.storageErr
}

// LocalOperation reports a snapshot owned by this Workflow without reading the operation store.
func (w *Workflow) LocalOperation(id string) *operationState {
	if op := w.localOperation(id); op != nil {
		state, _ := op.snapshot()
		if id != "" || state.inProgress() {
			return &state
		}
	}
	return nil
}

func (w *Workflow) checkOperationStore(data string, store operationStore, explicitRoot string) error {
	root, _, locateErr := reimsenv.Locate(data, explicitRoot)
	if locateErr != nil {
		root = explicitRoot
		if root == "" {
			root = os.Getenv("REIMS_GO_DATA_ROOT")
		}
		if root != "" {
			var err error
			root, err = reimsenv.AbsolutePath(root)
			if err != nil {
				return err
			}
		}
	}
	return reimsenv.CheckPluginDataPath(data, store.dir, root)
}

func (w *Workflow) operationStatus(id string) (*operationState, error) {
	if id == "" {
		return w.LocalOperation(""), nil
	}
	if err := validateOperationID(id); err != nil {
		return nil, err
	}
	if op := w.localOperation(id); op != nil {
		state, err := op.snapshot()
		return &state, err
	}
	data := w.dataDir()
	store, err := newOperationStore(data)
	if err != nil {
		return nil, err
	}
	if err := w.checkOperationStore(data, store, ""); err != nil {
		return nil, err
	}
	state, err := store.externalOperation(id)
	return &state, err
}

func (w *Workflow) cancel(id string) (cancelResult, error) {
	if err := validateOperationID(id); err != nil {
		return cancelResult{}, err
	}
	if op := w.localOperation(id); op != nil {
		return op.requestStop(context.Canceled)
	}
	state, err := w.operationStatus(id)
	if err != nil {
		return cancelResult{}, err
	}
	if state.inProgress() {
		return cancelResult{}, errors.New("cancel from the Golden Gate panel that started the operation, or press Ctrl+C in the original terminal")
	}
	return cancelResult{}, errors.New("operation has already finished")
}

func (op *operation) requestStop(cause error) (cancelResult, error) {
	op.mu.Lock()
	defer op.mu.Unlock()
	switch op.record.Status {
	case "running":
		op.record.Status, op.record.Cancelable = "canceling", false
		if errors.Is(cause, sidecar.ErrShutdown) {
			op.record.Message = "The host is closing the sidecar. Cleaning up the Golden Gate operation"
			op.record.Error = sidecar.ErrShutdown.Error()
		} else {
			op.record.Message = "Canceling the Golden Gate operation"
		}
		err := op.publish()
		op.cancel(cause)
		return cancelResult{OK: true, OperationID: op.id, Status: "canceling"}, err
	case "canceled", "canceling":
		return cancelResult{OK: true, OperationID: op.id, Status: op.record.Status}, op.storageErr
	default:
		return cancelResult{}, errors.New("operation has already finished")
	}
}

func (w *Workflow) run(parent context.Context, mode string, args hardwareArgs,
	run func(context.Context, *operation) (goldengate.BuildResult, error),
) (OperationResult, error) {
	id := args.OperationID
	if id == "" {
		id = "op-" + rand.Text()
	} else if err := validateOperationID(id); err != nil {
		return OperationResult{}, err
	}
	w.mu.Lock()
	if w.closed || parent.Err() != nil {
		w.mu.Unlock()
		if cause := context.Cause(parent); cause != nil {
			return OperationResult{}, cause
		}
		return OperationResult{}, sidecar.ErrShutdown
	}
	if w.active != nil || w.starting != nil {
		w.mu.Unlock()
		return OperationResult{}, errWriterBusy
	}
	starting := make(chan struct{})
	w.starting = starting
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		if w.starting == starting {
			w.starting = nil
			close(starting)
		}
		w.mu.Unlock()
	}()

	data := w.dataDir()
	store, err := newOperationStore(data)
	if err != nil {
		return OperationResult{}, err
	}
	if err := w.checkOperationStore(data, store, args.DataRoot); err != nil {
		return OperationResult{}, err
	}
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		return OperationResult{}, err
	}
	writer, err := store.lock()
	if err != nil {
		return OperationResult{}, err
	}
	op, initial, err := beginOperation(parent, store, id, mode, args)
	if err != nil {
		writer.Close()
		return OperationResult{}, err
	}

	w.mu.Lock()
	w.active = op
	delete(w.storageFailed, strings.ToLower(id))
	closed := w.closed
	w.starting = nil
	close(starting)
	w.mu.Unlock()
	if closed {
		_, _ = op.requestStop(sidecar.ErrShutdown)
	}
	go func() {
		defer op.stopWatching()
		var result goldengate.BuildResult
		runErr := op.ctx.Err()
		if runErr == nil {
			result, runErr = run(op.ctx, op)
		}
		// Local callers can start again as soon as they observe the terminal snapshot.
		op.mu.Lock()
		defer op.mu.Unlock()
		if op.finishLocked(result, runErr) == nil {
			if err := store.prune(id); err != nil {
				log.Printf("prune Golden Gate operation history: %v", err)
			}
		}
		writer.Close()
		w.mu.Lock()
		w.active, w.recent = nil, op
		if op.storageErr != nil {
			if w.storageFailed == nil {
				w.storageFailed = make(map[string]*operation)
			}
			w.storageFailed[strings.ToLower(id)] = op
		}
		close(op.done)
		w.mu.Unlock()
	}()

	receipt := operationEnvelope(initial)
	receipt.op = op
	if args.Wait {
		return receipt.Wait()
	}
	return receipt, nil
}

func beginOperation(parent context.Context, store operationStore, id, mode string, args hardwareArgs) (*operation, operationState, error) {
	if err := goldengate.RecoverGeneratedInputs(filepath.Join(filepath.Dir(store.dir), "cache")); err != nil {
		log.Printf("recover Golden Gate generated staging: %v", err)
	}
	if err := store.recoverOrphans(); err != nil {
		return nil, operationState{}, fmt.Errorf("recover Golden Gate operations: %w", err)
	}
	if path, err := store.find(id); err != nil {
		return nil, operationState{}, err
	} else if path != "" {
		return nil, operationState{}, fmt.Errorf("operation ID %q already exists. Use operation-status operationId=%s to query it", id, id)
	}
	if cause := context.Cause(parent); cause != nil {
		return nil, operationState{}, cause
	}
	step := goldengate.StepPrepare
	if mode == "build" {
		step = goldengate.StepDownload
	}
	now := time.Now().UTC()
	state := operationState{
		OperationID: id, Mode: mode, VMName: args.Name, TargetBuild: args.TargetBuild, Status: "running", Step: step,
		Message: "Preparing Golden Gate " + mode, Cancelable: true,
		PID: os.Getpid(), StartedAt: now, UpdatedAt: now,
	}
	record := operationRecord{operationState: state, SchemaVersion: operationSchemaVersion}
	if err := store.publish(record); err != nil {
		return nil, operationState{}, err
	}
	// The worker must see cancellation only after its cause and canceling snapshot are set.
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(parent))
	op := &operation{id: id, store: store, ctx: ctx, cancel: cancel, done: make(chan struct{}), record: record, stepStartedAt: now}
	op.stopWatching = context.AfterFunc(parent, func() { _, _ = op.requestStop(context.Cause(parent)) })
	if cause := context.Cause(parent); cause != nil {
		_, _ = op.requestStop(cause)
	}
	return op, state, nil
}

func (op *operation) finishLocked(result goldengate.BuildResult, err error) error {
	state := &op.record.operationState
	state.Cancelable = false
	op.finishStep(time.Now())
	switch {
	case result.Name != "":
		state.Status, state.Step, state.Progress = "done", goldengate.StepComplete, 100
		state.Message, state.Result = "Golden Gate VM registered", &result
		if result.StartError != "" {
			state.Message = "Golden Gate VM registered, but failed to start"
		}
		state.Error, state.ErrorDetail, state.Substep = "", "", ""
	case op.storageErr != nil && !errors.Is(context.Cause(op.ctx), sidecar.ErrShutdown) && !errors.Is(context.Cause(op.ctx), context.Canceled):
		state.Status, state.Message = "error", "Golden Gate operation stopped because a snapshot could not be saved"
		state.Error = op.storageErr.Error()
	case errors.Is(context.Cause(op.ctx), sidecar.ErrShutdown):
		state.Status, state.Error = "interrupted", sidecar.ErrShutdown.Error()
		state.Message = "The host closed the sidecar. Check the VM list, then retry from the Golden Gate panel or run reims-goldengate.exe " + state.Mode + " in a terminal."
	case op.ctx.Err() != nil:
		state.Status, state.Message = "canceled", "Golden Gate operation canceled"
	default:
		state.Status, state.Message = "error", "Golden Gate operation failed"
		if err != nil {
			state.Error = err.Error()
		}
	}
	if err != nil && state.Status != "done" {
		state.ErrorDetail = err.Error()
	}
	publishErr := op.publish()
	op.cancel(context.Canceled)
	return publishErr
}

func (op *operation) publish() error {
	op.record.UpdatedAt = time.Now().UTC()
	op.record.ElapsedSeconds = int64(op.record.UpdatedAt.Sub(op.record.StartedAt) / time.Second)
	if err := op.store.publish(op.record); err != nil {
		message := fmt.Errorf("operation %q could not save status %s: %w", op.id, op.record.Status, err)
		if result := op.record.Result; result != nil {
			message = fmt.Errorf("%w. VM %q was registered in %s", message, result.Name, result.Dir)
			if result.StartError != "" {
				message = fmt.Errorf("%w. Start failed: %s", message, result.StartError)
			}
		}
		op.storageErr = errors.Join(op.storageErr, message)
		log.Print(message)
		return op.storageErr
	}
	op.dirty = false
	return nil
}

func (w *Workflow) progress(op *operation, step goldengate.BuildStep, percent int, message string) {
	w.updateProgress(op, step, percent, message, "")
}

func (op *operation) finishStep(now time.Time) {
	state := &op.record.operationState
	label := state.Message
	switch state.Step {
	case goldengate.StepDownload:
		label = "Prepare inputs"
	case goldengate.StepPrepare:
		label = "Donor session & stage-kit"
		if state.Mode == "import" {
			label = "Prepare and register imported VM"
		}
	case goldengate.StepAssemble:
		label = "Assemble macOS 27 disk"
	case goldengate.StepUpload:
		label = "Finalize and register VM"
	}
	state.Timings = append(state.Timings, StepTiming{state.Step, label, int64(now.Sub(op.stepStartedAt) / time.Second)})
	op.stepStartedAt = now
}

func (w *Workflow) updateProgress(op *operation, step goldengate.BuildStep, percent int, message, substep string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	state := &op.record.operationState
	if state.Status != "running" || op.storageErr != nil {
		return
	}
	// Bridge and SSH updates can arrive independently during the same phase.
	if substep != "" && percent < state.Progress {
		return
	}
	stepChanged := step != state.Step
	if stepChanged {
		op.finishStep(time.Now())
		state.Substep = ""
	}
	substepChanged := substep != "" && substep != state.Substep
	if substepChanged {
		state.Substep = substep
	}
	percent = max(state.Progress, clampPercent(percent))
	changed := stepChanged || substepChanged || percent != state.Progress || message != "" && message != state.Message
	state.Step, state.Progress = step, percent
	if message != "" {
		state.Message = message
	}
	op.dirty = op.dirty || changed
	if stepChanged || op.dirty && time.Since(state.UpdatedAt) >= time.Second {
		if err := op.publish(); err != nil {
			state.Status, state.Cancelable = "canceling", false
			op.cancel(err)
		}
	}
}

func (w *Workflow) Close() {
	w.mu.Lock()
	w.closed = true
	starting := w.starting
	w.mu.Unlock()
	if starting != nil {
		<-starting
	}
	if op := w.localOperation(""); op != nil {
		_, _ = op.requestStop(sidecar.ErrShutdown)
		<-op.done
	}
}
