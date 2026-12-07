
gg_release_userspace_aea() {
    "$python" -I -B - "$TOP" "$1" <<'GG_RELEASE_AEA'
from pathlib import Path
import sys

top, payload = map(Path, sys.argv[1:])
if payload.name == "payload" and payload.parent.parent == top / "store/artifacts" and payload.resolve() == payload:
    sources = payload.parent / "sources"
    if sources.is_dir() and not sources.is_symlink():
        for path in sources.glob("*.aea"):
            if not path.is_symlink() and path.is_file():
                path.unlink()
GG_RELEASE_AEA
}

gg_kdk_manifest='
from pathlib import Path
import hashlib
import json
import os
import stat
import sys

root = Path(sys.argv[1])
entries = {}

def record(path):
    name = path.relative_to(root).as_posix()
    st = path.lstat()
    mode = stat.S_IMODE(st.st_mode)
    if stat.S_ISLNK(st.st_mode):
        entries[name] = ["link", os.readlink(path)]
    elif stat.S_ISDIR(st.st_mode):
        entries[name] = ["directory", mode]
        for child in path.iterdir():
            record(child)
    else:
        with path.open("rb") as file:
            entries[name] = ["sha256", hashlib.file_digest(file, "sha256").hexdigest(), mode]

try:
    record(root / "Extensions")
    record(root / "SystemVersion.plist")
    manifest = json.dumps(entries, sort_keys=True) + "\n"
    if len(sys.argv) > 2:
        sys.exit(len(entries) <= 2 or (root / ".manifest").read_text() != manifest)
    sys.stdout.write(manifest)
except (OSError, UnicodeError):
    sys.exit(1)
'

gg_keep_kdk_subset() {
    local root=$1 subset="$work/kdk-stage"
    mkdir -m 0700 "$subset"
    cp -Rc -p "$root/System/Library/Extensions" "$subset/Extensions"
    cp -c -p "$root/System/Library/CoreServices/SystemVersion.plist" "$subset/SystemVersion.plist"
    printf '%s\n' "$donor_build" > "$subset/build"
    "$python" -I -B -c "$gg_kdk_manifest" "$subset" > "$subset/.manifest"
    chmod 0500 "$subset"
}

gg_stage_kdk_input() {
    "$python" -I -B - "$gg_kdk_manifest" <<'GG_PATCH_KDK_INPUTS'
from pathlib import Path
from shlex import quote
import sys

# This checkout was unpacked into the current build's private workspace.
p = Path("pipeline/stages/inputs.sh")
text = p.read_text()
original = """W=$(mktemp -d $V/kdk-x.XXXXXX); mkdir $W/m
hdiutil attach -readonly -nobrowse -mountpoint $W/m $KDKDMG >/dev/null
pkgutil --expand-full $W/m/KernelDebugKit.pkg $W/x >/dev/null; hdiutil detach $W/m >/dev/null
K=$SHARE/kdk/$KDK; mkdir -p $K/System/Library/CoreServices
ditto $W/x/KDK.pkg/Payload/System/Library/Extensions $K/System/Library/Extensions
cp $W/x/KDK.pkg/Payload/System/Library/CoreServices/SystemVersion.plist $K/System/Library/CoreServices/
rm -rf $W
"""
verify = f'{quote(sys.executable)} -I -B -c {quote(sys.argv[1])} "$subset" verify'
reuse = """subset=${GG_KDK_SUBSET:-}
kdk_build=${KDK%.kdk}; kdk_build=${kdk_build##*_}
if [[ -n "$subset" && -d "$subset/Extensions" && -f "$subset/SystemVersion.plist" && -f "$subset/build" && -f "$subset/.manifest" &&
      $(<"$subset/build") == "$kdk_build" &&
      $(plutil -extract ProductBuildVersion raw -o - "$subset/SystemVersion.plist") == "$kdk_build" ]] && """ + verify + "; then\n" + """
    K=$SHARE/kdk/$KDK; mkdir -p "$K/System/Library/CoreServices"
    ditto "$subset/Extensions" "$K/System/Library/Extensions"
    cp "$subset/SystemVersion.plist" "$K/System/Library/CoreServices/"
else
""" + original + "fi\n"
if text.count(original) != 1:
    sys.exit("GG_KDK_PAYLOAD: unexpected pipeline/stages/inputs.sh expansion block")
p.write_text(text.replace(original, reuse, 1))
GG_PATCH_KDK_INPUTS
}
