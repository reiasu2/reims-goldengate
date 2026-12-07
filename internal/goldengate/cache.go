package goldengate

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type CacheSummary struct {
	CacheDir        string        `json:"cacheDir"`
	WorkDir         string        `json:"workDir"`
	TotalBytes      int64         `json:"totalBytes"`
	ActiveOperation bool          `json:"activeOperation"`
	Buckets         []CacheBucket `json:"buckets"`
}

type CacheBucket struct {
	Scope     string   `json:"scope"`
	Bytes     int64    `json:"bytes"`
	FileCount int      `json:"fileCount"`
	Items     []string `json:"items"`
}

var cacheScopes = [...]string{"downloads", "partial", "generated", "staleWorkspaces"}

const WorkspaceMarker = ".goldengate-workspace"

func ValidCacheScope(scope string) bool {
	return scope == "all" || slices.Contains(cacheScopes[:], scope)
}

func EmptyCacheSummary(data string) CacheSummary {
	summary := CacheSummary{WorkDir: data}
	if data != "" {
		summary.CacheDir = filepath.Join(data, "cache")
	}
	for _, scope := range cacheScopes {
		summary.Buckets = append(summary.Buckets, CacheBucket{Scope: scope, Items: []string{}})
	}
	return summary
}

// CacheEntries inventories and optionally removes only the top-level entries owned by Golden Gate.
func CacheEntries(root *os.Root, manifest Manifest, protectedDirs []string, remove func(string) bool) (CacheSummary, error) {
	summary := EmptyCacheSummary(root.Name())
	downloads := make(map[string]bool)
	for _, asset := range slices.Concat(manifest.Assets, manifest.SystemAssets) {
		if asset.ID == "kdk" {
			continue
		}
		downloads[asset.Name] = true
		downloads[path.Base(asset.URL)] = true
	}
	rootPath, err := filepath.Abs(root.Name())
	if err != nil {
		return summary, err
	}
	// A nil inventory means the VM registry could not be checked.
	var workDir string
	var resolvedDirs []string
	if protectedDirs != nil {
		workDir, _ = filepath.EvalSymlinks(rootPath)
		for _, dir := range protectedDirs {
			if resolved, err := filepath.EvalSymlinks(dir); err == nil {
				resolvedDirs = append(resolvedDirs, resolved)
			}
		}
	}
	scan := func(parent *os.Root, prefix string) error {
		entries, err := fs.ReadDir(parent.FS(), ".")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			stale := prefix == ""
			if stale && !strings.HasPrefix(name, "goldengate-") {
				continue
			}
			generated := prefix == "cache" && name == generatedDir
			if (stale || generated) && (protectedDirs == nil ||
				overlapsVM(filepath.Join(rootPath, prefix, name), protectedDirs) ||
				workDir != "" && overlapsVM(filepath.Join(workDir, prefix, name), resolvedDirs)) {
				continue
			}
			info, err := parent.Lstat(name)
			if remove == nil && errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			var index int
			switch {
			case stale && isRealDirectory(info):
				owned, err := ownsWorkspace(parent, name)
				if err != nil {
					return err
				}
				if !owned {
					continue
				}
				index = 3
			case generated && isRealDirectory(info):
				index = 2
			case prefix == "cache" && strings.HasSuffix(name, ".part") && isRegularReleaseAsset(info):
				index = 1
			case prefix == "cache" && downloads[name] && isRegularReleaseAsset(info):
				index = 0
			default:
				continue
			}
			var bytes int64
			var files int
			if info.IsDir() {
				var hasVM bool
				bytes, files, hasVM, err = cacheTree(parent.FS(), name, remove == nil)
				if err != nil {
					return err
				}
				if hasVM {
					continue
				}
			} else {
				bytes, files = info.Size(), 1
			}
			bucket := &summary.Buckets[index]
			if remove != nil && remove(bucket.Scope) {
				if info.IsDir() {
					err = parent.RemoveAll(name)
				} else {
					err = parent.Remove(name)
				}
				if err != nil {
					return err
				}
			}
			summary.TotalBytes += bytes
			bucket.Bytes += bytes
			bucket.FileCount += files
			bucket.Items = append(bucket.Items, filepath.Join(root.Name(), prefix, name))
		}
		return nil
	}
	info, err := root.Lstat("cache")
	if err == nil && isRealDirectory(info) {
		cache, err := root.OpenRoot("cache")
		if err != nil {
			return summary, err
		}
		defer cache.Close()
		opened, err := cache.Stat(".")
		if err != nil {
			return summary, err
		}
		if !os.SameFile(info, opened) {
			return summary, errors.New("the Golden Gate cache directory changed")
		}
		if err := scan(cache, "cache"); err != nil {
			return summary, err
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return summary, err
	}
	err = scan(root, "")
	return summary, err
}

func normalizeComparePath(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		switch {
		case strings.HasPrefix(p, `\\?\UNC\`):
			p = `\\` + p[len(`\\?\UNC\`):]
		case strings.HasPrefix(p, `\\?\`):
			p = p[len(`\\?\`):]
		}
		p = filepath.Clean(p)
	}
	return p
}

func overlapsVM(candidate string, protectedDirs []string) bool {
	candidate = normalizeComparePath(candidate)
	for _, dir := range protectedDirs {
		dir = normalizeComparePath(dir)
		fromCandidate, err := filepath.Rel(candidate, dir)
		if err == nil && filepath.IsLocal(fromCandidate) {
			return true
		}
		fromVM, err := filepath.Rel(dir, candidate)
		if err == nil && filepath.IsLocal(fromVM) {
			return true
		}
	}
	return false
}

func ownsWorkspace(root *os.Root, name string) (bool, error) {
	info, err := root.Lstat(filepath.Join(name, WorkspaceMarker))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return isRegularReleaseAsset(info) && info.Size() == 0, nil
}

func cacheTree(tree fs.FS, name string, readOnly bool) (bytes int64, files int, hasVM bool, err error) {
	err = fs.WalkDir(tree, name, func(_ string, item fs.DirEntry, err error) error {
		if err == nil && strings.EqualFold(item.Name(), "vm.toml") {
			hasVM = true
			return fs.SkipAll
		}
		var info fs.FileInfo
		if err == nil {
			info, err = item.Info()
		}
		if readOnly && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if item.IsDir() && !isRealDirectory(info) {
			return fs.SkipDir
		}
		if isRegularReleaseAsset(info) {
			bytes += info.Size()
			files++
		}
		return nil
	})
	return bytes, files, hasVM, err
}

func OpenCacheData(data string) (*os.Root, error) {
	info, err := os.Lstat(data)
	if err != nil {
		return nil, err
	}
	if !isRealDirectory(info) {
		return nil, errors.New("the Golden Gate data directory must be a real directory")
	}
	root, err := os.OpenRoot(data)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, errors.Join(errors.New("the Golden Gate data directory changed"), err)
	}
	return root, nil
}
