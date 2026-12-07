//go:build !windows

package reimsenv

import "os"

func readVMMetadata(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func openSharedRead(path string) (*os.File, error) {
	return os.Open(path)
}
