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
  <a href="https://github.com/reiasu2/reims-goldengate/releases"><img src="https://img.shields.io/badge/alpha-0.1.0--alpha.9-3b8cff?style=flat-square&labelColor=1f2433" alt="0.1.0-alpha.9" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-3b8cff?style=flat-square&labelColor=1f2433" alt="License Apache-2.0" /></a>
</p>

<p align="center">
  <a href="./docs/guide.md"><strong>Beginner Guide</strong></a> ·
  <a href="./docs/troubleshooting.md">Performance & Troubleshooting</a> ·
  <a href="./docs/reference.md">Technical Reference</a> ·
  <a href="https://github.com/reiasu2/reims-goldengate/releases">Releases</a>
</p>

<br />

`reims.goldengate` is a community plugin for the public release of [Reims-Go](https://github.com/Nwflower/Reims-Go). On a Windows x64 PC, it uses a powered-off macOS 26 Tahoe VM to automatically build a macOS 27 system disk. You can also import an existing macOS 27 disk and its boot files.

> [!WARNING]
> **Experimental Alpha · For testing and tinkering. Avoid using it as your main setup.**<br>
> This release targets macOS `27.2.1` (`26B131`) and requires a Tahoe `26.7.3` (`25G342`) donor for builds. Some System Settings sidebar icons are missing, and a few apps may be unstable.

## Key Features

- **Build without touching the donor.** Use a powered-off macOS 26 Tahoe VM. The build runs in a read-only snapshot and on temporary disks, so the donor disk, bootloader, and SIP settings stay intact and the disk needs no expansion.
- **Ready out of the box.** New VMs use NVMe, Reims GPU acceleration, and quiet mode by default. They boot straight into macOS, skipping the OpenCore menu. You can toggle these settings in the panel whenever the VM is shut down.
- **Save disk space and clean up easily.** A same-drive build takes over the disk without copying it. Once the VM works, clear tens of gigabytes of build cache with one click.
- **Protect the bootloader or bring your own disk.** **Launch Safely** protects your custom OpenCore setup and syncs GPU drivers as needed. You can also import a macOS 27 disk and its EFI.

## Before You Start

- **Environment.** Use Windows 10/11 x64, the public release of Reims-Go, and a **powered-off** macOS 26 Tahoe (`25G342`) VM with Xcode Command Line Tools, passwordless SSH, and passwordless `sudo` set up.
- **One manual download.** Get `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (about 1.1 GB) from Apple Developer. Importing an existing disk skips both the donor and this download.
- **Disk space.** With the default 128 GiB target disk, allow about **200 GiB** if the working directory and target disk are on the same drive. With separate drives, allow about **200 GiB** for the working directory and **136 GiB** for the target disk. The minimum 80 GiB disk needs **152 GiB** on the same drive. If the cache is on the same partition, add space for any files still to download.
- **Download size and build time.** The first run downloads about **45 GB** automatically, or about **19 GB** if you supply a local IPSW. A cold build takes about **1.5–2 hours**.

## Quick Start

1. **Install the plugin.** Download **`reims.goldengate-<version>.zip`** from [Releases](https://github.com/reiasu2/reims-goldengate/releases). Look for the dot in the package name and skip `Source code (zip)`. Import it in Reims-Go under **Plugins → Installed** and approve L3 permissions. You can also run `reims-go plugin install --alpha reims.goldengate` in a terminal, then enable the plugin.
2. **Prepare the donor and KDK.** Set up passwordless access on your Tahoe (`25G342`) VM and **shut it down cleanly**. Keep the downloaded KDK file on your PC.
3. **Fill in four fields and build.** Open **Golden Gate (macOS 27)** in the sidebar. Under **Build from Donor**, pick the donor VM, enter the SSH username, and select the local KDK. Turn on automatic IPSW download or choose a local IPSW. Click **Build macOS 27 VM** and keep the window open.
4. **Launch and clean up.** Start the VM with **Launch Safely** in the plugin panel and avoid starting it from the main Reims-Go VM list. Once you reach the desktop, clear the build cache at the bottom of the panel.

👉 **For copy-paste passwordless SSH setup and a step-by-step walkthrough, see the [Beginner Guide](./docs/guide.md).**

```mermaid
flowchart LR
    Start["Open Golden Gate (macOS 27)"] --> Mode{"Already have a macOS 27 disk?"}
    Mode -- "Build from scratch" --> Prep["Powered-off Tahoe 25G342 + local KDK"]
    Prep --> Build["Build from Donor → Build macOS 27 VM"]
    Mode -- "Import Existing Disk" --> Import["Select disk and EFI → Import macOS 27 VM"]
    Build --> Launch["Click Launch Safely in the plugin panel"]
    Import --> Launch
```

## Quick Smoothness Tips

- If the display stutters, try `1920×1080` or `1440×900` and use **Lock Pixels** in the plugin panel.
- In macOS 27, go to **System Settings → Accessibility → Display** and turn on **Reduce transparency**. You can also enable **Reduce motion**. This can noticeably reduce stutter and flickering in the Dock and sidebar.
- On your first visit to the desktop, give Spotlight and Photos 3–5 minutes to finish indexing.
- For `Recovery 26.7.3`, press `Esc` or `0` early in startup to open the boot menu, or shut down the VM and click **Show Boot Menu** in the panel.

For more tuning tips and help with error codes, see [Performance & Troubleshooting](./docs/troubleshooting.md).

## Documentation

| Document | What it covers |
| :--- | :--- |
| [**Beginner Guide**](./docs/guide.md) | First-time setup, passwordless SSH, step-by-step instructions, and importing an existing disk |
| [**Performance & Troubleshooting**](./docs/troubleshooting.md) | Stutter, flickering, the OpenCore boot menu, boot repair, and an error code reference |
| [**Technical Reference**](./docs/reference.md) | Donor isolation, disk space calculations, all 14 CLI and Sidecar commands, and building and packaging from source |

## Disclaimer & Credits

- This plugin **does not bundle or distribute** Apple system images, KDKs, or proprietary files. You obtain the required files yourself and keep them on your machine. The plugin is for personal learning and technical research.
- The code is open source under [Apache-2.0](./LICENSE) and provided as is.
- Thanks to [lythka/hao-patcher](https://github.com/lythka/hao-patcher), [Nwflower/Reims-Go](https://github.com/Nwflower/Reims-Go), [steelbrain/reims-vgpu](https://github.com/steelbrain/reims-vgpu), [Dortania PatcherSupportPkg](https://github.com/dortania/PatcherSupportPkg), and [Acidanthera OpenCorePkg](https://github.com/acidanthera/OpenCorePkg).

<p align="center"><sub>This plugin is not affiliated with Apple Inc. macOS is a registered trademark of Apple Inc.</sub></p>
