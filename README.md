# Golden Gate (macOS 27) Plugin for Reims-Go

English | [简体中文](README.zh-CN.md)

`reims.goldengate` (`0.1.0-alpha.1`) is a community experimental Reims-Go L3 plugin ([`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)) for building and importing x86-64 macOS 27 Golden Gate virtual machines on Windows x64 (`windows-x64`). It ships a native Windows sidecar (`bin/reims-goldengate.exe`) and a sandboxed sidebar view (`panel/index.html`).

## Scope and Experimental Boundaries

- **Pinned builds and space requirements**: This `alpha` plugin targets macOS `27.2.1` (build `26B131`) assembled via a macOS 26 Tahoe donor environment (`25G342`). Building requires a target virtual disk of at least `80 GiB` (`minDiskSizeGiB: 80`) and at least `120 GiB` of free space (`minFreeSpaceGiB: 120`) in the target directory and any custom working directory.
- **Host vs. plugin boundary**: The `Reims-Go` main repository retains only generic locked OpenCore protection and the `pluginApi 1.3.0` (`bridgeApi 1.1.0`) host interfaces—runtime capability checks, isolated donor VM session lifecycle, OpenCore image generation, atomic VM import, file/directory grants, and cooperative task cancellation. Build-specific Golden Gate manifests (`hao-patcher`, `hao-runtime`, `OpenCore`, `Lilu`, `CryptexFixup`, `VirtualSMC`, `blacktop/ipsw`, `HfsPlus` EFI, Tahoe `InstallAssistant`, Restore IPSW and KDK handling, and optional `PatcherSupportPkg` release overrides), `BuildManifest` inspection, the loopback HTTP asset bridge, and guest SSH assembly live in this repository.
- **No bundled proprietary assets**: The plugin archive contains no Apple images, KDKs, or proprietary keys. Restore IPSW can be supplied locally or downloaded into the plugin data directory's cache; the Tahoe `25G342` donor KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`) is never downloaded automatically and must be provided locally.
- **Execution model**: Because `reims.goldengate` contains a native L3 sidecar executable, the sidecar runs under the current Windows account's OS permissions. Host VM, runtime, and file picker calls remain enforced by Reims-Go permission checks and per-VM donor authorization.

## Prerequisites

### Host and Client

- Windows x64 (`windows-x64`).
- `Reims-Go` supporting `pluginApi ^1.3.0` and `bridgeApi ^1.1.0`, with built-in macOS support enabled and an active Golden Gate–compatible runtime (`reims-ctl` with `--opencore`, `reims-vgpu-compile`, `reims-graphics-pci`, and prebuilt Reims GPU kexts if GPU kext injection is enabled).
- Local Windows `OpenSSH` client (`ssh`) available on `PATH` (used in `BatchMode` when assembling through a donor VM).
- At least `120 GiB` of free disk space on the target drive (and on the optional working directory drive), plus a target virtual disk size of `80 GiB` or larger.

### Donor VM (Required for Build from Donor Only)

Importing an existing Golden Gate disk does not require a donor VM. To assemble a new image from a donor VM, prepare an x86-64 macOS 26 Tahoe VM (build `25G342`) that meets all of the following conditions:

1. **Powered off**: State is `stopped`, with no suspended state and no locked custom OpenCore image.
2. **Clean boot media and network**: Installer media is ejected and the VM network adapter is enabled.
3. **Unattended SSH and `sudo`**: Remote Login (SSH) is enabled in macOS, and the SSH user is configured for passwordless `sudo` so non-interactive `BatchMode` scripts can run over the host-assigned loopback port.
4. **Per-VM donor authorization**: Enable donor access (`allow_ai_access`) for that VM in the `reims.goldengate` per-VM settings in Reims-Go (off by default), and optionally set its default `ssh_user`.

### First-Time Build Inputs (Required for Build from Donor Only)

- **Tahoe donor KDK (local only)**: Provide `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (macOS 26.7.3 build `25G342`). The plugin never downloads KDKs automatically—pick the local file (`kdkId@file=...` on CLI) or pre-stage it at `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` in the plugin data directory.
- **Target Restore IPSW**: Provide `UniversalMac_27.2.1_26B131_Restore.ipsw` locally (`ipswId@file=...`), pre-stage it at `cache/UniversalMac_27.2.1_26B131_Restore.ipsw`, or enable **Download IPSW** (`downloadIPSW=true`).
- **Golden Gate assembly inputs (choose one)**:
  1. **Release manifest mode**: Supply a `generic-26B131` release manifest (`releaseManifestId@file=...`, plus `releaseSigId@file=...` or `allowUnsignedRelease=true`) together with the local assets referenced by that manifest (such as `PatcherSupportPkg` 2.0.5 `Universal-Binaries.dmg`).
  2. **Source-inputs mode (no release manifest)**: Pre-stage all 4 required regular files under `cache/source-inputs/` in the plugin data directory (other pinned archives are downloaded into `cache/` automatically):
     - `kernel_repair_efi.tar`
     - `kernel_repair_binding.tar`
     - `intel_commpage_abi.hpp`
     - `Universal-Binaries.dmg`

## Usage

Enable the plugin and approve its high-risk `vm:control` capability in the Reims-Go **Plugins** page (or via `reims-go plugin enable --approve-high-risk reims.goldengate`).

### Desktop Sidebar Panel

Enabling the plugin adds **Golden Gate (macOS 27)** to the Reims-Go sidebar. On open, the panel queries host runtime compatibility, prebuilt GPU kext readiness, hardware limits, and authorized stopped donor VMs.

- **Build from Donor**:
  - Select an authorized stopped donor VM and optional SSH username override.
  - Enable **Download IPSW** or pick and inspect a local `27.2.1` (`26B131`) Restore IPSW; select the local Tahoe `25G342` donor KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`, not downloaded automatically; omit only if already placed at `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`); and either select a signed/unsigned release manifest override (with its referenced local assets) or pre-stage the 4 source files in `cache/source-inputs/`.
  - Set the VM name (`1–64` characters, default `macos-goldengate`, distinct from the donor VM), optional target directory and staging working directory, target disk size (`>= 80 GiB`), CPU count, memory, resolution, GPU (`auto` or physical GPU), Reims GPU kext injection (enabled by default when prebuilt kexts are ready), and whether to start the VM immediately after registration (off by default).
  - Progress advances across `download -> prepare -> assemble -> upload -> complete`, supports cooperative cancellation, and automatically restores active operation progress if you leave and reopen the view.
- **Import Existing Disk**:
  - Pick an existing Golden Gate system disk (`qcow2`, `img`, `vmdk`, or `raw`).
  - Provide either a custom OpenCore image (`qcow2`, `img`, or `raw`, paired with companion OVMF files) or an `EFI` directory tree, plus an optional Restore IPSW for version verification.
  - Reims GPU kext injection defaults to off in import mode and requires an `EFI` directory tree plus prebuilt runtime kexts when enabled.
  - If optional first boot fails after registration (`startError`), the registered VM is preserved and can be started again from the result screen.

### Headless CLI

Invoke plugin commands without opening the desktop UI via:

```powershell
reims-go plugin run reims.goldengate <command> [key=value | key@file=path | key@efi=path | key@work=path | key@target=path]...
```

Path handle suffixes mint scoped read/directory grants for the single CLI invocation (requiring `fs:pick`) and pass the resulting grant ID to the command under `<key>`:

| Suffix | Grant Type | Typical Parameters |
| :--- | :--- | :--- |
| `<key>@file=<path>` | Input file grant | `ipswId`, `kdkId`, `diskId`, `openCoreId`, `releaseManifestId`, `releaseSigId` |
| `<key>@efi=<path>` | Directory grant (`purpose: "efi"`) | `efiDirId`, `ovmfDirId` |
| `<key>@work=<path>` | Directory grant (`purpose: "work"`) | `workDirId` |
| `<key>@target=<path>` | Directory grant (`purpose: "target"`) | `targetDirId` |

Plain `key=value` arguments pass strings; `build` and `import` coerce `bool` and `int` fields automatically, and `donorName=<vm>` resolves to `donorRef` (`{"driver_id": "macos", "name": "<vm>"}`).

#### Declared Commands

| Command | Long-Running | Purpose and Key Arguments |
| :--- | :--- | :--- |
| `status` | No | Returns runtime compatibility, `27.2.1` / `26B131` / `25G342` build targets, space thresholds, host hardware summary, authorized stopped donors, and `activeOperation`. |
| `inspect-ipsw` | No | Validates a local Restore IPSW (`ipswId@file=<path>`) and reports version, build, size, and compatibility. |
| `build` | Yes | Assembles and registers a Golden Gate VM from an authorized donor (`name`, `donorName`, `sshUser`, `downloadIPSW`, `ipswId@file`, `kdkId@file`, `releaseManifestId@file`, `releaseSigId@file`, `allowUnsignedRelease`, `diskSizeGiB`, `workDirId@work`, `targetDirId@target`, `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `operationId`). |
| `import` | Yes | Imports and registers an existing Golden Gate disk (`name`, `diskId@file`, `openCoreId@file`, `efiDirId@efi`, `ovmfDirId@efi`, `ipswId@file`, `targetDirId@target`, `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `operationId`). |
| `operation-status` | No | Queries progress, step (`download`, `prepare`, `assemble`, `upload`, `complete`), and result for `operationId` (or the current/latest operation if omitted). |
| `cancel` | No | Requests cooperative cancellation and donor cleanup for `operationId`. |
| `retry-start` | No | Starts a registered VM by canonical `ref` (`{"driver_id": "macos", "name": "<vm>"}`; used by the panel result view—on the CLI, run `reims-go vm start <name>`). |

#### CLI Examples

Check host runtime readiness and authorized donor VMs:

```powershell
reims-go plugin run reims.goldengate status
```

Inspect a local macOS `27.2.1` (`26B131`) Restore IPSW:

```powershell
reims-go plugin run reims.goldengate inspect-ipsw `
  ipswId@file=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

Build a new Golden Gate VM from an authorized stopped Tahoe donor VM (after pre-staging `cache/source-inputs/` in the plugin data directory, or pass `releaseManifestId@file=...` and `releaseSigId@file=...`):

```powershell
reims-go plugin run reims.goldengate build `
  name=macos-goldengate `
  donorName=tahoe-donor `
  sshUser=admin `
  ipswId@file=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw `
  kdkId@file=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg `
  workDirId@work=D:\Scratch\goldengate-work `
  targetDirId@target=D:\VMs\macos-goldengate `
  diskSizeGiB=128 `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=true `
  start=false
```

Import an existing Golden Gate system disk with an `EFI` directory tree:

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskId@file=D:\Images\goldengate-system.qcow2 `
  efiDirId@efi=D:\Images\EFI `
  targetDirId@target=D:\VMs\macos-goldengate `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=false `
  start=false
```

Import an existing Golden Gate system disk with a prebuilt OpenCore image and companion OVMF directory:

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskId@file=D:\Images\goldengate-system.qcow2 `
  openCoreId@file=D:\Images\OpenCore.qcow2 `
  ovmfDirId@efi=D:\Images\ovmf `
  ipswId@file=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

Query or cancel an active operation from another terminal:

```powershell
reims-go plugin run reims.goldengate operation-status
reims-go plugin run reims.goldengate cancel operationId=op-123456
```

## Permissions and Per-VM Settings

### Manifest Permissions

| Permission | Risk Tier | Purpose |
| :--- | :--- | :--- |
| `ui:slot` | Medium | Mount the **Golden Gate (macOS 27)** sidebar view and invoke plugin commands from the sandboxed panel. |
| `fs:pick` | Medium | Open native file/directory pickers (`file.pick` and `file.pickDirectory` for `efi`, `work`, `target`) and resolve user-selected input files for the active operation. |
| `vm:read` | Low | Read host macOS runtime capabilities, hardware summary, donor session status, and authorized donor VM candidates. |
| `vm:control` | High | Start/stop isolated donor VM sessions, build OpenCore images, import and register Golden Gate VMs, and start newly created VMs. Requires explicit user approval. |
| `task:progress` | Low | Report multi-stage build/import progress to the host task bar and bind cooperative cancellation. |

### Per-VM Settings (`x-scope: "vm"`)

- `allow_ai_access` (`boolean`, default `false`): Authorizes a stopped macOS 26 Tahoe VM to be used as an isolated donor session by `reims.goldengate`. Can only be toggled by the user in Reims-Go settings.
- `ssh_user` (`string`, default `""`): Default guest SSH username used when connecting to that donor VM.

## Locked OpenCore Protection

VMs created or imported by `reims.goldengate` are registered with `.reims-go-custom-opencore.json` (`locked_opencore: true`). While locked, Reims-Go skips automatic `startprep` OpenCore regeneration, blocks routine OpenCore image updates, and restricts graphics mode rewrites that would overwrite the patched Golden Gate boot image.

If you intentionally want to remove this lock and return the VM to standard Reims-Go OpenCore management, power off the VM first and run:

```powershell
reims-go vm unlock-opencore <name> --yes
```

Unlocking allows Reims-Go to replace or modify the OpenCore image on future updates or startup preparation, which can prevent macOS 27 Golden Gate from booting.

## Local Build and Packaging

Building from source requires Go 1.26 or later on Windows x64 and a `reims-go` CLI supporting `pluginApi 1.3.0` and `bridgeApi 1.1.0`.

Run tests, compile the sidecar, validate the manifest/static security rules, and build the `.zip` archive from the repository root:

```powershell
$env:CGO_ENABLED = "0"
go test ./...
go build -o bin/reims-goldengate.exe ./cmd/reims-goldengate
reims-go plugin doctor .
reims-go plugin pack .
```

For local development against an unpacked checkout, link and enable the directory in Reims-Go:

```powershell
reims-go plugin link .
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack .` produces `reims.goldengate-0.1.0-alpha.1.zip` and prints its SHA-256 digest. Release packaging (`plugin doctor` / `plugin pack` / GitHub Actions release workflow) and [`reims-go/plugins`](https://github.com/reims-go/plugins) marketplace listing require the upstream `Reims-Go` host used by release and registry checks to include `pluginApi 1.3.0` and `bridgeApi 1.1.0`. A community `alpha` channel template (`"trust": "community"`, `"repo": "reiasu2/reims-goldengate"`) for `registry.json` is provided in [`docs/registry-entry.example.json`](docs/registry-entry.example.json); replace the `sha256` placeholder after the GitHub Release archive is published.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
