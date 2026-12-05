package goldengate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestPSPDefaultPrepareAndLegacyMigration(t *testing.T) {
	const content = "Dortania fixture"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = fmt.Fprint(w, content)
	}))
	defer server.Close()
	asset := UpstreamAsset{ID: pspID, URL: server.URL + "/Universal-Binaries.dmg", Size: int64(len(content)), SHA256: shaString(content)}
	manifest := Manifest{SystemAssets: []UpstreamAsset{asset}}
	ipsw := makeIPSW(t, "Restore.plist", DefaultMacOSVersion, DefaultBuild)
	for _, legacy := range []string{"", content, strings.Repeat("x", len(content))} {
		t.Run(fmt.Sprintf("legacy=%q", legacy), func(t *testing.T) {
			data := t.TempDir()
			cache := filepath.Join(data, "cache")
			old := filepath.Join(cache, "source-inputs", PatcherSupportPkgFilename)
			if legacy != "" {
				putTestFile(t, old, legacy)
			}
			before := requests.Load()
			if status := InspectInputs(data, manifest); status.CachedPSPReady || status.SourceInputsMode != "on-donor" {
				t.Fatalf("unverified PSP shown as ready: %+v", status)
			}
			prepared, err := PrepareInputs(t.Context(), BuildOptions{IPSWPath: ipsw}, cache, manifest, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer prepared.Close()
			want := filepath.Join(cache, PatcherSupportPkgFilename)
			if prepared.Files[pspID] != want || prepared.Files["kernel_repair_efi.tar"] != "" {
				t.Fatalf("wrong prep files: %+v", prepared.Files)
			}
			if got, err := os.ReadFile(want); err != nil || string(got) != content {
				t.Fatalf("canonical PSP: %q %v", got, err)
			}
			if legacy != "" {
				if got, err := os.ReadFile(old); err != nil || string(got) != legacy {
					t.Fatalf("migration changed legacy: %q %v", got, err)
				}
			}
			calls := requests.Load() - before
			if (legacy == content && calls != 0) || (legacy != content && calls != 1) {
				t.Fatalf("unexpected HTTP requests: %d", calls)
			}
			if !InspectInputs(data, manifest).CachedPSPReady {
				t.Fatal("successful verification should register PSP")
			}
			before = requests.Load()
			reused, err := PrepareInputs(t.Context(), BuildOptions{IPSWPath: ipsw}, cache, manifest, nil)
			defer reused.Close()
			if err != nil || requests.Load() != before {
				t.Fatalf("canonical hit: %d new requests, %v", requests.Load()-before, err)
			}
			when := time.Now().Add(-time.Hour)
			if err := os.Chtimes(want, when, when); err != nil {
				t.Fatal(err)
			}
			if legacy == content {
				if !InspectInputs(data, manifest).CachedPSPReady {
					t.Fatal("verified legacy cache should still count")
				}
				if err := os.Chtimes(old, when, when); err != nil {
					t.Fatal(err)
				}
			}
			if InspectInputs(data, manifest).CachedPSPReady {
				t.Fatal("stale verification evidence accepted")
			}
		})
	}
}

func TestPSPRangeAndInvalidDownload(t *testing.T) {
	const content = "PatcherSupportPkg"
	for _, scenario := range []string{"resume", "sha", "size", "cancel", "http"} {
		t.Run(scenario, func(t *testing.T) {
			cache := t.TempDir()
			part := filepath.Join(cache, PatcherSupportPkgFilename+".part")
			var resume atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if scenario == "http" {
					http.Error(w, "unavailable", http.StatusServiceUnavailable)
					return
				}
				if r.Header.Get("Range") == "bytes=4-" {
					resume.Store(true)
					w.Header().Set("Content-Range", fmt.Sprintf("bytes 4-%d/%d", len(content)-1, len(content)))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = fmt.Fprint(w, content[4:])
					return
				}
				if scenario == "sha" {
					_, _ = fmt.Fprint(w, strings.Repeat("x", len(content)))
					return
				}
				_, _ = fmt.Fprint(w, content)
			}))
			defer server.Close()
			asset := UpstreamAsset{ID: pspID, URL: server.URL, Size: int64(len(content)), SHA256: shaString(content)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := ""
			switch scenario {
			case "resume":
				putTestFile(t, part, content[:4])
			case "size":
				asset.Size++
				want = "GG_PSP_HASH"
			case "sha":
				want = "GG_PSP_HASH"
			case "cancel":
				cancel()
				want = "canceled"
			case "http":
				want = "GG_PSP_DOWNLOAD"
			}
			root, err := os.OpenRoot(cache)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			psp, err := preparePSP(ctx, root, asset, func(ProgressEvent) {})
			if want == "" {
				if err != nil || !resume.Load() || psp == nil || !cachedPSPReady(cache, asset, false) {
					t.Fatalf("resume: %v %v %v", psp, err, resume.Load())
				}
			} else if err == nil || !strings.Contains(err.Error(), want) || cachedPSPReady(cache, asset, false) {
				t.Fatalf("invalid download: %v %v", psp, err)
			}
			if scenario != "http" {
				if _, err := os.Stat(part); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected retained part: %v", err)
				}
			}
		})
	}
}

func TestPSPRejectsLinkedDownloadParts(t *testing.T) {
	const content = "PSP download fixture"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		// A server may return 200 even when the client requests a range.
		_, _ = fmt.Fprint(w, content)
	}))
	defer server.Close()
	asset := UpstreamAsset{ID: pspID, URL: server.URL, Size: int64(len(content)), SHA256: shaString(content)}

	type linkCase struct {
		name   string
		create func(*testing.T, string, string) error
		detail string
	}
	links := []linkCase{
		{"symlink", func(t *testing.T, target, path string) error { createPSPTestSymlink(t, target, path); return nil }, "regular file"},
		{"hard link", func(_ *testing.T, target, path string) error { return os.Link(target, path) }, "one hard link"},
	}
	if runtime.GOOS == "windows" {
		links = append(links, linkCase{"junction", func(t *testing.T, target, path string) error {
			cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-Command",
				"$ErrorActionPreference = 'Stop'; New-Item -ItemType Junction -Path $env:GG_TEST_JUNCTION -Target $env:GG_TEST_TARGET | Out-Null")
			cmd.Env = append(os.Environ(), "GG_TEST_JUNCTION="+path, "GG_TEST_TARGET="+filepath.Dir(target))
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("create junction: %s: %w", out, err)
			}
			return nil
		}, "regular file"})
	}
	for _, link := range links {
		t.Run(link.name, func(t *testing.T) {
			const existing = "external contents"
			outside := filepath.Join(t.TempDir(), "outside.dmg")
			putTestFile(t, outside, existing)
			cache := t.TempDir()
			part := filepath.Join(cache, PatcherSupportPkgFilename+".part")
			if err := link.create(t, outside, part); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(cache)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if _, err := preparePSP(t.Context(), root, asset, func(ProgressEvent) {}); err == nil || !strings.Contains(err.Error(), link.detail) {
				t.Errorf("linked partial was not rejected: %v", err)
			}
			if got, err := os.ReadFile(outside); err != nil || string(got) != existing {
				t.Errorf("external file changed: %q %v", got, err)
			}
			if requests.Load() != 0 {
				t.Error("downloader contacted the server before rejecting the linked partial")
			}
		})
	}
}

func createPSPTestSymlink(t *testing.T, target, path string) {
	t.Helper()
	const errorPrivilegeNotHeld syscall.Errno = 1314
	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, errorPrivilegeNotHeld) {
			t.Skip("Windows file symlinks require Developer Mode or SeCreateSymbolicLinkPrivilege")
		}
		t.Fatal(err)
	}
}

func TestBridgeRejectsReplacedPSP(t *testing.T) {
	const original, replacement = "verified bytes", "replaced bytes"
	for _, kind := range []string{"regular", "symlink", "hard link"} {
		t.Run(kind, func(t *testing.T) {
			cache := t.TempDir()
			dest := filepath.Join(cache, PatcherSupportPkgFilename)
			putTestFile(t, dest, original)
			info, err := os.Stat(dest)
			if err != nil {
				t.Fatal(err)
			}
			asset := UpstreamAsset{ID: pspID, Size: int64(len(original)), SHA256: shaString(original)}
			inputs, err := PrepareInputs(t.Context(), BuildOptions{
				IPSWPath: makeIPSW(t, "Restore.plist", DefaultMacOSVersion, DefaultBuild),
			}, cache, Manifest{SystemAssets: []UpstreamAsset{asset}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer inputs.Close()
			bridge, err := StartLoopbackBridge(t.Context(), BridgeOptions{
				Files: inputs.Files, PSP: inputs.PSP, EFIDestPath: filepath.Join(t.TempDir(), "EFI.tar.gz"),
			})
			if err != nil {
				t.Fatal(err)
			}
			defer bridge.Close(t.Context())
			if status, body := requestBridge(t, bridge, http.MethodGet, "/files/"+pspID, nil, true); status != 200 || string(body) != original {
				t.Fatalf("verified PSP: HTTP %d %q", status, body)
			}
			if err := os.Rename(dest, filepath.Join(cache, "original.dmg")); err != nil {
				t.Fatal(err)
			}
			if kind == "regular" {
				putTestFile(t, dest, replacement)
				if err := os.Chtimes(dest, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			} else {
				outside := filepath.Join(t.TempDir(), "outside.dmg")
				putTestFile(t, outside, replacement)
				if kind == "symlink" {
					createPSPTestSymlink(t, outside, dest)
				} else if err := os.Link(outside, dest); err != nil {
					t.Fatal(err)
				}
			}
			if status, body := requestBridge(t, bridge, http.MethodGet, "/files/"+pspID, nil, true); status != 500 || strings.Contains(string(body), replacement) {
				t.Fatalf("replaced PSP: HTTP %d %q", status, body)
			}
		})
	}
}

func TestLocalIPSWChecksum(t *testing.T) {
	ipsw := makeIPSW(t, "Restore.plist", DefaultMacOSVersion, DefaultBuild)
	cache := t.TempDir()
	asset := UpstreamAsset{ID: "restore-ipsw", SHA256: shaString("wrong")}
	_, err := PrepareInputs(t.Context(), BuildOptions{IPSWPath: ipsw}, cache, Manifest{SystemAssets: []UpstreamAsset{asset}}, nil)
	if err == nil || !strings.Contains(err.Error(), "GG_IPSW_HASH") || !strings.Contains(err.Error(), "actual=") {
		t.Fatalf("wrong local IPSW returned %v", err)
	}
	asset.SHA256, err = fileSHA256(t.Context(), ipsw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareInputs(t.Context(), BuildOptions{IPSWPath: ipsw}, cache, Manifest{SystemAssets: []UpstreamAsset{asset}}, nil); err != nil {
		t.Fatalf("verified IPSW: %v", err)
	}
}
