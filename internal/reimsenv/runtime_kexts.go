package reimsenv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

var kextSetting = regexp.MustCompile(`^\s*("(?:[^"\\]|\\.)*"|'[^']*')\s*(?:#.*)?$`)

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
		key, rawValue, _ := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if key == `"sha256"` || key == `'sha256'` {
			key = "sha256"
		}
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
		pair := kextSetting.FindStringSubmatch(rawValue)
		if pair == nil || seen[key] {
			return nil, fmt.Errorf("invalid kext setting %q", line)
		}
		seen[key] = true
		value := pair[1]
		if value[0] == '"' {
			unquoted, err := strconv.Unquote(value)
			if err != nil {
				return nil, err
			}
			value = unquoted
		} else {
			value = value[1 : len(value)-1]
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
	Dir   string
	Kexts []goldengate.RuntimeKext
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
	var release, legacy *kextRelease
	for i := range releases {
		known := &releases[i]
		if known.ctlSHA256 == "" {
			legacy = known
		}
		if r.FullCommit == known.commit || r.FullCommit == "" && (r.Commit == known.commit[:7] || r.Commit == known.commit ||
			known.commit == wire2Commit && strings.HasSuffix(r.Commit, wire2Suffix)) {
			release = known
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
	var files [6][]byte
	var extractErr error
	if release == nil && legacy != nil {
		files, extractErr = legacy.extract(ctx, ctl)
		if ctx.Err() != nil {
			return KextSource{}, ctx.Err()
		}
		if extractErr == nil {
			release = legacy
		}
	}

	var installed, shared, private string
	if r.Dir != "" {
		installed = filepath.Join(r.Dir, "prebuilt")
	}
	if r.DataDir != "" {
		shared = filepath.Join(r.DataDir, "prebuilt")
	}
	if r.KextCacheDir != "" {
		private = filepath.Join(r.KextCacheDir, "v1", ctlSHA)
	}
	var sourceErr, unavailableErr error
	for _, base := range []string{installed, private, shared} {
		if base == "" || base == private && release == nil {
			continue
		}
		if base != installed && release != nil && release.ctlSHA256 != "" && release.ctlSHA256 != ctlSHA {
			continue
		}
		if base != installed && release == legacy && legacy != nil && files[0] == nil {
			files, extractErr = legacy.extract(ctx, ctl)
			if extractErr != nil {
				break
			}
		}
		if err := ctx.Err(); err != nil {
			return KextSource{}, err
		}
		dirs := []string{base}
		if base != private {
			entries, err := os.ReadDir(base)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				sourceErr = errors.Join(sourceErr, err)
				continue
			}
			if base == shared {
				dirs = nil
			}
			for _, entry := range entries {
				if entry.IsDir() && strings.HasPrefix(entry.Name(), "kexts-") {
					dirs = append(dirs, filepath.Join(base, entry.Name()))
				}
			}
		}
		var verified KextSource
		var identity []string
		for _, dir := range dirs {
			if err := ctx.Err(); err != nil {
				return KextSource{}, err
			}
			source, hashes, err := readKextSource(dir, installed, base == installed, base == private, release, ctl)
			if err != nil {
				switch {
				case errors.Is(err, errKextsUnavailable):
					unavailableErr = errors.Join(unavailableErr, fmt.Errorf("inspect GPU kexts in %s: %w", dir, err))
				case !errors.Is(err, os.ErrNotExist):
					sourceErr = errors.Join(sourceErr, fmt.Errorf("inspect GPU kexts in %s: %w", dir, err))
				}
				continue
			}
			if base != shared || release != nil {
				return source, ctx.Err()
			}
			if verified.Dir != "" && (!slices.Equal(verified.Kexts, source.Kexts) || !slices.Equal(identity, hashes)) {
				return KextSource{}, errors.New("shared GPU kext cache has ambiguous sets for the active reims-ctl")
			}
			verified, identity = source, hashes
		}
		if verified.Dir != "" {
			return verified, ctx.Err()
		}
	}
	if release == nil {
		if sourceErr != nil {
			return KextSource{}, fmt.Errorf("no usable source for runtime GPU kexts: %w", sourceErr)
		}
		if unavailableErr != nil {
			return KextSource{}, unavailableErr
		}
		return KextSource{}, errKextsUnavailable
	}
	if release.ctlSHA256 != "" && ctlSHA != release.ctlSHA256 {
		return KextSource{}, fmt.Errorf("cannot extract GPU kexts for %s: unrecognized reims-ctl SHA-256 %s", release.commit[:7], ctlSHA)
	}
	if files[0] == nil && extractErr == nil {
		files, extractErr = release.extract(ctx, ctl)
	}
	if extractErr != nil {
		return KextSource{}, fmt.Errorf("extract GPU kexts for %s: %w", release.commit[:7], extractErr)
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

func readKextSource(dir, installed string, bundled, private bool, release *kextRelease, ctl []byte) (KextSource, []string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return KextSource{}, nil, err
	}
	defer root.Close()
	raw, err := root.ReadFile("set.toml")
	if errors.Is(err, os.ErrNotExist) && bundled && dir != installed {
		raw, err = os.ReadFile(filepath.Join(installed, "set.toml"))
	}
	var entries []kextEntry
	defaults := defaultKextSet()
	switch {
	case err == nil:
		entries, err = readKextSet(raw)
		if err != nil {
			return KextSource{}, nil, err
		}
	case errors.Is(err, os.ErrNotExist) && !private && (bundled || release != nil):
		for _, kext := range defaults {
			entries = append(entries, kextEntry{RuntimeKext: kext})
		}
	case errors.Is(err, os.ErrNotExist) && !private:
		return KextSource{}, nil, fmt.Errorf("shared kext set has no metadata verified for this reims-ctl: %w", errKextsUnavailable)
	default:
		return KextSource{}, nil, err
	}
	if release != nil {
		if len(entries) != len(defaults) {
			return KextSource{}, nil, errors.New("kext set does not match the active release")
		}
		for i, entry := range entries {
			expected := defaults[i]
			expected.Comment = entry.Comment
			if entry.RuntimeKext != expected {
				return KextSource{}, nil, fmt.Errorf("kext metadata for %s does not match the active release", entry.BundlePath)
			}
		}
	}
	source := KextSource{Dir: dir}
	var identity []string
	for i, entry := range entries {
		source.Kexts = append(source.Kexts, entry.RuntimeKext)
		for j, relative := range []string{entry.PlistPath, entry.ExecutablePath} {
			if relative == "" {
				continue
			}
			path := filepath.Join(entry.BundlePath, relative)
			raw, err := root.ReadFile(path)
			if err != nil {
				return KextSource{}, nil, err
			}
			if len(raw) == 0 {
				return KextSource{}, nil, fmt.Errorf("empty kext file %s", path)
			}
			if release != nil && j == 0 && bundled {
				raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(raw))
			if (j == 1 && entry.sha256 != "" && !strings.EqualFold(entry.sha256, hash)) ||
				release != nil && (release.files[i*2+j].sha256 != hash || private && j == 1 && entry.sha256 == "") {
				return KextSource{}, nil, fmt.Errorf("kext file %s SHA-256 does not match the active set", path)
			}
			if release == nil && !bundled {
				at := bytes.Index(ctl, raw)
				if at < 0 || bytes.Contains(ctl[at+1:], raw) {
					return KextSource{}, nil, fmt.Errorf("kext file %s has no unique match in the active reims-ctl: %w", path, errKextsUnavailable)
				}
				identity = append(identity, hash)
			}
		}
	}
	return source, identity, nil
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
	stage, err := os.MkdirTemp(parent, ".extract-")
	if err != nil {
		return KextSource{}, err
	}
	defer func() {
		if stage != "" {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()
	set := defaultKextSet()
	var manifest strings.Builder
	manifest.WriteString("format = 1\n")
	for i, kext := range set {
		for j, relative := range []string{kext.PlistPath, kext.ExecutablePath} {
			if err := ctx.Err(); err != nil {
				return KextSource{}, err
			}
			path := filepath.Join(stage, kext.BundlePath, relative)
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
	if err := os.WriteFile(filepath.Join(stage, "set.toml"), []byte(manifest.String()), 0o600); err != nil {
		return KextSource{}, err
	}
	if err := ctx.Err(); err != nil {
		return KextSource{}, err
	}
	if err := os.Rename(stage, dest); err != nil {
		winner, _, verifyErr := readKextSource(dest, "", false, true, release, nil)
		if verifyErr != nil {
			return KextSource{}, errors.Join(err, verifyErr)
		}
		return winner, ctx.Err()
	}
	stage = ""
	return KextSource{Dir: dest, Kexts: set}, nil
}
