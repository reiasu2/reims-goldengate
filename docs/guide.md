<p align="center">
  <a href="../README.md">← Back to Home</a> · <strong>English</strong> · <a href="./guide.zh-CN.md">简体中文</a> · <a href="./troubleshooting.md">Performance & Troubleshooting</a> · <a href="./reference.md">Technical Reference</a>
</p>

# Golden Gate (macOS 27) Beginner Guide

This guide is written for everyday **Reims-Go** users who want to try **macOS 27.2.1 (build `26B131`)** on Windows. Even if you have never touched SSH or OpenCore before, just follow **Steps 1–6** below with copy-paste commands and simple clicks.

> [!NOTE]
> **Already have a prebuilt macOS 27 disk image and boot files?** You do not need a Tahoe donor VM or a KDK—finish [Step 1](#step-1-install-and-enable-the-plugin) and jump straight to [Appendix: Import an Existing Disk](#appendix-already-have-a-macos-27-disk-and-efi-use-import-existing-disk) at the bottom.

---

## 1-Minute Precheck (Requirements & Expectations)

### 1. Hardware & Software Baseline

- **Windows host**: 64-bit Windows 10 or 11, a Vulkan-capable discrete GPU (NVIDIA RTX recommended), and stock **Reims-Go** (`pluginApi ^1.2.0`, `uiApi ^2.1.0`, `bridgeApi ^1.0.0`) with an active macOS-capable `reims-vgpu` runtime and prebuilt GPU kexts ready.
- **Memory headroom**: Keep allocated VM RAM around half of your Windows host's **currently available physical RAM** (the panel automatically suggests a conservative value based on available RAM) to avoid host paging and lag.
- **Donor VM** (for **Build from Donor** only): An existing x86-64 **macOS 26 Tahoe (`26.7.3`, build `25G342`)** VM installed in Reims-Go.
- **Windows CLI tools**: `ssh` (built into Windows 10/11) and `git` available on `PATH`.

**Run in Windows PowerShell** to verify `ssh` and `git`:

```powershell
ssh -V; git --version
```

Seeing `OpenSSH_for_Windows_...` and `git version ...` means you are good to go (if `git` is missing, install [Git for Windows](https://git-scm.com/download/win) and reopen PowerShell).

### 2. Disk Space, Download Size & Build Time Cheat Sheet

- **Panel default vs. CLI default**: The GUI panel defaults new builds to a **`128 GiB`** virtual disk (`128 GiB` or `256 GiB` recommended; `80 GiB` minimum), whereas omitting `diskSizeGiB` in the direct CLI defaults to **`80 GiB`**.
- **No donor disk expansion needed**: Your existing Tahoe donor VM disk (even a 128 GiB disk with ~50 GiB left) **never needs to be resized**—all temporary sparse build disks live in your Windows **Work Directory** (which defaults to `<pluginDataDir>` when left blank) and are deleted automatically afterward.

Check free space on your **Windows host** drive(s) against this table:

| Target Disk Size (`diskSizeGiB`) | **Separate** Work & Target Drives (Work / Target) | **Same** Drive for Work & Target (Zero-Copy Takeover) |
| :--- | :--- | :--- |
| `80 GiB` (Minimum / CLI default) | `152 GiB` / `120 GiB` | `152 GiB` |
| `100 GiB` | `172 GiB` / `120 GiB` | `172 GiB` |
| **`128 GiB` (Panel default · Recommended)** | **`200 GiB` / `136 GiB`** | **`200 GiB`** |

- **Cache add-on & copy fallback note**: The same-drive figures above use same-volume zero-copy atomic takeover for plugin-built `qcow2` system disks (`max(diskSizeGiB + 72, diskSizeGiB + 8, 120) GiB`). If the plugin cache folder (`<pluginDataDir>/cache/`) shares that same drive and is not downloaded yet, add any uncached download size on the first run (`~41.8 GiB` for full default auto-downloads; a separate cache drive is budgeted independently); importing an external disk via **Import Existing Disk** (which always copies to preserve your source image) or falling back to copy when same-volume takeover conditions are not met still requires extra space for the copied disk file.
- **Downloads, build time & reclaimable space (keep these three numbers distinct)**:
  - **First online download `~44 GB` (`~18 GiB` with an external IPSW)**: With **Download macOS 27 IPSW Automatically** enabled and an empty cache, the 4 pinned auto-downloaded large files total `41.78 GiB` (`~41.8 GiB` / `44.9 GB`: `26B131` IPSW `23.84 GiB`, Tahoe `InstallAssistant.pkg` `17.13 GiB`, Dortania `PatcherSupportPkg 2.0.5` `0.80 GiB`, and standalone `CPython 3.14.10` `26 MiB`) plus small open-source archives, for **`~44 GB`** total. Note: **the IPSW is not auto-downloaded by default**—if you select an existing local external IPSW instead (keeping the toggle off), only **`~18 GiB` (`19.3 GB`)** is downloaded and the external IPSW is not copied into the default cache; you also manually supply 1 local Tahoe KDK (`~1.10 GiB`).
  - **First cold build `~1.5–2 hours`**: Once downloads are cached, building kernel repairs on the donor and assembling the disk takes `~1.5–2 hours` on the first run (measured at ~2 hours 11 minutes, excluding download transfer time). Later builds on the same donor reuse the local cache and finish much faster.
  - **Reclaim cache space per the card estimate afterward**: Once your new VM boots cleanly, clean up caches from **Cache & Temp Storage** per the card estimate (`~41.8 GiB` / `44.9 GB` from auto-downloads alone after a full download run, plus more when other buckets are selected).

> [!TIP]
> **Turn off Windows sleep before starting**: Open Windows **Settings → System → Power & battery → Screen and sleep** and set sleep to **Never** temporarily so your PC does not go to sleep mid-build.

---

## Step 1: Install and Enable the Plugin

Install the plugin according to what your Reims-Go client shows: newer stock **Plugins → Market** builds may list **Golden Gate** directly with an `alpha` badge (if you see it, just search, click **Install**, and approve enabling); if it does not show up in your client's market (older releases or some branches hide `alpha` by default—no need to look for a channel switch in the market), use local `.zip` import or the terminal CLI below:

- **Option A (Recommended · Local `.zip` Import from GitHub Releases)**:
  1. Download the latest built plugin package **`reims.goldengate-0.1.0-alpha.8.zip`** (`reims.goldengate-<version>.zip`, **with a dot**) from [GitHub Releases](https://github.com/reiasu2/reims-goldengate/releases) (**keep it as a `.zip` file—do not unzip it**).
  2. Open **Plugins → Installed** in Reims-Go, click **Import plugin** at the top right, pick the downloaded `.zip`, and click **Proceed with install**.
  3. Click **Enable**, check the approval box to approve **L3 native executable** execution, and click **Confirm enable**.

> [!IMPORTANT]
> **Download from Releases, not Tags (`Source code (zip)`)**: Always grab **`reims.goldengate-<version>.zip`** (with a dot) under **Assets** on the **GitHub Releases** page. Do **not** download `Source code (zip)` from the **Tags** page (`reims-goldengate-<version>.zip` with a hyphen)—source archives contain no compiled sidecar executable and wrap files in an extra top-level folder, so Reims-Go's pre-install safety check blocks them with `Cannot read plugin.json manifest`.
- **Option B (Optional · Install & Enable from `alpha` Channel via Terminal CLI)**:
  Switch to your Reims-Go install folder in **Windows PowerShell** and run both commands in order (if `reims-go` is already on system `PATH`, `reims-go ...` works directly, or run `& "C:\path\to\reims-go.exe" ...` from any folder):
  ```powershell
  .\reims-go.exe plugin install --alpha reims.goldengate
  .\reims-go.exe plugin enable --approve-high-risk reims.goldengate
  ```

**How to verify**: **Golden Gate (macOS 27)** appears in the left sidebar of Reims-Go, and opening it shows **Runtime** and **GPU Kexts** as **Ready** at the top.

---

## Step 2: Prepare Your macOS 26 Tahoe (`25G342`) Donor VM

You can safely use your existing Tahoe VM: the build runs strictly inside a one-time read-only snapshot, so **you never need to expand the donor disk, and your donor's disk, OpenCore image, and SIP settings are never modified**.

### 2.1 Verify Donor Build `25G342`

Boot your macOS 26 Tahoe VM, sign in to the desktop, and open **Terminal**.

**Run in macOS Donor Terminal**:

```sh
uname -m && sw_vers
```

Confirm the output shows `x86_64`, `ProductVersion: 26.7.3`, and **`BuildVersion: 25G342`** (it must match `25G342` exactly).

### 2.2 Install Xcode Command Line Tools (No Python Install Needed)

**Run in macOS Donor Terminal**:

```sh
xcode-select --install
```

Click **Install** in the macOS popup and wait for it to finish (if Terminal says `command line tools are already installed`, you already have it).

> [!NOTE]
> **Do not install Python or Homebrew manually**: During the build, the plugin automatically fetches and runs a pinned standalone `CPython 3.14.10` on the temporary scratch disk without touching your donor's environment.

### 2.3 Copy-Paste Setup for Passwordless SSH & Passwordless `sudo`

Follow these 4 quick substeps in order so copying commands never overwrites your SSH public key on the clipboard:

1. **Enable Remote Login in the macOS donor**: Open macOS **System Settings → General → Sharing** and turn on **Remote Login**.
2. **Start the single-line key prompt & passwordless `sudo` command in macOS first**: Open Terminal inside your macOS VM and run the **strictly single-line** command below.<br>
   **Run in macOS Donor Terminal** (it pauses at `Paste Windows SSH public key, then press Enter:` waiting for your key without swallowing later lines—leave it waiting there):
   ```sh
   mkdir -p ~/.ssh && printf 'Paste Windows SSH public key, then press Enter: ' && IFS= read -r k && [ -n "$k" ] && printf '%s\n' "$k" >> ~/.ssh/authorized_keys && chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys && echo "$USER ALL=(ALL) NOPASSWD: ALL" | sudo tee /etc/sudoers.d/goldengate >/dev/null && sudo chmod 440 /etc/sudoers.d/goldengate
   ```
3. **Generate & copy your public key in Windows, then paste into macOS**: Switch to Windows and open PowerShell (works in both Windows PowerShell 5.1 and PowerShell 7).<br>
   **Run in Windows PowerShell** (if `id_ed25519` does not exist yet, it starts key generation—**when prompted for a `passphrase`, press Enter twice to leave it empty and do not set a passphrase**; once the public key is on your clipboard, switch back to the waiting macOS Terminal, press `Command+V` to paste it and press Enter, then enter your macOS login password once when prompted—nothing appears while typing):
   ```powershell
   if (!(Test-Path "$HOME\.ssh\id_ed25519.pub")) { ssh-keygen -t ed25519 -f "$HOME\.ssh\id_ed25519" }
   Get-Content "$HOME\.ssh\id_ed25519.pub" | Set-Clipboard
   ```
   *(Fallback if Reims-Go clipboard sharing is off: run `Get-Content "$HOME\.ssh\id_ed25519.pub"` in PowerShell to print the `ssh-ed25519 ...` public key line, then manually copy/enter that line at the waiting macOS Terminal prompt and press Enter. If your existing `id_ed25519` has a passphrase or you switch to another key, generate an unencrypted key, paste its matching `.pub` public key at that waiting prompt, and pick the paired private key under **Local SSH Private Key Path (Optional)** in Step 4.)*
4. **Run the donor precheck and note your username**:<br>
   **Run in macOS Donor Terminal**:
   ```sh
   whoami && sudo -k && sudo -n true && xcode-select -p && xcrun --find clang && xcrun --find clang++ && xcrun --find ld && xcrun --find llvm-objdump && xcrun --sdk macosx --show-sdk-path && command -v codesign && git --version
   ```
   **How to verify & important notes**:
   - **Write down the macOS short username printed on the first line**—you will need it when filling in the panel in Step 4.
   - `sudo -k` clears any cached password timestamp first; seeing compiler paths, the SDK path, and `git version ...` print with **no password prompt** and no errors confirms passwordless `sudo` truly works.
   - This command verifies your current account's passwordless `sudo` and toolchain, not SSH public-key login itself (just confirm `~/.ssh/authorized_keys` contains the public key you pasted; to test SSH login directly, run a separate non-interactive `ssh -o BatchMode=yes` session).

### 2.4 Eject Installer Media & Shut Down Cleanly (Do Not Suspend!)

- Eject any mounted macOS installer volume on the donor desktop and make sure VM networking stays enabled.
- Click the Apple menu at the top left → **Shut Down…** and wait until the VM state is **Stopped**. **Never suspend the donor VM**—running or suspended VMs will not appear in the donor dropdown.

---

## Step 3: Download the Only Manual File — Tahoe `25G342` KDK

Because Apple requires developer sign-in, the plugin never auto-downloads the KDK. You only need to grab this 1 file manually:

1. Open [developer.apple.com/download/all/?q=25G342](https://developer.apple.com/download/all/?q=25G342) in your browser (or click **Open Apple Downloads ↗** in the panel's KDK tutorial card) and sign in with your Apple Account (**a free Apple ID works—no paid developer membership needed**).
2. Search for `Kernel Debug Kit 26.7.3`, verify the build number is **`25G342`**, and download **`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`** (`~1.10 GiB`).
3. Keep the `.dmg` file in any easy-to-find folder (such as `D:\Downloads`)—no need to open or extract it on Windows.

**Good to know**: You **do not** need to hunt down a link for the `23.84 GiB` macOS 27 IPSW (`UniversalMac_27.2.1_26B131_Restore.ipsw`)—flipping the auto-download switch in the next step fetches it straight from Apple with automatic resume support.

---

## Step 4: Fill In 4 Fields in the Panel and Start Building

Open **Golden Gate (macOS 27)** in the Reims-Go sidebar and stay on the default **Build from Donor** tab (if you just shut down the donor, click **Refresh** at the top right first).

### 1. Focus on These 4 Core Fields

1. **Donor VM**: Select the powered-off Tahoe `25G342` VM from the dropdown.
2. **SSH User (Optional Override)**: Leave blank if the saved username hint below the box already matches; otherwise enter the macOS short username `whoami` printed on the first line of the Step 2.3 precheck. If you use a custom unencrypted key file, click **Browse** under **Local SSH Private Key Path (Optional)** to pick the paired private key; leave blank for the default `id_ed25519`.
3. **Local Tahoe KDK**: Click **Browse** and select `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` from Step 3 (if a cached KDK is already detected, leave it blank to reuse it).
4. **Download macOS 27 IPSW Automatically**: **Turn this toggle ON** (it is off by default); or, if you already have `UniversalMac_27.2.1_26B131_Restore.ipsw` locally, keep the toggle off and click **Browse** under **Local IPSW Firmware** (you can click **Inspect IPSW** to verify it beforehand).

### 2. Leave Everything Else at Default

- **Target Disk Size**: Defaults to `128` GiB (lower to `80` or `100` GiB if disk space is tight; if your default drive lacks free space, click **Browse** under **Work Directory** to place temp files on a larger drive).
- **Disk Controller**: Keep **`NVMe (Recommended — balanced compatibility & speed)`**.
- **Display Resolution**: Keep **`1920 × 1080 (Recommended · Full HD)`**, or pick **`1440 × 900 (Low-load smooth)`** on modest GPUs (avoid 2.5K/4K initially; on HiDPI monitors or resized windows you can also enable **Lock guest display resolution**, and keep **Enable diagnostic serial log** off by default for quiet mode).
- **Graphics Adapter** & **Inject Reims GPU Kexts**: Leave at default (`Auto-select best GPU`; when prebuilt GPU kexts are ready, **Build from Donor** in the panel checks injection by default, whereas **Import Existing Disk** and the direct CLI default to off when omitted).
- **Start VM Immediately After Registration**: Keep **off** (default) so you can start cleanly via **Launch Safely** afterward.
- **Advanced Options (Custom Release Manifest)**: For developer testing only—**everyday users should not expand or touch this section; leave it blank**.

### 3. What Happens After Clicking `Build macOS 27 VM`

Click **Build macOS 27 VM** at the bottom. The progress card walks through 4 stages:

| Panel Stage | Progress | What Happens Behind the Scenes |
| :--- | :--- | :--- |
| **Download** | `0% – 20%` | Checks free disk space, verifies your local KDK, and downloads/resumes the IPSW, Tahoe installer, PSP, and standalone Python with SHA-256 verification. |
| **Prepare** | `25% – 50%` | Boots a headless, read-only isolated snapshot of your Tahoe donor, attaches temporary scratch disks, and (on cold builds) compiles helpers and `26B131` kernel repairs on the donor. |
| **Assemble** | `50% – 75%` | **The longest core stage**: partitions and formats the target APFS volume group, copies macOS 27 System files, sets up firmlinks, links kernel collections, seals Cryptexes, creates the System snapshot, and runs final signature binding. |
| **Import** | `75% – 95%` | Transfers and verifies the boot EFI, shuts down the temporary donor and removes scratch disks, saves the reusable repair cache, and registers the VM in Reims-Go with locked OpenCore backup protection (finishing at `100%` **Complete**). |

> [!IMPORTANT]
> **Keep Reims-Go and the `Golden Gate (macOS 27)` panel open until the build finishes**—closing the window or navigating away can let the host recycle the idle plugin process. If an error occurs, click **Copy Diagnostics** (or expand **Technical Details**) and check [Performance & Troubleshooting](./troubleshooting.md).

<details>
<summary>Prefer running unattended in a terminal window instead of keeping the panel open?</summary>

You can invoke the plugin binary directly in the foreground. **Run in Windows PowerShell** (replace `$root`, donor name `Tahoe`, SSH user `admin`, and the KDK path with your own; omitting `injectReimsGPU` in the direct CLI defaults to off, and passing `injectReimsGPU=true` below requires prebuilt runtime GPU kexts to be ready):

```powershell
$root = 'D:\Data\reims-go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.8\bin\reims-goldengate.exe'

& $gg --data-dir $dir build name=macos-goldengate donorName=Tahoe sshUser=admin `
  downloadIPSW=true 'kdkPath=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' `
  diskSizeGiB=128 diskController=nvme resolution=1920x1080 injectReimsGPU=true
```

</details>

---

## Step 5: Boot macOS 27 Safely and Smooth Out First Boot

### 5.1 Always Boot via `Launch Safely` (Automatic Boot & OpenCore Boot Menu)

Once the build completes, find the **Installed Locked Custom OpenCore VMs** card in the panel and click **Launch Safely** next to your VM (when you click **Launch Safely**, if a driver update is needed it **syncs Reims GPU kexts first**, and then runs regular boot backup verification/restore).

- **Automatic boot into macOS (`0.1.0-alpha.8`+)**: Starting in `0.1.0-alpha.8`, newly built Golden Gate macOS 27 VMs automatically skip the OpenCore boot menu (`ShowPicker=false`, `Timeout=3`) and boot straight into macOS—you no longer need to press `1` manually on every startup.
- **One-click switch for older VMs (no reinstall needed)**: If you have an existing VM from an earlier release (such as `alpha.6`) that still stops at the OpenCore menu, shut it down cleanly and toggle **OpenCore boot menu** in one click on the **Installed Locked Custom OpenCore VMs** card (or run `set-vm-boot-menu name=<VM> showBootMenu=false|true`).
- **Entering `Recovery 26.7.3`**: Press `Esc` or `0` early during startup (or shut down the VM cleanly and turn on **Show OpenCore boot menu** with `showBootMenu=true`, 15-second countdown), then select `Recovery 26.7.3` in the OpenCore menu; if Recovery is not shown (`HideAuxiliary=true` on some imported or older EFIs), press `Space` in the menu to show auxiliary entries. **Never** run standard VM `update-opencore` on a Golden Gate VM, or it will overwrite macOS 27's dedicated BootKC-bound boot configuration.

> [!WARNING]
> **Never start this VM directly from the main Reims-Go VM list!**<br>
> Starting from the main list runs standard boot prep and overwrites macOS 27's custom OpenCore image. If you ever click it by mistake, don't panic: shut the VM down, return to **Installed Locked Custom OpenCore VMs** here, and click **Launch Safely** (which syncs any needed Reims GPU kext updates first and then verifies/restores the boot backup); or open **Repair Boot** manually—whenever a locked backup file or saved `.reims-go-efi` exists (or **Inject current runtime Reims GPU kexts** is checked with prebuilt GPU kexts ready), the panel enables clicking **Apply Repair** with the path fields left blank, whereas whether that source is intact/readable and can actually recover boot is validated by the backend only after you submit; if the status reads **No backup**, or if a corrupted backup / missing readable rebuild source causes blank repair to fail, explicitly pick a fresh **OpenCore Image** or **parent folder containing the `EFI` subfolder** (same folder rule as the appendix below) and click **Apply Repair** again.

### 5.2 Three Quick Tweaks for a Smooth First Desktop

1. **Let it sit for 3–5 minutes first**: Right after Setup Assistant lands on the desktop, Spotlight indexing and Photos analysis hammer CPU and disk I/O in the background. Give it a few minutes to settle (and optionally remove the desktop Photos widget) before judging responsiveness.
2. **Tame Liquid Glass live blur & semi-transparent flicker**: If dragging windows or opening menus stutters—or if semi-transparent regions like the Dock or System Settings sidebar show intermittent flicker or dark blocks—open macOS **System Settings → Accessibility → Display** and turn on **Reduce transparency** (plus **Reduce motion**). If `2560 × 1600` feels sluggish, test `1920 × 1080` or `1440 × 900` with **Lock guest display resolution** enabled and diagnostic serial logging off.
3. **Confirm GPU acceleration & upgrade older disks to NVMe**: Verify Reims GPU acceleration is active; if you have an older VM built on an earlier alpha, power it off cleanly, pick **NVMe** (or experimental **VirtIO**) in **Installed Locked Custom OpenCore VMs**, and click **Switch**—no rebuild needed.

---

## Step 6: Clean Up Build Caches Once Everything Works

Once you confirm your macOS 27 VM boots to the desktop and runs well (with no active build or import running), you can safely clean up the large build files:

1. Scroll to the **Cache & Temp Storage** card at the bottom of **Golden Gate (macOS 27)**.
2. Review the 4 cache buckets: **Auto-downloaded files**, **Partial downloads (.part)**, **Generated repair cache**, and **Stale temp workspaces**.
3. Click **Clean All Cache** (or select only **Auto-downloaded files** and click **Clean Selected**—or **Clean** on a single row—to keep the small **Generated repair cache** for faster future rebuilds), then click **Confirm Clean**.

- **How much space you get back**: Actual space freed follows the **Cache & Temp Storage** card estimate (after a full auto-download run, **Auto-downloaded files** alone reclaims **`~41.8 GiB` / `44.9 GB`**; if you built with an external local IPSW, auto-downloads are **`~18 GiB` / `19.3 GB`**; selecting additional buckets reclaims even more).
- **What stays untouched**: Cleanup **never** deletes your registered VM disks, OpenCore images, or your local Tahoe KDK (whether stored externally or placed inside `cache/`). The only caveat: if you manually copied an identically named IPSW into the default `<pluginDataDir>/cache/` folder, cleaning **Auto-downloaded files** removes that cached copy too; external IPSW files in your own folders are never touched.

---

## Appendix: Already Have a macOS 27 Disk and EFI? Use “Import Existing Disk”

If you already have a built macOS 27 disk image and boot files, skip the donor VM, SSH setup, and KDK completely in 3 steps:

1. Open **Golden Gate (macOS 27)**, switch to the **Import Existing Disk** tab at the top, and enter a **VM Name**.
2. Click **Browse** under **System Disk Image (Required)** to select your disk (`.qcow2` / `.img` / `.vmdk` / `.raw`), then supply boot files below (at least one; you may also pick a matching IPSW under **Source IPSW Firmware (Optional)**):
   - **Option 1 (Recommended · Parent folder containing `EFI`)**: Click **Browse** under **EFI Directory** and select the **parent folder that contains the `EFI` subfolder**—for example, pick `D:\VM\boot` when your files live at `D:\VM\boot\EFI\...` (the selected folder must contain `EFI\BOOT\BOOTx64.efi`, `EFI\OC\OpenCore.efi`, `EFI\OC\config.plist`, and—for import—`EFI\OC\Kexts\HaoExec.kext`; **never select the inner `D:\VM\boot\EFI` folder itself**, or the plugin will look for another nested `EFI` and fail; **EFI Directory** in **Repair Boot** follows this same parent-folder rule). Driver injection defaults to off on import—enable **Inject Reims GPU Kexts** if desired.
   - **Option 2 (Existing OpenCore image)**: Pick a `.qcow2` / `.img` / `.raw` file under **OpenCore Image** and select its firmware folder under **Companion OVMF Directory (Required)**.
   - *Tip: Importing with GPU kext injection also supports rebuilding from an extractable OpenCore image, and the GUI panel and direct CLI differ slightly on when a companion OVMF folder is required—see [Technical Reference](./reference.md).*
3. Keep **Disk Controller** on **`NVMe (Recommended — balanced compatibility & speed)`**, click **Import macOS 27 VM**, and then boot via **Launch Safely** under **Installed Locked Custom OpenCore VMs** *(if auto-start was enabled and reports “VM was created, but auto-start failed”, registration already succeeded—**do not import again**; just click **Launch Safely**)*.

---

<p align="center">
  Seeing lag or a <code>GG_*</code> error code? Read <a href="./troubleshooting.md"><strong>Performance & Troubleshooting</strong></a> →<br />
  Looking for full CLI flags and architecture specs? Read <a href="./reference.md"><strong>Technical Reference</strong></a> →
</p>
