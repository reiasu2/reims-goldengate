package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

func lockSnapshotReplacement(t *testing.T, path string) *os.File {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(handle), path)
}

func TestWindowsSnapshotReplacementRetries(t *testing.T) {
	store, _ := newOperationStore(t.TempDir())
	if err := os.Mkdir(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writer, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	record := operationRecord{operationState: operationState{OperationID: "job", Status: "running"}, SchemaVersion: operationSchemaVersion}
	if err := store.publish(record); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.dir, "job.json")
	held := lockSnapshotReplacement(t, path)
	record.Status = "done"
	if err := store.publish(record); err == nil || !strings.Contains(err.Error(), path) {
		held.Close()
		t.Fatalf("replacement with a held handle: %v", err)
	}
	previous, err := store.read("job")
	if err != nil || previous.Status != "running" {
		held.Close()
		t.Fatalf("failed write replaced the previous snapshot: %+v, %v", previous, err)
	}
	if files, err := filepath.Glob(filepath.Join(store.dir, ".op-*.tmp")); err != nil || len(files) > 0 {
		held.Close()
		t.Fatalf("failed write left temporary files: %v, %v", files, err)
	}
	released := make(chan error, 1)
	go func() {
		time.Sleep(25 * time.Millisecond)
		released <- held.Close()
	}()
	if err := errors.Join(store.publish(record), <-released); err != nil {
		t.Fatalf("replacement after short sharing violation: %v", err)
	}
	if current, err := store.read("job"); err != nil || current.Status != "done" {
		t.Fatalf("new snapshot: %+v, %v", current, err)
	}
}

func TestWindowsTerminalPublishFailurePreservesRegistration(t *testing.T) {
	data := t.TempDir()
	w := New(func() string { return data })
	finish := make(chan struct{})
	receipt, err := w.run(t.Context(), "import", hardwareArgs{OperationID: "locked", Name: "VM"},
		func(ctx context.Context, _ *operation) (goldengate.BuildResult, error) {
			select {
			case <-ctx.Done():
				return goldengate.BuildResult{}, ctx.Err()
			case <-finish:
				return goldengate.BuildResult{Name: "VM", Dir: "target", StartError: "failed to boot"}, nil
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	path := filepath.Join(data, "operations", "locked.json")
	held := lockSnapshotReplacement(t, path)
	defer held.Close()
	close(finish)
	final, err := receipt.Wait()
	if err == nil || !strings.Contains(err.Error(), `VM "VM" was registered in target`) ||
		final.Status != "done" || final.Operation.Result == nil || final.Operation.Result.StartError != "failed to boot" {
		t.Fatalf("terminal storage failure lost the registration: %+v, %v", final, err)
	}
	if state, err := w.operationStatus("locked"); err == nil || state == nil || state.Status != "done" {
		t.Fatalf("in-memory query lost the storage failure: %+v, %v", state, err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	other := New(func() string { return data })
	if state, err := other.operationStatus("locked"); err != nil || state.Status != "interrupted" {
		t.Fatalf("terminal failure did not release writer lock: %+v, %v", state, err)
	}
}
