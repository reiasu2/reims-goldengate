package workflow

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

type mockHost struct {
	data   string
	files  map[string]sidecar.PickedFile
	onCall func(string, interface{}, interface{}) (bool, error)
	mu     sync.Mutex
	calls  []string
}

func (h *mockHost) DataDir() string { return h.data }

func (h *mockHost) CallHost(_ context.Context, method string, in, out interface{}) error {
	logged := method
	if stop, ok := in.(sidecar.DonorSessionStopRequest); ok {
		logged += "/" + stop.Outcome
	}
	h.mu.Lock()
	h.calls = append(h.calls, logged)
	h.mu.Unlock()
	if h.onCall != nil {
		if handled, err := h.onCall(method, in, out); handled {
			return err
		}
	}
	switch method {
	case "host/operation.start":
		id := in.(sidecar.OperationStartRequest).OperationID
		if id == "" {
			id = "op-inspect"
		}
		*out.(*sidecar.OperationStartResult) = sidecar.OperationStartResult{OperationID: id, TaskID: "task-1"}
	case "host/operation.status":
		*out.(*sidecar.OperationStatus) = sidecar.OperationStatus{Status: "running"}
	case "host/operation.update", "host/operation.finish", "host/operation.cancel", "host/vm.start":
		*out.(*sidecar.HostOK) = sidecar.HostOK{OK: true}
	case "host/macos.runtimeCapabilities":
		*out.(*sidecar.RuntimeCapabilities) = sidecar.RuntimeCapabilities{Supported: true, PrebuiltKextsReady: true}
	case "host/fs.resolvePickedFile":
		req := in.(sidecar.ResolvePickedFileRequest)
		if req.OperationID == "" {
			return errors.New("file handle was resolved without an operation")
		}
		file, ok := h.files[req.ID]
		if !ok {
			return fmt.Errorf("unknown grant %q", req.ID)
		}
		*out.(*sidecar.PickedFile) = file
	case "host/vm.donorSession.start":
		*out.(*sidecar.DonorSessionStartResult) = sidecar.DonorSessionStartResult{SessionID: "donor-session", State: "starting"}
	case "host/vm.donorSession.status":
		*out.(*sidecar.DonorSessionStatus) = sidecar.DonorSessionStatus{
			SessionID: "donor-session", State: "ready", SSH: &sidecar.DonorSSH{Host: "127.0.0.1", Port: 2200, User: "admin"},
		}
	case "host/vm.donorSession.stop":
		*out.(*sidecar.DonorSessionStopResult) = sidecar.DonorSessionStopResult{SessionID: "donor-session", State: "stopped", DiskID: "disk-artifact"}
	case "host/macos.buildOpenCore":
		*out.(*sidecar.BuildOpenCoreResult) = sidecar.BuildOpenCoreResult{ArtifactID: "oc-artifact", ReimsKextsInjected: true}
	case "host/vm.import":
		*out.(*sidecar.VMImportResult) = sidecar.VMImportResult{
			Ref: sidecar.VMRef{DriverID: macOSDriver, Name: in.(sidecar.VMImportRequest).Name},
			Dir: "vm-directory", DiskPath: "disk.qcow2", OpenCorePath: "opencore.qcow2", EFIPath: "efi-tree",
		}
	default:
		return fmt.Errorf("unexpected host call %q", method)
	}
	return nil
}

func (h *mockHost) assertCallOrder(t *testing.T, methods ...string) {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	i := 0
	for _, called := range h.calls {
		if i < len(methods) && called == methods[i] {
			i++
		}
	}
	if i != len(methods) {
		t.Fatalf("expected %v in order, got %v", methods, h.calls)
	}
}

const goldenIPSWPlist = `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>ProductVersion</key><string>27.2.1</string><key>ProductBuildVersion</key><string>26B131</string></dict></plist>`

func ipswFixture(t *testing.T, dir string) string {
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
	_, err = io.WriteString(plist, goldenIPSWPlist)
	if err := errors.Join(err, zipFile.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return file
}

func buildFixture(t *testing.T) (*Workflow, *mockHost) {
	t.Helper()
	data := t.TempDir()
	inputs := filepath.Join(data, "inputs")
	if err := os.Mkdir(inputs, 0o755); err != nil {
		t.Fatal(err)
	}
	kdk := []byte("donor kernel fixture")
	for name, body := range map[string][]byte{
		"kdk.dmg": kdk, "release.json": []byte("{}"), "release.json.sig": []byte("test signature"),
	} {
		if err := os.WriteFile(filepath.Join(inputs, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ipsw := ipswFixture(t, inputs)
	raw, err := os.ReadFile(ipsw)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/goldengate.ipsw" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	h := &mockHost{
		data: data,
		files: map[string]sidecar.PickedFile{
			"local-ipsw": {Path: ipsw}, "kdk": {Path: filepath.Join(inputs, "kdk.dmg")},
			"release": {Path: filepath.Join(inputs, "release.json")}, "signature": {Path: filepath.Join(inputs, "release.json.sig")},
			"work": {Path: data, IsDir: true, Purpose: "work"}, "target": {Path: data, IsDir: true, Purpose: "target"},
		},
	}
	w := New(h)
	w.manifest = goldengate.Manifest{SystemAssets: []goldengate.UpstreamAsset{
		{ID: "kdk", Name: "kdk.dmg", SHA256: fmt.Sprintf("%x", sha256.Sum256(kdk))},
		{ID: "restore-ipsw", Name: "goldengate.ipsw", URL: server.URL + "/goldengate.ipsw", SHA256: fmt.Sprintf("%x", sha256.Sum256(raw))},
	}}
	w.validateBuild = func(opts goldengate.BuildOptions) error {
		err := goldengate.ValidateBuildOptions(opts)
		if err != nil && strings.Contains(err.Error(), "insufficient disk space") {
			return nil
		}
		return err
	}
	return w, h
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

func uploadEFI(ctx context.Context, url, auth string) error {
	var contents bytes.Buffer
	gz := gzip.NewWriter(&contents)
	archive := tar.NewWriter(gz)
	for _, file := range []string{
		"EFI/BOOT/BOOTx64.efi", "EFI/OC/OpenCore.efi", "EFI/OC/config.plist", "EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist",
	} {
		if err := archive.WriteHeader(&tar.Header{Name: file, Typeflag: tar.TypeReg, Mode: 0o644, Size: 3}); err != nil {
			return err
		}
		if _, err := archive.Write([]byte("EFI")); err != nil {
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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("EFI upload failed: %s", resp.Status)
	}
	return nil
}

func TestBuildWithCLIArguments(t *testing.T) {
	w, h := buildFixture(t)
	var donor sidecar.DonorSessionStartRequest
	var imported sidecar.VMImportRequest
	var finished sidecar.OperationFinishRequest
	h.onCall = func(method string, in, _ interface{}) (bool, error) {
		switch method {
		case "host/vm.donorSession.start":
			donor = in.(sidecar.DonorSessionStartRequest)
		case "host/macos.buildOpenCore":
			req := in.(sidecar.BuildOpenCoreRequest)
			if !req.InjectReimsGPU || !strings.HasPrefix(req.EFIPath, h.data) {
				return true, fmt.Errorf("unexpected OpenCore request: %+v", req)
			}
			if err := goldengate.ValidateEFITree(req.EFIPath); err != nil {
				return true, err
			}
		case "host/vm.import":
			imported = in.(sidecar.VMImportRequest)
		case "host/operation.finish":
			finished = in.(sidecar.OperationFinishRequest)
		}
		return false, nil
	}
	w.assemble = func(ctx context.Context, ssh sidecar.DonorSSH, _ string, script string) error {
		if ssh != (sidecar.DonorSSH{Host: "127.0.0.1", Port: 2200, User: "admin"}) || !strings.Contains(script, "target=$(find_target 128)") {
			return errors.New("the donor SSH settings or target size were lost")
		}
		url, auth := donorBridge(t, script)
		return uploadEFI(ctx, url, auth)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result, err := w.Invoke(ctx, "build", json.RawMessage(`{
  "operationId":"op-build","name":"gold","donorName":"tahoe-donor","sshUser":"admin",
  "targetDirId":"target","workDirId":"work","downloadIPSW":"true","kdkId":"kdk",
  "releaseManifestId":"release","releaseSigId":"signature","diskSizeGiB":"128",
  "cpus":"4","memory":"8G","resolution":"1920x1080","gpu":"auto","injectReimsGPU":"true","start":"false"
 }`))
	if err != nil {
		t.Fatal(err)
	}
	build := result.(buildResult)
	if build.OperationID != "op-build" || build.TaskID != "task-1" || build.Name != "gold" || build.Ref.Name != "gold" {
		t.Fatalf("result: %+v", build)
	}
	if donor.Ref != (sidecar.VMRef{DriverID: macOSDriver, Name: "tahoe-donor"}) || donor.WorkDirID != "work" || donor.SizeGiB != 128 || donor.SSHUser != "admin" {
		t.Fatalf("donor request: %+v", donor)
	}
	if imported.DiskID != "disk-artifact" || imported.OpenCoreID != "oc-artifact" || imported.EFIPath != "" || imported.TargetDirID != "target" ||
		imported.MacOSVersion != "27.2.1" || imported.Build != "26B131" || imported.CustomOpenCoreKind != "goldengate-26B131" ||
		imported.CPUs != 4 || imported.Start || !imported.InjectReimsGPU || imported.SourceIPSWName != "goldengate.ipsw" {
		t.Fatalf("import request: %+v", imported)
	}
	if finished.Status != "done" || finished.OperationID != "op-build" {
		t.Fatalf("finish request: %+v", finished)
	}
	h.assertCallOrder(t, "host/operation.start", "host/fs.resolvePickedFile", "host/vm.donorSession.start", "host/vm.donorSession.status",
		"host/vm.donorSession.stop/complete", "host/macos.buildOpenCore", "host/vm.import", "host/operation.finish")
	if state := w.snapshot("op-build"); state.Status != "done" || state.Step != goldengate.StepComplete || state.Progress != 100 || state.Result == nil {
		t.Fatalf("operation status: %+v", state)
	}
}

func TestBuildBridgesOnlyDeclaredReleaseAssets(t *testing.T) {
	w, h := buildFixture(t)
	release := h.files["release"].Path
	for name, body := range map[string]string{
		filepath.Base(release): `{"downloads":[{"name":"declared [1].tar"},{"name":"remote-only.tar"}]}`,
		"declared [1].tar":     "local asset", "secret.txt": "unrelated file",
	} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(release), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.assemble = func(ctx context.Context, _ sidecar.DonorSSH, _ string, script string) error {
		if !strings.Contains(script, `fetch 'release-asset-declared%20%5B1%5D.tar' "$assets_dir/"'declared [1].tar'`) ||
			strings.Contains(script, "secret.txt") || strings.Contains(script, "remote-only.tar") {
			t.Error("unexpected release asset downloads in the donor script")
		}
		bridge, auth := donorBridge(t, script)
		for key, want := range map[string]int{
			"hao-release": http.StatusOK, "hao-release-signature": http.StatusOK,
			"release-asset-declared [1].tar": http.StatusOK, "release-asset-secret.txt": http.StatusNotFound,
			"release-asset-kdk.dmg": http.StatusNotFound, "release-asset-remote-only.tar": http.StatusNotFound,
		} {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, bridge+"/files/"+url.PathEscape(key), nil)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", auth)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			_, err = io.Copy(io.Discard, resp.Body)
			if err := errors.Join(err, resp.Body.Close()); err != nil {
				return err
			}
			if resp.StatusCode != want {
				t.Errorf("bridge GET %s returned %d, want %d", key, resp.StatusCode, want)
			}
		}
		return uploadEFI(ctx, bridge, auth)
	}
	if _, err := w.Invoke(t.Context(), "build", json.RawMessage(`{
  "name":"gold","donorName":"donor","ipswId":"local-ipsw",
  "kdkId":"kdk","releaseManifestId":"release","releaseSigId":"signature"
 }`)); err != nil {
		t.Fatal(err)
	}
}

func TestImportAndInspect(t *testing.T) {
	w, h := buildFixture(t)
	var imported sidecar.VMImportRequest
	h.onCall = func(method string, in, out interface{}) (bool, error) {
		switch method {
		case "host/vm.import":
			imported = in.(sidecar.VMImportRequest)
			*out.(*sidecar.VMImportResult) = sidecar.VMImportResult{
				Ref: sidecar.VMRef{DriverID: macOSDriver, Name: imported.Name}, StartError: "start failed",
			}
			return true, nil
		case "host/vm.list":
			return true, json.Unmarshal([]byte(`{"vms":[
 {"driver_id":"builtin.driver.reims-macos","name":"authorized","state":"stopped","authorized":true,"ssh_username":"admin","macOSVersion":"26.7.3"},
 {"driver_id":"builtin.driver.reims-macos","name":"running","state":"running","authorized":true},
 {"driver_id":"builtin.driver.reims-macos","name":"unauthorized","state":"stopped"}
]}`), out)
		}
		return false, nil
	}
	result, err := w.Invoke(t.Context(), "inspect-ipsw", json.RawMessage(`{"ipswId":"local-ipsw"}`))
	if err != nil {
		t.Fatal(err)
	}
	if info := result.(ipswResult); !info.Supported || info.Name != "test.ipsw" || info.Version != "27.2.1" || info.Build != "26B131" || info.SizeBytes <= 0 {
		t.Fatalf("inspect: %+v", info)
	}
	result, err = w.Invoke(t.Context(), "import", json.RawMessage(`{
  "name":"gold","operationId":"op-import","diskId":"disk","efiDirId":"efi","ovmfDirId":"ovmf",
  "ipswId":"local-ipsw","cpus":4,"start":"true","injectReimsGPU":false
 }`))
	if err != nil {
		t.Fatal(err)
	}
	build := result.(buildResult)
	if imported.DiskID != "disk" || imported.EFIDirID != "efi" || imported.OVMFDirID != "ovmf" || imported.SourceIPSWName != "test.ipsw" ||
		!imported.Start || build.StartError != "start failed" {
		t.Fatalf("request=%+v result=%+v", imported, build)
	}
	result, err = w.Invoke(t.Context(), "status", nil)
	if err != nil {
		t.Fatal(err)
	}
	status := result.(statusResult)
	if len(status.Donors) != 1 || status.Donors[0].Name != "authorized" || status.Donors[0].SSHUser != "admin" ||
		status.Donors[0].MacOSVersion != "26.7.3" || status.ActiveOperation.Result.StartError != "start failed" {
		t.Fatalf("status: %+v", status)
	}
	if _, err := w.Invoke(t.Context(), "import", json.RawMessage(`{"start":"maybe"}`)); err == nil {
		t.Fatal("invalid CLI boolean was accepted")
	}
}

func TestRetryStartImported(t *testing.T) {
	for _, tc := range []struct {
		name, inputID, wantID string
		rpcErr                *sidecar.RPCError
	}{
		{name: "explicit ID", inputID: "selected-import", wantID: "selected-import"},
		{name: "last completed import", wantID: "last-import"},
		{name: "legacy host", wantID: "last-import", rpcErr: &sidecar.RPCError{Code: sidecar.MethodNotFound, Message: "method not found"}},
		{name: "host rejects retry", wantID: "last-import", rpcErr: &sidecar.RPCError{Code: -32000, Message: "VM did not belong to this operation"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &mockHost{onCall: func(method string, in, out interface{}) (bool, error) {
				switch method {
				case "host/vm.startImported":
					raw, err := json.Marshal(in)
					if want := fmt.Sprintf(`{"operationId":%q,"ref":{"driver_id":"builtin.driver.reims-macos","name":"gold"}}`, tc.wantID); err != nil || string(raw) != want {
						t.Errorf("startImported request = %s, want %s", raw, want)
					}
					if tc.rpcErr != nil {
						return true, tc.rpcErr
					}
					return true, json.Unmarshal([]byte(`{"started":true}`), out)
				case "host/vm.start":
					raw, err := json.Marshal(in)
					if err != nil || string(raw) != `{"vm":"builtin.driver.reims-macos:gold"}` {
						t.Errorf("legacy start request = %s", raw)
					}
				}
				return false, nil
			}}
			w := New(h)
			if _, err := w.Invoke(t.Context(), "import", json.RawMessage(`{"operationId":"last-import","name":"gold","diskId":"disk"}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Invoke(t.Context(), "import", json.RawMessage(`{"operationId":"failed-import","name":"other"}`)); err == nil {
				t.Fatal("expected the next import to fail")
			}
			args := `{"ref":{"driver_id":"macos","name":"gold"}}`
			if tc.inputID != "" {
				args = fmt.Sprintf(`{"ref":{"driver_id":"macos","name":"gold"},"operationId":%q}`, tc.inputID)
			}
			result, err := w.Invoke(t.Context(), "retry-start", json.RawMessage(args))
			want := retryResult{OK: true, Started: true}
			legacy := tc.rpcErr != nil && tc.rpcErr.Code == sidecar.MethodNotFound
			if tc.rpcErr != nil && !legacy {
				want = retryResult{Error: tc.rpcErr.Error()}
			}
			if err != nil || result != want {
				t.Fatalf("retry start = %+v, %v, want %+v", result, err, want)
			}
			h.assertCallOrder(t, "host/vm.startImported")
			if legacy {
				h.assertCallOrder(t, "host/vm.startImported", "host/vm.start")
			} else if slices.Contains(h.calls, "host/vm.start") {
				t.Error("retry used legacy start without a method-not-found response")
			}
		})
	}
}

func TestOperationCancellation(t *testing.T) {
	for _, source := range []string{"command", "host task"} {
		t.Run(source, func(t *testing.T) {
			w, h := buildFixture(t)
			assembling := make(chan string, 1)
			cancelHostTask := make(chan struct{})
			var finish sidecar.OperationFinishRequest
			h.onCall = func(method string, in, out interface{}) (bool, error) {
				switch method {
				case "host/operation.status":
					select {
					case <-cancelHostTask:
						*out.(*sidecar.OperationStatus) = sidecar.OperationStatus{Canceled: true}
						return true, nil
					default:
					}
				case "host/operation.finish":
					finish = in.(sidecar.OperationFinishRequest)
				}
				return false, nil
			}
			w.assemble = func(ctx context.Context, _ sidecar.DonorSSH, _ string, script string) error {
				url, _ := donorBridge(t, script)
				assembling <- url
				<-ctx.Done()
				return ctx.Err()
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := w.Invoke(ctx, "build", json.RawMessage(`{
     "operationId":"op-cancel","name":"gold","donorRef":{"driver_id":"macos","name":"donor"},
     "ipswId":"local-ipsw","kdkId":"kdk","releaseManifestId":"release","releaseSigId":"signature","diskSizeGiB":80
    }`))
				done <- err
			}()
			var url string
			select {
			case url = <-assembling:
			case err := <-done:
				t.Fatalf("build exited before assembly: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			result, err := w.Invoke(ctx, "operation-status", json.RawMessage(`{"operationId":"op-cancel"}`))
			raw, marshalErr := json.Marshal(result)
			if err != nil || marshalErr != nil || !bytes.Contains(raw, []byte(`"cancelable":true`)) {
				t.Fatalf("running operation: %s %v %v", raw, err, marshalErr)
			}
			if source == "command" {
				reply, err := w.Invoke(ctx, "cancel", json.RawMessage(`{"operationId":"op-cancel"}`))
				if err != nil || reply != (cancelResult{OK: true, OperationID: "op-cancel", Status: "canceling"}) {
					t.Fatalf("cancel: %+v %v", reply, err)
				}
			} else {
				close(cancelHostTask)
			}
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("build returned %v", err)
			}
			if state := w.snapshot(""); state.Status != "canceled" || state.Cancelable || state.Result != nil || finish.Status != "canceled" {
				t.Fatalf("state=%+v finish=%+v", state, finish)
			}
			if reply, err := (&http.Client{Timeout: time.Second}).Get(url); err == nil {
				reply.Body.Close()
				t.Fatal("bridge still running")
			}
			h.assertCallOrder(t, "host/vm.donorSession.stop/cancel", "host/operation.finish")
			if slices.Contains(h.calls, "host/vm.import") {
				t.Fatal("a canceled build imported a VM")
			}
		})
	}
}

func TestCancelHostImport(t *testing.T) {
	host := &mockHost{}
	w := New(host)
	importing := make(chan struct{})
	cancelRequested := make(chan struct{})
	var finished sidecar.OperationFinishRequest
	host.onCall = func(method string, in, out interface{}) (bool, error) {
		switch method {
		case "host/vm.import":
			close(importing)
			<-cancelRequested
			return true, context.Canceled
		case "host/operation.cancel":
			if id := in.(sidecar.OperationIDRequest).OperationID; id != "op-import" {
				t.Errorf("canceling unexpected operation %q", id)
			}
			close(cancelRequested)
		case "host/operation.finish":
			finished = in.(sidecar.OperationFinishRequest)
		}
		return false, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := w.Invoke(ctx, "import", json.RawMessage(`{"operationId":"op-import","name":"gold","diskId":"disk","openCoreId":"oc","ovmfDirId":"ovmf"}`))
		done <- err
	}()
	select {
	case <-importing:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := w.Invoke(ctx, "cancel", json.RawMessage(`{"operationId":"op-import"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || finished.Status != "canceled" {
			t.Fatalf("finish=%+v error=%v", finished, err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	host.assertCallOrder(t, "host/vm.import", "host/operation.cancel", "host/operation.finish")
}

func TestRegisteredImportSurvivesCancellationAndCleanupFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vm     sidecar.VMImportResult
		cancel bool
		err    error
	}{
		{name: "registered directory", vm: sidecar.VMImportResult{Dir: "vm-directory"}},
		{name: "canceled during startup", cancel: true, vm: sidecar.VMImportResult{
			Ref: sidecar.VMRef{DriverID: macOSDriver, Name: "gold"}, StartError: "startup canceled",
		}},
		{name: "cancellation error with a registered result", cancel: true, err: context.Canceled,
			vm: sidecar.VMImportResult{Dir: "vm-directory"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &mockHost{}
			w := New(h)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cancelRequested := make(chan struct{})
			var finished sidecar.OperationFinishRequest
			h.onCall = func(method string, in, out interface{}) (bool, error) {
				switch method {
				case "host/vm.import":
					if tc.cancel {
						if _, err := w.cancel("op-registered"); err != nil {
							return true, err
						}
						select {
						case <-cancelRequested:
						case <-ctx.Done():
							return true, ctx.Err()
						}
					}
					*out.(*sidecar.VMImportResult) = tc.vm
					return true, tc.err
				case "host/operation.cancel":
					close(cancelRequested)
				case "host/operation.finish":
					finished = in.(sidecar.OperationFinishRequest)
					return true, errors.New("cleanup failed")
				}
				return false, nil
			}
			result, err := w.Invoke(ctx, "import", json.RawMessage(`{"operationId":"op-registered","name":"gold","diskId":"disk","start":true}`))
			if err != nil {
				t.Fatal(err)
			}
			build := result.(buildResult)
			if build.VMImportResult != tc.vm || finished.Status != "done" {
				t.Fatalf("result = %+v, finish = %+v", build, finished)
			}
			if state := w.snapshot("op-registered"); state.Status != "done" || state.Cancelable || state.Result == nil || *state.Result != build {
				t.Fatalf("operation state = %+v", state)
			}
			if tc.cancel {
				h.assertCallOrder(t, "host/vm.import", "host/operation.cancel", "host/operation.finish")
			}
		})
	}
}

func TestBuildRollsBackOnSSHFailure(t *testing.T) {
	w, host := buildFixture(t)
	var finished sidecar.OperationFinishRequest
	host.onCall = func(method string, in, _ interface{}) (bool, error) {
		if method == "host/operation.finish" {
			finished = in.(sidecar.OperationFinishRequest)
		}
		return false, nil
	}
	assemblyErr := errors.New("donor rejected assembly")
	w.assemble = func(context.Context, sidecar.DonorSSH, string, string) error { return assemblyErr }
	_, err := w.Invoke(t.Context(), "build", json.RawMessage(`{
  "name":"gold","donorName":"donor","ipswId":"local-ipsw",
  "kdkId":"kdk","releaseManifestId":"release","releaseSigId":"signature"
 }`))
	if !errors.Is(err, assemblyErr) || finished.Status != "error" || finished.Error != assemblyErr.Error() {
		t.Fatalf("finish=%+v error=%v", finished, err)
	}
	host.assertCallOrder(t, "host/vm.donorSession.start", "host/vm.donorSession.stop/cancel", "host/operation.finish")
}
