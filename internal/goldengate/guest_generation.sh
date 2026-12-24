
gg_repair() { "$python" -I -B "$work/generated.py" "$work" "$@"; }
gg_post() {
    local endpoint=$1 mime=$2 file=$3
    local reply="$work/http-reply"
    local code
    code=$(curl --noproxy '*' -sS -H "$auth" -H "Content-Type: $mime" -o "$reply" -w '%{http_code}'         --data-binary @"$file" "$bridge/$endpoint") || die "GG_GENERATED_UPLOAD: $endpoint transport error"
    [[ $code == 200 || $code == 204 ]] ||
        die "GG_GENERATED_UPLOAD: $endpoint HTTP $code: $(head -c 2048 "$reply")"
}

tool_info() {
    local name=$1
    shift
    local rc=0
    "$@" > "$work/tools/$name" 2>&1 || rc=$?
    if [[ $rc != 0 ]]; then
        tail -c 4096 "$work/tools/$name" >&2
        printf 'GG_DONOR_CLT: %s exited %s. Install Xcode Command Line Tools (xcode-select --install) and retry via the same SSH account.\n' "$*" "$rc" >&2
        return "$rc"
    fi
}

donor_tools() {
    mkdir "$work/tools"
    "$python" --version > "$work/tools/python"
    diskutil info -plist / > "$work/tools/system.plist"
    tool_info clt xcode-select -p
    tool_info sdk xcrun --sdk macosx --show-sdk-build-version
    tool_info codesign shasum -a 256 /usr/bin/codesign
    local tool
    for tool in clang clang++ ld llvm-objdump; do
        tool_info "$tool.find" xcrun --find "$tool"
        if [[ $tool == ld ]]; then
            tool_info "$tool" xcrun ld -v
        else
            tool_info "$tool" xcrun "$tool" --version
        fi
    done
}

donor_smoke() {
    tool_info git git --version
    local probe sdk
    probe=$(mktemp -d "$work/clt.XXXXXXXX")
    tool_info sdk.path xcrun --sdk macosx --show-sdk-path
    sdk=$(cat "$work/tools/sdk.path")
    [[ -d $sdk ]] || die "GG_DONOR_CLT: SDK directory is unavailable. Run xcode-select --install."
    printf 'int main() { return 0; }\n' > "$probe/test.cc"
    tool_info compile xcrun clang++ -arch x86_64 -isysroot "$sdk" -c "$probe/test.cc" -o "$probe/test.o"
    tool_info link xcrun clang -arch x86_64 -isysroot "$sdk" "$probe/test.o" -o "$probe/test"
    tool_info sign codesign --force --sign - "$probe/test"
    tool_info verify codesign --verify --strict "$probe/test"
    tool_info run "$probe/test"
}

attach_private() {
    local point=$1
    shift
    mkdir "$point"
    local plist="$point.attach.plist" device actual
    # On attach failure macOS may already have mounted the image. Cleanup also
    # checks the work tree for any untracked live mount before removing it.
    hdiutil attach -nobrowse -owners on -mountpoint "$point" -plist "$@" > "$plist"
    device=$("$python" -I -B - "$plist" <<'PY'
import plistlib, re, sys
with open(sys.argv[1], 'rb') as stream:
    entities = plistlib.load(stream)["system-entities"]
device = next(row["dev-entry"] for row in entities
              if re.fullmatch(r"/dev/disk[0-9]+", row.get("dev-entry", "")))
print(device)
PY
)
    [[ $device != "/dev/$target" ]] || die "$gg_stage: refused target disk $device as scratch"
    mounts[$mount_count]=$device
    mountpoints[$mount_count]=$point
    mount_count=$((mount_count + 1))
    actual=$("$python" -I -B - "$plist" "$point" <<'PY'
import os, plistlib, sys
with open(sys.argv[1], 'rb') as stream:
    entities = plistlib.load(stream)["system-entities"]
matches = [row["mount-point"] for row in entities if row.get("mount-point")]
if len(matches) != 1 or os.path.realpath(matches[0]) != os.path.realpath(sys.argv[2]):
    sys.exit("unexpected hdiutil mount point" + repr(matches))
print(matches[0])
PY
)
    [[ -n $actual ]]
}

pinned() {
    local expected=$1 path=$2 actual
    actual=$(shasum -a 256 "$path") || return
    [[ ${actual%% *} == "$expected" ]] ||
        die "$gg_stage: SHA-256 mismatch for ${path##*/}: expected=$expected actual=${actual%% *}"
}

generate_repairs() {
    printf 'GG_STEP bootstrap-inputs\n'
    progress prepare 25 'Preparing Apple system, Rosetta and KDK inputs'
    gg_stage='GG_BOOTSTRAP_KC: preparing the target kernel and Rosetta'
    printf 'GOLDENGATE_STAGE=bootstrap-make\n'
    # For 26C62 the runtime producer already needed these rows before the lock baseline.
    if [[ $gg_build == 26B131 ]]; then
        "$python" -I -B pipeline/make-on-mac "$release" --cache "$cache" --work "$work/bootstrap-prepare" \
            --only golden_gate_userspace --only darwin27_kernel
    fi
    local G="pipeline/inputs/golden/$gg_build" kernel_uuid
    local payload kernel fs dyld kdkroot rel prep SYS scratch_mib free_kib tree_kib B bootkc
    payload=$("$python" -I -B pipeline/lock.py path "$G" golden_gate_userspace)
    gg_release_userspace_aea "$payload"
    kernel=$("$python" -I -B pipeline/lock.py path "$G" darwin27_kernel)
    kernel_uuid=$(gg_repair kernel "$gg_build" "$kernel")
    fs="$work/gg-system"
    attach_private "$fs" -readonly "$payload/filesystem.dmg"
    attach_private "$work/rosetta" -readonly "$payload/rosetta.dmg"
    dyld="$work/rosetta/System/Library/dyld/dyld_shared_cache_x86_64"

    gg_stage='GG_KDK_PAYLOAD: KernelDebugKit.pkg -> KDK.pkg/Payload'
    attach_private "$work/kdk-mount" -readonly "$cache/sha256/$kdk_hash"
    pkgutil --expand-full "$work/kdk-mount/KernelDebugKit.pkg" "$work/kdk-expanded"
    detach_last
    kdkroot="$work/kdk-expanded/KDK.pkg/Payload"
    [[ $(plutil -extract ProductBuildVersion raw -o - "$kdkroot/System/Library/CoreServices/SystemVersion.plist") == "$donor_build" ]]
    rel=opencore_legacy_patcher/sys_patch/utilities/kdk_intel_payload.py
    mkdir "$work/oclp-filter"
    git -C "$work/oclp-filter" init -q
    git -C "$work/oclp-filter" apply --include="$rel" "$TOP/tools/oclp-integration/target.patch"
    prep="$work/oclp-filter/$rel"
    [[ $(git hash-object "$prep") == b07460743c67bf33c4a0da03e30e5e3e4fd40ca2 ]]
    "$python" -I -B -c 'import runpy,sys; runpy.run_path(sys.argv[1])["prepare"](*sys.argv[2:])'         "$prep" "$kdkroot/System/Library/Extensions" "$work/kdk-intel"

    local sle=System/Library/Extensions
    gg_stage='GG_SPACE: bootstrap APFS scratch image'
    free_kib=$(df -Pk "$work" | awk 'NR == 2 {print $4}')
    tree_kib=$(du -sk "$fs/$sle" "/$sle" "$work/kdk-intel" | awk '{t += $1} END { print t }')
    scratch_mib=$(( (tree_kib + 1023) / 1024 + 8192 ))
    (( free_kib >= scratch_mib * 1024 )) ||
        die "GG_SPACE: donor scratch $((free_kib >> 20)) GiB available, $(((scratch_mib + 1023) >> 10)) GiB required"
    SYS="$work/bootstrap-system"
    hdiutil create -size "${scratch_mib}m" -fs APFS -volname GGBootstrap -type SPARSE "$work/bootstrap-root"
    attach_private "$SYS" "$work/bootstrap-root.sparseimage"
    gg_stage="GG_BOOTSTRAP_KC: populating scratch System build $gg_build"
    sudo -n diskutil enableOwnership "$SYS"
    sudo -n install -d -m 755 "$SYS/$sle" "$SYS/System/Library/CoreServices"         "$SYS/System/Library/Kernels" "$SYS/usr/standalone" "$SYS/.darwin27-kc-build"
    sudo -n ditto "$fs/System/Library/CoreServices/SystemVersion.plist" "$SYS/System/Library/CoreServices/SystemVersion.plist"
    [[ $(plutil -extract ProductBuildVersion raw -o - "$SYS/System/Library/CoreServices/SystemVersion.plist") == "$gg_build" ]]
    if [[ -f $fs/usr/standalone/bootcaches.plist ]]; then
        sudo -n ditto "$fs/usr/standalone/bootcaches.plist" "$SYS/usr/standalone/bootcaches.plist"
    fi
    sudo -n ditto --rsrc --extattr --acl "$fs/$sle" "$SYS/$sle"
    sudo -n ditto --rsrc --extattr --acl "/$sle" "$SYS/$sle"
    sudo -n chown -R root:wheel "$work/kdk-intel"
    sudo -n ditto --rsrc --extattr --acl "$work/kdk-intel" "$SYS/$sle"
    sudo -n install -o root -g wheel -m 644 "$kernel" "$SYS/System/Library/Kernels/kernel"
    pinned 8117f0996bd735792bac41c5a4233e41d12562a7e81170e5ef81e93a352179f9 /usr/bin/kmutil
    printf 'GOLDENGATE_STAGE=bootstrap-kc\n'
    progress prepare 40 'Linking the bootstrap BootKC with Tahoe kmutil'
    gg_stage="GG_BOOTSTRAP_KC: kmutil create on scratch System build $gg_build"
    B=/.darwin27-kc-build
    sudo -n /usr/bin/kmutil create -n boot -a x86_64 --allow-missing-kdk         -R "$SYS" -k "$SYS/System/Library/Kernels/kernel" -V release -B "$B/BootKernelExtensions.kc"
    bootkc="$SYS$B/BootKernelExtensions.kc"
    "$python" -I -B patches/darwin27-kernel/src/members.py "$bootkc" > "$work/bootstrap-members.txt"
    "$python" -I -B - "$work" "$bootkc" "$kernel" "$kernel_uuid" <<'PY'
import json, runpy, sys
from pathlib import Path
work, bootkc, kernel = map(Path, sys.argv[1:4])
p = runpy.run_path("tools/kernel-fixes/port_profile.py")
collection = p["Collection"](bootkc)
collection.check(p["Kernel"](kernel))
if collection.kernel_uuid != sys.argv[4]:
    sys.exit("GG_BOOTSTRAP_KC: unexpected kernel UUID " + str(collection.kernel_uuid))
ids = (work / "bootstrap-members.txt").read_text().splitlines()
expected = {"com.apple.kernel", "com.apple.iokit.IOSurface", "com.apple.security.sandbox"}
missing = sorted(expected - set(ids))
if missing:
    sys.exit("GG_BOOTSTRAP_KC: %d members; missing %s" % (len(ids), ", ".join(missing)))
repair = runpy.run_path("patches/hao-opencore/src/repair_binding.py")
identity = repair["members"](collection.data)
adapted = {name: identity.get(name, {}).get("uuid") for name in repair["ADAPTED_MEMBERS"]}
(work / "bootstrap-members.json").write_text(json.dumps(dict(ids=ids, adapted=adapted), sort_keys=True))
print("Bootstrap BootKC: %d members, kernel %s, adapted %s" % (len(ids), collection.kernel_uuid, adapted))
PY

    local fix=tools/kernel-fixes/kernel-fixes
    local donors="$work/kdk-donors" profile="$work/profile" cpout="$work/commpage"
    local efi="$work/repair-efi" binding="$work/binding" repair=patches/hao-opencore/src/repair_binding.py
    progress prepare 50 'Extracting Intel KDK donors'
    gg_stage='GG_REPAIR_INPUT: kdk-donors'
    "$python" -I -B "$fix" kdk-donors "$kdkroot" "$donors" --build 25G342
    progress prepare 60 "Completing the $gg_build kernel profile"
    gg_stage='GG_REPAIR_INPUT: complete-profile'
    "$python" -I -B "$fix" complete-profile \
        --profile "tools/kernel-fixes/profiles/$gg_build" --kernel "$kernel" --boot-kc "$bootkc" \
        --dyld-cache "$dyld" --donor-sandbox "$donors/Sandbox" \
        --donor-iosurface "$donors/IOSurface" --out "$profile"
    gg_repair profile
    progress prepare 70 'Compiling and verifying IntelCommpage'
    gg_stage='GG_REPAIR_INPUT: commpage-kext'
    "$python" -I -B "$fix" commpage-kext         --profile "$profile" --kernel "$kernel" --boot-kc "$bootkc" --dyld-cache "$dyld"         --donor-amfi "$donors/AppleMobileFileIntegrity" --donor-sandbox "$donors/Sandbox"         --donor-endpoint "$donors/EndpointSecurity" --out "$cpout"
    local header="$cpout/build/commpage_abi.hpp"
    gg_stage='GG_KEXT_SIGNATURE: verifying bootstrap IntelCommpage'
    codesign --verify --strict "$cpout/IntelCommpage.kext"
    progress prepare 80 'Building repairs and independently verifying the reference binding'
    gg_stage='GG_REPAIR_INPUT: build-repairs'
    "$python" -I -B "$fix" build-repairs --capture "$profile/early-vm.json"         --boot-kc "$bootkc" --commpage-artifact "$cpout" --output "$efi"
    gg_stage='GG_REPAIR_INPUT: repair_binding.py profile and bind'
    "$python" -I -B "$repair" profile --artifact "$efi" --boot-kc "$bootkc"         --metadata-kc "$bootkc" --abi-header "$header" --output "$binding"
    "$python" -I -B "$repair" bind --artifact "$efi" --profile "$binding/profile.json"         --boot-kc "$bootkc" --output "$work/reference-bound"
    gg_stage='GG_REPAIR_INPUT: independent bootstrap binder'
    sh patches/hao-opencore/make.sh "$work/binder"
    "$python" -I -B patches/hao-opencore/src/kc_bind.py --binder "$work/binder"         --boot-kc "$bootkc" --row "$efi" --profile "$binding/profile.json" --abi-header "$header"         --row-bound "$work/reference-bound" --out "$work/bootstrap-bound" --record "$work/bootstrap-binder.json"
    progress prepare 90 'Validating and staging the generated kernel repair group'
    gg_stage='GG_REPAIR_INPUT: packing and replaying the generated group'
    gg_repair pack
    detach_last
    detach_last
    detach_last
    rm -f -- "$work/bootstrap-root.sparseimage"
    gg_post generated-inputs application/x-tar "$work/generated.tar"
    gg_repair select "$work/generated" "$work/select-generated" on-donor
    gg_keep_kdk_subset "$kdkroot"
    sudo -n rm -rf -- "$work/kdk-expanded" "$work/kdk-intel" "$donors" "$work/bootstrap-prepare" \
        "$work/bootstrap-system" "$work/reference-bound" "$work/bootstrap-bound" "$work/commpage" \
        "$work/repair-efi" "$work/binding" "$work/replay" "$work/upload-replay"
}

choose_repairs() {
    local group="$work/manual" stage="$work/select-manual" name manual=1 hit=0
    local names=(kernel_repair_efi.tar kernel_repair_binding.tar intel_commpage_abi.hpp)
    progress prepare 12 'Selecting a verified kernel repair input group'
    if [[ $gg_build == 26B131 ]]; then
        mkdir "$group"
        for name in "${names[@]}"; do
            if ! fetch "$name" "$group/$name"; then
                manual=0
                break
            fi
        done
        if [[ $manual == 1 ]] && gg_repair verify "$group" "$work/verify-manual" manual-r44; then
            gg_repair select "$group" "$stage" manual-r44
            source_mode=manual-r44
            progress prepare 90 'Reusing the verified r44 repair group'
            return
        fi
        rm -rf "$group" "$work/verify-manual"
    fi
    gg_stage='GG_DONOR_CLT: determining donor toolchain and input identity'
    donor_tools
    gg_repair identity
    gg_post generated-inputs/resolve application/json "$work/identity.json"
    mv "$work/http-reply" "$work/resolve.json"
    fingerprint=$("$python" -I -B -c 'import json,re,sys; p=json.load(open(sys.argv[1]))["fingerprint"]; assert re.fullmatch("[0-9a-f]{64}",p); print(p)' "$work/resolve.json")
    if "$python" -I -B -c 'import json,sys; sys.exit(not json.load(open(sys.argv[1]))["hit"])' "$work/resolve.json"; then
        group="$work/cached"
        mkdir "$group"
        hit=1
        for name in "${names[@]}" provenance.json; do
            if ! curl --noproxy '*' -fsS -H "$auth" -o "$group/$name" "$bridge/generated-inputs/$name"; then
                hit=0
                break
            fi
        done
        if [[ $hit == 1 ]] && gg_repair verify "$group" "$work/verify-cached" generated-candidate; then
            gg_repair select "$group" "$work/select-cached" generated-candidate
            source_mode=generated-candidate
            progress prepare 90 'Reusing the verified locally generated repair group'
            return
        fi
        printf 'GG_REPAIR_INPUT: cached group failed replay, generating once\n' >&2
        rm -rf "$group" "$work/verify-cached"
    fi
    gg_stage='GG_DONOR_CLT: compile, link and sign smoke test'
    donor_smoke
    generate_repairs
    source_mode=on-donor
}

test_firmlink() {
    local tool=$1 rc=0 data_volume container test_data
    "$tool" || rc=$?
    [[ $rc == 2 ]] || die "GG_FIRMLINK_TOOL rc=$rc: fl cannot run on this Tahoe donor"
    gg_stage='GG_FIRMLINK_TOOL: APFS System/Data smoke test'
    hdiutil create -size 2048m -fs APFS -volname GGFirmlinkData -type SPARSE "$work/fl-root"
    local system="$work/fl-system" data="$work/fl-data" info="$work/fl-data.plist"
    attach_private "$data" "$work/fl-root.sparseimage"
    diskutil info -plist "$data" > "$info"
    data_volume=$(plutil -extract DeviceIdentifier raw -o - "$info")
    container=$(plutil -extract APFSContainerReference raw -o - "$info")
    mkdir "$system"
    sudo -n diskutil apfs changeVolumeRole "$data_volume" D >/dev/null
    sudo -n diskutil apfs addVolume "$container" APFS GGFirmlinkSystem -role S -groupWith "$data_volume" -mountpoint "$system" >/dev/null
    "$python" -I -B - "$system" "$data" "$container" "${mounts[$((mount_count - 1))]}" <<'PY'
import plistlib
import subprocess
import sys

def diskutil(*argv):
    return plistlib.loads(subprocess.check_output(["diskutil", *argv]))

system, data = (diskutil("info", "-plist", p) for p in sys.argv[1:3])
container = sys.argv[3]
groups = [info.get("APFSVolumeGroupID") for info in (system, data)]
containers = diskutil("apfs", "list", "-plist", container)["Containers"]
assert len(containers) == 1 and containers[0]["ContainerReference"] == container
stores = containers[0]["PhysicalStores"]
assert len(stores) == 1
store = diskutil("info", "-plist", stores[0]["DeviceIdentifier"])
assert "/dev/" + store["ParentWholeDisk"] == sys.argv[4]
roles = {item["DeviceIdentifier"]: set(item["Roles"]) for item in containers[0]["Volumes"]}
assert groups[0] and groups[0] == groups[1]
for info, point, role in zip((system, data), sys.argv[1:3], ("System", "Data")):
    assert info["APFSContainerReference"] == container and info["MountPoint"] == point
    assert roles[info["DeviceIdentifier"]] == {role}
PY
    sudo -n mkdir "$system/probe" "$data/probe"
    sudo -n "$tool" set "$system/probe" probe || die 'GG_FIRMLINK_TOOL: set failed on the private APFS volume'
    test_data=$(sudo -n "$tool" get "$system/probe") || die 'GG_FIRMLINK_TOOL: get failed on the private APFS volume'
    [[ $test_data == *"rc=0 errno=0() target='probe'"* ]] || die 'GG_FIRMLINK_TOOL: firmlink readback differs from the target just written'
    sudo -n diskutil unmount "$system"
    detach_last
    rm "$work/fl-root.sparseimage"
}
