<p align="center">
  <a href="../README.md">← Back to Home</a> · <strong>English</strong> · <a href="./reference.zh-CN.md">简体中文</a> · <a href="./guide.md">Beginner Guide</a> · <a href="./troubleshooting.md">Performance & Troubleshooting</a>
</p>

# Golden Gate (macOS 27) Technical & CLI Reference

This reference manual is written for advanced users, CLI operators, and plugin contributors. It documents the full host contract, donor isolation design, three-mode input rules and pinned SHA-256 manifests, exact disk space formulas, cache cleanup boundaries, all 14 commands, `status` precheck fields, locked OpenCore internals, and source build/packaging workflows for `reims.goldengate` `0.1.0-alpha.12`.

---

## 1. Architecture, Compatibility & Licensing Boundaries

### 1. Plugin Identity & Host API Contract

- **Manifest identity**: `schema: 1`, plugin ID `reims.goldengate`, version from [plugin.json](../plugin.json), target platform `windows-x64`.
- **Host compatibility (zero main-repo PR dependency)**: Runs directly on stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`) without requiring extra upstream PRs.
- **Dual-component layout**:
  - Native L3 executable `bin/reims-goldengate.exe`: serves as both the framed JSON-RPC sidecar for Reims-Go and a standalone foreground CLI.
  - Sandboxed sidebar view `panel/index.html`: mounted in `sidebar` (view ID `goldengate`, title `Golden Gate (macOS 27)` in both languages), communicating strictly over `bridgeApi ^1.0.0` (`hello`, `events.subscribe`, `command.invoke`).
- **Host prerequisites**:
  - Built-in macOS support configured in Reims-Go with an active `reims-vgpu` runtime providing all unconditionally required runtime binaries (`reims-ctl`, `reims-util`, `qemu-img`, `qemu-system-x86_64`, and `reims-vgpu-compile`—required even when GPU kext injection is disabled) plus `reims-ctl create --opencore --disk` and `reims-graphics-pci`; prebuilt Reims GPU kexts are required separately when Reims GPU kext injection/sync is enabled, `reims-ctl set --disk-controller` / `--logs` are required when switching an existing stopped VM's disk controller or serial logging, and locking guest display resolution requires a runtime advertising `display-fixed-mode`.
  - Local Windows `OpenSSH` client (`ssh`, invoked in `BatchMode` during donor assembly) and `git` (used in Default Build mode to stage pinned offline Git source bundles) available on `PATH`.

### 2. Pinned OS Targets & Experimental Scope

- **Build and import** accept `targetBuild=26B131` for macOS 27.2.1 (CLI default) or `targetBuild=26C62` for macOS 27.3 (experimental). When you omit the build, the CLI and RPC use the local `ipswPath` metadata if provided. Otherwise they default to `26B131`. Specify `26C62` for an automatic 27.3 download. A mismatch between the requested build and local IPSW fails validation.
- **Import** requires a prepared x86_64 disk and matching boot files. The plugin records the selected build without inspecting or upgrading the operating system inside the disk.
- For 27.3 the importer checks the x86_64 `HaoExec.kext` in the EFI directory or OpenCore image. Its HAOI v3 identity must be bound to the `26C62` kernel. A 27.2.1 boot image or an unbound build of the kext will fail this check.
- **27.3 test coverage.** The plugin built a disk using a separate Intel Tahoe `25G342` donor. With Reims runtime `65fd933`, NVMe, 4 vCPUs and 6 GiB of RAM, `launch-vm` reached the language screen in Setup Assistant. The vGPU displayed 1920×1080 frames and the guest responded to keyboard input. Another experimental 27.3 disk reached the desktop, where a local check did not reproduce Dock flicker. Application compatibility remains unverified.
- **Donor OS**: x86-64 macOS 26 Tahoe `26.7.3` (build `25G342`).
- **Experimental alpha boundaries**: The x86-64 Golden Gate hybrid environment is an experimental preview route with known guest OS quirks (such as missing SF Symbols glyphs in System Settings sidebar icons and instability in certain apps). It is intended for testing, tinkering, and development research only.

### 3. Zero `lythka/hao-assets` Dependency & Local Licensing Boundaries

- **Zero `lythka/hao-assets` requests**: Upstream `lythka/hao-assets` release attachments return HTTP `404`. Default Build mode makes zero requests to `lythka/hao-assets`, building and cross-verifying the three kernel repair artifacts directly on your Tahoe `25G342` donor from pinned public `hao-patcher` source code and local Apple inputs.
- **No bundled proprietary Apple assets**: Distributed plugin archives contain no Apple OS images, KDKs, Apple kexts, `BootKernelExtensions.kc`, Rosetta/dyld caches, or proprietary key literals; all Apple inputs and locally generated repair caches stay strictly on your machine.
- **License attribution**:
  - This plugin repository is licensed under [Apache-2.0](../LICENSE);
  - Original scripts from `lythka/hao` and `lythka/hao-runtime` are under MIT, preserving notices for OpenCore, Lilu, CryptexFixup, VirtualSMC, and MacKernelSDK;
  - `IntelCommpage` is adapted from Apple XNU and compiled locally on the donor; the full APSL 2.0 license text and notices reside in upstream `hao-patcher` source files (`tools/kernel-fixes/vendor/XNU/APPLE_LICENSE` and `tools/kernel-fixes/NOTICE.md`), while local cache `provenance.json` records the `APPLE_LICENSE` SHA-256 digest and source pointers (`hao-patcher/tools/kernel-fixes/NOTICE.md`, `hao-patcher/tools/kernel-fixes/vendor/XNU/APPLE_LICENSE (APSL 2.0)`);
  - `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`) is downloaded directly from Dortania's official release into `<pluginDataDir>/cache/` under Dortania's original package license;
  - The Tahoe `25G342` KDK is obtained manually by the user from Apple Developer Downloads and kept locally only.

---

## 2. Donor Isolation & Safety Mechanisms

### 1. Donor Eligibility & Non-Interactive SSH Protocol

- **Donor requirements** (required for **Build from Donor** only): A cleanly powered-off (`stopped`), non-suspended x86-64 macOS 26 Tahoe (`25G342`) VM with installer media ejected, networking enabled, no locked custom OpenCore marker, and matching Apple Xcode Command Line Tools installed (manual Python 3.14 installation on the donor is **not** required).
- **Host SSH invocation**: The host waits up to **5 minutes** for the assigned loopback SSH port to accept connections, then invokes:
  ```text
  ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -o UserKnownHostsFile=known_hosts -o ProxyJump=none -o ProxyCommand=none [-i <path> -o IdentitiesOnly=yes] -p <port> -l <user> <host> "/bin/bash -s"
  ```
  Assembly scripts stream over `stdin` with the working directory scoped to the ephemeral session folder. When `sshKeyPath` is provided (must resolve to a local, absolute regular file), `-i <path> -o IdentitiesOnly=yes` is inserted **before** `-p <port> -l <user> <host> "/bin/bash -s"`; the host validates file metadata only and never reads, logs, or persists private key contents.
- **Guest identity & CLT smoke checks**:
  - On entry, the guest checks that `uname -m` and `sw_vers -buildVersion` equal `x86_64/25G342` (`GG_DONOR_IDENTITY`), then runs `sudo -n true` (`GG_DONOR_ACCESS`).
  - Standalone CPython unpacks onto `/Volumes/GGScratch`, runs strictly as `python/bin/python3.14 -I -B`, and verifies exact version and architecture (`GG_DONOR_PYTHON`).
  - When entering the on-donor generation branch, the guest records toolchain identity (`xcode-select -p`, `xcrun --sdk macosx --show-sdk-build-version`, `shasum -a 256 /usr/bin/codesign`, `clang`/`clang++`/`ld`/`llvm-objdump` paths and versions, and `diskutil info -plist /`), then runs `git --version`, `xcrun --sdk macosx --show-sdk-path`, and an x86-64 C++/C compile, link, `codesign --force --sign -`, `codesign --verify --strict`, and execution smoke probe (`GG_DONOR_CLT`).

### 2. Dual Temporary Sparse Disks & 256-Bit Random Sector Markers (`scratch.qcow2` + `target.qcow2`)

- During the build, an AHCI donor's system disk snapshot uses NVMe to avoid SATA dropouts under WHPX. NVMe and VirtIO system disks keep their controllers. The session preserves the OpenCore boot device and vCPU count and leaves the donor's saved configuration unchanged.
- Each build attaches two sparse images as separate NVMe devices (`REIMS-SCRATCH` and `REIMS-TARGET`). The selected disk controller applies to the final VM.
  - `scratch.qcow2`: **`260 GiB`** virtual-capacity temporary scratch disk (`cache=unsafe,l2-cache-size=32M`), formatted and mounted strictly at `/Volumes/GGScratch`.
  - `target.qcow2`: `diskSizeGiB` (`>= 80 GiB`) virtual-capacity target system disk (`cache=writeback`, with `12–32 MiB` scaled L2 cache).
- **Zero-write sector identity verification before formatting**:
  - Before starting QEMU, the host stamps each fresh image at a fixed aligned sector offset with a role-specific header and a **unique per-session 256-bit random token**, cross-checking media bindings and sizes against QMP block nodes.
  - Inside the guest, scripts scan internal whole physical disks (`disk[0-9]+`) **read-only**, verify unique byte-for-byte marker matches for both roles, check available disk serials and `/Volumes/GGScratch` mount collisions, and **explicitly exclude every APFS physical store backing the booted donor System and Data volumes** before formatting `scratch.qcow2` or partitioning `target.qcow2`. Any mismatch, duplicate, or ambiguity aborts immediately with `GG_DISK_IDENTITY` and **zero disk writes**.
- Because standalone CPython, `$work`, `$cache`, `$TOP`, `TMPDIR`, nested APFS staging images, and `stage-kit` all reside on `/Volumes/GGScratch`, **the donor VM's own root disk never needs expansion**; all temporary images live inside the Windows host `workDir` and are unmounted and deleted automatically when the task finishes, fails, or is canceled.

### 3. One-Shot Read-Only Snapshot & Ephemeral OpenCore (`snapshot=on`)

- Assembling a macOS 27 System/Data volume group on a Tahoe donor requires running the APFS firmlink helper `common/fl`, whose restricted entitlement is rejected by `amfid` under default macOS SIP/AMFI rules.
- The plugin extracts and validates the donor's EFI read-only and generates a standard GPT ESP-wrapped temporary `donor-opencore.qcow2` plus a temporary `OVMF_VARS.fd` **solely inside the ephemeral `snapshot=on` session directory**, injecting the following keys into NVRAM GUID `7C436110-AB2A-4BBB-A880-FE41995C9F82` (`Delete` + `Add`) **for that one-shot headless session only**:
  - `csr-active-config=03080000`
  - `amfi_get_out_of_my_way=1`
  while preserving the donor's existing `boot-args`, ACPI, SMBIOS, networking, and `Kernel/Add` entries.
- The donor's permanent system disk runs strictly with `snapshot=on` and firmware code is mounted read-only; when the build finishes, fails, or is canceled, the ephemeral QEMU process exits and `donor-opencore.qcow2`, temporary `OVMF_VARS.fd`, and `scratch.qcow2` are destroyed—**leaving the donor's original system disk, original `opencore.qcow2`, original `OVMF_VARS.fd`, VM registration, and permanent SIP/AMFI settings completely untouched**.

---

## 3. Three-Mode Input Contracts & Pinned Asset Manifest

### 1. Input Contracts by Mode

| Mode | Kernel Repairs & `PatcherSupportPkg 2.0.5` | Tahoe `25G342` KDK | Stopped Donor (`25G342`) & target IPSW | Mode-Specific Inputs & Boot/Firmware Rules |
| :--- | :--- | :--- | :--- | :--- |
| **Build from Donor (built-in recipe)** | Automatically prepares PSP, seven helpers and three kernel repair artifacts. Repair sets are cached by target and donor fingerprint. | **Required** via `kdkPath` or the canonical cache | Stopped `25G342` donor and the selected IPSW, supplied locally, cached or fetched with `downloadIPSW=true` | Both targets use the Tahoe installer and standalone CPython. A 27.3 build needs only the `26C62` IPSW and skips the legacy repair set. |
| **Build from Donor (Custom Release Manifest, 27.2.1 only)** | Follows manifest contract (skips `cache/source-inputs/` and `generated-source-inputs/`; if `downloads` declares `row == "psp_2.0.5"`, that matching local file must sit beside the manifest) | **Required** (explicit `kdkPath` or `cachedKDKPresent == true`) | **Required**: stopped `25G342` donor + local/cached `26B131` IPSW or `downloadIPSW=true` | `generic-26B131` manifest (`releaseManifestPath`) matching the pinned `hao-patcher` commit + SSH signature (`releaseSigPath`, or explicit `allowUnsignedRelease=true`) + local regular files beside the manifest |
| **Import Existing Disk (`import`)** | **Not required** | **Not required** | **No donor needed**; `ipswPath` is optional (validates supported version and records source filename) | Existing `diskPath` (`qcow2`/`img`/`vmdk`/`raw`) + at least one of `openCorePath` (`qcow2`/`img`/`raw`) or `efiDir` (the **parent directory** containing an `EFI/` subdirectory); optional `ovmfDir` and `injectReimsGPU` (see note below) |

> [!IMPORTANT]
> **Empty-Cache IPSW Downloads & `import` GPU Injection / OVMF Differences**
> 1. **IPSW downloads.** The panel preselects macOS 27.3 and automatic downloads for a fresh build. CLI and RPC leave `downloadIPSW` off by default. Use either automatic downloads or `ipswPath`. Version 27.3 requires the built-in recipe.
> 2. **Dual boot-source support for `import` `injectReimsGPU` & `efiDir` parent-directory rule**: `efiDir` must point to the **parent directory containing the `EFI` subdirectory** (housing `EFI/BOOT/BOOTx64.efi`, `EFI/OC/OpenCore.efi`, and `EFI/OC/config.plist`, plus `EFI/OC/Kexts/HaoExec.kext` on `import`—never pass the inner `EFI` folder itself, or an extra `EFI/` level will fail lookup; `repair-opencore` shares this same parent-directory convention). When the active `reims-vgpu` runtime has prebuilt Reims GPU kexts ready, `import` supports injecting Reims GPU kexts from **either** `efiDir` **or** an **extractable `OpenCore` image** (`openCorePath`).
> 3. **GUI panel vs. direct CLI companion OVMF rule**: When importing an `openCorePath` image via the direct CLI backend, `OVMF_CODE.fd` / `OVMF_VARS.fd` can be read from an explicit `ovmfDir` or the directory beside `openCorePath` (and falls back to runtime firmware if rebuilding for `injectReimsGPU` without full companion firmware beside the image). By contrast, whenever **OpenCore Image** is selected in the current GUI panel without also selecting **EFI Directory** + **Inject Reims GPU Kexts** (with runtime kexts ready), the field switches to **Companion OVMF Directory (Required)** and must be set (otherwise it reads **Companion OVMF Directory (Optional)**).

### 2. Pinned Asset Manifest (`manifest.go`)

Each build uses one `restore-ipsw` row. Version 27.2.1 downloads `hao-runtime`. Version 27.3 uses the embedded runtime files plus the `e3-port` and `compat-locators` downloads. Both require a manually obtained Tahoe KDK.

| ID | Filename or Project | Pinned Version / Commit | Exact Bytes | SHA-256 | Official Source |
| :--- | :--- | :--- | ---: | :--- | :--- |
| `donor-python` | `cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz` | `3.14.10+20261201` | `27,186,538` | `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03` | [GitHub Release](https://github.com/astral-sh/python-build-standalone/releases/download/20261201/cpython-3.14.10%2B20261201-x86_64-apple-darwin-install_only.tar.gz) |
| `hao-patcher` | `lythka/hao` | `dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc` | `7,303,031` | `0b85711eadfb0ccdb796d34ac2457c03e9f523121b29793e2c2cd9b8e7b074e4` | [GitHub Archive](https://github.com/lythka/hao/archive/dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc.tar.gz) |
| `hao-runtime` | `lythka/hao-runtime` (27.2.1 only) | `v0.0.1-beta.1 (497f12609b76)` | Unpinned | `d5b3f8dddb30cb289810624240411ae6d6a28448ed3597404fb92edfaacfbdc2` | [GitHub Release](https://github.com/lythka/hao-runtime/releases/download/v0.0.1-beta.1/hao-runtime-26B131-497f12609b76-public.tar.gz) |
| `opencore` | `OpenCorePkg` | `1.0.5` | Unpinned | `2608743afe81001114a85b6fba6555edbc43813b82538e1f70220aeb0662d8be` | [GitHub Release](https://github.com/acidanthera/OpenCorePkg/releases/download/1.0.5/OpenCore-1.0.5-RELEASE.zip) |
| `lilu` | `Lilu` | `1.7.2` | Unpinned | `53967d7dcfaab01023a33df2e969a89522f13d6654a6a56ac4711b62dabf3ab8` | [GitHub Release](https://github.com/acidanthera/Lilu/releases/download/1.7.2/Lilu-1.7.2-RELEASE.zip) |
| `cryptexfixup` | `CryptexFixup` | `1.0.5` | Unpinned | `25041d94a0fe9a0261caf0ba89b36dfcb21682bf3c697a34bcaddc839576ab30` | [GitHub Release](https://github.com/acidanthera/CryptexFixup/releases/download/1.0.5/CryptexFixup-1.0.5-RELEASE.zip) |
| `virtualsmc` | `VirtualSMC` | `1.3.8` | Unpinned | `2e29a8aaf91b4eb0bcdf5913ed17e70f5cf76531122acd4132eff7813a54de8b` | [GitHub Release](https://github.com/acidanthera/VirtualSMC/releases/download/1.3.8/VirtualSMC-1.3.8-RELEASE.zip) |
| `ipsw` | `blacktop/ipsw` | `3.1.737` | Unpinned | `a871dfbd55fef19dd433bb46964460c97fa9eeb4ee7ec8c5c29934209dc79c6e` | [GitHub Release](https://github.com/blacktop/ipsw/releases/download/v3.1.737/ipsw_3.1.737_macOS_universal.tar.gz) |
| `psp_2.0.5` | `Universal-Binaries.dmg` | `2.0.5` | `853,972,480` | `1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3` | [GitHub Release](https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg) |
| `restore-ipsw` | `UniversalMac_27.2.1_26B131_Restore.ipsw` | `26B131` | `25,595,954,706` | `233e85a09887579d47d0b195e7db72be7f204261059c6946f719acf6b300814f` | [Apple CDN](https://updates.cdn-apple.com/2026FallFCS/c202a724-db7e-4d56-917b-110aa0226507/UniversalMac_27.2.1_26B131_Restore.ipsw) |
| `restore-ipsw` | `UniversalMac_27.3_26C62_Restore.ipsw` | `26C62` | `25,967,679,363` | `4a7db30fe135832b8955753c21722894324640f6cf772a5cb7522cda31d9cb87` | [Apple CDN](https://updates.cdn-apple.com/2026FallFCS/4686dae0-e307-41d0-91de-505318423d84/UniversalMac_27.3_26C62_Restore.ipsw) |
| `e3-port` | `e2-to-e3.patch` | `155bb806981836525619c5c60e607b96ad487b95` | `1,817,542` | `37840e65064652e9ceb4ef1332017b8280f22d4451d2cb06e5693e27b7a33026` | [Pinned source](https://raw.githubusercontent.com/StefanAlMare/GoldenGate-HAO/155bb806981836525619c5c60e607b96ad487b95/golden-gate/installer/e3-source/sources/e2-to-e3.patch) |
| `compat-locators` | `compat-locators.json` | `63b057bdd84307c0dba9582d0945977cafe4d1f2` | `7,722` | `087f7f338b61b42f42f43ceca004a7a59cd3975f16eeb801481f6fd6653c27b8` | [Pinned source](https://raw.githubusercontent.com/lythka/hao/63b057bdd84307c0dba9582d0945977cafe4d1f2/cryptex/seal/cachefix/data/compat-locators.json) |
| `guest_runtime273.tar.gz` | Embedded HAO runtime files | `26C62` | `3,304,937` | `0c41f0214bf7c0e4a97fd23c55d7f608f8fa0549180366fd3fc5291c8083181d` | [guest_runtime273.py](../internal/goldengate/guest_runtime273.py) |
| `kdk` | `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` | `25G342` | Unpinned (`~1.10 GiB`) | `219f27c7e039b6ab3426496e0d5852d55a31d00b3d3984d855cba04377c5dba0` | [Apple Developer](https://developer.apple.com/download/all/?q=25G342) |
| `tahoe-installer` | `InstallAssistant.pkg` | `25G342` | `18,388,869,343` | `3d9551b7a18c1fa2f86e7002a132ec3db34d7915fa842cb1e890480b51be4ef3` | [Apple CDN](https://swcdn.apple.com/content/downloads/02/21/142-54128-A_OWMUBNYT6S/xlorkwl2msc8dgn34ayr8dk2jm8xka68z3/InstallAssistant.pkg) |
| `hfsplus` | `OcBinaryData HfsPlus.efi` | `c2a98980d30e39a571a2843ab26aa8d2b9188094` | Unpinned | `a55b5fff36578864ba6792c4c6369c71f6f35b61dd5a853ddf8583cd36c31d8f` | [GitHub Raw](https://raw.githubusercontent.com/acidanthera/OcBinaryData/c2a98980d30e39a571a2843ab26aa8d2b9188094/Drivers/HfsPlus.efi) |

For 27.3 the isolated donor reconstructs the required Apple components from the selected IPSW, checking the OS build and x86_64 cache UUID. The rebuilt runtime manifest must hash to `759c92ccf1385d5f74e0f96cd5270237c3818af932da7f428351e32aa8926d5d` and the complete payload tree to `029f0b896aa40b9049c9268c6004feb615444da8acd24abc00153b59a2168ba7` using `pipeline/lock.py` (SHA-256).

Default source builds also freeze the companion `hao-runtime` `codeid` commit `33a0a0404d3f5c3008c79e295026ea99bee563eb` and the deterministic source archive `common/oclp_source` (SHA-256 `ff509df01f179a2d4281372115d6e637a11fa76e2fb7cdb1c643b30f9fc91e08`). The plugin verifies downloaded archives against their pinned SHA-256 digests. The `hao-patcher` ID now points to `lythka/hao`. The archive root changed when the repository was renamed. The Git commit and all 2,784 entries beneath the root were unchanged.

HTTP downloads can resume using `.part` files and `Range` requests. Git source fetches are separate. A Git fetch was interrupted during an empty-cache preflight. Alpha.10 retries recognized Git transfer interruptions once over HTTP/1.1. If the retry fails, check GitHub connectivity and proxy settings before trying again.

### 3. Controlled Whitelist Resealing, Fingerprint Cache & Whole-Set Reuse Priority

- **`PatcherSupportPkg 2.0.5` resolution order**: Verifies canonical `<pluginDataDir>/cache/Universal-Binaries.dmg` first (reusing it directly if size and SHA-256 pass) -> otherwise checks legacy `<pluginDataDir>/cache/source-inputs/Universal-Binaries.dmg` (verifying size and SHA-256 and atomically copying it to canonical `<pluginDataDir>/cache/Universal-Binaries.dmg` while leaving `cache/source-inputs/` read-only) -> downloads from Dortania's official release if still missing or invalid.
- **Donor-built artifacts.** Compiler and SDK versions can affect the generated bytes. The built-in recipe updates hashes only for the following verified outputs inside its temporary build tree.
  - **7 same-source compiled open-source helpers**: `common/ripatch`, `golden/<targetBuild>/display_state_shim`, `golden/<targetBuild>/corewifi_compat`, `golden/<targetBuild>/windowserver_filter_shim`, `25G342/corespotlight_compat_shim`, `common/codeid_carrier`, and `common/fl`.
  - **3 on-donor kernel repair artifacts**: `kernel_repair_efi.tar`, `kernel_repair_binding.tar`, and `intel_commpage_abi.hpp`.
  Each whitelisted item is validated according to its actual artifact kind: Mach-O executables and dylibs verify file type, Mach-O architecture/slices, and ad-hoc `codesign --verify --strict --all-architectures`, while dylibs additionally check install names, linked dependencies, and interpose/initializer sections (**exported-symbol checks run only on dylibs with a configured target symbol list**, namely `display_state_shim` and `corewifi_compat`), alongside applicable functional probes (with `common/fl` checking `minos 26.0` and entitlements plus a standalone live `2048 MiB` / `2 GiB` private APFS System/Data volume-group `set`/`get` firmlink read/write probe); `common/codeid_carrier` verifies pinned sources, `carrier.o`, static archive `libhao_codeid.a` member objects, and `build.json` digests while recording each object's readable Mach-O deployment version (`unspecified` when absent); and the 3 kernel repair items respectively verify the C++ header digest (`intel_commpage_abi.hpp`), binding tar payload and profile agreement (`kernel_repair_binding.tar`), and `IntelCommpage.kext` Mach-O/signature/`__DATA,__ic_table` integrity (`kernel_repair_efi.tar`), before updating their lock-row digests via `pipeline/lock.py` and recording host provenance. Host download locks and signed manifests are never mutated; any non-whitelisted lock difference aborts the build and discards the temporary tree.
- **Atomic `<fingerprint>` generated cache**: On a cold build, the donor links an offline bootstrap `BootKernelExtensions.kc` and compiles and cross-verifies the 3 repair items. After the target disk's final `BootKernelExtensions.kc` binding and exported EFI archive/kext signature checks succeed, the host atomically commits the complete set (`provenance.json`, `kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`) to `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/` (`<fingerprint>` is a 64-character lowercase hex SHA-256 over the pinned host + donor OS/toolchain identity).
- **Whole-set candidate reuse priority (individual files are never mixed across sets)**:
  1. **`manual-r44` (27.2.1 only)**: Complete verified manual `r44` set in `<pluginDataDir>/cache/source-inputs/` (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`, `Universal-Binaries.dmg`; strictly read-only—falls through with a recorded reason if incomplete or mismatched).
  2. **`generated-candidate`**: Matching `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/` set for the selected build and donor (skips bootstrap KC linking and repair compilation, while still running full target disk assembly, target KC binding, kext signing, and EFI verification on every build).
  3. **`on-donor`**: Fresh compilation on the Tahoe `25G342` donor.

### 4. Custom Release Manifest Contract (27.2.1 Only)

- Supply a `generic-26B131` manifest (`releaseManifestPath`) matching the pinned `hao-patcher` commit (`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`).
- **Signature enforcement**: SSH signature verification (`releaseSigPath`) is required by default; unsigned manifests are rejected unless `allowUnsignedRelease=true` is explicitly passed.
- **Same-directory asset bridging**: Plain single-segment regular filenames declared in `downloads[].name`, `assets[].file`, and `bundle.file` placed directly in the **same directory beside the manifest** are bridged automatically to the donor (`--assets-from`) with size and SHA-256 verification (subdirectories, path separators, `.` / `..`, drive/UNC prefixes, Windows reserved device names, symlinks/reparse points, and case-only filename collisions are rejected).
- **PSP isolation rule**: If `downloads` declares `row == "psp_2.0.5"`, a matching local file (`name`, `size`, `sha256`) must sit beside the manifest; the plugin never implicitly substitutes cached PSP or auto-downloads PSP for custom manifests (if omitted from `downloads`, no PSP file is needed).

### 5. Four Build Work Stages & Progress Mapping

A 27.3 `build` completed in **4,758 seconds (1 h 19 min 18 s)** with a warm download cache and local IPSW and KDK files. A previous 27.2.1 run with cached downloads and no reusable repair set took 7,859.5 seconds. Neither measurement includes a full first-time download.

| Stage | Host Progress | Actions & Milestones |
| :--- | :--- | :--- |
| `download` | `0% – 20%` | Validates per-volume space budgets and local KDK/IPSW files, then downloads/HTTP `Range`-resumes and SHA-256-verifies missing cached archives on the Windows host (PSP and standalone CPython also verify exact byte length; single-file progress scaled by `1/5` under monotonic protection). |
| `prepare` | `25% – 50%` | Start the donor snapshot and connect over SSH. For 27.3, prepare the kernel and userspace first, then rebuild and verify the HAO runtime. Check the tools, firmlink support and kernel repairs. A matching generated set skips repair compilation. Verify inputs with `make-on-mac` and stage the kit. |
| `assemble` | `50% – 75%` | Donor events map via `50 + percent/4` (milestones: `51` start, `52` GPT+APFS partitioning, `54` System copy, `56` APFS volume group, `58` firmlinks & Intel drivers, `59` Preboot/Recovery/OpenCore, `60` hardware overrides, `61` KC/Cryptexes, `63` cache build, `65` cache install, `67` Preboot update & snapshot seal, `68` post-patches & `finalBinder`, `69` EFI export & `IntelCommpage` signature verification, plus the `HaoExec` binding for 27.3). |
| `upload` | `75% – 95%` | Upload events map via `75 + percent/10` (typically `84%`, `85%` on EFI transfer); `90%` finalizes donor disk/EFI and tears down ephemeral donor, `92%` validates EFI archive + kext signatures and atomically commits generated caches, `95%` imports and registers the locked VM in Reims-Go; reaches terminal `complete` (`100%`) upon registration. |

---

## 4. Exact Disk Space Formulas & Cache Cleanup Boundaries

### 1. Default Disk Size Difference & Per-Volume Preflight Formulas

- **Default target disk size difference**:
  - **GUI Sidebar Panel**: Defaults new builds to `diskSizeGiB = 128 GiB` (`128 GiB` or `256 GiB` recommended; minimum `80 GiB`).
  - **Direct Foreground CLI / RPC**: Defaults omitted `diskSizeGiB` to the **`80 GiB`** minimum (accepted range `80` through `MaxInt64 >> 30`).
- **Exact per-volume preflight formulas** (for `S = diskSizeGiB`, grouped by actual Windows volume identity):
  - **Separate `workDir` volume** (defaults to `<pluginDataDir>` when empty): **`max(120, S + 72) GiB`**
  - **Separate `targetDir` volume** (defaults to `<dataRoot>/data/reims-ctl/vms/<name>` when empty, or `<REIMS_CTL_DATA_DIR>/vms/<name>` if `REIMS_CTL_DATA_DIR` is set): **`max(120, S + 8) GiB`**
  - **Shared `workDir` + `targetDir` on the same volume**: **`max(120, S + 72, S + 8) GiB`** (same-volume builds atomically adopt plugin-built standalone `qcow2` disks matching `diskSizeGiB` via zero-copy takeover `zeroCopyTakeover: true`, skipping the `~42 GiB` NTFS import copy)
  - **Cache volume addition**: If `<pluginDataDir>/cache/` shares a volume above, add **not-yet-downloaded missing cache bytes** on top of that volume's requirement (excluding automatic IPSW bytes when `downloadIPSW=false`, and excluding default PSP / Tahoe installer under a custom Release Manifest; read-only `status` estimates `cacheMissingBytes` assuming automatic IPSW download enabled). If `<pluginDataDir>/cache/` resides on its own volume, that cache volume is checked independently.
- **Runtime, copy-fallback & guest checks**: While the donor session runs, the host polls every 5 seconds to require at least **`2 GiB`** free on the work volume; when `import` copies an external user disk (always copied so the caller's source image is never moved, `zeroCopyTakeover: false`), or when a `build` runs across separate volumes or falls back from same-volume zero-copy takeover to a copy, the target volume is checked against the disk image's actual file size before copying; inside the guest, scripts enforce a `16 GB` decimal scratch floor and a `90 + 125 + 16 GB` entry budget.

| Target Disk Size (`S = diskSizeGiB`) | Separate Work Volume `max(120, S+72)` | Separate Target Volume `max(120, S+8)` | Shared Same Volume `max(120, S+72, S+8)` |
| :--- | ---: | ---: | ---: |
| `80 GiB` (Minimum / CLI default) | `152 GiB` | `120 GiB` | `152 GiB` |
| `100 GiB` | `172 GiB` | `120 GiB` | `172 GiB` |
| `128 GiB` (**GUI Panel default**) | `200 GiB` | `136 GiB` | `200 GiB` |

### 2. Download Volume, Manual KDK & Reclaimable Cache Breakdown

These empty-cache estimates include the fixed-size downloads for the built-in recipe. Both targets use the Tahoe installer, PSP, standalone CPython and the `lythka/hao` source archive. The 27.3 total also includes the E3 patch and compatibility data. Archives without pinned sizes and separate Git transfers are extra.

| Target | Automatic IPSW download | External local IPSW |
| :--- | ---: | ---: |
| 27.2.1 (`26B131`) | 44,873,286,098 B (41.79 GiB) | 19,277,331,392 B (17.95 GiB) |
| 27.3 (`26C62`) | 45,246,836,019 B (42.14 GiB) | 19,279,156,656 B (17.96 GiB) |

An external IPSW is checked in place. The custom manifest mode for 27.2.1 skips the default PSP and Tahoe installer downloads.

- **Manual local KDK**: `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (**`~1.10 GiB`**) must be downloaded manually by the user, is never auto-downloaded, and is **excluded from `downloads` cleanup**.
- **Reclaimable space** is reported by `status.cacheSummary`. It includes downloads for both builds, partial files, generated sets and stale workspaces.

### 3. `clear-cache` Scopes & `os.Root` Safety Boundaries

| `scopes` Value | Scanned Path & Matching Rule |
| :--- | :--- |
| `downloads` | Top-level cache files matching the pinned names or URL basenames for either target, excluding KDKs. This includes either IPSW manually copied to the cache under its canonical name. External files elsewhere remain in place. |
| `partial` | Top-level `*.part` regular files in `<pluginDataDir>/cache/`. |
| `generated` | Entire `<pluginDataDir>/cache/generated-source-inputs/` real directory tree (manual read-only `cache/source-inputs/` is not in any cleanup bucket). |
| `staleWorkspaces` | Top-level `<pluginDataDir>/goldengate-*` real directories containing a top-level **zero-byte `.goldengate-workspace` regular file** (directories with only `donor` or `EFI.tar.gz` and no zero-byte marker are excluded; custom external `workDir` paths are never traversed). |
| `all` | Cleans all four buckets above. |

- **Safety invariants**: Scanning and deletion run strictly through Go `os.Root` inside `<pluginDataDir>`, requiring real directories and regular files while skipping symlinks and reparse points; acquires `operations/.writer.lock` to block concurrent cleanup during active or canceling `build`/`import` runs; enforces VM safety checks across **both `generated` and `staleWorkspaces`**—skipping both whenever the VM inventory cannot be read, a candidate path overlaps any registered VM bidirectionally (including resolved real paths), or any case-insensitive `vm.toml` exists inside the directory tree.

---

## 5. CLI & JSON-RPC Reference (All 14 Commands)

### 1. Dual Entry Points & Host `reims-go plugin run` 30-Second Timeout

`bin/reims-goldengate.exe` exposes two execution modes from the same binary:

1. **No arguments (`reims-goldengate.exe`)**: Enters Content-Length framed JSON-RPC sidecar mode over `stdin`/`stdout` for `Reims-Go`.
2. **With arguments (`reims-goldengate.exe [--data-dir <pluginDataDir>] <command> [key=value ...]`)**: Invokes `Workflow.Invoke` directly in the foreground terminal with no host RPC timeout.

> [!WARNING]
> **Never use `reims-go plugin run` to start long-running `build` (or slow large-disk `import`) tasks**
> Stock `Reims-Go` runs `reims-go plugin run` inside a one-shot sidecar with a hard **30-second per-command timeout** and terminates its Windows Job Object immediately on CLI exit. Calling async `build` via `reims-go plugin run` prints a `status: "running"` receipt and immediately aborts the task as `interrupted` (`sidecar shutdown`). Always run long tasks from the **Reims-Go Sidebar Panel** (whose ~2.5s `operation-status` polling prevents the host's 5-minute idle sidecar reclamation) or **Direct Foreground CLI (`reims-goldengate.exe`)**.

### 2. `<pluginDataDir>` Resolution Priority, Argument Syntax & Exit Codes

- **`<pluginDataDir>` 6-step resolution order** (`--data-dir` may appear before or after `<command>`):
  1. Explicit `--data-dir <pluginDataDir>` flag;
  2. `REIMS_GOLDENGATE_DATA_DIR` environment variable;
  3. `REIMS_GO_DATA_ROOT` + `\plugins\data\reims.goldengate`;
  4. Installed package layout: when running from `<root>\plugins\pkgs\reims.goldengate\<version>\bin\reims-goldengate.exe`, resolves `<root>\plugins\data\reims.goldengate`;
  5. Host location pointer (`REIMS_GO_LOCATION_FILE` or `%APPDATA%\reims-go\location.json` `data_root`) + `\plugins\data\reims.goldengate`;
  6. Stock Reims-Go default root (`D:\Data\reims-go` when drive `D:` exists on Windows, otherwise `<UserHome>\reims-go-data`) + `\plugins\data\reims.goldengate`.
  - **`--data-dir` vs `dataRoot`**: `--data-dir` sets where the plugin stores its own `cache/` and `operations/`; `dataRoot` (or the `data_root` setting) only changes where Reims-Go's runtime and VM inventory are located.
- **Direct CLI parsing & signal semantics**:
  - `key=value` arguments split on the first `=` with case-insensitive keys; wrap `'key=value with spaces'` in quotes in PowerShell; duplicate keys or unknown flags fail immediately, while `--help` prints usage and exits `0`.
  - RPC integer arguments accept JSON integers or base-10 strings; booleans accept JSON booleans or `strconv.ParseBool` strings (`false` when omitted).
  - Direct CLI defaults `wait=true` on `build` and `import`; passing explicit `wait=false` prints the accepted `operationId` to `stderr` immediately while **still holding the process in the foreground until a terminal state is persisted**, emitting a single final receipt envelope JSON line (`{"operationId", "status", "operation"}`) on `stdout`.
  - Pressing `Ctrl+C` (`SIGINT`) initiates cooperative cancellation (`running -> canceling -> canceled`), tearing down donor sessions and staging directories cleanly (preserving `done` if VM registration had already committed).
- **`stdout` / `stderr` & exit codes**:
  - `stdout`: At most one single line of JSON (empty on pre-task validation/usage errors or lookup misses, except `--help` usage text); `stderr`: live step/progress updates, `operationId` notices, and diagnostics.
  - Exit codes: `0` success (including committed `done` with `operation.result.startError`, or `--help`); `1` execution error, lookup miss (`GG_OPERATION_NOT_FOUND`), or `error`/`interrupted` terminal state; `2` pre-task CLI flag or parameter validation error; `130` canceled via `Ctrl+C` before VM registration committed.

### 3. Complete Specification of All 14 Commands

Shared `build` and `import` parameters:
- Optional `targetBuild` accepts `26B131` and `26C62`. Omit it to use the local IPSW build or, when no IPSW is supplied, `26B131`.
- `name` (required): Starts with an ASCII letter or digit, `1–64` chars of letters, digits, `.`, `_`, `-`, no trailing dot, and no Windows reserved device names (`CON`, `PRN`, `AUX`, `NUL`, `COM1–9`, `LPT1–9`).
- `operationId` (optional): Same syntax rules, case-insensitively unique, never overwrites existing records; auto-generates `op-…` when omitted.
- Hardware & runtime options: `dataRoot`, `targetDir` (defaults to `<dataRoot>/data/reims-ctl/vms/<name>`, overridable via `REIMS_CTL_DATA_DIR`, or saved at another path when `targetDir` is specified explicitly), `ipswPath`, `cpus` (`0–65535`, `0`/omitted lets runtime choose), `memory` (e.g. `8G`, `8192M`, omitted lets runtime choose), `resolution` (e.g. `1920x1080`, omitted lets runtime choose), `gpu` (`auto` or GPU name, empty string omitted), `diskController` (`nvme` / `virtio` / `ahci`, empty defaults to `nvme`; older runtimes without `--disk-controller` keep the runtime's created controller and populate `operation.result.diskControllerFallback` if different), `injectReimsGPU` (bool; defaults to `false` → `vmware-svga` in CLI / `import`, `true` → `reims-vgpu` in GUI **Build from Donor** when prebuilt kexts are ready), `fixedDisplayMode` (bool, default `false`; persists locked guest pixel mode in `.reims-go-custom-opencore.json`, taking effect on `reims-vgpu` VMs booted via `launch-vm` on a runtime supporting `display-fixed-mode`), `logsEnabled` (bool, default `false`; disables diagnostic guest serial logging by default for daily quiet mode, while legacy runtimes without `--logs` ignore the flag during `build`/`import` and report actual `logsEnabled`), `showBootMenu` (optional bool or `"true"`/`"false"`; on `build`, defaults to `false` when omitted—writing `Misc.Boot.ShowPicker = false` and `Misc.Boot.Timeout = 3` during final target OpenCore packaging without ever modifying the Tahoe donor snapshot EFI; on `import`, omitted preserves the imported EFI's existing `ShowPicker` / `Timeout` unchanged, while explicit `false` or `true` patches `ShowPicker=false, Timeout=3` or `ShowPicker=true, Timeout=15`), `start` (bool, default `false`), `wait` (bool; defaults to `false` over RPC and `true` in direct CLI).
- `operation.result` (`BuildResult` / `ImportResult`) fields: `build`, `name`, `dir`, `diskPath`, `openCorePath`, `efiPath`, `reimsGPUInjected`, `fixedDisplayMode`, `logsEnabled`, `showBootMenu` (`*bool`, `omitempty`—reflects actual packaged OpenCore picker state), `zeroCopyTakeover` (`true` when a same-volume `build` atomically adopts the built `qcow2` disk without copying; `false` on external `import` or copy fallback), `startError`, `diskControllerFallback` (`omitempty`), plus hardware fields `diskController`, `cpus`, `memory`, `resolution`, `gpu`, `graphics`.

| Command ID | Manifest Title (`zh-CN` / `en-US`) | Mode | Arguments, Defaults & Return Fields |
| :--- | :--- | :--- | :--- |
| `status` | Golden Gate 状态 / Golden Gate status | Sync | Optional `dataRoot` and `targetBuild`. Returns runtime compatibility, `displayFixedModeSupported`, `prebuiltKextsReady`, the 7 input precheck fields, `spaceBudget` (`sameVolumeUsesZeroCopy: true`), `cacheSummary`, `host`, `donors`, `lockedVMs` (with display, logging, and boot-menu settings plus stopped-VM eligibility flags), and current-process `activeOperation`. |
| `pick-path` | 选择文件或目录 / Choose a file or directory | Sync | Required `kind` (`file` or `dir`); optional `title`, `filter`, `initialPath` (default `""`). Opens a native Windows dialog and returns `path`, `name`, `canceled`. For a system disk use `kind=file` and `importDisk=true`. On success `import` contains any detected `build`, `openCorePath`, `efiDir` and `ovmfDir`. Import still validates the selected files. |
| `inspect-ipsw` | 检查 IPSW / Inspect IPSW | Sync | Required `ipswPath`. Reads `Restore.plist` or `BuildManifest.plist`. Returns `name`, `sizeBytes`, `version`, `build`, `supported` (recognized version and build), `canBuild` (donor build available), and `reason`. Pass `verify=true` to the standalone CLI to check the entire file against the pinned size and SHA-256 and return `sha256`. |
| `build` | 构建 Golden Gate 虚拟机 / Build Golden Gate VM | Async RPC / Sync `wait=true` | Includes shared args (including `fixedDisplayMode`, `logsEnabled`, `showBootMenu` defaulting to `false`, `diskController`). Required `name`, `donorName` (case-insensitively distinct from `name`); optional `sshUser`, `sshKeyPath`, `downloadIPSW` (default `false`), `ipswPath` (mutually exclusive with `downloadIPSW=true`; uses canonical cache when both omitted), `kdkPath` (uses canonical cache when omitted), `releaseManifestPath` (27.2.1 only), `releaseSigPath`, `allowUnsignedRelease` (default `false`), `diskSizeGiB` (integer `>= 80`; **defaults to `80` when omitted in CLI, `128` in GUI panel**), `workDir` (defaults to `<pluginDataDir>`). Returns receipt envelope `{"operationId", "status", "operation"}` (`operation.result` includes `fixedDisplayMode`, `logsEnabled`, `showBootMenu`, `zeroCopyTakeover`). |
| `import` | 导入 Golden Gate 虚拟机 / Import Golden Gate VM | Async RPC / Sync `wait=true` | Includes shared args (including `fixedDisplayMode`, `logsEnabled`, optional `showBootMenu` preserving imported EFI `ShowPicker`/`Timeout` when omitted, `diskController`). Required `name`, `diskPath` (`qcow2`/`img`/`vmdk`/`raw`); **at least one** of `openCorePath` (`qcow2`/`img`/`raw`) or `efiDir` (`efiDir` must be the **parent directory** containing `EFI/`, with `EFI/BOOT/BOOTx64.efi`, `EFI/OC/OpenCore.efi`, `EFI/OC/config.plist`, and `EFI/OC/Kexts/HaoExec.kext`); optional `ovmfDir`, `ipswPath`. `injectReimsGPU` (default `false`) supports **both `efiDir` and extractable `openCorePath` images** when runtime prebuilt kexts are ready. Returns receipt envelope `{"operationId", "status", "operation"}` (`operation.result` includes `fixedDisplayMode`, `logsEnabled`, `showBootMenu`, and `zeroCopyTakeover: false` since external disks always copy). |
| `operation-status` | 操作进度 / Operation status | Sync | Optional `operationId`. Omitted/empty returns only the current process's active `running`/`canceling` task wrapped as `{"operation": <state\|null>}` (resetting the host's 5-minute idle timer); explicit `operationId` reads across processes from `<pluginDataDir>/operations/<id>.json` and returns `{"operation": <state>}` (`cancelable: false` if owned by another live process; `-32004 GG_OPERATION_NOT_FOUND` if missing, `-32602` if invalid syntax). |
| `cancel` | 取消操作 / Cancel operation | Sync (owner-only) | **Exact command ID is `cancel`** (not `cancel-operation`). Required `operationId`. Only the owning process can cancel; other processes receive instructions to cancel in the originating panel or press `Ctrl+C` in the originating terminal. |
| `launch-vm` | 启动锁定虚拟机 / Start a locked VM | Sync | Required `name`; optional `dataRoot`, `fixedDisplayMode` (bool, non-`null`; when explicitly passed, requires the locked Golden Gate VM to be cleanly stopped with no PID and no saved suspend state, atomically updating `.reims-go-custom-opencore.json` before boot; omitted reuses saved preference). Syncs Reims GPU kexts first if needed, verifies/restores the locked OpenCore backup, injects `REIMS_VGPU_WINDOW_FIXED_MODE=1` when `fixedDisplayMode` is enabled on a `reims-vgpu` VM and the active runtime supports `display-fixed-mode`, and returns `ok`, `started`, `name`, `restored`, `gpuSynced`, `fixedDisplayModeApplied`, and `error`. |
| `set-vm-disk-controller` | 切换虚拟机磁盘控制器 / Change VM disk controller | Sync | Required `name` and `diskController` (`nvme` \| `virtio` \| `ahci`, no default), optional `dataRoot`. Requires a cleanly stopped VM with no PID and no suspended state on a runtime supporting `reims-ctl set <name> --disk-controller <ctrl>` (no fallback branch). Returns `ok`, `name`, `diskController`, `previousDiskController`. |
| `set-vm-display-mode` | 切换固定客体分辨率 / Toggle fixed guest display resolution | Sync | Required `name` and `fixedDisplayMode` (bool; missing or `null` fails with `-32602`), optional `dataRoot`. Requires a cleanly stopped locked Golden Gate VM (`kind` `goldengate-*`—non-Golden-Gate custom-OpenCore VMs are rejected—with no PID and no saved suspend state); atomically updates `.reims-go-custom-opencore.json` for the next `launch-vm` cold boot (taking effect at boot requires a `reims-vgpu` VM and an active runtime supporting `display-fixed-mode`; GUI panel toggling requires `status.displayFixedModeSupported == true`). Returns `ok`, `name`, `fixedDisplayMode`, `supportedByRuntime`. |
| `set-vm-logging` | 切换虚拟机串口日志 / Toggle VM serial logging | Sync | Required `name` and `logsEnabled` (bool; missing or `null` fails with `-32602`), optional `dataRoot`. Requires a cleanly stopped registered VM with no PID and no saved suspend state, on an active runtime supporting `reims-ctl set <name> --logs <true\|false>` (no legacy fallback branch). Returns `ok`, `name`, `logsEnabled`, `previousLogsEnabled`. |
| `set-vm-boot-menu` | 切换 OpenCore 启动菜单 / Toggle OpenCore boot menu | Sync | Required `name` and `showBootMenu` (bool or `"true"`/`"false"`: `false` writes `Misc.Boot.ShowPicker = false` and `Misc.Boot.Timeout = 3` for automatic boot; `true` writes `Misc.Boot.ShowPicker = true` and `Misc.Boot.Timeout = 15` to show the 15-second boot picker for Recovery selection). Requires a cleanly stopped locked Golden Gate VM (no PID, no saved suspend state, and no active `build`/`import`/`clear-cache` writer lock) with `.reims-go-efi/EFI/OC/config.plist` present (errors if missing, prompting repair via `repair-opencore` with an EFI directory). Modifies only `Misc.Boot.ShowPicker` and `Misc.Boot.Timeout` (preserving all other OpenCore keys, current Reims GPU kext injection state, and APFS fixes), atomically updating `.reims-go-efi`, `opencore.qcow2`, `.reims-go-custom-opencore.backup.qcow2`, SHA-256, and `.reims-go-custom-opencore.json` (`showBootMenu`) while **never modifying the system disk or `OVMF_VARS.fd`**. Returns `ok`, `name`, `showBootMenu`, `previousShowBootMenu`, `timeout`. |
| `clear-cache` | 清理 Golden Gate 缓存 / Clear Golden Gate cache | Sync | **Required non-empty `scopes`** (`downloads`, `partial`, `generated`, `staleWorkspaces`, `all`), **with no `dataRoot` parameter** (always targets `<pluginDataDir>` from `--data-dir`). Direct CLI splits on `,` **without trimming spaces**—pass `scopes=downloads,partial` or `scopes=all`; JSON-RPC accepts both string arrays `{"scopes":["downloads","partial"]}` and CSV strings `{"scopes":"downloads, partial"}` (trimmed in RPC string branch). Returns `ok`, `freedBytes`, `removedCount`, `removed`, `cacheSummary`. |
| `repair-opencore` | 修复锁定的 OpenCore / Repair locked OpenCore | Sync | Required `name`, optional `openCorePath`, `efiDir` (same parent-directory rule as `import`: must be the parent directory containing `EFI/` with `EFI/BOOT/BOOTx64.efi`, `EFI/OC/OpenCore.efi`, and `EFI/OC/config.plist`), `injectReimsGPU` (default `false`), `dataRoot`. For stopped locked VMs: the GUI panel allows blank-path submission when `backupReady` is true (a backup file or `.reims-go-efi` exists) or when GPU injection is checked with runtime prebuilt kexts ready; in the backend, blank paths with `injectReimsGPU=false` try an existing backup file first (failing on a corrupted backup—pass an explicit `openCorePath`/`efiDir` or use ready GPU-injected rebuild), falling back to `.reims-go-efi` **only when the backup file is absent and `.reims-go-efi` exists**; blank `injectReimsGPU=true` rebuilds from `.reims-go-efi` -> valid backup -> current `opencore.qcow2` and updates the locked backup. |

### 4. Windows PowerShell Examples

**Method A: Direct Foreground CLI (Recommended for long `build` and large `import` runs)**

**Run in Windows PowerShell** (replace sample paths and names with your own; below, `efiDir=E:\VM Files` is the parent directory containing `EFI`, mapping to `E:\VM Files\EFI\BOOT\BOOTx64.efi`, `E:\VM Files\EFI\OC\OpenCore.efi`, `E:\VM Files\EFI\OC\config.plist`, and `E:\VM Files\EFI\OC\Kexts\HaoExec.kext`):

The examples use plugin `0.1.0-alpha.12` and macOS 27.3. Adjust the installed plugin path if needed. Choose either build or import. For macOS 27.2.1 use `targetBuild=26B131` and the matching IPSW or boot files.

```powershell
$root = 'E:\Data\Reims-Go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.12\bin\reims-goldengate.exe'

& $gg --data-dir $dir status targetBuild=26C62
# Optional full check of a local IPSW
& $gg --data-dir $dir inspect-ipsw 'ipswPath=D:\Downloads\UniversalMac_27.3_26C62_Restore.ipsw' verify=true
& $gg --data-dir $dir build targetBuild=26C62 operationId=build-01 name=GoldenGate donorName=Tahoe sshUser=admin 'sshKeyPath=C:\Users\<user>\.ssh\id_ed25519' downloadIPSW=true 'kdkPath=E:\KDK\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' diskSizeGiB=128 diskController=nvme resolution=1920x1080 fixedDisplayMode=true logsEnabled=false showBootMenu=false injectReimsGPU=true
& $gg --data-dir $dir import targetBuild=26C62 operationId=import-01 name=ImportedGG 'diskPath=E:\VM Files\disk.qcow2' 'efiDir=E:\VM Files' diskController=nvme fixedDisplayMode=true logsEnabled=false injectReimsGPU=true
& $gg --data-dir $dir operation-status operationId=build-01
& $gg --data-dir $dir launch-vm name=GoldenGate fixedDisplayMode=true
& $gg --data-dir $dir set-vm-boot-menu name=GoldenGate showBootMenu=false
& $gg --data-dir $dir set-vm-disk-controller name=GoldenGate diskController=nvme
& $gg --data-dir $dir set-vm-display-mode name=GoldenGate fixedDisplayMode=true
& $gg --data-dir $dir set-vm-logging name=GoldenGate logsEnabled=true
& $gg --data-dir $dir clear-cache scopes=downloads,partial
& $gg --data-dir $dir clear-cache scopes=all
```

**Method B: Host CLI (For fast synchronous commands completing within 30 seconds)**

**Run in Windows PowerShell** (when `reims-go` is on `PATH`, run `reims-go ...` directly as shown; if `reims-go` is not on `PATH`, `cd` to your Reims-Go installation directory and use `.\reims-go.exe ...`, or invoke `& "C:\Path\To\Reims-Go\reims-go.exe" ...` from any directory):

```powershell
reims-go plugin run reims.goldengate status targetBuild=26C62
reims-go plugin run reims.goldengate inspect-ipsw ipswPath=D:\Downloads\UniversalMac_27.3_26C62_Restore.ipsw
reims-go plugin run reims.goldengate operation-status operationId=build-01
reims-go plugin run reims.goldengate launch-vm name=GoldenGate
reims-go plugin run reims.goldengate set-vm-boot-menu name=GoldenGate showBootMenu=false
reims-go plugin run reims.goldengate set-vm-disk-controller name=GoldenGate diskController=nvme
reims-go plugin run reims.goldengate set-vm-display-mode name=GoldenGate fixedDisplayMode=true
reims-go plugin run reims.goldengate set-vm-logging name=GoldenGate logsEnabled=false
reims-go plugin run reims.goldengate repair-opencore name=GoldenGate
reims-go plugin run reims.goldengate clear-cache scopes=downloads,partial
reims-go plugin run reims.goldengate clear-cache scopes=all
```

### 5. Operation Persistence & Cross-Process Lock Semantics

- **Single-writer lock & three operation JSON shapes**: Every `build`, `import`, or `clear-cache` acquires an exclusive `<pluginDataDir>/operations/.writer.lock` (allowing at most one active write operation per `<pluginDataDir>` across GUI and CLI). Distinguish the three JSON outer shapes: `build`/`import` CLI and RPC receipts return `{"operationId", "status", "operation"}`; `operation-status` returns `{"operation": <state|null>}`; whereas the on-disk snapshot atomically written at `<pluginDataDir>/operations/<id>.json` flattens the operation fields (`schemaVersion: 1`, `pid`, `startedAt`, `updatedAt`, `step`, `progress`, `substep`, `elapsedSeconds`, `timings`, `result`, etc.) at the top level.
- **Terminal retention**: Up to **32** terminal records (`done`, `error`, `canceled`, `interrupted`) are kept sorted by `updatedAt` descending; older terminal records are pruned automatically.
- **Crash recovery & `.incoming-*` rollback timing**: If an owning process crashes or is killed, an explicit `operation-status operationId=<id>` lookup atomically transitions that stale `running`/`canceling` record to `interrupted`; starting the next `build` or `import` during operation initialization (`beginOperation`) transitions all stale unfinished records and cleans uncommitted `.incoming-*` directories under `cache/generated-source-inputs/` (note: running `clear-cache` alone acquires the same `.writer.lock` but does not enter `beginOperation`, so it does not run stale-operation recovery or `.incoming-*` cleanup).
- **VM registration commit point**: Once the operation's `result.name` is non-empty (VM registered), the task is committed—even if `start=true` auto-launch subsequently fails, the task finishes as `status: "done"` (`operation.step: "complete"`, `operation.progress: 100`, `operation.result.startError` on the receipt; flat `step`, `progress`, `result.startError` in the disk snapshot). Launch it via `launch-vm` rather than re-running `build` or `import`.

---

## 6. `status` Precheck & Summary Fields

Use `status targetBuild=26C62` for 27.3 input checks and space estimates. With no `targetBuild`, status follows the active build in the same process or defaults to `26B131`. Cache totals and cleanup span both targets.

`status vmStatesOnly=true` returns only `vmStates`, a map from locked VM names to runtime states. While the panel is visible and a VM is running or paused, it checks this map every 2.5 seconds. A change triggers a full refresh of the VM controls. When the panel becomes visible again, it checks immediately. A failed query leaves the last known state in place.

`status` is strictly read-only across all input materials and plugin cache directories (never creating `<pluginDataDir>/cache/`, booting donors, unpacking archives, starting downloads, or repeatedly re-hashing the 854 MB PSP DMG); the sole host filesystem exception is that when an active runtime is resolved and its runtime temp directory (`rt.TempDir`) does not yet exist, `status` attempts to create `rt.TempDir` (if creating that directory fails, `supported` reports `false` with the error in `reason`):

### 1. Seven Input Precheck Fields (Legacy Baseline + `alpha.4` Additions)

For 27.3 the legacy `manual-r44` repair set is skipped. `sourceInputsDir` is empty and `sourceInputsMissing` is an empty list. PSP lookup and verification are independent.

| Field | Type | Description |
| :--- | :--- | :--- |
| `sourceInputsDir` | `string` | Resolved legacy manual directory `<pluginDataDir>/cache/source-inputs` (`""` when `pluginDataDir` is unavailable). |
| `sourceInputsMissing` | `string[]` | Missing or non-regular files in legacy `cache/source-inputs` in fixed order (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`, `Universal-Binaries.dmg`); `[]` when all 4 exist there (reflects legacy folder only). |
| `sourceInputsError` | `string` | Filesystem/permission error for legacy `source-inputs` or missing-`pluginDataDir` diagnostic (`""` when clean; KDK checks never pollute this field). |
| `cachedKDKPresent` | `bool` | `true` strictly when `cachedKDKPath` exists as a regular file (SHA-256 is verified at build time). |
| `cachedKDKPath` | `string` | Canonical KDK cache path `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (`""` when `pluginDataDir` is unavailable). |
| `sourceInputsMode` | `string` | `"manual-r44"` (27.2.1 only, verified legacy set), `"generated-candidate"` (at least one complete set for the target under `cache/generated-source-inputs/`; exact donor fingerprint checked at build time), `"on-donor"` (no reusable local set; generated on donor at build time), or `"unknown"`. |
| `cachedPSPReady` | `bool` | `true` when `Universal-Binaries.dmg` at canonical `cache/Universal-Binaries.dmg` or legacy `cache/source-inputs/Universal-Binaries.dmg` has valid local size and SHA-256 evidence. |

### 2. Runtime, Host, Space Budget, Cache Summary & Locked VM Fields (Including `0.1.0-alpha.8` Additions)

| Field / Group | Description |
| :--- | :--- |
| Runtime & Target Baseline | `supported`, `reason`, `dataRoot`, `runtimeCommit`, `displayFixedModeSupported` (`true` when the active runtime's `manifest.json` advertises `display-fixed-mode` in `capabilities`, or in legacy `patches` when `capabilities` is absent; there is no top-level `loggingControlSupported` field—per-VM serial logging eligibility is exposed via `lockedVMs[].canChangeLogging` and enforced via `reims-ctl set --logs` on execution), `prebuiltKextsReady`, `prebuiltKextsReason`, `targetVersion` and `targetBuild` (`27.2.1` / `26B131` or `27.3` / `26C62`), `donorBuild: "25G342"`, `minDiskSizeGiB: 80`, `minFreeSpaceGiB: 120`. |
| `host` | Host `os`, `arch`, logical thread count `logicalCPUs`, total RAM `totalRAMGB`, non-virtual physical `gpus`, plus `availableRAMGB` (currently available physical RAM in GiB on Windows; `0` if unavailable). |
| `spaceBudget` | Reports `targetMinFreeGiB: 120`, `targetOverheadGiB: 8`, `sameVolumeDiskMultiplier: 1`, `sameVolumeExtraGiB: 72`, `sameVolumeUsesZeroCopy: true`, `workSeparateOverheadGiB: 72`, `workSameVolumeOverheadGiB: 72` (`80 GiB`-baseline delta), `defaultWorkSeparateGiB: 152`, `defaultWorkSameVolumeGiB: 152`, and `cacheMissingBytes`. Use Section 4 formulas for arbitrary disk sizes. |
| `cacheSummary` | Reports `cacheDir`, `workDir`, `totalBytes`, `activeOperation`, and byte totals + `fileCount` for each bucket (`downloads`, `partial`, `generated`, `staleWorkspaces`). |
| `donors[]` | Stopped, non-suspended, non-locked candidate donor VMs (`name`, `state`, `sshUser`, `macOSVersion`). |
| `lockedVMs[]` | Registered locked custom-OpenCore VMs, including `name`, `state`, `suspended`, `dir`, `build`, `kind`, stopped-VM eligibility & setting fields (`canChangeDiskController`, `canChangeDisplayMode`—`true` only when cleanly stopped without suspend **and** Golden Gate `kind`—`fixedDisplayMode`, `logsEnabled`, `canChangeLogging`, `showBootMenu`—`*bool`, `omitempty`, read directly from `.reims-go-efi/EFI/OC/config.plist` `Misc.Boot.ShowPicker` with fallback to `.reims-go-custom-opencore.json`—and `canChangeBootMenu`—`true` when cleanly stopped without suspend and `.reims-go-efi/EFI/OC/config.plist` exists), OpenCore/GPU sync fields (`backupReady`, `opencoreTampered`, `reimsKextsInjected`, `runtimeCommit`, `gpuSyncNeeded`), and hardware metadata (`diskController`, `cpus`, `memory`, `resolution`, `gpu`, `graphics`). |
| `activeOperation` | Returns only the `running`/`canceling` operation owned by the current sidecar/process (`null` otherwise). |

---

## 7. Permissions, Plugin Settings & Locked OpenCore Internals

### 1. Manifest Permissions & Settings

| Kind | Name / Key | Type / Scope / Tier | Default | Description |
| :--- | :--- | :--- | :--- | :--- |
| Permission | `ui:slot` | Medium risk | — | Mounts the **Golden Gate (macOS 27)** sidebar view and invokes plugin commands over `bridgeApi ^1.0.0`. Requires L3 native execution approval; runs under current Windows user privileges. |
| Setting | `data_root` | `string` · `app` | `""` | Reims-Go data directory (overrides runtime and VM inventory lookup root without moving `<pluginDataDir>`). |
| Setting | `ssh_user` | `string` · `vm` | `""` | Donor SSH username. Resolution priority: explicit per-build `sshUser` > `builtin.driver.reims-macos:<vm>` setting > unprefixed `<vm>` setting > VM `.reims-go-ssh-user` file. |

### 2. Locked OpenCore File Layout & Self-Healing Startup Flow

Every VM created or imported by `reims.goldengate` maintains the following lock files inside its actual VM directory `<vmDir>/` (by default `<dataRoot>/data/reims-ctl/vms/<name>/`, overridable via `REIMS_CTL_DATA_DIR`, or the explicit `targetDir` when specified):

- `.reims-go-custom-opencore.json`: Records `locked_opencore: true`, `backup_file`, `opencore_sha256`, optional `fixedDisplayMode` (`true` when enabled; omitted/removed when `false`), optional `showBootMenu`, and build metadata—populating `lockedVMs[]` and excluding the VM from `donors[]` (`lockedVMs[].backupReady` reports `true` whenever the backup file or `.reims-go-efi/` exists).
- `.reims-go-custom-opencore.backup.qcow2`: Protected backup copy of the locked OpenCore image (tried first on blank-path `repair-opencore` when `injectReimsGPU=false`; if this backup file exists on disk but is corrupted, repair errors out without falling back to `.reims-go-efi/`).
- `.reims-go-efi/`: Saved EFI directory tree created **only when build or import actually prepares an EFI tree** (VMs imported from `openCorePath` alone with `injectReimsGPU=false` do not have this directory), used for `set-vm-boot-menu` boot picker toggles, subsequent Reims GPU kext sync rebuilds, or as the blank-path `repair-opencore` fallback when the backup file is absent. Never run standard VM `update-opencore` on a Golden Gate VM, as standard template regeneration overwrites macOS 27's BootKC-bound `IntelCommpage`, `HaoExec`, and kernel patches.
- **Standard GPT ESP wrapping**: Generated and rebuilt `opencore.qcow2` images are wrapped in a standard GPT EFI System Partition (partition type GUID `C12A7328-F81F-11D2-BA4B-00A0C93EC93B`) so macOS never shows an "unreadable disk" dialog caused by raw FAT / MBR `0xEF` layouts.
- **`launch-vm` (`startLockedOpenCore`) execution sequence** (if `fixedDisplayMode` is explicitly passed, validates Golden Gate stopped/non-suspended eligibility and atomically updates `.reims-go-custom-opencore.json` first):
  1. **Syncs Reims GPU kexts first when needed**: If the VM has not yet had GPU kexts injected or its recorded `runtime_commit` is empty/differs from the active runtime, and the active runtime has prebuilt Reims GPU kexts ready, runs the `repairOpenCore(..., injectGPU=true)` repair/rebuild branch first (rebuilding from `.reims-go-efi`, a valid backup, or the current image, updating the locked backup and `opencore_sha256`, and setting **`gpuSynced: true`**). If a VM previously injected for another runtime commit cannot find prebuilt kexts in the active runtime, or if GPU sync fails, launch aborts immediately before standard backup restore.
  2. **Runs two standard OpenCore backup verification/restore checks**: Calls `restoreOpenCore` before `reims-ctl command <name>` to verify `opencore.qcow2` against `opencore_sha256` (restoring `.reims-go-custom-opencore.backup.qcow2` if normal startup from the main Reims-Go VM list ran `startprep` and overwrote or deleted it), and runs a second `restoreOpenCore` re-check after generating the QEMU command—the final returned `restored` boolean reflects whether either of those two standard checks performed a restore (while `gpuSynced` reports the GPU sync rebuild).
  3. **Launches QEMU directly & injects fixed display mode when applicable**: Parses `reims-ctl command <name>` arguments **without calling `reims-ctl start`**, rotates `<vmDir>/logs/qemu.log` (plus any `file:` serial logs, inside the actual VM directory `<vmDir>` rather than the runtime directory), injects `REIMS_VGPU_WINDOW_FIXED_MODE=1` if `fixedDisplayMode` is `true`, the active runtime supports `display-fixed-mode`, and the QEMU command includes `-device reims-graphics-pci` (otherwise explicitly unsetting that variable), launches QEMU directly in a detached process group, and waits for the PID and main QMP greeting before reporting `fixedDisplayModeApplied`.

---

## 8. Building from Source, Panel Inlining & Packaging

### 1. Build Prerequisites & Sandboxed Panel Constraints

- **Required toolchain**: Windows x64, Go 1.26+, Node.js (required when editing panel assets or running panel unit tests), and a stock `reims-go` CLI supporting `pluginApi ^1.2.0`.
- **Sandboxed iframe & CSP invariants**:
  - Reims-Go renders plugin views inside an opaque-origin `sandbox="allow-scripts"` iframe (**without `allow-forms`**) under CSP `default-src 'self' 'unsafe-inline'`, blocking external `<link>` and `<script src>` tags. After editing `panel/styles.css` or `panel/app.js`, always run `node scripts/inline-panel.mjs` to inline styles and scripts into `panel/index.html`.
  - Never use `<button type="submit">` (or untyped `<button>` inside `<form>`) relying on form `submit` events—without `allow-forms`, Chromium/WebView2 silently blocks form submission; declare `type="button"` explicitly and bind `click`.
  - `reims-go plugin doctor` statically scans all packaged `.js`/`.mjs` files and rejects literal `eval(`, `new Function`, or `<script` substrings.
- **Clean staging whitelist**: Before running `plugin pack`, stage only runtime files (`plugin.json`, `LICENSE`, `README*.md`, `panel/`, and `bin/reims-goldengate.exe`) into a clean temporary directory so Go sources, `scripts/`, `tests/`, and `docs/` stay out of the distributed `.zip`. Note: `docs/` is not bundled in release `.zip` archives—when viewing `README*.md` from an unpacked release archive offline, browse the full `docs/` guides and reference manuals online in the [GitHub repository](https://github.com/reiasu2/reims-goldengate).

### 2. Build, Verify, Pack & Local Install Commands

**Run in Windows PowerShell from the plugin repo root** (when `reims-go` is on `PATH`, use `reims-go ...` directly; if `reims-go` is not on `PATH`, replace `reims-go` below with `& "C:\Path\To\Reims-Go\reims-go.exe"`; note PowerShell also requires `.\reims-go.exe` when running inside the Reims-Go installation directory):

```powershell
node scripts/inline-panel.mjs
node --test tests/panel.test.mjs

$env:CGO_ENABLED = "0"
go test ./...
go build -trimpath -o bin/reims-goldengate.exe ./cmd/reims-goldengate

$stage = Join-Path $env:TEMP "reims-goldengate-stage"
Remove-Item -Recurse -Force $stage -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force (Join-Path $stage "bin") | Out-Null
Copy-Item plugin.json, LICENSE, README*.md $stage
Copy-Item -Recurse panel $stage
Copy-Item bin/reims-goldengate.exe (Join-Path $stage "bin")

reims-go plugin doctor $stage
$version = (Get-Content -Raw -Encoding UTF8 -LiteralPath .\plugin.json | ConvertFrom-Json).version
$package = ".\reims.goldengate-$version.zip"
reims-go plugin pack --out $package $stage
```

Install the packaged archive into stock Reims-Go (note: when downloading from GitHub, always grab the built `reims.goldengate-<version>.zip` asset with a dot from **Releases** rather than `Source code (zip)` / `reims-goldengate-<version>.zip` from **Tags**, or use `reims-go plugin link .` during local development) and approve L3 native execution—**run in Windows PowerShell** (when `reims-go` is on `PATH`, use `reims-go ...` directly; if `reims-go` is not on `PATH`, `cd` to your Reims-Go installation directory and use `.\reims-go.exe ...` with the full `.zip` path, or invoke `& "C:\Path\To\Reims-Go\reims-go.exe" ...`):

```powershell
reims-go plugin install $package
reims-go plugin enable --approve-high-risk reims.goldengate
```

### 3. Marketplace Registry Example & License

- **Community registry template**: [`./registry-entry.example.json`](./registry-entry.example.json) provides the community `alpha` channel entry template (`"id": "reims.goldengate"`, `"repo": "reiasu2/reims-goldengate"`, `"trust": "community"`, `"channel": "alpha"`) for [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json`; the marketplace automatically tracks new GitHub Pre-releases.
- **Open-source license**: Licensed under the Apache License, Version 2.0. See [`../LICENSE`](../LICENSE) for the full text.
