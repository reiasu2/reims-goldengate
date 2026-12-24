package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

func TestCacheAcrossTargets(t *testing.T) {
	w, _, data := fixture(t)
	cache := filepath.Join(data, "cache")
	for _, name := range []string{"UniversalMac_27.2.1_26B131_Restore.ipsw", "UniversalMac_27.3_26C62_Restore.ipsw"} {
		put(t, filepath.Join(cache, name), "pinned")
	}
	external := filepath.Join(cache, "my-backup.ipsw")
	put(t, external, "preserve")
	summary, err := w.cacheStatus(nil)
	if err != nil || summary.Buckets[0].FileCount != 2 || summary.TotalBytes != 12 {
		t.Fatalf("combined cache = %+v, %v", summary, err)
	}
	cleared, err := w.clearCache(t.Context(), []string{"downloads"})
	if err != nil || cleared.RemovedCount != 2 || cleared.FreedBytes != 12 || cleared.CacheSummary.TotalBytes != 0 {
		t.Fatalf("clear both restore images = %+v, %v", cleared, err)
	}
	if raw, err := os.ReadFile(external); err != nil || string(raw) != "preserve" {
		t.Fatalf("unmanaged IPSW = %s, %v", raw, err)
	}
}

func TestAlpha6Cache(t *testing.T) {
	w, _, data := fixture(t)
	outside := t.TempDir()
	cache := filepath.Join(data, "cache")
	download := filepath.Join(cache, goldengate.PatcherSupportPkgFilename)
	part := filepath.Join(cache, "interrupted.part")
	generated := filepath.Join(cache, "generated-source-inputs")
	stale := filepath.Join(data, "goldengate-abandoned")
	put(t, filepath.Join(stale, goldengate.WorkspaceMarker), "")
	protected := []string{
		filepath.Join(cache, "local.ipsw"),
		filepath.Join(cache, "Kernel_Debug_Kit_26.7.3_build_25G342.dmg"),
		filepath.Join(cache, "source-inputs", goldengate.PatcherSupportPkgFilename),
		filepath.Join(data, "vms", "guest", "disk.qcow2"),
		filepath.Join(data, "goldengate-registered", "vm.toml"),
		filepath.Join(outside, "external.ipsw"),
		filepath.Join(outside, "Kernel_Debug_Kit_26.7.3_build_25G342.dmg"),
	}
	for _, file := range protected {
		put(t, file, "preserve")
	}
	for file, content := range map[string]string{
		download: "abc", part: "12", filepath.Join(generated, "group", "asset"): "1234",
		filepath.Join(stale, "disk.qcow2"): "12345",
	} {
		put(t, file, content)
	}
	summary := invoke(t, w, "status", nil).(statusResult).CacheSummary
	if summary.TotalBytes != 14 || summary.ActiveOperation || len(summary.Buckets) != 4 ||
		!slices.Equal(summary.Buckets[2].Items, []string{generated}) ||
		!slices.Equal(summary.Buckets[3].Items, []string{stale}) {
		t.Fatalf("cache summary = %+v", summary)
	}
	for _, req := range []string{`{}`, `{"scopes":[]}`, `{"scopes":["all","../vms"]}`,
		`{"scopes":""}`, `{"scopes":"downloads,../vms"}`, `{"scopes":"downloads,"}`, `{"scopes":3}`} {
		_, err := w.Invoke(t.Context(), "clear-cache", json.RawMessage(req))
		if rpc, ok := errors.AsType[*sidecar.RPCError](err); !ok || rpc.Code != -32602 {
			t.Fatalf("%s: %v", req, err)
		}
	}
	store, err := newOperationStore(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writer, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	summary, err = w.cacheStatus([]string{})
	if err != nil || !summary.ActiveOperation {
		t.Fatalf("writer must be visible in status: %+v, %v", summary, err)
	}
	if _, err := w.clearCache(t.Context(), []string{"all"}); !errors.Is(err, errWriterBusy) {
		t.Fatalf("clear during external operation: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"running", "canceling"} {
		w.active = &operation{record: operationRecord{operationState: operationState{Status: status}}}
		if _, err := w.clearCache(t.Context(), []string{"all"}); !errors.Is(err, errWriterBusy) {
			t.Fatalf("clear while %s: %v", status, err)
		}
	}
	w.active = nil
	raw, err := w.Invoke(t.Context(), "clear-cache", json.RawMessage(`{"scopes":["partial","partial"],"dataRoot":"elsewhere"}`))
	if got, ok := raw.(clearCacheResult); err != nil || !ok || !got.OK || got.FreedBytes != 2 ||
		got.RemovedCount != 1 || got.Removed[0] != part || got.CacheSummary.TotalBytes != 12 {
		t.Fatalf("clear partial = %+v, %v", raw, err)
	}
	raw, err = w.Invoke(t.Context(), "clear-cache", json.RawMessage(`{"scopes":"downloads"}`))
	if got, ok := raw.(clearCacheResult); err != nil || !ok || got.FreedBytes != 3 ||
		!slices.Equal(got.Removed, []string{download}) || got.CacheSummary.TotalBytes != 9 {
		t.Fatalf("clear downloads = %+v, %v", raw, err)
	}
	for _, file := range protected {
		if raw, err := os.ReadFile(file); err != nil || string(raw) != "preserve" {
			t.Fatalf("protected file %s after downloads = %q, %v", file, raw, err)
		}
	}
	put(t, part, "12")
	raw, err = w.Invoke(t.Context(), "clear-cache", json.RawMessage(`{"scopes":"downloads, partial"}`))
	if got, ok := raw.(clearCacheResult); err != nil || !ok || got.FreedBytes != 2 ||
		!slices.Equal(got.Removed, []string{part}) {
		t.Fatalf("clear downloads and partial = %+v, %v", raw, err)
	}
	raw, err = w.Invoke(t.Context(), "clear-cache", json.RawMessage(`{"scopes":"all"}`))
	if got, ok := raw.(clearCacheResult); err != nil || !ok || got.FreedBytes != 9 ||
		!slices.Equal(got.Removed, []string{generated, stale}) || got.CacheSummary.TotalBytes != 0 {
		t.Fatalf("clear all = %+v, %v", raw, err)
	}
	for _, file := range protected {
		if raw, err := os.ReadFile(file); err != nil || string(raw) != "preserve" {
			t.Fatalf("protected file %s = %q, %v", file, raw, err)
		}
	}
}

func TestAlpha6GeneratedCacheProtectsVMs(t *testing.T) {
	for _, tc := range []struct {
		name                                            string
		registered, config, ancestor, extended, unknown bool
	}{
		{name: "registered VM", registered: true, config: true},
		{name: "registry only", registered: true},
		{name: "nested config only", config: true},
		{name: "registered ancestor", registered: true, ancestor: true},
		{name: "registered extended ancestor", registered: true, ancestor: true, extended: true},
		{name: "unreadable registry", unknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.extended && runtime.GOOS != "windows" {
				t.Skip("Windows extended-length path prefix test")
			}
			w, _, data := fixture(t)
			cache := filepath.Join(data, "cache")
			generated := filepath.Join(cache, "generated-source-inputs")
			vmDir := filepath.Join(generated, "MyVM")
			keep := map[string]string{
				filepath.Join(generated, "group", "asset"): "cached asset",
				filepath.Join(vmDir, "disk.qcow2"):         "VM disk",
			}
			if tc.config {
				keep[filepath.Join(vmDir, "vm.toml")] = "name = \"MyVM\"\n"
			}
			for file, content := range keep {
				put(t, file, content)
			}
			if tc.registered {
				rt, _, err := w.runtime("")
				if err != nil {
					t.Fatal(err)
				}
				registeredDir := vmDir
				if tc.ancestor {
					registeredDir = cache
				}
				if tc.extended {
					if abs, err := filepath.Abs(registeredDir); err == nil {
						registeredDir = `\\?\` + abs
					}
				}
				put(t, filepath.Join(rt.RegistryDir, "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "MyVM", registeredDir))
			}
			if tc.unknown {
				t.Setenv("GOLDENGATE_FAKE_LIST_ERROR", "cannot read registry")
			}
			download := filepath.Join(cache, goldengate.PatcherSupportPkgFilename)
			part := filepath.Join(cache, "interrupted.part")
			put(t, download, "asset")
			put(t, part, "partial")
			checkGeneratedBucket := func(summary goldengate.CacheSummary) {
				t.Helper()
				if bucket := summary.Buckets[2]; bucket.Bytes != 0 || bucket.FileCount != 0 || len(bucket.Items) != 0 {
					t.Fatalf("generated bucket = %+v", bucket)
				}
			}
			checkGeneratedBucket(invoke(t, w, "status", nil).(statusResult).CacheSummary)
			for _, scope := range []string{"generated", "all"} {
				got := invoke(t, w, "clear-cache", map[string]interface{}{"scopes": scope}).(clearCacheResult)
				if scope == "generated" && (got.RemovedCount != 0 || got.FreedBytes != 0) ||
					scope == "all" && (!slices.Equal(got.Removed, []string{download, part}) || got.FreedBytes != 12) {
					t.Fatalf("clear %s = %+v", scope, got)
				}
				checkGeneratedBucket(got.CacheSummary)
				for file, content := range keep {
					if raw, err := os.ReadFile(file); err != nil || string(raw) != content {
						t.Fatalf("protected file %s after %s = %q, %v", file, scope, raw, err)
					}
				}
			}
		})
	}
}

func TestAlpha6StaleWorkspaceProtectsVMs(t *testing.T) {
	w, _, data := fixture(t)
	project := filepath.Join(data, "goldengate-project")
	registered := filepath.Join(data, "goldengate-registered")
	unregistered := filepath.Join(data, "goldengate-unregistered")
	vmDir := filepath.Join(project, "vms", "MyVM")
	keep := map[string]string{
		filepath.Join(project, goldengate.WorkspaceMarker):                        "",
		filepath.Join(vmDir, "vm.toml"):                                           "preserve",
		filepath.Join(registered, goldengate.WorkspaceMarker):                     "",
		filepath.Join(registered, "nested", "disk.qcow2"):                         "preserve",
		filepath.Join(unregistered, goldengate.WorkspaceMarker):                   "",
		filepath.Join(unregistered, "EFI.tar.gz"):                                 "preserve",
		filepath.Join(unregistered, "nested", "vm.toml"):                          "preserve",
		filepath.Join(data, "goldengate-user-directory", "notes.txt"):             "preserve",
		filepath.Join(data, "goldengate-user-donor", "donor", "disk.qcow2"):       "disk",
		filepath.Join(data, "goldengate-user-archive", "EFI.tar.gz"):              "archive",
		filepath.Join(data, "goldengate-user-marker", goldengate.WorkspaceMarker): "not a Golden Gate marker",
	}
	for file, content := range keep {
		put(t, file, content)
	}
	rt, _, err := w.runtime("")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(rt.RegistryDir, "vms.toml"), fmt.Sprintf(
		"[[vm]]\nname = %q\ndir = %q\n[[vm]]\nname = %q\ndir = %q\n",
		"MyVM", vmDir, "RegistryOnly", filepath.Join(registered, "nested"),
	))
	for _, scope := range []string{"staleWorkspaces", "all"} {
		workspace := filepath.Join(data, "goldengate-abandoned")
		put(t, filepath.Join(workspace, goldengate.WorkspaceMarker), "")
		if scope == "staleWorkspaces" {
			put(t, filepath.Join(workspace, "donor", "disk.qcow2"), "disk")
		} else {
			put(t, filepath.Join(workspace, "EFI.tar.gz"), "archive")
		}
		status := invoke(t, w, "status", nil).(statusResult)
		if got := status.CacheSummary.Buckets[3].Items; !slices.Equal(got, []string{workspace}) {
			t.Fatalf("stale workspaces = %v", got)
		}
		got := invoke(t, w, "clear-cache", map[string]interface{}{"scopes": scope}).(clearCacheResult)
		if !slices.Equal(got.Removed, []string{workspace}) || len(got.CacheSummary.Buckets[3].Items) != 0 {
			t.Fatalf("clear %s = %+v", scope, got)
		}
		if _, err := os.Stat(workspace); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("workspace after %s = %v", scope, err)
		}
		for file, content := range keep {
			if raw, err := os.ReadFile(file); err != nil || string(raw) != content {
				t.Fatalf("protected file %s after %s = %q, %v", file, scope, raw, err)
			}
		}
	}
	stale := filepath.Join(data, "goldengate-unknown")
	put(t, filepath.Join(stale, goldengate.WorkspaceMarker), "")
	put(t, filepath.Join(rt.RegistryDir, "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "Ancestor", data))
	result := invoke(t, w, "clear-cache", map[string]interface{}{"scopes": "staleWorkspaces"}).(clearCacheResult)
	if result.RemovedCount != 0 || len(result.CacheSummary.Buckets[3].Items) != 0 {
		t.Fatalf("clear inside a registered VM = %+v", result)
	}
	t.Setenv("GOLDENGATE_FAKE_LIST_ERROR", "cannot read registry")
	part := filepath.Join(data, "cache", "interrupted.part")
	put(t, part, "partial")
	status := invoke(t, w, "status", nil).(statusResult)
	if len(status.CacheSummary.Buckets[3].Items) != 0 {
		t.Fatalf("stale workspaces with unreadable registry = %+v", status.CacheSummary)
	}
	got := invoke(t, w, "clear-cache", map[string]interface{}{"scopes": "all"}).(clearCacheResult)
	if !slices.Equal(got.Removed, []string{part}) {
		t.Fatalf("clear with unreadable registry = %+v", got)
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatalf("workspace with unreadable registry = %v", err)
	}
}

func TestAlpha6CacheDoesNotTraverseLinks(t *testing.T) {
	linkDir := func(target, link string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				"$ErrorActionPreference = 'Stop'; New-Item -ItemType Junction -Path $env:GG_LINK -Target $env:GG_TARGET | Out-Null")
			cmd.Env = append(os.Environ(), "GG_LINK="+link, "GG_TARGET="+target)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("create cache test junction: %v: %s", err, out)
			}
		} else if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	w, _, data := fixture(t)
	outside := t.TempDir()
	cache := filepath.Join(data, "cache")
	external := filepath.Join(outside, goldengate.PatcherSupportPkgFilename)
	put(t, external, "preserve")
	linkDir(outside, cache)
	if result, err := w.clearCache(t.Context(), []string{"all"}); err != nil || result.RemovedCount != 0 {
		t.Fatalf("linked cache = %+v, %v", result, err)
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(data, "goldengate-stale")
	for _, dir := range []string{cache, stale} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(stale, goldengate.WorkspaceMarker), "")
	linkDir(outside, filepath.Join(stale, "nested-link"))
	topLinks := []string{filepath.Join(data, "goldengate-linked"), filepath.Join(cache, "generated-source-inputs")}
	fileLinks := []string{filepath.Join(cache, "linked.part"), filepath.Join(cache, goldengate.PatcherSupportPkgFilename)}
	for _, link := range topLinks {
		linkDir(outside, link)
	}
	for _, link := range fileLinks {
		if runtime.GOOS == "windows" {
			linkDir(outside, link)
		} else if err := os.Symlink(external, link); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := w.clearCache(t.Context(), []string{"all"}); err != nil || result.RemovedCount != 1 || result.FreedBytes != 0 {
		t.Fatalf("cache links = %+v, %v", result, err)
	}
	if raw, err := os.ReadFile(external); err != nil || string(raw) != "preserve" {
		t.Fatalf("external file = %q, %v", raw, err)
	}
	for _, link := range append(topLinks, fileLinks...) {
		if _, err := os.Readlink(link); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAlpha6DiskController(t *testing.T) {
	w, root, _ := fixture(t)
	vmDir := filepath.Join(root, "vms", "disk-test")
	put(t, filepath.Join(vmDir, "vm.toml"), "")
	put(t, filepath.Join(vmDir, ".reims-go-custom-opencore.json"), `{"locked_opencore":true}`)
	rt, _, err := w.runtime("")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(rt.RegistryDir, "vms.toml"), fmt.Sprintf("[[vm]]\nname = %q\ndir = %q\n", "disk-test", vmDir))
	invoke := func(name, controller string) (interface{}, error) {
		raw, err := json.Marshal(map[string]string{"name": name, "diskController": controller})
		if err != nil {
			t.Fatal(err)
		}
		return w.Invoke(t.Context(), "set-vm-disk-controller", raw)
	}
	checkEligibility := func(suspended, canChange bool) {
		t.Helper()
		raw, err := w.Invoke(t.Context(), "status", nil)
		if err != nil {
			t.Fatal(err)
		}
		list := raw.(statusResult).LockedVMs
		if len(list) != 1 || list[0].State != "stopped" ||
			list[0].Suspended != suspended || list[0].CanChangeDiskController != canChange {
			t.Fatalf("locked VM eligibility = %+v", list)
		}
	}
	for _, tc := range []struct{ name, controller, env, value, want string }{
		{"../bad", "nvme", "", "", "invalid VM name"},
		{"missing", "nvme", "", "", "not registered"},
		{"disk-test", "", "", "", "invalid diskController"},
		{"disk-test", "scsi", "", "", "invalid diskController"},
		{"disk-test", "nvme", "GOLDENGATE_FAKE_RUNNING", "disk-test", "stop the VM"},
		{"disk-test", "nvme", "GOLDENGATE_FAKE_PID_VM", "disk-test", "stop the VM"},
		{"disk-test", "nvme", "GOLDENGATE_FAKE_SET_ERROR", "runtime refused setting", "runtime refused setting"},
	} {
		t.Run(tc.want+"/"+tc.controller+tc.env, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv(tc.env, tc.value)
			}
			if _, err := invoke(tc.name, tc.controller); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("set = %v", err)
			}
			if tc.env == "GOLDENGATE_FAKE_PID_VM" {
				checkEligibility(false, false)
			}
		})
	}
	for _, marker := range []string{"suspend.vmstate", "suspend.json"} {
		suspend := filepath.Join(vmDir, marker)
		put(t, suspend, "{}")
		checkEligibility(true, false)
		if _, err := invoke("disk-test", "nvme"); err == nil || !strings.Contains(err.Error(), "suspend") {
			t.Fatalf("set suspended VM (%s) = %v", marker, err)
		}
		if err := os.Remove(suspend); err != nil {
			t.Fatal(err)
		}
	}
	checkEligibility(false, true)
	for _, requested := range []struct{ next, previous string }{{"nvme", "ahci"}, {"virtio", "nvme"}, {"ahci", "virtio"}} {
		raw, err := invoke("disk-test", requested.next)
		if got, ok := raw.(reimsenv.DiskControllerChange); err != nil || !ok || !got.OK || got.Name != "disk-test" ||
			got.DiskController != requested.next || got.PreviousDiskController != requested.previous {
			t.Fatalf("set returned %+v, %v", raw, err)
		}
	}
}

func TestAlpha6ProgressPersistsTerminalTimings(t *testing.T) {
	for _, scenario := range []string{"done", "error", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			data := workflowTestDir(t)
			w := New(func() string { return data })
			store, err := newOperationStore(data)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(store.dir, 0o755); err != nil {
				t.Fatal(err)
			}
			op, _, err := beginOperation(t.Context(), store, "test-stages", "build", hardwareArgs{Name: "target"})
			if err != nil {
				t.Fatal(err)
			}
			defer op.stopWatching()
			op.record.StartedAt = op.record.StartedAt.Add(-9 * time.Second)
			op.stepStartedAt = op.record.StartedAt
			w.progress(op, goldengate.StepPrepare, 28, "Starting donor")
			var donor donorProgress
			logs := &sshDiagnostics{dst: io.Discard, onLine: func(line string) {
				if stage, ok := donor.logStage(line); ok {
					w.updateProgress(op, stage.step, stage.percent, "", stage.label)
				}
			}}
			_, _ = logs.Write([]byte("GG_STEP tools\r\nSTEP layout\n"))
			op.record.UpdatedAt = time.Now().Add(time.Minute)
			_, _ = logs.Write([]byte("STEP golden-"))
			_, _ = logs.Write([]byte("system\nSTEP layout\nunknown diagnostic\n"))
			snapshot, err := store.read(op.id)
			if err != nil || snapshot.Progress != 52 || snapshot.Substep != "Partitioning and formatting the target disk" {
				t.Fatalf("throttled snapshot = %+v, %v", snapshot, err)
			}
			live, _ := op.snapshot()
			if live.Progress != 54 || live.Substep != "Writing the macOS System volume" {
				t.Fatalf("live progress = %+v", live)
			}
			var result goldengate.BuildResult
			workerErr := errors.New("assembly failed")
			switch scenario {
			case "done":
				result.Name, workerErr = "target", nil
			case "canceled":
				if _, err := op.requestStop(workerErr); err != nil {
					t.Fatal(err)
				}
			}
			if err := op.finishLocked(result, workerErr); err != nil {
				t.Fatal(err)
			}
			final, err := store.read(op.id)
			if err != nil || final.Status != scenario || final.ElapsedSeconds < 9 || len(final.Timings) != 3 ||
				final.Timings[0].DurationSeconds < 9 || final.Timings[2].Step != goldengate.StepAssemble {
				t.Fatalf("terminal snapshot = %+v, %v", final, err)
			}
			if scenario != "done" && final.Substep != live.Substep {
				t.Fatalf("terminal substep = %q, want %q", final.Substep, live.Substep)
			}
		})
	}
}

func TestAlpha6ColdDonorProgress(t *testing.T) {
	data := t.TempDir()
	w := New(func() string { return data })
	store, err := newOperationStore(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	op, _, err := beginOperation(t.Context(), store, "test-cold-donor", "build", hardwareArgs{Name: "target"})
	if err != nil {
		t.Fatal(err)
	}
	defer op.stopWatching()
	var donor donorProgress
	logs := &sshDiagnostics{dst: io.Discard, onLine: func(line string) {
		if stage, ok := donor.logStage(line); ok {
			w.updateProgress(op, stage.step, stage.percent, "", stage.label)
		}
	}}
	for _, phase := range []struct {
		log           string
		bridgePercent int
		want          int
		substep       string
	}{
		{log: "GG_STEP tools", want: 35, substep: "Building and checking donor tools"},
		{log: "GG_STEP firmlink", want: 36, substep: "Testing APFS firmlinks"},
		{log: "GG_STEP bootstrap-inputs", bridgePercent: 25, want: 37, substep: "Preparing bootstrap system and KDK inputs"},
		{log: "GOLDENGATE_STAGE=bootstrap-make\nmake golden_gate_userspace, darwin27_kernel", want: 38, substep: "Preparing macOS 27 userspace"},
		{log: "GOLDENGATE_STAGE=bootstrap-kc", bridgePercent: 40, want: 39, substep: "Linking the bootstrap BootKC"},
		{bridgePercent: 50, want: 40, substep: "Extracting Intel KDK donors"},
		{bridgePercent: 60, want: 42, substep: "Completing the 26B131 kernel profile"},
		{bridgePercent: 70, want: 44, substep: "Compiling and verifying IntelCommpage"},
		{bridgePercent: 80, want: 46, substep: "Building repairs and independently verifying the reference binding"},
		{bridgePercent: 90, want: 48, substep: "Validating and staging the generated kernel repair group"},
		{log: "GOLDENGATE_STAGE=final-make\nmake golden_gate_userspace, darwin27_kernel, tahoe_boot_donors", want: 49, substep: "Producing and verifying frozen inputs"},
		{log: "GOLDENGATE_STAGE=stage-kit", want: 50, substep: "Staging and validating the Golden Gate kit"},
		{log: "GOLDENGATE_STAGE=assemble", want: 51, substep: "Assembling the target disk"},
		{log: "STEP layout", want: 52, substep: "Partitioning and formatting the target disk"},
	} {
		before, _ := op.snapshot()
		if phase.log != "" {
			_, _ = logs.Write([]byte(phase.log + "\n"))
		}
		if phase.bridgePercent != 0 {
			w.donorBridgeProgress(op, goldengate.ProgressEvent{
				Step: goldengate.StepPrepare, Percent: phase.bridgePercent, Message: phase.substep,
			})
		}
		got, err := op.snapshot()
		if err != nil || got.Progress <= before.Progress || got.Progress != phase.want || got.Substep != phase.substep {
			t.Fatalf("phase %q: from %d got %d %q, want %d %q (%v)",
				phase.log, before.Progress, got.Progress, got.Substep, phase.want, phase.substep, err)
		}
	}
}

func TestAlpha6ImportFallbackAndHardware(t *testing.T) {
	w, root, _ := fixture(t)
	disk := filepath.Join(root, "inputs", "disk.qcow2")
	efi := filepath.Join(root, "inputs", "efi")
	put(t, disk, string(qcowFixture()))
	for name, body := range map[string]string{"EFI/BOOT/BOOTx64.efi": "boot", "EFI/OC/OpenCore.efi": "opencore",
		"EFI/OC/config.plist": efiConfig, "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist": "hao"} {
		put(t, filepath.Join(efi, filepath.FromSlash(name)), body)
	}
	const unknownFlag = "error: unexpected argument '--disk-controller' found"
	cases := []struct {
		name, requested, ctlError, legacy, applied string
		fallback, failed                           bool
	}{
		{"default", "", "", "", "nvme", false, false},
		{"old", "virtio", unknownFlag, "ahci", "ahci", true, false},
		{"old-nvme", "nvme", unknownFlag, "nvme", "nvme", false, false},
		{"old-unknown", "nvme", unknownFlag, "unknown", "", false, false},
		{"denied", "ahci", "error: could not write vm.toml (--disk-controller)", "", "", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GOLDENGATE_FAKE_SET_ERROR", tc.ctlError)
			t.Setenv("GOLDENGATE_FAKE_LEGACY_CONTROLLER", tc.legacy)
			target := filepath.Join(root, tc.name)
			raw, err := json.Marshal(map[string]string{"name": tc.name, "diskPath": disk, "efiDir": efi,
				"targetDir": target, "diskController": tc.requested, "wait": "true"})
			if err != nil {
				t.Fatal(err)
			}
			reply, err := w.Invoke(t.Context(), "import", raw)
			op, ok := reply.(OperationResult)
			if !ok {
				t.Fatalf("invalid result: %+v, %v", reply, err)
			}
			if tc.failed {
				if err == nil || op.Status != "error" || !strings.Contains(op.Operation.Error, tc.ctlError) {
					t.Fatalf("other set error = %+v, %v", op, err)
				}
				if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("target published after set failure: %v", err)
				}
				return
			}
			got := op.Operation.Result
			if err != nil || op.Status != "done" || got == nil || got.DiskController != tc.applied ||
				(got.DiskControllerFallback != "") != tc.fallback || got.CPUs != 8 ||
				got.Memory != "12G" || got.Resolution != "1920x1080" || got.GPU != "Fixture GPU" ||
				got.Graphics != "vmware-svga" || got.ReimsGPUInjected {
				t.Fatalf("import = %+v (%+v), %v", op, got, err)
			}
		})
	}
	for _, command := range []string{"build", "import"} {
		_, err := w.Invoke(t.Context(), command, json.RawMessage(`{"name":"target","diskController":"NVMe"}`))
		if rpc, ok := errors.AsType[*sidecar.RPCError](err); !ok || rpc.Code != -32602 || !strings.Contains(rpc.Message, "diskController") {
			t.Fatalf("%s invalid controller = %v", command, err)
		}
	}
	status := invoke(t, w, "status", nil).(statusResult)
	if len(status.LockedVMs) != 4 || status.LockedVMs[0].CPUs != 8 || status.LockedVMs[0].Memory != "12G" ||
		status.LockedVMs[0].DiskController != "nvme" || status.LockedVMs[1].DiskController != "ahci" ||
		status.LockedVMs[2].DiskController != "nvme" || status.LockedVMs[3].DiskController != "" ||
		status.SpaceBudget.DefaultWorkSeparateGiB != 152 || status.SpaceBudget.DefaultWorkSameVolumeGiB != 152 ||
		status.SpaceBudget.TargetMinFreeGiB != 120 || status.SpaceBudget.CacheMissingBytes <= 0 ||
		len(status.CacheSummary.Buckets) != 4 {
		t.Fatalf("status = %+v", status)
	}
	budget := status.SpaceBudget
	if budget.TargetOverheadGiB != 8 || budget.SameVolumeDiskMultiplier != 1 || budget.SameVolumeExtraGiB != 72 || !budget.SameVolumeUsesZeroCopy {
		t.Fatalf("space budget parameters = %+v", budget)
	}
	for _, tc := range []struct{ disk, work, target, same int }{
		{80, 152, 120, 152}, {128, 200, 136, 200}, {256, 328, 264, 328},
	} {
		work := tc.disk + budget.WorkSeparateOverheadGiB
		target := max(budget.TargetMinFreeGiB, tc.disk+budget.TargetOverheadGiB)
		same := max(work, target, budget.SameVolumeDiskMultiplier*tc.disk+budget.SameVolumeExtraGiB)
		if work != tc.work || target != tc.target || same != tc.same {
			t.Fatalf("%d GiB space budget = %d/%d/%d, want %d/%d/%d", tc.disk, work, target, same, tc.work, tc.target, tc.same)
		}
	}
}
