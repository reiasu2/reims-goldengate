package reimsenv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	Commit, FullCommit, CtlSHA256              string
	Dir, Ctl, Util, QEMU, QemuImg, Compiler    string
	KextCacheDir                               string
	DataDir, RegistryDir, FirmwareDir, TempDir string
	legacyCommitInferred                       bool
	Env                                        []string
	RunTool                                    func(context.Context, []string, string, string, ...string) ([]byte, error)
	DisplayFixedModeSupported                  bool
}

const (
	wire2Suffix       = "-wire2"
	wire2ManifestPath = "compat/wire2/manifest.json"
	wire2TreeSHA      = "6f541a6e7bdc478bcb06dbf0589459fc2fe10c6be25af2081352077f43797b75"
	wire2ManifestSHA  = "386d349f3571b22cd98edf473fdb4fd0d0678902bd088607000a5df8b677c18c"
	wire2Commit       = "d9c9bbb7e87844d1a1981440c10e453c6eda56a9"
)

type runtimeManifest struct {
	Commit, Kind, Platform string
	FullCommit             string `json:"full_commit"`
	SchemaVersion          int    `json:"schema_version"`
	Origin                 string
	UpstreamRepo           string `json:"upstream_repo"`
	SuspendCompatID        string `json:"suspend_compat_id"`
	MetalCommit            string `json:"metal2vulkan_commit"`
	QEMUCommit             string `json:"vendor_qemu_commit"`
	UtilCommit             string `json:"util_commit"`
	SHA256                 map[string]string
	Capabilities           json.RawMessage
	Patches                []struct{ Name string }
}

type runtimeToolPaths struct {
	ctl, util, qemu, image, compiler string
}

func runtimeTools() runtimeToolPaths {
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	return runtimeToolPaths{
		"bin/reims-ctl" + suffix, "bin/reims-util" + suffix, "qemu/bin/qemu-system-x86_64" + suffix,
		"qemu/bin/qemu-img" + suffix, "qemu/bin/reims-vgpu-compile" + suffix,
	}
}

func Resolve(root string) (Runtime, error) {
	return resolveRuntime(root, wire2ManifestSHA, wire2TreeSHA)
}

func resolveRuntime(root, manifestSHA, treeSHA string) (Runtime, error) {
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
		runtimeManifest
		Dir            string
		FixedMode      bool
		CommitInferred bool
	}
	var runtimes []installed
	read := func(parent, kind string) error {
		dirs, err := os.ReadDir(parent)
		if err != nil {
			return err
		}
		for _, entry := range dirs {
			if !entry.IsDir() || strings.HasSuffix(entry.Name(), ".tmp") || strings.HasSuffix(entry.Name(), wire2Suffix) {
				continue
			}
			item := installed{Dir: filepath.Join(parent, entry.Name()), runtimeManifest: runtimeManifest{Kind: kind}}
			if readJSON(filepath.Join(item.Dir, "manifest.json"), &item.runtimeManifest) != nil || item.Kind != "reims-vgpu" {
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
				item.CommitInferred = true
			}
			runtimes = append(runtimes, item)
		}
		return nil
	}
	tool := runtimeTools()
	selection := strings.TrimPrefix(cfg.Active, "reims-vgpu/")
	parent, wire2 := strings.CutSuffix(selection, wire2Suffix)
	var item installed
	if wire2 {
		item.Dir = filepath.Join(base, parent, "compat", "wire2")
		item.runtimeManifest, err = readWire2Manifest(base, parent, manifestSHA, tool)
		if err != nil {
			return Runtime{}, fmt.Errorf("selected runtime %s: %w", selection, err)
		}
		if err := verifyWire2Tree(item.Dir, treeSHA); err != nil {
			return Runtime{}, fmt.Errorf("selected runtime %s: %w", selection, err)
		}
		item.Commit = selection
		var capabilities []string
		if err := json.Unmarshal(item.Capabilities, &capabilities); err != nil {
			return Runtime{}, fmt.Errorf("selected runtime %s capabilities: %w", selection, err)
		}
		item.FixedMode = slices.ContainsFunc(capabilities, func(capability string) bool {
			return strings.EqualFold(strings.TrimSpace(capability), "display-fixed-mode")
		})
	} else {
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
		item = runtimes[current]
	}
	bin, qemuBin := filepath.Join(item.Dir, "bin"), filepath.Join(item.Dir, "qemu", "bin")
	r := Runtime{
		DisplayFixedModeSupported: item.FixedMode,
		legacyCommitInferred:      item.CommitInferred,
		Dir:                       item.Dir, Commit: item.Commit, FullCommit: item.FullCommit, CtlSHA256: item.SHA256[tool.ctl],
		Ctl: filepath.Join(item.Dir, tool.ctl), Util: filepath.Join(item.Dir, tool.util),
		QEMU: filepath.Join(item.Dir, tool.qemu), QemuImg: filepath.Join(item.Dir, tool.image),
		Compiler: filepath.Join(item.Dir, tool.compiler), DataDir: filepath.Join(root, "data", "reims-ctl"),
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
		"REIMS_CTL_QEMU": r.QEMU, "REIMS_CTL_UTIL": r.Util, "REIMS_CTL_CONFIG_DIR": r.RegistryDir, "REIMS_CTL_DATA_DIR": r.DataDir,
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "TEMP": r.TempDir, "TMP": r.TempDir, "TMPDIR": r.TempDir,
	}, nil)
	return r, nil
}

func readWire2Manifest(base, parent, manifestSHA string, tool runtimeToolPaths) (runtimeManifest, error) {
	var child runtimeManifest
	prefix, revision, revised := strings.Cut(parent, "-p")
	if len(prefix) < 7 || len(prefix) > 40 || strings.Trim(prefix, "0123456789abcdef") != "" ||
		revised && (revision == "" || revision[0] == '0' || strings.Trim(revision, "0123456789") != "") {
		return child, errors.New("invalid Wire 2 parent ID")
	}
	if err := checkRuntimePath(base, parent, false); err != nil {
		return child, fmt.Errorf("Wire 2 parent package: %w", err)
	}
	dir := filepath.Join(base, parent)
	if err := checkRuntimePath(dir, "manifest.json", true); err != nil {
		return child, fmt.Errorf("Wire 2 parent manifest: %w", err)
	}
	outer := runtimeManifest{Kind: "reims-vgpu"}
	if err := readJSON(filepath.Join(dir, "manifest.json"), &outer); err != nil {
		return child, err
	}
	var capabilities []string
	if err := json.Unmarshal(outer.Capabilities, &capabilities); err != nil {
		return child, fmt.Errorf("read Wire 2 parent capabilities: %w", err)
	}
	providesWire2 := slices.ContainsFunc(capabilities, func(capability string) bool {
		return strings.EqualFold(strings.TrimSpace(capability), "bundled-wire2-rollback-v1")
	})
	if outer.Kind != "reims-vgpu" || outer.Commit != parent || !strings.HasPrefix(outer.FullCommit, prefix) ||
		len(outer.FullCommit) != 40 || strings.Trim(outer.FullCommit, "0123456789abcdef") != "" ||
		outer.Platform != "windows-x86_64" || outer.SchemaVersion != 2 || outer.Origin != "" && outer.Origin != "official" ||
		outer.UpstreamRepo != "https://github.com/reims-go/reims-vgpu" && outer.UpstreamRepo != "https://git.lzgzxs.xyz/reims-go/reims-vgpu" ||
		!providesWire2 || !strings.EqualFold(outer.SHA256[wire2ManifestPath], manifestSHA) {
		return child, errors.New("unrecognized Wire 2 bundle declaration in the parent manifest")
	}
	if err := checkRuntimePath(dir, wire2ManifestPath, true); err != nil {
		return child, fmt.Errorf("Wire 2 child manifest: %w", err)
	}
	path := filepath.Join(dir, wire2ManifestPath)
	raw, err := os.ReadFile(path)
	if err != nil {
		return child, fmt.Errorf("read Wire 2 child manifest: %w", err)
	}
	if !strings.EqualFold(fmt.Sprintf("%x", sha256.Sum256(raw)), manifestSHA) {
		return child, errors.New("Wire 2 child manifest SHA-256 does not match the parent manifest")
	}
	child.Kind = "reims-vgpu"
	if err := json.Unmarshal(raw, &child); err != nil {
		return child, fmt.Errorf("read Wire 2 child manifest: %w", err)
	}
	if child.Kind != "reims-vgpu" || child.Commit != wire2Commit[:7] || child.FullCommit != wire2Commit || child.SuspendCompatID != wire2Commit[:7] ||
		child.MetalCommit != "ea2656f72ac572f98c8fdb76490fd96e9e81b833" || child.QEMUCommit != "e6d7cb7422cd85b5afcec1cf7206d37a638f7f39" ||
		child.UtilCommit != "c363a029b1a9bce696184b3247e6465aa11321bc" {
		return child, errors.New("unexpected Wire 2 child commit or component version")
	}
	childDir := filepath.Dir(path)
	for _, name := range []string{tool.ctl, tool.util, tool.qemu, tool.image, tool.compiler} {
		if err := checkRuntimePath(childDir, name, true); err != nil {
			return child, fmt.Errorf("Wire 2 tool %s: %w", name, err)
		}
		if err := verifyRuntimeTool(filepath.Join(childDir, name), child.SHA256[name]); err != nil {
			return child, err
		}
	}
	return child, nil
}

func checkRuntimePath(dir, path string, file bool) error {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		expectFile := file && i == len(parts)-1
		if runtimeRedirect(info) {
			return fmt.Errorf("unexpected link or reparse point at %s", dir)
		}
		if expectFile && !info.Mode().IsRegular() || !expectFile && !info.IsDir() {
			return fmt.Errorf("invalid runtime package path %s", dir)
		}
	}
	return nil
}

// The release digest hashes sorted, slash-separated paths and each file's binary SHA-256.
func verifyWire2Tree(dir, want string) error {
	root, err := openRuntimeDir(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	var names []string
	sums := make(map[string][]byte)
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if runtimeRedirect(info) {
			return fmt.Errorf("unexpected link or reparse point at %s", path)
		}
		if info.IsDir() {
			return nil
		}
		file, err := openRuntimeFile(root, filepath.FromSlash(path), info)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
		names = append(names, path)
		sums[path] = hash.Sum(nil)
		return nil
	})
	if err != nil {
		return err
	}
	slices.Sort(names)
	tree := sha256.New()
	for _, name := range names {
		io.WriteString(tree, name)
		tree.Write([]byte{0})
		tree.Write(sums[name])
	}
	if fmt.Sprintf("%x", tree.Sum(nil)) != want {
		return fmt.Errorf("runtime files in %s do not match the verified Wire 2 release", dir)
	}
	return nil
}

func openRuntimeDir(path string) (*os.Root, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if runtimeRedirect(info) {
		return nil, fmt.Errorf("unexpected link or reparse point at %s", path)
	}
	return os.OpenRoot(path)
}

func openRuntimeFile(root *os.Root, path string, info os.FileInfo) (*os.File, error) {
	if runtimeRedirect(info) {
		return nil, fmt.Errorf("unexpected link or reparse point at %s", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular runtime file: %s", path)
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err == nil && (!opened.Mode().IsRegular() || runtimeRedirect(opened) || !os.SameFile(info, opened)) {
		err = fmt.Errorf("runtime file changed while opening %s", path)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func verifyRuntimeTool(path, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("read Wire 2 tool %s: %w", path, err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("hash Wire 2 tool %s: %w", path, err)
	}
	if !strings.EqualFold(fmt.Sprintf("%x", hash.Sum(nil)), expected) {
		return fmt.Errorf("Wire 2 tool %s SHA-256 does not match the child manifest", path)
	}
	return nil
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
	if r.RunTool != nil {
		return r.RunTool(ctx, r.Env, dir, exe, args...)
	}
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
