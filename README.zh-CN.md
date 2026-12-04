# Reims-Go Golden Gate (macOS 27) 插件

[English](README.md) | 简体中文

> [!WARNING]
> **实验测试版（Alpha）· 当前可用性较低，仅供尝鲜与开发者测试，暂不建议用于日常使用或生产环境。**
> - 本插件面向基于 x86-64 混合实验路线（Golden Gate `26B131` + Tahoe `25G342` 供体）的 macOS 27.2.1 预览环境，系统本身存在已知兼容性与显示瑕疵（例如「系统设置」侧边栏部分 SF Symbols 矢量图标可能缺失、部分应用/功能不稳定）。
> - 构建流程对磁盘空间（目标/工作目录各需 `≥ 120 GiB`）、供体版本与运行时版本要求严格，随时可能因上游系统或 `reims-vgpu` 运行时更新发生破坏性变更。

`reims.goldengate`（`0.1.0-alpha.1`）是面向 Windows x64（`windows-x64`）的独立社区实验性 Reims-Go L3 插件（[`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)），用于构建、导入并安全启动 x86-64 macOS 27 Golden Gate 虚拟机。插件包含原生 Windows Sidecar（`bin/reims-goldengate.exe`）与沙箱侧边栏面板（`panel/index.html`），支持锁定 OpenCore 自动备份自愈、GPT EFI 系统分区封装以及随宿主运行时自动同步 Reims GPU 驱动，可直接安装到公版 `Reims-Go`（`pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`）使用，无需等待主仓库合入额外 PR。

## 定位与实验性边界

- **固定构建版本与空间门槛**：当前 `alpha` 版本固定面向目标系统 macOS `27.2.1`（构建号 `26B131`）及 macOS 26 Tahoe 供体环境（构建号 `25G342`）。构建要求目标虚拟磁盘不小于 `80 GiB`（`minDiskSizeGiB: 80`），且目标目录与可选工作目录所在分区均至少具备 `120 GiB` 可用空间（`minFreeSpaceGiB: 120`）。
- **独立 `pluginApi ^1.2.0` 架构（零主仓 PR 依赖）**：开箱兼容公版 `Reims-Go`（`pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`）。运行时能力探测、Windows 原生文件与目录选择器（`pick-path`）、`BuildManifest` 校验、绑定 `26B131` 的 Golden Gate 补丁与资源清单（`hao-patcher`、`hao-runtime`、`OpenCore`、`Lilu`、`CryptexFixup`、`VirtualSMC`、`blacktop/ipsw`、`HfsPlus` EFI、Tahoe `InstallAssistant`、Restore IPSW 与 KDK 处理及可选 `PatcherSupportPkg` 发布清单覆盖）、隔离供体会话生命周期管理、本机回环 HTTP 资源桥、客体 SSH 组装、OpenCore 镜像生成、`.reims-go-custom-opencore.json` 与 `.reims-go-custom-opencore.backup.qcow2` 注册、OpenCore 备份自愈修复（`repair-opencore`）以及锁定虚拟机安全启动（`launch-vm`）均自包含在本仓库内。
- **不打包专有镜像与密钥**：插件包不包含任何 Apple 系统镜像、KDK 或专有密钥字面量。Restore IPSW 可由用户提供本地文件或下载至插件私有数据目录缓存；Tahoe `25G342` 供体 KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`）不会自动下载，须在本地提供。
- **运行模型说明**：插件清单仅声明最小权限 `permissions: ["ui:slot"]`，面板仅通过标准 `bridgeApi ^1.0.0`（`hello`、`events.subscribe`、`command.invoke`）通信。由于 `reims.goldengate` 含有原生 L3 Sidecar 可执行程序（`bin/reims-goldengate.exe`），启用时需在 Reims-Go 中批准社区 L3 原生执行，且 Sidecar 在操作系统层面以当前 Windows 登录账户权限运行。

## 前置条件

### 宿主机与客户端

- Windows x64（`windows-x64`）。
- 支持 `pluginApi ^1.2.0`、`uiApi ^2.1.0` 与 `bridgeApi ^1.0.0` 的公版 `Reims-Go` 客户端（无需额外主仓 PR），已配置内置 macOS 支持并激活支持 `reims-ctl create --opencore` 与 `reims-graphics-pci` 的 `reims-vgpu` 运行时（如需开启 Reims GPU 驱动注入，还需具备 `reims-vgpu-compile` 与预编译 Reims GPU kext）。
- Windows `PATH` 中包含本地 `OpenSSH` 客户端（`ssh`，供体组装阶段通过 `BatchMode` 连接）。
- 目标目录（及可选工作目录）所在磁盘至少有 `120 GiB` 可用空间，目标虚拟磁盘容量配置不小于 `80 GiB`。

### 供体虚拟机（仅「从供体构建」模式需要）

「导入已有磁盘」模式无需供体虚拟机。若要从供体虚拟机构建新镜像，请先准备一台满足以下全部条件的内置 x86-64 macOS 26 Tahoe 虚拟机（供体目标构建号 `25G342`）：

1. **处于关机状态**：状态为 `stopped`，无挂起状态（suspend），且自身未使用锁定的自定义 OpenCore 镜像。
2. **已弹出安装盘并开启网络**：已弹出安装介质，且虚拟机网络已启用。
3. **免交互 SSH 与免密 `sudo`**：客体 macOS 已开启「远程登录」（SSH），并为登录账户配置免密 `sudo`，以便插件通过宿主分配的回环端口以非交互 `BatchMode` 执行组装脚本。可在插件逐虚拟机设置中配置默认 `ssh_user`，或在每次构建时传入 `sshUser`。

### 首次构建输入准备（仅「从供体构建」模式需要）

- **Tahoe 供体 KDK（须本地提供）**：准备 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（macOS 26.7.3，构建号 `25G342`）。插件不会自动下载 KDK，须在构建时选取本地文件（CLI 下传 `kdkPath=...`），或预先放入插件数据目录的 `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`。
- **目标 Restore IPSW**：本地提供 `UniversalMac_27.2.1_26B131_Restore.ipsw`（`ipswPath=...`）、预先放入 `cache/UniversalMac_27.2.1_26B131_Restore.ipsw`，或开启在线下载 IPSW（`downloadIPSW=true`）。
- **Golden Gate 组装输入（二选一）**：
  1. **发布清单模式**：提供 `generic-26B131` 发布清单（`releaseManifestPath=...`，并配对 `releaseSigPath=...` 或显式设置 `allowUnsignedRelease=true`）及该清单引用的本地资产（如 `PatcherSupportPkg` 2.0.5 的 `Universal-Binaries.dmg`）。
  2. **源文件缓存模式（不提供发布清单）**：预先在插件数据目录的 `cache/source-inputs/` 下放入以下 4 个常规文件（其余固定版本归档会自动下载至 `cache/`）：
     - `kernel_repair_efi.tar`
     - `kernel_repair_binding.tar`
     - `intel_commpage_abi.hpp`
     - `Universal-Binaries.dmg`

## 使用方式

在 Reims-Go「插件」页面安装启用本插件并批准社区 L3 原生执行（或通过命令行执行 `reims-go plugin enable --approve-high-risk reims.goldengate`）。

### 使用提醒

1. **从插件页面或 `launch-vm` 启动锁定虚拟机**：未合入主仓通用锁定保护前，在 Reims-Go 主列表直接触发普通启动（或执行 `reims-go vm start`）会运行标准启动准备流程并覆盖自定义 OpenCore。请始终从 **Golden Gate (macOS 27)** 插件页面，或通过 `reims-go plugin run reims.goldengate launch-vm name=<vm>` 安全启动锁定虚拟机。
2. **构建期间保持插件面板打开**：公版 `Reims-Go` 会在插件无请求满 5 分钟时空闲回收 Sidecar。执行 `build` 或 `import` 期间请保持 **Golden Gate (macOS 27)** 插件面板处于打开状态，让面板每约 2.5 秒一次的 `operation-status` 轮询维持 Sidecar 活跃，防止 5 分钟空闲回收。

### 桌面侧边栏面板

启用插件后，Reims-Go 侧边栏会显示 **Golden Gate (macOS 27)** 入口。打开面板时通过 `status` 查询宿主运行时兼容性、预编译 GPU kext 就绪状态、宿主机硬件上限、停机供体列表（`donors`）、已登记的锁定 Golden Gate 虚拟机列表（`lockedVMs`）及当前活动任务（`activeOperation`）。

- **从供体构建（Build from Donor）**：
  - 选择停机的 Tahoe 供体虚拟机，可按需覆盖本次构建的 SSH 用户名。
  - 选择在线下载 IPSW，或通过 `pick-path` 选取并通过 `inspect-ipsw` 检查本地 `27.2.1`（`26B131`）Restore IPSW；选取本地 Tahoe `25G342` 供体 KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`，不会自动下载；仅当已预置在 `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` 时可留空）；并选择已签名/未签名发布清单覆盖项（含清单引用的本地资产），或预先在 `cache/source-inputs/` 放入所需的 4 个源文件。
  - 填写虚拟机名称（`1–64` 字符，默认 `macos-goldengate`，不可与供体同名）、可选目标目录（`targetDir`）与暂存工作目录（`workDir`）、目标磁盘大小（`>= 80 GiB`）、CPU 核数、内存、分辨率、GPU（`auto` 或物理显卡）、Reims GPU kext 注入开关（kext 就绪时默认开启）以及注册后立即启动开关（默认关闭）。
  - `build` 会立即返回 `operationId`（`< 100ms`）；进度通过 `operation-status` 按 `download -> prepare -> assemble -> upload -> complete` 五个阶段推进，并支持通过 `cancel` 协作取消。
- **导入已有磁盘（Import Existing Disk）**：
  - 选择已有的 Golden Gate 系统磁盘（支持 `qcow2`、`img`、`vmdk`、`raw`）。
  - 提供自定义 OpenCore 镜像（`qcow2`、`img`、`raw`，需附带配套 OVMF 目录 `ovmfDir`）或 `EFI` 目录树（`efiDir`），并可选提供源 Restore IPSW（`ipswPath`）用于版本校验。
  - 导入模式下 Reims GPU kext 注入默认关闭；开启时须同时提供 `EFI` 目录树与就绪的运行时预编译 kext。
  - 若虚拟机完成注册后自动首次启动失败（`startError`），已登记的虚拟机仍会保留，可通过 `launch-vm` 安全启动。
- **锁定虚拟机列表（Locked VMs）**：
  - 已登记的 Golden Gate 虚拟机会展示在面板的锁定虚拟机列表（显示每台虚拟机的 `backupReady` 与 `opencoreTampered` 备份及篡改状态）与结果页中。点击启动会直接调用 `launch-vm`（若 `opencore.qcow2` 曾被覆盖或删除会自动从 `.reims-go-custom-opencore.backup.qcow2` 恢复），停机状态下还可展开修复面板调用 `repair-opencore` 恢复或重建锁定备份保护。

### 命令行（CLI）

可通过以下命令调用插件命令：

```powershell
reims-go plugin run reims.goldengate <command> [key=value...]
```

所有文件路径、目录路径与虚拟机名称均以普通 `key=value` 直接传递（`ipswPath=...`、`kdkPath=...`、`diskPath=...`、`openCorePath=...`、`ovmfDir=...`、`efiDir=...`、`workDir=...`、`targetDir=...`、`releaseManifestPath=...`、`releaseSigPath=...`、`donorName=...`、`dataRoot=...`），不再使用 `@file`、`@efi`、`@work` 或 `@target` 句柄后缀；Sidecar 会自动转换 `bool` 与 `int` 字段。

`build` 与 `import` 采用异步启动并立即返回 `{ "operationId": "op-...", "status": "running", "operation": { ... } }`（`< 100ms`）。可通过 `operation-status` 查看进度、用 `cancel` 取消操作、用 `launch-vm name=<vm>` 安全启动（并自动自愈）锁定虚拟机，或用 `repair-opencore name=<vm>` 为停机的锁定虚拟机修复或建立 OpenCore 备份保护。

#### Sidecar 命令一览

| 命令 | 调用模式 | 用途与主要参数 |
| :--- | :--- | :--- |
| `status` | 同步 | 返回运行时兼容性（`supported`、`runtimeCommit`）、`prebuiltKextsReady`、`27.2.1` / `26B131` / `25G342` 目标版本信息、空间门槛、宿主机硬件摘要、停机供体 `donors`、锁定虚拟机 `lockedVMs`（含逐虚拟机的 `backupReady` 与 `opencoreTampered`）与 `activeOperation`（可选 `dataRoot`）。 |
| `pick-path` | 同步 | 打开 Windows 原生文件或目录选择框（`kind` = `file` 或 `dir`，可选 `title`、`filter`、`initialPath`），返回 `path`、`name` 与 `canceled`。 |
| `inspect-ipsw` | 同步 | 检查本地 Restore IPSW（`ipswPath`），返回 `name`、`sizeBytes`、`version`、`build`、`supported` 与 `reason`。 |
| `build` | 异步（`operationId`） | 从停机的 Tahoe 供体开始组装并注册 Golden Gate 虚拟机（`name`、`donorName`、`sshUser`、`downloadIPSW`、`ipswPath`、`kdkPath`、`releaseManifestPath`、`releaseSigPath`、`allowUnsignedRelease`、`diskSizeGiB`、`workDir`、`targetDir`、`cpus`、`memory`、`resolution`、`gpu`、`injectReimsGPU`、`start`，可选 `dataRoot`、`operationId`）。 |
| `import` | 异步（`operationId`） | 导入已有 Golden Gate 磁盘并注册虚拟机（`name`、`diskPath`、`openCorePath`、`efiDir`、`ovmfDir`、`ipswPath`、`targetDir`、`cpus`、`memory`、`resolution`、`gpu`、`injectReimsGPU`、`start`，可选 `dataRoot`、`operationId`）。 |
| `operation-status` | 同步 | 查询指定 `operationId`（省略时为当前或最近一次操作）的阶段（`download`、`prepare`、`assemble`、`upload`、`complete`）、百分比进度与 `result`，同时重置宿主 5 分钟 Sidecar 空闲计时器。 |
| `cancel` | 同步 | 请求协作取消指定 `operationId`，并回收供体会话与临时文件。 |
| `launch-vm` | 同步 | 通过内置 `startLockedOpenCore` 安全启动锁定自定义 OpenCore 的虚拟机（`name`，可选 `dataRoot`），不调用 `reims-ctl start`、不覆盖 OpenCore；若 `opencore.qcow2` 被覆盖或删除，会自动校验并从 `.reims-go-custom-opencore.backup.qcow2` 恢复（返回 `restored: true`）。 |
| `repair-opencore` | 同步 | 为停机的锁定虚拟机修复或建立锁定的 `opencore.qcow2` 镜像及 `.reims-go-custom-opencore.backup.qcow2` + `opencore_sha256` 保护（`name`，可选 `openCorePath`、`efiDir`、`injectReimsGPU`、`dataRoot`；支持 `.qcow2`、原始 `.img`/`.raw` 自动转换、`EFI` 目录重建，或直接从现有备份/已保存的 EFI 恢复）。 |

#### CLI 调用示例

检查宿主机运行时状态、停机供体与已登记的锁定虚拟机：

```powershell
reims-go plugin run reims.goldengate status
```

校验本地 macOS `27.2.1`（`26B131`）Restore IPSW 镜像：

```powershell
reims-go plugin run reims.goldengate inspect-ipsw `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

从停机的 Tahoe 供体虚拟机启动 Golden Gate 构建（立即返回 `operationId`；需先在插件数据目录预置 `cache/source-inputs/`，或传入 `releaseManifestPath=...` 与 `releaseSigPath=...`）：

```powershell
reims-go plugin run reims.goldengate build `
  name=macos-goldengate `
  donorName=tahoe-donor `
  sshUser=admin `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw `
  kdkPath=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg `
  workDir=D:\Scratch\goldengate-work `
  targetDir=D:\VMs\macos-goldengate `
  diskSizeGiB=128 `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=true `
  start=false
```

使用已有系统磁盘与 `EFI` 目录树启动导入（立即返回 `operationId`）：

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskPath=D:\Images\goldengate-system.qcow2 `
  efiDir=D:\Images\EFI `
  targetDir=D:\VMs\macos-goldengate `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=false `
  start=false
```

使用已有系统磁盘、预制 OpenCore 镜像与配套 OVMF 目录启动导入（立即返回 `operationId`）：

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskPath=D:\Images\goldengate-system.qcow2 `
  openCorePath=D:\Images\OpenCore.qcow2 `
  ovmfDir=D:\Images\ovmf `
  ipswPath=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

查询操作进度或发起取消：

```powershell
reims-go plugin run reims.goldengate operation-status operationId=op-123456
reims-go plugin run reims.goldengate cancel operationId=op-123456
```

在不覆盖自定义 OpenCore 的前提下安全启动已登记的锁定虚拟机（必要时自动从 `.reims-go-custom-opencore.backup.qcow2` 恢复）：

```powershell
reims-go plugin run reims.goldengate launch-vm name=macos-goldengate
```

为停机的锁定虚拟机修复或建立锁定 OpenCore 备份保护（从现有备份/已存 EFI 恢复，或指定自定义 OpenCore 镜像 / `EFI` 目录重建）：

```powershell
reims-go plugin run reims.goldengate repair-opencore name=macos-goldengate
reims-go plugin run reims.goldengate repair-opencore `
  name=macos-goldengate `
  efiDir=D:\Images\EFI `
  injectReimsGPU=true
```

## 权限清单与插件设置

### 清单声明权限

| 权限名 | 风险分级 | 用途说明 |
| :--- | :--- | :--- |
| `ui:slot` | 中危 | 在侧边栏挂载 **Golden Gate (macOS 27)** 面板视图，并通过 `bridgeApi ^1.0.0` 调用本插件命令。 |

`reims.goldengate` 仅声明 `ui:slot`，不依赖宿主反向 RPC 或宿主文件句柄授权。由于本插件为包含原生可执行文件（`bin/reims-goldengate.exe`）的社区 L3 插件，首次启用需在 Reims-Go 中批准 L3 执行，且 Sidecar 以当前 Windows 登录账户的系统权限运行。

### 插件设置

- `data_root`（`string`，默认 `""`，应用级）：可选覆盖 Reims-Go 便携数据目录；留空时由插件从 `dataDir` 自动向上定位。
- `ssh_user`（`string`，默认 `""`，`x-scope: "vm"`）：连接指定供体虚拟机时默认使用的客体 SSH 用户名。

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
reims-go plugin pack --out .\reims.goldengate-0.1.0-alpha.1.zip $stage
```

将打包生成的 `.zip` 归档安装到公版 Reims-Go（本地开发调试也可使用 `reims-go plugin link .`）并启用：

```powershell
reims-go plugin install .\reims.goldengate-0.1.0-alpha.1.zip
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack` 会生成 `reims.goldengate-0.1.0-alpha.1.zip` 并输出其 SHA-256 摘要，可直接通过公版 `Reims-Go`（`pluginApi ^1.2.0`）的 `plugin doctor` 与 `plugin pack` 校验。[`docs/registry-entry.example.json`](docs/registry-entry.example.json) 提供了对应 [`reims-go/plugins`](https://github.com/reims-go/plugins) `registry.json` 的社区 `alpha` 频道登记示例（`"trust": "community"`、`"repo": "reiasu2/reims-goldengate"`、`"id": "reims.goldengate"`、`"version": "0.1.0-alpha.1"`）；正式发布 GitHub Release 产物后，请将其中的 `sha256` 占位符替换为发布归档的小写 64 位 SHA-256。

## 许可证

本项目基于 Apache License, Version 2.0 开源，详见 [LICENSE](LICENSE)。
