package reimsenv

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeRuntimeTestFile(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestResolveWire2(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "runtimes", "c3f4008")
	child := filepath.Join(parent, "compat", "wire2")
	tools := runtimeTools()
	childManifest := runtimeManifest{
		Commit: "d9c9bbb", FullCommit: wire2Commit, SuspendCompatID: "d9c9bbb",
		Kind: "reims-vgpu", Capabilities: json.RawMessage(`["display-fixed-mode"]`),
		MetalCommit: "ea2656f72ac572f98c8fdb76490fd96e9e81b833",
		QEMUCommit:  "e6d7cb7422cd85b5afcec1cf7206d37a638f7f39",
		UtilCommit:  "c363a029b1a9bce696184b3247e6465aa11321bc",
		SHA256:      map[string]string{},
	}
	for _, name := range []string{tools.ctl, tools.util, tools.qemu, tools.image, tools.compiler} {
		raw := []byte(name)
		childManifest.SHA256[name] = testDigest(raw)
		writeRuntimeTestFile(t, filepath.Join(child, name), raw)
	}
	parentManifest := runtimeManifest{
		Commit: "c3f4008", FullCommit: standardCommit, Platform: "windows-x86_64", SchemaVersion: 2,
		UpstreamRepo: "https://github.com/reims-go/reims-vgpu", Kind: "reims-vgpu",
		Capabilities: json.RawMessage(`["  BuNDLED-WIRE2-ROLLBACK-V1  "]`), SHA256: map[string]string{},
	}
	writeManifests := func(t *testing.T, outer, inner runtimeManifest) string {
		t.Helper()
		raw, err := json.Marshal(inner)
		if err != nil {
			t.Fatal(err)
		}
		digest := testDigest(raw)
		outer.SHA256[wire2ManifestPath] = digest
		writeRuntimeTestFile(t, filepath.Join(child, "manifest.json"), raw)
		raw, err = json.Marshal(outer)
		if err != nil {
			t.Fatal(err)
		}
		writeRuntimeTestFile(t, filepath.Join(parent, "manifest.json"), raw)
		return digest
	}
	const dependency = "qemu/bin/libgnutls-30.dll"
	const firmware = "qemu/share/firmware.bin"
	dll := []byte("test QEMU DLL")
	fw := []byte("test QEMU firmware")
	writeRuntimeTestFile(t, filepath.Join(child, dependency), dll)
	writeRuntimeTestFile(t, filepath.Join(child, firmware), fw)
	digest := writeManifests(t, parentManifest, childManifest)
	// Construct the release proof from the original files independently of the verifier.
	files := []string{dependency, firmware, "manifest.json", tools.ctl, tools.util, tools.qemu, tools.image, tools.compiler}
	slices.Sort(files)
	tree := sha256.New()
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join(child, name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		tree.Write([]byte(name + "\x00"))
		tree.Write(sum[:])
	}
	treeDigest := fmt.Sprintf("%x", tree.Sum(nil))
	// Public Resolve requires the released manifest; fixtures use the same verifier with their own digest.
	config := filepath.Join(root, "config.json")
	writeRuntimeTestFile(t, config, []byte(`{"active_runtime":"reims-vgpu/c3f4008-wire2"}`))
	t.Setenv("REIMS_CTL_UTIL", "other-util")
	resolved, err := resolveRuntime(root, digest, treeDigest)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Dir != child || resolved.Commit != "c3f4008-wire2" || resolved.FullCommit != wire2Commit ||
		resolved.CtlSHA256 != childManifest.SHA256[tools.ctl] || resolved.Ctl != filepath.Join(child, tools.ctl) ||
		resolved.Util != filepath.Join(child, tools.util) || resolved.QEMU != filepath.Join(child, tools.qemu) ||
		!resolved.DisplayFixedModeSupported || !slices.Contains(resolved.Env, "REIMS_CTL_UTIL="+resolved.Util) ||
		slices.Contains(resolved.Env, "REIMS_CTL_UTIL=other-util") {
		t.Fatalf("resolved child = %+v", resolved)
	}
	if _, err := Resolve(root); err == nil || !strings.Contains(err.Error(), "bundle declaration") {
		t.Fatalf("public resolver accepted an unrecognized child: %v", err)
	}
	// The child has no prebuilt directory. A valid parent set is irrelevant.
	writeRuntimeKextTestSet(t, filepath.Join(parent, "prebuilt"), "parent-only", false)
	if err := resolved.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "unrecognized") {
		t.Fatalf("child borrowed parent prebuilt: %v", err)
	}
	writeRuntimeTestFile(t, filepath.Join(root, "reims-go.json"), []byte(`{"active_runtime":"c3f4008-wire2"}`))
	t.Run("full subtree", func(t *testing.T) {
		path := filepath.Join(child, dependency)
		assertInvalidTree := func(t *testing.T, want string) {
			t.Helper()
			if rt, err := resolveRuntime(root, digest, treeDigest); err == nil || !strings.Contains(err.Error(), want) || rt.Dir != "" {
				t.Fatalf("invalid subtree fell back to %q: %v", rt.Dir, err)
			}
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		assertInvalidTree(t, "do not match the verified Wire 2 release")
		writeRuntimeTestFile(t, path, []byte("altered QEMU DLL"))
		assertInvalidTree(t, "do not match the verified Wire 2 release")
		writeRuntimeTestFile(t, path, dll)
		t.Run("link", func(t *testing.T) {
			link := filepath.Join(child, "qemu", "bin", "linked.dll")
			if err := os.Symlink(filepath.Base(path), link); err != nil {
				t.Skipf("file symlinks unavailable: %v", err)
			}
			defer os.Remove(link)
			assertInvalidTree(t, "link or reparse point")
		})
		t.Run("directory alias", func(t *testing.T) {
			link := filepath.Join(child, "qemu", "linked-share")
			linkRuntimeTestDir(t, filepath.Join(child, "qemu", "share"), link)
			assertInvalidTree(t, "link or reparse point")
		})
	})
	t.Run("missing child", func(t *testing.T) {
		if err := os.Remove(filepath.Join(child, "manifest.json")); err != nil {
			t.Fatal(err)
		}
		if rt, err := resolveRuntime(root, digest, treeDigest); !errors.Is(err, os.ErrNotExist) || rt.Dir != "" {
			t.Fatalf("missing selected child fell back to %q: %v", rt.Dir, err)
		}
	})
	t.Run("manifest digest", func(t *testing.T) {
		writeRuntimeTestFile(t, filepath.Join(child, "manifest.json"), []byte(`{}`))
		if rt, err := resolveRuntime(root, digest, treeDigest); err == nil || !strings.Contains(err.Error(), "child manifest SHA-256") || rt.Dir != "" {
			t.Fatalf("invalid selected manifest resolved to %q: %v", rt.Dir, err)
		}
	})
	t.Run("child version", func(t *testing.T) {
		wrong := childManifest
		wrong.FullCommit = standardCommit
		if rt, err := resolveRuntime(root, writeManifests(t, parentManifest, wrong), treeDigest); err == nil || !strings.Contains(err.Error(), "child commit") || rt.Dir != "" {
			t.Fatalf("invalid selected version resolved to %q: %v", rt.Dir, err)
		}
	})
	t.Run("tool digest", func(t *testing.T) {
		writeRuntimeTestFile(t, filepath.Join(child, tools.image), []byte("changed"))
		if rt, err := resolveRuntime(root, writeManifests(t, parentManifest, childManifest), treeDigest); err == nil || !strings.Contains(err.Error(), "tool") || rt.Dir != "" {
			t.Fatalf("invalid selected tool resolved to %q: %v", rt.Dir, err)
		}
	})
	t.Run("parent capability", func(t *testing.T) {
		wrong := parentManifest
		wrong.Capabilities = json.RawMessage(`[]`)
		if rt, err := resolveRuntime(root, writeManifests(t, wrong, childManifest), treeDigest); err == nil || !strings.Contains(err.Error(), "bundle declaration") || rt.Dir != "" {
			t.Fatalf("invalid selected provider resolved to %q: %v", rt.Dir, err)
		}
	})
	writeRuntimeTestFile(t, filepath.Join(root, "reims-go.json"), []byte(`{"active_runtime":"c3f4009-wire2"}`))
	if rt, err := resolveRuntime(root, digest, treeDigest); !errors.Is(err, os.ErrNotExist) || rt.Dir != "" {
		t.Fatalf("absent parent resolved to %q: %v", rt.Dir, err)
	}
	writeRuntimeTestFile(t, filepath.Join(root, "reims-go.json"), []byte(`{"active_runtime":"reims-vgpu/c3f4008"}`))
	if rt, err := Resolve(root); err != nil || rt.Dir != parent || rt.Commit != "c3f4008" || rt.FullCommit != standardCommit {
		t.Fatalf("standard resolved to %q: %v", rt.Dir, err)
	}
}

func TestRuntimeKextCancelBeforePublishing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	parent := filepath.Join(t.TempDir(), "cache")
	rt := Runtime{KextCacheDir: parent}
	if _, err := rt.publishKextSource(ctx, "key", &standardKextReleases[0], [6][]byte{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled publication: %v", err)
	}
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled publication created %s: %v", parent, err)
	}
}

func TestRuntimeDirectoryIdentity(t *testing.T) {
	parent := t.TempDir()
	original := filepath.Join(parent, "original")
	replacement := filepath.Join(parent, "replacement")
	writeRuntimeTestFile(t, filepath.Join(original, "Contents", "value"), []byte("original"))
	writeRuntimeTestFile(t, filepath.Join(replacement, "Contents", "value"), []byte("replacement"))
	before, err := os.Lstat(original)
	if err != nil {
		t.Fatal(err)
	}
	root, err := openRuntimeDir(original)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if opened, err := root.Lstat("."); err != nil || !os.SameFile(before, opened) {
		t.Fatalf("opened different directory: %v, %v", opened, err)
	}
	pinned, err := openRuntimeDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer pinned.Close()
	if _, err := matchRuntimeDir(before, "replacement", pinned.OpenRoot); err == nil || !strings.Contains(err.Error(), "changed while opening") {
		t.Fatalf("different physical child matched: %v", err)
	}
	linkRuntimeTestDir(t, filepath.Join(replacement, "Contents"), filepath.Join(original, "Other"))
	var read string
	err = walkRuntimeDir(root, "", func(dir *os.Root, name, path string, info os.FileInfo) error {
		if info.IsDir() {
			return nil
		}
		raw, err := readRuntimeFile(dir, name, info)
		read = string(raw)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "link or reparse point") || read != "original" {
		t.Fatalf("walk read %q and returned %v", read, err)
	}
}

func TestResolvedKextRuntimeDirectoryReplacement(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "runtimes", "custom")
	writeRuntimeTestFile(t, filepath.Join(dir, "manifest.json"), []byte(`{"commit":"custom"}`))
	writeRuntimeTestFile(t, filepath.Join(dir, runtimeTools().ctl), []byte("Ctl"))
	writeRuntimeKextTestSet(t, filepath.Join(dir, "prebuilt"), "original", true)
	rt, err := Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.CheckKexts(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, filepath.Join(root, "original-runtime")); err != nil {
		t.Fatal(err)
	}
	writeRuntimeKextTestSet(t, filepath.Join(dir, "prebuilt"), "replacement", true)
	writeRuntimeTestFile(t, filepath.Join(dir, runtimeTools().ctl), []byte("replacement Ctl"))
	if _, err := rt.PrepareKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "directory changed while opening") {
		t.Fatalf("prepared kexts from a different runtime directory: %v", err)
	}
}

func TestResolveAllowsRuntimesRootAlias(t *testing.T) {
	root := t.TempDir()
	actualRuntimes := filepath.Join(t.TempDir(), "relocated-runtimes")
	dir := filepath.Join(actualRuntimes, "custom")
	writeRuntimeTestFile(t, filepath.Join(dir, "manifest.json"), []byte(`{"commit":"custom"}`))
	writeRuntimeTestFile(t, filepath.Join(dir, runtimeTools().ctl), []byte("Ctl"))
	writeRuntimeKextTestSet(t, filepath.Join(dir, "prebuilt"), "relocated", true)
	linkRuntimeTestDir(t, actualRuntimes, filepath.Join(root, "runtimes"))
	writeRuntimeTestFile(t, filepath.Join(root, "reims-go.json"), []byte(`{"active_runtime":"custom"}`))
	rt, err := Resolve(root)
	if err != nil || rt.Commit != "custom" {
		t.Fatalf("resolve through runtimes junction = %+v, %v", rt, err)
	}
	if err := rt.CheckKexts(t.Context()); err != nil {
		t.Fatalf("CheckKexts through runtimes junction: %v", err)
	}
	source, err := rt.PrepareKexts(t.Context())
	if err != nil || len(source.Kexts) != 1 {
		t.Fatalf("PrepareKexts through runtimes junction = %+v, %v", source, err)
	}
	// Child runtime package entries inside the junctioned runtimes root must still be real directories.
	linkedOnlyRuntimes := filepath.Join(t.TempDir(), "linked-only-runtimes")
	if err := os.MkdirAll(linkedOnlyRuntimes, 0o700); err != nil {
		t.Fatal(err)
	}
	linkRuntimeTestDir(t, dir, filepath.Join(linkedOnlyRuntimes, "linked"))
	linkedRoot := t.TempDir()
	linkRuntimeTestDir(t, linkedOnlyRuntimes, filepath.Join(linkedRoot, "runtimes"))
	writeRuntimeTestFile(t, filepath.Join(linkedRoot, "reims-go.json"), []byte(`{"active_runtime":"linked"}`))
	if _, err := Resolve(linkedRoot); err == nil {
		t.Fatalf("linked child runtime package inside runtimes junction was accepted")
	}
}
