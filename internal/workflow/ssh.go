package workflow

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func assembleOverSSH(ctx context.Context, ssh reimsenv.DonorSSH, workspace, script string) error {
	exe, err := exec.LookPath("ssh")
	if err != nil {
		return fmt.Errorf("OpenSSH client not found in PATH: %w", err)
	}
	boot, cancel := context.WithTimeout(ctx, 5*time.Minute)
	err = waitSSH(boot, ssh)
	cancel()
	if err != nil {
		return fmt.Errorf("wait for donor SSH: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=known_hosts", "-o", "ProxyJump=none", "-o", "ProxyCommand=none",
		"-p", strconv.Itoa(ssh.Port), "-l", ssh.User, ssh.Host, "/bin/bash -s")
	configureSSH(cmd)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = workspace, strings.NewReader(script), os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("assemble Golden Gate in donor: %w", errors.Join(ctx.Err(), err))
	}
	return nil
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
