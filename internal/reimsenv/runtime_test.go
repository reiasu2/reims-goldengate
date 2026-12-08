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
	dest := filepath.Join(parent, "v1", "key")
	if _, err := publishKextSource(ctx, dest, &standardKextReleases[0], [6][]byte{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled publication: %v", err)
	}
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled publication created %s: %v", parent, err)
	}
}
