package goldengate

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const commpageBundle = "EFI/OC/Kexts/IntelCommpage.kext"
const commpageBinary = commpageBundle + "/Contents/MacOS/IntelCommpage"

var repairEFIPaths = map[string]bool{
	"build.json": false, "EFI": true, "EFI/OC": true, "EFI/OC/config.plist": false,
	"EFI/OC/Kexts": true, commpageBundle: true, commpageBundle + "/Contents": true,
	commpageBundle + "/Contents/Info.plist": false, commpageBundle + "/Contents/MacOS": true,
	commpageBinary: false, commpageBundle + "/Contents/_CodeSignature": true,
	commpageBundle + "/Contents/_CodeSignature/CodeResources": false,
}
var repairBindingPaths = map[string]bool{"profile.json": false, "metadata-review.json": false}

type repairEntry struct {
	mode int64
	dir  bool
	sha  string
	data []byte
}

type repairTree map[string]repairEntry

func readRepairArchive(ctx context.Context, root *os.Root, file string, allowed map[string]bool) (repairTree, error) {
	f, err := openLocalReleaseAsset(root, file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxGeneratedTar {
		return nil, errors.New("repair archive exceeds 48 MiB")
	}
	src := downloadReader{ctx, f}
	r := tar.NewReader(src)
	tree := repairTree{}
	rootEntry := false
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
		dir := h.Typeflag == tar.TypeDir
		if h.Linkname != "" || len(h.PAXRecords) != 0 || h.Mode & ^int64(0o755) != 0 ||
			(dir && (h.Size != 0 || h.Mode&0o500 != 0o500)) || (!dir && h.Typeflag != tar.TypeReg) {
			return nil, fmt.Errorf("invalid repair mode or member type for %q", h.Name)
		}
		if (h.Name == "./" || h.Name == ".") && !rootEntry && dir {
			rootEntry = true
			continue
		}
		wantDir, ok := allowed[name]
		if _, seen := tree[name]; !ok || seen || wantDir != dir || (!dir && (h.Size <= 0 || h.Size > maxGeneratedTar)) {
			return nil, fmt.Errorf("unexpected or duplicate repair member %q", h.Name)
		}
		if name == commpageBinary && h.Mode&0o100 == 0 {
			return nil, errors.New("IntelCommpage requires an executable POSIX mode")
		}
		item := repairEntry{mode: h.Mode, dir: dir}
		if !dir {
			raw, err := io.ReadAll(r)
			if err != nil {
				return nil, err
			}
			item.sha = shaString(string(raw))
			if !strings.HasPrefix(name, commpageBundle+"/") {
				if name != "profile.json" && h.Size > maxGeneratedJSON {
					return nil, fmt.Errorf("repair metadata too large: %s", name)
				}
				item.data = raw
			}
		}
		tree[name] = item
	}
	if len(tree) != len(allowed) {
		return nil, errors.New("incomplete repair archive")
	}
	return tree, nil
}

func (tree repairTree) rowSHA256() string {
	// lock.py content_sha256 visits sorted siblings before descending into
	// each sorted directory, and leaves out the mode of the root itself.
	var manifest strings.Builder
	var walk func(string)
	walk = func(dir string) {
		var dirs []string
		for _, name := range slices.Sorted(maps.Keys(tree)) {
			if path.Dir(name) != dir {
				continue
			}
			entry := tree[name]
			body := "file " + entry.sha
			if entry.dir {
				body = "dir"
				dirs = append(dirs, name)
			}
			fmt.Fprintf(&manifest, "%s %04o %s\n", name, entry.mode, body)
		}
		for _, name := range dirs {
			walk(name)
		}
	}
	walk(".")
	return shaString(manifest.String())
}

type repairCapture struct {
	Collection string `json:"collection_sha256"`
	UUID       string `json:"kernel_uuid"`
}

var abiTargetUUID = regexp.MustCompile(`(?m)^static const unsigned char target_uuid\[\] = \{([0-9,]+)\};$`)

func validateABIHeader(root *os.Root, expectedUUID string) error {
	file, err := openLocalReleaseAsset(root, "intel_commpage_abi.hpp")
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxGeneratedJSON+1))
	if err != nil {
		return err
	}
	match := abiTargetUUID.FindAllSubmatch(data, 2)
	if len(data) > maxGeneratedJSON || len(match) != 1 {
		return errors.New("invalid IntelCommpage ABI target UUID definition")
	}
	parts := strings.Split(string(match[0][1]), ",")
	if len(parts) != 16 {
		return errors.New("invalid IntelCommpage ABI target UUID length")
	}
	var uuid [16]byte
	for i, part := range parts {
		value, err := strconv.ParseUint(part, 10, 8)
		if err != nil {
			return errors.New("invalid IntelCommpage ABI target UUID byte")
		}
		uuid[i] = byte(value)
	}
	if hex.EncodeToString(uuid[:]) != expectedUUID {
		return errors.New("IntelCommpage ABI header targets another kernel")
	}
	return nil
}

func validateRepairArchives(ctx context.Context, root *os.Root, p generatedProvenance) error {
	if err := validateABIHeader(root, p.Proof.KernelUUID); err != nil {
		return err
	}
	efi, err := readRepairArchive(ctx, root, "kernel_repair_efi.tar", repairEFIPaths)
	if err != nil {
		return err
	}
	binding, err := readRepairArchive(ctx, root, "kernel_repair_binding.tar", repairBindingPaths)
	if err != nil {
		return err
	}
	for row, actual := range map[string]string{"kernel_repair_efi": efi.rowSHA256(), "kernel_repair_binding": binding.rowSHA256()} {
		if expected := p.Rows[row].New; expected != actual {
			return fmt.Errorf("%s POSIX row hash mismatch: expected=%s actual=%s", row, expected, actual)
		}
	}
	pr := p.Proof
	var metadataReview []json.RawMessage
	if binding["profile.json"].sha != pr.ProfileSHA || binding["metadata-review.json"].sha != pr.MetadataReviewSHA ||
		json.Unmarshal(binding["metadata-review.json"].data, &metadataReview) != nil || metadataReview == nil {
		return errors.New("binding profile or metadata review differs from provenance")
	}
	var profile struct {
		Schema     int               `json:"schema"`
		Header     string            `json:"abi_header_sha256"`
		Reference  string            `json:"reference_collection_sha256"`
		Metadata   string            `json:"metadata_collection_sha256"`
		CaptureSHA string            `json:"reference_capture_sha256"`
		Capture    repairCapture     `json:"reference_capture"`
		Payload    map[string]string `json:"payload_files"`
		Members    map[string]struct {
			UUID string `json:"uuid"`
		} `json:"members"`
		Patches []struct {
			Comment     string `json:"comment"`
			Identifier  string `json:"identifier"`
			SHA         string `json:"sha256"`
			Replacement string `json:"replacement_sha256"`
		} `json:"patches"`
	}
	if err := json.Unmarshal(binding["profile.json"].data, &profile); err != nil {
		return fmt.Errorf("read binding profile: %w", err)
	}
	var build struct {
		Inputs struct {
			Early struct {
				CaptureSHA string        `json:"capture_sha256"`
				Capture    repairCapture `json:"capture"`
			} `json:"early_vm_repair"`
		} `json:"inputs"`
	}
	if err := json.Unmarshal(efi["build.json"].data, &build); err != nil {
		return fmt.Errorf("read repairs build record: %w", err)
	}
	wantCapture := repairCapture{pr.BootstrapSHA, pr.KernelUUID}
	if profile.Schema != 2 || profile.Header != pr.HeaderSHA || profile.Reference != pr.BootstrapSHA ||
		profile.Metadata != pr.MetadataSHA || profile.CaptureSHA != pr.CaptureSHA || profile.Capture != wantCapture ||
		build.Inputs.Early.Capture != wantCapture || build.Inputs.Early.CaptureSHA != pr.CaptureSHA ||
		profile.Members["com.apple.kernel"].UUID != pr.KernelUUID {
		return errors.New("binding profile, header or boot collection identities differ")
	}
	payload, kext := map[string]string{}, map[string]string{}
	for name, member := range efi {
		if !member.dir {
			payload[name] = member.sha
			if strings.HasPrefix(name, commpageBundle+"/") {
				kext[name] = member.sha
			}
		}
	}
	if !maps.Equal(profile.Payload, payload) || !maps.Equal(pr.Kext, kext) {
		return errors.New("binding profile payload or kext digest mismatch")
	}
	config, err := readPlist(bytes.NewReader(efi["EFI/OC/config.plist"].data))
	if err != nil {
		return err
	}
	kernel := config["Kernel"]
	if kernel == nil {
		return errors.New("repair config has no Kernel section")
	}
	sections, err := kernel.dict()
	if err != nil {
		return err
	}
	patches, add := sections["Patch"], sections["Add"]
	if patches == nil || patches.name != "array" || len(patches.children) != 4 || len(profile.Patches) != 4 ||
		add == nil || add.name != "array" || len(add.children) != 1 {
		return errors.New("expected four early-VM repairs and one IntelCommpage entry")
	}
	commpage, err := add.children[0].dict()
	if err != nil {
		return err
	}
	has := func(values map[string]*plistElement, key, value string) bool {
		return values[key] != nil && values[key].text == value
	}
	if !has(commpage, "BundlePath", "IntelCommpage.kext") || !has(commpage, "Arch", "x86_64") ||
		!has(commpage, "ExecutablePath", "Contents/MacOS/IntelCommpage") ||
		!has(commpage, "PlistPath", "Contents/Info.plist") || commpage["Enabled"] == nil || commpage["Enabled"].name != "true" {
		return errors.New("invalid IntelCommpage Kernel.Add")
	}
	for i, patch := range patches.children {
		dict, err := patch.dict()
		if err != nil {
			return err
		}
		pin := profile.Patches[i]
		find, replace := dict["Find"], dict["Replace"]
		if pin.Comment == "" || pin.Identifier == "" || !has(dict, "Comment", pin.Comment) || !has(dict, "Identifier", pin.Identifier) ||
			plistDataSHA(find) != pin.SHA || plistDataSHA(replace) != pin.Replacement || !isSHA(pin.SHA) || !isSHA(pin.Replacement) {
			return fmt.Errorf("repair config patch %d does not match binding profile", i)
		}
	}
	return nil
}

func plistDataSHA(value *plistElement) string {
	if value == nil || value.name != "data" {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(value.text), ""))
	if err != nil || len(data) == 0 {
		return ""
	}
	return shaString(string(data))
}
