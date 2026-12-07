package reimsenv

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type VM struct {
	Name, Dir, State string
	PID              *int
}

type VMDetail struct {
	VM
	goldengate.VMHardware
	Kind, Disk, OpenCore string
	Network, Installer   bool
}

func (r Runtime) List(ctx context.Context) ([]VM, error) {
	raw, err := r.Control(ctx, "list", "--json")
	if err != nil {
		return nil, err
	}
	var list []VM
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse reims-ctl list: %w", err)
	}
	return list, nil
}

var displaySize = regexp.MustCompile(`opening at ([0-9]+x[0-9]+(?:, [0-9]+x[0-9]+)*(?: and [0-9]+x[0-9]+)?),`)

var showSeparator = regexp.MustCompile(`\s{2,}`)

func (r Runtime) Show(ctx context.Context, vm VM) (VMDetail, error) {
	raw, err := r.Control(ctx, "show", vm.Name)
	if err != nil {
		return VMDetail{}, err
	}
	detail := VMDetail{VM: vm}
	for line := range strings.SplitSeq(string(raw), "\n") {
		pair := showSeparator.Split(strings.TrimSpace(line), 2)
		if len(pair) != 2 {
			continue
		}
		value := strings.TrimSpace(pair[1])
		switch strings.ToLower(pair[0]) {
		case "state":
			if idx := strings.IndexAny(value, " ,(:"); idx >= 0 {
				value = value[:idx]
			}
			detail.State = strings.ToLower(value)
		case "directory":
			if !sameFilePath(vm.Dir, expandHome(value)) {
				return VMDetail{}, fmt.Errorf("VM directory changed for %s", vm.Name)
			}
		case "kind":
			detail.Kind = value
		case "cpus":
			detail.CPUs, _ = strconv.Atoi(value)
		case "memory":
			detail.Memory = value
		case "resolution":
			detail.Resolution = value
		case "display", "displays":
			if match := displaySize.FindStringSubmatch(value); match != nil {
				detail.Resolution = strings.NewReplacer(", ", ",", " and ", ",").Replace(match[1])
			}
		case "gpu":
			detail.GPU = value
		case "graphics":
			switch {
			case strings.HasPrefix(value, "reims-vgpu"):
				detail.Graphics = "reims-vgpu"
			case strings.HasPrefix(strings.ToLower(value), "vmware svga"), value == "vmware-svga":
				detail.Graphics = "vmware-svga"
			}
		case "disk":
			if idx := strings.LastIndex(value, " ("); idx > 0 && strings.HasSuffix(value, ")") {
				_, label, found := strings.Cut(value[idx+2:len(value)-1], ", ")
				if found {
					label = strings.ToLower(label)
					if label == "sata" {
						label = "ahci"
					}
					if goldengate.ValidDiskController(label) {
						detail.DiskController = label
					}
				}
				value = value[:idx]
			}
			detail.Disk = vmRelativePath(vm.Dir, expandHome(value))
		case "opencore":
			detail.OpenCore = vmRelativePath(vm.Dir, expandHome(value))
		case "network":
			detail.Network = value != "" && !strings.EqualFold(value, "off") && !strings.EqualFold(value, "none")
		case "installer":
			detail.Installer = value != "" && !strings.EqualFold(value, "none")
		case "disk controller":
			if controller := strings.ToLower(value); goldengate.ValidDiskController(controller) {
				detail.DiskController = controller
			}
		}
	}
	kind := strings.ToLower(detail.Kind)
	if detail.DiskController == "" && detail.Disk != "" &&
		(strings.Contains(kind, "x86-64") || strings.Contains(kind, "x86_64") || strings.Contains(kind, "q35")) {
		detail.DiskController = r.detectDiskController(ctx, vm)
	}
	return detail, nil
}

func (r Runtime) findVM(ctx context.Context, name string) (VMDetail, error) {
	vm, err := r.findVMRecord(ctx, name)
	if err != nil {
		return VMDetail{}, err
	}
	return r.Show(ctx, vm)
}

func (r Runtime) findVMRecord(ctx context.Context, name string) (VM, error) {
	list, err := r.List(ctx)
	if err != nil {
		return VM{}, err
	}
	index := slices.IndexFunc(list, func(vm VM) bool { return strings.EqualFold(vm.Name, name) })
	if index < 0 {
		return VM{}, fmt.Errorf("VM %q is not registered", name)
	}
	return list[index], nil
}

func (vm VMDetail) CheckDonor() error {
	kind := strings.ToLower(vm.Kind)
	if vm.Dir == "" || vm.State != "stopped" || vm.PID != nil || !strings.Contains(kind, "macos") ||
		!strings.Contains(kind, "x86-64") && !strings.Contains(kind, "x86_64") && !strings.Contains(kind, "q35") {
		return errors.New("the donor must be a stopped x86-64 macOS VM")
	}
	owner, err := vm.marker(".reims-go-driver")
	if err != nil {
		return err
	}
	if owner != "" && owner != macOSDriver {
		return errors.New("the donor must belong to the built-in macOS driver")
	}
	if vm.Installer || !vm.Network {
		return errors.New("eject the donor installer and enable networking")
	}
	if vm.suspended() {
		return errors.New("the donor VM has a saved suspend state")
	}
	meta, err := vm.LockMeta()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if meta.Locked {
		return errors.New("the donor VM uses locked OpenCore")
	}
	return CheckDonorStopped(vm.Dir)
}

func (vm VM) suspended() bool {
	for _, name := range []string{"suspend.vmstate", "suspend.json"} {
		if exists(filepath.Join(vm.Dir, name)) {
			return true
		}
	}
	return false
}

func (vm VM) marker(name string) (string, error) {
	raw, err := readVMMetadata(filepath.Join(vm.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(raw)), err
}

var sshUserPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

func (s Settings) SSHUser(vm VM, explicit string) (string, error) {
	if user := strings.TrimSpace(explicit); user != "" {
		return user, nil
	}
	if user := strings.TrimSpace(s.VMs[macOSDriver+":"+vm.Name].SSHUser); user != "" {
		return user, nil
	}
	if user := strings.TrimSpace(s.VMs[vm.Name].SSHUser); user != "" {
		return user, nil
	}
	return vm.marker(".reims-go-ssh-user")
}

func (vm VM) MacOSVersion() (string, error) { return vm.marker(".reims-go-macos") }

func (r Runtime) lockRegistration(name string) (func(), error) {
	if err := os.MkdirAll(r.RegistryDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(r.RegistryDir, fmt.Sprintf(".reims-go-registration-%x.lock", sha256.Sum256([]byte(strings.ToLower(name)))))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		return nil, fmt.Errorf("lock VM registration %q: %w", name, errors.Join(err, file.Close()))
	}
	return func() { _ = file.Close() }, nil
}
