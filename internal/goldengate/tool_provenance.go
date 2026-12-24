package goldengate

import (
	"fmt"
	"regexp"
	"strings"
)

const oclpTree = "77b788410c4d5d73029d1c3845305eecd8d169eb"

type donorToolPin struct {
	SHA   string   `json:"sha"`
	Files []string `json:"files"`
}

var donorToolPins = map[string]donorToolPin{
	"common/fl":                              {"b4fb876f0d60f5f63c274fa9115be1196575b0f5f1037fa94b23f53ca8f7140e", []string{"fl"}},
	"common/ripatch":                         {"58442e9f6f6bf209514070ebaa39a395c664339f1577a677b588a5d23b58da4a", []string{"ripatch", "build.json"}},
	"common/oclp_source":                     {"ff509df01f179a2d4281372115d6e637a11fa76e2fb7cdb1c643b30f9fc91e08", []string{"oclp-source.tar", "LICENSE.txt", "build.json"}},
	"common/codeid_carrier":                  {"16120d970182b199587ceb963fe718d907eca038826126097e18a30db7e7cb7d", []string{"carrier.o", "libhao_codeid.a", "build.json"}},
	"golden/26B131/display_state_shim":       {"187c53cd08ac6ab27ece99fb1fdd8d154e7153b5d85f7e0dffdc0ba876c8d636", []string{"dss_shim.dylib"}},
	"golden/26B131/corewifi_compat":          {"ce944f715e31d8eec567f811c2b903be3bdb99b8a870bccb63b5a3b5b67c708b", []string{"corewifi_compat.dylib"}},
	"golden/26B131/windowserver_filter_shim": {"6cc11d3b15a93ef971448dd6bcfdecc23b3775d2573fc6a9d639cdf6e4653cf0", []string{"windowserver_filter.dylib"}},
	"25G342/corespotlight_compat_shim":       {"7f7f5fcc7a732a7bcc04401ce8adf8361f15d6d41c64ab7b078ccbdb8e509200", []string{"corespotlight_compat.dylib"}},
}

type ToolProvenance struct {
	OperationID, PatcherCommit, PatcherSHA256, SyntheticHEAD, SourceKind string
	Compiler, Linker, SDK, SDKBuild, Git, Python                         string
	Rows                                                                 []ToolProvenanceRow
}

type ToolProvenanceRow struct {
	Path, OldSHA256, NewSHA256, SourceCommit, SourceTree, Command, DeploymentTarget string
	Files                                                                           map[string]ToolProvenanceFile
	Checks                                                                          map[string]bool
}

type ToolProvenanceFile struct {
	SHA256 string
	Mode   uint32
}

var gitObjectID = regexp.MustCompile(`^[a-f0-9]{40}$`)

func toolPinsFor(build string) map[string]donorToolPin {
	if build == DefaultBuild {
		return donorToolPins
	}
	pins := make(map[string]donorToolPin, len(donorToolPins))
	for row, pin := range donorToolPins {
		pins[strings.Replace(row, "golden/"+DefaultBuild+"/", "golden/"+build+"/", 1)] = pin
	}
	return pins
}

func (p ToolProvenance) validate(operationID, build string) error {
	pins := toolPinsFor(build)
	if operationID == "" || p.OperationID != operationID || p.PatcherCommit != haoPatcherCommit ||
		p.PatcherSHA256 != haoPatcherSHA || p.SourceKind != "verified-archive-with-synthetic-git-baseline" ||
		!gitObjectID.MatchString(p.SyntheticHEAD) || p.SyntheticHEAD == haoPatcherCommit ||
		!strings.Contains(p.Compiler, "clang version") || p.Linker == "" || p.SDK == "" || p.SDKBuild == "" ||
		!strings.HasPrefix(p.Git, "git version ") || p.Python != "3.14.10" || len(p.Rows) != len(donorToolPins) {
		return fmt.Errorf("invalid tool provenance session, source or toolchain identity")
	}
	seen := make(map[string]bool, len(p.Rows))
	for _, row := range p.Rows {
		pin, ok := pins[row.Path]
		if !ok || seen[row.Path] || row.OldSHA256 != pin.SHA || !isSHA(row.NewSHA256) ||
			len(row.Files) != len(pin.Files) || row.Command == "" || !row.Checks["replay"] || !row.Checks["layout"] {
			return fmt.Errorf("invalid tool provenance row %q", row.Path)
		}
		seen[row.Path] = true
		for _, name := range pin.Files {
			file := row.Files[name]
			mode := uint32(0o644)
			if name == "fl" || name == "ripatch" || strings.HasSuffix(name, ".dylib") {
				mode = 0o755
			}
			if !isSHA(file.SHA256) || file.Mode != mode {
				return fmt.Errorf("invalid tool provenance file %q in %q", name, row.Path)
			}
		}
		if row.Path != "common/codeid_carrier" && row.Files[pin.Files[0]].SHA256 != row.NewSHA256 {
			return fmt.Errorf("tool provenance row %q disagrees with the file digest", row.Path)
		}
		switch row.Path {
		case "common/oclp_source":
			if row.SourceCommit != oclpCommit || row.SourceTree != oclpTree || row.NewSHA256 != pin.SHA || !row.Checks["frozenPin"] {
				return fmt.Errorf("OCLP tool provenance does not match the frozen source pin")
			}
		case "common/codeid_carrier":
			if row.SourceCommit != codeidRuntimeCommit || !row.Checks["archiveMembers"] || !row.Checks["sourceDigests"] {
				return fmt.Errorf("codeid tool provenance does not match the pinned source and objects")
			}
		default:
			if row.SourceCommit != haoPatcherCommit || !row.Checks["macho"] || !row.Checks["adhocSignature"] {
				return fmt.Errorf("missing Mach-O validation for %q", row.Path)
			}
			if row.Path == "common/fl" && (row.DeploymentTarget != "26.0" || !row.Checks["firmlinkReadWrite"] || !row.Checks["entitlements"]) {
				return fmt.Errorf("missing firmlink read/write validation")
			}
			if strings.HasSuffix(pin.Files[0], ".dylib") && (!row.Checks["linkage"] || row.DeploymentTarget != "26.0") {
				return fmt.Errorf("missing dylib linkage validation for %q", row.Path)
			}
		}
	}
	return nil
}
