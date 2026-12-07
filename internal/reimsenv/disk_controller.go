package reimsenv

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var unknownDiskControllerFlag = regexp.MustCompile(`(?im)\b(?:unexpected|unknown|unrecognized) (?:argument|option|flag)[ :]+['"]?--disk-controller(?:['"]|\s|$)`)
var configuredDiskController = regexp.MustCompile(`(?m)^[ \t]*disk_controller[ \t]*=[ \t]*(?:"(nvme|virtio|ahci)"|'(nvme|virtio|ahci)')[ \t]*(?:#[^\r\n]*)?\r?$`)

type DiskControllerChange struct {
	OK                     bool   `json:"ok"`
	Name                   string `json:"name"`
	DiskController         string `json:"diskController"`
	PreviousDiskController string `json:"previousDiskController"`
}

func (r Runtime) detectDiskController(ctx context.Context, vm VM) string {
	if raw, err := readVMMetadata(filepath.Join(vm.Dir, "vm.toml")); err == nil {
		if match := configuredDiskController.FindSubmatch(raw); match != nil {
			return string(match[1]) + string(match[2])
		}
	}
	raw, err := r.Control(ctx, "command", vm.Name)
	if err != nil {
		return ""
	}
	argv, _, _, err := ParseCommandScript(string(raw))
	if err != nil {
		return ""
	}
	for i := 1; i < len(argv); i++ {
		if argv[i-1] != "-device" {
			continue
		}
		device, options, _ := strings.Cut(argv[i], ",")
		if !slices.Contains(splitQEMUOptions(options), "drive=disk") {
			continue
		}
		switch device {
		case "nvme":
			return "nvme"
		case "virtio-blk-pci":
			return "virtio"
		case "ide-hd":
			return "ahci"
		}
	}
	return ""
}

func (vm VM) DiskControllerEligibility() (suspended, canChange bool) {
	suspended = vm.suspended()
	return suspended, vm.State == "stopped" && vm.PID == nil && !suspended
}

func (r Runtime) setDiskController(ctx context.Context, name, controller string) error {
	_, err := r.Control(ctx, "set", name, "--disk-controller", controller)
	return err
}

func (r Runtime) SetDiskController(ctx context.Context, name, controller string) (DiskControllerChange, error) {
	vm, err := r.findVMRecord(ctx, name)
	if err != nil {
		return DiskControllerChange{}, err
	}
	if vm.State != "stopped" || vm.PID != nil {
		return DiskControllerChange{}, errors.New("stop the VM before changing its disk controller")
	}
	unlock, err := lockVMOperation(vm.Dir)
	if err != nil {
		return DiskControllerChange{}, err
	}
	defer unlock()
	detail, err := r.findVM(ctx, vm.Name)
	if err != nil {
		return DiskControllerChange{}, err
	}
	if !sameFilePath(detail.Dir, vm.Dir) {
		return DiskControllerChange{}, errors.New("the VM registration changed while acquiring its lock")
	}
	if _, canChange := detail.DiskControllerEligibility(); !canChange {
		return DiskControllerChange{}, errors.New("the VM must be stopped without a saved suspend state")
	}
	if err := CheckDonorStopped(detail.Dir); err != nil {
		return DiskControllerChange{}, err
	}
	if err := r.setDiskController(ctx, detail.Name, controller); err != nil {
		return DiskControllerChange{}, err
	}
	return DiskControllerChange{true, detail.Name, controller, detail.DiskController}, nil
}
