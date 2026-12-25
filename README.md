<p align="center">
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a>
</p>

<h1 align="center">Golden Gate (macOS 27)</h1>

<p align="center">
  <strong>Build, import, and safely launch GPU-accelerated macOS 27 virtual machines in Reims-Go.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/macOS-27.2.1%20%7C%2027.3-3b8cff?style=flat-square&logo=apple&logoColor=white&labelColor=1f2433" alt="macOS 27.2.1 (26B131) / 27.3 (26C62)" />
  <img src="https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-3b8cff?style=flat-square&labelColor=1f2433" alt="Windows 10 | 11 x64" />
  <a href="https://github.com/reiasu2/reims-goldengate/releases/tag/v0.1.0-alpha.11"><img src="https://img.shields.io/badge/alpha-0.1.0--alpha.11-3b8cff?style=flat-square&labelColor=1f2433" alt="0.1.0-alpha.11" /></a>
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
> Quick installation supports macOS 27.3 (`26C62`) and 27.2.1 (`26B131`). New builds in the panel start with 27.3 selected. CLI defaults are unchanged.
>
> **iCloud sign-in on macOS 27.3 (`26C62`)** may fail with an unknown error. macOS may repeatedly ask you to verify your Apple Account.
>
> The 27.3 disk built by the plugin reached the language screen in Setup Assistant. The vGPU displayed 1920×1080 frames and keyboard input worked. A separate 27.3 test disk reached the desktop. App compatibility still needs testing. On 27.2.1, some System Settings icons may be missing and a few apps may be unstable.

## Key Features

- **Build without touching the donor.** Use a powered-off macOS 26 Tahoe VM. The build runs in a read-only snapshot and on temporary disks, so the donor disk, bootloader, and SIP settings stay intact and the disk needs no expansion.
- **Choose how the VM starts.** New donor builds default to NVMe and quiet mode. The panel selects Reims GPU acceleration when the runtime has the required drivers. The OpenCore picker is hidden by default on new builds.
- **Save disk space and clean up easily.** A same-drive build takes over the disk without copying it. Once the VM works, clear tens of gigabytes of build cache with one click.
- **Protect the bootloader or bring your own disk.** **Launch Safely** protects your custom OpenCore setup and syncs GPU drivers as needed. You can also import a macOS 27 disk and its EFI.

## Before You Start

- **Environment.** Use Windows 10/11 x64, the public release of Reims-Go, and a **powered-off** macOS 26 Tahoe (`25G342`) VM with Xcode Command Line Tools, passwordless SSH, and passwordless `sudo` set up.
- **One manual download.** Get `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` (about 1.1 GB) from Apple Developer. Importing an existing disk skips both the donor and this download.
- **Disk space.** With the default 128 GiB target disk, allow about **200 GiB** if the working directory and target disk are on the same drive. With separate drives, allow about **200 GiB** for the working directory and **136 GiB** for the target disk. The minimum 80 GiB disk needs **152 GiB** on the same drive. If the cache is on the same partition, add space for any files still to download.
- **Downloads and timing.** Allow about **45 GB** for the main downloads, or **19 GB** with a local IPSW. A 27.3 donor build took **1 h 19 min 18 s** with a warm download cache, local IPSW and local KDK. An initial Git fetch was interrupted in a separate empty-cache check. Allow extra time for first-time downloads.

## Quick Start

1. **Install the plugin.** Import the preview ZIP directly under **Plugins → Installed** in Reims-Go. If you already have a VM, click **Add VM** to see the installation choices.
2. **Have a disk?** Click **Choose Disk** and select the standalone system disk of a shut-down VM. Confirm the detected version and destination, then click **Import**. The plugin looks for matching boot files and firmware and creates an independent copy. No donor, SSH, KDK or IPSW is required.
3. **Need a disk?** Click **Build a Disk**, select a stopped Tahoe 26.7.3 VM configured for passwordless SSH and sudo, and supply its KDK. Automatic IPSW download is preselected. Disable it to use a local file.
4. **Start your VM.** Click **Launch Safely**. After verifying the VM, you can clear build caches from the home page.
👉 **For copy-paste passwordless SSH setup and a step-by-step walkthrough, see the [Beginner Guide](./docs/guide.md).**

```mermaid
flowchart LR
    Start["Open Golden Gate (macOS 27)"] --> Mode{"Already have a macOS 27 disk?"}
    Mode -- "Build from scratch" --> Prep["Powered-off Tahoe 25G342 + local KDK"]
    Prep --> Build["Select 27.2.1 or 27.3 → Build"]
    Mode -- "Choose Disk" --> Import["Check the detected version and boot files → Import"]
    Build --> Launch["Click Launch Safely in the plugin panel"]
    Import --> Launch
```

## Browsers on macOS 27.3

New 26C62 builds include the Safari fix. Quick Import keeps the boot files supplied with the disk. Updating the plugin leaves existing VMs unchanged.

If Chrome shows error 6, quit Chrome completely. In macOS, unzip [Chrome-27.3.zip](https://github.com/reiasu2/reims-goldengate/releases/download/v0.1.0-alpha.11/Chrome-27.3.zip) and run `Install-Chrome.command`. Open **Chrome 27.3** in your user Applications folder from then on. It launches the installed Chrome with your usual profile. You can drag the launcher to the Dock.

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
- Thanks to [GoldenGate-HAO](https://github.com/StefanAlMare/GoldenGate-HAO), [lythka/hao](https://github.com/lythka/hao), [lythka/hao-runtime](https://github.com/lythka/hao-runtime), [Nwflower/Reims-Go](https://github.com/Nwflower/Reims-Go), [steelbrain/reims-vgpu](https://github.com/steelbrain/reims-vgpu), [Dortania PatcherSupportPkg](https://github.com/dortania/PatcherSupportPkg), and [Acidanthera OpenCorePkg](https://github.com/acidanthera/OpenCorePkg).

<p align="center"><sub>This plugin is not affiliated with Apple Inc. macOS is a registered trademark of Apple Inc.</sub></p>
