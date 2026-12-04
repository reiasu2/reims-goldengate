package reimsenv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type DonorSSH struct {
	Host, User string
	Port       int
}

type Donor struct {
	SSH         DonorSSH
	Disk        string
	Context     context.Context
	dir, socket string
	terminate   func()
	exited      chan struct{}
	exitErr     error
	release     func()
}

func (r Runtime) StartDonor(ctx context.Context, settings Settings, name, sshUser, workspace string, size int64) (_ *Donor, err error) {
	unlock, err := r.lockRegistration(name)
	if err != nil {
		return nil, err
	}
	s := &Donor{release: unlock}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.Close())
		}
	}()
	vm, err := r.findVM(ctx, name)
	if err != nil {
		return nil, err
	}
	if err := vm.CheckDonor(); err != nil {
		return nil, err
	}
	if pathInside(vm.Dir, workspace) {
		return nil, errors.New("the work directory is inside the donor VM")
	}
	user, err := settings.SSHUser(vm.VM, sshUser)
	if err != nil {
		return nil, err
	}
	if !sshUserPattern.MatchString(user) {
		return nil, errors.New("provide the donor's SSH user")
	}
	s.dir, err = os.MkdirTemp(workspace, "donor-")
	if err != nil {
		return nil, err
	}
	s.Disk = filepath.Join(workspace, "target.qcow2")
	if _, err := r.Tool(ctx, s.dir, r.QemuImg, "create", "-f", "qcow2", s.Disk, strconv.FormatInt(size, 10)+"G"); err != nil {
		return nil, err
	}
	vars, err := PrepareDonorTempOVMFVars(vm.Dir, s.dir)
	if err != nil {
		return nil, err
	}
	script, err := r.Control(ctx, "command", vm.Name)
	if err != nil {
		return nil, err
	}
	s.socket, err = DonorQMPSocketPath(s.dir)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	exe, args, overrides, unset, err := BuildDonorSessionCommand(string(script), DonorSessionOpts{
		SessionDir: s.dir, QMPSocketPath: s.socket, TempOVMFVarsPath: vars,
		TargetDiskPath: s.Disk, SSHHostPort: port, Headless: true,
	})
	if err != nil {
		return nil, err
	}
	if !sameFilePath(exe, r.QEMU) {
		return nil, errors.New("the donor command specifies a different QEMU executable")
	}
	logPath := filepath.Join(s.dir, "qemu.log")
	log, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	cmd := exec.Command(r.QEMU, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = vm.Dir, log, log
	cmd.Env = ApplyEnvChanges(r.Env, overrides, unset)
	cmd.Env = ApplyEnvChanges(cmd.Env, map[string]string{"TEMP": s.dir, "TMP": s.dir, "TMPDIR": s.dir}, nil)
	configureCmd(cmd)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := listener.Close(); err != nil {
		return nil, err
	}
	process, closeJob, err := startDonorProcess(cmd, log)
	if err != nil {
		return nil, err
	}
	s.terminate, s.exited = sync.OnceFunc(closeJob), make(chan struct{})
	lifetime, cancel := context.WithCancel(ctx)
	s.Context = lifetime
	go func() {
		state, err := process.Wait()
		if err == nil && !state.Success() {
			err = &exec.ExitError{ProcessState: state}
		}
		s.exitErr = err
		s.terminate()
		close(s.exited)
		cancel()
	}()
	ready, stop := context.WithTimeout(lifetime, 25*time.Second)
	defer stop()
	endpoint := lockedQMPEndpoint{"unix", s.socket}
	if !endpoint.waitForGreeting(ready) {
		return nil, fmt.Errorf("wait for donor QEMU: %w: %s", ready.Err(), donorLog(logPath))
	}
	var usernet string
	if err := s.qmp(ready, "human-monitor-command", map[string]string{"command-line": "info usernet"}, &usernet); err != nil {
		return nil, err
	}
	for line := range strings.SplitSeq(usernet, "\n") {
		fields := strings.Fields(line)
		idx := slices.Index(fields, "TCP[HOST_FORWARD]")
		if idx >= 0 && len(fields) >= idx+6 && fields[idx+2] == "127.0.0.1" &&
			fields[idx+3] == strconv.Itoa(port) && fields[idx+5] == "22" {
			s.SSH = DonorSSH{Host: "127.0.0.1", Port: port, User: user}
			return s, nil
		}
	}
	return nil, errors.New("QEMU did not bind the donor's loopback SSH forward")
}

func (s *Donor) qmp(ctx context.Context, command string, args map[string]string, out *string) error {
	budget, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	conn, err := (&net.Dialer{}).DialContext(budget, "unix", s.socket)
	if err != nil {
		return err
	}
	defer conn.Close()
	closeOnCancel := context.AfterFunc(budget, func() { _ = conn.Close() })
	defer closeOnCancel()
	decoder := json.NewDecoder(io.LimitReader(conn, 1<<20))
	encoder := json.NewEncoder(conn)
	type reply struct {
		QMP    json.RawMessage
		Return json.RawMessage
		Error  json.RawMessage
	}
	var greeting reply
	if err := decoder.Decode(&greeting); err != nil {
		return err
	}
	if greeting.QMP == nil {
		return errors.New("missing donor QMP greeting")
	}
	for _, req := range []struct {
		Execute string            `json:"execute"`
		Args    map[string]string `json:"arguments,omitempty"`
	}{{Execute: "qmp_capabilities"}, {Execute: command, Args: args}} {
		if err := encoder.Encode(req); err != nil {
			return err
		}
		for {
			var response reply
			if err := decoder.Decode(&response); err != nil {
				return err
			}
			if response.Error != nil {
				return fmt.Errorf("donor QMP %s: %s", req.Execute, response.Error)
			}
			if response.Return != nil {
				if out != nil && req.Execute == command {
					return json.Unmarshal(response.Return, out)
				}
				break
			}
		}
	}
	return nil
}

func (s *Donor) Finish(ctx context.Context) error {
	if err := s.qmp(ctx, "quit", nil, nil); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("stop donor QEMU: %w", err)
	}
	budget, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	select {
	case <-s.exited:
		return s.exitErr
	case <-budget.Done():
		return budget.Err()
	}
}

func (s *Donor) Close() error {
	defer s.release()
	if s.terminate != nil {
		s.terminate()
		<-s.exited
	}
	if s.socket != "" {
		_ = os.Remove(s.socket)
	}
	return os.RemoveAll(s.dir)
}

func donorLog(path string) string {
	log, err := os.Open(path)
	if err != nil {
		return err.Error()
	}
	defer log.Close()
	raw, _ := io.ReadAll(io.LimitReader(log, 64<<10))
	return string(bytes.TrimSpace(raw))
}

func pathInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}
