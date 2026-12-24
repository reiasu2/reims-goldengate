package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

type clearCacheResult struct {
	OK           bool                    `json:"ok"`
	FreedBytes   int64                   `json:"freedBytes"`
	RemovedCount int                     `json:"removedCount"`
	Removed      []string                `json:"removed"`
	CacheSummary goldengate.CacheSummary `json:"cacheSummary"`
}

// The download cache is shared by both targets even when status reports one build.
func cacheManifest() (goldengate.Manifest, error) {
	other, err := goldengate.ManifestForBuild(goldengate.Build273)
	if err != nil {
		return goldengate.Manifest{}, err
	}
	manifest := goldengate.DefaultManifest()
	manifest.Assets = slices.Concat(manifest.Assets, other.Assets)
	manifest.SystemAssets = slices.Concat(manifest.SystemAssets, other.SystemAssets)
	return manifest, nil
}

func (w *Workflow) cacheStatus(protectedDirs []string) (goldengate.CacheSummary, error) {
	data := w.dataDir()
	summary := goldengate.EmptyCacheSummary(data)
	if data == "" {
		return summary, nil
	}
	root, err := goldengate.OpenCacheData(data)
	if errors.Is(err, os.ErrNotExist) {
		return summary, nil
	}
	if err != nil {
		return summary, err
	}
	defer root.Close()
	w.mu.Lock()
	active := w.active != nil || w.starting != nil
	w.mu.Unlock()
	if !active {
		lock, err := cacheWriterLock(root, false)
		switch {
		case err == nil:
			lock.Close()
		case errors.Is(err, errWriterBusy):
			active = true
		case !errors.Is(err, os.ErrNotExist):
			return summary, err
		}
	}
	manifest, err := cacheManifest()
	if err != nil {
		return summary, err
	}
	summary, err = goldengate.CacheEntries(root, manifest, protectedDirs, nil)
	summary.ActiveOperation = active
	return summary, err
}

func (w *Workflow) clearCache(ctx context.Context, scopes []string) (clearCacheResult, error) {
	if len(scopes) == 0 {
		return clearCacheResult{}, invalidArguments(errors.New("choose at least one cache scope"))
	}
	selected := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if !goldengate.ValidCacheScope(scope) {
			return clearCacheResult{}, invalidArguments(errors.New("invalid cache scope: " + scope))
		}
		selected[scope] = true
	}
	// Do not wait for a running or canceling operation. The writer file also
	// excludes operations started from a separate sidecar or terminal.
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active != nil || w.starting != nil {
		return clearCacheResult{}, errWriterBusy
	}
	data := w.dataDir()
	if data == "" {
		return clearCacheResult{}, errors.New("the host did not provide the Golden Gate plugin data directory")
	}
	data, err := filepath.Abs(data)
	if err != nil {
		return clearCacheResult{}, err
	}
	root, err := goldengate.OpenCacheData(data)
	if errors.Is(err, os.ErrNotExist) {
		return clearCacheResult{OK: true, Removed: []string{}, CacheSummary: goldengate.EmptyCacheSummary(data)}, nil
	}
	if err != nil {
		return clearCacheResult{}, err
	}
	defer root.Close()
	lock, err := cacheWriterLock(root, true)
	if err != nil {
		return clearCacheResult{}, err
	}
	defer lock.Close()
	// A nil inventory keeps recursive cache directories out of the scan.
	var protectedDirs []string
	if rt, _, err := w.runtime(""); err == nil {
		inventory, stop := context.WithTimeout(ctx, 12*time.Second)
		defer stop()
		if list, err := rt.List(inventory); err == nil {
			protectedDirs = registeredVMDirs(list)
		}
	}
	manifest, err := cacheManifest()
	if err != nil {
		return clearCacheResult{}, err
	}
	removed, err := goldengate.CacheEntries(root, manifest, protectedDirs, func(scope string) bool {
		return selected["all"] || selected[scope]
	})
	if err != nil {
		return clearCacheResult{}, err
	}
	result := clearCacheResult{OK: true, Removed: []string{}}
	for _, bucket := range removed.Buckets {
		if selected["all"] || selected[bucket.Scope] {
			result.FreedBytes += bucket.Bytes
			result.Removed = append(result.Removed, bucket.Items...)
		}
	}
	result.RemovedCount = len(result.Removed)
	result.CacheSummary, err = goldengate.CacheEntries(root, manifest, protectedDirs, nil)
	return result, err
}

func registeredVMDirs(list []reimsenv.VM) []string {
	dirs := make([]string, 0, len(list))
	for _, vm := range list {
		dirs = append(dirs, vm.Dir)
	}
	return dirs
}

func cacheWriterLock(root *os.Root, create bool) (*os.File, error) {
	if create {
		if err := root.Mkdir("operations", 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := root.Lstat("operations")
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("the Golden Gate operation store must be a real directory")
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	name := filepath.Join("operations", ".writer.lock")
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("the Golden Gate writer lock must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lock, err := root.OpenFile(name, flags, 0o600)
	return acquireOperationWriter(lock, err, filepath.Join(root.Name(), name))
}
