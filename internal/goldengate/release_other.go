//go:build !windows

package goldengate

import "os"

func isRegularReleaseAsset(info os.FileInfo) bool { return info.Mode().IsRegular() }
