//go:build !windows

package goldengate

import (
	"os"
	"syscall"
)

func isRegularReleaseAsset(info os.FileInfo) bool { return info.Mode().IsRegular() }

func isRealDirectory(info os.FileInfo) bool { return info.IsDir() && info.Mode()&os.ModeSymlink == 0 }

func downloadLinkCount(_ *os.File, info os.FileInfo) (uint64, error) {
	return uint64(info.Sys().(*syscall.Stat_t).Nlink), nil
}
