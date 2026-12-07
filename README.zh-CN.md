# Reims-Go Golden Gate (macOS 27) 插件

[English](README.md) | 简体中文

> [!WARNING]
> **实验测试版（Alpha）· 当前可用性较低，仅供尝鲜与开发者测试，暂不建议用于日常使用或生产环境。**
> - 本插件面向基于 x86-64 混合实验路线（Golden Gate `26B131` + Tahoe `25G342` 供体）的 macOS 27.2.1 预览环境，系统本身存在已知兼容性与显示瑕疵（例如「系统设置」侧边栏部分 SF Symbols 矢量图标可能缺失、部分应用/功能不稳定）。
> - 构建流程对固定版本、Windows 宿主机工作目录与目标目录可用空间（设目标盘容量为 `diskSizeGiB`，独立工作卷 `workDir` 需预留 `diskSizeGiB + 72 GiB`［CLI 最小/默认 `80 GiB` 盘为 `152 GiB`，面板新建默认 `128 GiB` 盘为 `200 GiB`］，独立目标卷 `targetDir` 需预留 `max(120, diskSizeGiB + 8) GiB`［`80 GiB` 盘为 `120 GiB`，`128 GiB` 盘为 `136 GiB`］，`workDir` 与 `targetDir` 同卷时需预留 `max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`［`80 GiB` 盘为 `168 GiB`，`128 GiB` 盘为 `264 GiB`］；若 `<pluginDataDir>/cache/` 位于同一卷，还需另加尚未下载的缓存体积；`workDir` 留空默认落入 `<pluginDataDir>`，供体虚拟机自身根盘无需扩容）及 `reims-vgpu` 运行时版本要求严格，随时可能因上游系统或运行时更新发生破坏性变更。

`reims.goldengate`（`0.1.0-alpha.6`）是面向 Windows x64（`windows-x64`）的独立社区实验性 Reims-Go L3 插件（[`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)），用于构建、导入、调优并安全启动 x86-64 macOS 27 Golden Gate 虚拟机。插件包含双入口原生 Windows 可执行文件（`bin/reims-goldengate.exe`，同时承担 Reims-Go JSON-RPC Sidecar 与终端前台直连 CLI）与沙箱侧边栏面板（`panel/index.html`），新建虚拟机默认采用 `NVMe` 磁盘控制器（在支持控制器切换的运行时上支持停机一键切换控制器，并支持安全清理约 `41.8 GiB` / `~44.9 GB` 以上构建缓存），支持锁定 OpenCore 自动备份自愈、GPT EFI 系统分区封装以及随宿主运行时自动同步 Reims GPU 驱动，可直接安装到公版 `Reims-Go`（`pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`）使用，无需等待主仓库合入额外 PR。

## 定位与实验性边界

- **固定构建版本与空间门槛**：当前 `alpha` 版本固定面向目标系统 macOS `27.2.1`（构建号 `26B131`）及 macOS 26 Tahoe 供体环境（构建号 `25G342`）。构建要求目标虚拟磁盘容量 `diskSizeGiB` 不小于 `80 GiB`（`minDiskSizeGiB: 80`；CLI 省略参数时取最小 `80 GiB`，面板新建默认容量为 `128 GiB`；`workDir` 留空时默认落入 `<pluginDataDir>`）。宿主预检按卷执行精确空间公式：独立工作卷（`workDir`）需 **`diskSizeGiB + 72 GiB`**（`80 GiB` 目标盘 = **`152 GiB`**，面板默认 `128 GiB` 目标盘 = **`200 GiB`**）；独立目标卷（`targetDir`）需 **`max(120, diskSizeGiB + 8) GiB`**（`minFreeSpaceGiB: 120`；`80 GiB` 盘 = **`120 GiB`**，`128 GiB` 盘 = **`136 GiB`**）；工作卷与目标卷同卷时需 **`max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`**（`80 GiB` 盘 = **`168 GiB`**，`128 GiB` 盘 = **`264 GiB`**）。若 `<pluginDataDir>/cache/` 位于同一卷，还需另加尚未下载的缓存体积。全部临时构建磁盘（`scratch.qcow2` 与 `target.qcow2`）均位于 Windows 宿主机 `workDir` 并在构建结束时自动清理；供体虚拟机自身根盘（如 `128 GiB` 盘剩余约 `50 GiB`）**无需扩容**。
- **独立 `pluginApi ^1.2.0` 架构（零主仓 PR 依赖）**：开箱兼容公版 `Reims-Go`（`pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`）。运行时能力探测、输入材料只读预检、Windows 原生文件与目录选择器（`pick-path`）、`BuildManifest` 校验、绑定 `26B131` 的 Golden Gate 补丁与资源清单（`hao-patcher`、`hao-runtime`、`OpenCore`、`Lilu`、`CryptexFixup`、`VirtualSMC`、`blacktop/ipsw`、`HfsPlus` EFI、Tahoe `InstallAssistant`、Dortania `PatcherSupportPkg 2.0.5`、固定独立版供体 `CPython 3.14.10`、Restore IPSW 与 KDK 处理、同源开源辅助工具受控重封、供体现场生成 `26B131` 内核修补材料与按指纹缓存复用，以及已签名/未签名发布清单本地附件桥接）、一次性 `snapshot=on` 隔离供体会话管理（临时 `donor-opencore.qcow2` + 临时 `OVMF_VARS.fd` + 带扇区标记校验的双临时稀疏盘）、本机回环 HTTP 资源桥、客体 SSH 组装（支持可选单次 `sshKeyPath`）、OpenCore 镜像生成、`.reims-go-custom-opencore.json` 与 `.reims-go-custom-opencore.backup.qcow2` 注册、带阶段耗时记录的跨进程操作持久化、停机虚拟机磁盘控制器切换（`set-vm-disk-controller`）、分项缓存安全清理（`clear-cache`）、OpenCore 备份自愈修复（`repair-opencore`）以及锁定虚拟机安全启动（`launch-vm`）均自包含在本仓库内。
- **不打包专有产物与本机许可边界**：插件分发包不包含任何 Apple 系统镜像、KDK、Apple kext、`BootKernelExtensions.kc`、Rosetta/dyld 缓存或专有密钥字面量；所有 Apple 输入与本机生成的内核修补缓存仅留存在用户本机，绝不进入插件发布包。Restore IPSW 可由用户提供本地文件或下载至 `<pluginDataDir>/cache/`；`PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）直接从 Dortania 官方发布源下载至用户本地 `<pluginDataDir>/cache/Universal-Binaries.dmg` 并遵循其原始发行许可；`IntelCommpage`（改编自 Apple XNU）在供体本机编译并在本地缓存 `provenance.json` 中保留 APSL 声明（`APPLE_LICENSE`）；Tahoe `25G342` 供体 KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`）不会自动下载，须在本地指定或预先放入 `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`。
- **运行模型说明**：插件清单仅声明最小权限 `permissions: ["ui:slot"]`，面板仅通过标准 `bridgeApi ^1.0.0`（`hello`、`events.subscribe`、`command.invoke`）通信。由于 `reims.goldengate` 含有原生 L3 可执行程序（`bin/reims-goldengate.exe`），启用时需在 Reims-Go 中批准社区 L3 原生执行，且程序在操作系统层面以当前 Windows 登录账户权限运行。

## 快速上手

按以下四步即可从零完成 macOS 27 Golden Gate（`26B131`）虚拟机的构建与首启配置（若已有现成 Golden Gate 系统盘与 EFI，可直接切到面板的「导入已有磁盘」）：

1. **准备 macOS 26 Tahoe（`25G342`）供体虚拟机**：
   - 在 Reims-Go 中启动一台启用网络并已弹出安装介质的 x86-64 macOS 26 Tahoe（`25G342`）虚拟机（无需手动安装 Python，也无需扩容供体根盘）。
   - 安装 **Apple Xcode Command Line Tools**：
     ```sh
     xcode-select --install
     ```
   - 打开「系统设置 → 通用 → 共享 → 远程登录」（SSH），配置 Windows 免密公钥登录（在 Windows 终端执行 `ssh-keygen -t ed25519`，提示输入口令时按需留空回车或配合 `ssh-agent` 设置口令，将 `C:\Users\<用户名>\.ssh\id_ed25519.pub` 追加到供体的 `~/.ssh/authorized_keys`，并执行 `chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys`），再配置免密 `sudo`：
     ```sh
     echo "$USER ALL=(ALL) NOPASSWD: ALL" | sudo tee /etc/sudoers.d/goldengate && sudo chmod 440 /etc/sudoers.d/goldengate
     ```
   - 用实际用于构建的 SSH 账户验证免交互登录、`sudo -n true` 与 CLT 工具链（`xcode-select -p && xcrun --find clang && xcrun --find llvm-objdump && command -v codesign && git --version`），随后将供体**正常关机**（`stopped`，切勿挂起）。
2. **准备 Tahoe `25G342` KDK 并核对宿主磁盘空间**：
   - 登录 `developer.apple.com/download/all/`（免费 Apple 账号即可），搜索 `Kernel Debug Kit 26.7.3`（确认构建号 `25G342`），下载 **`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`**（`1.10 GiB`；插件不会自动下载 KDK）。在面板中浏览选中（`kdkPath`）或放入 `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`。
   - 确认宿主磁盘满足预检公式（设目标盘容量为 `diskSizeGiB`，面板新建默认 `128 GiB`，CLI 省略参数时最小 `80 GiB`，`workDir` 留空默认落入 `<pluginDataDir>`）：独立工作卷 `workDir` 需 **`diskSizeGiB + 72 GiB`**（`80 GiB` 盘 = `152 GiB`，`128 GiB` 盘 = `200 GiB`），独立目标卷 `targetDir` 需 **`max(120, diskSizeGiB + 8) GiB`**（`80 GiB` 盘 = `120 GiB`，`128 GiB` 盘 = `136 GiB`），工作卷与目标卷同卷时需 **`max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`**（`80 GiB` 盘 = `168 GiB`，`128 GiB` 盘 = `264 GiB`）；若 `<pluginDataDir>/cache/` 位于同一卷，还需另加尚未下载的缓存体积。
3. **保持默认 `NVMe` 与低负载分辨率发起构建**：
   - 在 Reims-Go 启用插件并打开侧边栏 **Golden Gate (macOS 27)** 面板（构建期间保持 Reims-Go 与面板处于打开状态，或在终端前台运行 `bin/reims-goldengate.exe build ...`）。
   - 选择已停机的 Tahoe 供体虚拟机、本地 `25G342` KDK 以及 `UniversalMac_27.2.1_26B131_Restore.ipsw`（选取本地文件或开启在线下载 IPSW）。
   - 磁盘控制器保持默认 **`nvme`**，分辨率优先选择 **`1920x1080`** 或 **`1440x900`**，在当前运行时支持预编译 kext 时保持开启 **Reims GPU 驱动注入**，并为宿主机预留充足可用内存余量后开始构建。
4. **安全启动与首次开机配置**：
   - 务必从 **Golden Gate (macOS 27)** 面板点击「锁定启动」或执行 `reims-go plugin run reims.goldengate launch-vm name=<vm>` 启动（从 Reims-Go 主列表直接启动会覆盖锁定的自定义 OpenCore 镜像）。
   - 完成设置助理进入桌面后，先等待几分钟让 Spotlight / Photos / iCloud 后台初始索引平稳；若拖窗或动画发卡，前往 macOS「系统设置 → 辅助功能 → 显示」开启**降低透明度**与**减少动态效果**。确认虚拟机正常后，可在面板的「缓存与临时文件」卡片安全清理构建缓存（缓存齐备时通常可释放约 **41.8 GiB / ~44.9 GB** 以上，且不会误删手工 KDK）。

### 首次下载体积、冷构建耗时与四阶段说明

- **首次自动联网下载量（约 41.8 GiB / ~44.9 GB）与手工 KDK（1.10 GiB）**：当 `<pluginDataDir>/cache/` 为空时，默认构建模式会通过 HTTP/HTTPS 自动下载 **4 件联网大件**（支持 `.part` HTTP `Range` 自动断点续传与严格 SHA-256 校验）——`UniversalMac_27.2.1_26B131_Restore.ipsw`（**23.84 GiB**，本地指定 `ipswPath` 时免下载）、Tahoe `InstallAssistant.pkg`（**17.13 GiB**）、Dortania `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`，**0.80 GiB**）与独立版供体 `CPython 3.14.10`（**26 MiB**）——另含若干固定开源小包，自动下载合计约 **41.8 GiB（~44.9 GB）**；而 Tahoe `25G342` KDK（**1.10 GiB**）需由用户手工从 Apple Developer 下载提供（插件绝不自动下载）。
- **首次无修补缓存冷构建耗时（约 1.5–2 小时）**：在宿主下载已就绪、供体现场修补缓存为空的条件下，全链路冷构建通常耗时 **1.5–2 小时**（端到端实测约 **2 小时 11 分** / `7,859.5` 秒；首次联网下载时间视带宽另计）。后续在同一未改动供体上再次构建会自动复用 `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/`，跳过引导 KC 链接与内核修补编译。
- **四个构建阶段分别在做什么**：
  - `download`：执行宿主各卷可用空间预检、校验本地 KDK/IPSW，并在 Windows 宿主端下载/续传及校验尚缺的缓存归档。
  - `prepare`：以无头只读快照（`snapshot=on`）模式拉起 Tahoe 供体会话并挂载扇区标记校验通过的 `scratch.qcow2`（`/Volumes/GGScratch`）与 `target.qcow2`，经回环 HTTP 桥流式传入输入材料，编译并受控重封白名单开源辅助工具，在冷构建时离线链接引导用 `BootKernelExtensions.kc` 并编译 3 项 `26B131` 内核修补材料，核验全部 `14/14` 冻结输入锁后完成 `stage-kit` 暂存。
  - `assemble`：对 `target.qcow2` 分区并格式化（GPT ESP + APFS System/Data/Preboot/Recovery/VM 卷组），写入 System 文件树与 Data 模板、配置 APFS firmlink、链接目标盘 `BootKernelExtensions.kc` 与 `SystemKernelExtensions.kc`、组装并密封 OS/App Cryptex、修复权限、创建 System 快照、执行后置补丁与 `finalBinder` KC 绑定，并校验 `IntelCommpage` 与导出 EFI 内 kext 签名（对应 `50% -> 75%` 区间，实时回报细粒度子步骤与阶段耗时）。
  - `upload`：回传并校验 EFI 归档内容完整性（及归档内 kext 签名校验），正常关停临时供体会话并删除 `scratch.qcow2`，提交验证通过的内核修补缓存，在 Reims-Go 中注册锁定的 Golden Gate 虚拟机（设置 `diskController`、锁定 OpenCore 备份保护与可选 Reims GPU 驱动注入），清理临时工作区后进入 `complete`（`100%`）。

## 性能优化与防卡顿指南

- **磁盘控制器（默认 `NVMe`，可选实验性 `VirtIO`，旧版虚拟机停机一键切换）**：
  - `0.1.0-alpha.6` 起新建与导入会显式默认请求 **`nvme`**（`diskController=nvme`）——区别于旧版插件（`alpha.4` / `alpha.5`）未传 `--disk-controller` 而沿用 `reims-ctl` 自身默认控制器（如传统 SATA `ahci`）；同时可选实验性 **`virtio`**（`diskController=virtio`，配合新版运行时与客体驱动走独立 QEMU I/O 线程）与兼容项 **`ahci`**（`diskController=ahci`）。注意区分**旧版插件**与**不支持 `--disk-controller` 的旧版 `reims-vgpu` 运行时**：若旧版运行时的 `reims-ctl` 本身不支持 `--disk-controller` 参数，则**无法切换控制器**，注册时会保留该运行时自身创建的实际控制器（如实回报生效的 `diskController` 并在与请求不一致时记录 `result.diskControllerFallback`；升级 `reims-vgpu` 运行时后即可切换）。
  - **在支持 `--disk-controller` 的运行时上，旧版 `alpha.4` / `alpha.5` 建好的虚拟机无需重构建**：将虚拟机正常关机（`stopped`，非运行或挂起状态且无残留进程 PID）后，直接在面板「已安装的锁定自定义 OpenCore 虚拟机」卡片中点击「切换控制器」切为 **`nvme`**（或 `virtio`），或执行 `reims-go plugin run reims.goldengate set-vm-disk-controller name=<vm> diskController=nvme`。
- **显示分辨率与 macOS 27 Liquid Glass**：
  - 建议优先使用 **`1920x1080`**（默认推荐）或 **`1440x900`**（低负载预设）。高分辨率（`2560x1440` / `3840x2160`）会成倍放大合成像素面积，叠加 macOS 27 **Liquid Glass** 实时背景模糊与大纹理拷贝会显著加重 vGPU 负载。
  - 若桌面拖窗或展开菜单掉帧卡顿，优先进入 macOS「系统设置 → 辅助功能 → 显示」，开启**降低透明度（Reduce transparency）**与**减少动态效果（Reduce motion）**；同时确认虚拟机已启用 `reims-vgpu`（`ReimsGraphics`）而非 `vmware-svga` 软件回退，且 QEMU 选中了预期的宿主物理显卡。
- **首次启动后台索引**：
  - 首次进入桌面后的数分钟内，**Spotlight** 索引、**Photos** 照片库分析与 **iCloud** 同步会密集争抢 CPU 及稀疏 `qcow2` / APFS 首写磁盘 I/O。建议先等待几分钟待后台平稳后再评估流畅度（初次测试时也可先移除桌面 Photos 小组件或推迟开启云同步）。
- **宿主机内存余量与运行时版本更新**：
  - 分配虚拟机内存时请参考宿主机**当前可用物理内存**（`host.availableRAMGB`）留足余量，避免宿主发生内存换页或挤压 QEMU 的 vGPU 与 I/O 线程（尤其在同时开着其他虚拟机或大型宿主软件时）。
  - 保持 Reims-Go 的 `reims-vgpu` 运行时更新，以获取较新的 QEMU WHPX doorbell、MMIO 快路径与 Windows AIO / IOThread 优化（通过 `launch-vm` 启动时也会自动同步新版预编译 Reims GPU 驱动）。
- **安全回收约 41.8 GiB（~44.9 GB）以上构建缓存（`clear-cache`）**：
  - 确认新建虚拟机正常可用且当前无运行中的 `build` / `import` 任务后，可在侧边栏面板的「缓存与临时文件」卡片（或调用 `clear-cache` 命令传入 `scopes=downloads,partial` 或 `scopes=all`）按类别查看并清理自动联网下载件（`downloads`）、中断残留 `.part` 文件（`partial`）、供体现场生成缓存（`generated`）与残留 `goldengate-*` 临时工作目录（`staleWorkspaces`）。`clear-cache` 仅作用于插件自身 `<pluginDataDir>`：`downloads` **仅清理自动联网下载件**，**不会误删**外部手工选择的 KDK，也**不会误删**放在 `<pluginDataDir>/cache/` 目录下的手工 KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`），且绝不触碰已注册的虚拟机目录、手工 `cache/source-inputs/` 或用户外部文件；实际可释放体积以面板「缓存与临时文件」（`cacheSummary`）实测统计为准（通常在缓存齐备时可释放约 **41.8 GiB / ~44.9 GB** 以上）。

## 前置条件

### 宿主机与客户端

- Windows x64（`windows-x64`）。
- 支持 `pluginApi ^1.2.0`、`uiApi ^2.1.0` 与 `bridgeApi ^1.0.0` 的公版 `Reims-Go` 客户端（无需额外主仓 PR），已配置内置 macOS 支持并激活支持 `reims-ctl create --opencore` 与 `reims-graphics-pci` 的 `reims-vgpu` 运行时（如需开启 Reims GPU 驱动注入，还需具备 `reims-vgpu-compile` 与预编译 Reims GPU kext）。
- Windows `PATH` 中包含本地 `OpenSSH` 客户端（`ssh`，供体组装阶段通过 `BatchMode` 连接）与 `git`（默认源码构建模式下用于在宿主准备固定提交的离线 Git 源码 bundle）。
- 目标虚拟磁盘容量（`diskSizeGiB`）不小于 `80 GiB`（CLI 省略参数时取最小 `80 GiB`，面板新建默认容量为 `128 GiB`；`workDir` 留空默认落入 `<pluginDataDir>`），且宿主机各卷可用空间满足预检精确公式：独立工作卷（`workDir`）至少预留 **`diskSizeGiB + 72 GiB`**（`80 GiB` 目标盘 = `152 GiB`，面板默认 `128 GiB` 目标盘 = `200 GiB`）；独立目标卷（`targetDir`）至少预留 **`max(120, diskSizeGiB + 8) GiB`**（`80 GiB` 盘 = `120 GiB`，`128 GiB` 盘 = `136 GiB`）；工作卷与目标卷同卷时至少预留 **`max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB`**（`80 GiB` 盘 = `168 GiB`，`128 GiB` 盘 = `264 GiB`）。若 `<pluginDataDir>/cache/` 位于同一卷，还需另加尚未下载的缓存体积（分处不同卷时独立核算）。

### 供体虚拟机（仅「从供体构建」模式需要）

「导入已有磁盘」模式无需供体虚拟机。若要从供体虚拟机构建新镜像，请先准备一台满足以下全部条件的内置 x86-64 macOS 26 Tahoe 虚拟机（供体目标构建号 `25G342`）：

1. **已安装 Apple Xcode Command Line Tools（无需手动安装 Python 3.14）**：在供体中安装匹配的 **Apple Xcode Command Line Tools**（执行 `xcode-select --install`，提供 `clang`、`clang++`、`ld`、`llvm-objdump`、`macosx` SDK、`codesign` 与 `git`），确保 CLT 工具在非交互 SSH 的 `PATH` 中可解析。**无需**在供体手动安装 Python 3.14：构建期间插件会自动下载、校验 SHA-256 并桥接固定独立版 **CPython 3.14.10**（`cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz`，SHA-256 `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03`），直接在临时工作盘（`/Volumes/GGScratch`）解压运行，不依赖供体自身 `PATH`。
2. **免交互 SSH 与免密 `sudo`**：客体 macOS 已开启「远程登录」（SSH），并为登录账户配置免密 `sudo`（`sudo -n true`），以便插件通过宿主分配的回环端口以非交互 `BatchMode` 执行组装脚本。可在插件逐虚拟机设置中配置默认 `ssh_user`，或在每次构建时传入 `sshUser`（及可选本机私钥文件路径 `sshKeyPath`；留空则沿用 OpenSSH 默认密钥/`ssh-agent`）。关机前请使用**实际用于构建的同一非交互 SSH 账户**执行以下工具链预检命令：
   ```sh
   xcode-select -p && xcrun --find clang && xcrun --find clang++ && xcrun --find ld && xcrun --find llvm-objdump && xcrun --sdk macosx --show-sdk-path && command -v codesign && git --version
   ```
   同时确认在同一非交互 SSH 会话下 `sudo -n true` 无需输入密码即可通过（例如 `ssh -o BatchMode=yes <ssh_user>@<donor_host> 'sudo -n true && ...'`，使用显式私钥时附带 `-i <sshKeyPath> -o IdentitiesOnly=yes`）。
3. **供体自身根盘无需扩容**：供体虚拟机自身根盘（例如 `128 GiB` 盘剩余约 `50 GiB`）仅承担正常的 macOS 开机开销，**无需扩容**；构建所需的临时工作盘与目标盘均挂载自 Windows 宿主机 `workDir`。
4. **已弹出安装盘并开启网络**：已弹出安装介质，且虚拟机网络已启用。
5. **正常关机（处于 `stopped` 状态）**：将供体虚拟机正常关机，确保状态为 `stopped`，无挂起状态（suspend），且自身未使用锁定的自定义 OpenCore 镜像。

**推荐首次构建准备顺序**：
1. 启动 Tahoe `25G342` 供体虚拟机，安装 **Xcode Command Line Tools**（`xcode-select --install`），并开启远程登录（SSH）与免密 `sudo`（无需手动安装 Python，也无需扩容供体根盘）。
2. 通过**实际用于构建的 SSH 账户**（及可选 SSH 私钥）执行上方非交互预检命令（以及 `sudo -n true`）。
3. 将供体虚拟机正常关机（`stopped`）。
4. 选择空间充足的 Windows 宿主机工作目录（`workDir`）与目标目录（`targetDir`），再选择已停机的供体虚拟机（含可选 `sshUser` / `sshKeyPath`）、Tahoe `25G342` KDK 与 `26B131` Restore IPSW（本地文件或开启在线下载 IPSW）。
5. 发起构建并保持 **Golden Gate (macOS 27)** 面板打开直至完成，或使用前台直连 CLI（`reims-goldengate.exe`）运行。首次现场生成构建因需自动下载独立版 `CPython 3.14.10` 与 `PatcherSupportPkg 2.0.5`，并在临时工作卷编译开源辅助工具及内核修补材料需要额外时间；后续使用同一供体再次构建时会自动复用本机内核修补缓存。

### 供体会话隔离、双临时稀疏盘与一次性快照 OpenCore

- **双临时稀疏盘与 Windows 宿主工作卷（`scratch.qcow2` + `target.qcow2`）**：
  - 每次构建会话启动时，插件会在两个空闲的 ICH9 AHCI SATA 端口（`REIMS-SCRATCH` 与 `REIMS-TARGET`）上新建两块独立稀疏盘：临时稀疏工作盘 `scratch.qcow2`（虚拟容量 `260 GiB`，格式化后严格挂载于 `/Volumes/GGScratch`）与目标盘 `target.qcow2`（`diskSizeGiB`，`>= 80 GiB`）。
  - 启动 QEMU 前，宿主为两个磁盘角色分别在固定对齐扇区偏移写入定长标识头与每会话唯一的 256 位随机扇区标记，并与 QMP 块节点交叉核验；进入客体后先对内部物理整盘（`disk[0-9]+`）执行**纯只读**逐字节匹配，并显式排除当前启动系统与 Data 卷对应的全部 APFS physical store，确认唯一命中且无冲突后才格式化 `scratch.qcow2` 或分区擦写 `target.qcow2`（出现缺失、重复、冲突或无法排除启动盘时立即以 `GG_DISK_IDENTITY` 终止，保证零写入）。
  - 由于独立版 CPython、`$work`、`$cache`、`$TOP`、`TMPDIR`、嵌套 APFS 暂存镜像与 stage-kit 装配均位于 `/Volumes/GGScratch`，供体自身根盘（如 `128 GiB` 盘剩余 `~50 GiB`）**无需扩容**；所需临时空间全部位于 Windows 宿主工作目录（`workDir`），构建完成、失败或取消后自动卸载并清理。
- **一次性隔离快照 OpenCore（`donor-opencore.qcow2` 与 `OVMF_VARS.fd` —— 绝不修改供体原盘）**：
  - 在 Tahoe 供体上装配 macOS 27 System/Data 卷组需要运行 APFS firmlink 装配工具 `fl`，其受限 entitlement 在默认 macOS SIP/AMFI 策略下会被 `amfid` 拒绝。
  - 为透明、安全地放行 `fl`，插件以只读方式提取并校验供体 EFI，**仅在一次性无头只读快照（`snapshot=on`）的临时会话目录中**生成一份临时 GPT ESP 封装的 `donor-opencore.qcow2` 与临时 `OVMF_VARS.fd`，**仅为本次临时会话**向 NVRAM（`7C436110-AB2A-4BBB-A880-FE41995C9F82` 的 `Delete` + `Add`）注入 `csr-active-config=03080000` 和 `amfi_get_out_of_my_way=1`（同时保留供体原有启动参数、ACPI、SMBIOS、网卡与 Kernel/Add 配置）。
  - 供体原系统盘全程运行于 `snapshot=on` 只读快照模式，固件代码只读；构建完成、失败或取消后专属 QEMU 进程立即结束，临时 `donor-opencore.qcow2`、临时 `OVMF_VARS.fd` 与 `scratch.qcow2` 全部销毁，**绝不修改供体原盘、原 `opencore.qcow2`、原 `OVMF_VARS.fd`、虚拟机注册信息或原始 SIP/AMFI 设置**。

### 各模式输入材料对照（默认构建 vs 发布清单 vs 导入磁盘）

| 模式 | 内核修补材料与 `PatcherSupportPkg 2.0.5` | Tahoe `25G342` KDK | 供体虚拟机（`25G342`）与 `26B131` IPSW | 其他模式专属输入 |
| :--- | :--- | :--- | :--- | :--- |
| **从供体构建（默认模式，不选发布清单）** | **自动准备 —— 不再要求手工准备 `cache/source-inputs/`。** 自动从 Dortania 官方源下载 `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）缓存至 `<pluginDataDir>/cache/Universal-Binaries.dmg`（优先复用已验证的旧 `cache/source-inputs/Universal-Binaries.dmg`），在临时构建树编译并核验同源开源辅助工具，在 Tahoe `25G342` 供体上从公开 `hao-patcher` 源码现场编译 3 项内核修补材料并原子缓存至 `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/`（复用优先级：已验证手工原版 `r44` > 匹配本机生成缓存组 > 供体现场生成） | **必需**（显式指定 `kdkPath` 或 `cachedKDKPresent == true`） | **必需**（已安装 CLT + 免密 SSH/`sudo` 的停机 `25G342` 供体，可选 `sshKeyPath`，+ 本地/缓存 IPSW 或 `downloadIPSW=true`；供体根盘无需扩容） | 无（其余固定版本公开归档、独立版 `CPython 3.14.10` 与 Tahoe `InstallAssistant.pkg` 会自动下载至 `<pluginDataDir>/cache/`，首次冷构建总下载量大于单份 IPSW） |
| **从供体构建（Release Manifest 发布清单模式）** | **按发布清单合同处理**（不使用 `cache/source-inputs/` 与 `generated-source-inputs/`；若清单 `downloads` 含 `row == "psp_2.0.5"`，仍须在清单同目录提供对应本地文件） | **必需**（显式指定 `kdkPath` 或 `cachedKDKPresent == true`） | **必需**（停机供体，可选 `sshKeyPath`，+ 本地/缓存 IPSW 或 `downloadIPSW=true`） | `generic-26B131` 发布清单（`releaseManifestPath`）+ SSH 签名（`releaseSigPath`）或显式 `allowUnsignedRelease=true`，以及清单同目录引用的本地常规文件 |
| **导入已有磁盘（Import Existing Disk）** | **不需要**（无需 `source-inputs`、生成缓存或 PSP） | **不需要**（跳过） | **不需要**（可选传 `ipswPath` 做版本校验） | 已有 Golden Gate 系统盘（`diskPath`）+ `openCorePath`（配对 `ovmfDir` / 同目录 `OVMF_CODE.fd` 与 `OVMF_VARS.fd`）或 `efiDir` |

#### 1. Tahoe 供体 KDK（仅两种构建模式需要，须本地提供）

- 准备 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（macOS 26.7.3，构建号 `25G342`，SHA-256 为 `219f27c7e039b6ab3426496e0d5852d55a31d00b3d3984d855cba04377c5dba0`，可从 Apple Developer Downloads 获取）。
- 插件不会自动下载 KDK。请在构建时传入 `kdkPath=...`（或在面板中选取本地 DMG，显式 `kdkPath` 始终优先），或预先将该常规文件放入：
  `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`

#### 2. 目标 Restore IPSW（构建模式必需；导入模式可选校验）

- 本地提供 `UniversalMac_27.2.1_26B131_Restore.ipsw`（SHA-256 为 `233e85a09887579d47d0b195e7db72be7f204261059c6946f719acf6b300814f`，通过 `ipswPath=...` 指定）、预先放入 `<pluginDataDir>/cache/UniversalMac_27.2.1_26B131_Restore.ipsw`，或在构建模式下开启在线下载 IPSW（`downloadIPSW=true`）。

#### 3. 默认构建模式（自动获取 PSP 与独立版 CPython、开源工具受控重封、供体现场生成与缓存复用）

未指定 `releaseManifestPath` 时，**不再要求手工凑齐 `<pluginDataDir>/cache/source-inputs/` 或预先在供体安装 Python**——空插件缓存目录即可直接发起构建：

- **自动获取供体组装用独立版 `CPython 3.14.10`**：
  - 自动下载并校验 `cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz`（`27,186,538` 字节，SHA-256 `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03`）至 `<pluginDataDir>/cache/`，经已认证回环路由桥接至供体并在 `/Volumes/GGScratch` 内解包，核验精确 `3.14.10`（`x86_64`）身份后固定调用 `python/bin/python3.14 -I -B`。
- **自动获取 Dortania `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）**：
  - 官方下载地址：`https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg`
  - 必需校验的 SHA-256：`1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3`（`853,972,480` 字节）
  - 规范缓存位置：`<pluginDataDir>/cache/Universal-Binaries.dmg`
  - 解析顺序：优先检查旧路径 `<pluginDataDir>/cache/source-inputs/Universal-Binaries.dmg`（若大小与 SHA-256 校验通过，原子复制到规范位置 `<pluginDataDir>/cache/Universal-Binaries.dmg`，且原 `cache/source-inputs/` 保持只读不变）-> 否则校验规范位置 `<pluginDataDir>/cache/Universal-Binaries.dmg` -> 缺件或损坏时从 Dortania 官方源自动下载（支持 `.part` 断点续传与严格大小/SHA-256 校验）。
- **外部下载锁严格冻结与同源开源编译工具受控重封**：
  - 所有外部下载锁——官方 `hao-patcher`（`c2115965f3933a8ec0b4775d4beaac52564188ae98b1251dac571776b6e88e64`，`SOURCE_COMMIT=dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`）、`hao-runtime`（`d5b3f8dddb30cb289810624240411ae6d6a28448ed3597404fb92edfaacfbdc2` 及固定 `codeid` 提交 `33a0a0404d3f5c3008c79e295026ea99bee563eb`）、Restore IPSW、Tahoe KDK、Tahoe `InstallAssistant.pkg`、Dortania `PatcherSupportPkg 2.0.5`、OpenCore、kexts（`Lilu`、`CryptexFixup`、`VirtualSMC`、`HfsPlus` EFI）、`blacktop/ipsw`、目标与供体 CPython 归档及 PyPI wheels——以及确定性源码归档 `common/oclp_source`（`ff509df01f179a2d4281372115d6e637a11fa76e2fb7cdb1c643b30f9fc91e08`）均保持**严格冻结**。
  - 由于供体本机 CLT SDK 版本编译出的 Mach-O 字节与上游编译环境存在预期差异，默认源码构建**仅在 `/Volumes/GGScratch` 的临时构建树中**，对严格白名单内的 **7 项同源编译开源辅助工具**（`common/ripatch`、`golden/26B131/display_state_shim`、`golden/26B131/corewifi_compat`、`golden/26B131/windowserver_filter_shim`、`25G342/corespotlight_compat_shim`、`common/codeid_carrier` 与 `common/fl`）及 **3 项供体现场内核修补材料**（`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`）执行受控重封：逐件通过文件类型、Mach-O 架构/切片、导出符号或静态库对象、ad-hoc `codesign --verify --strict --all-architectures` 及功能探针校验（其中 `common/fl` 须通过私有 APFS 卷组的真实 firmlink `set`/`get` 读写试验）后，方可通过 `pipeline/lock.py` 更新对应锁行摘要并在宿主记录完整 provenance（绝不回写宿主下载锁或已签名发布清单；任何非白名单锁差异均会立即中止构建并丢弃整棵临时树）。
- **供体现场编译 `26B131` 内核修补材料与原子 `<fingerprint>` 缓存**：
  - 首次冷构建时，插件在 Tahoe `25G342` 供体上基于已验证的 Apple 输入（`26B131` IPSW、`25G342` KDK 与供体系统卷 `System/Library/Extensions`）离线链接引导用 `BootKernelExtensions.kc`，并从固定版本的公开 `hao-patcher` 源码（`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`）现场编译并交叉验证三项内核修补材料（`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`）。
  - 验证通过（且本轮目标盘最终 `BootKernelExtensions.kc` 绑定与 EFI 归档内容完整性及归档内 kext 签名校验全部通过）后，宿主将整组文件（`provenance.json`、`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`）原子提交至 `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/`，其中 `<fingerprint>` 是由宿主与供体系统/工具链固定身份计算出的 64 位小写十六进制 SHA-256。
- **整组候选复用优先级（严禁跨组混用文件）**：
  1. **已验证的手工原版 `r44` 整组**（`<pluginDataDir>/cache/source-inputs/` 下 `kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`、`Universal-Binaries.dmg` 4 项齐全且通过内容校验；全程只读，缺件或不合锁时记录原因并自动进入下一候选）。
  2. **匹配本轮输入身份的本机生成缓存组**（`<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/`；后续使用同供体再次构建时自动跳过 bootstrap KC 链接与修补材料编译，而最终目标盘装配、目标 KC 绑定、kext 签名与 EFI 校验仍在每次构建时执行）。
  3. **供体现场生成**（在 Tahoe `25G342` 供体上现场编译生成）。

> [!NOTE]
> **为何无需访问 `lythka/hao-assets` 与许可边界说明**
> - **零 `lythka/hao-assets` 请求**：原上游 `lythka/hao-assets` 发布附件返回 HTTP `404`。默认构建模式通过在你的 Tahoe `25G342` 供体上直接从公开 `hao-patcher` 源码与本机 Apple 输入现场生成并交叉验证三项修补材料，已完全绕过该仓库，全程访问 `lythka/hao-assets` 次数为零。
> - **许可与本机留存边界**：插件维持 Apache-2.0（`hao-patcher` / `hao-runtime` 原创脚本遵循对应 MIT，并保留 OpenCore、Lilu、CryptexFixup、VirtualSMC、MacKernelSDK 声明）。`IntelCommpage` 改编自 Apple XNU，本地生成缓存的 `provenance.json` 中完整保留其 APSL 声明（`APPLE_LICENSE` / `tools/kernel-fixes/NOTICE.md`）与来源指针；`PatcherSupportPkg 2.0.5` 直接从 Dortania 官方源下载到用户本地 `<pluginDataDir>/cache/` 并遵循其自身发行许可。Apple 输入（IPSW、KDK、Apple kext、`BootKernelExtensions.kc`、Rosetta/dyld 缓存）与本机生成产物仅留存在用户本机，不进入插件分发包。

#### 4. Release Manifest 发布清单模式（自定义/离线发布桥接）

- 传入与固定 `hao-patcher` 提交（`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`）匹配的 `generic-26B131` 发布清单（`releaseManifestPath=...`）。
- **签名校验要求**：默认要求提供配套 SSH 签名文件（`releaseSigPath=...`）；未签名清单除非显式传入 `allowUnsignedRelease=true`，否则会被拒绝。
- **同目录本地附件桥接**：清单中 `downloads[].name`、`assets[].file` 与 `bundle.file` 声明的常规文件只要直接放在**与清单相同的目录下**，就会自动桥接传输至供体客体（`--assets-from`）并完成大小与 SHA-256 校验。
  - 附件名必须是位于清单同目录的单段合法常规文件名（禁止子目录、路径分隔符、`.` / `..`、盘符/UNC 前缀、Windows 保留设备名、符号链接/重解析点或仅大小写不同的同名冲突）。
  - 若清单 `downloads` 中声明了 `row == "psp_2.0.5"`，仍须按清单合同（匹配的 `name`、`size`、`sha256`）在清单同目录旁放置对应的本地文件（如 `Universal-Binaries.dmg`；本插件不会为自定义发布清单隐式替换或自动下载 PSP；未声明该行则无需额外提供 PSP）。

#### 5. `status` 顶层只读预检字段

`status` 命令仅执行无副作用的快速只读预检（不创建 `source-inputs` 或 `generated-source-inputs` 目录、不启动供体虚拟机、不解包归档、不发起网络下载，也不反复哈希 854 MB 的 PSP DMG；构建时始终对实际打开的文件重新校验）。原有 **5 个**字段的类型、固定检查顺序与空值约定**保留不变**以兼容既有调用方，`0.1.0-alpha.4` 在此基础上新增 **2 个**只读字段（`sourceInputsMode`、`cachedPSPReady`）：

| 字段名 | 类型 | 含义说明 |
| :--- | :--- | :--- |
| `sourceInputsDir` | `string` | 解析后的 `<pluginDataDir>/cache/source-inputs` 完整路径（缺少 `pluginDataDir` 时为空串）。保留不变以兼容旧调用方，仅描述旧手工目录。 |
| `sourceInputsMissing` | `string[]` | 旧目录 `<pluginDataDir>/cache/source-inputs` 下按固定顺序（`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`、`Universal-Binaries.dmg`）列出的缺失或非常规文件名；该目录 4 项齐全时为 `[]`（仅反映旧手工目录状态，不代表整体构建缺件或规范 PSP 缓存）。 |
| `sourceInputsError` | `string` | 检查旧 `source-inputs` 目录时遇到的目录/权限/I/O 错误或缺少 `pluginDataDir` 提示（正常时为 `""`；KDK 检查结果不会污染 `sourceInputsError`）。 |
| `cachedKDKPresent` | `bool` | 仅当 `cachedKDKPath` 存在且为常规文件时严格为 `true`（构建时始终校验 SHA-256）。 |
| `cachedKDKPath` | `string` | 期望的 `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` 完整路径（缺少 `pluginDataDir` 时为空串）。 |
| `sourceInputsMode` | `string` | `"manual-r44"`（`cache/source-inputs/` 存在已验证的完整手工 `r44` 组）、`"generated-candidate"`（`cache/generated-source-inputs/` 下已有至少一组完整本机生成缓存，选定供体的精确指纹将在 `build` 时核对）、`"on-donor"`（本地无已验证可复用材料，构建时将在 Tahoe 供体现场生成或核验未确认的旧文件）或 `"unknown"`（未取得 `pluginDataDir` 或尚未完成检查）。 |
| `cachedPSPReady` | `bool` | 当规范位置 `<pluginDataDir>/cache/Universal-Binaries.dmg` 或旧位置 `<pluginDataDir>/cache/source-inputs/Universal-Binaries.dmg` 的 `PatcherSupportPkg 2.0.5` 具备有效本地大小与 SHA-256 验证证据时为 `true`（尚未确认或缺件时为 `false`，不影响 `sourceInputsMissing`）。 |

`0.1.0-alpha.6` 起，`status` 还会向后兼容地返回供面板展示的只读摘要字段：`host.availableRAMGB`（Windows 宿主机当前可用物理内存 GiB，无法探测时为 `0`）、`spaceBudget`（`80 GiB` 基准下的 `workSeparateOverheadGiB: 72`、`workSameVolumeOverheadGiB: 88`、`defaultWorkSeparateGiB: 152`、`defaultWorkSameVolumeGiB: 168`、`targetMinFreeGiB: 120` 与 `cacheMissingBytes`；任意 `diskSizeGiB` 按独立工作卷 `diskSizeGiB + 72 GiB`、独立目标卷 `max(120, diskSizeGiB + 8) GiB`、同卷 `max(diskSizeGiB + 72, 2 × diskSizeGiB + 8) GiB` 核算）、`cacheSummary`（`cacheDir`、`workDir`、`totalBytes`、`activeOperation` 及 `downloads` / `partial` / `generated` / `staleWorkspaces` 四类分项占用），以及 `lockedVMs[]` 每项的硬件概况字段（`diskController`、`cpus`、`memory`、`resolution`、`gpu`、`graphics`）。

## 使用方式

在 Reims-Go「插件」页面安装启用本插件并批准社区 L3 原生执行（或通过命令行执行 `reims-go plugin enable --approve-high-risk reims.goldengate`）。

### 使用提醒

1. **从插件页面或 `launch-vm` 启动锁定虚拟机**：未合入主仓通用锁定保护前，在 Reims-Go 主列表直接触发普通启动（或执行 `reims-go vm start`）会运行标准启动准备流程并覆盖自定义 OpenCore。请始终从 **Golden Gate (macOS 27)** 插件页面，或通过 `reims-go plugin run reims.goldengate launch-vm name=<vm>` 安全启动锁定虚拟机。
2. **长时间运行的 `build` 与 `import` 请使用侧边栏面板或前台直连 CLI**：
   - 在公版 `Reims-Go`（`95236d6`）上，`reims-go plugin run` 每次调用都会拉起独立的一次性 Sidecar，强制施加 **30 秒单命令超时**，并在 CLI 退出时立即关闭 Sidecar 及其 Windows Job Object。因此通过 `reims-go plugin run reims.goldengate build ...` 或 `import ...` 默认异步启动仅会打印一条受理回执（`status: "running"`），随后在命令返回瞬间被宿主关停并标记为中断（`status: "interrupted"`，`error: "sidecar shutdown"`），**无法**在后台继续运行，也**不能**随后切到 GUI 面板轮询或接管。
   - 请通过以下两种受支持的入口执行耗时的 `build` 或 `import`：
     1. **Reims-Go 侧边栏面板**：在 **Golden Gate (macOS 27)** 面板发起操作，并在完成前保持 `Reims-Go` 客户端与插件面板处于打开状态（面板约每 2.5 秒轮询一次 `operation-status`，可避免宿主满 5 分钟无请求时空闲回收 Sidecar）。
     2. **终端前台直连 CLI（`bin/reims-goldengate.exe`）**：在 PowerShell / Windows 终端直接运行插件可执行文件，前台进程不受宿主 30 秒命令超时和一次性 Sidecar 回收限制。

### 桌面侧边栏面板

启用插件后，Reims-Go 侧边栏会显示 **Golden Gate (macOS 27)** 入口。打开面板时通过 `status` 查询宿主运行时兼容性、输入材料预检（`sourceInputs*`、`cachedKDK*`、`cachedPSPReady`）、`spaceBudget`、`cacheSummary`、预编译 GPU kext 就绪状态、宿主机硬件上限（含 `host.availableRAMGB`）、停机供体列表（`donors`）、已登记的锁定 Golden Gate 虚拟机列表（`lockedVMs`）及当前面板 Sidecar 持有的活动任务（`activeOperation`）。

- **从供体构建（Build from Donor）**：
  - 默认构建模式（未选择发布清单）下，未准备 `cache/source-inputs/` **不再阻塞提交按钮**。表单内嵌提示条会根据 `sourceInputsMode`、`cachedPSPReady` 与 `spaceBudget` 展示当前状态：手工原版 `r44` 已验证时标绿（`manual-r44`）；已有本机生成缓存组时提示构建时核对供体身份（`generated-candidate`）；首次冷构建时以普通信息样式展示随 `diskSizeGiB` 动态核算的各卷空间预算（如面板默认 `128 GiB` 目标盘对应独立工作卷 `200 GiB` / 独立目标卷 `136 GiB` / 同卷 `264 GiB`，最小 `80 GiB` 盘对应 `152 GiB` / `120 GiB` / `168 GiB`）、首次约 `41.8 GiB`（`~44.9 GB`）自动联网下载量与约 1.5–2 小时冷构建预期（提醒先在供体安装 Xcode Command Line Tools、配置免交互 SSH / 免密 `sudo` 并正常关机，同时保留「刷新状态」按钮与可展开的旧目录 I/O 诊断）。选取发布清单或切换到「导入已有磁盘」会隐藏默认提示条，并按对应模式的约束校验。
  - 选择停机的 Tahoe 供体虚拟机、可选 SSH 用户名覆盖（`sshUser`）及可选**本机 SSH 私钥路径**（`sshKeyPath`，例如 `C:\Users\<user>\.ssh\id_ed25519`，可通过 `pick-path` 选取；留空则沿用 Windows OpenSSH 默认密钥/`ssh-agent`；宿主仅校验本机常规文件元数据并以 `-i <path> -o IdentitiesOnly=yes` 传入，私钥内容不会读入内存、写入日志或落盘保存）；开启在线下载 IPSW，或通过 `pick-path` 选取并通过 `inspect-ipsw` 检查本地 `27.2.1`（`26B131`）Restore IPSW；选取本地 Tahoe `25G342` KDK DMG（当 `cachedKDKPresent` 为 `true` 时可直接使用缓存路径 `cachedKDKPath`）；按需选择已签名（或显式允许未签名的）发布清单。
  - 填写虚拟机名称（`1–64` 字符，默认 `macos-goldengate`，不可与供体同名）、可选 `targetDir`（默认 `<dataRoot>/vms/<name>`）与 `workDir`（留空默认落入 `<pluginDataDir>`）、目标磁盘大小（`>= 80 GiB`，面板新建默认 `128 GiB`）、**磁盘控制器**（默认推荐 `nvme`，可选实验性 `virtio` 或兼容回退 `ahci`）、CPU 核数与内存（按 `host.availableRAMGB` 保守推荐上限）、分辨率（默认推荐 `1920x1080` 或低负载预设 `1440x900`）、GPU（`auto` 或物理显卡）、Reims GPU kext 注入开关及注册后立即启动开关（`start`）。
  - `build` 会在 `< 100ms` 内返回 `operationId`；面板按 `download -> prepare -> assemble -> upload -> complete` 轮询进度，展示当前细粒度 `substep`、已用时间（`elapsedSeconds`）、已完成阶段耗时（`timings`）、「复制诊断摘要」按钮与协作取消（**取消**），并在完成卡片展示实际生效配置与首启防卡顿建议。
- **导入已有磁盘（Import Existing Disk）**：
  - 选择已有的 Golden Gate 系统磁盘（支持 `qcow2`、`img`、`vmdk`、`raw`），提供自定义 OpenCore 镜像（`qcow2`、`img`、`raw`，配对 `ovmfDir` / 同目录 OVMF 固件）或 `EFI` 目录树（`efiDir`），选择**磁盘控制器**（默认 `nvme`，可选 `virtio` 或 `ahci`），并可选提供源 Restore IPSW（`ipswPath`）做版本校验。
  - 导入模式下 Reims GPU kext 注入默认关闭；开启时须同时提供 `EFI` 目录树与就绪的运行时预编译 kext。
  - 虚拟机完成注册即视为提交成功：若此后可选自动启动失败（`result.startError` 非空），任务仍以 `done` 完成并提示「已注册，启动失败」——**切勿重复导入**，直接在列表中点「锁定启动」或通过 `launch-vm` 安全启动该虚拟机即可。
- **已安装的锁定自定义 OpenCore 虚拟机（Installed Locked Custom OpenCore VMs）**：
  - 已登记的 Golden Gate 虚拟机会展示在面板的「已安装的锁定自定义 OpenCore 虚拟机」卡片（显示每台虚拟机的 `diskController`、`cpus`、`memory`、`resolution`、`graphics`、`backupReady` 与 `opencoreTampered` 徽标）与结果页中。点击「锁定启动」会直接调用 `launch-vm`（若 `opencore.qcow2` 曾被覆盖或删除会自动从 `.reims-go-custom-opencore.backup.qcow2` 恢复）；在正常停机（`stopped`，非运行或挂起）且运行时支持时可一键切换**磁盘控制器**（点击「切换控制器」，调用 `set-vm-disk-controller` 在 `nvme`、`virtio`、`ahci` 间切换，无需重建），也可点「修复引导」（调用 `repair-opencore`）恢复或重建锁定备份保护。
- **缓存与临时文件（Cache & Temp Storage）**：
  - 展示 `cacheSummary` 实测总占用、所在路径与 4 个分项（`downloads`、`partial`、`generated`、`staleWorkspaces`），提供带二次确认的清理按钮（调用 `clear-cache`，有活动任务时禁用），仅作用于插件自身 `<pluginDataDir>`，绝不删除已注册虚拟机目录、手工 KDK（外部或 `cache/` 内）、手工 `cache/source-inputs/` 或外部手动选取的文件。

### 命令行（CLI）

同一个 `bin/reims-goldengate.exe` 可执行文件提供两种运行入口：

- **无参数启动（`reims-goldengate.exe`）**：进入标准 `stdin`/`stdout` Content-Length 帧 JSON-RPC Sidecar 模式，供 `Reims-Go` 宿主调用。
- **带参数启动（`reims-goldengate.exe [--data-dir <pluginDataDir>] <command> [key=value ...]`）**：在当前终端前台直接调用 `Workflow.Invoke`，无需宿主 RPC 管理器或反向桥，不受 `Reims-Go` 30 秒命令超时与一次性 Sidecar Job 回收影响。

所有文件路径、目录路径与虚拟机名称均以 `key=value` 形式按第一个 `=` 切分传递（完整保留值内的空格、盘符、反斜线与后续 `=`；值含空格时请在 PowerShell 中将整个 `'key=value with spaces'` 用引号包裹）。重复键、缺值选项与未知开关均会报错拒绝（`--help` 打印用法并以 `0` 退出）。

#### 1. 终端前台直连 CLI（`reims-goldengate.exe` —— 推荐用于 `build` 与 `import`）

请将下方 PowerShell 示例中的 Reims-Go 数据根目录（`$root`）、供体虚拟机名（`Tahoe`）、SSH 用户名（`admin`）、可选本机 SSH 私钥路径（`sshKeyPath`，留空沿用 OpenSSH 默认密钥/`ssh-agent`，私钥内容不会读入日志或落盘）、本地输入文件/目录路径与 `operationId` 替换为你的实际值；后续查询 `operation-status` 时须指定与启动时相同的 `--data-dir`（`<pluginDataDir>`）：

```powershell
$root = 'E:\Data\Reims-Go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.6\bin\reims-goldengate.exe'
& $gg --data-dir $dir status
& $gg --data-dir $dir build operationId=build-01 name=GoldenGate donorName=Tahoe sshUser=admin 'sshKeyPath=C:\Users\<user>\.ssh\id_ed25519' downloadIPSW=true 'kdkPath=E:\KDK\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' diskController=nvme resolution=1920x1080
& $gg --data-dir $dir import operationId=import-01 name=ImportedGG 'diskPath=E:\VM Files\disk.qcow2' 'efiDir=E:\VM Files\EFI' diskController=nvme
& $gg --data-dir $dir operation-status operationId=import-01
& $gg --data-dir $dir clear-cache scopes=downloads,partial
& $gg --data-dir $dir clear-cache scopes=all
```

- **`<pluginDataDir>` 解析优先级**（`--data-dir` 写在 `<command>` 前或后均可）：
  1. `--data-dir <pluginDataDir>`（显式指定完整插件数据目录；当 `.exe` 被复制到别处或宿主通过临时 `-data-root` 启动时推荐显式传入）。
  2. 环境变量 `REIMS_GOLDENGATE_DATA_DIR`（完整插件数据目录）。
  3. 环境变量 `REIMS_GO_DATA_ROOT` + `\plugins\data\reims.goldengate`。
  4. 已安装包路径反推：当程序位于 `<root>\plugins\pkgs\reims.goldengate\<version>\bin\reims-goldengate.exe` 时，自动使用 `<root>\plugins\data\reims.goldengate`（便携模式 `-data-root` 安装同样可直接命中）。
  5. 宿主位置指针（`REIMS_GO_LOCATION_FILE` 或 `%APPDATA%\reims-go\location.json` 中的 `data_root`）+ `\plugins\data\reims.goldengate`。
  6. 公版宿主默认目录（Windows 存在 `D:` 盘时为 `D:\Data\reims-go`，否则为 `<用户主目录>\reims-go-data`）+ `\plugins\data\reims.goldengate`。
  - 开工前可先运行 `status` 查看返回的 `sourceInputsDir` 核对实际命中的 `<pluginDataDir>`。命令参数 `dataRoot=...`（或插件设置 `data_root`）仅用于定位 Reims-Go **运行时与虚拟机目录**，不会改变 `<pluginDataDir>/cache/` 或 `<pluginDataDir>/operations/` 的位置（`clear-cache` 始终仅作用于 `<pluginDataDir>` 自身）。
- **前台 `wait` 生命周期（默认 `wait=true` vs 显式 `wait=false`）**：
  - 直连 CLI 对 `build` 与 `import` 默认注入 `wait=true`，在前台阻塞等待直至终态落盘。
  - 若显式传入 `wait=false`，CLI 会立即向 `stderr` 打印已受理的 `operationId`，但**仍会在同一前台进程中持有 Workflow 直至任务到达终态**（避免提前退出导致任务中断），且 `stdout` 依然只输出最终的一行 JSON。若需要立即腾出当前命令行提示符，请在新终端标签页或由调用方自行管理的后台作业中运行该进程。
- **`Ctrl+C` 协作取消**：在前台终端按 `Ctrl+C`（`SIGINT`）会将任务从 `running` 置为 `canceling`，回收供体会话与临时暂存目录，落盘最终 `canceled` 快照（若此时虚拟机已完成注册提交则保留 `done`）后退出。
- **`stdout` / `stderr` 分工与退出码**：
  - `stdout`：至多输出**单行 JSON**——成功命令结果，或已受理 `build`/`import` 任务的终态 envelope（`done`、`error`、`interrupted` 或 `canceled`；尚未创建任务前的参数/用法错误或查询未命中时 `stdout` 为空，`--help` 例外输出用法文本）。
  - `stderr`：在阶段/进度/消息变化时输出带 `operationId` 的实时进度、`wait=false` 的早期受理 `operationId` 以及错误或用法诊断信息。
  - 退出码：
    - `0`：命令成功完成（`build`/`import` 到达 `done`，包括已完成注册但附带 `result.startError` 的情况；或 `--help`）。
    - `1`：执行错误、显式查询未命中（`GG_OPERATION_NOT_FOUND`），或已受理的 `build`/`import` 以 `error` / `interrupted` 结束。
    - `2`：尚未建立任务前的 CLI 开关、重复键、缺少命令或参数校验/用法错误。
    - `130`：虚拟机尚未提交注册前被用户 `Ctrl+C` 取消（`canceled`）。

#### 2. 宿主 CLI（`reims-go plugin run` —— 30 秒以内的短命令）

在公版 `Reims-Go`（`95236d6`）上，`reims-go plugin run` 设有 **30 秒命令超时**并在返回时回收一次性 Sidecar。请仅将其用于快速同步命令、带显式 `operationId` 的跨进程结果查询，或确保能在 30 秒内完成的本地快速 `import ... wait=true`：

检查宿主机运行时状态、输入预检（`sourceInputs*`、`cachedKDK*`、`cachedPSPReady`）、停机供体与已登记的锁定虚拟机：

```powershell
reims-go plugin run reims.goldengate status
```

校验本地 macOS `27.2.1`（`26B131`）Restore IPSW 镜像：

```powershell
reims-go plugin run reims.goldengate inspect-ipsw `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

跨进程按显式 `operationId` 查询已持久化的操作记录：

```powershell
reims-go plugin run reims.goldengate operation-status operationId=import-01
```

使用 `wait=true` 同步执行可在短时间内完成的本地 `import`（**含磁盘/EFI 处理在内的整次调用须在 30 秒内完成**；磁盘较大或存储较慢时请改用侧边栏面板或前台直连 `reims-goldengate.exe import`）：

```powershell
reims-go plugin run reims.goldengate import `
  operationId=import-quick-01 `
  name=macos-goldengate `
  diskPath=D:\Images\goldengate-system.qcow2 `
  efiDir=D:\Images\EFI `
  targetDir=D:\VMs\macos-goldengate `
  diskController=nvme `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=false `
  start=false `
  wait=true
```

在不覆盖自定义 OpenCore 的前提下安全启动已登记的锁定虚拟机（必要时自动从 `.reims-go-custom-opencore.backup.qcow2` 恢复）：

```powershell
reims-go plugin run reims.goldengate launch-vm name=macos-goldengate
```

无需重构建，直接切换停机锁定 Golden Gate 虚拟机的系统盘控制器（`nvme`、`virtio` 或 `ahci`）：

```powershell
reims-go plugin run reims.goldengate set-vm-disk-controller `
  name=macos-goldengate `
  diskController=nvme
```

为停机的锁定虚拟机修复或建立锁定 OpenCore 备份保护（从现有备份/已存 EFI 恢复，或指定自定义 OpenCore 镜像 / `EFI` 目录重建）：

```powershell
reims-go plugin run reims.goldengate repair-opencore name=macos-goldengate
reims-go plugin run reims.goldengate repair-opencore `
  name=macos-goldengate `
  efiDir=D:\Images\EFI `
  injectReimsGPU=true
```

安全清理插件自身 `<pluginDataDir>` 内的指定缓存类别（`0.1.0-alpha.6` 后端同时支持 JSON 数组与逗号分隔字符串，直连 CLI 与 `reims-go plugin run` 均可用 `scopes=...`，不影响虚拟机目录、手工 KDK 或用户外部文件）：

```powershell
reims-go plugin run reims.goldengate clear-cache scopes=downloads,partial
reims-go plugin run reims.goldengate clear-cache scopes=all
```

#### 3. 操作记录持久化、跨进程查询与取消语义

- **持久化快照与单写者锁**：每次启动 `build` 或 `import` 时，插件都会持有 `<pluginDataDir>/operations/.writer.lock` 独占锁（同一 `<pluginDataDir>` 下跨 GUI 与 CLI 同时只允许运行一个 `build` 或 `import`），并以临时文件原子替换方式写入 `<pluginDataDir>/operations/<id>.json`（含 `schemaVersion: 1`、`pid`、`startedAt`、`updatedAt` 及包含细粒度 `substep`、`elapsedSeconds` 与分阶段 `timings` 的任务状态）。自定义 `operationId` 须符合 `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`（无尾点、非 Windows 保留设备名，大小写不敏感判重；已存在的 ID 绝不覆盖）。
- **历史保留数量**：`<pluginDataDir>/operations/` 按 `updatedAt` 倒序保留最近 **32 条**有效终态快照（`done`、`error`、`canceled`、`interrupted`），每次新任务落盘终态后自动清理更早的终态记录。
- **省略 ID 与显式 `operationId` 查询的区别**：
  - `status.activeOperation` 以及省略/传空 `operationId` 的 `operation-status` **仅返回当前进程/Sidecar 自身持有且仍处于 `running` 或 `canceling` 的活动任务**（其他情况返回 `null`，不会翻查历史或其他进程的任务）。
  - `operation-status operationId=<id>` 支持**跨进程查询**（先查内存，再查 `<pluginDataDir>/operations/<id>.json`）；若目标任务正由另一存活进程持有，则返回只读快照（`cancelable: false`）。
  - 显式查询不存在的 `operationId` 会返回 RPC 错误 `-32004`，固定消息格式为 `GG_OPERATION_NOT_FOUND: operation "<id>" not found`（ID 格式非法返回 `-32602`；快照损坏或版本不支持返回存储错误，不会伪装成 `not-found`）。
- **Sidecar 回收或异常崩溃时的 `interrupted` 终态**：
  - 若宿主关闭 Sidecar、`stdin` 结束或一次性 `reims-go plugin run` 退出时仍有未提交的活动任务，Sidecar 会在清理后将状态写为 `status: "interrupted"`（`error: "sidecar shutdown"`）。
  - 若原持有进程被强杀或崩溃而未写入终态，下次显式执行 `operation-status operationId=<id>` 或下次启动新任务取得 `.writer.lock` 时，会将遗留的 `running`/`canceling` 记录原子收敛为 `status: "interrupted"`（保留 `pid`、`startedAt` 与最后进度），提示先检查虚拟机列表与目标目录后再重试。`<pluginDataDir>/cache/generated-source-inputs/` 下未提交的 `.incoming-*` 临时暂存目录会在失败/取消时回滚，或在崩溃后下次取得 `.writer.lock` 时自动清理，不会改动已验证缓存或只读的 `cache/source-inputs/`。
- **仅持有者可取消（`cancel`）**：取消操作仅限发起该任务的进程/Sidecar 执行；外部进程调用 `cancel` 不会向快照中的 PID 发送信号，而是提示前往发起该操作的 GUI 面板点击取消，或在原前台终端按 `Ctrl+C`。
- **虚拟机注册提交点与 `result.startError`**：一旦 `result.name` 非空（虚拟机注册成功）即到达提交点；即便随后 `start=true` 的首次自动启动失败，任务依然以 `status: "done"`（`step: "complete"`、`progress: 100`）结束，并在 `result.startError` 中保留启动报错。此时虚拟机已成功登记，切勿重复导入或重建，直接通过 `launch-vm` 启动即可。

#### Sidecar 命令一览

| 命令 | 调用模式 | 用途与主要参数 |
| :--- | :--- | :--- |
| `status` | 同步 | 返回运行时兼容性（`supported`、`runtimeCommit`）、输入材料预检七字段（`sourceInputsDir`、`sourceInputsMissing`、`sourceInputsError`、`cachedKDKPresent`、`cachedKDKPath`、`sourceInputsMode`、`cachedPSPReady`）、`spaceBudget`、`cacheSummary`、`prebuiltKextsReady`、`27.2.1` / `26B131` / `25G342` 目标版本信息、空间门槛、宿主机硬件摘要（含 `availableRAMGB`）、停机供体 `donors`、锁定虚拟机 `lockedVMs`（含逐虚拟机的 `backupReady`、`opencoreTampered`、`diskController`、`cpus`、`memory`、`resolution`、`gpu` 与 `graphics`）以及当前进程自身的 `activeOperation`（可选 `dataRoot`）。 |
| `pick-path` | 同步 | 打开 Windows 原生文件或目录选择框（`kind` = `file` 或 `dir`，可选 `title`、`filter`、`initialPath`），返回 `path`、`name` 与 `canceled`。 |
| `inspect-ipsw` | 同步 | 检查本地 Restore IPSW（`ipswPath`），返回 `name`、`sizeBytes`、`version`、`build`、`supported` 与 `reason`。 |
| `build` | RPC 异步 / `wait=true` 同步 | 从停机的 Tahoe 供体组装并注册 Golden Gate 虚拟机（`name`、`donorName`、`sshUser`、可选 `sshKeyPath`［本机 SSH 私钥文件，如 `C:\Users\<user>\.ssh\id_ed25519`；留空沿用 OpenSSH 默认密钥/`ssh-agent`，私钥内容不会读入日志或落盘］、`downloadIPSW`、`ipswPath`、`kdkPath`、`releaseManifestPath`、`releaseSigPath`、`allowUnsignedRelease`、`diskSizeGiB`［`>= 80`；CLI 省略时默认 `80`，面板新建默认 `128`］、`workDir`［留空默认 `<pluginDataDir>`］、`targetDir`、可选 `diskController`［默认 `nvme`，可选 `virtio` 或 `ahci`；不支持 `--disk-controller` 的旧版运行时保留该运行时自身创建的实际控制器，并回报实际生效的 `diskController` 及可选 `diskControllerFallback`］、`cpus`、`memory`、`resolution`、`gpu`、`injectReimsGPU`、`start`，可选 `dataRoot`、`operationId`、`wait`；RPC 默认 `wait=false`，直连前台 CLI 默认 `wait=true`）。 |
| `import` | RPC 异步 / `wait=true` 同步 | 导入已有 Golden Gate 磁盘并注册虚拟机（`name`、`diskPath`、`openCorePath`、`efiDir`、`ovmfDir`、`ipswPath`、`targetDir`、可选 `diskController`［默认 `nvme`，可选 `virtio` 或 `ahci`；不支持 `--disk-controller` 的旧版运行时保留该运行时自身创建的实际控制器，并回报实际生效的 `diskController` 及可选 `diskControllerFallback`］、`cpus`、`memory`、`resolution`、`gpu`、`injectReimsGPU`、`start`，可选 `dataRoot`、`operationId`、`wait`；RPC 默认 `wait=false`，直连前台 CLI 默认 `wait=true`）。 |
| `operation-status` | 同步 | 传入显式 `operationId` 时跨进程读取内存或 `<pluginDataDir>/operations/<id>.json` 快照（含 `substep`、`elapsedSeconds` 与 `timings`，未找到返回 `-32004` `GG_OPERATION_NOT_FOUND`）；省略或传空 `operationId` 时仅返回当前 Sidecar 持有的 `running`/`canceling` 活动任务（否则为 `{"operation": null}`），并重置宿主 5 分钟 Sidecar 空闲计时器。 |
| `cancel` | 同步（仅限持有者） | 在发起该任务的 Sidecar/进程内请求协作取消（`operationId`）并回收供体会话与临时文件；外部进程调用时提示回原面板取消或在原终端按 `Ctrl+C`。 |
| `launch-vm` | 同步 | 通过内置 `startLockedOpenCore` 安全启动锁定自定义 OpenCore 的虚拟机（`name`，可选 `dataRoot`），不调用 `reims-ctl start`、不覆盖 OpenCore；若 `opencore.qcow2` 被覆盖或删除，会自动校验并从 `.reims-go-custom-opencore.backup.qcow2` 恢复（返回 `restored: true`）。 |
| `repair-opencore` | 同步 | 为停机的锁定虚拟机修复或建立锁定的 `opencore.qcow2` 镜像及 `.reims-go-custom-opencore.backup.qcow2` + `opencore_sha256` 保护（`name`，可选 `openCorePath`、`efiDir`、`injectReimsGPU`、`dataRoot`；支持 `.qcow2`、原始 `.img`/`.raw` 自动转换、`EFI` 目录重建，或直接从现有备份/已保存的 EFI 恢复）。 |
| `set-vm-disk-controller` | 同步 | 在逐虚拟机操作锁下通过 `reims-ctl set <name> --disk-controller <ctrl>` 切换已登记、正常停机且未挂起虚拟机的系统盘控制器（`name`、`diskController` = `nvme` \| `virtio` \| `ahci`，可选 `dataRoot`；要求运行时支持 `--disk-controller`），无需重构建并返回 `ok`、`name`、`diskController` 与 `previousDiskController`。 |
| `clear-cache` | 同步 | 在无运行中或取消中任务时，仅在插件自身 `<pluginDataDir>` 内按所选类别安全清理缓存（`scopes` 同时支持 JSON 字符串数组与逗号分隔字符串，如 `scopes=downloads,partial` 或 `scopes=all`，可选值为 `downloads`、`partial`、`generated`、`staleWorkspaces` 或 `all`；可选 `dataRoot` 字符串仅作调用方兼容保留，不会改变 `<pluginDataDir>` 目标）；`downloads` 仅清理自动联网下载件（不删外部手工 KDK 或 `cache/` 下的手工 KDK），不跟随符号链接，绝不触碰已注册虚拟机目录、手工 `cache/source-inputs/` 或用户外部文件，返回 `freedBytes`、`removedCount`、`removed` 与更新后的 `cacheSummary`。 |

## 故障诊断速查

受控的宿主与供体失败代码、失败子步骤及最后一段有界工具 `stderr`（已脱敏 Bearer Token 与 SSH 凭据）会同步写入 `operation.errorDetail`（`operation-status` / GUI 面板）与前台 CLI 的 `stderr`：

| 错误码 | 含义说明 | 处理方法 |
| :--- | :--- | :--- |
| `GG_DISK_IDENTITY` | 格式化或分区前的每会话 256 位磁盘扇区标记校验失败：`scratch.qcow2` 或 `target.qcow2` 未能在客体内部物理整盘（`disk[0-9]+`）上唯一命中、标记或 ATA 序列号冲突、`/Volumes/GGScratch` 与已有卷/挂载点重名，或无法确切排除供体当前启动系统与 Data 卷对应的 APFS physical store（在**零磁盘写入**状态下立即中止）。 | 确认已停机的供体虚拟机至少保留两个空闲 ICH9 AHCI SATA 端口（未额外手挂空白 SATA 盘或同名 `/Volumes/GGScratch` 卷），构建期间切勿热插拔磁盘，查看 `operation.errorDetail` 中的 QMP/BSD 盘映射诊断并使用干净 `workDir` 重试。 |
| `GG_DONOR_PYTHON` | 固定独立版 **CPython 3.14.10**（`cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz`，SHA-256 `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03`）下载/桥接 SHA-256 校验失败、在 `/Volumes/GGScratch` 解包失败，或 `python/bin/python3.14 -I -B` 返回的版本/架构异常（现已不再要求或读取供体 `PATH` 上的手装 Python）。 | 若归档下载失败请检查 GitHub Releases 网络连通性，删除 `<pluginDataDir>/cache/` 下可能损坏的 CPython 归档，确认承载 `/Volumes/GGScratch` 的 Windows 宿主 `workDir` 可用空间充足且磁盘 I/O 正常后重试。 |
| `GG_DONOR_CLT` | 供体缺少 Apple Xcode Command Line Tools（`xcode-select`、`clang`、`clang++`、`ld`、`llvm-objdump`、`macosx` SDK、`codesign` 或 `git`），或 x86-64 编译/链接/`codesign` 冒烟探测失败。 | 启动 Tahoe `25G342` 供体，安装匹配的 Command Line Tools（`xcode-select --install`），使用同一免密 SSH 用户跑通完整非交互预检命令后正常关机重试。 |
| `GG_PSP_DOWNLOAD` / `GG_PSP_HASH` | 从 Dortania 下载 `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）中断或 HTTP 失败（`GG_PSP_DOWNLOAD`），或文件大小/SHA-256 校验未通过（`GG_PSP_HASH`，期望 `853,972,480` 字节与 SHA-256 `1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3`）。 | 检查访问 GitHub Releases 的网络连通性后重试（中断的 `.part` 会自动断点续传，校验失败的 `.part` 会自动清理），或将校验无误的 `Universal-Binaries.dmg` 放入 `<pluginDataDir>/cache/Universal-Binaries.dmg`（若旧目录 `cache/source-inputs/` 中存在损坏副本，请替换或移除）。 |
| `GG_BOOTSTRAP_KC` | 离线引导用 `BootKernelExtensions.kc` 链接（`kmutil create`）退出码非零、缺少必需的 kext 成员（如 `com.apple.kernel` 或 `com.apple.iokit.IOSurface`）或内层内核 UUID/架构不符。 | 查看 `operation.errorDetail` 中的 `kmutil` stderr、root 构建号与缺失 bundle ID；确认供体为未修改的 x86-64 Tahoe `25G342` 系统，且 `25G342` KDK 与 `26B131` Restore IPSW 完整无损。 |
| `GG_FINAL_BIND` | 目标盘最终 `BootKernelExtensions.kc` 绑定失败（`kc_bind.py` 既未能与参考绑定核对出 `mode=binder`，也未能完成通过验证的 `26B131` `mode=binder-only` 绑定）。 | 查看 `operation.errorDetail` 报告的两个 KC SHA-256、绑定模式与原始拒绝理由或失败 `CODE_LINES`；确认供体系统卷、`25G342` KDK 与 `26B131` IPSW 未经篡改且与固定构建号一致，清理目标目录后重试。 |
| `GG_KEXT_SIGNATURE` | 交付副本 `IntelCommpage.kext` 或导出 EFI 内 kext 的临时签名（`codesign`）及签后 `__DATA,__ic_table` 地址表/bundle 完整性核验未通过（在注册虚拟机前中止交付）。 | 检查供体 `codesign` 是否工作正常、确认供体/宿主临时工作区与目标盘剩余空间充足且无外部进程篡改暂存文件后重试。 |
| `GG_FIRMLINK_TOOL` | APFS firmlink 辅助工具（`common/fl`，按 `x86_64` 与 `-mmacosx-version-min=26.0` 编译）编译、ad-hoc 签名或执行失败，或在一次性隔离快照供体会话中的私有 2 GiB APFS System/Data 卷组 `set`/`get` firmlink 读写探针未通过（`GG_FIRMLINK_TOOL rc=...`；例如临时 `donor-opencore.qcow2` 注入的 `csr-active-config=03080000` 与 `amfi_get_out_of_my_way=1` 未生效时触发 `rc=137` / `amfid` 拒绝；配套 `GG_TOOL_PIN` 表示辅助工具校验或受控重封未通过）。 | **请勿**去寻找已 `404` 的 `lythka/hao-assets` 旧附件，也**无需**手工关闭供体原盘 SIP；确认供体为正常关机的公版 Reims-Go x86-64 Tahoe `25G342` 虚拟机（带完整非 Vault 的 `opencore.qcow2` 以便生成临时隔离 EFI）且已安装匹配的 CLT（`xcode-select --install`），并查看 `operation.errorDetail` 诊断信息（反馈问题时请附上该记录）。 |

配套预检诊断码——如 `GG_DONOR_IDENTITY` / `GG_DONOR_ACCESS`（供体 CPU/构建号不符、免交互 SSH / `sudo -n true` 失败，或显式 `sshKeyPath` 认证被拒 / 加密私钥未解锁到 `ssh-agent`）、`GG_KDK_HASH` / `GG_IPSW_HASH` / `GG_KDK_PAYLOAD`（KDK 或 IPSW DMG 损坏）、`GG_SPACE`（宿主 `workDir`、`targetDir`、缓存卷或 `/Volumes/GGScratch` 可用 GiB 不足）、`GG_TOOL_SOURCE` / `GG_TOOL_PIN`（宿主固定 Git 源码 bundle 准备失败、辅助工具校验未通过或非白名单锁差异）以及 `GG_REPAIR_INPUT` / `GG_GENERATED_UPLOAD`（修补材料交叉校验或缓存回传校验失败）——均会保留已有有效缓存并在 `operation.errorDetail` 中指出具体失败项。

## 权限清单与插件设置

### 清单声明权限

| 权限名 | 风险分级 | 用途说明 |
| :--- | :--- | :--- |
| `ui:slot` | 中危 | 在侧边栏挂载 **Golden Gate (macOS 27)** 面板视图，并通过 `bridgeApi ^1.0.0` 调用本插件命令。 |

`reims.goldengate` 仅声明 `ui:slot`，不依赖宿主反向 RPC 或宿主文件句柄授权。由于本插件为包含原生可执行文件（`bin/reims-goldengate.exe`）的社区 L3 插件，首次启用需在 Reims-Go 中批准 L3 执行，且 Sidecar 以当前 Windows 登录账户的系统权限运行。

### 插件设置

- `data_root`（`string`，默认 `""`，应用级）：可选覆盖 Reims-Go 便携运行时与虚拟机目录位置；留空时由插件从 `<pluginDataDir>` 自动向上定位（不会改变 `<pluginDataDir>/cache/` 或 `<pluginDataDir>/operations/` 的位置）。
- `ssh_user`（`string`，默认 `""`，`x-scope: "vm"`）：连接指定供体虚拟机时默认使用的客体 SSH 用户名（可选本机私钥路径通过单次构建参数 `sshKeyPath` 传入，不写入全局持久化设置）。

## 锁定 OpenCore 与安全启动

由 `reims.goldengate` 构建或导入的虚拟机在注册时会在虚拟机目录写入 `.reims-go-custom-opencore.json`（`locked_opencore: true`、`backup_file`、`opencore_sha256`）及受保护的备份镜像 `.reims-go-custom-opencore.backup.qcow2`。`reims.goldengate` 据此将锁定虚拟机展示在 `lockedVMs` 中（汇报 `backupReady` 与 `opencoreTampered`）、将其排除在供体候选之外，并通过 `launch-vm`（内置 `startLockedOpenCore`：若检测到 `opencore.qcow2` 被覆盖或删除则自动校验并从 `.reims-go-custom-opencore.backup.qcow2` 恢复并返回 `restored: true`，随后解析 `reims-ctl command <name>` 参数并以独立进程组直接启动 QEMU、轮转日志并等待 PID 与主 QMP greeting，不调用 `reims-ctl start`）实现安全自愈引导。对于停机的锁定虚拟机，还可通过 `repair-opencore` 从现有备份/已保存的 `.reims-go-efi` 恢复，或使用 `.qcow2`/`.img`/`.raw` 镜像及 `EFI` 目录替换锁定的 OpenCore 与备份。

在通用锁定 OpenCore 保护合入上游 `Reims-Go` 主仓库前，公版 `Reims-Go` 的常规启动流程不会自动跳过 `startprep` OpenCore 重生成。请勿从 Reims-Go 主列表或通过 `reims-go vm start <name>` 直接启动 Golden Gate 虚拟机；请始终从插件页面或执行 `reims-go plugin run reims.goldengate launch-vm name=<name>` 启动。

## 从源码构建

从源码构建需在 Windows x64 环境下安装 Go 1.26 及以上版本、Node.js（修改前端面板资源或运行面板单测时使用），并准备公版 `reims-go` CLI（支持 `pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`）。

- **面板资源内联（沙箱 CSP 要求）**：Reims-Go 在不透明源（opaque-origin）沙箱中加载插件视图，其 CSP 禁止外部 `<link>` 与 `<script src>` 引用。每当修改 `panel/styles.css` 或 `panel/app.js` 后，必须运行 `node scripts/inline-panel.mjs` 将样式与脚本重新内联至 `panel/index.html`，并运行 `node --test tests/panel.test.mjs` 验证 CSP、通信桥与控制器行为。
- **仅暂存运行时文件后再执行 `plugin pack`**：打包前建议仅将运行时所需文件（`plugin.json`、`LICENSE`、`README*.md`、`panel/`、`bin/reims-goldengate.exe`）复制到干净的临时暂存目录，再对其执行 `reims-go plugin pack`，避免将 Go 源码、脚本、测试或 `docs/` 打入发布归档。

内联并测试面板资源、运行 Go 单元测试、编译 Sidecar，并通过暂存目录体检和打包 `.zip` 归档：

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
reims-go plugin pack --out .\reims.goldengate-0.1.0-alpha.6.zip $stage
```

将打包生成的 `.zip` 归档安装到公版 Reims-Go（本地开发调试也可使用 `reims-go plugin link .`）并启用：

```powershell
reims-go plugin install .\reims.goldengate-0.1.0-alpha.6.zip
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack` 会生成 `reims.goldengate-0.1.0-alpha.6.zip` 并输出其 SHA-256 摘要，可直接通过公版 `Reims-Go`（`pluginApi ^1.2.0`）的 `plugin doctor` 与 `plugin pack` 校验。[`docs/registry-entry.example.json`](docs/registry-entry.example.json) 提供了对应 [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json` 的社区 `alpha` 频道登记示例（`"trust": "community"`、`"repo": "reiasu2/reims-goldengate"`、`"id": "reims.goldengate"`）；市场会自动跟踪新的 GitHub Pre-release 归档。

## 许可证

本项目基于 Apache License, Version 2.0 开源，详见 [LICENSE](LICENSE)。
