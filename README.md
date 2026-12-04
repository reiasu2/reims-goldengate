# Golden Gate (macOS 27) Plugin for Reims-Go

English | [简体中文](README.zh-CN.md)

> [!WARNING]
> **Experimental Alpha · Low Usability — for testing and tinkering only; not recommended for daily or production use.**
> - This plugin targets an experimental x86-64 hybrid macOS 27.2.1 Golden Gate (`26B131`) environment assembled with a Tahoe (`25G342`) donor. The guest OS itself has known experimental quirks (for example, missing SF Symbols glyphs in System Settings sidebar icons and general instability in some apps).
> - Building requires strict pinned versions, `≥ 120 GiB` free disk space on target/work drives, and compatible `reims-vgpu` runtimes; upstream macOS or runtime changes may break compatibility without notice.

`reims.goldengate` (`0.1.0-alpha.1`) is a standalone community experimental Reims-Go L3 plugin ([`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)) for building, importing, and safely launching x86-64 macOS 27 Golden Gate virtual machines on Windows x64 (`windows-x64`). It ships a native Windows sidecar (`bin/reims-goldengate.exe`) and a sandboxed sidebar view (`panel/index.html`), supports automatic OpenCore backup self-healing, GPT EFI System Partition wrapping, and automatic Reims GPU kext syncing on launch, and installs directly into stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`) without waiting for any extra main-repository PRs.

## Scope and Experimental Boundaries

- **Pinned builds and space requirements**: This `alpha` plugin targets macOS `27.2.1` (build `26B131`) assembled via a macOS 26 Tahoe donor environment (`25G342`). Building requires a target virtual disk of at least `80 GiB` (`minDiskSizeGiB: 80`) and at least `120 GiB` of free space (`minFreeSpaceGiB: 120`) in the target directory and any custom working directory.
- **Standalone `pluginApi ^1.2.0` design (zero host PR dependency)**: Compatible out of the box with stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`). Runtime capability checks, native Windows file/directory dialogs (`pick-path`), `BuildManifest` inspection, Golden Gate manifests (`hao-patcher`, `hao-runtime`, `OpenCore`, `Lilu`, `CryptexFixup`, `VirtualSMC`, `blacktop/ipsw`, `HfsPlus` EFI, Tahoe `InstallAssistant`, Restore IPSW and KDK handling, and optional `PatcherSupportPkg` release overrides), isolated donor VM session management, the loopback HTTP asset bridge, guest SSH assembly, OpenCore image generation, `.reims-go-custom-opencore.json` + `.reims-go-custom-opencore.backup.qcow2` registration, OpenCore backup self-healing (`repair-opencore`), and safe locked-VM startup (`launch-vm`) all live in this repository.
- **No bundled proprietary assets**: The plugin archive contains no Apple images, KDKs, or proprietary keys. Restore IPSW can be supplied locally or downloaded into the plugin data directory's cache; the Tahoe `25G342` donor KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`) is never downloaded automatically and must be provided locally.
- **Execution model**: The manifest declares only `permissions: ["ui:slot"]` and communicates over standard `bridgeApi ^1.0.0` (`hello`, `events.subscribe`, `command.invoke`). Because `reims.goldengate` ships a native L3 sidecar executable (`bin/reims-goldengate.exe`), enabling it requires L3 native execution approval in Reims-Go, and the sidecar runs under the current Windows user account's OS permissions.

## Prerequisites

### Host and Client

- Windows x64 (`windows-x64`).
- Stock `Reims-Go` supporting `pluginApi ^1.2.0`, `uiApi ^2.1.0`, and `bridgeApi ^1.0.0` (no extra main-repository PR required), with built-in macOS support configured and an active `reims-vgpu` runtime supporting `reims-ctl create --opencore` and `reims-graphics-pci` (plus `reims-vgpu-compile` and prebuilt Reims GPU kexts if Reims GPU kext injection is enabled).
- Local Windows `OpenSSH` client (`ssh`) available on `PATH` (used in `BatchMode` when assembling through a donor VM).
- At least `120 GiB` of free disk space on the target drive (and on the optional working directory drive), plus a target virtual disk size of `80 GiB` or larger.

### Donor VM (Required for Build from Donor Only)

Importing an existing Golden Gate disk does not require a donor VM. To assemble a new image from a donor VM, prepare an x86-64 macOS 26 Tahoe VM (build `25G342`) that meets all of the following conditions:

1. **Powered off**: State is `stopped`, with no suspended state and no locked custom OpenCore image.
2. **Clean boot media and network**: Installer media is ejected and the VM network adapter is enabled.
3. **Unattended SSH and `sudo`**: Remote Login (SSH) is enabled in macOS, and the SSH user is configured for passwordless `sudo` so non-interactive `BatchMode` scripts can run over the host-assigned loopback port. You can optionally set a default per-VM `ssh_user` in the plugin settings or pass `sshUser` per build.

### First-Time Build Inputs (Required for Build from Donor Only)

- **Tahoe donor KDK (local only)**: Provide `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (macOS 26.7.3 build `25G342`). The plugin never downloads KDKs automatically—pick the local file (`kdkPath=...` on CLI) or pre-stage it at `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` in the plugin data directory.
- **Target Restore IPSW**: Provide `UniversalMac_27.2.1_26B131_Restore.ipsw` locally (`ipswPath=...`), pre-stage it at `cache/UniversalMac_27.2.1_26B131_Restore.ipsw`, or enable **Download IPSW** (`downloadIPSW=true`).
- **Golden Gate assembly inputs (choose one)**:
  1. **Release manifest mode**: Supply a `generic-26B131` release manifest (`releaseManifestPath=...`, plus `releaseSigPath=...` or `allowUnsignedRelease=true`) together with the local assets referenced by that manifest (such as `PatcherSupportPkg` 2.0.5 `Universal-Binaries.dmg`).
  2. **Source-inputs mode (no release manifest)**: Pre-stage all 4 required regular files under `cache/source-inputs/` in the plugin data directory (other pinned archives are downloaded into `cache/` automatically):
     - `kernel_repair_efi.tar`
     - `kernel_repair_binding.tar`
     - `intel_commpage_abi.hpp`
     - `Universal-Binaries.dmg`

## Usage

Install the plugin and approve community L3 execution in the Reims-Go **Plugins** page (or via `reims-go plugin enable --approve-high-risk reims.goldengate`).

### Usage Notes

1. **Start locked VMs from the plugin panel or `launch-vm`**: Until generic locked-OpenCore protection is merged into the `Reims-Go` main repository, starting a locked Golden Gate VM directly from the main Reims-Go VM list (or via `reims-go vm start`) triggers standard startup preparation and overwrites the custom OpenCore image. Always start locked VMs from the **Golden Gate (macOS 27)** plugin panel or with `reims-go plugin run reims.goldengate launch-vm name=<vm>`.
2. **Keep the plugin panel open during builds**: Stock `Reims-Go` reclaims idle plugin sidecars after 5 minutes of inactivity. Keep the **Golden Gate (macOS 27)** panel open while `build` or `import` is running so its ~2.5-second `operation-status` polling keeps the sidecar active until completion.

### Desktop Sidebar Panel

Enabling the plugin adds **Golden Gate (macOS 27)** to the Reims-Go sidebar. On open, `status` queries host runtime compatibility, prebuilt GPU kext readiness, hardware limits, stopped donor VMs (`donors`), registered locked Golden Gate VMs (`lockedVMs`), and any `activeOperation`.

- **Build from Donor**:
  - Select a stopped Tahoe donor VM and optional SSH username override.
  - Enable **Download IPSW** or pick (`pick-path`) and inspect (`inspect-ipsw`) a local `27.2.1` (`26B131`) Restore IPSW; select the local Tahoe `25G342` donor KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`, not downloaded automatically; omit only if already placed at `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`); and either select a signed/unsigned release manifest override (with its referenced local assets) or pre-stage the 4 source files in `cache/source-inputs/`.
  - Set the VM name (`1–64` characters, default `macos-goldengate`, distinct from the donor VM), optional target directory (`targetDir`) and staging working directory (`workDir`), target disk size (`>= 80 GiB`), CPU count, memory, resolution, GPU (`auto` or physical GPU), Reims GPU kext injection (enabled by default when prebuilt kexts are ready), and whether to start the VM immediately after registration (off by default).
  - `build` returns an `operationId` immediately (`< 100ms`); progress advances across `download -> prepare -> assemble -> upload -> complete` via `operation-status` and supports cooperative cancellation (`cancel`).
- **Import Existing Disk**:
  - Pick an existing Golden Gate system disk (`qcow2`, `img`, `vmdk`, or `raw`).
  - Provide either a custom OpenCore image (`qcow2`, `img`, or `raw`, paired with a companion OVMF directory `ovmfDir`) or an `EFI` directory tree (`efiDir`), plus an optional Restore IPSW (`ipswPath`) for version verification.
  - Reims GPU kext injection defaults to off in import mode and requires an `EFI` directory tree plus prebuilt runtime kexts when enabled.
  - If optional first boot fails after registration (`startError`), the registered VM is preserved and can be started safely via `launch-vm`.
- **Locked VMs**:
  - Registered Golden Gate VMs appear in the panel's locked VM list (reporting per-VM `backupReady` and `opencoreTampered` state) and result view. **Start** invokes `launch-vm` directly (automatically restoring `.reims-go-custom-opencore.backup.qcow2` if `opencore.qcow2` was overwritten or deleted), and stopped VMs provide a **Repair OpenCore** action (`repair-opencore`) to restore or re-establish backup protection.

### CLI Reference

Invoke plugin commands via:

```powershell
reims-go plugin run reims.goldengate <command> [key=value...]
```

All file paths, directory paths, and VM names are passed directly as plain `key=value` arguments (`ipswPath=...`, `kdkPath=...`, `diskPath=...`, `openCorePath=...`, `ovmfDir=...`, `efiDir=...`, `workDir=...`, `targetDir=...`, `releaseManifestPath=...`, `releaseSigPath=...`, `donorName=...`, `dataRoot=...`)—no `@file`, `@efi`, `@work`, or `@target` grant suffixes are used. The sidecar coerces `bool` and `int` fields automatically.

`build` and `import` start asynchronously and immediately return `{ "operationId": "op-...", "status": "running", "operation": { ... } }` (`< 100ms`). Use `operation-status` to inspect progress, `cancel` to stop an active operation, `launch-vm name=<vm>` to safely boot (and auto-restore) a locked Golden Gate VM, and `repair-opencore name=<vm>` to repair or establish OpenCore backup protection for a stopped locked VM.

#### Sidecar Commands

| Command | Mode | Purpose and Key Arguments |
| :--- | :--- | :--- |
| `status` | Sync | Returns runtime compatibility (`supported`, `runtimeCommit`), `prebuiltKextsReady`, `27.2.1` / `26B131` / `25G342` build targets, space thresholds, host hardware summary, stopped `donors`, `lockedVMs` (with per-VM `backupReady` and `opencoreTampered`), and `activeOperation` (optional `dataRoot`). |
| `pick-path` | Sync | Opens a native Windows file or directory dialog (`kind` = `file` or `dir`, optional `title`, `filter`, `initialPath`) and returns `path`, `name`, and `canceled`. |
| `inspect-ipsw` | Sync | Validates a local Restore IPSW (`ipswPath`) and reports `name`, `sizeBytes`, `version`, `build`, `supported`, and `reason`. |
| `build` | Async (`operationId`) | Starts assembling and registering a Golden Gate VM from a stopped Tahoe donor (`name`, `donorName`, `sshUser`, `downloadIPSW`, `ipswPath`, `kdkPath`, `releaseManifestPath`, `releaseSigPath`, `allowUnsignedRelease`, `diskSizeGiB`, `workDir`, `targetDir`, `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `dataRoot`, optional `operationId`). |
| `import` | Async (`operationId`) | Starts importing and registering an existing Golden Gate disk (`name`, `diskPath`, `openCorePath`, `efiDir`, `ovmfDir`, `ipswPath`, `targetDir`, `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `dataRoot`, optional `operationId`). |
| `operation-status` | Sync | Queries step (`download`, `prepare`, `assemble`, `upload`, `complete`), progress percentage, and `result` for `operationId` (or the current/latest operation if omitted); also resets the host's 5-minute sidecar idle timer. |
| `cancel` | Sync | Requests cooperative cancellation (`operationId`) and cleans up donor sessions and temporary staging files. |
| `launch-vm` | Sync | Safely starts a locked custom-OpenCore VM (`name`, optional `dataRoot`) via built-in `startLockedOpenCore` without calling `reims-ctl start` or overwriting OpenCore; automatically verifies and restores `.reims-go-custom-opencore.backup.qcow2` if `opencore.qcow2` was overwritten or deleted (returning `restored: true`). |
| `repair-opencore` | Sync | Repairs or establishes the locked `opencore.qcow2` image and `.reims-go-custom-opencore.backup.qcow2` + `opencore_sha256` protection for a stopped locked VM (`name`, optional `openCorePath`, `efiDir`, `injectReimsGPU`, `dataRoot`; supports `.qcow2`, raw `.img`/`.raw` conversion, `EFI` rebuild, or restoring from an existing backup/saved EFI). |

#### CLI Examples

Check host runtime readiness, stopped donor VMs, and registered locked VMs:

```powershell
reims-go plugin run reims.goldengate status
```

Inspect a local macOS `27.2.1` (`26B131`) Restore IPSW:

```powershell
reims-go plugin run reims.goldengate inspect-ipsw `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

Start building a new Golden Gate VM from a stopped Tahoe donor VM (returns `operationId`; pre-stage `cache/source-inputs/` in the plugin data directory first, or pass `releaseManifestPath=...` and `releaseSigPath=...`):

```powershell
reims-go plugin run reims.goldengate build `
  name=macos-goldengate `
  donorName=tahoe-donor `
  sshUser=admin `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw `
  kdkPath=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg `
  workDir=D:\Scratch\goldengate-work `
  targetDir=D:\VMs\macos-goldengate `
  diskSizeGiB=128 `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=true `
  start=false
```

Start importing an existing Golden Gate system disk with an `EFI` directory tree (returns `operationId`):

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskPath=D:\Images\goldengate-system.qcow2 `
  efiDir=D:\Images\EFI `
  targetDir=D:\VMs\macos-goldengate `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=false `
  start=false
```

Start importing an existing Golden Gate system disk with a prebuilt OpenCore image and companion OVMF directory (returns `operationId`):

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskPath=D:\Images\goldengate-system.qcow2 `
  openCorePath=D:\Images\OpenCore.qcow2 `
  ovmfDir=D:\Images\ovmf `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

Query progress or cancel an active operation:

```powershell
reims-go plugin run reims.goldengate operation-status operationId=op-123456
reims-go plugin run reims.goldengate cancel operationId=op-123456
```

Safely start a registered locked Golden Gate VM without overwriting OpenCore (auto-restoring `.reims-go-custom-opencore.backup.qcow2` if needed):

```powershell
reims-go plugin run reims.goldengate launch-vm name=macos-goldengate
```

Repair or establish locked OpenCore backup protection for a stopped VM (from existing backup/saved EFI, or from a custom OpenCore image or `EFI` directory):

```powershell
reims-go plugin run reims.goldengate repair-opencore name=macos-goldengate
reims-go plugin run reims.goldengate repair-opencore `
  name=macos-goldengate `
  efiDir=D:\Images\EFI `
  injectReimsGPU=true
```

## Permissions and Settings

### Manifest Permissions

| Permission | Risk Tier | Purpose |
| :--- | :--- | :--- |
| `ui:slot` | Medium | Mount the **Golden Gate (macOS 27)** sidebar view and invoke plugin commands via `bridgeApi ^1.0.0`. |

`reims.goldengate` declares only `ui:slot` and does not depend on host reverse RPCs or host file grants. Because it is a community L3 plugin shipping a native executable (`bin/reims-goldengate.exe`), enabling it requires L3 execution approval in Reims-Go, and the sidecar runs with the current Windows user account's OS privileges.

### Plugin Settings

- `data_root` (`string`, default `""`, app-level): Optional override for the Reims-Go portable data directory; when empty, resolved upward automatically from the plugin's `dataDir`.
- `ssh_user` (`string`, default `""`, `x-scope: "vm"`): Default guest SSH username used when connecting to a specific donor VM.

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
reims-go plugin pack --out .\reims.goldengate-0.1.0-alpha.1.zip $stage
```

Install the packaged `.zip` archive (or link a local checkout with `reims-go plugin link .`) and enable the plugin in stock Reims-Go:

```powershell
reims-go plugin install .\reims.goldengate-0.1.0-alpha.1.zip
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack` produces `reims.goldengate-0.1.0-alpha.1.zip` and prints its SHA-256 digest, passing stock `Reims-Go` (`pluginApi ^1.2.0`) `plugin doctor` and `plugin pack` checks directly. A community `alpha` channel template (`"trust": "community"`, `"repo": "reiasu2/reims-goldengate"`, `"id": "reims.goldengate"`, `"version": "0.1.0-alpha.1"`) for [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json` is provided in [`docs/registry-entry.example.json`](docs/registry-entry.example.json); replace the `sha256` placeholder after publishing the GitHub Release archive.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
