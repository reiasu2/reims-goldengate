package goldengate

import (
	"os"
	"syscall"
)

func isRegularReleaseAsset(info os.FileInfo) bool {
	return info.Mode().IsRegular() &&
		info.Sys().(*syscall.Win32FileAttributeData).FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
