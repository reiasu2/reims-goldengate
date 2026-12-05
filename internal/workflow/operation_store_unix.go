//go:build unix

package workflow

import (
	"errors"
	"os"
	"syscall"
)

func lockOperationWriter(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errWriterBusy
	}
	return err
}

func readOperationFile(path string) ([]byte, error) { return os.ReadFile(path) }

func replaceOperationFile(source, dest string) error { return os.Rename(source, dest) }
