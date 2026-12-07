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

`reims.goldengate`（`0.1.0-alpha.8`）是面向公版 [Reims-Go](https://github.com/Nwflower/Reims-Go)（`pluginApi ^1.2.0`）的独立社区插件，帮你在 Windows x64 电脑上通过一台停机的 macOS 26 Tahoe（`25G342`）虚拟机自动装配 macOS 27.2.1（`26B131`），或直接导入现成的 macOS 27 系统磁盘。

> [!WARNING]
> **实验测试版（Alpha）· 仅供尝鲜与测试，暂不建议用于日常主力环境。**<br>
> 当前固定支持目标系统 macOS `27.2.1`（`26B131`）与 Tahoe 供体 `26.7.3`（`25G342`）；macOS 27 x86-64 混合环境本身存在已知兼容性局限（例如「系统设置」侧边栏部分图标缺失、少数应用不稳定）。

## 它能帮你做什么

### 借用现有 Tahoe 装机，原机零改动

全程在一次性只读隔离快照与 Windows 临时工作盘中装配 macOS 27 系统盘。供体虚拟机无需扩容磁盘，原盘、原引导与 SIP 设置完全不受影响。

### 开箱默认 NVMe 存储、Reims GPU 加速与自动引导直进系统

新构建默认启用 `NVMe` 磁盘控制器、日用安静模式（`logsEnabled=false`）以及自动跳过 OpenCore 启动菜单直进 macOS（`showBootMenu=false`：`ShowPicker=false, Timeout=3`，无需每次手动输入 `1`；导入已有磁盘省略参数时保留原 EFI 菜单设置），并在受支持运行时上提供锁定客体渲染分辨率（`fixedDisplayMode`）。预编译 Reims Metal-over-Vulkan 显卡驱动就绪时，面板「从供体构建」默认勾选自动注入（「导入已有磁盘」与终端直连 CLI 省略参数时默认关闭，可按需开启）；已有旧虚拟机（如 `alpha.6` 构建的 VM）无需重装，停机状态下即可一键切换 OpenCore 启动菜单、磁盘控制器、固定分辨率或串口日志。

### 同盘零复制接管、内置锁定引导自愈与一键缓存清理

同盘构建对自产 QCOW2 系统盘采用零复制原子接管（`zeroCopyTakeover`，省去约 `42 GiB` NTFS 导入复制）；通过面板 **锁定启动** 按需先同步新版 GPU 驱动再自动守护自定义 OpenCore 引导；装好确认可用后，可在 **缓存与临时文件** 按卡片估算一键回收构建缓存（全量自动下载场景下仅自动下载项即可释放约 `41.8 GiB` / `44.9 GB`）。

## 快速开始

开始构建前，请确认 Windows 宿主机对应分区留足可用空间（供体自身根盘无需扩容；若插件缓存目录（`<pluginDataDir>/cache/`）在同一分区，首次构建还需加上未下载缓存体积）：

| 目标磁盘大小（`diskSizeGiB`） | 临时工作目录与目标目录**分盘放**（工作盘 / 目标盘） | 临时工作目录与目标目录**放同一块盘**（同卷零复制） |
| :--- | :--- | :--- |
| `80 GiB`（最小 / CLI 默认） | `152 GiB` / `120 GiB` | `152 GiB`（原 `168 GiB`） |
| `100 GiB` | `172 GiB` / `120 GiB` | `172 GiB`（原 `208 GiB`） |
| **`128 GiB`（面板默认）** | **`200 GiB` / `136 GiB`** | **`200 GiB`（原 `264 GiB`，直降 `64 GiB`）** |

- **同卷（`workDir` 与 `targetDir` 位于同一 Windows 分区）**：**`max(diskSizeGiB + 72, diskSizeGiB + 8, 120) GiB`**。由于插件自产独立 `qcow2` 系统盘采用同卷零复制原子接管（省去约 `42 GiB` NTFS 导入复制），`80 GiB` 目标盘同卷门槛从 `168 GiB` 降至 **`152 GiB`**，面板默认 `128 GiB` 目标盘同卷门槛从 `264 GiB` 直降至 **`200 GiB`**（立省 **`64 GiB`**）。
- **跨卷（`workDir` 与 `targetDir` 分属不同分区）**：独立工作卷仍为 **`diskSizeGiB + 72 GiB`**（`workDir` 留空默认 `<pluginDataDir>`），独立目标卷仍为 **`max(120, diskSizeGiB + 8) GiB`**（通过 `import` 导入外部现成磁盘时仍执行复制，不会移动你的源文件）。
- **缓存同卷叠加**：若 `<pluginDataDir>/cache/` 与上述任一目录同卷，需在该卷门槛之上另加**尚未下载的缓存体积**；若缓存位于独立分区，则单独校验该分区空间。

开启自动下载 IPSW 且缓存为空时，首次全网下载约 **`44.9 GB`（`41.8 GiB`）** 素材（4 个固定大文件合计 `41.78 GiB` / 约 `41.8 GiB` / 约 `44.9 GB`；若本地已提供外部 IPSW，仅下载其余素材约 **`18 GiB`（`19.3 GB`）** 且不会把外部 IPSW 拷进默认缓存；另需手动准备约 `1.10 GiB` 本地 Tahoe KDK），首次冷构建约 **`1.5–2 小时`**。

1. **准备供体与 KDK**：在已安装 Xcode Command Line Tools、配置好免密 SSH 与免密 `sudo` 的 macOS 26 Tahoe（`25G342`）虚拟机中跑完自检后**正常关机**，并从 Apple Developer 下载 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`。
2. **安装并启用插件**：务必从 [GitHub Releases](https://github.com/reiasu2/reims-goldengate/releases) 下载构建好的插件包 **`reims.goldengate-<version>.zip`**（文件名带点号——**切勿**从 Tags 页面下载 `Source code (zip)` 即 `reims-goldengate-<version>.zip`，源码包不含编译好的 sidecar 且多一层目录，会被 Reims-Go 预安装安全检查以 `Cannot read plugin.json manifest` 拦截），在 Reims-Go「插件 → 已安装」本地导入并勾选批准 L3 原生执行（或在 PowerShell 切到 Reims-Go 安装目录依次执行 `.\reims-go.exe plugin install --alpha reims.goldengate` 与 `.\reims-go.exe plugin enable --approve-high-risk reims.goldengate`；若已加入系统 `PATH` 可直接用 `reims-go ...`，也可执行 `& "完整路径\reims-go.exe" ...`），打开左侧边栏 **Golden Gate (macOS 27)**。
3. **选好 4 项开始构建**：在 **从供体构建** 选好 **供体虚拟机**、**SSH 用户名（可选覆盖）**、**本地 Tahoe KDK**，开启 **自动下载 macOS 27 IPSW**（或选择 **本地 IPSW 固件**），其余保持默认，点击 **开始构建 macOS 27** 并保持窗口打开。
4. **锁定启动与清理缓存**：完成后务必在面板 **已安装的锁定自定义 OpenCore 虚拟机** 卡片点击 **锁定启动** 开机（切勿在 Reims-Go 主列表直接启动）；确认正常后可在底部 **缓存与临时文件** 点击 **一键清理全部缓存** → **确认清理**（实际释放体积以卡片估算为准；全量下载场景下仅自动下载项即可回收约 `41.8 GiB`，勾选其他类别还会再多回收）。

👉 **需要复制即用的 SSH 免密配置与每一步详细指引？请直接阅读 [新手教程](./docs/guide.zh-CN.md)。**

```mermaid
flowchart LR
    Start["打开 Golden Gate (macOS 27) 面板"] --> Mode{"手头有现成 macOS 27 盘吗？"}
    Mode -- "没有（从零装机）" --> Prep["准备停机 Tahoe 25G342 + 本地 KDK"]
    Prep --> Build["从供体构建：点击 开始构建 macOS 27"]
    Mode -- "已有磁盘 + OpenCore / EFI" --> Import["导入已有磁盘：点击 导入 macOS 27 虚拟机"]
    Build --> Launch["在 已安装的锁定自定义 OpenCore 虚拟机 点击 锁定启动"]
    Import --> Launch
```

## 性能优化与防卡顿指南

- **调低高分辨率并锁定客体渲染分辨率（`fixedDisplayMode` / `set-vm-display-mode`）**：高分辨率（如 `2560×1600`，单张 `BGRA8` 缓冲约 `15.6 MiB`，像素量约为 `1080p` 的两倍）以及在高 DPI 屏幕或拉大窗口时未锁定客体显示被抬升至 `3840×2160`（4K，**`31.64 MiB`**），都会显著拉高 vGPU 负载。若在 `2560×1600` 下明显卡顿，建议先降到 **`1920×1080`**（**`7.91 MiB`**）或 **`1440×900`**（**`4.94 MiB`**）并开启 `fixedDisplayMode`，将客体渲染像素固定在所选模式并由宿主缩放输出。该功能需要支持 `display-fixed-mode` 能力的 `reims-vgpu` 运行时（`status.displayFixedModeSupported == true`，`launch-vm` 时自动注入 `REIMS_VGPU_WINDOW_FIXED_MODE=1`）；可在 `build` / `import` / `launch-vm` 阶段指定，或在停机状态下通过 `set-vm-display-mode` 一键切换。
- **日用安静模式 vs 诊断串口日志（`logsEnabled` / `set-vm-logging`）**：新建与导入默认启用日用安静模式（`logsEnabled=false`），关闭高频客体串口写盘（`reims-ctl set <name> --logs false`），同时完整保留宿主 `qemu.log` 启动错误与警告日志。需要排查启动或内核问题时，将虚拟机正常关机后即可在面板或通过 `set-vm-logging` 一键开启诊断串口日志（需运行时支持 `reims-ctl set --logs`）。
- **`NVMe` 高速存储、Liquid Glass 减负与半透明 UI 闪烁缓解**：新虚拟机默认启用 `NVMe`（`diskController=nvme`，也可选 `virtio` / `ahci`，或停机后用 `set-vm-disk-controller` 一键切换）。进入 macOS 27 后建议在「**系统设置 → 辅助功能 → 显示**」开启「降低透明度」（可叠加开启「减少动态效果」），既能减轻 Liquid Glass 合成压力，也能缓解 Dock / 系统设置侧边栏等半透明区域偶发闪烁或色块（该现象优先与虚拟 GPU `reims-vgpu` / `metal2vulkan` 的半透明背景合成路径有关，同时建议更新 Reims-Go 引擎后，在 GoldenGate「修复引导」中勾选「注入当前运行时 Reims GPU 驱动」再应用修复——或在卡片提示自动同步时点「锁定启动」——以同步匹配驱动，并在固定 `1920×1080` 下复测，详见[性能与排障](./docs/troubleshooting.zh-CN.md)）。首启进入桌面先静置 3–5 分钟等待 Spotlight / 照片后台索引平稳，并参考宿主当前可用物理内存（`host.availableRAMGB`）保守分配虚拟机内存。
- **构建提速与降盘优化**：同卷自产独立 `qcow2` 系统盘采用零复制原子接管（`zeroCopyTakeover: true`，省去约 `42 GiB` NTFS 导入复制）；供体一次性 `260 GiB` 临时 `scratch.qcow2` 启用 `cache=unsafe,l2-cache-size=32M` 跳过临时盘冗余宿主刷盘，而成品 `target.qcow2` 严格保持安全持久化 `cache=writeback`（配 `12–32 MiB` 按容量缩放 L2 缓存）且原供体盘保持 `snapshot=on` 只读零修改；userspace/kernel 产物生成后提前释放已消费的 **`12.75 GiB`** IPSW `.aea` 密文（完整保留 `payload/` 与 `14/14` 冻结输入哈希）；同轮冷构建对首次展开的 KDK 复用 APFS 克隆只读子集（`Extensions` + `SystemVersion.plist`），省去第二次约 **`4.67 GiB`** `KernelDebugKit.pkg` 展开写入。

## 命令行与 Sidecar 命令参考

### `build` / `import` / `launch-vm` 共享与新增参数说明

- **`build` 与 `import` 硬件及运行参数**：`name`（必填）、`operationId`、`dataRoot`、`targetDir`、`ipswPath`、`diskController`（默认 `nvme`，可选 `virtio` / `ahci`）、`cpus`、`memory`、`resolution`（如 `1920x1080` 或 `1440x900`）、`gpu`、`injectReimsGPU`（CLI 与 `import` 省略时默认 `false` 即 `vmware-svga`；面板「从供体构建」在预编译驱动就绪时默认 `true` 即 `reims-vgpu`）、**`fixedDisplayMode`**（`bool`，默认 `false`——将固定客体像素开关持久化到 `.reims-go-custom-opencore.json`；仅对 Reims vGPU（`reims-vgpu`）虚拟机生效，CLI / `import` 需显式传 `injectReimsGPU=true`，由 `launch-vm` 在支持 `display-fixed-mode` 的运行时上应用）、**`logsEnabled`**（`bool`，默认 `false`——默认关闭诊断串口日志、开启日用安静模式；设 `true` 开启诊断串口日志）、**`showBootMenu`**（`bool`，可选——`build` 省略时默认 `false`，自动跳过启动菜单写入 `ShowPicker=false, Timeout=3` 且绝不修改 Tahoe 供体快照 EFI；`import` 省略时保留导入 EFI 原有的 `ShowPicker`/`Timeout` 不变，显式传入 `false` 或 `true` 时分别写入 `ShowPicker=false, Timeout=3` 或 `ShowPicker=true, Timeout=15`）、`start`（`bool`）与 `wait`（RPC 默认 `false`，直连 CLI 默认 `true`）。
- **`launch-vm` 参数**：`name`（必填）、可选 `dataRoot`、可选 **`fixedDisplayMode`**（`bool`——在虚拟机完全停机状态下传入时，先原子更新 `.reims-go-custom-opencore.json` 再启动并返回 `fixedDisplayModeApplied`；省略时沿用已保存的 `fixedDisplayMode` 配置；切换串口日志请在停机时调用 `set-vm-logging`）。

### PowerShell CLI 示例

**1. 终端前台直连 CLI（`reims-goldengate.exe` —— 耗时的 `build` / `import` 必用；请将 `$root`、名称与路径替换为实际值；CLI 省略参数时 `diskSizeGiB` 默认 `80` GiB、`injectReimsGPU` 默认 `false`）**：

```powershell
$root = 'D:\Data\reims-go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.8\bin\reims-goldengate.exe'

& $gg --data-dir $dir status                                                               # 查看环境、运行时能力与缓存状态
& $gg --data-dir $dir build name=macos-goldengate donorName=Tahoe sshUser=admin `
  downloadIPSW=true 'kdkPath=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' `
  diskSizeGiB=128 diskController=nvme resolution=1920x1080 fixedDisplayMode=true `
  logsEnabled=false showBootMenu=false injectReimsGPU=true                                 # 从停机供体构建（showBootMenu 默认 false 自动引导）
& $gg --data-dir $dir import name=ImportedGG 'diskPath=D:\VM\disk.qcow2' 'efiDir=D:\VM\boot' `
  diskController=nvme fixedDisplayMode=true logsEnabled=false injectReimsGPU=true          # 导入已有磁盘（efiDir 填含 EFI 子目录的父目录）
& $gg --data-dir $dir launch-vm name=macos-goldengate fixedDisplayMode=true                # 停机保存固定分辨率并安全锁定启动
& $gg --data-dir $dir set-vm-boot-menu name=macos-goldengate showBootMenu=false            # 切换 OpenCore 启动菜单（需停机执行）
& $gg --data-dir $dir set-vm-display-mode name=macos-goldengate fixedDisplayMode=true      # 切换固定客体分辨率（需停机执行）
& $gg --data-dir $dir set-vm-logging name=macos-goldengate logsEnabled=true                # 切换诊断串口日志（需停机执行）
& $gg --data-dir $dir clear-cache scopes=downloads,partial                                 # 清理下载与分片缓存（无空格）
```

**2. 宿主 CLI（`reims-go plugin run` —— 仅限 30 秒内完成的快速同步命令）**：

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

> - **停机执行前提**：`set-vm-boot-menu`、`set-vm-disk-controller`、`set-vm-display-mode`、`set-vm-logging` 与 `repair-opencore`（以及在 `launch-vm` 中显式传入 `fixedDisplayMode=...`）均要求目标虚拟机处于**正常关机状态（`stopped`、无残留 QEMU PID 且无挂起状态）**。
> - **OpenCore 自动引导与进入 `Recovery 26.7.3`**：自 `0.1.0-alpha.8` 起新构建 VM 默认自动跳过启动菜单（`ShowPicker=false, Timeout=3`），已有旧 VM（如 `alpha.6` 构建的 VM）无需重装，停机后可在面板卡片或通过 `set-vm-boot-menu` 一键切换；如需进入 `Recovery 26.7.3`，可在开机早期按 `Esc` / `0` 呼出菜单（或在停机后开启显示启动菜单 `showBootMenu=true`，15 秒倒计时），并在菜单中选择 `Recovery 26.7.3`（若部分导入或旧 EFI 启用了 `HideAuxiliary=true` 未显示 Recovery，在菜单内按 `Space` 空格显示辅助项）。**切勿**对 GoldenGate VM 使用普通 VM 的 `update-opencore`，以免覆盖 macOS 27 专用的引导绑定。
> - **`efiDir` 目录层级**：须传入**包含 `EFI` 子目录的上一级目录**（如上方 `D:\VM\boot`，其下应能看到 `EFI\BOOT\BOOTx64.efi`、`EFI\OC\OpenCore.efi`、`EFI\OC\config.plist`，导入还要求 `EFI\OC\Kexts\HaoExec.kext`），切勿直接选中最里面的 `D:\VM\boot\EFI` 文件夹本身（否则插件会再找一层 `EFI` 而报错）。
> - **超时提醒**：公版 `reims-go plugin run` 有 30 秒单命令超时且返回后立即销毁一次性后台进程，耗时的 `build` / `import` 请使用侧边栏面板或上方 `reims-goldengate.exe` 前台直连命令。

### Sidecar 命令表（全部 14 条命令）

| 命令 ID | 模式 | 核心参数、前置条件与返回字段 |
| :--- | :--- | :--- |
| `status` | 同步 | 可选 `dataRoot`。返回 `supported`、`runtimeCommit`、`displayFixedModeSupported`、`prebuiltKextsReady`、7 项输入预检字段、`spaceBudget`（含 `sameVolumeUsesZeroCopy: true`）、`cacheSummary`、`host`（含 `availableRAMGB`）、`donors`、`lockedVMs`（含 `fixedDisplayMode`、`logsEnabled`、`showBootMenu`、`canChangeBootMenu`、`canChangeLogging`、`canChangeDiskController`）及当前进程 `activeOperation`。 |
| `pick-path` | 同步 | 必填 `kind`（`file` 或 `dir`）；可选 `title`、`filter`、`initialPath`。调用 Windows 原生文件/目录选择框并返回 `path`、`name`、`canceled`。 |
| `inspect-ipsw` | 同步 | 必填 `ipswPath`。读取 Restore IPSW 内 `BuildManifest` 元数据并返回 `name`、`sizeBytes`、`version`、`build`、`supported`、`reason`。 |
| `build` | 异步 RPC / 同步 `wait=true` | 含共享硬件/运行参数（含 `fixedDisplayMode`、`logsEnabled`、默认 `false` 的 `showBootMenu`、`diskController`）+ 必填 `name`、`donorName`；可选 `sshUser`、`sshKeyPath`、`downloadIPSW`、`ipswPath`、`kdkPath`、`releaseManifestPath`、`releaseSigPath`、`allowUnsignedRelease`、`diskSizeGiB`（`>= 80`；CLI 默认 `80`，面板默认 `128`）、`workDir`。`operation.result` 含 `fixedDisplayMode`、`logsEnabled`、`showBootMenu` 与 `zeroCopyTakeover`。 |
| `import` | 异步 RPC / 同步 `wait=true` | 含共享硬件/运行参数（含 `fixedDisplayMode`、`logsEnabled`、省略时保留原 EFI 菜单设置的 `showBootMenu`、`diskController`）+ 必填 `name`、`diskPath`，以及 `openCorePath` 或 `efiDir`（包含 `EFI/` 的父目录）至少一项；可选 `ovmfDir`、`ipswPath`。`operation.result` 含 `fixedDisplayMode`、`logsEnabled` 与 `showBootMenu`。 |
| `operation-status` | 同步 | 可选 `operationId`（省略时仅返回当前进程活跃任务并重置宿主 5 分钟空闲计时；显式传入时跨进程读取 `<pluginDataDir>/operations/<id>.json`）。 |
| `cancel` | 同步（仅发起进程） | 必填 `operationId`。向发起该任务的进程请求协作式取消，并清理临时供体会话与暂存目录。 |
| `launch-vm` | 同步 | 必填 `name`；可选 `dataRoot`、`fixedDisplayMode`（`bool`，停机传入时先持久化再启动）。按需先同步 Reims GPU 驱动、校验/自愈锁定 OpenCore，在开启且运行时支持时注入 `REIMS_VGPU_WINDOW_FIXED_MODE=1`，返回 `ok`、`started`、`name`、`restored`、`gpuSynced`、`fixedDisplayModeApplied`、`error`。 |
| `set-vm-disk-controller` | 同步 | 必填 `name`、`diskController`（`nvme` / `virtio` / `ahci`）；可选 `dataRoot`。**需停机执行（无 PID、未挂起）**且运行时支持 `reims-ctl set --disk-controller`，返回 `ok`、`name`、`diskController`、`previousDiskController`。 |
| `set-vm-display-mode` | 同步 | 必填 `name`、`fixedDisplayMode`（`bool`）；可选 `dataRoot`。**已锁定 Golden Gate 虚拟机需停机执行（无 PID、未挂起）**，原子更新 `.reims-go-custom-opencore.json` 供下次冷启动生效，返回 `ok`、`name`、`fixedDisplayMode`、`supportedByRuntime`。 |
| `set-vm-logging` | 同步 | 必填 `name`、`logsEnabled`（`bool`）；可选 `dataRoot`。**需停机执行（无 PID、未挂起）**且运行时支持 `reims-ctl set <name> --logs <true/false>`，返回 `ok`、`name`、`logsEnabled`、`previousLogsEnabled`。 |
| `set-vm-boot-menu` | 同步 | 必填 `name`、`showBootMenu`（`bool`：`false` → 自动引导 `ShowPicker=false, Timeout=3`；`true` → 15 秒菜单 `ShowPicker=true, Timeout=15`）。**已锁定 Golden Gate 虚拟机需停机执行（无 PID、未挂起）**且具备 `.reims-go-efi/EFI/OC/config.plist`（绝不修改系统盘或 `OVMF_VARS.fd`），返回 `ok`、`name`、`showBootMenu`、`previousShowBootMenu`、`timeout`。 |
| `clear-cache` | 同步 | 必填 `scopes`（`downloads`、`partial`、`generated`、`staleWorkspaces`、`all`）。无活跃任务时严格在 `<pluginDataDir>` 内清理所选缓存（绝不触碰手动 KDK、已注册虚拟机或外部路径），返回 `ok`、`freedBytes`、`removedCount`、`removed`、`cacheSummary`。 |
| `repair-opencore` | 同步 | 必填 `name`；可选 `openCorePath`、`efiDir`（包含 `EFI/` 的父目录）、`injectReimsGPU`、`dataRoot`。**锁定虚拟机需停机执行**，恢复或重建锁定的 `opencore.qcow2` 与 `.reims-go-custom-opencore.backup.qcow2`。 |

## 从源码构建与打包

需要 Windows x64、Go 1.26+、Node.js（用于将面板样式/脚本内联至 `panel/index.html` 并运行面板单元测试）以及支持 `pluginApi ^1.2.0` 的公版 `reims-go`：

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

## 文档导航

| 文档 | 适合谁看 | 包含内容 |
| :--- | :--- | :--- |
| [**新手教程**](./docs/guide.zh-CN.md) | 第一次装机的普通用户 | 1 分钟环境检查、磁盘空间速查表、Windows/macOS 复制即用的 SSH 免密配置、4 项核心配置构建、首启防卡顿与导入现成磁盘 |
| [**性能与排障**](./docs/troubleshooting.zh-CN.md) | 觉得画面卡顿或遇到报错 | 旧盘一键切 `NVMe`、Liquid Glass 减负优化、`GG_*` 错误码逐条速查、引导误覆盖恢复与诊断摘要收集 |
| [**技术手册**](./docs/reference.zh-CN.md) | 进阶用户与插件开发者 | 供体快照隔离原理、固定资产与 SHA-256 清单、空间公式、CLI/JSON-RPC 参考与源码打包流程 |

## 免责与许可

- 本插件**不打包、不分发**任何 Apple 系统镜像、KDK、内核扩展或专有文件；所需 Apple 组件均由你在本机自行获取并仅留存于本机。macOS 许可协议仅允许在 Apple 硬件上虚拟化，请勿用于个人学习与技术研究之外的用途。
- 本仓库代码采用 [Apache-2.0](./LICENSE) 协议开源，按「现状」提供。
- 感谢 [lythka/hao-patcher](https://github.com/lythka/hao-patcher)、[Nwflower/Reims-Go](https://github.com/Nwflower/Reims-Go)、[steelbrain/reims-vgpu](https://github.com/steelbrain/reims-vgpu)、[Dortania PatcherSupportPkg](https://github.com/dortania/PatcherSupportPkg) 与 [Acidanthera OpenCorePkg](https://github.com/acidanthera/OpenCorePkg) 等上游项目。

<p align="center"><sub>本插件与 Apple Inc. 无隶属关系。macOS 是 Apple Inc. 的注册商标。</sub></p>
