package reimsenv

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

type DonorSessionOpts struct {
	SessionDir        string
	QMPSocketPath     string
	TempOVMFVarsPath  string
	TempOpenCorePath  string
	ScratchDiskPath   string
	TargetDiskPath    string
	TargetDiskFormat  string
	TargetDiskSizeGiB int64
	SSHHostPort       int
	Headless          bool
}

const (
	donorScratchID = "reimsdonorscratch"
	donorTargetID  = "reimsdonortarget"
)

// DonorQMPSocketPath returns the path used when no short override is supplied.
func DonorQMPSocketPath(sessionDir string) (string, error) {
	socket := filepath.Join(sessionDir, "qmp.sock")
	if len(socket) <= 100 {
		return socket, nil
	}
	digest := sha256.Sum256([]byte(sessionDir))
	name := fmt.Sprintf("reims-donor-%x.sock", digest[:12])
	dir, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	socket = filepath.Join(dir, name)
	if len(socket) > 100 {
		if cache, err := os.UserCacheDir(); err == nil {
			if info, err := os.Stat(cache); err == nil && info.IsDir() {
				socket = filepath.Join(cache, name)
			}
		}
	}
	if len(socket) > 100 {
		socket = filepath.Join(filepath.VolumeName(dir)+string(os.PathSeparator), name)
	}
	if len(socket) > 100 {
		return "", fmt.Errorf("no short directory for the donor QMP socket")
	}
	return socket, nil
}

// PrepareDonorTempOVMFVars makes a writable copy in the existing session directory.
func PrepareDonorTempOVMFVars(donorVMDir, sessionDir string) (string, error) {
	const name = "OVMF_VARS.fd"
	if donorVMDir == "" || sessionDir == "" {
		return "", fmt.Errorf("donor VM directory and session directory are required")
	}
	data, err := os.ReadFile(filepath.Join(donorVMDir, name))
	if err != nil {
		return "", err
	}
	path := filepath.Join(sessionDir, name)
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, writeErr := dst.Write(data)
	if err := errors.Join(writeErr, dst.Close()); err != nil {
		return "", errors.Join(err, os.Remove(path))
	}
	return path, nil
}

// BuildDonorSessionCommand adapts reims-ctl's x86-64 QEMU invocation for a
// temporary donor session with a persistent target disk.
func BuildDonorSessionCommand(ctlCommandScript string, opts DonorSessionOpts) (qemuExe string, args []string, envOverrides map[string]string, unsetEnv []string, err error) {
	if opts.SessionDir == "" || opts.TempOVMFVarsPath == "" || opts.TempOpenCorePath == "" || opts.ScratchDiskPath == "" || opts.TargetDiskPath == "" {
		return "", nil, nil, nil, errors.New("session directory, temporary OpenCore and VARS, scratch disk and target disk are required")
	}
	if opts.SSHHostPort < 0 || opts.SSHHostPort > 65535 {
		return "", nil, nil, nil, fmt.Errorf("invalid SSH host port %d", opts.SSHHostPort)
	}
	if sameDonorPath(opts.TargetDiskPath, opts.TempOVMFVarsPath) {
		return "", nil, nil, nil, fmt.Errorf("target disk and temporary OVMF_VARS paths must differ")
	}
	if sameDonorPath(opts.TempOpenCorePath, opts.TargetDiskPath) || sameDonorPath(opts.TempOpenCorePath, opts.TempOVMFVarsPath) {
		return "", nil, nil, nil, fmt.Errorf("temporary OpenCore path must differ from the target disk and temporary OVMF_VARS paths")
	}
	for _, path := range []string{opts.TargetDiskPath, opts.TempOVMFVarsPath, opts.TempOpenCorePath} {
		if sameDonorPath(opts.ScratchDiskPath, path) {
			return "", nil, nil, nil, errors.New("scratch must use a distinct disk image")
		}
	}
	command, env, unsetEnv, err := ParseCommandScript(ctlCommandScript)
	if err != nil {
		return "", nil, nil, nil, err
	}
	socket := opts.QMPSocketPath
	if socket == "" || len(socket) > 100 {
		socket, err = DonorQMPSocketPath(opts.SessionDir)
		if err != nil {
			return "", nil, nil, nil, err
		}
	}
	var systemNVMe string
	var hasDisk, hasOpenCore, hasVars, hasSSH bool
	result := make([]string, 0, len(command)+10)
	for i := 1; i < len(command); i++ {
		arg := command[i]
		flag := arg
		if strings.HasPrefix(arg, "--") {
			flag = arg[1:]
		}
		option, _, _ := strings.Cut(flag, "=")
		if option == "-display" && opts.Headless {
			if option == flag {
				if i+1 == len(command) || command[i+1] == "" || strings.HasPrefix(command[i+1], "-") {
					return "", nil, nil, nil, fmt.Errorf("missing value for %s in donor command", arg)
				}
				i++
			}
			continue
		}
		switch option {
		case "-hda", "-hdb", "-hdc", "-hdd", "-blockdev", "-daemonize", "-mon", "-chardev":
			return "", nil, nil, nil, fmt.Errorf("donor option %s cannot be isolated", option)
		}
		if option != flag {
			switch option {
			case "-pidfile", "-qmp", "-serial", "-drive", "-device", "-netdev", "-snapshot", "-monitor":
				return "", nil, nil, nil, fmt.Errorf("cannot isolate inline donor option %s", option)
			}
		}
		switch flag {
		case "-snapshot":
			return "", nil, nil, nil, fmt.Errorf("global -snapshot would prevent persistent target disk writes")
		case "-pidfile", "-qmp", "-serial", "-drive", "-device", "-netdev", "-monitor":
			if i+1 == len(command) || command[i+1] == "" || strings.HasPrefix(command[i+1], "-") {
				return "", nil, nil, nil, fmt.Errorf("missing value for %s in donor command", arg)
			}
		default:
			result = append(result, arg)
			continue
		}
		i++
		value := command[i]
		switch flag {
		case "-pidfile", "-qmp", "-serial":
			continue
		case "-monitor":
			value = "none"
		case "-drive":
			options := splitQEMUOptions(value)
			id, _ := donorOption(options, "id")
			file, fileIndex := donorOption(options, "file")
			file = strings.ReplaceAll(file, ",,", ",")
			if file != "" && sameDonorPath(opts.TempOpenCorePath, file) {
				return "", nil, nil, nil, fmt.Errorf("temporary OpenCore path must differ from donor drive %q", file)
			}
			if id == "reimstools" || id == "reimshelp" {
				continue
			}
			if id == "installer" {
				return "", nil, nil, nil, fmt.Errorf("donor command has an attached installer")
			}
			if id == donorTargetID || id == donorScratchID {
				return "", nil, nil, nil, fmt.Errorf("donor command already uses drive id %s", id)
			}
			if file != "" {
				if sameDonorPath(opts.TargetDiskPath, file) || sameDonorPath(opts.TempOVMFVarsPath, file) || sameDonorPath(opts.ScratchDiskPath, file) {
					return "", nil, nil, nil, fmt.Errorf("session paths must differ from donor drive %q", file)
				}
			}
			bus, _ := donorOption(options, "if")
			tempVars := bus == "pflash" && strings.EqualFold(file[strings.LastIndexAny(file, "/\\")+1:], "OVMF_VARS.fd")
			if tempVars {
				hasVars = true
				options[fileIndex] = "file=" + escapeDonorOption(opts.TempOVMFVarsPath)
			}
			hasDisk = hasDisk || id == "disk"
			hasOpenCore = hasOpenCore || id == "opencore"
			if id == "opencore" {
				if file == "" {
					return "", nil, nil, nil, fmt.Errorf("donor OpenCore drive must specify a file")
				}
				options[fileIndex] = "file=" + escapeDonorOption(opts.TempOpenCorePath)
				options = slices.DeleteFunc(options, func(option string) bool { return strings.HasPrefix(option, "format=") })
				options = append(options, "format=qcow2")
			}
			readonly, _ := donorOption(options, "readonly")
			if bus == "pflash" && !tempVars && readonly != "on" {
				return "", nil, nil, nil, errors.New("donor firmware code drive must be read-only")
			}
			if readonly != "on" && !tempVars && id != "opencore" {
				options = slices.DeleteFunc(options, func(option string) bool {
					return strings.HasPrefix(option, "snapshot=")
				})
				options = append(options, "snapshot=on")
			}
			value = strings.Join(options, ",")
		case "-device":
			options := splitQEMUOptions(value)
			id, _ := donorOption(options, "id")
			if id == "installer" {
				return "", nil, nil, nil, fmt.Errorf("donor command has an attached installer")
			}
			if id == "reimstools-dev" || id == "reimshelp-dev" {
				continue
			}
			if id == donorTargetID+"-dev" || id == donorScratchID+"-dev" {
				return "", nil, nil, nil, fmt.Errorf("donor command already uses device id %s", id)
			}
			// Keep OpenCore's boot path, but take the system snapshot off AHCI:
			// under WHPX the donor can lose its SATA disk during assembly.
			drive, _ := donorOption(options, "drive")
			if options[0] == "ide-hd" && drive == "disk" {
				if systemNVMe != "" {
					return "", nil, nil, nil, errors.New("multiple donor system disk devices")
				}
				options[0] = "nvme"
				options = slices.DeleteFunc(options, func(option string) bool {
					return strings.HasPrefix(option, "bus=") || strings.HasPrefix(option, "unit=") || strings.HasPrefix(option, "rotation_rate=")
				})
				if _, i := donorOption(options, "serial"); i < 0 {
					options = append(options, "serial=reims-ctl")
				}
				systemNVMe = strings.Join(options, ",")
				continue
			}
		case "-netdev":
			options := splitQEMUOptions(value)
			id, _ := donorOption(options, "id")
			if options[0] != "user" || id != "net0" {
				return "", nil, nil, nil, fmt.Errorf("donor network %q cannot be isolated", id)
			}
			options = slices.DeleteFunc(options, func(option string) bool {
				return strings.HasPrefix(option, "hostfwd=") || strings.HasPrefix(option, "guestfwd=")
			})
			if opts.SSHHostPort > 0 {
				hasSSH = true
				options = append(options, fmt.Sprintf("hostfwd=tcp:127.0.0.1:%d-:22", opts.SSHHostPort))
			}
			value = strings.Join(options, ",")
		}
		result = append(result, arg, value)
	}
	if !hasDisk || !hasOpenCore || !hasVars {
		return "", nil, nil, nil, fmt.Errorf("donor command must contain disk, opencore and OVMF_VARS.fd drives")
	}
	if opts.SSHHostPort > 0 && !hasSSH {
		return "", nil, nil, nil, fmt.Errorf("donor command has no user-mode net0 for SSH forwarding")
	}
	// Let QEMU allocate PCI slots only after reims-ctl's fixed-address devices.
	if systemNVMe != "" {
		result = append(result, "-device", systemNVMe)
	}
	format := opts.TargetDiskFormat
	if format == "" {
		format = "qcow2"
	}
	result = append(result,
		"-pidfile", filepath.Join(opts.SessionDir, "qemu.pid"),
		"-qmp", "unix:"+escapeDonorOption(socket)+",server=on,wait=off",
		"-serial", "file:"+filepath.Join(opts.SessionDir, "serial.log"),
		"-action", "panic=exit-failure,reboot=shutdown,shutdown=poweroff",
	)
	targetCache := "cache=writeback"
	if format == "qcow2" {
		targetCache += fmt.Sprintf(",l2-cache-size=%dM", min(max((opts.TargetDiskSizeGiB+7)/8, 12), 32))
	}
	result = appendDonorDisk(result, donorTargetID, "REIMS-TARGET", opts.TargetDiskPath, format, targetCache)
	result = appendDonorDisk(result, donorScratchID, "REIMS-SCRATCH", opts.ScratchDiskPath, "qcow2", "cache=unsafe,l2-cache-size=32M")
	result = append(result, "-S")
	if opts.Headless {
		result = append(result, "-display", "none")
		const window = "REIMS_VGPU_WINDOW"
		maps.DeleteFunc(env, func(name, _ string) bool { return sameEnvName(name, window) })
		unsetEnv = slices.DeleteFunc(unsetEnv, func(name string) bool { return sameEnvName(name, window) })
		env[window] = "0"
	}
	return command[0], result, env, unsetEnv, nil
}

func appendDonorDisk(args []string, id, serial, path, format, cache string) []string {
	return append(args,
		"-drive", fmt.Sprintf("id=%s,if=none,format=%s,file=%s,snapshot=off,discard=unmap,%s", id, escapeDonorOption(format), escapeDonorOption(path), cache),
		"-device", fmt.Sprintf("nvme,drive=%s,id=%s-dev,serial=%s", id, id, serial),
	)
}

// CheckDonorStopped checks the on-disk PID in addition to reims-ctl's state.
func CheckDonorStopped(vmDir string) error {
	pidFile := filepath.Join(vmDir, "qemu.pid")
	raw, err := readVMMetadata(pidFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(lockedStartPID(raw))
	if err != nil || pid < 1 {
		return errors.New("donor VM has an invalid QEMU pidfile")
	}
	info, err := os.Stat(pidFile)
	if err != nil {
		return err
	}
	alive, err := lockedStartProcessAlive(pidFile, pid, info.ModTime())
	if err != nil {
		return err
	}
	if alive {
		return errors.New("donor VM has a live QEMU process")
	}
	return nil
}

// ConfigureRuntimeCommand applies the same process attributes as reims-ctl invocations.
func ConfigureRuntimeCommand(cmd *exec.Cmd) {
	configureCmd(cmd)
}

func sameDonorPath(a, b string) bool {
	a, b = comparablePath(a), comparablePath(b)
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func escapeDonorOption(value string) string {
	return strings.ReplaceAll(value, ",", ",,")
}

func donorOption(options []string, key string) (string, int) {
	for i := len(options) - 1; i >= 0; i-- {
		if value, ok := strings.CutPrefix(options[i], key+"="); ok {
			return value, i
		}
	}
	return "", -1
}
