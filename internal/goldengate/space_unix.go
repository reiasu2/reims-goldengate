//go:build linux || darwin

package goldengate

import "syscall"

func freeGB(dir string) (float64, bool) {
	var stat syscall.Statfs_t
	err := syscall.Statfs(dir, &stat)
	return float64(stat.Bavail) * float64(stat.Bsize) / (1 << 30), err == nil
}
