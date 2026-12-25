"""Prepare a fresh dde50c3 source tree for the 26C62 generic Intel assembly."""
import hashlib
import json
from pathlib import Path
import re
import sys


PATCHER = "dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc"
CACHE = "2FAF0E8B21093E8DA587E0885E369D8F"
SWIFT = f"prespecialization-{CACHE}.json"
PROFILE = "tools/kernel-fixes/profiles/26C62"
KERNEL = "7c4084c5069889d7a343e49ccc06a91f862f18055096a90e4c30ae90f7d2f8b7"
IPSW = "4a7db30fe135832b8955753c21722894324640f6cf772a5cb7522cda31d9cb87"


def require(condition, reason):
    if not condition:
        sys.exit("GG_26C62: " + reason)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def encode(obj):
    return (json.dumps(obj, indent=1, ensure_ascii=False) + "\n").encode()


def replace(path, old, new, count=1):
    data = path.read_text()
    require(data.count(old) == count, f"unexpected source in {path.name}: {old}")
    path.write_bytes(data.replace(old, new).encode())


def added_data(diff):
    # Read only added data lines. Do not apply the upstream patch to the earlier checkout.
    require(sha(diff) == "37840e65064652e9ceb4ef1332017b8280f22d4451d2cb06e5693e27b7a33026",
            "unexpected GoldenGate-HAO 155bb806 E3 source patch")
    additions = {}
    for section in diff.decode().split("\ndiff --git ")[1:]:
        header, body = section.split("\n", 1)
        name = header.partition(" b/")[2]
        additions[name] = [line[1:] for line in body.splitlines()
                           if line.startswith("+") and not line.startswith("+++ ")]
    return additions


def port_kernel(top, additions):
    def added_json(name):
        return ("\n".join(additions[name]) + "\n").encode()

    src = "intel/kernel/fixes/profiles/26C62/"
    dest = top / PROFILE
    dest.mkdir()
    profile = json.loads(added_json(src + "profile.json"))
    require(profile["userspace_build"] == "26C62" and profile["kernel"]["sha256"] == KERNEL,
            "wrong kernel profile")
    for name in (*profile["definitions"], "profile.json", "kc-recipe.json", "port.json"):
        data = added_json(src + name)
        if name in profile["definitions"]:
            require(sha(data) == profile["definitions"][name]["sha256"], name)
        (dest / name).write_bytes(data)

    recipes = top / "tools/kc-binder/recipes"
    binder = json.loads(added_json("intel/kernel/kc-binder/recipes/26C62.json"))
    require(sha((dest / "kc-recipe.json").read_bytes()) == binder["kc_recipe"]["sha256"], "KC recipe mismatch")
    # E3 moved the PV source. The blob is identical after restoring the previous source path.
    old = json.loads((recipes / "26B131.json").read_bytes())["pv_blob"]
    blob = (top / old["path"]).read_bytes()
    restored = blob.replace(b"tools/kernel-foundation/src/", b"src/kernel/foundation/src/")
    require(sha(blob) == old["sha256"] and sha(restored) == binder["pv_blob"]["sha256"], "PV blob mismatch")
    binder["pv_blob"] = old
    binder["kc_recipe"]["path"] = PROFILE + "/kc-recipe.json"
    data = encode(binder)
    require(sha(data) == "1103fe59331c974684672f9e6058423e8dece4fa5a019f95617ea30fdfac5289",
            "wrong 26C62 binder")
    (recipes / "26C62.json").write_bytes(data)

    # The Intel 25G342 donor already has the matching KernelCollectionBuilder.
    kernel = top / "patches/darwin27-kernel"
    script = kernel / "src/kc-hook.sh"
    text = script.read_text()
    start = text.index('    cp "$H/inputs/tahoe_kmutil"')
    end = text.index('    rm -rf "$SYS$B"; mkdir "$SYS$B"', start)
    guard = '''    [ "$(uname -m)" = x86_64 ] && [ "$(/usr/bin/sw_vers -buildVersion)" = 25G342 ] &&
        cmp -s "$H/inputs/tahoe_kmutil" /usr/bin/kmutil ||
        { echo "darwin27-kernel: expected the pinned 25G342 Intel kmutil" >&2; exit 1; }
'''
    script.write_bytes((text[:start] + guard + text[end:]).encode())
    replace(script, '"$W/kmutil" create', '/usr/bin/kmutil create', 2)
    for item in ("boot-kc.json", "system-kc.json"):
        path = kernel / "edits" / item
        edit = json.loads(path.read_bytes())
        args = edit["edits"][0]["args"]
        del args["builder_row"]
        args["tool_note"] = "Intel Tahoe 25G342 /usr/bin/kmutil compared with its pinned row before use"
        args["builder_note"] = "Native Intel Tahoe 25G342 libKernelCollectionBuilder"
        path.write_bytes(encode(edit))


def port_webkit(top):
    path = top / "tools/kernel-foundation/src/sandbox_profile.h"
    source = path.read_bytes()
    require(sha(source) == "a48ef3bac61fc7062537f5c67e198e0de7865c69a486f89788a6d7185787f50f",
            "unexpected sandbox adapter source")
    start = source.index(b"/* Only discard unsupported filter nodes")
    index = source.index(b"static inline unsigned sandbox_node_index", start)
    roots = source.index(b"static inline unsigned sandbox_removed_roots", index)
    end = source.index(b"/* The MIG bitmap object", roots)
    # WebKit.Networking on 26C62 has a target-only asr-parser-enter subtree.
    # Keep every donor operation's decision graph and the auxiliary name data intact.
    patched = source[:start] + b"""/* Node references are relative to the node table. Never remove a node reachable
 * from a retained operation, even if it is also used by a target-only operation. */
""" + source[index:roots] + b"""/* In 26C62 WebKit.Networking, table 6 contains offsets to the final packed
 * string objects. Check the complete layout and disallow even a possible node
 * index. Keep refusing other auxiliary layouts. */
static inline int sandbox_names_only(const unsigned char *p, size_t size, size_t ops, size_t data, unsigned count) {
    if (p[5] || p[7] || p[8] || sandbox_u16(p + 0xe)) return 0;
    if (!p[6]) return 1;
    size_t end = 0;
    for (unsigned i = p[6]; i; i--) {
        unsigned unit = sandbox_u16(p + ops - 2 * i);
        size_t at = data + 8 * (size_t)unit;
        if (unit < count || at > size || size - at < 3 || (end && at != ((end + 7) & ~(size_t)7))) return 0;
        unsigned length = sandbox_u16(p + at);
        if (length < 2 || length > size - at - 2) return 0;
        end = at + 2 + length;
        if (p[end - 1]) return 0;
        for (size_t j = at + 2; j < end - 1; j++) {
            if (p[j] < 0x20 || p[j] > 0x7e) return 0;
        }
    }
    return end == size;
}

static inline unsigned sandbox_removed_roots(const unsigned char *p, size_t size, size_t ops, size_t nodes, unsigned count,
                                             const struct sandbox_op_layout *L, unsigned short *removed) {
    unsigned total = 0;
    if (!sandbox_names_only(p, size, ops, nodes + 8 * (size_t)count, count)) return 0;
    /* Only follow edges of already proven orphans. An incoming edge from any
     * remaining node, including a cycle, keeps the filter subject to validation. */
    for (unsigned d = 0; d < L->drop_count + 2 * total && total < 256; d++) {
        unsigned edge = d - L->drop_count;
        unsigned root = d < L->drop_count ? sandbox_u16(p + ops + 2 * L->drop[d])
            : sandbox_u16(p + nodes + 8 * (size_t)removed[edge / 2] + 4 + 2 * (edge & 1));
        if (root >= count || sandbox_node_index(root, removed, total) == ~0u) continue;
        const unsigned char *node = p + nodes + 8 * (size_t)root;
        if (node[0] != 0 || (node[1] & 0x7f) <= L->filter_max) continue;
        if (sandbox_u16(node + 4) >= count || sandbox_u16(node + 6) >= count) continue;
        int referenced = 0;
        for (unsigned op = 0; op < L->target_ops && !referenced; op++)
            referenced = sandbox_donor_op(L, op) != ~0u && sandbox_u16(p + ops + 2 * op) == root;
        for (unsigned n = 0; n < count && !referenced; n++) {
            const unsigned char *other = p + nodes + 8 * (size_t)n;
            if (other[0] == 0 && (sandbox_u16(other + 4) == root || sandbox_u16(other + 6) == root))
                referenced = sandbox_node_index(n, removed, total) != ~0u;
        }
        if (!referenced) removed[total++] = (unsigned short)root;
    }
    return total;
}

""" + source[end:]
    patched = patched.replace(b"sandbox_removed_roots(p, ops,", b"sandbox_removed_roots(p, size, ops,")
    require(sha(patched) == "d1ca3671ff7d4b7b3acbba47ce6d868db6bc3885c57a0bcdcb129687ab53b619",
            "WebKit adapter mismatch")
    path.write_bytes(patched)


def port_userspace(top, additions, locators):
    system = top / "patches/golden-gate-userspace/src"
    swift = ("\n".join(additions["cryptex/seal/cachefix/data/" + SWIFT]) + "\n").encode()
    require(sha(swift) == "8a4c8b4300b6c05900866c1b8b6a26bdc4c10dec76cc0c3ec3395d36cad11c94", "Swift data mismatch")
    (system / SWIFT).write_bytes(swift)
    (system / "compat-locators.json").write_bytes(locators)
    plan = system / "prespecialization.py"
    replace(plan, "def load():\n    return json.loads(DATA.read_text())",
            "def load(directory):\n"
            "    uuid = cache_uuid(directory)\n"
            f"    source = DATA.with_name('{SWIFT}') if uuid == '{CACHE}' else DATA\n"
            "    data = json.loads(source.read_text())\n"
            "    if uuid != data['cache_uuid']:\n"
            "        raise ValueError(f'prespecialization: unknown cache UUID {uuid}')\n"
            "    return data")
    replace(plan, "data = data or load()", "data = data or load(directory)", 2)
    replace(system / "cryptex_cache.py", "'prespecialization-26B131.json',",
            f"'prespecialization-26B131.json', '{SWIFT}',")
    for src, dst in (
        ("intel/display/display-state/src/dss_builds.h", "tools/display-state-shim/src/dss_builds.h"),
        ("intel/display/windowserver-filter/profiles.h", "patches/golden-gate-windowserver-filter/src/profiles.h"),
    ):
        lines = [line for line in additions[src] if '("26C62",' in line]
        require(len(lines) == 2, src)
        if src.endswith("profiles.h"):
            # The previous QuartzCore declaration only consumes inverse_slot and update_flags.
            match = re.fullmatch(r'(QUARTZCORE_PROFILE\(.+?\), \d+, 0x[0-9a-f]+), .+\)( // .+)', lines[1])
            require(match, "unrecognized QuartzCore profile")
            lines[1] = match[1] + ")" + match[2]
        path = top / dst
        path.write_bytes(path.read_bytes().rstrip(b"\n") + b"\n" + ("\n".join(lines) + "\n").encode())
    identities = top / "patches/golden-gate-native-identities/src/programs.txt"
    programs = [line for line in additions["producers/runtime/identity/programs.txt"]
                if "  golden-gate-corespotlight-compat  " in line]
    require(len(programs) == 2, "missing 26C62 Spotlight identities")
    identities.write_bytes(identities.read_bytes().rstrip(b"\n") + b"\n" + ("\n".join(programs) + "\n").encode())
    # Isolated Python ignores PYTHONDONTWRITEBYTECODE. Keep the validated payload unchanged.
    for hook in (system, top / "patches/hao-runtime/src"):
        replace(hook / "kc-hook.sh", '-I "$H/', '-I -B "$H/')


def assembly(top):
    pipeline = top / "pipeline"
    recipe = json.loads((pipeline / "assemblies/generic-26B131.json").read_bytes())
    recipe.update(golden_build="26C62", patch_set="generic-26C62", repo="store/images/generic-26C62")
    (pipeline / "assemblies/generic-26C62.json").write_bytes(encode(recipe))
    selected = []
    for name in (pipeline / "sets/generic.txt").read_text().splitlines():
        path = top / "patches" / name / "patch.json"
        patch = json.loads(path.read_bytes())
        if patch.get("optional") == "caches":
            continue
        selected.append(name)
        systems = patch["requires"]["os"]
        if systems != "any":
            require("26B131" in systems, f"{name}: incompatible baseline")
            systems.append("26C62")
            patch["validated"] = False
            patch.pop("validated_revision", None)
            patch.pop("validated_digest", None)
            path.write_bytes(encode(patch))
    names = ("\n".join(selected) + "\n").encode()
    require(sha(names) == "81d3ac1a81f84bc1bf5bf718f945aed822f0f344043a37179b05fbd3ca5e2cf3",
            "unexpected generic patch set")
    (pipeline / "sets/generic-26C62.txt").write_bytes(names)

    old = pipeline / "inputs/golden/26B131"
    locks = old.parent / "26C62"
    locks.mkdir()
    # The 26C62 system and Rosetta cache select the same 43 Intel roots from 25G342.
    for name in recipe["inputs"].values():
        row = (old / name).read_text().splitlines()[-1].replace("-26B131-", "-26C62-")
        (locks / name).write_bytes(f"# hash: without build.json\n{row}\n".encode())

    def pin(name, digest, dest, scope=""):
        (locks / name).write_bytes(f"{scope}{digest} store/artifacts/{dest}\n".encode())

    (locks / "ipsw_27_0").write_bytes(
        f"{IPSW} store/inputs/ipsw-27.3-26C62/UniversalMac_27.3_26C62_Restore.ipsw\n".encode())
    pin("darwin27_kernel", KERNEL, "kernel-foundation-26C62/payload/kernel")
    pin("golden_gate_userspace", "6458654dfd41e30c9bc38db37e32981aa994dd4f6d32d141296508ec8138af7c",
        "golden-gate-userspace-26C62/payload", "# hash: without userspace.json\n")
    # The donor producers reseal these six rows after compiling the shims and binding its own BootKC.
    for name in ("display_state_shim", "corewifi_compat", "windowserver_filter_shim"):
        digest, path = (old / name).read_text().splitlines()[-1].split()
        pin(name, digest, f"{name}-26C62/{Path(path).name}")
    pin("intel_commpage_abi", "2283d038e0862091ecd3dfeb9ab7001f6ce5e675879967533fec3e98fafabadd",
        "commpage-26C62/build/commpage_abi.hpp")
    pin("kernel_repair_efi", "8320136ea61900ff8b060e141333ca7be57834817092287cd07a338adb813ad7", "repair-efi-26C62")
    pin("kernel_repair_binding", "894e01dccc7bb1ffee6731c5690718d70d32683129f95d11c34f65751526f729",
        "binding-26C62", "# hash: release-files\n")


def main(top, patch, locators):
    require((top / "pipeline/SOURCE_COMMIT").read_text().strip() == PATCHER, "wrong hao-patcher revision")
    data = locators.read_bytes()
    require(sha(data) == "087f7f338b61b42f42f43ceca004a7a59cd3975f16eeb801481f6fd6653c27b8",
            "wrong hao 63b057b compatibility data")
    additions = added_data(patch.read_bytes())
    port_kernel(top, additions)
    port_webkit(top)
    port_userspace(top, additions, data)
    assembly(top)


if __name__ == "__main__":
    main(*map(Path, sys.argv[1:]))
