package reimsenv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const PluginID = "reims.goldengate"
const macOSDriver = "builtin.driver.reims-macos"

type Settings struct {
	App struct {
		DataRoot string `json:"data_root"`
	} `json:"app_settings"`
	VMs map[string]struct {
		SSHUser string `json:"ssh_user"`
	} `json:"vm_settings"`
}

func Locate(dataDir, explicit string) (string, Settings, error) {
	var settings Settings
	var inferred string
	for dir := filepath.Clean(dataDir); dataDir != ""; dir = filepath.Dir(dir) {
		if strings.EqualFold(filepath.Base(dir), "plugins") {
			inferred = filepath.Dir(dir)
			break
		}
		if exists(filepath.Join(dir, "reims-go.json")) || exists(filepath.Join(dir, "config.json")) {
			inferred = dir
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	env := os.Getenv("REIMS_GO_DATA_ROOT")
	settingsRoot := inferred
	if settingsRoot == "" {
		settingsRoot = env
	}
	if settingsRoot == "" {
		settingsRoot = explicit
	}
	if settingsRoot != "" {
		var state struct{ Plugins map[string]Settings }
		err := readJSON(filepath.Join(settingsRoot, "plugins", "state.json"), &state)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", settings, err
		}
		settings = state.Plugins[PluginID]
	}
	root := explicit
	if root == "" {
		root = settings.App.DataRoot
	}
	if root == "" {
		root = env
	}
	if root == "" {
		root = inferred
	}
	if root == "" {
		return "", settings, errors.New("Reims-Go data root is unavailable")
	}
	root, err := AbsolutePath(root)
	return root, settings, err
}

func AbsolutePath(path string) (string, error) {
	return filepath.Abs(expandHome(path))
}

type Runtime struct {
	Commit, Dir, Ctl, Util, QEMU, QemuImg, Compiler string
	DataDir, RegistryDir, FirmwareDir, TempDir      string
	Env                                             []string
	DisplayFixedModeSupported                       bool
}

func Resolve(root string) (Runtime, error) {
	var cfg struct {
		Active string `json:"active_runtime"`
	}
	err := readJSON(filepath.Join(root, "reims-go.json"), &cfg)
	if errors.Is(err, os.ErrNotExist) {
		err = readJSON(filepath.Join(root, "config.json"), &cfg)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Runtime{}, err
	}
	base := filepath.Join(root, "runtimes")
	type installed struct {
		Commit       string
		Kind         string
		Dir          string                  `json:"-"`
		Capabilities json.RawMessage         `json:"capabilities"`
		Patches      []struct{ Name string } `json:"patches"`
		FixedMode    bool                    `json:"-"`
	}
	var runtimes []installed
	read := func(parent, kind string) error {
		dirs, err := os.ReadDir(parent)
		if err != nil {
			return err
		}
		for _, entry := range dirs {
			if !entry.IsDir() || strings.HasSuffix(entry.Name(), ".tmp") {
				continue
			}
			item := installed{Dir: filepath.Join(parent, entry.Name()), Kind: kind}
			if readJSON(filepath.Join(item.Dir, "manifest.json"), &item) != nil || item.Kind != "reims-vgpu" {
				continue
			}
			if item.Capabilities == nil {
				for _, patch := range item.Patches {
					if strings.Contains(strings.ToLower(patch.Name), "display-fixed-mode") {
						item.FixedMode = true
						break
					}
				}
			} else {
				var capabilities []string
				if json.Unmarshal(item.Capabilities, &capabilities) != nil {
					continue
				}
				item.FixedMode = slices.ContainsFunc(capabilities, func(capability string) bool {
					return strings.EqualFold(strings.TrimSpace(capability), "display-fixed-mode")
				})
			}
			if item.Commit == "" {
				item.Commit = entry.Name()
			}
			runtimes = append(runtimes, item)
		}
		return nil
	}
	if err := read(base, "reims-vgpu"); err != nil {
		return Runtime{}, fmt.Errorf("read Reims-Go runtimes: %w", err)
	}
	if err := read(filepath.Join(base, "reims-vgpu"), "reims-vgpu"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Runtime{}, err
	}
	current := slices.IndexFunc(runtimes, func(rt installed) bool {
		return cfg.Active == rt.Commit || cfg.Active == rt.Kind+"/"+rt.Commit
	})
	if current < 0 && len(runtimes) == 1 {
		current = 0
	}
	if current < 0 {
		return Runtime{}, errors.New("no active reims-vgpu runtime")
	}
	item := runtimes[current]
	bin, qemuBin := filepath.Join(item.Dir, "bin"), filepath.Join(item.Dir, "qemu", "bin")
	exe := func(dir, name string) string {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		return filepath.Join(dir, name)
	}
	r := Runtime{
		DisplayFixedModeSupported: item.FixedMode,
		Dir:                       item.Dir, Commit: item.Commit, Ctl: exe(bin, "reims-ctl"), Util: exe(bin, "reims-util"),
		QEMU: exe(qemuBin, "qemu-system-x86_64"), QemuImg: exe(qemuBin, "qemu-img"),
		Compiler: exe(qemuBin, "reims-vgpu-compile"), DataDir: filepath.Join(root, "data", "reims-ctl"),
		RegistryDir: filepath.Join(root, "config", "reims-ctl"), TempDir: filepath.Join(root, "tmp"),
	}
	if path := os.Getenv("REIMS_CTL_CONFIG_DIR"); path != "" {
		r.RegistryDir, err = filepath.Abs(path)
		if err != nil {
			return Runtime{}, err
		}
	}
	if path := os.Getenv("REIMS_CTL_DATA_DIR"); path != "" {
		r.DataDir, err = filepath.Abs(path)
		if err != nil {
			return Runtime{}, err
		}
	}
	for _, dir := range []string{bin, filepath.Join(item.Dir, "qemu", "share"), filepath.Join(item.Dir, "qemu", "share", "firmware"), item.Dir} {
		if exists(filepath.Join(dir, "OVMF_CODE.fd")) && exists(filepath.Join(dir, "OVMF_VARS.fd")) {
			r.FirmwareDir = dir
			break
		}
	}
	r.Env = ApplyEnvChanges(os.Environ(), map[string]string{
		"PATH":           bin + string(os.PathListSeparator) + qemuBin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"REIMS_CTL_QEMU": r.QEMU, "REIMS_CTL_CONFIG_DIR": r.RegistryDir, "REIMS_CTL_DATA_DIR": r.DataDir,
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "TEMP": r.TempDir, "TMP": r.TempDir, "TMPDIR": r.TempDir,
	}, nil)
	return r, nil
}

func (r Runtime) Check(ctx context.Context) error {
	for _, path := range []string{r.Ctl, r.Util, r.QemuImg, r.QEMU, r.Compiler} {
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("active runtime tool is missing: %s", path)
		}
	}
	out, err := r.Control(ctx, "create", "--help")
	if err != nil {
		return err
	}
	fields := strings.Fields(string(out))
	if !slices.Contains(fields, "--opencore") || !slices.Contains(fields, "--disk") {
		return errors.New("active runtime does not support create --opencore and --disk")
	}
	out, err = r.Tool(ctx, "", r.QEMU, "-device", "help")
	if err != nil {
		return err
	}
	if !strings.Contains(string(out), "reims-graphics-pci") {
		return errors.New("active runtime does not provide reims-graphics-pci")
	}
	return nil
}

func (r Runtime) Control(ctx context.Context, args ...string) ([]byte, error) {
	return r.Tool(ctx, "", r.Ctl, args...)
}

func (r Runtime) Tool(ctx context.Context, dir, exe string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir, cmd.Env = dir, r.Env
	configureCmd(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", filepath.Base(exe), args[0], errors.Join(ctx.Err(), err), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func readJSON[T interface{}](path string, out *T) error {
	raw, err := readVMMetadata(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), out); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) || path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimLeft(path[1:], "/\\"))
		}
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sameFilePath(a, b string) bool {
	if sameDonorPath(a, b) {
		return true
	}
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}
