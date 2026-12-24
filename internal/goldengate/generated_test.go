package goldengate

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixtureInput() generatedInputs {
	donor := map[string]string{}
	for _, field := range donorFields {
		donor[field] = "fixture"
	}
	donor["kmutil"], donor["extensions"], donor["system_cache"], donor["python"] =
		kmutilSHA, shaString("extensions"), shaString("cache"), "Python 3.14.1"
	return generatedInputs{1, generationFixed(DefaultBuild), donor}
}

func TestGeneratedFingerprint(t *testing.T) {
	input := generatedInputs{1, map[string]string{"z": "中文<>&", "a": "a\u2028b\u2029c"}, map[string]string{"sdk": "27.2", "System": "Intel"}}
	const canonical = `{"donor":{"System":"Intel","sdk":"27.2"},"fixed":{"a":"a\u2028b\u2029c","z":"中文<>&"},"schema":1}`
	want := shaString(canonical)
	if got := fingerprint(input); got != want {
		t.Fatalf("Go fingerprint %s != %s", got, want)
	}
	python, args := "python3", []string{"-I", "-B", "-c"}
	if runtime.GOOS == "windows" {
		python, args = "py", append([]string{"-3"}, args...)
	}
	if _, err := exec.LookPath(python); err != nil {
		t.Skip("Python is unavailable for the cross-language vector")
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(guestGeneratedPython, "def canonical(obj):")
	body, _, _ = strings.Cut(body, "\n\ndef read(")
	source := "import json, sys\ndef canonical(obj):" + body + "\nsys.stdout.buffer.write(canonical(json.loads(sys.stdin.buffer.read())))"
	cmd := exec.CommandContext(t.Context(), python, append(args, source)...)
	cmd.Stdin = bytes.NewReader(raw)
	output, err := cmd.CombinedOutput()
	if err != nil || string(output) != canonical {
		t.Fatalf("Python canonical bytes %q: %v", output, err)
	}
}

func fixtureTar(t *testing.T, tree repairTree) []byte {
	t.Helper()
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(tree)) {
		e := tree[name]
		h := &tar.Header{Name: name, Mode: e.mode, Size: int64(len(e.data)), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if e.dir {
			h.Typeflag = tar.TypeDir
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func fixtureGroup(t *testing.T, input generatedInputs) (map[string][]byte, generatedProvenance) {
	t.Helper()
	return fixtureGroupWithReview(t, input, "[]")
}

func fixtureGroupWithReview(t *testing.T, input generatedInputs, review string) (map[string][]byte, generatedProvenance) {
	t.Helper()
	recipe := kernelRecipes[input.Fixed["target_build"]]
	toJSON := func(value interface{}) []byte {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	id, err := hex.DecodeString(recipe.uuid)
	if err != nil {
		t.Fatal(err)
	}
	header := "static const unsigned char target_uuid[] = {" + strings.ReplaceAll(strings.Trim(fmt.Sprint(id), "[]"), " ", ",") + "};\n"
	bootSHA, captureSHA, headerSHA := shaString("boot"), shaString("capture"), shaString(header)
	capture := repairCapture{bootSHA, recipe.uuid}
	var config strings.Builder
	var patches []map[string]string
	config.WriteString(`<plist><dict><key>Kernel</key><dict><key>Patch</key><array>`)
	for i := range 4 {
		comment, find, replace := fmt.Sprintf("Repair %d", i), fmt.Sprintf("before %d", i), fmt.Sprintf("after %d", i)
		patches = append(patches, map[string]string{"comment": comment, "identifier": "kernel", "sha256": shaString(find), "replacement_sha256": shaString(replace)})
		fmt.Fprintf(&config, `<dict><key>Comment</key><string>%s</string><key>Identifier</key><string>kernel</string><key>Find</key><data>%s</data><key>Replace</key><data>%s</data></dict>`,
			comment, base64.StdEncoding.EncodeToString([]byte(find)), base64.StdEncoding.EncodeToString([]byte(replace)))
	}
	config.WriteString(`</array><key>Add</key><array><dict><key>BundlePath</key><string>IntelCommpage.kext</string><key>Arch</key><string>x86_64</string><key>ExecutablePath</key><string>Contents/MacOS/IntelCommpage</string><key>PlistPath</key><string>Contents/Info.plist</string><key>Enabled</key><true/></dict></array></dict></dict></plist>`)
	efi := repairTree{}
	kext, payload := map[string]string{}, map[string]string{}
	for name, dir := range repairEFIPaths {
		if dir {
			efi[name] = repairEntry{mode: 0o755, dir: true}
			continue
		}
		value := []byte(name)
		mode := int64(0o644)
		switch name {
		case "EFI/OC/config.plist":
			value = []byte(config.String())
		case "build.json":
			value = toJSON(map[string]interface{}{"inputs": map[string]interface{}{"early_vm_repair": map[string]interface{}{"capture_sha256": captureSHA, "capture": capture}}})
		case commpageBinary:
			mode = 0o755
		}
		efi[name] = repairEntry{mode: mode, sha: shaString(string(value)), data: value}
		payload[name] = efi[name].sha
		if strings.HasPrefix(name, commpageBundle+"/") {
			kext[name] = efi[name].sha
		}
	}
	profile := toJSON(map[string]interface{}{"schema": 2, "abi_header_sha256": headerSHA, "reference_collection_sha256": bootSHA,
		"metadata_collection_sha256": bootSHA, "reference_capture_sha256": captureSHA, "reference_capture": capture,
		"payload_files": payload, "patches": patches, "members": map[string]map[string]string{"com.apple.kernel": {"uuid": recipe.uuid}}})
	binding := repairTree{
		"profile.json":         {mode: 0o644, sha: shaString(string(profile)), data: profile},
		"metadata-review.json": {mode: 0o644, sha: shaString(review), data: []byte(review)},
	}
	group := map[string][]byte{"kernel_repair_efi.tar": fixtureTar(t, efi), "kernel_repair_binding.tar": fixtureTar(t, binding), "intel_commpage_abi.hpp": []byte(header)}
	p := generatedProvenance{Schema: 1, Fingerprint: fingerprint(input), Inputs: input,
		Rows: map[string]generatedRow{
			"kernel_repair_efi":     {recipe.pins["kernel_repair_efi"], efi.rowSHA256()},
			"kernel_repair_binding": {recipe.pins["kernel_repair_binding"], binding.rowSHA256()},
			"intel_commpage_abi":    {recipe.pins["intel_commpage_abi"], headerSHA},
		},
		Files: map[string]generatedTransfer{},
		Proof: generatedProof{GeneratorSHA: input.Fixed["revision"], KernelSHA: recipe.kernelSHA, KernelUUID: recipe.uuid,
			BootstrapSHA: bootSHA, MetadataSHA: bootSHA, MembersSHA: shaString("members"), HeaderSHA: headerSHA, CaptureSHA: captureSHA,
			RosettaUUID: kernelUUID, RosettaFamily: "x86_64", ProfileSHA: binding["profile.json"].sha,
			MetadataReviewSHA: binding["metadata-review.json"].sha, BindingMode: "exact-reference", BinderMode: "binder",
			BinderRecipe: recipe.path, BinderSHA: shaString("binder"), Kext: kext, Definitions: map[string]string{"layout": shaString("definition")},
			Vendored: map[string]string{"XNU": shaString("source")}, Sources: map[string]string{"PSP": "Dortania"}, Donors: map[string]string{}},
	}
	for _, name := range []string{"AppleMobileFileIntegrity", "Sandbox", "EndpointSecurity", "IOSurface"} {
		p.Proof.Donors[name] = shaString(name)
	}
	for name, value := range group {
		p.Files[name] = generatedTransfer{int64(len(value)), shaString(string(value))}
	}
	group[provenanceName] = toJSON(p)
	return group, p
}

func uploadFixture(t *testing.T, group map[string][]byte) []byte {
	t.Helper()
	tree := repairTree{}
	for name, data := range group {
		tree[name] = repairEntry{mode: 0o644, data: data}
	}
	return fixtureTar(t, tree)
}

func requestBridge(t *testing.T, b *LoopbackBridge, method, path string, body io.Reader, auth bool) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, b.URL()+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+b.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func startTestGenerated(t *testing.T, cache string) *LoopbackBridge {
	t.Helper()
	b, err := StartLoopbackBridge(t.Context(), BridgeOptions{GeneratedCache: cache, EFIDestPath: filepath.Join(t.TempDir(), "EFI.tar.gz")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := b.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return b
}

func resolveFixture(t *testing.T, b *LoopbackBridge, input generatedInputs, wantHit bool) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	status, body := requestBridge(t, b, "POST", "/generated-inputs/resolve", bytes.NewReader(raw), true)
	var got struct {
		Fingerprint string
		Hit         bool
	}
	if err := json.Unmarshal(body, &got); status != 200 || err != nil || got.Hit != wantHit || got.Fingerprint != fingerprint(input) {
		t.Fatalf("resolve (%d): %s (%v)", status, body, err)
	}
}

func postFinalFixture(t *testing.T, b *LoopbackBridge, efi, key, mode string) {
	t.Helper()
	files := map[string]string{}
	for name, data := range map[string]string{"EFI/OC/config.plist": "plist", commpageBinary: "binary"} {
		putTestFile(t, filepath.Join(efi, filepath.FromSlash(name)), data)
		files[name] = shaString(data)
	}
	recipe := kernelRecipes[b.generated.build]
	final := finalEFIManifest{shaString("boot"), b.generated.build, files}
	rec := FinalBinderRecord{Schema: 1, SourceMode: mode, Fingerprint: key, BootKCSHA: final.KernelCollectionSHA,
		BootKCUUID: recipe.uuid, KernelUUID: recipe.uuid, ReferenceMode: "exact-reference", Mode: "binder",
		Recipe: recipe.path, UnsignedKextSHA: files[commpageBinary], SignedKextSHA: files[commpageBinary],
		UpstreamManifest: final, DeliveryManifest: final}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if status, body := requestBridge(t, b, "POST", "/final-binder-record", bytes.NewReader(raw), true); status != 204 {
		t.Fatalf("final record: %d %s", status, body)
	}
	if status, body := requestBridge(t, b, "POST", "/upload-efi", strings.NewReader("archive fixture"), true); status != 204 {
		t.Fatalf("EFI upload: %d %s", status, body)
	}
}

func TestGenerated273Isolation(t *testing.T) {
	data := t.TempDir()
	cache := filepath.Join(data, "cache")
	b, err := StartLoopbackBridge(t.Context(), BridgeOptions{
		TargetBuild: Build273, GeneratedCache: cache, EFIDestPath: filepath.Join(data, "EFI.tar.gz"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close(context.Background())
	if status, runtime := requestBridge(t, b, "GET", "/files/hao-runtime", nil, true); status != 200 || shaString(string(runtime)) != runtime273SHA {
		t.Fatalf("incorrect embedded runtime, status=%d", status)
	}
	input := fixtureInput()
	old, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := requestBridge(t, b, "POST", "/generated-inputs/resolve", bytes.NewReader(old), true); status != http.StatusBadRequest {
		t.Fatalf("26C62 accepted 26B131 inputs: %d", status)
	}
	input.Fixed = generationFixed(Build273)
	group, prov := fixtureGroup(t, input)
	resolveFixture(t, b, input, false)
	if status, msg := requestBridge(t, b, "POST", "/generated-inputs", bytes.NewReader(uploadFixture(t, group)), true); status != 204 {
		t.Fatalf("upload failed: %d %s", status, msg)
	}
	efi := t.TempDir()
	postFinalFixture(t, b, efi, prov.Fingerprint, "on-donor")
	if err := b.VerifyAndCommit(t.Context(), efi); err != nil {
		t.Fatal(err)
	}
	if InspectInputs(data, manifestFor(Build273)).SourceInputsMode != "generated-candidate" ||
		InspectInputs(data, DefaultManifest()).SourceInputsMode != "on-donor" {
		t.Fatal("cache discovery must distinguish the two builds")
	}
}

func TestGeneratedBridgeTransaction(t *testing.T) {
	data := t.TempDir()
	cache := filepath.Join(data, "cache")
	input := fixtureInput()
	group, prov := fixtureGroup(t, input)
	b := startTestGenerated(t, cache)
	if status, _ := requestBridge(t, b, "POST", "/generated-inputs/resolve", strings.NewReader("{}"), false); status != 401 {
		t.Fatalf("resolve auth status=%d", status)
	}
	if status, _ := requestBridge(t, b, "GET", "/generated-inputs/provenance.json", nil, true); status != 404 {
		t.Fatalf("pre-resolve GET status=%d", status)
	}
	if status, _ := requestBridge(t, b, "POST", "/generated-inputs/resolve", strings.NewReader(`{"schema":2}`), true); status != 400 {
		t.Fatalf("bad schema status=%d", status)
	}
	resolveFixture(t, b, input, false)
	upload := uploadFixture(t, group)
	statuses := make(chan int, 2)
	var writes sync.WaitGroup
	for range 2 {
		writes.Go(func() {
			status, _ := requestBridge(t, b, "POST", "/generated-inputs", bytes.NewReader(upload), true)
			statuses <- status
		})
	}
	writes.Wait()
	close(statuses)
	var result []int
	for status := range statuses {
		result = append(result, status)
	}
	slices.Sort(result)
	if !slices.Equal(result, []int{204, 409}) {
		t.Fatalf("concurrent upload statuses: %v", result)
	}
	dest := filepath.Join(cache, generatedDir, prov.Fingerprint)
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("premature cache publication: %v", err)
	}
	if got := InspectInputs(data, DefaultManifest()).SourceInputsMode; got != "on-donor" {
		t.Fatalf("pending group reported as %q", got)
	}
	efi := t.TempDir()
	postFinalFixture(t, b, efi, prov.Fingerprint, "on-donor")
	putTestFile(t, filepath.Join(efi, "EFI", "OC", "config.plist"), "altered")
	if err := b.VerifyAndCommit(t.Context(), efi); err == nil {
		t.Fatal("accepted EFI bytes that differ from the record")
	}
	putTestFile(t, filepath.Join(efi, "EFI", "OC", "config.plist"), "plist")
	if err := b.VerifyAndCommit(t.Context(), efi); err != nil {
		t.Fatal(err)
	}
	if got := InspectInputs(data, DefaultManifest()).SourceInputsMode; got != "generated-candidate" {
		t.Fatalf("published group reported as %q", got)
	}
	second := startTestGenerated(t, cache)
	resolveFixture(t, second, input, true)
	for name, want := range group {
		if status, body := requestBridge(t, second, "GET", "/generated-inputs/"+name, nil, true); status != 200 || !bytes.Equal(body, want) {
			t.Fatalf("cache %s returned %d", name, status)
		}
	}
	for _, name := range []string{"%2E%2E%2Fsecret", "provenance.json%3Aads", "PROVENANCE.JSON", "NUL"} {
		if status, _ := requestBridge(t, second, "GET", "/generated-inputs/"+name, nil, true); status != 404 {
			t.Fatalf("invalid generated GET %s status=%d", name, status)
		}
	}
	wrong := bytes.Clone(group["intel_commpage_abi.hpp"])
	wrong[0] = 'X'
	putTestFile(t, filepath.Join(dest, "intel_commpage_abi.hpp"), string(wrong))
	third := startTestGenerated(t, cache)
	resolveFixture(t, third, input, false)
	if status, _ := requestBridge(t, third, "POST", "/generated-inputs", bytes.NewReader(upload), true); status != 204 {
		t.Fatalf("restaging after corrupt group: %d", status)
	}
	postFinalFixture(t, third, efi, prov.Fingerprint, "on-donor")
	if err := third.VerifyAndCommit(t.Context(), efi); err != nil {
		t.Fatal(err)
	}
	fourth := startTestGenerated(t, cache)
	resolveFixture(t, fourth, input, true)
}

func TestGeneratedRejectsBadArchiveAndCleansStaging(t *testing.T) {
	cache := t.TempDir()
	input := fixtureInput()
	b := startTestGenerated(t, cache)
	resolveFixture(t, b, input, false)
	for _, tc := range []struct {
		name string
		flag byte
	}{
		{"../provenance.json", tar.TypeReg}, {"C:/provenance.json", tar.TypeReg}, {"NUL", tar.TypeReg},
		{"provenance.json:stream", tar.TypeReg}, {"provenance.json ", tar.TypeReg}, {"provenance.json", tar.TypeSymlink},
		{"provenance.json", tar.TypeLink}, {"provenance.json", tar.TypeReg},
	} {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for range 2 {
			h := &tar.Header{Name: tc.name, Mode: 0o644, Typeflag: tc.flag}
			if tc.flag == tar.TypeReg {
				h.Size = 2
			} else {
				h.Linkname = "outside"
			}
			if err := w.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if h.Size != 0 {
				if _, err := io.WriteString(w, "{}"); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if status, body := requestBridge(t, b, "POST", "/generated-inputs", bytes.NewReader(buf.Bytes()), true); status != 400 {
			t.Fatalf("illegal member %q: %d %s", tc.name, status, body)
		}
	}
	group, prov := fixtureGroup(t, input)
	prov.Proof.ProfileSHA = shaString("other profile")
	raw, err := json.Marshal(prov)
	if err != nil {
		t.Fatal(err)
	}
	group[provenanceName] = raw
	if status, body := requestBridge(t, b, "POST", "/generated-inputs", bytes.NewReader(uploadFixture(t, group)), true); status != 400 {
		t.Fatalf("invalid profile accepted: %d %s", status, body)
	}
	entries, err := os.ReadDir(filepath.Join(cache, generatedDir))
	if err != nil || len(entries) != 0 {
		t.Fatalf("staging leaked on failed upload: %v %v", entries, err)
	}
	putTestFile(t, filepath.Join(cache, generatedDir, ".incoming-crashed", "payload"), "partial")
	if err := RecoverGeneratedInputs(cache); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, generatedDir, ".incoming-crashed")); !os.IsNotExist(err) {
		t.Fatalf("orphan staging survived: %v", err)
	}
}

type zeroUpload struct{}

func (zeroUpload) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestGeneratedBodyLimitsAndModeIsolation(t *testing.T) {
	cache := t.TempDir()
	b := startTestGenerated(t, cache)
	resolveFixture(t, b, fixtureInput(), false)
	for _, path := range []string{"/generated-inputs", "/final-binder-record"} {
		limit := int64(maxGeneratedJSON)
		if path == "/generated-inputs" {
			limit = maxGeneratedBytes
		}
		// Reader type intentionally forces chunked HTTP framing.
		if status, body := requestBridge(t, b, "POST", path, io.LimitReader(zeroUpload{}, limit+1), true); status != 413 {
			t.Fatalf("chunked limit %s: %d %s", path, status, body)
		}
		r, err := http.NewRequestWithContext(t.Context(), "POST", b.URL()+path, io.LimitReader(zeroUpload{}, limit+1))
		if err != nil {
			t.Fatal(err)
		}
		r.ContentLength = limit + 1
		r.Header.Set("Authorization", "Bearer "+b.Token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 413 {
			t.Fatalf("declared limit %s: %d", path, resp.StatusCode)
		}
	}
	release, err := StartLoopbackBridge(t.Context(), BridgeOptions{GeneratedCache: cache, Files: map[string]string{"hao-release": "release"},
		EFIDestPath: filepath.Join(t.TempDir(), "EFI.tar.gz")})
	if err != nil {
		t.Fatal(err)
	}
	defer release.Close(t.Context())
	for _, path := range []string{"/generated-inputs/resolve", "/generated-inputs", "/final-binder-record"} {
		if status, _ := requestBridge(t, release, "POST", path, strings.NewReader("{}"), true); status != 404 {
			t.Fatalf("release route %s status=%d", path, status)
		}
	}
}

func TestGeneratedCacheAcrossProcesses(t *testing.T) {
	if cache := os.Getenv("GG_TEST_PERSISTED_CACHE"); cache != "" {
		b := startTestGenerated(t, cache)
		resolveFixture(t, b, fixtureInput(), true)
		return
	}
	cache := t.TempDir()
	input := fixtureInput()
	group, prov := fixtureGroup(t, input)
	b := startTestGenerated(t, cache)
	resolveFixture(t, b, input, false)
	if status, body := requestBridge(t, b, "POST", "/generated-inputs", bytes.NewReader(uploadFixture(t, group)), true); status != 204 {
		t.Fatalf("cache staging: %d %s", status, body)
	}
	efi := t.TempDir()
	postFinalFixture(t, b, efi, prov.Fingerprint, "on-donor")
	if err := b.VerifyAndCommit(t.Context(), efi); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), exe, "-test.run=^TestGeneratedCacheAcrossProcesses$")
	child.Env = append(os.Environ(), "GG_TEST_PERSISTED_CACHE="+cache)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("fresh process rejected committed group: %s %v", out, err)
	}
}

func TestGeneratedDiscardOnDisconnect(t *testing.T) {
	cache := t.TempDir()
	input := fixtureInput()
	group, _ := fixtureGroup(t, input)
	bridge, err := StartLoopbackBridge(t.Context(), BridgeOptions{GeneratedCache: cache, EFIDestPath: filepath.Join(t.TempDir(), "EFI.tar.gz")})
	if err != nil {
		t.Fatal(err)
	}
	resolveFixture(t, bridge, input, false)
	if status, body := requestBridge(t, bridge, "POST", "/generated-inputs", bytes.NewReader(uploadFixture(t, group)), true); status != 204 {
		t.Errorf("cache staging: %d %s", status, body)
	}
	if err := bridge.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(cache, generatedDir))
	if err != nil || len(entries) != 0 {
		t.Fatalf("disconnected staging survived: %v %v", entries, err)
	}
}

func TestGeneratedStalledUploadCancels(t *testing.T) {
	cache := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b, err := StartLoopbackBridge(ctx, BridgeOptions{
		GeneratedCache: cache, EFIDestPath: filepath.Join(t.TempDir(), "EFI.tar.gz"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case <-b.done:
		default:
			closeCtx, stop := context.WithTimeout(context.Background(), time.Second)
			defer stop()
			b.Close(closeCtx)
		}
	})
	resolveFixture(t, b, fixtureInput(), false)
	conn, err := net.DialTimeout("tcp4", b.Addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = fmt.Fprintf(conn, "POST /generated-inputs HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Length: 4096\r\n\r\n", b.Addr, b.Token)
	if err != nil {
		t.Fatal(err)
	}
	waitForEntries := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			entries, err := os.ReadDir(filepath.Join(cache, generatedDir))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) == want {
				return
			}
		}
		t.Fatalf("generated staging did not reach %d entries with the client still connected", want)
	}
	waitForEntries(1)
	final := make(chan *FinalBinderRecord, 1)
	go func() { final <- b.FinalBinder() }()
	select {
	case record := <-final:
		if record != nil {
			t.Fatal("stalled upload produced a final binder")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FinalBinder blocked behind the stalled request body")
	}

	cancel()
	waitForEntries(0)
	closed := make(chan error, 1)
	go func() { closed <- b.Close(context.Background()) }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge shutdown blocked with the client still connected")
	}
}

func TestGeneratedReplacesCandidateRejectedByDonor(t *testing.T) {
	cache := t.TempDir()
	input := fixtureInput()
	oldGroup, prov := fixtureGroup(t, input)
	destination := filepath.Join(cache, generatedDir, prov.Fingerprint)
	for name, data := range oldGroup {
		putTestFile(t, filepath.Join(destination, name), string(data))
	}

	b := startTestGenerated(t, cache)
	resolveFixture(t, b, input, true)
	if status, body := requestBridge(t, b, "GET", "/generated-inputs/provenance.json", nil, true); status != 200 || !bytes.Equal(body, oldGroup[provenanceName]) {
		t.Fatalf("old candidate was not served: %d %s", status, body)
	}
	newGroup, _ := fixtureGroupWithReview(t, input, `[{"source":"new repair group"}]`)
	if status, body := requestBridge(t, b, "POST", "/generated-inputs", bytes.NewReader(uploadFixture(t, newGroup)), true); status != 204 {
		t.Fatalf("fallback upload: %d %s", status, body)
	}
	efi := t.TempDir()
	postFinalFixture(t, b, efi, prov.Fingerprint, "on-donor")
	config := filepath.Join(efi, "EFI", "OC", "config.plist")
	putTestFile(t, config, "invalid delivered bytes")
	if err := b.VerifyAndCommit(t.Context(), efi); err == nil {
		t.Fatal("published the new group despite an invalid EFI")
	}
	if old, err := os.ReadFile(filepath.Join(destination, provenanceName)); err != nil || !bytes.Equal(old, oldGroup[provenanceName]) {
		t.Fatalf("premature cache replacement: %v", err)
	}
	putTestFile(t, config, "plist")
	if err := b.VerifyAndCommit(t.Context(), efi); err != nil {
		t.Fatal(err)
	}
	next := startTestGenerated(t, cache)
	resolveFixture(t, next, input, true)
	for name, want := range newGroup {
		if status, body := requestBridge(t, next, "GET", "/generated-inputs/"+name, nil, true); status != 200 || !bytes.Equal(body, want) {
			t.Fatalf("next session did not serve the replacement %s: HTTP %d", name, status)
		}
	}
}

func TestRepairArchivePOSIXBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  int64
		extra string
		valid bool
	}{
		{name: "original root marker", mode: 0o644, valid: true},
		{name: "set ID", mode: 0o4644},
		{name: "writable by other users", mode: 0o666},
		{name: "duplicate normalized name", mode: 0o644, extra: "profile.json"},
		{name: "path traversal", mode: 0o644, extra: "../extra.json"},
		{name: "outside release scope", mode: 0o644, extra: "build.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := repairTree{
				"./":                     {dir: true, mode: 0o755},
				"./profile.json":         {mode: tc.mode, data: []byte("{}")},
				"./metadata-review.json": {mode: 0o644, data: []byte("[]")},
			}
			if tc.extra != "" {
				tree[tc.extra] = repairEntry{mode: 0o644, data: []byte("{}")}
			}
			dir := t.TempDir()
			const name = "kernel_repair_binding.tar"
			putTestFile(t, filepath.Join(dir, name), string(fixtureTar(t, tree)))
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			archive, err := readRepairArchive(t.Context(), root, name, repairBindingPaths)
			if tc.valid {
				if err != nil || len(archive) != 2 || archive["profile.json"].mode != 0o644 {
					t.Fatalf("valid POSIX archive: %v %v", archive, err)
				}
			} else if err == nil {
				t.Fatal("invalid POSIX archive accepted")
			}
		})
	}
}
