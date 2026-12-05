package goldengate

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDonorScriptSyntaxAndPreflight(t *testing.T) {
	bash := os.Getenv("GOLDENGATE_TEST_BASH")
	if bash == "" && runtime.GOOS != "windows" {
		bash, _ = exec.LookPath("bash")
	}
	if bash == "" {
		t.Skip("set GOLDENGATE_TEST_BASH to check the embedded Bash script")
	}
	bridge := &LoopbackBridge{Addr: "127.0.0.1:5000", Token: strings.Repeat("0", 64)}
	opts := BuildOptions{DiskSize: "80G"}
	for _, release := range []string{"", "release.json"} {
		opts.ReleaseManifestPath = release
		cmd := exec.CommandContext(t.Context(), bash, "-n")
		cmd.Stdin = strings.NewReader(DonorAssemblyScript(bridge, opts, "foo bar.tar"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Bash syntax (%q): %s %v", release, output, err)
		}
	}
	cmd := exec.CommandContext(t.Context(), bash, "-s")
	cmd.Stdin = strings.NewReader(`PATH=/no-golden-gate-python
uname() { printf 'x86_64\n'; }
sw_vers() { printf '25G342\n'; }
sudo() { printf 'unexpected sudo\n' >&2; }
diskutil() { printf 'unexpected diskutil\n' >&2; }
` + DonorAssemblyScript(bridge, BuildOptions{DiskSize: "80G"}))
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "GG_DONOR_PYTHON") || strings.Contains(string(output), "unexpected") {
		t.Fatalf("preflight did not stop before disk discovery: %s %v", output, err)
	}
}

func TestPinnedUpstreamCLIAndLock(t *testing.T) {
	top := os.Getenv("GOLDENGATE_TEST_HAO_PATCHER")
	if top == "" {
		t.Skip("set GOLDENGATE_TEST_HAO_PATCHER to the pinned hao-patcher checkout")
	}
	cmd := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")
	cmd.Dir = top
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != haoPatcherCommit {
		t.Fatalf("unexpected upstream checkout: %s %v", out, err)
	}
	python, base := "python3", []string{"-I", "-B"}
	if runtime.GOOS == "windows" {
		python, base = "py", append([]string{"-3"}, base...)
	}
	for _, args := range [][]string{
		{"tools/kernel-fixes/kernel-fixes", "kdk-donors", "--help"},
		{"tools/kernel-fixes/kernel-fixes", "complete-profile", "--help"},
		{"tools/kernel-fixes/kernel-fixes", "commpage-kext", "--help"},
		{"tools/kernel-fixes/kernel-fixes", "build-repairs", "--help"},
		{"patches/hao-opencore/src/repair_binding.py", "profile", "--help"},
		{"patches/hao-opencore/src/repair_binding.py", "bind", "--help"},
		{"patches/hao-opencore/src/kc_bind.py", "--help"},
		{"pipeline/golden-run", "--help"},
	} {
		cmd := exec.CommandContext(t.Context(), python, append(append([]string{}, base...), args...)...)
		cmd.Dir = top
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "usage: ") {
			t.Fatalf("upstream %v: %s %v", args, out, err)
		}
	}
	dir := t.TempDir()
	values := map[string]string{"build.json": "build", "a/config.plist": "config", "b/sig": "signature"}
	for name, value := range values {
		putTestFile(t, filepath.Join(dir, filepath.FromSlash(name)), value)
	}
	// Get the filesystem's actual modes and the authoritative hash from the
	// pinned source. The Windows modes here are for the cross-language vector;
	// generated groups carry their original POSIX modes in the tar.
	source := `import json, os, runpy, stat, sys
from pathlib import Path
lock = runpy.run_path("pipeline/lock.py")
fixture = Path(sys.argv[1])
modes = {p.relative_to(fixture).as_posix(): stat.S_IMODE(p.lstat().st_mode) for p in fixture.rglob("*")}
# The frozen algorithm runs on macOS with POSIX path separators.
if os.sep != "/":
    native_relpath = os.path.relpath
    os.path.relpath = lambda *args: native_relpath(*args).replace(os.sep, "/")
print(json.dumps({"modes": modes, "digest": lock["row_hash"]("pipeline/inputs/golden/26B131", "kernel_repair_efi", str(fixture))}))
`
	cmd = exec.CommandContext(t.Context(), python, append(base, "-c", source, dir)...)
	cmd.Dir = top
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("upstream row_hash: %s %v", raw, err)
	}
	var vector struct {
		Modes  map[string]int64
		Digest string
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	tree := repairTree{}
	for name, mode := range vector.Modes {
		value, exists := values[name]
		tree[name] = repairEntry{mode: mode, dir: !exists, sha: shaString(value)}
	}
	if actual := tree.rowSHA256(); actual != vector.Digest {
		t.Fatalf("Go POSIX row digest %s != upstream %s", actual, vector.Digest)
	}
}

func guestPython(t *testing.T) (string, []string) {
	t.Helper()
	python, args := "python3", []string{"-I", "-B"}
	if runtime.GOOS == "windows" {
		python, args = "py", []string{"-3", "-I", "-B"}
	}
	if _, err := exec.LookPath(python); err != nil {
		t.Skipf("%s is required to run the guest script", python)
	}
	return python, args
}

func TestDonorSpaceBudgetMatchesStageFloor(t *testing.T) {
	bash := os.Getenv("GOLDENGATE_TEST_BASH")
	if bash == "" && runtime.GOOS != "windows" {
		bash, _ = exec.LookPath("bash")
	}
	if bash == "" {
		t.Skip("set GOLDENGATE_TEST_BASH to execute the donor space preflight")
	}
	python, args := guestPython(t)
	bridge := &LoopbackBridge{Addr: "127.0.0.1:5000", Token: strings.Repeat("0", 64)}
	for _, mode := range []string{"", "release.json"} {
		script := DonorAssemblyScript(bridge, BuildOptions{DiskSize: "80G", ReleaseManifestPath: mode})
		budgetStart := strings.Index(script, "\nkit_gb=")
		gateStart := strings.Index(script, "\nexport HAO_DISK_FLOOR_GB=")
		fetchStart := strings.Index(script, "\nfetch_checked hao-patcher ")
		stageCall := strings.Index(script, " pipeline/golden-run ")
		if budgetStart < 0 || gateStart < 0 || fetchStart < gateStart || stageCall < fetchStart {
			t.Fatal("donor must check the work volume before fetching build inputs")
		}
		budget, _, _ := strings.Cut(script[budgetStart:], "\ndie()")
		gate, _, _ := strings.Cut(script[gateStart:], "\ndisk_bytes=")
		stageStart := strings.LastIndex(script[:stageCall], "\n")
		stage, _, _ := strings.Cut(script[stageStart:], "\n\n")

		for _, tc := range []struct {
			name, floor, free, expected string
			ok                          bool
		}{
			{"default short", "", "230999000000", "230.999 GB free, 231 GB needed (floor=16 GB)", false},
			{"default exact", "", "231000000000", "stage floor=16", true},
			{"overridden short", "24.5", "239499000000", "239.499 GB free, 239.5 GB needed (floor=24.5 GB)", false},
			{"overridden exact", "24.5", "239500000000", "stage floor=24.5", true},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				cmd := exec.CommandContext(t.Context(), bash, "-s")
				cmd.Env = append(os.Environ(), "HAO_DISK_FLOOR_GB="+tc.floor, "GG_TEST_FREE="+tc.free)
				stub := `set -euo pipefail
set -- disk9 fixture-volume
work=fixture-volume
python=test_python
test_python() {
    if [[ $3 == pipeline/golden-run ]]; then
        printf 'stage floor=%s\n' "$HAO_DISK_FLOOR_GB"
        return
    fi
    shift 3
    ` + python + " " + strings.Join(args, " ") + ` -c '
import os, shutil, sys
from types import SimpleNamespace
def disk_usage(path):
    assert path == "fixture-volume", path
    return SimpleNamespace(free=int(os.environ["GG_TEST_FREE"]))
shutil.disk_usage = disk_usage
sys.argv[0] = "-"
exec(sys.stdin.read())
' "$@"
}
`
				cmd.Stdin = strings.NewReader(stub + budget + gate + stage + "\n")
				out, err := cmd.CombinedOutput()
				if (err == nil) != tc.ok || !strings.Contains(string(out), tc.expected) {
					t.Fatalf("preflight and golden-run: %s %v", out, err)
				}
			})
		}
	}
}

func TestMetadataReviewRequiresArrayInHostAndGuest(t *testing.T) {
	python, args := guestPython(t)
	for _, review := range []string{"{}", "null", "[]"} {
		t.Run(review, func(t *testing.T) {
			dir := t.TempDir()
			group, prov := fixtureGroupWithReview(t, fixtureInput(), review)
			for name, data := range group {
				putTestFile(t, filepath.Join(dir, name), string(data))
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			invalid := review != "[]"
			if err := validateGenerated(t.Context(), root, prov.Fingerprint, true); (err != nil) != invalid ||
				(err != nil && !strings.Contains(err.Error(), "metadata review")) {
				t.Fatalf("host validation for %s: %v", review, err)
			}
			script := filepath.Join(dir, "generated.py")
			putTestFile(t, script, guestGeneratedPython)
			putTestFile(t, filepath.Join(dir, "fixed.json"), "{}")
			putTestFile(t, filepath.Join(dir, "pins.json"), "{}")
			putTestFile(t, filepath.Join(dir, "pipeline", "lock.py"), "")
			putTestFile(t, filepath.Join(dir, "profile", "profile.json"), `{"pending":false,"definitions":{}}`)
			source := `import runpy, sys, tarfile
from pathlib import Path
work = Path.cwd()
sys.argv = [sys.argv[1], str(work), "profile"]
association = runpy.run_path(sys.argv[0])["association"]
for name in ("efi", "binding"):
    with tarfile.open(work / ("kernel_repair_" + name + ".tar")) as archive:
        archive.extractall(work / name, filter="data")
association(work / "efi", work / "binding", work / "intel_commpage_abi.hpp")
`
			cmd := exec.CommandContext(t.Context(), python, append(args, "-c", source, script)...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); (err != nil) != invalid ||
				(err != nil && !strings.Contains(string(out), "invalid metadata review")) {
				t.Fatalf("guest validation for %s: %s %v", review, out, err)
			}
		})
	}
}

func TestGuestDeliveryArchivesOnlyEFI(t *testing.T) {
	python, args := guestPython(t)
	work := t.TempDir()
	assembly := filepath.Join(work, "assembly")
	export := filepath.Join(assembly, "work", "boot-efi")
	payload := filepath.Join(export, "payload")
	files := map[string]string{}
	for name, contents := range map[string]string{
		"EFI/OC/config.plist": "config", commpageBinary: "kext", ".fseventsd/no_log": "",
	} {
		putTestFile(t, filepath.Join(payload, filepath.FromSlash(name)), contents)
		files[name] = shaString(contents)
	}
	input := fixtureInput()
	group, prov := fixtureGroup(t, input)
	upstream := finalEFIManifest{shaString("boot"), DefaultBuild, files}
	record := FinalBinderRecord{
		Schema: 1, SourceMode: "on-donor", Fingerprint: prov.Fingerprint, BootKCSHA: upstream.KernelCollectionSHA,
		BootKCUUID: kernelUUID, KernelUUID: kernelUUID, ReferenceMode: "exact-reference", Mode: "binder",
		Recipe: recipePath, UnsignedKextSHA: files[commpageBinary], SignedKextSHA: files[commpageBinary],
		UpstreamManifest: upstream,
	}
	for name, value := range map[string]interface{}{filepath.Join(export, "manifest.json"): upstream,
		filepath.Join(work, "final-proof.json"): record} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		putTestFile(t, name, string(data))
	}
	script := filepath.Join(work, "final.py")
	putTestFile(t, script, guestFinalPython)
	cmd := exec.CommandContext(t.Context(), python, append(args, script, work, assembly, work, "disk9", record.SourceMode, record.Fingerprint, "record")...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	archive, err := cmd.Output()
	if err != nil {
		t.Fatalf("guest delivery: %s %v", &stderr, err)
	}
	raw, err := os.ReadFile(filepath.Join(work, "final-binder.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got FinalBinderRecord
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.DeliveryManifest.Files) != 2 || got.DeliveryManifest.Files["EFI/OC/config.plist"] != files["EFI/OC/config.plist"] ||
		got.DeliveryManifest.Files[commpageBinary] != files[commpageBinary] || got.UpstreamManifest.Files[".fseventsd/no_log"] != files[".fseventsd/no_log"] {
		t.Fatalf("upstream and delivery file lists are inconsistent: %+v", got)
	}
	archivePath := filepath.Join(work, "uploaded.tar.gz")
	b, err := StartLoopbackBridge(t.Context(), BridgeOptions{GeneratedCache: filepath.Join(work, "cache"), EFIDestPath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close(context.Background())
	resolveFixture(t, b, input, false)
	for _, upload := range []struct {
		path string
		body []byte
	}{
		{"/generated-inputs", uploadFixture(t, group)},
		{"/final-binder-record", raw},
		{"/upload-efi", archive},
	} {
		if status, body := requestBridge(t, b, http.MethodPost, upload.path, bytes.NewReader(upload.body), true); status != http.StatusNoContent {
			t.Fatalf("%s: HTTP %d %s", upload.path, status, body)
		}
	}
	efi := filepath.Join(work, "extracted")
	if err := ExtractEFI(t.Context(), archivePath, efi); err != nil {
		t.Fatal(err)
	}
	if err := b.VerifyAndCommit(t.Context(), efi); err != nil {
		t.Fatal(err)
	}
}
