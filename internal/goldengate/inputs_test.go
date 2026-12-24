package goldengate

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestDonorBundleConnectivity(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	repo := filepath.Join(work, "source")
	t.Cleanup(func() { removeDonorGitDir(repo) })
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := runDonorGit(t.Context(), git, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run(work, "init", "--quiet", "--initial-branch=goldengate", repo)
	for _, value := range []string{"parent", "pinned"} {
		putTestFile(t, filepath.Join(repo, "input"), value)
		run(repo, "add", "input")
		run(repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "-m", value)
	}
	commit := run(repo, "rev-parse", "HEAD")
	full := filepath.Join(work, "full.bundle")
	run(repo, "bundle", "create", full, donorSourceRef)
	if err := checkDonorBundle(t.Context(), git, work, full, commit); err != nil {
		t.Fatal(err)
	}
	if err := checkDonorBundle(t.Context(), git, work, full, run(repo, "rev-parse", "HEAD^")); err == nil {
		t.Fatal("accepted a different commit")
	}

	putTestFile(t, filepath.Join(repo, ".git", "shallow"), commit+"\n")
	shallow := filepath.Join(work, "shallow.bundle")
	run(repo, "bundle", "create", shallow, donorSourceRef)
	info, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(full, info.Size()-10); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(work, "empty.git")
	run(work, "init", "--bare", "--quiet", empty)
	for _, file := range []string{shallow, full} {
		run(empty, "bundle", "verify", file)
		if err := checkDonorBundle(t.Context(), git, work, file, commit); err == nil {
			t.Fatalf("accepted incomplete pack %s", file)
		}
	}
}

func TestInterruptedGitFetch(t *testing.T) {
	for _, message := range []string{"error: RPC failed; curl 56 Recv failure", "curl 92 HTTP/2 stream reset", "fatal: early EOF", "Connection reset by peer"} {
		if !interruptedGitFetch.MatchString(message) {
			t.Errorf("missed interrupted transfer %q", message)
		}
	}
	for _, message := range []string{"curl 60 SSL certificate problem", "curl 22 HTTP 403", "Authentication failed", "not our ref", "No space left on device", "invalid index-pack output"} {
		if interruptedGitFetch.MatchString(message) {
			t.Errorf("unexpected retry for %q", message)
		}
	}
}

func TestInspectInputsReadOnly(t *testing.T) {
	data := filepath.Join(t.TempDir(), "plugin data")
	manifest := Manifest{SystemAssets: []UpstreamAsset{{ID: "kdk", Name: "fixture KDK.dmg", SHA256: strings.Repeat("a", 64)}}}
	full := []string{"kernel_repair_efi.tar", "kernel_repair_binding.tar", "intel_commpage_abi.hpp", PatcherSupportPkgFilename}
	if empty := InspectInputs("", manifest); empty.SourceInputsDir != "" || empty.CachedKDKPath != "" ||
		empty.SourceInputsMissing == nil || len(empty.SourceInputsMissing) != 0 || !strings.Contains(empty.SourceInputsError, "plugin data directory") {
		t.Fatalf("no data directory: %+v", empty)
	}
	first := InspectInputs(data, manifest)
	if first.SourceInputsDir != filepath.Join(data, "cache", "source-inputs") || first.CachedKDKPath != filepath.Join(data, "cache", "fixture KDK.dmg") ||
		first.CachedKDKPresent || first.SourceInputsError != "" || !slices.Equal(first.SourceInputsMissing, full) {
		t.Fatalf("empty cache: %+v", first)
	}
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precheck created its cache: %v", err)
	}

	putTestFile(t, filepath.Join(first.SourceInputsDir, full[1]), "exists")
	if err := os.Mkdir(filepath.Join(first.SourceInputsDir, full[2]), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(first.CachedKDKPath, 0o755); err != nil {
		t.Fatal(err)
	}
	partial := InspectInputs(data, manifest)
	if partial.CachedKDKPresent || !slices.Equal(partial.SourceInputsMissing, []string{full[0], full[2], full[3]}) || partial.SourceInputsError != "" {
		t.Fatalf("partial cache: %+v", partial)
	}
	restore := makeIPSW(t, "Restore.plist", DefaultMacOSVersion, DefaultBuild)
	prepared, err := PrepareInputs(t.Context(), BuildOptions{IPSWPath: restore}, filepath.Join(data, "cache"), Manifest{}, nil)
	if err != nil || prepared.Files[full[1]] != filepath.Join(first.SourceInputsDir, full[1]) ||
		prepared.Files[full[0]] != "" || partial.SourceInputsMode != "on-donor" {
		t.Fatalf("manual files should be optional: %+v / %v", prepared.Files, err)
	}

	for _, name := range []string{filepath.Join(first.SourceInputsDir, full[2]), first.CachedKDKPath} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range full {
		putTestFile(t, filepath.Join(first.SourceInputsDir, name), "contents are not checked at preflight")
	}
	putTestFile(t, first.CachedKDKPath, "wrong SHA-256")
	complete := InspectInputs(data, manifest)
	raw, err := json.Marshal(complete)
	if err != nil || !strings.Contains(string(raw), `"sourceInputsMissing":[]`) || !complete.CachedKDKPresent || complete.SourceInputsError != "" || complete.SourceInputsMode != "on-donor" {
		t.Fatalf("complete cache: %s, %v", raw, err)
	}
	wrongKDK := filepath.Join(data, "explicit.dmg")
	putTestFile(t, wrongKDK, "also incorrect")
	_, err = PrepareInputs(t.Context(), BuildOptions{KDKPath: wrongKDK}, filepath.Join(data, "cache"), manifest, nil)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch for "+wrongKDK) {
		t.Fatalf("explicit KDK did not take precedence: %v", err)
	}
	if _, err := os.Stat(first.CachedKDKPath); err != nil {
		t.Fatalf("explicit KDK check modified the cache: %v", err)
	}
	blockedData := filepath.Join(t.TempDir(), "blocked")
	putTestFile(t, filepath.Join(blockedData, "cache"), "file in place of directory")
	blocked := InspectInputs(blockedData, Manifest{})
	if !strings.Contains(blocked.SourceInputsError, filepath.Join(blockedData, "cache")) || blocked.CachedKDKPresent ||
		filepath.Base(blocked.CachedKDKPath) != "Kernel_Debug_Kit_26.7.3_build_25G342.dmg" {
		t.Fatalf("blocked parent: %+v", blocked)
	}
}

func TestReleaseAttachmentProjectionAndBridge(t *testing.T) {
	dir := t.TempDir()
	const bundle = "asset [1] 20% (owner's).tar"
	const manifestJSON = `{"downloads":[{"name":"restore.ipsw"},{"name":"psp.dmg","row":"psp_2.0.5"},{"name":"remote"}],"assets":[{"file":"asset.zip"},{"file":"restore.ipsw"}],"bundle":{"file":"asset [1] 20% (owner's).tar","members":[{"file":"not-a-release-attachment"}]}}`
	manifestPath := filepath.Join(dir, "release.json")
	putTestFile(t, manifestPath, manifestJSON)
	putTestFile(t, manifestPath+".sig", "original signature bytes")
	for _, asset := range []string{"restore.ipsw", "psp.dmg", "asset.zip", bundle, "not-a-release-attachment"} {
		putTestFile(t, filepath.Join(dir, asset), asset)
	}
	restore := makeIPSW(t, "Restore.plist", DefaultMacOSVersion, DefaultBuild)
	prepared, err := PrepareInputs(t.Context(), BuildOptions{
		IPSWPath: restore, ReleaseManifestPath: manifestPath, ReleaseSignaturePath: manifestPath + ".sig",
	}, dir, Manifest{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.ReleaseRoot.Close()
	bridge, err := StartLoopbackBridge(t.Context(), BridgeOptions{
		Files: prepared.Files, ReleaseRoot: prepared.ReleaseRoot, ReleaseMetadata: prepared.ReleaseMetadata,
		EFIDestPath: filepath.Join(dir, "efi.tar"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close(t.Context())

	get := func(key string, auth bool) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, bridge.URL()+"/files/"+url.PathEscape(key), nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+bridge.Token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		if err := errors.Join(err, resp.Body.Close()); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(data)
	}
	for _, name := range []string{"restore.ipsw", "psp.dmg", "asset.zip", bundle} {
		if status, body := get(ReleaseAssetKeyPrefix+name, true); status != http.StatusOK || body != name {
			t.Fatalf("%q: %d %q", name, status, body)
		}
	}
	for _, name := range []string{"remote", "not-a-release-attachment"} {
		if status, _ := get(ReleaseAssetKeyPrefix+name, true); status != http.StatusNotFound {
			t.Fatalf("unavailable asset %q: %d", name, status)
		}
	}
	if status, _ := get(ReleaseAssetKeyPrefix+bundle, false); status != http.StatusUnauthorized {
		t.Fatalf("download without authentication: %d", status)
	}
	putTestFile(t, manifestPath, `{"assets":[]}`)
	putTestFile(t, manifestPath+".sig", "new signature bytes")
	for key, want := range map[string]string{"hao-release": manifestJSON, "hao-release-signature": "original signature bytes"} {
		if status, body := get(key, true); status != http.StatusOK || body != want {
			t.Fatalf("%s: %d %q", key, status, body)
		}
	}
	script := BuildGuestAssemblyScript(bridge.GuestURL(), bridge.Token, BuildOptions{ReleaseManifestPath: manifestPath}, bundle)
	if !strings.Contains(script, `fetch 'release-asset-asset%20%5B1%5D%2020%25%20%28owner%27s%29.tar' "$assets_dir/"'asset [1] 20% (owner'"'"'s).tar'`) {
		t.Fatal("guest did not preserve the attachment name over both URL and shell escaping")
	}

	t.Run("replacement link", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "outside.txt")
		putTestFile(t, outside, "outside directory bytes")
		link := filepath.Join(dir, bundle)
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, link); err != nil {
			if runtime.GOOS != "windows" {
				t.Skipf("cannot create a symlink: %v", err)
			}
			// A junction exercises reparse point rejection without symlink privileges.
			cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				`New-Item -ItemType Junction -Path $env:GG_TEST_JUNCTION -Target $env:GG_TEST_TARGET -ErrorAction Stop | Out-Null`)
			cmd.Env = append(os.Environ(), "GG_TEST_JUNCTION="+link, "GG_TEST_TARGET="+filepath.Dir(outside))
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("cannot create a Windows junction: %v\n%s", err, output)
			}
		}
		if status, body := get(ReleaseAssetKeyPrefix+bundle, true); status != http.StatusInternalServerError || strings.Contains(body, "outside directory bytes") {
			t.Fatalf("asset replacement escaped the manifest directory: %d %q", status, body)
		}
		putTestFile(t, manifestPath, manifestJSON)
		if _, err := PrepareInputs(t.Context(), BuildOptions{ReleaseManifestPath: manifestPath}, dir, Manifest{}, nil); err == nil || !strings.Contains(err.Error(), "reparse points") {
			t.Fatalf("initial link: %v", err)
		}
	})
}

func TestReleaseAttachmentErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "release.json")
	if err := os.Mkdir(filepath.Join(dir, "directory"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ raw, want string }{
		{`{"downloads":[{"name":"missing.dmg","row":"psp_2.0.5"}]}`, "PatcherSupportPkg 2.0.5 file named \"missing.dmg\""},
		{`{"assets":[{"file":"file.tar"}],"bundle":{"file":"FILE.TAR"}}`, "bundle.file file name \"FILE.TAR\" conflicts"},
		{`{"downloads":[{"name":"a","row":7}]}`, "downloads[0].row"},
		{`{"downloads":[{"name":"a","row":null}]}`, "downloads[0].row"},
		{`{"assets":[{"file":17}]}`, "assets[0].file"},
		{`{"bundle":{"file":false}}`, "bundle.file"},
		{`{"assets":[{"file":"directory"}]}`, "expected a regular file"},
	} {
		putTestFile(t, path, tc.raw)
		_, err := PrepareInputs(t.Context(), BuildOptions{ReleaseManifestPath: path}, dir, Manifest{}, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.raw, tc.want, err)
		}
	}
}
