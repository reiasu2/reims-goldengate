"""Produce the allowlisted tools from checked sources, then replay them before use."""

import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import runpy
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
from types import SimpleNamespace


work = Path(sys.argv[1])
action = sys.argv[2]
top = work / "patcher"
production = work / "tool-production"
patcher = production / "patcher"
baseline = work / "lock-baseline"
locks = top / "pipeline/inputs"
staged = work / "tool-staged"
record_path = work / "tool-provenance.json"
config = json.loads((work / "tool-pins.json").read_text())
build_id = json.loads((work / "fixed.json").read_text())["target_build"]
lock = runpy.run_path(str(top / "pipeline/lock.py"))

# OCLP declares text=auto. Git archive must use LF even with the exact pinned tree.
os.environ.update(GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1", GIT_TERMINAL_PROMPT="0",
                  GIT_CONFIG_COUNT="2", GIT_CONFIG_KEY_0="core.autocrlf", GIT_CONFIG_VALUE_0="false",
                  GIT_CONFIG_KEY_1="core.eol", GIT_CONFIG_VALUE_1="lf")


def expect(condition, reason):
    if not condition:
        sys.exit("GG_TOOL_PIN: " + reason)


def output(*args, cwd=None):
    result = subprocess.run(args, cwd=cwd, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if result.returncode:
        print(result.stdout, file=sys.stderr, end="")
        result.check_returncode()
    return result.stdout.strip()


def git(repo, *args):
    return output("git", "-c", "core.autocrlf=false", "-c", "core.hooksPath=/dev/null", "-C", repo, *args)


def sha(file):
    with file.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def checkout(key, commit):
    bundle = work / (key + ".bundle")
    dest = production / key
    git(production, "init", "--bare", "--quiet", key + "-verify")
    git(production / (key + "-verify"), "bundle", "verify", str(bundle))
    expect(git(production, "bundle", "list-heads", str(bundle)) == commit + " refs/heads/goldengate",
           key + " does not identify the pinned Git ref")
    git(production, "clone", "--quiet", "--no-checkout", "--branch", "goldengate", str(bundle), str(dest))
    git(dest, "checkout", "--quiet", "--detach", commit)
    expect(git(dest, "rev-parse", "HEAD") == commit and not git(dest, "status", "--porcelain"), key + " checkout mismatch")
    return dest


def inspect_binary(path, archs, kind):
    expect("Mach-O" in output("file", "-b", path), f"{path.name}: not Mach-O")
    expect(set(output("lipo", "-archs", path).split()) == set(archs), f"{path.name}: unexpected architectures")
    for arch in archs:
        header = output("otool", "-arch", arch, "-hv", path)
        expect(len(re.findall(r"\b" + kind + r"\b", header)) == 1, f"{path.name}: unexpected {arch} Mach-O type")


def sign_check(path):
    output("codesign", "--verify", "--strict", "--all-architectures", path)
    expect("Signature=adhoc" in output("codesign", "-d", "--verbose=4", path).splitlines(),
           f"{path.name}: expected an ad-hoc signature")


def dylib_check(row, path):
    cores = "/System/Library/PrivateFrameworks/CoreWiFi.framework/Versions/A/"
    framework = "/System/Library/Frameworks/"
    install, deps, symbols = {
        "display_state_shim": ("/usr/local/lib/dss_shim.dylib", ("/CoreDisplay.framework/",), ("_dss_result_name",)),
        "corewifi_compat": (cores + "CoreWiFi", (cores + "CoreWiFiTahoe.dylib", framework + "Foundation.framework/"),
                            ("_CWFEventLinkQualityAssessmentKey", "_CoreWiFiCompatMethodsAdded", "_OBJC_CLASS_$_CWFColocatedConsentResult")),
        "windowserver_filter_shim": ("/usr/lib/windowserver_filter.dylib", (framework + "QuartzCore.framework/",), ()),
        "corespotlight_compat_shim": ("/usr/lib/corespotlight_compat.dylib", (framework + "CoreSpotlight.framework/",), ()),
    }[row]
    expect(output("otool", "-D", path).splitlines()[1:] == [install], row + ": wrong install name")
    linked = output("otool", "-L", path).splitlines()[2:]
    expect(all(any(dep in line for line in linked) for dep in (*deps, "/usr/lib/libSystem.B.dylib")),
           row + ": missing linked dependencies")
    commands = output("otool", "-l", path)
    if row in ("display_state_shim", "windowserver_filter_shim"):
        expect("sectname __interpose" in commands, row + ": missing interpose entries")
        imports = set(output("nm", "-u", "-j", path).splitlines())
        expected = ({"__CGXGetDisplaySystemState"} if row == "display_state_shim" else
                    {"_CARenderOGLRenderDisplayWithOptions", "_CARenderUpdateAddedAllContexts", "_CARenderUpdateClipBackdropInvalidations"})
        expect(expected <= imports, row + ": missing interposed entry points")
        if build_id == "26C62":
            data = path.read_bytes()
            companion = ("A2C94904398531EABD430D9E7D358237" if row == "display_state_shim" else
                         "37CE94F3C0D93B709B4FA3B4F9EA2EF3")
            expect(b"26C62" in data and bytes.fromhex("8BA6BF92468B3D969B58A2590BF9ECD5") in data
                   and bytes.fromhex(companion) in data, row + ": missing 26C62 display UUID pair")
    else:
        expect(any(section in commands for section in ("sectname __mod_init_func", "sectname __init_offsets")),
               row + ": missing initializer")
    if row == "corewifi_compat":
        expect("LC_REEXPORT_DYLIB" in commands, row + ": missing Tahoe CoreWiFi re-export")
    if symbols:
        expect(set(symbols) <= set(output("nm", "-gjU", path).splitlines()), row + ": missing exports")


def validate_codeid(path, runtime, synthetic):
    record = json.loads((path / "build.json").read_bytes())
    producer = patcher / "patches/golden-gate-userspace/src"
    sources = ("Makefile", "src/code_identity.c", "src/idlist.c", "include/hao/codeid.h", "include/hao/idlist.h")
    identity = record["hao_runtime"]
    expect(identity["commit"] == config["RuntimeCommit"] == git(runtime, "rev-parse", "HEAD") and
           not git(runtime, "status", "--porcelain") and identity["sources"] == {name: sha(runtime / name) for name in sources},
           "codeid: wrong or changed hao-runtime sources")
    obj, archive = path / "carrier.o", path / "libhao_codeid.a"
    expect(record["commit"] == synthetic and record["dirty"] is False and record["carrier_c"] == sha(producer / "codeid/carrier.c") and
           record["linker"] == sha(producer / "codeid_carrier.py") and record["carrier_o"] == sha(obj) and
           identity["libhao_codeid_a"] == sha(archive), "codeid: build.json digest mismatch")
    sys.path.insert(0, str(producer))
    parser = runpy.run_path(str(producer / "codeid_carrier.py"))
    members = parser["read_archive"](archive.read_bytes())
    expect([name for name, _ in members] == ["code_identity.o", "idlist.o"] and
           record["members"] == ["carrier.o", "code_identity.o", "idlist.o"], "codeid: wrong archive members")
    deployment = []
    for name, body in [(obj.name, obj.read_bytes()), *members]:
        parser["Object"](name, body)
        offset = 32
        minimum = "unspecified"
        for _ in range(struct.unpack_from("<I", body, 16)[0]):
            command, length = struct.unpack_from("<II", body, offset)
            if command in (0x24, 0x32):  # LC_VERSION_MIN_MACOSX or LC_BUILD_VERSION
                version = struct.unpack_from("<I", body, offset + (8 if command == 0x24 else 12))[0]
                minimum = f"{version >> 16}.{version >> 8 & 255}.{version & 255}"
                break
            offset += length
        deployment.append(f"{name}={minimum}")
    sys.path.pop(0)
    return ", ".join(deployment)


def files_in(folder):
    return {p.name: {"SHA256": sha(p), "Mode": stat.S_IMODE(p.lstat().st_mode)} for p in folder.iterdir()
            if stat.S_ISREG(p.lstat().st_mode)}


def lock_entry(rel):
    folder = locks / rel.parent
    digest, dest = lock["rows"](str(folder))[rel.name]
    return str(folder), digest, Path(dest)


def artifact(folder, rel):
    pin = config["Rows"][str(rel)]
    return folder if rel.name == "codeid_carrier" else folder / pin["files"][0]


if action == "produce":
    patcher.mkdir(parents=True)
    subprocess.run(["tar", "-xzf", work / "patcher.tar.gz", "--strip-components", "1", "-C", patcher], check=True)
    expect((patcher / "pipeline/SOURCE_COMMIT").read_text().strip() == config["PatcherCommit"] and not (top / ".git").exists(),
           "wrong patcher source identity")
    # Producers build in their own clean checkout. Include only the two ported
    # display tables in its synthetic baseline, before computing SyntheticHEAD.
    if build_id == "26C62":
        for header, digest in (
            ("tools/display-state-shim/src/dss_builds.h", "cbe51e61917b5a0c4392132612f4c84cc12bb093dc7346e45b40ac2681731dd9"),
            ("patches/golden-gate-windowserver-filter/src/profiles.h", "a61a12137bc2db4cfb7e36f32083e51bc3956100661aeb1790c287e97d443ec4"),
        ):
            expect(sha(top / header) == digest, "unexpected 26C62 display table " + header)
            shutil.copyfile(top / header, patcher / header)
    os.environ.update(GIT_AUTHOR_NAME="GoldenGate donor", GIT_AUTHOR_EMAIL="goldengate@invalid",
                      GIT_COMMITTER_NAME="GoldenGate donor", GIT_COMMITTER_EMAIL="goldengate@invalid",
                      GIT_AUTHOR_DATE="2026-12-01T00:00:00Z", GIT_COMMITTER_DATE="2026-12-01T00:00:00Z")
    git(patcher, "init", "--quiet")
    git(patcher, "add", "--all", "--force", ".")
    git(patcher, "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "Pinned hao-patcher archive baseline")
    synthetic = git(patcher, "rev-parse", "HEAD")
    oclp = checkout("donor-oclp-source", config["OCLPCommit"])
    runtime = checkout("donor-codeid-source", config["RuntimeCommit"])
    args = SimpleNamespace(oclp_upstream=str(oclp), hao_runtime=runtime)
    producers = runpy.run_path(str(patcher / "tools/asset-build/asset-build"))["ASSETS"]
    record = dict(OperationID=config["OperationID"], PatcherCommit=config["PatcherCommit"], PatcherSHA256=sha(work / "patcher.tar.gz"),
                  SourceKind="verified-archive-with-synthetic-git-baseline", SyntheticHEAD=synthetic,
                  Compiler=output("xcrun", "clang", "--version"), Linker=output("xcrun", "ld", "-v"),
                  SDK=output("xcrun", "--sdk", "macosx", "--show-sdk-version"),
                  SDKBuild=output("xcrun", "--sdk", "macosx", "--show-sdk-build-version"),
                  Git=output("git", "--version"), Python=".".join(map(str, sys.version_info[:3])), Rows=[])
    for name, pin in config["Rows"].items():
        rel = Path(name)
        row = rel.name
        folder, old, dest = lock_entry(rel)
        expect(old == pin["sha"], name + ": baseline lock pin mismatch")
        out = staged / rel
        out.parent.mkdir(parents=True, exist_ok=True)
        src, tree, minos = config["PatcherCommit"], "", ""
        checks = dict(layout=True)
        command = f"tools/asset-build/asset-build ASSETS[{row!r}](tmp, out, args)"
        if build_id == "26C62" and row in ("display_state_shim", "windowserver_filter_shim"):
            command += " with 26C62 display tables"
        with tempfile.TemporaryDirectory(prefix="asset-build-") as tmp:
            if row == "fl":
                tools = patcher / "pipeline/unpack/pristine-tools"
                out.mkdir()
                built = out / "fl"
                expect(b"\r" not in (tools / "fl.c").read_bytes() and b"\r" not in (tools / "ent.plist").read_bytes(),
                       "fl sources must have LF line endings")
                output("xcrun", "clang", "-O2", "-arch", "x86_64", "-mmacosx-version-min=26.0", "-o", built, tools / "fl.c")
                output("codesign", "-f", "-s", "-", "--entitlements", tools / "ent.plist", built)
                command = "xcrun clang -O2 -arch x86_64 -mmacosx-version-min=26.0 fl.c; codesign -f -s - --entitlements ent.plist"
                expect(re.findall(r"\bminos\s+([0-9.]+)", output("vtool", "-show-build", built)) == ["26.0"],
                       "fl: wrong minimum macOS version")
                ent = subprocess.check_output(["codesign", "-d", "--entitlements", ":-", built])
                expect(plistlib.loads(ent) == plistlib.loads((tools / "ent.plist").read_bytes()), "fl: entitlement mismatch")
                minos = "26.0"
                checks["entitlements"] = True
            else:
                built = producers[row](tmp, out, args)
                if row == "codeid_carrier":
                    src = config["RuntimeCommit"]
                    command += " --hao-runtime pinned-detached-checkout"
                    expect(built == out, "codeid: unexpected producer output")
                    minos = validate_codeid(out, runtime, synthetic)
                    checks.update(archiveMembers=True, sourceDigests=True)
                else:
                    expect(built.name == dest.name, name + ": producer changed the artifact name")
                    out.mkdir()
                    for leaf in pin["files"]:
                        source = built.parent / leaf
                        expect(stat.S_ISREG(source.lstat().st_mode), name + ": non-regular producer output")
                        shutil.copy2(source, out / leaf)
                    if row == "oclp_source":
                        src = config["OCLPCommit"]
                        tree = config["OCLPTree"]
                        command += " --oclp-upstream pinned-local-checkout"
                        receipt = json.loads((out / "build.json").read_bytes())
                        expect(receipt["inputs"]["tree"] == tree and receipt["inputs"]["upstream"] == src,
                               "OCLP: reconstructed tree or upstream mismatch")
            expect({p.name for p in out.iterdir()} == set(pin["files"]), name + ": unexpected output files")
            for leaf in out.iterdir():
                expect(stat.S_ISREG(leaf.lstat().st_mode), name + ": non-regular staged file")
                leaf.chmod(0o755 if leaf.name in ("fl", "ripatch") or leaf.suffix == ".dylib" else 0o644)
            if row not in ("oclp_source", "codeid_carrier"):
                dylib = dest.suffix == ".dylib"
                binary = out / dest.name
                inspect_binary(binary, ("x86_64", "arm64") if row == "ripatch" else ("x86_64",), "DYLIB" if dylib else "EXECUTE")
                sign_check(binary)
                checks.update(macho=True, adhocSignature=True)
                if dylib:
                    dylib_check(row, binary)
                    checks["linkage"] = True
            new = lock["row_hash"](folder, row, str(artifact(out, rel)))
            if row == "oclp_source":
                expect(new == old, "OCLP: reconstructed tar does not match the frozen lock pin")
                checks["frozenPin"] = True
            record["Rows"].append(dict(Path=name, OldSHA256=old, NewSHA256=new, SourceCommit=src, SourceTree=tree,
                                       Command=command, DeploymentTarget=minos or ("26.0" if dest.suffix == ".dylib" else
                                                                                  "12.0" if row == "ripatch" else ""),
                                       Files=files_in(out), Checks=checks))
    expect(not git(patcher, "status", "--porcelain"), "patcher producer baseline became dirty")
elif action == "seal":
    record = json.loads(record_path.read_bytes())
    replay = work / "tool-replay"
    for row in record["Rows"]:
        rel = Path(row["Path"])
        folder, old, dest = lock_entry(rel)
        pin = config["Rows"][row["Path"]]
        expect(old == row["OldSHA256"] == pin["sha"], str(rel) + ": lock pin changed before resealing")
        out = replay / rel
        shutil.copytree(staged / rel, out)
        expect(files_in(out) == row["Files"], str(rel) + ": replay file digest or mode mismatch")
        path = artifact(out, rel)
        new = lock["row_hash"](folder, rel.name, str(path))
        expect(new == row["NewSHA256"], str(rel) + ": replay row digest mismatch")
        expect(rel.name != "oclp_source" or new == old, "refusing to reseal OCLP")
        dest.parent.mkdir(parents=True, exist_ok=True)
        expect(not dest.exists() and not dest.is_symlink(), str(rel) + ": stage destination already exists")
        shutil.move(path, dest)
        if new != old:
            raw = (baseline / rel).read_bytes()
            updated, count = re.subn(rb"(?m)^([ \t]*)" + old.encode() + rb"(?=[ \t])",
                                     lambda m: m[1] + new.encode(), raw)
            expect(count == 1 and raw == (locks / rel).read_bytes(), str(rel) + ": ambiguous lock row")
            (locks / rel).write_bytes(updated)
        expect(Path(lock["path"](folder, rel.name)) == dest, str(rel) + ": lock reader chose the wrong artifact")
        row["Checks"]["replay"] = True
        if rel.name == "fl":
            row["Checks"]["firmlinkReadWrite"] = True
else:
    sys.exit("unknown tool production action")

record_path.write_text(json.dumps(record, sort_keys=True) + "\n")
