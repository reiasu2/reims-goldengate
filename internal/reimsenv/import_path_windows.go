package reimsenv

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var getFinalPathNameByHandle = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFinalPathNameByHandleW")

func resolvedImportPath(path string) (string, error) {
	// Resolve junctions through the open handle so the overlap check and the
	// disk move use the directory Windows actually opened.
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	buf := make([]uint16, 512)
	for {
		n, _, err := getFinalPathNameByHandle.Call(file.Fd(), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
		if n == 0 {
			return "", &os.PathError{Op: "resolve import path", Path: path, Err: err}
		}
		if n < uintptr(len(buf)) {
			return syscall.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n)
	}
}

func comparablePath(path string) string {
	path = filepath.Clean(path)
	plain, extended := strings.CutPrefix(path, `\\?\`)
	if !extended {
		return path
	}
	if strings.HasPrefix(strings.ToUpper(plain), `UNC\`) {
		plain = `\\` + plain[4:]
	}
	if !filepath.IsAbs(plain) {
		return path
	}
	for part := range strings.SplitSeq(plain, `\`) {
		if strings.TrimRight(part, " .") != part {
			return path
		}
	}
	return plain
}
