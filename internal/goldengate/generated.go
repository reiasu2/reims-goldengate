package goldengate

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	generatedDir      = "generated-source-inputs"
	provenanceName    = "provenance.json"
	maxGeneratedBytes = 64 << 20
	maxGeneratedTar   = 48 << 20
	maxGeneratedJSON  = 1 << 20
	kernelSHA         = "3c9317518535791503970fbec322b9bba70e91f3a233536205ccd77b047ffc83"
	kernelUUID        = "037e7b860ac83c67afb87c2c86435e9a"
	kmutilSHA         = "8117f0996bd735792bac41c5a4233e41d12562a7e81170e5ef81e93a352179f9"
	recipePath        = "tools/kc-binder/recipes/26B131.json"
	recipeSHA         = "ac80b980fd96604adde228796b6ecf00fc51db2b809a117b4bf5fc6df1464197"
	KernelUUID273     = "a1aa6c155137356b87959a135d3e8a0a"
)

type generatedPin struct {
	Old  string `json:"old"`
	Path string `json:"path"`
}

var generatedPins = map[string]generatedPin{
	"kernel_repair_efi":     {"acc92dff3821f849e34d244a639a385ff77c20c29fd9b27dfb48b87f42f21d38", "store/artifacts/kernel-repairs-26B131-r44"},
	"kernel_repair_binding": {"8f87fb25bae662e55c64789a1410438ff84c105ec5e73eed68086f7e046c6c5d", "store/artifacts/kernel-binding-26B131-r44"},
	"intel_commpage_abi":    {"9e389c17303fd438746e5e15b5c2853292f704b0c10f3cca3775cc9427f54d15", "store/artifacts/commpage-26B131-r42/build/commpage_abi.hpp"},
}

type kernelRecipe struct {
	kernelSHA, uuid, path, sha string
	pins                       map[string]generatedPin
}

var kernelRecipes = map[string]kernelRecipe{
	DefaultBuild: {kernelSHA, kernelUUID, recipePath, recipeSHA, generatedPins},
	Build273: {
		"7c4084c5069889d7a343e49ccc06a91f862f18055096a90e4c30ae90f7d2f8b7", KernelUUID273,
		"tools/kc-binder/recipes/26C62.json", "1103fe59331c974684672f9e6058423e8dece4fa5a019f95617ea30fdfac5289",
		map[string]generatedPin{
			"kernel_repair_efi":     {"8320136ea61900ff8b060e141333ca7be57834817092287cd07a338adb813ad7", "store/artifacts/repair-efi-26C62"},
			"kernel_repair_binding": {"894e01dccc7bb1ffee6731c5690718d70d32683129f95d11c34f65751526f729", "store/artifacts/binding-26C62"},
			"intel_commpage_abi":    {"2283d038e0862091ecd3dfeb9ab7001f6ce5e675879967533fec3e98fafabadd", "store/artifacts/commpage-26C62/build/commpage_abi.hpp"},
		},
	},
}

var generatedFiles = map[string]int64{
	"kernel_repair_efi.tar":     maxGeneratedTar,
	"kernel_repair_binding.tar": maxGeneratedTar,
	"intel_commpage_abi.hpp":    maxGeneratedJSON,
	provenanceName:              maxGeneratedJSON,
}

var donorFields = []string{"kmutil", "system_volume", "system_cache", "extensions", "python", "clt",
	"clang", "clang++", "ld", "llvm-objdump", "sdk", "codesign"}

type generatedInputs struct {
	Schema int               `json:"schema"`
	Fixed  map[string]string `json:"fixed"`
	Donor  map[string]string `json:"donor"`
}

func generationFixed(build string) map[string]string {
	manifest := manifestFor(build)
	recipe := kernelRecipes[build]
	source := guestSourceInputs + guestFrozenInputs + guestGeneration + guestGeneratedPython + guestFinalPython
	if build == Build273 {
		source += guestPort273 + guestRuntime273 + guestToolsPython
	}
	fixed := map[string]string{
		"revision":       shaString(source),
		"patcher_commit": haoPatcherCommit, "target_build": manifest.Build, "target_version": manifest.MacOSVersion,
		"donor_build": manifest.DonorBuild, "donor_arch": "x86_64", "binder_recipe": recipe.sha,
	}
	if build == Build273 {
		fixed["hao-runtime"] = runtime273SHA
	}
	for _, asset := range slices.Concat(manifest.Assets, manifest.SystemAssets) {
		switch asset.ID {
		case "hao-patcher", "kdk", "restore-ipsw", "tahoe-installer", pspID, "hao-runtime", "ipsw", "e3-port", "compat-locators":
			fixed[asset.ID] = asset.SHA256
		}
	}
	for row, pin := range recipe.pins {
		fixed[row] = pin.Old
	}
	return fixed
}

func (input generatedInputs) validate(build string) error {
	if input.Schema != 1 || !maps.Equal(input.Fixed, generationFixed(build)) || len(input.Donor) != len(donorFields) {
		return errors.New("invalid generated input schema or fixed pins")
	}
	for _, name := range donorFields {
		if value := input.Donor[name]; strings.TrimSpace(value) == "" || len(value) > 4096 {
			return fmt.Errorf("invalid donor identity field %s", name)
		}
	}
	if input.Donor["kmutil"] != kmutilSHA || !isSHA(input.Donor["extensions"]) || !isSHA(input.Donor["system_cache"]) ||
		!strings.HasPrefix(input.Donor["python"], "Python 3.14.") {
		return errors.New("invalid Tahoe kmutil, system tree, system cache or Python identity")
	}
	return nil
}

func fingerprint(input generatedInputs) string {
	// Go sorts object keys for maps. Python uses sort_keys=True, ensure_ascii=False
	// and compact separators. Escape the two JSON line separators in both.
	var canonical bytes.Buffer
	enc := json.NewEncoder(&canonical)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]interface{}{"schema": input.Schema, "fixed": input.Fixed, "donor": input.Donor})
	return shaString(strings.TrimSuffix(canonical.String(), "\n"))
}

func shaString(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func isSHA(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && strings.ToLower(value) == value
}

type generatedTransfer struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type generatedRow struct {
	generatedPin
	New string `json:"new"`
}

type generatedProof struct {
	GeneratorSHA      string            `json:"generator_sha256"`
	Vendored          map[string]string `json:"vendored"`
	Donors            map[string]string `json:"donors"`
	RosettaUUID       string            `json:"rosetta_uuid"`
	RosettaFamily     string            `json:"rosetta_family"`
	KernelSHA         string            `json:"kernel_sha256"`
	KernelUUID        string            `json:"kernel_uuid"`
	BootstrapSHA      string            `json:"bootstrap_sha256"`
	MetadataSHA       string            `json:"metadata_sha256"`
	MembersSHA        string            `json:"members_sha256"`
	Definitions       map[string]string `json:"definitions"`
	HeaderSHA         string            `json:"header_sha256"`
	Kext              map[string]string `json:"kext"`
	CaptureSHA        string            `json:"capture_sha256"`
	ProfileSHA        string            `json:"profile_sha256"`
	MetadataReviewSHA string            `json:"metadata_review_sha256"`
	BindingMode       string            `json:"binding_mode"`
	BinderMode        string            `json:"binder_mode"`
	BinderRecipe      string            `json:"binder_recipe"`
	BinderSHA         string            `json:"binder_sha256"`
	Sources           map[string]string `json:"sources"`
}

type generatedProvenance struct {
	Schema      int                          `json:"schema"`
	Fingerprint string                       `json:"fingerprint"`
	Inputs      generatedInputs              `json:"inputs"`
	Rows        map[string]generatedRow      `json:"rows"`
	Files       map[string]generatedTransfer `json:"files"`
	Proof       generatedProof               `json:"proof"`
}

func (p generatedProvenance) validate(key, build string) error {
	recipe := kernelRecipes[build]
	if p.Schema != 1 || p.Fingerprint != key || p.Inputs.validate(build) != nil || fingerprint(p.Inputs) != key ||
		len(p.Files) != len(generatedFiles)-1 || len(p.Rows) != len(recipe.pins) {
		return errors.New("invalid provenance schema, fingerprint or input fields")
	}
	for name, limit := range generatedFiles {
		if name == provenanceName {
			continue
		}
		transfer := p.Files[name]
		if !isSHA(transfer.SHA256) || transfer.Size <= 0 || transfer.Size > limit {
			return fmt.Errorf("invalid transfer metadata for %s", name)
		}
	}
	for row, pin := range recipe.pins {
		actual := p.Rows[row]
		if actual.generatedPin != pin || !isSHA(actual.New) {
			return fmt.Errorf("invalid generated row %s", row)
		}
	}
	pr := p.Proof
	if pr.KernelSHA != recipe.kernelSHA || pr.KernelUUID != recipe.uuid || pr.BootstrapSHA != pr.MetadataSHA ||
		pr.HeaderSHA != p.Files["intel_commpage_abi.hpp"].SHA256 || pr.HeaderSHA != p.Rows["intel_commpage_abi"].New ||
		pr.GeneratorSHA != p.Inputs.Fixed["revision"] || pr.BindingMode != "exact-reference" || pr.BinderMode != "binder" ||
		pr.BinderRecipe != recipe.path || len(pr.RosettaUUID) != 32 || !isSHA(pr.RosettaUUID+pr.RosettaUUID) || pr.RosettaFamily != "x86_64" {
		return errors.New("inconsistent bootstrap, header or binder proof")
	}
	for _, digest := range []string{pr.BootstrapSHA, pr.MembersSHA, pr.CaptureSHA, pr.ProfileSHA, pr.MetadataReviewSHA, pr.BinderSHA} {
		if !isSHA(digest) {
			return errors.New("invalid proof digest")
		}
	}
	for _, name := range []string{"AppleMobileFileIntegrity", "Sandbox", "EndpointSecurity", "IOSurface"} {
		if !isSHA(pr.Donors[name]) {
			return fmt.Errorf("missing KDK donor proof for %s", name)
		}
	}
	for _, hashes := range []map[string]string{pr.Definitions, pr.Vendored, pr.Kext} {
		if len(hashes) == 0 {
			return errors.New("missing source, definition or kext digests")
		}
		for _, digest := range hashes {
			if !isSHA(digest) {
				return errors.New("invalid source, definition or kext digest")
			}
		}
	}
	if len(pr.Sources) == 0 {
		return errors.New("missing source and license information")
	}
	return nil
}

func decodeJSON(src io.Reader, value interface{}) error {
	decoder := json.NewDecoder(src)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func openGeneratedDir(base *os.Root, name string) (*os.Root, error) {
	before, err := base.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !isRealDirectory(before) {
		return nil, errors.New("generated cache directory is a link or reparse point")
	}
	root, err := base.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, errors.New("generated cache directory changed while opening")
	}
	return root, nil
}

func openGeneratedCache(cache string) (*os.Root, error) {
	root, err := os.OpenRoot(cache)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return openGeneratedDir(root, generatedDir)
}

func validateGenerated(ctx context.Context, root *os.Root, key, build string, deep bool) error {
	contents, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if len(contents) != len(generatedFiles) {
		return errors.New("generated cache must contain exactly four files")
	}
	file, err := openLocalReleaseAsset(root, provenanceName)
	if err != nil {
		return err
	}
	var p generatedProvenance
	raw, err := io.ReadAll(io.LimitReader(file, maxGeneratedJSON+1))
	file.Close()
	if err != nil || len(raw) > maxGeneratedJSON {
		return errors.New("unreadable or oversized provenance")
	}
	if err := decodeJSON(bytes.NewReader(raw), &p); err != nil {
		return fmt.Errorf("read generated provenance: %w", err)
	}
	if err := p.validate(key, build); err != nil {
		return err
	}

	total := int64(0)
	for name, transfer := range p.Files {
		total += transfer.Size
		err := func() error {
			f, err := openLocalReleaseAsset(root, name)
			if err != nil {
				return err
			}
			defer f.Close()
			st, err := f.Stat()
			if err != nil || st.Size() != transfer.Size {
				return fmt.Errorf("generated file %s has wrong size", name)
			}
			if !deep {
				return nil
			}
			h := sha256.New()
			if _, err := io.Copy(h, downloadReader{ctx, f}); err != nil {
				return err
			}
			if fmt.Sprintf("%x", h.Sum(nil)) != transfer.SHA256 {
				return fmt.Errorf("generated file %s has wrong SHA-256", name)
			}
			return nil
		}()
		if err != nil {
			return err
		}
	}
	if total+int64(len(raw)) > maxGeneratedBytes {
		return errors.New("generated group exceeds 64 MiB")
	}
	if deep {
		return validateRepairArchives(ctx, root, p)
	}
	return nil
}

func hasGeneratedCandidate(cache, build string) bool {
	base, err := openGeneratedCache(cache)
	if err != nil {
		return false
	}
	defer base.Close()
	entries, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		key := entry.Name()
		if !isSHA(key) {
			continue
		}
		root, err := openGeneratedDir(base, key)
		if err == nil {
			err = validateGenerated(context.Background(), root, key, build, false)
			root.Close()
			if err == nil {
				return true
			}
		}
	}
	return false
}

// RecoverGeneratedInputs runs with the plugin data directory's writer lock.
func RecoverGeneratedInputs(cache string) error {
	base, err := openGeneratedCache(cache)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer base.Close()
	entries, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".incoming-") {
			if err := base.RemoveAll(entry.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}

type generatedSession struct {
	build             string
	mu                sync.Mutex
	cache             string
	base              *os.Root
	resolving         bool
	key               string
	hit               bool
	uploading         bool
	rejectedCandidate bool
	staged            string
	final             *FinalBinderRecord
	closed            bool
	manual            map[string]fileStamp
}

func startGeneratedSession(cache, build string, files map[string]string) (*generatedSession, error) {
	if err := os.MkdirAll(filepath.Join(cache, generatedDir), 0o700); err != nil {
		return nil, err
	}
	base, err := openGeneratedCache(cache)
	if err != nil {
		return nil, err
	}
	manual := map[string]fileStamp{}
	for _, input := range sourceInputs[:len(sourceInputs)-1] {
		if info, err := os.Lstat(files[input.Key]); err == nil && isRegularReleaseAsset(info) {
			manual[input.Filename] = stamp(info)
		}
	}
	return &generatedSession{cache: cache, build: build, base: base, manual: manual}, nil
}

func (s *generatedSession) groupValid(ctx context.Context, name string) bool {
	root, err := openGeneratedDir(s.base, name)
	if err != nil {
		return false
	}
	defer root.Close()
	return validateGenerated(ctx, root, name, s.build, true) == nil
}

func (s *generatedSession) resolve(w http.ResponseWriter, r *http.Request) {
	var input generatedInputs
	if err := readGeneratedJSON(w, r, 64<<10, &input); err != nil {
		generatedHTTPError(w, err)
		return
	}
	if err := input.validate(s.build); err != nil {
		generatedHTTPError(w, err)
		return
	}
	key := fingerprint(input)
	s.mu.Lock()
	if s.closed || s.resolving || s.key != "" || s.final != nil {
		s.mu.Unlock()
		http.Error(w, "GG_GENERATED_UPLOAD: inputs already selected", http.StatusConflict)
		return
	}
	s.resolving = true
	s.mu.Unlock()
	hit := s.groupValid(r.Context(), key)
	s.mu.Lock()
	s.resolving = false
	if s.closed || r.Context().Err() != nil {
		s.mu.Unlock()
		return
	}
	s.key, s.hit = key, hit
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Fingerprint string `json:"fingerprint"`
		Hit         bool   `json:"hit"`
	}{key, hit})
}

func (s *generatedSession) get(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.mu.Lock()
	if _, allowed := generatedFiles[name]; !allowed || s.closed || !s.hit || s.final != nil || s.staged != "" {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	root, err := openGeneratedDir(s.base, s.key)
	s.mu.Unlock()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := openLocalReleaseAsset(root, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.Size() > generatedFiles[name] {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, name, stat.ModTime(), file)
}

func (s *generatedSession) upload(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxGeneratedBytes {
		generatedHTTPError(w, &http.MaxBytesError{Limit: maxGeneratedBytes})
		return
	}
	s.mu.Lock()
	if s.closed || s.key == "" || s.uploading || s.staged != "" || s.final != nil {
		s.mu.Unlock()
		http.Error(w, "GG_GENERATED_UPLOAD: resolve required or upload already accepted", http.StatusConflict)
		return
	}
	s.uploading = true
	key := s.key
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.uploading = false
		s.mu.Unlock()
	}()
	// The request owns its staging directory until it publishes the name.
	base, err := s.base.OpenRoot(".")
	if err != nil {
		generatedHTTPError(w, err)
		return
	}
	defer base.Close()
	staging, err := os.MkdirTemp(base.Name(), ".incoming-")
	if err != nil {
		http.Error(w, "GG_GENERATED_UPLOAD: "+err.Error(), http.StatusInternalServerError)
		return
	}
	name := filepath.Base(staging)
	accepted := false
	defer func() {
		if !accepted {
			_ = base.RemoveAll(name)
		}
	}()
	root, err := openGeneratedDir(base, name)
	if err != nil {
		generatedHTTPError(w, err)
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxGeneratedBytes)
	err = unpackGeneratedUpload(root, downloadReader{r.Context(), body})
	// Consume end padding and check the limit even if tar ended early.
	_, paddingErr := io.Copy(tarPadding{}, downloadReader{r.Context(), body})
	_, bodyErr := io.Copy(io.Discard, downloadReader{r.Context(), body})
	if err = errors.Join(err, paddingErr, bodyErr); err == nil {
		err = validateGenerated(r.Context(), root, key, s.build, true)
	}
	err = errors.Join(err, root.Close())
	if err = errors.Join(err, r.Context().Err()); err != nil {
		generatedHTTPError(w, err)
		return
	}
	s.mu.Lock()
	if s.closed || r.Context().Err() != nil {
		s.mu.Unlock()
		return
	}
	s.staged = name
	s.rejectedCandidate = s.hit
	accepted = true
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

type tarPadding struct{}

func (tarPadding) Write(p []byte) (int, error) {
	for _, b := range p {
		if b != 0 {
			return 0, errors.New("unexpected bytes after generated tar")
		}
	}
	return len(p), nil
}

func unpackGeneratedUpload(root *os.Root, src io.Reader) error {
	r := tar.NewReader(src)
	seen := map[string]bool{}
	for {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		limit, allowed := generatedFiles[h.Name]
		if !allowed || seen[h.Name] || h.Typeflag != tar.TypeReg || h.Size <= 0 ||
			h.Mode & ^int64(0o755) != 0 || h.Linkname != "" || h.Format != tar.FormatUSTAR || len(h.PAXRecords) != 0 {
			return fmt.Errorf("invalid or duplicate uploaded member %q", h.Name)
		}
		if h.Size > limit {
			return &http.MaxBytesError{Limit: limit}
		}
		seen[h.Name] = true
		f, err := root.OpenFile(h.Name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(f, r)
		if err := errors.Join(copyErr, f.Sync(), f.Close()); err != nil {
			return err
		}
	}
}

func readGeneratedJSON(w http.ResponseWriter, r *http.Request, limit int64, value interface{}) error {
	if r.ContentLength > limit {
		return &http.MaxBytesError{Limit: limit}
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return err
	}
	return decodeJSON(bytes.NewReader(raw), value)
}

func generatedHTTPError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		status = http.StatusRequestEntityTooLarge
	}
	http.Error(w, "GG_GENERATED_UPLOAD: "+err.Error(), status)
}

func (s *generatedSession) close() error {
	s.mu.Lock()
	s.closed = true
	staged := s.staged
	s.mu.Unlock()
	var err error
	if staged != "" {
		err = s.base.RemoveAll(staged)
	}
	return errors.Join(err, s.base.Close())
}
