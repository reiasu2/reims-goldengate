package goldengate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const pspID = "psp_2.0.5"

type fileStamp struct {
	Size     int64 `json:"size"`
	Modified int64 `json:"modified"`
}

func stamp(info os.FileInfo) fileStamp {
	return fileStamp{info.Size(), info.ModTime().UnixNano()}
}

type pspValidation struct {
	SHA256    string     `json:"sha256"`
	Canonical fileStamp  `json:"canonical"`
	Legacy    *fileStamp `json:"legacy,omitempty"`
}

var errPSPIntegrity = errors.New("GG_PSP_HASH")

type PreparedPSP struct {
	root *os.Root
	info os.FileInfo
}

func (p *PreparedPSP) open() (*os.File, error) {
	if p == nil {
		return nil, errors.New("PSP preflight record is missing")
	}
	file, err := openLocalReleaseAsset(p.root, PatcherSupportPkgFilename)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && (!os.SameFile(p.info, info) || stamp(p.info) != stamp(info)) {
		err = fmt.Errorf("%w: PSP changed after verification", errPSPIntegrity)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func verifyPSP(ctx context.Context, asset UpstreamAsset, root *os.Root, name string, dst io.Writer) (os.FileInfo, error) {
	file, err := openLocalReleaseAsset(root, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(dst, hash), downloadReader{ctx, file})
	if err != nil {
		return nil, err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if size != asset.Size || !strings.EqualFold(digest, asset.SHA256) {
		return nil, fmt.Errorf("%w: expected size=%d sha256=%s, actual size=%d sha256=%s", errPSPIntegrity, asset.Size, asset.SHA256, size, digest)
	}
	after, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !isRegularReleaseAsset(after) || !os.SameFile(before, after) || stamp(before) != stamp(after) {
		return nil, fmt.Errorf("%w: PSP changed during verification", errPSPIntegrity)
	}
	return before, ctx.Err()
}

func preparePSP(ctx context.Context, root *os.Root, asset UpstreamAsset, progress func(ProgressEvent)) (*PreparedPSP, error) {
	dest := filepath.Join(root.Name(), PatcherSupportPkgFilename)
	legacy := filepath.Join("source-inputs", PatcherSupportPkgFilename)
	record := pspValidation{SHA256: asset.SHA256}
	canonical, canonicalErr := verifyPSP(ctx, asset, root, PatcherSupportPkgFilename, io.Discard)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case canonicalErr == nil:
		progress(ProgressEvent{StepDownload, 0, "Reusing verified PatcherSupportPkg 2.0.5"})
	default:
		// The old file stays in place. Publish the copy only after verifying the
		// exact bytes written to the temporary file on the cache volume.
		if info, err := root.Lstat(legacy); err == nil && isRegularReleaseAsset(info) && info.Size() == asset.Size {
			var source os.FileInfo
			err = writeAtomic(dest, func(dst io.Writer) error {
				var err error
				source, err = verifyPSP(ctx, asset, root, legacy, dst)
				return err
			})
			switch {
			case err == nil:
				canonical, err = verifyPSP(ctx, asset, root, PatcherSupportPkgFilename, io.Discard)
				if err != nil {
					return nil, err
				}
				sourceStamp := stamp(source)
				record.Legacy = &sourceStamp
				progress(ProgressEvent{StepDownload, 0, "Reusing legacy PatcherSupportPkg 2.0.5"})
			case ctx.Err() != nil:
				return nil, ctx.Err()
			default:
				progress(ProgressEvent{StepDownload, 0, "Legacy PatcherSupportPkg could not be verified; checking the official download"})
			}
		}
		if record.Legacy == nil {
			progress(ProgressEvent{StepDownload, 0, "Downloading PatcherSupportPkg 2.0.5"})
			var received int64
			if partial, err := root.Lstat(PatcherSupportPkgFilename + ".part"); err == nil && isRegularReleaseAsset(partial) {
				received = partial.Size()
			}
			var err error
			canonical, err = downloadFile(ctx, nil, asset.URL, root, PatcherSupportPkgFilename, asset.SHA256, asset.Size, func(written, total int64) {
				received = written
				if total > 0 {
					progress(ProgressEvent{StepDownload, int(written * 100 / total), ""})
				}
			})
			if err != nil {
				if errors.Is(err, errDownloadSHA256Mismatch) || errors.Is(err, errPSPIntegrity) {
					return nil, fmt.Errorf("%w: received %d bytes, expected size=%d sha256=%s: %w", errPSPIntegrity, received, asset.Size, asset.SHA256, err)
				}
				return nil, fmt.Errorf("GG_PSP_DOWNLOAD: received %d bytes; partial downloads resume on retry: %w", received, err)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	record.Canonical = stamp(canonical)
	index := filepath.Join(root.Name(), ".verified-psp.json")
	if record.Legacy == nil {
		var previous pspValidation
		if readSmallJSON(index, &previous) == nil && previous.SHA256 == asset.SHA256 {
			record.Legacy = previous.Legacy
		}
	}
	err := writeAtomic(index, func(dst io.Writer) error {
		return json.NewEncoder(dst).Encode(record)
	})
	if err != nil {
		return nil, err
	}
	return &PreparedPSP{root: root, info: canonical}, nil
}

func cachedPSPReady(cache string, asset UpstreamAsset, legacyOnly bool) bool {
	var record pspValidation
	if err := readSmallJSON(filepath.Join(cache, ".verified-psp.json"), &record); err != nil || record.SHA256 != asset.SHA256 {
		return false
	}
	matches := func(path string, expected fileStamp) bool {
		info, err := os.Lstat(filepath.Join(cache, path))
		return err == nil && isRegularReleaseAsset(info) && info.Size() == asset.Size && stamp(info) == expected
	}
	return !legacyOnly && matches(PatcherSupportPkgFilename, record.Canonical) ||
		record.Legacy != nil && matches(filepath.Join("source-inputs", PatcherSupportPkgFilename), *record.Legacy)
}

func readSmallJSON(path string, dst interface{}) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := openLocalReleaseAsset(root, filepath.Base(path))
	if err != nil {
		return err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return errors.New("JSON exceeds 1 MiB")
	}
	return json.Unmarshal(raw, dst)
}
