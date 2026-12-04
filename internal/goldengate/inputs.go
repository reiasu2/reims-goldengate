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
)

func PrepareInputs(ctx context.Context, opts BuildOptions, cache string, manifest Manifest, progress func(ProgressEvent)) (map[string]string, error) {
	files := map[string]string{
		"kdk":          opts.KDKPath,
		"restore-ipsw": opts.IPSWPath,
	}
	if opts.ReleaseManifestPath != "" {
		files["hao-release"] = opts.ReleaseManifestPath
		if !opts.AllowUnsignedRelease && opts.ReleaseSignaturePath != "" {
			files["hao-release-signature"] = opts.ReleaseSignaturePath
		}
		for _, key := range []string{"hao-release", "hao-release-signature"} {
			if file := files[key]; file != "" {
				if st, err := os.Stat(file); err != nil {
					return nil, fmt.Errorf("open %s: %w", key, err)
				} else if !st.Mode().IsRegular() {
					return nil, fmt.Errorf("%s must be a regular file: %s", key, file)
				}
			}
		}
		data, err := os.ReadFile(opts.ReleaseManifestPath)
		if err != nil {
			return nil, fmt.Errorf("read release manifest: %w", err)
		}
		var release struct {
			Downloads []struct {
				Name string `json:"name"`
			} `json:"downloads"`
		}
		if err := json.Unmarshal(data, &release); err != nil {
			return nil, fmt.Errorf("read release manifest: %w", err)
		}
		for _, asset := range release.Downloads {
			name := asset.Name
			if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:<>\"|?*\x00") || strings.TrimRight(name, " .") != name {
				return nil, fmt.Errorf("release asset name must be a single file name: %q", name)
			}
			file := filepath.Join(filepath.Dir(opts.ReleaseManifestPath), name)
			info, err := os.Lstat(file)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("open release asset %q: %w", name, err)
			}
			if info.Mode().IsRegular() {
				files[ReleaseAssetKeyPrefix+name] = file
			}
		}
	} else {
		var missing []string
		for _, input := range []struct{ key, name string }{
			{"kernel_repair_efi.tar", "kernel_repair_efi.tar"},
			{"kernel_repair_binding.tar", "kernel_repair_binding.tar"},
			{"intel_commpage_abi.hpp", "intel_commpage_abi.hpp"},
			{"psp_2.0.5", PatcherSupportPkgFilename},
		} {
			file := filepath.Join(cache, "source-inputs", input.name)
			info, err := os.Stat(file)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			if err != nil || !info.Mode().IsRegular() {
				missing = append(missing, file)
				continue
			}
			files[input.key] = file
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("missing required Golden Gate source inputs: %s", strings.Join(missing, ", "))
		}
	}
	for _, asset := range manifest.SystemAssets {
		if asset.ID != "kdk" {
			continue
		}
		kdk, err := filepath.Abs(opts.KDKPath)
		if err != nil {
			return nil, err
		}
		digest, err := fileSHA256(ctx, kdk)
		if err != nil {
			return nil, fmt.Errorf("provide a valid local %s KDK: %w", DefaultDonorBuild, err)
		}
		if !strings.EqualFold(digest, asset.SHA256) {
			err := fmt.Errorf("provide a valid local %s KDK: SHA-256 mismatch for %s", DefaultDonorBuild, opts.KDKPath)
			if relative, relErr := filepath.Rel(filepath.Join(cache, asset.Name), kdk); relErr == nil && relative == "." {
				return nil, errors.Join(err, os.Remove(kdk))
			}
			return nil, err
		}
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, err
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
				return nil, fmt.Errorf("check cached %s: %w", asset.Name, err)
			}
			if strings.EqualFold(digest, asset.SHA256) {
				continue
			}
			if err := os.Remove(dest); err != nil {
				return nil, fmt.Errorf("remove corrupt cached %s: %w", asset.Name, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		progress(ProgressEvent{StepDownload, 0, "Downloading " + asset.Name})
		if err := DownloadFile(ctx, nil, asset.URL, dest, asset.SHA256, func(written, total int64) {
			if total > 0 {
				progress(ProgressEvent{StepDownload, int(float64(written) * 100 / float64(total)), ""})
			}
		}); err != nil {
			return nil, fmt.Errorf("download %s: %w", asset.Name, err)
		}
	}
	info, err := InspectIPSW(files["restore-ipsw"])
	if err != nil {
		return nil, err
	}
	if !info.Supported {
		return nil, errors.New(info.Reason)
	}
	return files, nil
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
