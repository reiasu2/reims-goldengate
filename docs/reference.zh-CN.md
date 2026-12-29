<p align="center">
  <a href="../README.zh-CN.md">← 返回首页</a> · <a href="./reference.md">English</a> · <strong>简体中文</strong> · <a href="./guide.zh-CN.md">新手教程</a> · <a href="./troubleshooting.zh-CN.md">性能与排障</a>
</p>

# Golden Gate (macOS 27) 完整技术参考与命令行手册

本手册面向进阶用户、命令行使用者与插件开发者，完整记录 `reims.goldengate` `0.1.0-alpha.13` 的宿主契约、供体隔离原理、三模式输入与固定 SHA-256 清单、精确磁盘空间公式、缓存清理边界、全部 14 条命令参考、`status` 预检字段、锁定 OpenCore 机制以及源码构建打包流程。

---

## 一、架构定位与兼容性边界

### 1. 插件身份与宿主接口契约

- **清单标识**：`schema: 1`，插件 ID `reims.goldengate`，版本见 [plugin.json](../plugin.json)，目标平台 `windows-x64`。
- **宿主兼容性（零主仓 PR 依赖）**：直接兼容公版 `Reims-Go`（`pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`），无需等待上游主仓库合入额外 PR。
- **双组件结构**：
  - 原生 L3 可执行文件 `bin/reims-goldengate.exe`：同时承担 Reims-Go 标准 JSON-RPC Sidecar 与终端前台直连 CLI。
  - 沙箱侧边栏视图 `panel/index.html`：挂载于 `sidebar`（视图 ID `goldengate`，中英文标题均为 `Golden Gate (macOS 27)`），仅通过 `bridgeApi ^1.0.0`（`hello`、`events.subscribe`、`command.invoke`）与宿主通信。
- **宿主机前置环境**：
  - 已配置 macOS 支持并激活具备全部无条件必备运行时二进制（`reims-ctl`、`reims-util`、`qemu-img`、`qemu-system-x86_64` 与 `reims-vgpu-compile`，即便关闭 GPU 驱动注入也须存在）且支持 `reims-ctl create --opencore --disk` 与 `reims-graphics-pci` 的 `reims-vgpu` 运行时；开启 Reims GPU 驱动注入/同步时另需具备预编译 Reims GPU kext；对已有停机虚拟机切换磁盘控制器或串口日志分别需运行时的 `reims-ctl set` 支持 `--disk-controller` / `--logs`，锁定客体渲染分辨率生效需运行时声明 `display-fixed-mode` 能力。
  - Windows `PATH` 中包含本地 `OpenSSH` 客户端（`ssh`，供体组装阶段以 `BatchMode` 连接）与 `git`（默认构建模式下用于在宿主机打包固定提交的离线 Git 源码 bundle）。

### 2. 固定系统目标与实验性局限

- **供体构建与导入**均可选择 macOS 27.2.1（`targetBuild=26B131`，CLI 默认）或 27.3（`targetBuild=26C62`，实验性）。若省略构建号，CLI 和 RPC 优先读取 `ipswPath` 指向的本地固件。未传本地固件时默认使用 `26B131`，自动下载 27.3 时请显式指定 `26C62`。构建号与本地固件不一致时会报错。
- **导入**需要已制好的 x86_64 系统盘及配套引导。插件登记所选版本，不读取盘内系统版本，也不会原地升级。
- 导入 27.3 时会从 EFI 目录或 OpenCore 镜像中检查 `HaoExec.kext` 的内核绑定。需要使用已绑定到 `26C62` 内核的 x86_64 版本（HAOI v3）。27.2.1 的引导和刚编译、尚未绑定的驱动都无法通过这一步。
- **27.3 验证范围**。插件使用独立的 Intel Tahoe `25G342` 供体副本完成制盘。新虚拟机使用 Reims 运行时 `65fd933`、NVMe、4 个虚拟 CPU 和 6 GiB 内存。执行 `launch-vm` 后进入设置助手的语言选择页，vGPU 输出 1920×1080 画面，键盘有响应。另一块 27.3 实验盘进入过桌面，当时在本机未复现 Dock 闪烁。应用兼容性仍待验证。
- **供体系统**：x86-64 macOS 26 Tahoe `26.7.3`（构建号 `25G342`）。
- **实验测试版边界**：x86-64 Golden Gate 混合架构环境属于实验预览路线，存在已知系统级兼容性瑕疵（例如「系统设置」侧边栏部分 SF Symbols 矢量图标缺失、部分应用不稳定），仅供尝鲜、测试与开发研究。

### 3. 零 `lythka/hao-assets` 依赖与本地许可边界

- **零 `lythka/hao-assets` 访问**：原上游 `lythka/hao-assets` 发布附件返回 HTTP `404`。默认构建模式在用户的 Tahoe `25G342` 供体上直接基于公开 `hao-patcher` 源码与本机 Apple 输入现场生成并交叉核验三项内核修补材料，全程对 `lythka/hao-assets` 发起零请求。
- **不打包任何 Apple 专有资产**：插件发布归档中不包含任何 Apple 系统镜像、KDK、Apple kext、`BootKernelExtensions.kc`、Rosetta/dyld 缓存或专有密钥字面量；所有 Apple 输入与本机生成的修补缓存严格留存在用户本机。
- **许可证归属**：
  - 本插件仓库基于 [Apache-2.0](../LICENSE) 开源；
  - `lythka/hao` 与 `lythka/hao-runtime` 原创脚本遵循 MIT 许可，同时保留 OpenCore、Lilu、CryptexFixup、VirtualSMC 与 MacKernelSDK 原始许可声明；
  - `IntelCommpage` 改编自 Apple XNU 并在供体本机编译；完整 APSL 2.0 声明与说明位于上游 `hao-patcher` 源码文件（`tools/kernel-fixes/vendor/XNU/APPLE_LICENSE` 与 `tools/kernel-fixes/NOTICE.md`），本地生成缓存 `provenance.json` 记录 `APPLE_LICENSE` 的 SHA-256 摘要及来源指针（`hao-patcher/tools/kernel-fixes/NOTICE.md`、`hao-patcher/tools/kernel-fixes/vendor/XNU/APPLE_LICENSE (APSL 2.0)`）；
  - `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）直接从 Dortania 官方发布源下载至本地 `<pluginDataDir>/cache/` 并遵循其原始发行许可；
  - Tahoe `25G342` KDK 仅由用户手动从 Apple Developer Downloads 获取并留存在本机。

---

## 二、供体隔离与安全机制

### 1. 供体准入与非交互 SSH 协议

- **供体准入条件**（仅「从供体构建」需要）：处于正常停机状态（`stopped`）、无挂起状态（suspend）、已弹出安装介质、启用网卡，且自身未标记锁定自定义 OpenCore 的 x86-64 macOS 26 Tahoe（`25G342`）虚拟机；已安装匹配的 Apple Xcode Command Line Tools（**无需**在供体手动安装 Python 3.14）。
- **宿主 SSH 调用参数**：宿主机等候分配的回环 SSH 端口就绪最多 **5 分钟**，随后执行：
  ```text
  ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -o UserKnownHostsFile=known_hosts -o ProxyJump=none -o ProxyCommand=none [-i <path> -o IdentitiesOnly=yes] -p <port> -l <user> <host> "/bin/bash -s"
  ```
  组装脚本通过 `stdin` 流入，宿主工作目录限定在当次临时会话目录。若显式传入 `sshKeyPath`（须解析为本机绝对常规文件路径），会在 `-p <port> -l <user> <host> "/bin/bash -s"` **之前**插入 `-i <path> -o IdentitiesOnly=yes`；宿主仅校验文件元数据，绝不读取、记录或落盘保存私钥内容。
- **客体身份与 CLT 冒烟校验**：
  - 客体入场先核验 `uname -m` 与 `sw_vers -buildVersion` 必须严格为 `x86_64/25G342`（否则中止并报 `GG_DONOR_IDENTITY`），再核验 `sudo -n true`（失败报 `GG_DONOR_ACCESS`）。
  - 独立版 CPython 解包至 `/Volumes/GGScratch` 后固定以 `python/bin/python3.14 -I -B` 调用并核验版本与架构（失败报 `GG_DONOR_PYTHON`）。
  - 进入供体现场生成分支时，进一步采集工具链身份（`xcode-select -p`、`xcrun --sdk macosx --show-sdk-build-version`、`shasum -a 256 /usr/bin/codesign`、`clang`/`clang++`/`ld`/`llvm-objdump` 路径与版本、`diskutil info -plist /`），并执行 `git --version`、`xcrun --sdk macosx --show-sdk-path` 以及 x86-64 C++/C 编译、链接、`codesign --force --sign -`、`codesign --verify --strict` 与二进制运行冒烟探测（失败报 `GG_DONOR_CLT`）。

### 2. 双临时稀疏盘与 256 位随机扇区标记（`scratch.qcow2` + `target.qcow2`）

- 为避开 WHPX 下的 SATA 掉盘问题，构建期间会把 AHCI 供体的系统盘快照临时挂到 NVMe 上。已有 NVMe 和 VirtIO 系统盘沿用原控制器。OpenCore 引导设备、虚拟 CPU 数量和供体的持久配置保持不变。
- 每次构建都用两个独立的 NVMe 设备挂载稀疏镜像（`REIMS-SCRATCH` 和 `REIMS-TARGET`）。面板选择的磁盘控制器用于最终虚拟机。
  - `scratch.qcow2`：虚拟容量 **`260 GiB`** 的临时工作稀疏盘（`cache=unsafe,l2-cache-size=32M`），格式化后严格挂载于 `/Volumes/GGScratch`。
  - `target.qcow2`：虚拟容量为 `diskSizeGiB`（`>= 80 GiB`）的新目标系统盘（`cache=writeback`，配 `12–32 MiB` 按容量缩放 L2 缓存）。
- **格式化前零写入扇区身份校验**：
  - 启动 QEMU 前，宿主在两块新镜像的固定对齐扇区偏移处分别写入角色定长标识头与**每会话唯一的 256 位随机标记**，并通过 QMP 块节点交叉核验媒体绑定与容量。
  - 进入客体后，脚本先对所有内部物理整盘（`disk[0-9]+`）做**纯只读**逐字节扫描，要求两个角色标记各自唯一命中、可读取的磁盘序列号与 `/Volumes/GGScratch` 挂载点无冲突，并**显式排除支撑当前供体启动 System 卷与 Data 卷的全部 APFS physical store**，全部通过后才开始格式化 `scratch.qcow2` 或分区擦写 `target.qcow2`。任何缺失、重复或歧义均在**零磁盘写入**状态下以 `GG_DISK_IDENTITY` 立即终止。
- 独立版 CPython、`$work`、`$cache`、`$TOP`、`TMPDIR`、嵌套 APFS 暂存镜像与 `stage-kit` 均位于 `/Volumes/GGScratch`，因此**供体自身根盘无需扩容**；所有临时盘均建在 Windows 宿主机 `workDir`，任务结束、失败或取消后自动卸载清理。

### 3. 一次性只读快照与临时隔离 OpenCore（`snapshot=on`）

- 在 Tahoe 供体上组装 macOS 27 System/Data 卷组须运行 APFS firmlink 辅助工具 `common/fl`，其受限 entitlement 在默认 macOS SIP/AMFI 下会被 `amfid` 拒绝。
- 插件以只读方式提取并校验供体 EFI，**仅在当次无头只读快照（`snapshot=on`）临时会话目录中**生成一份标准 GPT ESP 封装的 `donor-opencore.qcow2` 与临时 `OVMF_VARS.fd`，**仅为该一次性会话**向 NVRAM GUID `7C436110-AB2A-4BBB-A880-FE41995C9F82`（`Delete` + `Add`）注入：
  - `csr-active-config=03080000`
  - `amfi_get_out_of_my_way=1`
  同时完整保留供体原有的 `boot-args`、ACPI、SMBIOS、网卡及 `Kernel/Add` 条目。
- 供体原系统盘全程挂 `snapshot=on`，固件代码只读；无论构建完成、失败或取消，专属 QEMU 进程退出后立即销毁 `donor-opencore.qcow2`、临时 `OVMF_VARS.fd` 与 `scratch.qcow2`——**绝不修改供体原系统盘、原 `opencore.qcow2`、原 `OVMF_VARS.fd`、虚拟机注册信息或原始 SIP/AMFI 设置**。

---

## 三、三种模式输入契约与固定资产清单

### 1. 三模式输入契约对照表

| 模式 | 内核修补材料与 `PatcherSupportPkg 2.0.5` | Tahoe `25G342` KDK | 停机供体（`25G342`）与目标版本 IPSW | 模式专属输入与引导/固件规则 |
| :--- | :--- | :--- | :--- | :--- |
| **供体构建（内置配方）** | 自动准备 PSP、7 项辅助工具和 3 项内核修补材料。修补材料按构建号及供体指纹缓存 | **必需**，通过 `kdkPath` 或规范缓存提供 | 停机的 `25G342` 供体及所选版本的 IPSW。可使用本地文件、规范缓存或 `downloadIPSW=true` | 两个目标共用 Tahoe 安装包与独立版 CPython。27.3 只需 `26C62` 固件，不需要 27.2.1 的 IPSW 或手工修补组 |
| **从供体构建（自定义 Release Manifest，仅 27.2.1）** | 按发布清单合同执行（跳过 `cache/source-inputs/` 与 `generated-source-inputs/`；若 `downloads` 含 `row == "psp_2.0.5"`，须在清单同目录提供匹配本地文件） | **必需**（显式 `kdkPath` 或 `cachedKDKPresent == true`） | **必需**：停机 `25G342` 供体 + 本地/缓存 `26B131` IPSW，或 `downloadIPSW=true` | 匹配固定 `hao-patcher` 提交的 `generic-26B131` 清单（`releaseManifestPath`）+ SSH 签名（`releaseSigPath`，或显式 `allowUnsignedRelease=true`）+ 清单同目录常规附件 |
| **导入已有磁盘（`import`）** | **不需要** | **不需要** | **不需要**供体；`ipswPath` 可选（传入时校验受支持版本并记录来源文件名） | 已有磁盘 `diskPath`（`qcow2`/`img`/`vmdk`/`raw`）+ `openCorePath`（`qcow2`/`img`/`raw`）或 `efiDir`（包含 `EFI/` 子目录的**上一级父目录**）至少一项；可选 `ovmfDir` 与 `injectReimsGPU`（见下方注记） |

> [!IMPORTANT]
> **空缓存 IPSW 下载与 `import` 注入/固件差异说明**
> 1. **IPSW 下载**。面板从零安装时默认选择 27.3 并预选下载。CLI 和 RPC 的 `downloadIPSW` 默认关闭。自动下载与 `ipswPath` 互斥。27.3 仅支持内置配方。
> 2. **`import` 的 `injectReimsGPU` 双输入支持与 `efiDir` 层级约定**：`efiDir` 必须指向**包含 `EFI` 子目录的上一级目录**（其下须存在 `EFI/BOOT/BOOTx64.efi`、`EFI/OC/OpenCore.efi`、`EFI/OC/config.plist`，`import` 另要求 `EFI/OC/Kexts/HaoExec.kext`；切勿直接传 `EFI` 子目录本身，否则会多拼一层 `EFI/` 导致查找失败；`repair-opencore` 共用同一父目录层级约定）。只要当前激活的 `reims-vgpu` 运行时已具备预编译 Reims GPU kext，导入模式既支持从 `efiDir` 注入驱动，也支持从**可提取 EFI 的 `OpenCore` 镜像**（`openCorePath`）提取并重建注入。
> 3. **GUI 面板与直连 CLI 的 `import` OVMF 规则差异**：直连 CLI 后端导入 `openCorePath` 时，可从显式 `ovmfDir` 或镜像同目录读取 `OVMF_CODE.fd` / `OVMF_VARS.fd`（开启 `injectReimsGPU` 重建且镜像同目录固件不全时可回退使用运行时固件）；而当前 GUI 面板只要选择了 **OpenCore 引导镜像** 且未同时选择 **EFI 目录** 配合开启 **注入 Reims GPU 驱动（kext）**（需运行时 kext 就绪）重建，字段即变为 **配套 OVMF 目录（必选）** 并要求显式指定（其余情况下显示为 **配套 OVMF 目录（可选）**）。

### 2. 固定资产清单（`manifest.go`）

每次构建只选择一行 `restore-ipsw`。27.2.1 下载 `hao-runtime`，27.3 使用插件内嵌的运行时材料并另取 `e3-port` 和 `compat-locators`。两个版本的 KDK 都须手动从 Apple Developer 获取。

| ID | 文件名或项目 | 固定版本 / 提交 | 精确字节数 | SHA-256 | 官方来源 |
| :--- | :--- | :--- | ---: | :--- | :--- |
| `donor-python` | `cpython-3.14.10+20261201-x86_64-apple-darwin-install_only.tar.gz` | `3.14.10+20261201` | `27,186,538` | `a64526ad7a225fc47b48b299f537f9abccbc615709c6fa4eb0c4d97d4543af03` | [GitHub Release](https://github.com/astral-sh/python-build-standalone/releases/download/20261201/cpython-3.14.10%2B20261201-x86_64-apple-darwin-install_only.tar.gz) |
| `hao-patcher` | `lythka/hao` | `dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc` | `7,303,031` | `0b85711eadfb0ccdb796d34ac2457c03e9f523121b29793e2c2cd9b8e7b074e4` | [GitHub Archive](https://github.com/lythka/hao/archive/dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc.tar.gz) |
| `hao-runtime` | `lythka/hao-runtime` (仅 27.2.1) | `v0.0.1-beta.1 (497f12609b76)` | 清单未固定 | `d5b3f8dddb30cb289810624240411ae6d6a28448ed3597404fb92edfaacfbdc2` | [GitHub Release](https://github.com/lythka/hao-runtime/releases/download/v0.0.1-beta.1/hao-runtime-26B131-497f12609b76-public.tar.gz) |
| `opencore` | `OpenCorePkg` | `1.0.5` | 清单未固定 | `2608743afe81001114a85b6fba6555edbc43813b82538e1f70220aeb0662d8be` | [GitHub Release](https://github.com/acidanthera/OpenCorePkg/releases/download/1.0.5/OpenCore-1.0.5-RELEASE.zip) |
| `lilu` | `Lilu` | `1.7.2` | 清单未固定 | `53967d7dcfaab01023a33df2e969a89522f13d6654a6a56ac4711b62dabf3ab8` | [GitHub Release](https://github.com/acidanthera/Lilu/releases/download/1.7.2/Lilu-1.7.2-RELEASE.zip) |
| `cryptexfixup` | `CryptexFixup` | `1.0.5` | 清单未固定 | `25041d94a0fe9a0261caf0ba89b36dfcb21682bf3c697a34bcaddc839576ab30` | [GitHub Release](https://github.com/acidanthera/CryptexFixup/releases/download/1.0.5/CryptexFixup-1.0.5-RELEASE.zip) |
| `virtualsmc` | `VirtualSMC` | `1.3.8` | 清单未固定 | `2e29a8aaf91b4eb0bcdf5913ed17e70f5cf76531122acd4132eff7813a54de8b` | [GitHub Release](https://github.com/acidanthera/VirtualSMC/releases/download/1.3.8/VirtualSMC-1.3.8-RELEASE.zip) |
| `ipsw` | `blacktop/ipsw` | `3.1.737` | 清单未固定 | `a871dfbd55fef19dd433bb46964460c97fa9eeb4ee7ec8c5c29934209dc79c6e` | [GitHub Release](https://github.com/blacktop/ipsw/releases/download/v3.1.737/ipsw_3.1.737_macOS_universal.tar.gz) |
| `psp_2.0.5` | `Universal-Binaries.dmg` | `2.0.5` | `853,972,480` | `1c290781bc726759ff37a110ffcb7182a6c6fd3d8ebce112d134d482c8de52a3` | [GitHub Release](https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg) |
| `restore-ipsw` | `UniversalMac_27.2.1_26B131_Restore.ipsw` | `26B131` | `25,595,954,706` | `233e85a09887579d47d0b195e7db72be7f204261059c6946f719acf6b300814f` | [Apple CDN](https://updates.cdn-apple.com/2026FallFCS/c202a724-db7e-4d56-917b-110aa0226507/UniversalMac_27.2.1_26B131_Restore.ipsw) |
| `restore-ipsw` | `UniversalMac_27.3_26C62_Restore.ipsw` | `26C62` | `25,967,679,363` | `4a7db30fe135832b8955753c21722894324640f6cf772a5cb7522cda31d9cb87` | [Apple CDN](https://updates.cdn-apple.com/2026FallFCS/4686dae0-e307-41d0-91de-505318423d84/UniversalMac_27.3_26C62_Restore.ipsw) |
| `e3-port` | `e2-to-e3.patch` | `155bb806981836525619c5c60e607b96ad487b95` | `1,817,542` | `37840e65064652e9ceb4ef1332017b8280f22d4451d2cb06e5693e27b7a33026` | [固定源码](https://raw.githubusercontent.com/StefanAlMare/GoldenGate-HAO/155bb806981836525619c5c60e607b96ad487b95/golden-gate/installer/e3-source/sources/e2-to-e3.patch) |
| `compat-locators` | `compat-locators.json` | `63b057bdd84307c0dba9582d0945977cafe4d1f2` | `7,722` | `087f7f338b61b42f42f43ceca004a7a59cd3975f16eeb801481f6fd6653c27b8` | [固定源码](https://raw.githubusercontent.com/lythka/hao/63b057bdd84307c0dba9582d0945977cafe4d1f2/cryptex/seal/cachefix/data/compat-locators.json) |
| `guest_runtime273.tar.gz` | 插件内嵌的 HAO 运行时材料 | `26C62` | `3,304,937` | `0c41f0214bf7c0e4a97fd23c55d7f608f8fa0549180366fd3fc5291c8083181d` | [guest_runtime273.py](../internal/goldengate/guest_runtime273.py) |
| `kdk` | `Kernel_Debug_Kit_26.7.3_build_25G342.dmg` | `25G342` | 清单未固定（约 `1.10 GiB`） | `219f27c7e039b6ab3426496e0d5852d55a31d00b3d3984d855cba04377c5dba0` | [Apple Developer](https://developer.apple.com/download/all/?q=25G342) |
| `tahoe-installer` | `InstallAssistant.pkg` | `25G342` | `18,388,869,343` | `3d9551b7a18c1fa2f86e7002a132ec3db34d7915fa842cb1e890480b51be4ef3` | [Apple CDN](https://swcdn.apple.com/content/downloads/02/21/142-54128-A_OWMUBNYT6S/xlorkwl2msc8dgn34ayr8dk2jm8xka68z3/InstallAssistant.pkg) |
| `hfsplus` | `OcBinaryData HfsPlus.efi` | `c2a98980d30e39a571a2843ab26aa8d2b9188094` | 清单未固定 | `a55b5fff36578864ba6792c4c6369c71f6f35b61dd5a853ddf8583cd36c31d8f` | [GitHub Raw](https://raw.githubusercontent.com/acidanthera/OcBinaryData/c2a98980d30e39a571a2843ab26aa8d2b9188094/Drivers/HfsPlus.efi) |

27.3 在隔离供体中从所选 IPSW 还原运行时所需的 Apple 组件，检查目标系统构建号及 x86_64 共享缓存 UUID，再核验重建产物。运行时清单 SHA-256 为 `759c92ccf1385d5f74e0f96cd5270237c3818af932da7f428351e32aa8926d5d`，完整目录按 `pipeline/lock.py` 计算的 SHA-256 为 `029f0b896aa40b9049c9268c6004feb615444da8acd24abc00153b59a2168ba7`。

此外，默认源码构建还严格冻结 `hao-runtime` 配套 `codeid` 提交 `33a0a0404d3f5c3008c79e295026ea99bee563eb` 以及确定性源码归档 `common/oclp_source`（SHA-256 `ff509df01f179a2d4281372115d6e637a11fa76e2fb7cdb1c643b30f9fc91e08`）。插件按固定的 SHA-256 校验下载归档。资产 ID `hao-patcher` 现在指向 `lythka/hao`。仓库改名使归档顶层目录和整包摘要发生变化，Git 提交相同，剥去顶层目录后逐项核对的 2,784 个条目均一致。

HTTP 下载支持 `.part` 文件与 `Range` 断点续传。Git 源码拉取单独进行。空缓存预检中曾发生 Git 传输中断。Alpha.10 遇到可识别的 Git 传输中断时，会改用 HTTP/1.1 重试一次。若仍失败，请检查 GitHub 连通性与代理设置后重新构建。

### 3. 白名单受控重封、指纹缓存与整组复用优先级

- **`PatcherSupportPkg 2.0.5` 解析顺序**：优先校验规范路径 `<pluginDataDir>/cache/Universal-Binaries.dmg`（大小与 SHA-256 匹配即直接复用）→ 未命中时检查旧路径 `<pluginDataDir>/cache/source-inputs/Universal-Binaries.dmg`（若大小与 SHA-256 匹配，验证后原子复制到规范路径，原 `cache/source-inputs/` 目录保持只读不变）→ 仍缺失或无效时从 Dortania 官方源下载。
- **供体编译产物的校验**。编译器或 SDK 版本可能影响生成文件的字节。内置配方只允许在临时构建目录内，核验后更新以下材料的锁定摘要。
  - **7 项同源编译开源辅助工具**：`common/ripatch`、`golden/<targetBuild>/display_state_shim`、`golden/<targetBuild>/corewifi_compat`、`golden/<targetBuild>/windowserver_filter_shim`、`25G342/corespotlight_compat_shim`、`common/codeid_carrier`、`common/fl`。
  - **3 项供体现场内核修补材料**：`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`。
  各白名单产物按其实际产物类型执行对应校验：可执行程序与动态库核验文件类型、Mach-O 架构/切片与 ad-hoc `codesign --verify --strict --all-architectures`，动态库另核验安装名、链接依赖与 interpose/初始化段（**导出符号校验仅针对配置了目标符号清单的动态库**，即 `display_state_shim` 与 `corewifi_compat`），并执行适用功能探针（其中 `common/fl` 核验 `minos 26.0` 与 entitlements，并单独执行私有 `2048 MiB` / `2 GiB` APFS System/Data 卷组的真实 `set`/`get` firmlink 读写探针）；`common/codeid_carrier` 核验固定源码、`carrier.o`、静态归档 `libhao_codeid.a` 成员对象与 `build.json` 摘要，并记录各对象可读出的 Mach-O 部署版本加载命令（缺失时记为 `unspecified`）；3 项内核修补材料分别核验 C++ 头文件摘要（`intel_commpage_abi.hpp`）、绑定 tar 载荷与 profile 核对（`kernel_repair_binding.tar`）以及 `IntelCommpage.kext` Mach-O/签名/`__DATA,__ic_table` 完整性（`kernel_repair_efi.tar`），全部通过后才经 `pipeline/lock.py` 更新对应锁行摘要并在宿主记录 provenance。宿主外部下载锁与已签名发布清单绝不修改；任何非白名单锁差异立即中止构建并丢弃临时树。
- **原子 `<fingerprint>` 生成缓存**：首次冷构建在供体离线链接引导 `BootKernelExtensions.kc` 并编译交叉核验 3 项修补材料；在本轮目标盘最终 `BootKernelExtensions.kc` 绑定与导出 EFI 归档/kext 签名全部通过后，宿主将整组文件（`provenance.json`、`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`）原子提交至 `<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/`（`<fingerprint>` 为宿主+供体系统/工具链固定身份的 64 字符小写十六进制 SHA-256）。
- **整组候选复用优先级（严禁跨组混用单文件）**：
  1. **`manual-r44` (仅 27.2.1)**：`<pluginDataDir>/cache/source-inputs/` 下 `kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`、`Universal-Binaries.dmg` 四件齐全且通过校验（全程只读；缺件或不合锁时记录原因并降级至下一候选）。
  2. **`generated-candidate`**：`<pluginDataDir>/cache/generated-source-inputs/<fingerprint>/` 精确匹配所选构建号和当前供体指纹（跳过引导 KC 链接与修补编译，但目标盘装配、目标 KC 绑定、kext 签名与 EFI 校验在每次构建时照常执行）。
  3. **`on-donor`**：在 Tahoe `25G342` 供体现场编译生成。

### 4. 自定义 Release Manifest 合同（仅 27.2.1）

- 传入与固定 `hao-patcher` 提交（`dde50c388e6e87c9dc7d1c97c12ddd36e74bc3fc`）匹配的 `generic-26B131` 清单（`releaseManifestPath`）。
- **签名要求**：默认强制校验配套 SSH 签名文件（`releaseSigPath`）；除非显式传 `allowUnsignedRelease=true`，未签名清单一律拒绝。
- **同目录本地附件桥接**：清单中 `downloads[].name`、`assets[].file` 与 `bundle.file` 声明的单段常规文件名只要直接放在**与清单相同的目录下**，即通过 `--assets-from` 自动桥接至供体并校验大小与 SHA-256（禁止子目录、路径分隔符、`.` / `..`、盘符/UNC 前缀、Windows 保留设备名、符号链接/重解析点或仅大小写不同的同名冲突）。
- **PSP 隔离规则**：若清单 `downloads` 声明了 `row == "psp_2.0.5"`，必须在清单同目录旁放置匹配 `name`、`size`、`sha256` 的本地文件；插件不会为自定义发布清单隐式代入默认缓存或自动下载 PSP（未声明该行则无需提供）。

### 5. 四个构建工作阶段与进度映射

使用预热的下载缓存、本地 IPSW 和 KDK，27.3 的一次 `build` 实测耗时 **4,758 秒（1 小时 19 分 18 秒）**。此前 27.2.1 在已有下载缓存、没有可复用修补组时实测耗时 7,859.5 秒。两次记录均未计入首次从零下载所有材料的时间。

| 阶段 | 宿主进度区间 | 核心执行动作与里程碑 |
| :--- | :--- | :--- |
| `download` | `0% – 20%` | 预检各卷可用空间与本地 KDK/IPSW，在 Windows 宿主端下载/HTTP `Range` 续传缺失缓存并校验 SHA-256（PSP 与独立 CPython 额外核验固定字节数；单文件进度按 `1/5` 折算并受全局单调递增保护）。 |
| `prepare` | `25% – 50%` | 启动供体快照并连接 SSH。27.3 先准备目标内核及用户空间，重建并校验 HAO 运行时。随后核验工具、firmlink 与修补材料。命中已验证的生成缓存时跳过修补组编译。最后由 `make-on-mac` 核对材料并暂存工具包。 |
| `assemble` | `50% – 75%` | 供体事件按 `50 + percent/4` 映射（日志里程碑：`51` 开始、`52` GPT+APFS 分区、`54` System 写入、`56` APFS 卷组、`58` firmlink 与 Intel 驱动、`59` Preboot/Recovery/OpenCore、`60` 硬件覆盖、`61` KC/Cryptex、`63` cache 构建、`65` cache 安装、`67` Preboot 更新与快照封存、`68` 后置补丁与 `finalBinder`、`69` 导出 EFI 并核验 `IntelCommpage` 签名，27.3 另验 `HaoExec` 绑定）。 |
| `upload` | `75% – 95%` | 回传事件按 `75 + percent/10` 映射（常见 EFI 回传 `84%`、`85%`）；`90%` 收尾供体盘与 EFI 并关停销毁临时供体、`92%` 校验 EFI 归档与内部 kext 签名并原子提交生成缓存、`95%` 在 Reims-Go 导入注册锁定虚拟机；注册成功后到达终态 `complete`（`100%`）。 |

---

## 四、精确磁盘空间公式与缓存清理边界

### 1. 默认磁盘容量差异与通用空间预检公式

- **默认目标盘容量差异**：
  - **GUI 侧边栏面板**：新建默认目标磁盘大小 `diskSizeGiB = 128 GiB`（推荐 `128 GiB` 或 `256 GiB`，最小 `80 GiB`）。
  - **终端前台直连 CLI / RPC**：省略 `diskSizeGiB` 时默认取最小值 **`80 GiB`**（允许范围 `80` 至 `MaxInt64 >> 30`）。
- **按卷精确预检公式**（设 `S = diskSizeGiB`，按 Windows 实际卷标识归并计算）：
  - **独立工作卷**（`workDir`，留空默认落入 `<pluginDataDir>`）：**`max(120, S + 72) GiB`**
  - **独立目标卷**（`targetDir`，留空默认落入 `<dataRoot>/data/reims-ctl/vms/<name>`；若设置 `REIMS_CTL_DATA_DIR` 则为 `<REIMS_CTL_DATA_DIR>/vms/<name>`）：**`max(120, S + 8) GiB`**
  - **工作卷与目标卷同盘**：**`max(120, S + 72, S + 8) GiB`**（同卷构建对插件自产且容量精确匹配 `diskSizeGiB` 的独立 `qcow2` 系统盘采用零复制原子接管 `zeroCopyTakeover: true`，省去约 `42 GiB` NTFS 导入复制）
  - **缓存目录叠加规则**：若 `<pluginDataDir>/cache/` 与上述某卷位于同一分区，在该卷门槛上叠加**尚未下载的缺失缓存字节**（关闭自动下载 IPSW 时不计自动 IPSW 预算；自定义 Release Manifest 模式不计默认 PSP 与 Tahoe 安装包；只读 `status` 默认按开启自动下载 IPSW 估算 `cacheMissingBytes`）。若 `<pluginDataDir>/cache/` 位于独立分区，则对该缓存分区单独核算。
- **运行期、回退复制与客体附加检查**：供体运行期间每 5 秒轮询要求工作卷至少保留 **`2 GiB`** 可用空间；外部磁盘 `import`（始终复制源文件，绝不移动用户原盘，`zeroCopyTakeover: false`）、跨卷构建或同卷零复制接管失败回退复制时，在实际复制前按磁盘镜像文件的真实字节大小校验目标卷可用空间；供体客体脚本另按十进制 GB 检查临时卷 `16 GB` 下限与 `90 + 125 + 16 GB` 入场预算。

| 目标磁盘大小 (`S = diskSizeGiB`) | 独立工作卷 `max(120, S+72)` | 独立目标卷 `max(120, S+8)` | 工作与目标同卷 `max(120, S+72, S+8)` |
| :--- | ---: | ---: | ---: |
| `80 GiB`（最小 / CLI 默认） | `152 GiB` | `120 GiB` | `152 GiB` |
| `100 GiB` | `172 GiB` | `120 GiB` | `172 GiB` |
| `128 GiB`（**GUI 面板默认**） | `200 GiB` | `136 GiB` | `200 GiB` |

### 2. 下载体积、手工 KDK 与可回收缓存体积区分

下表统计内置配方在空缓存时具有固定字节数的下载项。两个目标版本共用 Tahoe 安装包、PSP、独立 CPython 和 `lythka/hao` 源码归档，27.3 还包含 E3 补丁与兼容性数据。未固定大小的归档及 Git 拉取流量另计。

| 目标系统 | 自动下载 IPSW | 使用外部本地 IPSW |
| :--- | ---: | ---: |
| 27.2.1 (`26B131`) | 44,873,286,098 B (41.79 GiB) | 19,277,331,392 B (17.95 GiB) |
| 27.3 (`26C62`) | 45,246,836,019 B (42.14 GiB) | 19,279,156,656 B (17.96 GiB) |

外部本地 IPSW 原地校验，不复制进缓存。27.2.1 的自定义清单模式跳过默认 PSP 与 Tahoe 安装包下载。

- **手工本地 KDK**：`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（约 **`1.10 GiB`**），必须由用户手动下载，插件绝不自动下载，且**不在 `downloads` 清理范围内**。
- **实际可清理容量**以 `status.cacheSummary` 为准，包含两个版本的下载、部分下载、生成缓存与过期工作区。

### 3. `clear-cache` 五种 `scopes` 与 `os.Root` 安全边界

| `scopes` 值 | 扫描路径与命中规则 |
| :--- | :--- |
| `downloads` | 匹配两个构建版本清单的顶层缓存文件，排除 KDK。手动复制到缓存并使用规范文件名的两版 IPSW 也在清理范围内。其他目录中的外部 IPSW 不受影响。 |
| `partial` | `<pluginDataDir>/cache/` 顶层后缀匹配 `*.part` 的普通文件。 |
| `generated` | `<pluginDataDir>/cache/generated-source-inputs/` 真实目录整棵树（手工只读目录 `cache/source-inputs/` 不在任何扫描桶内）。 |
| `staleWorkspaces` | `<pluginDataDir>/goldengate-*` 顶层真实目录，且顶层必须包含**大小为 `0` 字节的普通文件 `.goldengate-workspace`**（仅有 `donor` 或 `EFI.tar.gz` 而无该零字节标记的目录不归入此桶；自定义外部 `workDir` 不遍历）。 |
| `all` | 同时清理以上全部四类。 |

- **安全防护机制**：全程通过 Go `os.Root` 限定在 `<pluginDataDir>` 内执行，校验真实目录与普通文件并跳过符号链接/重解析点；执行前获取 `operations/.writer.lock` 排他锁，防止与正在运行或取消中的 `build`/`import` 并发冲突；对 **`generated` 与 `staleWorkspaces` 两者**统一执行虚拟机安全保护——当无法读取 VM 注册清单、候选路径与已注册虚拟机双向重叠（含解析后真实路径），或目录树内发现任意大小写的 `vm.toml` 时，`generated` 与 `staleWorkspaces` 均自动跳过。

---

## 五、命令行与 JSON-RPC 参考（全部 14 条命令）

### 1. 双入口机制与宿主 `reims-go plugin run` 30 秒限制

同一个 `bin/reims-goldengate.exe` 提供两种入口：

1. **无参数启动（`reims-goldengate.exe`）**：进入标准 `stdin`/`stdout` Content-Length 帧 JSON-RPC Sidecar 模式，供 `Reims-Go` 宿主调用。
2. **带参数启动（`reims-goldengate.exe [--data-dir <pluginDataDir>] <command> [key=value ...]`）**：在当前终端前台直接执行 `Workflow.Invoke`，无宿主 RPC 超时限制。

> [!WARNING]
> **切勿用 `reims-go plugin run` 启动耗时的 `build`（或慢速大盘 `import`）**
> 公版 `Reims-Go` 的 `reims-go plugin run` 每次调用都会拉起独立的一次性 Sidecar，强制施加 **30 秒单命令超时**，并在 CLI 退出瞬间销毁其 Windows Job Object。用它异步调用 `build` 只会打印一条 `status: "running"` 回执，随即触发 `sidecar shutdown` 将任务中断为 `interrupted`。长耗时任务请始终使用 **Reims-Go 侧边栏面板**（面板每 ~2.5 秒轮询 `operation-status` 防止宿主 5 分钟空闲回收）或 **终端前台直连 `reims-goldengate.exe`**。

### 2. `<pluginDataDir>` 解析优先级、参数语法与退出码

- **`<pluginDataDir>` 6 级解析顺序**（`--data-dir` 放在 `<command>` 前后均可）：
  1. 显式命令行开关 `--data-dir <pluginDataDir>`；
  2. 环境变量 `REIMS_GOLDENGATE_DATA_DIR`；
  3. 环境变量 `REIMS_GO_DATA_ROOT` + `\plugins\data\reims.goldengate`；
  4. 安装包路径反推：当可执行文件位于 `<root>\plugins\pkgs\reims.goldengate\<version>\bin\reims-goldengate.exe` 时，解析为 `<root>\plugins\data\reims.goldengate`；
  5. 宿主位置指针（`REIMS_GO_LOCATION_FILE` 或 `%APPDATA%\reims-go\location.json` 的 `data_root`）+ `\plugins\data\reims.goldengate`；
  6. 公版默认根目录（存在 `D:` 盘时为 `D:\Data\reims-go`，否则为 `<用户主目录>\reims-go-data`）+ `\plugins\data\reims.goldengate`。
  - **与 `dataRoot` 的区别**：`--data-dir` 决定插件自身 `cache/` 与 `operations/` 的存储目录；命令参数 `dataRoot`（或设置项 `data_root`）仅改变查找 Reims-Go 运行时与虚拟机清单的位置。
- **直连 CLI 参数与信号语义**：
  - 键值参数按第一个 `=` 切分，键名不区分大小写；含空格路径请在 PowerShell 中将整个 `'key=value with spaces'` 加引号；重复键或未知开关直接报错，`--help` 打印用法并以 `0` 退出。
  - RPC 整数参数接受 JSON 整数或十进制字符串，布尔参数接受 JSON 布尔或 `strconv.ParseBool` 字符串（省略默认 `false`）。
  - 直连 CLI 对 `build` 和 `import` 默认自动补 `wait=true`；若显式传 `wait=false`，会立即在 `stderr` 打印已受理的 `operationId`，但**仍在前台持有进程直至终态落盘**，`stdout` 仅输出最终一行回执封套 JSON（`{"operationId", "status", "operation"}`）。
  - 在前台终端按 `Ctrl+C`（`SIGINT`）会触发协作取消（`running -> canceling -> canceled`），安全回收供体会话与临时目录（若虚拟机已完成注册提交则保留 `done`）。
- **`stdout` / `stderr` 与退出码**：
  - `stdout`：至多输出单行 JSON（参数/用法错误或查询未命中时为空，`--help` 例外输出帮助文本）；`stderr`：输出实时阶段进度、`operationId` 与诊断信息。
  - 退出码：`0` 成功（含已提交注册但带 `operation.result.startError` 的 `done`，或 `--help`）；`1` 执行失败、查询未命中（`GG_OPERATION_NOT_FOUND`）或任务以 `error`/`interrupted` 结束；`2` 任务创建前的 CLI 语法/参数校验错误；`130` 注册提交前被 `Ctrl+C` 取消。

### 3. 全部 14 条命令完整规范

`build` 与 `import` 共用参数规则：
- `targetBuild`（可选）支持 `26B131` 和 `26C62`。有本地 IPSW 时可以省略，由固件推断。没有本地 IPSW 时默认使用 `26B131`。
- `name`（必填）：以字母或数字开头，长度 `1–64`，允许字母、数字、`.`、`_`、`-`，不能以句点结尾，禁止 Windows 保留设备名（`CON`、`PRN`、`AUX`、`NUL`、`COM1–9`、`LPT1–9`）。
- `operationId`（可选）：语法规则同上，大小写不敏感判重且绝不覆盖已有记录；省略时自动生成 `op-…`。
- 硬件与运行参数：`dataRoot`、`targetDir`（默认 `<dataRoot>/data/reims-ctl/vms/<name>`，支持 `REIMS_CTL_DATA_DIR` 覆盖，显式指定 `targetDir` 时可保存在其他路径）、`ipswPath`、`cpus`（整数 `0–65535`，`0` 或省略交由运行时决定）、`memory`（如 `8G`、`8192M`，省略交由运行时决定）、`resolution`（如 `1920x1080`，省略交由运行时决定）、`gpu`（如 `auto` 或物理显卡名，空串不传给运行时）、`diskController`（`nvme` / `virtio` / `ahci`，空串默认 `nvme`；旧版不支持 `--disk-controller` 的运行时保留其创建的实际控制器，与请求不同时写入 `operation.result.diskControllerFallback`）、`injectReimsGPU`（布尔，CLI 与 `import` 省略默认 `false` 即 `vmware-svga`，面板「从供体构建」在预编译驱动就绪时默认 `true` 即 `reims-vgpu`）、`fixedDisplayMode`（布尔，默认 `false`；将固定客体像素开关持久化到 `.reims-go-custom-opencore.json`，仅对 `reims-vgpu` 虚拟机在支持 `display-fixed-mode` 的运行时经 `launch-vm` 启动时生效）、`logsEnabled`（布尔，默认 `false`；默认关闭客体诊断串口日志以启用日用安静模式，旧版不支持 `--logs` 的运行时在构建/导入时忽略该开关并回报实际值）、`showBootMenu`（可选布尔或 `"true"`/`"false"`；`build` 省略时默认 `false`，在最终目标成品 OpenCore 打包阶段写入 `Misc.Boot.ShowPicker = false` 与 `Misc.Boot.Timeout = 3` 自动跳过菜单，且绝不修改 Tahoe 供体快照 EFI；`import` 省略时保持导入 EFI 原有的 `ShowPicker` / `Timeout` 不变，显式传入 `false` 或 `true` 时分别写入 `ShowPicker=false, Timeout=3` 或 `ShowPicker=true, Timeout=15`）、`start`（布尔，默认 `false`）、`wait`（布尔，RPC 默认 `false`，直连 CLI 默认 `true`）。
- `operation.result`（`BuildResult` / `ImportResult`）结果字段：`build`、`name`、`dir`、`diskPath`、`openCorePath`、`efiPath`、`reimsGPUInjected`、`fixedDisplayMode`、`logsEnabled`、`showBootMenu`（`*bool`，`omitempty`，反映实际打包后的启动菜单状态）、`zeroCopyTakeover`（同卷 `build` 成功零复制接管自产 `qcow2` 时为 `true`，外部 `import` 或回退复制时为 `false`）、`startError`、`diskControllerFallback`（`omitempty`），以及硬件概况 `diskController`、`cpus`、`memory`、`resolution`、`gpu`、`graphics`。

| 命令 ID | 清单标题（中文 / 英文） | 模式 | 参数、默认值与返回字段 |
| :--- | :--- | :--- | :--- |
| `status` | Golden Gate 状态 / Golden Gate status | 同步 | 可选 `dataRoot`、`targetBuild`。返回运行时兼容性、`displayFixedModeSupported`、`prebuiltKextsReady`、输入预检 7 字段、`spaceBudget`（含 `sameVolumeUsesZeroCopy: true`）、`cacheSummary`、`host`、`donors`、`lockedVMs`（含显示、日志与启动菜单状态及停机可改标志）及当前进程 `activeOperation`。 |
| `pick-path` | 选择文件或目录 / Choose a file or directory | 同步 | 必填 `kind`（`file` 或 `dir`）；可选 `title`、`filter`、`initialPath`（默认 `""`）。打开原生 Windows 对话框，返回 `path`、`name`、`canceled`。 选系统盘时传 `kind=file` 和 `importDisk=true`，成功后返回 `import` 对象。`build`、`openCorePath`、`efiDir`、`ovmfDir` 仅在识别到时提供，最终导入仍需完整校验。 |
| `inspect-ipsw` | 检查 IPSW / Inspect IPSW | 同步 | 必填 `ipswPath`。读取 `Restore.plist` 或 `BuildManifest.plist`，返回 `name`、`sizeBytes`、`version`、`build`、`supported`（能识别该版本和构建号）、`canBuild`（支持供体构建）和 `reason`。独立 CLI 可加 `verify=true` 校验文件大小和完整 SHA-256，成功后返回 `sha256`。 |
| `build` | 构建 Golden Gate 虚拟机 / Build Golden Gate VM | 异步 RPC / 同步 `wait=true` | 含共用参数（含 `fixedDisplayMode`、`logsEnabled`、默认 `false` 的 `showBootMenu`、`diskController`）。必填 `name`、`donorName`（大小写不敏感且不可与 `name` 相同）；可选 `sshUser`、`sshKeyPath`、`downloadIPSW`（默认 `false`）、`ipswPath`（与 `downloadIPSW=true` 互斥，均省略时读规范缓存）、`kdkPath`（省略读规范缓存）、`releaseManifestPath`（仅 27.2.1）、`releaseSigPath`、`allowUnsignedRelease`（默认 `false`）、`diskSizeGiB`（整数 `>= 80`，**CLI 省略默认 `80`，GUI 面板默认 `128`**）、`workDir`（省略默认 `<pluginDataDir>`）。返回回执封套 `{"operationId", "status", "operation"}`（`operation.result` 含 `fixedDisplayMode`、`logsEnabled`、`showBootMenu`、`zeroCopyTakeover`）。 |
| `import` | 导入 Golden Gate 虚拟机 / Import Golden Gate VM | 异步 RPC / 同步 `wait=true` | 含共用参数（含 `fixedDisplayMode`、`logsEnabled`、省略时保留导入 EFI 原菜单设置的 `showBootMenu`、`diskController`）。必填 `name`、`diskPath`（`qcow2`/`img`/`vmdk`/`raw`）；`openCorePath`（`qcow2`/`img`/`raw`）与 `efiDir` **至少提供一项**（`efiDir` 须为包含 `EFI/` 子目录的**上一级目录**，其下含 `EFI/BOOT/BOOTx64.efi`、`EFI/OC/OpenCore.efi`、`EFI/OC/config.plist` 与 `EFI/OC/Kexts/HaoExec.kext`）；可选 `ovmfDir`、`ipswPath`。`injectReimsGPU`（默认 `false`）在运行时预编译 kext 就绪时，**既支持 `efiDir` 也支持可提取 EFI 的 `openCorePath`**。返回回执封套 `{"operationId", "status", "operation"}`（`operation.result` 含 `fixedDisplayMode`、`logsEnabled`、`showBootMenu`，且外部磁盘固定复制 `zeroCopyTakeover: false`）。 |
| `operation-status` | 操作进度 / Operation status | 同步 | 可选 `operationId`。省略或传空仅返回当前进程自身的 `running`/`canceling` 任务（封装为 `{"operation": <state\|null>}`，并刷新宿主 5 分钟空闲计时器）；显式传 `operationId` 可跨进程读取 `<pluginDataDir>/operations/<id>.json` 并返回 `{"operation": <state>}`（他进程活跃持有时 `cancelable: false`；不存在报 `-32004 GG_OPERATION_NOT_FOUND`，非法 ID 报 `-32602`）。 |
| `cancel` | 取消操作 / Cancel operation | 同步（仅持有者） | **命令名固定为 `cancel`**（不存在 `cancel-operation`）。必填 `operationId`。仅发起该任务的进程可执行协作取消；其他进程调用会收到前往原面板或原终端按 `Ctrl+C` 的提示。 |
| `launch-vm` | 启动锁定虚拟机 / Start a locked VM | 同步 | 必填 `name`；可选 `dataRoot`、`fixedDisplayMode`（布尔，非 `null`；显式传入时要求该锁定 Golden Gate 虚拟机完全停机、无 PID、无挂起状态，先原子更新 `.reims-go-custom-opencore.json` 再启动；省略时沿用已保存设置）。按需先同步 Reims GPU kext、校验/恢复锁定 OpenCore 备份，并在开启固定分辨率且虚拟机为 `reims-vgpu`、运行时支持 `display-fixed-mode` 时注入 `REIMS_VGPU_WINDOW_FIXED_MODE=1`，返回 `ok`、`started`、`name`、`restored`、`gpuSynced`、`fixedDisplayModeApplied` 与 `error`。 |
| `set-vm-disk-controller` | 切换虚拟机磁盘控制器 / Change VM disk controller | 同步 | 必填 `name` 与 `diskController`（`nvme` \| `virtio` \| `ahci`，无切换默认值），可选 `dataRoot`。要求虚拟机完全停机、无 PID、无保存挂起状态，且运行时支持 `reims-ctl set <name> --disk-controller <ctrl>`（无自动回退分支）。返回 `ok`、`name`、`diskController`、`previousDiskController`。 |
| `set-vm-display-mode` | 切换固定客体分辨率 / Toggle fixed guest display resolution | 同步 | 必填 `name` 与 `fixedDisplayMode`（布尔，缺失或传 `null` 均报 `-32602`），可选 `dataRoot`。要求目标为已锁定的 Golden Gate 虚拟机（`kind` 为 `goldengate-*`，非 Golden Gate 自定义引导会被拒绝）且完全停机、无 PID、无保存挂起状态；原子更新 `.reims-go-custom-opencore.json` 供下次 `launch-vm` 冷启动生效（实际生效需 `reims-vgpu` 虚拟机且当前运行时支持 `display-fixed-mode`，面板开关要求 `status.displayFixedModeSupported == true`）。返回 `ok`、`name`、`fixedDisplayMode`、`supportedByRuntime`。 |
| `set-vm-logging` | 切换虚拟机串口日志 / Toggle VM serial logging | 同步 | 必填 `name` 与 `logsEnabled`（布尔，缺失或传 `null` 均报 `-32602`），可选 `dataRoot`。要求已注册虚拟机完全停机、无 PID、无保存挂起状态，且当前运行时支持 `reims-ctl set <name> --logs <true\|false>`（无旧版回退分支）。返回 `ok`、`name`、`logsEnabled`、`previousLogsEnabled`。 |
| `set-vm-boot-menu` | 切换 OpenCore 启动菜单 / Toggle OpenCore boot menu | 同步 | 必填 `name` 与 `showBootMenu`（布尔或 `"true"`/`"false"`：`false` 写入 `Misc.Boot.ShowPicker = false` 与 `Misc.Boot.Timeout = 3` 自动跳过启动菜单；`true` 写入 `Misc.Boot.ShowPicker = true` 与 `Misc.Boot.Timeout = 15` 显示 15 秒启动菜单便于选 Recovery）。要求已锁定 Golden Gate 虚拟机完全停机、无 PID、无保存挂起状态、无活跃 `build`/`import`/`clear-cache` 写锁，且具备 `.reims-go-efi/EFI/OC/config.plist`（缺失时返回报错并提示通过 `repair-opencore` 提供 EFI 目录修复）。仅修改 `Misc.Boot.ShowPicker` 与 `Misc.Boot.Timeout`（完整保留其余 OpenCore 键、当前 Reims GPU 驱动注入状态与 APFS 修复），原子重打包并更新 `.reims-go-efi`、`opencore.qcow2`、`.reims-go-custom-opencore.backup.qcow2`、SHA-256 及 `.reims-go-custom-opencore.json`（`showBootMenu`），**绝不修改系统盘或 `OVMF_VARS.fd`**。返回 `ok`、`name`、`showBootMenu`、`previousShowBootMenu`、`timeout`。 |
| `clear-cache` | 清理 Golden Gate 缓存 / Clear Golden Gate cache | 同步 | **必填非空 `scopes`**（有效值：`downloads`、`partial`、`generated`、`staleWorkspaces`、`all`），**不包含 `dataRoot` 参数**（固定作用于 `--data-dir` 对应的 `<pluginDataDir>`）。直连 CLI 按逗号切分且**不去空格**，须写为 `scopes=downloads,partial` 或 `scopes=all`; JSON-RPC 同时接受字符串数组 `{"scopes":["downloads","partial"]}` 与 CSV 字符串 `{"scopes":"downloads, partial"}`（RPC 字符串分支做 `TrimSpace`）。返回 `ok`、`freedBytes`、`removedCount`、`removed`、`cacheSummary`。 |
| `repair-opencore` | 修复锁定的 OpenCore / Repair locked OpenCore | 同步 | 必填 `name`，可选 `openCorePath`、`efiDir`（同 `import` 父目录约定：须为包含 `EFI/` 子目录的上一级目录，核验 `EFI/BOOT/BOOTx64.efi`、`EFI/OC/OpenCore.efi`、`EFI/OC/config.plist`）、`injectReimsGPU`（默认 `false`）、`dataRoot`。面向已停机的锁定虚拟机：GUI 面板在 `backupReady`（存在备份文件或 `.reims-go-efi`）或「勾选驱动注入且运行时预编译 kext 就绪」时允许留空提交；后端在 `injectReimsGPU=false` 且路径留空时，若备份文件存在会优先校验恢复备份（备份损坏会直接报错，此时须显式传 `openCorePath`/`efiDir` 或走已就绪驱动同步重建），**仅当备份文件不存在且 `.reims-go-efi` 存在时**才回退从 `.reims-go-efi` 重建；`injectReimsGPU=true` 留空时按 `.reims-go-efi` → 有效备份 → 当前 `opencore.qcow2` 重建并更新锁定备份。 |

### 4. Windows PowerShell 调用示例

**方式 A：终端前台直连 CLI（推荐用于长耗时的 `build` 与大镜像 `import`）**

**在 Windows PowerShell 中执行**（请将示例路径与名称替换为实际值；下例 `efiDir=E:\VM Files` 为包含 `EFI` 子目录的上一级目录，对应 `E:\VM Files\EFI\BOOT\BOOTx64.efi`、`E:\VM Files\EFI\OC\OpenCore.efi`、`E:\VM Files\EFI\OC\config.plist` 与 `E:\VM Files\EFI\OC\Kexts\HaoExec.kext`）：

以下示例使用插件 `0.1.0-alpha.13` 和 macOS 27.3，请按实际安装位置调整路径。构建和导入任选一种。若使用 27.2.1，将 `targetBuild` 改为 `26B131` 并换用对应固件或引导。

```powershell
$root = 'E:\Data\Reims-Go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.13\bin\reims-goldengate.exe'

& $gg --data-dir $dir status targetBuild=26C62
# 可选，校验本地固件的完整摘要
& $gg --data-dir $dir inspect-ipsw 'ipswPath=D:\Downloads\UniversalMac_27.3_26C62_Restore.ipsw' verify=true
& $gg --data-dir $dir build targetBuild=26C62 operationId=build-01 name=GoldenGate donorName=Tahoe sshUser=admin 'sshKeyPath=C:\Users\<user>\.ssh\id_ed25519' downloadIPSW=true 'kdkPath=E:\KDK\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' diskSizeGiB=128 diskController=nvme resolution=1920x1080 fixedDisplayMode=true logsEnabled=false showBootMenu=false injectReimsGPU=true
& $gg --data-dir $dir import targetBuild=26C62 operationId=import-01 name=ImportedGG 'diskPath=E:\VM Files\disk.qcow2' 'efiDir=E:\VM Files' diskController=nvme fixedDisplayMode=true logsEnabled=false injectReimsGPU=true
& $gg --data-dir $dir operation-status operationId=build-01
& $gg --data-dir $dir launch-vm name=GoldenGate fixedDisplayMode=true
& $gg --data-dir $dir set-vm-boot-menu name=GoldenGate showBootMenu=false
& $gg --data-dir $dir set-vm-disk-controller name=GoldenGate diskController=nvme
& $gg --data-dir $dir set-vm-display-mode name=GoldenGate fixedDisplayMode=true
& $gg --data-dir $dir set-vm-logging name=GoldenGate logsEnabled=true
& $gg --data-dir $dir clear-cache scopes=downloads,partial
& $gg --data-dir $dir clear-cache scopes=all
```

**方式 B：宿主 CLI（仅用于 30 秒内完成的同步短命令）**

**在 Windows PowerShell 中执行**（`PATH` 已配置时可直接用下方的 `reims-go ...`；若 `reims-go` 不在 `PATH` 中，切到 Reims-Go 安装目录后须使用 `.\reims-go.exe ...`，或在任意目录使用 `& "C:\Path\To\Reims-Go\reims-go.exe" ...`）：

```powershell
reims-go plugin run reims.goldengate status targetBuild=26C62
reims-go plugin run reims.goldengate inspect-ipsw ipswPath=D:\Downloads\UniversalMac_27.3_26C62_Restore.ipsw
reims-go plugin run reims.goldengate operation-status operationId=build-01
reims-go plugin run reims.goldengate launch-vm name=GoldenGate
reims-go plugin run reims.goldengate set-vm-boot-menu name=GoldenGate showBootMenu=false
reims-go plugin run reims.goldengate set-vm-disk-controller name=GoldenGate diskController=nvme
reims-go plugin run reims.goldengate set-vm-display-mode name=GoldenGate fixedDisplayMode=true
reims-go plugin run reims.goldengate set-vm-logging name=GoldenGate logsEnabled=false
reims-go plugin run reims.goldengate repair-opencore name=GoldenGate
reims-go plugin run reims.goldengate clear-cache scopes=downloads,partial
reims-go plugin run reims.goldengate clear-cache scopes=all
```

### 5. 操作记录持久化与跨进程锁语义

- **单写者锁与三种操作 JSON 外层结构区分**：每次 `build`、`import` 或 `clear-cache` 均竞争 `<pluginDataDir>/operations/.writer.lock` 排他锁（同一 `<pluginDataDir>` 下 GUI 与 CLI 同时仅允许运行一个写任务）。注意区分三种外层结构：`build`/`import` 的 CLI 与 RPC 回执为 `{"operationId", "status", "operation"}`；`operation-status` 返回 `{"operation": <state|null>}`；而活动任务原子替换写入的磁盘快照 `<pluginDataDir>/operations/<id>.json` 则将操作状态字段（含 `schemaVersion: 1`、`pid`、`startedAt`、`updatedAt`、`step`、`progress`、`substep`、`elapsedSeconds`、`timings`、`result` 等）直接平铺在顶层。
- **终态保留上限**：按 `updatedAt` 倒序保留最近 **32 条**终态记录（`done`、`error`、`canceled`、`interrupted`），超出部分自动裁剪。
- **异常退出收敛与 `.incoming-*` 回滚触发时机**：若持有进程崩溃或被强杀，下次显式查询 `operation-status operationId=<id>` 会将该条遗留的 `running`/`canceling` 记录原子收敛为 `interrupted`；而在下次启动 `build` 或 `import` 进入操作初始化（`beginOperation`）时，会统一收敛全部遗留未结记录并清理 `cache/generated-source-inputs/` 下未提交的 `.incoming-*` 暂存目录（注：单独运行 `clear-cache` 虽同样获取 `.writer.lock` 排他锁，但不走 `beginOperation`，因此不会触发遗留任务收敛或 `.incoming-*` 回收）。
- **虚拟机注册提交点**：一旦操作对象的 `result.name` 非空（虚拟机已完成注册），任务即到达不可回滚提交点——即便随后 `start=true` 自动启动失败，任务仍以 `status: "done"` 结束（回执中为 `operation.step: "complete"`、`operation.progress: 100`、`operation.result.startError`；平铺磁盘快照中为 `step`、`progress`、`result.startError`），此时直接执行 `launch-vm` 即可，切勿重复注册。

---

## 六、`status` 预检与环境摘要字段

`status targetBuild=26C62` 按 27.3 检查输入与空间预算。省略 `targetBuild` 时优先采用同一进程中正在运行的构建目标，否则使用 `26B131`。缓存汇总与清理覆盖两个目标版本。

`status vmStatesOnly=true` 仅返回 `vmStates`，按锁定虚拟机名称列出运行时报告的状态。面板可见且有虚拟机运行或暂停时，每 2.5 秒查询一次。发现变化后，面板重新读取虚拟机详情并更新可用操作。切回面板时会立即检查，查询失败时保留上次状态。

`status` 对全部输入材料与插件缓存目录保持纯只读无副作用（不创建 `<pluginDataDir>/cache/`、不启动供体、不解包归档、不发起网络请求，也不重复哈希 854 MB 的 PSP DMG）；唯一的宿主机目录副作用例外是：当解析到当前激活运行时且其运行时临时目录（`rt.TempDir`）尚不存在时，`status` 会尝试创建该目录（若创建失败，兼容性检查会将 `supported` 置为 `false` 并在 `reason` 返回对应错误）：

### 1. 输入材料预检 7 字段（兼容基线 + `alpha.4` 扩展）

27.3 跳过旧 `manual-r44` 修补组检查。`sourceInputsDir` 为空字符串，`sourceInputsMissing` 为空数组。PSP 仍按独立规则查找与校验。

| 字段名 | 类型 | 含义说明 |
| :--- | :--- | :--- |
| `sourceInputsDir` | `string` | 解析后的旧手工目录 `<pluginDataDir>/cache/source-inputs` 路径（无 `pluginDataDir` 时为 `""`）。 |
| `sourceInputsMissing` | `string[]` | 旧手工目录下按固定顺序（`kernel_repair_efi.tar`、`kernel_repair_binding.tar`、`intel_commpage_abi.hpp`、`Universal-Binaries.dmg`）列出的缺失或非常规文件（齐全时为 `[]`，仅反映旧目录状态）。 |
| `sourceInputsError` | `string` | 检查旧 `source-inputs` 目录时的文件系统/权限诊断或缺少 `pluginDataDir` 提示（正常为 `""`；KDK 检查不写入此字段）。 |
| `cachedKDKPresent` | `bool` | 仅当 `cachedKDKPath` 存在且为普通文件时为 `true`（构建阶段核验 SHA-256）。 |
| `cachedKDKPath` | `string` | 规范 KDK 缓存路径 `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（无 `pluginDataDir` 时为 `""`）。 |
| `sourceInputsMode` | `string` | `"manual-r44"`（仅 27.2.1，旧目录完整验证通过）、`"generated-candidate"`（`cache/generated-source-inputs/` 存在至少一组匹配目标版本的完整缓存，构建时核对供体指纹）、`"on-donor"`（本地无可复用集，构建时将在供体现场生成）或 `"unknown"`。 |
| `cachedPSPReady` | `bool` | 规范路径 `cache/Universal-Binaries.dmg` 或旧路径 `cache/source-inputs/Universal-Binaries.dmg` 具备有效本地大小与 SHA-256 验证证据时为 `true`。 |

### 2. 运行时、硬件、空间预算、缓存摘要与锁定 VM 字段（含 `0.1.0-alpha.8` 新增）

| 字段组 / 字段名 | 内容说明 |
| :--- | :--- |
| 运行时与目标基线 | `supported`、`reason`、`dataRoot`、`runtimeCommit`、`displayFixedModeSupported`（激活运行时的 `manifest.json` 在 `capabilities` 声明 `display-fixed-mode` 或旧无 `capabilities` 清单含对应补丁时为 `true`；顶层无独立 `loggingControlSupported` 字段，串口日志能力通过单机 `lockedVMs[].canChangeLogging` 与执行期 `reims-ctl set --logs` 判定）、`prebuiltKextsReady`、`prebuiltKextsReason`、`targetVersion` 与 `targetBuild`（`27.2.1` / `26B131` 或 `27.3` / `26C62`）、`donorBuild: "25G342"`、`minDiskSizeGiB: 80`、`minFreeSpaceGiB: 120`。 |
| `host` | 宿主机 `os`、`arch`、逻辑线程数 `logicalCPUs`、总内存 `totalRAMGB`、非虚拟物理 GPU 列表 `gpus`，以及 `availableRAMGB`（Windows 当前可用物理内存 GiB，无法探测时为 `0`）。 |
| `spaceBudget` | 报告 `targetMinFreeGiB: 120`、`targetOverheadGiB: 8`、`sameVolumeDiskMultiplier: 1`、`sameVolumeExtraGiB: 72`、`sameVolumeUsesZeroCopy: true`、`workSeparateOverheadGiB: 72`、`workSameVolumeOverheadGiB: 72`（`80 GiB` 基准差值）、`defaultWorkSeparateGiB: 152`、`defaultWorkSameVolumeGiB: 152` 与 `cacheMissingBytes`。任意容量请按第四章实算公式计算。 |
| `cacheSummary` | 报告 `cacheDir`、`workDir`、`totalBytes`、`activeOperation`，以及 `downloads`、`partial`、`generated`、`staleWorkspaces` 四桶各自的字节数与 `fileCount`。 |
| `donors[]` | 当前符合停机非挂起条件且非锁定 VM 的候选供体列表（`name`、`state`、`sshUser`、`macOSVersion`）。 |
| `lockedVMs[]` | 已登记的锁定自定义 OpenCore 虚拟机列表，含 `name`、`state`、`suspended`、`dir`、`build`、`kind`、停机可改与当前开关字段（`canChangeDiskController`、`canChangeDisplayMode` 仅停机无挂起且属 Golden Gate 时为 `true`、`fixedDisplayMode`、`logsEnabled`、`canChangeLogging`、`showBootMenu` 为 `*bool` 且 `omitempty`——优先直读 `.reims-go-efi/EFI/OC/config.plist` 的 `Misc.Boot.ShowPicker`，读不到时回退 `.reims-go-custom-opencore.json`、`canChangeBootMenu` 在停机无挂起且存在 `.reims-go-efi/EFI/OC/config.plist` 时为 `true`）、引导与驱动字段（`backupReady`、`opencoreTampered`、`reimsKextsInjected`、`runtimeCommit`、`gpuSyncNeeded`）以及硬件概况 `diskController`、`cpus`、`memory`、`resolution`、`gpu`、`graphics`。 |
| `activeOperation` | 仅返回当前 Sidecar/进程自身持有的 `running`/`canceling` 任务对象，无则为 `null`。 |

---

## 七、权限清单、插件设置与锁定 OpenCore 机制

### 1. 清单权限与插件设置

| 类别 | 名称 / Key | 类型 / 作用域 / 分级 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| 权限 | `ui:slot` | 中危（Medium） | — | 在侧边栏挂载 **Golden Gate (macOS 27)** 面板并通过 `bridgeApi ^1.0.0` 调用命令。启用时需批准社区 L3 原生执行，进程以当前 Windows 用户权限运行。 |
| 设置 | `data_root` | `string` · `app` | `""` | Reims-Go 数据目录（覆盖运行时与虚拟机清单查找根路径，不改变 `<pluginDataDir>`）。 |
| 设置 | `ssh_user` | `string` · `vm` | `""` | 供体 SSH 用户名。实际解析优先级：单次显式 `sshUser` > `builtin.driver.reims-macos:<vm>` 设置 > 无前缀 `<vm>` 设置 > 虚拟机目录 `.reims-go-ssh-user`。 |

### 2. 锁定 OpenCore 文件布局与自愈启动流程

由 `reims.goldengate` 构建或导入的虚拟机在实际 VM 目录 `<vmDir>/`（常规默认为 `<dataRoot>/data/reims-ctl/vms/<name>/`，支持 `REIMS_CTL_DATA_DIR` 覆盖，显式传 `targetDir` 时即为所选路径）下维护以下锁定保护文件：

- `.reims-go-custom-opencore.json`：记录 `locked_opencore: true`、`backup_file`、`opencore_sha256`、可选 `fixedDisplayMode`（开启时写入 `true`，关闭时移除该键）、可选 `showBootMenu` 及来源构建信息，使该虚拟机出现在 `lockedVMs[]` 并自动从 `donors[]` 排除（`lockedVMs[].backupReady` 在存在备份文件或存在 `.reims-go-efi/` 时为 `true`）。
- `.reims-go-custom-opencore.backup.qcow2`：受保护的锁定 OpenCore 备份镜像（`injectReimsGPU=false` 留空执行 `repair-opencore` 时优先校验并从此备份恢复；若该备份文件存在但已损坏会直接报错，不会自动改读 `.reims-go-efi/`）。
- `.reims-go-efi/`：仅在构建或导入流程**实际准备出 EFI 树**时才会保存的 EFI 目录副本（单传 `openCorePath` 且 `injectReimsGPU=false` 导入的虚拟机没有该目录），供 `set-vm-boot-menu` 切换启动菜单、后续 Reims GPU 驱动同步重建，或在备份文件不存在时作为留空 `repair-opencore` 的回退重建源。切勿对 GoldenGate 虚拟机运行普通 VM 的 `update-opencore`，否则标准模板重建会覆盖 macOS 27 专用的 `IntelCommpage`、`HaoExec` 与 BootKC 绑定补丁。
- **标准 GPT ESP 分区封装**：生成或重建 `opencore.qcow2` 时统一封装为标准 GPT EFI System Partition（分区类型 GUID `C12A7328-F81F-11D2-BA4B-00A0C93EC93B`），避免传统裸 FAT / MBR `0xEF` 镜像在进入 macOS 桌面时弹出「此电脑不能读取你连接的磁盘」。
- **`launch-vm`（`startLockedOpenCore`）执行链路**（若请求显式传入 `fixedDisplayMode`，先在停机无挂起状态下校验 Golden Gate 身份并原子更新 `.reims-go-custom-opencore.json`）：
  1. **按需先行同步 Reims GPU 驱动**：若虚拟机尚未注入驱动或记录的 `runtime_commit` 为空/与当前激活运行时不一致，且当前运行时预编译 Reims GPU kext 就绪，先走 `repairOpenCore(..., injectGPU=true)` 修复/重建同步分支（可基于 `.reims-go-efi`、有效备份或当前镜像重建并同步更新锁定备份与 `opencore_sha256`，置 **`gpuSynced: true`**）。若虚拟机曾标记已注入其他运行时的驱动但当前运行时缺失预编译 kext，或驱动同步过程出错，将在常规备份恢复之前直接使启动失败返回。
  2. **两次常规 OpenCore 备份校验与恢复**：在调用 `reims-ctl command <name>` 生成启动参数之前先执行一次 `restoreOpenCore` 校验当前 `opencore.qcow2` 是否匹配 `opencore_sha256`（若因在 Reims-Go 主列表误点普通启动导致被 `startprep` 覆盖或删除则从 `.reims-go-custom-opencore.backup.qcow2` 恢复），并在生成 QEMU 命令后再复查一次 `restoreOpenCore`——最终返回的 `restored` 由这两次常规恢复检查是否实际执行恢复决定（驱动同步重建结果由 `gpuSynced` 表示）。
  3. **直接拉起 QEMU 并按需注入固定显示模式**：解析 `reims-ctl command <name>` 参数，**不调用 `reims-ctl start`**，在实际 VM 目录 `<vmDir>/logs/qemu.log`（及任何 `file:` 串口日志，位于实际 VM 目录而非运行时目录）轮转日志后，若 `fixedDisplayMode` 为 `true` 且当前运行时支持 `display-fixed-mode`、启动命令含 `-device reims-graphics-pci` 则注入环境变量 `REIMS_VGPU_WINDOW_FIXED_MODE=1`（否则显式清除该变量），以独立进程组直接拉起 QEMU，等待 PID 与主 QMP greeting 就绪后通过 `fixedDisplayModeApplied` 回报是否已应用。

---

## 八、从源码构建、内联面板与打包发布

### 1. 构建前置与沙箱面板硬约束

- **工具要求**：Windows x64、Go 1.26+、Node.js（修改面板资源或运行前端单测时必需）以及支持 `pluginApi ^1.2.0` 的公版 `reims-go` CLI。
- **沙箱 iframe 与 CSP 约束**：
  - Reims-Go 在不透明源 `sandbox="allow-scripts"`（**不含 `allow-forms`**）与 CSP `default-src 'self' 'unsafe-inline'` 下渲染插件面板，禁止外链 `<link>` 与 `<script src>`。每次修改 `panel/styles.css` 或 `panel/app.js` 后，必须运行 `node scripts/inline-panel.mjs` 将样式与脚本重新内联进 `panel/index.html`。
  - 严禁使用 `<button type="submit">`（或 `<form>` 内省略 `type` 的 `<button>`）依赖表单 `submit` 事件——缺少 `allow-forms` 时 Chromium/WebView2 会静默拦截提交；所有交互按钮必须显式声明 `type="button"` 并绑定 `click`。
  - `reims-go plugin doctor` 会对所有打包的 `.js`/`.mjs` 做静态扫描，严禁出现字面量 `eval(`、`new Function` 或 `<script`。
- **干净暂存白名单打包**：执行 `plugin pack` 前，仅将运行时必需文件（`plugin.json`、`LICENSE`、`README*.md`、`panel/`、`bin/reims-goldengate.exe`）复制到干净的临时目录，避免把 Go 源码、`scripts/`、`tests/` 或 `docs/` 打进 `.zip` 发布包。注意：`docs/` 不随发布 `.zip` 打包，离线解压查看包内 `README*.md` 时，请通过 [GitHub 仓库](https://github.com/reiasu2/reims-goldengate) 在线查阅 `docs/` 完整教程与手册。

### 2. 编译、校验、打包与本地安装命令

**在插件源码根目录的 Windows PowerShell 中执行**（`PATH` 已配置时直接用 `reims-go ...`；若 `reims-go` 不在 `PATH` 中，请将下方 `reims-go` 替换为 `& "C:\Path\To\Reims-Go\reims-go.exe"`；注意在 Reims-Go 安装目录内运行时也须带 `.\reims-go.exe`）：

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
$version = (Get-Content -Raw -Encoding UTF8 -LiteralPath .\plugin.json | ConvertFrom-Json).version
$package = ".\reims.goldengate-$version.zip"
reims-go plugin pack --out $package $stage
```

将打包产物安装到公版 Reims-Go（注意：从 GitHub 下载现成包时务必前往 **Releases** 下载带点号的构建包 `reims.goldengate-<version>.zip`，切勿从 **Tags** 下载 `Source code (zip)` 即 `reims-goldengate-<version>.zip`；本地联调也可使用 `reims-go plugin link .`）并批准 L3 原生执行，**在 Windows PowerShell 中执行**（`PATH` 已配置时可直接用 `reims-go ...`；若 `reims-go` 不在 `PATH` 中，切到 Reims-Go 安装目录后须使用 `.\reims-go.exe ...` 并传入 `.zip` 完整路径，或直接使用 `& "C:\Path\To\Reims-Go\reims-go.exe" ...`）：

```powershell
reims-go plugin install $package
reims-go plugin enable --approve-high-risk reims.goldengate
```

### 3. 插件市场登记示例与开源许可

- **社区市场登记模板**：[`./registry-entry.example.json`](./registry-entry.example.json) 提供了提交至 [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json` 的社区 `alpha` 频道条目示例（`"id": "reims.goldengate"`、`"repo": "reiasu2/reims-goldengate"`、`"trust": "community"`、`"channel": "alpha"`），插件市场会自动追踪仓库新的 GitHub Pre-release 归档。
- **开源许可**：本项目遵循 Apache License, Version 2.0，完整条款见 [`../LICENSE`](../LICENSE)。
