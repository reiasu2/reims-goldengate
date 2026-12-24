"""Repack the reviewed E3 build on the maintainer's machine, never on the donor.

Python 3.14: guest_runtime273.pack.py E3-SOURCES.tar.gz UNBOUND.tar.gz PAYLOAD.tar.gz
The input payload is private. Only the filtered guest_runtime273.tar.gz ships.
"""
import gzip
import hashlib
import io
import json
import struct
import sys
import tarfile
from pathlib import Path


def verify(data, expected):
    if hashlib.sha256(data).hexdigest() != expected:
        sys.exit("Unexpected 26C62 input, expected SHA256 " + expected)


def read_archive(filename, expected):
    data = Path(filename).read_bytes()
    verify(data, expected)
    with tarfile.open(fileobj=io.BytesIO(data)) as archive:
        return {m.name: archive.extractfile(m).read() for m in archive if m.isfile()}


def check_skeleton(binary, metadata):
    # hao-embed saves a link template with LC_UUID and all carried sections cleared.
    offset = 32
    for _ in range(struct.unpack_from("<I", binary, 16)[0]):
        kind, size = struct.unpack_from("<II", binary, offset)
        if kind == 0x1B and any(binary[offset + 8:offset + 24]):
            sys.exit("Unexpected UUID in HAO skeleton")
        offset += size
    for _, _, start, length in json.loads(metadata)["sections"]:
        if start + length > len(binary) or any(binary[start:start + length]):
            sys.exit("Unexpected program bytes in HAO skeleton")


def package(source, unbound, full):
    sources = read_archive(source, "2fe9ac1dfaf6fc2f5475b5bd06bc7e659a19de17aae2c7bf791cebd6867f0c19")
    build = read_archive(unbound, "14e7d63428685ac0ca238a1e78a02891631d26e7e9243e9d34763a081ba5d297")
    payload = read_archive(full, "850632fdfa8cb993e9ad4dc13f35595ab01d3c48f06803292390e1df85948d98")
    manifest = payload["payload/payload-manifest.json"]
    verify(manifest, "759c92ccf1385d5f74e0f96cd5270237c3818af932da7f428351e32aa8926d5d")
    files = {"payload/payload-manifest.json": manifest}
    # Same local-only exclusions as E3 tools/hao-public-archive. Never copy
    # the donor's mounted files, executable stubs, patched dyld or AOT caches.
    for name, expected in json.loads(manifest)["files"].items():
        if name.startswith(("root/usr/lib/hao/aot/", "embed/stubs/")):
            continue
        if name.startswith("replace/") and name != "replace/manifest.json":
            continue
        key = "payload/" + name
        verify(payload[key], expected)
        files[key] = payload[key]

    programs = json.loads(files["payload/embed/manifest.json"])
    for program in programs["files"]:
        stem = "payload/embed/skeletons/" + program["source_sha256"]
        check_skeleton(files[stem + ".skel"], files[stem + ".json"])
    verify(build["hao-stub"], programs["stub_sha256"])
    files["build/hao-stub"] = build["hao-stub"]
    verify(build["front/stub.o"], programs["inputs_sha256"]["front/stub.o"])
    files["build/front/stub.o"] = build["front/stub.o"]
    for name in ("LICENSE", "NOTICE.md", "tools/hao-runtime-on-mac", "tools/hao-embed",
                 "tools/hao_fat.py", "tools/hao_codesig.py", "tools/hao_macho.py", "tools/hao_root.py",
                 "tools/stub_identity_gate.py", "tools/hao_ifunit.py", "tools/dyld-ignition-fix.py"):
        files[name] = sources["hao-runtime/" + name]
    files["SOURCE.txt"] = (
        "HAO runtime for macOS 27.3 (26C62), no AOT files\n"
        "https://github.com/lythka/hao-runtime/commit/d25585f7d4ad1215953fc0ee2fe9876c339e5944\n"
        "https://github.com/StefanAlMare/GoldenGate-HAO/tree/155bb806981836525619c5c60e607b96ad487b95/"
        "golden-gate/installer/e3-source\n"
        "Patched runtime Git tree 25e41d660204b2d4871add43a696e6f29a183f0a\n"
        "Local build commit aaea338e5777e95406a3663ef7998a8ed5cac51c\n"
        "Interface inputs from hao-runtime-26B131-497f12609b76-public, migrated to 26C62.\n"
        "Only equal normalized code, inert records and explicit refusals retained.\n"
        "1,894 units, 40,927 records, three HAO thunk libraries. Apple files supplied locally.\n"
    ).encode()
    output = io.BytesIO()
    with gzip.GzipFile(fileobj=output, mode="wb", mtime=0) as compressed:
        with tarfile.open(fileobj=compressed, mode="w|") as archive:
            for name, data in sorted(files.items()):
                entry = tarfile.TarInfo(name)
                entry.size = len(data)
                if name.endswith((".dylib", "/MacOS/HaoExec", "/libexec/hao", "/hao-stub")):
                    entry.mode = 0o755
                archive.addfile(entry, io.BytesIO(data))
    return output.getvalue()


if __name__ == "__main__":
    result = package(*sys.argv[1:])
    destination = Path(__file__).with_name("guest_runtime273.tar.gz")
    destination.write_bytes(result)
    print(hashlib.sha256(result).hexdigest(), len(result), destination.name)
