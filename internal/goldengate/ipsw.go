package goldengate

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type IPSWInfo struct {
	Path           string `json:"path"`
	SizeBytes      int64  `json:"sizeBytes"`
	ProductVersion string `json:"productVersion"`
	ProductBuild   string `json:"productBuild"`
	Supported      bool   `json:"supported"`
	Reason         string `json:"reason,omitempty"`
}

func InspectIPSW(path string) (*IPSWInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(file, stat.Size())
	if err != nil {
		return nil, fmt.Errorf("open IPSW %s: %w", path, err)
	}

	var failures []error
	for _, name := range []string{"Restore.plist", "BuildManifest.plist"} {
		contents, err := archive.Open(name)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		dict, err := readPlist(contents)
		err = errors.Join(err, contents.Close())
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
			continue
		}
		version, build := dict["ProductVersion"], dict["ProductBuildVersion"]
		if version == nil || version.name != "string" || len(version.children) != 0 || version.text == "" ||
			build == nil || build.name != "string" || len(build.children) != 0 || build.text == "" {
			failures = append(failures, fmt.Errorf("%s: missing product version or build", name))
			continue
		}
		expected, known := VersionForBuild(build.text)
		info := &IPSWInfo{
			Path: path, SizeBytes: stat.Size(), ProductVersion: version.text, ProductBuild: build.text,
			Supported: known && version.text == expected,
		}
		if !info.Supported {
			info.Reason = fmt.Sprintf("expected macOS %s (%s) or 27.3 (%s), got macOS %s (%s)", DefaultMacOSVersion, DefaultBuild, Build273, version.text, build.text)
		}
		return info, nil
	}
	return nil, fmt.Errorf("read IPSW product information: %w", errors.Join(failures...))
}

func (info IPSWInfo) Verify(ctx context.Context) (string, error) {
	if !info.Supported {
		return "", errors.New(info.Reason)
	}
	image := restoreImages[info.ProductBuild]
	if info.SizeBytes != image.Size {
		return "", fmt.Errorf("GG_IPSW_HASH: %s expected %d bytes, got %d", info.ProductBuild, image.Size, info.SizeBytes)
	}
	digest, err := fileSHA256(ctx, info.Path)
	if err != nil {
		return "", err
	}
	if digest != image.SHA256 {
		return "", fmt.Errorf("GG_IPSW_HASH: %s expected=%s actual=%s", info.ProductBuild, image.SHA256, digest)
	}
	return digest, nil
}

var errDownloadSHA256Mismatch = errors.New("SHA-256 mismatch")

// DownloadFile leaves an interrupted transfer at dstPath+".part".
func DownloadFile(ctx context.Context, client *http.Client, rawURL, dstPath, expectedSHA256 string, onProgress func(written, total int64)) error {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = downloadFile(ctx, client, rawURL, root, filepath.Base(dstPath), expectedSHA256, 0, onProgress)
	return err
}

func downloadFile(ctx context.Context, client *http.Client, rawURL string, root *os.Root, name, expectedSHA256 string, expectedSize int64, onProgress func(int64, int64)) (os.FileInfo, error) {
	if client == nil {
		client = http.DefaultClient
	}
	if expectedSHA256 != "" {
		if digest, err := hex.DecodeString(expectedSHA256); err != nil || len(digest) != sha256.Size {
			return nil, errors.New("invalid expected SHA-256")
		}
	}
	partName := name + ".part"
	part, info, err := openDownloadPart(root, partName)
	if err != nil {
		return nil, err
	}
	offset, err := part.Seek(0, io.SeekEnd)
	if err == nil {
		err = transferDownloadWithRetry(ctx, client, rawURL, part, offset, onProgress)
	}
	err = errors.Join(err, part.Close(), ctx.Err())
	var verified os.FileInfo
	if err == nil {
		check, openErr := openLocalReleaseAsset(root, partName)
		if openErr != nil {
			err = openErr
		} else {
			verified, err = checkedDownloadPart(check, info)
			if err == nil && expectedSHA256 != "" {
				err = verifyDownload(ctx, check, expectedSHA256, expectedSize)
			}
			err = errors.Join(err, check.Close())
		}
	}
	err = errors.Join(err, ctx.Err())
	if errors.Is(err, errDownloadSHA256Mismatch) || errors.Is(err, errPSPIntegrity) {
		return nil, errors.Join(err, root.Remove(partName))
	}
	if err != nil {
		return nil, err
	}
	current, err := root.Lstat(partName)
	if err != nil {
		return nil, err
	}
	if !isRegularReleaseAsset(current) || !os.SameFile(verified, current) || stamp(verified) != stamp(current) {
		return nil, fmt.Errorf("download partial changed during verification: %s", partName)
	}
	if err := root.Rename(partName, name); err != nil {
		return nil, err
	}
	return verified, nil
}

func openDownloadPart(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	// Check an existing partial through a read-only handle before opening it
	// for writing. Windows exposes the hard-link count only on the handle.
	existing, err := openLocalReleaseAsset(root, name)
	var expected os.FileInfo
	flags := os.O_WRONLY
	switch {
	case errors.Is(err, os.ErrNotExist):
		flags |= os.O_CREATE | os.O_EXCL
	case err != nil:
		return nil, nil, err
	default:
		expected, err = checkedDownloadPart(existing, nil)
		if err := errors.Join(err, existing.Close()); err != nil {
			return nil, nil, err
		}
	}
	part, err := root.OpenFile(name, flags, 0o644)
	if err != nil {
		return nil, nil, err
	}
	info, err := checkedDownloadPart(part, expected)
	if err != nil {
		return nil, nil, errors.Join(err, part.Close())
	}
	return part, info, nil
}

func checkedDownloadPart(file *os.File, expected os.FileInfo) (os.FileInfo, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !isRegularReleaseAsset(info) || expected != nil && !os.SameFile(expected, info) {
		return nil, fmt.Errorf("download partial changed while opening %s", file.Name())
	}
	links, err := downloadLinkCount(file, info)
	if err != nil {
		return nil, err
	}
	if links != 1 {
		return nil, fmt.Errorf("download partial must have one hard link: %s", file.Name())
	}
	return info, nil
}

var (
	errRetryableDownload   = errors.New("transient download error")
	errDownloadStalled     = fmt.Errorf("%w: no download progress", errRetryableDownload)
	downloadRetryBaseDelay = time.Second
	downloadIdleTimeout    = 90 * time.Second
)

const (
	maxDownloadAttempts     = 20
	maxNoProgressDownload   = 5
	maxDownloadRetryBackoff = 10 * time.Second
)

func isRetryableDownloadError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, errRetryableDownload) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

func transferDownloadWithRetry(ctx context.Context, client *http.Client, rawURL string, part *os.File, offset int64, onProgress func(int64, int64)) error {
	noProgress := 0
	for attempt := 0; attempt < maxDownloadAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		// Bound silence before headers and between writes, not the total time
		// needed to transfer a multi-gigabyte installer.
		attemptCtx, cancel := context.WithCancelCause(ctx)
		idle := time.AfterFunc(downloadIdleTimeout, func() { cancel(errDownloadStalled) })
		before := offset
		err = transferDownload(client, req.WithContext(attemptCtx), part, offset, func(written, total int64) {
			idle.Reset(downloadIdleTimeout)
			if onProgress != nil {
				onProgress(written, total)
			}
		})
		idle.Stop()
		cancel(nil)
		if err == nil {
			return nil
		}
		if context.Cause(attemptCtx) == errDownloadStalled {
			err = errDownloadStalled
		}
		if ctx.Err() != nil || !isRetryableDownloadError(err) {
			return err
		}
		after, seekErr := part.Seek(0, io.SeekEnd)
		if seekErr != nil {
			return errors.Join(err, seekErr)
		}
		offset = after
		if offset > before {
			noProgress = 0
		} else {
			noProgress++
			if noProgress >= maxNoProgressDownload {
				return err
			}
		}
		if attempt+1 == maxDownloadAttempts {
			return err
		}
		delay := downloadRetryBaseDelay << min(noProgress, 4)
		if delay > maxDownloadRetryBackoff {
			delay = maxDownloadRetryBackoff
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
	return nil
}

func transferDownload(client *http.Client, req *http.Request, part *os.File, offset int64, onProgress func(int64, int64)) error {
	req.Header.Set("User-Agent", "Reims-Go/GoldenGate")
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	total := resp.ContentLength
	switch resp.StatusCode {
	case http.StatusOK:
		if err := part.Truncate(0); err != nil {
			return err
		}
		if _, err := part.Seek(0, io.SeekStart); err != nil {
			return err
		}
		offset = 0
	case http.StatusPartialContent:
		var start, end int64
		contentRange := resp.Header.Get("Content-Range")
		n, _ := fmt.Sscanf(contentRange, "bytes %d-%d/%d", &start, &end, &total)
		if n != 3 || contentRange != fmt.Sprintf("bytes %d-%d/%d", start, end, total) ||
			start != offset || end < start || total <= 0 || end != total-1 ||
			(resp.ContentLength >= 0 && resp.ContentLength != total-offset) {
			return fmt.Errorf("invalid download Content-Range %q for offset %d", contentRange, offset)
		}
	case http.StatusRequestedRangeNotSatisfiable:
		if offset > 0 && resp.Header.Get("Content-Range") == fmt.Sprintf("bytes */%d", offset) {
			onProgress(offset, offset)
			return nil
		}
		return fmt.Errorf("download failed: %s", resp.Status)
	default:
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
			return fmt.Errorf("%w: download failed: %s", errRetryableDownload, resp.Status)
		}
		return fmt.Errorf("download failed: %s", resp.Status)
	}

	onProgress(offset, total)
	var source io.Reader = resp.Body
	if total >= 0 {
		source = io.LimitReader(resp.Body, total-offset)
	}
	written, err := io.Copy(downloadWriter{part, func(n int64) {
		offset += n
		onProgress(offset, total)
	}}, source)
	if err != nil {
		return err
	}
	if total >= 0 {
		if offset != total {
			return fmt.Errorf("download ended at %d of %d bytes: %w", offset, total, io.ErrUnexpectedEOF)
		}
		if resp.ContentLength < 0 {
			if n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 1)); n != 0 || err != nil {
				return errors.Join(fmt.Errorf("download exceeded advertised range after %d bytes", written), err)
			}
		}
	}
	return nil
}

type downloadWriter struct {
	dst      io.Writer
	progress func(int64)
}

func (w downloadWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.progress(int64(n))
	return n, err
}

func verifyDownload(ctx context.Context, part *os.File, expected string, expectedSize int64) error {
	if _, err := part.Seek(0, io.SeekStart); err != nil {
		return err
	}
	hash := sha256.New()
	size, err := io.Copy(hash, downloadReader{ctx, part})
	if err != nil {
		return err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if expectedSize > 0 && size != expectedSize {
		return fmt.Errorf("%w: expected size=%d sha256=%s, actual size=%d sha256=%s", errPSPIntegrity, expectedSize, expected, size, digest)
	}
	if !strings.EqualFold(digest, expected) {
		return fmt.Errorf("%w: got %s, expected %s", errDownloadSHA256Mismatch, digest, expected)
	}
	return nil
}

type downloadReader struct {
	ctx context.Context
	src io.Reader
}

func (r downloadReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}
