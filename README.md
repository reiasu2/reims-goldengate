# Golden Gate (macOS 27) Plugin for Reims-Go

English | [简体中文](README.zh-CN.md)

> [!WARNING]
> **Experimental Alpha · Low Usability — for testing and tinkering only; not recommended for daily or production use.**
> - This plugin targets an experimental x86-64 hybrid macOS 27.2.1 Golden Gate (`26B131`) environment assembled with a Tahoe (`25G342`) donor. The guest OS itself has known experimental quirks (for example, missing SF Symbols glyphs in System Settings sidebar icons and general instability in some apps).
> - Building requires strict pinned versions, sufficient free space on Windows host workspace and target drives (given target disk size `diskSizeGiB`, separate `workDir` requires `diskSizeGiB + 72 GiB` [`152 GiB` at `80 GiB` CLI minimum/default; `200 GiB` at `128 GiB` panel default], separate `targetDir` requires `max(120, diskSizeGiB + 8) GiB` [`120 GiB` at `80 GiB`; `136 GiB` at `128 GiB`], and shared `workDir` + `targetDir` on the same volume requires `max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB` [`168 GiB` at `80 GiB`; `264 GiB` at `128 GiB`]; if `<pluginDataDir>/cache/` is on the same volume, add any not-yet-downloaded cache bytes; `workDir` defaults to `<pluginDataDir>` when empty, and the donor VM's own internal disk needs no resizing), and compatible `reims-vgpu` runtimes; upstream macOS or runtime changes may break compatibility without notice.

`reims.goldengate` (`0.1.0-alpha.6`) is a standalone community experimental Reims-Go L3 plugin ([`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)) for building, importing, tuning, and safely launching x86-64 macOS 27 Golden Gate virtual machines on Windows x64 (`windows-x64`). It ships a dual-entry native Windows executable (`bin/reims-goldengate.exe`, acting as both the Reims-Go JSON-RPC sidecar and a direct foreground CLI) and a sandboxed sidebar view (`panel/index.html`), defaults new VMs to `NVMe` storage (with one-click disk controller switching for stopped VMs on supporting runtimes and safe `~41.8 GiB` / `~44.9 GB`+ build-cache cleanup), supports automatic OpenCore backup self-healing, GPT EFI System Partition wrapping, and automatic Reims GPU kext syncing on launch, and installs directly into stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`) without waiting for any extra main-repository PRs.

## Scope and Experimental Boundaries

- **Pinned builds and space requirements**: This `alpha` plugin targets macOS `27.2.1` (build `26B131`) assembled via a macOS 26 Tahoe donor environment (`25G342`). Building requires a target virtual disk (`diskSizeGiB`) of at least `80 GiB` (`minDiskSizeGiB: 80`; CLI omits `diskSizeGiB` -> `80 GiB`, while the GUI panel defaults new builds to `128 GiB`; `workDir` defaults to `<pluginDataDir>` when left empty). Preflight space checks enforce exact per-volume formulas: **`diskSizeGiB + 72 GiB`** on a separate `workDir` volume (**`152 GiB`** for an `80 GiB` disk; **`200 GiB`** for the panel's default `128 GiB` disk), **`max(120, diskSizeGiB + 8) GiB`** on a separate `targetDir` volume (`minFreeSpaceGiB: 120`; **`120 GiB`** for an `80 GiB` disk; **`136 GiB`** for a `128 GiB` disk), and **`max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`** when `workDir` and `targetDir` share the same volume (**`168 GiB`** for an `80 GiB` disk; **`264 GiB`** for a `128 GiB` disk). If `<pluginDataDir>/cache/` resides on the same volume, any not-yet-downloaded cache bytes are added on top of that volume's requirement. All temporary build disks (`scratch.qcow2` and `target.qcow2`) reside on the Windows host `workDir` and are cleaned up automatically; the donor VM's own internal root disk (e.g. a `128 GiB` disk with `~50 GiB` free) **does not need to be resized**.
- **Standalone `pluginApi ^1.2.0` design (zero host PR dependency)**: Compatible out of the box with stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`). Runtime capability checks, input prechecks, native Windows file/directory dialogs (`pick-path`), `BuildManifest` inspection, Golden Gate manifests (`hao-patcher`, `hao-runtime`, `OpenCore`, `Lilu`, `CryptexFixup`, `VirtualSMC`, `blacktop/ipsw`, `HfsPlus` EFI, Tahoe `InstallAssistant`, Dortania `PatcherSupportPkg 2.0.5`, pinned standalone donor `CPython 3.14.10`, Restore IPSW and KDK handling, controlled open-source helper resealing, on-donor `26B131` kernel repair generation and fingerprint-keyed cache reuse, and signed/unsigned release manifest asset bridging), ephemeral `snapshot=on` donor VM session management (`donor-opencore.qcow2` + temporary `OVMF_VARS.fd` + dual marker-verified sparse disks), the loopback HTTP asset bridge, guest SSH assembly (with optional per-build `sshKeyPath`), OpenCore image generation, `.reims-go-custom-opencore.json` + `.reims-go-custom-opencore.backup.qcow2` registration, persistent operation records with stage timings, stopped-VM disk controller switching (`set-vm-disk-controller`), scoped cache cleanup (`clear-cache`), OpenCore backup self-healing (`repair-opencore`), and safe locked-VM startup (`launch-vm`) all live in this repository.
- **No bundled proprietary assets and local-only licensing boundaries**: The plugin archive contains no Apple images, KDKs, Apple kexts, `BootKernelExtensions.kc`, Rosetta/dyld caches, or proprietary keys; all Apple inputs and locally generated kernel repair caches remain exclusively on the user's machine and never enter distributed plugin packages. Restore IPSW can be supplied locally or downloaded into `<pluginDataDir>/cache/`; `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`) is downloaded directly from Dortania's official release into `<pluginDataDir>/cache/Universal-Binaries.dmg` under Dortania's package license; `IntelCommpage` (adapted from Apple XNU) is compiled locally on the donor while preserving its APSL notice (`APPLE_LICENSE`) in local cache provenance; and the Tahoe `25G342` donor KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`) is never downloaded automatically and must be supplied locally or pre-staged at `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`.
- **Execution model**: The manifest declares only `permissions: ["ui:slot"]` and communicates over standard `bridgeApi ^1.0.0` (`hello`, `events.subscribe`, `command.invoke`). Because `reims.goldengate` ships a native L3 executable (`bin/reims-goldengate.exe`), enabling it requires L3 native execution approval in Reims-Go, and the executable runs under the current Windows user account's OS permissions.

## Quick Start

Follow these four steps to build and boot a macOS 27 Golden Gate (`26B131`) VM from scratch (if you already have a built Golden Gate disk and EFI, jump directly to **Import Existing Disk** in the panel):

1. **Prepare a macOS 26 Tahoe (`25G342`) donor VM**:
   - Boot an x86-64 macOS 26 Tahoe (`25G342`) VM in Reims-Go with networking enabled and any installer media ejected (no manual Python installation and no donor root disk expansion required).
   - Install **Apple Xcode Command Line Tools**:
     ```sh
     xcode-select --install
     ```
   - Enable **System Settings -> General -> Sharing -> Remote Login (SSH)**, authorize your Windows SSH key (run `ssh-keygen -t ed25519` on Windows—press Enter for an empty passphrase or set a passphrase for `ssh-agent`—append `C:\Users\<user>\.ssh\id_ed25519.pub` to `~/.ssh/authorized_keys` on the donor, and run `chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys`), and configure passwordless `sudo`:
     ```sh
     echo "$USER ALL=(ALL) NOPASSWD: ALL" | sudo tee /etc/sudoers.d/goldengate && sudo chmod 440 /etc/sudoers.d/goldengate
     ```
   - Verify non-interactive SSH, `sudo -n true`, and CLT tools under that exact SSH user (`xcode-select -p && xcrun --find clang && xcrun --find llvm-objdump && command -v codesign && git --version`), then **shut down** the donor VM cleanly (`stopped`, not suspended).
2. **Prepare the Tahoe `25G342` KDK and check host disk space**:
   - Sign in to `developer.apple.com/download/all/` (a free Apple account works), search for `Kernel Debug Kit 26.7.3` (build `25G342`), and download **`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`** (`1.10 GiB`; the plugin never downloads KDKs automatically). Pick it in the panel (`kdkPath`) or place it at `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`.
   - Ensure your host drives meet the preflight space formulas (for target disk size `diskSizeGiB`, where the panel defaults to `128 GiB`, CLI omits `diskSizeGiB` -> `80 GiB`, and empty `workDir` defaults to `<pluginDataDir>`): separate `workDir` volume requires **`diskSizeGiB + 72 GiB`** (`152 GiB` at `80 GiB`; `200 GiB` at `128 GiB`), separate `targetDir` volume requires **`max(120, diskSizeGiB + 8) GiB`** (`120 GiB` at `80 GiB`; `136 GiB` at `128 GiB`), and shared `workDir` + `targetDir` on the same volume requires **`max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`** (`168 GiB` at `80 GiB`; `264 GiB` at `128 GiB`). If `<pluginDataDir>/cache/` is on the same volume, add any not-yet-downloaded cache volume.
3. **Start the build with default `NVMe` and a low-load resolution**:
   - Enable `reims.goldengate` in Reims-Go and open **Golden Gate (macOS 27)** in the sidebar (keep Reims-Go and the panel open until completion, or run `bin/reims-goldengate.exe build ...` in a foreground terminal).
   - Select the stopped Tahoe donor VM, your `25G342` KDK DMG, and `UniversalMac_27.2.1_26B131_Restore.ipsw` (pick a local file or enable **Download IPSW**).
   - Keep **Disk controller** set to **`nvme`** (default), choose **`1920x1080`** or **`1440x900`**, leave **Inject Reims GPU kexts** enabled (when your runtime provides prebuilt kexts), keep conservative RAM headroom on the host, and start the build.
4. **Launch safely and finish first-boot setup**:
   - Always boot the VM from the **Golden Gate (macOS 27)** panel (**Launch Safely**) or `reims-go plugin run reims.goldengate launch-vm name=<vm>` so Reims-Go does not overwrite the locked custom OpenCore image.
   - Complete Setup Assistant, give Spotlight / Photos / iCloud a few minutes to finish initial indexing on the desktop, and if UI animations feel heavy, enable **Reduce transparency** and **Reduce motion** in **System Settings -> Accessibility -> Display**. Once satisfied, you can safely reclaim cached build files (typically **~41.8 GiB / ~44.9 GB** or more when full caches are present, without touching your manual KDK) in the panel's **Cache & Temp Storage** card.

### Download Volume, Cold-Build Time & Build Stages

- **First-time automatic network downloads (~41.8 GiB / ~44.9 GB) vs. manual KDK (1.10 GiB)**: When `<pluginDataDir>/cache/` is empty, Default Build mode automatically downloads 4 large items over HTTP/HTTPS (supporting automatic `.part` HTTP `Range` resume and strict SHA-256 verification)—`UniversalMac_27.2.1_26B131_Restore.ipsw` (**23.84 GiB**, skipped when supplied locally via `ipswPath`), Tahoe `InstallAssistant.pkg` (**17.13 GiB**), Dortania `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`, **0.80 GiB**), and standalone donor `CPython 3.14.10` (**26 MiB**)—plus several small pinned open-source archives/tools, totaling roughly **41.8 GiB (~44.9 GB)**. Separately, you manually download the Tahoe `25G342` KDK (**1.10 GiB**) from Apple Developer (never auto-downloaded by the plugin).
- **First cold-build duration (~1.5–2 hours)**: With downloads cached on the host and no prior on-donor repair cache, an end-to-end cold build typically takes **1.5–2 hours** (measured at **~2 hours 11 minutes** / `7,859.5s` in verification; first-time download transfer time is additional). Repeat builds on the same unmodified donor reuse `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/` to skip bootstrap KC linking and kernel repair compilation.
- **What the four build stages do**:
  - `download`: Validates volume free-space budgets and local KDK/IPSW files, then downloads/resumes and SHA-256-verifies any missing cached assets on the Windows host.
  - `prepare`: Boots the stopped Tahoe donor in a headless read-only snapshot (`snapshot=on`) session with marker-verified `scratch.qcow2` (`/Volumes/GGScratch`) and `target.qcow2`, streams inputs over the loopback HTTP bridge, compiles/reseals whitelisted open-source helpers and (on cold builds) links the bootstrap `BootKernelExtensions.kc` and builds the 3 `26B131` kernel repair items, verifies all `14/14` frozen `make-on-mac` rows, and stages `stage-kit`.
  - `assemble`: Partitions and formats `target.qcow2` (GPT ESP + APFS System/Data/Preboot/Recovery/VM volume group), copies the System volume and Data template, configures APFS firmlinks, links target `BootKernelExtensions.kc` and `SystemKernelExtensions.kc`, assembles and seals OS/App Cryptexes, repairs permissions, creates the System snapshot, runs post-patches and `finalBinder` KC binding, and verifies `IntelCommpage` / EFI kext signatures (`50% -> 75%`, reporting live substeps and stage timings).
  - `upload`: Transfers back and validates EFI archive content integrity (alongside kext signature checks inside the archive), shuts down the ephemeral donor session and deletes `scratch.qcow2`, commits verified on-donor repair caches, registers the locked Golden Gate VM in Reims-Go (applying `diskController`, locked OpenCore backup protection, and optional Reims GPU kext injection), and cleans up temporary workspace files (`complete`, `100%`).

## Performance & Lag Mitigation

- **Disk controller (`NVMe` default, experimental `VirtIO`, one-click upgrade for older VMs)**:
  - New builds and imports in `0.1.0-alpha.6` explicitly request **`nvme`** (`diskController=nvme`) by default—whereas earlier plugin versions (`alpha.4` / `alpha.5`) did not pass `--disk-controller` and left controller selection to `reims-ctl`'s own default (such as legacy SATA `ahci`). Experimental **`virtio`** (`diskController=virtio`, using a dedicated QEMU I/O thread when supported by the runtime and guest) and compatibility fallback **`ahci`** (`diskController=ahci`) are also selectable. By contrast, if an older `reims-vgpu` runtime's `reims-ctl` does not support `--disk-controller`, that runtime **cannot** switch controllers and keeps the actual controller created by the runtime itself (reporting that effective `diskController` and recording `result.diskControllerFallback` when it differs from the requested mode; update the `reims-vgpu` runtime to enable controller switching).
  - **Existing `alpha.4` / `alpha.5` VMs on a supporting runtime need no rebuild**: Shut down the VM cleanly (`stopped`, not running or suspended, with no active QEMU PID) and switch its disk controller directly in the panel's **Installed Locked Custom OpenCore VMs** card (**Switch**), or run `reims-go plugin run reims.goldengate set-vm-disk-controller name=<vm> diskController=nvme`.
- **Display resolution & macOS 27 Liquid Glass**:
  - Start with **`1920x1080`** (recommended default) or **`1440x900`** (low-load preset). High resolutions (`2560x1440` / `3840x2160`) multiply composite pixel area and combine with macOS 27 **Liquid Glass** real-time backdrop blur and large texture copies to heavily tax the vGPU.
  - If dragging windows or opening menus stutters, open **System Settings -> Accessibility -> Display** inside macOS and enable **Reduce transparency** and **Reduce motion**. Also confirm `reims-vgpu` (`ReimsGraphics`) is active rather than `vmware-svga` software fallback and that QEMU selected your intended host Vulkan GPU.
- **First-boot background indexing**:
  - Immediately after entering the desktop for the first time, **Spotlight** indexing, **Photos** library analysis, and **iCloud** sync compete heavily for vCPU time and initial sparse `qcow2` / APFS writes. Wait several minutes for background CPU and disk I/O to settle before judging desktop responsiveness (removing the desktop Photos widget or deferring cloud sync during initial setup also helps).
- **Host RAM headroom & Reims runtime updates**:
  - Allocate VM memory conservatively against **currently available** host RAM (`host.availableRAMGB`) rather than total installed RAM alone so host paging never starves QEMU's vGPU and I/O threads (especially alongside heavy host apps or other VMs).
  - Keep your Reims-Go `reims-vgpu` runtime updated to pick up newer QEMU WHPX doorbell, MMIO fast-path, and Windows AIO / IOThread improvements (and automatic Reims GPU kext updates on `launch-vm`).
- **Reclaim ~41.8 GiB (~44.9 GB) or more of build caches safely (`clear-cache`)**:
  - Once your Golden Gate VM is built and verified (and no `build` or `import` operation is active), use the **Cache & Temp Storage** card in the sidebar panel—or invoke `clear-cache` (`scopes=downloads,partial` or `scopes=all`)—to inspect and remove automatic network downloads (`downloads`), interrupted `.part` files (`partial`), on-donor generated repair caches (`generated`), and leftover `goldengate-*` temporary build directories (`staleWorkspaces`). `clear-cache` acts strictly inside `<pluginDataDir>`: `downloads` deletes **only** auto-downloaded manifest files and **never** removes your manually downloaded KDK (neither an external `kdkPath` DMG nor a manual `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` placed inside `<pluginDataDir>/cache/`), and cleanup never touches registered VM directories, manual `cache/source-inputs/`, or external user-selected files. Actual reclaimable space follows live measurements in **Cache & Temp Storage** (`cacheSummary`)—typically **~41.8 GiB (~44.9 GB) or more** when full caches are present.

## Prerequisites

### Host and Client

- Windows x64 (`windows-x64`).
- Stock `Reims-Go` supporting `pluginApi ^1.2.0`, `uiApi ^2.1.0`, and `bridgeApi ^1.0.0` (no extra main-repository PR required), with built-in macOS support configured and an active `reims-vgpu` runtime supporting `reims-ctl create --opencore` and `reims-graphics-pci` (plus `reims-vgpu-compile` and prebuilt Reims GPU kexts if Reims GPU kext injection is enabled).
- Local Windows `OpenSSH` client (`ssh`, used in `BatchMode` when assembling through a donor VM) and `git` (used in Default Build mode to stage pinned offline Git source bundles) available on `PATH`.
- Target virtual disk size (`diskSizeGiB`) of `80 GiB` or larger (CLI omits `diskSizeGiB` -> `80 GiB`; panel defaults new builds to `128 GiB`; empty `workDir` defaults to `<pluginDataDir>`), with host free space meeting the exact per-volume preflight formulas: **`diskSizeGiB + 72 GiB`** on a separate `workDir` volume (`152 GiB` for an `80 GiB` disk; `200 GiB` for a `128 GiB` disk), **`max(120, diskSizeGiB + 8) GiB`** on a separate `targetDir` volume (`120 GiB` for an `80 GiB` disk; `136 GiB` for a `128 GiB` disk), or **`max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`** when `workDir` and `targetDir` share the same volume (`168 GiB` for an `80 GiB` disk; `264 GiB` for a `128 GiB` disk). If `<pluginDataDir>/cache/` resides on the same volume, any not-yet-downloaded cache volume must also be available on that volume (volumes on separate drives are checked independently).

### Donor VM (Required for Build from Donor Only)

Importing an existing Golden Gate disk does not require a donor VM. To assemble a new image from a donor VM, prepare an x86-64 macOS 26 Tahoe VM (build `25G342`) that meets all of the following conditions:

1. **Apple Xcode Command Line Tools (no manual Python 3.14 install required)**: Install matching **Apple Xcode Command Line Tools** (`xcode-select --install`, providing `clang`, `clang++`, `ld`, `llvm-objdump`, the `macosx` SDK, `codesign`, and `git`), ensuring the CLT tools resolve on the non-interactive SSH `PATH`. You do **not** need to install Python 3.14 manually on the donor: during the build, the plugin automatically downloads, SHA-256-verifies, and bridges a pinned standalone **CPython 3.14.10** runtime (`cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz`, SHA-256 `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03`), unpacking and executing it directly on the temporary scratch disk (`/Volumes/GGScratch`) without relying on the donor's `PATH`.
2. **Unattended SSH and passwordless `sudo`**: Enable **Remote Login (SSH)** in macOS and configure passwordless `sudo` (`sudo -n true`) for the SSH account so non-interactive `BatchMode` scripts can run over the host-assigned loopback port. You can set a default per-VM `ssh_user` in the plugin settings or pass `sshUser` (and an optional local private key file `sshKeyPath`; leaving `sshKeyPath` empty uses OpenSSH's default keys/`ssh-agent`) per build. Before shutting down the donor, run the following toolchain precheck over that **exact non-interactive SSH account**:
   ```sh
   xcode-select -p && xcrun --find clang && xcrun --find clang++ && xcrun --find ld && xcrun --find llvm-objdump && xcrun --sdk macosx --show-sdk-path && command -v codesign && git --version
   ```
   Also confirm `sudo -n true` succeeds without a password prompt over the same non-interactive SSH session (for example, `ssh -o BatchMode=yes <ssh_user>@<donor_host> 'sudo -n true && ...'`, adding `-i <sshKeyPath> -o IdentitiesOnly=yes` when using an explicit key).
3. **No donor root disk expansion needed**: The donor VM's own internal root disk (for example, a `128 GiB` disk with `~50 GiB` free) only bears normal macOS boot overhead and **does not need to be resized**; all build scratch and target disk storage is attached via temporary sparse disks on the Windows host `workDir`.
4. **Clean boot media and network**: Installer media is ejected and the VM network adapter is enabled.
5. **Powered off cleanly**: Shut down the donor VM normally so its state is `stopped`, with no suspended state and no locked custom OpenCore image.

**Recommended Build Preparation Order**:
1. Boot the Tahoe `25G342` donor VM, install **Xcode Command Line Tools** (`xcode-select --install`), and enable Remote Login (SSH) and passwordless `sudo` (no manual Python installation or donor disk expansion required).
2. Run the non-interactive SSH precheck command above (plus `sudo -n true`) using the **actual SSH account** (and optional SSH private key) configured for the build.
3. Shut down the donor VM cleanly (`stopped`).
4. Choose a Windows host working directory (`workDir`) and target directory (`targetDir`) with sufficient free space, then select the stopped donor VM (plus optional `sshUser` / `sshKeyPath`), Tahoe `25G342` KDK, and `26B131` Restore IPSW (local file or **Download IPSW**).
5. Start the build and keep the **Golden Gate (macOS 27)** panel open until completion, or run `reims-goldengate.exe` in the foreground CLI. The first on-donor build takes longer while downloading standalone `CPython 3.14.10` and `PatcherSupportPkg 2.0.5` and building the open-source helpers and kernel repairs on the temporary scratch volume; subsequent builds on the same donor reuse the cached kernel repair set automatically.

### Donor Session Isolation, Dual Sparse Disks & Ephemeral OpenCore

- **Dual temporary sparse disks & Windows host `workDir` (`scratch.qcow2` + `target.qcow2`)**:
  - For each build session, the plugin creates two fresh sparse disks on separate empty ICH9 AHCI SATA ports (`REIMS-SCRATCH` and `REIMS-TARGET`): a temporary scratch disk `scratch.qcow2` (`260 GiB` virtual capacity, formatted and mounted strictly at `/Volumes/GGScratch`) and the new target disk `target.qcow2` (`diskSizeGiB`, `>= 80 GiB`).
  - Before starting QEMU, the host stamps each fresh image at a fixed aligned sector offset with a role-specific header and a unique 256-bit per-session random token (verified against QMP block nodes). Inside the guest, the plugin scans internal whole physical disks (`disk[0-9]+`) **read-only**, verifies exact byte-for-byte marker matches for both roles, and explicitly excludes every APFS physical store backing the booted donor System and Data volumes before formatting `scratch.qcow2` or partitioning `target.qcow2` (aborting immediately with `GG_DISK_IDENTITY` and zero writes on any mismatch, duplicate, or ambiguity).
  - Because standalone CPython, `$work`, `$cache`, `$TOP`, `TMPDIR`, nested APFS staging images, and stage-kit assembly all reside on `/Volumes/GGScratch`, the donor VM's own internal root disk (such as a `128 GiB` disk with `~50 GiB` free) **never needs expansion**. All temporary disk allocation occurs in the Windows host `workDir` and is unmounted and deleted automatically when the build finishes, fails, or is canceled.
- **One-shot headless snapshot OpenCore (`donor-opencore.qcow2` & `OVMF_VARS.fd` — donor disk untouched)**:
  - Assembling a macOS 27 System/Data volume group on a Tahoe donor requires running the APFS firmlink helper `fl`, whose restricted entitlement is rejected by `amfid` under default macOS SIP/AMFI settings.
  - To enable `fl` safely and transparently, the plugin extracts and validates the donor's EFI read-only and generates a temporary GPT-wrapped `donor-opencore.qcow2` plus a temporary `OVMF_VARS.fd` **exclusively inside the ephemeral session directory** for a **one-shot headless read-only snapshot (`snapshot=on`)** QEMU boot, injecting `csr-active-config=03080000` and `amfi_get_out_of_my_way=1` **only** into that temporary session's NVRAM (`Delete` + `Add` under `7C436110-AB2A-4BBB-A880-FE41995C9F82`, while preserving the donor's existing boot-args, ACPI, SMBIOS, network, and Kernel/Add entries).
  - The donor's original system disk runs strictly with `snapshot=on`, firmware code is mounted read-only, and when the build completes, fails, or is canceled, the temporary QEMU process is terminated and `donor-opencore.qcow2`, temporary `OVMF_VARS.fd`, and `scratch.qcow2` are completely destroyed—**the donor's original system disk, original `opencore.qcow2`, original `OVMF_VARS.fd`, VM registration, and original SIP/AMFI configuration are never modified**.

### Inputs by Mode (Default Build vs Release Manifest vs Import)

| Mode | Kernel Repairs & `PatcherSupportPkg 2.0.5` | Tahoe `25G342` KDK | Donor VM (`25G342`) & `26B131` IPSW | Additional Mode-Specific Inputs |
| :--- | :--- | :--- | :--- | :--- |
| **Build from Donor (Default mode, no manifest)** | **Automatic — no manual `cache/source-inputs/` required.** Downloads `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`) from Dortania into `<pluginDataDir>/cache/Universal-Binaries.dmg` (reusing verified legacy `cache/source-inputs/Universal-Binaries.dmg` first), compiles and verifies same-source open-source helpers in the temporary build tree, builds the 3 kernel repair artifacts on the Tahoe `25G342` donor from public `hao-patcher` sources, and atomically caches the 3 repair items at `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/` (reuse priority: verified manual `r44` > matching local generated cache > on-donor generation) | **Required** (explicit `kdkPath` or `cachedKDKPresent == true`) | **Required** (stopped `25G342` donor VM with CLT + passwordless SSH/`sudo`, optional `sshKeyPath`, plus local/cached IPSW or `downloadIPSW=true`; donor root disk needs no resizing) | None (pinned public archives, standalone `CPython 3.14.10`, and Tahoe `InstallAssistant.pkg` download into `<pluginDataDir>/cache/` automatically; cold-build download volume exceeds the IPSW alone) |
| **Build from Donor (Release Manifest mode)** | **Follows manifest contract** (`cache/source-inputs/` and `generated-source-inputs/` are skipped; if `downloads` declares `row == "psp_2.0.5"`, that local file must be placed beside the manifest) | **Required** (explicit `kdkPath` or `cachedKDKPresent == true`) | **Required** (stopped donor VM, optional `sshKeyPath`, + local/cached IPSW or `downloadIPSW=true`) | `generic-26B131` manifest (`releaseManifestPath`) + SSH signature (`releaseSigPath`) or explicit `allowUnsignedRelease=true`, plus referenced local regular files beside the manifest |
| **Import Existing Disk** | **Not required** (no `source-inputs`, generated cache, or PSP needed) | **Not required** (skipped) | **Not required** (`ipswPath` is optional for build verification) | Existing Golden Gate disk (`diskPath`) + either `openCorePath` (with companion `ovmfDir` / `OVMF_CODE.fd` & `OVMF_VARS.fd`) or `efiDir` |

#### 1. Tahoe Donor KDK (Build Modes Only, Local Only)

- Provide `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (macOS 26.7.3 build `25G342`, SHA-256 `219f27c7e039b6ab3426496e0d5852d55a31d00b3d3984d855cba04377c5dba0`, downloadable from Apple Developer Downloads).
- The plugin never downloads KDKs automatically. Either pass `kdkPath=...` (or pick a local DMG in the panel—an explicit `kdkPath` always takes precedence) or pre-stage the regular file at:
  `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`

#### 2. Target Restore IPSW (Build Modes; Optional on Import)

- Supply `UniversalMac_27.2.1_26B131_Restore.ipsw` (SHA-256 `233e85a09887579d47d0b195e7db72be7f204261059c6946f719acf6b300814f`) via `ipswPath=...`, pre-stage it at `<pluginDataDir>/cache/UniversalMac_27.2.1_26B131_Restore.ipsw`, or enable **Download IPSW** (`downloadIPSW=true` in Build mode).

#### 3. Default Build Mode (Automatic PSP & CPython Acquisition, Controlled Helper Resealing, On-Donor Generation & Cache Reuse)

When `releaseManifestPath` is omitted, **you no longer need to manually assemble `<pluginDataDir>/cache/source-inputs/` or pre-install Python on the donor**—an empty plugin cache directory works out of the box:

- **Automatic standalone `CPython 3.14.10` acquisition for donor assembly**:
  - Downloads and verifies `cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz` (`27,186,538` bytes, SHA-256 `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03`) into `<pluginDataDir>/cache/`, bridges it to the donor over the authenticated loopback route, unpacks it inside `/Volumes/GGScratch`, and invokes `python/bin/python3.14 -I -B` directly after verifying exact `3.14.10` (`x86_64`) identity.
- **Automatic Dortania `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`) acquisition**:
  - Official URL: `https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg`
  - Required SHA-256: `1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3` (`853,972,480` bytes)
  - Canonical cache path: `<pluginDataDir>/cache/Universal-Binaries.dmg`
  - Resolution order: checks legacy `<pluginDataDir>/cache/source-inputs/Universal-Binaries.dmg` first (if size and SHA-256 match, atomically copies it to `<pluginDataDir>/cache/Universal-Binaries.dmg` while leaving `cache/source-inputs/` untouched) -> otherwise verifies `<pluginDataDir>/cache/Universal-Binaries.dmg` -> if missing or invalid, downloads directly from Dortania with `.part` resume support and strict size/SHA-256 verification.
- **Frozen external locks & controlled resealing of same-source open-source helpers**:
  - All external download locks—official `hao-patcher` (`c2115965f3933a8ec0b4775d4beaac52564188ae98b1251dac571776b6e88e64`, `SOURCE_COMMIT=dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`), `hao-runtime` (`d5b3f8dddb30cb289810624240411ae6d6a28448ed3597404fb92edfaacfbdc2` plus pinned `codeid` commit `33a0a0404d3f5c3008c79e295026ea99bee563eb`), Restore IPSW, Tahoe KDK, Tahoe `InstallAssistant.pkg`, Dortania `PatcherSupportPkg 2.0.5`, OpenCore, kexts (`Lilu`, `CryptexFixup`, `VirtualSMC`, `HfsPlus` EFI), `blacktop/ipsw`, target and donor CPython archives, and PyPI wheels—along with the deterministic source archive `common/oclp_source` (`ff509df01f179a2d4281372115d6e637a11fa76e2fb7cdb1c643b30f9fc91e08`) remain **strictly frozen**.
  - Because local donor CLT SDK builds produce compiler/SDK-specific Mach-O output, Default Build mode allows controlled lock-row resealing **solely inside the temporary `/Volumes/GGScratch` build tree** for a strict whitelist of **7 same-source compiled open-source helper rows** (`common/ripatch`, `golden/26B131/display_state_shim`, `golden/26B131/corewifi_compat`, `golden/26B131/windowserver_filter_shim`, `25G342/corespotlight_compat_shim`, `common/codeid_carrier`, and `common/fl`) and **3 on-donor kernel repair rows** (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`). Each compiled artifact must pass file-type, Mach-O architecture/slice, exported-symbol or static-archive object, ad-hoc `codesign --verify --strict --all-architectures`, and functional capability checks (including a live private-APFS `set`/`get` firmlink probe for `common/fl`) before updating its row digest via `pipeline/lock.py` and persisting per-tool build provenance on the host (never mutating host download locks or signed Release Manifests; any non-whitelisted lock mismatch aborts the build and discards the temporary tree).
- **On-donor `26B131` kernel repair generation & atomic `<fingerprint>` caching**:
  - On a cold build, the plugin links an offline bootstrap `BootKernelExtensions.kc` on the Tahoe `25G342` donor from verified Apple inputs (`26B131` IPSW, `25G342` KDK, and the donor system volume's `System/Library/Extensions`) and compiles and cross-verifies the three kernel repair artifacts (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`) directly from pinned public `hao-patcher` sources (`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`).
  - Once verified (and after the target VM's final `BootKernelExtensions.kc` binding and EFI archive content / kext signature checks succeed), the host atomically commits the complete set (`provenance.json`, `kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`) to `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/`, where `<fingerprint>` is a deterministic 64-character lowercase SHA-256 over the pinned host + donor system/toolchain identity.
- **Whole-set reuse priority (files are never mixed across sets)**:
  1. **Verified manual original `r44` set** in `<pluginDataDir>/cache/source-inputs/` (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`, `Universal-Binaries.dmg`; read-only—if incomplete or invalid, the reason is recorded and resolution falls through to the next candidate).
  2. **Matching local generated cache set** in `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/` (skips bootstrap KC linking and repair compilation on repeat builds with the same donor; final target disk assembly, target KC binding, kext signing, and EFI verification still run on every build).
  3. **Fresh on-donor generation** on the Tahoe `25G342` donor.

> [!NOTE]
> **Why `lythka/hao-assets` Is Never Accessed & Licensing Boundaries**
> - **Zero `lythka/hao-assets` dependency**: Upstream `lythka/hao-assets` release attachments currently return HTTP `404`. Default Build mode bypasses `lythka/hao-assets` completely by building and cross-verifying the three kernel repair artifacts directly on your Tahoe `25G342` donor from public `hao-patcher` source code and local Apple inputs.
> - **Licensing and local-only cache rules**: The plugin remains Apache-2.0 (`hao-patcher` / `hao-runtime` original scripts under MIT, alongside notices for OpenCore, Lilu, CryptexFixup, VirtualSMC, and MacKernelSDK). `IntelCommpage` is adapted from Apple XNU and retains its APSL notice (`APPLE_LICENSE` / `tools/kernel-fixes/NOTICE.md`) in local cache provenance; `PatcherSupportPkg 2.0.5` is downloaded directly from Dortania's official release into your local `<pluginDataDir>/cache/` under Dortania's own package license. Apple inputs (IPSW, KDK, Apple kexts, `BootKernelExtensions.kc`, Rosetta/dyld caches) and locally generated repair caches stay strictly on the user's machine and are never bundled into distributed plugin archives.

#### 4. Release Manifest Mode (Custom / Offline Release Bridging)

- Pass a `generic-26B131` release manifest (`releaseManifestPath=...`) matching the pinned `hao-patcher` commit (`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`).
- **Signature verification**: SSH signature verification (`releaseSigPath=...`) is required by default; unsigned manifests are rejected unless `allowUnsignedRelease=true` is explicitly specified.
- **Local release asset bridging**: Regular files declared by `downloads[].name`, `assets[].file`, and `bundle.file` that are placed directly in the **same directory beside the manifest** are bridged automatically to the donor guest (`--assets-from`) with size/SHA-256 verification.
  - Asset names must be plain single-segment regular filenames in the manifest directory (no subdirectories, path separators, `.` / `..`, drive/UNC prefixes, Windows reserved device names, symlinks/reparse points, or case-only filename collisions).
  - If the manifest declares a `downloads` entry with `row == "psp_2.0.5"`, that local file (such as `Universal-Binaries.dmg`) must still be placed beside the manifest matching the entry's `name`, `size`, and `sha256` contract (the plugin does not implicitly substitute or auto-download PSP for custom release manifests; if omitted from `downloads`, no extra PSP file is required).

#### 5. Read-Only Precheck Fields in `status`

`status` performs fast, non-destructive prechecks (never creating `source-inputs` or `generated-source-inputs` directories, starting a donor VM, unpacking archives, starting network downloads, or repeatedly re-hashing the 854 MB PSP DMG; actual opened files are always verified at build time). The original **5** fields are preserved unchanged in types, check order, and empty-value semantics for backward compatibility with existing callers, and **2** read-only fields (`sourceInputsMode`, `cachedPSPReady`) are added in `0.1.0-alpha.4`:

| Field | Type | Description |
| :--- | :--- | :--- |
| `sourceInputsDir` | `string` | Resolved `<pluginDataDir>/cache/source-inputs` path (empty when `pluginDataDir` is unavailable). Preserved for compatibility; describes only the legacy manual directory. |
| `sourceInputsMissing` | `string[]` | Missing (or non-regular) filenames in legacy `<pluginDataDir>/cache/source-inputs` in fixed order (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`, `Universal-Binaries.dmg`); `[]` when all 4 regular files exist there (does not represent overall build readiness or canonical PSP cache). |
| `sourceInputsError` | `string` | Filesystem/permission diagnostic or missing-`pluginDataDir` message for legacy `source-inputs` inspection (`""` when clean; KDK checks never pollute `sourceInputsError`). |
| `cachedKDKPresent` | `bool` | `true` strictly when `cachedKDKPath` exists as a regular file (SHA-256 is verified at build time). |
| `cachedKDKPath` | `string` | Expected `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` path (empty when `pluginDataDir` is unavailable). |
| `sourceInputsMode` | `string` | `"manual-r44"` (verified complete manual `r44` set in `cache/source-inputs/`), `"generated-candidate"` (at least one complete local generated set exists under `cache/generated-source-inputs/`; exact donor fingerprint match is confirmed at build time), `"on-donor"` (no verified reusable set locally; build generates repair inputs on the Tahoe donor or verifies unconfirmed legacy files at build time), or `"unknown"` (`pluginDataDir` unavailable or inspection incomplete). |
| `cachedPSPReady` | `bool` | `true` when `Universal-Binaries.dmg` (`PatcherSupportPkg 2.0.5`) at canonical `<pluginDataDir>/cache/Universal-Binaries.dmg` or legacy `<pluginDataDir>/cache/source-inputs/Universal-Binaries.dmg` has valid local size/SHA-256 verification evidence (`false` when unconfirmed or absent; does not modify `sourceInputsMissing`). |

In `0.1.0-alpha.6`, `status` also includes additive read-only summaries for the panel: `host.availableRAMGB` (currently available physical RAM in GiB on Windows, `0` when unavailable), `spaceBudget` (`80 GiB`-baseline `workSeparateOverheadGiB: 72`, `workSameVolumeOverheadGiB: 88`, `defaultWorkSeparateGiB: 152`, `defaultWorkSameVolumeGiB: 168`, `targetMinFreeGiB: 120`, and `cacheMissingBytes`; for any `diskSizeGiB`, preflight enforces `diskSizeGiB + 72 GiB` separate work, `max(120, diskSizeGiB + 8) GiB` separate target, and `max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB` shared work+target), `cacheSummary` (`cacheDir`, `workDir`, `totalBytes`, `activeOperation`, and per-scope `downloads` / `partial` / `generated` / `staleWorkspaces` buckets), and per-VM hardware metadata on `lockedVMs[]` (`diskController`, `cpus`, `memory`, `resolution`, `gpu`, `graphics`).

## Usage

Install the plugin and approve community L3 execution in the Reims-Go **Plugins** page (or via `reims-go plugin enable --approve-high-risk reims.goldengate`).

### Usage Notes

1. **Start locked VMs from the plugin panel or `launch-vm`**: Until generic locked-OpenCore protection is merged into the `Reims-Go` main repository, starting a locked Golden Gate VM directly from the main Reims-Go VM list (or via `reims-go vm start`) triggers standard startup preparation and overwrites the custom OpenCore image. Always start locked VMs from the **Golden Gate (macOS 27)** plugin panel or with `reims-go plugin run reims.goldengate launch-vm name=<vm>`.
2. **Use the GUI Panel or Direct Foreground CLI for long-running `build` and `import` tasks**:
   - On public `Reims-Go` (`95236d6`), `reims-go plugin run` creates an isolated one-shot sidecar with a **30-second per-command timeout** and terminates its Windows Job Object as soon as the CLI command returns. Calling `reims-go plugin run reims.goldengate build ...` or `import ...` with default async settings only returns an acceptance receipt (`status: "running"`) and **immediately interrupts** the task (`status: "interrupted"`, `error: "sidecar shutdown"`) on CLI exit—it **cannot** continue in the background or be taken over in the GUI panel.
   - Run long-running `build` and `import` operations through one of the two supported entry points:
     1. **Reims-Go GUI Sidebar Panel**: Keep `Reims-Go` and the **Golden Gate (macOS 27)** sidebar panel open until the task finishes (its ~2.5-second `operation-status` polling keeps the host sidecar alive past Reims-Go's 5-minute idle sidecar reclamation).
     2. **Direct Foreground CLI (`bin/reims-goldengate.exe`)**: Run the plugin binary directly in PowerShell / Windows Terminal—it executes in the foreground with no 30-second host timeout and no one-shot sidecar teardown.

### Desktop Sidebar Panel

Enabling the plugin adds **Golden Gate (macOS 27)** to the Reims-Go sidebar. On open, `status` queries host runtime compatibility, input prechecks (`sourceInputs*`, `cachedKDK*`, `cachedPSPReady`), `spaceBudget`, `cacheSummary`, prebuilt GPU kext readiness, hardware limits (including `host.availableRAMGB`), stopped donor VMs (`donors`), registered locked Golden Gate VMs (`lockedVMs`), and any `activeOperation` owned by the current GUI sidecar.

- **Build from Donor**:
  - In default mode (no release manifest selected), an empty `cache/source-inputs/` directory **no longer blocks submission**. The inline notice reflects `sourceInputsMode`, `cachedPSPReady`, and `spaceBudget`: green when a verified manual `r44` set is ready (`manual-r44`), ready-to-verify when a local generated cache candidate exists (`generated-candidate`), or informational on a first/cold build (`on-donor` / `unknown`, outlining the `diskSizeGiB`-scaled volume space budgets—such as `200 GiB` separate work / `136 GiB` separate target / `264 GiB` shared for the panel's default `128 GiB` disk, or `152 GiB` / `120 GiB` / `168 GiB` at `80 GiB`—alongside the `~41.8 GiB` (`~44.9 GB`) first-time automatic download volume and ~1.5–2 hour cold-build expectation, reminding you to install Xcode Command Line Tools, configure unattended SSH / passwordless `sudo`, and shut down the donor, and offering **Refresh** plus expandable legacy directory diagnostics). Selecting a release manifest or switching to **Import Existing Disk** hides the default notice while enforcing each mode's own inputs.
  - Select a stopped Tahoe donor VM, optional SSH username override (`sshUser`), and optional **Local SSH Private Key Path** (`sshKeyPath`, e.g. `C:\Users\<user>\.ssh\id_ed25519`, selectable via `pick-path`—leave empty to use Windows OpenSSH's default keys/`ssh-agent`; validated via local regular-file metadata only, passed as `-i <path> -o IdentitiesOnly=yes`, and never read into memory, logged, or persisted to disk); choose **Download IPSW** or pick (`pick-path`) and inspect (`inspect-ipsw`) a local `27.2.1` (`26B131`) Restore IPSW; pick a local Tahoe `25G342` KDK DMG (or rely on `cachedKDKPath` when `cachedKDKPresent` is `true`); and optionally pick a signed (or explicitly unsigned) release manifest.
  - Configure the VM name (`1–64` characters, default `macos-goldengate`, distinct from the donor VM), optional `targetDir` (defaults to `<dataRoot>/vms/<name>`) and `workDir` (defaults to `<pluginDataDir>` when left empty), target disk size (`>= 80 GiB`, panel default `128 GiB`), **Disk Controller** (`nvme` recommended default, `virtio` experimental, or `ahci` compatibility fallback), CPU count and memory (conservatively bounded against `host.availableRAMGB`), resolution (`1920x1080` default or `1440x900` low-load preset), GPU (`auto` or physical GPU), Reims GPU kext injection, and optional immediate startup (`start`).
  - `build` returns an `operationId` immediately (`< 100ms`); the panel polls `operation-status` across `download -> prepare -> assemble -> upload -> complete`, showing live `substep` progress, `elapsedSeconds`, completed stage `timings`, a **Copy Diagnostics** button, cooperative cancellation (**Cancel**), and on completion the effective hardware/controller summary plus first-boot lag-mitigation tips.
- **Import Existing Disk**:
  - Pick an existing Golden Gate system disk (`qcow2`, `img`, `vmdk`, or `raw`), plus either a custom OpenCore image (`qcow2`, `img`, or `raw`, paired with companion OVMF files / `ovmfDir`) or an `EFI` directory tree (`efiDir`), select **Disk Controller** (`nvme` default, `virtio`, or `ahci`), and optionally pick a Restore IPSW (`ipswPath`) for version verification.
  - Reims GPU kext injection defaults to off in import mode and requires an `EFI` directory tree plus prebuilt runtime kexts when enabled.
  - Once VM registration succeeds, registration is committed: if optional first boot fails (`result.startError`), the operation still finishes as `done` ("registered, start failed")—do **not** import again; start the registered VM via **Launch Safely** (`launch-vm`).
- **Installed Locked Custom OpenCore VMs**:
  - Registered Golden Gate VMs appear in the panel's **Installed Locked Custom OpenCore VMs** card (displaying per-VM `diskController`, `cpus`, `memory`, `resolution`, `graphics`, `backupReady`, and `opencoreTampered` badges) and result view. **Launch Safely** invokes `launch-vm` directly (automatically restoring `.reims-go-custom-opencore.backup.qcow2` if `opencore.qcow2` was overwritten or deleted); when cleanly `stopped` (not running or suspended), VMs also provide one-click **Disk controller** switching (**Switch**, invoking `set-vm-disk-controller` between `nvme`, `virtio`, and `ahci` on supporting runtimes without rebuilding) and a **Repair Boot** action (`repair-opencore`) to restore or re-establish backup protection.
- **Cache & Temp Storage**:
  - Displays `cacheSummary` total usage, paths, and per-scope breakdowns (`downloads`, `partial`, `generated`, `staleWorkspaces`) with confirmation-guarded cleanup buttons (`clear-cache`, disabled while an operation is active) acting strictly inside `<pluginDataDir>`—never touching VM directories, manual KDKs (external or under `cache/`), manual `cache/source-inputs/`, or external user-selected files.

### CLI Reference

`bin/reims-goldengate.exe` supports two execution modes from the same binary:

- **No arguments (`reims-goldengate.exe`)**: Enters framed JSON-RPC sidecar mode on `stdin`/`stdout` for `Reims-Go`.
- **With arguments (`reims-goldengate.exe [--data-dir <pluginDataDir>] <command> [key=value ...]`)**: Runs `Workflow.Invoke` directly in the foreground terminal without requiring a host sidecar manager, reverse bridge, or 30-second command timeout.

All file paths, directory paths, and VM names are passed as plain `key=value` arguments split on the first `=` (preserving spaces, drive letters, backslashes, and extra `=` characters inside values—quote the entire `'key=value with spaces'` argument in PowerShell). Duplicate keys, missing flag values, and unknown switches are rejected (`--help` prints usage and exits `0`).

#### 1. Direct Foreground CLI (`reims-goldengate.exe` — Recommended for `build` and `import`)

Replace the example Reims-Go data root (`$root`), donor VM name (`Tahoe`), SSH user (`admin`), optional local SSH private key path (`sshKeyPath`; omit to use OpenSSH default keys/`ssh-agent`, and private key contents are never read into logs or persisted to disk), local KDK/disk/EFI paths, and `operationId` values below with your own paths and identifiers. Follow-up `operation-status` queries must use the same `--data-dir` (`<pluginDataDir>`):

```powershell
$root = 'E:\Data\Reims-Go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.6\bin\reims-goldengate.exe'
& $gg --data-dir $dir status
& $gg --data-dir $dir build operationId=build-01 name=GoldenGate donorName=Tahoe sshUser=admin 'sshKeyPath=C:\Users\<user>\.ssh\id_ed25519' downloadIPSW=true 'kdkPath=E:\KDK\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' diskController=nvme resolution=1920x1080
& $gg --data-dir $dir import operationId=import-01 name=ImportedGG 'diskPath=E:\VM Files\disk.qcow2' 'efiDir=E:\VM Files\EFI' diskController=nvme
& $gg --data-dir $dir operation-status operationId=import-01
& $gg --data-dir $dir clear-cache scopes=downloads,partial
& $gg --data-dir $dir clear-cache scopes=all
```

- **`<pluginDataDir>` discovery priority** (`--data-dir` may be placed before or after `<command>`):
  1. `--data-dir <pluginDataDir>` (explicit full plugin data directory; recommended whenever the binary is copied outside its installed package path or Reims-Go uses an ad-hoc `-data-root`).
  2. `REIMS_GOLDENGATE_DATA_DIR` environment variable (full plugin data directory).
  3. `REIMS_GO_DATA_ROOT` + `\plugins\data\reims.goldengate`.
  4. Installed package layout: if the executable runs from `<root>\plugins\pkgs\reims.goldengate\<version>\bin\reims-goldengate.exe`, resolves `<root>\plugins\data\reims.goldengate` automatically (including portable `-data-root` installations).
  5. Host location pointer (`REIMS_GO_LOCATION_FILE` or `%APPDATA%\reims-go\location.json` `data_root`) + `\plugins\data\reims.goldengate`.
  6. Stock Reims-Go fallback (`D:\Data\reims-go` when drive `D:` exists on Windows, otherwise `<UserHome>\reims-go-data`) + `\plugins\data\reims.goldengate`.
  - Check `sourceInputsDir` in `status` output to confirm the resolved `<pluginDataDir>` before starting a build. Passing `dataRoot=...` (or setting `data_root`) locates the Reims-Go **runtime and VM inventory** without moving `<pluginDataDir>/cache/` or `<pluginDataDir>/operations/` (`clear-cache` operates strictly inside `<pluginDataDir>`).
- **Foreground `wait` behavior (`wait=true` default vs explicit `wait=false`)**:
  - Direct CLI defaults to `wait=true` for `build` and `import`, blocking until a terminal state is persisted.
  - Passing explicit `wait=false` prints the accepted `operationId` immediately to `stderr`, **while still holding the Workflow in the same foreground process until completion** so the job is not orphaned or interrupted on exit; `stdout` still emits only the single final JSON envelope. If you need your interactive prompt back immediately, launch the command in a separate terminal tab or shell-managed background job.
- **`Ctrl+C` cooperative cancellation**: Pressing `Ctrl+C` (`SIGINT`) transitions the active task from `running` to `canceling`, cleans up any donor VM session and staging files, persists the final `canceled` snapshot (or `done` if VM registration had already committed), and exits.
- **`stdout` vs `stderr` and exit codes**:
  - `stdout`: Emits at most **one single line of JSON**—the command response, or the final operation envelope once a `build`/`import` has been accepted (`done`, `error`, `interrupted`, or `canceled`; `stdout` is empty on pre-task usage/validation errors or lookup errors, except `--help` which prints usage text).
  - `stderr`: Prints step/progress/message updates (including `operationId`), early `operationId` notices when `wait=false`, and error or usage diagnostics.
  - Exit codes:
    - `0`: Command succeeded (`build`/`import` reached `done`, including when VM registration committed with a non-empty `result.startError`; or `--help`).
    - `1`: Execution failure, lookup miss (`GG_OPERATION_NOT_FOUND`), or an accepted `build`/`import` ended in `error` or `interrupted`.
    - `2`: Invalid CLI flags, duplicate keys, missing command, or pre-task parameter/usage validation error before an operation was created.
    - `130`: Canceled via `Ctrl+C` before VM registration committed.

#### 2. Host CLI (`reims-go plugin run` — Short Commands Under 30 Seconds)

On public `Reims-Go` (`95236d6`), `reims-go plugin run` enforces a **30-second command timeout** and shuts down its one-shot sidecar on exit. Use it for fast synchronous commands, cross-process `operation-status` lookups by explicit `operationId`, or short local `import ... wait=true` runs that finish well within 30 seconds:

Check host runtime readiness, input prechecks (`sourceInputs*`, `cachedKDK*`, `cachedPSPReady`), stopped donor VMs, and registered locked VMs:

```powershell
reims-go plugin run reims.goldengate status
```

Inspect a local macOS `27.2.1` (`26B131`) Restore IPSW:

```powershell
reims-go plugin run reims.goldengate inspect-ipsw `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

Query a persisted operation record by explicit `operationId` across processes:

```powershell
reims-go plugin run reims.goldengate operation-status operationId=import-01
```

Run a fast local `import` synchronously with `wait=true` (**the entire call, including disk/EFI preparation, must complete within 30 seconds**; for large disks or slower storage, use the GUI panel or direct `reims-goldengate.exe import` instead):

```powershell
reims-go plugin run reims.goldengate import `
  operationId=import-quick-01 `
  name=macos-goldengate `
  diskPath=D:\Images\goldengate-system.qcow2 `
  efiDir=D:\Images\EFI `
  targetDir=D:\VMs\macos-goldengate `
  diskController=nvme `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=false `
  start=false `
  wait=true
```

Safely start a registered locked Golden Gate VM without overwriting OpenCore (auto-restoring `.reims-go-custom-opencore.backup.qcow2` if needed):

```powershell
reims-go plugin run reims.goldengate launch-vm name=macos-goldengate
```

Switch a stopped locked Golden Gate VM's system disk controller (`nvme`, `virtio`, or `ahci`) without rebuilding:

```powershell
reims-go plugin run reims.goldengate set-vm-disk-controller `
  name=macos-goldengate `
  diskController=nvme
```

Repair or establish locked OpenCore backup protection for a stopped VM (from existing backup/saved EFI, or from a custom OpenCore image or `EFI` directory):

```powershell
reims-go plugin run reims.goldengate repair-opencore name=macos-goldengate
reims-go plugin run reims.goldengate repair-opencore `
  name=macos-goldengate `
  efiDir=D:\Images\EFI `
  injectReimsGPU=true
```

Safely clean selected plugin caches inside `<pluginDataDir>` (`0.1.0-alpha.6` accepts both JSON arrays and comma-separated `scopes=...` strings in direct CLI and `reims-go plugin run`, never touching VM directories, manual KDKs, or external files):

```powershell
reims-go plugin run reims.goldengate clear-cache scopes=downloads,partial
reims-go plugin run reims.goldengate clear-cache scopes=all
```

#### 3. Operation Persistence, Cross-Process Status, and Cancellation

- **Persistent snapshots and single-writer lock**: Each `build` or `import` acquires an exclusive per-`<pluginDataDir>` writer lock (`<pluginDataDir>/operations/.writer.lock`—only one `build`/`import` may run at a time per `<pluginDataDir>` across GUI and CLI) and atomically writes UTF-8 JSON snapshots (`schemaVersion: 1`, `pid`, `startedAt`, `updatedAt`, plus operation state including granular `substep`, `elapsedSeconds`, and per-stage `timings`) to `<pluginDataDir>/operations/<id>.json`. Custom `operationId`s must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` (no trailing dot or Windows reserved device names, case-insensitive uniqueness; existing records are never overwritten).
- **Retention**: Up to **32** valid terminal records (`done`, `error`, `canceled`, `interrupted`) are retained in `<pluginDataDir>/operations/`, sorted by `updatedAt` descending; older terminal records are pruned automatically when a new operation finishes.
- **Omitted ID vs explicit `operationId` queries**:
  - `status.activeOperation` and `operation-status` with `operationId` omitted/empty return **only** an active (`running` or `canceling`) task owned by the **current** sidecar/process (`null` otherwise, never scanning historical snapshots or other processes).
  - `operation-status operationId=<id>` reads across processes from memory or `<pluginDataDir>/operations/<id>.json`. If another live process holds that active operation, a read-only snapshot (`cancelable: false`) is returned.
  - Querying an explicit unknown `operationId` returns RPC error `-32004` with `GG_OPERATION_NOT_FOUND: operation "<id>" not found` (invalid ID syntax returns `-32602`; corrupted or unsupported-schema records return a storage error rather than `not-found`).
- **`interrupted` state on teardown or crash**:
  - If the host closes the sidecar, `stdin` reaches EOF, or a one-shot `reims-go plugin run` exits while an uncommitted task is active, the sidecar cleans up and records `status: "interrupted"` (`error: "sidecar shutdown"`).
  - If an owning process crashes or is force-killed before writing a terminal snapshot, the next explicit `operation-status operationId=<id>` query or the next `build`/`import` startup (once `.writer.lock` is free) atomically transitions stale `running`/`canceling` snapshots to `status: "interrupted"`, preserving `pid`, `startedAt`, and the last step/progress and advising you to inspect the VM list and target directory before retrying. Uncommitted `.incoming-*` staging directories under `<pluginDataDir>/cache/generated-source-inputs/` are rolled back on failure/cancellation or cleaned up on the next `.writer.lock` acquisition without touching verified caches or read-only `cache/source-inputs/`.
- **Owner-only `cancel`**: Only the process/sidecar that started an operation can cancel it. External `cancel` calls do not signal PIDs and instead instruct you to cancel from the originating GUI panel or press `Ctrl+C` in the originating terminal.
- **VM registration commit point (`result.startError`)**: Once `result.name` is registered, VM creation is committed and the operation finishes as `status: "done"` (`step: "complete"`, `progress: 100`) even if `start=true` fails afterward (`result.startError` records the startup error). Do not re-run `import` or `build` for that VM—start it with `launch-vm`.

#### Sidecar Commands

| Command | Mode | Purpose and Key Arguments |
| :--- | :--- | :--- |
| `status` | Sync | Returns runtime compatibility (`supported`, `runtimeCommit`), input precheck fields (`sourceInputsDir`, `sourceInputsMissing`, `sourceInputsError`, `cachedKDKPresent`, `cachedKDKPath`, `sourceInputsMode`, `cachedPSPReady`), `spaceBudget`, `cacheSummary`, `prebuiltKextsReady`, `27.2.1` / `26B131` / `25G342` build targets, space thresholds, host hardware summary (including `availableRAMGB`), stopped `donors`, `lockedVMs` (with per-VM `backupReady`, `opencoreTampered`, `diskController`, `cpus`, `memory`, `resolution`, `gpu`, and `graphics`), and current-process `activeOperation` (optional `dataRoot`). |
| `pick-path` | Sync | Opens a native Windows file or directory dialog (`kind` = `file` or `dir`, optional `title`, `filter`, `initialPath`) and returns `path`, `name`, and `canceled`. |
| `inspect-ipsw` | Sync | Validates a local Restore IPSW (`ipswPath`) and reports `name`, `sizeBytes`, `version`, `build`, `supported`, and `reason`. |
| `build` | Async RPC / Sync `wait=true` | Assembles and registers a Golden Gate VM from a stopped Tahoe donor (`name`, `donorName`, `sshUser`, optional `sshKeyPath` [local SSH private key file, e.g. `C:\Users\<user>\.ssh\id_ed25519`; when empty, uses OpenSSH default keys/`ssh-agent`; private key contents are never logged or written to disk], `downloadIPSW`, `ipswPath`, `kdkPath`, `releaseManifestPath`, `releaseSigPath`, `allowUnsignedRelease`, `diskSizeGiB` [`>= 80`; defaults to `80` in CLI and `128` in panel], `workDir` [defaults to `<pluginDataDir>`], `targetDir`, optional `diskController` [`nvme` default, `virtio`, or `ahci`; older runtimes lacking `--disk-controller` keep the actual controller created by that runtime and report effective `diskController` plus any `diskControllerFallback`], `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `dataRoot`, optional `operationId`, optional `wait`; defaults to `wait=false` over RPC and `wait=true` in direct foreground CLI). |
| `import` | Async RPC / Sync `wait=true` | Imports and registers an existing Golden Gate disk (`name`, `diskPath`, `openCorePath`, `efiDir`, `ovmfDir`, `ipswPath`, `targetDir`, optional `diskController` [`nvme` default, `virtio`, or `ahci`; older runtimes lacking `--disk-controller` keep the actual controller created by that runtime and report effective `diskController` plus any `diskControllerFallback`], `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `dataRoot`, optional `operationId`, optional `wait`; defaults to `wait=false` over RPC and `wait=true` in direct foreground CLI). |
| `operation-status` | Sync | With explicit `operationId`, returns the in-memory or persisted `<pluginDataDir>/operations/<id>.json` snapshot across processes (including `substep`, `elapsedSeconds`, and `timings`, or `-32004` `GG_OPERATION_NOT_FOUND` if absent); when `operationId` is omitted/empty, returns only the current sidecar's active `running`/`canceling` operation (`{"operation": null}` otherwise) and resets the host's 5-minute sidecar idle timer. |
| `cancel` | Sync (owner-only) | Requests cooperative cancellation (`operationId`) in the owning sidecar/process and cleans up donor sessions and temporary staging files. External processes receive guidance to cancel in the originating GUI panel or press `Ctrl+C` in the originating terminal. |
| `launch-vm` | Sync | Safely starts a locked custom-OpenCore VM (`name`, optional `dataRoot`) via built-in `startLockedOpenCore` without calling `reims-ctl start` or overwriting OpenCore; automatically verifies and restores `.reims-go-custom-opencore.backup.qcow2` if `opencore.qcow2` was overwritten or deleted (returning `restored: true`). |
| `repair-opencore` | Sync | Repairs or establishes the locked `opencore.qcow2` image and `.reims-go-custom-opencore.backup.qcow2` + `opencore_sha256` protection for a stopped locked VM (`name`, optional `openCorePath`, `efiDir`, `injectReimsGPU`, `dataRoot`; supports `.qcow2`, raw `.img`/`.raw` conversion, `EFI` rebuild, or restoring from an existing backup/saved EFI). |
| `set-vm-disk-controller` | Sync | Switches the system disk controller of a registered cleanly stopped, non-suspended VM (`name`, `diskController` = `nvme` \| `virtio` \| `ahci`, optional `dataRoot`) via `reims-ctl set <name> --disk-controller <ctrl>` under a per-VM operation lock (requires a runtime supporting `--disk-controller`), returning `ok`, `name`, `diskController`, and `previousDiskController` without rebuilding the disk. |
| `clear-cache` | Sync | Safely deletes selected cache buckets strictly inside `<pluginDataDir>` (`scopes` accepts either a JSON string array or a comma-separated string such as `scopes=downloads,partial` or `scopes=all`, covering `downloads`, `partial`, `generated`, `staleWorkspaces`, or `all`; optional `dataRoot` string is accepted for caller compatibility without relocating `<pluginDataDir>`) when no operation is active or canceling; `downloads` removes only auto-downloaded manifest files (never deleting an external KDK or a manual KDK under `cache/`), and cleanup never follows symlinks and never touches registered VM directories, manual `cache/source-inputs/`, or external user-selected files, returning `freedBytes`, `removedCount`, `removed`, and updated `cacheSummary`. |

## Troubleshooting Quick Reference

Controlled host and donor failure codes, the failing substep, and bounded tool `stderr` (with bearer tokens and SSH credentials redacted) are reported in `operation.errorDetail` (`operation-status` / GUI panel) and foreground CLI `stderr`:

| Error Code | Meaning | Resolution |
| :--- | :--- | :--- |
| `GG_DISK_IDENTITY` | Per-session 256-bit disk sector marker verification failed before formatting or partitioning: `scratch.qcow2` or `target.qcow2` could not be uniquely matched on guest internal whole physical disks (`disk[0-9]+`), markers or ATA serials conflicted, `/Volumes/GGScratch` collided with an existing volume/path, or the booted donor System/Data APFS physical stores could not be conclusively excluded (aborts with **zero disk writes**). | Ensure the stopped donor VM has at least two free ICH9 AHCI SATA ports (no extra manually attached blank SATA disks or pre-existing `/Volumes/GGScratch` volume), do not hot-plug disks during a build, inspect QMP/BSD disk diagnostics in `operation.errorDetail`, and retry with a clean `workDir`. |
| `GG_DONOR_PYTHON` | Standalone **CPython 3.14.10** (`cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz`, SHA-256 `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03`) failed download/bridge SHA-256 verification, failed to unpack onto `/Volumes/GGScratch`, or `python/bin/python3.14 -I -B` reported an unexpected version/architecture (manual Python on the donor `PATH` is no longer required). | Check network access to GitHub Releases if the archive could not be downloaded, remove any corrupted CPython archive under `<pluginDataDir>/cache/`, confirm the Windows host `workDir` backing `/Volumes/GGScratch` has sufficient free space and healthy I/O, and retry. |
| `GG_DONOR_CLT` | Apple Xcode Command Line Tools (`xcode-select`, `clang`, `clang++`, `ld`, `llvm-objdump`, `macosx` SDK, `codesign`, or `git`) are missing on the donor, or the x86-64 compile/link/`codesign` smoke probe failed. | Boot the Tahoe `25G342` donor, install matching Command Line Tools (`xcode-select --install`), run the full non-interactive SSH precheck command under the same SSH user, shut down cleanly, and retry. |
| `GG_PSP_DOWNLOAD` / `GG_PSP_HASH` | Downloading `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`) from Dortania failed or was interrupted (`GG_PSP_DOWNLOAD`), or size/SHA-256 verification failed (`GG_PSP_HASH`, expected `853,972,480` bytes and SHA-256 `1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3`). | Check network access to GitHub Releases and retry (interrupted `.part` downloads resume automatically; bad `.part` files are deleted), or place a verified `Universal-Binaries.dmg` into `<pluginDataDir>/cache/Universal-Binaries.dmg` (replace or remove any corrupted copy in legacy `cache/source-inputs/`). |
| `GG_BOOTSTRAP_KC` | Offline bootstrap `BootKernelExtensions.kc` linking (`kmutil create`) exited non-zero, lacked required kext bundle IDs (such as `com.apple.kernel` or `com.apple.iokit.IOSurface`), or produced an unexpected inner kernel UUID/architecture. | Inspect the reported `kmutil` stderr, root build, and missing bundle IDs in `operation.errorDetail`; verify the donor is an unmodified x86-64 Tahoe `25G342` VM and that both the `25G342` KDK and `26B131` Restore IPSW are intact. |
| `GG_FINAL_BIND` | Final target `BootKernelExtensions.kc` binding failed (`kc_bind.py` could neither validate `mode=binder` against reference binding nor complete a verified `mode=binder-only` recipe for `26B131`). | Inspect the reported KC SHA-256 digests, binder mode, and rejection reason / failing `CODE_LINES` in `operation.errorDetail`; confirm the donor system volume, `25G342` KDK, and `26B131` IPSW are unmodified and match the pinned builds, then retry with a clean target directory. |
| `GG_KEXT_SIGNATURE` | Ad-hoc `codesign` or post-sign `__DATA,__ic_table` / bundle integrity verification failed on the delivered `IntelCommpage.kext` or exported EFI kexts (delivery is aborted before VM registration). | Verify `codesign` works on the donor, ensure sufficient free space on donor/host scratch and target drives, confirm no external tool modified staging files, and retry. |
| `GG_FIRMLINK_TOOL` | Building, ad-hoc signing, or running the APFS firmlink helper (`common/fl`, built for `x86_64` with `-mmacosx-version-min=26.0`) failed, or the pre-assembly private 2 GiB APFS System/Data volume-group `set`/`get` firmlink probe failed inside the ephemeral snapshot donor session (`GG_FIRMLINK_TOOL rc=...`; e.g. `rc=137` / `amfid` rejection if temporary `donor-opencore.qcow2` NVRAM injection of `csr-active-config=03080000` and `amfi_get_out_of_my_way=1` could not take effect; companion `GG_TOOL_PIN` indicates helper verification or lock-reseal rejection). | Do **not** search for removed `lythka/hao-assets` (`404`) links and do **not** weaken SIP on your donor's permanent disk; confirm the donor is a stopped stock Reims-Go x86-64 Tahoe `25G342` VM (with an intact non-Vaulted `opencore.qcow2` compatible with ephemeral EFI wrapping) and matching CLT (`xcode-select --install`), then inspect `operation.errorDetail` (attach it when reporting an issue). |

Companion preflight diagnostics—such as `GG_DONOR_IDENTITY` / `GG_DONOR_ACCESS` (wrong donor CPU/build, failing unattended SSH / `sudo -n true`, or rejected `sshKeyPath` / locked key without an unlocked `ssh-agent`), `GG_KDK_HASH` / `GG_IPSW_HASH` / `GG_KDK_PAYLOAD` (corrupted KDK or IPSW DMG), `GG_SPACE` (insufficient host `workDir`, `targetDir`, cache, or `/Volumes/GGScratch` GiB), `GG_TOOL_SOURCE` / `GG_TOOL_PIN` (host Git source bundle staging failure, failed helper verification, or non-whitelisted lock mismatch), and `GG_REPAIR_INPUT` / `GG_GENERATED_UPLOAD` (repair cross-check or cache upload validation failure)—preserve existing valid caches and report the exact failing check in `operation.errorDetail`.

## Permissions and Settings

### Manifest Permissions

| Permission | Risk Tier | Purpose |
| :--- | :--- | :--- |
| `ui:slot` | Medium | Mount the **Golden Gate (macOS 27)** sidebar view and invoke plugin commands via `bridgeApi ^1.0.0`. |

`reims.goldengate` declares only `ui:slot` and does not depend on host reverse RPCs or host file grants. Because it is a community L3 plugin shipping a native executable (`bin/reims-goldengate.exe`), enabling it requires L3 execution approval in Reims-Go, and the sidecar runs with the current Windows user account's OS privileges.

### Plugin Settings

- `data_root` (`string`, default `""`, app-level): Optional override for locating the Reims-Go portable runtime and VM inventory; when empty, resolved upward automatically from `<pluginDataDir>` (does not relocate `<pluginDataDir>/cache/` or `<pluginDataDir>/operations/`).
- `ssh_user` (`string`, default `""`, `x-scope: "vm"`): Default guest SSH username used when connecting to a specific donor VM (an optional local private key path is supplied per build via `sshKeyPath` rather than persisted in global settings).

## Locked OpenCore and Safe Startup

VMs created or imported by `reims.goldengate` are marked with `.reims-go-custom-opencore.json` (`locked_opencore: true`, `backup_file`, `opencore_sha256`) alongside a protected `.reims-go-custom-opencore.backup.qcow2` copy in the VM directory. `reims.goldengate` uses this metadata to list locked VMs under `lockedVMs` (reporting `backupReady` and `opencoreTampered`), exclude them from donor selection, and start them via `launch-vm` (`startLockedOpenCore`), which verifies and automatically restores `opencore.qcow2` from `.reims-go-custom-opencore.backup.qcow2` (`restored: true`) if it was overwritten or deleted, parses `reims-ctl command <name>`, and launches QEMU directly in a detached process group (rotating logs and waiting for the PID and main QMP greeting) without calling `reims-ctl start`. Stopped locked VMs can also run `repair-opencore` to restore from an existing backup/saved `.reims-go-efi` or replace the locked OpenCore image and backup from a `.qcow2`/`.img`/`.raw` image or `EFI` directory.

Until generic locked-OpenCore protection is merged into the upstream `Reims-Go` main repository, stock `Reims-Go` does not skip `startprep` OpenCore regeneration during normal VM startup. Do not start Golden Gate VMs from the main Reims-Go VM list or `reims-go vm start <name>`; always start them from the plugin panel or `reims-go plugin run reims.goldengate launch-vm name=<name>`.

## Building from Source

Building from source requires Go 1.26 or later on Windows x64, Node.js (when editing panel assets or running panel tests), and a stock `reims-go` CLI (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`).

- **Panel asset inlining (CSP)**: Reims-Go renders plugin views inside an opaque-origin sandbox whose CSP blocks external `<link>` and `<script src>` loads. Whenever you edit `panel/styles.css` or `panel/app.js`, run `node scripts/inline-panel.mjs` to inline both assets into `panel/index.html`, then run `node --test tests/panel.test.mjs` to verify CSP, bridge, and controller behavior.
- **Clean runtime staging before `plugin pack`**: Stage only runtime files (`plugin.json`, `LICENSE`, `README*.md`, `panel/`, and `bin/reims-goldengate.exe`) into a clean directory before running `reims-go plugin pack` so repository sources, scripts, tests, and `docs/` are excluded from the packaged archive.

Inline and test panel assets, run Go tests, compile the sidecar, and stage/pack the `.zip` archive:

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
reims-go plugin pack --out .\reims.goldengate-0.1.0-alpha.6.zip $stage
```

Install the packaged `.zip` archive (or link a local checkout with `reims-go plugin link .`) and enable the plugin in stock Reims-Go:

```powershell
reims-go plugin install .\reims.goldengate-0.1.0-alpha.6.zip
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack` produces `reims.goldengate-0.1.0-alpha.6.zip` and prints its SHA-256 digest, passing stock `Reims-Go` (`pluginApi ^1.2.0`) `plugin doctor` and `plugin pack` checks directly. A community `alpha` channel template (`"trust": "community"`, `"repo": "reiasu2/reims-goldengate"`, `"id": "reims.goldengate"`) for [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json` is provided in [`docs/registry-entry.example.json`](docs/registry-entry.example.json); the marketplace automatically tracks new GitHub Pre-releases.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
