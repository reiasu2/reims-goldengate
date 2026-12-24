package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/reimsenv"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
	"github.com/reims-go/reims-goldengate/internal/workflow"
)

const cliUsage = "Usage: reims-goldengate.exe [--data-dir <dir>] <command> [key=value ...]\n" +
	"Commands: status, pick-path, inspect-ipsw, build, import, operation-status, cancel, launch-vm, repair-opencore, set-vm-disk-controller, set-vm-display-mode, set-vm-logging, set-vm-boot-menu, clear-cache\n" +
	"IPSW verification: verify=true (inspect-ipsw, reads the full file)\n" +
	"Target macOS build: targetBuild=26B131|26C62 (status, build, import). Defaults to the local IPSW build or 26B131.\n" +
	"Import requires matching boot files. Custom releaseManifestPath is only available for 26B131.\n" +
	"Display option: fixedDisplayMode=true|false (build, import, launch-vm, set-vm-display-mode)\n" +
	"Logging option: logsEnabled=true|false (build, import, set-vm-logging)\n" +
	"Boot menu option: showBootMenu=true|false (build, import, set-vm-boot-menu)"

type cliArgs struct {
	dataDir string
	command string
	params  map[string]string
	help    bool
}

func parseCLI(args []string) (cliArgs, error) {
	result := cliArgs{params: make(map[string]string)}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help":
			result.help = true
			return result, nil
		case arg == "--data-dir":
			if result.dataDir != "" {
				return cliArgs{}, errors.New("--data-dir was given more than once")
			}
			if i+1 == len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "-") {
				return cliArgs{}, errors.New("--data-dir requires a directory")
			}
			i++
			result.dataDir = args[i]
		case strings.HasPrefix(arg, "-"):
			return cliArgs{}, fmt.Errorf("unknown option %q", arg)
		case result.command == "":
			if arg == "" || strings.Contains(arg, "=") {
				return cliArgs{}, fmt.Errorf("expected a command, got %q", arg)
			}
			result.command = arg
		default:
			key, value, ok := strings.Cut(arg, "=")
			if !ok || key == "" || strings.ContainsAny(key, " \t\r\n") {
				return cliArgs{}, fmt.Errorf("expected key=value, got %q", arg)
			}
			key = strings.ToLower(key)
			if _, duplicate := result.params[key]; duplicate {
				return cliArgs{}, fmt.Errorf("argument %q was given more than once", key)
			}
			result.params[key] = value
		}
	}
	if result.command == "" {
		return cliArgs{}, errors.New("a command is required")
	}
	return result, nil
}

func cliDataDir(explicit, exe string) (string, error) {
	if explicit == "" {
		explicit = os.Getenv("REIMS_GOLDENGATE_DATA_DIR")
	}
	if explicit != "" {
		return reimsenv.AbsolutePath(explicit)
	}
	root := os.Getenv("REIMS_GO_DATA_ROOT")
	if root == "" {
		root = installedRoot(exe)
	}
	if root == "" {
		location := os.Getenv("REIMS_GO_LOCATION_FILE")
		if location == "" {
			if configDir, err := os.UserConfigDir(); err == nil {
				location = filepath.Join(configDir, "reims-go", "location.json")
			}
		}
		if location != "" {
			var pointer struct {
				DataRoot string `json:"data_root"`
			}
			if raw, err := os.ReadFile(location); err == nil && json.Unmarshal(raw, &pointer) == nil {
				root = pointer.DataRoot
			}
		}
	}
	if root == "" {
		root = defaultDataRoot()
	}
	root, err := reimsenv.AbsolutePath(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "plugins", "data", reimsenv.PluginID), nil
}

func installedRoot(exe string) string {
	if !filepath.IsAbs(exe) {
		return ""
	}
	dir := exe
	for _, name := range [...]string{"reims-goldengate.exe", "bin", "", reimsenv.PluginID, "pkgs", "plugins"} {
		if filepath.Dir(dir) == dir || name != "" && !strings.EqualFold(filepath.Base(dir), name) {
			return ""
		}
		dir = filepath.Dir(dir)
	}
	return dir
}

func defaultDataRoot() string {
	if runtime.GOOS == "windows" {
		if stat, err := os.Stat(`D:\`); err == nil && stat.IsDir() {
			return `D:\Data\reims-go`
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "reims-go-data")
}

func runCLI(ctx context.Context, argv []string, exe string, stdout, stderr io.Writer) int {
	args, err := parseCLI(argv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprintln(stderr, cliUsage)
		return 2
	}
	if args.help {
		fmt.Fprintln(stdout, cliUsage)
		return 0
	}
	pluginDataDir, err := cliDataDir(args.dataDir, exe)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	w := workflow.New(func() string { return pluginDataDir })
	defer w.Close()

	long := args.command == "build" || args.command == "import"
	if long {
		if _, ok := args.params["wait"]; !ok {
			args.params["wait"] = "true"
		}
		if args.params["operationid"] == "" {
			args.params["operationid"] = "op-" + rand.Text()
		}
	}
	var raw []byte
	if args.command == "clear-cache" {
		var params struct {
			Scopes []string `json:"scopes"`
		}
		if scopes, ok := args.params["scopes"]; ok {
			params.Scopes = strings.Split(scopes, ",")
		}
		raw, err = json.Marshal(params)
	} else {
		raw, err = json.Marshal(args.params)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var accepted chan string
	var stop, outputDone chan struct{}
	if long {
		accepted = make(chan string)
		stop, outputDone = make(chan struct{}), make(chan struct{})
		go func() {
			defer close(outputDone)
			reportProgress(w, args.params["operationid"], accepted, stop, stderr)
		}()
	}
	result, invokeErr := w.Invoke(ctx, args.command, raw)
	if long {
		if receipt, ok := result.(workflow.OperationResult); ok && receipt.Status == "running" {
			accepted <- receipt.OperationID
			result, invokeErr = receipt.Wait()
		}
		close(stop)
		<-outputDone
	}

	final, isOperation := result.(workflow.OperationResult)
	hasOperation := isOperation && final.OperationID != ""
	if invokeErr == nil || hasOperation {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	if invokeErr == nil {
		return 0
	}
	fmt.Fprintln(stderr, invokeErr)
	rpc, rpcError := errors.AsType[*sidecar.RPCError](invokeErr)
	if !hasOperation && rpcError && (rpc.Code == -32602 || rpc.Code == sidecar.MethodNotFound) {
		fmt.Fprintln(stderr, cliUsage)
		return 2
	}
	if errors.Is(invokeErr, context.Canceled) || hasOperation && final.Status == "canceled" && ctx.Err() != nil && rpcError {
		return 130
	}
	return 1
}

func reportProgress(w *workflow.Workflow, id string, accepted <-chan string, stop <-chan struct{}, out io.Writer) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	var previous string
	for {
		select {
		case id := <-accepted:
			fmt.Fprintf(out, "%s accepted\n", id)
		case <-ticker.C:
			if state := w.LocalOperation(id); state != nil {
				line := fmt.Sprintf("%s %s %d%% %s", state.OperationID, state.Step, state.Progress, state.Message)
				if line != previous {
					fmt.Fprintln(out, line)
					previous = line
				}
			}
		case <-stop:
			return
		}
	}
}
