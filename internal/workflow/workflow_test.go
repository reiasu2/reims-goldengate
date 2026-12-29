package workflow

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func ipswFixture(t *testing.T, dir, version, build string) string {
	t.Helper()
	file := filepath.Join(dir, "test.ipsw")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	zipFile := zip.NewWriter(f)
	plist, err := zipFile.Create("Restore.plist")
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(plist, `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>ProductVersion</key><string>%s</string><key>ProductBuildVersion</key><string>%s</string></dict></plist>`, version, build)
	if err := errors.Join(err, zipFile.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return file
}

func donorBridge(t *testing.T, script string) (url, auth string) {
	t.Helper()
	endpoints := regexp.MustCompile("bridge='http://10\\.0\\.2\\.2:([0-9]+)'\\nauth='Authorization: (Bearer [0-9a-f]+)'").FindStringSubmatch(script)
	if len(endpoints) != 3 {
		t.Error("the guest script lacks its bridge endpoint")
		return "", ""
	}
	return "http://127.0.0.1:" + endpoints[1], endpoints[2]
}

func uploadEFI(ctx context.Context, client *http.Client, url, auth string) error {
	var contents bytes.Buffer
	gz := gzip.NewWriter(&contents)
	archive := tar.NewWriter(gz)
	for _, file := range []string{
		"EFI/BOOT/BOOTx64.efi", "EFI/OC/OpenCore.efi", "EFI/OC/config.plist", "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist",
	} {
		data := "EFI"
		if strings.HasSuffix(file, "/config.plist") {
			data = efiConfig
		}
		if err := archive.WriteHeader(&tar.Header{Name: file, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(data))}); err != nil {
			return err
		}
		if _, err := archive.Write([]byte(data)); err != nil {
			return err
		}
	}
	if err := errors.Join(archive.Close(), gz.Close()); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/upload-efi", &contents)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("EFI upload failed: %s", resp.Status)
	}
	return nil
}

const efiConfig = `<plist><dict><key>Kernel</key><dict><key>Add</key><array/></dict><key>UEFI</key><dict><key>APFS</key><dict/></dict><key>Misc</key><dict><key>Boot</key><dict><key>ShowPicker</key><true/><key>Timeout</key><integer>7</integer><key>PickerMode</key><string>Builtin</string></dict><key>Security</key><dict><key>Vault</key><string>Optional</string></dict></dict></dict></plist>`

func TestMain(m *testing.M) {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "reims-ctl", "reims-util", "qemu-img", "qemu-system-x86_64":
		if err := fakeRuntime(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func put(t *testing.T, path, contents string) {
	t.Helper()
	if err := fakeWrite(path, []byte(contents)); err != nil {
		t.Fatal(err)
	}
}

func workflowTestDir(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "gg-test-")
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	t.Cleanup(func() {
		var err error
		for range 30 {
			if err = os.RemoveAll(root); err == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Error(err)
	})
	return root
}

func fixture(t *testing.T) (*Workflow, string, string) {
	t.Helper()
	root := workflowTestDir(t)
	t.Setenv("REIMS_GO_DATA_ROOT", "")
	t.Setenv("REIMS_CTL_CONFIG_DIR", "")
	t.Setenv("REIMS_CTL_DATA_DIR", "")
	data := filepath.Join(root, "plugins", "data", "reims.goldengate")
	t.Setenv("GOLDENGATE_FAKE_ROOT", root)
	put(t, filepath.Join(data, ".fixture"), "")
	put(t, filepath.Join(root, "reims-go.json"), `{"active_runtime":"fixture"}`)
	put(t, filepath.Join(root, "plugins", "state.json"), `{"plugins":{"reims.goldengate":{"vm_settings":{"builtin.driver.reims-macos:tahoe":{"ssh_user":"saved-admin"}}}}}`)
	bundle := filepath.Join(root, "runtimes", "fixture")
	put(t, filepath.Join(bundle, "manifest.json"), `{"commit":"fixture"}`)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var exeBytes []byte
	for _, exePath := range []string{"bin/reims-ctl", "bin/reims-util", "qemu/bin/qemu-img", "qemu/bin/qemu-system-x86_64", "qemu/bin/reims-vgpu-compile"} {
		dest := filepath.Join(bundle, filepath.FromSlash(exePath))
		if runtime.GOOS == "windows" {
			dest += ".exe"
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		// On Windows NTFS a hard link to the running test executable cannot be deleted
		// while the test process holds the image section open; copy the binary instead.
		if runtime.GOOS == "windows" || os.Link(exe, dest) != nil {
			if exeBytes == nil {
				exeBytes, err = os.ReadFile(exe)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(dest, exeBytes, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	prebuilt := filepath.Join(bundle, "prebuilt")
	put(t, filepath.Join(prebuilt, "set.toml"), `MinKernel = "27.0.0"
[[kext]]
BundlePath = "Second.kext"
ExecutablePath = "Contents/MacOS/Second"
PlistPath = "Contents/Info.plist"
Arch = "x86_64"
[[kext]]
BundlePath = "First.kext"
ExecutablePath = "Contents/MacOS/First"
PlistPath = "Contents/Info.plist"
Arch = "x86_64"
MinKernel = "26.0.0"
`)
	for _, name := range []string{"First", "Second"} {
		put(t, filepath.Join(prebuilt, name+".kext", "Contents", "MacOS", name), "kext")
		put(t, filepath.Join(prebuilt, name+".kext", "Contents", "Info.plist"), "plist")
	}
	var registration strings.Builder
	for _, name := range []string{"tahoe", "suspended", "network-off"} {
		dir := filepath.Join(root, "existing", name)
		for _, file := range []string{"OVMF_VARS.fd", "OVMF_CODE.fd", ".reims-go-macos", ".reims-go-ssh-user"} {
			put(t, filepath.Join(dir, file), "fixture")
		}
		if name == "suspended" {
			put(t, filepath.Join(dir, "suspend.vmstate"), "suspended")
		}
		fmt.Fprintf(&registration, "\n[[vm]]\nname = %q\ndir = %q\n", name, dir)
	}
	put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), registration.String())
	w := New(func() string { return data })
	t.Cleanup(w.Close)
	return w, root, data
}

func invoke(t *testing.T, w *Workflow, cmd string, args map[string]interface{}) interface{} {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	result, err := w.Invoke(t.Context(), cmd, raw)
	if err != nil {
		t.Fatalf("%s: %v", cmd, err)
	}
	return result
}

func startOperation(t *testing.T, w *Workflow, cmd string, args map[string]interface{}) OperationResult {
	t.Helper()
	started := time.Now()
	result := invoke(t, w, cmd, args).(OperationResult)
	if elapsed := time.Since(started); elapsed >= 2*time.Second || result.OperationID == "" ||
		result.Status != "running" || result.Operation.OperationID != result.OperationID || !result.Operation.Cancelable {
		t.Fatalf("%s returned %+v after %s", cmd, result, elapsed)
	}
	return result
}

func waitOperation(t *testing.T, w *Workflow, id, status string) *operationState {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		reply := invoke(t, w, "operation-status", map[string]interface{}{"operationId": id})
		state := reply.(struct {
			Operation *operationState `json:"operation"`
		}).Operation
		if state != nil && state.Status != "running" && state.Status != "canceling" {
			if state.Status != status {
				t.Fatalf("expected %q, got %+v", status, state)
			}
			return state
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("operation %s did not reach %s: %+v", id, status, w.LocalOperation(id))
	return nil
}

func TestBuildTargets(t *testing.T) {
	w, _, data := fixture(t)
	ipsw := ipswFixture(t, t.TempDir(), "27.3", "26C62")
	inspected, err := json.Marshal(invoke(t, w, "inspect-ipsw", map[string]interface{}{"ipswPath": ipsw}))
	if err != nil || !bytes.Contains(inspected, []byte(`"canBuild":true`)) || !bytes.Contains(inspected, []byte(`"build":"26C62"`)) {
		t.Fatalf("27.3 inspection = %s, %v", inspected, err)
	}
	for _, tc := range []struct {
		name, target, path, build, version, cacheName string
		download                                      bool
	}{
		{"27.3-download", "26C62", "", "26C62", "27.3", "", true},
		{"27.3-cache", "26C62", "", "26C62", "27.3", "UniversalMac_27.3_26C62_Restore.ipsw", false},
		{"27.3-local", "", ipsw, "26C62", "27.3", "", false},
		{"default", "", "", "26B131", "27.2.1", "UniversalMac_27.2.1_26B131_Restore.ipsw", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var checked goldengate.BuildOptions
			w.validateBuild = func(opts goldengate.BuildOptions) error {
				checked = opts
				return errors.New("stopped before downloading inputs")
			}
			receipt := startOperation(t, w, "build", map[string]interface{}{
				"name": "golden", "donorName": "tahoe", "targetBuild": tc.target, "ipswPath": tc.path, "downloadIPSW": tc.download,
			})
			final, err := receipt.Wait()
			want := tc.path
			if tc.cacheName != "" {
				want = filepath.Join(data, "cache", tc.cacheName)
			}
			if err == nil || !strings.Contains(final.Operation.ErrorDetail, "stopped before downloading inputs") ||
				checked.TargetBuild != tc.build || checked.IPSWPath != want || checked.DownloadIPSW != tc.download ||
				receipt.Operation.TargetBuild != tc.build || final.Operation.TargetBuild != tc.build {
				t.Fatalf("selected build %s, IPSW %q, receipt %+v, final %+v, %v", checked.TargetBuild, checked.IPSWPath, receipt.Operation, final.Operation, err)
			}
			status := invoke(t, w, "status", map[string]interface{}{"targetBuild": tc.build}).(statusResult)
			manifest, err := goldengate.ManifestForBuild(tc.build)
			if err != nil || status.TargetBuild != tc.build || status.TargetVersion != tc.version || status.DonorBuild != "25G342" ||
				status.SpaceBudget != goldengate.DefaultSpaceBudget(filepath.Join(data, "cache"), manifest) ||
				checked.CacheMissingBytes != goldengate.MissingBuildCacheBytes(checked, manifest) {
				t.Fatalf("target %s status = %+v, %v", tc.build, status, err)
			}
		})
	}
	for _, tc := range []struct{ target, path, release, reason string }{
		{"26C999", "", "", "unsupported targetBuild"},
		{"26B131", ipsw, "", "does not match IPSW build"},
		{"26C62", "", "release.json", "releaseManifestPath"},
		{"", ipsw, "release.json", "releaseManifestPath"},
	} {
		raw, err := json.Marshal(map[string]string{
			"name": "golden", "donorName": "tahoe", "targetBuild": tc.target, "ipswPath": tc.path, "releaseManifestPath": tc.release,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Invoke(t.Context(), "build", raw); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Fatalf("build %q expected %s: %v", tc.target, tc.reason, err)
		}
	}
}

func TestImportRejectsInvalidTargetBuild(t *testing.T) {
	root := t.TempDir()
	ipsw := ipswFixture(t, root, "27.2.1", "26B131")
	for _, tc := range []struct{ build, ipsw, reason string }{
		{"26C999", "", "unsupported targetBuild"},
		{"26C62", ipsw, "does not match IPSW build"},
	} {
		_, err := (reimsenv.Runtime{}).Import(t.Context(), reimsenv.ImportRequest{
			TargetBuild: tc.build, IPSWPath: tc.ipsw, TargetDir: filepath.Join(root, "target"),
		})
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Fatalf("targetBuild %s: %v", tc.build, err)
		}
	}
}

func TestLockedVMStatesOnly(t *testing.T) {
	w, root, _ := fixture(t)
	put(t, filepath.Join(root, "existing", "tahoe", ".reims-go-custom-opencore.json"), `{"locked_opencore":true,"kind":"goldengate-26B131"}`)
	for _, tc := range []struct{ running, want string }{
		{"tahoe", "running"},
		{"network-off", "stopped"},
	} {
		t.Setenv("GOLDENGATE_FAKE_RUNNING", tc.running)
		result := invoke(t, w, "status", map[string]interface{}{"vmStatesOnly": true})
		raw, err := json.Marshal(result)
		if err != nil || string(raw) != fmt.Sprintf(`{"vmStates":{"tahoe":%q}}`, tc.want) {
			t.Fatalf("expected only the locked VM (%s), got %.180s, %v", tc.want, raw, err)
		}
	}
	t.Setenv("GOLDENGATE_FAKE_LIST_ERROR", "list temporarily unavailable")
	if _, err := w.Invoke(t.Context(), "status", json.RawMessage(`{"vmStatesOnly":true}`)); err == nil || !strings.Contains(err.Error(), "list temporarily unavailable") {
		t.Fatalf("expected inventory error, got %v", err)
	}
}

func TestStandaloneImportStatusAndLaunch(t *testing.T) {
	w, root, _ := fixture(t)
	status := invoke(t, w, "status", nil).(statusResult)
	if !status.Supported || status.DataRoot != root || status.RuntimeCommit != "fixture" ||
		!status.PrebuiltKextsReady || len(status.Donors) != 1 || status.Donors[0].SSHUser != "saved-admin" ||
		status.Host.LogicalCPUs < 1 {
		t.Fatalf("status: %+v", status)
	}
	inputs := filepath.Join(root, "inputs")
	disk := filepath.Join(inputs, "disk.qcow2")
	put(t, disk, string(qcowFixture()))
	ipsw := ipswFixture(t, inputs, "27.2.1", "26B131")
	if result := invoke(t, w, "inspect-ipsw", map[string]interface{}{"ipswPath": ipsw}); !strings.Contains(fmt.Sprintf("%+v", result), goldengate.DefaultBuild) {
		t.Fatalf("inspect: %+v", result)
	}
	efi := filepath.Join(inputs, "efi")
	for name, data := range map[string]string{"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "opencore", "EFI/OC/config.plist": efiConfig, "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist": "hao"} {
		put(t, filepath.Join(efi, filepath.FromSlash(name)), data)
	}
	target := filepath.Join(root, "installed")
	t.Setenv("GOLDENGATE_FAKE_SLOW_CREATE", "block")
	canceling := startOperation(t, w, "import", map[string]interface{}{
		"name": "golden", "diskPath": disk, "efiDir": efi, "targetDir": target,
	})
	stageDisk := filepath.Join(root, ".goldengate-import-*", "vm", "disk.qcow2")
	deadline := time.Now().Add(90 * time.Second)
	for {
		staged, err := filepath.Glob(stageDisk)
		if err != nil {
			t.Fatal(err)
		}
		if len(staged) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not reach staging create: %+v", w.LocalOperation(canceling.OperationID))
		}
		time.Sleep(25 * time.Millisecond)
	}
	invoke(t, w, "cancel", map[string]interface{}{"operationId": canceling.OperationID})
	waitOperation(t, w, canceling.OperationID, "canceled")
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the canceled import reached the target: %v", err)
	}
	t.Setenv("GOLDENGATE_FAKE_SLOW_CREATE", "1")
	op := startOperation(t, w, "import", map[string]interface{}{
		"name": "golden", "diskPath": disk, "efiDir": efi, "ipswPath": ipsw, "targetDir": target, "injectReimsGPU": "true",
		"cpus": "4", "memory": "8G", "resolution": "1920x1080",
	})
	imported := waitOperation(t, w, op.OperationID, "done").Result
	if imported.Dir != target || imported.StartError != "" || imported.Name != "golden" || imported.Build != "26B131" {
		t.Fatalf("import result %+v", imported)
	}
	config, err := os.ReadFile(filepath.Join(imported.EFIPath, "EFI", "OC", "config.plist"))
	if err != nil || !bytes.Contains(config, []byte("<string>27.0.0</string>")) || !bytes.Contains(config, []byte("<string>26.0.0</string>")) ||
		bytes.Index(config, []byte("Second.kext")) >= bytes.Index(config, []byte("First.kext")) {
		t.Fatalf("manifest kext order and kernel versions: %s, %v", config, err)
	}
	status = invoke(t, w, "status", nil).(statusResult)
	if len(status.LockedVMs) != 1 || status.LockedVMs[0].Name != imported.Name || status.LockedVMs[0].Build != goldengate.DefaultBuild ||
		!status.LockedVMs[0].BackupReady || status.LockedVMs[0].OpenCoreTampered {
		t.Fatalf("locked VMs: %+v", status.LockedVMs)
	}
	vm := reimsenv.VM{Name: imported.Name, Dir: imported.Dir}
	if version, err := vm.MacOSVersion(); err != nil || version != "27.2.1" {
		t.Fatalf("default import version = %q, %v", version, err)
	}
	meta, err := vm.LockMeta()
	if err != nil || meta.Kind != "goldengate-26B131" || meta.BackupFile != ".reims-go-custom-opencore.backup.qcow2" {
		t.Fatalf("OpenCore metadata: %+v, %v", meta, err)
	}
	boot, err := os.ReadFile(imported.OpenCorePath)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(filepath.Join(target, meta.BackupFile))
	if err != nil || !bytes.Equal(backup, boot) || meta.OpenCoreSHA256 != fmt.Sprintf("%x", sha256.Sum256(boot)) {
		t.Fatalf("OpenCore backup or hash does not match the original: %+v, %v", meta, err)
	}
	put(t, imported.OpenCorePath, "default OpenCore")
	if vms := invoke(t, w, "status", nil).(statusResult).LockedVMs; len(vms) != 1 || !vms[0].OpenCoreTampered {
		t.Fatalf("overwritten OpenCore: %+v", vms)
	}
	if err := os.Remove(imported.OpenCorePath); err != nil {
		t.Fatal(err)
	}
	if vms := invoke(t, w, "status", nil).(statusResult).LockedVMs; len(vms) != 1 || !vms[0].OpenCoreTampered {
		t.Fatalf("missing OpenCore: %+v", vms)
	}
	if _, err := w.Invoke(t.Context(), "launch-vm", json.RawMessage(`{"name":"tahoe"}`)); err == nil {
		t.Fatal("launched an unlocked VM")
	}
	log := filepath.Join(target, "logs", "qemu.log")
	for _, name := range []string{"qemu.log", "qemu.1.log", "qemu.2.log", "qemu.3.log", "qemu.4.log"} {
		put(t, filepath.Join(filepath.Dir(log), name), name)
	}
	t.Setenv("GOLDENGATE_FAKE_OVERWRITE_OPENCORE", "1")
	launch := invoke(t, w, "launch-vm", map[string]interface{}{"name": "golden"})
	pid, err := os.ReadFile(filepath.Join(target, "qemu.pid"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(pid)))
	if err != nil {
		t.Fatal(err)
	}
	process, err := os.FindProcess(n)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Kill()
		_, _ = process.Wait()
	})
	response, err := json.Marshal(launch)
	if err != nil || !bytes.Contains(response, []byte(`"restored":true`)) {
		t.Fatalf("launch response = %s, %v", response, err)
	}
	if restored, err := os.ReadFile(imported.OpenCorePath); err != nil || !bytes.Equal(restored, boot) {
		t.Fatalf("launch did not restore the original OpenCore: %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(log), "qemu.4.log")); string(raw) != "qemu.3.log" || err != nil {
		t.Fatalf("fourth log generation = %q, %v", raw, err)
	}
}

func TestRepairOpenCore(t *testing.T) {
	w, root, _ := fixture(t)
	registry := filepath.Join(root, "config", "reims-ctl", "vms.toml")
	dir := filepath.Join(root, "legacy")
	put(t, registry, fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "legacy", dir))
	marker := filepath.Join(dir, ".reims-go-custom-opencore.json")
	put(t, marker, `{"locked_opencore":true,"build":"legacy","CustomNote":"keep"}`)
	image := filepath.Join(dir, "opencore.qcow2")
	backup := filepath.Join(dir, ".reims-go-custom-opencore.backup.qcow2")
	put(t, image, "default OpenCore")
	raw := filepath.Join(root, "replacement.img")
	put(t, raw, strings.Repeat("r", 512))
	qcow := filepath.Join(root, "replacement.qcow2")
	custom := qcowFixture()
	custom[100] = 1
	put(t, qcow, string(custom))
	efi := filepath.Join(dir, ".reims-go-efi")
	for _, scenario := range []struct {
		name     string
		args     map[string]interface{}
		want     []byte
		injected bool
	}{
		{name: "raw", args: map[string]interface{}{"openCorePath": raw}, want: qcowFixture()},
		{name: "qcow2", args: map[string]interface{}{"openCorePath": qcow}, want: custom},
		{name: "backup", args: map[string]interface{}{}, want: custom},
		{name: "saved EFI", args: map[string]interface{}{}, want: qcowFixture()},
		{name: "explicit EFI", args: map[string]interface{}{"efiDir": efi, "openCorePath": "ignored.img", "injectReimsGPU": true}, want: qcowFixture(), injected: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if scenario.name == "saved EFI" {
				for name, data := range map[string]string{"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "opencore", "EFI/OC/config.plist": efiConfig} {
					put(t, filepath.Join(efi, filepath.FromSlash(name)), data)
				}
				if err := os.Remove(backup); err != nil {
					t.Fatal(err)
				}
			}
			put(t, image, "default OpenCore")
			scenario.args["name"] = "legacy"
			result := invoke(t, w, "repair-opencore", scenario.args).(reimsenv.RepairOpenCoreResult)
			if !result.OK || result.Name != "legacy" || result.OpenCorePath != image || !result.BackupReady ||
				result.SHA256 != fmt.Sprintf("%x", sha256.Sum256(scenario.want)) || result.ReimsKextsInjected != scenario.injected {
				t.Fatalf("repair result: %+v", result)
			}
			for _, path := range []string{image, backup} {
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, scenario.want) {
					t.Fatalf("unexpected repaired image at %s: %v", path, err)
				}
			}
			meta, err := (reimsenv.VM{Name: "legacy", Dir: dir}).LockMeta()
			if err != nil || meta.Build != "legacy" || meta.BackupFile != filepath.Base(backup) ||
				meta.OpenCoreSHA256 != result.SHA256 || meta.Injected != scenario.injected {
				t.Fatalf("updated metadata: %+v, %v", meta, err)
			}
			if raw, err := os.ReadFile(marker); err != nil || !bytes.Contains(raw, []byte(`"CustomNote": "keep"`)) {
				t.Fatalf("existing metadata was lost: %s, %v", raw, err)
			}
		})
	}
	t.Run("publish failure restores EFI and metadata", func(t *testing.T) {
		beforeMarker, err := os.ReadFile(marker)
		if err != nil {
			t.Fatal(err)
		}
		beforeBackup, err := os.ReadFile(backup)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(image); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(image, 0o755); err != nil {
			t.Fatal(err)
		}
		savedConfig := filepath.Join(efi, "EFI", "OC", "config.plist")
		beforeConfig, err := os.ReadFile(savedConfig)
		if err != nil {
			t.Fatal(err)
		}
		newEFI := filepath.Join(root, "new-efi")
		for _, name := range []string{"EFI/BOOT/BOOTx64.efi", "EFI/OC/OpenCore.efi", "EFI/OC/config.plist"} {
			put(t, filepath.Join(newEFI, name), "replacement")
		}
		args, err := json.Marshal(map[string]string{"name": "legacy", "efiDir": newEFI})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Invoke(t.Context(), "repair-opencore", args); err == nil {
			t.Fatal("published OpenCore over a directory")
		}
		for path, want := range map[string][]byte{marker: beforeMarker, backup: beforeBackup, savedConfig: beforeConfig} {
			if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, want) {
				t.Errorf("rollback did not restore %s: %v", path, err)
			}
		}
	})
	t.Run("running VM", func(t *testing.T) {
		t.Setenv("GOLDENGATE_FAKE_RUNNING", "legacy")
		_, err := w.Invoke(t.Context(), "repair-opencore", json.RawMessage(`{"name":"legacy"}`))
		if err == nil || !strings.Contains(err.Error(), "not stopped") {
			t.Fatalf("repair running VM: %v", err)
		}
	})
}

func TestImport273HaoExec(t *testing.T) {
	w, root, _ := fixture(t)
	input := filepath.Join(root, "inputs")
	disk := filepath.Join(input, "disk.qcow2")
	image := filepath.Join(input, "opencore.qcow2")
	put(t, disk, string(qcowFixture()))
	put(t, filepath.Join(input, "OVMF_CODE.fd"), "code")
	put(t, filepath.Join(input, "OVMF_VARS.fd"), "vars")
	config := strings.Replace(efiConfig, "<key>APFS</key>", "<key>Drivers</key><array/><key>APFS</key>", 1)
	const uuid = "\xa1\xaa\x6c\x15\x51\x37\x35\x6b\x87\x95\x9a\x13\x5d\x3e\x8a\x0a"
	for _, tc := range []struct {
		name          string
		version       uint32
		kernel, issue string
		inject        bool
	}{
		{"old", 2, uuid, "HAOI v3", false},
		{"unbound", 3, "", "not bound", false},
		{"wrong", 3, "wrong-kernel", "does not match 26C62", true},
		{"image", 3, uuid, "", false},
		{"gpu", 3, uuid, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kext := haoExecFixture(t, tc.version, tc.kernel)
			wrapped := append(qcowFixture(), openCoreFATFixtureWithFiles(config, "apfs", "", kext)...)
			put(t, image, string(wrapped))
			args := map[string]interface{}{"name": tc.name, "diskPath": disk, "openCorePath": image, "injectReimsGPU": tc.inject}
			if tc.name == "image" {
				args["ipswPath"] = ipswFixture(t, input, "27.3", "26C62")
			} else if tc.name == "gpu" {
				put(t, filepath.Join(input, ".reims-go-macos"), "27.3\n")
				w.pick = func(context.Context, reimsenv.PickRequest) (reimsenv.PickResult, error) {
					return reimsenv.PickResult{Path: disk}, nil
				}
				picked := invoke(t, w, "pick-path", map[string]interface{}{"kind": "file", "importDisk": true}).(reimsenv.PickResult)
				files := picked.Import
				if files == nil || files.Build != "26C62" || files.OpenCorePath != image || files.OVMFDir != input {
					t.Fatalf("unrecognized import files: %+v", files)
				}
				args["diskPath"], args["openCorePath"], args["ovmfDir"], args["targetBuild"] = picked.Path, files.OpenCorePath, files.OVMFDir, files.Build
			} else {
				args["targetBuild"] = "26C62"
			}
			op := startOperation(t, w, "import", args)
			if op.Operation.TargetBuild != "26C62" {
				t.Fatalf("import target = %s", op.Operation.TargetBuild)
			}
			if tc.issue != "" {
				state := waitOperation(t, w, op.OperationID, "error")
				if !strings.Contains(state.Error, tc.issue) {
					t.Fatalf("unexpected import error: %s", state.Error)
				}
				return
			}
			imported := waitOperation(t, w, op.OperationID, "done").Result
			if raw, err := os.ReadFile(disk); err != nil || !bytes.Equal(raw, qcowFixture()) || imported.ZeroCopyTakeover {
				t.Fatalf("import must preserve the user's original disk: %v", err)
			}
			if imported.Build != "26C62" || (imported.EFIPath != "") != tc.inject {
				t.Fatalf("27.3 import result = %+v", imported)
			}
			vm := reimsenv.VM{Name: imported.Name, Dir: imported.Dir}
			if version, err := vm.MacOSVersion(); err != nil || version != "27.3" {
				t.Fatalf("27.3 import version = %q, %v", version, err)
			}
			if meta, err := vm.LockMeta(); err != nil || meta.Build != "26C62" || meta.Kind != "goldengate-26C62" {
				t.Fatalf("27.3 OpenCore metadata = %+v, %v", meta, err)
			}
			if raw, err := os.ReadFile(image); err != nil || !bytes.Equal(raw, wrapped) {
				t.Fatalf("import changed original OpenCore image: %v", err)
			}
		})
	}
}

func haoExecFixture(t *testing.T, version uint32, uuid string) []byte {
	t.Helper()
	var kext struct {
		Header  macho.FileHeader
		_       uint32
		Segment macho.Segment64
		Section macho.Section64
		Stamp   [176]byte
	}
	size := uint32(binary.Size(kext.Segment) + binary.Size(kext.Section))
	kext.Header = macho.FileHeader{Magic: macho.Magic64, Cpu: macho.CpuAmd64, Type: 0xb, Ncmd: 1, Cmdsz: size}
	kext.Segment = macho.Segment64{Cmd: macho.LoadCmdSegment64, Len: size, Nsect: 1, Offset: uint64(32 + size), Filesz: 176, Memsz: 176}
	copy(kext.Segment.Name[:], "__DATA")
	kext.Section = macho.Section64{Seg: kext.Segment.Name, Offset: 32 + size, Size: 176}
	copy(kext.Section.Name[:], "__hao_identity")
	copy(kext.Stamp[:], "HAOI")
	binary.LittleEndian.PutUint32(kext.Stamp[4:], version)
	copy(kext.Stamp[8:24], uuid)
	if uuid != "" {
		for i := range 9 {
			binary.LittleEndian.PutUint64(kext.Stamp[24+i*8:], uint64(i+1))
		}
	}
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, &kext); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOpenCoreImageGPUSync(t *testing.T) {
	w, root, _ := fixture(t)
	bundle := filepath.Join(root, "runtimes", "fixture")
	input := filepath.Join(root, "inputs")
	disk := filepath.Join(input, "disk.qcow2")
	image := filepath.Join(input, "opencore.qcow2")
	rawImage := openCoreFATFixture(strings.Replace(efiConfig, "<key>APFS</key>", "<key>Drivers</key><array/><key>APFS</key>", 1))
	wrappedImage := string(append(qcowFixture(), rawImage...))
	put(t, disk, string(qcowFixture()))
	put(t, image, wrappedImage)
	put(t, filepath.Join(input, "OVMF_CODE.fd"), "code")
	put(t, filepath.Join(input, "OVMF_VARS.fd"), "vars")
	op := startOperation(t, w, "import", map[string]interface{}{
		"name": "golden", "diskPath": disk, "openCorePath": image, "injectReimsGPU": true,
	})
	w.mu.Lock()
	done := w.active.done
	w.mu.Unlock()
	<-done
	imported := waitOperation(t, w, op.OperationID, "done").Result
	marker := filepath.Join(imported.Dir, ".reims-go-custom-opencore.json")
	backup := filepath.Join(imported.Dir, ".reims-go-custom-opencore.backup.qcow2")
	gpuStatus := func() lockedVM {
		t.Helper()
		status := invoke(t, w, "status", nil).(statusResult)
		if len(status.LockedVMs) != 1 {
			t.Fatalf("locked VM status: %+v", status.LockedVMs)
		}
		return status.LockedVMs[0]
	}
	assertGPU := func(commit, executable string) {
		t.Helper()
		if imported.EFIPath != filepath.Join(imported.Dir, ".reims-go-efi") {
			t.Fatalf("unexpected saved EFI path %q", imported.EFIPath)
		}
		oc := filepath.Join(imported.EFIPath, "EFI", "OC")
		for path, want := range map[string]string{
			"Drivers/apfs.efi": "apfs", "Kexts/HaoExec.kext/Contents/Info.plist": "hao",
			"Kexts/First.kext/Contents/MacOS/First": executable,
		} {
			if data, err := os.ReadFile(filepath.Join(oc, path)); err != nil || string(data) != want {
				t.Fatalf("saved EFI %s = %q, %v", path, data, err)
			}
		}
		config, err := os.ReadFile(filepath.Join(oc, "config.plist"))
		if err != nil || bytes.Count(config, []byte("First.kext")) != 1 ||
			!bytes.Contains(config, []byte("GlobalConnect")) || !bytes.Contains(config, []byte("apfs.efi")) {
			t.Fatalf("GPU/APFS config = %s, %v", config, err)
		}
		boot, err := os.ReadFile(imported.OpenCorePath)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := os.ReadFile(backup)
		if err != nil || !bytes.Equal(boot, saved) {
			t.Fatalf("published OpenCore and backup differ: %v", err)
		}
		meta, err := (reimsenv.VM{Dir: imported.Dir}).LockMeta()
		if err != nil || !meta.Injected || meta.RuntimeCommit != commit || meta.OpenCoreSHA256 != fmt.Sprintf("%x", sha256.Sum256(boot)) {
			t.Fatalf("published OpenCore metadata = %+v, %v", meta, err)
		}
	}
	assertGPU("fixture", "kext")
	if err := os.Rename(imported.EFIPath, filepath.Join(root, "original-efi")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	put(t, marker, `{"locked_opencore":true,"reims_kexts_injected":true}`)
	put(t, imported.OpenCorePath, wrappedImage)
	syncArgs := map[string]interface{}{"name": "golden", "injectReimsGPU": true}
	if result := invoke(t, w, "repair-opencore", syncArgs).(reimsenv.RepairOpenCoreResult); !result.ReimsKextsInjected || result.RuntimeCommit != "fixture" {
		t.Fatalf("repair from current QCOW2: %+v", result)
	}
	assertGPU("fixture", "kext")
	if vm := gpuStatus(); vm.RuntimeCommit != "fixture" || !vm.ReimsKextsInjected || vm.GPUSyncNeeded || vm.OpenCoreTampered {
		t.Fatalf("repaired GPU sync status: %+v", vm)
	}

	updatedKext := filepath.Join(bundle, "prebuilt", "First.kext", "Contents", "MacOS", "First")
	put(t, updatedKext, "updated kext")
	put(t, backup, "unusable backup")
	invoke(t, w, "repair-opencore", syncArgs)
	assertGPU("fixture", "updated kext")

	if err := os.Rename(imported.EFIPath, filepath.Join(root, "synced-efi")); err != nil {
		t.Fatal(err)
	}
	put(t, backup, wrappedImage)
	put(t, imported.OpenCorePath, "unusable current image")
	put(t, marker, fmt.Sprintf(`{"locked_opencore":true,"opencore_sha256":"%x"}`, sha256.Sum256([]byte(wrappedImage))))
	invoke(t, w, "repair-opencore", syncArgs)
	assertGPU("fixture", "updated kext")

	replacement := filepath.Join(input, "replacement.img")
	put(t, replacement, string(rawImage))
	result := invoke(t, w, "repair-opencore", map[string]interface{}{"name": "golden", "openCorePath": replacement}).(reimsenv.RepairOpenCoreResult)
	if result.ReimsKextsInjected || result.RuntimeCommit != "" {
		t.Fatalf("unmodified image replacement reported injection: %+v", result)
	}
	meta, err := (reimsenv.VM{Dir: imported.Dir}).LockMeta()
	if err != nil || meta.Injected || meta.RuntimeCommit != "" {
		t.Fatalf("replacement OpenCore metadata = %+v, %v", meta, err)
	}
	invoke(t, w, "repair-opencore", map[string]interface{}{"name": "golden", "openCorePath": replacement, "injectReimsGPU": true})
	assertGPU("fixture", "updated kext")

	put(t, filepath.Join(root, "reims-go.json"), `{"active_runtime":"upgraded"}`)
	put(t, filepath.Join(bundle, "manifest.json"), `{"commit":"upgraded"}`)
	put(t, updatedKext, "upgraded runtime kext")
	if vm := gpuStatus(); vm.RuntimeCommit != "fixture" || !vm.GPUSyncNeeded {
		t.Fatalf("upgraded runtime GPU sync status: %+v", vm)
	}
	t.Setenv("GOLDENGATE_FAKE_COMMAND_RUNTIME", "upgraded")
	t.Setenv("GOLDENGATE_FAKE_OVERWRITE_OPENCORE", "1")
	reply := invoke(t, w, "launch-vm", map[string]interface{}{"name": "golden"})
	pid, err := os.ReadFile(filepath.Join(imported.Dir, "qemu.pid"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(pid)))
	if err != nil {
		t.Fatal(err)
	}
	process, err := os.FindProcess(n)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Kill()
		_, _ = process.Wait()
	})
	response, err := json.Marshal(reply)
	if err != nil || !bytes.Contains(response, []byte(`"gpuSynced":true`)) || !bytes.Contains(response, []byte(`"restored":true`)) {
		t.Fatalf("GPU sync launch response = %s, %v", response, err)
	}
	assertGPU("upgraded", "upgraded runtime kext")
	if vm := gpuStatus(); vm.RuntimeCommit != "upgraded" || !vm.ReimsKextsInjected || vm.GPUSyncNeeded || vm.OpenCoreTampered {
		t.Fatalf("synced GPU launch status: %+v", vm)
	}
}

func TestStandaloneBuildAndDonorCleanup(t *testing.T) {
	for _, scenario := range []string{"done", "show-menu", "cancel", "shutdown", "ssh-error", "donor-panic", "donor-exit", "failed-media-check", "27.3-runtime"} {
		t.Run(scenario, func(t *testing.T) {
			w, root, data := fixture(t)
			donor := filepath.Join(root, "existing", "tahoe")
			put(t, filepath.Join(donor, "disk.qcow2"), string(qcowFixture()))
			put(t, filepath.Join(donor, "opencore.qcow2"), string(append(qcowFixture(), openCoreFATFixture(donorFixturePlist)...)))
			original := map[string]struct {
				sha  [32]byte
				info os.FileInfo
			}{}
			for _, name := range []string{"disk.qcow2", "opencore.qcow2", "OVMF_CODE.fd", "OVMF_VARS.fd"} {
				path := filepath.Join(donor, name)
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				original[path] = struct {
					sha  [32]byte
					info os.FileInfo
				}{sha256.Sum256(raw), info}
			}
			if scenario == "failed-media-check" {
				t.Setenv("GOLDENGATE_FAKE_BAD_DONOR_MEDIA", "yes")
			}
			if scenario == "donor-exit" {
				t.Setenv("GOLDENGATE_FAKE_DONOR_EXIT", "yes")
			}
			inputs := filepath.Join(root, "inputs")
			kdk := filepath.Join(inputs, "donor.dmg")
			put(t, kdk, "donor")
			version, target := "27.2.1", "26B131"
			if scenario == "27.3-runtime" {
				version, target = "27.3", "26C62"
			}
			ipsw := ipswFixture(t, inputs, version, target)
			restore, err := os.ReadFile(ipsw)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
				_, _ = out.Write(restore)
			}))
			t.Cleanup(server.Close)
			w.manifest = func(build string) (goldengate.Manifest, error) {
				return goldengate.Manifest{Build: build, MacOSVersion: version, SystemAssets: []goldengate.UpstreamAsset{
					{ID: "kdk", Name: "donor.dmg", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("donor")))},
					{ID: "restore-ipsw", Name: "fixture.ipsw", URL: server.URL + "/fixture.ipsw", SHA256: fmt.Sprintf("%x", sha256.Sum256(restore))},
				}}, nil
			}
			w.validateBuild = func(opts goldengate.BuildOptions) error {
				if err := goldengate.ValidateBuildOptions(opts); err != nil && !strings.Contains(err.Error(), "insufficient disk space") {
					return err
				}
				return nil
			}
			release := filepath.Join(inputs, "release.json")
			put(t, release, `{"downloads":[{"name":"listed.tar"}]}`)
			put(t, filepath.Join(inputs, "listed.tar"), "listed")
			put(t, filepath.Join(inputs, "unrelated.txt"), "unrelated")
			assembled := make(chan int, 1)
			identity := filepath.Join(root, "identity with spaces")
			put(t, identity, "unused by fake SSH")
			w.assemble = func(ctx context.Context, ssh reimsenv.DonorSSH, workspace string, script string, _ func(string)) error {
				assembled <- ssh.Port
				if ssh.Host != "127.0.0.1" || ssh.User != "saved-admin" || ssh.IdentityFile != identity {
					return fmt.Errorf("incorrect SSH details: %+v", ssh)
				}
				switch scenario {
				case "cancel", "shutdown":
					<-ctx.Done()
					return ctx.Err()
				case "ssh-error":
					return errors.New("injected SSH failure")
				case "donor-panic", "donor-exit":
					if scenario == "donor-panic" {
						dirs, err := filepath.Glob(filepath.Join(workspace, "donor-*"))
						if err != nil || len(dirs) != 1 {
							return fmt.Errorf("donor session dirs: %v, %v", dirs, err)
						}
						if err := os.WriteFile(filepath.Join(dirs[0], "serial.log"), []byte("panic(cpu 3 caller 0xffffff): disk failure\r\n"), 0o600); err != nil {
							return err
						}
					}
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(15 * time.Second):
						return errors.New("still waiting for donor SSH")
					}
				}
				url, auth := donorBridge(t, script)
				// The guest uses separate curl invocations, so the bridge should not see pooled test connections.
				client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
				if scenario == "27.3-runtime" {
					req, err := http.NewRequestWithContext(ctx, "GET", url+"/files/hao-runtime", nil)
					if err != nil {
						return err
					}
					req.Header.Set("Authorization", auth)
					resp, err := client.Do(req)
					if err != nil {
						return err
					}
					defer resp.Body.Close()
					digest := sha256.New()
					if _, err := io.Copy(digest, resp.Body); err != nil {
						return err
					}
					if resp.StatusCode != 200 || !strings.Contains(script, "gg_build=26C62\n") ||
						!strings.Contains(script, fmt.Sprintf("runtime_hash=%x\n", digest.Sum(nil))) {
						return fmt.Errorf("unexpected 26C62 guest runtime: HTTP %d, digest %x", resp.StatusCode, digest.Sum(nil))
					}
					return errors.New("stopped after verifying the 26C62 runtime")
				}
				for name, want := range map[string]int{"listed.tar": 200, "unrelated.txt": 404} {
					req, err := http.NewRequestWithContext(ctx, "GET", url+"/files/"+goldengate.ReleaseAssetKeyPrefix+name, nil)
					if err != nil {
						return err
					}
					req.Header.Set("Authorization", auth)
					resp, err := client.Do(req)
					if err != nil {
						return err
					}
					resp.Body.Close()
					if resp.StatusCode != want {
						return fmt.Errorf("release asset %s returned %d, wanted %d", name, resp.StatusCode, want)
					}
				}
				return uploadEFI(ctx, client, url, auth)
			}
			args := map[string]interface{}{
				"name": "golden", "donorName": "tahoe", "downloadIPSW": true, "kdkPath": kdk,
				"sshKeyPath": identity,
			}
			if scenario == "27.3-runtime" {
				args["targetBuild"] = target
			} else {
				args["releaseManifestPath"], args["allowUnsignedRelease"] = release, true
			}
			if scenario == "show-menu" {
				args["showBootMenu"] = "true"
			}
			op := startOperation(t, w, "build", args)
			var port int
			if scenario != "failed-media-check" {
				select {
				case port = <-assembled:
				case <-time.After(90 * time.Second):
					t.Fatalf("did not reach donor SSH: %+v", w.LocalOperation(op.OperationID))
				}
			}
			want := "done"
			switch scenario {
			case "cancel":
				cancel := invoke(t, w, "cancel", map[string]interface{}{"operationId": op.OperationID}).(cancelResult)
				if !cancel.OK || cancel.Status != "canceling" {
					t.Fatalf("cancel: %+v", cancel)
				}
				want = "canceled"
			case "shutdown":
				w.Close()
				want = "interrupted"
			case "ssh-error", "donor-panic", "donor-exit", "failed-media-check", "27.3-runtime":
				want = "error"
			}
			finished := waitOperation(t, w, op.OperationID, want)
			if (finished.Result != nil) != (want == "done") {
				t.Fatalf("operation result: %+v", finished)
			}
			if finished.TargetBuild != target || finished.Result != nil && finished.Result.Build != finished.TargetBuild {
				t.Fatalf("unexpected donor build metadata: %+v", finished)
			}
			if scenario == "27.3-runtime" && !strings.Contains(finished.ErrorDetail, "stopped after verifying the 26C62 runtime") {
				t.Fatalf("27.3 donor runtime handoff failed: %s", finished.ErrorDetail)
			}
			if finished.Result != nil && !finished.Result.ZeroCopyTakeover {
				t.Fatalf("the completed donor disk was not taken over: %+v", finished.Result)
			}
			if finished.Result != nil {
				show, timeout := false, 3
				if scenario == "show-menu" {
					show, timeout = true, 15
				}
				assertAlpha8BootMenu(t, finished.Result, show, timeout)
			}
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second); port != 0 && err == nil {
				conn.Close()
				t.Fatal("donor SSH forward survived the operation")
			}
			if dirs, err := filepath.Glob(filepath.Join(data, "goldengate-*")); err != nil || len(dirs) != 0 {
				t.Fatalf("build scratch dirs: %v, %v", dirs, err)
			}
			registry, err := os.ReadFile(filepath.Join(root, "config", "reims-ctl", "vms.toml"))
			if err != nil || bytes.Contains(registry, []byte(`name = "golden"`)) != (want == "done") {
				t.Fatalf("live registry: %s, %v", registry, err)
			}
			if scenario == "failed-media-check" && !strings.Contains(finished.ErrorDetail, "GG_DISK_IDENTITY") {
				t.Fatalf("unexpected startup failure: %+v", finished)
			}
			if scenario == "donor-panic" && !strings.Contains(finished.ErrorDetail, "GG_DONOR_PANIC") ||
				scenario == "donor-exit" && !strings.Contains(finished.ErrorDetail, "GG_DONOR_EXIT") {
				t.Fatalf("missing donor failure: %s", finished.ErrorDetail)
			}
			for path, before := range original {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if sha256.Sum256(raw) != before.sha || info.Size() != before.info.Size() || !info.ModTime().Equal(before.info.ModTime()) {
					t.Errorf("original donor media changed: %s", path)
				}
			}
		})
	}
}

func TestImportDiskSuggestions(t *testing.T) {
	dir := t.TempDir()
	disk := filepath.Join(dir, "disk.qcow2")
	put(t, disk, string(qcowFixture()))
	check := func(want reimsenv.ImportFiles) {
		t.Helper()
		got, err := reimsenv.DetectImportFiles(disk)
		if err != nil || *got != want {
			t.Fatalf("got %+v, %v, want %+v", got, err, want)
		}
	}
	check(reimsenv.ImportFiles{})
	image := filepath.Join(dir, "opencore.qcow2")
	put(t, image, string(qcowFixture()))
	put(t, filepath.Join(dir, "OVMF_CODE.fd"), "code")
	put(t, filepath.Join(dir, ".reims-go-custom-opencore.json"), `{"kind":"goldengate-26B131","locked_opencore":true,"build":"26B131"}`)
	check(reimsenv.ImportFiles{Build: "26B131", OpenCorePath: image})
	put(t, filepath.Join(dir, "EFI", "OC", "config.plist"), efiConfig)
	check(reimsenv.ImportFiles{Build: "26B131", EFIDir: dir})
	put(t, filepath.Join(dir, ".reims-go-macos"), "27.3")
	check(reimsenv.ImportFiles{EFIDir: dir})
	put(t, filepath.Join(dir, "OVMF_VARS.fd"), "vars")
	check(reimsenv.ImportFiles{OVMFDir: dir, OpenCorePath: image})
	if _, err := reimsenv.DetectImportFiles(image); err == nil {
		t.Fatal("accepted the boot image as a system disk")
	}
	layer := qcowFixture()
	layer[15] = 80
	put(t, disk, string(layer))
	if _, err := reimsenv.DetectImportFiles(disk); err == nil {
		t.Fatal("accepted a disk with a backing file")
	}
}

func TestStandalonePickPath(t *testing.T) {
	w := New(func() string { return "" })
	w.pick = func(_ context.Context, req reimsenv.PickRequest) (reimsenv.PickResult, error) {
		if req.Kind == "dir" {
			return reimsenv.PickResult{Canceled: true}, nil
		}
		if req.Title != "Restore" || req.InitialPath != "input" || req.Filter != "IPSW (*.ipsw)|*.ipsw" {
			t.Fatalf("picker args: %+v", req)
		}
		return reimsenv.PickResult{Path: "input/test.ipsw", Name: "test.ipsw"}, nil
	}
	selected := invoke(t, w, "pick-path", map[string]interface{}{"kind": "file", "title": "Restore", "initialPath": "input", "filter": "IPSW (*.ipsw)|*.ipsw"}).(reimsenv.PickResult)
	if selected.Canceled || selected.Name != "test.ipsw" {
		t.Fatalf("picker result: %+v", selected)
	}
	canceled := invoke(t, w, "pick-path", map[string]interface{}{"kind": "dir"}).(reimsenv.PickResult)
	if !canceled.Canceled {
		t.Fatalf("picker result: %+v", canceled)
	}
}

func fakeWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func qcowFixture() []byte {
	data := make([]byte, 512)
	copy(data, "QFI\xfb\x00\x00\x00\x03")
	return data
}

const donorFixturePlist = `<plist><dict><key>Misc</key><dict><key>Boot</key><dict><key>ShowPicker</key><true/><key>Timeout</key><integer>7</integer></dict><key>Security</key><dict><key>Vault</key><string>Optional</string></dict></dict><key>NVRAM</key><dict><key>Add</key><dict/><key>Delete</key><dict/></dict></dict></plist>`

func openCoreFATFixture(config string) []byte {
	return openCoreFATFixtureWithFiles(config, "apfs", "", nil)
}

func openCoreFATFixtureWithFiles(config, driver, shortLabel string, haoExec []byte) []byte {
	const sector = 512
	image := make([]byte, 128*sector)
	binary.LittleEndian.PutUint16(image[11:], sector)
	image[13], image[16] = 1, 1
	binary.LittleEndian.PutUint16(image[14:], 1)
	binary.LittleEndian.PutUint32(image[32:], 128)
	binary.LittleEndian.PutUint32(image[36:], 1)
	binary.LittleEndian.PutUint32(image[44:], 2)
	copy(image[510:], "\x55\xaa")
	for cluster := range 15 {
		binary.LittleEndian.PutUint32(image[sector+cluster*4:], 0x0fffffff)
	}
	entry := func(dir []byte, name, alias string, cluster byte, content string) []byte {
		if name != alias {
			dir[0], dir[11] = 0x41, 0x0f
			for _, b := range []byte(alias) {
				dir[13] = (dir[13]>>1 | dir[13]<<7) + b
			}
			for i, offset := range [13]int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30} {
				switch {
				case i < len(name):
					dir[offset] = name[i]
				case i > len(name):
					binary.LittleEndian.PutUint16(dir[offset:], 0xffff)
				}
			}
			dir = dir[32:]
		}
		copy(dir, alias)
		dir[26] = cluster
		dir[11] = 0x10
		if content != "" {
			dir[11] = 0x20
			binary.LittleEndian.PutUint32(dir[28:], uint32(len(content)))
			start := int(cluster) * sector
			written := copy(image[start:start+sector], content)
			if written < len(content) {
				const continuation = 15
				binary.LittleEndian.PutUint32(image[sector+int(cluster)*4:], continuation)
				binary.LittleEndian.PutUint32(image[sector+continuation*4:], 0x0fffffff)
				copy(image[continuation*sector:], content[written:])
			}
		}
		return dir[32:]
	}
	entry(image[2*sector:], "EFI        ", "EFI        ", 3, "")
	dir := entry(image[3*sector:], "BOOT       ", "BOOT       ", 4, "")
	entry(dir, "OC         ", "OC         ", 5, "")
	entry(image[4*sector:], "BOOTx64.efi", "BOOTX64 EFI", 9, "boot")
	dir = entry(image[5*sector:], "OpenCore.efi", "OPENCOREEFI", 10, "opencore")
	dir = entry(dir, "config.plist", "CONFIG~1PLI", 11, config)
	dir = entry(dir, "Drivers", "DRIVERS    ", 6, "")
	dir = entry(dir, "Kexts", "KEXTS      ", 7, "")
	if shortLabel != "" {
		entry(dir, "Resources", "RESOUR~1   ", 16, "")
		dir = entry(image[16*sector:], "LABEL_~1TXT", "LABEL_~1TXT", 17, shortLabel)
		entry(dir, "EmptyFolder", "EMPTYF~1   ", 18, "")
		for cluster := 16; cluster <= 18; cluster++ {
			binary.LittleEndian.PutUint32(image[sector+cluster*4:], 0x0fffffff)
		}
	}
	entry(image[6*sector:], "apfs.efi", "APFS    EFI", 12, driver)
	entry(image[7*sector:], "HaoExec.kext", "HAOEXE~1KEX", 8, "")
	entry(image[8*sector:], "Contents", "CONTENTS   ", 13, "")
	dir = entry(image[13*sector:], "Info.plist", "INFO~1  PLI", 14, "hao")
	if len(haoExec) > 0 {
		entry(dir, "MacOS", "MACOS      ", 19, "")
		entry(image[19*sector:], "HaoExec", "HAOEXEC    ", 20, string(haoExec))
		for cluster := 19; cluster <= 20; cluster++ {
			binary.LittleEndian.PutUint32(image[sector+cluster*4:], 0x0fffffff)
		}
	}
	return image
}

func argAfter(args []string, flag string) string {
	for i, arg := range args[:len(args)-1] {
		if arg == flag {
			return args[i+1]
		}
	}
	return ""
}

func fakeRuntime(args []string) error {
	exe := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	switch exe {
	case "reims-ctl":
		return fakeControl(args)
	case "qemu-img":
		switch args[0] {
		case "create":
			data := qcowFixture()
			if filepath.Base(args[len(args)-2]) == "placeholder.qcow2" {
				size, err := strconv.ParseUint(strings.TrimSuffix(args[len(args)-1], "G"), 10, 32)
				if err != nil {
					return err
				}
				binary.LittleEndian.PutUint64(data[96:104], size<<30)
			}
			return fakeWrite(args[len(args)-2], data)
		case "info":
			size := uint64(1 << 30)
			if name := filepath.Base(args[len(args)-1]); name == "scratch.qcow2" || name == "target.qcow2" {
				raw, err := os.ReadFile(args[len(args)-1])
				if err != nil {
					return err
				}
				size = binary.LittleEndian.Uint64(raw[96:104])
			}
			return json.NewEncoder(os.Stdout).Encode(map[string]interface{}{
				"format": argAfter(args, "-f"), "virtual-size": size,
			})
		case "resize":
			name := args[len(args)-2]
			raw, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			size, err := strconv.ParseUint(strings.TrimSuffix(args[len(args)-1], "G"), 10, 32)
			if err != nil {
				return err
			}
			binary.LittleEndian.PutUint64(raw[96:104], size<<30)
			return fakeWrite(name, raw)
		case "dd":
			raw, err := os.ReadFile(strings.TrimPrefix(args[len(args)-2], "if="))
			if err != nil {
				return err
			}
			return fakeWrite(strings.TrimPrefix(args[len(args)-1], "of="), raw[512+65536:][:512])
		case "convert":
			data := qcowFixture()
			src, dest := args[len(args)-2], args[len(args)-1]
			if strings.HasPrefix(src, "fat:") && strings.HasPrefix(filepath.Base(filepath.Dir(dest)), "donor-") {
				config, err := os.ReadFile(filepath.Join(strings.TrimPrefix(src, "fat:"), "EFI", "OC", "config.plist"))
				if err != nil {
					return err
				}
				fat := openCoreFATFixture(string(config))
				mbr := make([]byte, 512)
				mbr[450] = 0xef
				binary.LittleEndian.PutUint32(mbr[454:], 1)
				binary.LittleEndian.PutUint32(mbr[458:], uint32(len(fat)/512))
				copy(mbr[510:], "\x55\xaa")
				return fakeWrite(dest, append(mbr, fat...))
			}
			if filepath.Base(dest) == "donor-opencore.qcow2" || strings.HasSuffix(src, "-seed.raw") {
				contents, err := os.ReadFile(src)
				if err != nil {
					return err
				}
				return fakeWrite(dest, append(data, contents...))
			}
			if argAfter(args, "-O") == "raw" {
				data = make([]byte, 512)
				if argAfter(args, "-f") == "qcow2" {
					wrapped, err := os.ReadFile(args[len(args)-2])
					if err != nil {
						return err
					}
					if len(wrapped) > len(data) {
						data = wrapped[len(data):]
					}
				}
			}
			return fakeWrite(args[len(args)-1], data)
		}
	case "reims-util":
		output := argAfter(args, "-o")
		for _, path := range []string{output, filepath.Join(filepath.Dir(output), "OVMF_CODE.fd"), filepath.Join(filepath.Dir(output), "OVMF_VARS.fd")} {
			if err := fakeWrite(path, []byte("firmware")); err != nil {
				return err
			}
		}
		return nil
	case "qemu-system-x86_64":
		if args[0] == "-device" && args[1] == "help" {
			fmt.Println(`name "reims-graphics-pci"`)
			return nil
		}
		return fakeQEMU(args)
	}
	return fmt.Errorf("unexpected %s arguments %v", exe, args)
}

var fakeEntry = regexp.MustCompile(`(?m)^name = ("(?:[^"\\]|\\.)*")\r?\ndir = ("(?:[^"\\]|\\.)*")`)

func fakeControl(args []string) error {
	if gate := os.Getenv("GOLDENGATE_FAKE_LOGGING_GATE"); gate != "" && args[0] == "set" && argAfter(args, "--logs") != "" {
		if err := fakeWrite(gate+".ready", nil); err != nil {
			return err
		}
		for {
			if _, err := os.Stat(gate + ".done"); err == nil {
				break
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	registry := filepath.Join(os.Getenv("REIMS_CTL_CONFIG_DIR"), "vms.toml")
	raw, err := os.ReadFile(registry)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var list []reimsenv.VM
	for _, row := range fakeEntry.FindAllSubmatch(raw, -1) {
		name, _ := strconv.Unquote(string(row[1]))
		dir, _ := strconv.Unquote(string(row[2]))
		state := "stopped"
		if name == os.Getenv("GOLDENGATE_FAKE_RUNNING") {
			state = "running"
		}
		var pid *int
		if name == os.Getenv("GOLDENGATE_FAKE_PID_VM") {
			value := os.Getpid()
			pid = &value
		}
		list = append(list, reimsenv.VM{Name: name, Dir: dir, State: state, PID: pid})
	}
	switch args[0] {
	case "list":
		if failure := os.Getenv("GOLDENGATE_FAKE_LIST_ERROR"); failure != "" {
			return errors.New(failure)
		}
		if dir := os.Getenv("GOLDENGATE_FAKE_REPOINT_AFTER_LIST"); dir != "" && len(list) == 1 && list[0].Dir != dir {
			if err := fakeWrite(registry, fmt.Appendf(nil, "[[vm]]\nname = %q\ndir = %q\n", list[0].Name, dir)); err != nil {
				return err
			}
		}
		return json.NewEncoder(os.Stdout).Encode(list)
	case "create":
		if args[1] == "--help" {
			fmt.Println("--disk --opencore")
			return nil
		}
		source := argAfter(args, "--disk")
		if source == "" && argAfter(args, "--disk-size") != "" && argAfter(args, "--installer") == "" &&
			argAfter(args, "--macos") == "" && argAfter(args, "--download") == "" {
			return errors.New("a new disk needs macOS installed on it")
		}
		dir := argAfter(args, "--dir")
		for _, file := range []string{"opencore.qcow2", "OVMF_CODE.fd", "OVMF_VARS.fd"} {
			if err := fakeWrite(filepath.Join(dir, file), qcowFixture()); err != nil {
				return err
			}
		}
		diskName, mode := "disk.qcow2", argAfter(args, "--disk-mode")
		disk := qcowFixture()
		if source != "" {
			var err error
			disk, err = os.ReadFile(source)
			if err != nil {
				return err
			}
		}
		if filepath.Base(source) == "placeholder.qcow2" {
			if mode != "copy" {
				return errors.New("expected to copy the placeholder")
			}
			if problem := os.Getenv("GOLDENGATE_FAKE_PLACEHOLDER"); problem == "unsupported" {
				return errors.New("could not register the existing placeholder")
			} else if problem == "absolute" {
				diskName = filepath.Join(dir, diskName)
			}
			mode = fmt.Sprintf("%dG", binary.LittleEndian.Uint64(disk[96:104])>>30)
		}
		if err := fakeWrite(filepath.Join(dir, "disk.qcow2"), disk); err != nil {
			return err
		}
		if err := fakeWrite(filepath.Join(dir, "vm.toml"), fmt.Appendf(nil, "disk = %q\ndisk_format = \"qcow2\"\n", diskName)); err != nil {
			return err
		}
		if err := fakeWrite(filepath.Join(dir, "fixture-import-mode"), []byte(mode)); err != nil {
			return err
		}
		if legacy := os.Getenv("GOLDENGATE_FAKE_LEGACY_CONTROLLER"); legacy != "" {
			if err := fakeWrite(filepath.Join(dir, "fixture-legacy-controller"), []byte(legacy)); err != nil {
				return err
			}
			if legacy == "nvme" {
				if err := fakeWrite(filepath.Join(dir, "vm.toml"), fmt.Appendf(nil, "disk = %q\ndisk_format = \"qcow2\"\n[q35]\ndisk_controller = \"nvme\"\n", diskName)); err != nil {
					return err
				}
			}
		}
		if ms := os.Getenv("GOLDENGATE_FAKE_SLOW_CREATE"); ms != "" {
			if duration, err := time.ParseDuration(ms); err == nil {
				time.Sleep(duration)
			} else if ms == "block" {
				time.Sleep(15 * time.Second)
			} else {
				time.Sleep(300 * time.Millisecond)
			}
		}
		return fakeWrite(registry, []byte(fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", args[1], dir)))
	case "set":
		if len(args) == 4 && args[2] == "--logs" && (args[3] == "true" || args[3] == "false") {
			if failure := os.Getenv("GOLDENGATE_FAKE_LOGS_ERROR"); failure != "" {
				return errors.New(failure)
			}
			for _, vm := range list {
				if vm.Name == args[1] {
					return fakeWrite(filepath.Join(vm.Dir, "fixture-logs"), []byte(args[3]))
				}
			}
		}
		if len(args) != 4 || args[2] != "--disk-controller" || !goldengate.ValidDiskController(args[3]) {
			break
		}
		if failure := os.Getenv("GOLDENGATE_FAKE_SET_ERROR"); failure != "" {
			return errors.New(failure)
		}
		for _, vm := range list {
			if vm.Name == args[1] {
				return fakeWrite(filepath.Join(vm.Dir, "fixture-controller"), []byte(args[3]))
			}
		}
	case "show", "command":
		for _, vm := range list {
			if vm.Name != args[1] {
				continue
			}
			legacy, err := os.ReadFile(filepath.Join(vm.Dir, "fixture-legacy-controller"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if args[0] == "show" {
				if vm.Name == os.Getenv("GOLDENGATE_FAKE_SHOW_ERROR") {
					return errors.New("could not show VM")
				}
				network := "user, mac 52:54:00:00:00:00"
				if vm.Name == "network-off" {
					network = "off"
				}
				controller, err := os.ReadFile(filepath.Join(vm.Dir, "fixture-controller"))
				if errors.Is(err, os.ErrNotExist) {
					controller = []byte("SATA")
				} else if err != nil {
					return err
				}
				diskFormat := "qcow2"
				if len(legacy) == 0 {
					diskFormat += ", " + string(controller)
				}
				fmt.Printf("%s\n  directory  %s\n  state  %s\n  kind  x86-64 macOS guest (q35 and OpenCore)\n  disk  disk.qcow2 (%s)\n  opencore  opencore.qcow2\n  installer  none\n  network  %s\n  cpus  8\n  memory  12G\n  graphics  reims-vgpu, its own GPU device and macOS drivers\n  display  one, in a window opening at 1920x1080, whose size the guest follows\n  gpu  Fixture GPU\n", vm.Name, vm.Dir, vm.State, diskFormat, network)
				logs, err := os.ReadFile(filepath.Join(vm.Dir, "fixture-logs"))
				if err == nil {
					if string(logs) == "true" {
						fmt.Println("  logs  on (info)")
					} else {
						fmt.Println("  logs  off")
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					return err
				}
				return nil
			}
			if len(legacy) > 0 {
				fmt.Print("#!/bin/sh\nexec qemu -device 'ide-hd,bus=sata.2,drive=opencore,bootindex=1'")
				if string(legacy) == "ahci" {
					fmt.Print(" -device 'ide-hd,bus=sata.3,drive=disk,rotation_rate=1'")
				}
				fmt.Println()
				return nil
			}
			if expected := os.Getenv("GOLDENGATE_FAKE_COMMAND_RUNTIME"); expected != "" {
				meta, err := vm.LockMeta()
				if err != nil || meta.RuntimeCommit != expected {
					return fmt.Errorf("OpenCore runtime at command = %q, want %q: %v", meta.RuntimeCommit, expected, err)
				}
			}
			if os.Getenv("GOLDENGATE_FAKE_OVERWRITE_OPENCORE") != "" {
				if err := fakeWrite(filepath.Join(vm.Dir, "opencore.qcow2"), []byte("default OpenCore from reims-ctl")); err != nil {
					return err
				}
			}
			port, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				return err
			}
			address := port.Addr().String()
			port.Close()
			graphics := "reims-graphics-pci"
			if vm.Name == os.Getenv("GOLDENGATE_FAKE_SVGA_VM") {
				graphics = "vmware-svga"
			}
			fmt.Printf(
				"#!/bin/sh\nexec '%s' -pidfile qemu.pid -qmp 'tcp:%s,server=on,wait=off' -serial file:logs/serial.log "+
					"-drive 'if=pflash,readonly=on,file=OVMF_CODE.fd' -drive 'if=pflash,file=OVMF_VARS.fd' -drive 'id=disk,file=disk.qcow2,format=qcow2' "+
					"-drive 'id=opencore,file=opencore.qcow2,format=qcow2' -netdev 'user,id=net0,hostfwd=tcp::9999-:22' -device '%s,id=gfx' -display gtk\n",
				os.Getenv("REIMS_CTL_QEMU"), address, graphics,
			)
			return nil
		}
	}
	return fmt.Errorf("unexpected reims-ctl arguments %v", args)
}

func fakeQEMU(args []string) error {
	qmp := argAfter(args, "-qmp")
	address, _, _ := strings.Cut(qmp, ",")
	network, address, _ := strings.Cut(address, ":")
	qmpListener, err := net.Listen(network, address)
	if err != nil {
		return err
	}
	defer qmpListener.Close()
	pid := argAfter(args, "-pidfile")
	if os.Getenv("GOLDENGATE_FAKE_CAPTURE_FIXED_MODE") != "" {
		if err := fakeWrite("fixture-fixed-mode", []byte(os.Getenv("REIMS_VGPU_WINDOW_FIXED_MODE"))); err != nil {
			return err
		}
	}
	if err := fakeWrite(pid, []byte(strconv.Itoa(os.Getpid())+"\n")); err != nil {
		return err
	}
	var port string
	if network == "unix" {
		if argAfter(args, "-display") != "none" || !strings.Contains(strings.Join(args, " "), "snapshot=on") ||
			!strings.Contains(strings.Join(args, " "), "id=reimsdonortarget") {
			return errors.New("donor session was not isolated")
		}
		netdev := argAfter(args, "-netdev")
		_, forward, found := strings.Cut(netdev, "hostfwd=tcp:127.0.0.1:")
		if !found || strings.Contains(netdev, ":9999") {
			return fmt.Errorf("expected an isolated SSH forward: %s", netdev)
		}
		port, _, _ = strings.Cut(forward, "-")
		ssh, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
		if err != nil {
			return err
		}
		defer ssh.Close()
	}
	for {
		conn, err := qmpListener.Accept()
		if err != nil {
			return err
		}
		quit := fakeQMP(conn, port, args)
		conn.Close()
		if quit {
			return nil
		}
	}
}

func fakeQMP(conn net.Conn, port string, args []string) bool {
	if _, err := io.WriteString(conn, "{\"QMP\":{}}\n"); err != nil {
		return false
	}
	read, write := json.NewDecoder(conn), json.NewEncoder(conn)
	for {
		var cmd struct{ Execute string }
		if err := read.Decode(&cmd); err != nil {
			return false
		}
		var response interface{} = struct{}{}
		if cmd.Execute == "human-monitor-command" {
			response = "TCP[HOST_FORWARD] 10 127.0.0.1 " + port + " 10.0.2.15 22"
		}
		if cmd.Execute == "query-block" && port != "" {
			var drives []map[string]interface{}
			for i := 0; i+1 < len(args); i++ {
				if args[i] != "-drive" {
					continue
				}
				opts := map[string]string{}
				for _, value := range strings.Split(args[i+1], ",") {
					key, text, _ := strings.Cut(value, "=")
					opts[key] = text
				}
				image := map[string]interface{}{"filename": opts["file"]}
				id := opts["id"]
				switch id {
				case "disk":
					image["filename"] = filepath.Join(filepath.Dir(argAfter(args, "-pidfile")), "snapshot.qcow2")
					image["backing-image"] = map[string]string{"filename": opts["file"]}
				case "reimsdonorscratch", "reimsdonortarget":
					raw, err := os.ReadFile(opts["file"])
					if err != nil {
						return false
					}
					image["virtual-size"] = binary.LittleEndian.Uint64(raw[96:104])
				}
				if id == "opencore" && os.Getenv("GOLDENGATE_FAKE_BAD_DONOR_MEDIA") != "" {
					image["filename"] = "opencore.qcow2"
				}
				drives = append(drives, map[string]interface{}{"device": id, "qdev": id + "-dev", "inserted": map[string]interface{}{"image": image, "ro": opts["readonly"] == "on"}})
			}
			response = drives
		}
		if err := write.Encode(map[string]interface{}{"return": response}); err != nil {
			return false
		}
		if cmd.Execute == "quit" || cmd.Execute == "cont" && os.Getenv("GOLDENGATE_FAKE_DONOR_EXIT") != "" {
			return true
		}
	}
}
