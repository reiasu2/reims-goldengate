# Reims-Go Golden Gate (macOS 27) 插件

[English](README.md) | 简体中文

`reims.goldengate`（`0.1.0-alpha.1`）是面向 Windows x64（`windows-x64`）的 Reims-Go 社区实验性 L3 插件（[`reiasu2/reims-goldengate`](https://github.com/reiasu2/reims-goldengate)），用于构建和导入 x86-64 macOS 27 Golden Gate 虚拟机。插件包含原生 Windows Sidecar（`bin/reims-goldengate.exe`）与沙箱侧边栏面板（`panel/index.html`）。

## 定位与实验性边界

- **固定构建版本与空间门槛**：当前 `alpha` 版本固定面向目标系统 macOS `27.2.1`（构建号 `26B131`）及 macOS 26 Tahoe 供体环境（构建号 `25G342`）。构建要求目标虚拟磁盘不小于 `80 GiB`（`minDiskSizeGiB: 80`），且目标目录与可选工作目录所在分区均至少具备 `120 GiB` 可用空间（`minFreeSpaceGiB: 120`）。
- **主仓与独立插件职责边界**：`Reims-Go` 主仓仅保留通用的锁定 OpenCore 保护机制与 `pluginApi 1.3.0`（`bridgeApi 1.1.0`）宿主接口（运行时能力探测、受控隔离供体会话生命周期、OpenCore 镜像生成、原子化虚拟机导入、文件与目录句柄授权以及任务协作取消）。绑定 `26B131` 的 Golden Gate 补丁与资源清单（`hao-patcher`、`hao-runtime`、`OpenCore`、`Lilu`、`CryptexFixup`、`VirtualSMC`、`blacktop/ipsw`、`HfsPlus` EFI、Tahoe `InstallAssistant`、Restore IPSW 与 KDK 处理及可选 `PatcherSupportPkg` 发布清单覆盖）、`BuildManifest` 校验、本机回环 HTTP 资源桥与客体 SSH 组装逻辑均维护在本仓库内。
- **不打包专有镜像与密钥**：插件包不包含任何 Apple 系统镜像、KDK 或专有密钥字面量。Restore IPSW 可由用户提供本地文件或下载至插件私有数据目录缓存；Tahoe `25G342` 供体 KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`）不会自动下载，须在本地提供。
- **运行模型说明**：`reims.goldengate` 含有原生 L3 Sidecar 可执行程序，操作系统层面以当前 Windows 登录账户权限运行；宿主侧虚拟机、运行时与文件访问仍受 Reims-Go 权限表审批及逐虚拟机供体授权约束。

## 前置条件

### 宿主机与客户端

- Windows x64（`windows-x64`）。
- 支持 `pluginApi ^1.3.0` 与 `bridgeApi ^1.1.0` 的 `Reims-Go` 客户端，已启用内置 macOS 支持并激活兼容 Golden Gate 的运行时（支持 `reims-ctl` `--opencore` 参数、具备 `reims-vgpu-compile` 与 `reims-graphics-pci`；如需注入 Reims GPU 驱动还需包含预编译 GPU kext）。
- Windows `PATH` 中包含本地 `OpenSSH` 客户端（`ssh`，供体组装阶段通过 `BatchMode` 连接）。
- 目标目录（及可选工作目录）所在磁盘至少有 `120 GiB` 可用空间，目标虚拟磁盘容量配置不小于 `80 GiB`。

### 供体虚拟机（仅「从供体构建」模式需要）

「导入已有磁盘」模式无需供体虚拟机。若要从供体虚拟机构建新镜像，请先准备一台满足以下全部条件的内置 x86-64 macOS 26 Tahoe 虚拟机（供体目标构建号 `25G342`）：

1. **处于关机状态**：状态为 `stopped`，无挂起状态（suspend），且自身未使用锁定的自定义 OpenCore 镜像。
2. **已弹出安装盘并开启网络**：已弹出安装介质，且虚拟机网络已启用。
3. **免交互 SSH 与免密 `sudo`**：客体 macOS 已开启「远程登录」（SSH），并为登录账户配置免密 `sudo`，以便插件通过宿主分配的回环端口以非交互 `BatchMode` 执行组装脚本。
4. **开启逐虚拟机供体授权**：在 Reims-Go 的 `reims.goldengate` 逐虚拟机设置中为该虚拟机开启供体授权（`allow_ai_access`，默认关闭），并可按需填写默认 `ssh_user`。

### 首次构建输入准备（仅「从供体构建」模式需要）

- **Tahoe 供体 KDK（须本地提供）**：准备 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（macOS 26.7.3，构建号 `25G342`）。插件不会自动下载 KDK，须在构建时选取本地文件（CLI 下传 `kdkId@file=...`），或预先放入插件数据目录的 `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`。
- **目标 Restore IPSW**：本地提供 `UniversalMac_27.2.1_26B131_Restore.ipsw`（`ipswId@file=...`）、预先放入 `cache/UniversalMac_27.2.1_26B131_Restore.ipsw`，或开启在线下载 IPSW（`downloadIPSW=true`）。
- **Golden Gate 组装输入（二选一）**：
  1. **发布清单模式**：提供 `generic-26B131` 发布清单（`releaseManifestId@file=...`，并配对 `releaseSigId@file=...` 或显式设置 `allowUnsignedRelease=true`）及该清单引用的本地资产（如 `PatcherSupportPkg` 2.0.5 的 `Universal-Binaries.dmg`）。
  2. **源文件缓存模式（不提供发布清单）**：预先在插件数据目录的 `cache/source-inputs/` 下放入以下 4 个常规文件（其余固定版本归档会自动下载至 `cache/`）：
     - `kernel_repair_efi.tar`
     - `kernel_repair_binding.tar`
     - `intel_commpage_abi.hpp`
     - `Universal-Binaries.dmg`

## 使用方式

先在 Reims-Go「插件」页面启用本插件并批准高危权限 `vm:control`（或通过命令行执行 `reims-go plugin enable --approve-high-risk reims.goldengate`）。

### 桌面侧边栏面板

启用插件后，Reims-Go 侧边栏会显示 **Golden Gate (macOS 27)** 入口。打开面板时会自动查询宿主运行时兼容性、预编译 GPU kext 就绪状态、宿主机硬件上限与已授权的停机供体列表。

- **从供体构建（Build from Donor）**：
  - 选择已授权的停机供体虚拟机，可按需覆盖本次构建的 SSH 用户名。
  - 选择在线下载 IPSW，或选取本地 `27.2.1`（`26B131`）Restore IPSW 并点击检查；选取本地 Tahoe `25G342` 供体 KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`，不会自动下载；仅当已预置在 `cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg` 时可留空）；并选择已签名/未签名发布清单覆盖项（含清单引用的本地资产），或预先在 `cache/source-inputs/` 放入所需的 4 个源文件。
  - 填写虚拟机名称（`1–64` 字符，默认 `macos-goldengate`，不可与供体同名）、可选目标目录与暂存工作目录、目标磁盘大小（`>= 80 GiB`）、CPU 核数、内存、分辨率、GPU（`auto` 或物理显卡）、Reims GPU kext 注入开关（kext 就绪时默认开启）以及注册后立即启动开关（默认关闭）。
  - 构建进度按 `download -> prepare -> assemble -> upload -> complete` 五个阶段推进，支持协作取消；关闭面板后重新进入会自动恢复当前活动任务的进度视图。
- **导入已有磁盘（Import Existing Disk）**：
  - 选择已有的 Golden Gate 系统磁盘（支持 `qcow2`、`img`、`vmdk`、`raw`）。
  - 提供自定义 OpenCore 镜像（`qcow2`、`img`、`raw`，需附带成对 OVMF 文件）或 `EFI` 目录树，并可选提供源 Restore IPSW 用于版本校验。
  - 导入模式下 Reims GPU kext 注入默认关闭；开启时须同时提供 `EFI` 目录树与就绪的运行时预编译 kext。
  - 若虚拟机完成注册后自动首次启动失败（`startError`），已登记的虚拟机仍会保留，可在结果页点击重试启动。

### 无窗口命令行（CLI）

无需打开桌面界面，可通过以下命令直接调用插件功能：

```powershell
reims-go plugin run reims.goldengate <command> [key=value | key@file=path | key@efi=path | key@work=path | key@target=path]...
```

路径句柄后缀会为单次 CLI 调用签发限定用途的文件或目录授权令牌（需具备 `fs:pick` 权限），并将去掉后缀后的 `<key>` 与句柄 ID 传入插件命令：

| 后缀写法 | 句柄类型 | 常用参数名 |
| :--- | :--- | :--- |
| `<key>@file=<path>` | 只读文件句柄 | `ipswId`、`kdkId`、`diskId`、`openCoreId`、`releaseManifestId`、`releaseSigId` |
| `<key>@efi=<path>` | 目录句柄（`purpose: "efi"`） | `efiDirId`、`ovmfDirId` |
| `<key>@work=<path>` | 目录句柄（`purpose: "work"`） | `workDirId` |
| `<key>@target=<path>` | 目录句柄（`purpose: "target"`） | `targetDirId` |

普通 `key=value` 参数按字符串传递；`build` 与 `import` 命令边界会自动转换 `bool`、`int` 字段，并将 `donorName=<vm>` 转换为 `donorRef`（`{"driver_id": "macos", "name": "<vm>"}`）。

#### 命令一览

| 命令 | 长耗时 | 用途与主要参数 |
| :--- | :--- | :--- |
| `status` | 否 | 返回运行时兼容性、`27.2.1` / `26B131` / `25G342` 目标版本信息、空间门槛、宿主机硬件摘要、已授权停机供体列表与 `activeOperation`。 |
| `inspect-ipsw` | 否 | 检查本地 Restore IPSW（`ipswId@file=<path>`），返回版本、构建号、大小与支持结论。 |
| `build` | 是 | 通过已授权供体组装并注册 Golden Gate 虚拟机（`name`、`donorName`、`sshUser`、`downloadIPSW`、`ipswId@file`、`kdkId@file`、`releaseManifestId@file`、`releaseSigId@file`、`allowUnsignedRelease`、`diskSizeGiB`、`workDirId@work`、`targetDirId@target`、`cpus`、`memory`、`resolution`、`gpu`、`injectReimsGPU`、`start`、可选 `operationId`）。 |
| `import` | 是 | 导入已有 Golden Gate 磁盘并注册虚拟机（`name`、`diskId@file`、`openCoreId@file`、`efiDirId@efi`、`ovmfDirId@efi`、`ipswId@file`、`targetDirId@target`、`cpus`、`memory`、`resolution`、`gpu`、`injectReimsGPU`、`start`、可选 `operationId`）。 |
| `operation-status` | 否 | 查询指定 `operationId`（省略时为当前或最近一次操作）的阶段（`download`、`prepare`、`assemble`、`upload`、`complete`）、百分比进度与结果。 |
| `cancel` | 否 | 请求协作取消指定 `operationId` 并回收供体会话与临时文件。 |
| `retry-start` | 否 | 按规范 `ref`（`{"driver_id": "macos", "name": "<vm>"}`）再次启动已登记虚拟机（供面板结果页调用；CLI 下可直接运行 `reims-go vm start <name>`）。 |

#### CLI 调用示例

检查宿主机运行时状态与可用供体虚拟机：

```powershell
reims-go plugin run reims.goldengate status
```

校验本地 macOS `27.2.1`（`26B131`）Restore IPSW 镜像：

```powershell
reims-go plugin run reims.goldengate inspect-ipsw `
  ipswId@file=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

从已授权停机的 Tahoe 供体虚拟机构建 Golden Gate 虚拟机（需先在插件数据目录预置 `cache/source-inputs/`，或额外传入 `releaseManifestId@file=...` 与 `releaseSigId@file=...`）：

```powershell
reims-go plugin run reims.goldengate build `
  name=macos-goldengate `
  donorName=tahoe-donor `
  sshUser=admin `
  ipswId@file=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw `
  kdkId@file=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg `
  workDirId@work=D:\Scratch\goldengate-work `
  targetDirId@target=D:\VMs\macos-goldengate `
  diskSizeGiB=128 `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=true `
  start=false
```

使用已有系统磁盘与 `EFI` 目录树导入 Golden Gate 虚拟机：

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskId@file=D:\Images\goldengate-system.qcow2 `
  efiDirId@efi=D:\Images\EFI `
  targetDirId@target=D:\VMs\macos-goldengate `
  cpus=4 `
  memory=8G `
  resolution=1920x1080 `
  gpu=auto `
  injectReimsGPU=false `
  start=false
```

使用已有系统磁盘、预制 OpenCore 镜像与配套 OVMF 目录导入：

```powershell
reims-go plugin run reims.goldengate import `
  name=macos-goldengate `
  diskId@file=D:\Images\goldengate-system.qcow2 `
  openCoreId@file=D:\Images\OpenCore.qcow2 `
  ovmfDirId@efi=D:\Images\ovmf `
  ipswId@file=D:\Downloads\UniversalMac_27.2.1_26B131_Restore.ipsw
```

在另一终端查询当前操作进度或发起取消：

```powershell
reims-go plugin run reims.goldengate operation-status
reims-go plugin run reims.goldengate cancel operationId=op-123456
```

## 权限清单与逐虚拟机设置

### 清单声明权限

| 权限名 | 风险分级 | 用途说明 |
| :--- | :--- | :--- |
| `ui:slot` | 中危 | 在侧边栏挂载 **Golden Gate (macOS 27)** 面板视图，并允许沙箱面板调用本插件命令。 |
| `fs:pick` | 中危 | 调用原生文件与目录选择器（`file.pick` 及 `efi`、`work`、`target` 用途的 `file.pickDirectory`），并在当次操作中为 Sidecar 解析用户所选输入文件。 |
| `vm:read` | 低危 | 读取宿主机 macOS 运行时能力、硬件摘要、供体会话状态及已授权供体候选列表。 |
| `vm:control` | 高危 | 启停隔离供体会话、生成 OpenCore 镜像、原子导入并登记 Golden Gate 虚拟机以及启动新建虚拟机；首次启用需用户显式批准。 |
| `task:progress` | 低危 | 向宿主底部任务栏同步多阶段构建/导入进度并绑定协作取消。 |

### 逐虚拟机设置（`x-scope: "vm"`）

- `allow_ai_access`（`boolean`，默认 `false`）：显式授权某台已停机的 macOS 26 Tahoe 虚拟机作为 `reims.goldengate` 的隔离供体会话来源，仅允许用户在 Reims-Go 设置中手动开启或随时撤销。
- `ssh_user`（`string`，默认 `""`）：连接该供体虚拟机时默认使用的客体 SSH 用户名。

## 锁定 OpenCore 保护

由 `reims.goldengate` 构建或导入的虚拟机在注册时会写入 `.reims-go-custom-opencore.json`（`locked_opencore: true`）。锁定生效期间，Reims-Go 会跳过 `startprep` 自动重生成 OpenCore，拦截常规 OpenCore 镜像更新，并限制会改写引导镜像的图形模式变更，避免覆盖经过 Golden Gate 补丁处理的引导镜像。

如果确认需要解除锁定并恢复标准 Reims-Go OpenCore 管理流程，请先关闭该虚拟机，再显式执行：

```powershell
reims-go vm unlock-opencore <name> --yes
```

解除锁定后，后续 OpenCore 更新或启动前准备可能覆盖自定义引导镜像，导致 macOS 27 Golden Gate 无法正常引导。

## 本地构建与打包

从源码构建需在 Windows x64 环境下安装 Go 1.26 及以上版本，并准备支持 `pluginApi 1.3.0` 与 `bridgeApi 1.1.0` 的 `reims-go` CLI。

在仓库根目录执行单元测试、编译 Sidecar、运行静态安全体检并打包 `.zip` 归档：

```powershell
$env:CGO_ENABLED = "0"
go test ./...
go build -o bin/reims-goldengate.exe ./cmd/reims-goldengate
reims-go plugin doctor .
reims-go plugin pack .
```

本地开发调试时，可将工作目录直接链接到 Reims-Go 并启用：

```powershell
reims-go plugin link .
reims-go plugin enable --approve-high-risk reims.goldengate
```

`reims-go plugin pack .` 默认生成 `reims.goldengate-0.1.0-alpha.1.zip` 并输出其 SHA-256 摘要。打包发布（`plugin doctor`、`plugin pack` 及 GitHub Actions 发布工作流）与 [`reims-go/plugins`](https://github.com/reims-go/plugins) 市场上架均要求校验所用的上游 `Reims-Go` 宿主已合入 `pluginApi 1.3.0` 与 `bridgeApi 1.1.0`。[`docs/registry-entry.example.json`](docs/registry-entry.example.json) 提供了对应 `registry.json` 的社区 `alpha` 频道登记示例（`"trust": "community"`、`"repo": "reiasu2/reims-goldengate"`）；正式发布 GitHub Release 产物后，请将其中的 `sha256` 占位符替换为发布归档的小写 64 位 SHA-256。

## 许可证

本项目基于 Apache License, Version 2.0 开源，详见 [LICENSE](LICENSE)。
