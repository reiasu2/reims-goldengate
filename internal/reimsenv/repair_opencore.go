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
	if err := r.repairOpenCore(ctx, detail, &meta, image, efi, inject, nil); err != nil {
		return RepairOpenCoreResult{}, err
	}
	return RepairOpenCoreResult{
		OK: true, Name: detail.Name, OpenCorePath: filepath.Join(detail.Dir, openCoreImage),
		BackupReady: true, SHA256: meta.OpenCoreSHA256, ReimsKextsInjected: meta.Injected, RuntimeCommit: meta.RuntimeCommit,
	}, nil
}

func (r Runtime) repairOpenCore(ctx context.Context, detail VMDetail, meta *CustomOpenCoreMeta, image, efi string, inject bool, source *KextSource) (err error) {
	if detail.State != "stopped" || detail.PID != nil {
		return fmt.Errorf("%s is not stopped", detail.Name)
	}
	if err := CheckDonorStopped(detail.Dir); err != nil {
		return fmt.Errorf("stop %s before repairing OpenCore: %w", detail.Name, err)
	}
	stage, err := os.MkdirTemp(detail.Dir, openCoreStagePrefix)
	if err != nil {
		return err
	}
	defer func() { _ = cleanOpenCoreStage(detail.Dir, stage, nil) }()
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
	efiAction := openCoreKeepEFI
	switch {
	case efi != "" || inject:
		if inject && source == nil {
			kexts, err := r.PrepareKexts(ctx)
			if err != nil {
				return err
			}
			source = &kexts
		}
		req := ImportRequest{EFIDir: efi}
		if efi == "" {
			req.OpenCorePath = image
		}
		_, stagedEFI, err = r.prepareOpenCore(ctx, req, stage, source, goldengate.ValidateOpenCoreEFITree)
		if err != nil {
			return fmt.Errorf("rebuild OpenCore from the existing EFI or image: %w", err)
		}
		efiAction = openCoreReplaceEFI
		meta.ShowBootMenu = nil
		if show, err := readOpenCoreBootMenu(stagedEFI); err == nil {
			meta.ShowBootMenu = &show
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
		meta.ShowBootMenu = nil
		meta.EFITreeSHA256 = ""
		efiAction = openCoreRemoveEFI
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
	if err := meta.stageOpenCoreBackup(ctx, boot, stage, stagedEFI); err != nil {
		return err
	}
	if expected != "" && !strings.EqualFold(meta.OpenCoreSHA256, expected) {
		return errors.New("OpenCore backup does not match the recorded SHA-256")
	}
	return publishOpenCoreRepair(ctx, detail.Dir, stage, efiAction)
}
