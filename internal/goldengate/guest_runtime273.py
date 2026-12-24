"""Complete the HAO 26C62 payload from a verified IPSW on the donor."""
import hashlib
import io
import os
import plistlib
import re
import runpy
import shutil
import subprocess
import sys
import tarfile
import tempfile
from contextlib import ExitStack
from pathlib import Path


ARCHIVE_SHA = "0c41f0214bf7c0e4a97fd23c55d7f608f8fa0549180366fd3fc5291c8083181d"
MANIFEST_SHA = "759c92ccf1385d5f74e0f96cd5270237c3818af932da7f428351e32aa8926d5d"
PAYLOAD_SHA = "029f0b896aa40b9049c9268c6004feb615444da8acd24abc00153b59a2168ba7"
DEST = Path("store/artifacts/hao-runtime-26C62")


def mount(stack, image, point):
    point.mkdir()
    # As in make-on-mac's root_view, let the unprivileged packager read root-owned programs.
    owners = "on" if image.name == "rosetta.dmg" else "off"
    data = subprocess.check_output(["hdiutil", "attach", "-readonly", "-nobrowse", "-owners", owners,
                                    "-mountpoint", point, "-plist", image])
    entries = plistlib.loads(data)["system-entities"]
    device = next(row["dev-entry"] for row in entries if re.fullmatch("/dev/disk[0-9]+", row.get("dev-entry", "")))
    stack.callback(subprocess.run, ["hdiutil", "detach", device], check=True)
    mounts = [row["mount-point"] for row in entries if row.get("mount-point")]
    if len(mounts) != 1 or not point.samefile(mounts[0]) or not point.is_mount():
        sys.exit(f"GG_RUNTIME_273: unexpected mount for {image.name}")
    if not os.statvfs(point).f_flag & os.ST_RDONLY:
        sys.exit(f"GG_RUNTIME_273: {image.name} is not read-only")
    return point


def unpack(archive, destination):
    data = archive.read_bytes()
    if hashlib.sha256(data).hexdigest() != ARCHIVE_SHA:
        sys.exit("GG_RUNTIME_273: HAO archive SHA-256 mismatch")
    with tarfile.open(fileobj=io.BytesIO(data)) as package:
        package.extractall(destination, filter="data")
    lib = destination / "payload/root/usr/lib/hao"
    (lib / "aot").mkdir()
    (lib / "definitions").mkdir()
    # The stub generator looks up these two libraries beside its build inputs.
    for name in ("libhao.dylib", "libhao_identity.dylib"):
        shutil.copyfile(lib / name, destination / "build" / name)


def main(top, archive):
    lock = runpy.run_path(str(top / "pipeline/lock.py"))
    rows = top / "pipeline/inputs/golden/26C62"
    images = Path(lock["path"](str(rows), "golden_gate_userspace"))
    target = top / DEST
    target.mkdir()
    unpack(archive, target)
    work = Path(tempfile.mkdtemp(dir=target))
    tools = target / "tools"
    with ExitStack() as stack:
        fs, os_image, app, rosetta = (mount(stack, images / (name + ".dmg"), work / name)
                                      for name in ("filesystem", "os", "app", "rosetta"))
        version = plistlib.loads((fs / "System/Library/CoreServices/SystemVersion.plist").read_bytes())
        if version["ProductBuildVersion"] != "26C62":
            sys.exit("GG_RUNTIME_273: expected macOS build 26C62")
        cache = rosetta / "System/Library/dyld"
        with (cache / "dyld_shared_cache_x86_64").open("rb") as source:
            source.seek(0x58)
            if source.read(16).hex() != "2faf0e8b21093e8da587e0885e369d8f":
                sys.exit("GG_RUNTIME_273: unexpected x86_64 shared cache UUID")
        subprocess.run([sys.executable, "-I", "-B", tools / "hao_ifunit.py", "match",
                        target / "payload/root/usr/lib/hao/if", cache], check=True)
        # E3 resolves these mounts inside the target tree, including its symlinks.
        subprocess.run([sys.executable, "-I", "-B", tools / "hao-runtime-on-mac",
                        "--cryptex", f"OS={os_image}", "--cryptex", f"App={app}", fs, cache],
                       env={**os.environ, "TMPDIR": str(work)}, check=True)
    with (rows / "hao_runtime").open("x") as row:
        row.write(f"# check: payload os_build=26C62 layout_version=1 manifest_sha256={MANIFEST_SHA}\n"
                  f"{PAYLOAD_SHA} {DEST}/payload\n")
    lock["path"](str(rows), "hao_runtime")
    print("GG_RUNTIME_273: 26C62 HAO payload verified", flush=True)


if __name__ == "__main__":
    main(Path(sys.argv[1]).resolve(), Path(sys.argv[2]))
