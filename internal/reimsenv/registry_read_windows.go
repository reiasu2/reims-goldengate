//go:build windows

package reimsenv

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"syscall"
)

// reims-ctl publishes metadata with an atomic rename. Allow the rename
// while reading the old handle, as the Rust standard library does.
func readVMMetadata(path string) ([]byte, error) {
	name, err := windowsDiskPath(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	return io.ReadAll(file)
}

func windowsDiskPath(path string) (*uint16, error) {
	if len(path) > 240 && !strings.HasPrefix(path, `\\?\`) && !strings.HasPrefix(path, `\\.\`) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if unc, ok := strings.CutPrefix(abs, `\\`); ok {
			path = `\\?\UNC\` + unc
		} else {
			path = `\\?\` + abs
		}
	}
	return syscall.UTF16PtrFromString(path)
}
