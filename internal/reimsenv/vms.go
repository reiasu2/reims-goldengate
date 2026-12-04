package reimsenv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type VM struct {
	Name, Dir, State string
	PID              *int
}

type VMDetail struct {
	VM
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
		case "disk":
			if idx := strings.LastIndex(value, " ("); idx > 0 && strings.HasSuffix(value, ")") {
				value = value[:idx]
			}
			detail.Disk = vmRelativePath(vm.Dir, expandHome(value))
		case "opencore":
			detail.OpenCore = vmRelativePath(vm.Dir, expandHome(value))
		case "network":
			detail.Network = value != "" && !strings.EqualFold(value, "off") && !strings.EqualFold(value, "none")
		case "installer":
			detail.Installer = value != "" && !strings.EqualFold(value, "none")
		}
	}
	return detail, nil
}

func (r Runtime) findVM(ctx context.Context, name string) (VMDetail, error) {
	list, err := r.List(ctx)
	if err != nil {
		return VMDetail{}, err
	}
	index := slices.IndexFunc(list, func(vm VM) bool { return strings.EqualFold(vm.Name, name) })
	if index < 0 {
		return VMDetail{}, fmt.Errorf("VM %q is not registered", name)
	}
	return r.Show(ctx, list[index])
}

const customOpenCoreFile = ".reims-go-custom-opencore.json"

type OpenCoreMeta struct {
	Schema    int    `json:"schema"`
	Locked    bool   `json:"locked_opencore"`
	Kind      string `json:"kind"`
	Build     string `json:"build,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	Injected  bool   `json:"reims_kexts_injected"`
	Donor     string `json:"donor_vm,omitempty"`
	IPSW      string `json:"source_ipsw,omitempty"`
}

func (vm VM) LockMeta() (OpenCoreMeta, error) {
	var meta OpenCoreMeta
	file := filepath.Join(vm.Dir, customOpenCoreFile)
	raw, err := readVMMetadata(file)
	if err != nil {
		return meta, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return meta, fmt.Errorf("invalid OpenCore metadata for %s", vm.Name)
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return meta, err
		}
		name := strings.ToLower(key.(string))
		if _, duplicate := fields[name]; duplicate {
			return meta, fmt.Errorf("duplicate OpenCore metadata key %q", name)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return meta, err
		}
		fields[name] = value
	}
	if _, err := dec.Token(); err != nil {
		return meta, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return meta, fmt.Errorf("unexpected data in OpenCore metadata for %s", vm.Name)
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return meta, err
	}
	if locked := string(fields["locked_opencore"]); (locked != "true" && locked != "false") || meta.Schema < 0 || meta.Schema > 1 {
		return meta, fmt.Errorf("invalid OpenCore metadata for %s", vm.Name)
	}
	return meta, nil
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
