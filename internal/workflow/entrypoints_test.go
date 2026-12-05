package workflow

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExecutableLongImport(t *testing.T) {
	exe := os.Getenv("GOLDENGATE_TEST_CLI_EXE")
	if exe == "" {
		t.Skip("set GOLDENGATE_TEST_CLI_EXE to the built standalone executable")
	}
	w, root, data := fixture(t)
	disk, efi := filepath.Join(root, "inputs", "disk=source.qcow2"), filepath.Join(root, "inputs", "EFI source")
	put(t, disk, string(qcowFixture()))
	for name, body := range map[string]string{
		"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "opencore",
		"EFI/OC/config.plist": efiConfig, "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist": "hao",
	} {
		put(t, filepath.Join(efi, filepath.FromSlash(name)), body)
	}

	t.Run("standalone long wait=false", func(t *testing.T) {
		t.Setenv("GOLDENGATE_FAKE_SLOW_CREATE", "31s")
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "--data-dir", data, "import", "name=Direct",
			"diskPath="+disk, "efiDir="+efi, "operationId=direct-long", "wait=false")
		progress, err := cmd.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Wait()
		defer cancel()
		stream := bufio.NewReader(progress)
		accepted, err := stream.ReadString('\n')
		if err != nil || strings.TrimSpace(accepted) != "direct-long accepted" {
			t.Fatalf("early receipt: %q, %v", accepted, err)
		}
		start := time.Now()
		live, err := w.operationStatus("direct-long")
		if err != nil || live.Status != "running" || live.Cancelable {
			t.Fatalf("another process could not inspect the operation: %+v, %v", live, err)
		}
		lines, err := io.ReadAll(stream)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("direct import failed: %v\n%s\n%s", err, stdout.String(), lines)
		}
		var final OperationResult
		if err := json.Unmarshal(stdout.Bytes(), &final); err != nil || final.Status != "done" || final.Operation.Result == nil ||
			final.Operation.Result.Name != "Direct" || time.Since(start) < 30*time.Second ||
			!bytes.Contains(lines, []byte("direct-long prepare 10%")) {
			t.Fatalf("direct import after %s: %s, stderr %s, %v", time.Since(start), stdout.String(), lines, err)
		}
		t.Logf("direct wait=false accepted early and returned done after %s", time.Since(start).Round(time.Millisecond))
	})

	t.Run("fixed public host", func(t *testing.T) {
		host := os.Getenv("GOLDENGATE_TEST_HOST_EXE")
		if host == "" {
			t.Skip("set GOLDENGATE_TEST_HOST_EXE to Reims-Go built at 95236d6")
		}
		stage := filepath.Join(root, "stage")
		for _, file := range []string{"plugin.json", "panel/index.html"} {
			body, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(file)))
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(stage, filepath.FromSlash(file)), string(body))
		}
		sidecarBinary, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := fakeWrite(filepath.Join(stage, "bin", "reims-goldengate.exe"), sidecarBinary); err != nil {
			t.Fatal(err)
		}
		runHost := func(args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, host, append([]string{"-data-root", root, "plugin"}, args...)...).CombinedOutput()
		}
		if out, err := runHost("link", stage); err != nil {
			t.Fatalf("link test package: %v\n%s", err, out)
		}
		if out, err := runHost("enable", "reims.goldengate"); err != nil {
			t.Fatalf("enable test package: %v\n%s", err, out)
		}
		invokeHost := func(id, wait string) ([]byte, error) {
			args := []string{"run", "reims.goldengate", "import", "name=" + id, "operationId=" + id,
				"diskPath=" + disk, "efiDir=" + efi, "targetDir=" + filepath.Join(root, id)}
			if wait != "" {
				args = append(args, "wait="+wait)
			}
			return runHost(args...)
		}

		t.Setenv("GOLDENGATE_FAKE_SLOW_CREATE", "")
		if out, err := invokeHost("HostShort", "true"); err != nil || !bytes.Contains(out, []byte(`"status": "done"`)) {
			t.Fatalf("short host wait: %v\n%s", err, out)
		}
		if out, err := runHost("run", "reims.goldengate", "import", "name=HostError", "operationId=HostError", "diskPath=missing",
			"efiDir="+efi, "wait=true"); err == nil || !bytes.Contains(out, []byte(`"HostError" error`)) {
			t.Fatalf("short failing host wait: %v\n%s", err, out)
		}
		if out, err := runHost("run", "reims.goldengate", "operation-status", "operationId=unknown"); err == nil ||
			!bytes.Contains(out, []byte(`GG_OPERATION_NOT_FOUND: operation "unknown" not found`)) {
			t.Fatalf("host stripped the not-found marker: %v\n%s", err, out)
		}

		t.Setenv("GOLDENGATE_FAKE_SLOW_CREATE", "31s")
		if out, err := invokeHost("HostAsync", ""); err != nil || !bytes.Contains(out, []byte(`"status": "running"`)) {
			t.Fatalf("default host invocation: %v\n%s", err, out)
		}
		if final, err := w.operationStatus("HostAsync"); err != nil || final.Status != "interrupted" {
			t.Fatalf("one-shot host did not shut down its accepted operation: %+v, %v", final, err)
		}
		start := time.Now()
		out, err := invokeHost("HostLong", "true")
		if err == nil || !strings.Contains(strings.ToLower(string(out)), "deadline exceeded") || time.Since(start) < 29*time.Second {
			t.Fatalf("host wait returned after %s: %v\n%s", time.Since(start), err, out)
		}
		if final, err := w.operationStatus("HostLong"); err != nil || final.Status != "interrupted" {
			t.Fatalf("timed-out host operation was not interrupted: %+v, %v", final, err)
		}
		t.Logf("Reims-Go 95236d6 wait=true timed out after %s: %s", time.Since(start).Round(time.Millisecond), strings.TrimSpace(string(out)))
	})

	t.Run("control C", func(t *testing.T) {
		t.Setenv("GOLDENGATE_FAKE_SLOW_CREATE", "31s")
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		target := filepath.Join(root, "direct-cancel")
		cmd := exec.CommandContext(ctx, exe, "--data-dir", data, "import", "name=Abort",
			"diskPath="+disk, "efiDir="+efi, "targetDir="+target, "operationId=Direct-Cancel")
		isolateInterruptConsole(cmd)
		progress, err := cmd.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Wait()
		defer cancel()
		stream := bufio.NewReader(progress)
		for {
			line, err := stream.ReadString('\n')
			if err != nil {
				t.Fatalf("did not reach import preparation: %q, %v", line, err)
			}
			if strings.Contains(line, "Direct-Cancel prepare 10%") {
				break
			}
		}
		// Let the fake reims-ctl create its scratch disk before interrupting the terminal.
		for {
			files, err := filepath.Glob(filepath.Join(root, ".goldengate-import-*", "vm", "disk.qcow2"))
			if err != nil {
				t.Fatal(err)
			}
			if len(files) > 0 {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("no staged disk to clean up")
			case <-time.After(50 * time.Millisecond):
			}
		}
		sendCLIInterrupt(t, cmd.Process)
		lines, err := io.ReadAll(stream)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 130 || !bytes.Contains(lines, []byte("canceled")) {
			t.Fatalf("interrupt returned %v\nstdout: %s\nstderr: %s", err, stdout.String(), lines)
		}
		var final OperationResult
		if err := json.Unmarshal(stdout.Bytes(), &final); err != nil || final.Status != "canceled" || final.Operation.Result != nil {
			t.Fatalf("interrupted CLI output: %s, %v", stdout.String(), err)
		}
		if saved, err := w.operationStatus("direct-cancel"); err != nil || saved.Status != "canceled" {
			t.Fatalf("interrupted CLI snapshot: %+v, %v", saved, err)
		}
		if files, err := filepath.Glob(filepath.Join(root, ".goldengate-import-*")); err != nil || len(files) != 0 {
			t.Fatalf("interrupted import left scratch directories: %v, %v", files, err)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("interrupted import reached its target: %v", err)
		}
	})
}
