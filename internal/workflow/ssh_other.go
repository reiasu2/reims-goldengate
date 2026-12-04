//go:build !windows

package workflow

import "os/exec"

func configureSSH(*exec.Cmd) {}
