package reimsenv

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type kextEntry struct {
	goldengate.RuntimeKext
	sha256 string
}

func readKextSet(raw []byte) ([]kextEntry, error) {
	doc, err := parseKextTOML(string(raw))
	if err != nil {
		return nil, err
	}
	if _, ok := doc["sha256"]; ok {
		return nil, errors.New(`runtime kext setting "sha256" must be set inside [[kext]]`)
	}
	var bounds goldengate.RuntimeKext
	for key, dest := range map[string]*string{"MinKernel": &bounds.MinKernel, "MaxKernel": &bounds.MaxKernel} {
		if err := readKextSetting(doc, key, dest); err != nil {
			return nil, err
		}
	}
	var kexts []kextEntry
	if node, ok := doc["kext"]; ok {
		if node.kind != tomlArrayTable {
			return nil, errors.New("runtime kext entries must use [[kext]] tables")
		}
		for _, table := range node.tables {
			entry := kextEntry{RuntimeKext: bounds}
			for key, dest := range map[string]*string{
				"BundlePath": &entry.BundlePath, "ExecutablePath": &entry.ExecutablePath, "PlistPath": &entry.PlistPath,
				"Arch": &entry.Arch, "Comment": &entry.Comment, "MinKernel": &entry.MinKernel, "MaxKernel": &entry.MaxKernel,
				"sha256": &entry.sha256,
			} {
				if err := readKextSetting(table, key, dest); err != nil {
					return nil, err
				}
			}
			if _, ok := table["sha256"]; ok && (len(entry.sha256) != 64 || strings.Trim(strings.ToLower(entry.sha256), "0123456789abcdef") != "") {
				return nil, fmt.Errorf("invalid runtime kext SHA-256 %q", entry.sha256)
			}
			kexts = append(kexts, entry)
		}
	}
	if len(kexts) == 0 {
		return nil, errors.New("the runtime kext manifest is empty")
	}
	for i, k := range kexts {
		if !filepath.IsLocal(k.BundlePath) || filepath.Base(k.BundlePath) != k.BundlePath ||
			!strings.HasSuffix(k.BundlePath, ".kext") || !filepath.IsLocal(k.PlistPath) || k.PlistPath == "." ||
			k.sha256 != "" && k.ExecutablePath == "" ||
			k.ExecutablePath != "" && (!filepath.IsLocal(k.ExecutablePath) || k.ExecutablePath == ".") {
			return nil, fmt.Errorf("invalid path in runtime kext %q", k.BundlePath)
		}
		if slices.ContainsFunc(kexts[:i], func(other kextEntry) bool { return strings.EqualFold(k.BundlePath, other.BundlePath) }) {
			return nil, fmt.Errorf("duplicate runtime kext %q", k.BundlePath)
		}
	}
	return kexts, nil
}

func readKextSetting(table tomlTable, key string, dest *string) error {
	if value, ok := table[key]; ok {
		if value.kind != tomlStringValue {
			return fmt.Errorf("unsupported kext setting %q: expected a TOML string", key)
		}
		*dest = value.text
	}
	return nil
}

type KextSource struct {
	Dir        string
	Kexts      []goldengate.RuntimeKext
	bundles    [][]kextBundleNode
	thirdParty bool
}

type kextBundleNode struct {
	path string
	dir  bool
	data []byte
}

var errKextsUnavailable = errors.New("prebuilt Reims GPU kexts for the active runtime are missing or the reims-ctl executable is unrecognized")

const (
	standardCommit = "c3f40085662c5d85682df33ac62afc6e7e33a96f"
	legacyCommit   = "6a1f03f862b482f1956a0548e3d03354ee847ca1"
)

// The first two releases have measured PE file offsets. The legacy release
// uses unique exact byte slices because its packaged executable can vary.
type kextFile struct {
	offset, length int
	sha256         string
}

type kextRelease struct {
	commit, ctlSHA256 string
	files             [6]kextFile
}

var standardKextReleases = [...]kextRelease{
	{standardCommit, "5272752161ca10beddccdb420fc4fd0e00ace800f2f2632fe77aaa217382da7d", [6]kextFile{
		{0x6df780, 1431, "fa8533d5ec06430f3ede502e6f9e739e9c8c3f6b6909c46d854effe6028cbc7f"},
		{0xc39aef, 106008, "04a1d44c0c80c20a71f3a662c46b56a1732b8134f095fb2ac57ec790f72baf72"},
		{0xc5394e, 3110, "ae0dafd3b6c36c24d1c92467d8203d76360eb6e4f6ad5c496167a21033b2c209"},
		{0xc54574, 484552, "9b1f94b89952e73de49f6715431df0055a4c0987a356d3906198c4376fc21114"},
		{0x78de5d, 1448, "7b78d915fab4d36e6cdb3f40aa2a6c1e7224f30158ee879af23451d2e6969992"},
		{0xccaa80, 2413528, "f51f5e85bc7f76d8e2c52e90013f226689a49b871fdece62b241dcfdb9d57300"},
	}},
	{wire2Commit, "3d93f6666316cecef749c6d8d386c373c46b96e2d8c8b0fe2f553e3da28248da", [6]kextFile{
		{0x63a373, 1431, "fa8533d5ec06430f3ede502e6f9e739e9c8c3f6b6909c46d854effe6028cbc7f"},
		{0x63a91e, 106008, "04a1d44c0c80c20a71f3a662c46b56a1732b8134f095fb2ac57ec790f72baf72"},
		{0x65477e, 3110, "ae0dafd3b6c36c24d1c92467d8203d76360eb6e4f6ad5c496167a21033b2c209"},
		{0x6553c0, 409208, "d0277f202173dcecc35bce8aa2ec84cd9d53759a0fd34c26e913bcd65a191d50"},
		{0x6b9278, 1448, "7b78d915fab4d36e6cdb3f40aa2a6c1e7224f30158ee879af23451d2e6969992"},
		{0x6b9837, 2337808, "9801337a4a9b1cd60dc83eaac59f2a64637c123d178dbc63d8247476161810a4"},
	}},
	{legacyCommit, "", [6]kextFile{
		{0, 1431, "fa8533d5ec06430f3ede502e6f9e739e9c8c3f6b6909c46d854effe6028cbc7f"},
		{0, 106008, "04a1d44c0c80c20a71f3a662c46b56a1732b8134f095fb2ac57ec790f72baf72"},
		{0, 3110, "ae0dafd3b6c36c24d1c92467d8203d76360eb6e4f6ad5c496167a21033b2c209"},
		{0, 471456, "a80bb060fe331b5f24fed10da974eb3838b97efc5a4f3ad92a8acf04c97e3ee9"},
		{0, 1448, "7b78d915fab4d36e6cdb3f40aa2a6c1e7224f30158ee879af23451d2e6969992"},
		{0, 2396064, "cdfa41b96ead0c544ed75ce00f75ca8b48dc6122037d24473f95a187142c5cfd"},
	}},
}

func (release *kextRelease) expectedKexts(files *[6][]byte) []embeddedKext {
	if release == nil {
		return nil
	}
	defaults := defaultKextSet()
	out := make([]embeddedKext, len(defaults))
	for i, kext := range defaults {
		plist := release.files[i*2]
		exec := release.files[i*2+1]
		var plistData, execData []byte
		if files != nil {
			plistData, execData = files[i*2], files[i*2+1]
		}
		out[i] = embeddedKext{
			RuntimeKext: kext,
			files: []embeddedKextFile{
				{path: kext.PlistPath, data: plistData, length: plist.length, sha256: plist.sha256},
				{path: kext.ExecutablePath, data: execData, length: exec.length, sha256: exec.sha256},
			},
		}
	}
	return out
}

func defaultKextSet() []goldengate.RuntimeKext {
	var set []goldengate.RuntimeKext
	for _, name := range []string{"Graft", "ReimsGraphics", "RgfxGate"} {
		set = append(set, goldengate.RuntimeKext{
			BundlePath: name + ".kext", ExecutablePath: "Contents/MacOS/" + name, PlistPath: "Contents/Info.plist",
			Arch: "x86_64", MinKernel: "20.0.0", Comment: name,
		})
	}
	return set
}

func (r Runtime) CheckKexts(ctx context.Context) error {
	_, err := r.resolveKexts(ctx, standardKextReleases[:], false)
	return err
}

func (r Runtime) PrepareKexts(ctx context.Context) (KextSource, error) {
	return r.resolveKexts(ctx, standardKextReleases[:], true)
}

func (r Runtime) resolveKexts(ctx context.Context, releases []kextRelease, prepare bool) (KextSource, error) {
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	if err := r.checkPrivateKextPath(); err != nil {
		return KextSource{}, err
	}
	var runtimeRoot *os.Root
	if r.Dir != "" {
		var err error
		runtimeRoot, err = r.openKextRuntime()
		if err != nil && (r.directoryIdentity != nil || !errors.Is(err, os.ErrNotExist)) {
			return KextSource{}, err
		}
		if runtimeRoot != nil {
			defer runtimeRoot.Close()
		}
	}
	ctlRoot, ctlName := runtimeRoot, ""
	if relative, err := filepath.Rel(r.Dir, r.Ctl); ctlRoot != nil && err == nil && filepath.IsLocal(relative) {
		ctlName = relative
	} else {
		var err error
		ctlRoot, err = openRuntimeDir(filepath.Dir(r.Ctl))
		if err != nil {
			return KextSource{}, fmt.Errorf("open active reims-ctl directory: %w", err)
		}
		defer ctlRoot.Close()
		ctlName = filepath.Base(r.Ctl)
	}
	ctl, err := readRuntimeRelativeFile(ctlRoot, ctlName)
	if err != nil {
		return KextSource{}, fmt.Errorf("read active reims-ctl for GPU kexts: %w", err)
	}
	ctlSHA := fmt.Sprintf("%x", sha256.Sum256(ctl))
	if r.CtlSHA256 != "" && !strings.EqualFold(r.CtlSHA256, ctlSHA) {
		return KextSource{}, errors.New("active reims-ctl SHA-256 does not match its manifest")
	}
	var release *kextRelease
	for i := range releases {
		known := &releases[i]
		shortMatch := r.Commit == known.commit[:7] || r.Commit == known.commit
		if r.FullCommit == known.commit || r.FullCommit == "" && shortMatch && (known.ctlSHA256 != "" || !r.legacyCommitInferred) {
			release = known
			break
		}
	}
	for i := range releases {
		known := &releases[i]
		if ctlSHA != known.ctlSHA256 {
			continue
		}
		if release != nil && release != known {
			return KextSource{}, errors.New("active reims-ctl belongs to a different GPU kext release")
		}
		release = known
		break
	}

	expected := release.expectedKexts(nil)
	var peExtracted []embeddedKext
	var peErr error
	if release == nil {
		peExtracted, peErr = extractPEKextSet(ctl)
		if peErr == nil {
			expected = peExtracted
		}
	}

	var sourceErr error
	if runtimeRoot != nil {
		source, err := readExpandedKexts(ctx, runtimeRoot, true, expected)
		if err == nil {
			return source, ctx.Err()
		}
		if !errors.Is(err, os.ErrNotExist) {
			sourceErr = err
		}
	}
	if len(expected) > 0 && (release == nil || release.ctlSHA256 == "" || release.ctlSHA256 == ctlSHA) {
		source, err := r.readCachedKexts(ctx, ctlSHA, expected)
		if err == nil {
			return source, ctx.Err()
		}
		if !errors.Is(err, os.ErrNotExist) {
			sourceErr = errors.Join(sourceErr, err)
		}
		if r.DataDir != "" {
			root, err := openRuntimeDir(r.DataDir)
			if err == nil {
				source, err = readExpandedKexts(ctx, root, false, expected)
				root.Close()
			}
			if err == nil {
				return source, ctx.Err()
			}
			if !errors.Is(err, os.ErrNotExist) {
				sourceErr = errors.Join(sourceErr, err)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	if release == nil && peExtracted == nil {
		if peErr != nil && !errors.Is(peErr, errNoEmbeddedPEKexts) {
			sourceErr = errors.Join(sourceErr, peErr)
		}
		return KextSource{}, errors.Join(errKextsUnavailable, sourceErr)
	}
	if release != nil {
		if release.ctlSHA256 != "" && ctlSHA != release.ctlSHA256 {
			return KextSource{}, errors.Join(fmt.Errorf("cannot extract GPU kexts for %s: unrecognized reims-ctl SHA-256 %s", release.commit[:7], ctlSHA), sourceErr)
		}
		if release.ctlSHA256 == "" && r.FullCommit != release.commit {
			return KextSource{}, errors.Join(fmt.Errorf("%w: legacy cold extraction requires full commit %s", errKextsUnavailable, release.commit), sourceErr)
		}
	}
	if r.KextCacheDir == "" {
		return KextSource{}, errors.New("cannot prepare GPU kexts: GoldenGate's private cache directory is unavailable")
	}
	if err := r.checkKextPublication(ctlSHA); err != nil {
		return KextSource{}, err
	}
	var toPublish []embeddedKext
	if release != nil {
		files, err := release.extract(ctx, ctl)
		if err != nil {
			return KextSource{}, errors.Join(fmt.Errorf("extract GPU kexts for %s: %w", release.commit[:7], err), sourceErr)
		}
		toPublish = release.expectedKexts(&files)
	} else {
		toPublish = peExtracted
	}
	if !prepare {
		return KextSource{}, ctx.Err()
	}
	source, err := r.publishEmbeddedKextSource(ctx, ctlSHA, toPublish)
	if err != nil {
		return KextSource{}, fmt.Errorf("write GoldenGate GPU kext cache: %w", err)
	}
	return source, nil
}

func (r Runtime) openKextRuntime() (*os.Root, error) {
	if r.directoryIdentity == nil {
		return openRuntimeDir(r.Dir)
	}
	base := filepath.Join(r.HostDataRoot, "runtimes")
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	rel, err := filepath.Rel(base, r.Dir)
	if err != nil {
		return nil, err
	}
	return matchRuntimeDir(r.directoryIdentity, rel, func(path string) (*os.Root, error) {
		return openRuntimeSubdir(root, path)
	})
}

func readExpandedKexts(ctx context.Context, parent *os.Root, bundled bool, expected []embeddedKext) (KextSource, error) {
	base, err := openRuntimeChild(parent, "prebuilt")
	if err != nil {
		return KextSource{}, err
	}
	defer base.Close()
	var sourceErr error
	if bundled {
		source, err := readKextSource(ctx, base, nil, true, false, expected)
		if err == nil {
			return source, nil
		}
		sourceErr = err
	}
	entries, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return KextSource{}, err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "kexts-") || !entry.IsDir() && entry.Type().IsRegular() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return KextSource{}, err
		}
		root, err := openRuntimeChild(base, entry.Name())
		if err != nil {
			sourceErr = errors.Join(sourceErr, err)
			continue
		}
		var inherited *os.Root
		if bundled && len(expected) > 0 {
			inherited = base
		}
		source, err := readKextSource(ctx, root, inherited, bundled, false, expected)
		root.Close()
		if err == nil {
			return source, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			sourceErr = errors.Join(sourceErr, fmt.Errorf("inspect GPU kexts in %s: %w", root.Name(), err))
		}
	}
	if sourceErr != nil {
		return KextSource{}, sourceErr
	}
	return KextSource{}, errKextsUnavailable
}

func resolveCachePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	physical, err := filepath.EvalSymlinks(abs)
	if err == nil {
		physical, err = resolvedImportPath(physical)
	}
	if !errors.Is(err, os.ErrNotExist) || filepath.Dir(abs) == abs {
		return comparablePath(physical), err
	}
	// A different preparer can temporarily move the leaf during cache repair.
	// A still-present link with a missing target is not a missing directory.
	if _, linkErr := os.Lstat(abs); linkErr != nil && !errors.Is(linkErr, os.ErrNotExist) {
		return "", linkErr
	} else if linkErr == nil {
		physical, err = resolvedImportPath(abs)
		if !errors.Is(err, os.ErrNotExist) {
			return comparablePath(physical), err
		}
		if _, linkErr := os.Lstat(abs); !errors.Is(linkErr, os.ErrNotExist) {
			return "", err
		}
	}
	parent, err := resolveCachePath(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

func readRuntimeFile(root *os.Root, path string, info os.FileInfo) ([]byte, error) {
	file, err := openRuntimeFile(root, path, info)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(file)
	return raw, errors.Join(err, file.Close())
}

func readKextManifest(root *os.Root) ([]byte, error) {
	const manifest = "set.toml"
	info, err := root.Lstat(manifest)
	if err != nil {
		return nil, err
	}
	return readRuntimeFile(root, manifest, info)
}

func readKextSource(ctx context.Context, root, inherited *os.Root, bundled, private bool, expected []embeddedKext) (KextSource, error) {
	raw, err := readKextManifest(root)
	if errors.Is(err, os.ErrNotExist) && inherited != nil {
		raw, err = readKextManifest(inherited)
	}
	var entries []kextEntry
	switch {
	case err == nil:
		entries, err = readKextSet(raw)
		if err != nil {
			return KextSource{}, fmt.Errorf("read kext manifest: %w", err)
		}
	case errors.Is(err, os.ErrNotExist) && !private && len(expected) > 0:
		for _, kext := range expected {
			entries = append(entries, kextEntry{RuntimeKext: kext.RuntimeKext})
		}
	case errors.Is(err, os.ErrNotExist) && !private:
		return KextSource{}, fmt.Errorf("runtime kext set has no local manifest: %w", errKextsUnavailable)
	default:
		return KextSource{}, err
	}
	if len(expected) > 0 {
		if len(entries) != len(expected) {
			return KextSource{}, errors.New("kext set does not match the active release")
		}
		for i, entry := range entries {
			want := expected[i].RuntimeKext
			want.Comment = entry.Comment
			if entry.RuntimeKext != want {
				return KextSource{}, fmt.Errorf("kext metadata for %s does not match the active release", entry.BundlePath)
			}
		}
	}
	if private {
		nodes, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			return KextSource{}, err
		}
		for _, node := range nodes {
			if node.Name() != "set.toml" && !slices.ContainsFunc(entries, func(entry kextEntry) bool { return node.Name() == entry.BundlePath }) {
				return KextSource{}, fmt.Errorf("unexpected runtime kext cache entry %s", node.Name())
			}
		}
	}
	source := KextSource{Dir: root.Name(), thirdParty: len(expected) == 0}
	for i, entry := range entries {
		var expectedFiles []embeddedKextFile
		if len(expected) > 0 {
			expectedFiles = expected[i].files
		}
		bundle, err := readKextBundle(ctx, root, entry, expectedFiles, bundled, private)
		if err != nil {
			return KextSource{}, err
		}
		source.Kexts = append(source.Kexts, entry.RuntimeKext)
		source.bundles = append(source.bundles, bundle)
	}
	return source, nil
}

func readKextBundle(ctx context.Context, root *os.Root, entry kextEntry, expected []embeddedKextFile, bundled, private bool) ([]kextBundleNode, error) {
	required := [2]string{filepath.Clean(entry.PlistPath), filepath.Clean(entry.ExecutablePath)}
	bundleRoot, err := openRuntimeChild(root, entry.BundlePath)
	if err != nil {
		return nil, err
	}
	defer bundleRoot.Close()
	var verified [2]bool
	var matchedExpected []bool
	if len(expected) > 0 {
		matchedExpected = make([]bool, len(expected))
	}
	bundle := []kextBundleNode{{path: ".", dir: true}}
	err = walkRuntimeDir(bundleRoot, "", func(parent *os.Root, name, rel string, info os.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(entry.BundlePath, rel)
		if info.IsDir() {
			bundle = append(bundle, kextBundleNode{path: rel, dir: true})
			return nil
		}
		matches := [2]bool{}
		for i, name := range required {
			matches[i] = rel == name || runtime.GOOS == "windows" && strings.EqualFold(rel, name)
		}
		expectedIdx := -1
		for i, want := range expected {
			cleanWant := filepath.Clean(filepath.FromSlash(want.path))
			if rel == cleanWant || runtime.GOOS == "windows" && strings.EqualFold(rel, cleanWant) {
				expectedIdx = i
				break
			}
		}
		if len(expected) > 0 && expectedIdx < 0 {
			return fmt.Errorf("unexpected file in the verified runtime kext bundle: %s", path)
		}
		raw, err := readRuntimeFile(parent, name, info)
		if err != nil {
			return err
		}
		verifiedBytes := raw
		if len(expected) > 0 && bundled && matches[0] {
			verifiedBytes = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		}
		var hash string
		if matches[0] || matches[1] || expectedIdx >= 0 {
			if len(verifiedBytes) == 0 {
				return fmt.Errorf("empty kext file %s", path)
			}
			hash = fmt.Sprintf("%x", sha256.Sum256(verifiedBytes))
		}
		if matches[1] && entry.sha256 != "" && !strings.EqualFold(entry.sha256, hash) {
			return fmt.Errorf("kext file %s SHA-256 does not match the active set", path)
		}
		if expectedIdx >= 0 {
			want := expected[expectedIdx]
			if want.length != len(verifiedBytes) || want.sha256 != hash || private && matches[1] && entry.sha256 == "" {
				return fmt.Errorf("kext file %s SHA-256 does not match the active set", path)
			}
			matchedExpected[expectedIdx] = true
		}
		for i, match := range matches {
			if match {
				verified[i] = true
			}
		}
		bundle = append(bundle, kextBundleNode{path: rel, data: raw})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i, name := range required {
		if !verified[i] && (i == 0 || entry.ExecutablePath != "") {
			return nil, fmt.Errorf("runtime kext file %s is missing from %s", name, entry.BundlePath)
		}
	}
	for i, seen := range matchedExpected {
		if !seen {
			return nil, fmt.Errorf("runtime kext file %s is missing from %s", expected[i].path, entry.BundlePath)
		}
	}
	return bundle, nil
}

func (release *kextRelease) extract(ctx context.Context, ctl []byte) ([6][]byte, error) {
	var files [6][]byte
	for i, file := range release.files {
		if err := ctx.Err(); err != nil {
			return [6][]byte{}, err
		}
		if release.ctlSHA256 != "" {
			if file.offset > len(ctl)-file.length {
				return [6][]byte{}, fmt.Errorf("embedded kext file %d extends past the end of reims-ctl", i+1)
			}
			raw := ctl[file.offset : file.offset+file.length]
			if fmt.Sprintf("%x", sha256.Sum256(raw)) != file.sha256 {
				return [6][]byte{}, fmt.Errorf("embedded kext file %d SHA-256 does not match", i+1)
			}
			files[i] = raw
			continue
		}
		prefix := []byte("<?xml version=")
		if i%2 == 1 {
			prefix = []byte{0xcf, 0xfa, 0xed, 0xfe, 0x07, 0, 0, 0x01}
		}
		for rest := ctl; len(rest) >= file.length; {
			if err := ctx.Err(); err != nil {
				return [6][]byte{}, err
			}
			at := bytes.Index(rest, prefix)
			if at < 0 || at > len(rest)-file.length {
				break
			}
			raw := rest[at : at+file.length]
			if fmt.Sprintf("%x", sha256.Sum256(raw)) == file.sha256 {
				if files[i] != nil {
					return [6][]byte{}, fmt.Errorf("legacy embedded kext file %d has multiple exact matches", i+1)
				}
				files[i] = raw
			}
			rest = rest[at+len(prefix):]
		}
		if files[i] == nil {
			return [6][]byte{}, fmt.Errorf("legacy embedded kext file %d has no exact match", i+1)
		}
	}
	return files, nil
}

func readPrivateKexts(ctx context.Context, version *os.Root, key string, expected []embeddedKext) (KextSource, error) {
	root, err := openRuntimeChild(version, key)
	if err != nil {
		return KextSource{}, err
	}
	defer root.Close()
	return readKextSource(ctx, root, nil, false, true, expected)
}

func (r Runtime) publishKextSource(ctx context.Context, key string, release *kextRelease, files [6][]byte) (KextSource, error) {
	return r.publishEmbeddedKextSource(ctx, key, release.expectedKexts(&files))
}

func (r Runtime) publishEmbeddedKextSource(ctx context.Context, key string, kexts []embeddedKext) (_ KextSource, err error) {
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	parentPath, err := resolveCachePath(filepath.Dir(r.KextCacheDir))
	if err != nil {
		return KextSource{}, err
	}
	protected := r.kextProtectedPaths()
	if err := checkPrivatePaths(protected, parentPath); err != nil {
		return KextSource{}, err
	}
	parent, err := openRuntimeTree(parentPath, true)
	if err != nil {
		return KextSource{}, err
	}
	defer parent.Close()
	actualParent, err := runtimeRootPath(parent)
	if err != nil {
		return KextSource{}, err
	}
	if err := checkPrivatePaths(protected, actualParent); err != nil {
		return KextSource{}, err
	}
	base, err := openRuntimeChildDir(parent, filepath.Base(r.KextCacheDir), true)
	if err != nil {
		return KextSource{}, err
	}
	defer base.Close()
	if err := checkKextPublicationBase(base); err != nil {
		return KextSource{}, err
	}
	version, err := openRuntimeChildDir(base, kextCacheVersion, true)
	if err != nil {
		return KextSource{}, err
	}
	defer version.Close()
	lock, err := openKextPublishLock(base)
	if err != nil {
		return KextSource{}, err
	}
	defer lock.Close()
	wait := time.NewTicker(10 * time.Millisecond)
	defer wait.Stop()
	for {
		if err := lockFile(lock); err == nil {
			break
		} else if !kextCacheLockBusy(err) {
			return KextSource{}, err
		}
		select {
		case <-ctx.Done():
			return KextSource{}, ctx.Err()
		case <-wait.C:
		}
	}
	winner, verifyErr := readPrivateKexts(ctx, version, key, kexts)
	if verifyErr == nil {
		return winner, ctx.Err()
	}
	stage := ".extract-" + rand.Text()
	if err := version.Mkdir(stage, 0o700); err != nil {
		return KextSource{}, err
	}
	defer func() { err = errors.Join(err, version.RemoveAll(stage)) }()
	staged, err := openRuntimeChild(version, stage)
	if err != nil {
		return KextSource{}, err
	}
	defer staged.Close()
	var manifest strings.Builder
	manifest.WriteString("format = 1\n")
	for _, kext := range kexts {
		var execSHA string
		for _, f := range kext.files {
			if err := ctx.Err(); err != nil {
				return KextSource{}, err
			}
			if err := writeKextStageFile(staged, filepath.Join(kext.BundlePath, filepath.FromSlash(f.path)), f.data); err != nil {
				return KextSource{}, err
			}
			if f.path == kext.ExecutablePath {
				execSHA = f.sha256
			}
		}
		fmt.Fprintf(&manifest, "\n[[kext]]\nBundlePath = %q\nExecutablePath = %q\nPlistPath = %q\nArch = %q\nMinKernel = %q\nMaxKernel = %q\nComment = %q\nsha256 = %q\n",
			kext.BundlePath, kext.ExecutablePath, kext.PlistPath, kext.Arch, kext.MinKernel, kext.MaxKernel, kext.Comment, execSHA)
	}
	if err := writeKextStageFile(staged, "set.toml", []byte(manifest.String())); err != nil {
		return KextSource{}, err
	}
	source, err := readKextSource(ctx, staged, nil, false, true, kexts)
	if err != nil {
		return KextSource{}, err
	}
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	old := stage + ".old"
	moveErr := renameWithRetry(version.Rename, key, old)
	if moveErr != nil && !errors.Is(moveErr, os.ErrNotExist) {
		return KextSource{}, moveErr
	}
	if err := renameWithRetry(version.Rename, stage, key); err != nil {
		if moveErr == nil {
			if restoreErr := renameWithRetry(version.Rename, old, key); restoreErr != nil {
				return KextSource{}, errors.Join(err, fmt.Errorf("restore previous cache from %s: %w", filepath.Join(version.Name(), old), restoreErr))
			}
		}
		return KextSource{}, err
	}
	if moveErr == nil {
		if err := version.RemoveAll(old); err != nil {
			return KextSource{}, err
		}
	}
	source.Dir = filepath.Join(version.Name(), key)
	return source, nil
}

func writeKextStageFile(root *os.Root, path string, data []byte) error {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for _, name := range parts[:len(parts)-1] {
		child, err := openRuntimeChildDir(root, name, true)
		if err != nil {
			return err
		}
		defer child.Close()
		root = child
	}
	file, err := root.OpenFile(parts[len(parts)-1], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}
