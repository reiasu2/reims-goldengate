package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func TestMain(m *testing.M) {
	if os.Getenv("GG_TEST_ENTRYPOINT") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCLIAndManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Version     string
		Contributes struct{ Commands []map[string]json.RawMessage }
	}
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.Version != "0.1.0-alpha.11" {
		t.Fatalf("plugin version = %q, %v", manifest.Version, err)
	}
	for command, flag := range map[string]string{"set-vm-display-mode": "fixedDisplayMode", "set-vm-logging": "logsEnabled", "set-vm-boot-menu": "showBootMenu"} {
		found := false
		for _, contribution := range manifest.Contributes.Commands {
			if string(contribution["id"]) != fmt.Sprintf("%q", command) {
				continue
			}
			found = len(contribution) == 2 && len(contribution["title"]) > 0
		}
		args, err := parseCLI([]string{command, "name=golden", flag + "=false"})
		if !found || !strings.Contains(cliUsage, command) || !strings.Contains(cliUsage, flag) ||
			err != nil || args.command != command || args.params[strings.ToLower(flag)] != "false" {
			t.Fatalf("%s contribution or CLI arguments: %+v, %v", command, args, err)
		}
	}
}

func TestCLIStatusTargetBuild(t *testing.T) {
	root := t.TempDir()
	var out, stderr bytes.Buffer
	args := []string{"--data-dir", root, "status", "dataRoot=" + root, "targetBuild=26C62"}
	if code := runCLI(t.Context(), args, "", &out, &stderr); code != 0 {
		t.Fatalf("status exited %d: %s", code, stderr.String())
	}
	var status struct{ TargetBuild, TargetVersion string }
	if err := json.Unmarshal(out.Bytes(), &status); err != nil || status.TargetBuild != "26C62" || status.TargetVersion != "27.3" {
		t.Fatalf("unexpected target %+v, %v", status, err)
	}
	args[len(args)-1] = "targetBuild=invalid"
	if code := runCLI(t.Context(), args, "", &out, &stderr); code != 2 {
		t.Fatalf("invalid target exited %d: %s", code, stderr.String())
	}
}

func TestCLIDataDirPrecedence(t *testing.T) {
	base := t.TempDir()
	pointer := filepath.Join(base, "location.json")
	if err := os.WriteFile(pointer, []byte(`{"data_root":"~/host with spaces"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REIMS_GO_LOCATION_FILE", pointer)
	t.Setenv("REIMS_GO_DATA_ROOT", filepath.Join(base, "environment root"))
	t.Setenv("REIMS_GOLDENGATE_DATA_DIR", filepath.Join(base, "plugin environment"))
	exe := filepath.Join(base, "installed root", "plugins", "pkgs", reimsenv.PluginID, "0.1.0-alpha.3", "bin", "reims-goldengate.exe")
	asPluginDir := func(root string) string { return filepath.Join(root, "plugins", "data", reimsenv.PluginID) }
	assert := func(explicit, executable, want string) {
		t.Helper()
		if got, err := cliDataDir(explicit, executable); err != nil || got != want {
			t.Fatalf("cliDataDir(%q, %q) = %q, %v; want %q", explicit, executable, got, err, want)
		}
	}
	assert(filepath.Join(base, "explicit flag"), exe, filepath.Join(base, "explicit flag"))
	assert("", exe, filepath.Join(base, "plugin environment"))
	t.Setenv("REIMS_GOLDENGATE_DATA_DIR", "")
	assert("", exe, asPluginDir(filepath.Join(base, "environment root")))
	t.Setenv("REIMS_GO_DATA_ROOT", "")
	assert("", exe, asPluginDir(filepath.Join(base, "installed root")))
	copied := filepath.Join(base, "reims-goldengate.exe")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	assert("", copied, asPluginDir(filepath.Join(home, "host with spaces")))
	configDir := filepath.Join(base, "user config")
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", configDir)
	} else if runtime.GOOS == "darwin" {
		t.Setenv("HOME", base)
		configDir = filepath.Join(base, "Library", "Application Support")
	} else {
		t.Setenv("XDG_CONFIG_HOME", configDir)
	}
	if err := os.MkdirAll(filepath.Join(configDir, "reims-go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "reims-go", "location.json"), []byte(`{"data_root":"`+filepath.ToSlash(base)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REIMS_GO_LOCATION_FILE", "")
	assert("", copied, asPluginDir(base))
	t.Setenv("REIMS_GO_LOCATION_FILE", filepath.Join(base, "missing-location.json"))
	fallback, err := filepath.Abs(defaultDataRoot())
	if err != nil {
		t.Fatal(err)
	}
	assert("", copied, asPluginDir(fallback))
}

func TestCLIGPUImportLeavesProtectedDataDirectoryUntouched(t *testing.T) {
	root := t.TempDir()
	runtimeDir := filepath.Join(root, "runtimes", "c3f4008")
	shared := filepath.Join(root, "data", "reims-ctl")
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "manifest.json"), []byte(`{
		"kind":"reims-vgpu","commit":"c3f4008","full_commit":"c3f40085662c5d85682df33ac62afc6e7e33a96f",
		"platform":"windows-x86_64","schema_version":2,"origin":"official",
		"upstream_repo":"https://github.com/reims-go/reims-vgpu","capabilities":["bundled-wire2-rollback-v1"],
		"sha256":{"compat/wire2/manifest.json":"386d349f3571b22cd98edf473fdb4fd0d0678902bd088607000a5df8b677c18c"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	inactive := filepath.Join(root, "runtimes", "ddb1e2b")
	broken := filepath.Join(runtimeDir, "compat", "wire2")
	override := filepath.Join(root, "shared-override")
	for _, dir := range []string{inactive, broken, override} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("REIMS_CTL_DATA_DIR", override)
	cfg := filepath.Join(root, "reims-go.json")
	for _, tc := range []struct {
		name, dir, active string
		inject            bool
		wantEntries       int
	}{
		{"active", runtimeDir, "c3f4008", true, 2},
		{"inactive", inactive, "c3f4008", true, 0},
		{"broken Wire 2", broken, "c3f4008-wire2", true, 0},
		{"shared default without GPU", shared, "c3f4008", false, 0},
		{"shared override", override, "c3f4008", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(cfg, fmt.Appendf(nil, `{"active_runtime":%q}`, tc.active), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.dir == broken {
				if _, err := reimsenv.Resolve(root); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "Wire 2 child manifest") {
					t.Fatalf("broken Wire 2 fixture did not reach its missing child manifest: %v", err)
				}
			}
			var stdout, stderr bytes.Buffer
			code := runCLI(t.Context(), []string{"--data-dir", tc.dir, "import", "dataRoot=" + root, "name=golden",
				"diskPath=disk.qcow2", "openCorePath=boot.qcow2", fmt.Sprintf("injectReimsGPU=%t", tc.inject)}, "", &stdout, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), "inside protected runtime directory") {
				t.Fatalf("CLI exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			entries, err := os.ReadDir(tc.dir)
			if err != nil || len(entries) != tc.wantEntries || tc.dir == runtimeDir && (entries[0].Name() != "compat" || entries[1].Name() != "manifest.json") {
				t.Fatalf("CLI changed %s: %v, %v", tc.dir, entries, err)
			}
		})
	}
	t.Run("set-vm-boot-menu protected dir", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCLI(t.Context(), []string{"--data-dir", inactive, "set-vm-boot-menu", "dataRoot=" + root, "name=golden", "showBootMenu=true"}, "", &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "inside protected runtime directory") {
			t.Fatalf("CLI exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if entries, err := os.ReadDir(inactive); err != nil || len(entries) != 0 {
			t.Fatalf("set-vm-boot-menu changed %s: %v, %v", inactive, entries, err)
		}
	})
}

func TestCLIParsing(t *testing.T) {
	args, err := parseCLI([]string{"import", `diskPath=E:\VM Files\file=original.qcow2`, "operationId=with-id", "--data-dir", "local plugin dir"})
	if err != nil || args.command != "import" || args.dataDir != "local plugin dir" ||
		args.params["diskpath"] != `E:\VM Files\file=original.qcow2` || args.params["operationid"] != "with-id" {
		t.Fatalf("parsed CLI: %+v, %v", args, err)
	}
	for _, args := range [][]string{
		{"--data-dir", "dir"}, {"--data-dir"}, {"--data-dir", "--help"}, {"status", "--bad"},
		{"status", "invalid"}, {"status", "=x"}, {"status", "a=1", "A=2"},
		{"--data-dir", "a", "status", "--data-dir", "b"},
	} {
		if _, err := parseCLI(args); err == nil {
			t.Errorf("accepted malformed CLI: %v", args)
		}
	}
}

func TestCLIResultAndExitCodes(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	t.Setenv("REIMS_GO_DATA_ROOT", "")
	exe := filepath.Join(data, "copied.exe")
	for _, tc := range []struct {
		name, wantErr string
		args          []string
		code          int
		output        bool
	}{
		{"status", "", []string{"status", "dataRoot=" + filepath.Join(data, "unavailable runtime")}, 0, true},
		{"unknown", "Usage:", []string{"wrong-command"}, 2, false},
		{"bad operation id", "invalid operationId", []string{"cancel", "operationId=../x"}, 2, false},
		{"bad wait", "invalid syntax", []string{"import", "name=VM", "diskPath=x", "efiDir=x", "wait=value"}, 2, false},
		{"missing operation", "GG_OPERATION_NOT_FOUND", []string{"operation-status", "operationId=missing"}, 1, false},
		{"failed direct import", "error:", []string{"import", "name=VM", "diskPath=x", "efiDir=x", "operationId=failed", "dataRoot=" + data}, 1, true},
		{"accepted direct import", "async accepted", []string{"import", "name=VM", "diskPath=x", "efiDir=x", "operationId=async", "wait=false", "dataRoot=" + data}, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(ctx, append([]string{"--data-dir", data}, tc.args...), exe, &stdout, &stderr)
			if code != tc.code || (stdout.Len() > 0) != tc.output || !strings.Contains(stderr.String(), tc.wantErr) {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
			if tc.output {
				var result map[string]json.RawMessage
				if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
					t.Fatalf("stdout is not a single JSON object: %v", err)
				}
				if tc.args[0] == "import" && string(result["status"]) != `"error"` {
					t.Fatalf("direct import did not return terminal JSON: %s", stdout.Bytes())
				}
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	var stdout, stderr bytes.Buffer
	if code := runCLI(canceled, []string{"--data-dir", data, "import", "name=VM", "diskPath=x", "efiDir=x"}, exe, &stdout, &stderr); code != 130 || stdout.Len() != 0 {
		t.Fatalf("interrupt before start: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestExecutableWithoutArgsUsesFramedRPC(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), "GG_TEST_ENTRYPOINT=1", "REIMS_GO_DATA_ROOT=")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cancel()
	defer input.Close()
	reader := bufio.NewReader(stdout)
	call := func(method string, params interface{}) json.RawMessage {
		t.Helper()
		body, err := json.Marshal(map[string]interface{}{"id": 1, "jsonrpc": "2.0", "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(input, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			t.Fatal(err)
		}
		var size int
		header, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Sscanf(header, "Content-Length: %d", &size); err != nil {
			t.Fatalf("unexpected stdout: %q", header)
		}
		if line, err := reader.ReadString('\n'); line != "\r\n" || err != nil {
			t.Fatalf("malformed frame separator: %q, %v", line, err)
		}
		response := make([]byte, size)
		if _, err := io.ReadFull(reader, response); err != nil {
			t.Fatal(err)
		}
		var message struct{ Result, Error json.RawMessage }
		if err := json.Unmarshal(response, &message); err != nil || message.Error != nil {
			t.Fatalf("bad response for %s: %q, %v", method, response, err)
		}
		return message.Result
	}
	data := t.TempDir()
	if result := call("plugin/initialize", map[string]string{"dataDir": data}); !bytes.Contains(result, []byte(`"pluginApi":"1.2.0"`)) {
		t.Fatalf("initialize: %s", result)
	}
	result := call("command/invoke", map[string]interface{}{"command": "status", "args": map[string]string{"dataRoot": filepath.Join(data, "runtime missing")}})
	var status struct {
		SourceInputsDir     string   `json:"sourceInputsDir"`
		SourceInputsMissing []string `json:"sourceInputsMissing"`
		ActiveOperation     json.RawMessage
	}
	if err := json.Unmarshal(result, &status); err != nil || status.SourceInputsDir != filepath.Join(data, "cache", "source-inputs") ||
		len(status.SourceInputsMissing) != 4 || string(status.ActiveOperation) != "null" {
		t.Fatalf("status: %s, %v", result, err)
	}
	if result := call("plugin/shutdown", nil); string(result) != "null" {
		t.Fatalf("shutdown: %s", result)
	}
	if tail, err := io.ReadAll(reader); err != nil || len(tail) != 0 {
		t.Fatalf("extra stdout: %q, %v", tail, err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("process exited with %v: %s", err, stderr.String())
	}
}
