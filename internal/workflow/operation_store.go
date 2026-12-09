package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

const operationSchemaVersion = 1
const retainedOperations = 32

var operationIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var reservedOperationID = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$`)
var errWriterBusy = errors.New("a Golden Gate operation already owns the plugin data directory")

func validateOperationID(id string) error {
	base, _, _ := strings.Cut(id, ".")
	if !operationIDPattern.MatchString(id) || !filepath.IsLocal(id) || strings.HasSuffix(id, ".") || reservedOperationID.MatchString(base) {
		return invalidArguments(fmt.Errorf("invalid operationId %q", id))
	}
	return nil
}

func notFoundOperation(id string) error {
	return &sidecar.RPCError{Code: -32004, Message: fmt.Sprintf("GG_OPERATION_NOT_FOUND: operation %q not found", id)}
}

type operationRecord struct {
	operationState
	SchemaVersion int `json:"schemaVersion"`
}

type operationStore struct{ dir string }

func newOperationStore(dataDir string) (operationStore, error) {
	if dataDir == "" {
		return operationStore{}, errors.New("the host did not provide the Golden Gate plugin data directory")
	}
	dir, err := filepath.Abs(filepath.Join(dataDir, "operations"))
	return operationStore{dir}, err
}

func (store operationStore) lock() (*os.File, error) {
	path := filepath.Join(store.dir, ".writer.lock")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("operation writer lock must be a regular file: %s", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("open operation writer lock: %w", err)
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	return acquireOperationWriter(lock, err, path)
}

func acquireOperationWriter(lock *os.File, err error, path string) (*os.File, error) {
	if err != nil {
		return nil, fmt.Errorf("open operation writer lock: %w", err)
	}
	if err := lockOperationWriter(lock); err != nil {
		lock.Close()
		if errors.Is(err, errWriterBusy) {
			return nil, err
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return lock, nil
}

func (store operationStore) entries() ([]os.DirEntry, error) {
	entries, err := os.ReadDir(store.dir)
	if !errors.Is(err, os.ErrNotExist) {
		return entries, err
	}
	// Windows can report the same error when a parent component is a regular file.
	for dir := store.dir; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		switch {
		case err == nil && !info.IsDir():
			return nil, fmt.Errorf("operation store path is not a directory: %s", dir)
		case err == nil && dir == store.dir:
			return os.ReadDir(store.dir)
		case err == nil:
			return nil, nil
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		case filepath.Dir(dir) == dir:
			return nil, nil
		}
	}
}

func (store operationStore) find(id string) (string, error) {
	entries, err := store.entries()
	if err != nil {
		return "", err
	}
	var found string
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), id+".json") {
			if found != "" {
				return "", fmt.Errorf("conflicting operation snapshots %s and %s", found, filepath.Join(store.dir, entry.Name()))
			}
			found = filepath.Join(store.dir, entry.Name())
		}
	}
	return found, nil
}

func readOperationRecord(path string) (operationRecord, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return operationRecord{}, err
	}
	if !info.Mode().IsRegular() {
		return operationRecord{}, fmt.Errorf("operation snapshot must be a regular file: %s", path)
	}
	raw, err := readOperationFile(path)
	if err != nil {
		return operationRecord{}, err
	}
	var record operationRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return operationRecord{}, &invalidSnapshot{fmt.Errorf("decode operation snapshot %s: %w", path, err)}
	}
	if record.SchemaVersion != operationSchemaVersion {
		return operationRecord{}, &invalidSnapshot{fmt.Errorf("unsupported operation snapshot schema %d in %s", record.SchemaVersion, path)}
	}
	if validateOperationID(record.OperationID) != nil || record.OperationID+".json" != filepath.Base(path) {
		return operationRecord{}, &invalidSnapshot{fmt.Errorf("operation ID does not match the snapshot file name: %s", path)}
	}
	switch record.Status {
	case "running", "canceling", "done", "error", "canceled", "interrupted":
	default:
		return operationRecord{}, &invalidSnapshot{fmt.Errorf("invalid operation status %q in %s", record.Status, path)}
	}
	return record, nil
}

func (store operationStore) read(id string) (operationRecord, error) {
	path, err := store.find(id)
	if err != nil {
		return operationRecord{}, err
	}
	if path == "" {
		return operationRecord{}, notFoundOperation(id)
	}
	record, err := readOperationRecord(path)
	if errors.Is(err, os.ErrNotExist) {
		return operationRecord{}, notFoundOperation(id)
	}
	return record, err
}

func (store operationStore) publish(record operationRecord) error {
	path := filepath.Join(store.dir, record.OperationID+".json")
	if err := store.replace(path, record); err != nil {
		return fmt.Errorf("publish operation snapshot %s: %w", path, err)
	}
	return nil
}

func (store operationStore) replace(path string, record operationRecord) (err error) {
	file, err := os.CreateTemp(store.dir, ".op-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(file.Name()))
		}
	}()
	err = json.NewEncoder(file).Encode(record)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return replaceOperationFile(file.Name(), path)
}

func (store operationStore) externalOperation(id string) (operationState, error) {
	record, err := store.read(id)
	if err != nil || !record.inProgress() {
		return record.operationState, err
	}
	lock, err := store.lock()
	if err != nil && !errors.Is(err, errWriterBusy) {
		return operationState{}, err
	}
	if lock != nil {
		defer lock.Close()
	}
	// The previous writer could have published a terminal snapshot before releasing its lock.
	record, err = store.read(id)
	if err != nil {
		return operationState{}, err
	}
	if lock == nil && record.inProgress() {
		record.ElapsedSeconds = int64(time.Since(record.StartedAt) / time.Second)
	}
	if lock != nil && record.inProgress() {
		record.interruptOrphan()
		if err := store.publish(record); err != nil {
			return operationState{}, err
		}
		if err := store.prune(record.OperationID); err != nil {
			log.Printf("prune Golden Gate operation history: %v", err)
		}
	}
	record.Cancelable = false
	return record.operationState, nil
}

func (store operationStore) recoverOrphans() error {
	entries, err := store.entries()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		record, err := readOperationRecord(filepath.Join(store.dir, entry.Name()))
		if err != nil {
			var invalid *invalidSnapshot
			if errors.As(err, &invalid) {
				continue
			}
			return err
		}
		if record.inProgress() {
			record.interruptOrphan()
			if err := store.publish(record); err != nil {
				return err
			}
		}
	}
	return nil
}

func (record *operationRecord) interruptOrphan() {
	record.Status = "interrupted"
	record.Cancelable = false
	record.UpdatedAt = time.Now().UTC()
	record.Error = "operation process exited"
	record.Message = "The operation process exited before recording a final result. Check the VM list and target directory, then retry from the Golden Gate panel or run reims-goldengate.exe " + record.Mode + " in a terminal."
}

func (store operationStore) prune(keepID string) error {
	entries, err := store.entries()
	if err != nil {
		return err
	}
	var terminal []operationRecord
	var cleanup []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		record, err := readOperationRecord(filepath.Join(store.dir, entry.Name()))
		var invalid *invalidSnapshot
		if err != nil && !errors.As(err, &invalid) {
			cleanup = append(cleanup, err)
		}
		if err == nil && !record.inProgress() && record.OperationID != keepID {
			terminal = append(terminal, record)
		}
	}
	slices.SortFunc(terminal, func(a, b operationRecord) int {
		if order := b.UpdatedAt.Compare(a.UpdatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.OperationID, b.OperationID)
	})
	for _, record := range terminal[min(len(terminal), retainedOperations-1):] {
		if err := os.Remove(filepath.Join(store.dir, record.OperationID+".json")); err != nil {
			cleanup = append(cleanup, err)
		}
	}
	return errors.Join(cleanup...)
}

type invalidSnapshot struct{ error }
