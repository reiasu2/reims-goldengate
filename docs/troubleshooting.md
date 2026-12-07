<p align="center">
  <a href="../README.md">← Back to Home</a> · <strong>English</strong> · <a href="./troubleshooting.zh-CN.md">简体中文</a> · <a href="./guide.md">Beginner Guide</a> · <a href="./reference.md">Technical Reference →</a>
</p>

# Golden Gate (macOS 27) Performance & Troubleshooting

This page organizes performance tuning steps, symptom-based fixes for common errors, a complete error code reference, and issue-reporting instructions around what you actually see on screen.

---

## 1. Fixing UI Lag, Frame Drops, or Sluggish Input

If dragging windows drops frames, menus feel heavy, or disk I/O feels slow in macOS 27, apply these adjustments in order of impact:

### 1. Switch Disk Controller to `NVMe` (No Rebuild Needed for Older VMs)

VMs created with earlier plugin builds (`alpha.4` / `alpha.5`) may still use legacy `AHCI` (SATA) storage. Starting in `0.1.0-alpha.6`, new builds and imports default to **`NVMe`**, and existing VMs can switch in one click while powered off:

1. Shut down macOS 27 cleanly from the Apple menu and confirm its badge reads **Stopped** (not **Running** and not **Suspended**).
2. Open **Golden Gate (macOS 27)** in the Reims-Go sidebar and scroll to the **Installed Locked Custom OpenCore VMs** card.
3. Set the VM's **Disk controller** dropdown to **NVMe** (recommended balance of compatibility and speed) or experimental **VirtIO**, then click **Switch**.
4. Once switching succeeds, boot the VM via **Launch Safely**.

> [!NOTE]
> If your active `reims-vgpu` runtime is an older build whose `reims-ctl` does not yet support `--disk-controller`: clicking **Switch** on an existing stopped VM fails directly as unsupported (without falling back), whereas new builds and imports keep whichever controller the runtime actually creates and show **Disk controller fell back to AHCI** on the result card only when a different controller is detected. Update your `reims-vgpu` runtime in Reims-Go to select and switch controllers normally.

### 2. Lower Display Resolution, Lock Guest Pixels & Ease Liquid Glass Blur Load

High resolutions (`2560 × 1440 (QHD)`, `2560 × 1600 (Retina)`, or `3840 × 2160 (4K UHD)`) multiply composite pixel area—for example, `2560 × 1600` renders ~4.10 million pixels per frame (`~15.6 MiB` per fullscreen `BGRA8` buffer, roughly double `1920 × 1080`'s ~2.07 million pixels / `7.91 MiB`)—and combine with macOS 27 **Liquid Glass** real-time backdrop blur and large texture copies to heavily tax the vGPU.

1. **Test `1920 × 1080` or `1440 × 900` first when `2560 × 1600` lags**: If a VM feels noticeably sluggish at `2560 × 1600` or higher, lower its display resolution to **1920 × 1080 (Recommended · Full HD)** or **1440 × 900 (Low-load smooth)**. Note that `fixedDisplayMode` locks the guest to its *configured* pixel mode—if the VM itself is configured at `2560 × 1600`, you still need to lower the resolution to halve the per-frame pixel workload.
2. **Lock guest display resolution (`fixedDisplayMode` / `set-vm-display-mode`)**: On HiDPI monitors or resized windows, unlocked guest displays can jump to `3840 × 2160` (4K), inflating a single fullscreen `BGRA8` working buffer to `31.64 MiB`. On an active `reims-vgpu` runtime supporting `display-fixed-mode` (effective on Reims GPU-injected `reims-vgpu` VMs), enable **Lock guest display resolution** (`fixedDisplayMode=true`) during build/import, or power the VM **completely off** and click **Lock Pixels** under **Runtime options** on the **Installed Locked Custom OpenCore VMs** card (or run `set-vm-display-mode`, taking effect on the next cold boot via **Launch Safely**) to keep guest rendering fixed at `1920 × 1080` (`7.91 MiB`) or `1440 × 900` (`4.94 MiB`) with host-side scaling, while keeping diagnostic serial logging off (`logsEnabled=false`).
3. **Turn down live backdrop blur inside macOS**: In your macOS 27 VM, open **System Settings → Accessibility → Display** and enable **Reduce transparency** (and optionally **Reduce motion**).

### 3. Wait 3–5 Minutes on First Desktop Boot for Background Indexing

During the first few minutes after finishing Setup Assistant, macOS runs heavy **Spotlight** indexing, **Photos** library analysis, and **iCloud** sync in the background—all competing for vCPU time and initial sparse `qcow2` / APFS disk writes.

- Let the desktop sit idle for **3–5 minutes** until CPU and disk activity settle before judging UI smoothness.
- Removing the desktop Photos widget and deferring heavy cloud sync accounts during initial testing also helps.

### 4. Keep Host RAM Headroom & Sync Runtime GPU Drivers

1. **Size VM RAM against currently available host RAM**: When choosing **Memory**, check the panel's reported *available* host RAM rather than total installed RAM alone, and stay around half or less of currently free physical memory (especially alongside browsers, IDEs, or other VMs) so Windows paging never starves QEMU's vGPU and I/O threads.
2. **Confirm hardware GPU acceleration is active**: Keep **Inject Reims GPU Kexts** enabled on new builds and leave **Graphics Adapter** on **Auto-select best GPU** (or select your dedicated Vulkan GPU) so macOS uses `ReimsGraphics` acceleration rather than `vmware-svga` software fallback.
3. **Update the runtime and let `Launch Safely` sync GPU kexts**: Updating the `reims-vgpu` runtime in Reims-Go brings newer QEMU WHPX doorbell, MMIO fast-path, and Windows AIO / IOThread optimizations; whenever a VM shows **GPU driver auto-syncs on launch**, clicking **Launch Safely** automatically syncs the active runtime's prebuilt Reims GPU kexts.

### 5. Keep Daily Quiet Mode On & Enable Diagnostic Serial Logging Only When Debugging

New builds and imports default to **daily quiet mode** (`logsEnabled=false`), turning off high-frequency guest serial port disk writes (`reims-ctl set <name> --logs false`) to avoid continuous serial I/O overhead while keeping host `qemu.log` startup errors and warnings intact:

- **Switch older VMs to quiet mode**: If an existing VM card shows **Serial log** active, shut the VM down cleanly until **Stopped** (no active PID and not suspended) and click **Disable Serial Log** under **Runtime options** (or run `set-vm-logging` with `logsEnabled=false`) to switch to **Quiet mode**.
- **Temporarily enable serial logs for boot/kernel debugging**: When diagnosing early boot hangs, black screens, or kernel panics, power the VM **completely off** first, then click **Enable Serial Log** under **Runtime options** on the card or run `set-vm-logging` with `logsEnabled=true` (requires a runtime supporting `reims-ctl set --logs`; see [Technical Reference](./reference.md) for full CLI and RPC parameters), and turn it back off once troubleshooting is done.

### 6. Mitigating UI Flicker or Dark/Tinted Blocks on Semi-Transparent Surfaces (Dock / Sidebar)

If semi-transparent **Liquid Glass** areas such as the **Dock** or **System Settings sidebar** intermittently flicker, turn dark, or show rectangular color blocks (while wallpaper, menu bar text, and icons remain intact), this symptom is primarily associated with macOS 27 semi-transparent backdrop compositing on the virtual GPU (`reims-vgpu` / `metal2vulkan`):

1. **Enable Reduce transparency in the guest**: Open macOS **System Settings → Accessibility → Display** and turn on **Reduce transparency** (you can also enable **Reduce motion**).
2. **Update the Reims-Go engine & sync matching GPU kexts**: Update your active `reims-vgpu` runtime/engine in Reims-Go, shut down the macOS 27 VM cleanly, and run **Repair Boot** in Golden Gate (with **Inject current runtime Reims GPU kexts** checked, or boot via **Launch Safely** when GPU auto-sync is indicated) so guest `ReimsGraphics` / `Graft` / `RgfxGate` drivers match the host runtime.
3. **Retest at fixed `1920 × 1080`**: Lower resolution to `1920 × 1080` with **Lock guest display resolution** (`fixedDisplayMode=true`) enabled and serial logging off (`logsEnabled=false`), then retest.
4. **If flicker still reproduces**: Collect your Reims-Go & `reims-vgpu` engine version/commit, physical GPU model and Windows driver version, `<vmDir>/logs/qemu.log`, and a short screen recording of the symptom when filing an issue.

---

## 2. Common Issues & Errors by Symptom

### 1. Importing Plugin `.zip` Fails with `Cannot read plugin.json manifest`

- **Symptom**: Importing a downloaded `.zip` under Reims-Go **Plugins → Installed** is rejected immediately by pre-install safety checks with `Cannot read plugin.json manifest`.
- **Cause**: You downloaded GitHub's auto-generated `Source code (zip)` archive from the **Tags** page (named `reims-goldengate-<version>.zip` with a hyphen) instead of the packaged release asset. Source archives lack the compiled `bin/reims-goldengate.exe` sidecar and wrap everything inside an extra top-level folder.
- **Fix**: Open the [GitHub Releases](https://github.com/reiasu2/reims-goldengate/releases) page and download the built plugin package **`reims.goldengate-<version>.zip`** (**with a dot**, e.g. `reims.goldengate-0.1.0-alpha.8.zip`) under **Assets**, then import that `.zip` directly without unzipping it.

### 2. Donor VM Missing from Dropdown ("No stopped donor VM found")

- **Symptom**: Under **Build from Donor**, the **Donor VM** dropdown is empty and the top pill shows **None**.
- **Cause**: Only stopped VMs that pass donor prechecks appear—your macOS 26 Tahoe VM is filtered out if it is **Running** or **Suspended**, still has installer media attached, has networking disabled, does not use the built-in x86-64 macOS driver (or has a non-x86-64 architecture), or is itself a locked custom-OpenCore Golden Gate VM.
- **Fix**:
  1. In the main Reims-Go window, resume the Tahoe donor if suspended and shut it down cleanly from the macOS Apple menu until stopped; also confirm installer media is ejected, VM networking is enabled, and the VM uses the built-in x86-64 macOS driver.
  2. Return to **Golden Gate (macOS 27)** and click **Refresh** in the top-right corner so it appears under **Donor VM**.

### 3. Error `GG_DONOR_ACCESS` (SSH Unreachable, Key Rejected, or `sudo` Requires Password)

- **Symptom**: The build stops during **Prepare** with `GG_DONOR_ACCESS` in the error details.
- **Cause**: Windows is missing `ssh` on `PATH`; Remote Login (SSH) is off on the donor or did not respond within 5 minutes; **SSH User (Optional Override)** does not match the guest account; your public key is missing from `~/.ssh/authorized_keys` or has overly broad file permissions; **Local SSH Private Key Path (Optional)** points to a missing file or a passphrase-protected key not loaded into `ssh-agent`; or passwordless `sudo` is not configured, so `sudo -n true` requires a password and exits immediately with a non-interactive check error (without waiting for password input).
- **Fix**:
  1. Boot the Tahoe donor VM, enable **System Settings → General → Sharing → Remote Login**, and first **run in the macOS donor Terminal** the **strictly single-line** command below (Terminal pauses at `Paste Windows SSH public key, then press Enter:` waiting for your key so copying commands never overwrites the clipboard or swallows later lines):
     ```sh
     mkdir -p ~/.ssh && printf 'Paste Windows SSH public key, then press Enter: ' && IFS= read -r k && [ -n "$k" ] && printf '%s\n' "$k" >> ~/.ssh/authorized_keys && chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys && echo "$USER ALL=(ALL) NOPASSWD: ALL" | sudo tee /etc/sudoers.d/goldengate >/dev/null && sudo chmod 440 /etc/sudoers.d/goldengate
     ```
  2. **Run in Windows PowerShell (works in both 5.1 and 7)** below to verify `ssh`/`git`, generate an unencrypted key if needed (**press Enter twice** at the passphrase prompts to leave it empty), and copy the public key to your clipboard; then switch back to the waiting macOS Terminal, press `Command+V` to paste the key and press Enter, and enter your macOS login password once when prompted (if shared clipboard is off, run `Get-Content "$HOME\.ssh\id_ed25519.pub"` in PowerShell to print the key line and manually copy/enter it at the waiting prompt or into `~/.ssh/authorized_keys`; if using another key, copy its `.pub` and pick the paired private key in the panel):
     ```powershell
     ssh -V; git --version
     if (!(Test-Path "$HOME\.ssh\id_ed25519.pub")) { ssh-keygen -t ed25519 -f "$HOME\.ssh\id_ed25519" }
     Get-Content "$HOME\.ssh\id_ed25519.pub" | Set-Clipboard
     ```
  3. **Run in the macOS donor Terminal**: `whoami && sudo -k && sudo -n true` (`sudo -k` clears any cached password timestamp first) to confirm passwordless `sudo` and verify the first-line username matches **SSH User (Optional Override)** (note: this command only verifies passwordless `sudo` for the current account; confirming public-key login requires opening an actual non-interactive `ssh -o BatchMode=yes` session), then **shut down** the donor VM cleanly and retry.

### 4. Error `GG_DONOR_IDENTITY` or `GG_DONOR_CLT` (Wrong Donor Build or Missing Xcode Tools)

- **Symptom**: Connecting to the donor aborts with `GG_DONOR_IDENTITY` or `GG_DONOR_CLT`.
- **Cause**: `GG_DONOR_IDENTITY` means the donor guest is not x86-64 macOS 26 Tahoe `26.7.3` (build `25G342`). `GG_DONOR_CLT` means Apple Xcode Command Line Tools are missing or the `clang` / `ld` / `llvm-objdump` / `codesign` / `git` smoke check failed (note: you do **not** need to install Python manually on the donor; the plugin bridges standalone `CPython 3.14.10` automatically).
- **Fix**:
  1. Boot the donor VM and **run in the macOS donor Terminal** to check the OS build and install Command Line Tools:
     ```sh
     sw_vers
     xcode-select --install
     ```
  2. Once installation finishes, **run in the macOS donor Terminal** under the same SSH user:
     ```sh
     sudo -k && sudo -n true && xcode-select -p && xcrun --find clang && xcrun --find clang++ && xcrun --find ld && xcrun --find llvm-objdump && xcrun --sdk macosx --show-sdk-path && command -v codesign && git --version
     ```
  3. Confirm every command succeeds with `BuildVersion` `25G342`, then **shut down** the donor VM cleanly and start the build again.

### 5. Error `GG_SPACE` (Insufficient Free Disk Space)

- **Symptom**: Preflight blocks the build or an active build stops with `GG_SPACE`.
- **Cause**: The Windows host drive holding **Work Directory** (defaults to `<pluginDataDir>` when left blank), **Target Directory**, or `<pluginDataDir>/cache/` does not have enough free space (the work volume must also keep at least `2 GiB` free throughout donor assembly). Your donor VM's own internal root disk **never** needs resizing.
- **Fix**:
  1. Check your host drives' free space against the exact preflight requirements below:

     | Target Disk Size (`diskSizeGiB`) | **Separate Drives** (Work Drive / Target Drive) | **Same Drive** (Zero-Copy Takeover) |
     | :--- | :--- | :--- |
     | `80 GiB` (Minimum / CLI default) | `152 GiB` / `120 GiB` | `152 GiB` |
     | `100 GiB` | `172 GiB` / `120 GiB` | `172 GiB` |
     | `128 GiB` (**Panel default**) | `200 GiB` / `136 GiB` | `200 GiB` |

  2. The same-drive thresholds above rely on same-volume zero-copy atomic takeover for plugin-built `qcow2` system disks (`max(diskSizeGiB + 72, diskSizeGiB + 8, 120) GiB`): if the plugin cache folder (`<pluginDataDir>/cache/`) shares that drive and is not downloaded yet, add any uncached download size on the first run (in Default Build mode with an empty cache: `41.78 GiB` / `~41.8 GiB` across all 4 core downloads with auto-IPSW on, or `~17.95 GiB` across the remaining 3 items with an external local IPSW that is not copied into cache; custom Release Manifest mode skips default PSP and Tahoe installer downloads; a separate cache drive is checked independently); importing an external disk via **Import Existing Disk** (which always copies to preserve your original file) or falling back to copy when same-volume takeover conditions are not met still requires extra space for the copied disk file.
  3. Click **Browse** next to **Work Directory** or **Target Directory** to place them on spacious SSD drives (putting work and target folders on separate drives lowers single-drive requirements), or remove eligible plugin-internal **Stale temp workspaces** under **Cache & Temp Storage** (note: the card scans only top-level `<pluginDataDir>/goldengate-*` folders with a zero-byte `.goldengate-workspace` marker that pass safety checks—if **Work Directory** was moved to an external drive, or the VM inventory is unreadable / a path is protected, they will not be listed; see [Section 2.12 full cleanup conditions below](#12-reclaiming-tens-of-gb-of-disk-space-safely-after-building)).

### 6. Error `GG_KDK_HASH`, `GG_IPSW_HASH`, or `GG_PSP_DOWNLOAD` (Wrong Build or Corrupted Download)

- **Symptom**: **Download** or **Prepare** fails with `GG_KDK_HASH`, `GG_KDK_PAYLOAD`, `GG_IPSW_HASH`, `GG_PSP_DOWNLOAD`, `GG_PSP_HASH`, or `GG_DONOR_PYTHON`.
- **Cause**: The selected KDK is not build `25G342` or its DMG is truncated; `GG_IPSW_HASH` means a local IPSW is missing/unreadable, has unsupported `BuildManifest` metadata, or failed SHA-256 verification—or an automatic IPSW download failed mid-transfer or failed SHA-256 verification; `GG_PSP_DOWNLOAD`, `GG_PSP_HASH`, or `GG_DONOR_PYTHON` indicates a download or verification failure on `Universal-Binaries.dmg` or standalone `CPython 3.14.10`.
- **Fix**:
  - **Read the exact error message first**: On `GG_IPSW_HASH`, check technical details to see whether it points to a local file/metadata issue or an automatic download transfer failure before deciding whether to inspect the local file or retry the network.
  - **Check your KDK**: Make sure the file downloaded from [developer.apple.com/download/all/?q=25G342](https://developer.apple.com/download/all/?q=25G342) is `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (build `25G342`, `~1.10 GiB`). Re-download and re-select it under **Local Tahoe KDK** if corrupted.
  - **Check your local IPSW**: Click **Inspect IPSW** in the panel to confirm `Supported IPSW: macOS 27.2.1 (26B131) · <size>`. Delete a missing/truncated copy and re-select an intact IPSW, or turn on **Download macOS 27 IPSW Automatically**.
  - **Retry to resume**: Automatic downloads use `.part` HTTP `Range` resume and automatically discard hash-mismatched fragments. Check connectivity to Apple CDN / GitHub Releases and click **Build macOS 27 VM** again to resume (if legacy `<pluginDataDir>/cache/source-inputs/` holds a corrupted `Universal-Binaries.dmg`, delete that file).

### 7. Error `GG_DISK_IDENTITY`, `GG_FIRMLINK_TOOL`, `GG_BOOTSTRAP_KC`, `GG_FINAL_BIND`, or `GG_KEXT_SIGNATURE`

- **Symptom**: **Prepare** or **Assemble** aborts with one of the disk, firmlink, kernel collection, or signature error codes above.
- **Cause & Fix**:
  - **`GG_DISK_IDENTITY`**: Pre-format 256-bit per-session disk sector marker verification could not uniquely identify `scratch.qcow2` and `target.qcow2` (aborting safely with **zero disk writes**). Ensure the stopped donor VM has at least two free ICH9 AHCI SATA ports (no extra manually attached SATA disks), no existing `/Volumes/GGScratch` volume, and ejected installer media, and never hot-plug disks during a build.
  - **`GG_FIRMLINK_TOOL`**: Compiling or running the APFS firmlink helper `common/fl` failed (e.g. `rc=137` / `amfid` rejection), or the pre-assembly private `2 GiB` APFS System/Data volume-group `set`/`get` probe failed inside the ephemeral snapshot session (for example, if a non-standard or Vaulted donor OpenCore prevented temporary `donor-opencore.qcow2` NVRAM flags from taking effect). Do **not** hunt for removed `lythka/hao-assets` (`404`) links and do **not** disable SIP on your permanent donor disk; use a clean stock Reims-Go x86-64 Tahoe `25G342` donor VM with Xcode Command Line Tools installed.
  - **`GG_BOOTSTRAP_KC` / `GG_FINAL_BIND` / `GG_KEXT_SIGNATURE`**: Linking/binding `BootKernelExtensions.kc` or verifying `IntelCommpage.kext` / exported EFI kext signatures failed. Confirm the donor System volume has no third-party kernel patches, both the `25G342` KDK and `26B131` IPSW are unmodified, and host drives have ample free space without external tools altering staging files, then retry cleanly.

### 8. Build Disconnected, Panel Closed, or PC Slept ("Interrupted")

- **Symptom**: The panel shows **Interrupted {name}** (`status: "interrupted"`), or running `reims-go plugin run reims.goldengate build ...` exits immediately with `sidecar shutdown`.
- **Cause**: Reims-Go was closed, you navigated away from **Golden Gate (macOS 27)** for over 5 minutes (triggering idle sidecar reclamation), Windows entered Sleep/Hibernate, or `build` was invoked via `reims-go plugin run` (which enforces a 30-second timeout and tears down its one-shot sidecar on exit).
- **Fix**:
  1. Check **Installed Locked Custom OpenCore VMs** and the Reims-Go VM list first—if the VM already finished registering, simply click **Launch Safely** instead of rebuilding.
  2. Otherwise, temporarily set Windows Sleep/Hibernate to **Never**, optionally clean eligible plugin-internal **Stale temp workspaces** under **Cache & Temp Storage** (the card scans only top-level `<pluginDataDir>/goldengate-*` folders with a zero-byte `.goldengate-workspace` marker that pass safety checks—external **Work Directory** folders or entries blocked by an unreadable VM inventory / path protection are not listed; see [Section 2.12 full cleanup conditions below](#12-reclaiming-tens-of-gb-of-disk-space-safely-after-building)), and click **Back to Edit** to retry—**verified downloads and `.part` partial files are reused and resumed automatically without re-downloading tens of GB**.
  3. To run unattended without keeping the GUI panel open, **run in Windows PowerShell** using the direct foreground `reims-goldengate.exe build ...` CLI (see the [Technical Reference](./reference.md)).

### 9. Started VM from Main Reims-Go List & Overwrote Custom OpenCore

- **Symptom**: Starting the VM from the main Reims-Go VM list (or `reims-go vm start`) ran standard boot prep and overwrote `opencore.qcow2`, leaving macOS 27 unable to boot or showing **Boot overwritten · Auto-restores on launch** on the VM card.
- **Fix**:
  1. Stop the VM first.
  2. Open **Golden Gate (macOS 27)** in the sidebar and click **Launch Safely** on the VM's card under **Installed Locked Custom OpenCore VMs**—when Reims GPU kexts need syncing, the plugin first runs the GPU kext repair/rebuild sync branch (which can rebuild from saved `.reims-go-efi` and aborts launch first if sync fails), and then verifies and restores locked OpenCore from `.reims-go-custom-opencore.backup.qcow2` before booting.
  3. To repair manually via **Repair Boot** on the card: the panel allows leaving external paths blank and clicking **Apply Repair** only when `backupReady` is true (a backup file or saved `.reims-go-efi` exists—note that `.reims-go-efi` is saved only when build or import actually prepares an EFI tree, so VMs imported from an OpenCore image alone with GPU injection off do not have it) or when **Inject current runtime Reims GPU kexts** is checked with active runtime prebuilt kexts ready (if the card shows **No backup** without ready GPU injection checked, select an external source first). Note how the backend resolves blank inputs: with GPU injection unchecked, an existing backup file is always tried first (if that backup file is corrupted, repair errors out instead of falling back to `.reims-go-efi`—explicitly select a fresh **OpenCore Image (.qcow2 / .img / .raw)** or **EFI Directory**—choosing the parent folder containing `EFI`—or rebuild with GPU injection checked when readable `.reims-go-efi` / image inputs and runtime kexts are ready), falling back to `.reims-go-efi` only when the backup file is absent and `.reims-go-efi` exists; blank GPU-injected rebuilds likewise require readable `.reims-go-efi`, a valid backup, or current `opencore.qcow2` (CLI `repair-opencore` uses the same backend rules).

### 10. Older VM Stops at OpenCore Boot Menu (Needs Manual `1`), or How to Enter `Recovery 26.7.3`

- **Symptom**: An existing VM built with an earlier version (such as `alpha.6`) pauses at `OpenCore Boot Menu` on startup and requires pressing `1`, or an auto-booting `0.1.0-alpha.8`+ VM needs to enter `Recovery 26.7.3`.
- **Cause & Behavior**: Starting in `0.1.0-alpha.8`, newly built Golden Gate VMs default to skipping the OpenCore boot menu (`Misc.Boot.ShowPicker=false`, `Misc.Boot.Timeout=3`) and boot straight into macOS; VMs built on earlier releases (or imported EFIs with `ShowPicker=true`) keep their saved picker setting until toggled.
- **Fix**:
  1. **Enable automatic boot on older VMs (no reinstall needed)**: Shut down the VM cleanly (`stopped`, not suspended), then toggle **OpenCore boot menu** off on its card under **Installed Locked Custom OpenCore VMs** in the Golden Gate panel, or run `reims-go plugin run reims.goldengate set-vm-boot-menu name=<VM> showBootMenu=false` (modifies only `ShowPicker`/`Timeout` in `.reims-go-efi` and repacks locked `opencore.qcow2` without touching the system disk or `OVMF_VARS.fd`; if `.reims-go-efi/EFI/OC/config.plist` is missing, supply an EFI directory via **Repair Boot** first).
  2. **Enter `Recovery 26.7.3`**: Press `Esc` or `0` early during boot (or shut down the VM cleanly, enable **Show OpenCore boot menu** with `showBootMenu=true` / 15-second countdown via the panel card or `set-vm-boot-menu`, and boot via **Launch Safely**), then select `Recovery 26.7.3` in the OpenCore menu; if Recovery is not shown (`HideAuxiliary=true` on some imported or older EFIs), press `Space` in the menu to show auxiliary entries.
  3. **Never use standard VM `update-opencore`**: Do **not** run standard Reims-Go / `reims-ctl update-opencore` on a Golden Gate VM—standard template regeneration overwrites macOS 27's dedicated BootKC-bound `IntelCommpage`, `HaoExec`, and kernel patches.

### 11. "VM was created, but auto-start failed" (`status: done` + `operation.result.startError`)

- **Symptom**: With **Start VM Immediately After Registration** enabled, progress (`operation.progress`) reaches `100%` (`operation.step: "complete"`) and displays **VM was created, but auto-start failed** (CLI/RPC receipts wrap the state as `{"operationId", "status", "operation"}` with `operation.result.startError`; flat on-disk snapshot JSON stores `result.startError`).
- **Cause**: Your Golden Gate VM disk and registration succeeded 100%, and only the final locked launch step failed—beyond low free host RAM or transient port/device locks, this can also be triggered by a Reims GPU kext sync failure, a locked OpenCore verification/restore error, or an invalid runtime launch command.
- **Fix**: **Do not build or import the VM again!** First read the full error message shown in the panel (or inspect `operation.result.startError`) before choosing how to recover: if it reflects low host memory or a transient resource lock, close memory-heavy host apps and click **Retry Start** on the result card (or **Launch Safely** under **Installed Locked Custom OpenCore VMs**); if it points to GPU kext sync, OpenCore restore, or a runtime launch issue, fix/update the active runtime or run **Repair Boot** on the card first and then click **Launch Safely**.

### 12. Reclaiming Tens of GB of Disk Space Safely After Building

- **Symptom**: Your macOS 27 VM boots and works properly, and you want to free tens of gigabytes of build caches without harming your VM.
- **Cause**: In Default Build mode starting from an empty cache, builds with **Download macOS 27 IPSW Automatically** enabled cache all 4 fixed-size core downloads (`UniversalMac_27.2.1_26B131_Restore.ipsw`, Tahoe `InstallAssistant.pkg`, `Universal-Binaries.dmg`, and standalone `CPython 3.14.10`, totaling `44,865,983,067` bytes = `41.78 GiB`, `~41.8 GiB` / `~44.9 GB`) under `<pluginDataDir>/cache/`; in Default Build mode using an external local IPSW, that IPSW is not copied into `<pluginDataDir>/cache/` and the remaining 3 core downloads total `~17.95 GiB` (`19.27 GB`), alongside small pinned open-source archives and generated repair caches (custom Release Manifest mode skips the default PSP and Tahoe installer downloads).
- **Fix**:
  1. Make sure no build or import task is currently active.
  2. Scroll to **Cache & Temp Storage** (the 4-item total is not a hard cap on `downloads` or `all`—check the card's live estimate for actual reclaimable size): either select individual buckets (**Auto-downloaded files**, **Partial downloads (.part)**, **Generated repair cache**, **Stale temp workspaces**) and click **Clean Selected** (or **Clean** on a single row), or click **Clean All Cache**, and then click **Confirm Clean** in the confirmation bar to execute deletion.
  3. **Safety boundary**: Cleanup acts strictly inside `<pluginDataDir>` (custom external **Work Directory** paths on other drives or folders are never scanned); **Stale temp workspaces** lists and cleans only top-level real `<pluginDataDir>/goldengate-*` folders containing a top-level zero-byte `.goldengate-workspace` regular file, and both **Generated repair cache** and **Stale temp workspaces** are skipped whenever the VM inventory cannot be read, a path overlaps any registered VM, or any case-insensitive `vm.toml` exists inside. Cleanup **never** touches registered VM folders, OpenCore images, manual `cache/source-inputs/`, your manual KDK (whether external or at `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`), or external files in other folders.

> [!IMPORTANT]
> If you manually copied `UniversalMac_27.2.1_26B131_Restore.ipsw` into the default `<pluginDataDir>/cache/` folder under that exact canonical filename, cleaning **Auto-downloaded files** (`downloads`) will delete that cached copy as well. Keep long-term IPSW backups in your own separate folder outside `<pluginDataDir>/cache/`.

---

## 3. Complete Error Code Reference

The 20-row table below covers structured failures carrying a `GG_*` identifier (shown in `operation.errorDetail`—via **Technical Details** or **Copy Diagnostics** in the panel—and foreground CLI `stderr`); ordinary pre-validation errors without a `GG_*` prefix (such as an empty `sshUser` or an unselected/missing local KDK path) report plain text messages—follow the exact message text and last `operation.step` / `substep`:

| Error Code | Stage & Meaning | Resolution |
| :--- | :--- | :--- |
| `GG_DONOR_ACCESS` | Missing Windows `ssh`, SSH port wait timed out (5 min), SSH exited `255`, invalid/locked `sshKeyPath`, or passwordless `sudo -n true` failed. | Verify Windows `ssh`, enable Remote Login on the donor, authorize an unencrypted key and `/etc/sudoers.d/goldengate`, verify SSH username, shut down cleanly, and retry. |
| `GG_DONOR_IDENTITY` | Donor guest `uname -m` or `sw_vers -buildVersion` is not `x86_64/25G342`. | Use a stopped x86-64 macOS 26 Tahoe `26.7.3` (build `25G342`) VM as the donor. |
| `GG_DONOR_CLT` | Missing Xcode Command Line Tools (`clang`, `clang++`, `ld`, `llvm-objdump`, `macosx` SDK, `codesign`, `git`) or x86-64 compile/sign smoke probe failed. | Run `xcode-select --install` on the donor, pass the full SSH precheck command under the same user, shut down cleanly, and retry. |
| `GG_DONOR_PYTHON` | Standalone `CPython 3.14.10` failed download/bridge SHA-256 verification, failed unpacking onto `/Volumes/GGScratch`, or reported an invalid version/arch. | Check GitHub Releases connectivity, clear any corrupted archive, confirm healthy free space and I/O on the host work drive, and retry. |
| `GG_SPACE` | Insufficient free space on host work, target, or cache volumes, `< 2 GiB` work headroom during run, low guest scratch space, or insufficient final copy space. | Free disk space per the space table or move **Work Directory** and **Target Directory** onto spacious separate drives. |
| `GG_KDK_HASH` | Local Tahoe `25G342` KDK (`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`) failed SHA-256 verification. | Re-download the intact build `25G342` KDK DMG from Apple Developer and re-select it. |
| `GG_KDK_PAYLOAD` | Mounting or extracting kernel debug payloads from the KDK DMG failed. | Confirm the KDK DMG is intact and host/guest scratch drives have sufficient free space, then retry. |
| `GG_IPSW_HASH` | Local IPSW is missing/unreadable, has unsupported `BuildManifest` metadata, or failed SHA-256 verification—or automatic `UniversalMac_27.2.1_26B131_Restore.ipsw` (`26B131`) download/SHA-256 verification failed. | Read the exact error message first: for local IPSWs, check with **Inspect IPSW** and re-select an intact `26B131` file; for automatic downloads, check Apple CDN access and retry to resume. |
| `GG_PSP_DOWNLOAD` | Downloading `PatcherSupportPkg 2.0.5` (`Universal-Binaries.dmg`) from Dortania dropped or returned an HTTP error. | Check GitHub Releases network access and retry (`.part` downloads resume automatically). |
| `GG_PSP_HASH` | `Universal-Binaries.dmg` failed size (`853,972,480` bytes) or SHA-256 verification. | Retry so the plugin re-fetches into canonical cache; delete any corrupted copy in legacy `cache/source-inputs/`. |
| `GG_DISK_IDENTITY` | Pre-format 256-bit random sector marker, QMP binding, unique whole-disk match, `/Volumes/GGScratch` collision, or donor APFS store exclusion failed (zero disk writes). | Ensure the stopped donor has two free ICH9 AHCI SATA ports, eject extra SATA disks and installer media, and retry with a clean work directory. |
| `GG_TOOL_SOURCE` | Staging pinned offline Git source bundles or helper sources on the host failed. | Confirm `git` works on Windows `PATH` and check network and work directory write permissions. |
| `GG_TOOL_PIN` | A whitelisted open-source helper failed Mach-O, dylib linkage/configured symbol, `codesign`, or functional checks, or a non-whitelisted lock row differed. | Confirm intact donor CLT tools and ensure no external tool modifies files inside the temporary build tree. |
| `GG_FIRMLINK_TOOL` | Building/signing/running `common/fl` failed (e.g. `rc=137` / `amfid` rejection), or the private `2 GiB` APFS System/Data volume-group `set`/`get` probe failed in the snapshot session. | Do not look for removed `hao-assets` (`404`) or weaken permanent donor SIP; use a stock Reims-Go Tahoe `25G342` donor (non-Vaulted OpenCore) with CLT installed. |
| `GG_BOOTSTRAP_KC` | Offline bootstrap `BootKernelExtensions.kc` (`kmutil create`) failed, lacked required kext bundle IDs, or had an unexpected kernel UUID/arch. | Check missing bundle IDs in details; verify an unmodified x86-64 Tahoe `25G342` donor and intact KDK/IPSW inputs. |
| `GG_REPAIR_INPUT` | Cross-verification of kernel repair artifacts or candidate source inputs failed. | Remove any incomplete legacy files from `cache/source-inputs/` and retry fresh on-donor generation. |
| `GG_GENERATED_UPLOAD` | Uploading or validating on-donor generated kernel repair artifacts back to the host failed. | Check free disk space and write permissions on the drive holding `<pluginDataDir>/cache/` and retry. |
| `GG_FINAL_BIND` | Final target `BootKernelExtensions.kc` binding (`kc_bind.py` `binder` and `binder-only`) failed. | Check KC digests and rejection lines in details; confirm unmodified donor System volume, KDK, and IPSW, clean target folder, and retry. |
| `GG_KEXT_SIGNATURE` | Ad-hoc `codesign` or post-sign `__DATA,__ic_table` integrity verification failed on `IntelCommpage.kext` or exported EFI kexts. | Confirm `codesign` works on the donor, verify ample scratch/target free space without external file tampering, and retry. |
| `GG_OPERATION_NOT_FOUND` | Explicit `operationId` was not found in memory or `<pluginDataDir>/operations/` (RPC `-32004`). | Verify `--data-dir` matches the `<pluginDataDir>` used when starting the task and check the `operationId` spelling. |

---

## 4. Collecting Info Before Filing an Issue

If the steps above do not resolve your problem, open an issue at [`reiasu2/reims-goldengate` Issues](https://github.com/reiasu2/reims-goldengate/issues) with these two pieces of context:

1. **Click "Copy Diagnostics" in the panel**:
   - On the progress or error card, click **Copy Diagnostics** (the button changes to **Copied!** once on your clipboard; you can also expand **Technical Details** to inspect it).
   - The diagnostic summary captures the error message and `GG_*` code (when present), last `substep`, per-stage `timings`, and bounded tool output; SSH session log lines automatically redact the **per-session guest bridge bearer token, explicit `sshKeyPath` string, and donor username (`<user>@` and `/Users/<user>/`), omit oversized donor log lines (`> 12 KiB`), and never read SSH private key contents** (since redaction targets those known session fields rather than arbitrary custom text in every error string, give the summary a quick glance before posting publicly).
2. **Include host & VM environment details**:
   - `Reims-Go` app version, your installed plugin version (e.g. `0.1.0-alpha.8`), and the active `reims-vgpu` **Runtime** commit shown at the top of the panel;
   - Windows version, physical GPU model and graphics driver version, total installed RAM, and available host RAM at the time;
   - Assigned VM CPU cores, Memory, Disk Controller (`NVMe` / `VirtIO` / `AHCI`), Display Resolution (and whether fixed pixels are locked), whether diagnostic serial logging is enabled, and host drive type (NVMe SSD / SATA SSD / HDD) for your work directory (for UI flicker or boot/runtime issues, also attach `<vmDir>/logs/qemu.log` and a short screen recording of the symptom).
