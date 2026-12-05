//go:build unix

package workflow

import (
	"os"
	"os/exec"
	"testing"
)

func isolateInterruptConsole(*exec.Cmd) {}

func sendCLIInterrupt(t *testing.T, process *os.Process) {
	t.Helper()
	if err := process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
}
