package reimsenv

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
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

func TestDonorCommandAllocatesTwoUnusedSATAPorts(t *testing.T) {
	const script = `#!/bin/sh
exec /reims/qemu -drive 'if=pflash,file=/donor/OVMF_CODE.fd,readonly=on' -drive 'if=pflash,file=/donor/OVMF_VARS.fd' \
-drive 'id=disk,if=none,file=/donor/disk.qcow2' -drive 'id=opencore,if=none,file=/donor/opencore.qcow2,format=raw' \
-device 'ich9-ahci,id=sata' -device 'ide-hd,bus=sata.0' -device 'ide-hd,bus=sata.1' -device 'ide-hd,bus=sata.3' -device 'ide-hd,bus=sata.5'`
	dir := t.TempDir()
	opts := DonorSessionOpts{SessionDir: dir, TempOVMFVarsPath: filepath.Join(dir, "vars.fd"), TempOpenCorePath: filepath.Join(dir, "donor-opencore.qcow2"),
		ScratchDiskPath: filepath.Join(dir, "scratch.qcow2"), TargetDiskPath: filepath.Join(dir, "target.qcow2"), Headless: true}
	_, args, _, _, err := BuildDonorSessionCommand(script, opts)
	if err != nil {
		t.Fatal(err)
	}
	command := strings.Join(args, " ")
	for _, fragment := range []string{"bus=sata.4,drive=reimsdonortarget,id=reimsdonortarget-dev,serial=REIMS-TARGET",
		"bus=sata.2,drive=reimsdonorscratch,id=reimsdonorscratch-dev,serial=REIMS-SCRATCH", "/donor/disk.qcow2,snapshot=on", "-S", opts.TempOpenCorePath + ",format=qcow2"} {
		if !strings.Contains(command, fragment) {
			t.Errorf("missing %q in %s", fragment, command)
		}
	}
	if strings.Contains(command, "file=/donor/opencore.qcow2") || strings.Contains(command, "file=/donor/OVMF_VARS.fd") {
		t.Fatal("attached original donor OpenCore or VARS")
	}
	for _, tc := range []struct{ gib, cache int64 }{{80, 12}, {97, 13}, {128, 16}, {256, 32}, {512, 32}} {
		opts.TargetDiskSizeGiB = tc.gib
		_, args, _, _, err := BuildDonorSessionCommand(script, opts)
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
	if _, _, _, _, err := BuildDonorSessionCommand(script+` -device 'ide-hd,bus=sata.4'`, opts); err == nil || !strings.Contains(err.Error(), "unused SATA ports") {
		t.Fatalf("one-port donor command did not fail closed: %v", err)
	}
}
