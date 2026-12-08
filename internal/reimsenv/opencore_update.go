package reimsenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	openCoreJournal      = ".reims-go-opencore-update.json"
	openCoreStagePrefix  = ".goldengate-opencore-"
	openCoreUpdateSchema = 1
)

type openCoreEFIAction string

const (
	openCoreKeepEFI    openCoreEFIAction = "keep"
	openCoreReplaceEFI openCoreEFIAction = "replace"
	openCoreRemoveEFI  openCoreEFIAction = "remove"
)

type openCoreUpdate struct {
	Schema    int               `json:"schema"`
	Stage     string            `json:"stage"`
	EFIAction openCoreEFIAction `json:"efiAction"`
	Previous  map[string]*bool  `json:"previous"`
}

type openCoreMove struct {
	name, target, staged, previous string
	hadTarget                      bool
}

func (update openCoreUpdate) moves(dir string) []openCoreMove {
	stage := filepath.Join(dir, update.Stage)
	move := func(name, source string) openCoreMove {
		previous := update.Previous[name]
		return openCoreMove{name, filepath.Join(dir, name), source, filepath.Join(stage, "previous-"+name), previous != nil && *previous}
	}
	var moves []openCoreMove
	switch update.EFIAction {
	case openCoreReplaceEFI:
		moves = append(moves, move(openCoreEFI, filepath.Join(stage, "boot")))
	case openCoreRemoveEFI:
		moves = append(moves, move(openCoreEFI, ""))
	}
	for _, name := range []string{openCoreBackup, customOpenCoreFile, openCoreImage} {
		moves = append(moves, move(name, filepath.Join(stage, name)))
	}
	return moves
}

func publishOpenCoreRepair(ctx context.Context, dir, stage string, efiAction openCoreEFIAction) error {
	update := openCoreUpdate{openCoreUpdateSchema, filepath.Base(stage), efiAction, make(map[string]*bool)}
	for _, move := range update.moves(dir) {
		present, err := openCoreUpdateTarget(move.target, move.name == openCoreEFI)
		if err != nil {
			return err
		}
		update.Previous[move.name] = &present
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := update.writeJournal(dir, stage); err != nil {
		return err
	}
	_, err := update.finish(dir)
	return err
}

func (update openCoreUpdate) writeJournal(dir, stage string) error {
	file, err := os.OpenFile(filepath.Join(stage, openCoreJournal), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(update)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return renameWithWindowsRetry(file.Name(), filepath.Join(dir, openCoreJournal))
}

func (vm VM) recoverOpenCoreUpdate() error {
	raw, err := readVMMetadata(filepath.Join(vm.Dir, openCoreJournal))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var update openCoreUpdate
	if err := json.Unmarshal(raw, &update); err != nil {
		return fmt.Errorf("read OpenCore update journal: %w", err)
	}
	if err := update.validate(vm.Dir); err != nil {
		return fmt.Errorf("invalid OpenCore update journal: %w", err)
	}
	if vm.State != "stopped" || vm.PID != nil {
		return fmt.Errorf("stop %s before recovering its OpenCore update", vm.Name)
	}
	if err := CheckDonorStopped(vm.Dir); err != nil {
		return err
	}
	rolledBack, err := update.finish(vm.Dir)
	if err != nil && !rolledBack {
		return err
	}
	_ = os.RemoveAll(filepath.Join(vm.Dir, update.Stage))
	return nil
}

func (update openCoreUpdate) validate(dir string) error {
	if update.Schema != openCoreUpdateSchema {
		return fmt.Errorf("missing or unsupported schema %d", update.Schema)
	}
	switch update.EFIAction {
	case openCoreKeepEFI, openCoreReplaceEFI, openCoreRemoveEFI:
	default:
		return fmt.Errorf("missing or invalid efiAction %q", update.EFIAction)
	}
	if !filepath.IsLocal(update.Stage) || filepath.Base(update.Stage) != update.Stage || !strings.HasPrefix(update.Stage, openCoreStagePrefix) {
		return errors.New("invalid stage name")
	}
	stage := filepath.Join(dir, update.Stage)
	present, err := openCoreUpdatePath(stage, true, false)
	if err != nil {
		return err
	}
	if !present {
		return fmt.Errorf("missing stage directory %s", stage)
	}
	if update.EFIAction != openCoreReplaceEFI {
		if _, err := os.Lstat(filepath.Join(stage, "boot")); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("efiAction %q conflicts with staged EFI", update.EFIAction)
		}
	}
	if update.EFIAction == openCoreKeepEFI {
		if _, err := os.Lstat(filepath.Join(stage, "previous-"+openCoreEFI)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("efiAction keep conflicts with previous EFI")
		}
	}
	moves := update.moves(dir)
	if len(update.Previous) != len(moves) {
		return errors.New("missing or unexpected previous target records")
	}
	for _, move := range moves {
		if update.Previous[move.name] == nil {
			return fmt.Errorf("missing previous target record for %s", move.name)
		}
		isEFI := move.name == openCoreEFI
		target, err := openCoreUpdateTarget(move.target, isEFI)
		if err != nil {
			return err
		}
		previous, err := openCoreUpdatePath(move.previous, isEFI, isEFI)
		if err != nil {
			return err
		}
		staged := false
		if move.staged != "" {
			staged, err = openCoreUpdatePath(move.staged, isEFI, false)
			if err != nil {
				return err
			}
		}
		published := target && (previous || !move.hadTarget)
		if move.hadTarget && !previous && !target || !move.hadTarget && previous || published && (staged || move.staged == "") {
			return fmt.Errorf("conflicting target and stage paths for %s", move.name)
		}
		if isEFI && update.EFIAction == openCoreReplaceEFI {
			efi := move.staged
			if published {
				efi = move.target
			}
			if present, err := openCoreUpdatePath(openCoreConfigPath(efi), false, false); err != nil {
				return err
			} else if !present {
				return errors.New("efiAction replace requires config.plist in the staged or published EFI")
			}
		}
	}
	return nil
}

// The saved EFI may be a directory alias. Updates move the alias itself aside.
func openCoreUpdateTarget(path string, efi bool) (bool, error) {
	if !efi {
		return openCoreUpdatePath(path, false, false)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if runtimeRedirect(info) {
		info, err = os.Stat(path)
		if err != nil {
			return false, err
		}
	}
	if !info.IsDir() {
		return false, fmt.Errorf("unexpected file type for OpenCore update path %s", path)
	}
	return true, nil
}

func openCoreUpdatePath(path string, directory, allowAlias bool) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if directory && allowAlias && runtimeRedirect(info) {
		return true, nil // A relative EFI alias can be dangling while moved aside.
	}
	if runtimeRedirect(info) || directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
		return false, fmt.Errorf("unexpected file type for OpenCore update path %s", path)
	}
	return true, nil
}

func cleanOrphanedOpenCoreStages(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), openCoreStagePrefix) {
			_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
		}
	}
}

func (update openCoreUpdate) finish(dir string) (rolledBack bool, err error) {
	journal := filepath.Join(dir, openCoreJournal)
	moves := update.moves(dir)
	if err := update.apply(moves); err != nil {
		if rollbackErr := update.rollback(moves); rollbackErr != nil {
			return false, errors.Join(err, rollbackErr)
		}
		removeErr := os.Remove(journal)
		return removeErr == nil, errors.Join(err, removeErr)
	}
	return false, os.Remove(journal)
}

func openCoreEntryExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (update openCoreUpdate) apply(moves []openCoreMove) error {
	// A staged file is consumed only after the old target has moved aside.
	for _, move := range moves {
		if move.staged == "" || openCoreEntryExists(move.staged) || openCoreEntryExists(move.target) && (!move.hadTarget || openCoreEntryExists(move.previous)) {
			continue
		}
		return fmt.Errorf("missing staged OpenCore update for %s", move.name)
	}
	for _, move := range moves {
		if move.hadTarget && !openCoreEntryExists(move.previous) {
			if err := renameWithWindowsRetry(move.target, move.previous); err != nil {
				return err
			}
		}
		if move.staged != "" && openCoreEntryExists(move.staged) {
			if err := renameWithWindowsRetry(move.staged, move.target); err != nil {
				return err
			}
		}
	}
	return nil
}

func (update openCoreUpdate) rollback(moves []openCoreMove) error {
	for _, move := range slices.Backward(moves) {
		oldSaved := openCoreEntryExists(move.previous)
		if oldSaved || !move.hadTarget {
			if move.staged != "" && openCoreEntryExists(move.target) {
				if err := renameWithWindowsRetry(move.target, move.staged); err != nil {
					return err
				}
			}
		} else if !openCoreEntryExists(move.target) {
			return fmt.Errorf("missing previous OpenCore update for %s", move.name)
		}
		if oldSaved {
			if err := renameWithWindowsRetry(move.previous, move.target); err != nil {
				return err
			}
		}
	}
	return nil
}

func renameWithWindowsRetry(oldPath, newPath string) error {
	return renameWithRetry(os.Rename, oldPath, newPath)
}

func renameWithRetry(rename func(string, string) error, oldPath, newPath string) error {
	const (
		windowsAccessDenied     = syscall.Errno(5)
		windowsSharingViolation = syscall.Errno(32)
	)
	for attempt, delay := 0, 10*time.Millisecond; ; attempt, delay = attempt+1, min(2*delay, 100*time.Millisecond) {
		err := rename(oldPath, newPath)
		if runtime.GOOS != "windows" || attempt == 7 ||
			!errors.Is(err, windowsAccessDenied) && !errors.Is(err, windowsSharingViolation) {
			return err
		}
		time.Sleep(delay)
	}
}

func cleanOpenCoreStage(dir, stage string, operationErr error) error {
	if _, err := os.Stat(filepath.Join(dir, openCoreJournal)); errors.Is(err, os.ErrNotExist) {
		if cleanupErr := os.RemoveAll(stage); operationErr != nil {
			return errors.Join(operationErr, cleanupErr)
		}
	}
	return operationErr
}
