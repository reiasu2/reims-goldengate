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
}

func (r Runtime) RepairOpenCore(ctx context.Context, name, image, efi string, inject bool) (RepairOpenCoreResult, error) {
	var result RepairOpenCoreResult
	detail, meta, unlock, err := r.lockOpenCoreVM(ctx, name)
	if err != nil {
		return result, err
	}
	defer unlock()
	if detail.State != "stopped" || detail.PID != nil {
		return result, fmt.Errorf("%s is not stopped", detail.Name)
	}
	if err := CheckDonorStopped(detail.Dir); err != nil {
		return result, fmt.Errorf("stop %s before repairing OpenCore: %w", detail.Name, err)
	}
	stage, err := os.MkdirTemp(detail.Dir, ".goldengate-opencore-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(stage)
	boot := filepath.Join(stage, openCoreImage)
	backup := meta.backupPath(detail.Dir)
	savedEFI := filepath.Join(detail.Dir, openCoreEFI)
	var expected string
	switch {
	case efi != "" || image == "" && !exists(backup) && exists(savedEFI):
		if efi == "" {
			efi = savedEFI
		} else {
			meta.Injected = false
		}
		if _, _, err := r.prepareOpenCore(ctx, ImportRequest{EFIDir: efi, InjectReimsGPU: inject}, stage, goldengate.ValidateOpenCoreEFITree); err != nil {
			return result, err
		}
		meta.Injected = meta.Injected || inject
	case image != "":
		source := filepath.Join(stage, "source"+filepath.Ext(image))
		if err := copyFile(ctx, image, source); err != nil {
			return result, err
		}
		format, err := inspectDisk(ctx, r, source, true)
		if err != nil {
			return result, err
		}
		if format == "qcow2" {
			if err := os.Rename(source, boot); err != nil {
				return result, err
			}
		} else if _, err := r.Tool(ctx, stage, r.QemuImg, "convert", "-f", format, "-O", "qcow2", source, boot); err != nil {
			return result, err
		}
		meta.Injected = false
	case exists(backup):
		if err := copyFile(ctx, backup, boot); err != nil {
			return result, err
		}
		if _, err := diskFormat(boot, true); err != nil {
			return result, err
		}
		expected = meta.OpenCoreSHA256
	default:
		return result, errors.New("provide an OpenCore image or EFI directory to repair this VM")
	}
	if err := meta.stageOpenCoreBackup(ctx, boot, stage); err != nil {
		return result, err
	}
	if expected != "" && !strings.EqualFold(meta.OpenCoreSHA256, expected) {
		return result, errors.New("OpenCore backup does not match the recorded SHA-256")
	}
	if err := publishOpenCoreRepair(ctx, detail.Dir, stage); err != nil {
		return result, err
	}
	return RepairOpenCoreResult{
		OK: true, Name: detail.Name, OpenCorePath: filepath.Join(detail.Dir, openCoreImage),
		BackupReady: true, SHA256: meta.OpenCoreSHA256, ReimsKextsInjected: meta.Injected,
	}, nil
}

func publishOpenCoreRepair(ctx context.Context, dir, stage string) error {
	// Keep the previous backup and marker until the new image is published.
	names := []string{openCoreBackup, customOpenCoreFile, openCoreImage}
	previous := make(map[string]string, 2)
	for _, name := range names[:2] {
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
	for i, name := range names {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			for j := i - 1; j >= 0; j-- {
				target := filepath.Join(dir, names[j])
				if old := previous[names[j]]; old != "" {
					err = errors.Join(err, os.Rename(old, target))
				} else {
					err = errors.Join(err, os.Remove(target))
				}
			}
			return err
		}
	}
	return nil
}
