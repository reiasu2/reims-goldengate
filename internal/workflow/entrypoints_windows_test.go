package workflow

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
)

const createNewConsole = 0x10

func isolateInterruptConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole, HideWindow: true}
}

func sendCLIInterrupt(t *testing.T, process *os.Process) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sender := exec.CommandContext(t.Context(), exe, "-test.run=^TestSendConsoleInterrupt$")
	sender.Env = append(os.Environ(), "GG_TEST_CONSOLE_TARGET="+strconv.Itoa(process.Pid))
	if raw, err := sender.CombinedOutput(); err != nil {
		t.Fatalf("generate Ctrl+C in the isolated console: %v\n%s", err, raw)
	}
}

func TestSendConsoleInterrupt(t *testing.T) {
	target := os.Getenv("GG_TEST_CONSOLE_TARGET")
	if target == "" {
		return
	}
	pid, err := strconv.Atoi(target)
	if err != nil {
		t.Fatal(err)
	}
	operationKernel32.NewProc("FreeConsole").Call()
	if ok, _, err := operationKernel32.NewProc("AttachConsole").Call(uintptr(pid)); ok == 0 {
		t.Fatal(err)
	}
	defer operationKernel32.NewProc("FreeConsole").Call()
	if ok, _, err := operationKernel32.NewProc("SetConsoleCtrlHandler").Call(0, 1); ok == 0 {
		t.Fatal(err)
	}
	if ok, _, err := operationKernel32.NewProc("GenerateConsoleCtrlEvent").Call(0, 0); ok == 0 {
		t.Fatal(err)
	}
}
