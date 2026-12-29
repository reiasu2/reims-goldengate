package reimsenv

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const donorTestPlist = `<plist><dict><key>Misc</key><dict><key>Security</key><dict><key>Vault</key><string>Optional</string></dict></dict><key>NVRAM</key><dict><key>Add</key><dict/><key>Delete</key><dict/></dict></dict></plist>`

func TestDonorMediaRoundTrip(t *testing.T) {
	img := os.Getenv("GOLDENGATE_TEST_QEMU_IMG")
	if img == "" {
		t.Skip("set GOLDENGATE_TEST_QEMU_IMG to run the real qemu-img round trip")
	}
	r := Runtime{QemuImg: img, Env: os.Environ()}
	dir := t.TempDir()
	donor, session := filepath.Join(dir, "source"), filepath.Join(dir, "session")
	efi := filepath.Join(donor, "EFI")
	for rel, body := range map[string]string{"OC/config.plist": donorTestPlist, "OC/OpenCore.efi": "bootloader", "BOOT/BOOTx64.efi": "efi", "OC/Drivers/Example.efi": "driver"} {
		name := filepath.Join(efi, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(session, 0o700); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(dir, "opencore.qcow2")
	if err := r.packOpenCoreEFI(t.Context(), dir, donor, image, true); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.prepareDonorOpenCore(t.Context(), image, session); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(session, "verify-efi", "boot", "EFI", "OC", "config.plist"))
	if err != nil || !strings.Contains(string(config), "<data>AwgAAA==</data>") || !strings.Contains(string(config), "<string>amfi_get_out_of_my_way=1</string>") {
		t.Fatalf("temporary plist: %s, %v", config, err)
	}
	after, err := os.ReadFile(image)
	if err != nil || string(before) != string(after) {
		t.Fatalf("source image changed: %v", err)
	}
	markers := make(map[string]string)
	for _, role := range []string{"scratch", "target"} {
		path := filepath.Join(session, role+".qcow2")
		marker, err := r.createDonorDisk(t.Context(), session, path, role, 80)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := hex.DecodeString(marker)
		if err != nil || len(raw) != 512 || !strings.HasPrefix(string(raw[16:24]), role) {
			t.Fatalf("bad %s disk marker: %v", role, err)
		}
		markers[role] = string(raw[24:56])
		info, err := os.Stat(path)
		if err != nil || info.Size() > 8<<20 {
			t.Fatalf("%s disk is not sparse: %v %v", role, info, err)
		}
	}
	if markers["target"] == markers["scratch"] {
		t.Fatal("session reused disk nonce")
	}
}

func TestCommandScriptPositionalArgs(t *testing.T) {
	const script = `#!/bin/sh
set -- '/runtime dir/qemu' \
  -device 'ide-hd,bus=sata.3,drive=disk,rotation_rate=1'
'/runtime dir/reims-ctl' __prepare-start donor --written-from 'command=example' "$@" || exit
unset REIMS_VGPU_WINDOW
export REIMS_VGPU_LOG=info
cd '/vm dir' || exit
exec "$@" >> '/vm dir/logs/qemu.log' 2>&1
`
	args, env, unset, err := ParseCommandScript(script)
	if err != nil || !slices.Equal(args, []string{"/runtime dir/qemu", "-device", "ide-hd,bus=sata.3,drive=disk,rotation_rate=1"}) ||
		env["REIMS_VGPU_LOG"] != "info" || !slices.Equal(unset, []string{"REIMS_VGPU_WINDOW"}) {
		t.Fatalf("wrapped command: %q, %v, %v, %v", args, env, unset, err)
	}
	for _, bad := range []string{`exec "$@"`, "set -- /qemu\n" + `exec "$@" -snapshot`} {
		if _, _, _, err := ParseCommandScript(bad); err == nil {
			t.Errorf("accepted invalid positional command %q", bad)
		}
	}
}

func TestDonorCommandIsolatesBuildDisksOnNVMe(t *testing.T) {
	const script = `#!/bin/sh
exec /reims/qemu -smp 8 -drive 'if=pflash,file=/donor/OVMF_CODE.fd,readonly=on' -drive 'if=pflash,file=/donor/OVMF_VARS.fd' \
-drive 'id=disk,if=none,file=/donor/disk.qcow2' -drive 'id=opencore,if=none,file=/donor/opencore.qcow2,format=raw' \
`
	const sataBoot = `-device 'ich9-ahci,id=sata' -device 'ide-hd,bus=sata.2,drive=opencore,bootindex=1' `
	const ahci = sataBoot + `-device 'ide-hd,bus=sata.3,drive=disk,rotation_rate=1'`
	const nvme = `-device 'nvme,drive=opencore,serial=reims-oc,addr=0xb,bootindex=1' -device 'nvme,drive=disk,serial=reims-ctl,addr=0xa'`
	const virtio = sataBoot + `-device 'virtio-blk-pci,drive=disk,iothread=io0,addr=0x6'`
	dir := t.TempDir()
	opts := DonorSessionOpts{SessionDir: dir, TempOVMFVarsPath: filepath.Join(dir, "vars.fd"), TempOpenCorePath: filepath.Join(dir, "donor-opencore.qcow2"),
		ScratchDiskPath: filepath.Join(dir, "scratch.qcow2"), TargetDiskPath: filepath.Join(dir, "target.qcow2"), Headless: true}
	for _, tc := range []struct{ name, devices, system string }{
		{"AHCI", ahci, "nvme,drive=disk,serial=reims-ctl"},
		{"NVMe", nvme, "nvme,drive=disk,serial=reims-ctl,addr=0xa"},
		{"VirtIO", virtio, "virtio-blk-pci,drive=disk,iothread=io0,addr=0x6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const nic = "virtio-net-pci,netdev=net0,addr=0x3"
			_, args, _, _, err := BuildDonorSessionCommand(script+tc.devices+" -device "+nic, opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, device := range []string{
				tc.system, nic,
				"nvme,drive=reimsdonortarget,id=reimsdonortarget-dev,serial=REIMS-TARGET",
				"nvme,drive=reimsdonorscratch,id=reimsdonorscratch-dev,serial=REIMS-SCRATCH",
			} {
				if !slices.Contains(args, device) {
					t.Errorf("missing device %q", device)
				}
			}
			command := strings.Join(args, " ")
			if tc.name == "AHCI" && slices.Index(args, tc.system) < slices.Index(args, nic) {
				t.Error("auto-assigned NVMe slot can collide with the fixed NIC address")
			}
			for _, fragment := range []string{
				"-smp 8", "/donor/disk.qcow2,snapshot=on", "-S", opts.TempOpenCorePath + ",format=qcow2",
				"drive=opencore,", "bootindex=1", "-action panic=exit-failure,reboot=shutdown,shutdown=poweroff",
			} {
				if !strings.Contains(command, fragment) {
					t.Errorf("missing %q", fragment)
				}
			}
			if strings.Contains(command, "file=/donor/opencore.qcow2") || strings.Contains(command, "file=/donor/OVMF_VARS.fd") {
				t.Fatal("attached original donor OpenCore or VARS")
			}
			if strings.Contains(command, "sata.3,drive=disk") || tc.name == "NVMe" && strings.Contains(command, "sata.") {
				t.Errorf("unexpected SATA dependency: %s", command)
			}
		})
	}
	for _, tc := range []struct{ gib, cache int64 }{{80, 12}, {97, 13}, {128, 16}, {256, 32}, {512, 32}} {
		opts.TargetDiskSizeGiB = tc.gib
		_, args, _, _, err := BuildDonorSessionCommand(script+ahci, opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, arg := range args {
			switch {
			case strings.HasPrefix(arg, "id=reimsdonortarget,"):
				want := fmt.Sprintf(",snapshot=off,discard=unmap,cache=writeback,l2-cache-size=%dM", tc.cache)
				if !strings.HasSuffix(arg, want) || strings.Contains(arg, "unsafe") {
					t.Errorf("%d GiB target drive = %s", tc.gib, arg)
				}
			case strings.HasPrefix(arg, "id=reimsdonorscratch,"):
				if !strings.HasSuffix(arg, ",snapshot=off,discard=unmap,cache=unsafe,l2-cache-size=32M") {
					t.Errorf("scratch drive = %s", arg)
				}
			case strings.HasPrefix(arg, "if=pflash,file=/donor/OVMF_CODE.fd,"):
				if !strings.HasSuffix(arg, ",readonly=on") {
					t.Errorf("donor firmware code = %s", arg)
				}
			}
		}
	}
	if _, _, _, _, err := BuildDonorSessionCommand(script+ahci+` -device 'nvme,drive=other,id=reimsdonortarget-dev,serial=OTHER'`, opts); err == nil || !strings.Contains(err.Error(), "already uses device id") {
		t.Fatalf("conflicting donor device did not fail closed: %v", err)
	}
}
