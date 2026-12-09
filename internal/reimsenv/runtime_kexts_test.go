package reimsenv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
			dir := filepath.Join(rt.KextCacheDir, "v1", testDigest(raw))
			prepareConcurrently := func() {
				t.Helper()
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
				for source := range results {
					if !sameFilePath(source.Dir, dir) {
						t.Fatalf("source %q, want %q", source.Dir, dir)
					}
					assertRuntimeKextFiles(t, source, release.files)
				}
				if t.Failed() {
					t.FailNow()
				}
			}
			prepareConcurrently()
			entries, err := os.ReadDir(filepath.Dir(dir))
			if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(dir) {
				t.Fatalf("published cache entries = %v, %v", entries, err)
			}
			cachedRoot, err := openRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			cache, err := readKextSource(t.Context(), cachedRoot, nil, false, true, release.expectedKexts(nil))
			cachedRoot.Close()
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
			if err != nil || !sameFilePath(got.Dir, installed) {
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
			if err != nil || !sameFilePath(got.Dir, dir) {
				t.Fatalf("invalid declared digest did not fall through: %q, %v", got.Dir, err)
			}
			damaged := filepath.Join(dir, "RgfxGate.kext", "Contents", "MacOS", "RgfxGate")
			writeRuntimeTestFile(t, damaged, []byte("damaged"))
			if _, err := rt.resolveKexts(t.Context(), []kextRelease{release}, false); err != nil {
				t.Fatalf("read-only check did not recognize the recoverable cache: %v", err)
			}
			if raw, err := os.ReadFile(damaged); err != nil || string(raw) != "damaged" {
				t.Fatalf("read-only check wrote to the cache: %q, %v", raw, err)
			}
			prepareConcurrently()
			entries, err = os.ReadDir(filepath.Dir(dir))
			if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(dir) {
				t.Fatalf("cache repair left temporary directories: %v, %v", entries, err)
			}
			writeRuntimeTestFile(t, damaged, []byte("damaged again"))
			writeRuntimeTestBundles(t, shared, output, false)
			got, err = rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			if err != nil || !sameFilePath(got.Dir, shared) {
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
		{"legacy bytes without runtime identity", "", "", "unrecognized", legacy, legacyRaw},
		{"legacy bytes in ddb1e2b", "ddb1e2b94933f8794b42103330ca3c75ad4b606b", "", "unrecognized", legacy, legacyRaw},
		{"legacy wrong Ctl manifest", legacy.commit, strings.Repeat("0", 64), "does not match its manifest", legacy, legacyRaw},
		{"legacy duplicate", legacy.commit, "", "multiple exact matches", legacy, append(bytes.Clone(legacyRaw), legacyParts[2]...)},
		{"legacy truncated", legacy.commit, "", "no exact match", legacy, legacyRaw[:len(legacyRaw)-len(legacyParts[5])]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "private"), FullCommit: tc.full, CtlSHA256: tc.hint}
			writeRuntimeTestFile(t, rt.Ctl, tc.ctl)
			for _, prepare := range []bool{false, true} {
				if _, err := rt.resolveKexts(t.Context(), []kextRelease{tc.release}, prepare); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("invalid executable result = %v; want %s", err, tc.want)
				}
			}
			if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid executable resulted in cache files: %v", err)
			}
		})
	}
	t.Run("legacy directory name without manifest identity", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "runtimes", "6a1f03f")
		writeRuntimeTestFile(t, filepath.Join(dir, "manifest.json"), []byte(`{}`))
		writeRuntimeTestFile(t, filepath.Join(dir, runtimeTools().ctl), legacyRaw)
		rt, err := Resolve(root)
		if err != nil || rt.Commit != "6a1f03f" {
			t.Fatalf("directory-name selection = %q, %v", rt.Commit, err)
		}
		rt.KextCacheDir = filepath.Join(root, "private")
		if _, err := rt.resolveKexts(t.Context(), []kextRelease{legacy}, true); !errors.Is(err, errKextsUnavailable) {
			t.Fatalf("directory name alone verified the legacy release: %v", err)
		}
	})
	for _, hint := range []string{"", testDigest(legacyRaw)} {
		t.Run("legacy short only "+hint, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Commit: legacy.commit[:7], CtlSHA256: hint, Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "private")}
			writeRuntimeTestFile(t, rt.Ctl, legacyRaw)
			for _, prepare := range []bool{false, true} {
				if _, err := rt.resolveKexts(t.Context(), []kextRelease{legacy}, prepare); !errors.Is(err, errKextsUnavailable) {
					t.Fatalf("short commit verified the legacy release: %v", err)
				}
			}
			if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("short commit resulted in cache files: %v", err)
			}
		})
		t.Run("legacy full commit "+hint, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Commit: legacy.commit[:7], FullCommit: legacy.commit, CtlSHA256: hint, Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "private")}
			writeRuntimeTestFile(t, rt.Ctl, legacyRaw)
			source, err := rt.resolveKexts(t.Context(), []kextRelease{legacy}, true)
			if err != nil {
				t.Fatal(err)
			}
			assertRuntimeKextFiles(t, source, legacy.files)
		})
	}
}

func TestRuntimeKextThirdPartyAndSharedSources(t *testing.T) {
	root := t.TempDir()
	rt := Runtime{Dir: filepath.Join(root, "runtime"), Ctl: filepath.Join(root, "ctl"), DataDir: filepath.Join(root, "data")}
	writeRuntimeTestFile(t, rt.Ctl, []byte("synthetic test program"))
	bundled := filepath.Join(rt.Dir, "prebuilt", "kexts-custom")
	writeRuntimeKextTestSet(t, bundled, "custom", true)
	source, err := rt.PrepareKexts(t.Context())
	if err != nil || !sameFilePath(source.Dir, bundled) || len(source.Kexts) != 1 || source.Kexts[0].MinKernel != "26.0.0" {
		t.Fatalf("custom named set = %+v: %v", source, err)
	}
	writeRuntimeTestFile(t, filepath.Join(bundled, "Example.kext", "Contents", "MacOS", "Example"), []byte("corrupt"))
	if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("corrupt custom executable: %v", err)
	}
	if err := os.Rename(bundled, filepath.Join(root, "corrupt-test-set")); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, plist, binary, ctl string
	}{
		{"truncated files", `<?xml version="1.0"?><plist>`, "\xcf\xfa\xed\xfePART", `<?xml version="1.0"?><plist></plist>` + "\x00\xcf\xfa\xed\xfePARTcomplete"},
		{"mixed sets", "plist-from-set-a", "binary-from-set-b", "plist-from-set-a\x00binary-from-set-a\x00plist-from-set-b\x00binary-from-set-b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			shared := filepath.Join(rt.DataDir, "prebuilt", "kexts-shared")
			writeRuntimeKextTestSet(t, shared, "shared", true)
			manifest := filepath.Join(shared, "set.toml")
			raw, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			writeRuntimeTestFile(t, manifest, bytes.Replace(raw, []byte(testDigest([]byte("binary-shared"))), []byte(testDigest([]byte(test.binary))), 1))
			writeRuntimeTestFile(t, filepath.Join(shared, "Example.kext", "Contents", "Info.plist"), []byte(test.plist))
			writeRuntimeTestFile(t, filepath.Join(shared, "Example.kext", "Contents", "MacOS", "Example"), []byte(test.binary))
			writeRuntimeTestFile(t, rt.Ctl, []byte(test.ctl))
			if err := rt.CheckKexts(t.Context()); !errors.Is(err, errKextsUnavailable) {
				t.Fatalf("unknown shared set was accepted: %v", err)
			}
			if _, err := rt.PrepareKexts(t.Context()); !errors.Is(err, errKextsUnavailable) {
				t.Fatalf("unknown shared set was prepared: %v", err)
			}
		})
	}
	t.Run("no installed manifest", func(t *testing.T) {
		_, _, files := syntheticKextRelease(legacyCommit, true)
		writeRuntimeTestBundles(t, filepath.Join(rt.Dir, "prebuilt"), files, false)
		if err := rt.CheckKexts(t.Context()); !errors.Is(err, errKextsUnavailable) || !strings.Contains(err.Error(), "no local manifest") {
			t.Fatalf("unknown installed set without its own manifest: %v", err)
		}
	})
	t.Run("cannot borrow parent manifest", func(t *testing.T) {
		prebuilt := filepath.Join(rt.Dir, "prebuilt")
		writeRuntimeKextTestSet(t, bundled, "child", false)
		if err := os.Rename(filepath.Join(bundled, "set.toml"), filepath.Join(prebuilt, "set.toml")); err != nil {
			t.Fatal(err)
		}
		if err := rt.CheckKexts(t.Context()); !errors.Is(err, errKextsUnavailable) {
			t.Fatalf("unknown installed set borrowed its parent's manifest: %v", err)
		}
	})
}

func TestLegacyExpandedKextsPrecedeScan(t *testing.T) {
	release, raw, files := syntheticKextRelease(legacyCommit, true)
	raw = append(raw, files[2]...)
	for _, kind := range []string{"installed", "private", "shared", "missing"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Commit: "6a1f03f", Dir: filepath.Join(root, "runtime"), DataDir: filepath.Join(root, "shared"),
				Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "plugin")}
			writeRuntimeTestFile(t, rt.Ctl, raw)
			var want string
			switch kind {
			case "missing":
				rt.FullCommit = legacyCommit
			case "installed":
				want = filepath.Join(rt.Dir, "prebuilt")
				writeRuntimeTestBundles(t, want, files, false)
			case "private":
				want = filepath.Join(rt.KextCacheDir, "v1", testDigest(raw))
				if _, err := rt.publishKextSource(t.Context(), testDigest(raw), &release, files); err != nil {
					t.Fatal(err)
				}
			case "shared":
				want = filepath.Join(rt.DataDir, "prebuilt", "kexts-test")
				writeRuntimeTestBundles(t, want, files, false)
			}
			_, checkErr := rt.resolveKexts(t.Context(), []kextRelease{release}, false)
			source, prepareErr := rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			if kind == "missing" {
				for _, err := range []error{checkErr, prepareErr} {
					if err == nil || !strings.Contains(err.Error(), "multiple exact matches") {
						t.Fatalf("duplicate Ctl slice without an expanded set: %v", err)
					}
				}
				return
			}
			if checkErr != nil || prepareErr != nil || !sameFilePath(source.Dir, want) {
				t.Fatalf("expanded set %q: check = %v, prepare = %v; want %q", source.Dir, checkErr, prepareErr, want)
			}
			assertRuntimeKextFiles(t, source, release.files)
		})
	}
}

func TestRuntimeKextManifestKeys(t *testing.T) {
	root := t.TempDir()
	rt := Runtime{Dir: filepath.Join(root, "runtime"), Ctl: filepath.Join(root, "ctl")}
	writeRuntimeTestFile(t, rt.Ctl, []byte("third-party Ctl"))
	prebuilt := filepath.Join(rt.Dir, "prebuilt")
	writeRuntimeKextTestSet(t, prebuilt, "custom", false)
	path := filepath.Join(prebuilt, "set.toml")
	manifest, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, trailer, want string }{
		{`"sha\u003256"`, "", "SHA-256 does not match"},
		{`"sha\U0000003256"`, "", "SHA-256 does not match"},
		{`'sha256'`, "", "SHA-256 does not match"},
		{`"sha\u003256"`, `sha256 = "ignored"`, `duplicate kext setting "sha256"`},
		{`"sha256".value`, "", "unsupported kext setting"},
		{`"sha\x3256"`, "", "invalid kext key"},
	} {
		t.Run(tc.key+tc.trailer, func(t *testing.T) {
			writeRuntimeTestFile(t, path, fmt.Appendf(bytes.Clone(manifest), "%s = %q\n%s\n", tc.key, strings.Repeat("0", 64), tc.trailer))
			if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("manifest = %v; want %s", err, tc.want)
			}
		})
	}
	manifest = bytes.Replace(manifest, []byte("BundlePath ="), []byte(`"Bundle\u0050ath" =`), 1)
	writeRuntimeTestFile(t, path, fmt.Appendf(manifest, `"sha\u003256" = %q`, testDigest([]byte("binary-custom"))))
	if err := rt.CheckKexts(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func linkRuntimeTestDir(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("create directory junction: %v: %s", err, out)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(link); err != nil {
			t.Error(err)
		}
	})
}

func TestRuntimeKextPrivateCachePaths(t *testing.T) {
	release, raw, _ := syntheticKextRelease(wire2Commit, false)
	root := t.TempDir()
	parent := filepath.Join(root, "runtime")
	rt := Runtime{Commit: "c3f4008-wire2", FullCommit: wire2Commit, Dir: filepath.Join(parent, "compat", "wire2"),
		DataDir: filepath.Join(root, "shared")}
	rt.Ctl = filepath.Join(rt.Dir, "bin", "ctl")
	writeRuntimeTestFile(t, rt.Ctl, raw)
	writeRuntimeTestFile(t, filepath.Join(rt.DataDir, "sentinel"), []byte("shared"))
	alias := filepath.Join(root, "alias")
	linkRuntimeTestDir(t, rt.DataDir, alias)
	dirs := []string{parent, filepath.Join(parent, "other"), rt.Dir, filepath.Join(rt.Dir, "nested"), rt.DataDir, alias}
	if runtime.GOOS == "windows" {
		dirs = append(dirs, strings.ToUpper(rt.DataDir))
	}
	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			rt.KextCacheDir = filepath.Join(dir, "runtime-kexts")
			if _, err := rt.resolveKexts(t.Context(), []kextRelease{release}, true); err == nil || !strings.Contains(err.Error(), "inside protected runtime directory") {
				t.Fatalf("unsafe private cache resolved: %v", err)
			}
			if _, err := os.Lstat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("private cache path was changed: %v", err)
			}
		})
	}
	for _, part := range []string{"v1", filepath.Join("v1", testDigest(raw))} {
		t.Run(part, func(t *testing.T) {
			rt.KextCacheDir = filepath.Join(t.TempDir(), "plugin")
			path := filepath.Join(rt.KextCacheDir, part)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			linkRuntimeTestDir(t, rt.DataDir, path)
			if _, err := rt.resolveKexts(t.Context(), []kextRelease{release}, true); err == nil || !strings.Contains(err.Error(), "inside protected runtime directory") {
				t.Fatalf("unsafe cache target resolved: %v", err)
			}
			if entries, err := os.ReadDir(rt.DataDir); err != nil || len(entries) != 1 || entries[0].Name() != "sentinel" {
				t.Fatalf("shared cache was changed: %v, %v", entries, err)
			}
		})
	}
}

func TestRuntimeKextBundleLinks(t *testing.T) {
	root := t.TempDir()
	rt := Runtime{Dir: filepath.Join(root, "runtime"), Ctl: filepath.Join(root, "ctl")}
	writeRuntimeTestFile(t, rt.Ctl, []byte("third-party Ctl"))
	prebuilt := filepath.Join(rt.Dir, "prebuilt")
	writeRuntimeKextTestSet(t, prebuilt, "custom", true)
	contents := filepath.Join(prebuilt, "Example.kext", "Contents")
	assertRejected := func(t *testing.T) {
		t.Helper()
		_, prepareErr := rt.PrepareKexts(t.Context())
		for _, err := range []error{rt.CheckKexts(t.Context()), prepareErr} {
			if err == nil || !strings.Contains(err.Error(), "link or reparse point") {
				t.Fatalf("bundle link: %v", err)
			}
		}
	}
	t.Run("file symlink inside bundle", func(t *testing.T) {
		path := filepath.Join(contents, "Info.plist")
		writeRuntimeTestFile(t, filepath.Join(contents, "Info.real"), []byte("plist-custom"))
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			os.Remove(path)
			writeRuntimeTestFile(t, path, []byte("plist-custom"))
		})
		if err := os.Symlink("Info.real", path); err != nil {
			t.Skipf("file symlinks unavailable: %v", err)
		}
		assertRejected(t)
	})
	t.Run("directory junction inside bundle", func(t *testing.T) {
		original := filepath.Join(contents, "MacOS")
		target := filepath.Join(contents, "Executables")
		if err := os.Rename(original, target); err != nil {
			t.Fatal(err)
		}
		linkRuntimeTestDir(t, target, original)
		assertRejected(t)
	})
}

func TestPreparedKextBytesReachOpenCore(t *testing.T) {
	for _, kind := range []string{"installed third-party", "shared known"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Dir: filepath.Join(root, "runtime"), DataDir: filepath.Join(root, "shared"), Ctl: filepath.Join(root, "ctl"), QemuImg: "qemu-img"}
			var path string
			var want []byte
			var source KextSource
			var err error
			if kind == "shared known" {
				release, raw, files := syntheticKextRelease(standardCommit, false)
				writeRuntimeTestFile(t, rt.Ctl, raw)
				dir := filepath.Join(rt.DataDir, "prebuilt", "kexts-known")
				writeRuntimeTestBundles(t, dir, files, false)
				path, want = "Graft.kext/Contents/MacOS/Graft", files[1]
				source, err = rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			} else {
				writeRuntimeTestFile(t, rt.Ctl, []byte("third-party Ctl"))
				prebuilt := filepath.Join(rt.Dir, "prebuilt")
				writeRuntimeKextTestSet(t, prebuilt, "custom", true)
				writeRuntimeTestFile(t, filepath.Join(prebuilt, "Example.kext", "Contents", "Resources", "payload"), []byte("verified original resource"))
				path, want = "Example.kext/Contents/MacOS/Example", []byte("binary-custom")
				source, err = rt.PrepareKexts(t.Context())
			}
			if err != nil {
				t.Fatal(err)
			}
			writeRuntimeTestFile(t, filepath.Join(source.Dir, path), []byte("replacement executable"))
			writeRuntimeTestFile(t, filepath.Join(source.Dir, filepath.Dir(path), "extra"), []byte("added after validation"))
			efi := filepath.Join(root, "efi")
			for name, data := range map[string]string{
				"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "loader", "EFI/OC/config.plist": strings.Replace(fmt.Sprintf(menuConfig, ""), "<plist><dict>",
					"<plist><dict><key>Kernel</key><dict><key>Add</key><array/></dict>", 1),
			} {
				writeRuntimeTestFile(t, filepath.Join(efi, name), []byte(data))
			}
			rt.Commit = "selected-runtime"
			qcow := make([]byte, 512)
			copy(qcow, "QFI\xfb\x00\x00\x00\x03")
			rt.RunTool = func(_ context.Context, _ []string, _, tool string, args ...string) ([]byte, error) {
				if tool != rt.QemuImg {
					return nil, fmt.Errorf("unexpected tool %s %v", tool, args)
				}
				switch args[0] {
				case "info":
					return []byte(`{"format":"raw","virtual-size":512}`), nil
				case "convert":
					output := make([]byte, 512)
					if args[len(args)-3] != "raw" {
						output = qcow
					}
					return nil, os.WriteFile(args[len(args)-1], output, 0o600)
				default:
					return nil, fmt.Errorf("unexpected arguments %v", args)
				}
			}
			vm := VMDetail{VM: VM{Name: "existing", Dir: t.TempDir(), State: "stopped"}}
			meta := CustomOpenCoreMeta{Locked: true}
			if err := rt.repairOpenCore(t.Context(), vm, &meta, "", efi, true, &source); err != nil {
				t.Fatal(err)
			}
			if !meta.Injected || meta.RuntimeCommit != rt.Commit {
				t.Fatalf("repair metadata = %+v", meta)
			}
			kexts := filepath.Join(vm.Dir, openCoreEFI, "EFI", "OC", "Kexts")
			if raw, err := os.ReadFile(filepath.Join(kexts, path)); err != nil || !bytes.Equal(raw, want) {
				t.Fatalf("staged executable = %q, %v; want %q", raw, err, want)
			}
			if _, err := os.Lstat(filepath.Join(kexts, filepath.Dir(path), "extra")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unverified extra file reached EFI: %v", err)
			}
			if kind == "installed third-party" {
				if raw, err := os.ReadFile(filepath.Join(kexts, "Example.kext", "Contents", "Resources", "payload")); err != nil || string(raw) != "verified original resource" {
					t.Fatalf("third-party resource = %q, %v", raw, err)
				}
			}
		})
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
	runtimeRoot, err := openRuntimeDir(filepath.Dir(installedRoot))
	if err != nil {
		t.Fatal(err)
	}
	defer runtimeRoot.Close()
	resolved, child, err := readWire2Manifest(runtimeRoot, filepath.Base(installedRoot), wire2ManifestSHA, runtimeTools())
	if err == nil {
		err = verifyWire2Tree(child, wire2TreeSHA)
		child.Close()
	}
	if err != nil || resolved.FullCommit != wire2Commit || resolved.SHA256[runtimeTools().ctl] != standardKextReleases[1].ctlSHA256 {
		t.Fatalf("installed child manifest = %+v, %v", resolved, err)
	}
	// Verify generic PE64 extraction (future-runtime fallback with no pinned release table) matches exact pinned digests.
	for _, sample := range []struct {
		id, dir string
		release kextRelease
	}{
		{"future-c3f4008", installedRoot, standardKextReleases[0]},
		{"future-c3f4008-wire2", filepath.Join(installedRoot, "compat", "wire2"), standardKextReleases[1]},
	} {
		t.Run(sample.id, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Commit: "4c2f56e", FullCommit: "4c2f56ee94b6f6cf6da17f88d681924a6d6baaa0",
				Ctl: filepath.Join(sample.dir, "bin", "reims-ctl.exe"), CtlSHA256: sample.release.ctlSHA256,
				KextCacheDir: filepath.Join(root, "private")}
			if _, err := rt.resolveKexts(t.Context(), nil, false); err != nil {
				t.Fatalf("generic PE check failed: %v", err)
			}
			if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("generic PE read-only check wrote cache: %v", err)
			}
			source, err := rt.resolveKexts(t.Context(), nil, true)
			if err != nil {
				t.Fatalf("generic PE prepare failed: %v", err)
			}
			assertRuntimeKextFiles(t, source, sample.release.files)
		})
	}
}

func buildSyntheticFuturePE64(t *testing.T) ([]byte, map[string][]byte) {
	t.Helper()
	const (
		imageBase   = uint64(0x140000000)
		rdataRVA    = uint32(0x1000)
		rdataOff    = uint32(0x200)
		headerBytes = 0x200
	)
	var rdata bytes.Buffer
	appendBlob := func(b []byte) (uint64, uint64) {
		for rdata.Len()%8 != 0 {
			rdata.WriteByte(0)
		}
		va := imageBase + uint64(rdataRVA) + uint64(rdata.Len())
		rdata.Write(b)
		return va, uint64(len(b))
	}
	machO := func(cpuType uint32, tag string) []byte {
		buf := make([]byte, 64)
		// 64-bit little-endian Mach-O header
		buf[0], buf[1], buf[2], buf[3] = 0xcf, 0xfa, 0xed, 0xfe
		buf[4] = byte(cpuType)
		buf[5] = byte(cpuType >> 8)
		buf[6] = byte(cpuType >> 16)
		buf[7] = byte(cpuType >> 24)
		buf[16] = 1 // ncmds = 1
		buf[20] = 8 // sizeofcmds = 8
		copy(buf[32:], tag)
		return buf
	}
	plist := func(id string) []byte {
		return []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id + `</string></dict></plist>`)
	}
	writeU64 := func(buf *bytes.Buffer, v uint64) {
		var b [8]byte
		for i := range 8 {
			b[i] = byte(v >> (8 * i))
		}
		buf.Write(b[:])
	}
	expectedFiles := map[string][]byte{}
	type kextSpec struct {
		bundle, id, exec, minK, maxK string
		cpuType                      uint32
		extraPath, extraData         string
	}
	writeKextArray := func(specs []kextSpec, record bool) {
		type encoded struct {
			bPtr, bLen, ePtr, eLen, fPtr, fCount, minPtr, minLen, maxPtr, maxLen uint64
		}
		var rows []encoded
		for _, s := range specs {
			pData := plist(s.id)
			eData := machO(s.cpuType, s.bundle)
			var pairs [][2]struct{ ptr, ln uint64 }
			addFile := func(rel string, data []byte) {
				pPtr, pLen := appendBlob([]byte(rel))
				dPtr, dLen := appendBlob(data)
				pairs = append(pairs, [2]struct{ ptr, ln uint64 }{{pPtr, pLen}, {dPtr, dLen}})
				if record {
					expectedFiles[s.bundle+"/"+rel] = data
				}
			}
			addFile("Contents/Info.plist", pData)
			addFile(s.exec, eData)
			if s.extraPath != "" {
				addFile(s.extraPath, []byte(s.extraData))
			}
			var fileSlice bytes.Buffer
			for _, pair := range pairs {
				writeU64(&fileSlice, pair[0].ptr)
				writeU64(&fileSlice, pair[0].ln)
				writeU64(&fileSlice, pair[1].ptr)
				writeU64(&fileSlice, pair[1].ln)
			}
			fPtr, _ := appendBlob(fileSlice.Bytes())
			bPtr, bLen := appendBlob([]byte(s.bundle))
			ePtr, eLen := appendBlob([]byte(s.exec))
			var minPtr, minLen, maxPtr, maxLen uint64
			if s.minK != "" {
				minPtr, minLen = appendBlob([]byte(s.minK))
			}
			if s.maxK != "" {
				maxPtr, maxLen = appendBlob([]byte(s.maxK))
			}
			rows = append(rows, encoded{bPtr, bLen, ePtr, eLen, fPtr, uint64(len(pairs)), minPtr, minLen, maxPtr, maxLen})
		}
		// Use a non-default Rust slot order (max, bundle, exec, files, min) to prove layout independence.
		var arr bytes.Buffer
		for _, r := range rows {
			writeU64(&arr, r.maxPtr)
			writeU64(&arr, r.maxLen)
			writeU64(&arr, r.bPtr)
			writeU64(&arr, r.bLen)
			writeU64(&arr, r.ePtr)
			writeU64(&arr, r.eLen)
			writeU64(&arr, r.fPtr)
			writeU64(&arr, r.fCount)
			writeU64(&arr, r.minPtr)
			writeU64(&arr, r.minLen)
		}
		appendBlob(arr.Bytes())
	}
	// First embed an ARM64 decoy set that must be ignored.
	writeKextArray([]kextSpec{
		{"Graft.kext", "ai.aneesiqbal.graft", "Contents/MacOS/Graft", "23.0.0", "", 0x0100000c, "", ""},
		{"ReimsGraphics.kext", "ai.aneesiqbal.ReimsGraphics", "Contents/MacOS/ReimsGraphics", "23.0.0", "", 0x0100000c, "", ""},
		{"RgfxGate.kext", "ai.aneesiqbal.RgfxGate", "Contents/MacOS/RgfxGate", "23.0.0", "", 0x0100000c, "", ""},
	}, false)
	// Next embed the real future x86-64 set with custom bounds and an extra resource file.
	writeKextArray([]kextSpec{
		{"Graft.kext", "ai.aneesiqbal.graft", "Contents/MacOS/Graft", "21.0.0", "28.99.99", 0x01000007, "", ""},
		{"ReimsGraphics.kext", "ai.aneesiqbal.ReimsGraphics", "Contents/MacOS/ReimsGraphics", "21.0.0", "28.99.99", 0x01000007, "Contents/Resources/notice.txt", "future resource"},
		{"RgfxGate.kext", "ai.aneesiqbal.RgfxGate", "Contents/MacOS/RgfxGate", "21.0.0", "28.99.99", 0x01000007, "", ""},
	}, true)
	// Pad rdata to 0x200 file alignment.
	for rdata.Len()%0x200 != 0 {
		rdata.WriteByte(0)
	}
	peBuf := make([]byte, headerBytes+rdata.Len())
	// DOS header
	peBuf[0], peBuf[1] = 'M', 'Z'
	peBuf[0x3c] = 0x80 // e_lfanew = 0x80
	// PE signature + COFF header at 0x80
	copy(peBuf[0x80:], "PE\x00\x00")
	// Machine = AMD64 (0x8664), NumberOfSections = 1, SizeOfOptionalHeader = 0xF0
	peBuf[0x84], peBuf[0x85] = 0x64, 0x86
	peBuf[0x86], peBuf[0x87] = 1, 0
	peBuf[0x94], peBuf[0x95] = 0xf0, 0x00
	// OptionalHeader64 at 0x98: Magic = 0x20b, ImageBase at +24 (0xb0), NumberOfRvaAndSizes = 16 at +108 (0x104)
	peBuf[0x98], peBuf[0x99] = 0x0b, 0x02
	for i := range 8 {
		peBuf[0xb0+i] = byte(imageBase >> (8 * i))
	}
	peBuf[0x104] = 16
	// Section header at 0x98 + 0xf0 = 0x188
	sec := peBuf[0x188 : 0x188+40]
	copy(sec[0:8], ".rdata")
	size := uint32(rdata.Len())
	for i := range 4 {
		sec[8+i] = byte(size >> (8 * i))
		sec[12+i] = byte(rdataRVA >> (8 * i))
		sec[16+i] = byte(size >> (8 * i))
		sec[20+i] = byte(rdataOff >> (8 * i))
	}
	copy(peBuf[headerBytes:], rdata.Bytes())
	return peBuf, expectedFiles
}

func TestFutureRuntimePE64KextExtraction(t *testing.T) {
	peRaw, wantFiles := buildSyntheticFuturePE64(t)
	root := t.TempDir()
	rt := Runtime{
		Commit:       "9999999",
		FullCommit:   "9999999999999999999999999999999999999999",
		Ctl:          filepath.Join(root, "runtimes", "9999999", "bin", "reims-ctl.exe"),
		CtlSHA256:    testDigest(peRaw),
		Dir:          filepath.Join(root, "runtimes", "9999999"),
		KextCacheDir: filepath.Join(root, "plugin", "runtime-kexts"),
		HostDataRoot: root,
	}
	writeRuntimeTestFile(t, rt.Ctl, peRaw)
	if err := rt.CheckKexts(t.Context()); err != nil {
		t.Fatalf("CheckKexts on future PE64 failed: %v", err)
	}
	if _, err := os.Stat(rt.KextCacheDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("CheckKexts wrote cache: %v", err)
	}
	source, err := rt.PrepareKexts(t.Context())
	if err != nil {
		t.Fatalf("PrepareKexts on future PE64 failed: %v", err)
	}
	if len(source.Kexts) != 3 || source.Kexts[0].MinKernel != "21.0.0" || source.Kexts[0].MaxKernel != "28.99.99" {
		t.Fatalf("unexpected future kext metadata: %+v", source.Kexts)
	}
	for rel, want := range wantFiles {
		got, err := os.ReadFile(filepath.Join(source.Dir, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("extracted %s mismatch: len=%d err=%v", rel, len(got), err)
		}
	}
	// Subsequent CheckKexts / PrepareKexts reuse the verified private cache cleanly.
	if err := rt.CheckKexts(t.Context()); err != nil {
		t.Fatalf("cached CheckKexts failed: %v", err)
	}
	if second, err := rt.PrepareKexts(t.Context()); err != nil || !sameFilePath(second.Dir, source.Dir) {
		t.Fatalf("cached PrepareKexts = %q, %v; want %q", second.Dir, err, source.Dir)
	}
}

func TestRuntimeKextManifestTOML(t *testing.T) {
	root := t.TempDir()
	rt := Runtime{Dir: filepath.Join(root, "runtime"), Ctl: filepath.Join(root, "ctl")}
	writeRuntimeTestFile(t, rt.Ctl, []byte("third-party Ctl"))
	prebuilt := filepath.Join(rt.Dir, "prebuilt")
	writeRuntimeKextTestSet(t, prebuilt, "custom", false)
	manifest := filepath.Join(prebuilt, "set.toml")
	raw, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, quote := range []string{strings.Repeat(`"`, 3), strings.Repeat("'", 3)} {
		t.Run(quote, func(t *testing.T) {
			fake := "\n[[kext]]\nBundlePath = 'Other.kext'\nPlistPath = 'Contents/Info.plist'\nExecutablePath = 'Contents/MacOS/Other'\nend = "
			doc := fmt.Appendf(bytes.Clone(raw), "\nnote = %s%s%s\nsha256 = %q\n", quote, fake, quote, testDigest([]byte("binary-other")))
			writeRuntimeTestFile(t, manifest, doc)
			if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "Example.kext") || !strings.Contains(err.Error(), "SHA-256 does not match") {
				t.Fatalf("multiline manifest digest attached to the wrong entry: %v", err)
			}
		})
	}
	writeRuntimeTestFile(t, manifest, append([]byte(`metadata.description = "example"
metadata.date = 1979-05-27 # : due
metadata.values = [true, 0xAB, 0o755, 0b10, -2_003, 1.2e+7, +inf, 1979-05-27 07:32:00.123-07:00, 1979-05-27, 07:32:00, { 'x.y' = 'x', a.b = 1 }] # comment
[ignored."metadata"]
'quoted' = """
multiline\
  continued
"""
[[ignored.items]]
value = false
MinKernel = 1
`), append(bytes.Clone(raw[bytes.Index(raw, []byte("[[kext]]")):]), []byte("\nmetadata.description = 'entry'\nmetadata.date = 1979-05-27 # : due\n")...)...))
	if err := rt.CheckKexts(t.Context()); err != nil {
		t.Fatalf("valid ignored metadata: %v", err)
	}
	writeRuntimeTestFile(t, manifest, append([]byte(`sha256 = "`+strings.Repeat("0", 64)+`"`+"\n"), raw...))
	if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), `must be set inside [[kext]]`) {
		t.Fatalf("top-level sha256 accepted: %v", err)
	}
	for _, extra := range []string{`note = """unterminated`, `note = [true,`, `note = { a = 1, }`, `note = definitely_not_toml`, `note = 01`, `note = 2024-02-30`, `note = { a = 1, "\u0061" = 2 }`} {
		t.Run(extra, func(t *testing.T) {
			writeRuntimeTestFile(t, manifest, fmt.Appendf(bytes.Clone(raw), "\n%s\n", extra))
			if err := rt.CheckKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "read kext manifest: TOML line") {
				t.Fatalf("invalid TOML accepted: %v", err)
			}
		})
	}
}

func TestRuntimeKextPublicationBlockers(t *testing.T) {
	release, raw, _ := syntheticKextRelease(standardCommit, false)
	for _, tc := range []struct {
		name   string
		create func(*testing.T, string)
	}{
		{".", func(t *testing.T, path string) { writeRuntimeTestFile(t, path, []byte("blocker")) }},
		{"v1", func(t *testing.T, path string) { writeRuntimeTestFile(t, path, []byte("blocker")) }},
		{"v1.publish.lock", func(t *testing.T, path string) {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"v1.publish.lock-readonly", func(t *testing.T, path string) {
			lock := filepath.Join(filepath.Dir(path), kextPublishLock)
			writeRuntimeTestFile(t, lock, nil)
			if err := os.Chmod(lock, 0o444); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(lock, 0o600) })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			rt := Runtime{Ctl: filepath.Join(root, "ctl"), KextCacheDir: filepath.Join(root, "runtime-kexts"), HostDataRoot: root}
			writeRuntimeTestFile(t, rt.Ctl, raw)
			tc.create(t, filepath.Join(rt.KextCacheDir, tc.name))
			_, check := rt.resolveKexts(t.Context(), []kextRelease{release}, false)
			_, prepare := rt.resolveKexts(t.Context(), []kextRelease{release}, true)
			wantName := filepath.Base(filepath.Join(rt.KextCacheDir, tc.name))
			if tc.name == "v1.publish.lock-readonly" {
				wantName = kextPublishLock
			}
			if check == nil || prepare == nil || check.Error() != prepare.Error() || !strings.Contains(check.Error(), "GPU kext cache publication blocked") || !strings.Contains(check.Error(), wantName) {
				t.Fatalf("check = %v; prepare = %v", check, prepare)
			}
		})
	}
	t.Run("missing private cache dir", func(t *testing.T) {
		root := t.TempDir()
		rt := Runtime{Ctl: filepath.Join(root, "ctl"), HostDataRoot: root}
		writeRuntimeTestFile(t, rt.Ctl, raw)
		_, check := rt.resolveKexts(t.Context(), []kextRelease{release}, false)
		_, prepare := rt.resolveKexts(t.Context(), []kextRelease{release}, true)
		if check == nil || prepare == nil || check.Error() != prepare.Error() || !strings.Contains(check.Error(), "private cache directory is unavailable") {
			t.Fatalf("check = %v; prepare = %v", check, prepare)
		}
	})
}

func TestCheckPluginDataPathProtectsBothHostAndTargetRoots(t *testing.T) {
	hostA := t.TempDir()
	hostB := t.TempDir()
	writeRuntimeTestFile(t, filepath.Join(hostA, "reims-go.json"), []byte(`{"active_runtime":"c3f4008"}`))
	writeRuntimeTestFile(t, filepath.Join(hostB, "reims-go.json"), []byte(`{"active_runtime":"c3f4008"}`))
	runtimeA := filepath.Join(hostA, "runtimes", "c3f4008")
	if err := os.MkdirAll(runtimeA, 0o700); err != nil {
		t.Fatal(err)
	}
	aliasToA := filepath.Join(t.TempDir(), "plugin-data-alias")
	linkRuntimeTestDir(t, runtimeA, aliasToA)
	if err := CheckPluginDataPath(aliasToA, filepath.Join(aliasToA, "operations"), hostB); err == nil || !strings.Contains(err.Error(), "inside protected runtime directory") {
		t.Fatalf("cross-host plugin data alias accepted: %v", err)
	}
	safeData := filepath.Join(hostA, "plugins", "data", PluginID)
	if err := os.MkdirAll(safeData, 0o700); err != nil {
		t.Fatal(err)
	}
	linkRuntimeTestDir(t, runtimeA, filepath.Join(safeData, "cache"))
	if err := CheckPluginDataPath(safeData, filepath.Join(safeData, "operations"), hostB); err == nil || !strings.Contains(err.Error(), "inside protected runtime directory") {
		t.Fatalf("aliased cache directory accepted: %v", err)
	}
}

func TestPrepareKextsProtectsInactiveRuntime(t *testing.T) {
	root := t.TempDir()
	active := filepath.Join(root, "runtimes", "c3f4008")
	inactive := filepath.Join(root, "runtimes", "ddb1e2b")
	writeRuntimeTestFile(t, filepath.Join(active, "manifest.json"), []byte(`{"commit":"c3f4008"}`))
	writeRuntimeTestFile(t, filepath.Join(active, runtimeTools().ctl), []byte("Ctl"))
	writeRuntimeTestFile(t, filepath.Join(inactive, "manifest.json"), []byte(`{"commit":"ddb1e2b"}`))
	writeRuntimeTestFile(t, filepath.Join(root, "reims-go.json"), []byte(`{"active_runtime":"c3f4008"}`))
	rt, err := Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	rt.KextCacheDir = filepath.Join(inactive, "runtime-kexts")
	if _, err := rt.PrepareKexts(t.Context()); err == nil || !strings.Contains(err.Error(), "inside protected runtime directory") {
		t.Fatalf("unsafe inactive runtime accepted: %v", err)
	}
	if entries, err := os.ReadDir(inactive); err != nil || len(entries) != 1 || entries[0].Name() != "manifest.json" {
		t.Fatalf("inactive runtime changed: %v, %v", entries, err)
	}
}
