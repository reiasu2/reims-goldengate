package workflow

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"strconv"
	"time"

	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

func waitSSH(ctx context.Context, ssh sidecar.DonorSSH) error {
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
