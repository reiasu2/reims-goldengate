<p align="center">
  <a href="../README.zh-CN.md">← 返回首页</a> · <a href="./guide.md">English</a> · <strong>简体中文</strong> · <a href="./troubleshooting.zh-CN.md">性能与排障</a> · <a href="./reference.zh-CN.md">技术手册</a>
</p>

# Golden Gate (macOS 27) 新手教程

本教程介绍如何用 **Golden Gate 0.1.0-alpha.10** 在 Windows 上构建或导入 macOS 27 虚拟机。默认版本是 **27.2.1（`26B131`）**，也可以选用实验性的 **27.3（`26C62`）**。

> [!NOTE]
> **如果你手里已经有现成的 macOS 27 磁盘镜像和引导文件**：不需要准备 Tahoe 供体，也不需要下载 KDK，完成[第一步](#第一步安装并启用插件)后直接跳到文末[附录：导入已有磁盘](#附录已经有现成-macos-27-磁盘和-efi走导入已有磁盘)即可。

---

## 开始前 1 分钟检查（电脑要求与预期）

### 1. 软硬件基线

- **Windows 宿主机**：64 位 Windows 10 或 11，支持 Vulkan 的独立显卡（推荐 NVIDIA RTX），已安装公版 **Reims-Go**（兼容 `pluginApi ^1.2.0`、`uiApi ^2.1.0`、`bridgeApi ^1.0.0`）并就绪支持 macOS 与预编译 GPU 驱动的 `reims-vgpu` 运行时。
- **内存建议**：分配给虚拟机的内存建议控制在 Windows **当前可用物理内存**的一半左右（面板会自动按可用内存给出保守建议值），避免宿主机内存吃紧卡顿。
- **供体虚拟机**（仅「从供体构建」需要）：一台已在 Reims-Go 中装好的 x86-64 **macOS 26 Tahoe（`26.7.3`，构建号 `25G342`）** 虚拟机。
- **Windows 命令行工具**：本机具备 `ssh`（Windows 10/11 默认自带）和 `git`。

**在 Windows PowerShell 中执行**，检查 `ssh` 和 `git` 是否可用：

```powershell
ssh -V; git --version
```

看到 `OpenSSH_for_Windows_...` 和 `git version ...` 两行输出即通过（若提示找不到 `git`，请先安装 [Git for Windows](https://git-scm.com/download/win) 后重新打开 PowerShell）。

### 2. 磁盘空间、下载量与耗时速查

- **面板默认 vs CLI 默认**：侧边栏面板默认新建 **`128 GiB`** 虚拟磁盘（推荐 `128 GiB` 或 `256 GiB`，最小支持 `80 GiB`）；终端直连 CLI 不传 `diskSizeGiB` 时默认 **`80 GiB`**。
- **供体原盘无需扩容**：你现有的 Tahoe 供体虚拟机（哪怕 128 GiB 盘只剩约 50 GiB）**完全不需要扩容**——构建期间的临时稀疏工作盘全部建在 Windows 宿主机的 **临时工作目录**（留空默认在插件数据目录 `<pluginDataDir>`）里，装完自动销毁。

请对照下表确认 **Windows 宿主机** 对应硬盘分区的剩余可用空间：

| 目标磁盘大小 (`diskSizeGiB`) | 临时工作目录与目标目录**分盘放**（工作盘 / 目标盘） | 临时工作目录与目标目录**放同一块盘**（同卷零复制接管） |
| :--- | :--- | :--- |
| `80 GiB`（最小 / CLI 默认） | `152 GiB` / `120 GiB` | `152 GiB` |
| `100 GiB` | `172 GiB` / `120 GiB` | `172 GiB` |
| **`128 GiB`（面板默认 · 推荐）** | **`200 GiB` / `136 GiB`** | **`200 GiB`** |

- **缓存叠加与回退说明**：上述同盘门槛基于对插件自产 `qcow2` 系统盘的同卷零复制原子接管（`max(diskSizeGiB + 72, diskSizeGiB + 8, 120) GiB`）。若插件缓存目录（`<pluginDataDir>/cache/`）也在同一分区且首次尚未下载，还需另加未下载缓存体积（开启自动下载时，27.2.1 约需 `41.79 GiB`，27.3 约需 `42.14 GiB`，另计小型归档和 Git 拉取；独立缓存分区单独计算）；若走「导入已有磁盘」（始终复制以保留源文件）或因同卷接管条件不符回退为复制，目标盘仍需额外预留实际磁盘文件复制空间。
- **首次下载、耗时与空间回收（三组数字别混）**：
  - **下载量**。首次下载主要素材约需 45 GB。自备外部本地 IPSW 时，插件会原地校验，其他素材约需 19 GB。两版都要另备 Tahoe `25G342` KDK（约 1.10 GiB）。
  - **构建用时**。使用预热下载缓存、本地 IPSW 和 KDK，27.3 实测用时 1 小时 19 分 18 秒。27.2.1 在下载完成后的一次冷构建用时约 2 小时 11 分钟。空缓存预检时 Git 拉取曾中断，首次下载可能需要额外时间和重试。
  - **清理缓存**。确认新虚拟机可用后，可在「缓存与临时文件」查看实际可清理的容量。

> [!TIP]
> **挂机前先关掉电脑自动睡眠**：打开 Windows「设置 → 系统 → 电源和电池 → 屏幕和睡眠」，把自动进入睡眠临时改为**从不**，防止挂机 1～2 小时中途电脑休眠断网。

---

## 第一步：安装并启用插件

如果想试用 27.3，请确认插件版本为 `0.1.0-alpha.10`。若「插件 → 市场」或 `alpha` 频道仍提供旧版本，可直接使用下方的预览版 ZIP。

- **方式 A（通用推荐 · 从 GitHub Releases 本地导入 `.zip`）**：
  1. 在 [GitHub 预览版](https://github.com/reiasu2/reims-goldengate/releases/tag/v0.1.0-alpha.10) 的 **Assets** 下下载 **`reims.goldengate-0.1.0-alpha.10.zip`**，保留 ZIP 原样。
  2. 打开 Reims-Go 左侧「插件 → 已安装」，点击右上角 **导入插件**，选中刚下载的 `.zip` 包并点击 **确认导入安装**。
  3. 点击 **启用**，在权限确认弹窗中勾选批准 **L3 原生可执行程序**执行并点击 **确认启用**。

> [!IMPORTANT]
> **务必从 Releases 下载带点号的构建包，切勿从 Tags 下载源码包**：请认准 GitHub **Releases** 页面 Assets 下的 **`reims.goldengate-<version>.zip`**（带点号）；**不要**从 **Tags** 页面下载 `Source code (zip)`（文件名形如 `reims-goldengate-<version>.zip` 带连字符，不含编译好的 sidecar 且多套一层目录，会被 Reims-Go 预安装安全检查以 `Cannot read plugin.json manifest` 拦截）。
- **方式 B（可选 · 终端命令行从 `alpha` 频道安装并启用）**：
  在 **Windows PowerShell** 中切到 Reims-Go 安装目录后依次执行两条命令（若 `reims-go` 已配置进系统 `PATH` 可直接用 `reims-go ...`，也可在任意目录用 `& "完整路径\reims-go.exe" ...`）：
  ```powershell
  .\reims-go.exe plugin install --alpha reims.goldengate
  .\reims-go.exe plugin enable --approve-high-risk reims.goldengate
  ```

**怎么算成功**：Reims-Go 窗口左侧边栏出现 **Golden Gate (macOS 27)** 入口；点进去顶部状态栏的「运行时」与「GPU 驱动」显示**已就绪**。

---

## 第二步：准备 macOS 26 Tahoe（`25G342`）供体虚拟机

放心借用你现有的 Tahoe 虚拟机：构建只在一次性只读隔离快照中进行，**不需要给供体扩容磁盘，也不会改动你的原系统盘、原引导或 SIP 设置**。

### 2.1 确认供体系统版本为 `25G342`

启动你的 macOS 26 Tahoe 虚拟机，进入桌面后打开 **终端（Terminal）**。

**在 macOS 供体终端中执行**：

```sh
uname -m && sw_vers
```

确认输出包含 `x86_64`、`ProductVersion: 26.7.3` 以及 **`BuildVersion: 25G342`**（构建号必须精确为 `25G342`）。

### 2.2 安装 Xcode Command Line Tools（不用装 Python）

**在 macOS 供体终端中执行**：

```sh
xcode-select --install
```

在弹出的安装提示窗点击「安装」并等待完成（若提示 `command line tools are already installed` 说明已经装好）。

> [!NOTE]
> **不需要自己安装 Python 或 Homebrew**：构建时插件会自动获取并在临时盘运行固定独立版 `CPython 3.14.10`，完全不依赖供体里的 Python。

### 2.3 复制粘贴配好 SSH 免密登录与免密 `sudo`

按顺序做完下面 4 小步，避免复制命令覆盖剪贴板里的公钥，全程不用手敲复杂配置：

1. **在 macOS 供体开启远程登录**：打开 macOS「系统设置 → 通用 → 共享」，把 **远程登录**（Remote Login）开关打开。
2. **先在 macOS 终端启动等待接收公钥与免密 `sudo` 的单行命令**：打开虚拟机里的 macOS 终端，粘贴运行下方**严格单行**命令。<br>
   **在 macOS 供体终端中执行**（运行后终端会停在 `Paste Windows SSH public key, then press Enter:` 等待粘贴公钥，不会吞掉后续行，先保持停住）：
   ```sh
   mkdir -p ~/.ssh && printf 'Paste Windows SSH public key, then press Enter: ' && IFS= read -r k && [ -n "$k" ] && printf '%s\n' "$k" >> ~/.ssh/authorized_keys && chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys && echo "$USER ALL=(ALL) NOPASSWD: ALL" | sudo tee /etc/sudoers.d/goldengate >/dev/null && sudo chmod 440 /etc/sudoers.d/goldengate
   ```
3. **在 Windows 生成并复制公钥，再切回 macOS 粘贴回车**：回到 Windows 打开 PowerShell（兼容 Windows PowerShell 5.1 与 PowerShell 7）。<br>
   **在 Windows PowerShell 中执行**（若尚无 `id_ed25519` 会启动生成——**出现 `passphrase` 口令提示时直接按两次回车留空，不要设口令**；随后公钥已装入剪贴板，切回等待中的 macOS 终端按 `Command+V` 粘贴并回车，再按提示输一次 macOS 登录密码即可，输密码不显示字符属正常现象）：
   ```powershell
   if (!(Test-Path "$HOME\.ssh\id_ed25519.pub")) { ssh-keygen -t ed25519 -f "$HOME\.ssh\id_ed25519" }
   Get-Content "$HOME\.ssh\id_ed25519.pub" | Set-Clipboard
   ```
   *（备选：若未开启 Reims-Go 共享剪贴板，可在 PowerShell 再跑 `Get-Content "$HOME\.ssh\id_ed25519.pub"` 打印出该行 `ssh-ed25519 ...` 公钥，手动复制/输入进等待中的 macOS 终端提示处并回车。若原有 `id_ed25519` 设过口令或想换用其他密钥，请生成免口令新密钥、把对应 `.pub` 公钥贴入该等待提示处，并在第四步 **本机 SSH 私钥路径（可选）** 填配对私钥。）*
4. **一条命令跑完供体自检并记下用户名**：<br>
   **在 macOS 供体终端中执行**：
   ```sh
   whoami && sudo -k && sudo -n true && xcode-select -p && xcrun --find clang && xcrun --find clang++ && xcrun --find ld && xcrun --find llvm-objdump && xcrun --sdk macosx --show-sdk-path && command -v codesign && git --version
   ```
   **怎么算成功与必看提醒**：
   - **记下第一行输出的 macOS 短用户名**，第四步填面板时会用到。
   - `sudo -k` 会先清掉密码缓存，随后全程**不提示输密码**并连续打印编译工具路径、SDK 路径与 `git version ...` 无报错退出，确保免密 `sudo` 真正生效。
   - 该命令验证当前账号免密 `sudo` 与工具链，不代表 SSH 公钥登录已通（确认刚粘贴的公钥已写入 `~/.ssh/authorized_keys` 即可；如想实测 SSH 登录可另建非交互 `ssh -o BatchMode=yes` 会话）。

### 2.4 弹出安装盘并正常关机（切勿点挂起！）

- 如果供体桌面上还挂着 macOS 安装盘图标，先右键「推出」它，并确认虚拟机网络保持开启。
- 点击 macOS 左上角苹果菜单 → **关机…**，等虚拟机彻底变为**已停机**状态。**千万不要点「挂起」**——处于运行中或挂起状态的虚拟机不会出现在供体选择列表里。

---

## 第三步：下载唯一需要手动拿的文件 —— Tahoe `25G342` KDK

受 Apple 登录限制，插件不会自动下载 KDK，只需你手动下载这 1 个文件：

1. 用浏览器打开 [developer.apple.com/download/all/?q=25G342](https://developer.apple.com/download/all/?q=25G342)（或直接点击面板 KDK 获取教程右上角的 **打开 Apple 下载页 ↗** 按钮），登录你的 Apple 账号（**普通免费 Apple 账号登录即可，不需要付费开发者会员**）。
2. 搜索 `Kernel Debug Kit 26.7.3`，核对构建号为 **`25G342`**，点击下载 **`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`**（约 **`1.10 GiB`**）。
3. 下载后放在任意好找的本地文件夹（例如 `D:\Downloads`）即可，不用解压。

面板可以从 Apple 自动下载所选版本的固件。若使用本地文件，27.2.1 对应 `UniversalMac_27.2.1_26B131_Restore.ipsw`，27.3 对应 `UniversalMac_27.3_26C62_Restore.ipsw`。只需准备目标系统的那一份。

---

## 第四步：选择系统版本并开始构建

打开 Reims-Go 左侧边栏的 **Golden Gate (macOS 27)**，停留在默认的 **从供体构建** 选项卡（如果刚把供体关机，先点一下右上角 **刷新状态**）。

### 1. 选择版本并指定输入文件

1. **构建系统版本**。默认选择 27.2.1。若要构建 27.3，请选 `26C62`，使用内置配方，保留自定义发布清单为空。
2. **供体虚拟机**：在下拉框选中刚才正常关机的 Tahoe `25G342` 虚拟机。
3. **SSH 用户名（可选覆盖）**：若下方小字已提示默认用户名且与你一致可留空；否则填入第 2.3 步自检第一行 `whoami` 输出的 macOS 短用户名。如使用自定义免口令私钥，可在 **本机 SSH 私钥路径（可选）** 点 **浏览** 选中配对私钥，默认 `id_ed25519` 留空即可。
4. **本地 Tahoe KDK**：点击 **浏览**，选中第三步下载好的 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（若此前已放入插件缓存目录且提示检测到缓存 KDK，留空即可直接复用）。
5. **选择 IPSW 来源**。开启「自动下载 macOS 27 IPSW」，或保持默认关闭，在「本地 IPSW 固件」选择与版本匹配的文件。点击「检查 IPSW」核对构建号。

### 2. 其余选项保持默认即可

- **目标磁盘大小**：默认 `128` GiB（C/D 盘空间紧可改 `80` 或 `100` GiB；若默认盘不够放临时文件，可在 **临时工作目录** 点 **浏览** 改到空间充足的其他大盘）。
- **磁盘控制器**：保持默认 **`NVMe（推荐，兼容性与性能均衡）`**。
- **显示分辨率**：保持默认 **`1920 × 1080（推荐默认 · Full HD）`**，低配电脑推荐选 **`1440 × 900（低负载流畅推荐）`**（不建议选 2K/4K；高分屏或常拉大窗口的用户可顺手勾选 **锁定客体渲染分辨率（防 4K/HiDPI 放大卡顿）**，**启用诊断串口日志** 保持默认关闭即安静模式）。
- **图形适配器** 与 **注入 Reims GPU 驱动（kext）**：保持默认（`自动选择最佳 GPU`；预编译 GPU 驱动就绪时，面板 **从供体构建** 默认勾选注入，而 **导入已有磁盘** 与终端直连 CLI 省略参数时默认关闭）。
- **注册完成后立即启动**：建议保持默认**关闭**，建好后再手动点「锁定启动」。
- **高级选项（自定义 Release Manifest）**：仅供开发者调试使用，**普通用户不用点开，保持留空即可**。

### 3. 点击 `开始构建 macOS 27` 后会发生什么

点击底部主按钮 **开始构建 macOS 27**，进度卡片会依次跑完 4 个阶段：

| 面板阶段 | 进度区间 | 这时候后台在干什么 |
| :--- | :--- | :--- |
| **下载** | `0% – 20%` | 检查磁盘剩余空间，核验本地 KDK，自动下载或断点续传 IPSW、Tahoe 安装包、PSP 与独立 Python 并校验 SHA-256。 |
| **准备** | `25% – 50%` | 在只读供体快照中挂载临时盘，校验辅助工具和所选版本的修补材料。27.3 还会从该版本 IPSW 重建并核验 HAO 运行时所需组件。 |
| **构建** | `50% – 75%` | **最核心也最久的阶段**：给目标盘分区建 APFS 卷组、写入 macOS 27 系统文件、配置 firmlink、链接内核集合、密封 Cryptex、打快照并完成最终签名绑定。 |
| **导入** | `75% – 95%` | 传回并校验引导 EFI，关闭临时供体并清理临时工作盘，保存修补缓存，将虚拟机注册进 Reims-Go 并建立锁定引导备份（随后到达 `100%` **完成**）。 |

> [!IMPORTANT]
> **构建期间请保持 Reims-Go 窗口和 `Golden Gate (macOS 27)` 面板处于打开状态**，不要关闭客户端或切走侧边栏页面，以免宿主在后台空闲回收插件进程。若遇到异常报错，可点面板上的 **复制诊断摘要**（或展开 **查看技术详情**）并对照[性能与排障](./troubleshooting.zh-CN.md)处理。

<details>
<summary>想关掉界面窗口在后台终端挂机？点此查看前台直连命令</summary>

下方示例构建 27.3。需要 27.2.1 时改用 `targetBuild=26B131`。

不想一直开着 Reims-Go 面板窗口时，可直接运行插件可执行文件。**在 Windows PowerShell 中执行**（请将 `$root`、供体名 `Tahoe`、用户名 `admin` 与 KDK 路径替换为你的实际值；直连 CLI 省略参数时默认关闭 GPU 注入，下方传 `injectReimsGPU=true` 需宿主运行时预编译 GPU 驱动已就绪）：

```powershell
$root = 'D:\Data\reims-go'
$dir = Join-Path $root 'plugins\data\reims.goldengate'
$gg = Join-Path $root 'plugins\pkgs\reims.goldengate\0.1.0-alpha.10\bin\reims-goldengate.exe'

& $gg --data-dir $dir build targetBuild=26C62 name=macos-goldengate donorName=Tahoe sshUser=admin `
  downloadIPSW=true 'kdkPath=D:\Downloads\Kernel_Debug_Kit_26.7.3_build_25G342.dmg' `
  diskSizeGiB=128 diskController=nvme resolution=1920x1080 injectReimsGPU=true
```

</details>

---

## 第五步：正确启动 macOS 27，并做首启防卡顿设置

### 5.1 务必从面板点 `锁定启动` 开机（自动引导与启动菜单切换）

构建完成后，找到面板中的 **已安装的锁定自定义 OpenCore 虚拟机** 卡片，点击对应虚拟机右侧的 **锁定启动**（点击 **锁定启动** 时，若检测到驱动需更新会**先自动同步 Reims GPU 驱动**，随后再做常规引导备份校验/恢复）。

- **默认自动跳过菜单直进 macOS（`0.1.0-alpha.8` 起）**：自 `0.1.0-alpha.8` 起，新构建的 GoldenGate macOS 27 虚拟机默认自动跳过 OpenCore 启动菜单（`ShowPicker=false`, `Timeout=3`）直接进入 macOS，无需每次开机手动输入 `1`。
- **已有旧虚拟机一键切换（无需重装）**：若你使用早期版本（如 `alpha.6`）构建的旧虚拟机仍会停在启动菜单，正常关机后即可在 **已安装的锁定自定义 OpenCore 虚拟机** 卡片一键切换「**OpenCore 启动菜单**」，或通过 CLI `set-vm-boot-menu name=<VM> showBootMenu=false|true` 切换。
- **如何进入 `Recovery 26.7.3`**：可在开机早期按 `Esc` / `0` 呼出菜单（或在停机后开启「**显示 OpenCore 启动菜单**」，`showBootMenu=true`，15 秒倒计时），在菜单中选择 `Recovery 26.7.3`；若菜单中未显示 Recovery（部分导入或旧 EFI 启用了 `HideAuxiliary=true`），在菜单内按 `Space`（空格）显示辅助项。**切勿**对 GoldenGate 虚拟机使用普通虚拟机的 `update-opencore`，以免覆盖 macOS 27 专用的引导绑定。

> [!WARNING]
> **千万不要在 Reims-Go 主虚拟机列表直接点普通「启动」！**<br>
> 主列表的常规启动会重建标准引导并覆盖 macOS 27 专用的自定义 OpenCore。万一不小心点错了也别慌：把虚拟机停机后回到本面板，直接点 **锁定启动**（按「先同步需更新的 Reims GPU 驱动 → 再校验/恢复引导备份」自动恢复）；或点 **修复引导** 手动处理——只要虚拟机已有锁定备份文件或已保存 `.reims-go-efi`（或勾选 **注入当前运行时 Reims GPU 驱动** 且预编译 GPU 驱动已就绪），面板就允许留空点击 **应用修复**，但来源是否完好可读、能否真正恢复要到提交后由后端校验；若状态显示 **未建备份**，或已有备份损坏/缺少可读重建源导致留空修复报错，请直接显式选择新的 **OpenCore 引导镜像** 或 **包含 `EFI` 子目录的上一级目录**（目录约定同文末附录）后再点 **应用修复**。

### 5.2 首次进桌面的 3 个防卡顿设置

1. **先静置 3～5 分钟**：第一次走完设置助理进桌面时，macOS 会在后台跑 Spotlight 索引与「照片（Photos）」分析，先等几分钟（也可移除桌面照片小组件），等 CPU 和硬盘读写安静下来再体验。
2. **减轻毛玻璃实时模糊负载与半透明闪烁**：如果拖窗口、点菜单掉帧，或 Dock / 系统设置侧边栏等半透明区域偶发闪烁、出现色块，进入 macOS「系统设置 → 辅助功能 → 显示」，打开 **降低透明度**（可叠加开启 **减少动态效果**），能明显减轻 macOS 27 Liquid Glass 对虚拟显卡的合成压力；若在 `2560 × 1600` 下明显卡顿，建议降到 `1920 × 1080` 或 `1440 × 900`，开启 **锁定客体渲染分辨率** 并保持串口日志关闭。
3. **确认显卡加速与旧盘切 NVMe**：确认虚拟机已启用 Reims GPU 硬件加速；如果你手头有以前旧版插件建好的虚拟机，停机后在 **已安装的锁定自定义 OpenCore 虚拟机** 卡片把控制器选为 **NVMe**（或实验性 **VirtIO**）并点 **切换控制器**，不用重装就能提速。

---

## 第六步：确认能用后，一键清理构建缓存

等确认 macOS 27 虚拟机能正常进桌面、日常操作没问题（且当前没有正在运行的构建/导入任务）后，就能把构建过程攒下的大文件清掉了：

1. 滑到 **Golden Gate (macOS 27)** 面板底部的 **缓存与临时文件** 卡片。
2. 卡片会列出 4 项缓存占用：**自动下载缓存**、**中断下载残留 (.part)**、**供体现场生成缓存** 和 **残留临时工作目录**。
3. 点击 **一键清理全部缓存**（或只勾选体积最大的 **自动下载缓存** 后点 **清理所选**，也可对单行点 **清理**，保留体积较小的 **供体现场生成缓存** 方便以后快速重装），在确认条点击 **确认清理**。

- **清理范围**。自动下载缓存覆盖两个目标版本，清理前请查看卡片估算。外部目录中自备的 IPSW 文件会保留。
- **会不会误删重要文件**：**绝不会**删掉你的虚拟机磁盘、OpenCore 引导，也**不会**删掉你的本地 Tahoe KDK（无论放在外部目录还是默认 `cache/` 目录都不会被删）。唯一需留意：如果你曾手动把同名 IPSW 复制进了默认的 `<pluginDataDir>/cache/` 目录，清理 **自动下载缓存** 会一并清掉该副本；放在其他文件夹里的外部 IPSW 绝不会被碰。

---

## 附录：已经有现成 macOS 27 磁盘和 EFI？走「导入已有磁盘」

如果你已经有做好的 macOS 27 磁盘镜像和引导文件，无需供体、无需 SSH、也无需 KDK，3 步就能导进来用：

1. 在 **Golden Gate (macOS 27)** 面板选择 **导入已有磁盘**，填写 **虚拟机名称**，将「磁盘系统版本」设为盘中实际安装的系统。27.3 引导需包含已绑定到 26C62 内核的 x86_64 版 `HaoExec.kext`。导入不会升级系统。
2. 在 **系统磁盘镜像（必选）** 点 **浏览** 选中磁盘文件（支持 `.qcow2` / `.img` / `.vmdk` / `.raw`），并在下方提供引导文件（至少选一项；也可按需在 **源 IPSW 固件（可选）** 选入对应 IPSW 校验版本）：
   - **方式一（推荐 · 选包含 `EFI` 子目录的上一级目录）**：在 **EFI 目录** 点 **浏览**，选中**包含 `EFI` 子目录的上一级目录**——例如引导文件在 `D:\VM\boot\EFI\...` 时应选中 `D:\VM\boot`（所选目录下应能看到 `EFI\BOOT\BOOTx64.efi`、`EFI\OC\OpenCore.efi`、`EFI\OC\config.plist`，导入还要求 `EFI\OC\Kexts\HaoExec.kext`；**切勿直接选中最里面的 `D:\VM\boot\EFI` 文件夹本身**，否则插件会再找一层 `EFI` 而报错；**修复引导**中的 **EFI 目录** 同样遵循该上一级目录约定）。导入默认关闭驱动注入，可按需开启 **注入 Reims GPU 驱动（kext）**。
   - **方式二（用现成 OpenCore 镜像）**：在 **OpenCore 引导镜像** 选中 `.qcow2` / `.img` / `.raw` 文件，并在 **配套 OVMF 目录（必选）** 选中配套固件目录。
   - *提示：导入开启 GPU 驱动注入同样支持从可提取 EFI 的 OpenCore 镜像重建，且面板与直连 CLI 对配套 OVMF 目录的必填条件略有差异，详见[技术手册](./reference.zh-CN.md)。*
3. 保持 **磁盘控制器** 为默认 **`NVMe（推荐，兼容性与性能均衡）`**，点击 **导入 macOS 27 虚拟机**，完成后在 **已安装的锁定自定义 OpenCore 虚拟机** 卡片点击 **锁定启动** 即可（若开启了自动启动而提示「虚拟机已创建，但自动启动失败」，说明已注册成功，**切勿重复导入**，直接点 **锁定启动** 即可）。

---

<p align="center">
  遇到报错代码或画面掉帧？查看 <a href="./troubleshooting.zh-CN.md"><strong>性能与排障</strong></a> →<br />
  需要完整 CLI 参数与底层规范？查看 <a href="./reference.zh-CN.md"><strong>技术手册</strong></a> →
</p>
