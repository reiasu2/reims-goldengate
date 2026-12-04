//go:build !windows

package reimsenv

import (
	"os"
	"os/exec"
)

func startDonorProcess(cmd *exec.Cmd, _ *os.File) (*os.Process, func(), error) {
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return cmd.Process, func() { _ = cmd.Process.Kill() }, nil
}
