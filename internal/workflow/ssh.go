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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func assembleOverSSH(ctx context.Context, ssh reimsenv.DonorSSH, workspace, script string) error {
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
	cmd := exec.CommandContext(ctx, exe, "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=known_hosts", "-o", "ProxyJump=none", "-o", "ProxyCommand=none",
		"-p", strconv.Itoa(ssh.Port), "-l", ssh.User, ssh.Host, "/bin/bash -s")
	configureSSH(cmd)
	diagnostics := &sshDiagnostics{dst: os.Stderr, user: ssh.User}
	if match := guestBearer.FindStringSubmatch(script); match != nil {
		diagnostics.token = match[1]
	}
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = workspace, strings.NewReader(script), diagnostics, diagnostics
	err = cmd.Run()
	detail := diagnostics.finish()
	if err != nil {
		code := "assemble Golden Gate in donor"
		if status, ok := errors.AsType[*exec.ExitError](err); ok && status.ExitCode() == 255 {
			code = "GG_DONOR_ACCESS: SSH session failed. Check Remote Login and key authentication for the selected donor account"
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
	line        []byte
	tail        []byte
	truncated   bool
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
	if d.user != "" {
		line = strings.ReplaceAll(line, d.user+"@", "[donor]@")
		line = strings.ReplaceAll(line, "/Users/"+d.user+"/", "/Users/[donor]/")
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
