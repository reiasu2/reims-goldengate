package workflow

import (
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	operationKernel32 = syscall.NewLazyDLL("kernel32.dll")
	lockFileEx        = operationKernel32.NewProc("LockFileEx")
	moveFileEx        = operationKernel32.NewProc("MoveFileExW")
)

const (
	lockFileFailImmediately = 1
	lockFileExclusive       = 2
	moveFileReplaceExisting = 1
	moveFileWriteThrough    = 8
	errorSharingViolation   = syscall.Errno(32)
	errorLockViolation      = syscall.Errno(33)
)

func lockOperationWriter(file *os.File) error {
	var overlapped syscall.Overlapped
	result, _, err := lockFileEx.Call(file.Fd(), lockFileFailImmediately|lockFileExclusive, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if result != 0 {
		return nil
	}
	if errors.Is(err, errorLockViolation) {
		return errWriterBusy
	}
	return err
}

func readOperationFile(path string) ([]byte, error) {
	name, err := operationWindowsPath(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "read", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	return io.ReadAll(file)
}

func replaceOperationFile(source, dest string) error {
	from, err := operationWindowsPath(source)
	if err != nil {
		return err
	}
	to, err := operationWindowsPath(dest)
	if err != nil {
		return err
	}
	for _, delay := range [...]time.Duration{0, 10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond} {
		if delay > 0 {
			time.Sleep(delay)
		}
		result, _, callErr := moveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), moveFileReplaceExisting|moveFileWriteThrough)
		if result != 0 {
			return nil
		}
		err = callErr
		if !errors.Is(err, errorSharingViolation) && !errors.Is(err, errorLockViolation) && !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			break
		}
	}
	return err
}

func operationWindowsPath(path string) (*uint16, error) {
	if len(path) >= 248 && !strings.HasPrefix(path, `\\?\`) {
		if rest, unc := strings.CutPrefix(path, `\\`); unc {
			path = `\\?\UNC\` + rest
		} else {
			path = `\\?\` + path
		}
	}
	return syscall.UTF16PtrFromString(path)
}
