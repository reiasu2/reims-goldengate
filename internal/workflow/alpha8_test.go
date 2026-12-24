package workflow

import (
	"bytes"
	"crypto/sha256"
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

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func assertAlpha8BootMenu(t *testing.T, result *goldengate.BuildResult, show bool, timeout int) {
	t.Helper()
	if result == nil || result.ShowBootMenu == nil || *result.ShowBootMenu != show {
		t.Fatalf("boot menu result = %+v, want %v", result, show)
	}
	assertAlpha8Config(t, filepath.Join(result.EFIPath, "EFI", "OC", "config.plist"), show, timeout)
}

func assertAlpha8Config(t *testing.T, path string, show bool, timeout int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	value, err := goldengate.OpenCoreBootMenu(raw)
	if err != nil || value != show || !bytes.Contains(raw, fmt.Appendf(nil, "<key>Timeout</key><integer>%d</integer>", timeout)) {
		t.Fatalf("boot menu plist = %s, %v; want %v and %d", raw, err, show, timeout)
	}
}

var alpha8LegacyBootFiles = map[string]string{
	"EFI/BOOT/BOOTx64.efi":                          "boot",
	"EFI/OC/OpenCore.efi":                           "opencore",
	"EFI/OC/Drivers/apfs.efi":                       "apfs",
	"EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist": "hao",
}

func assertAlpha8EFIFingerprint(t *testing.T, efi, want string, paths ...string) {
	t.Helper()
	var entries []string
	dirs := make(map[string]bool)
	for _, path := range append(paths, "EFI/OC/config.plist") {
		raw, err := os.ReadFile(filepath.Join(efi, path))
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, fmt.Sprintf("file\x00%s\x00%x\x00", strings.ToLower(path), sha256.Sum256(raw)))
		for dir := filepath.Dir(path); dir != "EFI"; dir = filepath.Dir(dir) {
			dirs[filepath.ToSlash(dir)] = true
		}
	}
	for dir := range dirs {
		entries = append(entries, "dir\x00"+strings.ToLower(dir)+"\x00")
	}
	slices.Sort(entries)
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(entries, "")))); got != want {
		t.Fatalf("EFI tree fingerprint = %q, metadata = %q", got, want)
	}
}

func TestAlpha8ImportBootMenu(t *testing.T) {
	w, root, _ := fixture(t)
	efi := filepath.Join(root, "source-efi")
	config := filepath.Join(efi, "EFI", "OC", "config.plist")
	put(t, config, efiConfig)
	put(t, filepath.Join(efi, "EFI", "BOOT", "BOOTx64.efi"), "boot")
	put(t, filepath.Join(efi, "EFI", "OC", "OpenCore.efi"), "opencore")
	put(t, filepath.Join(efi, "EFI", "OC", "Kexts", "HaoExec.kext", "Contents", "Info.plist"), "hao")
	disk := filepath.Join(root, "disk.qcow2")
	put(t, disk, string(qcowFixture()))
	for _, tc := range []struct {
		name    string
		flag    interface{}
		show    bool
		timeout int
	}{
		{"keep", nil, true, 7},
		{"hide", false, false, 3},
		{"show", "true", true, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]interface{}{"name": tc.name, "diskPath": disk, "efiDir": efi}
			if tc.flag != nil {
				args["showBootMenu"] = tc.flag
			}
			op := startOperation(t, w, "import", args)
			assertAlpha8BootMenu(t, waitOperation(t, w, op.OperationID, "done").Result, tc.show, tc.timeout)
		})
	}
	if raw, err := os.ReadFile(config); err != nil || string(raw) != efiConfig {
		t.Fatalf("import changed source EFI: %s, %v", raw, err)
	}
	image := filepath.Join(root, "source-opencore.raw")
	imageConfig := strings.Replace(efiConfig, "<key>APFS</key>", "<key>Drivers</key><array/><key>APFS</key>", 1)
	imageBytes := openCoreFATFixture(imageConfig)
	put(t, image, string(imageBytes))
	for _, firmware := range []string{"OVMF_CODE.fd", "OVMF_VARS.fd"} {
		put(t, filepath.Join(root, firmware), "source firmware")
	}
	op := startOperation(t, w, "import", map[string]interface{}{"name": "from-image", "diskPath": disk, "openCorePath": image, "showBootMenu": false})
	assertAlpha8BootMenu(t, waitOperation(t, w, op.OperationID, "done").Result, false, 3)
	if raw, err := os.ReadFile(image); err != nil || !bytes.Equal(raw, imageBytes) {
		t.Fatalf("import changed source OpenCore image: %v", err)
	}
}

func TestAlpha8SetBootMenu(t *testing.T) {
	w, root, data := fixture(t)
	dir := filepath.Join(root, "old-vm")
	const name = "old"
	legacyImage := append(qcowFixture(), openCoreFATFixture(efiConfig)...)
	legacyMeta := fmt.Sprintf(`{"locked_opencore":true,"kind":"goldengate-26B131","reims_kexts_injected":true,"runtime_commit":"old-runtime","customNote":"keep","opencore_sha256":"%x"}`, sha256.Sum256(legacyImage))
	metaPath := filepath.Join(dir, ".reims-go-custom-opencore.json")
	backup := filepath.Join(dir, ".reims-go-custom-opencore.backup.qcow2")
	image := filepath.Join(dir, "opencore.qcow2")
	efi := filepath.Join(dir, ".reims-go-efi")
	config := filepath.Join(efi, "EFI", "OC", "config.plist")
	untouched := map[string]string{
		filepath.Join(dir, "disk.qcow2"):   "existing system disk",
		filepath.Join(dir, "OVMF_VARS.fd"): "existing firmware variables",
	}
	var bootPaths []string
	for path, raw := range alpha8LegacyBootFiles {
		untouched[filepath.Join(efi, path)] = raw
		bootPaths = append(bootPaths, path)
	}
	for path, raw := range untouched {
		put(t, path, raw)
	}
	put(t, config, efiConfig)
	put(t, metaPath, legacyMeta)
	put(t, image, string(legacyImage))
	put(t, backup, string(legacyImage))
	orphan := filepath.Join(dir, ".goldengate-opencore-orphan", "boot", "leftover")
	put(t, orphan, "interrupted before journal publication")
	put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", name, dir))
	status := func(show *bool, eligible bool) {
		t.Helper()
		list := invoke(t, w, "status", nil).(statusResult).LockedVMs
		if len(list) != 1 || list[0].CanChangeBootMenu != eligible || (list[0].ShowBootMenu == nil) != (show == nil) ||
			show != nil && *list[0].ShowBootMenu != *show {
			t.Fatalf("boot menu status = %+v; want %v, eligible=%v", list, show, eligible)
		}
	}
	status(new(true), true)
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("status changed the unreferenced stage: %v", err)
	}
	for _, tc := range []struct {
		flag     interface{}
		show     bool
		timeout  int
		previous bool
	}{{false, false, 3, true}, {"true", true, 15, false}} {
		if tc.show {
			extra := filepath.Join(efi, "extra.txt")
			untouched[extra] = "extra saved file"
			put(t, extra, untouched[extra])
		}
		change := invoke(t, w, "set-vm-boot-menu", map[string]interface{}{"name": name, "showBootMenu": tc.flag}).(reimsenv.BootMenuChange)
		if !change.OK || change.Name != name || change.ShowBootMenu != tc.show || change.PreviousShowBootMenu != tc.previous || change.Timeout != tc.timeout {
			t.Fatalf("boot menu change = %+v", change)
		}
		assertAlpha8Config(t, config, tc.show, tc.timeout)
		if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("menu change left an unreferenced stage: %v", err)
		}
		meta, err := (reimsenv.VM{Name: name, Dir: dir}).LockMeta()
		if err != nil || !meta.IsGoldenGate() || !meta.Injected || meta.RuntimeCommit != "old-runtime" || meta.ShowBootMenu == nil || *meta.ShowBootMenu != tc.show {
			t.Fatalf("locked metadata = %+v, %v", meta, err)
		}
		assertAlpha8EFIFingerprint(t, efi, meta.EFITreeSHA256, bootPaths...)
		raw, err := os.ReadFile(metaPath)
		if err != nil || !bytes.Contains(raw, []byte(`"customNote": "keep"`)) {
			t.Fatalf("updated metadata = %s, %v", raw, err)
		}
		boot, err := os.ReadFile(image)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(boot)) != meta.OpenCoreSHA256 {
			t.Fatalf("published boot image hash does not match metadata: %v", err)
		}
		if raw, err := os.ReadFile(backup); err != nil || !bytes.Equal(boot, raw) {
			t.Fatalf("OpenCore backup differs from the published image: %v", err)
		}
		for path, expected := range untouched {
			if raw, err := os.ReadFile(path); err != nil || string(raw) != expected {
				t.Fatalf("boot menu change modified %s: %s, %v", path, raw, err)
			}
		}
	}
	put(t, config, strings.Replace(efiConfig, "<true/>", "<false/>", 1))
	status(new(true), true)
	if _, err := w.Invoke(t.Context(), "set-vm-boot-menu", json.RawMessage(`{"name":"old","showBootMenu":false}`)); err == nil || !strings.Contains(err.Error(), "recorded fingerprint") {
		t.Fatalf("menu change used a modified bound EFI: %v", err)
	}
	put(t, config, "invalid plist")
	status(new(true), true)
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	status(new(true), false)
	const request = `{"name":"old","showBootMenu":false}`
	assertError := func(t *testing.T, args, want string) {
		t.Helper()
		if _, err := w.Invoke(t.Context(), "set-vm-boot-menu", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("set-vm-boot-menu %s = %v; want %s", args, err, want)
		}
	}
	assertError(t, request, "Repair OpenCore")
	assertError(t, `{"name":"../old","showBootMenu":false}`, "invalid VM name")
	assertError(t, `{"name":"old"}`, "provide showBootMenu")
	assertError(t, `{"name":"old","showBootMenu":null}`, "provide showBootMenu")
	assertError(t, `{"name":"old","showBootMenu":7}`, "bool")
	put(t, config, efiConfig)
	t.Run("running", func(t *testing.T) {
		t.Setenv("GOLDENGATE_FAKE_RUNNING", name)
		assertError(t, request, "not stopped")
	})
	suspend := filepath.Join(dir, "suspend.vmstate")
	put(t, suspend, "saved")
	status(new(true), false)
	assertError(t, request, "saved suspend state")
	if err := os.Remove(suspend); err != nil {
		t.Fatal(err)
	}
	put(t, metaPath, `{"locked_opencore":true,"kind":"custom-opencore"}`)
	status(new(true), false)
	assertError(t, request, "does not belong to Golden Gate")
	put(t, metaPath, legacyMeta)
	store, err := newOperationStore(data)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := w.Invoke(t.Context(), "set-vm-boot-menu", json.RawMessage(request)); !errors.Is(err, errWriterBusy) {
		t.Fatalf("boot menu writer conflict = %v", err)
	}
	assertAlpha8Config(t, config, true, 7)
}

func TestAlpha8LegacyBootMenuUsesLockedEFI(t *testing.T) {
	w, root, _ := fixture(t)
	const name = "legacy-dual-source"
	const driverPath = "EFI/OC/Drivers/apfs.efi"
	const labelPath = "EFI/OC/Resources/LABEL_~1.TXT"
	const longLabelPath = "EFI/OC/Resources/LABEL_\u00dc.txt"
	const emptyDirPath = "EFI/OC/Resources/EmptyFolder"
	const driver = "locked image driver"
	const label = "locked image label"
	dir := filepath.Join(root, name)
	current := filepath.Join(dir, "opencore.qcow2")
	legacyBackup := current + ".goldengate-locked"
	metaPath := filepath.Join(dir, ".reims-go-custom-opencore.json")
	efi := filepath.Join(dir, ".reims-go-efi")
	configPath := filepath.Join(efi, "EFI/OC/config.plist")
	lockedFAT := openCoreFATFixtureWithFiles(efiConfig, driver, label, nil)
	lockedImage := append(qcowFixture(), lockedFAT...)
	put(t, current, string(append(qcowFixture(), openCoreFATFixture(efiConfig)...)))
	put(t, configPath, efiConfig)
	for path, data := range alpha8LegacyBootFiles {
		put(t, filepath.Join(efi, path), data)
	}
	put(t, filepath.Join(efi, longLabelPath), label)
	put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", name, dir))
	rt, _, err := w.runtime("")
	if err != nil {
		t.Fatal(err)
	}
	qemu, realQEMUErr := exec.LookPath("qemu-img")
	if realQEMUErr == nil {
		rt.QemuImg = qemu
		raw := filepath.Join(root, "locked.raw")
		put(t, raw, string(lockedFAT))
		if _, err := rt.Tool(t.Context(), "", qemu, "convert", "-f", "raw", "-O", "qcow2", raw, legacyBackup); err != nil {
			t.Fatal(err)
		}
		lockedImage, err = os.ReadFile(legacyBackup)
		if err != nil {
			t.Fatal(err)
		}
	}
	metadata := fmt.Sprintf(`{"locked_opencore":true,"kind":"goldengate-26B131","opencore_sha256":"%x","backup_file":%q,"efiConfigSHA256":"%x"}`, sha256.Sum256(lockedImage), filepath.Base(legacyBackup), sha256.Sum256([]byte(efiConfig)))
	put(t, metaPath, metadata)
	assertRejected := func(t *testing.T, want string) {
		t.Helper()
		_, err := rt.SetBootMenu(t.Context(), name, false)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "Repair OpenCore") {
			t.Fatalf("menu change with invalid locked image: %v", err)
		}
		if raw, err := os.ReadFile(configPath); err != nil || string(raw) != efiConfig {
			t.Fatalf("rejected change modified saved config: %q, %v", raw, err)
		}
	}
	if realQEMUErr == nil {
		if err := os.Remove(legacyBackup); err != nil {
			t.Fatal(err)
		}
	}
	assertRejected(t, filepath.Base(legacyBackup))
	put(t, legacyBackup, "unexpected image bytes")
	assertRejected(t, "does not match the recorded SHA-256")
	put(t, legacyBackup, string(lockedImage))

	result, err := rt.SetBootMenu(t.Context(), name, false)
	if err != nil || !result.OK || result.ShowBootMenu || !result.PreviousShowBootMenu || result.Timeout != 3 {
		t.Fatalf("legacy boot menu change = %+v, %v", result, err)
	}
	wantConfig := strings.NewReplacer("<key>ShowPicker</key><true/>", "<key>ShowPicker</key><false/>",
		"<key>Timeout</key><integer>7</integer>", "<key>Timeout</key><integer>3</integer>").Replace(efiConfig)
	assertEFI := func(t *testing.T, path string) {
		t.Helper()
		for _, file := range []struct{ path, content string }{
			{"EFI/OC/config.plist", wantConfig}, {driverPath, driver}, {labelPath, label},
			{"EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist", "hao"},
		} {
			fullPath := filepath.Join(path, file.path)
			if got, err := os.ReadFile(fullPath); err != nil || string(got) != file.content {
				t.Fatalf("published %s = %q, %v; want %q", fullPath, got, err, file.content)
			}
		}
		if _, err := os.Stat(filepath.Join(path, longLabelPath)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("published EFI still has the host-only filename: %v", err)
		}
		if contents, err := os.ReadDir(filepath.Join(path, emptyDirPath)); err != nil || len(contents) != 0 {
			t.Fatalf("published EFI empty directory = %v, %v", contents, err)
		}
	}
	assertEFI(t, efi)
	meta, err := (reimsenv.VM{Dir: dir}).LockMeta()
	if err != nil || meta.EFITreeSHA256 == "" || meta.ShowBootMenu == nil || *meta.ShowBootMenu {
		t.Fatalf("updated legacy metadata = %+v, %v", meta, err)
	}
	boot, err := os.ReadFile(current)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(boot)) != meta.OpenCoreSHA256 {
		t.Fatalf("published boot image hash does not match metadata: %v", err)
	}
	if backup, err := os.ReadFile(filepath.Join(dir, meta.BackupFile)); err != nil || !bytes.Equal(boot, backup) {
		t.Fatalf("updated backup differs from the published image: %v", err)
	}
	t.Run("real-qemu-round-trip", func(t *testing.T) {
		if realQEMUErr != nil {
			t.Skip(realQEMUErr)
		}
		raw := filepath.Join(root, "published.raw")
		if _, err := rt.Tool(t.Context(), "", qemu, "convert", "-f", "qcow2", "-O", "raw", current, raw); err != nil {
			t.Fatal(err)
		}
		extracted := filepath.Join(root, "extracted")
		if err := goldengate.ExtractEFIFromRawImage(raw, extracted); err != nil {
			t.Fatal(err)
		}
		assertEFI(t, extracted)
	})
}

func TestAlpha8RejectsChangedOpenCoreEFITree(t *testing.T) {
	w, root, _ := fixture(t)
	const name = "changed-efi-tree"
	const driverPath = "EFI/OC/Drivers/apfs.efi"
	const emptyDirPath = "EFI/OC/Resources/EmptyFolder"
	source := filepath.Join(root, "source-efi")
	config := strings.Replace(efiConfig, "<key>APFS</key>", "<key>Drivers</key><array/><key>APFS</key>", 1)
	put(t, filepath.Join(source, "EFI/OC/config.plist"), config)
	for path, raw := range alpha8LegacyBootFiles {
		put(t, filepath.Join(source, path), raw)
	}
	if err := os.MkdirAll(filepath.Join(source, emptyDirPath), 0o700); err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(root, "disk.qcow2")
	put(t, disk, string(qcowFixture()))
	op := startOperation(t, w, "import", map[string]interface{}{"name": name, "diskPath": disk, "efiDir": source})
	result := waitOperation(t, w, op.OperationID, "done").Result
	driver := filepath.Join(result.EFIPath, driverPath)
	emptyDir := filepath.Join(result.EFIPath, emptyDirPath)
	addedDir := filepath.Join(result.EFIPath, "EFI/OC/Resources/Added")
	files := make(map[string][]byte)
	for _, path := range []string{
		result.OpenCorePath, filepath.Join(result.Dir, ".reims-go-custom-opencore.backup.qcow2"),
		filepath.Join(result.Dir, ".reims-go-custom-opencore.json"), filepath.Join(result.EFIPath, "EFI/OC/config.plist"),
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = raw
	}
	assertRejected := func(t *testing.T) {
		t.Helper()
		_, err := w.Invoke(t.Context(), "set-vm-boot-menu", json.RawMessage(`{"name":"changed-efi-tree","showBootMenu":false}`))
		if err == nil || !strings.Contains(err.Error(), "does not match its recorded fingerprint") || !strings.Contains(err.Error(), "Repair OpenCore") {
			t.Fatalf("menu change with modified EFI tree: %v", err)
		}
		for path, want := range files {
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("rejected menu change modified %s: %v", path, err)
			}
		}
	}
	t.Run("modified-driver", func(t *testing.T) {
		const changedDriver = "apfS"
		put(t, driver, changedDriver)
		files[driver] = []byte(changedDriver)
		assertRejected(t)
		put(t, driver, alpha8LegacyBootFiles[driverPath])
		delete(files, driver)
	})
	t.Run("removed-empty-directory", func(t *testing.T) {
		if err := os.Remove(emptyDir); err != nil {
			t.Fatal(err)
		}
		assertRejected(t)
		if _, err := os.Stat(emptyDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("rejected menu change restored the deleted directory: %v", err)
		}
		if err := os.Mkdir(emptyDir, 0o700); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("added-empty-directory", func(t *testing.T) {
		if err := os.Mkdir(addedDir, 0o700); err != nil {
			t.Fatal(err)
		}
		assertRejected(t)
		if entries, err := os.ReadDir(addedDir); err != nil || len(entries) != 0 {
			t.Fatalf("rejected menu change modified the added directory: %v, %v", entries, err)
		}
	})
}

func TestAlpha8OpenCoreSourceConsistency(t *testing.T) {
	w, root, _ := fixture(t)
	efi := filepath.Join(root, "source-efi")
	put(t, filepath.Join(efi, "EFI", "OC", "config.plist"), efiConfig)
	put(t, filepath.Join(efi, "EFI", "BOOT", "BOOTx64.efi"), "boot")
	put(t, filepath.Join(efi, "EFI", "OC", "OpenCore.efi"), "opencore")
	put(t, filepath.Join(efi, "EFI", "OC", "Kexts", "HaoExec.kext", "Contents", "Info.plist"), "hao")
	disk := filepath.Join(root, "disk.qcow2")
	put(t, disk, string(qcowFixture()))
	image := filepath.Join(root, "source-opencore.qcow2")
	imageBytes := qcowFixture()
	imageBytes[100] = 1
	put(t, image, string(imageBytes))
	for _, firmware := range []string{"OVMF_CODE.fd", "OVMF_VARS.fd"} {
		put(t, filepath.Join(root, firmware), "source firmware")
	}

	assertImageOnly := func(vm *goldengate.BuildResult, wantImage []byte) {
		t.Helper()
		if got, err := os.ReadFile(vm.OpenCorePath); err != nil || !bytes.Equal(got, wantImage) {
			t.Fatalf("unexpected image for %s: %v", vm.Name, err)
		}
		if _, err := os.Stat(filepath.Join(vm.Dir, ".reims-go-efi")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("saved EFI for %s: %v", vm.Name, err)
		}
		raw, err := os.ReadFile(filepath.Join(vm.Dir, ".reims-go-custom-opencore.json"))
		if err != nil || bytes.Contains(raw, []byte(`"showBootMenu"`)) || bytes.Contains(raw, []byte(`"efiConfigSHA256"`)) || bytes.Contains(raw, []byte(`"efiTreeSHA256"`)) {
			t.Fatalf("menu in metadata for %s: %s, %v", vm.Name, raw, err)
		}
		for _, item := range invoke(t, w, "status", nil).(statusResult).LockedVMs {
			if item.Name == vm.Name {
				if item.CanChangeBootMenu || item.ShowBootMenu != nil || item.OpenCoreTampered || !item.BackupReady {
					t.Fatalf("image-only VM status = %+v", item)
				}
				return
			}
		}
		t.Fatalf("status omitted %s", vm.Name)
	}
	op := startOperation(t, w, "import", map[string]interface{}{
		"name": "from-both", "diskPath": disk, "efiDir": efi, "openCorePath": image,
	})
	imported := waitOperation(t, w, op.OperationID, "done").Result
	if imported.EFIPath != "" || imported.ShowBootMenu != nil {
		t.Fatalf("dual-source import result = %+v", imported)
	}
	assertImageOnly(imported, qcowFixture())

	op = startOperation(t, w, "import", map[string]interface{}{"name": "replace-efi", "diskPath": disk, "efiDir": efi})
	imported = waitOperation(t, w, op.OperationID, "done").Result
	assertAlpha8BootMenu(t, imported, true, 7)
	assertFingerprint := func() {
		t.Helper()
		meta, err := (reimsenv.VM{Dir: imported.Dir}).LockMeta()
		if err != nil {
			t.Fatal(err)
		}
		assertAlpha8EFIFingerprint(t, imported.EFIPath, meta.EFITreeSHA256,
			"EFI/BOOT/BOOTx64.efi", "EFI/OC/OpenCore.efi", "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist")
	}
	assertFingerprint()
	invoke(t, w, "repair-opencore", map[string]interface{}{"name": imported.Name, "openCorePath": image})
	assertImageOnly(imported, imageBytes)
	invoke(t, w, "repair-opencore", map[string]interface{}{"name": imported.Name, "efiDir": efi})
	assertFingerprint()
	for _, item := range invoke(t, w, "status", nil).(statusResult).LockedVMs {
		if item.Name == imported.Name && item.CanChangeBootMenu && item.ShowBootMenu != nil && *item.ShowBootMenu {
			return
		}
	}
	t.Fatal("repairing with a matching EFI did not re-enable the boot menu")
}

func TestAlpha8OpenCoreUpdateRecovery(t *testing.T) {
	for _, command := range []string{"status", "launch-vm"} {
		t.Run(command, func(t *testing.T) {
			w, root, _ := fixture(t)
			const name = "interrupted"
			const image = "opencore.qcow2"
			const backup = ".reims-go-custom-opencore.backup.qcow2"
			const meta = ".reims-go-custom-opencore.json"
			const efi = ".reims-go-efi"
			const journal = ".reims-go-opencore-update.json"
			const stageName = ".goldengate-opencore-interrupted"
			dir := filepath.Join(root, name)
			stage := filepath.Join(dir, stageName)
			config := filepath.Join("EFI", "OC", "config.plist")
			put(t, filepath.Join(root, "config", "reims-ctl", "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", name, dir))
			put(t, filepath.Join(dir, "disk.qcow2"), string(qcowFixture()))
			oldBoot, newBoot := qcowFixture(), qcowFixture()
			newBoot[100] = 1
			oldSHA, newSHA := fmt.Sprintf("%x", sha256.Sum256(oldBoot)), fmt.Sprintf("%x", sha256.Sum256(newBoot))
			const metadata = `{"locked_opencore":true,"kind":"goldengate-26B131","reims_kexts_injected":true,"runtime_commit":"fixture","opencore_sha256":%q,"showBootMenu":%t}`
			put(t, filepath.Join(dir, meta), fmt.Sprintf(metadata, oldSHA, true))
			put(t, filepath.Join(dir, image), string(oldBoot))
			put(t, filepath.Join(stage, "previous-"+backup), string(oldBoot))
			put(t, filepath.Join(stage, "previous-"+efi, config), efiConfig)
			put(t, filepath.Join(dir, backup), string(newBoot))
			put(t, filepath.Join(dir, efi, config), strings.NewReplacer("<true/>", "<false/>", "<integer>7</integer>", "<integer>3</integer>").Replace(efiConfig))
			put(t, filepath.Join(stage, meta), fmt.Sprintf(metadata, newSHA, false))
			put(t, filepath.Join(stage, image), string(newBoot))
			put(t, filepath.Join(dir, journal), fmt.Sprintf(`{"schema":1,"stage":%q,"efiAction":"replace","previous":{%q:true,%q:true,%q:true,%q:true}}`, stageName, efi, backup, meta, image))

			if command == "status" {
				// Simulate the pause after moving old metadata aside and before publishing new metadata.
				if err := os.Rename(filepath.Join(dir, meta), filepath.Join(stage, "previous-"+meta)); err != nil {
					t.Fatal(err)
				}
				files := make(map[string][]byte)
				for _, path := range []string{image, backup, journal, filepath.Join(efi, config), filepath.Join(stageName, "previous-"+efi, config),
					filepath.Join(stageName, "previous-"+meta), filepath.Join(stageName, "previous-"+backup), filepath.Join(stageName, meta), filepath.Join(stageName, image)} {
					raw, err := os.ReadFile(filepath.Join(dir, path))
					if err != nil {
						t.Fatal(err)
					}
					files[path] = raw
				}
				list := invoke(t, w, command, nil).(statusResult).LockedVMs
				if len(list) != 1 || list[0].Name != name || list[0].ShowBootMenu != nil || list[0].CanChangeBootMenu || !list[0].BackupReady || !list[0].OpenCoreTampered {
					t.Fatalf("status before recovery = %+v", list)
				}
				for path, raw := range files {
					if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || !bytes.Equal(got, raw) {
						t.Fatalf("status changed %s: %v", path, err)
					}
				}
				for _, path := range []string{meta, ".reims-go-vm-operation.lock"} {
					if _, err := os.Stat(filepath.Join(dir, path)); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("status created %s: %v", path, err)
					}
				}
			}
			t.Setenv("GOLDENGATE_FAKE_OVERWRITE_OPENCORE", "1")
			invoke(t, w, "launch-vm", map[string]interface{}{"name": name})
			pid, err := os.ReadFile(filepath.Join(dir, "qemu.pid"))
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
			for _, file := range []string{image, backup} {
				if got, err := os.ReadFile(filepath.Join(dir, file)); err != nil || !bytes.Equal(got, newBoot) {
					t.Fatalf("recovered %s differs from staged image: %v", file, err)
				}
			}
			loaded, err := (reimsenv.VM{Dir: dir}).LockMeta()
			if err != nil || loaded.OpenCoreSHA256 != newSHA || loaded.ShowBootMenu == nil || *loaded.ShowBootMenu {
				t.Fatalf("recovered metadata = %+v, %v", loaded, err)
			}
			assertAlpha8Config(t, filepath.Join(dir, efi, config), false, 3)
			for _, file := range []string{stageName, journal} {
				if _, err := os.Stat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("recovery left %s: %v", file, err)
				}
			}
		})
	}
}

func TestAlpha8EFIDirectoryAlias(t *testing.T) {
	w, root, _ := fixture(t)
	original := filepath.Join(root, "source-efi")
	for path, contents := range alpha8LegacyBootFiles {
		put(t, filepath.Join(original, path), contents)
	}
	config := strings.Replace(efiConfig, "<key>APFS</key>", "<key>Drivers</key><array/><key>APFS</key>", 1)
	put(t, filepath.Join(original, "EFI", "OC", "config.plist"), config)
	linkDir := func(target, link string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("create EFI junction: %v: %s", err, out)
			}
		} else if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(root, "efi-alias")
	linkDir(original, alias)
	disk := filepath.Join(root, "disk.qcow2")
	put(t, disk, string(qcowFixture()))
	op := startOperation(t, w, "import", map[string]interface{}{"name": "linked", "diskPath": disk, "efiDir": alias})
	result := waitOperation(t, w, op.OperationID, "done").Result
	assertAlpha8BootMenu(t, result, true, 7)
	if repair := invoke(t, w, "repair-opencore", map[string]interface{}{"name": "linked", "efiDir": alias}).(reimsenv.RepairOpenCoreResult); !repair.OK || repair.ReimsKextsInjected {
		t.Fatalf("repair from EFI alias: %+v", repair)
	}
	saved := result.EFIPath
	savedTarget := filepath.Join(root, "saved-efi-target")
	if err := os.Rename(saved, savedTarget); err != nil {
		t.Fatal(err)
	}
	linkDir(savedTarget, saved)
	if change := invoke(t, w, "set-vm-boot-menu", map[string]interface{}{"name": "linked", "showBootMenu": false}).(reimsenv.BootMenuChange); !change.OK || change.ShowBootMenu {
		t.Fatalf("menu toggle from saved EFI alias: %+v", change)
	}
	assertAlpha8Config(t, filepath.Join(saved, "EFI", "OC", "config.plist"), false, 3)
	assertAlpha8Config(t, filepath.Join(savedTarget, "EFI", "OC", "config.plist"), true, 7)
	linkDir(filepath.Join(original, "EFI", "BOOT"), filepath.Join(original, "EFI", "OC", "linked-child"))
	if _, err := w.Invoke(t.Context(), "repair-opencore", fmt.Appendf(nil, `{"name":"linked","efiDir":%q}`, alias)); err == nil || !strings.Contains(err.Error(), "link or reparse point") {
		t.Fatalf("repair accepted an EFI child link: %v", err)
	}
}
