import hashlib
import json
import os
import plistlib
import re
import runpy
import shutil
import stat
import sys
import tarfile
from pathlib import Path

work = Path(sys.argv[1])
action = sys.argv[2]
top = Path.cwd()
fixed = json.loads((work / "fixed.json").read_text())
build_id = fixed["target_build"]
golden = top / "pipeline/inputs/golden" / build_id
pins = json.loads((work / "pins.json").read_text())
lock = runpy.run_path(str(top / "pipeline/lock.py"))
kext = "EFI/OC/Kexts/IntelCommpage.kext"
binary = kext + "/Contents/MacOS/IntelCommpage"
efi_files = {"build.json", "EFI/OC/config.plist", kext + "/Contents/Info.plist",
             binary, kext + "/Contents/_CodeSignature/CodeResources"}
efi_dirs = {str(parent) for name in efi_files for parent in Path(name).parents if str(parent) != "."}
binding_files = {"profile.json", "metadata-review.json"}
names = {"kernel_repair_efi": "kernel_repair_efi.tar",
         "kernel_repair_binding": "kernel_repair_binding.tar",
         "intel_commpage_abi": "intel_commpage_abi.hpp"}
kernel_uuid, kernel_sha = {
    "26B131": ("037e7b860ac83c67afb87c2c86435e9a", "3c9317518535791503970fbec322b9bba70e91f3a233536205ccd77b047ffc83"),
    "26C62": ("a1aa6c155137356b87959a135d3e8a0a", "7c4084c5069889d7a343e49ccc06a91f862f18055096a90e4c30ae90f7d2f8b7"),
}[build_id]
recipe = f"tools/kc-binder/recipes/{build_id}.json"


def require(condition, detail):
    if not condition:
        sys.exit("GG_REPAIR_INPUT: " + detail)


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def canonical(obj):
    return (json.dumps(obj, ensure_ascii=False, separators=(",", ":"), sort_keys=True)
            .replace("\u2028", "\\u2028").replace("\u2029", "\\u2029").encode())


def read(path):
    return json.loads(path.read_bytes())


def write(path, value):
    path.write_bytes(canonical(value))


def tree_sha(root):
    """Names, types, modes and contents of the native input tree, with no mount path."""
    digest = hashlib.sha256()
    def visit(folder):
        for entry in sorted(folder.iterdir(), key=lambda item: item.name):
            info = entry.lstat()
            mode = stat.S_IMODE(info.st_mode)
            name = str(entry.relative_to(root))
            if stat.S_ISLNK(info.st_mode):
                value = [name, mode, "link", os.readlink(entry)]
            elif stat.S_ISDIR(info.st_mode):
                value = [name, mode, "dir"]
            else:
                require(stat.S_ISREG(info.st_mode), "unsupported native input " + name)
                value = [name, mode, "file", sha(entry)]
            digest.update(canonical(value) + b"\n")
            if stat.S_ISDIR(info.st_mode):
                visit(entry)
    visit(root)
    return digest.hexdigest()


def unpack(archive, dest, files, dirs):
    require(archive.stat().st_size <= 48 << 20, "repair tar too large")
    seen, members = set(), []
    total = 0
    root_seen = False
    dest.mkdir()
    with tarfile.open(archive, "r:") as tar:
        for item in tar:
            if item.name in (".", "./") and item.isdir() and not root_seen:
                require(not item.pax_headers and not item.mode & ~0o755 and not item.size, "unexpected root mode")
                root_seen = True
                continue
            name = item.name.removeprefix("./").removesuffix("/")
            require(not item.pax_headers and not item.issparse() and not item.linkname
                    and not item.mode & ~0o755 and name not in seen,
                    "unexpected mode, attributes or duplicate member " + item.name)
            require((name in dirs and item.isdir() and item.mode & 0o500 == 0o500 and not item.size)
                    or (name in files and item.isreg() and 0 < item.size <= 48 << 20),
                    "unexpected path or type " + item.name)
            require(name != binary or item.mode & 0o100, "IntelCommpage is not executable")
            total += item.size
            require(total <= 64 << 20 and len(seen) < 512, "repair extraction limit exceeded")
            seen.add(name)
            item.name = name
            members.append(item)
        require(seen == files | dirs, "incomplete repair tree " + archive.name)
        tar.extractall(dest, members=members, filter="data")
    # data_filter deliberately changes modes. The approved original POSIX modes
    # participate in lock.py row_hash, so restore those exact modes.
    for item in members:
        (dest / item.name).chmod(item.mode)


def payload_files(efi):
    return {name: sha(efi / name) for name in sorted(efi_files)}


def association(efi, binding, header):
    profile = read(binding / "profile.json")
    require(isinstance(read(binding / "metadata-review.json"), list), "invalid metadata review")
    target = re.findall(r"(?m)^static const unsigned char target_uuid\[\] = \{([0-9,]+)\};$", header.read_text())
    require(len(target) == 1 and bytes(map(int,target[0].split(","))).hex() == kernel_uuid,
            "ABI header targets another kernel")
    require(profile["schema"] == 2 and profile["abi_header_sha256"] == sha(header),
            "binding profile schema or ABI header SHA mismatch")
    require(profile["payload_files"] == payload_files(efi), "binding profile payload SHA mismatch")
    early = read(efi / "build.json")["inputs"]["early_vm_repair"]
    capture = early["capture"]
    require(capture == profile["reference_capture"] and capture["kernel_uuid"] == kernel_uuid
            and profile["members"]["com.apple.kernel"]["uuid"] == kernel_uuid
            and profile["reference_collection_sha256"] == capture["collection_sha256"]
            and profile["reference_capture_sha256"] == early["capture_sha256"],
            "capture, binding profile and reference BootKC identities differ")
    config = plistlib.loads((efi / "EFI/OC/config.plist").read_bytes())["Kernel"]
    require(len(config["Patch"]) == len(profile["patches"]) == 4 and len(config["Add"]) == 1
            and config["Add"][0]["BundlePath"] == "IntelCommpage.kext"
            and config["Add"][0]["Enabled"] and config["Add"][0]["Arch"] == "x86_64",
            "unexpected early-VM or IntelCommpage config")
    for patch, reference in zip(config["Patch"], profile["patches"]):
        require((patch["Comment"], patch["Identifier"], hashlib.sha256(patch["Find"]).hexdigest(),
                 hashlib.sha256(patch["Replace"]).hexdigest()) ==
                (reference["comment"], reference["identifier"], reference["sha256"], reference["replacement_sha256"]),
                "early-VM patches differ from the binding profile")
    return profile


def check_locks(rows):
    baseline = work / "lock-baseline"
    current = top / "pipeline/inputs"

    def entries(root):
        tree = {}
        for p in root.rglob("*"):
            mode = p.lstat().st_mode
            require(stat.S_ISREG(mode) or stat.S_ISDIR(mode), "unexpected lock entry " + str(p.relative_to(root)))
            tree[p.relative_to(root)] = stat.S_ISDIR(mode)
        return tree

    tree = entries(baseline)
    require(tree == entries(current), "lock tree entries changed")
    require(set(rows) <= set(pins), "unexpected generated lock rows")
    changes = {golden.relative_to(current) / row: pin for row, pin in rows.items()}
    tools = work / "tool-provenance.json"
    if tools.exists():
        allowed = read(work / "tool-pins.json")["Rows"]
        recorded = read(tools)["Rows"]
        require(len(recorded) == len(allowed) and {row["Path"] for row in recorded} == set(allowed), "unexpected tool lock rows")
        for row in recorded:
            rel = Path(row["Path"])
            old, new = row["OldSHA256"], row["NewSHA256"]
            require(old == allowed[str(rel)]["sha"] and re.fullmatch(r"[a-f0-9]{64}", new) and row["Checks"]["replay"],
                    "invalid tool row " + str(rel))
            require(rel.name != "oclp_source" or new == old, "OCLP pin changed")
            changes[rel] = dict(old=old, new=new)
            dest = Path(lock["path"](str(current / rel.parent), rel.name))
            paths = {dest.name: dest} if dest.is_file() else {p.name: p for p in dest.iterdir()}
            if not dest.is_file():
                require(set(paths) == set(row["Files"]), "tool artifact layout changed " + str(rel))
            for name, path in paths.items():
                mode = path.lstat().st_mode
                require(stat.S_ISREG(mode) and row["Files"][name] == {"SHA256": sha(path), "Mode": stat.S_IMODE(mode)},
                        "tool artifact bytes or mode changed " + str(rel))
    for rel, directory in tree.items():
        if directory:
            continue
        original = (baseline / rel).read_bytes()
        if rel in changes:
            pin = changes[rel]
            original, count = re.subn(rb"(?m)^([ \t]*)" + pin["old"].encode() + rb"(?=[ \t])",
                                      lambda m: m[1] + pin["new"].encode(), original)
            require(count == 1, "expected one original pin in " + str(rel))
        require((current / rel).read_bytes() == original, "unexpected lock change " + str(rel))


def read_group(group, stage):
    stage.mkdir()
    efi, binding, header = (stage / name for name in names)
    unpack(group / names["kernel_repair_efi"], efi, efi_files, efi_dirs)
    unpack(group / names["kernel_repair_binding"], binding, binding_files, set())
    h = group / names["intel_commpage_abi"]
    require(0 < h.stat().st_size <= 1 << 20, "invalid ABI header size")
    shutil.copyfile(h, header)
    profile = association(efi, binding, header)
    rows = {}
    for row, entry in pins.items():
        old, dest = lock["rows"](str(golden))[row]
        require(old == entry["old"] and Path(dest) == top / entry["path"], f"{build_id} pin or path drift for " + row)
        rows[row] = dict(entry, new=lock["row_hash"](str(golden), row, str(stage / row)))
    return rows, profile


def verify_group(group, stage, mode):
    rows, profile = read_group(group, stage)
    if mode == "manual-r44":
        require(build_id == "26B131", "manual r44 repairs require 26B131")
        for row, pin in rows.items():
            require(pin["new"] == pin["old"], "%s expected=%s actual=%s" % (row, pin["old"], pin["new"]))
        return {}
    prov = read(group / "provenance.json")
    inputs = read(work / "identity.json")
    require(prov["schema"] == 1 and prov["inputs"] == inputs and prov["rows"] == rows and
            prov["fingerprint"] == read(work / "resolve.json")["fingerprint"] ==
            hashlib.sha256(canonical(inputs)).hexdigest(), "generated provenance or row pins differ")
    require(prov["files"] == {name: {"sha256": sha(group / name), "size": (group / name).stat().st_size}
                              for name in names.values()}, "generated archive transfer digest mismatch")
    proof = prov["proof"]
    require(proof["bootstrap_sha256"] == profile["reference_collection_sha256"] == profile["metadata_collection_sha256"]
            and proof["metadata_sha256"] == profile["metadata_collection_sha256"]
            and proof["profile_sha256"] == sha(stage / "kernel_repair_binding/profile.json")
            and proof["metadata_review_sha256"] == sha(stage / "kernel_repair_binding/metadata-review.json")
            and proof["capture_sha256"] == profile["reference_capture_sha256"]
            and proof["header_sha256"] == profile["abi_header_sha256"]
            and proof["kernel_uuid"] == kernel_uuid and proof["kernel_sha256"] == kernel_sha
            and proof["binding_mode"] == "exact-reference" and proof["binder_mode"] == "binder"
            and proof["binder_recipe"] == recipe and proof["generator_sha256"] == fixed["revision"],
            "generated bootstrap, binding or kernel proof mismatch")
    return rows


def tar_files(destination, root, names):
    with tarfile.open(destination, "x", format=tarfile.USTAR_FORMAT) as archive:
        for name in sorted(names):
            item = archive.gettarinfo(str(root / name), name)
            item.uid = item.gid = 0
            item.uname = item.gname = ""
            if item.isreg():
                with (root / name).open("rb") as stream:
                    archive.addfile(item, stream)
            else:
                require(item.isdir(), "unsupported generated type " + name)
                archive.addfile(item)


if action == "identity":
    tool = work / "tools"
    donor = {name: (tool / name).read_text().strip() for name in
             ("python", "clt", "clang", "clang++", "ld", "llvm-objdump", "sdk", "codesign")}
    volume = plistlib.loads((tool / "system.plist").read_bytes())
    donor.update(kmutil=sha(Path("/usr/bin/kmutil")),
                 system_volume=volume["VolumeUUID"] + "/" + volume.get("APFSSnapshotUUID", ""),
                 system_cache=tree_sha(Path("/System/Cryptexes/OS/System/Library/dyld")),
                 extensions=tree_sha(Path("/System/Library/Extensions")))
    write(work / "identity.json", {"schema": 1, "fixed": fixed, "donor": donor})
elif action == "check-locks":
    check_locks({} if sys.argv[3:] == ["tools-only"] else read(work / "selected-rows.json"))
elif action == "recipe":
    require(sha(top / recipe) == fixed["binder_recipe"], f"unexpected {build_id} binder recipe SHA")
elif action == "kernel":
    require(sys.argv[3] == build_id and sha(Path(sys.argv[4])) == kernel_sha, f"wrong kernel for {build_id}")
    print(kernel_uuid)
elif action == "profile":
    folder = work / "profile"
    profile = read(folder / "profile.json")
    require(not profile["pending"] and all(sha(folder / name) == item["sha256"]
            for name, item in profile["definitions"].items()), "pending or corrupt profile definitions")
elif action == "select":
    group, stage, mode = Path(sys.argv[3]), Path(sys.argv[4]), sys.argv[5]
    rows = verify_group(group, stage, mode)
    for row, pin in pins.items():
        dest = top / pin["path"]
        dest.parent.mkdir(parents=True, exist_ok=True)
        require(not dest.exists(), "repair input already exists " + row)
        shutil.move(stage / row, dest)
        if row in rows:
            rowfile = golden / row
            new, count = re.subn(rb"(?m)^" + pin["old"].encode() + rb"(?=[ \t])",
                                 rows[row]["new"].encode(), rowfile.read_bytes())
            require(count == 1, "expected exactly one original token in " + row)
            temp = rowfile.with_name("." + row + ".new")
            with temp.open("xb") as stream:
                stream.write(new)
            os.replace(temp, rowfile)
        lock["path"](str(golden), row)
    check_locks(rows)
    write(work / "selected-rows.json", rows)
elif action == "verify":
    verify_group(Path(sys.argv[3]), Path(sys.argv[4]), sys.argv[5])
elif action == "pack":
    output = work / "generated"
    output.mkdir()
    efi, binding, cpout = (work / name for name in ("repair-efi", "binding", "commpage"))
    header = cpout / "build/commpage_abi.hpp"
    profile = association(efi, binding, header)
    tar_files(output / names["kernel_repair_efi"], efi, efi_files | efi_dirs)
    tar_files(output / names["kernel_repair_binding"], binding, binding_files)
    shutil.copyfile(header, output / names["intel_commpage_abi"])
    rows, _ = read_group(output, work / "replay")
    record = read(work / "bootstrap-binder.json")
    reference = read(work / "reference-bound/build.json")["inputs"]["repair_binding"]
    bootstrap_sha = record["boot_kc_sha256"]
    require(reference["binding_mode"] == "exact-reference" and reference["target_collection_sha256"] == bootstrap_sha
            and record["mode"] == "binder" and record["recipe"] == recipe and not record["commpage_table"]["restamped"]
            and record["row_bound"] and record["kernel_uuid"] == kernel_uuid
            and record["profile_sha256"] == sha(binding / "profile.json") and record["abi_header_sha256"] == sha(header)
            and profile["reference_collection_sha256"] == profile["metadata_collection_sha256"] == bootstrap_sha,
            "bootstrap reference and independent binder did not agree")
    build = read(cpout / "build.json")
    require(build["kernel_uuid"] == kernel_uuid and build["inputs"]["kernel"]["sha256"] == kernel_sha
            and build["inputs"]["boot_kc"]["sha256"] == bootstrap_sha,
            "IntelCommpage build record has wrong kernel or BootKC")
    hashes = payload_files(efi)
    vendor = {name: tree_sha(top / "tools/kernel-fixes/vendor" / name)
              for name in ("XNU", "Lilu", "MacKernelSDK")}
    vendor["APPLE_LICENSE"] = sha(cpout / "APPLE_LICENSE")
    provenance = {
        "schema": 1, "fingerprint": read(work / "resolve.json")["fingerprint"], "inputs": read(work / "identity.json"),
        "rows": rows,
        "files": {name: {"sha256": sha(output / name), "size": (output / name).stat().st_size}
                  for name in names.values()},
        "proof": {
            "generator_sha256": fixed["revision"], "vendored": vendor,
            "donors": {name: item["sha256"] for name, item in read(work / "kdk-donors/build.json")["files"].items()},
            "rosetta_uuid": build["dyld_cache"]["uuid"].replace("-", "").lower(), "rosetta_family": "x86_64",
            "kernel_sha256": kernel_sha, "kernel_uuid": kernel_uuid, "bootstrap_sha256": bootstrap_sha,
            "metadata_sha256": profile["metadata_collection_sha256"],
            "members_sha256": sha(work / "bootstrap-members.json"),
            "definitions": {name: item["sha256"] for name, item in read(work / "profile/profile.json")["definitions"].items()},
            "header_sha256": sha(header),
            "kext": {name: digest for name, digest in hashes.items() if name.startswith(kext + "/")},
            "capture_sha256": profile["reference_capture_sha256"], "profile_sha256": sha(binding / "profile.json"),
            "metadata_review_sha256": sha(binding / "metadata-review.json"),
            "binding_mode": reference["binding_mode"], "binder_mode": record["mode"], "binder_recipe": recipe,
            "binder_sha256": sha(work / "bootstrap-binder.json"),
            "sources": {"repairs": "hao-patcher/tools/kernel-fixes/NOTICE.md",
                        "xnu": "hao-patcher/tools/kernel-fixes/vendor/XNU/APPLE_LICENSE (APSL 2.0)",
                        "apple": "User-provided KDK and Apple restore/donor material, local use",
                        "psp": "Dortania PatcherSupportPkg 2.0.5",
                        "source_commit": fixed["patcher_commit"]},
        },
    }
    write(output / "provenance.json", provenance)
    verify_group(output, work / "upload-replay", "on-donor")
    tar_files(work / "generated.tar", output, set(names.values()) | {"provenance.json"})
    require((work / "generated.tar").stat().st_size <= 64 << 20, "upload exceeds 64 MiB")
else:
    sys.exit("GG_REPAIR_INPUT: unknown input processing action")
