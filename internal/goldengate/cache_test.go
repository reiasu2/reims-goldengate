package goldengate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

type renamingCacheFS struct {
	fs.FS
	root string
}

func (tree renamingCacheFS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(tree.FS, name)
	if err == nil && name == generatedDir {
		err = os.Rename(filepath.Join(tree.root, generatedDir, "pending.part"), filepath.Join(tree.root, "published"))
	}
	return entries, err
}

func TestCacheTreeConcurrentRename(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		root := t.TempDir()
		dir := filepath.Join(root, generatedDir)
		if err := os.MkdirAll(filepath.Join(dir, "pending.part"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "retained"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		size, files, _, err := cacheTree(renamingCacheFS{FS: os.DirFS(root), root: root}, generatedDir, readOnly)
		if readOnly && (err != nil || size != 5 || files != 1) {
			t.Fatalf("read-only cache tree = %d bytes, %d files, %v", size, files, err)
		}
		if !readOnly && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("clearing cache tree error = %v, want missing entry", err)
		}
	}
}
