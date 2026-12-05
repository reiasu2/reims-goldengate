# Golden Gate (macOS 27) Plugin for Reims-Go

English | [简体中文](README.zh-CN.md)

> [!WARNING]
> **Experimental Alpha · Low Usability — for testing and tinkering only; not recommended for daily or production use.**
> - This plugin targets an experimental x86-64 hybrid macOS 27.2.1 Golden Gate (`26B131`) environment assembled with a Tahoe (`25G342`) donor. The guest OS itself has known experimental quirks (for example, missing SF Symbols glyphs in System Settings sidebar icons and general instability in some apps).
> - Building requires strict pinned versions, `≥ 120 GiB` free disk space on target/work drives, and compatible `reims-vgpu` runtimes; upstream macOS or runtime changes may break compatibility without notice.

`reims.goldengate` (`0.1.0-alpha.3`) is a standalone community experimental Reims-Go L3 plugin ([`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)) for building, importing, and safely launching x86-64 macOS 27 Golden Gate virtual machines on Windows x64 (`windows-x64`). It ships a dual-entry native Windows executable (`bin/reims-goldengate.exe`, acting as both the Reims-Go JSON-RPC sidecar and a direct foreground CLI) and a sandboxed sidebar view (`panel/index.html`), supports automatic OpenCore backup self-healing, GPT EFI System Partition wrapping, and automatic Reims GPU kext syncing on launch, and installs directly into stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`) without waiting for any extra main-repository PRs.

## Scope and Experimental Boundaries

- **Pinned builds and space requirements**: This `alpha` plugin targets macOS `27.2.1` (build `26B131`) assembled via a macOS 26 Tahoe donor environment (`25G342`). Building requires a target virtual disk of at least `80 GiB` (`minDiskSizeGiB: 80`) and at least `120 GiB` of free space (`minFreeSpaceGiB: 120`) in the target directory and any custom working directory.
- **Standalone `pluginApi ^1.2.0` design (zero host PR dependency)**: Compatible out of the box with stock `Reims-Go` (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`). Runtime capability checks, input prechecks, native Windows file/directory dialogs (`pick-path`), `BuildManifest` inspection, Golden Gate manifests (`hao-patcher`, `hao-runtime`, `OpenCore`, `Lilu`, `CryptexFixup`, `VirtualSMC`, `blacktop/ipsw`, `HfsPlus` EFI, Tahoe `InstallAssistant`, Restore IPSW and KDK handling, and signed/unsigned release manifest asset bridging), isolated donor VM session management, the loopback HTTP asset bridge, guest SSH assembly, OpenCore image generation, `.reims-go-custom-opencore.json` + `.reims-go-custom-opencore.backup.qcow2` registration, persistent operation records, OpenCore backup self-healing (`repair-opencore`), and safe locked-VM startup (`launch-vm`) all live in this repository.
- **No bundled proprietary assets**: The plugin archive contains no Apple images, KDKs, or proprietary keys. Restore IPSW can be supplied locally or downloaded into `<pluginDataDir>/cache/`; the Tahoe `25G342` donor KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`) is never downloaded automatically and must be supplied locally or pre-staged at `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`.
- **Execution model**: The manifest declares only `permissions: ["ui:slot"]` and communicates over standard `bridgeApi ^1.0.0` (`hello`, `events.subscribe`, `command.invoke`). Because `reims.goldengate` ships a native L3 executable (`bin/reims-goldengate.exe`), enabling it requires L3 native execution approval in Reims-Go, and the executable runs under the current Windows user account's OS permissions.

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

### Inputs by Mode (`source-inputs` vs Release Manifest vs Import)

| Mode | `<pluginDataDir>/cache/source-inputs/` | Tahoe `25G342` KDK | Donor VM (`25G342`) & `26B131` IPSW | Additional Mode-Specific Inputs |
| :--- | :--- | :--- | :--- | :--- |
| **Build from Donor (Default `source-inputs` mode, no manifest)** | **Required** (all 4 regular files below; `sourceInputsMissing` and `sourceInputsError` must be empty) | **Required** (explicit `kdkPath` or `cachedKDKPresent == true`) | **Required** (stopped donor VM + local/cached IPSW or `downloadIPSW=true`) | None (other pinned public archives download into `<pluginDataDir>/cache/` automatically) |
| **Build from Donor (Release Manifest mode)** | **Not required** (skipped) | **Required** (explicit `kdkPath` or `cachedKDKPresent == true`) | **Required** (stopped donor VM + local/cached IPSW or `downloadIPSW=true`) | `generic-26B131` manifest (`releaseManifestPath`) + SSH signature (`releaseSigPath`) or explicit `allowUnsignedRelease=true`, plus referenced local files beside the manifest |
| **Import Existing Disk** | **Not required** (skipped) | **Not required** (skipped) | **Not required** (`ipswPath` is optional for build verification) | Existing Golden Gate disk (`diskPath`) + either `openCorePath` (with companion `ovmfDir` / `OVMF_CODE.fd` & `OVMF_VARS.fd`) or `efiDir` |

#### 1. Tahoe Donor KDK (Build Modes Only, Local Only)

- Provide `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (macOS 26.7.3 build `25G342`, SHA-256 `219f27c7e039b6ab3426496e0d5852d55a31d00b3d3984d855cba04377c5dba0`, downloadable from Apple Developer Downloads).
- The plugin never downloads KDKs automatically. Either pass `kdkPath=...` (or pick a local DMG in the panel—an explicit `kdkPath` always takes precedence) or pre-stage the regular file at:
  `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`

#### 2. Target Restore IPSW (Build Modes; Optional on Import)

- Supply `UniversalMac_27.2.1_26B131_Restore.ipsw` via `ipswPath=...`, pre-stage it at `<pluginDataDir>/cache/UniversalMac_27.2.1_26B131_Restore.ipsw`, or enable **Download IPSW** (`downloadIPSW=true` in Build mode).

#### 3. Default Build Mode (`<pluginDataDir>/cache/source-inputs/`)

When `releaseManifestPath` is omitted, pre-stage all **4** required regular files in `<pluginDataDir>/cache/source-inputs/` (checked in this exact order):

1. `kernel_repair_efi.tar`
2. `kernel_repair_binding.tar`
3. `intel_commpage_abi.hpp`
4. `Universal-Binaries.dmg` — official Dortania `PatcherSupportPkg` 2.0.5 release asset:
   - Download URL: `https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg`
   - SHA-256: `1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3`

> [!IMPORTANT]
> **Known Upstream `404` on `lythka/hao-assets`**: The known upstream `lythka/hao-assets` release attachments currently return HTTP `404`. Until upstream restores public distribution of those three files (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`) or a future on-donor generation flow lands, **default Build mode** requires matching local copies of those 3 files alongside `Universal-Binaries.dmg`. If you do not have `cache/source-inputs/`, use **Release Manifest mode** (with a complete manifest and its local attachments) or **Import Existing Disk** mode instead—neither requires `<pluginDataDir>/cache/source-inputs/`.

#### 4. Release Manifest Mode (No `cache/source-inputs/` Required)

- Pass a `generic-26B131` release manifest (`releaseManifestPath=...`) matching the pinned `hao-patcher` commit (`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`).
- **Signature verification**: SSH signature verification (`releaseSigPath=...`) is required by default; unsigned manifests are rejected unless `allowUnsignedRelease=true` is explicitly specified.
- **Local release asset bridging**: Regular files declared by `downloads[].name`, `assets[].file`, and `bundle.file` that are placed directly in the **same directory beside the manifest** are bridged automatically to the donor guest (`--assets-from`) with size/SHA-256 verification.
  - Asset names must be plain single-segment regular filenames in the manifest directory (no subdirectories, path separators, `.` / `..`, drive/UNC prefixes, Windows reserved device names, symlinks/reparse points, or case-only filename collisions).
  - If the manifest declares a `downloads` entry with `row == "psp_2.0.5"`, that local file (such as `Universal-Binaries.dmg`) must still be placed beside the manifest.

#### 5. Read-Only Precheck Fields in `status`

`status` performs non-destructive `os.Stat` prechecks (never creating directories, reading file contents, or starting downloads) and exposes five top-level fields:

| Field | Type | Description |
| :--- | :--- | :--- |
| `sourceInputsDir` | `string` | Resolved `<pluginDataDir>/cache/source-inputs` path (empty when `pluginDataDir` is unavailable). |
| `sourceInputsMissing` | `string[]` | Missing (or non-regular) filenames in fixed order (`kernel_repair_efi.tar`, `kernel_repair_binding.tar`, `intel_commpage_abi.hpp`, `Universal-Binaries.dmg`); `[]` when all 4 regular files exist. |
| `sourceInputsError` | `string` | Filesystem/permission diagnostic or missing-`pluginDataDir` message for `source-inputs` inspection (`""` when clean; KDK checks never pollute `sourceInputsError`). |
| `cachedKDKPresent` | `bool` | `true` strictly when `cachedKDKPath` exists as a regular file. |
| `cachedKDKPath` | `string` | Expected `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` path (empty when `pluginDataDir` is unavailable). |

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

Enabling the plugin adds **Golden Gate (macOS 27)** to the Reims-Go sidebar. On open, `status` queries host runtime compatibility, input prechecks (`sourceInputs*`, `cachedKDK*`), prebuilt GPU kext readiness, hardware limits, stopped donor VMs (`donors`), registered locked Golden Gate VMs (`lockedVMs`), and any `activeOperation` owned by the current GUI sidecar.

- **Build from Donor**:
  - In default mode (no release manifest selected), if `sourceInputsMissing` or `sourceInputsError` is non-empty, the form displays an inline precheck notice listing the exact missing files, the resolved `sourceInputsDir` path, the official Dortania `PatcherSupportPkg` 2.0.5 URL, and a **Refresh** action. Selecting a release manifest or switching to **Import Existing Disk** clears the `source-inputs` gate immediately.
  - Select a stopped Tahoe donor VM and optional SSH username override; choose **Download IPSW** or pick (`pick-path`) and inspect (`inspect-ipsw`) a local `27.2.1` (`26B131`) Restore IPSW; pick a local Tahoe `25G342` KDK DMG (or rely on `cachedKDKPath` when `cachedKDKPresent` is `true`); and optionally pick a signed (or explicitly unsigned) release manifest.
  - Configure the VM name (`1–64` characters, default `macos-goldengate`, distinct from the donor VM), optional `targetDir` and `workDir`, target disk size (`>= 80 GiB`), CPU count, memory, resolution, GPU (`auto` or physical GPU), Reims GPU kext injection, and optional immediate startup (`start`).
  - `build` returns an `operationId` immediately (`< 100ms`); the panel polls `operation-status` across `download -> prepare -> assemble -> upload -> complete` and supports cooperative cancellation (**Cancel**).
- **Import Existing Disk**:
  - Pick an existing Golden Gate system disk (`qcow2`, `img`, `vmdk`, or `raw`), plus either a custom OpenCore image (`qcow2`, `img`, or `raw`, paired with companion OVMF files / `ovmfDir`) or an `EFI` directory tree (`efiDir`), and an optional Restore IPSW (`ipswPath`) for version verification.
  - Reims GPU kext injection defaults to off in import mode and requires an `EFI` directory tree plus prebuilt runtime kexts when enabled.
  - Once VM registration succeeds, registration is committed: if optional first boot fails (`result.startError`), the operation still finishes as `done` ("registered, start failed")—do **not** import again; start the registered VM via **Start** (`launch-vm`).
- **Locked VMs**:
  - Registered Golden Gate VMs appear in the panel's locked VM list (reporting per-VM `backupReady` and `opencoreTampered` state) and result view. **Start** invokes `launch-vm` directly (automatically restoring `.reims-go-custom-opencore.backup.qcow2` if `opencore.qcow2` was overwritten or deleted), and stopped VMs provide a **Repair OpenCore** action (`repair-opencore`) to restore or re-establish backup protection.

### CLI Reference

`bin/reims-goldengate.exe` supports two execution modes from the same binary:

- **No arguments (`reims-goldengate.exe`)**: Enters framed JSON-RPC sidecar mode on `stdin`/`stdout` for `Reims-Go`.
- **With arguments (`reims-goldengate.exe [--data-dir <pluginDataDir>] <command> [key=value ...]`)**: Runs `Workflow.Invoke` directly in the foreground terminal without requiring a host sidecar manager, reverse bridge, or 30-second command timeout.

All file paths, directory paths, and VM names are passed as plain `key=value` arguments split on the first `=` (preserving spaces, drive letters, backslashes, and extra `=` characters inside values—quote the entire `'key=value with spaces'` argument in PowerShell). Duplicate keys, missing flag values, and unknown switches are rejected (`--help` prints usage and exits `0`).

#### 1. Direct Foreground CLI (`reims-goldengate.exe` — Recommended for `build` and `import`)

Replace the example Reims-Go data root (`$root`), donor VM name (`Tahoe`), SSH user (`rei`), local KDK/disk/EFI paths, and `operationId` values below with your own paths and identifiers. Follow-up `operation-status` queries must use the same `--data-dir` (`<pluginDataDir>`):

```powershell
$root = 'E:\Data\Reims-Go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.3\bin\reims-goldengate.exe'
& $gg --data-dir $dir status
& $gg --data-dir $dir build operationId=build-01 name=GoldenGate donorName=Tahoe sshUser=rei downloadIPSW=true 'kdkPath=E:\KDK\Kernel_Debug_Kit_26.7.3_build_25G342.dmg'
& $gg --data-dir $dir import operationId=import-01 name=ImportedGG 'diskPath=E:\VM Files\disk.qcow2' 'efiDir=E:\VM Files\EFI'
& $gg --data-dir $dir operation-status operationId=import-01
```

- **`<pluginDataDir>` discovery priority** (`--data-dir` may be placed before or after `<command>`):
  1. `--data-dir <pluginDataDir>` (explicit full plugin data directory; recommended whenever the binary is copied outside its installed package path or Reims-Go uses an ad-hoc `-data-root`).
  2. `REIMS_GOLDENGATE_DATA_DIR` environment variable (full plugin data directory).
  3. `REIMS_GO_DATA_ROOT` + `\plugins\data\reims.goldengate`.
  4. Installed package layout: if the executable runs from `<root>\plugins\pkgs\reims.goldengate\<version>\bin\reims-goldengate.exe`, resolves `<root>\plugins\data\reims.goldengate` automatically (including portable `-data-root` installations).
  5. Host location pointer (`REIMS_GO_LOCATION_FILE` or `%APPDATA%\reims-go\location.json` `data_root`) + `\plugins\data\reims.goldengate`.
  6. Stock Reims-Go fallback (`D:\Data\reims-go` when drive `D:` exists on Windows, otherwise `<UserHome>\reims-go-data`) + `\plugins\data\reims.goldengate`.
  - Check `sourceInputsDir` in `status` output to confirm the resolved `<pluginDataDir>` before starting a build. Passing `dataRoot=...` (or setting `data_root`) locates the Reims-Go **runtime and VM inventory** without moving `<pluginDataDir>/operations/`.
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

Check host runtime readiness, input prechecks (`sourceInputs*`, `cachedKDK*`), stopped donor VMs, and registered locked VMs:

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

Repair or establish locked OpenCore backup protection for a stopped VM (from existing backup/saved EFI, or from a custom OpenCore image or `EFI` directory):

```powershell
reims-go plugin run reims.goldengate repair-opencore name=macos-goldengate
reims-go plugin run reims.goldengate repair-opencore `
  name=macos-goldengate `
  efiDir=D:\Images\EFI `
  injectReimsGPU=true
```

#### 3. Operation Persistence, Cross-Process Status, and Cancellation

- **Persistent snapshots and single-writer lock**: Each `build` or `import` acquires an exclusive per-`<pluginDataDir>` writer lock (`<pluginDataDir>/operations/.writer.lock`—only one `build`/`import` may run at a time per `<pluginDataDir>` across GUI and CLI) and atomically writes UTF-8 JSON snapshots (`schemaVersion: 1`, `pid`, `startedAt`, `updatedAt`, plus operation state) to `<pluginDataDir>/operations/<id>.json`. Custom `operationId`s must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` (no trailing dot or Windows reserved device names, case-insensitive uniqueness; existing records are never overwritten).
- **Retention**: Up to **32** valid terminal records (`done`, `error`, `canceled`, `interrupted`) are retained in `<pluginDataDir>/operations/`, sorted by `updatedAt` descending; older terminal records are pruned automatically when a new operation finishes.
- **Omitted ID vs explicit `operationId` queries**:
  - `status.activeOperation` and `operation-status` with `operationId` omitted/empty return **only** an active (`running` or `canceling`) task owned by the **current** sidecar/process (`null` otherwise, never scanning historical snapshots or other processes).
  - `operation-status operationId=<id>` reads across processes from memory or `<pluginDataDir>/operations/<id>.json`. If another live process holds that active operation, a read-only snapshot (`cancelable: false`) is returned.
  - Querying an explicit unknown `operationId` returns RPC error `-32004` with `GG_OPERATION_NOT_FOUND: operation "<id>" not found` (invalid ID syntax returns `-32602`; corrupted or unsupported-schema records return a storage error rather than `not-found`).
- **`interrupted` state on teardown or crash**:
  - If the host closes the sidecar, `stdin` reaches EOF, or a one-shot `reims-go plugin run` exits while an uncommitted task is active, the sidecar cleans up and records `status: "interrupted"` (`error: "sidecar shutdown"`).
  - If an owning process crashes or is force-killed before writing a terminal snapshot, the next explicit `operation-status operationId=<id>` query or the next `build`/`import` startup (once `.writer.lock` is free) atomically transitions stale `running`/`canceling` snapshots to `status: "interrupted"`, preserving `pid`, `startedAt`, and the last step/progress and advising you to inspect the VM list and target directory before retrying.
- **Owner-only `cancel`**: Only the process/sidecar that started an operation can cancel it. External `cancel` calls do not signal PIDs and instead instruct you to cancel from the originating GUI panel or press `Ctrl+C` in the originating terminal.
- **VM registration commit point (`result.startError`)**: Once `result.name` is registered, VM creation is committed and the operation finishes as `status: "done"` (`step: "complete"`, `progress: 100`) even if `start=true` fails afterward (`result.startError` records the startup error). Do not re-run `import` or `build` for that VM—start it with `launch-vm`.

#### Sidecar Commands

| Command | Mode | Purpose and Key Arguments |
| :--- | :--- | :--- |
| `status` | Sync | Returns runtime compatibility (`supported`, `runtimeCommit`), input precheck fields (`sourceInputsDir`, `sourceInputsMissing`, `sourceInputsError`, `cachedKDKPresent`, `cachedKDKPath`), `prebuiltKextsReady`, `27.2.1` / `26B131` / `25G342` build targets, space thresholds, host hardware summary, stopped `donors`, `lockedVMs` (with per-VM `backupReady` and `opencoreTampered`), and current-process `activeOperation` (optional `dataRoot`). |
| `pick-path` | Sync | Opens a native Windows file or directory dialog (`kind` = `file` or `dir`, optional `title`, `filter`, `initialPath`) and returns `path`, `name`, and `canceled`. |
| `inspect-ipsw` | Sync | Validates a local Restore IPSW (`ipswPath`) and reports `name`, `sizeBytes`, `version`, `build`, `supported`, and `reason`. |
| `build` | Async RPC / Sync `wait=true` | Assembles and registers a Golden Gate VM from a stopped Tahoe donor (`name`, `donorName`, `sshUser`, `downloadIPSW`, `ipswPath`, `kdkPath`, `releaseManifestPath`, `releaseSigPath`, `allowUnsignedRelease`, `diskSizeGiB`, `workDir`, `targetDir`, `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `dataRoot`, optional `operationId`, optional `wait`; defaults to `wait=false` over RPC and `wait=true` in direct foreground CLI). |
| `import` | Async RPC / Sync `wait=true` | Imports and registers an existing Golden Gate disk (`name`, `diskPath`, `openCorePath`, `efiDir`, `ovmfDir`, `ipswPath`, `targetDir`, `cpus`, `memory`, `resolution`, `gpu`, `injectReimsGPU`, `start`, optional `dataRoot`, optional `operationId`, optional `wait`; defaults to `wait=false` over RPC and `wait=true` in direct foreground CLI). |
| `operation-status` | Sync | With explicit `operationId`, returns the in-memory or persisted `<pluginDataDir>/operations/<id>.json` snapshot across processes (or `-32004` `GG_OPERATION_NOT_FOUND` if absent); when `operationId` is omitted/empty, returns only the current sidecar's active `running`/`canceling` operation (`{"operation": null}` otherwise) and resets the host's 5-minute sidecar idle timer. |
| `cancel` | Sync (owner-only) | Requests cooperative cancellation (`operationId`) in the owning sidecar/process and cleans up donor sessions and temporary staging files. External processes receive guidance to cancel in the originating GUI panel or press `Ctrl+C` in the originating terminal. |
| `launch-vm` | Sync | Safely starts a locked custom-OpenCore VM (`name`, optional `dataRoot`) via built-in `startLockedOpenCore` without calling `reims-ctl start` or overwriting OpenCore; automatically verifies and restores `.reims-go-custom-opencore.backup.qcow2` if `opencore.qcow2` was overwritten or deleted (returning `restored: true`). |
| `repair-opencore` | Sync | Repairs or establishes the locked `opencore.qcow2` image and `.reims-go-custom-opencore.backup.qcow2` + `opencore_sha256` protection for a stopped locked VM (`name`, optional `openCorePath`, `efiDir`, `injectReimsGPU`, `dataRoot`; supports `.qcow2`, raw `.img`/`.raw` conversion, `EFI` rebuild, or restoring from an existing backup/saved EFI). |

## Permissions and Settings

### Manifest Permissions

| Permission | Risk Tier | Purpose |
| :--- | :--- | :--- |
| `ui:slot` | Medium | Mount the **Golden Gate (macOS 27)** sidebar view and invoke plugin commands via `bridgeApi ^1.0.0`. |

`reims.goldengate` declares only `ui:slot` and does not depend on host reverse RPCs or host file grants. Because it is a community L3 plugin shipping a native executable (`bin/reims-goldengate.exe`), enabling it requires L3 execution approval in Reims-Go, and the sidecar runs with the current Windows user account's OS privileges.

### Plugin Settings

- `data_root` (`string`, default `""`, app-level): Optional override for locating the Reims-Go portable runtime and VM inventory; when empty, resolved upward automatically from `<pluginDataDir>` (does not relocate `<pluginDataDir>/cache/` or `<pluginDataDir>/operations/`).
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
reims-go plugin pack --out .\reims.goldengate-0.1.0-alpha.3.zip $stage
```

Install the packaged `.zip` archive (or link a local checkout with `reims-go plugin link .`) and enable the plugin in stock Reims-Go:

```powershell
reims-go plugin install .\reims.goldengate-0.1.0-alpha.3.zip
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack` produces `reims.goldengate-0.1.0-alpha.3.zip` and prints its SHA-256 digest, passing stock `Reims-Go` (`pluginApi ^1.2.0`) `plugin doctor` and `plugin pack` checks directly. A community `alpha` channel template (`"trust": "community"`, `"repo": "reiasu2/reims-goldengate"`, `"id": "reims.goldengate"`) for [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json` is provided in [`docs/registry-entry.example.json`](docs/registry-entry.example.json); the marketplace automatically tracks new GitHub Pre-releases.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
