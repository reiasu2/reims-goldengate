package reimsenv

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type embeddedKextFile struct {
	path   string
	data   []byte
	length int
	sha256 string
}

type embeddedKext struct {
	goldengate.RuntimeKext
	files []embeddedKextFile
}

var errNoEmbeddedPEKexts = errors.New("no embedded x86-64 reims-vgpu kext set found in PE executable")

type peSectionView struct {
	name            string
	characteristics uint32
	va              uint64
	data            []byte
}

type peImageView struct {
	sections []peSectionView
	minVA    uint64
	maxVA    uint64
}

func openPEImageView(raw []byte) (*peImageView, error) {
	file, err := pe.NewFile(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opt, ok := file.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return nil, errors.New("not a 64-bit PE executable")
	}
	view := &peImageView{minVA: ^uint64(0)}
	for _, sec := range file.Sections {
		if sec.Size == 0 || uint64(sec.Offset) >= uint64(len(raw)) {
			continue
		}
		limit := uint64(sec.Size)
		if sec.VirtualSize > 0 && uint64(sec.VirtualSize) < limit {
			limit = uint64(sec.VirtualSize)
		}
		if uint64(sec.Offset)+limit > uint64(len(raw)) {
			limit = uint64(len(raw)) - uint64(sec.Offset)
		}
		if limit == 0 {
			continue
		}
		va := opt.ImageBase + uint64(sec.VirtualAddress)
		if va < view.minVA {
			view.minVA = va
		}
		if end := va + limit; end > view.maxVA {
			view.maxVA = end
		}
		view.sections = append(view.sections, peSectionView{
			name:            sec.Name,
			characteristics: sec.Characteristics,
			va:              va,
			data:            raw[sec.Offset : uint64(sec.Offset)+limit],
		})
	}
	return view, nil
}

func isPEDataScanSection(sec peSectionView) bool {
	const imageScnMemExecute = 0x20000000
	if sec.characteristics&imageScnMemExecute != 0 {
		return false
	}
	switch sec.name {
	case ".text", ".pdata", ".reloc", ".rsrc", ".idata", ".edata", ".tls":
		return false
	}
	return !strings.HasPrefix(sec.name, ".debug")
}

func (v *peImageView) readSlice(va, length uint64) ([]byte, bool) {
	if length == 0 || length > 32<<20 {
		return nil, false
	}
	for _, sec := range v.sections {
		if va >= sec.va && va-sec.va <= uint64(len(sec.data)) {
			off := va - sec.va
			if length <= uint64(len(sec.data))-off {
				return sec.data[off : off+length], true
			}
		}
	}
	return nil, false
}

func (v *peImageView) readASCII(va, length, maxLen uint64) (string, bool) {
	if length == 0 || length > maxLen {
		return "", false
	}
	raw, ok := v.readSlice(va, length)
	if !ok {
		return "", false
	}
	for _, b := range raw {
		if b < 0x20 || b >= 0x7f {
			return "", false
		}
	}
	return string(raw), true
}

func parseDarwinKernelBound(text string) ([3]uint64, bool) {
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		return [3]uint64{}, false
	}
	var out [3]uint64
	for i, part := range parts {
		if part == "" {
			return [3]uint64{}, false
		}
		v, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			return [3]uint64{}, false
		}
		out[i] = v
	}
	return out, true
}

func isValidDarwinKernelBound(text string) bool {
	_, ok := parseDarwinKernelBound(text)
	return ok
}

func compareDarwinKernelBounds(a, b string) int {
	va, _ := parseDarwinKernelBound(a)
	vb, _ := parseDarwinKernelBound(b)
	for i := range 3 {
		if va[i] < vb[i] {
			return -1
		}
		if va[i] > vb[i] {
			return 1
		}
	}
	return 0
}

func isValidMachOX8664(raw []byte) bool {
	if len(raw) < 32 {
		return false
	}
	magic := binary.LittleEndian.Uint32(raw[0:4])
	cpuType := binary.LittleEndian.Uint32(raw[4:8])
	ncmds := binary.LittleEndian.Uint32(raw[16:20])
	sizeofcmds := binary.LittleEndian.Uint32(raw[20:24])
	return magic == 0xfeedfacf && cpuType == 0x01000007 && ncmds > 0 && uint64(32)+uint64(sizeofcmds) <= uint64(len(raw))
}

func isValidKextInfoPlist(raw []byte, expectedBundleID string) bool {
	if !bytes.Contains(raw, []byte("<plist")) || !bytes.Contains(raw, []byte("</plist>")) {
		return false
	}
	if !bytes.Contains(raw, []byte("<key>CFBundleIdentifier</key>")) {
		return false
	}
	return expectedBundleID == "" || bytes.Contains(raw, []byte("<string>"+expectedBundleID+"</string>"))
}

func (v *peImageView) parseKextFilesSlice(ptr, count uint64) ([]embeddedKextFile, bool) {
	if count == 0 || count > 64 {
		return nil, false
	}
	table, ok := v.readSlice(ptr, count*32)
	if !ok {
		return nil, false
	}
	files := make([]embeddedKextFile, 0, count)
	seen := make([]string, 0, count)
	for i := uint64(0); i < count; i++ {
		off := i * 32
		aPtr := binary.LittleEndian.Uint64(table[off : off+8])
		aLen := binary.LittleEndian.Uint64(table[off+8 : off+16])
		bPtr := binary.LittleEndian.Uint64(table[off+16 : off+24])
		bLen := binary.LittleEndian.Uint64(table[off+24 : off+32])
		var relPath string
		var data []byte
		if p, ok := v.readASCII(aPtr, aLen, 256); ok && validEmbeddedRelPath(p) {
			if raw, ok := v.readSlice(bPtr, bLen); ok {
				relPath, data = p, raw
			}
		}
		if relPath == "" {
			if p, ok := v.readASCII(bPtr, bLen, 256); ok && validEmbeddedRelPath(p) {
				if raw, ok := v.readSlice(aPtr, aLen); ok {
					relPath, data = p, raw
				}
			}
		}
		if relPath == "" || len(data) == 0 {
			return nil, false
		}
		norm := strings.ToLower(relPath)
		if slices.Contains(seen, norm) {
			return nil, false
		}
		seen = append(seen, norm)
		files = append(files, embeddedKextFile{
			path:   relPath,
			data:   data,
			length: len(data),
			sha256: fmt.Sprintf("%x", sha256.Sum256(data)),
		})
	}
	return files, true
}

func validEmbeddedRelPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) {
		return false
	}
	cleaned := path.Clean(rel)
	if cleaned != rel || cleaned == "." || strings.HasPrefix(cleaned, "../") || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return false
	}
	return true
}

type parsedPEKext struct {
	kext      embeddedKext
	filesSlot int
	execSlot  int
	boundMask uint8
}

func (v *peImageView) parseKextStruct(raw []byte, bundleSlot int, expectedBundle, expectedBundleID string) (parsedPEKext, bool) {
	if len(raw) < 80 {
		return parsedPEKext{}, false
	}
	var slots [5][2]uint64
	for i := range 5 {
		slots[i][0] = binary.LittleEndian.Uint64(raw[i*16 : i*16+8])
		slots[i][1] = binary.LittleEndian.Uint64(raw[i*16+8 : i*16+16])
	}
	bundle, ok := v.readASCII(slots[bundleSlot][0], slots[bundleSlot][1], 128)
	if !ok || bundle != expectedBundle {
		return parsedPEKext{}, false
	}
	var files []embeddedKextFile
	filesSlot := -1
	for i := range 5 {
		if i == bundleSlot {
			continue
		}
		if parsed, ok := v.parseKextFilesSlice(slots[i][0], slots[i][1]); ok {
			if filesSlot >= 0 {
				return parsedPEKext{}, false
			}
			files, filesSlot = parsed, i
		}
	}
	if filesSlot < 0 {
		return parsedPEKext{}, false
	}
	var executablePath string
	execSlot := -1
	for i := range 5 {
		if i == bundleSlot || i == filesSlot {
			continue
		}
		if slots[i][0] == 0 {
			continue
		}
		s, ok := v.readASCII(slots[i][0], slots[i][1], 256)
		if !ok {
			return parsedPEKext{}, false
		}
		if slices.ContainsFunc(files, func(f embeddedKextFile) bool { return f.path == s }) {
			if execSlot >= 0 {
				return parsedPEKext{}, false
			}
			executablePath, execSlot = s, i
		}
	}
	if execSlot < 0 || !strings.HasPrefix(executablePath, "Contents/MacOS/") {
		return parsedPEKext{}, false
	}
	var bounds []string
	var boundMask uint8
	for i := range 5 {
		if i == bundleSlot || i == filesSlot || i == execSlot {
			continue
		}
		if slots[i][0] == 0 {
			if slots[i][1] != 0 {
				return parsedPEKext{}, false
			}
			continue
		}
		s, ok := v.readASCII(slots[i][0], slots[i][1], 32)
		if !ok || !isValidDarwinKernelBound(s) {
			return parsedPEKext{}, false
		}
		bounds = append(bounds, s)
		boundMask |= 1 << uint(i)
	}
	if len(bounds) > 2 {
		return parsedPEKext{}, false
	}
	minKernel, maxKernel := "", ""
	if len(bounds) == 1 {
		minKernel = bounds[0]
	} else if len(bounds) == 2 {
		minKernel, maxKernel = bounds[0], bounds[1]
		if compareDarwinKernelBounds(minKernel, maxKernel) > 0 {
			minKernel, maxKernel = maxKernel, minKernel
		}
	}
	var hasPlist, hasExec bool
	for _, f := range files {
		if f.path == "Contents/Info.plist" {
			if !isValidKextInfoPlist(f.data, expectedBundleID) {
				return parsedPEKext{}, false
			}
			hasPlist = true
		}
		if f.path == executablePath {
			if !isValidMachOX8664(f.data) {
				return parsedPEKext{}, false
			}
			hasExec = true
		}
	}
	if !hasPlist || !hasExec {
		return parsedPEKext{}, false
	}
	return parsedPEKext{
		kext: embeddedKext{
			RuntimeKext: goldengate.RuntimeKext{
				BundlePath:     bundle,
				ExecutablePath: executablePath,
				PlistPath:      "Contents/Info.plist",
				Arch:           "x86_64",
				MinKernel:      minKernel,
				MaxKernel:      maxKernel,
				Comment:        strings.TrimSuffix(bundle, ".kext"),
			},
			files: files,
		},
		filesSlot: filesSlot,
		execSlot:  execSlot,
		boundMask: boundMask,
	}, true
}

func embeddedKextSetFingerprint(set []embeddedKext) string {
	h := sha256.New()
	for _, k := range set {
		fmt.Fprintf(h, "%s|%s|%s|%s\n", k.BundlePath, k.ExecutablePath, k.MinKernel, k.MaxKernel)
		for _, f := range k.files {
			fmt.Fprintf(h, "  %s:%d:%s\n", f.path, f.length, f.sha256)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// extractPEKextSet locates the embedded x86-64 guest/prebuilt kext set inside
// any Windows PE64 reims-ctl executable built by reims-vgpu (crates/reims-ctl/build.rs).
// This allows future reims-vgpu runtime releases without standalone prebuilt/
// directories to work offline without hardcoding release-specific offsets or hashes.
func extractPEKextSet(ctl []byte) ([]embeddedKext, error) {
	view, err := openPEImageView(ctl)
	if err != nil {
		return nil, errNoEmbeddedPEKexts
	}
	expected := [3]struct{ bundle, id string }{
		{"Graft.kext", "ai.aneesiqbal.graft"},
		{"ReimsGraphics.kext", "ai.aneesiqbal.ReimsGraphics"},
		{"RgfxGate.kext", "ai.aneesiqbal.RgfxGate"},
	}
	var found []embeddedKext
	var foundDigest string
	for _, sec := range view.sections {
		if len(sec.data) < 240 || !isPEDataScanSection(sec) {
			continue
		}
		for off := 0; off+16 <= len(sec.data); off += 8 {
			length := binary.LittleEndian.Uint64(sec.data[off+8 : off+16])
			if length != uint64(len(expected[0].bundle)) {
				continue
			}
			ptr := binary.LittleEndian.Uint64(sec.data[off : off+8])
			if ptr < view.minVA || ptr >= view.maxVA {
				continue
			}
			name, ok := view.readASCII(ptr, length, 32)
			if !ok || name != expected[0].bundle {
				continue
			}
			var best []embeddedKext
			bestUniform := false
			for bundleSlot := range 5 {
				base := off - bundleSlot*16
				if base < 0 || base+240 > len(sec.data) {
					continue
				}
				parsed := make([]parsedPEKext, 0, 3)
				valid := true
				for i, spec := range expected {
					item, ok := view.parseKextStruct(sec.data[base+i*80:base+(i+1)*80], bundleSlot, spec.bundle, spec.id)
					if !ok {
						valid = false
						break
					}
					if i > 0 && (item.filesSlot != parsed[0].filesSlot || item.execSlot != parsed[0].execSlot) {
						valid = false
						break
					}
					parsed = append(parsed, item)
				}
				if !valid {
					continue
				}
				uniform := parsed[0].boundMask == parsed[1].boundMask && parsed[1].boundMask == parsed[2].boundMask
				if best != nil && bestUniform && !uniform {
					continue
				}
				candidate := []embeddedKext{parsed[0].kext, parsed[1].kext, parsed[2].kext}
				if best == nil || (!bestUniform && uniform) {
					best, bestUniform = candidate, uniform
				}
			}
			if best == nil {
				continue
			}
			digest := embeddedKextSetFingerprint(best)
			if found == nil {
				found, foundDigest = best, digest
			} else if foundDigest != digest {
				return nil, errors.New("reims-ctl contains multiple conflicting embedded x86-64 kext sets")
			}
		}
	}
	if found == nil {
		return nil, errNoEmbeddedPEKexts
	}
	return found, nil
}
