package workflow

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

func TestOperationWaitAndLifecycle(t *testing.T) {
	for _, scenario := range []string{"commit", "start-failed", "worker-error", "cancel", "shutdown", "cancel-before-shutdown", "commit-during-shutdown"} {
		t.Run(scenario, func(t *testing.T) {
			data := t.TempDir()
			w := New(func() string { return data })
			other := New(func() string { return data })
			t.Cleanup(w.Close)
			type invocation struct {
				result OperationResult
				err    error
			}
			reply := make(chan invocation, 1)
			ready := make(chan struct{})
			finish := make(chan struct{})
			go func() {
				result, err := w.run(t.Context(), "import", hardwareArgs{OperationID: "Job-42", Name: "VM", Wait: true},
					func(ctx context.Context, op *operation) (goldengate.BuildResult, error) {
						w.progress(op, goldengate.StepAssemble, 71, "working")
						w.progress(op, goldengate.StepAssemble, 17, "lower percentage")
						close(ready)
						select {
						case <-ctx.Done():
							if scenario == "commit-during-shutdown" {
								return goldengate.BuildResult{Name: "VM", Dir: "target", StartError: "startup was interrupted"}, ctx.Err()
							}
							return goldengate.BuildResult{}, ctx.Err()
						case <-finish:
							if scenario == "worker-error" {
								return goldengate.BuildResult{}, errors.New("fixture failure")
							}
							result := goldengate.BuildResult{Name: "VM", Dir: "target"}
							if scenario == "start-failed" {
								result.StartError = "failed to start the fixture"
							}
							return result, nil
						}
					})
				reply <- invocation{result, err}
			}()
			select {
			case <-ready:
			case early := <-reply:
				t.Fatalf("worker did not start: %+v", early)
			case <-time.After(10 * time.Second):
				t.Fatal("worker did not start")
			}

			if state, err := other.operationStatus("job-42"); err != nil || state.Status != "running" || state.Cancelable ||
				state.Progress != 71 || state.Step != goldengate.StepAssemble || state.PID != os.Getpid() || state.StartedAt.IsZero() {
				t.Fatalf("external active snapshot: %+v, %v", state, err)
			}
			if state, err := other.operationStatus(""); err != nil || state != nil {
				t.Fatalf("empty-ID lookup returned external work: %+v, %v", state, err)
			}
			if _, err := other.cancel("job-42"); err == nil || !strings.Contains(err.Error(), "original terminal") {
				t.Fatalf("external cancel: %v", err)
			}
			select {
			case early := <-reply:
				t.Fatalf("wait returned before completion: %+v", early)
			default:
			}

			expected := "done"
			switch scenario {
			case "cancel", "cancel-before-shutdown":
				if state, err := w.cancel("job-42"); err != nil || state.Status != "canceling" {
					t.Fatalf("local cancel: %+v, %v", state, err)
				}
				if scenario == "cancel-before-shutdown" {
					w.Close()
				}
				expected = "canceled"
			case "shutdown", "commit-during-shutdown":
				w.Close()
				if scenario == "shutdown" {
					expected = "interrupted"
				}
			default:
				close(finish)
				if scenario == "worker-error" {
					expected = "error"
				}
			}
			select {
			case got := <-reply:
				if got.result.OperationID != "Job-42" || got.result.Status != expected || (got.err == nil) != (expected == "done") {
					t.Fatalf("terminal wait: %+v", got)
				}
				if got.err != nil {
					if rpc, ok := errors.AsType[*sidecar.RPCError](got.err); !ok || rpc.Code != -32000 ||
						!strings.Contains(rpc.Message, "Job-42") || !strings.Contains(rpc.Message, expected) {
						t.Fatalf("wait error: %v", got.err)
					}
				}
			case <-time.After(10 * time.Second):
				t.Fatal("wait hung after completion")
			}

			state, err := other.operationStatus("JOB-42")
			if err != nil || state.Status != expected || state.OperationID != "Job-42" || state.Cancelable || state.UpdatedAt.Before(state.StartedAt) {
				t.Fatalf("external terminal snapshot: %+v, %v", state, err)
			}
			if expected == "done" {
				if state.Result == nil || state.Progress != 100 || state.Step != goldengate.StepComplete {
					t.Fatalf("registration not preserved: %+v", state)
				}
				if scenario == "start-failed" || scenario == "commit-during-shutdown" {
					if state.Result.StartError == "" || !strings.Contains(state.Message, "failed to start") {
						t.Fatalf("automatic start failure: %+v", state)
					}
				}
			}
			if expected == "interrupted" && (!strings.Contains(state.Message, "reims-goldengate.exe import") || state.Error != sidecar.ErrShutdown.Error()) {
				t.Fatalf("shutdown diagnostics: %+v", state)
			}
			if state := w.LocalOperation(""); state != nil {
				t.Fatalf("terminal operation leaked into active state: %+v", state)
			}
		})
	}
}

func TestOperationIDsAndStorageErrors(t *testing.T) {
	data := t.TempDir()
	w := New(func() string { return data })
	for _, id := range []string{"..", " bad", "name.", "C:drive", "foo/bar", `foo\bar`, "NUL", "Lpt8.exe", "é", strings.Repeat("a", 65)} {
		raw, err := json.Marshal(map[string]string{"operationId": id, "name": "VM", "diskPath": "disk", "efiDir": "EFI"})
		if err != nil {
			t.Fatal(err)
		}
		for _, command := range []string{"import", "operation-status", "cancel"} {
			_, err := w.Invoke(t.Context(), command, raw)
			if rpc, ok := errors.AsType[*sidecar.RPCError](err); !ok || rpc.Code != -32602 {
				t.Errorf("%s %q: %v", command, id, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(data, "operations")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid IDs touched the store: %v", err)
	}
	for _, command := range []string{"operation-status", "cancel"} {
		_, err := w.Invoke(t.Context(), command, json.RawMessage(`{"operationId":"no-such-id"}`))
		if rpc, ok := errors.AsType[*sidecar.RPCError](err); !ok || rpc.Code != -32004 ||
			rpc.Message != `GG_OPERATION_NOT_FOUND: operation "no-such-id" not found` {
			t.Fatalf("missing %s: %v", command, err)
		}
	}
	for _, tc := range []struct{ id, raw, want string }{
		{"broken", "{", "decode operation snapshot"},
		{"future", `{"schemaVersion":2,"operationId":"future","status":"done"}`, "unsupported operation snapshot schema"},
		{"wrong", `{"schemaVersion":1,"operationId":"other","status":"done"}`, "does not match"},
		{"bad-status", `{"schemaVersion":1,"operationId":"bad-status","status":"unknown"}`, "invalid operation status"},
	} {
		put(t, filepath.Join(data, "operations", tc.id+".json"), tc.raw)
		for _, command := range []string{"operation-status", "cancel"} {
			_, err := w.Invoke(t.Context(), command, json.RawMessage(fmt.Sprintf(`{"operationId":%q}`, tc.id)))
			if rpc, ok := errors.AsType[*sidecar.RPCError](err); err == nil || ok && rpc.Code == -32004 || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s %s: %v", command, tc.id, err)
			}
		}
	}
	worker := func(context.Context, *operation) (goldengate.BuildResult, error) {
		return goldengate.BuildResult{Name: "VM"}, nil
	}
	receipt, err := w.run(t.Context(), "import", hardwareArgs{Name: "VM", OperationID: "First", Wait: true}, worker)
	if err != nil || receipt.Status != "done" {
		t.Fatalf("operation in a store with unreadable schemas: %+v, %v", receipt, err)
	}
	duplicate, err := w.run(t.Context(), "import", hardwareArgs{Name: "VM", OperationID: "first"}, worker)
	if err == nil || duplicate.OperationID != "" || !strings.Contains(err.Error(), "operation-status operationId=first") {
		t.Fatalf("case-insensitive duplicate was accepted: %+v, %v", duplicate, err)
	}
	if _, err := w.Invoke(t.Context(), "import", json.RawMessage(`{"name":"VM","diskPath":"disk","efiDir":"EFI","wait":"maybe"}`)); err == nil {
		t.Fatal("invalid wait argument was accepted")
	}
	raw := json.RawMessage(`{"name":"VM","diskPath":"disk","efiDir":"EFI","operationId":"wait-true","wait":true}`)
	result, err := w.Invoke(t.Context(), "import", raw)
	if rpc, ok := errors.AsType[*sidecar.RPCError](err); !ok || rpc.Code != -32000 ||
		result.(OperationResult).Status != "error" {
		t.Fatalf("boolean wait=true: %+v, %v", result, err)
	}
}

func TestOperationInitialPublishFailure(t *testing.T) {
	store := operationStore{dir: filepath.Join(t.TempDir(), "unavailable")}
	op, initial, err := beginOperation(t.Context(), store, "new-op", "import", hardwareArgs{Name: "VM"})
	if err == nil || !strings.Contains(err.Error(), "publish operation snapshot") || op != nil || initial.OperationID != "" {
		t.Fatalf("start accepted without an initial snapshot: %+v, %+v, %v", op, initial, err)
	}
}

func TestOperationProcess(t *testing.T) {
	role := os.Getenv("GG_TEST_OPERATION_PROCESS")
	if role == "" {
		return
	}
	w := New(func() string { return os.Getenv("GG_TEST_OPERATION_DIR") })
	id := os.Getenv("GG_TEST_OPERATION_ID")
	ready := make(chan struct{})
	receipt, err := w.run(t.Context(), "import", hardwareArgs{Name: "VM", OperationID: id},
		func(ctx context.Context, op *operation) (goldengate.BuildResult, error) {
			if role == "owner" {
				w.progress(op, goldengate.StepAssemble, 64, "owner ready")
				close(ready)
				<-ctx.Done()
				return goldengate.BuildResult{}, ctx.Err()
			}
			return goldengate.BuildResult{Name: "VM"}, nil
		})
	if err != nil {
		fmt.Fprintln(os.Stdout, err)
		os.Exit(3)
	}
	if role == "owner" {
		<-ready
		fmt.Fprintln(os.Stdout, receipt.OperationID)
		_, _ = bufio.NewReader(os.Stdin).ReadByte()
		w.Close()
	} else if _, err := receipt.Wait(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(4)
	}
	os.Exit(0)
}

func operationProcess(t *testing.T, role, data, id string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestOperationProcess$")
	cmd.Env = append(os.Environ(), "GG_TEST_OPERATION_PROCESS="+role, "GG_TEST_OPERATION_DIR="+data, "GG_TEST_OPERATION_ID="+id)
	return cmd
}

func TestCrossProcessWriterAndCrashRecovery(t *testing.T) {
	for _, readFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("read-first=%t", readFirst), func(t *testing.T) {
			data := t.TempDir()
			owner := operationProcess(t, "owner", data, "Owner")
			stdout, err := owner.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			input, err := owner.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			owner.Stderr = os.Stderr
			if err := owner.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = owner.Process.Kill()
				_ = owner.Wait()
			}()
			started := make(chan string, 1)
			go func() {
				line, _ := bufio.NewReader(stdout).ReadString('\n')
				started <- strings.TrimSpace(line)
			}()
			select {
			case line := <-started:
				if line != "Owner" {
					t.Fatalf("owner failed to start: %q", line)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("owner did not start")
			}

			for id, want := range map[string]string{"Owner": "already owns", "owner": "already owns", "Other": "already owns", "aux": "invalid operationId"} {
				raw, err := operationProcess(t, "contender", data, id).CombinedOutput()
				if err == nil || !strings.Contains(string(raw), want) {
					t.Fatalf("contender %q: %v, %s", id, err, raw)
				}
			}
			reader := New(func() string { return data })
			before, err := reader.operationStatus("owner")
			if err != nil || before.Status != "running" || before.Cancelable || before.Progress != 64 || before.PID != owner.Process.Pid {
				t.Fatalf("live operation read: %+v, %v", before, err)
			}
			if err := owner.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := owner.Wait(); err == nil {
				t.Fatal("forced termination returned success")
			}

			assertInterrupted := func() {
				t.Helper()
				state, err := reader.operationStatus("OWNER")
				if err != nil || state.Status != "interrupted" || state.Progress != 64 || state.PID != before.PID ||
					state.StartedAt != before.StartedAt || !strings.Contains(state.Message, "target directory") {
					t.Fatalf("recovered operation: %+v, %v", state, err)
				}
				again, err := reader.operationStatus("Owner")
				if err != nil || !reflect.DeepEqual(again, state) {
					t.Fatalf("repeated recovery changed the record: %+v, %v", again, err)
				}
			}
			if readFirst {
				assertInterrupted()
			}
			if raw, err := operationProcess(t, "contender", data, "Next").CombinedOutput(); err != nil {
				t.Fatalf("start after owner crash: %v, %s", err, raw)
			}
			if !readFirst {
				store, _ := newOperationStore(data)
				if old, err := store.read("Owner"); err != nil || old.Status != "interrupted" {
					t.Fatalf("new writer did not recover the old snapshot before starting: %+v, %v", old, err)
				}
				assertInterrupted()
			}
			if raw, err := operationProcess(t, "contender", data, "owner").CombinedOutput(); err == nil || !strings.Contains(string(raw), "already exists") {
				t.Fatalf("reused crashed operation ID: %v, %s", err, raw)
			}
		})
	}
}

func TestOperationRetentionAndAtomicReads(t *testing.T) {
	data := t.TempDir()
	store, _ := newOperationStore(data)
	if err := os.Mkdir(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writer, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	now := time.Now().UTC()
	for i := 0; i < 33; i++ {
		record := operationRecord{
			operationState: operationState{
				OperationID: fmt.Sprintf("job-%02d", i), Status: "done", StartedAt: now, UpdatedAt: now.Add(time.Duration(i/2) * time.Second),
			},
			SchemaVersion: operationSchemaVersion,
		}
		if err := store.publish(record); err != nil {
			t.Fatal(err)
		}
	}
	for file, contents := range map[string]string{
		"foreign.txt": "untouched", ".op-foreign.tmp": "untouched", "corrupt.json": "invalid JSON",
		"future.json": `{"schemaVersion":2,"operationId":"future","status":"done"}`,
		"active.json": `{"schemaVersion":1,"operationId":"active","status":"running"}`,
	} {
		put(t, filepath.Join(store.dir, file), contents)
	}
	if err := store.prune("job-32"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.dir, "job-01.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oldest record with the later ID was retained: %v", err)
	}
	for _, name := range []string{"job-00.json", "job-32.json", "active.json", "corrupt.json", "future.json", "foreign.txt", ".op-foreign.tmp"} {
		if _, err := os.Stat(filepath.Join(store.dir, name)); err != nil {
			t.Fatalf("pruned %s: %v", name, err)
		}
	}
	record, err := store.read("job-32")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.dir, "job-32.json")
	var readers sync.WaitGroup
	stop := make(chan struct{})
	for range 3 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				state, err := readOperationRecord(path)
				if err != nil || state.OperationID != "job-32" ||
					!(state.Message == "" || state.Message == strings.Repeat("a", 5000) || state.Message == strings.Repeat("b", 5000)) {
					t.Errorf("partial or unreadable snapshot: id %q, message bytes %d, error %v", state.OperationID, len(state.Message), err)
					return
				}
				time.Sleep(2 * time.Millisecond)
			}
		})
	}
	for i := range 12 {
		record.Message = strings.Repeat([]string{"a", "b"}[i%2], 5000)
		if err := store.publish(record); err != nil {
			t.Error(err)
			break
		}
	}
	close(stop)
	readers.Wait()
}
