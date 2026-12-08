package reimsenv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

var (
	kextKey           = regexp.MustCompile(`^([A-Za-z0-9_-]+|"(?:[^"\\]|\\.)*"|'[^']*')[ \t]*=(.*)$`)
	kextSetting       = regexp.MustCompile(`^[ \t]*("(?:[^"\\]|\\.)*"|'[^']*')[ \t]*(?:#.*)?$`)
	tomlBasicString   = regexp.MustCompile(`^"(?:[^"\\\x00-\x08\x0a-\x1f\x7f]|\\(?:[btnfr"\\]|u[0-9a-fA-F]{4}|U[0-9a-fA-F]{8}))*"$`)
	tomlLiteralString = regexp.MustCompile(`^'[^'\x00-\x08\x0a-\x1f\x7f]*'$`)
)

func decodeKextString(raw string) (string, error) {
	if utf8.ValidString(raw) {
		switch {
		case tomlBasicString.MatchString(raw):
			return strconv.Unquote(strings.ReplaceAll(raw, "\t", `\t`))
		case tomlLiteralString.MatchString(raw):
			return raw[1 : len(raw)-1], nil
		}
	}
	return "", fmt.Errorf("invalid TOML string %q", raw)
}

type kextEntry struct {
	goldengate.RuntimeKext
	sha256 string
}

func readKextSet(raw []byte) ([]kextEntry, error) {
	var kexts []kextEntry
	var bounds kextEntry
	current := &bounds
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if section, _, _ := strings.Cut(line, "#"); strings.TrimSpace(section) == "[[kext]]" {
			kexts = append(kexts, kextEntry{RuntimeKext: goldengate.RuntimeKext{MinKernel: bounds.MinKernel, MaxKernel: bounds.MaxKernel}})
			current = &kexts[len(kexts)-1]
			clear(seen)
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		setting := kextKey.FindStringSubmatch(line)
		if setting == nil {
			return nil, fmt.Errorf("unsupported kext setting %q", line)
		}
		key := setting[1]
		if key[0] == '"' || key[0] == '\'' {
			decoded, err := decodeKextString(key)
			if err != nil {
				return nil, fmt.Errorf("invalid kext key: %w", err)
			}
			key = decoded
		}
		if seen[key] {
			return nil, fmt.Errorf("duplicate kext setting %q", key)
		}
		seen[key] = true
		var field *string
		switch key {
		case "BundlePath":
			field = &current.BundlePath
		case "ExecutablePath":
			field = &current.ExecutablePath
		case "PlistPath":
			field = &current.PlistPath
		case "Arch":
			field = &current.Arch
		case "MinKernel":
			field = &current.MinKernel
		case "MaxKernel":
			field = &current.MaxKernel
		case "Comment":
			field = &current.Comment
		case "sha256":
			field = &current.sha256
		default:
			continue
		}
		pair := kextSetting.FindStringSubmatch(setting[2])
		if pair == nil {
			return nil, fmt.Errorf("invalid kext setting %q", line)
		}
		value, err := decodeKextString(pair[1])
		if err != nil {
			return nil, fmt.Errorf("invalid kext setting %q: %w", line, err)
		}
		if field == &current.sha256 && (current == &bounds || len(value) != 64 ||
			strings.Trim(strings.ToLower(value), "0123456789abcdef") != "") {
			return nil, fmt.Errorf("invalid runtime kext SHA-256 %q", value)
		}
		*field = value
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
	ctl, err := os.ReadFile(r.Ctl)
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

	var installed, private, shared string
	if r.Dir != "" {
		installed = filepath.Join(r.Dir, "prebuilt")
	}
	if r.DataDir != "" {
		shared = filepath.Join(r.DataDir, "prebuilt")
	}
	if release != nil && r.KextCacheDir != "" {
		private, err = r.privateKextPath(ctlSHA)
		if err != nil {
			return KextSource{}, err
		}
	}
	var sourceErr error
	for _, base := range []string{installed, private, shared} {
		if base == "" || base == shared && release == nil {
			continue
		}
		if base != installed && release.ctlSHA256 != "" && release.ctlSHA256 != ctlSHA {
			continue
		}
		if err := ctx.Err(); err != nil {
			return KextSource{}, err
		}
		dirs := []string{base}
		if base != private {
			info, err := os.Lstat(base)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err == nil && runtimeRedirect(info) {
				err = fmt.Errorf("unexpected link or reparse point at %s", base)
			}
			if err != nil {
				sourceErr = errors.Join(sourceErr, err)
				continue
			}
			entries, err := os.ReadDir(base)
			if err != nil {
				sourceErr = errors.Join(sourceErr, err)
				continue
			}
			if base == shared {
				dirs = nil
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "kexts-") && (entry.IsDir() || !entry.Type().IsRegular()) {
					dirs = append(dirs, filepath.Join(base, entry.Name()))
				}
			}
		}
		for _, dir := range dirs {
			if err := ctx.Err(); err != nil {
				return KextSource{}, err
			}
			var inherited string
			if base == installed && dir != installed && release != nil {
				inherited = installed
			}
			source, err := readKextSource(ctx, dir, inherited, base == installed, base == private, release)
			if err == nil {
				return source, ctx.Err()
			}
			if !errors.Is(err, os.ErrNotExist) {
				sourceErr = errors.Join(sourceErr, fmt.Errorf("inspect GPU kexts in %s: %w", dir, err))
			}
		}
	}
	if release == nil {
		return KextSource{}, errors.Join(errKextsUnavailable, sourceErr)
	}
	if release.ctlSHA256 != "" && ctlSHA != release.ctlSHA256 {
		return KextSource{}, errors.Join(fmt.Errorf("cannot extract GPU kexts for %s: unrecognized reims-ctl SHA-256 %s", release.commit[:7], ctlSHA), sourceErr)
	}
	files, err := release.extract(ctx, ctl)
	if err != nil {
		return KextSource{}, errors.Join(fmt.Errorf("extract GPU kexts for %s: %w", release.commit[:7], err), sourceErr)
	}
	if !prepare {
		return KextSource{}, ctx.Err()
	}
	if private == "" {
		return KextSource{}, errors.New("cannot prepare GPU kexts: GoldenGate's private cache directory is unavailable")
	}
	source, err := publishKextSource(ctx, private, release, files)
	if err != nil {
		return KextSource{}, fmt.Errorf("write GoldenGate GPU kext cache: %w", err)
	}
	return source, nil
}

// CheckKextCachePath checks the plugin cache location before a workflow creates operation files.
func (r Runtime) CheckKextCachePath() error {
	_, err := r.privateKextPath("")
	return err
}

func (r Runtime) privateKextPath(ctlSHA string) (string, error) {
	if r.KextCacheDir == "" {
		return "", nil
	}
	parent := ""
	if r.Dir != "" && strings.HasSuffix(r.Commit, wire2Suffix) {
		parent = filepath.Dir(filepath.Dir(r.Dir))
	}
	var protected []string
	for _, dir := range []string{r.Dir, parent, r.DataDir} {
		if dir == "" {
			continue
		}
		physical, err := resolveCachePath(dir)
		if err != nil {
			return "", err
		}
		protected = append(protected, physical)
	}
	versionDir := filepath.Join(r.KextCacheDir, "v1")
	paths := []string{r.KextCacheDir, versionDir}
	if ctlSHA != "" {
		paths = append(paths, filepath.Join(versionDir, ctlSHA))
	}
	var physicalParent string
	for _, dir := range paths {
		physical, err := resolveCachePath(dir)
		if err != nil {
			return "", err
		}
		if dir == versionDir {
			physicalParent = physical
		}
		for ancestor := physical; ; ancestor = filepath.Dir(ancestor) {
			if slices.ContainsFunc(protected, func(path string) bool { return sameDonorPath(ancestor, path) }) {
				return "", fmt.Errorf("GoldenGate GPU kext cache %s is inside protected runtime directory %s", dir, ancestor)
			}
			if filepath.Dir(ancestor) == ancestor {
				break
			}
		}
	}
	// Use the validated physical parent while keeping the final cache entry a directory of its own.
	return filepath.Join(physicalParent, ctlSHA), nil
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

func readKextSource(ctx context.Context, dir, inherited string, bundled, private bool, release *kextRelease) (KextSource, error) {
	root, err := openRuntimeDir(dir)
	if err != nil {
		return KextSource{}, err
	}
	defer root.Close()
	raw, err := readKextManifest(root)
	if errors.Is(err, os.ErrNotExist) && inherited != "" {
		parent, openErr := openRuntimeDir(inherited)
		if openErr != nil {
			return KextSource{}, openErr
		}
		defer parent.Close()
		raw, err = readKextManifest(parent)
	}
	var entries []kextEntry
	defaults := defaultKextSet()
	switch {
	case err == nil:
		entries, err = readKextSet(raw)
		if err != nil {
			return KextSource{}, fmt.Errorf("read kext manifest: %w", err)
		}
	case errors.Is(err, os.ErrNotExist) && !private && release != nil:
		for _, kext := range defaults {
			entries = append(entries, kextEntry{RuntimeKext: kext})
		}
	case errors.Is(err, os.ErrNotExist) && !private:
		return KextSource{}, fmt.Errorf("runtime kext set has no local manifest: %w", errKextsUnavailable)
	default:
		return KextSource{}, err
	}
	if release != nil {
		if len(entries) != len(defaults) {
			return KextSource{}, errors.New("kext set does not match the active release")
		}
		for i, entry := range entries {
			expected := defaults[i]
			expected.Comment = entry.Comment
			if entry.RuntimeKext != expected {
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
	source := KextSource{Dir: dir, thirdParty: release == nil}
	for i, entry := range entries {
		var expected *[2]kextFile
		if release != nil {
			expected = (*[2]kextFile)(release.files[i*2 : i*2+2])
		}
		bundle, err := readKextBundle(ctx, root, entry, expected, bundled, private)
		if err != nil {
			return KextSource{}, err
		}
		source.Kexts = append(source.Kexts, entry.RuntimeKext)
		source.bundles = append(source.bundles, bundle)
	}
	return source, nil
}

func readKextBundle(ctx context.Context, root *os.Root, entry kextEntry, expected *[2]kextFile, bundled, private bool) ([]kextBundleNode, error) {
	required := [2]string{filepath.Clean(entry.PlistPath), filepath.Clean(entry.ExecutablePath)}
	info, err := root.Lstat(entry.BundlePath)
	if err != nil {
		return nil, err
	}
	if runtimeRedirect(info) || !info.IsDir() {
		return nil, fmt.Errorf("invalid runtime kext bundle directory %s (link, reparse point, or non-directory)", entry.BundlePath)
	}
	var verified [2]bool
	var bundle []kextBundleNode
	err = fs.WalkDir(root.FS(), entry.BundlePath, func(path string, node fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := node.Info()
		if err != nil {
			return err
		}
		if runtimeRedirect(info) {
			return fmt.Errorf("unexpected link or reparse point at %s", path)
		}
		rel, err := filepath.Rel(entry.BundlePath, filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if info.IsDir() {
			bundle = append(bundle, kextBundleNode{path: rel, dir: true})
			return nil
		}
		matches := [2]bool{}
		for i, name := range required {
			matches[i] = rel == name || runtime.GOOS == "windows" && strings.EqualFold(rel, name)
		}
		if expected != nil && !matches[0] && !matches[1] {
			return fmt.Errorf("unexpected file in the verified runtime kext bundle: %s", path)
		}
		raw, err := readRuntimeFile(root, filepath.FromSlash(path), info)
		if err != nil {
			return err
		}
		for i, match := range matches {
			if !match {
				continue
			}
			verifiedBytes := raw
			if expected != nil && bundled && i == 0 {
				verifiedBytes = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
			}
			if len(verifiedBytes) == 0 {
				return fmt.Errorf("empty kext file %s", path)
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(verifiedBytes))
			if i == 1 && entry.sha256 != "" && !strings.EqualFold(entry.sha256, hash) ||
				expected != nil && (expected[i].length != len(verifiedBytes) || expected[i].sha256 != hash || private && i == 1 && entry.sha256 == "") {
				return fmt.Errorf("kext file %s SHA-256 does not match the active set", path)
			}
			verified[i] = true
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

func publishKextSource(ctx context.Context, dest string, release *kextRelease, files [6][]byte) (_ KextSource, err error) {
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return KextSource{}, err
	}
	lockPath := parent + ".publish.lock"
	if info, err := os.Lstat(lockPath); err == nil && runtimeRedirect(info) {
		return KextSource{}, fmt.Errorf("unexpected link or reparse point at %s", lockPath)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return KextSource{}, err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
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
	winner, verifyErr := readKextSource(ctx, dest, "", false, true, release)
	if verifyErr == nil {
		return winner, ctx.Err()
	}
	stage, err := os.MkdirTemp(parent, ".extract-")
	if err != nil {
		return KextSource{}, err
	}
	defer func() {
		if stage != "" {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()
	staged := filepath.Join(stage, "new")
	set := defaultKextSet()
	var manifest strings.Builder
	manifest.WriteString("format = 1\n")
	for i, kext := range set {
		for j, relative := range []string{kext.PlistPath, kext.ExecutablePath} {
			if err := ctx.Err(); err != nil {
				return KextSource{}, err
			}
			path := filepath.Join(staged, kext.BundlePath, relative)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return KextSource{}, err
			}
			if err := os.WriteFile(path, files[i*2+j], 0o600); err != nil {
				return KextSource{}, err
			}
		}
		fmt.Fprintf(&manifest, "\n[[kext]]\nBundlePath = %q\nExecutablePath = %q\nPlistPath = %q\nArch = %q\nMinKernel = %q\nMaxKernel = %q\nComment = %q\nsha256 = %q\n",
			kext.BundlePath, kext.ExecutablePath, kext.PlistPath, kext.Arch, kext.MinKernel, kext.MaxKernel, kext.Comment, release.files[i*2+1].sha256)
	}
	if err := os.WriteFile(filepath.Join(staged, "set.toml"), []byte(manifest.String()), 0o600); err != nil {
		return KextSource{}, err
	}
	source, err := readKextSource(ctx, staged, "", false, true, release)
	if err != nil {
		return KextSource{}, err
	}
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	old := filepath.Join(stage, "old")
	moveErr := renameWithWindowsRetry(dest, old)
	if moveErr != nil && !errors.Is(moveErr, os.ErrNotExist) {
		return KextSource{}, moveErr
	}
	if err := renameWithWindowsRetry(staged, dest); err != nil {
		if moveErr == nil {
			if restoreErr := renameWithWindowsRetry(old, dest); restoreErr != nil {
				stage = ""
				return KextSource{}, errors.Join(err, fmt.Errorf("restore previous cache from %s: %w", old, restoreErr))
			}
		}
		return KextSource{}, err
	}
	source.Dir = dest
	return source, nil
}
