package reimsenv

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func testDigest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func writeRuntimeKextTestSet(t *testing.T, dir, label string, signed bool) []byte {
	t.Helper()
	const manifest = `MinKernel = "26.0.0"
[[kext]]
BundlePath = 'Example.kext'
ExecutablePath = "Contents/MacOS/Example"
PlistPath = "Contents/Info.plist"
Arch = "x86_64"
`
	binary := []byte("binary-" + label)
	text := manifest
	if signed {
		text += fmt.Sprintf("sha256 = %q # executable\n", testDigest(binary))
	}
	writeRuntimeTestFile(t, filepath.Join(dir, "set.toml"), []byte(text))
	writeRuntimeTestFile(t, filepath.Join(dir, "Example.kext", "Contents", "MacOS", "Example"), binary)
	writeRuntimeTestFile(t, filepath.Join(dir, "Example.kext", "Contents", "Info.plist"), []byte("plist-"+label))
	return []byte("prefix binary-" + label + " delimiter plist-" + label + " suffix")
}

func syntheticKextRelease(commit string, legacy bool) (kextRelease, []byte, [6][]byte) {
	release := kextRelease{commit: commit}
	ctl := []byte("MZ synthetic runtime")
	var output [6][]byte
	for i := range output {
		prefix := []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
		if i%2 == 1 {
			prefix = []byte{0xcf, 0xfa, 0xed, 0xfe, 7, 0, 0, 1}
		}
		file := fmt.Appendf(prefix, "\n%s file %d\n", commit[:7], i)
		release.files[i] = kextFile{len(ctl), len(file), testDigest(file)}
		if legacy {
			release.files[i].offset = 0
		}
		output[i] = file
		ctl = append(ctl, file...)
		ctl = append(ctl, []byte("_padding_")...)
	}
	if !legacy {
		release.ctlSHA256 = testDigest(ctl)
	}
	return release, ctl, output
}

func writeRuntimeTestBundles(t *testing.T, dir string, files [6][]byte, crlf bool) {
	t.Helper()
	for i, entry := range defaultKextSet() {
		plist := files[i*2]
		if crlf {
			plist = bytes.ReplaceAll(plist, []byte("\n"), []byte("\r\n"))
		}
		writeRuntimeTestFile(t, filepath.Join(dir, entry.BundlePath, entry.PlistPath), plist)
		writeRuntimeTestFile(t, filepath.Join(dir, entry.BundlePath, entry.ExecutablePath), files[i*2+1])
	}
}

func assertRuntimeKextFiles(t *testing.T, source KextSource, expected [6]kextFile) {
	t.Helper()
	if !reflect.DeepEqual(source.Kexts, defaultKextSet()) {
		t.Fatalf("kext order or metadata = %+v", source.Kexts)
	}
	for i, entry := range source.Kexts {
		for j, rel := range []string{entry.PlistPath, entry.ExecutablePath} {
			path := filepath.Join(source.Dir, entry.BundlePath, rel)
			raw, err := os.ReadFile(path)
			want := expected[i*2+j]
			if err != nil || len(raw) != want.length || testDigest(raw) != want.sha256 {
				t.Fatalf("%s = %d bytes, %s, %v; want %d bytes, %s", path, len(raw), testDigest(raw), err, want.length, want.sha256)
			}
		}
	}
}

func TestRuntimeKextExtraction(t *testing.T) {
	for _, known := range standardKextReleases {
		t.Run(known.commit[:7], func(t *testing.T) {
			root := t.TempDir()
			release, raw, output := syntheticKextRelease(known.commit, known.ctlSHA256 == "")
			rt := Runtime{Dir: filepath.Join(root, "runtime"), FullCommit: known.commit, Ctl: filepath.Join(root, "ctl"),
				DataDir: filepath.Join(root, "shared"), KextCacheDir: filepath.Join(root, "plugin", "runtime-kexts")}
			writeRuntimeTestFile(t, rt.Ctl, raw)
			wrong := output
			wrong[3] = []byte("mixed runtime executable")
			installed := filepath.Join(rt.Dir, "prebuilt")
			shared := filepath.Join(rt.DataDir, "prebuilt", "kexts-foreign")
			writeRuntimeTestBundles(t, installed, wrong, false)
			writeRuntimeTestBundles(t, shared, wrong, false)
			if _, err := rt.resolveKexts(t.Context(), []kextRelease{release}, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("read-only check touched cache: %v", err)
			}
			const count = 12
			results := make(chan KextSource, count)
			failures := make(chan error, count)
			var group sync.WaitGroup
			start := make(chan struct{})
			for range count {
				group.Go(func() {
					<-start
					source, err := rt.resolveKexts(t.Context(), []kextRelease{release}, true)
					if err != nil {
						failures <- err
						return
					}
					results <- source
				})
			}
			close(start)
			group.Wait()
			close(results)
			close(failures)
			for err := range failures {
				t.Error(err)
			}
			dir := filepath.Join(rt.KextCacheDir, "v1", testDigest(raw))
			for source := range results {
				if source.Dir != dir {
					t.Fatalf("source %q, want %q", source.Dir, dir)
				}
				assertRuntimeKextFiles(t, source, release.files)
			}
			entries, err := os.ReadDir(filepath.Dir(dir))
			if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(dir) {
				t.Fatalf("published cache entries = %v, %v", entries, err)
			}
			cache, _, err := readKextSource(dir, "", false, true, &release, nil)
			if err != nil {
				t.Fatal(err)
			}
			assertRuntimeKextFiles(t, cache, release.files)
			for _, original := range []string{installed, shared} {
				raw, err := os.ReadFile(filepath.Join(original, "ReimsGraphics.kext", "Contents", "MacOS", "ReimsGraphics"))
				if err != nil || !bytes.Equal(raw, wrong[3]) {
					t.Fatalf("source was modified at %s: %q, %v", original, raw, err)
				}
			}
			writeRuntimeTestBundles(t, installed, output, true)
			got, err := rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			if err != nil || got.Dir != installed {
				t.Fatalf("valid CRLF runtime set lost precedence: %q, %v", got.Dir, err)
			}
			// An installed set with byte-correct contents still has to honor its declared executable digest.
			manifest, err := os.ReadFile(filepath.Join(dir, "set.toml"))
			if err != nil {
				t.Fatal(err)
			}
			manifest = bytes.Replace(manifest, []byte(release.files[1].sha256), []byte(strings.Repeat("0", 64)), 1)
			writeRuntimeTestFile(t, filepath.Join(installed, "set.toml"), manifest)
			got, err = rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			if err != nil || got.Dir != dir {
				t.Fatalf("invalid declared digest did not fall through: %q, %v", got.Dir, err)
			}
			writeRuntimeTestFile(t, filepath.Join(dir, "RgfxGate.kext", "Contents", "MacOS", "RgfxGate"), []byte("damaged"))
			if _, err := rt.resolveKexts(t.Context(), []kextRelease{release}, true); err == nil || !strings.Contains(err.Error(), "write GoldenGate GPU kext cache") {
				t.Fatalf("damaged private cache accepted: %v", err)
			}
			entries, err = os.ReadDir(filepath.Dir(dir))
			if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(dir) {
				t.Fatalf("failed publication left a temporary directory: %v, %v", entries, err)
			}
			writeRuntimeTestBundles(t, shared, output, false)
			got, err = rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			if err != nil || got.Dir != shared {
				t.Fatalf("verified shared source not used: %q, %v", got.Dir, err)
			}
			assertRuntimeKextFiles(t, got, release.files)
		})
	}
}

func TestRuntimeKextExtractionFailures(t *testing.T) {
	release, raw, parts := syntheticKextRelease(standardCommit, false)
	legacy, legacyRaw, legacyParts := syntheticKextRelease(legacyCommit, true)
	for _, tc := range []struct {
		name, full, hint, want string
		release                kextRelease
		ctl                    []byte
	}{
		{"unknown", "", "", "unrecognized", release, []byte("unknown executable")},
		{"mismatched Ctl manifest", release.commit, strings.Repeat("a", 64), "does not match its manifest", release, raw},
		{"known build wrong EXE", release.commit, "", "unrecognized reims-ctl SHA-256", release, bytes.Clone(raw[:4])},
		{"truncated offset", release.commit, "", "past the end", kextRelease{release.commit, testDigest(raw[:4]), release.files}, raw[:4]},
		{"fixed offset bad output", release.commit, "", "file 6 SHA-256", func() kextRelease {
			bad := release
			bad.files[5].sha256 = testDigest(parts[3])
			return bad
		}(), raw},
		{"legacy duplicate", legacy.commit, "", "multiple exact matches", legacy, append(bytes.Clone(legacyRaw), legacyParts[2]...)},
		{"legacy truncated", legacy.commit, "", "no exact match", legacy, legacyRaw[:len(legacyRaw)-len(legacyParts[5])]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "private"), FullCommit: tc.full, CtlSHA256: tc.hint}
			writeRuntimeTestFile(t, rt.Ctl, tc.ctl)
			if _, err := rt.resolveKexts(t.Context(), []kextRelease{tc.release}, true); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("invalid executable result = %v; want %s", err, tc.want)
			}
			if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid executable resulted in cache files: %v", err)
			}
		})
	}
	t.Run("legacy identified from all bytes", func(t *testing.T) {
		root := t.TempDir()
		rt := Runtime{Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "private")}
		writeRuntimeTestFile(t, rt.Ctl, legacyRaw)
		source, err := rt.resolveKexts(t.Context(), []kextRelease{legacy}, true)
		if err != nil {
			t.Fatal(err)
		}
		assertRuntimeKextFiles(t, source, legacy.files)
	})
}

func TestRuntimeKextThirdPartyAndSharedSources(t *testing.T) {
	root := t.TempDir()
	rt := Runtime{Dir: filepath.Join(root, "runtime"), Ctl: filepath.Join(root, "ctl"), DataDir: filepath.Join(root, "data")}
	writeRuntimeTestFile(t, rt.Ctl, []byte("synthetic test program"))
	bundled := filepath.Join(rt.Dir, "prebuilt", "kexts-custom")
	writeRuntimeKextTestSet(t, bundled, "custom", true)
	source, err := rt.PrepareKexts(t.Context())
	if err != nil || source.Dir != bundled || len(source.Kexts) != 1 || source.Kexts[0].MinKernel != "26.0.0" {
		t.Fatalf("custom named set = %+v: %v", source, err)
	}
	writeRuntimeTestFile(t, filepath.Join(bundled, "Example.kext", "Contents", "MacOS", "Example"), []byte("corrupt"))
	if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("corrupt custom executable: %v", err)
	}
	if err := os.Rename(bundled, filepath.Join(root, "corrupt-test-set")); err != nil {
		t.Fatal(err)
	}
	// Unknown Ctl can reuse an explicit shared manifest only when every file matches
	// its executable and all matching candidates describe an equivalent set.
	shared := filepath.Join(rt.DataDir, "prebuilt", "kexts-a")
	ctl := writeRuntimeKextTestSet(t, shared, "shared", false)
	writeRuntimeTestFile(t, rt.Ctl, ctl)
	source, err = rt.PrepareKexts(t.Context())
	if err != nil || source.Dir != shared {
		t.Fatalf("shared custom set = %+v: %v", source, err)
	}
	other := filepath.Join(rt.DataDir, "prebuilt", "kexts-b")
	writeRuntimeKextTestSet(t, other, "shared", true)
	manifest, err := os.ReadFile(filepath.Join(other, "set.toml"))
	if err != nil {
		t.Fatal(err)
	}
	writeRuntimeTestFile(t, filepath.Join(other, "set.toml"), bytes.Replace(manifest, []byte("26.0.0"), []byte("27.0.0"), 1))
	if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("conflicting shared metadata: %v", err)
	}
	for _, path := range []string{shared, other} {
		if err := os.Remove(filepath.Join(path, "set.toml")); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.CheckKexts(t.Context()); !errors.Is(err, errKextsUnavailable) || !strings.Contains(err.Error(), "no metadata") {
		t.Fatalf("unidentified shared set without manifest: %v", err)
	}
}

func TestInstalledRuntimeCtlOfflineExtraction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires the installed Windows reims-ctl executables")
	}
	installedRoot := `D:\Data\reims-go\runtimes\c3f4008`
	if _, err := os.Stat(installedRoot); errors.Is(err, os.ErrNotExist) {
		t.Skip("local c3f4008 installation is absent")
	} else if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		id, dir string
		release kextRelease
	}{
		{"c3f4008", installedRoot, standardKextReleases[0]},
		{"c3f4008-wire2", filepath.Join(installedRoot, "compat", "wire2"), standardKextReleases[1]},
	} {
		t.Run(sample.id, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Commit: sample.id, FullCommit: sample.release.commit,
				Ctl: filepath.Join(sample.dir, "bin", "reims-ctl.exe"), CtlSHA256: sample.release.ctlSHA256,
				KextCacheDir: filepath.Join(root, "private")}
			if err := rt.CheckKexts(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("read-only check wrote cache: %v", err)
			}
			source, err := rt.PrepareKexts(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			assertRuntimeKextFiles(t, source, sample.release.files)
		})
	}
	// Verify the real child declaration/tool hashes using only the installed runtime tree and a temporary selection file.
	resolved, err := readWire2Manifest(filepath.Dir(installedRoot), filepath.Base(installedRoot), wire2ManifestSHA, runtimeTools())
	if err != nil || resolved.FullCommit != wire2Commit || resolved.SHA256[runtimeTools().ctl] != standardKextReleases[1].ctlSHA256 {
		t.Fatalf("installed child manifest = %+v, %v", resolved, err)
	}
}
