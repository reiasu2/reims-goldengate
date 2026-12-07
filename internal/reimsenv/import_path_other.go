//go:build !windows

package reimsenv

import "path/filepath"

func resolvedImportPath(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

func comparablePath(path string) string { return filepath.Clean(path) }
