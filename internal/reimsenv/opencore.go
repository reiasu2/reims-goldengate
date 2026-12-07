package reimsenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

var firmwareFiles = [...]string{"OVMF_CODE.fd", "OVMF_VARS.fd"}
var kextSetting = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_]*)\s*=\s*("(?:[^"\\]|\\.)*"|'[^']*')\s*(?:#.*)?$`)

func (r Runtime) PrebuiltKexts() (string, []goldengate.RuntimeKext, error) {
	runtimeDir := filepath.Join(r.Dir, "prebuilt")
	var embedded []byte
	for _, base := range []string{runtimeDir, filepath.Join(r.DataDir, "prebuilt")} {
		entries, err := os.ReadDir(base)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		candidates := []string{base}
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), "kexts-") {
				candidates = append(candidates, filepath.Join(base, entry.Name()))
			}
		}
		for _, dir := range candidates {
			kexts, err := readKextSet(dir, runtimeDir)
			if err != nil {
				return "", nil, err
			}
			var files []string
			for _, k := range kexts {
				files = append(files, filepath.Join(dir, k.BundlePath, k.PlistPath))
				if k.ExecutablePath != "" {
					files = append(files, filepath.Join(dir, k.BundlePath, k.ExecutablePath))
				}
			}
			if base != runtimeDir && embedded == nil {
				embedded, err = os.ReadFile(r.Ctl)
				if err != nil {
					return "", nil, err
				}
			}
			ready := true
			for _, path := range files {
				raw, err := os.ReadFile(path)
				if err != nil || len(raw) == 0 || base != runtimeDir && !bytes.Contains(embedded, raw) {
					ready = false
					break
				}
			}
			if ready {
				return dir, kexts, nil
			}
		}
	}
	return "", nil, errors.New("prebuilt Reims GPU kexts for the active runtime are missing")
}

func readKextSet(dir, runtimeDir string) ([]goldengate.RuntimeKext, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "set.toml"))
	if errors.Is(err, os.ErrNotExist) && dir != runtimeDir {
		raw, err = os.ReadFile(filepath.Join(runtimeDir, "set.toml"))
	}
	if errors.Is(err, os.ErrNotExist) {
		// Runtime packages without set.toml carry this set in reims-ctl.
		var kexts []goldengate.RuntimeKext
		for _, name := range []string{"Graft", "ReimsGraphics", "RgfxGate"} {
			kexts = append(kexts, goldengate.RuntimeKext{
				BundlePath: name + ".kext", ExecutablePath: "Contents/MacOS/" + name, PlistPath: "Contents/Info.plist",
				Arch: "x86_64", MinKernel: "20.0.0", Comment: name,
			})
		}
		return kexts, nil
	}
	if err != nil {
		return nil, err
	}
	var kexts []goldengate.RuntimeKext
	var bounds goldengate.RuntimeKext
	current := &bounds
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if section, _, _ := strings.Cut(line, "#"); strings.TrimSpace(section) == "[[kext]]" {
			kexts = append(kexts, goldengate.RuntimeKext{MinKernel: bounds.MinKernel, MaxKernel: bounds.MaxKernel})
			current = &kexts[len(kexts)-1]
			continue
		}
		key, _, _ := strings.Cut(line, "=")
		var field *string
		switch strings.TrimSpace(key) {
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
		default:
			continue
		}
		pair := kextSetting.FindStringSubmatch(line)
		if pair == nil {
			return nil, fmt.Errorf("invalid kext setting %q", line)
		}
		value := pair[2]
		if value[0] == '"' {
			value, err = strconv.Unquote(value)
			if err != nil {
				return nil, err
			}
		} else {
			value = value[1 : len(value)-1]
		}
		*field = value
	}
	if len(kexts) == 0 {
		return nil, errors.New("the runtime kext manifest is empty")
	}
	for _, k := range kexts {
		if !filepath.IsLocal(k.BundlePath) || filepath.Base(k.BundlePath) != k.BundlePath ||
			!strings.HasSuffix(k.BundlePath, ".kext") || !filepath.IsLocal(k.PlistPath) ||
			k.ExecutablePath != "" && !filepath.IsLocal(k.ExecutablePath) {
			return nil, fmt.Errorf("invalid path in runtime kext %q", k.BundlePath)
		}
	}
	return kexts, nil
}

func (r Runtime) prepareOpenCore(ctx context.Context, req ImportRequest, stage string, validateEFI func(string) error) (boot, efi string, err error) {
	useImage := req.OpenCorePath != "" && !req.InjectReimsGPU && req.ShowBootMenu == nil
	if !useImage && req.EFIDir != "" {
		efi = filepath.Join(stage, "boot")
		if err := copyTree(ctx, req.EFIDir, "EFI", filepath.Join(efi, "EFI")); err != nil {
			return "", "", err
		}
	} else if !useImage && req.OpenCorePath != "" {
		efi, err = r.extractOpenCoreEFI(ctx, req.OpenCorePath, stage)
		if err != nil {
			return "", "", err
		}
	}
	if efi != "" {
		if err := validateEFI(efi); err != nil {
			return "", "", err
		}
		if req.ShowBootMenu != nil {
			if _, _, err := configureOpenCoreBootMenu(efi, *req.ShowBootMenu); err != nil {
				return "", "", err
			}
		}
		if err := goldengate.EnsureAPFSConfigInEFI(efi); err != nil {
			return "", "", err
		}
	}
	if req.InjectReimsGPU {
		prebuilt, kexts, err := r.PrebuiltKexts()
		if err != nil {
			return "", "", err
		}
		oc := filepath.Join(efi, "EFI", "OC")
		plist := filepath.Join(oc, "config.plist")
		raw, err := os.ReadFile(plist)
		if err != nil {
			return "", "", err
		}
		updated, err := goldengate.InjectRuntimeKexts(raw, kexts)
		if err != nil {
			return "", "", err
		}
		for _, kext := range kexts {
			dest := filepath.Join(oc, "Kexts", kext.BundlePath)
			if err := os.RemoveAll(dest); err != nil {
				return "", "", err
			}
			if err := copyTree(ctx, prebuilt, kext.BundlePath, dest); err != nil {
				return "", "", err
			}
		}
		if err := os.WriteFile(plist, updated, 0o600); err != nil {
			return "", "", err
		}
	}
	firmware := req.OVMFDir
	if firmware == "" && req.OpenCorePath != "" {
		imageDir := filepath.Dir(req.OpenCorePath)
		if !req.InjectReimsGPU || exists(filepath.Join(imageDir, firmwareFiles[0])) && exists(filepath.Join(imageDir, firmwareFiles[1])) {
			firmware = imageDir
		}
	}
	if firmware == "" {
		firmware = r.FirmwareDir
	}
	if firmware == "" {
		template := filepath.Join(stage, "template.img")
		if _, err := r.Tool(ctx, "", r.Util, "opencore", "-o", template); err != nil {
			return "", "", err
		}
		if err := os.Remove(template); err != nil {
			return "", "", err
		}
		firmware = stage
	}
	for _, name := range firmwareFiles {
		source := filepath.Join(firmware, name)
		if st, err := os.Stat(source); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return "", "", fmt.Errorf("missing firmware %s", source)
		}
		if firmware != stage {
			if err := copyFile(ctx, source, filepath.Join(stage, name)); err != nil {
				return "", "", err
			}
		}
	}
	boot = filepath.Join(stage, openCoreImage)
	if useImage {
		subdir := filepath.Join(stage, "opencore-source")
		if err := os.Mkdir(subdir, 0o700); err != nil {
			return "", "", err
		}
		source := filepath.Join(subdir, filepath.Base(req.OpenCorePath))
		if err := copyFile(ctx, req.OpenCorePath, source); err != nil {
			return "", "", err
		}
		return boot, "", r.convertDisk(ctx, source, boot, true)
	}
	return boot, efi, r.packOpenCoreEFI(ctx, stage, efi, boot, false)
}

func (r Runtime) packOpenCoreEFI(ctx context.Context, stage, efi, boot string, requireESP bool) error {
	rawPath := filepath.Join(stage, "efi.img")
	// QEMU's vvfat appends forward slashes when walking the tree, which Windows rejects under \\?\.
	fatDir := efi
	if strings.HasPrefix(efi, `\\?\`) {
		temp, err := os.MkdirTemp("", "goldengate-efi-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(temp)
		if err := copyTree(ctx, efi, "EFI", filepath.Join(temp, "EFI")); err != nil {
			return err
		}
		fatDir = temp
	}
	if _, err := r.Tool(ctx, "", r.QemuImg, "convert", "-O", "raw", "fat:"+filepath.ToSlash(fatDir), rawPath); err != nil {
		return err
	}
	gptPath := filepath.Join(stage, "efi-gpt.img")
	wrapped, err := goldengate.WrapMBRFATAsGPTESP(rawPath, gptPath)
	if err != nil {
		return fmt.Errorf("wrap OpenCore EFI partition: %w", err)
	}
	if wrapped {
		return r.convertDisk(ctx, gptPath, boot, true)
	}
	if requireESP {
		return errors.New("temporary donor OpenCore must contain a GPT EFI System Partition")
	}
	raw, err := os.OpenFile(rawPath, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	// Keep the legacy conversion for synthetic images from the test tool.
	_, err = raw.WriteAt([]byte{0xef}, 446+4)
	if err := errors.Join(err, raw.Close()); err != nil {
		return err
	}
	return r.convertDisk(ctx, rawPath, boot, true)
}

func (r Runtime) extractOpenCoreEFI(ctx context.Context, imagePath, stage string) (string, error) {
	return r.extractEFI(ctx, imagePath, stage, goldengate.ExtractEFIFromRawImage)
}

func (r Runtime) extractEFI(ctx context.Context, imagePath, stage string, extract func(string, string) error) (string, error) {
	format, err := inspectDisk(ctx, r, imagePath, true)
	if err != nil {
		return "", err
	}
	raw := imagePath
	if format != "raw" {
		raw = filepath.Join(stage, "opencore-source.raw")
		if _, err := r.Tool(ctx, "", r.QemuImg, "convert", "-f", format, "-O", "raw", imagePath, raw); err != nil {
			return "", err
		}
	}
	efi := filepath.Join(stage, "boot")
	if err := extract(raw, efi); err != nil {
		return "", fmt.Errorf("extract EFI from %s: %w", imagePath, err)
	}
	return efi, nil
}

func (r Runtime) convertDisk(ctx context.Context, source, dest string, openCore bool) error {
	format, err := inspectDisk(ctx, r, source, openCore)
	if err != nil {
		return err
	}
	_, err = r.Tool(ctx, "", r.QemuImg, "convert", "-f", format, "-O", "qcow2", source, dest)
	return err
}

func copyTree(ctx context.Context, source, name, dest string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), name, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(name, filepath.FromSlash(path))
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported EFI file %q", path)
		}
		in, err := root.Open(path)
		if err != nil {
			return err
		}
		return errors.Join(copyFileData(ctx, in, target), in.Close())
	})
}

func copyFile(ctx context.Context, source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	return errors.Join(copyFileData(ctx, in, target), in.Close())
}

func copyFileData(ctx context.Context, in *os.File, target string) error {
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file: %s", in.Name())
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, contextReader{ctx, in})
	return errors.Join(err, out.Close())
}

type contextReader struct {
	ctx context.Context
	in  io.Reader
}

func (r contextReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(data)
}
