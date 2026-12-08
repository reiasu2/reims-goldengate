//go:build !windows

package reimsenv

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func configureCmd(cmd *exec.Cmd) {}

const runtimeNoFollow = syscall.O_NOFOLLOW

func runtimeRootPath(root *os.Root) (string, error) {
	original, err := root.Lstat(".")
	if err != nil {
		return "", err
	}
	path := root.Name()
	current, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if err := checkRuntimeDir(current, path); err != nil {
		return "", err
	}
	if !os.SameFile(original, current) {
		return "", fmt.Errorf("runtime directory changed while opening %s", path)
	}
	return path, nil
}

func openRuntimeDirHandle(path string) (*os.File, error) {
	file, err := os.OpenFile(path, syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return nil, fmt.Errorf("invalid runtime directory %s (link or reparse point, or non-directory): %w", path, err)
	}
	return file, err
}

func runtimeRedirect(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func kextCacheLockBusy(err error) bool {
	return errors.Is(err, syscall.EWOULDBLOCK)
}

func lockFile(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

func configureDetachedGUICmd(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return func() {}, nil
}

func lockedStartProcessAlive(path string, pid int, _ time.Time) (bool, error) {
	err := syscall.Kill(pid, 0)
	if errors.Is(err, syscall.ESRCH) {
		return false, nil
	}
	if err != nil && !errors.Is(err, syscall.EPERM) {
		return false, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	// QEMU holds a POSIX write lock on the pidfile until it exits.
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_GETLK, &lock); err != nil {
		return false, err
	}
	return lock.Type == syscall.F_WRLCK && int(lock.Pid) == pid, nil
}

func removeLockedStartPID(path, pid string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	// Match QEMU's pidfile lock so another QEMU cannot claim this inode mid-cleanup.
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_SETLK, &lock); err != nil {
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
			return nil
		}
		return err
	}
	data, err := io.ReadAll(file)
	if err != nil || lockedStartPID(data) != pid {
		return err
	}
	held, err := file.Stat()
	if err != nil {
		return err
	}
	current, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && !os.SameFile(held, current) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.Remove(path)
}
