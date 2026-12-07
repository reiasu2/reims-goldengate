//go:build windows

package reimsenv

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"syscall"
)

func readVMMetadata(path string) ([]byte, error) {
	file, err := openSharedRead(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// Allow a writer to rename the file while a reader still has it open.
func openSharedRead(path string) (*os.File, error) {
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
	return os.NewFile(uintptr(handle), path), nil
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
