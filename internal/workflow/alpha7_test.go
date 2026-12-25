package workflow

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func TestAlpha7ImportDiskTakeover(t *testing.T) {
	w, root, _ := fixture(t)
	efi := filepath.Join(root, "efi")
	for name, body := range map[string]string{
		"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "opencore",
		"EFI/OC/config.plist": efiConfig, "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist": "hao",
	} {
		put(t, filepath.Join(efi, filepath.FromSlash(name)), body)
	}
	for _, tc := range []struct {
		name, placeholder, wantMode string
		owned, crossVolume          bool
	}{
		{"same-volume", "", "80G", true, false},
		{"sharing-conflict", "", "copy", true, false},
		{"linked-volume", "", "80G", true, false},
		{"size-mismatch", "", "copy", true, false},
		{"absolute-disk", "absolute", "copy", true, false},
		{"old-create", "unsupported", "copy", true, false},
		{"across-volumes", "", "copy", true, true},
		{"external-import", "", "80G", false, false},
		{"external-copy-fallback", "absolute", "copy", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "sharing-conflict" && runtime.GOOS != "windows" {
				t.Skip("Windows file sharing semantics")
			}
			workspace := filepath.Join(root, "inputs", tc.name)
			if tc.crossVolume {
				base := "/dev/shm"
				if runtime.GOOS == "windows" {
					base, _ = os.UserCacheDir()
				}
				if !filepath.IsAbs(base) || goldengate.SameVolume(root, base) {
					t.Skip("no second volume for the import test")
				}
				var err error
				workspace, err = os.MkdirTemp(base, "goldengate-cross-volume-")
				if err != nil {
					t.Skipf("could not create a workspace on the second volume: %v", err)
				}
				t.Cleanup(func() {
					if err := os.RemoveAll(workspace); err != nil {
						t.Error(err)
					}
				})
			}
			disk := filepath.Join(workspace, "target.qcow2")
			image := qcowFixture()
			binary.LittleEndian.PutUint64(image[96:104], 80<<30)
			if tc.name == "size-mismatch" {
				binary.LittleEndian.PutUint64(image[96:104], 81<<30)
			}
			image = append(image, "built disk content"...)
			put(t, disk, string(image))
			if tc.name == "linked-volume" {
				link := filepath.Join(root, "workspace-link")
				if runtime.GOOS == "windows" {
					cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
						"$ErrorActionPreference = 'Stop'; New-Item -ItemType Junction -Path $env:GG_LINK -Target $env:GG_TARGET | Out-Null")
					cmd.Env = append(os.Environ(), "GG_LINK="+link, "GG_TARGET="+workspace)
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("create workspace junction: %v: %s", err, out)
					}
				} else if err := os.Symlink(workspace, link); err != nil {
					t.Fatal(err)
				}
				disk = filepath.Join(link, filepath.Base(disk))
				if !goldengate.SameVolume(disk, root) {
					t.Fatal("junction pointed to the wrong volume")
				}
			}
			source, err := os.Open(disk)
			if err != nil {
				t.Fatal(err)
			}
			before, err := source.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "sharing-conflict" {
				t.Cleanup(func() { _ = source.Close() })
				if err := os.Rename(disk, filepath.Join(workspace, "move-probe.qcow2")); err == nil {
					t.Fatal("read handle did not block rename")
				}
			} else if err := source.Close(); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOLDENGATE_FAKE_PLACEHOLDER", tc.placeholder)
			t.Setenv("GOLDENGATE_FAKE_LOGS_ERROR", "")
			if tc.name == "old-create" {
				t.Setenv("GOLDENGATE_FAKE_LOGS_ERROR", "error: unexpected argument '--logs' found")
			}
			target := filepath.Join(root, tc.name)
			var result goldengate.BuildResult
			if tc.owned {
				rt, _, err := w.runtime("")
				if err != nil {
					t.Fatal(err)
				}
				result, err = rt.Import(t.Context(), reimsenv.ImportRequest{
					Name: tc.name, TargetDir: target, DiskPath: disk, EFIDir: efi,
					OwnedBuiltDisk: true, BuiltDiskSizeGiB: 80, DonorName: "tahoe",
					FixedDisplayMode: true, LogsEnabled: true,
				})
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "sharing-conflict" {
					vms, err := rt.List(t.Context())
					published, statErr := os.Stat(result.Dir)
					if err != nil || statErr != nil || !slices.ContainsFunc(vms, func(vm reimsenv.VM) bool {
						if vm.Name != tc.name {
							return false
						}
						registered, err := os.Stat(vm.Dir)
						return err == nil && os.SameFile(registered, published)
					}) {
						t.Fatalf("missing published registration in %+v: %v", vms, errors.Join(err, statErr))
					}
				}
			} else {
				// These request keys cannot authorize moving a caller's disk.
				raw := invoke(t, w, "import", map[string]interface{}{
					"name": tc.name, "targetDir": target, "diskPath": disk, "efiDir": efi,
					"ownedBuiltDisk": true, "builtDiskSizeGiB": 80, "donorName": "tahoe", "wait": true,
				}).(OperationResult)
				result = *raw.Operation.Result
			}
			// External imports use the placeholder only for their private staging copy.
			takeover := tc.owned && tc.wantMode != "copy"
			if result.ZeroCopyTakeover != takeover || result.FixedDisplayMode != tc.owned ||
				result.LogsEnabled != (tc.owned && tc.name != "old-create") {
				t.Fatalf("import result = %+v", result)
			}
			if mode, err := os.ReadFile(filepath.Join(target, "fixture-import-mode")); err != nil || string(mode) != tc.wantMode {
				t.Fatalf("import mode = %q, %v, want %s", mode, err, tc.wantMode)
			}
			if got, err := os.ReadFile(result.DiskPath); err != nil || !bytes.Equal(got, image) {
				t.Fatalf("imported disk contents differ: %v", err)
			}
			after, err := os.Stat(result.DiskPath)
			if err != nil || os.SameFile(before, after) != takeover {
				t.Fatalf("disk file identity: %+v, %v", after, err)
			}
			original, err := os.ReadFile(disk)
			if takeover && !errors.Is(err, os.ErrNotExist) || !takeover && (err != nil || !bytes.Equal(original, image)) {
				t.Fatalf("source disk changed unexpectedly: %v", err)
			}
			if !tc.owned {
				if info, err := os.Stat(disk); err != nil || !os.SameFile(before, info) {
					t.Fatalf("external source disk was replaced: %v", err)
				}
			}
			meta, err := (reimsenv.VM{Dir: target, Name: tc.name}).LockMeta()
			if err != nil || !meta.Locked || meta.FixedDisplayMode != result.FixedDisplayMode {
				t.Fatalf("published EFI lock = %+v, %v", meta, err)
			}
		})
	}
}

func TestAlpha7VMSettings(t *testing.T) {
	w, root, _ := fixture(t)
	vmDir := filepath.Join(root, "settings")
	marker := filepath.Join(vmDir, ".reims-go-custom-opencore.json")
	put(t, marker, `{"locked_opencore":true,"kind":"goldengate-26B131","build":"26B131","customNote":"keep"}`)
	put(t, filepath.Join(vmDir, "vm.toml"), "[audio]\nenabled = false\n[logs]\nenabled = true # fallback\n")
	put(t, filepath.Join(root, "runtimes", "fixture", "manifest.json"), `{"commit":"fixture","capabilities":[" DISPLAY-FIXED-MODE "]}`)
	put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "settings", vmDir))
	status := invoke(t, w, "status", nil).(statusResult)
	if !status.DisplayFixedModeSupported || len(status.LockedVMs) != 1 || !status.LockedVMs[0].CanChangeLogging ||
		status.LockedVMs[0].LogsEnabled == nil || !*status.LockedVMs[0].LogsEnabled ||
		status.LockedVMs[0].FixedDisplayMode || !status.LockedVMs[0].CanChangeDisplayMode {
		t.Fatalf("initial status = %+v", status)
	}
	mode := invoke(t, w, "set-vm-display-mode", map[string]interface{}{"name": "settings", "fixedDisplayMode": "true"}).(reimsenv.DisplayModeChange)
	if !mode.OK || !mode.SupportedByRuntime || !mode.FixedDisplayMode {
		t.Fatalf("display change = %+v", mode)
	}
	logs := invoke(t, w, "set-vm-logging", map[string]interface{}{"name": "settings", "logsEnabled": false}).(reimsenv.LoggingChange)
	if !logs.OK || !logs.PreviousLogsEnabled || logs.LogsEnabled {
		t.Fatalf("logging change = %+v", logs)
	}
	status = invoke(t, w, "status", nil).(statusResult)
	if !status.LockedVMs[0].FixedDisplayMode || status.LockedVMs[0].LogsEnabled == nil || *status.LockedVMs[0].LogsEnabled {
		t.Fatalf("stored settings = %+v", status.LockedVMs)
	}
	for _, env := range []string{"GOLDENGATE_FAKE_RUNNING", "GOLDENGATE_FAKE_PID_VM", ""} {
		t.Run("ineligible/"+env, func(t *testing.T) {
			if env != "" {
				t.Setenv(env, "settings")
			} else {
				suspend := filepath.Join(vmDir, "suspend.json")
				put(t, suspend, "{}")
				t.Cleanup(func() {
					if err := os.Remove(suspend); err != nil {
						t.Error(err)
					}
				})
			}
			for _, command := range []string{"set-vm-display-mode", "set-vm-logging", "launch-vm"} {
				_, err := w.Invoke(t.Context(), command, json.RawMessage(`{"name":"settings","fixedDisplayMode":false,"logsEnabled":true}`))
				if err == nil || !strings.Contains(err.Error(), "stop") {
					t.Fatalf("%s allowed an ineligible VM: %v", command, err)
				}
			}
		})
	}
	if raw, err := os.ReadFile(marker); err != nil || !bytes.Contains(raw, []byte(`"customNote": "keep"`)) ||
		!bytes.Contains(raw, []byte(`"fixedDisplayMode": true`)) {
		t.Fatalf("unexpected metadata after settings updates: %s, %v", raw, err)
	}
	t.Setenv("GOLDENGATE_FAKE_LOGS_ERROR", "error: unexpected argument '--logs' found")
	if _, err := w.Invoke(t.Context(), "set-vm-logging", json.RawMessage(`{"name":"settings","logsEnabled":true}`)); err == nil ||
		!strings.Contains(err.Error(), "does not support the serial logging option") {
		t.Fatalf("legacy runtime logging error = %v", err)
	}
	for command, args := range map[string]string{
		"set-vm-logging":      `{"name":"settings","logsEnabled":null}`,
		"set-vm-display-mode": `{"name":"../settings","fixedDisplayMode":true}`,
	} {
		if _, err := w.Invoke(t.Context(), command, json.RawMessage(args)); err == nil {
			t.Errorf("%s accepted invalid arguments", command)
		}
	}
}

func TestAlpha7LaunchFixedDisplayMode(t *testing.T) {
	w, root, _ := fixture(t)
	t.Setenv("GOLDENGATE_FAKE_CAPTURE_FIXED_MODE", "1")
	t.Setenv("GOLDENGATE_FAKE_SVGA_VM", "launch-svga")
	t.Setenv("REIMS_VGPU_WINDOW_FIXED_MODE", "host value")
	for _, tc := range []struct {
		name, capabilities, argument string
		saved, wantSaved, wantFixed  bool
	}{
		{"launch-override", `,"capabilities":["display-fixed-mode"]`, `,"fixedDisplayMode":"true"`, false, true, true},
		{"launch-saved", `,"patches":[{"name":"0001-display-fixed-mode.patch"}]`, "", true, true, true},
		{"launch-disabled", `,"capabilities":["display-fixed-mode"]`, `,"fixedDisplayMode":false`, true, false, false},
		{"launch-old", `,"patches":[{"name":"0001-display-fixed-mode.patch"}],"capabilities":[]`, "", true, true, false},
		{"launch-svga", `,"capabilities":["display-fixed-mode"]`, "", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, filepath.Join(root, "runtimes", "fixture", "manifest.json"), `{"commit":"fixture"`+tc.capabilities+"}")
			dir := filepath.Join(root, tc.name)
			put(t, filepath.Join(dir, "opencore.qcow2"), string(qcowFixture()))
			put(t, filepath.Join(dir, "disk.qcow2"), string(qcowFixture()))
			put(t, filepath.Join(dir, ".reims-go-custom-opencore.json"),
				fmt.Sprintf(`{"schema":1,"locked_opencore":true,"kind":"goldengate-26B131","reims_kexts_injected":true,"runtime_commit":"fixture","fixedDisplayMode":%t}`, tc.saved))
			put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", tc.name, dir))
			reply, err := w.Invoke(t.Context(), "launch-vm", json.RawMessage(fmt.Sprintf(`{"name":%q%s}`, tc.name, tc.argument)))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "qemu.pid"))
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			process, err := os.FindProcess(pid)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = process.Kill()
				_, _ = process.Wait()
			})
			raw, err = json.Marshal(reply)
			if err != nil || !bytes.Contains(raw, fmt.Appendf(nil, `"fixedDisplayModeApplied":%t`, tc.wantFixed)) {
				t.Fatalf("launch reply = %s, %v", raw, err)
			}
			value, err := os.ReadFile(filepath.Join(dir, "fixture-fixed-mode"))
			if err != nil || tc.wantFixed && string(value) != "1" || !tc.wantFixed && len(value) != 0 {
				t.Fatalf("QEMU fixed mode = %q, %v", value, err)
			}
			meta, err := (reimsenv.VM{Dir: dir, Name: tc.name}).LockMeta()
			if err != nil || meta.FixedDisplayMode != tc.wantSaved {
				t.Fatalf("saved fixed mode = %t, %v", meta.FixedDisplayMode, err)
			}
		})
	}
}

func TestAlpha7StatusFromVMConfig(t *testing.T) {
	w, root, _ := fixture(t)
	dir := filepath.Join(root, "configured")
	marker := filepath.Join(dir, ".reims-go-custom-opencore.json")
	put(t, marker, `{"locked_opencore":true,"kind":"goldengate-26B131"}`)
	put(t, filepath.Join(dir, "vm.toml"), `cpus = 6
memory_mib = 8192
graphics = "vmware-svga"
[audio]
enabled = false
[logs] # serial logs
enabled = true # fallback
[display]
resolution = "2560x1440"
[q35]
disk_controller = 'nvme'
`)
	put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "configured", dir))
	t.Setenv("GOLDENGATE_FAKE_SHOW_ERROR", "configured")
	for _, tc := range []struct {
		name, env            string
		suspended, canChange bool
	}{
		{"stopped", "", false, true},
		{"running", "GOLDENGATE_FAKE_RUNNING", false, false},
		{"stopped-with-pid", "GOLDENGATE_FAKE_PID_VM", false, false},
		{"suspended", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv(tc.env, "configured")
			}
			if tc.suspended {
				put(t, filepath.Join(dir, "suspend.json"), "{}")
			}
			status := invoke(t, w, "status", nil).(statusResult)
			if len(status.LockedVMs) != 1 {
				t.Fatalf("locked VMs = %+v", status.LockedVMs)
			}
			vm := status.LockedVMs[0]
			if vm.LogsEnabled == nil || !*vm.LogsEnabled || vm.Suspended != tc.suspended || vm.CanChangeLogging != tc.canChange ||
				vm.CanChangeDiskController != tc.canChange || vm.CanChangeDisplayMode != tc.canChange ||
				vm.DiskController != "nvme" || vm.Graphics != "vmware-svga" || vm.CPUs != 6 || vm.Memory != "8G" || vm.Resolution != "2560x1440" {
				t.Fatalf("status when show fails = %+v", vm)
			}
		})
	}
	for _, tc := range []struct {
		name      string
		toml      string
		wantKnown bool
		wantLogs  bool
	}{
		{name: "inline-table-true", toml: "logs = { enabled = true }\n", wantKnown: true, wantLogs: true},
		{name: "dotted-key-true", toml: "logs.enabled = true # inline\n", wantKnown: true, wantLogs: true},
		{name: "missing-vm-toml", toml: "", wantKnown: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w2, root2, _ := fixture(t)
			t.Setenv("GOLDENGATE_FAKE_SHOW_ERROR", "show timed out")
			d2 := filepath.Join(root2, "tomlcase")
			put(t, filepath.Join(d2, ".reims-go-custom-opencore.json"), `{"locked_opencore":true,"kind":"goldengate-26B131"}`)
			if tc.toml != "" {
				put(t, filepath.Join(d2, "vm.toml"), tc.toml)
			}
			put(t, filepath.Join(root2, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "tomlcase", d2))
			st := invoke(t, w2, "status", nil).(statusResult)
			if len(st.LockedVMs) != 1 {
				t.Fatalf("locked VMs = %+v", st.LockedVMs)
			}
			got := st.LockedVMs[0].LogsEnabled
			if tc.wantKnown {
				if got == nil || *got != tc.wantLogs {
					t.Fatalf("%s: logsEnabled = %v, want %v", tc.name, got, tc.wantLogs)
				}
			} else if got != nil {
				t.Fatalf("%s: logsEnabled = %v, want nil (unknown)", tc.name, *got)
			}
		})
	}
}

func TestAlpha7CustomOpenCoreDisplayMode(t *testing.T) {
	for _, tc := range []struct {
		name, metadata string
	}{
		{name: "custom-opencore", metadata: `{"locked_opencore":true,"kind":"custom-opencore"}`},
		{name: "empty-kind-with-build", metadata: `{"schema":1,"locked_opencore":true,"build":"25G342"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, root, _ := fixture(t)
			dir := filepath.Join(root, "custom")
			marker := filepath.Join(dir, ".reims-go-custom-opencore.json")
			put(t, marker, tc.metadata)
			put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "custom", dir))
			status := invoke(t, w, "status", nil).(statusResult)
			if len(status.LockedVMs) != 1 || status.LockedVMs[0].CanChangeDisplayMode || !status.LockedVMs[0].CanChangeLogging {
				t.Fatalf("%s status = %+v", tc.name, status.LockedVMs)
			}
			for _, command := range []string{"set-vm-display-mode", "launch-vm"} {
				_, err := w.Invoke(t.Context(), command, json.RawMessage(`{"name":"custom","fixedDisplayMode":true}`))
				if err == nil || !strings.Contains(err.Error(), "does not belong to Golden Gate") {
					t.Fatalf("%s %s = %v", tc.name, command, err)
				}
			}
			if raw, err := os.ReadFile(marker); err != nil || string(raw) != tc.metadata {
				t.Fatalf("%s metadata = %s, %v", tc.name, raw, err)
			}
		})
	}
}

func TestAlpha7SettingsRegistrationLocks(t *testing.T) {
	w, root, _ := fixture(t)
	oldDir, newDir := filepath.Join(root, "old"), filepath.Join(root, "new")
	registry := filepath.Join(root, "config", "reims-ctl", "vms.toml")
	for _, dir := range []string{oldDir, newDir} {
		put(t, filepath.Join(dir, ".reims-go-custom-opencore.json"), `{"locked_opencore":true,"kind":"goldengate-26B131"}`)
	}
	for command, args := range map[string]string{
		"set-vm-logging":         `{"name":"settings","logsEnabled":true}`,
		"set-vm-disk-controller": `{"name":"settings","diskController":"nvme"}`,
		"set-vm-display-mode":    `{"name":"settings","fixedDisplayMode":true}`,
	} {
		t.Run(command+"/registration-changed", func(t *testing.T) {
			put(t, registry, fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "settings", oldDir))
			t.Setenv("GOLDENGATE_FAKE_REPOINT_AFTER_LIST", newDir)
			_, err := w.Invoke(t.Context(), command, json.RawMessage(args))
			if err == nil || !strings.Contains(err.Error(), "the VM registration changed") {
				t.Fatalf("%s after registration moved = %v", command, err)
			}
		})
	}
	put(t, registry, fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n[[vm]]\nname = %q\ndir = %q\n", "settings", oldDir, "alias", oldDir))
	gate := filepath.Join(root, "logging")
	t.Setenv("GOLDENGATE_FAKE_LOGGING_GATE", gate)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	set := make(chan error, 1)
	go func() {
		_, err := w.Invoke(ctx, "set-vm-logging", json.RawMessage(`{"name":"settings","logsEnabled":true}`))
		set <- err
		close(set)
	}()
	defer func() {
		cancel()
		<-set
	}()
	for {
		if _, err := os.Stat(gate + ".ready"); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case err := <-set:
			t.Fatalf("logging exited before the write gate: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	for name, want := range map[string]string{"settings": "lock VM registration", "alias": "lock VM operation"} {
		_, err := w.Invoke(ctx, "set-vm-disk-controller", json.RawMessage(fmt.Sprintf(`{"name":%q,"diskController":"nvme"}`, name)))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("competing update for %s = %v, want %s", name, err, want)
		}
	}
	put(t, registry, fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n[[vm]]\nname = %q\ndir = %q\n", "settings", newDir, "alias", oldDir))
	put(t, gate+".done", "")
	if err := <-set; err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(oldDir, "fixture-logs")); err != nil || string(raw) != "true" {
		t.Fatalf("logging did not update the locked directory: %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(newDir, "fixture-logs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("logging touched the replacement registration: %v", err)
	}
	if _, err := w.Invoke(ctx, "set-vm-disk-controller", json.RawMessage(`{"name":"settings","diskController":"nvme"}`)); err != nil {
		t.Fatalf("settings locks were not released: %v", err)
	}
}
