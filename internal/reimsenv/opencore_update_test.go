package reimsenv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const menuConfig = `<plist><dict><key>Misc</key><dict><key>Boot</key><dict><key>ShowPicker</key><true/><key>Timeout</key><integer>7</integer></dict>%s</dict></dict></plist>`

func TestConfigureOpenCoreBootMenuVault(t *testing.T) {
	for _, tc := range []struct{ name, vault, file, want string }{
		{"Basic", "Basic", "", `Vault="Basic"`},
		{"Secure", "Secure", "", `Vault="Secure"`},
		{"missing", "", "", "explicit Misc.Security.Vault=Optional"},
		{"vault.plist", "Optional", "vault.plist", "EFI/OC/vault.plist"},
		{"vault.sig", "Optional", "vault.sig", "EFI/OC/vault.sig"},
		{"Optional", "Optional", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			efi := t.TempDir()
			path := openCoreConfigPath(efi)
			security := "<key>Security</key><dict/>"
			if tc.vault != "" {
				security = "<key>Security</key><dict><key>Vault</key><string>" + tc.vault + "</string></dict>"
			}
			original := strings.Replace(menuConfig, "%s", security, 1)
			writeOpenCoreTestFile(t, path, original)
			if tc.file != "" {
				writeOpenCoreTestFile(t, filepath.Join(filepath.Dir(path), tc.file), "vault")
			}
			previous, timeout, err := configureOpenCoreBootMenu(efi, false)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("configure Vault=%s: %v", tc.vault, err)
				}
				if raw, err := os.ReadFile(path); err != nil || string(raw) != original {
					t.Fatalf("config changed: %s, %v", raw, err)
				}
				return
			}
			if err != nil || !previous || timeout != 3 {
				t.Fatalf("configure Vault=%s: previous=%v timeout=%d err=%v", tc.vault, previous, timeout, err)
			}
			if show, err := readOpenCoreBootMenu(efi); err != nil || show {
				t.Fatalf("boot menu = %v, %v", show, err)
			}
		})
	}
}

func TestOpenCoreUpdateRecoversWithMissingStagedMetadata(t *testing.T) {
	vm := VM{Dir: t.TempDir(), State: "stopped"}
	unlock, err := lockVMOperation(vm.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	stage, err := os.MkdirTemp(vm.Dir, openCoreStagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	oldConfig := strings.Replace(menuConfig, "%s", "", 1)
	const oldBoot = "previous OpenCore"
	writeOpenCoreTestFile(t, filepath.Join(vm.Dir, openCoreImage), oldBoot)
	writeOpenCoreTestFile(t, openCoreConfigPath(filepath.Join(vm.Dir, openCoreEFI)), oldConfig)
	meta := CustomOpenCoreMeta{Locked: true, Kind: "goldengate-26B131", ShowBootMenu: new(true)}
	if err := meta.stageOpenCoreBackup(t.Context(), filepath.Join(vm.Dir, openCoreImage), vm.Dir, ""); err != nil {
		t.Fatal(err)
	}
	oldHash := meta.OpenCoreSHA256
	newConfig := strings.Replace(oldConfig, "<true/>", "<false/>", 1)
	writeOpenCoreTestFile(t, openCoreConfigPath(filepath.Join(stage, "boot")), newConfig)
	writeOpenCoreTestFile(t, filepath.Join(stage, openCoreImage), "new OpenCore")
	meta.ShowBootMenu = new(false)
	if err := meta.stageOpenCoreBackup(t.Context(), filepath.Join(stage, openCoreImage), stage, filepath.Join(stage, "boot")); err != nil {
		t.Fatal(err)
	}
	update := openCoreUpdate{Schema: openCoreUpdateSchema, Stage: filepath.Base(stage), EFIAction: openCoreReplaceEFI, Previous: map[string]*bool{
		openCoreEFI: new(true), openCoreBackup: new(true), customOpenCoreFile: new(true), openCoreImage: new(true),
	}}
	if err := update.writeJournal(vm.Dir, stage); err != nil {
		t.Fatal(err)
	}
	if err := update.apply(update.moves(vm.Dir)[:2]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(stage, customOpenCoreFile)); err != nil {
		t.Fatal(err)
	}
	if err := vm.recoverOpenCoreUpdate(); err != nil {
		t.Fatal(err)
	}
	meta, err = vm.LockMeta()
	if err != nil || meta.OpenCoreSHA256 != oldHash || meta.ShowBootMenu == nil || !*meta.ShowBootMenu {
		t.Fatalf("recovered metadata = %+v, %v", meta, err)
	}
	for path, want := range map[string]string{
		filepath.Join(vm.Dir, openCoreImage):                   oldBoot,
		filepath.Join(vm.Dir, openCoreBackup):                  oldBoot,
		openCoreConfigPath(filepath.Join(vm.Dir, openCoreEFI)): oldConfig,
	} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("recovered %s = %s, %v", path, got, err)
		}
	}
	if exists(filepath.Join(vm.Dir, openCoreJournal)) || exists(stage) {
		t.Fatal("rollback left its journal or staging directory")
	}
}

func TestOpenCoreUpdatePreservesStageWithInvalidJournal(t *testing.T) {
	const stageName = openCoreStagePrefix + "interrupted"
	const validJournal = `{"schema":1,"stage":"` + stageName + `","efiAction":"replace","previous":{"` + openCoreEFI + `":true,"` + openCoreBackup + `":false,"` + customOpenCoreFile + `":false,"` + openCoreImage + `":false}}`
	for _, tc := range []struct{ name, journal, want string }{
		{"missing action", strings.Replace(validJournal, `"efiAction":"replace",`, "", 1), "efiAction"},
		{"missing schema", strings.Replace(validJournal, `"schema":1,`, "", 1), "schema"},
		{"missing stage", strings.Replace(validJournal, `"stage":"`+stageName+`",`, "", 1), "stage"},
		{"missing target record", strings.Replace(validJournal, `"`+openCoreImage+`":false`, `"other":false`, 1), openCoreImage},
		{"null target record", strings.Replace(validJournal, `"`+openCoreEFI+`":true`, `"`+openCoreEFI+`":null`, 1), openCoreEFI},
		{"malformed JSON", strings.TrimSuffix(validJournal, "}"), "journal"},
		{"keep with staged EFI", strings.Replace(validJournal, `"replace","previous":{"`+openCoreEFI+`":true,`, `"keep","previous":{`, 1), "staged EFI"},
		{"remove with staged EFI", strings.Replace(validJournal, `"replace"`, `"remove"`, 1), "staged EFI"},
		{"unexpected previous EFI", strings.Replace(validJournal, `"`+openCoreEFI+`":true`, `"`+openCoreEFI+`":false`, 1), "conflicting target and stage paths"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := VM{Dir: t.TempDir(), State: "stopped"}
			unlock, err := lockVMOperation(vm.Dir)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			stage := filepath.Join(vm.Dir, stageName)
			files := map[string]string{
				filepath.Join(vm.Dir, openCoreJournal):                            tc.journal,
				openCoreConfigPath(filepath.Join(stage, "previous-"+openCoreEFI)): "old EFI",
				openCoreConfigPath(filepath.Join(stage, "boot")):                  "new EFI",
				filepath.Join(stage, openCoreBackup):                              "new backup",
				filepath.Join(stage, customOpenCoreFile):                          "new metadata",
				filepath.Join(stage, openCoreImage):                               "new image",
			}
			for path, contents := range files {
				writeOpenCoreTestFile(t, path, contents)
			}
			if err := vm.recoverOpenCoreUpdate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("recover invalid journal: %v", err)
			}
			for path, want := range files {
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Fatalf("recovery changed %s: %q, %v", path, got, err)
				}
			}
			if exists(filepath.Join(vm.Dir, openCoreEFI)) || exists(filepath.Join(vm.Dir, openCoreImage)) {
				t.Fatal("recovery published an EFI or boot image")
			}
		})
	}
}

func TestLockedOpenCoreStatusWhileVMOperationLocked(t *testing.T) {
	vm := VM{Dir: t.TempDir(), State: "stopped"}
	writeOpenCoreTestFile(t, filepath.Join(vm.Dir, customOpenCoreFile), `{"locked_opencore":true,"kind":"goldengate-26B131"}`)
	writeOpenCoreTestFile(t, openCoreConfigPath(filepath.Join(vm.Dir, openCoreEFI)), strings.Replace(menuConfig, "%s", "", 1))
	check := func() {
		t.Helper()
		status, err := vm.LockedOpenCoreStatus(t.Context())
		if err != nil || !status.Meta.Locked || status.Tampered || !status.HasBootConfig || status.ShowBootMenu == nil || !*status.ShowBootMenu {
			t.Fatalf("locked OpenCore status = %+v, %v", status, err)
		}
	}
	check()
	if exists(filepath.Join(vm.Dir, vmOperationLock)) {
		t.Fatal("status created a VM lock file")
	}
	unlock, err := lockVMOperation(vm.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	check()
}

func TestLockedOpenCoreStatusUsesRecordedBootMenu(t *testing.T) {
	vm := VM{Dir: t.TempDir(), State: "stopped"}
	config := openCoreConfigPath(filepath.Join(vm.Dir, openCoreEFI))
	writeOpenCoreTestFile(t, filepath.Join(vm.Dir, customOpenCoreFile), `{"locked_opencore":true,"kind":"goldengate-26B131","showBootMenu":false}`)
	writeOpenCoreTestFile(t, config, strings.Replace(menuConfig, "%s", "", 1))
	check := func(configExists bool) {
		t.Helper()
		status, err := vm.LockedOpenCoreStatus(t.Context())
		if err != nil || status.HasBootConfig != configExists || status.ShowBootMenu == nil || *status.ShowBootMenu {
			t.Fatalf("locked OpenCore status = %+v, %v; config exists = %v", status, err, configExists)
		}
	}
	check(true)
	writeOpenCoreTestFile(t, config, "invalid plist")
	check(true)
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestLockedOpenCoreStatusAcrossCommit(t *testing.T) {
	vm := VM{Dir: t.TempDir(), State: "stopped"}
	stage := filepath.Join(vm.Dir, openCoreStagePrefix+"test")
	metadata := filepath.Join(vm.Dir, customOpenCoreFile)
	writeOpenCoreTestFile(t, metadata, `{"locked_opencore":true,"kind":"goldengate-26B131","showBootMenu":true}`)
	writeOpenCoreTestFile(t, filepath.Join(stage, customOpenCoreFile), `{"locked_opencore":true,"kind":"goldengate-26B131","showBootMenu":false}`)
	for _, name := range []string{openCoreImage, openCoreBackup} {
		writeOpenCoreTestFile(t, filepath.Join(stage, name), "new OpenCore")
	}
	update := openCoreUpdate{Schema: openCoreUpdateSchema, Stage: filepath.Base(stage), EFIAction: openCoreKeepEFI, Previous: map[string]*bool{
		openCoreBackup: new(false), customOpenCoreFile: new(true), openCoreImage: new(false),
	}}
	reads := 0
	status, err := vm.lockedOpenCoreStatus(t.Context(), func() (CustomOpenCoreMeta, error) {
		reads++
		if reads != 1 {
			return vm.LockMeta()
		}
		if err := update.writeJournal(vm.Dir, stage); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(metadata, filepath.Join(stage, "previous-"+customOpenCoreFile)); err != nil {
			t.Fatal(err)
		}
		meta, err := vm.LockMeta()
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("first metadata read = %v", err)
		}
		if _, err := update.finish(vm.Dir); err != nil {
			t.Fatal(err)
		}
		return meta, err
	})
	if err != nil || reads != 2 || !status.Meta.IsGoldenGate() || !status.BackupReady || status.Tampered || status.ShowBootMenu == nil || *status.ShowBootMenu {
		t.Fatalf("status after commit = %+v, %v (%d metadata reads)", status, err, reads)
	}
}

func TestOpenCoreUpdatePublishesWhileStatusReadsImage(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows file sharing semantics")
	}
	dir := t.TempDir()
	stage := filepath.Join(dir, openCoreStagePrefix+"test")
	image := filepath.Join(dir, openCoreImage)
	writeOpenCoreTestFile(t, image, "old OpenCore")
	writeOpenCoreTestFile(t, filepath.Join(stage, openCoreImage), "new OpenCore")
	writeOpenCoreTestFile(t, filepath.Join(stage, openCoreBackup), "new OpenCore")
	writeOpenCoreTestFile(t, filepath.Join(stage, customOpenCoreFile), `{"locked_opencore":true}`)
	writeOpenCoreTestFile(t, openCoreConfigPath(filepath.Join(stage, "boot")), strings.Replace(menuConfig, "%s", "", 1))
	reader, err := openSharedRead(image)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := publishOpenCoreRepair(t.Context(), dir, stage, openCoreReplaceEFI); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(image); err != nil || string(raw) != "new OpenCore" {
		t.Fatalf("published OpenCore = %q, %v", raw, err)
	}
	if raw, err := io.ReadAll(reader); err != nil || string(raw) != "old OpenCore" {
		t.Fatalf("OpenCore through old handle = %q, %v", raw, err)
	}
	if exists(filepath.Join(dir, openCoreJournal)) {
		t.Fatal("publication left its journal")
	}
}

func TestOpenCoreUpdateWaitsForSharedEFIConfig(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows directory rename semantics")
	}
	dir := t.TempDir()
	stage := filepath.Join(dir, openCoreStagePrefix+"test")
	efi := filepath.Join(dir, openCoreEFI)
	config := openCoreConfigPath(efi)
	journal := filepath.Join(dir, openCoreJournal)
	writeOpenCoreTestFile(t, config, "old config")
	writeOpenCoreTestFile(t, openCoreConfigPath(filepath.Join(stage, "boot")), "new config")
	writeOpenCoreTestFile(t, filepath.Join(stage, openCoreImage), "new OpenCore")
	writeOpenCoreTestFile(t, filepath.Join(stage, openCoreBackup), "new OpenCore")
	writeOpenCoreTestFile(t, filepath.Join(stage, customOpenCoreFile), `{"locked_opencore":true}`)
	reader, err := openSharedRead(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(efi, filepath.Join(stage, "previous-"+openCoreEFI)); !errors.Is(err, os.ErrPermission) {
		reader.Close()
		t.Fatalf("rename with the config open = %v; want access denied", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- publishOpenCoreRepair(t.Context(), dir, stage, openCoreReplaceEFI)
	}()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !exists(journal) {
		select {
		case err := <-done:
			reader.Close()
			t.Fatalf("publication completed with config open: %v", err)
		case <-timer.C:
			reader.Close()
			t.Fatalf("publication did not create its journal: %v", <-done)
		case <-ticker.C:
		}
	}
	select {
	case err := <-done:
		reader.Close()
		t.Fatalf("publication completed with config open: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	closeErr := reader.Close()
	if err := errors.Join(closeErr, <-done); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		config: "new config", filepath.Join(dir, openCoreImage): "new OpenCore", filepath.Join(dir, openCoreBackup): "new OpenCore",
		filepath.Join(dir, customOpenCoreFile): `{"locked_opencore":true}`,
	} {
		if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
			t.Fatalf("published %s = %q, %v; want %q", path, raw, err, want)
		}
	}
	if exists(journal) {
		t.Fatal("publication left its journal")
	}
}

func TestBootMenuCleanupAfterCommit(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows file sharing semantics")
	}
	dir := t.TempDir()
	stage := filepath.Join(dir, openCoreStagePrefix+"test")
	locked := filepath.Join(stage, "locked")
	writeOpenCoreTestFile(t, locked, "")
	file, err := os.Open(locked)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := cleanOpenCoreStage(dir, stage, nil); err != nil || !exists(locked) {
		t.Fatalf("cleanup after commit = %v, locked file remains: %v", err, exists(locked))
	}
	opErr := errors.New("boot menu change failed before commit")
	if err := cleanOpenCoreStage(dir, stage, opErr); !errors.Is(err, opErr) || !strings.Contains(err.Error(), locked) {
		t.Fatalf("cleanup after failed operation = %v", err)
	}
}

func writeOpenCoreTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRepairOpenCoreWithoutFirmware(t *testing.T) {
	root := t.TempDir()
	vm := VMDetail{VM: VM{Name: "existing", Dir: root, State: "stopped"}}
	efi := filepath.Join(root, "custom-efi")
	for name, raw := range map[string]string{
		"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "loader",
		"EFI/OC/config.plist": fmt.Sprintf(menuConfig, ""),
	} {
		writeRuntimeTestFile(t, filepath.Join(efi, name), []byte(raw))
	}
	qcow := make([]byte, 512)
	copy(qcow, "QFI\xfb\x00\x00\x00\x03")
	rt := Runtime{Util: "reims-util", QemuImg: "qemu-img"}
	rt.RunTool = func(_ context.Context, _ []string, _, tool string, args ...string) ([]byte, error) {
		if tool != rt.QemuImg {
			t.Errorf("repair invoked %s %v", tool, args)
			return nil, errors.New("unexpected tool")
		}
		switch args[0] {
		case "info":
			return []byte(`{"format":"raw","virtual-size":512}`), nil
		case "convert":
			output := make([]byte, 512)
			if args[len(args)-3] != "raw" {
				output = qcow
			}
			return nil, os.WriteFile(args[len(args)-1], output, 0o600)
		default:
			return nil, fmt.Errorf("unexpected qemu-img arguments %v", args)
		}
	}
	meta := CustomOpenCoreMeta{Locked: true}
	if err := rt.repairOpenCore(t.Context(), vm, &meta, "", efi, false, nil); err != nil {
		t.Fatal(err)
	}
	if meta.OpenCoreSHA256 != testDigest(qcow) || meta.ShowBootMenu == nil || !*meta.ShowBootMenu {
		t.Fatalf("repair metadata = %+v", meta)
	}
	for _, file := range firmwareFiles {
		if _, err := os.Stat(filepath.Join(root, file)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("repair touched %s: %v", file, err)
		}
	}
}
