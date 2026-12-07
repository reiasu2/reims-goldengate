package reimsenv

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"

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

func TestImportShortWindowsPath(t *testing.T) {
	// Program Files has an existing short name even when TEMP is on a volume
	// that does not generate one for new directories.
	root := os.Getenv("ProgramFiles")
	wide, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	getShortPathName := syscall.NewLazyDLL("kernel32.dll").NewProc("GetShortPathNameW")
	var buf [260]uint16
	n, _, err := getShortPathName.Call(uintptr(unsafe.Pointer(wide)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		t.Fatalf("GetShortPathNameW(%q): %d, %v", root, n, err)
	}
	short := syscall.UTF16ToString(buf[:n])
	if strings.EqualFold(short, root) {
		t.Fatalf("expected a genuine short name for %q", root)
	}
	resolved, err := resolvedImportPath(short)
	if err != nil || !strings.HasPrefix(resolved, `\\?\`) || !sameFilePath(short, resolved) ||
		!sameDonorPath(short, resolved) || !pathInside(short, resolved) || !goldengate.SameVolume(short, resolved) {
		t.Fatalf("short path %q resolved to %q: %v", short, resolved, err)
	}
	if !pathInside(short, filepath.Join(root, "new-target")) || !pathInside(resolved, filepath.Join(short, "new-target")) {
		t.Fatalf("short path %q does not contain a new target under %q", short, resolved)
	}
}
