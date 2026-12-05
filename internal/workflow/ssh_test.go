package workflow

import (
	"bytes"
	"strings"
	"testing"
)

func TestSSHDiagnosticsKeepBoundedRedactedFailure(t *testing.T) {
	var stderr bytes.Buffer
	token := strings.Repeat("01234567", 8)
	d := sshDiagnostics{dst: &stderr, token: token, user: "fixture-user"}
	_, _ = d.Write([]byte(strings.Repeat("X", sshDiagnosticLimit+128) + "\n"))
	for range 1000 {
		_, _ = d.Write([]byte("older tool output\n"))
	}
	_, _ = d.Write([]byte("http://10.0.2.2/" + token[:20]))
	_, _ = d.Write([]byte(token[20:] + "/sha256/key\n"))
	_, _ = d.Write([]byte("fixture-user@127.0.0.1: GG_BOOTSTRAP_KC: kmutil failed in /Users/fixture-user/scratch"))
	tail := d.finish()
	if len(tail) > sshDiagnosticLimit || !strings.Contains(tail, "GG_BOOTSTRAP_KC: kmutil failed") ||
		!strings.Contains(tail, "[redacted]/sha256") || strings.Contains(tail, token) ||
		strings.Contains(stderr.String(), token) || strings.Contains(tail, "fixture-user") {
		t.Fatalf("unbounded or unredacted diagnostic (tail size %d)", len(tail))
	}
}
