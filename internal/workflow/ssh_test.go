package workflow

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHDiagnosticsKeepBoundedRedactedFailure(t *testing.T) {
	var stderr bytes.Buffer
	token := strings.Repeat("01234567", 8)
	d := sshDiagnostics{dst: &stderr, token: token, user: "fixture-user"}
	d.identity = filepath.Join(t.TempDir(), "donor identity")
	_, _ = d.Write([]byte(strings.Repeat("X", sshDiagnosticLimit+128) + "\n"))
	for range 1000 {
		_, _ = d.Write([]byte("older tool output\n"))
	}
	_, _ = d.Write([]byte("http://10.0.2.2/" + token[:20]))
	_, _ = d.Write([]byte(token[20:] + "/sha256/key\n"))
	_, _ = d.Write([]byte("fixture-user@127.0.0.1: GG_BOOTSTRAP_KC: kmutil failed in /Users/fixture-user/scratch"))
	_, _ = d.Write([]byte("\nWarning: Identity file " + filepath.ToSlash(d.identity) + " not accessible."))
	tail := d.finish()
	if len(tail) > sshDiagnosticLimit || !strings.Contains(tail, "GG_BOOTSTRAP_KC: kmutil failed") ||
		!strings.Contains(tail, "[redacted]/sha256") || strings.Contains(tail, token) ||
		strings.Contains(stderr.String(), token) || strings.Contains(tail, "fixture-user") ||
		strings.Contains(stderr.String(), "donor identity") || strings.Contains(tail, "donor identity") {
		t.Fatalf("unbounded or unredacted diagnostic (tail size %d)", len(tail))
	}
}

func TestLocalSSHIdentity(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key with spaces")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wantKey, err := filepath.EvalSymlinks(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ in, want string }{{"", ""}, {key, wantKey}} {
		if got, err := localSSHIdentity(tc.in); err != nil || got != tc.want {
			t.Fatalf("valid key path %q: got %q want %q err=%v", tc.in, got, tc.want, err)
		}
	}
	for _, path := range []string{dir, filepath.Join(dir, "missing"), "relative", `\\server\share\key`, `\\.\NUL`, `\\?\C:\key`} {
		if _, err := localSSHIdentity(path); err == nil || strings.Contains(err.Error(), path) {
			t.Fatalf("invalid key path was accepted or disclosed: %v", err)
		}
	}
}
