package reimsenv

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func openRuntimeDir(path string) (*os.Root, error) {
	handle, err := openRuntimeDirHandle(path)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil {
		return nil, err
	}
	return matchRuntimeDir(info, path, os.OpenRoot)
}

func checkRuntimeDir(info os.FileInfo, name string) error {
	if runtimeRedirect(info) || !info.IsDir() {
		return fmt.Errorf("invalid runtime directory %s (link or reparse point, or non-directory)", name)
	}
	return nil
}

func matchRuntimeDir(info os.FileInfo, name string, open func(string) (*os.Root, error)) (*os.Root, error) {
	if err := checkRuntimeDir(info, name); err != nil {
		return nil, err
	}
	child, err := open(name)
	if err != nil {
		return nil, err
	}
	actual, err := child.Lstat(".")
	if err == nil && (runtimeRedirect(actual) || !actual.IsDir() || !os.SameFile(info, actual)) {
		err = fmt.Errorf("runtime directory changed while opening %s", name)
	}
	if err != nil {
		return nil, errors.Join(err, child.Close())
	}
	return child, nil
}

func openRuntimeChild(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	return matchRuntimeDir(info, name, root.OpenRoot)
}

// Open each component under the previously opened parent. During publication,
// missing components are created under that same handle.
func openRuntimeTree(path string, create bool) (*os.Root, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	volume := filepath.VolumeName(path) + string(filepath.Separator)
	root, err := os.OpenRoot(volume)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(volume, path)
	if err != nil {
		root.Close()
		return nil, err
	}
	if rel == "." {
		return root, nil
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		child, err := openRuntimeChildDir(root, part, create)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func openRuntimeChildDir(parent *os.Root, name string, create bool) (*os.Root, error) {
	child, err := openRuntimeChild(parent, name)
	if err == nil || !create || !errors.Is(err, os.ErrNotExist) {
		return child, err
	}
	if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return openRuntimeChild(parent, name)
}

func openRuntimeSubdir(root *os.Root, path string) (*os.Root, error) {
	parts := strings.Split(filepath.ToSlash(path), "/")
	child, err := openRuntimeChild(root, parts[0])
	for _, part := range parts[1:] {
		if err != nil {
			break
		}
		next, openErr := openRuntimeChild(child, part)
		child.Close()
		child, err = next, openErr
	}
	return child, err
}

func openRuntimeFile(root *os.Root, name string, info os.FileInfo) (*os.File, error) {
	return openCheckedRuntimeFile(root, name, info, os.O_RDONLY)
}

func openCheckedRuntimeFile(root *os.Root, name string, info os.FileInfo, flags int) (*os.File, error) {
	if runtimeRedirect(info) {
		return nil, fmt.Errorf("unexpected link or reparse point at %s", name)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular runtime file: %s", name)
	}
	file, err := root.OpenFile(name, flags|runtimeNoFollow, 0)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err == nil && (!opened.Mode().IsRegular() || runtimeRedirect(opened) || !os.SameFile(info, opened)) {
		err = fmt.Errorf("runtime file changed while opening %s", name)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func openRuntimeRelativeFile(root *os.Root, path string) (*os.File, error) {
	if dir := filepath.Dir(path); dir != "." {
		child, err := openRuntimeSubdir(root, dir)
		if err != nil {
			return nil, err
		}
		defer child.Close()
		root = child
	}
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	return openRuntimeFile(root, name, info)
}

func readRuntimeRelativeFile(root *os.Root, path string) ([]byte, error) {
	file, err := openRuntimeRelativeFile(root, path)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(file)
	return raw, errors.Join(err, file.Close())
}

// Walk from open directory handles, using only a single name at each boundary.
func walkRuntimeDir(root *os.Root, prefix string, visit func(*os.Root, string, string, os.FileInfo) error) error {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(prefix, name)
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if runtimeRedirect(info) {
			return fmt.Errorf("unexpected link or reparse point at %s", path)
		}
		if err := visit(root, name, path, info); err != nil {
			return err
		}
		if info.IsDir() {
			child, err := matchRuntimeDir(info, name, root.OpenRoot)
			if err != nil {
				return err
			}
			if err := errors.Join(walkRuntimeDir(child, path, visit), child.Close()); err != nil {
				return err
			}
		}
	}
	return nil
}
