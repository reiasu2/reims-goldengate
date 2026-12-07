<p align="center">
  <a href="./README.md">English</a> · <strong>简体中文</strong>
</p>

<h1 align="center">Golden Gate (macOS 27)</h1>

<p align="center">
  <strong>在 Reims-Go 中构建、导入并安全启动带 GPU 加速的 macOS 27 虚拟机。</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/macOS-27.2.1%20(26B131)-3b8cff?style=flat-square&logo=apple&logoColor=white&labelColor=1f2433" alt="macOS 27.2.1 (26B131)" />
  <img src="https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-3b8cff?style=flat-square&labelColor=1f2433" alt="Windows 10 | 11 x64" />
  <a href="https://github.com/reiasu2/reims-goldengate/releases"><img src="https://img.shields.io/badge/alpha-0.1.0--alpha.8-3b8cff?style=flat-square&labelColor=1f2433" alt="0.1.0-alpha.8" /></a>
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
> 当前固定对应 macOS `27.2.1`（`26B131`）与 Tahoe `26.7.3`（`25G342`）供体；已知存在「系统设置」侧边栏部分图标缺失、少数应用不稳定等兼容问题。

## 主要特点

- **不碰原机**：借用一台停机的 macOS 26 Tahoe 虚拟机装机，全程在只读快照和临时盘里运行，不扩容也不改供体原盘、引导和 SIP。
- **开箱即用**：默认启用 NVMe 磁盘、Reims GPU 加速与日用安静模式，开机自动跳过 OpenCore 菜单直进 macOS；装好后关机也可随时一键切换。
- **省空间、好清理**：同盘构建采用零复制接管，省去额外拷盘；装完确认可用后，在面板里一键清理几十 GB 构建缓存。
- **保护引导、支持导入**：通过面板「锁定启动」自动守护自定义 OpenCore 引导并按需同步 GPU 驱动；手头已有 macOS 27 磁盘和 EFI 也可以直接导入。

## 开始前准备

- **系统环境**：Windows 10/11 x64 + 公版 Reims-Go，以及一台**已关机**的 macOS 26 Tahoe（`25G342`）虚拟机，机内已装好 Xcode Command Line Tools 并配好免密 SSH 与免密 `sudo`。
- **手动准备 1 个文件**：从 Apple Developer 下载 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（约 1.1 GB）。直接导入已有磁盘则无需供体和此文件。
- **硬盘空间**：按面板默认 128 GiB 目标盘算，同盘预留约 **200 GiB**；工作目录与目标盘分盘放则分别需约 **200 GiB** 和 **136 GiB**（最小 80 GiB 目标盘同盘需 **152 GiB**）。缓存目录在同一分区时，另加未下载的素材体积。
- **下载量与时间**：首次自动下载全部素材约 **45 GB**（自备本地 IPSW 仅下约 **19 GB**），冷构建耗时约 **1.5–2 小时**。

## 快速开始

1. **安装插件**：前往 [Releases](https://github.com/reiasu2/reims-goldengate/releases) 下载 **`reims.goldengate-<版本号>.zip`**（带点号的构建包，**不要**下源码包 `Source code (zip)`），在 Reims-Go「插件 → 已安装」导入并批准 L3 权限；也支持终端执行 `reims-go plugin install --alpha reims.goldengate` 安装后启用。
2. **准备供体和 KDK**：把 Tahoe（`25G342`）虚拟机配好免密环境后**正常关机**，并在本地放好下载的 KDK 文件。
3. **填 4 项开始构建**：打开左侧边栏 **Golden Gate (macOS 27)**，在「从供体构建」选好供体虚拟机、SSH 用户名和本地 KDK，打开自动下载 IPSW（或选本地 IPSW），点击 **开始构建 macOS 27** 并保持窗口开着。
4. **启动与清理**：装完后**务必在插件面板里点「锁定启动」**开机，不要在 Reims-Go 主列表直接启动；确认能正常进桌面后，在面板底部一键清理构建缓存。

👉 **需要复制即用的免密 SSH 配置和详细步骤指引？请直接阅读 [新手教程](./docs/guide.zh-CN.md)。**

```mermaid
flowchart LR
    Start["打开 Golden Gate (macOS 27)"] --> Mode{"已有 macOS 27 磁盘？"}
    Mode -- "从零构建" --> Prep["关机 Tahoe 25G342 + 本地 KDK"]
    Prep --> Build["从供体构建 → 开始构建 macOS 27"]
    Mode -- "导入已有磁盘" --> Import["选好磁盘与 EFI → 导入 macOS 27 虚拟机"]
    Build --> Launch["在插件面板点击「锁定启动」"]
    Import --> Launch
```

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
- 感谢 [lythka/hao-patcher](https://github.com/lythka/hao-patcher)、[Nwflower/Reims-Go](https://github.com/Nwflower/Reims-Go)、[steelbrain/reims-vgpu](https://github.com/steelbrain/reims-vgpu)、[Dortania PatcherSupportPkg](https://github.com/dortania/PatcherSupportPkg) 与 [Acidanthera OpenCorePkg](https://github.com/acidanthera/OpenCorePkg) 等上游项目。

<p align="center"><sub>本插件与 Apple Inc. 无隶属关系。macOS 是 Apple Inc. 的注册商标。</sub></p>
