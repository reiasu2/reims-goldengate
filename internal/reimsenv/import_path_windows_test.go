package reimsenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

func TestImportExtendedWindowsPath(t *testing.T) {
	root := t.TempDir()
	plain := filepath.Join(root, "target")
	if err := os.Mkdir(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolvedImportPath(plain)
	if err != nil || !strings.HasPrefix(resolved, `\\?\`) || !sameFilePath(plain, resolved) ||
		!pathInside(root, resolved) || !goldengate.SameVolume(plain, resolved) {
		t.Fatalf("ordinary path resolved to %q: %v", resolved, err)
	}
	if !sameDonorPath(`\\?\UNC\server\share\target`, `\\Server\Share\Target`) {
		t.Fatal("UNC prefix changed comparison")
	}
	if err := os.Mkdir(resolved+".", 0o700); err != nil {
		t.Fatal(err)
	}
	dotted, err := resolvedImportPath(resolved + ".")
	if err != nil || dotted != resolved+"." || sameFilePath(plain, dotted) || sameFilePath(plain+".", dotted) ||
		!pathInside(filepath.Dir(resolved), dotted) || pathInside(resolved, dotted) || !goldengate.SameVolume(plain, dotted) {
		t.Fatalf("tail-dot path resolved to %q: %v", dotted, err)
	}
	stage, err := os.MkdirTemp(dotted, "stage-")
	if err != nil {
		t.Fatal(err)
	}
	if !pathInside(dotted, stage) {
		t.Fatalf("stage moved out of the tail-dot directory: %q", stage)
	}
	if _, err := os.Stat(filepath.Join(plain, filepath.Base(stage))); !os.IsNotExist(err) {
		t.Fatalf("stage appeared in the ordinary directory: %v", err)
	}
}
