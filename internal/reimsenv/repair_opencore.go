package reimsenv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type RepairOpenCoreResult struct {
	OK                 bool   `json:"ok"`
	Name               string `json:"name"`
	OpenCorePath       string `json:"openCorePath"`
	BackupReady        bool   `json:"backupReady"`
	SHA256             string `json:"sha256"`
	ReimsKextsInjected bool   `json:"reimsKextsInjected"`
	RuntimeCommit      string `json:"runtimeCommit,omitempty"`
}

func (r Runtime) RepairOpenCore(ctx context.Context, name, image, efi string, inject bool) (RepairOpenCoreResult, error) {
	detail, meta, unlock, err := r.lockOpenCoreVM(ctx, name)
	if err != nil {
		return RepairOpenCoreResult{}, err
	}
	defer unlock()
	if err := r.repairOpenCore(ctx, detail, &meta, image, efi, inject); err != nil {
		return RepairOpenCoreResult{}, err
	}
	return RepairOpenCoreResult{
		OK: true, Name: detail.Name, OpenCorePath: filepath.Join(detail.Dir, openCoreImage),
		BackupReady: true, SHA256: meta.OpenCoreSHA256, ReimsKextsInjected: meta.Injected, RuntimeCommit: meta.RuntimeCommit,
	}, nil
}

func (r Runtime) repairOpenCore(ctx context.Context, detail VMDetail, meta *CustomOpenCoreMeta, image, efi string, inject bool) (err error) {
	if detail.State != "stopped" || detail.PID != nil {
		return fmt.Errorf("%s is not stopped", detail.Name)
	}
	if err := CheckDonorStopped(detail.Dir); err != nil {
		return fmt.Errorf("stop %s before repairing OpenCore: %w", detail.Name, err)
	}
	stage, err := os.MkdirTemp(detail.Dir, ".goldengate-opencore-")
	if err != nil {
		return err
	}
	defer func() {
		if err == nil || !exists(filepath.Join(stage, "previous-"+openCoreEFI)) {
			_ = os.RemoveAll(stage)
		}
	}()
	boot := filepath.Join(stage, openCoreImage)
	backup := meta.backupPath(detail.Dir)
	savedEFI := filepath.Join(detail.Dir, openCoreEFI)
	explicitEFI := efi != ""
	if image == "" && efi == "" {
		current := filepath.Join(detail.Dir, openCoreImage)
		switch {
		case inject && exists(savedEFI):
			efi = savedEFI
		case inject && exists(backup):
			if meta.OpenCoreSHA256 != "" {
				hash, err := openCoreHash(ctx, backup)
				if err != nil {
					return err
				}
				if !strings.EqualFold(hash, meta.OpenCoreSHA256) {
					return errors.New("OpenCore backup does not match the recorded SHA-256")
				}
			}
			image = backup
		case inject && exists(current):
			image = current
		case inject:
			return errors.New("GPU sync requires a saved EFI directory, an OpenCore backup, or an OpenCore image")
		case !exists(backup) && exists(savedEFI):
			efi = savedEFI
		}
	}
	var stagedEFI, expected string
	switch {
	case efi != "" || inject:
		req := ImportRequest{EFIDir: efi, InjectReimsGPU: inject}
		if efi == "" {
			req.OpenCorePath = image
		}
		if exists(filepath.Join(detail.Dir, firmwareFiles[0])) && exists(filepath.Join(detail.Dir, firmwareFiles[1])) {
			req.OVMFDir = detail.Dir
		}
		_, stagedEFI, err = r.prepareOpenCore(ctx, req, stage, goldengate.ValidateOpenCoreEFITree)
		if err != nil {
			return err
		}
		if inject {
			meta.Injected, meta.RuntimeCommit = true, r.Commit
		} else if explicitEFI {
			meta.Injected, meta.RuntimeCommit = false, ""
		}
	case image != "":
		source := filepath.Join(stage, "source"+filepath.Ext(image))
		if err := copyFile(ctx, image, source); err != nil {
			return err
		}
		format, err := inspectDisk(ctx, r, source, true)
		if err != nil {
			return err
		}
		if format == "qcow2" {
			if err := os.Rename(source, boot); err != nil {
				return err
			}
		} else if _, err := r.Tool(ctx, stage, r.QemuImg, "convert", "-f", format, "-O", "qcow2", source, boot); err != nil {
			return err
		}
		meta.Injected, meta.RuntimeCommit = false, ""
	case exists(backup):
		if err := copyFile(ctx, backup, boot); err != nil {
			return err
		}
		if _, err := diskFormat(boot, true); err != nil {
			return err
		}
		expected = meta.OpenCoreSHA256
	default:
		return errors.New("provide an OpenCore image or EFI directory to repair this VM")
	}
	if err := meta.stageOpenCoreBackup(ctx, boot, stage); err != nil {
		return err
	}
	if expected != "" && !strings.EqualFold(meta.OpenCoreSHA256, expected) {
		return errors.New("OpenCore backup does not match the recorded SHA-256")
	}
	return publishOpenCoreRepair(ctx, detail.Dir, stage, stagedEFI)
}

func publishOpenCoreRepair(ctx context.Context, dir, stage, efi string) (err error) {
	names := [...]string{openCoreBackup, customOpenCoreFile}
	previous := make(map[string]string, 2)
	for _, name := range names {
		old := filepath.Join(stage, "previous-"+name)
		if err := copyFile(ctx, filepath.Join(dir, name), old); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		previous[name] = old
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var rollback goldengate.CleanupStack
	defer func() {
		if err != nil {
			err = errors.Join(err, rollback.Rollback())
		}
	}()
	if efi != "" {
		target := filepath.Join(dir, openCoreEFI)
		old := filepath.Join(stage, "previous-"+openCoreEFI)
		if err := os.Rename(target, old); err == nil {
			rollback.Push(func() error { return os.Rename(old, target) })
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(efi, target); err != nil {
			return err
		}
		rollback.Push(func() error { return os.Rename(target, efi) })
	}
	for _, name := range names {
		target := filepath.Join(dir, name)
		if err := os.Rename(filepath.Join(stage, name), target); err != nil {
			return err
		}
		rollback.Push(func() error {
			if old := previous[name]; old != "" {
				return os.Rename(old, target)
			}
			return os.Remove(target)
		})
	}
	return os.Rename(filepath.Join(stage, openCoreImage), filepath.Join(dir, openCoreImage))
}
