package goldengate

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type ImportOptions struct {
	Name           string `json:"name"`
	Dir            string `json:"dir"`
	DiskPath       string `json:"diskPath"`
	OpenCorePath   string `json:"openCorePath"`
	EFIDir         string `json:"efiDir"`
	CPUs           int    `json:"cpus"`
	Memory         string `json:"memory"`
	Resolution     string `json:"resolution"`
	GPU            string `json:"gpu"`
	InjectReimsGPU bool   `json:"injectReimsGPU"`
	SourceIPSW     string `json:"sourceIPSW"`
	DonorVM        string `json:"donorVM"`
	Start          bool   `json:"start"`
}

type BuildOptions struct {
	TargetBuild                    string           `json:"targetBuild,omitempty"`
	SSHUser                        string           `json:"sshUser,omitempty"`
	ReleaseManifestPath            string           `json:"releaseManifestPath,omitempty"`
	ReleaseSignaturePath           string           `json:"releaseSignaturePath,omitempty"`
	AllowUnsignedRelease           bool             `json:"allowUnsignedRelease,omitempty"`
	Name                           string           `json:"name"`
	Dir                            string           `json:"dir"`
	DonorVM                        string           `json:"donorVM"`
	IPSWPath                       string           `json:"ipswPath"`
	DownloadIPSW                   bool             `json:"downloadIPSW"`
	KDKPath                        string           `json:"kdkPath"`
	DiskSize                       string           `json:"diskSize"`
	CPUs                           int              `json:"cpus"`
	Memory                         string           `json:"memory"`
	Resolution                     string           `json:"resolution"`
	GPU                            string           `json:"gpu"`
	InjectReimsGPU                 bool             `json:"injectReimsGPU"`
	WorkDir                        string           `json:"workDir"`
	CacheDir                       string           `json:"-"`
	Start                          bool             `json:"start"`
	DonorMarkers                   DonorDiskMarkers `json:"-"`
	OperationID                    string           `json:"-"`
	CacheMissingBytes              int64            `json:"-"`
	oclpBundleSHA, codeidBundleSHA string
}

type BuildStep string

const (
	StepDownload BuildStep = "download"
	StepPrepare  BuildStep = "prepare"
	StepAssemble BuildStep = "assemble"
	StepUpload   BuildStep = "upload"
	StepComplete BuildStep = "complete"
)

type ProgressEvent struct {
	Step    BuildStep `json:"step"`
	Percent int       `json:"percent"`
	Message string    `json:"message"`
}

type VMHardware struct {
	DiskController string `json:"diskController,omitempty"`
	CPUs           int    `json:"cpus,omitempty"`
	Memory         string `json:"memory,omitempty"`
	Resolution     string `json:"resolution,omitempty"`
	GPU            string `json:"gpu,omitempty"`
	Graphics       string `json:"graphics,omitempty"`
}

func ValidDiskController(controller string) bool {
	return controller == "nvme" || controller == "ahci" || controller == "virtio"
}

type BuildResult struct {
	VMHardware
	Build                  string `json:"build,omitempty"`
	DiskControllerFallback string `json:"diskControllerFallback,omitempty"`
	ReimsGPUInjected       bool   `json:"reimsGPUInjected"`
	FixedDisplayMode       bool   `json:"fixedDisplayMode"`
	LogsEnabled            bool   `json:"logsEnabled"`
	ShowBootMenu           *bool  `json:"showBootMenu,omitempty"`
	ZeroCopyTakeover       bool   `json:"zeroCopyTakeover"`
	StartError             string `json:"startError"`
	Name                   string `json:"name"`
	Dir                    string `json:"dir"`
	DiskPath               string `json:"diskPath"`
	OpenCorePath           string `json:"openCorePath"`
	EFIPath                string `json:"efiPath"`
}

// CleanupStack rolls back resources registered by the current operation.
// Register a cleanup only after acquiring the resource.
type CleanupStack struct {
	actions []func() error
}

func (s *CleanupStack) Push(cleanup func() error) {
	s.actions = append(s.actions, cleanup)
}

func (s *CleanupStack) Commit() { s.actions = nil }

func (s *CleanupStack) Rollback() error {
	actions := s.actions
	s.actions = nil
	var failures []error
	for i := len(actions) - 1; i >= 0; i-- {
		if err := actions[i](); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

type HostPrereqs struct {
	RuntimeActive    bool
	DonorDir         string
	DonorStopped     bool
	InjectReimsGPU   bool
	PrebuiltKextsDir string
}

func CheckHostPrereqs(opts HostPrereqs) error {
	if !opts.RuntimeActive {
		return errors.New("an active Reims runtime is required")
	}
	if opts.DonorDir != "" {
		if _, err := requirePath(opts.DonorDir, true); err != nil {
			return fmt.Errorf("donor VM: %w", err)
		}
		if !opts.DonorStopped {
			return errors.New("the donor VM must be stopped")
		}
	}
	if opts.InjectReimsGPU {
		for _, name := range reimsKexts {
			if _, err := requirePath(filepath.Join(opts.PrebuiltKextsDir, name), true); err != nil {
				return err
			}
		}
	}
	return nil
}

var (
	vmNamePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	diskGiBPattern = regexp.MustCompile(`(?i)^(\d+)\s*G$`)
)

func ValidateImportOptions(opts ImportOptions) error {
	if !ValidVMName(opts.Name) {
		return fmt.Errorf("invalid VM name %q", opts.Name)
	}
	disk, err := requirePath(opts.DiskPath, false)
	if err != nil {
		return fmt.Errorf("import disk: %w", err)
	}
	if (opts.OpenCorePath == "") == (opts.EFIDir == "") {
		return errors.New("provide exactly one OpenCore image or EFI directory")
	}
	if opts.OpenCorePath != "" {
		for _, path := range []string{opts.OpenCorePath, filepath.Join(filepath.Dir(opts.OpenCorePath), "OVMF_CODE.fd"), filepath.Join(filepath.Dir(opts.OpenCorePath), "OVMF_VARS.fd")} {
			if _, err := requirePath(path, false); err != nil {
				return fmt.Errorf("OpenCore image: %w", err)
			}
		}
	} else if err := ValidateEFITree(opts.EFIDir); err != nil {
		return err
	}
	if opts.SourceIPSW != "" {
		if err := requireSupportedIPSW(opts.SourceIPSW, ""); err != nil {
			return err
		}
	}
	return requireFreeSpace(opts.Dir, float64(disk.Size())/(1<<30))
}

func ValidateBuildOptions(opts BuildOptions) error {
	manifest, err := ManifestForBuild(opts.TargetBuild)
	if err != nil {
		return err
	}
	if manifest.Build == Build273 && opts.ReleaseManifestPath != "" {
		return errors.New("26C62 requires the built-in donor recipe")
	}
	if !ValidVMName(opts.Name) {
		return fmt.Errorf("invalid VM name %q", opts.Name)
	}
	if !ValidVMName(opts.DonorVM) || strings.EqualFold(opts.Name, opts.DonorVM) {
		return fmt.Errorf("invalid donor VM name %q", opts.DonorVM)
	}
	if size := DiskSizeGiB(opts.DiskSize); size < MinTargetDiskGiB {
		return fmt.Errorf("GG_SPACE: target disk size must be at least %dG", MinTargetDiskGiB)
	}
	if opts.ReleaseManifestPath != "" && !opts.AllowUnsignedRelease && opts.ReleaseSignaturePath == "" {
		return errors.New("provide a release signature or explicitly allow an unsigned release manifest")
	}
	if (opts.IPSWPath != "") == opts.DownloadIPSW {
		return errors.New("provide a local IPSW or select IPSW download")
	}
	if opts.IPSWPath != "" {
		if err := requireSupportedIPSW(opts.IPSWPath, manifest.Build); err != nil {
			return fmt.Errorf("GG_IPSW_HASH: %s local IPSW: %w", manifest.Build, err)
		}
	}
	if _, err := requirePath(opts.KDKPath, false); err != nil {
		return fmt.Errorf("provide a valid local %s KDK: %w", DefaultDonorBuild, err)
	}
	return checkBuildSpace(opts)
}

func ValidVMName(name string) bool {
	return vmNamePattern.MatchString(name) && filepath.IsLocal(name) && !strings.HasSuffix(name, ".")
}

// DiskSizeGiB parses a disk size in GiB and returns zero for invalid sizes.
func DiskSizeGiB(size string) int64 {
	match := diskGiBPattern.FindStringSubmatch(strings.TrimSpace(size))
	if match == nil {
		return 0
	}
	// Bound the size to a signed byte count before passing it to qemu-img.
	gib, err := strconv.ParseUint(match[1], 10, 33)
	if err != nil {
		return 0
	}
	return int64(gib)
}

func requireSupportedIPSW(path, donorTarget string) error {
	info, err := InspectIPSW(path)
	if err != nil {
		return err
	}
	if !info.Supported {
		return errors.New(info.Reason)
	}
	if donorTarget != "" && info.ProductBuild != donorTarget {
		return fmt.Errorf("macOS %s (%s) does not match selected target %s", info.ProductVersion, info.ProductBuild, donorTarget)
	}
	return nil
}

func requirePath(path string, directory bool) (os.FileInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if directory && !stat.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", path)
	}
	if !directory && !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return stat, nil
}

func requireFreeSpace(path string, gib float64) error {
	dir, err := existingVolumeDir(path)
	if err != nil {
		return err
	}
	free, ok := freeGB(dir)
	if !ok {
		return fmt.Errorf("cannot read free space at %s", dir)
	}
	if free < gib {
		return fmt.Errorf("insufficient disk space at %s: %.1f GiB free, %.1f GiB needed", dir, free, gib)
	}
	return nil
}

func existingVolumeDir(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("destination directory is required")
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for {
		_, err := requirePath(dir, true)
		if err == nil {
			return filepath.EvalSymlinks(dir)
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, os.ErrNotExist) || parent == dir {
			return "", err
		}
		dir = parent
	}
}

const workOverheadGiB = 72
const targetStagingGiB = 8

func SameVolume(a, b string) bool {
	left, err := volumeID(a)
	if err != nil {
		return false
	}
	right, err := volumeID(b)
	return err == nil && left == right
}

type SpaceBudget struct {
	WorkSeparateOverheadGiB   int   `json:"workSeparateOverheadGiB"`
	WorkSameVolumeOverheadGiB int   `json:"workSameVolumeOverheadGiB"`
	DefaultWorkSeparateGiB    int   `json:"defaultWorkSeparateGiB"`
	DefaultWorkSameVolumeGiB  int   `json:"defaultWorkSameVolumeGiB"`
	TargetMinFreeGiB          int   `json:"targetMinFreeGiB"`
	TargetOverheadGiB         int   `json:"targetOverheadGiB"`
	SameVolumeDiskMultiplier  int   `json:"sameVolumeDiskMultiplier"`
	SameVolumeExtraGiB        int   `json:"sameVolumeExtraGiB"`
	SameVolumeUsesZeroCopy    bool  `json:"sameVolumeUsesZeroCopy"`
	CacheMissingBytes         int64 `json:"cacheMissingBytes"`
}

func DefaultSpaceBudget(cache string, manifest Manifest) SpaceBudget {
	separate := max(MinBuildFreeGiB, MinTargetDiskGiB+workOverheadGiB)
	same := max(separate, MinTargetDiskGiB+targetStagingGiB, MinBuildFreeGiB)
	return SpaceBudget{
		WorkSeparateOverheadGiB:   separate - MinTargetDiskGiB,
		WorkSameVolumeOverheadGiB: same - MinTargetDiskGiB,
		DefaultWorkSeparateGiB:    separate, DefaultWorkSameVolumeGiB: same,
		TargetMinFreeGiB:         MinBuildFreeGiB,
		TargetOverheadGiB:        targetStagingGiB,
		SameVolumeDiskMultiplier: 1,
		SameVolumeExtraGiB:       workOverheadGiB,
		SameVolumeUsesZeroCopy:   true,
		CacheMissingBytes:        MissingBuildCacheBytes(BuildOptions{CacheDir: cache, DownloadIPSW: true}, manifest),
	}
}

func checkBuildSpace(opts BuildOptions) error {
	type demand struct {
		dir, roles         string
		build, copy, cache float64
		target             bool
	}
	volumes := make(map[uint64]demand)
	size := float64(DiskSizeGiB(opts.DiskSize))
	for _, phase := range []struct {
		path, role         string
		build, copy, cache float64
	}{
		{opts.Dir, "target", 0, size + targetStagingGiB, 0},
		{opts.WorkDir, "work", size + workOverheadGiB, 0, 0},
		{opts.CacheDir, "cache", 0, 0, float64(opts.CacheMissingBytes) / (1 << 30)},
	} {
		if phase.path == "" && phase.role != "target" {
			continue
		}
		dir, err := existingVolumeDir(phase.path)
		if err != nil {
			return fmt.Errorf("GG_SPACE: %s volume: %w", phase.role, err)
		}
		id, err := volumeID(dir)
		if err != nil {
			return fmt.Errorf("GG_SPACE: identify %s volume: %w", phase.role, err)
		}
		v := volumes[id]
		v.dir = dir
		if v.roles != "" {
			v.roles += "/"
		}
		v.roles += phase.role
		v.build += phase.build
		v.copy += phase.copy
		v.cache += phase.cache
		v.target = v.target || phase.role == "target"
		volumes[id] = v
	}
	for _, v := range volumes {
		need := max(v.build, v.copy)
		if v.target {
			need = max(need, MinBuildFreeGiB)
		}
		if err := requireFreeSpace(v.dir, need+v.cache); err != nil {
			return fmt.Errorf("GG_SPACE: %s volume: %w", v.roles, err)
		}
	}
	return nil
}

func CheckDonorHostSpace(path string) error {
	if err := requireFreeSpace(path, 2); err != nil {
		return fmt.Errorf("GG_SPACE: donor work volume: %w", err)
	}
	return nil
}

func CheckDonorCopySpace(dir, disk string) error {
	info, err := os.Stat(disk)
	if err != nil {
		return err
	}
	if err := requireFreeSpace(dir, float64(info.Size())/(1<<30)); err != nil {
		return fmt.Errorf("GG_SPACE: target volume for the completed donor disk copy: %w", err)
	}
	return nil
}

// BuildGuestAssemblyScript expects the target's guest disk identifier and a guest
// work directory as arguments. The bridge serves the pinned inputs and any
// supplied upstream release manifest.
func BuildGuestAssemblyScript(guestBridgeURL, token string, opts BuildOptions, releaseAssets ...string) string {
	return buildGuestAssemblyScript(guestBridgeURL, token, opts, false, releaseAssets)
}

//go:embed guest_generation.sh
var guestGeneration string

//go:embed guest_storage.sh
var guestStorage string

//go:embed guest_generated.py
var guestGeneratedPython string

//go:embed guest_tools.py
var guestToolsPython string

//go:embed guest_final.py
var guestFinalPython string

//go:embed guest_port273.py
var guestPort273 string

//go:embed guest_runtime273.py
var guestRuntime273 string

//go:embed guest_runtime273.tar.gz
var runtime273Archive []byte

const runtime273SHA = "0c41f0214bf7c0e4a97fd23c55d7f608f8fa0549180366fd3fc5291c8083181d"

func init() {
	// Checkouts may use CRLF. The embedded shell runs on macOS.
	guestGeneration = strings.ReplaceAll(guestGeneration, "\r\n", "\n")
	guestStorage = strings.ReplaceAll(guestStorage, "\r\n", "\n")
	guestGeneratedPython = strings.ReplaceAll(guestGeneratedPython, "\r\n", "\n")
	guestToolsPython = strings.ReplaceAll(guestToolsPython, "\r\n", "\n")
	guestFinalPython = strings.ReplaceAll(guestFinalPython, "\r\n", "\n")
	guestPort273 = strings.ReplaceAll(guestPort273, "\r\n", "\n")
	guestRuntime273 = strings.ReplaceAll(guestRuntime273, "\r\n", "\n")
}

const (
	donorKitGB         = 90  // golden-run --stage-kit, in decimal GB
	donorBeforeStageGB = 125 // Estimate: 45 GB of downloads plus 80 GB of expanded inputs and retained work files.
)

func buildGuestAssemblyScript(guestBridgeURL, token string, opts BuildOptions, findTarget bool, releaseAssets []string) string {
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
	manifest, err := ManifestForBuild(opts.TargetBuild)
	if err != nil || manifest.Build == Build273 && opts.ReleaseManifestPath != "" {
		return "#!/bin/bash\necho 'Unsupported Golden Gate target or release manifest' >&2\nexit 1\n"
	}
	digests := make(map[string]string)
	for _, assets := range [][]UpstreamAsset{manifest.Assets, manifest.SystemAssets} {
		for _, asset := range assets {
			digests[asset.ID] = asset.SHA256
		}
	}
	var script strings.Builder
	script.WriteString("#!/bin/bash\nset -euo pipefail\nexport PYTHONDONTWRITEBYTECODE=1\n")
	if manifest.Build == Build273 {
		digests["hao-runtime"] = runtime273SHA
	}
	script.WriteString("export NO_PROXY=10.0.2.2,127.0.0.1,localhost\nexport no_proxy=\"$NO_PROXY\"\n")
	fmt.Fprintf(&script, "bridge=%s\nauth=%s\ndonor_build=%s\npatcher_commit=%s\ntarget_gib=%d\n",
		quote(strings.TrimRight(guestBridgeURL, "/")), quote("Authorization: Bearer "+token),
		quote(DefaultDonorBuild), quote(haoPatcherCommit), DiskSizeGiB(opts.DiskSize))
	fmt.Fprintf(&script, "patcher_hash=%s\nipsw_hash=%s\nruntime_hash=%s\nkdk_hash=%s\nrestore_hash=%s\nkit_gb=%d\nbefore_stage_gb=%d\n",
		digests["hao-patcher"], digests["ipsw"], digests["hao-runtime"], digests["kdk"], digests["restore-ipsw"], donorKitGB, donorBeforeStageGB)
	fmt.Fprintf(&script, "gg_build=%s\n", manifest.Build)
	if findTarget {
		fmt.Fprintf(&script, "scratch_marker=%s\ntarget_marker=%s\nscratch_gib=%d\npython_hash=%s\npython_size=%d\n",
			quote(opts.DonorMarkers.Scratch), quote(opts.DonorMarkers.Target), DonorScratchGiB, digests[donorPythonID], donorPythonSize)
		script.WriteString("gg_worker() {\nset +m\n")
	}
	script.WriteString(`
die() { printf '%s\n' "$*" >&2; exit 1; }
donor_arch=$(uname -m)
actual_build=$(sw_vers -buildVersion)
[[ $donor_arch == x86_64 && $actual_build == "$donor_build" ]] ||
    die "GG_DONOR_IDENTITY: expected x86_64/$donor_build, got $donor_arch/$actual_build"
sudo -n true || die "GG_DONOR_ACCESS: sudo -n true failed for the donor SSH account"
`)
	if findTarget {
		script.WriteString(guestDisks)
		script.WriteString("\ntrap unmount_scratch EXIT\nprepare_scratch\nset -- \"$target\" \"$scratch_point\"\n")
	} else {
		script.WriteString(`
python=$(command -v python3.14) || die "GG_DONOR_PYTHON: expected Python 3.14 for explicit guest assembly"
[[ $# == 2 ]] || die "usage: assemble.sh diskN guest-work-directory"
[[ $1 =~ ^disk[0-9]+$ ]] || die "expected an attached whole disk identifier"
target=$1
`)
	}
	script.WriteString(`
export HAO_DISK_FLOOR_GB="${HAO_DISK_FLOOR_GB:-16}"
check_guest_space() {
    LC_ALL=C df -Pk "$1" | LC_ALL=C awk -v floor="$HAO_DISK_FLOOR_GB" -v base="$2" '
        NR == 2 { free = $4 * 1024 / 1e9; seen = ($4 ~ /^[0-9]+$/) }
        END {
            if (floor !~ /^[0-9]+([.][0-9]+)?$/ || !seen) {
                print "GG_SPACE: invalid disk floor or unavailable guest capacity" > "/dev/stderr"; exit 1
            }
            if (free < base + floor) {
                printf "GG_SPACE: guest work volume: %.3f GB free, %g GB needed (floor=%g GB)\n", free, base+floor, floor > "/dev/stderr"
                exit 1
            }
        }'
}
check_guest_space "$2" "$((kit_gb + before_stage_gb))"
disk_bytes=$(diskutil info -plist "$target" | plutil -extract TotalSize raw -o - -)
(( disk_bytes >= target_gib * 1073741824 )) ||
    die "GG_SPACE: attached target disk $((disk_bytes >> 30)) GiB, $target_gib GiB required"
`)
	if findTarget {
		script.WriteString(`work=$(sudo -n mktemp -d "$scratch_point/goldengate.XXXXXXXX")
sudo -n chown "$(id -u):$(id -g)" "$work"
`)
	} else {
		script.WriteString("work=$(mktemp -d \"$(cd \"$2\" && pwd -P)/goldengate.XXXXXXXX\")\n")
	}
	script.WriteString(`
umask 022
mounts=()
mountpoints=()
mount_count=0
gg_stage='GG_REPAIR_INPUT: fetching verified inputs'
detach_last() {
    local index=$((mount_count - 1))
    if ! hdiutil detach "${mounts[$index]}"; then
        printf 'Could not detach %s at %s\n' "${mounts[$index]}" "${mountpoints[$index]}" >&2
        return 1
    fi
    unset 'mounts[index]' 'mountpoints[index]'
    mount_count=$index
}
cleanup() {
    local status=$? failed=0 i device
    trap - EXIT ERR
    set +e
    cd /
    for ((i=mount_count-1; i>=0; i--)); do
        device=${mounts[$i]}
        if ! hdiutil detach "$device"; then
            printf 'Could not detach %s at %s\n' "$device" "${mountpoints[$i]}" >&2
            failed=1
        fi
    done
    local mounted
    mounted=$(mount) || failed=1
    if printf '%s\n' "$mounted" | grep -F " on $work/" >&2; then
        printf 'Retaining guest work directory with active mounts: %s\n' "$work" >&2
        failed=1
    fi
    if [[ $failed == 0 ]] && ! sudo -n rm -rf -- "$work"; then
        printf 'Could not remove guest work directory %s\n' "$work" >&2
        failed=1
    fi
    if [[ ${target_touched:-0} == 1 ]]; then
        local roots
        if roots=$(root_disks | sort -u) && [[ -n $roots ]] && ! grep -Fxq -- "$target" <<< "$roots"; then
            sudo -n diskutil unmountDisk "$target" || failed=1
        else
            failed=1
        fi
    fi
    if [[ -n ${scratch_uuid:-} ]]; then
        unmount_scratch || failed=1
    fi
    if [[ $status == 0 && $failed != 0 ]]; then status=1; fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 129' HUP
trap 'exit 143' TERM
set -E
trap 'rc=$?; printf "%s (exit %s)\n" "$gg_stage" "$rc" >&2; exit "$rc"' ERR
export TMPDIR="$work/tmp"
cache="$work/cache"
mkdir -p "$TMPDIR" "$cache/sha256" "$work/patcher" "$work/bin"
progress() {
    printf '{"step":"%s","percent":%s,"message":"%s"}\n' "$1" "$2" "$3" |
        curl --noproxy '*' -fsS -H "$auth" -H 'Content-Type: application/json' --data-binary @- "$bridge/progress"
}
fetch() {
    local part="$2.part"
    if ! curl --globoff --noproxy '*' -fsS -H "$auth" -o "$part" "$bridge/files/$1"; then
        rm -f -- "$part"
        return 1
    fi
    mv -f -- "$part" "$2"
}
fetch_checked() {
    local part="$2.part" observed
    if ! observed=$(curl --globoff --noproxy '*' -fsS -H "$auth" "$bridge/files/$1" |
        tee "$part" | shasum -a 256); then
        rm -f -- "$part"
        return 1
    fi
    if [[ ${observed%% *} != "$3" ]]; then
        rm -f -- "$part"
        die "$gg_stage: $1 SHA-256 mismatch expected=$3 actual=${observed%% *}"
    fi
    mv -f -- "$part" "$2"
}
`)
	if findTarget {
		script.WriteString(`
gg_stage='GG_DONOR_PYTHON: installing verified donor CPython 3.14.10'
fetch_checked donor-python "$work/python.tar.gz" "$python_hash"
[[ $(stat -f %z "$work/python.tar.gz") == "$python_size" ]] || die "$gg_stage: unexpected archive size"
mkdir -m 0700 "$work/py314"
tar -xzf "$work/python.tar.gz" -C "$work/py314"
rm "$work/python.tar.gz"
python="$work/py314/python/bin/python3.14"
"$python" -I -B -c 'import platform,sys; assert sys.version_info[:3] == (3,14,10) and platform.machine() == "x86_64"' || die "$gg_stage: interpreter version or architecture mismatch"
[[ "$work/py314/python/bin/python3" -ef "$python" ]] || die "$gg_stage: python3 does not use the pinned interpreter"
export PATH="$work/py314/python/bin:$work/bin:$PATH"
`)
	} else {
		script.WriteString("ln -s \"$python\" \"$work/bin/python3\"\nexport PATH=\"$work/bin:$PATH\"\n")
	}
	script.WriteString(`
progress prepare 5 'Donor identity, Python 3.14 and sudo verified'
progress download 5 'Downloading assembly inputs'
fetch_checked hao-patcher "$work/patcher.tar.gz" "$patcher_hash"
tar -xzf "$work/patcher.tar.gz" --strip-components 1 -C "$work/patcher"
cd "$work/patcher"
TOP=$(pwd -P)
[[ $(cat pipeline/SOURCE_COMMIT) == "$patcher_commit" ]] || die "unexpected hao-patcher commit"
printf '{"commit":"%s"}\n' "$patcher_commit" > .hao-source
release="$work/release.json"
fetch_checked hao-runtime "$cache/sha256/$runtime_hash" "$runtime_hash"
fetch_checked ipsw "$cache/sha256/$ipsw_hash" "$ipsw_hash"
gg_stage='GG_KDK_HASH: verifying donor KDK 25G342'
fetch_checked kdk "$cache/sha256/$kdk_hash" "$kdk_hash"
gg_stage='GG_REPAIR_INPUT: preparing assembly sources'
`)
	fmt.Fprintf(&script, "restore=store/inputs/ipsw-%s-%s/%s\n", manifest.MacOSVersion, manifest.Build, restoreImages[manifest.Build].Name)
	script.WriteString(`
mkdir -p "$(dirname "$restore")"
mkdir -p store
`)
	script.WriteString(guestStorage)
	if opts.ReleaseManifestPath != "" {
		fmt.Fprintf(&script, "export HAO_MIRROR=%s\n", quote(strings.TrimRight(guestBridgeURL, "/")+"/"+token))
		script.WriteString(`
fetch hao-release "$release"
"$python" -I -B -c 'import json,sys; r=json.load(open(sys.argv[1])); sys.exit(0 if r["assembly"]=="generic-26B131" and r["hao_patcher"]==sys.argv[2] else "release does not match generic-26B131 or the pinned patcher commit")' "$release" "$patcher_commit"
assets_dir="$work/release-assets"
mkdir -p "$assets_dir"
`)
		for _, name := range releaseAssets {
			fmt.Fprintf(&script, "fetch %s \"$assets_dir/\"%s\n", quote(url.PathEscape(ReleaseAssetKeyPrefix+name)), quote(name))
		}
		script.WriteString(`"$python" -I -B - "$release" "$assets_dir" "$cache" <<'PY'
import hashlib
import json
import os
import sys
from pathlib import Path

release, assets, cache = map(Path, sys.argv[1:])
for row in json.loads(release.read_text()).get("downloads") or []:
    if row.get("row") != "psp_2.0.5":
        continue
    asset = assets / Path(row["name"]).name
    if not asset.is_file():
        sys.exit(f"provide a local PatcherSupportPkg 2.0.5 file named {asset.name} beside the release manifest")
    with asset.open("rb") as src:
        digest = hashlib.file_digest(src, "sha256").hexdigest()
    if digest != row["sha256"] or asset.stat().st_size != row["size"]:
        sys.exit(f"local PatcherSupportPkg 2.0.5 does not match the release manifest: {asset.name}")
    os.link(asset, cache / "sha256" / digest)
PY
`)
		if opts.AllowUnsignedRelease {
			script.WriteString(`"$python" -I -B tools/acquire/acquire fetch "$release" --cache "$cache" --assets-from "$assets_dir"
`)
		} else {
			script.WriteString(`fetch hao-release-signature "$release.sig"
"$python" -I -B tools/hao/hao fetch "$release" --cache "$cache" --assets-from "$assets_dir"
`)
		}
		script.WriteString(`"$python" -I -B pipeline/place "$release" "$cache"
if ! "$python" -I -B -c 'import json,sys; r=json.load(open(sys.argv[1])); sys.exit(not any(d["row"]=="ipsw_27_0" and d.get("stream") and d.get("pins") and d["sha256"]==sys.argv[2] for d in r.get("downloads", [])))' "$release" "$restore_hash"; then
    fetch_checked restore-ipsw "$restore" "$restore_hash"
fi
`)
	} else {
		for _, id := range []string{"opencore", "lilu", "cryptexfixup", "virtualsmc", "hfsplus", "tahoe-installer"} {
			fmt.Fprintf(&script, "fetch_checked %s \"$cache/sha256/%s\" %s\n", id, digests[id], digests[id])
		}
		fixed, _ := json.Marshal(generationFixed(manifest.Build))
		pins, _ := json.Marshal(kernelRecipes[manifest.Build].pins)
		fmt.Fprintf(&script, "printf '%%s' %s > \"$work/fixed.json\"\nprintf '%%s' %s > \"$work/pins.json\"\n", quote(string(fixed)), quote(string(pins)))
		fmt.Fprintf(&script, "cat > \"$work/generated.py\" <<'GG_GENERATED_PY'\n%s\nGG_GENERATED_PY\n", guestGeneratedPython)
		fmt.Fprintf(&script, "cat > \"$work/final.py\" <<'GG_FINAL_PY'\n%s\nGG_FINAL_PY\n", guestFinalPython)
		toolConfig, _ := json.Marshal(map[string]interface{}{
			"Rows": toolPinsFor(manifest.Build), "OperationID": opts.OperationID, "PatcherCommit": haoPatcherCommit,
			"OCLPCommit": oclpCommit, "OCLPTree": oclpTree, "RuntimeCommit": codeidRuntimeCommit,
		})
		fmt.Fprintf(&script, "printf '%%s' %s > \"$work/tool-pins.json\"\ncat > \"$work/tools.py\" <<'GG_TOOLS_PY'\n%s\nGG_TOOLS_PY\n",
			quote(string(toolConfig)), guestToolsPython)
		if manifest.Build == Build273 {
			fmt.Fprintf(&script, `
gg_stage='GG_REPAIR_INPUT: preparing the pinned 26C62 source changes'
fetch_checked e3-port "$work/e2-to-e3.patch" %s
fetch_checked compat-locators "$work/compat-locators.json" %s
cat > "$work/guest_port273.py" <<'GG_PORT_273'
%s
GG_PORT_273
cat > "$work/guest_runtime273.py" <<'GG_RUNTIME_273'
%s
GG_RUNTIME_273
"$python" -I -B "$work/guest_port273.py" "$TOP" "$work/e2-to-e3.patch" "$work/compat-locators.json"
`, digests["e3-port"], digests["compat-locators"], guestPort273, guestRuntime273)
			// The public archive omits Apple executables. Rebuild and verify them before freezing the input tree.
			script.WriteString(guestSourceInputs)
			script.WriteString(`
gg_stage='GG_RUNTIME_273: preparing the 26C62 kernel and userspace'
progress prepare 8 'Preparing macOS 27.3 and its Intel runtime'
"$python" -I -B pipeline/make-on-mac "$release" --cache "$cache" --work "$work/prepare-273" \
    --only golden_gate_userspace --only darwin27_kernel
gg_release_userspace_aea "$("$python" -I -B pipeline/lock.py where pipeline/inputs/golden/26C62 golden_gate_userspace)"
"$python" -I -B "$work/guest_runtime273.py" "$TOP" "$cache/sha256/$runtime_hash"
`)
		}
		script.WriteString("cp -R pipeline/inputs \"$work/lock-baseline\"\n")
		script.WriteString(guestGeneration)
		fmt.Fprintf(&script, `
gg_stage='GG_TOOL_PIN: building and validating the donor tools'
fetch_checked donor-oclp-source "$work/donor-oclp-source.bundle" %s
fetch_checked donor-codeid-source "$work/donor-codeid-source.bundle" %s
printf 'GG_STEP tools\n'
"$python" -I -B "$work/tools.py" "$work" produce
gg_stage='GG_FIRMLINK_TOOL: proving APFS firmlink access on a private volume group'
printf 'GG_STEP firmlink\n'
test_firmlink "$work/tool-staged/common/fl/fl"
gg_stage='GG_TOOL_PIN: replaying and resealing the allowed tool rows'
"$python" -I -B "$work/tools.py" "$work" seal
gg_repair check-locks tools-only
`, quote(opts.oclpBundleSHA), quote(opts.codeidBundleSHA))
		fmt.Fprintf(&script, "gg_stage='GG_PSP_HASH: verifying PatcherSupportPkg 2.0.5'\nfetch_checked psp_2.0.5 \"$work/Universal-Binaries.dmg\" %s\n", digests[pspID])
		if manifest.Build == DefaultBuild {
			script.WriteString(guestSourceInputs)
		}
		script.WriteString(guestFrozenInputs)
		script.WriteString(`
fingerprint=
gg_repair recipe
choose_repairs
`)
	}
	script.WriteString(`
gg_stage='GG_REPAIR_INPUT: preparing the final generic inputs'
progress prepare 95 'Preparing the final Golden Gate and Tahoe inputs'
"$python" -I -B - <<'GG_PATCH_DONOR_INPUTS'
from pathlib import Path
p = Path("pipeline/unpack/donor-inputs")
text = p.read_text()
anchor = "    steps.run('chmod-tree', ['/bin/chmod', '-R', 'u+rwX', os.path.join(out, 'tree')])\n"
if text.count(anchor) != 1:
    raise SystemExit("GG_REPAIR_INPUT: unexpected pipeline/unpack/donor-inputs anchor")
strip_block = (
    "    import ctypes as _gg_ct\n"
    "    _gg_libc = _gg_ct.CDLL(None, use_errno=True)\n"
    "    _gg_libc.removexattr.argtypes = [_gg_ct.c_char_p, _gg_ct.c_char_p, _gg_ct.c_int]\n"
    "    _gg_libc.removexattr.restype = _gg_ct.c_int\n"
    "    for _gg_d, _gg_dirs, _gg_fs in os.walk(os.path.join(out, 'tree')):\n"
    "        for _gg_n in _gg_dirs + _gg_fs:\n"
    "            _gg_p = os.path.join(_gg_d, _gg_n)\n"
    "            if _gg_libc.removexattr(os.fsencode(_gg_p), b'com.apple.rootless', 1) != 0 and _gg_ct.get_errno() not in (2, 45, 93):\n"
    "                raise OSError(_gg_ct.get_errno(), 'removexattr com.apple.rootless', _gg_p)\n"
)
p.write_text(text.replace(anchor, anchor + strip_block, 1))
GG_PATCH_DONOR_INPUTS
printf 'GOLDENGATE_STAGE=final-make\n'
"$python" -I -B pipeline/make-on-mac "$release" --cache "$cache" --work "$work/prepare"
payload=$("$python" -I -B pipeline/lock.py where "pipeline/inputs/golden/$gg_build" golden_gate_userspace)
gg_release_userspace_aea "$payload"
`)
	if opts.ReleaseManifestPath != "" {
		script.WriteString(`
fl_row=pipeline/inputs/common/fl
fl=$(awk '!/^#/ && NF == 2 {print $2}' "$fl_row")
fl_status=0
if [[ -x $fl ]]; then "$fl" || fl_status=$?; fi
if [[ $fl_status != 2 ]]; then
    fl_source=pipeline/unpack/pristine-tools
    fl=store/artifacts/fl-tahoe/fl
    mkdir -p "$(dirname "$fl")"
    cc -O2 -arch x86_64 -mmacosx-version-min=26.0 -o "$fl" "$fl_source/fl.c"
    codesign -s - -f --entitlements "$fl_source/ent.plist" "$fl"
    fl_status=0
    "$fl" || fl_status=$?
    if [[ $fl_status == 137 ]]; then
        die "fl was killed by AMFI. The donor VM requires SIP filesystem protection disabled (csr-active-config=03080000) and amfi_get_out_of_my_way=1."
    fi
    [[ $fl_status == 2 ]] || die "the newly signed fl returned $fl_status (expected 2)"
    shasum -a 256 "$fl" > "$fl_row"
fi
`)
	} else {
		script.WriteString(`
gg_stage='GG_TOOL_PIN: checking the replayed tool artifacts and lock tree'
fl=$("$python" -I -B pipeline/lock.py path pipeline/inputs/common fl)
"$python" -I -B pipeline/lock.py path pipeline/inputs/common ripatch
gg_repair check-locks
gg_post tool-provenance application/json "$work/tool-provenance.json"
`)
	}
	script.WriteString(`
check_guest_space "$work" "$kit_gb"
printf 'GOLDENGATE_STAGE=stage-kit\n'
if [[ -d "$work/kdk-stage" ]]; then
    gg_stage_kdk_input
fi
GG_KDK_SUBSET="$work/kdk-stage" HAO_DISK_FLOOR_GB="${HAO_DISK_FLOOR_GB:-16}" "$python" -I -B pipeline/golden-run "pipeline/assemblies/generic-$gg_build.json" \
    --stage-kit --link-on-target --no-cryptex-cache --work "$work/stage" --record "$work/record"
if [[ -d "$work/kdk-stage" ]]; then
    sudo -n rm -rf -- "$work/kdk-stage"
fi

progress prepare 100 'Generic Golden Gate kit staged'
kit="$work/stage/share"
local_disk_work="$work/assembly"
printf 'GOLDENGATE_STAGE=assemble\n'
`)
	if opts.ReleaseManifestPath == "" {
		script.WriteString(`
gg_repair check-locks
gg_stage='GG_FINAL_BIND: assembling and linking the target Boot/System KC'
progress assemble 5 'Assembling the target disk and linking Boot/System KC'
`)
		if findTarget {
			script.WriteString("recheck_target\ntarget_touched=1\n")
		}
		script.WriteString(`
assembly_rc=0
sudo -n /usr/bin/env "PATH=$PATH" "TMPDIR=$TMPDIR" PYTHONDONTWRITEBYTECODE=1 /bin/sh "$kit/assembly-source/golden-assemble.sh" "$kit" "$local_disk_work" \
    --disk "$target" --confirm-disk "$target" --no-cryptex-cache 2>&1 | tee "$work/assembly.log" || assembly_rc=$?
if [[ $assembly_rc != 0 ]]; then
    if ! sudo -n "$python" -I -B "$work/final.py" "$work" "$local_disk_work" "$kit" "$target" "$source_mode" "$fingerprint" failure; then
        printf 'GG_FINAL_BIND: assembly diagnostics unavailable\n' >&2
    fi
    exit "$assembly_rc"
fi
progress assemble 80 'Checking reference or binder-only output and IntelCommpage signature'
sudo -n "$python" -I -B "$work/final.py" "$work" "$local_disk_work" "$kit" "$target" "$source_mode" "$fingerprint" verify
binding_mode=$("$python" -I -B -c 'import json,sys; print(json.load(open(sys.argv[1]))["mode"])' "$work/final-proof.json")
progress assemble 100 "Verified final BootKC binding ($binding_mode) and IntelCommpage signature"
`)
	} else {
		script.WriteString(`
progress assemble 5 'Assembling the attached target disk'
`)
		if findTarget {
			script.WriteString("recheck_target\ntarget_touched=1\n")
		}
		script.WriteString(`
sudo -n /usr/bin/env "PATH=$PATH" "TMPDIR=$TMPDIR" PYTHONDONTWRITEBYTECODE=1 /bin/sh "$kit/assembly-source/golden-assemble.sh" "$kit" "$local_disk_work" \
    --disk "$target" --confirm-disk "$target" --no-cryptex-cache
`)
	}
	script.WriteString(`
oc="$local_disk_work/work/boot-efi/payload/EFI/OC"
if [[ -f /usr/standalone/i386/apfs.efi ]] && sudo -n test ! -f "$oc/Drivers/apfs.efi"; then
    sudo -n mkdir -p "$oc/Drivers"
    sudo -n cp /usr/standalone/i386/apfs.efi "$oc/Drivers/apfs.efi"
fi
if sudo -n test -f "$oc/Drivers/apfs.efi"; then
    sudo -n "$python" -I -B - "$oc/config.plist" <<'PY'
import plistlib
import sys
from pathlib import Path

path = Path(sys.argv[1])
config = plistlib.loads(path.read_bytes())
uefi = config["UEFI"]
drivers = uefi["Drivers"]
for driver in drivers:
    if driver.get("Path", "").lower() == "apfs.efi":
        driver["Enabled"] = True
        break
else:
    drivers.append(dict(Path="apfs.efi", Enabled=True, LoadEarly=False,
                        Arguments="", Comment="APFS driver"))
uefi["APFS"]["GlobalConnect"] = True
path.write_bytes(plistlib.dumps(config, sort_keys=False))
PY
fi
`)
	if opts.ReleaseManifestPath == "" {
		script.WriteString(`
gg_stage='GG_FINAL_BIND: sending the final delivery record'
sudo -n "$python" -I -B "$work/final.py" "$work" "$local_disk_work" "$kit" "$target" "$source_mode" "$fingerprint" record > "$work/EFI.tar.gz"
gg_post final-binder-record application/json "$work/final-binder.json"
`)
	}
	script.WriteString("\nprogress upload 90 'Uploading the verified boot EFI'\n")
	if opts.ReleaseManifestPath != "" {
		script.WriteString(`
sudo -n tar -czf - -C "$local_disk_work/work/boot-efi/payload" EFI > "$work/EFI.tar.gz"
`)
	}
	script.WriteString(`
curl --noproxy '*' -fsS -H "$auth" -H 'Content-Type: application/gzip' \
    --data-binary @"$work/EFI.tar.gz" "$bridge/upload-efi"
progress upload 100 'EFI transfer complete'
`)
	if findTarget {
		script.WriteString(`}
set -m
gg_worker </dev/null &
guest_pid=$!
(
    set +m
    curl --noproxy '*' -fsS -H "$auth" "$bridge/session-lifetime" >/dev/null 2>&1 || true
    sudo -n /bin/kill -TERM -- "-$guest_pid" 2>/dev/null || true
) </dev/null &
watch_pid=$!
status=0
wait "$guest_pid" || status=$?
kill -TERM -- "-$watch_pid" 2>/dev/null || true
wait "$watch_pid" 2>/dev/null || true
exit "$status"
`)
	}
	return script.String()
}

const ReleaseAssetKeyPrefix = "release-asset-"
const PatcherSupportPkgFilename = "Universal-Binaries.dmg"

const guestSourceInputs = `
gg_stage="GG_IPSW_HASH: verifying the $gg_build restore IPSW"
fetch_checked restore-ipsw "$restore" "$restore_hash"
gg_stage='GG_REPAIR_INPUT: placing Apple inputs and preparing the bootstrap release'
"$python" -I -B - "$cache" "$release" "$gg_build" <<'PY'
import json
import os
import runpy
import sys
from pathlib import Path

cache, release = map(Path, sys.argv[1:3])
build = sys.argv[3]
locks = [Path("pipeline/inputs") / name for name in ("golden/" + build, "25G342", "common")]
lock = runpy.run_path("pipeline/lock.py")
classes = json.loads(Path("pipeline/release-classes.json").read_text())["rows"]

def location(row):
    folder = next(p for p in locks if (p / row).is_file())
    digest, path = lock["rows"](str(folder))[row]
    return str(folder), digest, Path(path)

def check(row):
    folder, _, _ = location(row)
    lock["path"](folder, row)

_, digest, tool = location("ipsw_tool")
tool.parent.mkdir(parents=True, exist_ok=True)
os.link(cache / "sha256" / digest, tool)
check("ipsw_tool")

assets = []
made = ["golden_gate_userspace", "darwin27_kernel", "python_site", "qemu_reference_efi",
        "tahoe_kmutil", "tahoe_basesystem", "tahoe_os_cache_x86_64h", "tahoe_native_donors",
        "tahoe_extensions_donors", "tahoe_driverkit_donors", "tahoe_boot_donors",
        "tahoe_recovery_donors", "tahoe_kc_builder"]
if build == "26B131":
    assets.append({"row": "hao_runtime", "sha256": classes["hao_runtime"]["source_sha256"]})
    made.append("hao_runtime")
release.write_text(json.dumps({
    "assembly": "generic-" + build,
    "assets": assets,
    "made_on_mac": [{"row": row} for row in made],
}))
PY
`

const guestFrozenInputs = `
gg_stage='GG_REPAIR_INPUT: verifying frozen generic inputs'
"$python" -I -B - "$work" "$cache" "$gg_build" <<'PY'
import json
import os
import runpy
import shutil
import subprocess
import sys
from pathlib import Path

work, cache = map(Path, sys.argv[1:3])
build = sys.argv[3]
classes = json.loads(Path("pipeline/release-classes.json").read_text())["rows"]
locks = [Path("pipeline/inputs") / name for name in ("golden/" + build, "25G342", "common")]
lock = runpy.run_path("pipeline/lock.py")

def location(row):
    folder = next(p for p in locks if (p / row).is_file())
    digest, path = lock["rows"](str(folder))[row]
    return str(folder), digest, Path(path)

def check(row):
    folder, _, _ = location(row)
    lock["path"](folder, row)

_, _, psp = location("psp_2.0.5")
psp.parent.mkdir(parents=True, exist_ok=True)
os.link(work / "` + PatcherSupportPkgFilename + `", psp)
check("psp_2.0.5")

for row in ("installer", "kdk", "opencore_release", "virtualsmc_release",
            "ocbinarydata_hfsplus", "python_arm64", "python_x86_64",
            *(name for name, entry in classes.items()
              if name.startswith("python_site_") and entry["class"] == "download")):
    _, digest, dest = location(row)
    src = cache / "sha256" / digest
    dest.parent.mkdir(parents=True, exist_ok=True)
    if src.exists():
        os.link(src, dest)
    else:
        subprocess.run(["curl", "-fsSL", "-o", str(dest), classes[row]["url"]], check=True)
    check(row)

if build == "26B131":
    runtime = classes["hao_runtime"]
    _, _, payload = location("hao_runtime")
    unpack = runpy.run_path("pipeline/place")["unpack_archive"]
    unpack(cache / "sha256" / runtime["source_sha256"], payload, runtime["unpack"])
else:
    check("hao_runtime")
PY
`
