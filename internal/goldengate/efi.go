package goldengate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func ExtractEFI(ctx context.Context, archive, dir string) (err error) {
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, gz.Close()) }()
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	reader := tar.NewReader(gz)
	var total int64
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			_, err = io.Copy(io.Discard, downloadReader{ctx: ctx, src: gz})
			return err
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(header.Name, "/")
		if !fs.ValidPath(name) || (name != "EFI" && !strings.HasPrefix(name, "EFI/")) {
			return fmt.Errorf("invalid path in uploaded EFI: %q", header.Name)
		}
		rel, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, rel)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += header.Size
			if total > 256<<20 {
				return errors.New("extracted EFI exceeds 256 MiB")
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, downloadReader{ctx: ctx, src: reader})
			if err := errors.Join(copyErr, out.Close()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported file type in uploaded EFI: %q", header.Name)
		}
	}
}
