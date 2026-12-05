package reimsenv

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

const donorMarkerSector = 128 // 64 KiB / 512 bytes

func (r Runtime) createDonorDisk(ctx context.Context, dir, dest, role string, gib int64) (marker string, err error) {
	seedPath := filepath.Join(dir, role+"-seed.raw")
	readback := filepath.Join(dir, role+"-readback.raw")
	seed := make([]byte, 1<<20)
	sector := seed[donorMarkerSector*512:][:512]
	copy(sector, "REIMSGG-DISK\x01")
	copy(sector[16:24], role)
	rand.Read(sector[24:56])
	if err := os.WriteFile(seedPath, seed, 0o600); err != nil {
		return "", err
	}
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(dest))
		}
	}()
	if err := file.Close(); err != nil {
		return "", err
	}
	if _, err := r.Tool(ctx, dir, r.QemuImg, "convert", "-f", "raw", "-O", "qcow2", seedPath, dest); err != nil {
		return "", err
	}
	if _, err := r.Tool(ctx, dir, r.QemuImg, "resize", "-f", "qcow2", dest, strconv.FormatInt(gib, 10)+"G"); err != nil {
		return "", err
	}
	info, err := inspectDiskMetadata(ctx, r, dest, false)
	if err != nil {
		return "", err
	}
	if info.Size != uint64(gib)<<30 {
		return "", fmt.Errorf("GG_DISK_IDENTITY: unexpected %s disk virtual capacity", role)
	}
	// qemu-img dd applies count to the input extent before subtracting skip.
	if _, err := r.Tool(ctx, dir, r.QemuImg, "dd", "-f", "qcow2", "-O", "raw", "bs=512",
		"skip="+strconv.Itoa(donorMarkerSector), "count="+strconv.Itoa(donorMarkerSector+1), "if="+dest, "of="+readback); err != nil {
		return "", err
	}
	actual, err := os.ReadFile(readback)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(actual, sector) {
		return "", fmt.Errorf("GG_DISK_IDENTITY: %s disk marker did not survive QCOW2 conversion", role)
	}
	return hex.EncodeToString(sector), nil
}

func (r Runtime) prepareDonorOpenCore(ctx context.Context, source, dir string) (string, error) {
	const config = "EFI/OC/config.plist"
	efi, err := r.extractEFI(ctx, source, dir, goldengate.ExtractDonorEFIFromRawImage)
	if err != nil {
		return "", err
	}
	if err := goldengate.ValidateOpenCoreEFITree(efi); err != nil {
		return "", err
	}
	plist := filepath.Join(efi, config)
	raw, err := os.ReadFile(plist)
	if err != nil {
		return "", err
	}
	updated, err := goldengate.ConfigureDonorOpenCore(raw)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(plist, updated, 0o600); err != nil {
		return "", err
	}
	want, err := donorEFIDigests(efi)
	if err != nil {
		return "", err
	}
	image := filepath.Join(dir, "donor-opencore.qcow2")
	if err := r.packOpenCoreEFI(ctx, dir, efi, image, true); err != nil {
		return "", err
	}
	verify := filepath.Join(dir, "verify-efi")
	if err := os.Mkdir(verify, 0o700); err != nil {
		return "", err
	}
	readback, err := r.extractEFI(ctx, image, verify, goldengate.ExtractDonorEFIFromRawImage)
	if err != nil {
		return "", err
	}
	got, err := donorEFIDigests(readback)
	if err != nil {
		return "", err
	}
	if !maps.Equal(want, got) {
		return "", errors.New("temporary donor OpenCore EFI changed during image round trip")
	}
	return image, nil
}

func donorEFIDigests(dir string) (map[string][32]byte, error) {
	tree := os.DirFS(dir)
	result := make(map[string][32]byte)
	err := fs.WalkDir(tree, "EFI", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			result[strings.ToLower(path)+"/"] = [32]byte{}
			return nil
		}
		raw, err := fs.ReadFile(tree, path)
		if err != nil {
			return err
		}
		result[strings.ToLower(path)] = sha256.Sum256(raw)
		return nil
	})
	return result, err
}
