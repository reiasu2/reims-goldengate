//go:build linux || darwin

package goldengate

import "syscall"

func volumeID(dir string) (uint64, error) {
	var stat syscall.Stat_t
	err := syscall.Stat(dir, &stat)
	return uint64(stat.Dev), err
}

func freeGB(dir string) (float64, bool) {
	var stat syscall.Statfs_t
	err := syscall.Statfs(dir, &stat)
	return float64(stat.Bavail) * float64(stat.Bsize) / (1 << 30), err == nil
}
