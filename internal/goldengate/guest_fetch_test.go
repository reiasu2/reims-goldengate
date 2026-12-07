package goldengate

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGuestFetchStreamsAndPublishesAtomically(t *testing.T) {
	bash := os.Getenv("GOLDENGATE_TEST_BASH")
	if bash == "" && runtime.GOOS == "windows" {
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		bash = filepath.Join(filepath.Dir(filepath.Dir(git)), "bin", "bash.exe")
	}
	if bash == "" {
		var err error
		bash, err = exec.LookPath("bash")
		if err != nil {
			t.Fatal(err)
		}
	}
	bridge := &LoopbackBridge{Addr: "127.0.0.1:5000", Token: strings.Repeat("0", 64)}
	script := DonorAssemblyScript(bridge, BuildOptions{DiskSize: "80G"})
	_, tail, ok := strings.Cut(script, "\nfetch() {")
	funcs, _, ends := strings.Cut(tail, "\ngg_stage='GG_DONOR_PYTHON")
	if !ok || !ends {
		t.Fatal("fetch functions missing from donor script")
	}
	expected := fmt.Sprintf("%x", sha256.Sum256([]byte("streamed-payload")))
	cases := []struct{ name, call, curlExit, want string }{
		{"verified", "fetch_checked asset blob " + expected, "0", "streamed-payload"},
		{"hash-mismatch", "fetch_checked asset blob " + strings.Repeat("0", 64), "0", "previous"},
		{"truncated-with-valid-hash", "fetch_checked asset blob " + expected, "18", "previous"},
		{"unchecked", "fetch asset blob", "0", "streamed-payload"},
		{"unchecked-failure", "fetch asset blob", "18", "previous"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			blob := filepath.Join(dir, "blob")
			if err := os.WriteFile(blob, []byte("previous"), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), bash, "-s")
			cmd.Dir = dir
			cmd.Stdin = strings.NewReader(`set -euo pipefail
bridge=http://example.invalid
auth=example
gg_stage=fetch
die() { printf '%s\n' "$*" >&2; exit 1; }
curl() {
    local output=/dev/stdout
    while (($#)); do
        if [[ "$1" == -o ]]; then
            output=$2
            shift
        fi
        shift
    done
    printf '%s' streamed-payload > "$output"
    return ` + tc.curlExit + `
}
shasum() {
    [[ "$#" == 2 && "$1" == -a && "$2" == 256 ]] || exit 2
    sha256sum
}
fetch() {` + funcs + "\n" + tc.call + "\n")
			cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(bash)+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if (err != nil) != (tc.want == "previous") {
				t.Fatalf("fetch status = %v, %s", err, out)
			}
			if tc.name == "hash-mismatch" && !strings.Contains(string(out), "SHA-256 mismatch") {
				t.Fatalf("missing mismatch diagnostic: %s", out)
			}
			got, err := os.ReadFile(blob)
			if err != nil || string(got) != tc.want {
				t.Fatalf("published = %q, %v", got, err)
			}
			if _, err := os.Lstat(blob + ".part"); !os.IsNotExist(err) {
				t.Fatalf("partial file still present: %v", err)
			}
		})
	}
}
