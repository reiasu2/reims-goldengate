package workflow

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func localSSHIdentity(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	invalid := errors.New("GG_DONOR_ACCESS: sshKeyPath must point to an absolute local regular file")
	isLocal := func(path string) bool {
		if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\r\n\x00") {
			return false
		}
		if runtime.GOOS == "windows" {
			rest := path[len(filepath.VolumeName(path)):]
			return filepath.IsLocal(strings.TrimLeft(rest, `/\`)) && !strings.Contains(rest, ":") && !isNetworkSSHDrive(path)
		}
		return true
	}
	if !isLocal(path) {
		return "", invalid
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil || !isLocal(resolved) {
		return "", invalid
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", invalid
	}
	return resolved, nil
}

func assembleOverSSH(ctx context.Context, ssh reimsenv.DonorSSH, workspace, script string, onLine func(string)) error {
	exe, err := exec.LookPath("ssh")
	if err != nil {
		return fmt.Errorf("GG_DONOR_ACCESS: OpenSSH client not found in PATH: %w", err)
	}
	boot, cancel := context.WithTimeout(ctx, 5*time.Minute)
	err = waitSSH(boot, ssh)
	cancel()
	if err != nil {
		return fmt.Errorf("GG_DONOR_ACCESS: timed out waiting for donor Remote Login: %w", err)
	}
	args := []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"-o", "UserKnownHostsFile=known_hosts", "-o", "ProxyJump=none", "-o", "ProxyCommand=none"}
	if ssh.IdentityFile != "" {
		args = append(args, "-i", ssh.IdentityFile, "-o", "IdentitiesOnly=yes")
	}
	args = append(args, "-p", strconv.Itoa(ssh.Port), "-l", ssh.User, ssh.Host, "/bin/bash -s")
	cmd := exec.CommandContext(ctx, exe, args...)
	// The bridge closes on cancellation. Give the guest supervisor time to unmount
	// its volumes before ending SSH and tearing down the VM process.
	cmd.Cancel = func() error { return nil }
	cmd.WaitDelay = 15 * time.Second
	configureSSH(cmd)
	diagnostics := &sshDiagnostics{dst: os.Stderr, user: ssh.User, identity: ssh.IdentityFile, onLine: onLine}
	if match := guestBearer.FindStringSubmatch(script); match != nil {
		diagnostics.token = match[1]
	}
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = workspace, strings.NewReader(script), diagnostics, diagnostics
	err = cmd.Run()
	detail := diagnostics.finish()
	if err != nil {
		code := "assemble Golden Gate in donor"
		if status, ok := errors.AsType[*exec.ExitError](err); ok && status.ExitCode() == 255 {
			code = "GG_DONOR_ACCESS: SSH session failed. Check that the donor is responding, Remote Login is on and key authentication works"
		}
		if strings.Contains(strings.ToLower(detail), "no space left on device") {
			code = "GG_SPACE: " + code
		}
		if detail != "" {
			return fmt.Errorf("%s: %w\n%s", code, errors.Join(ctx.Err(), err), detail)
		}
		return fmt.Errorf("%s: %w", code, errors.Join(ctx.Err(), err))
	}
	return nil
}

var guestBearer = regexp.MustCompile(`(?m)^auth='Authorization: Bearer ([a-f0-9]{64})'$`)

const sshDiagnosticLimit = 12 << 10

type sshDiagnostics struct {
	mu          sync.Mutex
	dst         io.Writer
	token, user string
	identity    string
	line        []byte
	tail        []byte
	truncated   bool
	onLine      func(string)
}

func (d *sshDiagnostics) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	size := len(p)
	for len(p) != 0 {
		part, rest, newline := bytes.Cut(p, []byte{'\n'})
		room := sshDiagnosticLimit - len(d.line)
		d.line = append(d.line, part[:min(room, len(part))]...)
		d.truncated = d.truncated || len(part) > room
		if newline {
			d.flush()
		}
		p = rest
	}
	return size, nil
}

func (d *sshDiagnostics) flush() {
	if len(d.line) == 0 && !d.truncated {
		return
	}
	line := strings.ToValidUTF8(string(d.line), "\uFFFD")
	if d.truncated {
		// Drop the entire oversized line, including any credentials cut in half.
		line = "[oversized donor log line omitted]"
	}
	if d.token != "" {
		line = strings.ReplaceAll(line, d.token, "[redacted]")
	}
	if d.identity != "" {
		line = strings.ReplaceAll(line, d.identity, "[redacted]")
		line = strings.ReplaceAll(line, filepath.ToSlash(d.identity), "[redacted]")
	}
	if d.user != "" {
		line = strings.ReplaceAll(line, d.user+"@", "[donor]@")
		line = strings.ReplaceAll(line, "/Users/"+d.user+"/", "/Users/[donor]/")
	}
	if d.onLine != nil {
		d.onLine(line)
	}
	_, _ = fmt.Fprintln(d.dst, line)
	d.tail = append(d.tail, line...)
	d.tail = append(d.tail, '\n')
	if over := len(d.tail) - sshDiagnosticLimit; over > 0 {
		for over < len(d.tail) && !utf8.RuneStart(d.tail[over]) {
			over++
		}
		d.tail = append(d.tail[:0], d.tail[over:]...)
	}
	d.line = d.line[:0]
	d.truncated = false
}

func (d *sshDiagnostics) finish() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.flush()
	return strings.TrimSpace(string(d.tail))
}

func waitSSH(ctx context.Context, ssh reimsenv.DonorSSH) error {
	addr := net.JoinHostPort(ssh.Host, strconv.Itoa(ssh.Port))
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	dialer := net.Dialer{Timeout: time.Second}
	for {
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		if err == nil {
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				stop()
				conn.Close()
				return err
			}
			banner, err := bufio.NewReader(conn).ReadSlice('\n')
			stop()
			conn.Close()
			if err == nil && bytes.HasPrefix(banner, []byte("SSH-")) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
