package reimsenv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	openCoreImage  = "opencore.qcow2"
	openCoreBackup = ".reims-go-custom-opencore.backup.qcow2"
	openCoreEFI    = ".reims-go-efi"
)

const customOpenCoreFile = ".reims-go-custom-opencore.json"
const vmOperationLock = ".reims-go-vm-operation.lock"

type CustomOpenCoreMeta struct {
	Schema           int    `json:"schema"`
	Locked           bool   `json:"locked_opencore"`
	Kind             string `json:"kind"`
	Build            string `json:"build,omitempty"`
	CreatedAt        string `json:"created_at,omitempty"`
	Injected         bool   `json:"reims_kexts_injected"`
	RuntimeCommit    string `json:"runtime_commit,omitempty"`
	Donor            string `json:"donor_vm,omitempty"`
	IPSW             string `json:"source_ipsw,omitempty"`
	OpenCoreSHA256   string `json:"opencore_sha256,omitempty"`
	EFITreeSHA256    string `json:"efiTreeSHA256,omitempty"`
	BackupFile       string `json:"backup_file,omitempty"`
	FixedDisplayMode bool   `json:"fixedDisplayMode,omitempty"`
	ShowBootMenu     *bool  `json:"showBootMenu,omitempty"`
	record           map[string]json.RawMessage
}

func (meta CustomOpenCoreMeta) IsGoldenGate() bool {
	return meta.Locked && strings.HasPrefix(meta.Kind, "goldengate-")
}

func (vm VM) LockMeta() (CustomOpenCoreMeta, error) {
	var meta CustomOpenCoreMeta
	file := filepath.Join(vm.Dir, customOpenCoreFile)
	raw, err := readVMMetadata(file)
	if err != nil {
		return meta, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return meta, fmt.Errorf("invalid OpenCore metadata for %s", vm.Name)
	}
	keys := make(map[string]string)
	record := make(map[string]json.RawMessage)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return meta, err
		}
		original := key.(string)
		name := strings.ToLower(original)
		if _, duplicate := keys[name]; duplicate {
			return meta, fmt.Errorf("duplicate OpenCore metadata key %q", name)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return meta, err
		}
		keys[name] = original
		record[original] = value
	}
	if _, err := dec.Token(); err != nil {
		return meta, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return meta, fmt.Errorf("unexpected data in OpenCore metadata for %s", vm.Name)
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return meta, err
	}
	if locked := string(record[keys["locked_opencore"]]); (locked != "true" && locked != "false") || meta.Schema < 0 || meta.Schema > 1 {
		return meta, fmt.Errorf("invalid OpenCore metadata for %s", vm.Name)
	}
	if meta.BackupFile != "" && (!filepath.IsLocal(meta.BackupFile) || filepath.Base(meta.BackupFile) != meta.BackupFile || meta.BackupFile == ".") {
		return meta, fmt.Errorf("invalid OpenCore backup file for %s", vm.Name)
	}
	meta.record = record
	return meta, nil
}

func (meta CustomOpenCoreMeta) backupPath(dir string) string {
	if meta.BackupFile == "" {
		return filepath.Join(dir, openCoreBackup)
	}
	return filepath.Join(dir, meta.BackupFile)
}

func (meta CustomOpenCoreMeta) OpenCoreStatus(ctx context.Context, dir string) (backupReady, tampered bool, err error) {
	backup := meta.backupPath(dir)
	hasBackup := exists(backup)
	backupReady = hasBackup || exists(filepath.Join(dir, openCoreEFI))
	expected := meta.OpenCoreSHA256
	if expected == "" {
		if !hasBackup {
			return backupReady, false, nil
		}
		expected, err = openCoreHash(ctx, backup)
		if err != nil {
			return backupReady, false, err
		}
	}
	actual, err := openCoreHash(ctx, filepath.Join(dir, openCoreImage))
	if errors.Is(err, os.ErrNotExist) {
		return backupReady, true, nil
	}
	return backupReady, err == nil && !strings.EqualFold(actual, expected), err
}

func openCoreHash(ctx context.Context, path string) (string, error) {
	file, err := openSharedRead(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, file}); err != nil {
		return "", fmt.Errorf("hash OpenCore %s: %w", path, err)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (meta *CustomOpenCoreMeta) stageOpenCoreBackup(ctx context.Context, source, stage, efi string) error {
	backup := filepath.Join(stage, openCoreBackup)
	if err := copyFile(ctx, source, backup); err != nil {
		return err
	}
	hash, err := openCoreHash(ctx, backup)
	if err != nil {
		return err
	}
	meta.BackupFile, meta.OpenCoreSHA256 = openCoreBackup, hash
	if efi != "" {
		meta.EFITreeSHA256, err = efiTreeHash(ctx, efi)
		if err != nil {
			return err
		}
	}
	var raw []byte
	if meta.record == nil {
		raw, err = json.MarshalIndent(meta, "", "  ")
	} else {
		updates := map[string]json.RawMessage{
			"opencore_sha256":      json.RawMessage(strconv.Quote(meta.OpenCoreSHA256)),
			"backup_file":          json.RawMessage(strconv.Quote(meta.BackupFile)),
			"reims_kexts_injected": json.RawMessage(strconv.FormatBool(meta.Injected)),
			"runtime_commit":       json.RawMessage(strconv.Quote(meta.RuntimeCommit)),
		}
		if meta.ShowBootMenu != nil {
			updates["showBootMenu"] = json.RawMessage(strconv.FormatBool(*meta.ShowBootMenu))
		}
		if meta.EFITreeSHA256 != "" {
			updates["efiTreeSHA256"] = json.RawMessage(strconv.Quote(meta.EFITreeSHA256))
		}
		for key := range meta.record {
			if _, replaced := updates[strings.ToLower(key)]; replaced || strings.EqualFold(key, "showBootMenu") ||
				strings.EqualFold(key, "efiConfigSHA256") || strings.EqualFold(key, "efiTreeSHA256") {
				delete(meta.record, key)
			}
		}
		if meta.RuntimeCommit == "" {
			delete(updates, "runtime_commit")
		}
		for key, value := range updates {
			meta.record[key] = value
		}
		raw, err = json.MarshalIndent(meta.record, "", "  ")
	}
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, customOpenCoreFile), append(raw, '\n'), 0o600)
}

func lockVMOperation(dir string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(dir, vmOperationLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		return nil, fmt.Errorf("lock VM operation: %w", errors.Join(err, file.Close()))
	}
	return func() { _ = file.Close() }, nil
}

func (r Runtime) lockRegisteredVM(ctx context.Context, name string) (_ VM, _ func(), err error) {
	releaseRegistration, err := r.lockRegistration(name)
	if err != nil {
		return VM{}, nil, err
	}
	var releaseVM func()
	release := func() {
		if releaseVM != nil {
			releaseVM()
		}
		releaseRegistration()
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	vm, err := r.findVMRecord(ctx, name)
	if err != nil {
		return VM{}, nil, err
	}
	if vm.Dir == "" {
		return VM{}, nil, fmt.Errorf("missing VM directory for %s", vm.Name)
	}
	releaseVM, err = lockVMOperation(vm.Dir)
	if err != nil {
		return VM{}, nil, err
	}
	current, err := r.findVMRecord(ctx, vm.Name)
	if err != nil {
		return VM{}, nil, err
	}
	if !sameFilePath(current.Dir, vm.Dir) {
		return VM{}, nil, errors.New("the VM registration changed while acquiring its lock")
	}
	return current, release, nil
}

func (r Runtime) lockOpenCoreVM(ctx context.Context, name string) (_ VMDetail, _ CustomOpenCoreMeta, _ func(), err error) {
	vm, release, err := r.lockRegisteredVM(ctx, name)
	if err != nil {
		return VMDetail{}, CustomOpenCoreMeta{}, nil, err
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	if err := vm.recoverOpenCoreUpdate(); err != nil {
		return VMDetail{}, CustomOpenCoreMeta{}, nil, err
	}
	cleanOrphanedOpenCoreStages(vm.Dir)
	meta, err := vm.LockMeta()
	if errors.Is(err, os.ErrNotExist) || err == nil && !meta.Locked {
		return VMDetail{}, CustomOpenCoreMeta{}, nil, fmt.Errorf("%s does not use locked OpenCore", name)
	}
	if err != nil {
		return VMDetail{}, CustomOpenCoreMeta{}, nil, err
	}
	if vm.State != "stopped" || vm.PID != nil {
		return VMDetail{}, CustomOpenCoreMeta{}, nil, fmt.Errorf("%s is not stopped", vm.Name)
	}
	detail, err := r.showVM(ctx, vm)
	return detail, meta, release, err
}

type LockedOpenCoreStatus struct {
	Meta          CustomOpenCoreMeta
	BackupReady   bool
	Tampered      bool
	ShowBootMenu  *bool
	HasBootConfig bool
}

func (vm VM) LockedOpenCoreStatus(ctx context.Context) (LockedOpenCoreStatus, error) {
	return vm.lockedOpenCoreStatus(ctx, vm.LockMeta)
}

func (vm VM) lockedOpenCoreStatus(ctx context.Context, readMeta func() (CustomOpenCoreMeta, error)) (LockedOpenCoreStatus, error) {
	if vm.Dir == "" {
		return LockedOpenCoreStatus{}, os.ErrNotExist
	}
	journal := filepath.Join(vm.Dir, openCoreJournal)
	_, journalErr := os.Stat(journal)
	meta, err := readMeta()
	if journalErr != nil && err != nil {
		_, journalErr = os.Stat(journal)
		if errors.Is(err, os.ErrNotExist) && errors.Is(journalErr, os.ErrNotExist) {
			meta, err = readMeta()
		}
	}
	if journalErr == nil {
		// The metadata can be between renames while the journal exists.
		if err != nil {
			meta = CustomOpenCoreMeta{}
		}
		meta.Locked = true
		backupReady := exists(meta.backupPath(vm.Dir)) || exists(filepath.Join(vm.Dir, openCoreEFI))
		return LockedOpenCoreStatus{Meta: meta, BackupReady: backupReady, Tampered: true}, nil
	}
	if err != nil || !meta.Locked {
		return LockedOpenCoreStatus{}, err
	}
	backupReady, tampered, _ := meta.OpenCoreStatus(ctx, vm.Dir)
	show, configExists := vm.BootMenuStatus(meta)
	return LockedOpenCoreStatus{meta, backupReady, tampered, show, configExists}, nil
}

func restoreOpenCore(ctx context.Context, dir string, meta CustomOpenCoreMeta) (bool, error) {
	_, tampered, err := meta.OpenCoreStatus(ctx, dir)
	if err != nil || !tampered {
		return false, err
	}
	if err := CheckDonorStopped(dir); err != nil {
		return false, err
	}
	stage, err := os.MkdirTemp(dir, ".goldengate-opencore-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(stage)
	boot := filepath.Join(stage, openCoreImage)
	if err := copyFile(ctx, meta.backupPath(dir), boot); err != nil {
		return false, fmt.Errorf("restore OpenCore backup: %w", err)
	}
	hash, err := openCoreHash(ctx, boot)
	if err != nil {
		return false, err
	}
	if meta.OpenCoreSHA256 != "" && !strings.EqualFold(hash, meta.OpenCoreSHA256) {
		return false, errors.New("OpenCore backup does not match the recorded SHA-256")
	}
	path := filepath.Join(dir, openCoreImage)
	if err := os.Rename(boot, path); err != nil {
		return false, err
	}
	actual, err := openCoreHash(ctx, path)
	if err != nil {
		return false, err
	}
	if actual != hash {
		return false, errors.New("restored OpenCore does not match the backup SHA-256")
	}
	return true, nil
}
