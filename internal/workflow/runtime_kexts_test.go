package workflow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func TestOfflineRuntimeKextWorkflow(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires the installed Windows runtime archives")
	}
	installed := `D:\Data\reims-go\runtimes\c3f4008`
	if _, err := os.Stat(installed); errors.Is(err, os.ErrNotExist) {
		t.Skip("local c3f4008 installation is absent")
	} else if err != nil {
		t.Fatal(err)
	}
	w, root, data := fixture(t)
	fake, err := reimsenv.Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "runtimes", "c3f4008")
	copyRuntimeFile := func(origin, path string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		in, err := os.Open(origin)
		if err != nil {
			return err
		}
		out, err := os.Create(path)
		if err != nil {
			return errors.Join(err, in.Close())
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close(), in.Close())
	}
	for _, name := range []string{
		"manifest.json", "bin/reims-ctl.exe", "bin/reims-util.exe", "qemu/bin/qemu-system-x86_64.exe",
		"qemu/bin/qemu-img.exe", "qemu/bin/reims-vgpu-compile.exe",
	} {
		if err := copyRuntimeFile(filepath.Join(installed, name), filepath.Join(parent, name)); err != nil {
			t.Fatal(err)
		}
	}
	child := filepath.Join(installed, "compat", "wire2")
	if err := filepath.WalkDir(child, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(installed, path)
		if err != nil {
			return err
		}
		return copyRuntimeFile(path, filepath.Join(parent, rel))
	}); err != nil {
		t.Fatal(err)
	}
	w.resolve = func(root string) (reimsenv.Runtime, error) {
		rt, err := reimsenv.Resolve(root)
		if err != nil {
			return rt, err
		}
		// Verify and extract the real executable, but direct VM tools to the existing
		// test harness. The test never executes installed runtime tools.
		ctl, qemuImg, util := rt.Ctl, rt.QemuImg, rt.Util
		rt.QEMU = fake.QEMU
		rt.Env = reimsenv.ApplyEnvChanges(os.Environ(), map[string]string{
			"REIMS_CTL_QEMU": rt.QEMU, "REIMS_CTL_CONFIG_DIR": rt.RegistryDir,
			"REIMS_CTL_DATA_DIR": rt.DataDir, "TEMP": rt.TempDir, "TMP": rt.TempDir,
		}, nil)
		rt.RunTool = func(ctx context.Context, env []string, dir, path string, args ...string) ([]byte, error) {
			switch path {
			case ctl:
				path = fake.Ctl
			case qemuImg:
				path = fake.QemuImg
			case util:
				return nil, errors.New("unexpected reims-util call in the offline workflow")
			}
			return (reimsenv.Runtime{Env: env}).Tool(ctx, dir, path, args...)
		}
		return rt, nil
	}
	selectRuntime := func(id string) {
		t.Helper()
		put(t, filepath.Join(root, "reims-go.json"), fmt.Sprintf(`{"active_runtime":%q}`, id))
	}
	selectRuntime("c3f4008")
	private := filepath.Join(data, "runtime-kexts")
	status := invoke(t, w, "status", nil).(statusResult)
	if !status.PrebuiltKextsReady || status.RuntimeCommit != "c3f4008" || status.PrebuiltKextsReason != "" {
		t.Fatalf("cold standard runtime status = %+v", status)
	}
	if _, err := os.Stat(private); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status published a private cache: %v", err)
	}

	// Stop the build just after its GPU preflight, before donor or input work.
	const buildValidated = "offline GPU preflight reached build validation"
	w.validateBuild = func(goldengate.BuildOptions) error { return errors.New(buildValidated) }
	build, err := invoke(t, w, "build", map[string]interface{}{"name": "offline-build", "donorName": "tahoe", "injectReimsGPU": true}).(OperationResult).Wait()
	if err == nil || !strings.Contains(build.Operation.ErrorDetail, buildValidated) {
		t.Fatalf("build preflight = %+v, %v", build, err)
	}

	const hao = `<dict><key>BundlePath</key><string>HaoExec.kext</string><key>Enabled</key><true/></dict>`
	config := strings.Replace(efiConfig, "<key>Add</key><array/>", "<key>Add</key><array>"+hao+"</array>", 1)
	config = strings.Replace(config, "<key>APFS</key>", "<key>Drivers</key><array/><key>APFS</key>", 1)
	input := filepath.Join(root, "inputs")
	disk := filepath.Join(input, "disk.qcow2")
	image := filepath.Join(input, "opencore.qcow2")
	put(t, disk, string(qcowFixture()))
	put(t, image, string(append(qcowFixture(), openCoreFATFixture(config)...)))
	put(t, filepath.Join(input, "OVMF_CODE.fd"), "code")
	put(t, filepath.Join(input, "OVMF_VARS.fd"), "vars")
	importResult, err := invoke(t, w, "import", map[string]interface{}{
		"name": "offline", "diskPath": disk, "openCorePath": image, "injectReimsGPU": true, "showBootMenu": true,
	}).(OperationResult).Wait()
	if err != nil {
		t.Fatalf("import = %+v, %v", importResult, err)
	}
	vm := importResult.Operation.Result
	names := []string{"Graft", "ReimsGraphics", "RgfxGate"}
	plistHashes := []string{
		"fa8533d5ec06430f3ede502e6f9e739e9c8c3f6b6909c46d854effe6028cbc7f",
		"ae0dafd3b6c36c24d1c92467d8203d76360eb6e4f6ad5c496167a21033b2c209",
		"7b78d915fab4d36e6cdb3f40aa2a6c1e7224f30158ee879af23451d2e6969992",
	}
	binaryHashes := map[string][]string{
		"c3f4008": {
			"04a1d44c0c80c20a71f3a662c46b56a1732b8134f095fb2ac57ec790f72baf72",
			"9b1f94b89952e73de49f6715431df0055a4c0987a356d3906198c4376fc21114",
			"f51f5e85bc7f76d8e2c52e90013f226689a49b871fdece62b241dcfdb9d57300",
		},
		"c3f4008-wire2": {
			"04a1d44c0c80c20a71f3a662c46b56a1732b8134f095fb2ac57ec790f72baf72",
			"d0277f202173dcecc35bce8aa2ec84cd9d53759a0fd34c26e913bcd65a191d50",
			"9801337a4a9b1cd60dc83eaac59f2a64637c123d178dbc63d8247476161810a4",
		},
	}
	assertVM := func(id string) {
		t.Helper()
		oc := filepath.Join(vm.EFIPath, "EFI", "OC")
		for i, name := range names {
			bundle := filepath.Join(oc, "Kexts", name+".kext", "Contents")
			for _, part := range []struct{ path, sum string }{
				{filepath.Join(bundle, "Info.plist"), plistHashes[i]},
				{filepath.Join(bundle, "MacOS", name), binaryHashes[id][i]},
			} {
				raw, err := os.ReadFile(part.path)
				if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != part.sum {
					t.Fatalf("%s has wrong bytes for %s: %v", part.path, id, err)
				}
			}
		}
		raw, err := os.ReadFile(filepath.Join(oc, "config.plist"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		previous := -1
		for _, name := range append([]string{"HaoExec"}, names...) {
			entry := "<string>" + name + ".kext</string>"
			position := strings.Index(text, entry)
			if position <= previous || strings.Count(text, entry) != 1 {
				t.Fatalf("incorrect Kernel.Add order for %s in %s", id, text)
			}
			previous = position
		}
		if strings.Count(text, "<key>MinKernel</key><string>20.0.0</string>") != 3 ||
			strings.Count(text, "<key>MaxKernel</key><string></string>") != 3 ||
			!strings.Contains(text, "GlobalConnect") || !strings.Contains(text, "apfs.efi") {
			t.Fatalf("unexpected kernel bounds or APFS after %s: %s", id, text)
		}
		haoPlist, err := os.ReadFile(filepath.Join(oc, "Kexts", "HaoExec.kext", "Contents", "Info.plist"))
		if err != nil || string(haoPlist) != "hao" {
			t.Fatalf("HaoExec contents after %s = %q, %v", id, haoPlist, err)
		}
		boot, err := os.ReadFile(vm.OpenCorePath)
		if err != nil {
			t.Fatal(err)
		}
		backup, err := os.ReadFile(filepath.Join(vm.Dir, ".reims-go-custom-opencore.backup.qcow2"))
		if err != nil || !bytes.Equal(boot, backup) {
			t.Fatalf("OpenCore backup after %s differs: %v", id, err)
		}
		meta, err := (reimsenv.VM{Dir: vm.Dir}).LockMeta()
		if err != nil || !meta.Injected || meta.RuntimeCommit != id || meta.OpenCoreSHA256 != fmt.Sprintf("%x", sha256.Sum256(boot)) ||
			meta.EFITreeSHA256 == "" || meta.ShowBootMenu == nil || !*meta.ShowBootMenu {
			t.Fatalf("metadata after %s = %+v, %v", id, meta, err)
		}
	}
	assertVM("c3f4008")

	for _, name := range []string{"OVMF_CODE.fd", "OVMF_VARS.fd"} {
		if err := os.Remove(filepath.Join(vm.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	assertSyncStatus := func(current, previous string) {
		t.Helper()
		status := invoke(t, w, "status", nil).(statusResult)
		if !status.PrebuiltKextsReady || status.RuntimeCommit != current || len(status.LockedVMs) != 1 ||
			status.LockedVMs[0].RuntimeCommit != previous || status.LockedVMs[0].GPUSyncNeeded != (current != previous) {
			t.Fatalf("switch status = %+v", status)
		}
	}
	selectRuntime("reims-vgpu/c3f4008-wire2")
	assertSyncStatus("c3f4008-wire2", "c3f4008")
	entries, err := os.ReadDir(filepath.Join(private, "v1"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "5272752161ca10beddccdb420fc4fd0e00ace800f2f2632fe77aaa217382da7d" {
		t.Fatalf("status published Wire 2 cache: %v, %v", entries, err)
	}
	repaired := invoke(t, w, "repair-opencore", map[string]interface{}{"name": "offline", "injectReimsGPU": true}).(reimsenv.RepairOpenCoreResult)
	if !repaired.BackupReady || repaired.RuntimeCommit != "c3f4008-wire2" {
		t.Fatalf("offline repair = %+v", repaired)
	}
	assertVM("c3f4008-wire2")
	for _, name := range []string{"OVMF_CODE.fd", "OVMF_VARS.fd"} {
		if _, err := os.Stat(filepath.Join(vm.Dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("offline repair touched %s: %v", name, err)
		}
	}
	selectRuntime("c3f4008")
	assertSyncStatus("c3f4008", "c3f4008-wire2")
	t.Setenv("GOLDENGATE_FAKE_COMMAND_RUNTIME", "c3f4008")
	reply := invoke(t, w, "launch-vm", map[string]interface{}{"name": "offline"})
	pidBytes, err := os.ReadFile(filepath.Join(vm.Dir, "qemu.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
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
	response, err := json.Marshal(reply)
	if err != nil || !bytes.Contains(response, []byte(`"gpuSynced":true`)) {
		t.Fatalf("launch did not sync the selected runtime: %s, %v", response, err)
	}
	assertVM("c3f4008")
}
