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
	"time"
)

var lockedStartTimeout = 20 * time.Second

func vmRelativePath(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

func lockedStartPID(data []byte) string {
	// On Windows QEMU writes the new line over the old file without truncating it.
	line, _, _ := bytes.Cut(data, []byte{'\n'})
	return strings.TrimSpace(string(line))
}

func prepareLockedStartPID(pidfile string) error {
	raw, err := readVMMetadata(pidfile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	recordedPID := lockedStartPID(raw)
	if pid, err := strconv.ParseInt(recordedPID, 10, 32); err == nil && pid > 0 {
		info, err := os.Stat(pidfile)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		alive, err := lockedStartProcessAlive(pidfile, int(pid), info.ModTime())
		if err != nil {
			return err
		}
		if alive {
			return fmt.Errorf("QEMU pidfile %s names a live process (%d)", pidfile, pid)
		}
	}
	return removeLockedStartPID(pidfile, recordedPID)
}

func rotateLockedStartLog(path string) error {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	archive := func(generation int) string { return base + "." + strconv.Itoa(generation) + ext }
	if err := os.Remove(archive(4)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for generation := 3; generation >= 1; generation-- {
		if err := os.Rename(archive(generation), archive(generation+1)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(path, archive(1)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

type lockedQMPEndpoint struct {
	network string
	address string
}

func (q lockedQMPEndpoint) waitForGreeting(ctx context.Context) bool {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	for ctx.Err() == nil {
		conn, err := dialer.DialContext(ctx, q.network, q.address)
		if err == nil {
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			var greeting struct{ QMP map[string]json.RawMessage }
			err := conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			if err == nil {
				err = json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&greeting)
			}
			stop()
			_ = conn.Close()
			if err == nil && greeting.QMP != nil {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
	return false
}

func (r Runtime) StartLockedOpenCore(ctx context.Context, name string, fixedDisplayMode *bool) (restored, gpuSynced, fixedDisplayModeApplied bool, err error) {
	detail, meta, unlock, err := r.lockOpenCoreVM(ctx, name)
	if err != nil {
		return false, false, false, err
	}
	defer unlock()
	if fixedDisplayMode != nil {
		if err := meta.saveDisplayMode(detail, *fixedDisplayMode); err != nil {
			return false, false, false, err
		}
	}
	err = r.startLockedOpenCore(ctx, detail, meta, &restored, &gpuSynced, &fixedDisplayModeApplied)
	return restored, gpuSynced, fixedDisplayModeApplied, err
}

func (r Runtime) startLockedOpenCore(ctx context.Context, detail VMDetail, meta CustomOpenCoreMeta, restored, gpuSynced, fixedDisplayModeApplied *bool) (err error) {
	if detail.State != "stopped" || detail.PID != nil {
		return fmt.Errorf("%s is not stopped", detail.Name)
	}
	if detail.suspended() {
		return fmt.Errorf("%s has a saved suspend state", detail.Name)
	}
	if detail.Dir == "" || detail.Disk == "" || detail.OpenCore == "" {
		return fmt.Errorf("missing disk, OpenCore or VM directory for %s", detail.Name)
	}
	vms, err := r.List(ctx)
	if err != nil {
		return err
	}
	for _, vm := range vms {
		if vm.Name == detail.Name || vm.PID == nil && vm.State != "running" {
			continue
		}
		other, err := r.Show(ctx, vm)
		if err != nil {
			return err
		}
		if sameFilePath(detail.Disk, other.Disk) {
			return fmt.Errorf("the system disk for %s is already in use by %s", detail.Name, vm.Name)
		}
	}
	if !meta.Injected || meta.RuntimeCommit == "" || meta.RuntimeCommit != r.Commit {
		source, err := r.PrepareKexts(ctx)
		switch {
		case err == nil:
			_, wasTampered, _ := meta.OpenCoreStatus(ctx, detail.Dir)
			previous := meta.RuntimeCommit
			if err := r.repairOpenCore(ctx, detail, &meta, "", "", true, &source); err != nil {
				if previous != "" {
					return fmt.Errorf("sync GPU kexts for %s from runtime %s to %s: %w", detail.Name, previous, r.Commit, err)
				}
				return fmt.Errorf("sync GPU kexts for %s to runtime %s: %w", detail.Name, r.Commit, err)
			}
			*gpuSynced, *restored = true, wasTampered
		case meta.Injected && meta.RuntimeCommit != "" && meta.RuntimeCommit != r.Commit:
			return fmt.Errorf("sync GPU kexts for %s from runtime %s to %s: %w", detail.Name, meta.RuntimeCommit, r.Commit, err)
		case !errors.Is(err, errKextsUnavailable):
			return fmt.Errorf("prepare GPU kexts for %s with runtime %s: %w", detail.Name, r.Commit, err)
		}
	}
	// reims-ctl reads OpenCore when choosing the QEMU arguments.
	replaced, err := restoreOpenCore(ctx, detail.Dir, meta)
	if err != nil {
		return err
	}
	*restored = *restored || replaced
	script, err := r.Control(ctx, "command", detail.Name)
	if err != nil {
		return err
	}
	argv, setEnv, unsetEnv, err := ParseCommandScript(string(script))
	if err != nil {
		return err
	}
	if !sameFilePath(argv[0], r.QEMU) {
		return errors.New("the launch command specifies a different QEMU executable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var pidfile string
	var sockets, serialFiles []string
	var mainQMP lockedQMPEndpoint
	firstQMP := true
	hasReimsGraphics := false
	for i := 1; i < len(argv); i++ {
		flag := argv[i]
		if strings.HasPrefix(flag, "--") {
			flag = flag[1:]
		}
		switch flag {
		case "-pidfile", "-qmp", "-serial", "-device":
			if i+1 == len(argv) || argv[i+1] == "" || strings.HasPrefix(argv[i+1], "-") {
				return fmt.Errorf("missing value for %s in QEMU command", flag)
			}
			i++
		default:
			continue
		}
		value := argv[i]
		switch flag {
		case "-device":
			device, _, _ := strings.Cut(value, ",")
			hasReimsGraphics = hasReimsGraphics || device == "reims-graphics-pci"
		case "-pidfile":
			pidfile = vmRelativePath(detail.Dir, value)
		case "-qmp":
			target := strings.ReplaceAll(splitQEMUOptions(value)[0], ",,", ",")
			if path, ok := strings.CutPrefix(target, "unix:"); ok {
				path := vmRelativePath(detail.Dir, path)
				if !slices.ContainsFunc(sockets, func(other string) bool { return sameDonorPath(path, other) }) {
					sockets = append(sockets, path)
				}
				if firstQMP {
					mainQMP = lockedQMPEndpoint{"unix", path}
				}
			} else if address, ok := strings.CutPrefix(target, "tcp:"); ok && firstQMP {
				host, port, err := net.SplitHostPort(address)
				if err != nil {
					return fmt.Errorf("invalid QMP TCP address: %w", err)
				}
				switch host {
				case "", "0.0.0.0":
					host = "127.0.0.1"
				case "::":
					host = "::1"
				}
				mainQMP = lockedQMPEndpoint{"tcp", net.JoinHostPort(host, port)}
			}
			firstQMP = false
		case "-serial":
			if path, ok := strings.CutPrefix(value, "file:"); ok {
				serialFiles = append(serialFiles, vmRelativePath(detail.Dir, path))
			}
		}
	}
	if pidfile == "" {
		return fmt.Errorf("QEMU command for %s is missing -pidfile", detail.Name)
	}
	if mainQMP.network == "" {
		return fmt.Errorf("QEMU command for %s is missing the main QMP endpoint", detail.Name)
	}
	endpoints := make([]lockedQMPEndpoint, 0, len(sockets)+1)
	for _, path := range sockets {
		endpoints = append(endpoints, lockedQMPEndpoint{"unix", path})
	}
	if mainQMP.network == "tcp" {
		endpoints = append(endpoints, mainQMP)
	}
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	for _, endpoint := range endpoints {
		if conn, err := dialer.DialContext(ctx, endpoint.network, endpoint.address); err == nil {
			_ = conn.Close()
			return fmt.Errorf("QEMU control endpoint %s is already listening", endpoint.address)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := prepareLockedStartPID(pidfile); err != nil {
		return err
	}
	// Generating the QEMU command can also overwrite the custom image.
	replaced, err = restoreOpenCore(ctx, detail.Dir, meta)
	if err != nil {
		return err
	}
	*restored = *restored || replaced
	for _, path := range slices.Concat(sockets, serialFiles, []string{pidfile}) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}

	logDir := filepath.Join(detail.Dir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return err
	}
	logPath := filepath.Join(logDir, "qemu.log")
	for _, path := range append([]string{logPath}, serialFiles...) {
		if err := rotateLockedStartLog(path); err != nil {
			return err
		}
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		return err
	}

	// QEMU outlives the startup context once it is ready.
	cmd := exec.Command(argv[0], argv[1:]...)
	releaseParent, err := configureDetachedGUICmd(cmd)
	if err != nil {
		return errors.Join(err, logFile.Close())
	}
	defer releaseParent()
	cmd.Dir, cmd.Stdout, cmd.Stderr = detail.Dir, logFile, logFile
	cmd.Env = ApplyEnvChanges(r.Env, setEnv, unsetEnv)
	const fixedModeEnv = "REIMS_VGPU_WINDOW_FIXED_MODE"
	fixedMode := meta.FixedDisplayMode && r.DisplayFixedModeSupported && hasReimsGraphics
	if fixedMode {
		cmd.Env = ApplyEnvChanges(cmd.Env, map[string]string{fixedModeEnv: "1"}, nil)
	} else {
		cmd.Env = ApplyEnvChanges(cmd.Env, nil, []string{fixedModeEnv})
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, logFile.Close())
	}
	startErr := cmd.Start()
	closeErr := logFile.Close()
	if startErr != nil {
		return errors.Join(fmt.Errorf("start QEMU for %s: %w", detail.Name, startErr), closeErr)
	}

	exitCh := make(chan error, 1)
	go func() { exitCh <- cmd.Wait() }()
	exited := false
	defer func() {
		if err == nil {
			return
		}
		if !exited {
			if killErr := cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
				err = errors.Join(err, fmt.Errorf("stop QEMU after failed start: %w", killErr))
				return
			}
			<-exitCh
		}
		// A socket path cannot establish process ownership. QEMU replaces its
		// stale Unix endpoints when binding them on the next start.
		err = errors.Join(err, removeLockedStartPID(pidfile, strconv.Itoa(cmd.Process.Pid)))
		log, logErr := os.Open(logPath)
		if logErr != nil {
			err = errors.Join(err, logErr)
			return
		}
		output, readErr := io.ReadAll(io.LimitReader(log, 64<<10))
		if message := strings.TrimSpace(string(output)); message != "" {
			err = fmt.Errorf("%w: %s", err, message)
		}
		err = errors.Join(err, readErr, log.Close())
	}()
	if closeErr != nil {
		return closeErr
	}

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	startup, cancel := context.WithTimeout(ctx, lockedStartTimeout)
	var probeDone chan struct{}
	defer func() {
		cancel()
		if probeDone != nil {
			<-probeDone
		}
	}()
	pid := strconv.Itoa(cmd.Process.Pid)
	ready := make(chan struct{}, 1)
	var pidTicks <-chan time.Time = ticker.C
	exitError := func(waitErr error) error {
		exited = true
		if waitErr == nil {
			return fmt.Errorf("QEMU for %s exited during startup", detail.Name)
		}
		return fmt.Errorf("QEMU for %s exited during startup: %w", detail.Name, waitErr)
	}
	for {
		select {
		case waitErr := <-exitCh:
			return exitError(waitErr)
		case <-startup.Done():
			if err := ctx.Err(); err != nil {
				return err
			}
			if pidTicks != nil {
				return fmt.Errorf("QEMU for %s did not write pidfile within %s", detail.Name, lockedStartTimeout)
			}
			return fmt.Errorf("QEMU for %s did not send a QMP greeting within %s", detail.Name, lockedStartTimeout)
		case <-pidTicks:
			data, err := readVMMetadata(pidfile)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if lockedStartPID(data) != pid {
				continue
			}
			pidTicks = nil
			probeDone = make(chan struct{})
			go func() {
				defer close(probeDone)
				if mainQMP.waitForGreeting(startup) {
					ready <- struct{}{}
				}
			}()
		case <-ready:
			select {
			case waitErr := <-exitCh:
				return exitError(waitErr)
			default:
			}
			if err := startup.Err(); err != nil {
				return err
			}
			*fixedDisplayModeApplied = fixedMode
			return nil
		}
	}
}
