package reimsenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type DisplayModeChange struct {
	OK                 bool   `json:"ok"`
	Name               string `json:"name"`
	FixedDisplayMode   bool   `json:"fixedDisplayMode"`
	SupportedByRuntime bool   `json:"supportedByRuntime"`
}

func (r Runtime) SetDisplayMode(ctx context.Context, name string, fixed bool) (DisplayModeChange, error) {
	detail, meta, unlock, err := r.lockOpenCoreVM(ctx, name)
	if err != nil {
		return DisplayModeChange{}, err
	}
	defer unlock()
	if err := meta.saveDisplayMode(detail, fixed); err != nil {
		return DisplayModeChange{}, err
	}
	return DisplayModeChange{true, detail.Name, fixed, r.DisplayFixedModeSupported}, nil
}

func (meta *CustomOpenCoreMeta) saveDisplayMode(vm VMDetail, fixed bool) error {
	if !meta.IsGoldenGate() {
		return errors.New("the VM does not belong to Golden Gate")
	}
	if _, canChange := vm.DiskControllerEligibility(); !canChange {
		return errors.New("the VM must be stopped without a saved suspend state")
	}
	if err := CheckDonorStopped(vm.Dir); err != nil {
		return err
	}
	for key := range meta.record {
		if strings.EqualFold(key, "fixedDisplayMode") {
			delete(meta.record, key)
		}
	}
	if fixed {
		meta.record["fixedDisplayMode"] = json.RawMessage("true")
	}
	raw, err := json.MarshalIndent(meta.record, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(vm.Dir, ".goldengate-display-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(append(raw, '\n'))
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(vm.Dir, customOpenCoreFile)); err != nil {
		return err
	}
	meta.FixedDisplayMode = fixed
	return nil
}

var unknownLogsFlag = regexp.MustCompile(`(?im)\b(?:unexpected|unknown|unrecognized) (?:argument|option|flag)[ :]+['"]?--logs(?:['"]|\s|$)`)

type LoggingChange struct {
	OK                  bool   `json:"ok"`
	Name                string `json:"name"`
	LogsEnabled         bool   `json:"logsEnabled"`
	PreviousLogsEnabled bool   `json:"previousLogsEnabled"`
}

func (r Runtime) setLogging(ctx context.Context, name string, enabled bool) error {
	_, err := r.Control(ctx, "set", name, "--logs", strconv.FormatBool(enabled))
	return err
}

func (r Runtime) setRegisteredVMOption(ctx context.Context, vm VM, flag, value string) error {
	// reims-ctl set opens the VM by name. Give it the directory verified under the VM lock
	// even if another registry writer changes the live mapping before reims-ctl reads it.
	dir, err := os.MkdirTemp(r.TempDir, "goldengate-vm-setting-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	entry := fmt.Sprintf("[[vm]]\nname = %s\ndir = %s\n", tomlString(vm.Name), tomlString(vm.Dir))
	if err := os.WriteFile(filepath.Join(dir, "vms.toml"), []byte(entry), 0o600); err != nil {
		return err
	}
	r.Env = ApplyEnvChanges(r.Env, map[string]string{"REIMS_CTL_CONFIG_DIR": dir}, nil)
	_, err = r.Control(ctx, "set", vm.Name, flag, value)
	return err
}

func (r Runtime) SetLogging(ctx context.Context, name string, enabled bool) (LoggingChange, error) {
	vm, unlock, err := r.lockRegisteredVM(ctx, name)
	if err != nil {
		return LoggingChange{}, err
	}
	defer unlock()
	if vm.State != "stopped" || vm.PID != nil {
		return LoggingChange{}, errors.New("stop the VM before changing its serial logging")
	}
	detail, err := r.showVM(ctx, vm)
	if err != nil {
		return LoggingChange{}, err
	}
	if _, canChange := detail.DiskControllerEligibility(); !canChange {
		return LoggingChange{}, errors.New("the VM must be stopped without a saved suspend state")
	}
	if err := CheckDonorStopped(detail.Dir); err != nil {
		return LoggingChange{}, err
	}
	if err := r.setRegisteredVMOption(ctx, detail.VM, "--logs", strconv.FormatBool(enabled)); err != nil {
		if unknownLogsFlag.MatchString(err.Error()) {
			return LoggingChange{}, fmt.Errorf("this reims-ctl does not support the serial logging option --logs: %w", err)
		}
		return LoggingChange{}, err
	}
	return LoggingChange{true, detail.Name, enabled, detail.LogsEnabled}, nil
}
