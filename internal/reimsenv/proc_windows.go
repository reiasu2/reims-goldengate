//go:build windows

package reimsenv

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

const createNoWindow = 0x08000000

func configureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

func configureDetachedGUICmd(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow | 0x200,
	}
	current, _ := syscall.GetCurrentProcess()
	inJob, err := processInJob(current)
	if err != nil || !inJob {
		return func() {}, err
	}
	// Reims-Go's Sidecar job kills descendants on close. The desktop shell's
	// job, rather than the Sidecar's, applies to a VM started with this parent.
	user32 := syscall.NewLazyDLL("user32.dll")
	shell, _, _ := user32.NewProc("GetShellWindow").Call()
	if shell == 0 {
		// Headless/non-interactive Windows sessions (e.g. CI runners) have no desktop shell.
		return func() {}, nil
	}
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(shell, uintptr(unsafe.Pointer(&pid)))
	parent, err := syscall.OpenProcess(0x0080|0x0040, false, pid) // PROCESS_CREATE_PROCESS | PROCESS_DUP_HANDLE
	if err != nil {
		return nil, fmt.Errorf("open Windows desktop shell for detached VM startup: %w", err)
	}
	cmd.SysProcAttr.ParentProcess = parent
	return func() { _ = syscall.CloseHandle(parent) }, nil
}

func processInJob(process syscall.Handle) (bool, error) {
	var inJob int32
	ok, _, err := kernel32.NewProc("IsProcessInJob").Call(uintptr(process), 0, uintptr(unsafe.Pointer(&inJob)))
	if ok == 0 {
		return false, err
	}
	return inJob != 0, nil
}

func setFileDisposition(handle syscall.Handle, deleteFile *byte) error {
	const fileDispositionInfo = 4
	ok, _, err := kernel32.NewProc("SetFileInformationByHandle").Call(uintptr(handle), fileDispositionInfo, uintptr(unsafe.Pointer(deleteFile)), 1)
	if ok == 0 {
		return err
	}
	return nil
}

const runtimeNoFollow = syscall.FILE_FLAG_OPEN_REPARSE_POINT

func runtimeRootPath(root *os.Root) (string, error) {
	file, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer file.Close()
	return finalWindowsPath(file)
}

func openRuntimeDirHandle(path string) (*os.File, error) {
	name, err := windowsDiskPath(path)
	if err != nil {
		return nil, err
	}
	const fileReadAttributes = 0x80
	h, err := syscall.CreateFile(name, fileReadAttributes,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open runtime directory", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func runtimeRedirect(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func kextCacheLockBusy(err error) bool {
	return errors.Is(err, syscall.Errno(33)) // ERROR_LOCK_VIOLATION
}

func lockFile(file *os.File) error {
	var offset syscall.Overlapped
	const exclusiveAndImmediate = 3
	ok, _, err := kernel32.NewProc("LockFileEx").Call(file.Fd(), exclusiveAndImmediate, 0, 1, 0, uintptr(unsafe.Pointer(&offset)))
	if ok == 0 {
		return err
	}
	return nil
}

func lockedStartProcessAlive(_ string, pid int, pidfileTime time.Time) (bool, error) {
	handle, err := syscall.OpenProcess(syscall.SYNCHRONIZE|0x1000, false, uint32(pid))
	if errors.Is(err, syscall.Errno(87)) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer syscall.CloseHandle(handle)
	state, err := syscall.WaitForSingleObject(handle, 0)
	if err != nil {
		return false, err
	}
	switch state {
	case uint32(syscall.WAIT_TIMEOUT):
		var created, exited, kernel, user syscall.Filetime
		if err := syscall.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
			return false, err
		}
		return created.Nanoseconds() <= pidfileTime.UnixNano(), nil
	case syscall.WAIT_OBJECT_0:
		return false, nil
	default:
		return false, fmt.Errorf("unexpected process state %d for PID %d", state, pid)
	}
}

func removeLockedStartPID(path, pid string) error {
	name, err := windowsDiskPath(path)
	if err != nil {
		return err
	}
	// Exclude QEMU's writer until we have checked and removed this handle's file.
	const deleteAccess = 0x10000
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|deleteAccess,
		syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.Errno(32)) {
		return nil
	}
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || lockedStartPID(data) != pid {
		return err
	}
	deleteFile := byte(1)
	return setFileDisposition(handle, &deleteFile)
}
