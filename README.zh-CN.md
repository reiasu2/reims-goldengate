<p align="center">
  <a href="./README.md">English</a> · <strong>简体中文</strong>
</p>

<h1 align="center">Golden Gate (macOS 27)</h1>

<p align="center">
  <strong>在 Reims-Go 中构建、导入并安全启动带 GPU 加速的 macOS 27 虚拟机。</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/macOS-27.2.1%20%7C%2027.3-3b8cff?style=flat-square&logo=apple&logoColor=white&labelColor=1f2433" alt="macOS 27.2.1 (26B131) / 27.3 (26C62)" />
  <img src="https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-3b8cff?style=flat-square&labelColor=1f2433" alt="Windows 10 | 11 x64" />
  <a href="https://github.com/reiasu2/reims-goldengate/releases/tag/v0.1.0-alpha.11"><img src="https://img.shields.io/badge/alpha-0.1.0--alpha.11-3b8cff?style=flat-square&labelColor=1f2433" alt="0.1.0-alpha.11" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-3b8cff?style=flat-square&labelColor=1f2433" alt="许可证 Apache-2.0" /></a>
</p>

<p align="center">
  <a href="./docs/guide.zh-CN.md"><strong>新手教程</strong></a> ·
  <a href="./docs/troubleshooting.zh-CN.md">性能与排障</a> ·
  <a href="./docs/reference.zh-CN.md">技术手册</a> ·
  <a href="https://github.com/reiasu2/reims-goldengate/releases">Releases</a>
</p>

<br />

`reims.goldengate` 是面向公版 [Reims-Go](https://github.com/Nwflower/Reims-Go) 的社区插件，帮你在 Windows x64 电脑上借用一台停机的 macOS 26 Tahoe 虚拟机自动构建 macOS 27 系统盘，或直接导入现成的 macOS 27 磁盘与引导。

> [!WARNING]
> **实验测试版（Alpha）· 仅供尝鲜与测试，不建议用于日常主力环境。**<br>
> 快捷安装支持 macOS 27.3（`26C62`）和 27.2.1（`26B131`）。新版面板从零安装时默认选 27.3，命令行默认值不变。
>
> **macOS 27.3（`26C62`）** 登录 iCloud 时可能提示「发生未知错误」，并反复要求验证 Apple 账户。
>
> 插件自动制备的 27.3 系统盘已启动到设置助手的语言选择页，vGPU 输出 1920×1080 画面，键盘有响应。另一块 27.3 实验盘进入过桌面，应用兼容性仍待验证。27.2.1 已知有「系统设置」侧边栏部分图标缺失、少数应用不稳定的问题。

## 主要特点

- **不碰原机**：借用一台停机的 macOS 26 Tahoe 虚拟机装机，全程在只读快照和临时盘里运行，不扩容也不改供体原盘、引导和 SIP。
- **启动选项可调**。新建虚拟机默认使用 NVMe、关闭诊断日志并跳过 OpenCore 菜单。运行时具备所需驱动时，构建面板默认开启 Reims GPU 加速。
- **省空间、好清理**：同盘构建采用零复制接管，省去额外拷盘；装完确认可用后，在面板里一键清理几十 GB 构建缓存。
- **保护引导、支持导入**：通过面板「锁定启动」自动守护自定义 OpenCore 引导并按需同步 GPU 驱动；手头已有 macOS 27 磁盘和 EFI 也可以直接导入。

## 开始前准备

- **系统环境**：Windows 10/11 x64 + 公版 Reims-Go，以及一台**已关机**的 macOS 26 Tahoe（`25G342`）虚拟机，机内已装好 Xcode Command Line Tools 并配好免密 SSH 与免密 `sudo`。
- **手动准备 1 个文件**：从 Apple Developer 下载 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（约 1.1 GB）。直接导入已有磁盘则无需供体和此文件。
- **硬盘空间**：按面板默认 128 GiB 目标盘算，同盘预留约 **200 GiB**；工作目录与目标盘分盘放则分别需约 **200 GiB** 和 **136 GiB**（最小 80 GiB 目标盘同盘需 **152 GiB**）。缓存目录在同一分区时，另加未下载的素材体积。
- **下载量与时间**。主要素材约 **45 GB**，自备本地 IPSW 时约 **19 GB**。使用预热的下载缓存、本地 IPSW 和 KDK，27.3 供体构建实测耗时 **1 小时 19 分 18 秒**。另一次空缓存预检中 Git 拉取曾中断，首次使用请另留下载时间。

## 快速开始

1. **安装插件**。在 Reims-Go「插件 → 已安装」中直接导入本预览版 ZIP。已安装 27 的用户点击「我的虚拟机」旁的「添加虚拟机」可重新打开安装入口。
2. **有系统盘**。点「选择系统盘」，选择已关机虚拟机的独立磁盘，确认版本和目标目录后点「一键导入」。插件会查找同目录的引导和固件，并复制出一台独立虚拟机。无需 26、SSH、KDK 或 IPSW。
3. **没有系统盘**。点「从零安装」，选一台已配置免密 SSH 和 sudo 的停机 Tahoe 26.7.3 虚拟机，提供匹配的 KDK。默认自动下载 IPSW，也可以关闭开关选择本地文件。
4. **启动**。完成后点「锁定启动」。确认可用后，可在首页清理制盘缓存。
👉 **需要复制即用的免密 SSH 配置和详细步骤指引？请直接阅读 [新手教程](./docs/guide.zh-CN.md)。**

```mermaid
flowchart LR
    Start["打开 Golden Gate (macOS 27)"] --> Mode{"已有 macOS 27 磁盘？"}
    Mode -- "从零构建" --> Prep["关机 Tahoe 25G342 + 本地 KDK"]
    Prep --> Build["选择 27.2.1 或 27.3 → 开始构建"]
    Mode -- "选择系统盘" --> Import["检查版本和配套引导 → 一键导入"]
    Build --> Launch["在插件面板点击「锁定启动」"]
    Import --> Launch
```

## macOS 27.3 浏览器

新制的 26C62 系统盘包含 Safari 修复。快捷导入会沿用磁盘配套的引导文件。升级插件不会改写已有虚拟机。

如果 Chrome 报错 6，请先完全退出 Chrome。在 macOS 中解压 [Chrome-27.3.zip](https://github.com/reiasu2/reims-goldengate/releases/download/v0.1.0-alpha.11/Chrome-27.3.zip)，双击 `Install-Chrome.command`。以后从个人「应用程序」里的 **Chrome 27.3** 启动，也可以把它拖到程序坞。它使用原有 Chrome 和个人配置。

## 顺手防卡顿

- 画面卡顿就先降到 `1920×1080` 或 `1440×900`，并在面板里开启**固定分辨率**。
- 进 macOS 27 后去「系统设置 → 辅助功能 → 显示」打开**降低透明度**（可顺便开减少动态效果），能明显减轻卡顿和 Dock、侧边栏闪烁。
- 首次进桌面先放 3–5 分钟，等 Spotlight 和照片索引跑完就会顺很多。
- 需要进入 `Recovery 26.7.3` 时，开机早期按 `Esc` 或 `0` 呼出启动菜单，或在关机后从面板开启显示启动菜单。

更多调优建议与错误码排查，请查看 [性能与排障](./docs/troubleshooting.zh-CN.md)。

## 文档导航

| 文档 | 内容说明 |
| :--- | :--- |
| [**新手教程**](./docs/guide.zh-CN.md) | 第一次装机、免密 SSH 配置、一步步操作与导入已有磁盘 |
| [**性能与排障**](./docs/troubleshooting.zh-CN.md) | 卡顿调优、闪烁排查、OpenCore 启动菜单与引导修复、全部报错码速查 |
| [**技术手册**](./docs/reference.zh-CN.md) | 供体隔离原理、精确空间公式、全部 14 条命令行/Sidecar 接口及从源码构建打包 |

## 免责与致谢

- 本插件**不打包、不分发**任何 Apple 系统镜像、KDK 或专有文件，所需组件均由你在本机自行获取并留存于本地；仅供个人学习与技术研究。
- 本仓库代码采用 [Apache-2.0](./LICENSE) 协议开源，按「现状」提供。
- 感谢 [GoldenGate-HAO](https://github.com/StefanAlMare/GoldenGate-HAO)、[lythka/hao](https://github.com/lythka/hao)、[lythka/hao-runtime](https://github.com/lythka/hao-runtime)、[Nwflower/Reims-Go](https://github.com/Nwflower/Reims-Go)、[steelbrain/reims-vgpu](https://github.com/steelbrain/reims-vgpu)、[Dortania PatcherSupportPkg](https://github.com/dortania/PatcherSupportPkg) 与 [Acidanthera OpenCorePkg](https://github.com/acidanthera/OpenCorePkg) 等上游项目。

<p align="center"><sub>本插件与 Apple Inc. 无隶属关系。macOS 是 Apple Inc. 的注册商标。</sub></p>
