//go:build !windows

package reimsenv

import "os"

func readVMMetadata(path string) ([]byte, error) {
	return os.ReadFile(path)
}
