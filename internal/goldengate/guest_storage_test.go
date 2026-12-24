package goldengate

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAlpha7GuestStorage(t *testing.T) {
	python, args := guestPython(t)
	bash := os.Getenv("GOLDENGATE_TEST_BASH")
	if bash == "" && runtime.GOOS == "windows" {
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		bash = filepath.Join(filepath.Dir(filepath.Dir(git)), "bin", "bash.exe")
	}
	if bash == "" {
		bash = "bash"
	}
	assembly := BuildGuestAssemblyScript("http://127.0.0.1:5000", "secret", BuildOptions{DiskSize: "80G"})
	_, stage, ok := strings.Cut(assembly, "printf 'GOLDENGATE_STAGE=stage-kit\\n'\n")
	stage, _, done := strings.Cut(stage, "progress prepare 100")
	if !ok || !done {
		t.Fatal("stage-kit script missing")
	}
	cmd := exec.CommandContext(t.Context(), bash, "-s")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader("set -euo pipefail\n" +
		"gg_python() { " + python + " " + strings.Join(args, " ") + " \"$@\"; }\n" +
		`python=gg_python
TOP=$(pwd -P)
export TOP
work="$TOP/work"
donor_build=25G342
gg_build=26B131
` + guestStorage + `
artifact="$TOP/store/artifacts/golden-gate-userspace-26B131-fixture"
mkdir -p "$artifact/payload" "$artifact/sources/nested" "$work" "$TOP/outside/sources" "$TOP/outside/payload"
printf ciphertext > "$artifact/sources/system.aea"
printf ciphertext > "$artifact/sources/rosetta.aea"
printf keep > "$artifact/sources/nested/other.aea"
printf keep > "$artifact/sources/decrypted"
printf keep > "$artifact/payload/filesystem.dmg"
printf keep > "$artifact/payload/userspace.json"
printf keep > "$TOP/outside/sources/outside.aea"
gg_release_userspace_aea "$TOP/outside/payload"
gg_release_userspace_aea "$artifact/payload"
[[ ! -e "$artifact/sources/system.aea" && ! -e "$artifact/sources/rosetta.aea" ]]
for file in "$artifact/sources/nested/other.aea" "$artifact/sources/decrypted" \
    "$artifact/payload/filesystem.dmg" "$artifact/payload/userspace.json" "$TOP/outside/sources/outside.aea"; do
    [[ $(<"$file") == keep ]]
done

# Git Bash materializes symbolic links as copies by default on Windows.
if [[ ${OS:-} != Windows_NT ]]; then
    ln -s "$TOP/outside" "$TOP/store/artifacts/linked"
    gg_release_userspace_aea "$TOP/store/artifacts/linked/payload"
    [[ $(<"$TOP/outside/sources/outside.aea") == keep ]]
fi

mkdir -p pipeline/stages "$work/kdk-original/System/Library/Extensions/Foo.kext" "$work/kdk-original/System/Library/CoreServices"
printf kext > "$work/kdk-original/System/Library/Extensions/Foo.kext/info"
chmod +x "$work/kdk-original/System/Library/Extensions/Foo.kext/info"
printf '%s' "$donor_build" > "$work/kdk-original/System/Library/CoreServices/SystemVersion.plist"
printf discard > "$work/kdk-original/other"
export kdk_original="$work/kdk-original"
if [[ ${OS:-} == Windows_NT ]]; then
    mkdir() {
        if [[ $1 == -m ]]; then shift 2; fi
        command mkdir "$@"
    }
    chmod() { :; }
fi
cp() {
    case "$1" in
        -Rc) shift; command cp -R "$@" ;;
        -c) shift; command cp "$@" ;;
        *) command cp "$@" ;;
    esac
}
ditto() { command cp -Rp "$@"; }
plutil() { cat "${@: -1}"; }
hdiutil() { printf '%s\n' "$1" >> "$TOP/mounts"; }
pkgutil() { mkdir -p "$3/KDK.pkg"; command cp -Rp "$kdk_original" "$3/KDK.pkg/Payload"; }
export -f cp ditto plutil hdiutil pkgutil
cat > pipeline/stages/inputs.sh <<'GG_TEST_INPUTS'
set -eu
KDK=$1
SHARE=$2
V=$3
KDKDMG=verified.dmg
W=$(mktemp -d $V/kdk-x.XXXXXX); mkdir $W/m
hdiutil attach -readonly -nobrowse -mountpoint $W/m $KDKDMG >/dev/null
pkgutil --expand-full $W/m/KernelDebugKit.pkg $W/x >/dev/null; hdiutil detach $W/m >/dev/null
K=$SHARE/kdk/$KDK; mkdir -p $K/System/Library/CoreServices
ditto $W/x/KDK.pkg/Payload/System/Library/Extensions $K/System/Library/Extensions
cp $W/x/KDK.pkg/Payload/System/Library/CoreServices/SystemVersion.plist $K/System/Library/CoreServices/
rm -rf $W
GG_TEST_INPUTS
cp pipeline/stages/inputs.sh "$work/original.sh"
gg_keep_kdk_subset "$kdk_original"
[[ ! -e "$work/kdk-stage/other" && $(<"$work/kdk-stage/build") == "$donor_build" ]]
ident=KDK_26.7.3_25G342.kdk
mkdir -p v kit-reused kit-baseline kit-mismatch kit-corrupt kit-empty
gg_stage_kdk_input
GG_KDK_SUBSET="$work/kdk-stage" bash pipeline/stages/inputs.sh "$ident" kit-reused v
[[ ! -e "$TOP/mounts" ]]
GG_KDK_SUBSET= bash pipeline/stages/inputs.sh "$ident" kit-baseline v
GG_KDK_SUBSET="$work/kdk-stage" bash pipeline/stages/inputs.sh KDK_26.7.3_25G999.kdk kit-mismatch v
[[ $(grep -c '^attach$' "$TOP/mounts") == 2 ]]
diff -r kit-reused kit-baseline
grep -q '"directory", ' "$work/kdk-stage/.manifest"
if [[ ${OS:-} != Windows_NT ]]; then
    [[ -x "kit-reused/kdk/$ident/System/Library/Extensions/Foo.kext/info" ]]
    mkdir -p kit-mode
    chmod 0644 "$work/kdk-stage/Extensions/Foo.kext/info"
    GG_KDK_SUBSET="$work/kdk-stage" bash pipeline/stages/inputs.sh "$ident" kit-mode v
    [[ $(grep -c '^attach$' "$TOP/mounts") == 3 ]]
    chmod 0755 "$work/kdk-stage/Extensions/Foo.kext/info"
fi
attach_before=$(grep -c '^attach$' "$TOP/mounts")
printf bad! > "$work/kdk-stage/Extensions/Foo.kext/info"
GG_KDK_SUBSET="$work/kdk-stage" bash pipeline/stages/inputs.sh "$ident" kit-corrupt v
[[ $(grep -c '^attach$' "$TOP/mounts") == $((attach_before + 1)) ]]
diff -r kit-corrupt kit-baseline
rm -r "$work/kdk-stage/Extensions/Foo.kext"
GG_KDK_SUBSET="$work/kdk-stage" bash pipeline/stages/inputs.sh "$ident" kit-empty v
[[ $(grep -c '^attach$' "$TOP/mounts") == $((attach_before + 2)) ]]
diff -r kit-empty kit-baseline
command cp "$work/original.sh" pipeline/stages/inputs.sh
sudo() {
    [[ $1 == -n && $2 == rm ]]
    chmod u+w "$work/kdk-stage"
    shift
    "$@"
}
gg_python() {
    [[ ${3:-} == pipeline/golden-run && $GG_KDK_SUBSET == "$work/kdk-stage" ]]
    [[ -d "$GG_KDK_SUBSET/Extensions" ]]
}
gg_stage_kdk_input() { cmp pipeline/stages/inputs.sh "$work/original.sh"; }
` + stage + `
[[ ! -e "$work/kdk-stage" ]]
gg_stage_kdk_input() { return 1; }
gg_python() {
    [[ ${3:-} == pipeline/golden-run && ! -e "$GG_KDK_SUBSET" ]]
}
` + stage + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("guest storage script: %v\n%s", err, out)
	}
}

func TestAlpha7BootKCStorageDrivers(t *testing.T) {
	python, args := guestPython(t)
	cmd := exec.CommandContext(t.Context(), python, append(args, "-")...)
	cmd.Stdin = strings.NewReader(`import ast
import struct

# Load the scanner without running the disk/Mount entrypoint.
tree = ast.parse(` + pythonString(t, guestFinalPython) + `)
function = next(node for node in tree.body if isinstance(node, ast.FunctionDef) and node.name == "storage_drivers")
exec(compile(ast.Module(body=[function], type_ignores=[]), "guest_final.py", "exec"))

def entry(name):
    size = (32 + len(name) + 1 + 7) // 8 * 8
    return struct.pack("<IIQQII", 0x80000035, size, 0, 0, 32, 0) + name.ljust(size - 32, b"\0")

def kc(*commands, cpu=0x1000007):
    return struct.pack("<8I", 0xfeedfacf, cpu, 0, 12, len(commands), sum(map(len, commands)), 0, 0) + b"".join(commands)

virtio, nvme = b"com.apple.driver.AppleVirtIO", b"com.apple.iokit.IONVMeFamily"
assert storage_drivers(kc(entry(virtio), entry(nvme))) == dict(appleVirtIO=True, ioNVMeFamily=True)
assert storage_drivers(kc(entry(nvme + b".other"), entry(virtio))) == dict(appleVirtIO=True, ioNVMeFamily=False)
assert storage_drivers(kc(entry(nvme))) == dict(appleVirtIO=False, ioNVMeFamily=True)
assert storage_drivers(kc() + virtio + nvme) == dict(appleVirtIO=False, ioNVMeFamily=False)
assert storage_drivers(kc(entry(virtio), cpu=0x100000c)) is None
assert storage_drivers(kc(entry(virtio))[:-1]) is None
assert storage_drivers(kc(struct.pack("<IIQQII", 0x80000035, 32, 0, 0, 24, 0))) is None
assert storage_drivers(kc(struct.pack("<II", 0x80000035, 0))) is None
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("BootKC driver scanner: %v\n%s", err, out)
	}
	for _, raw := range []string{`{"schema":1}`, `{"schema":1,"storageDrivers":{"appleVirtIO":true,"ioNVMeFamily":false}}`} {
		var record FinalBinderRecord
		request := httptest.NewRequest("POST", "/", strings.NewReader(raw))
		if err := readGeneratedJSON(httptest.NewRecorder(), request, 1024, &record); err != nil {
			t.Fatal(err)
		}
		if record.StorageDrivers == nil {
			if strings.Contains(raw, "storageDrivers") {
				t.Fatal("driver evidence was dropped")
			}
		} else if !record.StorageDrivers.AppleVirtIO || record.StorageDrivers.IONVMeFamily {
			t.Fatalf("driver evidence = %+v", *record.StorageDrivers)
		}
	}
}

func pythonString(t *testing.T, source string) string {
	t.Helper()
	raw, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
