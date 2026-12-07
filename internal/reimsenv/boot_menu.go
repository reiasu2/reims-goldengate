package reimsenv

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type BootMenuChange struct {
	OK                   bool   `json:"ok"`
	Name                 string `json:"name"`
	ShowBootMenu         bool   `json:"showBootMenu"`
	PreviousShowBootMenu bool   `json:"previousShowBootMenu"`
	Timeout              int    `json:"timeout"`
}

func (r Runtime) SetBootMenu(ctx context.Context, name string, show bool) (result BootMenuChange, err error) {
	detail, meta, unlock, err := r.lockOpenCoreVM(ctx, name)
	if err != nil {
		return result, err
	}
	defer unlock()
	if !meta.IsGoldenGate() {
		return result, fmt.Errorf("%s does not belong to Golden Gate", detail.Name)
	}
	if _, canChange := detail.DiskControllerEligibility(); !canChange {
		return result, errors.New("the VM must be stopped without a saved suspend state")
	}
	if err := CheckDonorStopped(detail.Dir); err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(detail.Dir, openCoreStagePrefix)
	if err != nil {
		return result, err
	}
	defer func() { err = cleanOpenCoreStage(detail.Dir, stage, err) }()
	efi, err := r.stageBootMenuEFI(ctx, detail.Dir, stage, meta)
	if err != nil {
		return result, fmt.Errorf("cannot verify OpenCore EFI; use Repair OpenCore with the correct EFI directory: %w", err)
	}
	previous, timeout, err := configureOpenCoreBootMenu(efi, show)
	if err != nil {
		return result, err
	}
	boot := filepath.Join(stage, openCoreImage)
	if err := r.packOpenCoreEFI(ctx, stage, efi, boot, false); err != nil {
		return result, err
	}
	meta.ShowBootMenu = &show
	if err := meta.stageOpenCoreBackup(ctx, boot, stage, efi); err != nil {
		return result, err
	}
	if err := publishOpenCoreRepair(ctx, detail.Dir, stage, openCoreReplaceEFI); err != nil {
		return result, err
	}
	return BootMenuChange{true, detail.Name, show, previous, timeout}, nil
}

func (r Runtime) stageBootMenuEFI(ctx context.Context, dir, stage string, meta CustomOpenCoreMeta) (string, error) {
	if meta.EFITreeSHA256 != "" {
		savedEFI := filepath.Join(dir, openCoreEFI)
		if _, err := os.Stat(openCoreConfigPath(savedEFI)); err != nil {
			return "", err
		}
		efi := filepath.Join(stage, "boot")
		if err := copyTree(ctx, savedEFI, ".", efi); err != nil {
			return "", err
		}
		treeHash, err := efiTreeHash(ctx, efi)
		if err != nil {
			return "", err
		}
		if meta.OpenCoreSHA256 == "" || !strings.EqualFold(meta.EFITreeSHA256, treeHash) {
			return "", errors.New("saved EFI tree does not match its recorded fingerprint")
		}
		return efi, nil
	}
	if meta.OpenCoreSHA256 == "" {
		return "", errors.New("locked OpenCore image has no recorded SHA-256")
	}
	stagedImage := filepath.Join(stage, "source-opencore.img")
	if err := copyFile(ctx, meta.backupPath(dir), stagedImage); err != nil {
		return "", err
	}
	hash, err := openCoreHash(ctx, stagedImage)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(hash, meta.OpenCoreSHA256) {
		return "", errors.New("locked OpenCore image does not match the recorded SHA-256")
	}
	return r.extractOpenCoreEFI(ctx, stagedImage, stage)
}

func efiTreeHash(ctx context.Context, efi string) (string, error) {
	var entries []string
	err := fs.WalkDir(os.DirFS(efi), "EFI", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir() && path != "EFI":
			entries = append(entries, "dir\x00"+strings.ToLower(path)+"\x00")
		case entry.Type().IsRegular():
			digest, err := openCoreHash(ctx, filepath.Join(efi, filepath.FromSlash(path)))
			if err != nil {
				return err
			}
			entries = append(entries, "file\x00"+strings.ToLower(path)+"\x00"+digest+"\x00")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(entries)
	hash := sha256.New()
	for _, entry := range entries {
		hash.Write([]byte(entry))
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (vm VM) BootMenuStatus(meta CustomOpenCoreMeta) (show *bool, configExists bool) {
	efi := filepath.Join(vm.Dir, openCoreEFI)
	info, err := os.Stat(openCoreConfigPath(efi))
	if err != nil || !info.Mode().IsRegular() {
		return meta.ShowBootMenu, false
	}
	if meta.ShowBootMenu != nil {
		return meta.ShowBootMenu, true
	}
	value, err := readOpenCoreBootMenu(efi)
	if err != nil {
		return nil, true
	}
	return &value, true
}

func openCoreConfigPath(efi string) string { return filepath.Join(efi, "EFI", "OC", "config.plist") }

func readOpenCoreBootMenu(efi string) (bool, error) {
	raw, err := readVMMetadata(openCoreConfigPath(efi))
	if err != nil {
		return false, err
	}
	return goldengate.OpenCoreBootMenu(raw)
}

func configureOpenCoreBootMenu(efi string, show bool) (bool, int, error) {
	if err := goldengate.CheckOpenCoreBootMenuVaultFiles(efi); err != nil {
		return false, 0, err
	}
	path := openCoreConfigPath(efi)
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, 0, err
	}
	updated, previous, timeout, err := goldengate.ConfigureOpenCoreBootMenu(raw, show)
	if err != nil {
		return false, 0, err
	}
	return previous, timeout, os.WriteFile(path, updated, 0o600)
}
