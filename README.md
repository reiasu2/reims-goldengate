<p align="center">
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a>
</p>

<h1 align="center">Golden Gate (macOS 27)</h1>

<p align="center">
  <strong>Build, import, and safely launch GPU-accelerated macOS 27 virtual machines in Reims-Go.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/macOS-27.2.1%20(26B131)-3b8cff?style=flat-square&logo=apple&logoColor=white&labelColor=1f2433" alt="macOS 27.2.1 (26B131)" />
  <img src="https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-3b8cff?style=flat-square&labelColor=1f2433" alt="Windows 10 | 11 x64" />
  <a href="https://github.com/reiasu2/reims-goldengate/releases"><img src="https://img.shields.io/badge/alpha-0.1.0--alpha.8-3b8cff?style=flat-square&labelColor=1f2433" alt="0.1.0-alpha.8" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-3b8cff?style=flat-square&labelColor=1f2433" alt="License Apache-2.0" /></a>
</p>

<p align="center">
  <a href="./docs/guide.md"><strong>Beginner Guide</strong></a> ·
  <a href="./docs/troubleshooting.md">Performance & Troubleshooting</a> ·
  <a href="./docs/reference.md">Technical Reference</a> ·
  <a href="https://github.com/reiasu2/reims-goldengate/releases">Releases</a>
</p>

<br />

`reims.goldengate` (`0.1.0-alpha.8`) is a standalone community plugin for stock [Reims-Go](https://github.com/Nwflower/Reims-Go) (`pluginApi ^1.2.0`) that assembles macOS 27.2.1 (`26B131`) on Windows x64 using a powered-off macOS 26 Tahoe (`25G342`) donor VM, or imports an existing macOS 27 system disk.

> [!WARNING]
> **Experimental Alpha · For testing and tinkering only; not recommended for daily use.**<br>
> Pinned to target macOS `27.2.1` (`26B131`) and Tahoe donor `26.7.3` (`25G342`). The x86-64 hybrid macOS 27 environment has known compatibility quirks (such as missing sidebar icons in System Settings and instability in some apps).

## What It Does

### Assemble from your existing Tahoe VM without touching it

Everything runs inside a one-time read-only snapshot and temporary sparse disks on Windows. Your donor VM needs no disk expansion, and its disk, bootloader, and SIP settings remain untouched.

### NVMe storage, Reims GPU acceleration, and auto-boot defaults

New builds default to `NVMe` storage, daily quiet mode (`logsEnabled=false`), and automatic OpenCore boot (`showBootMenu=false`: `ShowPicker=false, Timeout=3`, booting straight into macOS without pressing `1` every time; imports preserve the imported EFI's boot menu setting unless overridden), with optional locked guest display resolution (`fixedDisplayMode`) on supporting runtimes. When prebuilt Reims Metal-over-Vulkan GPU kexts are ready, **Build from Donor** in the panel enables driver injection by default (**Import Existing Disk** and the direct CLI default to off when omitted), and stopped VMs—including older `alpha.6` builds—can switch the OpenCore boot menu, disk controller, display mode, or serial logging in one click without reinstalling.

### Zero-copy same-drive takeover, self-healing boot, and one-click cache cleanup

Same-drive builds atomically adopt the newly built QCOW2 disk without an extra `~42 GiB` NTFS copy (`zeroCopyTakeover`); booting via **Launch Safely** syncs updated Reims GPU kexts first when needed and protects your custom OpenCore image; once verified, reclaim build caches in **Cache & Temp Storage** per the card estimate (`~41.8 GiB` / `44.9 GB` from auto-downloads alone after a full online run).

## Quick Start

Before building, make sure your Windows host drive(s) have enough free space (your donor's internal disk needs no resizing; if the plugin cache folder (`<pluginDataDir>/cache/`) shares the same drive, add any uncached download size on the first run):

| Target Disk Size (`diskSizeGiB`) | **Separate** Work & Target Drives (Work / Target) | **Same** Drive for Work & Target (Zero-Copy) |
| :--- | :--- | :--- |
| `80 GiB` (Minimum / CLI default) | `152 GiB` / `120 GiB` | `152 GiB` (was `168 GiB`) |
| `100 GiB` | `172 GiB` / `120 GiB` | `172 GiB` (was `208 GiB`) |
| **`128 GiB` (Panel default)** | **`200 GiB` / `136 GiB`** | **`200 GiB` (was `264 GiB`, `-64 GiB`)** |

- **Same volume (`workDir` + `targetDir` on the same Windows drive)**: **`max(diskSizeGiB + 72, diskSizeGiB + 8, 120) GiB`**. Because plugin-built standalone `qcow2` disks use same-volume zero-copy atomic takeover (skipping the `~42 GiB` NTFS import copy), the `80 GiB` threshold drops from `168 GiB` to **`152 GiB`**, and the `128 GiB` panel default drops from `264 GiB` to **`200 GiB`** (saving **`64 GiB`**).
- **Separate volumes (`workDir` and `targetDir` on different drives)**: **`diskSizeGiB + 72 GiB`** on the independent work volume (`workDir` defaults to `<pluginDataDir>` when blank) and **`max(120, diskSizeGiB + 8) GiB`** on the independent target volume (importing an external user disk via `import` always copies so your original image is untouched).
- **Cache on the same volume**: If `<pluginDataDir>/cache/` shares a volume above, add **not-yet-downloaded cache bytes** on top of that volume's requirement; if it resides on its own drive, that drive is checked separately.

With auto-download IPSW enabled and an empty cache, expect **`~44.9 GB` (`~41.8 GiB`)** of online downloads on the first run (the 4 pinned large files total `41.78 GiB` / `~41.8 GiB` / `~44.9 GB`; if you supply a local external IPSW instead, only **`~18 GiB` (`19.3 GB`)** is downloaded and the external IPSW is not copied into the default cache; you also manually supply the `~1.10 GiB` local Tahoe KDK), plus **`~1.5–2 hours`** for the first cold build.

1. **Prepare donor & KDK**: On a macOS 26 Tahoe (`25G342`) VM with Xcode Command Line Tools, passwordless SSH, and passwordless `sudo`, run the precheck and **shut it down cleanly**, then download `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` from Apple Developer.
2. **Install & enable the plugin**: Download the built plugin package **`reims.goldengate-<version>.zip`** (with a dot—**never** download `Source code (zip)` / `reims-goldengate-<version>.zip` from the Tags page, which lacks the compiled sidecar binary, adds an extra folder layer, and fails Reims-Go's pre-install safety check with `Cannot read plugin.json manifest`) from [GitHub Releases](https://github.com/reiasu2/reims-goldengate/releases), import it locally under Reims-Go **Plugins → Installed**, and approve L3 native execution (or switch to your Reims-Go install folder in PowerShell and run `.\reims-go.exe plugin install --alpha reims.goldengate` followed by `.\reims-go.exe plugin enable --approve-high-risk reims.goldengate`; if on system `PATH`, `reims-go ...` works directly, or use `& "C:\path\to\reims-go.exe" ...`), then open **Golden Gate (macOS 27)** in the sidebar.
3. **Fill in 4 fields and build**: Under **Build from Donor**, pick **Donor VM**, **SSH User (Optional Override)**, and **Local Tahoe KDK**, turn on **Download macOS 27 IPSW Automatically** (or select **Local IPSW Firmware**), leave the rest as default, click **Build macOS 27 VM**, and keep the window open.
4. **Launch safely & clean up cache**: Once complete, click **Launch Safely** under **Installed Locked Custom OpenCore VMs** (never start directly from the main Reims-Go VM list); once verified, click **Clean All Cache** → **Confirm Clean** in **Cache & Temp Storage** at the bottom (actual space freed follows the card estimate—`~41.8 GiB` from auto-downloads alone after a full download run, plus more when other buckets are selected).

👉 **Want copy-paste SSH setup commands and every step explained? Read the [Beginner Guide](./docs/guide.md).**

```mermaid
flowchart LR
    Start["Open Golden Gate (macOS 27) Panel"] --> Mode{"Already have a macOS 27 disk?"}
    Mode -- "No (build from scratch)" --> Prep["Prepare stopped Tahoe 25G342 + local KDK"]
    Prep --> Build["Build from Donor: click Build macOS 27 VM"]
    Mode -- "Yes (disk + OpenCore / EFI)" --> Import["Import Existing Disk: click Import macOS 27 VM"]
    Build --> Launch["Click Launch Safely under Installed Locked Custom OpenCore VMs"]
    Import --> Launch
```

## Performance & Lag Mitigation

- **Lower high resolutions & lock guest display resolution (`fixedDisplayMode` / `set-vm-display-mode`)**: High resolutions such as `2560×1600` (`~15.6 MiB` per `BGRA8` buffer, roughly double `1920×1080` pixels) or unlocked HiDPI/resized windows jumping to `3840×2160` (4K, **`31.64 MiB`**) heavily tax the vGPU. If `2560×1600` feels sluggish, test lowering the VM resolution to **`1920×1080`** (**`7.91 MiB`**) or **`1440×900`** (**`4.94 MiB`**) and enable `fixedDisplayMode` so guest rendering stays locked at your chosen mode while scanout scales on the host. Requires an active `reims-vgpu` runtime advertising `display-fixed-mode` (`status.displayFixedModeSupported == true`, injecting `REIMS_VGPU_WINDOW_FIXED_MODE=1` on `launch-vm`); set during `build` / `import` / `launch-vm` or toggle while powered off via `set-vm-display-mode`.
- **Daily quiet mode vs. diagnostic serial logging (`logsEnabled` / `set-vm-logging`)**: New builds and imports default to daily quiet mode (`logsEnabled=false`), disabling high-frequency guest serial port disk writes (`reims-ctl set <name> --logs false`) while keeping host `qemu.log` startup errors and warnings intact. When diagnosing boot or kernel issues, shut down the VM cleanly and enable serial logging in one click via the panel or `set-vm-logging` (requires a runtime supporting `reims-ctl set --logs`).
- **`NVMe` storage, Liquid Glass tuning & UI flicker mitigation**: New VMs default to `NVMe` (`diskController=nvme`, with `virtio` and `ahci` also selectable, or switchable while powered off via `set-vm-disk-controller`). Inside macOS 27, open **System Settings → Accessibility → Display** and enable **Reduce transparency** (plus **Reduce motion**) to cut live backdrop blur load and mitigate intermittent semi-transparent UI flicker or dark blocks on the Dock / System Settings sidebar (associated primarily with the virtual GPU `reims-vgpu` / `metal2vulkan` compositing path—also update your Reims-Go engine, check **Inject current runtime Reims GPU kexts** in **Repair Boot** before clicking **Apply Repair**—or boot via **Launch Safely** when GPU auto-sync is indicated—to sync matching GPU kexts, and retest at fixed `1920×1080`; see [Performance & Troubleshooting](./docs/troubleshooting.md)). Allow 3–5 minutes on first desktop boot for Spotlight/Photos indexing to settle, and size VM RAM conservatively against currently available host RAM (`host.availableRAMGB`).
- **Build speed & disk-footprint optimizations**: Plugin-built standalone `qcow2` disks on the same volume use zero-copy atomic takeover (`zeroCopyTakeover: true`, skipping the `~42 GiB` NTFS import copy); the disposable `260 GiB` donor `scratch.qcow2` runs with `cache=unsafe,l2-cache-size=32M` to skip redundant temporary-disk flushes while the delivered `target.qcow2` keeps safe persistent `cache=writeback` (with `12–32 MiB` scaled L2 cache) and the original donor disk stays read-only under `snapshot=on`; consumed IPSW `.aea` ciphertexts (**`12.75 GiB`**) are deleted right after userspace/kernel production (preserving `payload/` and all `14/14` frozen input hashes); and bootstrap KDK expansion reuses an APFS-cloned read-only `Extensions` + `SystemVersion.plist` subset for `stage-kit`, saving a second **`~4.67 GiB`** `KernelDebugKit.pkg` expansion write.

## CLI & Sidecar Commands

### Shared `build` / `import` / `launch-vm` Options

- **`build` & `import` hardware/runtime parameters**: `name` (required), `operationId`, `dataRoot`, `targetDir`, `ipswPath`, `diskController` (`nvme` default, `virtio`, or `ahci`), `cpus`, `memory`, `resolution` (e.g. `1920x1080` or `1440x900`), `gpu`, `injectReimsGPU` (default `false` in CLI / `import` → `vmware-svga`; `true` in panel **Build from Donor** when prebuilt kexts are ready → `reims-vgpu`), **`fixedDisplayMode`** (`bool`, default `false`—persists locked guest pixel mode in `.reims-go-custom-opencore.json`; effective only on Reims vGPU (`reims-vgpu`) VMs, so pass `injectReimsGPU=true` in CLI / `import`, and applied by `launch-vm` when the runtime supports `display-fixed-mode`), **`logsEnabled`** (`bool`, default `false`—diagnostic serial logging off and daily quiet mode on by default; `true` enables diagnostic serial logging), **`showBootMenu`** (`bool`, optional—on `build`, defaults to `false` when omitted for automatic boot with `ShowPicker=false, Timeout=3` without modifying the Tahoe donor snapshot EFI; on `import`, omitted preserves the imported EFI's existing `ShowPicker`/`Timeout` unchanged, while explicit `false` or `true` patches `ShowPicker=false, Timeout=3` or `ShowPicker=true, Timeout=15`), `start` (`bool`), and `wait` (`false` over RPC, `true` in direct CLI).
- **`launch-vm` parameters**: `name` (required), optional `dataRoot`, and optional **`fixedDisplayMode`** (`bool`—when supplied on a cleanly stopped VM, atomically updates `.reims-go-custom-opencore.json` before starting and reports `fixedDisplayModeApplied`; when omitted, reuses the VM's saved `fixedDisplayMode` preference; toggle `logsEnabled` while stopped via `set-vm-logging`).

### PowerShell CLI Examples

**1. Direct Foreground CLI (`reims-goldengate.exe` — required for long `build` / `import` jobs; replace `$root`, names, and paths with your own; CLI omits `diskSizeGiB` → `80` GiB and `injectReimsGPU` → `false`)**:

```powershell
$root = 'D:\Data\reims-go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.8\bin\reims-goldengate.exe'

& $gg --data-dir $dir status                                                               # Check environment, runtime capabilities & cache status
& $gg --data-dir $dir build name=macos-goldengate donorName=Tahoe sshUser=admin `
  downloadIPSW=true 'kdkPath=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' `
  diskSizeGiB=128 diskController=nvme resolution=1920x1080 fixedDisplayMode=true `
  logsEnabled=false showBootMenu=false injectReimsGPU=true                                 # Build from a stopped donor (showBootMenu defaults to false)
& $gg --data-dir $dir import name=ImportedGG 'diskPath=D:\VM\disk.qcow2' 'efiDir=D:\VM\boot' `
  diskController=nvme fixedDisplayMode=true logsEnabled=false injectReimsGPU=true          # Import disk (efiDir = parent folder containing EFI\)
& $gg --data-dir $dir launch-vm name=macos-goldengate fixedDisplayMode=true                # Persist fixed display mode (stopped) & launch safely
& $gg --data-dir $dir set-vm-boot-menu name=macos-goldengate showBootMenu=false            # Toggle OpenCore boot menu (VM must be stopped)
& $gg --data-dir $dir set-vm-display-mode name=macos-goldengate fixedDisplayMode=true      # Toggle fixed guest resolution (VM must be stopped)
& $gg --data-dir $dir set-vm-logging name=macos-goldengate logsEnabled=true                # Toggle diagnostic serial log (VM must be stopped)
& $gg --data-dir $dir clear-cache scopes=downloads,partial                                 # Clean download & partial caches (no spaces)
```

**2. Host CLI (`reims-go plugin run` — only for fast synchronous commands completing within 30 seconds)**:

```powershell
reims-go plugin run reims.goldengate status
reims-go plugin run reims.goldengate launch-vm name=macos-goldengate
reims-go plugin run reims.goldengate set-vm-boot-menu name=macos-goldengate showBootMenu=false
reims-go plugin run reims.goldengate set-vm-disk-controller name=macos-goldengate diskController=nvme
reims-go plugin run reims.goldengate set-vm-display-mode name=macos-goldengate fixedDisplayMode=true
reims-go plugin run reims.goldengate set-vm-logging name=macos-goldengate logsEnabled=false
reims-go plugin run reims.goldengate repair-opencore name=macos-goldengate
reims-go plugin run reims.goldengate clear-cache scopes=downloads,partial
```

> - **Stopped-VM requirement**: `set-vm-boot-menu`, `set-vm-disk-controller`, `set-vm-display-mode`, `set-vm-logging`, and `repair-opencore` (plus passing `fixedDisplayMode=...` on `launch-vm`) all require the target VM to be **cleanly powered off (`stopped`, no active QEMU PID, and no saved suspend state)**.
> - **OpenCore boot menu & `Recovery 26.7.3`**: Starting in `0.1.0-alpha.8`, newly built VMs skip the OpenCore menu automatically (`ShowPicker=false, Timeout=3`), and older VMs (such as `alpha.6` builds) can switch while stopped via the panel card or `set-vm-boot-menu`. To enter `Recovery 26.7.3`, press `Esc` or `0` early at startup (or enable the 15-second menu with `showBootMenu=true` while stopped) and select `Recovery 26.7.3` in the OpenCore menu—if it is not shown (`HideAuxiliary=true` on some imported or older EFIs), press `Space` in the menu to show auxiliary entries. **Never** run standard VM `update-opencore` on a Golden Gate VM, or it will overwrite macOS 27's BootKC-bound custom EFI.
> - **`efiDir` folder level**: Pass the **parent folder that contains the `EFI` subfolder** (such as `D:\VM\boot` above, where `EFI\BOOT\BOOTx64.efi`, `EFI\OC\OpenCore.efi`, `EFI\OC\config.plist`, and—for import—`EFI\OC\Kexts\HaoExec.kext` live under it); never pass the inner `D:\VM\boot\EFI` folder itself, or the plugin will look for another nested `EFI` and fail.
> - **Timeout note**: Stock `reims-go plugin run` enforces a 30-second single-command timeout and terminates its one-shot sidecar on exit. Always run long `build` / `import` jobs from the sidebar panel or the direct `reims-goldengate.exe` foreground CLI above.

### Sidecar Commands (All 14 Commands)

| Command ID | Mode | Arguments, Preconditions & Return Fields |
| :--- | :--- | :--- |
| `status` | Sync | Optional `dataRoot`. Returns `supported`, `runtimeCommit`, `displayFixedModeSupported`, `prebuiltKextsReady`, the 7 input precheck fields, `spaceBudget` (`sameVolumeUsesZeroCopy: true`), `cacheSummary`, `host` (`availableRAMGB`), `donors`, `lockedVMs` (including `fixedDisplayMode`, `logsEnabled`, `showBootMenu`, `canChangeBootMenu`, `canChangeLogging`, `canChangeDiskController`), and current-process `activeOperation`. |
| `pick-path` | Sync | Required `kind` (`file` or `dir`); optional `title`, `filter`, `initialPath`. Opens a native Windows picker dialog and returns `path`, `name`, `canceled`. |
| `inspect-ipsw` | Sync | Required `ipswPath`. Reads Restore IPSW `BuildManifest` metadata and returns `name`, `sizeBytes`, `version`, `build`, `supported`, `reason`. |
| `build` | Async RPC / Sync `wait=true` | Shared hardware/runtime args (including `fixedDisplayMode`, `logsEnabled`, `showBootMenu` defaulting to `false`, `diskController`) + required `name`, `donorName`; optional `sshUser`, `sshKeyPath`, `downloadIPSW`, `ipswPath`, `kdkPath`, `releaseManifestPath`, `releaseSigPath`, `allowUnsignedRelease`, `diskSizeGiB` (`>= 80`; `80` default in CLI, `128` in panel), `workDir`. `operation.result` includes `fixedDisplayMode`, `logsEnabled`, `showBootMenu`, and `zeroCopyTakeover`. |
| `import` | Async RPC / Sync `wait=true` | Shared hardware/runtime args (including `fixedDisplayMode`, `logsEnabled`, optional `showBootMenu` preserving imported EFI picker settings when omitted, `diskController`) + required `name`, `diskPath`, and at least one of `openCorePath` or `efiDir` (parent folder containing `EFI/`); optional `ovmfDir`, `ipswPath`. `operation.result` includes `fixedDisplayMode`, `logsEnabled`, and `showBootMenu`. |
| `operation-status` | Sync | Optional `operationId` (omitted returns current process's active task and resets the 5-minute host idle timer; explicit `operationId` reads `<pluginDataDir>/operations/<id>.json` across processes). |
| `cancel` | Sync (owner-only) | Required `operationId`. Requests cooperative cancellation in the owning process and cleans up donor sessions and staging directories. |
| `launch-vm` | Sync | Required `name`; optional `dataRoot`, `fixedDisplayMode` (`bool`, persisted while stopped before booting when provided). Syncs Reims GPU kexts if needed, verifies/restores locked OpenCore, injects `REIMS_VGPU_WINDOW_FIXED_MODE=1` when `fixedDisplayMode` is enabled and supported, and returns `ok`, `started`, `name`, `restored`, `gpuSynced`, `fixedDisplayModeApplied`, `error`. |
| `set-vm-disk-controller` | Sync | Required `name`, `diskController` (`nvme` / `virtio` / `ahci`); optional `dataRoot`. **VM must be stopped (no PID, not suspended)** on a runtime supporting `reims-ctl set --disk-controller`. Returns `ok`, `name`, `diskController`, `previousDiskController`. |
| `set-vm-display-mode` | Sync | Required `name`, `fixedDisplayMode` (`bool`); optional `dataRoot`. **Locked Golden Gate VM must be stopped (no PID, not suspended)**; atomically updates `.reims-go-custom-opencore.json` for the next cold boot. Returns `ok`, `name`, `fixedDisplayMode`, `supportedByRuntime`. |
| `set-vm-logging` | Sync | Required `name`, `logsEnabled` (`bool`); optional `dataRoot`. **VM must be stopped (no PID, not suspended)** on a runtime supporting `reims-ctl set <name> --logs <true/false>`. Returns `ok`, `name`, `logsEnabled`, `previousLogsEnabled`. |
| `set-vm-boot-menu` | Sync | Required `name`, `showBootMenu` (`bool`: `false` → auto-boot `ShowPicker=false, Timeout=3`; `true` → 15s menu `ShowPicker=true, Timeout=15`). **Locked Golden Gate VM must be stopped (no PID, not suspended)** with saved `.reims-go-efi/EFI/OC/config.plist` (never touches system disk or `OVMF_VARS.fd`). Returns `ok`, `name`, `showBootMenu`, `previousShowBootMenu`, `timeout`. |
| `clear-cache` | Sync | Required `scopes` (`downloads`, `partial`, `generated`, `staleWorkspaces`, `all`). Deletes selected buckets strictly inside `<pluginDataDir>` when idle (never touching manual KDKs, registered VMs, or external paths) and returns `ok`, `freedBytes`, `removedCount`, `removed`, `cacheSummary`. |
| `repair-opencore` | Sync | Required `name`; optional `openCorePath`, `efiDir` (parent folder containing `EFI/`), `injectReimsGPU`, `dataRoot`. **Locked VM must be stopped**; restores or rebuilds locked `opencore.qcow2` and `.reims-go-custom-opencore.backup.qcow2`. |

## Building from Source

Requires Windows x64, Go 1.26+, Node.js (for inlining panel assets into `panel/index.html` and running panel unit tests), and stock `reims-go` (`pluginApi ^1.2.0`):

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
reims-go plugin pack --out .\reims.goldengate-0.1.0-alpha.8.zip $stage
reims-go plugin install .\reims.goldengate-0.1.0-alpha.8.zip
reims-go plugin enable --approve-high-risk reims.goldengate
```

## Documentation

| Document | Audience | What's Inside |
| :--- | :--- | :--- |
| [**Beginner Guide**](./docs/guide.md) | First-time users | 1-minute precheck, disk space table, copy-paste Windows/macOS passwordless SSH setup, 4-field build walkthrough, first-boot smoothness tips, and disk import |
| [**Performance & Troubleshooting**](./docs/troubleshooting.md) | Users seeing lag or errors | One-click `NVMe` upgrade for older VMs, Liquid Glass tuning, symptom-by-symptom `GG_*` error fixes, boot recovery, and diagnostics collection |
| [**Technical Reference**](./docs/reference.md) | Power users & contributors | Ephemeral donor isolation, pinned SHA-256 manifest table, exact space formulas, CLI/JSON-RPC reference, and building/packing from source |

## Disclaimer & License

- This plugin bundles and redistributes **no** Apple system images, KDKs, kexts, or proprietary assets; all Apple inputs are obtained directly by you and stay strictly on your local machine. Apple's macOS license permits virtualization only on Apple hardware—do not use this beyond personal study and research.
- Licensed under [Apache-2.0](./LICENSE) and provided "as is".
- Thanks to [lythka/hao-patcher](https://github.com/lythka/hao-patcher), [Nwflower/Reims-Go](https://github.com/Nwflower/Reims-Go), [steelbrain/reims-vgpu](https://github.com/steelbrain/reims-vgpu), [Dortania PatcherSupportPkg](https://github.com/dortania/PatcherSupportPkg), and [Acidanthera OpenCorePkg](https://github.com/acidanthera/OpenCorePkg).

<p align="center"><sub>This plugin is not affiliated with Apple Inc. macOS is a registered trademark of Apple Inc.</sub></p>
