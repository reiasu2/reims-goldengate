<p align="center">
  <a href="../README.zh-CN.md">← 返回首页</a> · <a href="./troubleshooting.md">English</a> · <strong>简体中文</strong> · <a href="./guide.zh-CN.md">新手教程</a> · <a href="./reference.zh-CN.md">技术手册 →</a>
</p>

# Golden Gate (macOS 27) 性能优化与故障排查

本页按实际使用中最常遇到的症状整理了流畅度调优步骤、常见报错处理办法、完整错误码速查表与问题反馈指引。

---

## 一、画面卡顿、掉帧或操作发粘怎么办

如果 macOS 27 桌面拖窗掉帧、展开菜单发粘或磁盘读写偏慢，请按从高到低的收益顺序逐项调整：

### 1. 将磁盘控制器切换为 `NVMe`（旧虚拟机无需重装）

旧版插件（`alpha.4` / `alpha.5`）创建的虚拟机可能沿用了较慢的传统 `AHCI`（SATA）控制器；`0.1.0-alpha.6` 起新建与导入默认使用 **`NVMe`**，已有虚拟机也可以停机一键切换：

1. 在 macOS 27 虚拟机内点击苹果菜单正常**关机**，确认状态变为 **已停机**（切勿处于 **运行中** 或 **已挂起** 状态）。
2. 打开 Reims-Go 左侧边栏 **Golden Gate (macOS 27)**，滚动到 **已安装的锁定自定义 OpenCore 虚拟机** 卡片。
3. 将目标虚拟机的 **磁盘控制器** 下拉框选为 **NVMe**（推荐，兼顾兼容性与速度）或实验性的 **VirtIO**，点击 **切换控制器**。
4. 看到切换成功提示后，点击 **锁定启动** 重新进入系统。

> [!NOTE]
> 如果你当前激活的 `reims-vgpu` 运行时版本较旧、其 `reims-ctl` 尚不支持 `--disk-controller` 参数：对已有停机虚拟机点击 **切换控制器** 会直接返回不支持错误（不会自动回退）；而新建或导入会采用运行时实际创建的控制器，仅在检测到实际控制器与所选请求不同时才在结果卡片提示 **磁盘控制器已回退到 AHCI**。在 Reims-Go 中更新 `reims-vgpu` 运行时后即可正常指定与切换。

### 2. 调低显示分辨率、锁定客体渲染像素并减轻 Liquid Glass 实时模糊负载

高分辨率（如 `2560 × 1440 (QHD)`、`2560 × 1600 (Retina)` 或 `3840 × 2160 (4K UHD)`）会成倍增加像素合成面积——例如 `2560 × 1600` 每帧约 410 万像素（单张全屏 `BGRA8` 缓冲约 `15.6 MiB`，约为 `1920 × 1080` 约 207 万像素 / `7.91 MiB` 的两倍）——叠加 macOS 27 **Liquid Glass** 实时背景模糊与大纹理拷贝会明显拉高 vGPU 负载。

1. **`2560 × 1600` 卡顿时先降到 `1920 × 1080` 或 `1440 × 900` 测试**：若在高分辨率下明显卡顿，请先将虚拟机分辨率降为 **1920 × 1080（推荐默认 · Full HD）** 或 **1440 × 900（低负载流畅推荐）**。注意：`fixedDisplayMode` 是将客体固定在所配置的像素尺寸（防止随窗口放大继续升高），若分辨率本身设在 `2560 × 1600`，仍需先调低分辨率才能把每帧像素负载减半。
2. **锁定客体渲染分辨率（`fixedDisplayMode` / `set-vm-display-mode`）**：在高 DPI 显示器或拉大窗口时，未锁定的客体显示可能被自动抬升至 `3840 × 2160`（4K），单张全屏 `BGRA8` 工作缓冲高达 `31.64 MiB`。在支持 `display-fixed-mode` 的 `reims-vgpu` 运行时上（仅对已注入 Reims GPU 驱动的 `reims-vgpu` 虚拟机生效），可在新建/导入时勾选 **锁定客体渲染分辨率（防 4K/HiDPI 放大卡顿）**（`fixedDisplayMode=true`），或在虚拟机**完全停机**后于 **已安装的锁定自定义 OpenCore 虚拟机** 卡片的 **运行选项** 点击 **锁定固定像素**（或执行 `set-vm-display-mode`，下次冷启动通过 **锁定启动** 生效），将客体渲染像素固定在 `1920 × 1080`（`7.91 MiB`）或 `1440 × 900`（`4.94 MiB`）并由宿主缩放输出，同时保持串口日志关闭（`logsEnabled=false`）。
3. **关闭实时毛玻璃负担**：进入 macOS 27 虚拟机后，打开「**系统设置 → 辅助功能 → 显示**」，开启 **降低透明度**（可叠加开启 **减少动态效果**）。

### 3. 首次进入桌面先静置 3～5 分钟，等待后台索引完成

刚跑完设置助理首次进入桌面的前几分钟内，macOS 会在后台密集运行 **Spotlight** 全盘索引、**Photos** 图库分析与 **iCloud** 同步，同时争抢 vCPU 与稀疏 `qcow2` / APFS 首写 I/O。

- 先将桌面静置 **3～5 分钟**，等 CPU 与磁盘占用自然回落后再评估日常流畅度。
- 初次测试时可暂时移除桌面上的「照片」小组件，并推迟登录高吞吐云同步账号。

### 4. 留足宿主机可用内存并保持运行时与 GPU 驱动同步

1. **按当前可用内存分配，避免宿主机换页**：设置 **内存容量** 时请看面板提示的「当前可用」物理内存而非总内存，建议分配值不超过当前可用内存的一半左右（尤其在同时开着浏览器、IDE 或其他虚拟机时），避免 Windows 发生内存换页拖慢 QEMU 的 vGPU 与 I/O 线程。
2. **确认硬件加速显卡生效**：新建时保持开启 **注入 Reims GPU 驱动（kext）**，并在 **图形适配器** 中保持 **自动选择最佳 GPU** 或显式指定主力独立 Vulkan 显卡，确保客体加载 `ReimsGraphics` 硬件加速而非 `vmware-svga` 软件渲染。
3. **升级运行时后用「锁定启动」自动同步驱动**：在 Reims-Go 中更新 `reims-vgpu` 运行时可获得最新的 QEMU WHPX doorbell、MMIO 快路径与 Windows AIO / IOThread 优化；每次点击 **锁定启动** 时，若卡片提示 **启动时自动同步 GPU 驱动**，插件会自动把当前运行时的预编译 Reims GPU 驱动同步进虚拟机。

### 5. 日用保持安静模式，仅在排查启动或内核故障时开启诊断串口日志

新建与导入默认启用 **日用安静模式**（`logsEnabled=false`），关闭高频客体串口写盘（`reims-ctl set <name> --logs false`）以消除持续串口 I/O 开销，同时完整保留宿主机 `qemu.log` 启动错误与警告日志：

- **旧虚拟机切回安静模式**：若已有虚拟机卡片显示 **串口日志** 开启，将虚拟机正常关机至 **已停机** 状态（无运行 PID、未挂起），在卡片 **运行选项** 点击 **关闭串口日志**（或执行 `set-vm-logging` 传入 `logsEnabled=false`）即可切回 **安静模式**。
- **排障时临时开启串口日志**：若遇到卡引导、黑屏或内核崩溃需要收集早期客体串口输出，先将虚拟机**完全停机**，在卡片 **运行选项** 点击 **开启串口日志**，或通过命令行执行 `set-vm-logging` 传入 `logsEnabled=true`（需激活运行时支持 `reims-ctl set --logs`；完整 CLI 与 RPC 参数见[技术手册](./reference.zh-CN.md)），排查完毕后再停机关闭即可。

### 6. 缓解 Dock 与系统设置侧边栏半透明背景闪烁或色块

如果 Dock、系统设置侧边栏等 macOS 27 **Liquid Glass** 半透明区域偶发闪烁、短暂发黑或出现矩形色块（而壁纸、菜单栏文字与图标均正常），该现象优先与 macOS 27 半透明背景在虚拟 GPU（`reims-vgpu` / `metal2vulkan`）下的合成路径有关，建议按以下顺序缓解与复测：

1. **在客体开启「降低透明度」**：打开 macOS「**系统设置 → 辅助功能 → 显示**」，开启 **降低透明度**（可叠加开启 **减少动态效果**）。
2. **更新 Reims-Go 引擎并同步匹配驱动**：在 Reims-Go 中更新 `reims-vgpu` 运行时/引擎后，将 macOS 27 虚拟机停机，在 GoldenGate 面板执行 **修复引导**（勾选 **注入当前运行时 Reims GPU 驱动**，或在卡片提示自动同步时点 **锁定启动**），确保客体 `ReimsGraphics` / `Graft` / `RgfxGate` 驱动与宿主引擎版本一致。
3. **固定在 `1920 × 1080` 下复测**：将分辨率调整为 `1920 × 1080`，开启 **锁定客体渲染分辨率**（`fixedDisplayMode=true`）并保持串口日志关闭（`logsEnabled=false`）后复测。
4. **若仍能复现**：提交反馈时请附上 Reims-Go 与引擎版本/commit、物理显卡型号与 Windows 驱动版本、虚拟机 `<vmDir>/logs/qemu.log` 以及现象录屏。

---

## 二、常见报错按症状速查

### 1. 导入插件 `.zip` 时提示 `Cannot read plugin.json manifest`

- **现象**：在 Reims-Go「插件 → 已安装」点击「导入插件」时，被预安装安全检查直接拦截并报错 `Cannot read plugin.json manifest`。
- **原因**：从 GitHub 的 **Tags** 页面下载了自动打包的源码压缩包 `Source code (zip)`（文件名形如 `reims-goldengate-<version>.zip`，带连字符），其中既不包含编译好的 `bin/reims-goldengate.exe` sidecar，还在最外层多套了一层目录。
- **怎么修**：前往 [GitHub Releases](https://github.com/reiasu2/reims-goldengate/releases) 页面，在对应版本的 **Assets** 下下载构建好的插件包 **`reims.goldengate-<version>.zip`**（**文件名带点号**，例如 `reims.goldengate-0.1.0-alpha.8.zip`），保持 `.zip` 不解压直接导入安装即可。

### 2. 下拉框找不到供体虚拟机（显示「未找到停机的供体虚拟机」）

- **现象**：在 **从供体构建** 选项卡中，**供体虚拟机** 下拉框为空，顶部状态显示 **无可用**。
- **原因**：候选列表仅保留通过供体预检的停机虚拟机——若你的 macOS 26 Tahoe 虚拟机处于 **运行中** 或 **已挂起** 状态、仍挂载着安装介质、未开启网络、不属于内置 x86-64 macOS 驱动（或架构不符），或本身是带锁定自定义 OpenCore 的 Golden Gate 虚拟机，都会被直接过滤掉。
- **怎么修**：
  1. 回到 Reims-Go 主界面：若 Tahoe 供体处于挂起状态，先恢复运行再从 macOS 苹果菜单点击「关机」使其完全停机；同时确认已弹出安装盘/安装介质、已开启虚拟机网络，且该虚拟机由内置 x86-64 macOS 驱动创建。
  2. 回到 **Golden Gate (macOS 27)** 面板点击右上角 **刷新状态**，即可在 **供体虚拟机** 中选到它。

### 3. 报错 `GG_DONOR_ACCESS`（SSH 连不上、密钥被拒或 `sudo` 需要密码）

- **现象**：构建进入 **准备** 阶段后停止，报错详情包含 `GG_DONOR_ACCESS`。
- **原因**：Windows 宿主机缺少 `ssh` 客户端；供体未开启「远程登录」或等待 SSH 端口超过 5 分钟；**SSH 用户名（可选覆盖）** 与客体实际账号不符；公钥未写入供体 `~/.ssh/authorized_keys` 或目录权限不对；填写的 **本机 SSH 私钥路径（可选）** 无效、或私钥设了口令却未解锁到 `ssh-agent`；或者该 SSH 账号未配免密，导致 `sudo -n true` 需要密码而使免交互检查直接报错退出（不会等待输入密码）。
- **怎么修**：
  1. 启动 Tahoe 供体虚拟机，打开「**系统设置 → 通用 → 共享 → 远程登录**」，先**在 macOS 供体终端中执行**以下**严格单行**命令（终端会停在 `Paste Windows SSH public key, then press Enter:` 等待输入公钥，避免后续复制命令覆盖剪贴板，也不会吞掉后续行）：
     ```sh
     mkdir -p ~/.ssh && printf 'Paste Windows SSH public key, then press Enter: ' && IFS= read -r k && [ -n "$k" ] && printf '%s\n' "$k" >> ~/.ssh/authorized_keys && chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys && echo "$USER ALL=(ALL) NOPASSWD: ALL" | sudo tee /etc/sudoers.d/goldengate >/dev/null && sudo chmod 440 /etc/sudoers.d/goldengate
     ```
  2. **在 Windows PowerShell（兼容 5.1 与 7）中执行**下方命令检查 `ssh`/`git`、按需生成免口令密钥（出现 passphrase 口令提示时直接**按两次回车留空**）并复制公钥到剪贴板；随后切回正在等待的 macOS 终端按 `Command+V` 粘贴公钥并回车，再按提示输一次 macOS 登录密码（若未开启共享剪贴板，可在 PowerShell 多跑一行 `Get-Content "$HOME\.ssh\id_ed25519.pub"` 查看该行公钥并手动复制/输入进等待提示处或 `~/.ssh/authorized_keys`；若改用其他密钥，请复制对应 `.pub` 并在面板选择配对私钥）：
     ```powershell
     ssh -V; git --version
     if (!(Test-Path "$HOME\.ssh\id_ed25519.pub")) { ssh-keygen -t ed25519 -f "$HOME\.ssh\id_ed25519" }
     Get-Content "$HOME\.ssh\id_ed25519.pub" | Set-Clipboard
     ```
  3. **在 macOS 供体终端中执行** `whoami && sudo -k && sudo -n true`（先用 `sudo -k` 清除刚才输密码留下的缓存时间戳），确认无需输入密码且首行用户名与面板的 **SSH 用户名（可选覆盖）** 一致（注：该命令仅验证当前账号免密 `sudo`；若要单独验证公钥登录，需从宿主机或本机建立一次 `ssh -o BatchMode=yes` 非交互 SSH 会话），然后将供体**正常关机**再重试。

### 4. 报错 `GG_DONOR_IDENTITY` 或 `GG_DONOR_CLT`（供体版本不符或缺命令行工具）

- **现象**：连接供体后中止，提示 `GG_DONOR_IDENTITY` 或 `GG_DONOR_CLT`。
- **原因**：`GG_DONOR_IDENTITY` 表示供体不是 x86-64 架构的 macOS 26 Tahoe `26.7.3`（构建号必须为 `25G342`）；`GG_DONOR_CLT` 表示供体未安装匹配的 Apple Xcode Command Line Tools，或 `clang` / `ld` / `llvm-objdump` / `codesign` / `git` 编译签名自检未通过（注：**不需要**在供体手动安装 Python，插件会自动桥接独立版 `CPython 3.14.10`）。
- **怎么修**：
  1. 启动供体虚拟机，**在 macOS 供体终端中执行**以下命令核对构建号并安装工具链：
     ```sh
     sw_vers
     xcode-select --install
     ```
  2. 安装完成后，使用同一账号**在 macOS 供体终端中执行**完整预检命令：
     ```sh
     sudo -k && sudo -n true && xcode-select -p && xcrun --find clang && xcrun --find clang++ && xcrun --find ld && xcrun --find llvm-objdump && xcrun --sdk macosx --show-sdk-path && command -v codesign && git --version
     ```
  3. 确认全部命令零报错输出、确认 `BuildVersion` 为 `25G342` 后，将供体**正常关机**并重新开始构建。

### 5. 报错 `GG_SPACE`（磁盘可用空间不足）

- **现象**：开始构建前预检拦截，或运行中途报错 `GG_SPACE`。
- **原因**：Windows 宿主机上 **临时工作目录**（留空时默认使用 `<pluginDataDir>`）、**目标目录** 或 `<pluginDataDir>/cache/` 所在磁盘分区的可用空间不足（构建期间工作卷还须全程保留至少 `2 GiB` 余量）。供体虚拟机自身的根盘**不需要**扩容。
- **怎么修**：
  1. 对照下方实算空间表检查宿主机对应磁盘分区的剩余容量：

     | 目标磁盘大小 (`diskSizeGiB`) | 工作目录与目标目录**分盘放**（工作盘 / 目标盘） | 工作目录与目标目录**放同一块盘**（同卷零复制接管） |
     | :--- | :--- | :--- |
     | `80 GiB`（最小 / CLI 默认） | `152 GiB` / `120 GiB` | `152 GiB` |
     | `100 GiB` | `172 GiB` / `120 GiB` | `172 GiB` |
     | `128 GiB`（**面板默认**） | `200 GiB` / `136 GiB` | `200 GiB` |

  2. 上表同盘门槛基于对插件自产 `qcow2` 系统盘的同卷零复制原子接管（`max(diskSizeGiB + 72, diskSizeGiB + 8, 120) GiB`）：若插件缓存目录（`<pluginDataDir>/cache/`）也在同一分区且首次尚未下载，还需额外加上未下载缓存体积（默认构建空缓存下：开启自动下载 IPSW 时 4 件核心下载项共 `41.78 GiB` / 约 `41.8 GiB`；选用外部本地 IPSW 时不拷入缓存，其余 3 件约 `17.95 GiB`；自定义 Release Manifest 模式跳过默认 PSP 与 Tahoe 安装包；独立缓存分区单独核查）；此外，通过「导入已有磁盘」导入外部磁盘（始终复制以保留原文件）或同卷接管条件不符回退为复制时，目标盘仍需额外预留实际磁盘文件复制空间。
  3. 点击面板中 **临时工作目录** 或 **目标目录** 右侧的 **浏览**，把两者分别指向不同的大容量 SSD 分区（分盘放置可显著降低单盘空间门槛），或在 **缓存与临时文件** 卡片清理满足安全条件的插件内部 **残留临时工作目录**（注：卡片仅扫描 `<pluginDataDir>/goldengate-*` 顶层且含零字节 `.goldengate-workspace` 标记的目录；若你把 **临时工作目录** 改到了外部盘，或遇到注册清单不可读/路径受保护，卡片不会列出，详见[下方第 12 节完整清理条件](#12-构建完成后硬盘被占了几十-gb怎么安全回收空间)）。

### 6. 报错 `GG_KDK_HASH`、`GG_IPSW_HASH` 或 `GG_PSP_DOWNLOAD`（安装包版本不对或下载损坏）

- **现象**：在 **下载** 或 **准备** 阶段提示 `GG_KDK_HASH`、`GG_KDK_PAYLOAD`、`GG_IPSW_HASH`、`GG_PSP_DOWNLOAD`、`GG_PSP_HASH` 或 `GG_DONOR_PYTHON`。
- **原因**：本地选择的 KDK 不是 `25G342` 版本或 DMG 未下完；`GG_IPSW_HASH` 表示本地 IPSW 缺失/不可读/`BuildManifest` 元数据不受支持或 SHA-256 不符，或自动下载 IPSW 时网络传输中断/校验未过；`GG_PSP_DOWNLOAD`、`GG_PSP_HASH`、`GG_DONOR_PYTHON` 则表示下载或校验 `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）与独立版 `CPython 3.14.10` 失败。
- **怎么修**：
  - **先看具体报错原文区分分支**：遇到 `GG_IPSW_HASH` 时，先看技术详情报错指向本地文件路径/元数据还是自动下载传输，再决定核对本地文件或重试网络。
  - **核对 KDK**：确认在 [developer.apple.com/download/all/?q=25G342](https://developer.apple.com/download/all/?q=25G342) 下载的文件名严格为 `Kernel_Debug_Kit_26.7.3_build_25G342.dmg`（构建号 `25G342`，约 `1.10 GiB`），若损坏请重新下载并在 **本地 Tahoe KDK** 重新选中。
  - **核对本地 IPSW**：选中本地文件后点击面板上的 **检查 IPSW**，确认显示 `受支持的 IPSW：macOS 27.2.1 (26B131) · <大小>`；若文件缺失或损坏，可删除损坏文件后重选完整 IPSW，或改开 **自动下载 macOS 27 IPSW**。
  - **断点续传重试**：自动下载支持 `.part` HTTP `Range` 断点续传，且会自动删除校验失败的损坏分片。确认网络可正常访问 Apple CDN / GitHub Releases 后，直接再次点击 **开始构建 macOS 27** 即可续传（若旧手工目录 `<pluginDataDir>/cache/source-inputs/` 中曾放过损坏的 `Universal-Binaries.dmg`，请将其移除）。

### 7. 报错 `GG_DISK_IDENTITY`、`GG_FIRMLINK_TOOL`、`GG_BOOTSTRAP_KC`、`GG_FINAL_BIND` 或 `GG_KEXT_SIGNATURE`

- **现象**：进入 **准备** 或 **构建** 阶段后中止，技术详情中出现上述内核/磁盘/签名错误码。
- **原因与处理**：
  - **`GG_DISK_IDENTITY`**：格式化前每会话 256 位随机扇区标记核验未唯一命中（此时处于**零磁盘写入**状态安全退出）。请确认已停机的供体未额外挂载手工 SATA 盘（须保留至少两个空闲 ICH9 AHCI SATA 端口）、未挂载同名 `/Volumes/GGScratch` 卷、已弹出安装盘，并在构建期间切勿热插拔磁盘。
  - **`GG_FIRMLINK_TOOL`**：一次性隔离快照供体会话中的 APFS firmlink 工具 `common/fl` 编译/运行失败（常见如 `rc=137` / `amfid` 拒绝），或私有 `2 GiB` APFS System/Data 卷组 `set`/`get` 读写探针未通过（例如供体使用了非标准或开启 Vault 的 OpenCore，导致临时 `donor-opencore.qcow2` 注入的 NVRAM 参数未生效）。**切勿**去搜寻已 `404` 的旧 `lythka/hao-assets` 附件，也**无需**手工关闭供体原盘 SIP；请改用公版 Reims-Go 创建的标准 x86-64 Tahoe `25G342` 停机供体并确认已装好 Xcode Command Line Tools。
  - **`GG_BOOTSTRAP_KC` / `GG_FINAL_BIND` / `GG_KEXT_SIGNATURE`**：引导/目标 `BootKernelExtensions.kc` 链接绑定或 `IntelCommpage.kext` / 导出 EFI 内 kext 签名校验未通过。请确认供体系统卷未经第三方内核补丁篡改、`25G342` KDK 与 `26B131` IPSW 完整无损、宿主机工作盘与目标盘空间充足且未被杀毒/清理软件实时改写暂存文件，清理残留后重试。

### 8. 构建中途断网、窗口被关或电脑休眠（显示「任务已中断」）

- **现象**：面板提示 **任务已中断：{name}**（状态为 `interrupted`），或误用 `reims-go plugin run reims.goldengate build ...` 后立即中断并提示 `sidecar shutdown`。
- **原因**：Reims-Go 客户端被关闭、构建期间切走了 **Golden Gate (macOS 27)** 面板超过 5 分钟触发空闲回收、Windows 进入了睡眠/休眠，或者误用了强制 30 秒超时并立即销毁一次性进程的 `reims-go plugin run`。
- **怎么修**：
  1. 先检查面板 **已安装的锁定自定义 OpenCore 虚拟机** 与 Reims-Go 虚拟机列表：若虚拟机其实已完成注册，直接点 **锁定启动** 即可，不要重复构建。
  2. 若尚未完成注册：先把 Windows 电源设置中的睡眠/休眠临时改为「从不」，在面板底部 **缓存与临时文件** 中按需清理满足安全条件的插件内部 **残留临时工作目录**（卡片仅扫描 `<pluginDataDir>/goldengate-*` 顶层且含零字节 `.goldengate-workspace` 标记的目录；若 **临时工作目录** 改到了外部盘或注册清单不可读/路径受保护则不会列出，详见[下方第 12 节完整清理条件](#12-构建完成后硬盘被占了几十-gb怎么安全回收空间)），然后点击 **返回编辑重试** 重新发起构建——**已校验通过的下载缓存与 `.part` 分片会自动复用和续传，无需从头重下几十 GB**。
  3. 如果不想一直保持 GUI 面板打开，可在 **Windows PowerShell 中执行** `reims-goldengate.exe build ...` 前台直连 CLI 挂机（完整参数见[技术手册](./reference.zh-CN.md)）。

### 9. 不小心在 Reims-Go 主列表点了普通启动，自定义引导被覆盖

- **现象**：从 Reims-Go 主界面直接点了启动（或执行了 `reims-go vm start`），导致锁定的 `opencore.qcow2` 被常规启动流程覆盖，虚拟机无法进入 macOS 27，或面板卡片出现 **引导被覆盖 · 启动时自动恢复** 标记。
- **怎么修**：
  1. 先将虚拟机停机。
  2. 打开侧边栏 **Golden Gate (macOS 27)** 面板，在 **已安装的锁定自定义 OpenCore 虚拟机** 卡片点击 **锁定启动**——若检测到 Reims GPU 驱动需同步，插件会先执行 GPU 驱动修复/重建同步分支（可基于已保存的 `.reims-go-efi` 重建，同步失败会先令启动报错中止），随后再执行常规 `.reims-go-custom-opencore.backup.qcow2` 备份校验与恢复并安全拉起系统。
  3. 若需手动使用卡片上的 **修复引导**：当 `backupReady` 为真（存在备份文件或已保存 `.reims-go-efi`——注：`.reims-go-efi` 仅在构建或导入实际准备出 EFI 树时才会保存，单传 OpenCore 镜像且关闭 GPU 注入导入的 VM 没有该目录），或勾选了 **注入当前运行时 Reims GPU 驱动** 且当前运行时预编译 kext 已就绪时，面板才允许留空外部路径点击 **应用修复**（当卡片显示 **未建备份** 且未满足上述驱动注入就绪条件时，需先选定外部来源才可点击）。注意后端实际恢复顺序：未勾选驱动注入而留空时，若备份文件存在会优先校验并恢复备份（若该备份文件已损坏会直接报错，不会自动改读 `.reims-go-efi`，此时请显式选择新的 **OpenCore 镜像（.qcow2 / .img / .raw）** 或 **EFI 目录**——须选包含 `EFI` 子目录的上一级目录——或在存在可读 `.reims-go-efi` / 有效镜像且运行时 kext 就绪时勾选驱动注入重建），仅当备份文件不存在且 `.reims-go-efi` 存在时才回退从 `.reims-go-efi` 重建；勾选驱动注入留空重建同样要求虚拟机内至少存在可读的 `.reims-go-efi`、有效备份或当前 `opencore.qcow2`（直连或宿主 CLI 的 `repair-opencore` 遵循同一后端逻辑）。

### 10. 旧虚拟机开机停在 OpenCore 启动菜单（需手动输 `1`），或需要进入 `Recovery 26.7.3`

- **现象**：早期版本（如 `alpha.6`）构建的旧虚拟机每次开机停在 `OpenCore Boot Menu` 需手动输入 `1`，或默认跳过菜单的 `0.1.0-alpha.8`+ 虚拟机需要进入 `Recovery 26.7.3`。
- **原因与机制**：自 `0.1.0-alpha.8` 起，新构建的 GoldenGate macOS 27 虚拟机默认自动跳过 OpenCore 启动菜单（`Misc.Boot.ShowPicker=false`、`Misc.Boot.Timeout=3`）直接进入 macOS；早期版本构建的旧虚拟机（或导入时自带 `ShowPicker=true` 的 EFI）在未切换前保持原有菜单设置。
- **怎么修**：
  1. **旧虚拟机开启自动引导（无需重装）**：将虚拟机正常关机至完全停机（未挂起），在 GoldenGate 面板 **已安装的锁定自定义 OpenCore 虚拟机** 卡片一键切换「**OpenCore 启动菜单**」为自动跳过，或执行 `reims-go plugin run reims.goldengate set-vm-boot-menu name=<VM> showBootMenu=false`（仅更新 `.reims-go-efi` 中的 `ShowPicker`/`Timeout` 并重打包锁定 `opencore.qcow2`，不改动系统盘与 `OVMF_VARS.fd`；若缺失 `.reims-go-efi/EFI/OC/config.plist`，请先通过 **修复引导** 提供 EFI 目录修复）。
  2. **进入 `Recovery 26.7.3`**：可在开机早期按 `Esc` / `0` 呼出菜单（或在停机后通过面板卡片或 `set-vm-boot-menu` 开启「**显示 OpenCore 启动菜单**」即 `showBootMenu=true`、15 秒倒计时后再点击 **锁定启动**），在菜单中选择 `Recovery 26.7.3`；若菜单中未显示 Recovery（部分导入或旧 EFI 启用了 `HideAuxiliary=true`），在菜单内按 `Space`（空格）显示辅助项。
  3. **切勿使用普通虚拟机的 `update-opencore`**：**严禁**对 GoldenGate 虚拟机运行普通 VM 的 `update-opencore`——标准模板重建会覆盖 macOS 27 专用的 `IntelCommpage`、`HaoExec` 及 BootKC 引导绑定补丁。

### 11. 提示「虚拟机已创建，但自动启动失败」（`status: done` + `operation.result.startError`）

- **现象**：开启了 **注册完成后立即启动**，任务进度（`operation.progress`）走到 `100%`（`operation.step: "complete"`）后提示 **虚拟机已创建，但自动启动失败**（CLI/RPC 回执外层为 `{"operationId", "status", "operation"}`，启动报错位于 `operation.result.startError`；磁盘快照 JSON 中平铺为 `result.startError`）。
- **原因**：虚拟机镜像与注册信息已经 100% 提交成功，仅在最后自动走锁定启动流程时失败——除宿主机可用内存不足或端口/设备瞬时占用外，也可能由 Reims GPU 驱动同步失败、锁定 OpenCore 校验/恢复失败或运行时启动命令异常触发。
- **怎么修**：**切勿重复构建或重复导入！** 请先阅读面板显示的完整报错原文（或检查 `operation.result.startError`）按具体原因处理：若属于内存吃紧或瞬时资源占用，先关闭占用大量内存的宿主程序再点击结果页上的 **重试启动**（或在 **已安装的锁定自定义 OpenCore 虚拟机** 卡片点击 **锁定启动**）；若指向 GPU 驱动同步、OpenCore 恢复或运行时异常，请先更新/修复激活的运行时或用卡片上的 **修复引导** 排障后再点击 **锁定启动**。

### 12. 构建完成后硬盘被占了几十 GB，怎么安全回收空间

- **现象**：macOS 27 虚拟机已正常启动使用，希望释放构建期留下的几十 GB 缓存文件，但担心删坏虚拟机。
- **原因**：在默认构建模式且初始缓存为空的前提下，开启 **自动下载 macOS 27 IPSW** 构建时，`<pluginDataDir>/cache/` 会缓存全部 4 件固定大小核心下载项（`UniversalMac_27.2.1_26B131_Restore.ipsw`、Tahoe `InstallAssistant.pkg`、`Universal-Binaries.dmg`、独立版 `CPython 3.14.10`，精确合计 `44,865,983,067` 字节 = `41.78 GiB`，约 `41.8 GiB` / `44.9 GB`）；若在默认构建模式下指定外部本地 IPSW，外部 IPSW 不会拷入默认缓存，其余 3 件核心下载项约 `17.95 GiB`（`19.27 GB`），外加小型固定开源归档与供体现场生成缓存（自定义 Release Manifest 模式则会跳过默认 PSP 与 Tahoe 安装包下载）。
- **怎么修**：
  1. 确认当前没有正在运行的构建或导入任务。
  2. 打开面板底部的 **缓存与临时文件** 卡片（`4` 件核心下载总量并非 `downloads` 或 `all` 的硬上限，实际可回收体积以卡片实时估算为准）：可勾选要释放的分项（**自动下载缓存**、**中断下载残留 (.part)**、**供体现场生成缓存**、**残留临时工作目录**）后点击 **清理所选**（或点单项右侧的 **清理**），也可直接点击 **一键清理全部缓存**，随后在弹出的确认栏点击 **确认清理** 执行删除。
  3. **安全边界说明**：清理严格限制在 `<pluginDataDir>` 内部（自定义到其他盘或目录的外部 **临时工作目录** 不会被扫描），其中 **残留临时工作目录** 仅列出并清理 `<pluginDataDir>/goldengate-*` 顶层且含零字节普通文件 `.goldengate-workspace` 的真实目录，且当无法读取 VM 注册清单、路径与已注册虚拟机重叠或目录树内含任意大小写 `vm.toml` 时，**供体现场生成缓存** 与 **残留临时工作目录** 均会自动跳过；清理**绝不会**删除已注册的虚拟机目录、OpenCore 引导镜像、手工 `cache/source-inputs/`、手工 KDK（无论在外部路径还是放在 `<pluginDataDir>/cache/Kernel_Debug_Kit_26.7.3_build_25G342.dmg`）或其他文件夹中的外部文件。

> [!IMPORTANT]
> 如果你曾手动把 `UniversalMac_27.2.1_26B131_Restore.ipsw` 复制进默认的 `<pluginDataDir>/cache/` 目录并保持同名，它与自动下载缓存文件名一致，清理 **自动下载缓存**（`downloads`）时也会一并删除该副本。若需长期备份原始 IPSW，请将其存放在你自己的其他目录中。

---

## 三、完整错误码速查表

下表列出带 `GG_*` 结构化标识的 20 类错误（出现在 `operation.errorDetail`——面板展开 **查看技术详情** 或点击 **复制诊断摘要** 可见——以及前台 CLI `stderr` 中）；对于缺少必填参数或前置文件检查（例如未填 `sshUser`、未选或找不到本地 KDK 路径）等不带 `GG_*` 前缀的普通报错，请直接以具体报错原文及最后停住的 `operation.step` / `substep` 阶段为准：

| 错误码 | 触发阶段与含义 | 解决方向 |
| :--- | :--- | :--- |
| `GG_DONOR_ACCESS` | Windows 缺少 `ssh`、等候供体 SSH 端口超时（5 分钟）、SSH 返回 `255`、`sshKeyPath` 路径无效/私钥未解锁口令，或免交互 `sudo -n true` 失败。 | 确认本机 `ssh` 可用，在供体开启远程登录、写入无口令公钥与 `/etc/sudoers.d/goldengate`，核对 SSH 用户名后正常关机重试。 |
| `GG_DONOR_IDENTITY` | 供体客体 `uname -m` 或 `sw_vers -buildVersion` 不是 `x86_64/25G342`。 | 改用 x86-64 macOS 26 Tahoe `26.7.3`（构建号 `25G342`）停机虚拟机作为供体。 |
| `GG_DONOR_CLT` | 供体缺少 Xcode Command Line Tools（`clang`、`clang++`、`ld`、`llvm-objdump`、`macosx` SDK、`codesign`、`git`）或编译签名冒烟探测失败。 | 在供体运行 `xcode-select --install`，用同一 SSH 账号跑通完整预检命令后正常关机重试。 |
| `GG_DONOR_PYTHON` | 独立版 `CPython 3.14.10` 下载/桥接 SHA-256 校验失败、在 `/Volumes/GGScratch` 解包失败或版本/架构异常。 | 检查访问 GitHub Releases 的网络，清理损坏缓存并确认宿主机工作盘空间与 I/O 正常后重试。 |
| `GG_SPACE` | 宿主机工作卷、目标卷或缓存卷可用空间不足，运行期工作卷余量低于 `2 GiB`，客体临时卷不足或最终复制空间不足。 | 按空间预算表清理磁盘，或将 **临时工作目录** 与 **目标目录** 分盘改到大容量分区。 |
| `GG_KDK_HASH` | 本地 Tahoe `25G342` KDK（`Kernel_Debug_Kit_26.7.3_build_25G342.dmg`）SHA-256 校验未通过。 | 从 Apple Developer 重新下载构建号 `25G342` 的完整 KDK DMG 后重选。 |
| `GG_KDK_PAYLOAD` | KDK DMG 挂载解包或内部内核调试载荷提取失败。 | 确认 KDK DMG 未损坏且宿主机/供体临时卷空间充足后重试。 |
| `GG_IPSW_HASH` | 本地 IPSW 缺失/不可读/`BuildManifest` 元数据不受支持或 SHA-256 不符，或者自动下载 `UniversalMac_27.2.1_26B131_Restore.ipsw`（`26B131`）传输失败/SHA-256 未通过。 | 先看具体报错原文：本地输入分支用 **检查 IPSW** 核对并重选完整 `26B131` IPSW；自动下载分支检查 Apple CDN 网络后直接重试续传。 |
| `GG_PSP_DOWNLOAD` | 从 Dortania 下载 `PatcherSupportPkg 2.0.5`（`Universal-Binaries.dmg`）中途断开或 HTTP 失败。 | 检查 GitHub Releases 网络连通性后直接重试（`.part` 会自动断点续传）。 |
| `GG_PSP_HASH` | `Universal-Binaries.dmg` 大小（`853,972,480` 字节）或 SHA-256 校验未通过。 | 重试让插件自动重下规范缓存；若旧目录 `cache/source-inputs/` 有损坏副本请手动删除。 |
| `GG_DISK_IDENTITY` | 格式化/分区前每会话 256 位随机扇区标记、QMP 绑定、客体物理整盘唯一性、`/Volumes/GGScratch` 冲突或排除供体 APFS 启动盘校验失败（零写入退出）。 | 确保停机供体至少留有两个空闲 ICH9 AHCI SATA 端口、弹出多余挂载盘与安装介质，换干净工作目录重试。 |
| `GG_TOOL_SOURCE` | 宿主机准备固定提交的离线 Git 源码 bundle 或辅助工具源码失败。 | 确认 Windows `PATH` 中 `git` 正常可用、网络与工作目录读写权限正常后重试。 |
| `GG_TOOL_PIN` | 白名单开源辅助工具的 Mach-O 架构、动态库链接/指定导出符号、`codesign` 或功能探针未通过，或出现非白名单锁差异。 | 确认供体 CLT 版本完整且无外部工具修改临时构建树文件后重试。 |
| `GG_FIRMLINK_TOOL` | APFS firmlink 工具 `common/fl` 编译/签名/运行失败（常见如 `rc=137` / `amfid` 拒绝），或隔离快照内私有 `2 GiB` APFS System/Data 卷组 `set`/`get` 读写探针失败。 | 切勿寻找已 `404` 的 `hao-assets` 或改供体原盘 SIP；使用标准公版 Reims-Go Tahoe `25G342` 供体（非 Vault 引导）并装好 CLT 后重试。 |
| `GG_BOOTSTRAP_KC` | 离线引导 `BootKernelExtensions.kc`（`kmutil create`）链接失败、缺必需 kext bundle ID 或内核 UUID/架构异常。 | 查看详情中的缺失 bundle ID，确认供体为未篡改的原版 `25G342` 且 KDK/IPSW 完整无误。 |
| `GG_REPAIR_INPUT` | 内核修补材料交叉核验或候选输入校验失败。 | 若 `cache/source-inputs/` 放有残缺旧文件请移走，重新触发干净的供体现场生成。 |
| `GG_GENERATED_UPLOAD` | 供体现场生成的内核修补材料回传宿主机或完整性校验失败。 | 检查宿主机 `<pluginDataDir>/cache/` 所在磁盘剩余空间与写入权限后重试。 |
| `GG_FINAL_BIND` | 目标盘最终 `BootKernelExtensions.kc` 绑定（`kc_bind.py` 的 `binder` 与 `binder-only`）未通过。 | 核对详情中的 KC 摘要与失败原因，确认供体系统卷、KDK 与 IPSW 未被篡改，清空目标目录后重试。 |
| `GG_KEXT_SIGNATURE` | 交付 `IntelCommpage.kext` 或导出 EFI 内 kext 的 ad-hoc `codesign` 或 `__DATA,__ic_table` 完整性校验失败。 | 确认供体 `codesign` 正常、临时卷与目标卷空间充足且未被第三方软件拦截篡改后重试。 |
| `GG_OPERATION_NOT_FOUND` | 显式查询的 `operationId` 在内存与 `<pluginDataDir>/operations/` 中均不存在（RPC `-32004`）。 | 核对 `--data-dir` 是否与发起任务时的插件数据目录一致，并确认 `operationId` 拼写正确。 |

---

## 四、提 Issue 前怎么收集信息

如果按上方步骤仍未解决，欢迎前往 [`reiasu2/reims-goldengate` Issues](https://github.com/reiasu2/reims-goldengate/issues) 提交反馈，附上以下两项信息即可快速定位：

1. **点击面板上的「复制诊断摘要」**：
   - 在进度卡片或报错界面直接点击 **复制诊断摘要**（按钮变成 **已复制诊断摘要** 即已写入剪贴板；也可点开 **查看技术详情** 核对）。
   - 诊断摘要包含错误原文与 `GG_*` 错误码（若有）、最后停住的子步骤（`substep`）、各阶段耗时（`timings`）与有界工具输出；SSH 会话日志流已对**当次桥接 Bearer Token、显式传入的 `sshKeyPath` 路径、供体用户名（`<user>@` 与 `/Users/<user>/`）做自动脱敏并省略超过 `12 KiB` 的超长行，且绝不读取任何 SSH 私钥文件内容**（由于该清洗针对已知会话字段而非任意报错文本中的全部自定义路径或凭据，公开发布前仍建议快速浏览一遍）。
2. **补充宿主机与虚拟机环境简况**：
   - `Reims-Go` 客户端版本、你实际安装的插件版本（如 `0.1.0-alpha.8`）以及面板顶部显示的 `reims-vgpu` **运行时** commit；
   - Windows 版本、物理显卡型号及驱动版本、宿主机总内存与当时可用内存；
   - 虚拟机分配的 CPU 核心数、内存容量、磁盘控制器（`NVMe` / `VirtIO` / `AHCI`）、显示分辨率（及是否锁定固定像素）、是否开启诊断串口日志，以及工作目录所在磁盘类型（NVMe SSD / SATA SSD / HDD）；如反馈 UI 闪烁或启动/运行时异常，请一并附上 `<vmDir>/logs/qemu.log` 与现象录屏。
