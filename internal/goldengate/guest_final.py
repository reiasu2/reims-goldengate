import contextlib
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import runpy
import shutil
import struct
import subprocess
import sys
import tarfile
import uuid

work, assembly, kit = map(Path, sys.argv[1:4])
target, mode, fingerprint, action = sys.argv[4:]
out = assembly / "work"
export = out / "boot-efi"
kext = Path("EFI/OC/Kexts/IntelCommpage.kext")
binary = kext / "Contents/MacOS/IntelCommpage"
proof = work / "final-proof.json"
kc_rel = Path("System/Library/KernelCollections/BootKernelExtensions.kc")


def require(test, message, code="GG_FINAL_BIND"):
    if not test:
        raise ValueError(code + ": " + message)


def run(*args):
    return subprocess.check_output([str(arg) for arg in args])


def read(path):
    return json.loads(path.read_bytes())


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def hashes(folder, prefix=Path(".")):
    result = {}
    for path in (folder / prefix).rglob("*"):
        require(not path.is_symlink(), "unexpected symlink in delivery tree")
        if path.is_file():
            result[str(path.relative_to(folder))] = sha(path)
    return result


def plist(*args):
    return plistlib.loads(run("diskutil", *args))


@contextlib.contextmanager
def mount(device, name, esp=False):
    point = work / ("final-" + name)
    point.mkdir(mode=0o700)
    old = plist("info", "-plist", device)
    require(not old.get("Mounted") and not old.get("MountPoint"), "device already mounted " + device)
    if esp:
        run("/sbin/mount_msdos", "-o", "nobrowse", "/dev/" + device, point)
    else:
        run("diskutil", "mount", "readOnly", "-mountPoint", point, device)
    try:
        info = plist("info", "-plist", device)
        require(Path(info["MountPoint"]).resolve() == point.resolve(), "unexpected mount path " + device)
        yield point
    finally:
        try:
            run("diskutil", "unmount", device)
        except subprocess.CalledProcessError as error:
            print("GG_FINAL_BIND: unmount failed for %s at %s" % (device, point), file=sys.stderr)
            raise error


def table_digest(data, table):
    start, size = table
    return hashlib.sha256(data[start:start+size]).hexdigest()


def unsigned_content(data, foundation):
    # codesign owns LC_CODE_SIGNATURE and the tail of __LINKEDIT. Compare
    # all other commands and every non-linkedit byte with the binder output.
    require(len(data) >= 32, "short kext Mach-O", "GG_KEXT_SIGNATURE")
    commands, signature = [], None
    end_commands = 32 + struct.unpack_from("<I", data, 20)[0]
    linkedit = None
    for command, at in foundation["commands"](data):
        size = struct.unpack_from("<I", data, at + 4)[0]
        raw = data[at:at+size]
        if command == 0x1d:
            require(signature is None, "multiple Mach-O signatures", "GG_KEXT_SIGNATURE")
            signature = struct.unpack_from("<II", raw, 8)
        elif command == 0x19 and raw[8:24].rstrip(b"\0") == b"__LINKEDIT":
            linkedit = struct.unpack_from("<Q", raw, 40)[0]
            # Only the VM and file sizes can change when replacing the signature.
            commands.append(raw[:32] + raw[40:48] + raw[56:])
        else:
            commands.append(raw)
    require(signature is not None and linkedit is not None, "missing kext signature", "GG_KEXT_SIGNATURE")
    start, size = signature
    require(end_commands <= linkedit <= start and start + size == len(data),
            "invalid signature extent", "GG_KEXT_SIGNATURE")
    return data[:16] + data[24:32], commands, data[end_commands:start].rstrip(b"\0")


def sign_haoexec(runtime, collection, payload, delivery, foundation):
    # The 26C62 runtime stamps the executable after signing it. Reproduce that
    # operation on APFS and compare the full bundle before replacing its signature.
    bundle = Path("EFI/OC/Kexts/HaoExec.kext")
    executable = bundle / "Contents/MacOS/HaoExec"
    stamp = runtime / "stamp_identity.py"
    require(sha(stamp) == "d5a8bc843a5aab90a3cf52ab1baa9dfb331dab620b9d71581e80d64ab7fbb8a4",
            "unexpected 26C62 HaoExec identity tool")
    shutil.copytree(runtime / bundle.name, delivery / bundle)
    run(sys.executable, "-I", "-B", stamp, collection, delivery / bundle)
    require(hashes(delivery, bundle) == hashes(payload, bundle), "HaoExec does not match this BootKC")
    run("codesign", "--force", "--sign", "-", "--timestamp=none", delivery / bundle)
    run("codesign", "--verify", "--strict", delivery / bundle)
    require(unsigned_content((payload / executable).read_bytes(), foundation) ==
            unsigned_content((delivery / executable).read_bytes(), foundation),
            "codesign changed the bound HaoExec contents", "GG_KEXT_SIGNATURE")
    return bundle


def efi_manifest(raw, files):
    return {**{key: raw[key] for key in ("kernel_collection_sha256", "os_build")}, "files": files}


def archive_delivery(payload):
    delivered_files = {}
    efi = payload / "EFI"
    require(not efi.is_symlink() and efi.is_dir(), "missing regular EFI directory")
    with tarfile.open(fileobj=sys.stdout.buffer, mode="w|gz", dereference=True) as archive:
        for path in (efi, *sorted(efi.rglob("*"))):
            name = path.relative_to(payload).as_posix()
            require(not path.is_symlink(), "unexpected symlink in delivery tree: " + name)
            member = archive.gettarinfo(str(path), name)
            require(member is not None and (member.isdir() or member.isreg()),
                    "unexpected type in delivery tree: " + name)
            if member.isdir():
                archive.addfile(member)
                continue
            with path.open("rb") as stream:
                delivered_files[name] = hashlib.file_digest(stream, "sha256").hexdigest()
                stream.seek(0)
                archive.addfile(member, stream)
    return delivered_files


def storage_drivers(data):
    if len(data) < 32:
        return None
    magic, cpu, _, filetype, count, command_bytes = struct.unpack_from("<6I", data)
    end = 32 + command_bytes
    if (magic, cpu, filetype) != (0xfeedfacf, 0x01000007, 12) or end > len(data):
        return None
    entries = set()
    offset = 32
    for _ in range(count):
        if offset + 8 > end:
            return None
        command, size = struct.unpack_from("<2I", data, offset)
        if size < 8 or size % 8 or offset + size > end:
            return None
        if command == 0x80000035:  # LC_FILESET_ENTRY
            if size < 32:
                return None
            name_offset = struct.unpack_from("<I", data, offset + 24)[0]
            if not 32 <= name_offset < size:
                return None
            name_end = data.find(b"\0", offset + name_offset, offset + size)
            if name_end == -1:
                return None
            entries.add(data[offset + name_offset:name_end])
        offset += size
    if offset != end:
        return None
    return dict(appleVirtIO=b"com.apple.driver.AppleVirtIO" in entries,
                ioNVMeFamily=b"com.apple.iokit.IONVMeFamily" in entries)


def assemble_record():
    upstream = read(export / "manifest.json")
    if action == "record":
        record = read(proof)
        require(record["upstream_manifest"] == efi_manifest(upstream, upstream["files"])
                and record["boot_kc_sha256"] == upstream["kernel_collection_sha256"],
                "EFI manifest changed since final verification")
        record["delivery_manifest"] = efi_manifest(upstream, archive_delivery(export / "payload"))
        (work / "final-binder.json").write_text(json.dumps(record, separators=(",", ":")))
        return

    fixed = read(work / "fixed.json")
    build_id = fixed["target_build"]
    kernel_uuid = {"26B131": "037e7b860ac83c67afb87c2c86435e9a",
                   "26C62": "a1aa6c155137356b87959a135d3e8a0a"}[build_id]
    recipe = f"tools/kc-binder/recipes/{build_id}.json"
    rec = read(out / "post/hao-opencore/kc-binder.json")
    collection = out / "BootKernelExtensions.kc"
    kc = collection.read_bytes()
    kc_hash = hashlib.sha256(kc).hexdigest()
    require(upstream["os_build"] == build_id and upstream["kernel_collection_sha256"] == rec["boot_kc_sha256"] == kc_hash
            and rec["kernel_uuid"] == kernel_uuid and rec["recipe"] == recipe
            and rec["mode"] in ("binder", "binder-only") and len(rec["patches"]) == 4,
            "inconsistent final BootKC or binder: copy=%s export=%s binder=%s mode=%s" %
            (kc_hash, upstream["kernel_collection_sha256"], rec["boot_kc_sha256"], rec["mode"]))
    post = kit / "patches/hao-opencore"
    if not post.is_dir():
        # The staged configuration is the authority on the post's folder.
        config = read(out / "build.json")["configuration"]
        post = Path(next(item["folder"] for item in config["posts"] if item["name"] == "hao-opencore"))
    require(sha(post / "build" / recipe) == fixed["binder_recipe"], "unexpected staged binder recipe SHA")
    require(rec["profile_sha256"] == sha(post / "inputs/kernel_repair_binding/profile.json")
            and rec["abi_header_sha256"] == sha(post / "inputs/intel_commpage_abi")
            and rec["row_record_sha256"] == sha(post / "inputs/kernel_repair_efi/build.json"),
            "final binder used a different repair group")
    repair = runpy.run_path(str(post / "src/repair_binding.py"))
    boot_uuid = repair["outer_uuid"](kc).hex()
    drivers = storage_drivers(kc)
    del kc
    reference_path = out / "post/hao-opencore/kernel-repair-binding.json"
    reference_reason = ""
    if rec["mode"] == "binder":
        ref = read(reference_path)["inputs"]["repair_binding"]
        reference_mode = ref["binding_mode"]
        require(rec["row_bound"] and ref["target_collection_sha256"] == kc_hash and
                ref["profile_sha256"] == rec["profile_sha256"], "reference binding identity mismatch")
    else:
        require(not rec["row_bound"] and not reference_path.exists(), "unexpected reference output for binder-only")
        reference_mode = "rejected"
        with (work / "assembly.log").open(errors="replace") as log:
            for line in log:
                if line.startswith(("ValueError:", "repair_binding:")):
                    reference_reason = line.strip()[:4096]
                elif not reference_reason and "do not bind to this BootKC" in line:
                    reference_reason = line.strip()[:4096]
        require(reference_reason, "missing logged reference refusal")
        if user := os.environ.get("SUDO_USER"):
            reference_reason = reference_reason.replace("/Users/" + user + "/", "/Users/[donor]/")

    build = read(out / "build.json")
    require(build["status"] == "assembled", "upstream assembly did not finish")
    volumes = build["volumes"]
    require(re.fullmatch(r"disk[0-9]+", target) and volumes["esp"] in (target + "s1", "/dev/" + target + "s1"),
            "unexpected EFI partition")
    disk = plist("info", "-plist", target)
    block_size = disk["DeviceBlockSize"]
    require(disk["WholeDisk"] and disk["Internal"] and block_size in (512, 4096), "invalid target whole disk")
    fd = os.open("/dev/r" + target, os.O_RDONLY)
    try:
        gpt = os.pread(fd, block_size, block_size)
    finally:
        os.close(fd)
    require(len(gpt) == block_size and gpt[:8] == b"EFI PART", "missing target GPT header")
    disk_uuid = uuid.UUID(bytes_le=gpt[56:72])
    require(disk_uuid.int != 0, "empty target GPT disk UUID")
    containers = plist("apfs", "list", "-plist")["Containers"]
    stores = [item for item in containers
              if [store["DeviceIdentifier"] for store in item["PhysicalStores"]] == [target + "s2"]]
    require(len(stores) == 1, "missing target APFS container")
    roles = {item["DeviceIdentifier"]: set(item["Roles"]) for item in stores[0]["Volumes"]}
    group = uuid.UUID(build["group_uuid"])
    require(group.int != 0, "empty target APFS volume group UUID")
    for name in ("system", "data", "preboot"):
        device = volumes[name]
        require(roles.get(device) == {name.title()},
                name + " lies outside the target APFS container or has the wrong role")
        if name != "preboot":
            info = plist("info", "-plist", device)
            require(uuid.UUID(info["APFSVolumeGroupID"]) == group, name + " disagrees with the assembled APFS volume group")
    with mount(volumes["system"], "system") as system:
        require(sha(system / kc_rel) == kc_hash, "target System BootKC SHA mismatch")
    with mount(volumes["preboot"], "preboot") as preboot:
        require(sha(preboot / build["group_uuid"] / "boot" / kc_rel) == kc_hash, "target Preboot BootKC SHA mismatch")

    payload = export / "payload"
    require(hashes(payload, Path("EFI")) == {name: digest for name, digest in upstream["files"].items() if name.startswith("EFI/")},
            "upstream EFI manifest mismatch")
    binder_files = rec["files"]
    require(all(upstream["files"][name] == digest for name, digest in binder_files.items()
                if name.startswith(str(kext) + "/")), "exported kext differs from binder")
    table = rec["commpage_table"]
    source = post / "inputs/kernel_repair_efi"
    before = (source / binary).read_bytes()
    bound = (payload / binary).read_bytes()
    before_sha = hashlib.sha256(bound).hexdigest()
    require(table["kext_binary_sha256"] == {"row": hashlib.sha256(before).hexdigest(), "installed": before_sha},
            "binder binary SHA mismatch", "GG_KEXT_SIGNATURE")
    require({name: digest for name, digest in hashes(source, kext).items() if name != str(binary)} ==
            {name: digest for name, digest in hashes(payload, kext).items() if name != str(binary)},
            "binder changed another IntelCommpage bundle member", "GG_KEXT_SIGNATURE")
    foundation = runpy.run_path(str(post / "build/tools/kernel-foundation/commpage_build.py"))
    where = foundation["find_table"](bound)
    require(not table["load_time"] or where is not None and table_digest(bound, where) == table["sha256"],
            "binder table digest mismatch", "GG_KEXT_SIGNATURE")
    delivery = work / "delivery"
    delivery.mkdir(mode=0o700)
    shutil.copytree(payload / kext, delivery / kext)
    if table["restamped"]:
        require(rec["mode"] == "binder-only" and where is not None and where == foundation["find_table"](before),
                "unexpected restamp or changed table location", "GG_KEXT_SIGNATURE")
        start, size = where
        require(before[:start] == bound[:start] and before[start+size:] == bound[start+size:],
                "restamp changed bytes outside __DATA,__ic_table", "GG_KEXT_SIGNATURE")
    try:
        if table["restamped"]:
            run("codesign", "--force", "--sign", "-", delivery / kext)
        run("codesign", "--verify", "--strict", "--verbose=2", delivery / kext)
    except subprocess.CalledProcessError as error:
        print("GG_KEXT_SIGNATURE: IntelCommpage.kext table SHA-256=%s rc=%d" %
              (table["sha256"], error.returncode), file=sys.stderr)
        raise
    signed = (delivery / binary).read_bytes()
    after_sha = hashlib.sha256(signed).hexdigest()
    require(struct.unpack_from("<II", signed) == (0xfeedfacf, 0x01000007), "IntelCommpage architecture changed",
            "GG_KEXT_SIGNATURE")
    info = plistlib.loads((delivery / kext / "Contents/Info.plist").read_bytes())
    require(info["CFBundleIdentifier"] == "com.apple.kec.IntelCommpage",
            "IntelCommpage bundle identifier changed", "GG_KEXT_SIGNATURE")
    if table["restamped"]:
        require(unsigned_content(bound, foundation) == unsigned_content(signed, foundation)
                and table_digest(signed, foundation["find_table"](signed)) == table["sha256"],
                "codesign changed the bound table or non-signature contents", "GG_KEXT_SIGNATURE")
    else:
        require(hashes(delivery, kext) == hashes(payload, kext), "original kext bytes changed", "GG_KEXT_SIGNATURE")

    bundles = [kext]
    if build_id == "26C62":
        bundles.append(sign_haoexec(post / "inputs/hao_runtime", collection, payload, delivery, foundation))
    with mount(target + "s1", "esp", esp=True) as esp:
        for bundle in bundles:
            require(hashes(esp, bundle) == hashes(payload, bundle), "unexpected target ESP bundle " + bundle.name)
            if bundle == kext and not table["restamped"]:
                continue
            for folder in (esp, payload):
                run("ditto", "--norsrc", "--noextattr", "--noacl", delivery / bundle, folder / bundle)
                require(hashes(folder, bundle) == hashes(delivery, bundle), "signed kext copy did not verify",
                        "GG_KEXT_SIGNATURE")
    record = dict(schema=1, source_mode=mode, fingerprint=fingerprint, boot_kc_sha256=kc_hash,
                  boot_kc_uuid=boot_uuid, kernel_uuid=kernel_uuid, reference_mode=reference_mode,
                  target_disk_uuid=str(disk_uuid), target_volume_group_uuid=str(group),
                  reference_reason=reference_reason, mode=rec["mode"], recipe=recipe,
                  restamped=table["restamped"], table_sha256=table["sha256"] or "",
                  pre_signature_kext_sha256=before_sha, signed_kext_sha256=after_sha,
                  upstream_manifest=efi_manifest(upstream, upstream["files"]))
    if drivers is not None:
        record["storageDrivers"] = drivers
    proof.write_text(json.dumps(record))
    print("Final binding: %s (%s); IntelCommpage signature verified" % (rec["mode"], reference_mode))


try:
    if action == "failure":
        rel = read(work / "pins.json")["kernel_repair_binding"]["path"]
        reference = read(work / "patcher" / rel / "profile.json")["reference_collection_sha256"]
        collection = out / "BootKernelExtensions.kc"
        final = sha(collection) if collection.is_file() else "unavailable"
        print("GG_FINAL_BIND: reference BootKC=%s final BootKC=%s mode=failed" % (reference, final), file=sys.stderr)
    else:
        assemble_record()
except subprocess.CalledProcessError as error:
    print("GG_FINAL_BIND: %s exited %d" % (Path(error.cmd[0]).name, error.returncode), file=sys.stderr)
    sys.exit(error.returncode)
except (OSError, ValueError, KeyError) as error:
    sys.exit("GG_FINAL_BIND: " + str(error))
