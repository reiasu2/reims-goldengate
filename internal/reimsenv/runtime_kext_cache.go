package reimsenv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const kextCacheVersion = "v1"
const kextPublishLock = kextCacheVersion + ".publish.lock"

// CheckPluginDataPath protects host storage independently of runtime selection.
func CheckPluginDataPath(dataDir, operationDir, hostRoot string) error {
	protected := protectedHostDirs(hostRootsForPluginData(dataDir, hostRoot))
	paths := []string{dataDir, operationDir}
	if dataDir != "" {
		paths = append(paths, filepath.Join(dataDir, "cache"))
	}
	if err := checkPrivatePaths(protected, paths...); err != nil {
		return err
	}
	if operationDir != "" {
		return checkProtectedCacheLink(protected, filepath.Join(operationDir, ".writer.lock"))
	}
	return nil
}

func hostRootsForPluginData(dataDir, explicitRoot string) []string {
	var roots []string
	add := func(root string) {
		if root == "" {
			return
		}
		if abs, err := AbsolutePath(root); err == nil {
			root = abs
		}
		if !slices.ContainsFunc(roots, func(existing string) bool { return sameDonorPath(existing, root) }) {
			roots = append(roots, root)
		}
	}
	add(explicitRoot)
	add(os.Getenv("REIMS_GO_DATA_ROOT"))
	if dataDir != "" {
		add(inferDataRoot(dataDir))
		if resolved, err := resolveCachePath(dataDir); err == nil {
			add(inferDataRoot(resolved))
		}
	}
	return roots
}

func protectedHostDirs(roots []string) []string {
	protected := []string{os.Getenv("REIMS_CTL_DATA_DIR")}
	for _, root := range roots {
		protected = append(protected, filepath.Join(root, "runtimes"), filepath.Join(root, "data", "reims-ctl"))
	}
	return protected
}

func (r Runtime) checkPrivateKextPath() error {
	if r.KextCacheDir == "" {
		return nil
	}
	protected := r.kextProtectedPaths()
	if err := checkPrivatePaths(protected, filepath.Dir(r.KextCacheDir)); err != nil {
		return err
	}
	return checkProtectedCacheLink(protected, r.KextCacheDir)
}

func (r Runtime) kextProtectedPaths() []string {
	dataDir := ""
	if r.KextCacheDir != "" {
		dataDir = filepath.Dir(r.KextCacheDir)
	}
	paths := append([]string{r.Dir, r.DataDir}, protectedHostDirs(hostRootsForPluginData(dataDir, r.HostDataRoot))...)
	if r.Dir != "" && filepath.Base(r.Dir) == "wire2" && filepath.Base(filepath.Dir(r.Dir)) == "compat" {
		paths = append(paths, filepath.Dir(filepath.Dir(r.Dir)))
	}
	return paths
}

func checkPrivatePaths(protected []string, paths ...string) error {
	var boundaries []string
	for _, dir := range protected {
		if dir == "" {
			continue
		}
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		physical, err := resolveCachePath(absolute)
		if err != nil {
			return err
		}
		boundaries = append(boundaries, absolute, physical)
	}
	if len(boundaries) == 0 {
		return nil
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		resolved, err := resolveCachePath(abs)
		if err != nil {
			return err
		}
		for _, candidate := range []string{abs, resolved} {
			for ancestor := candidate; ; ancestor = filepath.Dir(ancestor) {
				if slices.ContainsFunc(boundaries, func(dir string) bool { return sameDonorPath(ancestor, dir) }) {
					return fmt.Errorf("GoldenGate data path %s is inside protected runtime directory %s", path, ancestor)
				}
				if filepath.Dir(ancestor) == ancestor {
					break
				}
			}
		}
	}
	return nil
}

func checkProtectedCacheLink(protected []string, path string) error {
	info, err := os.Lstat(path)
	if err != nil || !runtimeRedirect(info) {
		return nil
	}
	if _, err := resolveCachePath(path); errors.Is(err, os.ErrNotExist) {
		return nil // The structure check reports a dangling link as a blocker.
	}
	return checkPrivatePaths(protected, path)
}

func openCacheBase(path string) (*os.Root, error) {
	parentPath, err := resolveCachePath(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	parent, err := openRuntimeTree(parentPath, false)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return openRuntimeChild(parent, filepath.Base(path))
}

func (r Runtime) readCachedKexts(ctx context.Context, key string, expected []embeddedKext) (KextSource, error) {
	if r.KextCacheDir == "" {
		return KextSource{}, os.ErrNotExist
	}
	base, err := openCacheBase(r.KextCacheDir)
	if err != nil {
		return KextSource{}, err
	}
	defer base.Close()
	version, err := openRuntimeChild(base, kextCacheVersion)
	if err != nil {
		return KextSource{}, err
	}
	defer version.Close()
	return readPrivateKexts(ctx, version, key, expected)
}

func (r Runtime) checkKextPublication(key string) error {
	base, err := openCacheBase(r.KextCacheDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("GPU kext cache publication blocked at %s: %w", r.KextCacheDir, err)
	}
	defer base.Close()
	version := filepath.Join(base.Name(), kextCacheVersion)
	if err := checkProtectedCacheLink(r.kextProtectedPaths(), version); err != nil {
		return err
	}
	if err := checkKextPublicationBase(base); err != nil {
		return err
	}
	return checkProtectedCacheLink(r.kextProtectedPaths(), filepath.Join(version, key))
}

func checkKextPublicationBase(base *os.Root) error {
	for _, name := range []string{kextCacheVersion, kextPublishLock} {
		info, err := base.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			if runtimeRedirect(info) {
				return fmt.Errorf("GPU kext cache publication blocked at %s: unexpected link or reparse point", filepath.Join(base.Name(), name))
			}
			if name == kextCacheVersion && info.IsDir() {
				continue
			}
			if name == kextPublishLock && info.Mode().IsRegular() {
				if info.Mode().Perm()&0o200 == 0 {
					return fmt.Errorf("GPU kext cache publication blocked at %s: lock file is read-only", filepath.Join(base.Name(), name))
				}
				continue
			}
			err = errors.New("expected a real directory")
			if name == kextPublishLock {
				err = errors.New("expected a regular file")
			}
		}
		return fmt.Errorf("GPU kext cache publication blocked at %s: %w", filepath.Join(base.Name(), name), err)
	}
	return nil
}

func openKextPublishLock(base *os.Root) (*os.File, error) {
	lock, err := base.OpenFile(kextPublishLock, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if !errors.Is(err, os.ErrExist) {
		return lock, err
	}
	info, err := base.Lstat(kextPublishLock)
	if err != nil {
		return nil, err
	}
	return openCheckedRuntimeFile(base, kextPublishLock, info, os.O_RDWR)
}
