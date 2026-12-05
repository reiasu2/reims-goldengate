package goldengate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

type InputInspection struct {
	SourceInputsDir     string   `json:"sourceInputsDir"`
	SourceInputsMissing []string `json:"sourceInputsMissing"`
	SourceInputsError   string   `json:"sourceInputsError"`
	CachedKDKPresent    bool     `json:"cachedKDKPresent"`
	CachedKDKPath       string   `json:"cachedKDKPath"`
}

var sourceInputs = [...]struct{ Key, Filename string }{
	{"kernel_repair_efi.tar", "kernel_repair_efi.tar"},
	{"kernel_repair_binding.tar", "kernel_repair_binding.tar"},
	{"intel_commpage_abi.hpp", "intel_commpage_abi.hpp"},
	{"psp_2.0.5", PatcherSupportPkgFilename},
}

func CachedKDKPath(cache string, manifest Manifest) string {
	for _, asset := range manifest.SystemAssets {
		if asset.ID == "kdk" {
			return filepath.Join(cache, asset.Name)
		}
	}
	return filepath.Join(cache, "Kernel_Debug_Kit_26.7.3_build_25G342.dmg")
}

func InspectInputs(dataDir string, manifest Manifest) InputInspection {
	if dataDir == "" {
		return InputInspection{SourceInputsMissing: []string{}, SourceInputsError: "the host did not provide the Golden Gate plugin data directory"}
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return InputInspection{SourceInputsMissing: []string{}, SourceInputsError: err.Error()}
	}
	cache := filepath.Join(dataDir, "cache")
	dir := filepath.Join(cache, "source-inputs")
	missing, err := inspectSourceInputs(dir)
	result := InputInspection{SourceInputsDir: dir, SourceInputsMissing: missing, CachedKDKPath: CachedKDKPath(cache, manifest)}
	if err != nil {
		result.SourceInputsError = err.Error()
	}
	if info, err := os.Stat(result.CachedKDKPath); err == nil {
		result.CachedKDKPresent = info.Mode().IsRegular()
	}
	return result
}

func inspectSourceInputs(dir string) ([]string, error) {
	missing := []string{}
	var checks []error
	for _, input := range sourceInputs {
		info, err := os.Stat(filepath.Join(dir, input.Filename))
		switch {
		case errors.Is(err, os.ErrNotExist), err == nil && !info.Mode().IsRegular():
			missing = append(missing, input.Filename)
		case err != nil:
			checks = append(checks, err)
		}
	}
	if len(checks) > 0 || len(missing) == len(sourceInputs) {
		// On Windows a file in place of an ancestor may appear as a missing child.
		for ancestor := dir; ; ancestor = filepath.Dir(ancestor) {
			info, err := os.Stat(ancestor)
			switch {
			case err == nil && !info.IsDir():
				return missing, fmt.Errorf("%s is not a directory", ancestor)
			case err == nil:
				return missing, errors.Join(checks...)
			case !errors.Is(err, os.ErrNotExist):
				return missing, err
			case filepath.Dir(ancestor) == ancestor:
				return missing, errors.Join(checks...)
			}
		}
	}
	return missing, nil
}

type PreparedInputs struct {
	Files           map[string]string
	ReleaseRoot     *os.Root
	ReleaseMetadata map[string][]byte
}

func PrepareInputs(ctx context.Context, opts BuildOptions, cache string, manifest Manifest, progress func(ProgressEvent)) (_ PreparedInputs, err error) {
	files := map[string]string{
		"kdk":          opts.KDKPath,
		"restore-ipsw": opts.IPSWPath,
	}
	var releaseRoot *os.Root
	var releaseMetadata map[string][]byte
	defer func() {
		if err != nil && releaseRoot != nil {
			releaseRoot.Close()
		}
	}()
	if opts.ReleaseManifestPath != "" {
		files["hao-release"] = opts.ReleaseManifestPath
		if !opts.AllowUnsignedRelease && opts.ReleaseSignaturePath != "" {
			files["hao-release-signature"] = opts.ReleaseSignaturePath
		}
		releaseMetadata = make(map[string][]byte, 2)
		for _, key := range []string{"hao-release", "hao-release-signature"} {
			file := files[key]
			if file == "" {
				continue
			}
			info, err := os.Stat(file)
			if err != nil {
				return PreparedInputs{}, fmt.Errorf("open %s: %w", key, err)
			}
			if !info.Mode().IsRegular() {
				return PreparedInputs{}, fmt.Errorf("%s must be a regular file: %s", key, file)
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				return PreparedInputs{}, fmt.Errorf("read %s: %w", key, err)
			}
			releaseMetadata[key] = raw
		}
		releaseRoot, err = os.OpenRoot(filepath.Dir(opts.ReleaseManifestPath))
		if err != nil {
			return PreparedInputs{}, fmt.Errorf("open release manifest directory: %w", err)
		}
		if err := prepareReleaseAssets(releaseMetadata["hao-release"], releaseRoot, files); err != nil {
			return PreparedInputs{}, err
		}
	} else {
		dir := filepath.Join(cache, "source-inputs")
		missing, err := inspectSourceInputs(dir)
		if err != nil || len(missing) != 0 {
			var problems []string
			if len(missing) != 0 {
				problems = append(problems, "missing required Golden Gate source inputs: "+strings.Join(missing, ", "))
			}
			if err != nil {
				problems = append(problems, err.Error())
			}
			return PreparedInputs{}, fmt.Errorf("%s in %s. Supply matching files, choose a Release Manifest with its assets, or import an existing disk", strings.Join(problems, "; "), dir)
		}
		for _, input := range sourceInputs {
			files[input.Key] = filepath.Join(dir, input.Filename)
		}
	}
	for _, asset := range manifest.SystemAssets {
		if asset.ID != "kdk" {
			continue
		}
		kdk, err := filepath.Abs(opts.KDKPath)
		if err != nil {
			return PreparedInputs{}, err
		}
		digest, err := fileSHA256(ctx, kdk)
		if err != nil {
			return PreparedInputs{}, fmt.Errorf("provide a valid local %s KDK: %w", DefaultDonorBuild, err)
		}
		if !strings.EqualFold(digest, asset.SHA256) {
			err := fmt.Errorf("provide a valid local %s KDK: SHA-256 mismatch for %s", DefaultDonorBuild, opts.KDKPath)
			if relative, relErr := filepath.Rel(filepath.Join(cache, asset.Name), kdk); relErr == nil && relative == "." {
				return PreparedInputs{}, errors.Join(err, os.Remove(kdk))
			}
			return PreparedInputs{}, err
		}
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return PreparedInputs{}, err
	}
	for _, asset := range slices.Concat(manifest.Assets, manifest.SystemAssets) {
		switch asset.ID {
		case "restore-ipsw":
			if !opts.DownloadIPSW && filepath.Clean(opts.IPSWPath) != filepath.Join(cache, path.Base(asset.URL)) {
				continue
			}
		case "hao-patcher", "hao-runtime", "ipsw":
		case "opencore", "lilu", "cryptexfixup", "virtualsmc", "hfsplus", "tahoe-installer":
			if opts.ReleaseManifestPath != "" {
				continue
			}
		default:
			continue
		}
		dest := filepath.Join(cache, path.Base(asset.URL))
		files[asset.ID] = dest
		if _, err := os.Stat(dest); err == nil {
			if asset.SHA256 == "" {
				continue
			}
			digest, err := fileSHA256(ctx, dest)
			if err != nil {
				return PreparedInputs{}, fmt.Errorf("check cached %s: %w", asset.Name, err)
			}
			if strings.EqualFold(digest, asset.SHA256) {
				continue
			}
			if err := os.Remove(dest); err != nil {
				return PreparedInputs{}, fmt.Errorf("remove corrupt cached %s: %w", asset.Name, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return PreparedInputs{}, err
		}
		progress(ProgressEvent{StepDownload, 0, "Downloading " + asset.Name})
		if err := DownloadFile(ctx, nil, asset.URL, dest, asset.SHA256, func(written, total int64) {
			if total > 0 {
				progress(ProgressEvent{StepDownload, int(float64(written) * 100 / float64(total)), ""})
			}
		}); err != nil {
			return PreparedInputs{}, fmt.Errorf("download %s: %w", asset.Name, err)
		}
	}
	info, err := InspectIPSW(files["restore-ipsw"])
	if err != nil {
		return PreparedInputs{}, err
	}
	if !info.Supported {
		return PreparedInputs{}, errors.New(info.Reason)
	}
	return PreparedInputs{Files: files, ReleaseRoot: releaseRoot, ReleaseMetadata: releaseMetadata}, nil
}

func prepareReleaseAssets(data []byte, root *os.Root, files map[string]string) error {
	var release struct {
		Downloads []struct {
			Name json.RawMessage `json:"name"`
			Row  json.RawMessage `json:"row"`
		} `json:"downloads"`
		Assets []struct {
			File json.RawMessage `json:"file"`
		} `json:"assets"`
		Bundle *struct {
			File json.RawMessage `json:"file"`
		} `json:"bundle"`
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return fmt.Errorf("read release manifest: %w", err)
	}

	type attachment struct {
		name, field string
		required    bool
	}
	var declarations []attachment
	add := func(raw json.RawMessage, field string, required bool) error {
		var name string
		if raw != nil && (raw[0] != '"' || json.Unmarshal(raw, &name) != nil) {
			return fmt.Errorf("release manifest %s must be a string", field)
		}
		if !validReleaseFilename(name) {
			return fmt.Errorf("release manifest %s must be a single file name valid on Windows: %q", field, name)
		}
		declarations = append(declarations, attachment{name, field, required})
		return nil
	}
	for i, download := range release.Downloads {
		var row string
		if download.Row != nil && (download.Row[0] != '"' || json.Unmarshal(download.Row, &row) != nil) {
			return fmt.Errorf("release manifest downloads[%d].row must be a string", i)
		}
		if err := add(download.Name, fmt.Sprintf("downloads[%d].name", i), row == "psp_2.0.5"); err != nil {
			return err
		}
	}
	for i, asset := range release.Assets {
		if err := add(asset.File, fmt.Sprintf("assets[%d].file", i), false); err != nil {
			return err
		}
	}
	if release.Bundle != nil {
		if err := add(release.Bundle.File, "bundle.file", false); err != nil {
			return err
		}
	}
	var unique []attachment
	for _, item := range declarations {
		i := slices.IndexFunc(unique, func(other attachment) bool { return strings.EqualFold(other.name, item.name) })
		if i < 0 {
			unique = append(unique, item)
			continue
		}
		if unique[i].name != item.name {
			return fmt.Errorf("release manifest %s file name %q conflicts with %s file name %q", item.field, item.name, unique[i].field, unique[i].name)
		}
		unique[i].required = unique[i].required || item.required
	}
	for _, item := range unique {
		file, err := openLocalReleaseAsset(root, item.name)
		if errors.Is(err, os.ErrNotExist) {
			if item.required {
				return fmt.Errorf("provide a local PatcherSupportPkg 2.0.5 file named %q in %s", item.name, root.Name())
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("open release asset %q: %w", item.name, err)
		}
		file.Close()
		files[ReleaseAssetKeyPrefix+item.name] = filepath.Join(root.Name(), item.name)
	}
	return nil
}

func validReleaseFilename(name string) bool {
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, "/\\:<>\"|?*") ||
		strings.TrimRight(name, " .") != name || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if suffix, found := strings.CutPrefix(base, prefix); found && slices.Contains([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³"}, suffix) {
			return false
		}
	}
	return true
}

func openLocalReleaseAsset(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !isRegularReleaseAsset(info) {
		return nil, fmt.Errorf("expected a regular file without links or reparse points: %s", filepath.Join(root.Name(), name))
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !isRegularReleaseAsset(opened) || !os.SameFile(info, opened) {
		file.Close()
		return nil, fmt.Errorf("release asset changed while opening %s", filepath.Join(root.Name(), name))
	}
	return file, nil
}

func fileSHA256(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, downloadReader{ctx: ctx, src: file}); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}
