'use strict';

(function (root, factory) {
  const api = factory();
  if (typeof module === 'object' && module.exports) {
    module.exports = api;
  }
  if (root && typeof root === 'object') {
    root.GoldenGatePanel = api;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  const VM_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
  const WINDOWS_RESERVED_NAME_RE = /^(?:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)/i;
  const SSH_USER_RE = /^[A-Za-z0-9._-]+$/;
  const STEP_ORDER = ['download', 'prepare', 'assemble', 'upload', 'complete'];
  const PSP_DOWNLOAD_URL = 'https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg';
  const OP_NOT_FOUND_MARKER = 'GG_OPERATION_NOT_FOUND';
  const OP_NOT_FOUND_CODE = -32004;

  const FILE_FILTERS = {
    ipsw: 'IPSW (*.ipsw)|*.ipsw|All Files (*.*)|*.*',
    kdk: 'KDK Disk Image (*.dmg)|*.dmg|All Files (*.*)|*.*',
    manifest: 'JSON (*.json)|*.json|All Files (*.*)|*.*',
    sig: 'Signature (*.sig)|*.sig|All Files (*.*)|*.*',
    disk: 'Disk Images (*.qcow2;*.img;*.vmdk;*.raw)|*.qcow2;*.img;*.vmdk;*.raw|All Files (*.*)|*.*',
    openCore: 'OpenCore Images (*.qcow2;*.img;*.raw)|*.qcow2;*.img;*.raw|All Files (*.*)|*.*',
  };

  const MESSAGES = {
    'zh-CN': {
      title: 'Golden Gate (macOS 27)',
      experimentalTag: '实验性',
      targetLabel: 'macOS {version} ({build})',
      subtitle: 'macOS {version} ({build}) · 通过停机供体构建或导入已有磁盘',
      refresh: '刷新状态',
      retry: '重试',
      clear: '清除',
      useDefault: '恢复默认',
      browse: '浏览',
      notSelected: '未选择',
      pathPlaceholderFile: '输入本地文件路径或点击“浏览”',
      pathPlaceholderDir: '输入本地目录路径或点击“浏览”',
      riskTitle: '实验测试版 · 可用性较低',
      riskSummary: '实验测试版 · 可用性较低（macOS {version} / {build}）— 仅供尝鲜与测试，暂不建议日常使用',
      riskBody: '固定支持目标 macOS {version} ({build}) 与 Tahoe 供体 {donorBuild}，需准备 ≥ {minDisk} GiB 目标磁盘及 ≥ {minFree} GiB 可用空间。macOS 27 Golden Gate x86_64 混合架构仍存在已知兼容性问题（例如“系统设置”部分 SF Symbols 图标缺失）；通过「锁定启动」运行时会自动同步当前运行时 Reims GPU 驱动。',
      statusLoading: '正在检测 Golden Gate 运行时环境…',
      statusLoadFailed: '无法获取 Golden Gate 状态',
      unavailableTitle: '当前运行时暂不支持 Golden Gate',
      statusGroup: '环境与运行时状态',
      statusRuntime: '运行时支持',
      statusRuntimeReady: '已就绪 ({commit})',
      statusRuntimeReadyShort: '已就绪',
      statusRuntimeUnavailable: '不可用',
      pillRuntimeReady: '运行时 {commit}',
      pillRuntimeReadyShort: '运行时就绪',
      pillRuntimeUnavailable: '运行时不可用',
      statusKexts: 'Reims GPU 驱动包',
      statusKextsReady: '已就绪',
      statusKextsMissing: '未就绪',
      pillKextsReady: 'GPU 驱动就绪',
      pillKextsMissing: 'GPU 驱动未就绪',
      statusDonors: '可用停机供体',
      statusDonorsCount: '{n} 台可用',
      statusDonorsNone: '无可用供体',
      pillDonorsCount: '供体 {n} 台',
      pillDonorsNone: '无停机供体',
      kpiRuntime: '运行时',
      kpiKexts: 'GPU 驱动',
      kpiDonors: '停机供体',
      kpiTarget: '目标版本',
      kpiChecking: '检测中…',
      kpiDonorsNoneShort: '无可用',
      kpiDonorRec: '推荐供体 {donorBuild}',
      kpiKextsSubReady: 'Metal-over-Vulkan',
      kpiTargetSub: '{build} · ≥{minDisk}G',
      guideTitle: '快速上手教程',
      guideSubtitle: '3 步完成构建、导入与安全启动',
      guideStep1Title: '准备供体与环境',
      guideStep1Line1: '确认顶部「运行时」与「GPU 驱动」已就绪，目标分区至少留出 120 GiB 空闲空间；构建会在宿主工作目录挂载临时稀疏工作盘，无需把供体自身虚拟盘扩到 200+ GB。',
      guideStep1Line2: '在 macOS 26 Tahoe（25G342）供体安装 Xcode Command Line Tools（xcode-select --install），配置免密 SSH 与 sudo（如需自定义私钥可在下方填写本机私钥路径），用实际免密 SSH 账户跑完下方预检命令后正常关机；并准备好本地 25G342 KDK。',
      guideStep1Line3: '默认构建会自动获取固定独立版 CPython 3.14.10 与 Dortania PatcherSupportPkg 2.0.5 并在供体现场生成内核修补材料（无需在供体手动安装 Python，首次需要额外时间），后续构建自动复用本机生成缓存或已验证的手工 r44 缓存；选择 Release Manifest 时仅使用清单声明的附件。',
      guideStep1Line4: '构建期间仅在一次性隔离快照中使用临时 OpenCore 放宽 SIP/AMFI 权限以完成目标盘 firmlink 装配，结束后立即销毁，不会改动供体原盘、原 OpenCore 或原始 SIP 设置。',
      guideStep2Title: '构建或导入',
      guideStep2BuildLabel: '从供体构建：',
      guideStep2BuildDesc: '选择供体、本地 KDK（或复用缓存）与自动下载或本地 26B131 IPSW → 填名称 → 点「开始构建」并保持面板打开；也可在终端前台直接运行 reims-goldengate.exe。',
      guideStep2ImportLabel: '导入已有磁盘：',
      guideStep2ImportDesc: '无需供体、PSP 与 KDK，填名称 → 选磁盘与 OpenCore / EFI → 点「导入已有磁盘」（同样支持终端前台 reims-goldengate.exe import）。',
      guideStep3Title: '安全启动与维护',
      guideStep3Line1: '完成后请在本页「已安装的锁定虚拟机」中点「锁定启动」（勿从主界面直接启动）。',
      guideStep3Line2: '宿主机升级运行时后，点「锁定启动」会自动同步新 GPU 驱动；若引导异常，点「修复引导」即可恢复。',
      guideKdkTitle: 'KDK 获取教程（Kernel_Debug_Kit_26.7.3_build_25G342.dmg）',
      guideKdkStep1Pre: '登录 Apple 开发者下载页 ',
      guideKdkStep1Post: '（免费 Apple 账号即可）。',
      guideKdkStep2Pre: '搜索 ',
      guideKdkStep2Mid1: '，确认构建号为 ',
      guideKdkStep2Mid2: '，下载 ',
      guideKdkStep2Post: '。',
      guideKdkStep3Pre: '回到本页「本地 Tahoe KDK」栏点击「浏览」选中该 ',
      guideKdkStep3Post: ' 即可（插件不会自动下载 KDK）。',
      guideSshTitle: '供体免密 SSH、sudo 与工具链配置教程（仅「从供体构建」需要）',
      guideSshStep1Lead: '开启远程登录：',
      guideSshStep1Pre: '启动供体 macOS 26 Tahoe（',
      guideSshStep1Post: '），打开「系统设置 → 通用 → 共享 → 远程登录」。',
      guideSshStep2Lead: '生成 Windows SSH 公钥',
      guideSshStep2Desc: '（若已有密钥可跳过，不要设密码口令）：',
      guideSshStep3Lead: '写入供体免密公钥：',
      guideSshStep3Pre: '将 ',
      guideSshPubKeyPath: 'C:\\Users\\<用户名>\\.ssh\\id_ed25519.pub',
      guideSshStep3Mid: ' 的整行内容追加到供体 macOS 的 ',
      guideSshStep3Post: '，并在供体终端执行：',
      guideSshStep4Lead: '配置免密 sudo：',
      guideSshStep4Pre: '在供体 macOS 终端执行以下命令：',
      guideSshStep5Lead: '安装 Xcode Command Line Tools：',
      guideSshStep5Desc: '只需在供体安装 Xcode Command Line Tools（插件会自动获取固定独立版 CPython 3.14.10，无需手动安装 Python）：',
      guideSshStep6Lead: 'SSH 预检后正常关机：',
      guideSshStep6Pre: '用实际免密 SSH 账户运行下列检查命令并确认全部通过，随后将供体',
      guideSshStep6Strong: '正常关机',
      guideSshStep6Post: '（不要挂起，且弹出安装盘；构建仅在一次性隔离快照中运行，不会改动供体原盘、原 OpenCore 或原始 SIP 设置）：',
      guideFootnote: '提示：当前为实验测试版，macOS 27 混合环境存在已知小瑕疵（如「系统设置」侧边栏部分图标缺失），仅供尝鲜与测试。',
      statusTargetSpec: '目标规格',
      statusTargetSpecValue: 'macOS {version} ({build}) · 供体 {donorBuild} · 磁盘 ≥ {minDisk} GiB · 空间 ≥ {minFree} GiB',
      lockedVMsTitle: '已安装的锁定自定义 OpenCore 虚拟机',
      lockedVMsHint: '在主仓支持锁定保护前，请通过此处安全启动，可防止自定义 OpenCore 引导镜像被覆盖。',
      launchSafely: '锁定启动',
      launching: '正在启动…',
      vmStateRunning: '运行中',
      vmStateStopped: '已停机',
      vmBuildTag: '构建 {build}',
      vmTampered: '引导被覆盖 · 启动时自动恢复',
      vmBackupProtected: '已受备份保护',
      vmNoBackup: '未建备份',
      vmGPUSyncNeeded: '启动时自动同步 GPU 驱动',
      vmGPUSyncNeededTitle: '虚拟机内的 Reims GPU 驱动与当前运行时不一致，点击「锁定启动」时会自动同步，无需手动操作。',
      syncGPUDriver: '同步 GPU 驱动',
      syncingGPUDriver: '同步中…',
      syncGPUSucceeded: '已将虚拟机 {name} 的 Reims GPU 驱动同步至当前运行时 {commit}。',
      syncGPUSucceededNoCommit: '已将虚拟机 {name} 的 Reims GPU 驱动同步至当前运行时。',
      syncGPUFailed: '同步虚拟机 {name} 的 GPU 驱动失败：{err}',
      launchSucceeded: '虚拟机 {name} 已通过锁定模式安全启动。',
      launchRestoredSucceeded: '检测到引导镜像曾被覆盖，已自动恢复锁定 OpenCore 并启动虚拟机 {name}',
      launchGPUSyncedSucceeded: '已自动同步当前运行时 Reims GPU 驱动并启动虚拟机 {name}。',
      launchRestoredAndGPUSyncedSucceeded: '检测到引导镜像曾被覆盖，已自动恢复锁定 OpenCore、同步当前运行时 Reims GPU 驱动并启动虚拟机 {name}。',
      launchFailed: '启动虚拟机 {name} 失败：{err}',
      repairBoot: '修复引导',
      repairingBoot: '正在修复…',
      repairApply: '应用修复',
      repairCancel: '取消',
      repairHint: '选择 OpenCore 镜像（如 opencore-apfs.img）或 EFI 目录以重建锁定引导；若已有备份也可留空直接从备份恢复。',
      repairHintNoBackup: '当前尚未建立锁定备份，请选择 OpenCore 镜像或 EFI 目录以修复并建立备份。',
      repairOpenCoreLabel: 'OpenCore 镜像（.qcow2 / .img / .raw）',
      repairEFILabel: 'EFI 目录',
      repairInjectGPU: '注入当前运行时 Reims GPU 驱动',
      repairSucceeded: '已修复虚拟机 {name} 的锁定 OpenCore 引导。',
      repairFailed: '修复虚拟机 {name} 引导失败：{err}',
      tabBuild: '从供体构建',
      tabImport: '导入已有磁盘',
      sectionBasics: '基本信息与目标目录',
      fieldName: '虚拟机名称',
      fieldNameHint: '1–64 个字母、数字、点、下划线或连字符，不能以句点结尾。',
      errNameInvalid: '名称需为 1–64 个字母、数字、点、下划线或连字符，且不能以句点开头或结尾。',
      errNameReserved: '不能使用 Windows 保留设备名（如 CON、PRN、AUX、NUL、COM1–9、LPT1–9）。',
      errNameSameAsDonor: '目标虚拟机名称不能与所选供体虚拟机相同。',
      fieldTargetDir: '目标目录',
      fieldTargetDirDefault: '默认保存在 Reims 虚拟机目录中',
      sectionBuildInputs: '供体与系统镜像',
      donorEmptyTitle: '未找到停机的供体虚拟机',
      donorEmptyDesc: '请先准备一台处于停机状态的 macOS 供体虚拟机，或直接切换到“导入已有磁盘”模式。',
      switchToImport: '切换导入磁盘',
      fieldDonor: '供体虚拟机',
      fieldDonorDesc: '用于离线装配 macOS 27 系统盘的停机供体（推荐供体版本 {donorBuild}）。',
      fieldSSHUser: 'SSH 用户名（可选覆盖）',
      fieldSSHUserDescDefault: '留空将使用供体已保存的默认 SSH 用户名。',
      fieldSSHUserDescSaved: '留空将使用供体已保存用户名：{user}',
      errSSHUserInvalid: 'SSH 用户名仅支持字母、数字、点、下划线或连字符。',
      fieldSSHKeyPath: '本机 SSH 私钥路径（可选）',
      fieldSSHKeyPathDesc: '留空则使用 OpenSSH 默认密钥或 ssh-agent；仅传入本地文件路径，不会读取私钥内容。',
      fieldSSHKeyPathPlaceholder: 'C:\\Users\\<user>\\.ssh\\id_ed25519',
      fieldDownloadIPSW: '自动下载 macOS 27 IPSW',
      fieldDownloadIPSWDesc: '开启后由构建流程自动下载并校验所需 IPSW，否则使用下方选择的本地 IPSW。',
      fieldIPSW: '本地 IPSW 固件',
      fieldIPSWDesc: '选择本地 macOS 27 Restore IPSW，或留空以使用已缓存文件。',
      inspectIPSW: '检查 IPSW',
      inspectingIPSW: '检查中…',
      ipswValid: '受支持的 IPSW：macOS {version} ({build}) · {size}',
      ipswInvalid: '不支持的 IPSW：macOS {version} ({build}) {reason}',
      ipswError: '检查 IPSW 失败：{err}',
      fieldKDK: '本地 Tahoe KDK',
      fieldKDKDesc: '需本地提供 Tahoe {donorBuild} KDK（Kernel_Debug_Kit_26.7.3_build_25G342.dmg，可从 Apple Developer Downloads 获取），或提前预置在插件缓存目录中；构建流程不会自动下载 KDK。',
      kdkCachedLabel: '已检测到缓存 KDK（留空即可直接使用，或浏览选择本地 DMG 覆盖）：',
      kdkCachePathLabel: '预期缓存路径（可放入此处后点刷新，或直接在下方选择本地 DMG）：',
      errKDKRequired: '未检测到缓存 KDK，请选择本地 Tahoe {donorBuild} KDK (.dmg) 文件。',
      sourceInputsManualTitle: '已验证手工 r44 源材料',
      sourceInputsManualBody: '已验证完整手工原版 r44 材料，构建时将直接复用，跳过供体现场生成。',
      sourceInputsGeneratedTitle: '本机生成缓存已就绪',
      sourceInputsGeneratedBody: '本机已有完整生成缓存组，已就绪，构建时将核对所选供体身份后复用。',
      sourceInputsOnDonorTitle: '将由 Tahoe 供体自动生成修补材料',
      sourceInputsOnDonorBody: '首次构建会自动获取固定独立版 CPython 3.14.10 与 Dortania PatcherSupportPkg 2.0.5，并在 Tahoe 供体一次性隔离快照中生成内核修补材料（不改动供体原盘与原始 SIP 设置）。请先在供体安装 Xcode Command Line Tools。首次构建需要额外时间。',
      sourceInputsUnknownTitle: '尚未完成源材料检查',
      sourceInputsUnknownBody: '插件数据目录暂不可用或尚未完成检查，请确认宿主数据目录配置后点刷新；实际构建时将再次核验。',
      sourceInputsLegacyTitle: '当前后端未报告生成能力',
      sourceInputsLegacyBody: '当前后端未报告生成能力，旧版可能仍需要手工文件。',
      sourceInputsPspCachedNote: '已命中本地 PatcherSupportPkg 2.0.5 缓存，构建时将校验后直接复用。',
      sourceInputsLegacyUnverifiedHint: '发现旧目录文件，构建时将校验，未通过会自动转供体现场生成。',
      sourceInputsDirLabel: '源材料目录：',
      sourceInputsDirMissing: '未能确定插件数据目录路径，请检查 Reims-Go 宿主数据目录配置后点刷新，或在终端使用 --data-dir 指定插件目录。',
      sourceInputsMissingLabel: '缺失文件：',
      sourceInputsErrorToggle: '查看目录检查诊断',
      sourceInputsPspLabel: 'Dortania PSP 2.0.5 官方地址（可选中复制）：',
      sectionAdvanced: '高级选项（自定义 Release Manifest）',
      fieldReleaseManifest: 'Release Manifest JSON',
      fieldReleaseManifestDesc: '可选：提供自定义构建发布清单（仅使用清单声明的附件）。留空时走默认构建：优先复用已验证的 cache/source-inputs/ 或本机生成缓存，否则自动下载 PSP 2.0.5 并在 Tahoe 供体现场生成。',
      fieldReleaseSig: 'Manifest 签名文件（.sig）',
      fieldReleaseSigDesc: '使用自定义 Manifest 时默认需要配套签名文件。',
      errReleaseSigRequired: '已选择自定义 Release Manifest，请提供签名文件或开启“允许未签名 Manifest”。',
      fieldAllowUnsigned: '允许未签名 Manifest',
      fieldAllowUnsignedDesc: '仅用于本地开发调试，跳过 Manifest 签名校验。',
      sectionStorage: '存储与工作目录',
      fieldDiskSize: '目标磁盘大小',
      fieldDiskSizeHint: '最小 {min} GiB，推荐 128 GiB 或 256 GiB。',
      errDiskSizeInvalid: '磁盘大小不能小于 {min} GiB。',
      fieldWorkDir: '临时工作目录',
      fieldWorkDirDefault: '默认使用系统临时目录（建议至少保留 {minFree} GiB 可用空间）。',
      sectionImportFiles: '已有磁盘与引导文件',
      fieldImportDisk: '系统磁盘镜像（必选）',
      fieldImportDiskDesc: '选择已构建好的 macOS 27 磁盘文件（.qcow2 / .img / .vmdk / .raw）。',
      errImportDiskRequired: '请选择系统磁盘镜像文件。',
      fieldOpenCore: 'OpenCore 引导镜像',
      fieldOpenCoreDesc: '选择 OpenCore 镜像（.qcow2 / .img / .raw），需与下方 EFI 目录至少选择一项（均支持导入时注入 Reims GPU 驱动）。',
      errImportBootRequired: '请至少选择 OpenCore 引导镜像或 EFI 目录之一。',
      fieldOVMFDir: '配套 OVMF 目录（可选）',
      fieldOVMFDirRequired: '配套 OVMF 目录（必选）',
      fieldOVMFDirDesc: '可选：指定与 OpenCore 镜像配套的 OVMF 固件目录。',
      fieldOVMFDirRequiredDesc: '使用已有 OpenCore 镜像且未通过 EFI 目录重建时，必须选择配套的 OVMF 固件目录。',
      errImportOVMFRequired: '已选择 OpenCore 引导镜像，请提供配套的 OVMF 目录，或改用 EFI 目录并开启 Reims GPU 驱动注入重建。',
      fieldEFIDir: 'EFI 目录',
      fieldEFIDirDesc: '选择包含 OpenCore 引导文件的 EFI 目录（选择后支持在导入时注入 Reims GPU 驱动）。',
      fieldImportIPSW: '源 IPSW 固件（可选）',
      fieldImportIPSWDesc: '可选：选择对应的 macOS 27 IPSW 以校验版本并记录来源文件名。',
      sectionHardware: '硬件与启动配置',
      hardwareSummaryGPUOn: 'GPU 驱动',
      hardwareSummaryGPUOff: '未注入 GPU',
      hardwareSummaryFmt: '{cpus} 核 · {mem} GB · {res} · {gpu}',
      fieldCPUs: 'CPU 核心数',
      fieldCPUsDesc: '宿主共 {total} 个逻辑线程，建议分配 {rec} 核。',
      unitCores: '核',
      fieldMemory: '内存容量',
      fieldMemoryDesc: '宿主总内存 {total} GB，建议分配 {rec} GB。',
      fieldResolution: '显示分辨率',
      fieldGPU: '图形适配器',
      fieldGPUAuto: '自动选择最佳 GPU',
      fieldInjectGPU: '注入 Reims GPU 驱动（kext）',
      fieldInjectGPUDesc: '自动注入预构建的 Reims Metal-over-Vulkan GPU 驱动包。',
      fieldInjectGPUNoKexts: '未检测到预构建 GPU 驱动包，当前不可启用。',
      fieldInjectGPUNeedsEFI: '导入模式下需先选择 OpenCore 镜像或 EFI 目录后方可注入 GPU 驱动。',
      fieldStartAfter: '注册完成后立即启动',
      fieldStartAfterDesc: '默认关闭，建议先确认配置后再通过“锁定启动”手动启动。',
      submitBuild: '开始构建 macOS 27',
      submitImport: '导入 macOS 27 虚拟机',
      runningBuild: '正在构建 {name}…',
      runningImport: '正在导入 {name}…',
      keepOpenHint: '构建期间请保持本页面打开，避免宿主回收后台进程。',
      cancelTask: '取消',
      cancelingTask: '正在取消…',
      stepDownload: '下载',
      stepPrepare: '准备',
      stepAssemble: '构建',
      stepUpload: '导入',
      stepComplete: '完成',
      canceledTitle: '已取消 {name}',
      canceledDesc: '操作已中止，你可以调整参数后重新开始。',
      interruptedTitle: '任务已中断：{name}',
      interruptedDefaultDesc: '任务进程已退出或连接中断，最终结果未记录。请先检查虚拟机列表和目标目录，再从本面板或终端运行 reims-goldengate.exe 重试。',
      interruptedNotFoundDesc: '未找到正在轮询的任务（{id}），后台进程可能已退出或重启。请先检查虚拟机列表，再从本面板或终端运行 reims-goldengate.exe 重试。',
      interruptedMeta: '任务 ID：{id} · 最后阶段：{step} ({progress}%)',
      backToEdit: '返回编辑重试',
      rawDetailsToggle: '查看技术详情',
      resultTitle: '虚拟机 {name} 已准备就绪',
      resultDir: '目录',
      resultDisk: '磁盘',
      resultOpenCore: 'OpenCore',
      resultEFI: 'EFI',
      newOperation: '新建',
      startFailedTitle: '虚拟机已创建，但自动启动失败',
      retryStart: '重试启动',
      retryingStart: '正在启动…',
      startSucceeded: '虚拟机 {name} 已成功启动。',
      footerReadyBuild: '将通过所选停机供体构建并注册新虚拟机。',
      footerReadyImport: '将注册已有磁盘并生成虚拟机配置。',
      footerRunning: '任务正在执行中…',
      footerCanceling: '正在取消当前任务…',
      footerUnsupported: '当前运行时暂不支持 Golden Gate，请先检查环境状态。',
      footerSourceInputsBlocked: '缺少默认构建源材料，请补齐文件后刷新，或改用 Release Manifest / 导入已有磁盘。',
      footerKDKRequired: '未检测到缓存 KDK，请先选择本地 Tahoe {donorBuild} KDK (.dmg)。',
      footerBlocked: '请先完善上方必填项或修复校验错误。',
      footerError: '上次操作失败，请查看上方报错详情后重试。',
      footerErrorWithSummary: '操作失败（请查看上方详情）：{err}',
      footerInterrupted: '上次任务已中断，请查看上方说明后重试。',
      footerInterruptedWithSummary: '任务已中断（请查看上方说明）：{err}',
      pickTargetDirTitle: '选择虚拟机目标目录',
      pickSSHKeyTitle: '选择本机 SSH 私钥文件',
      pickWorkDirTitle: '选择构建临时工作目录',
      pickIPSWTitle: '选择 macOS 27 IPSW 文件',
      pickKDKTitle: '选择本地 KDK 镜像 (.dmg)',
      pickManifestTitle: '选择 Release Manifest (.json)',
      pickSigTitle: '选择 Release Manifest 签名 (.sig)',
      pickDiskTitle: '选择系统磁盘镜像',
      pickOpenCoreTitle: '选择 OpenCore 引导镜像',
      pickEFITitle: '选择 EFI 目录',
      pickOVMFTitle: '选择配套 OVMF 目录',
    },
    'en-US': {
      title: 'Golden Gate (macOS 27)',
      experimentalTag: 'Experimental',
      targetLabel: 'macOS {version} ({build})',
      subtitle: 'macOS {version} ({build}) · Build from a stopped donor or import an existing disk',
      refresh: 'Refresh',
      retry: 'Retry',
      clear: 'Clear',
      useDefault: 'Use Default',
      browse: 'Browse',
      notSelected: 'Not selected',
      pathPlaceholderFile: 'Enter a local file path or click Browse',
      pathPlaceholderDir: 'Enter a local folder path or click Browse',
      riskTitle: 'Experimental Alpha · Low Usability',
      riskSummary: 'Experimental Alpha · Low Usability (macOS {version} / {build}) — for testing only; not for daily use',
      riskBody: 'Pinned to macOS {version} ({build}) with Tahoe donor {donorBuild}; requires ≥ {minDisk} GiB disk and ≥ {minFree} GiB free space. Known macOS 27 Golden Gate x86_64 hybrid quirks apply (e.g., missing SF Symbols in System Settings). Launching via “Launch Safely” automatically syncs active runtime Reims GPU kexts.',
      statusLoading: 'Checking Golden Gate runtime environment…',
      statusLoadFailed: 'Failed to load Golden Gate status',
      unavailableTitle: 'Current runtime does not support Golden Gate',
      statusGroup: 'Environment & Runtime',
      statusRuntime: 'Runtime Support',
      statusRuntimeReady: 'Ready ({commit})',
      statusRuntimeReadyShort: 'Ready',
      statusRuntimeUnavailable: 'Unavailable',
      pillRuntimeReady: 'Runtime {commit}',
      pillRuntimeReadyShort: 'Runtime Ready',
      pillRuntimeUnavailable: 'Runtime N/A',
      statusKexts: 'Reims GPU Kexts',
      statusKextsReady: 'Ready',
      statusKextsMissing: 'Unavailable',
      pillKextsReady: 'GPU Kexts Ready',
      pillKextsMissing: 'GPU Kexts Missing',
      statusDonors: 'Available Stopped Donors',
      statusDonorsCount: '{n} available',
      statusDonorsNone: 'None available',
      pillDonorsCount: '{n} Donor(s)',
      pillDonorsNone: 'No Donors',
      kpiRuntime: 'Runtime',
      kpiKexts: 'GPU Kexts',
      kpiDonors: 'Stopped Donors',
      kpiTarget: 'Target',
      kpiChecking: 'Checking…',
      kpiDonorsNoneShort: 'None',
      kpiDonorRec: 'Rec. {donorBuild}',
      kpiKextsSubReady: 'Metal-over-Vulkan',
      kpiTargetSub: '{build} · ≥{minDisk}G',
      guideTitle: 'Quick Start Guide',
      guideSubtitle: '3 steps to build, import & launch',
      guideStep1Title: 'Prepare Donor & Environment',
      guideStep1Line1: 'Make sure Runtime and GPU Kexts show ready above, with at least 120 GiB free space on the target drive; builds attach a temporary sparse scratch disk in the host work directory, so you do not need to expand the donor VM disk to 200+ GB.',
      guideStep1Line2: 'On your macOS 26 Tahoe (25G342) donor, install Xcode Command Line Tools (xcode-select --install), configure passwordless SSH & sudo (optionally specify a local SSH private key path below), run the precheck command below via the actual SSH account, then shut down cleanly; also prepare the local 25G342 KDK.',
      guideStep1Line3: 'Default builds automatically fetch pinned standalone CPython 3.14.10 and Dortania PatcherSupportPkg 2.0.5 to build kernel repairs on the donor (no manual Python install on the donor required; first build takes longer), and reuse the local generated cache or verified manual r44 cache on subsequent runs. A Release Manifest uses only its declared assets.',
      guideStep1Line4: 'During build, a one-time isolated snapshot boots with a temporary OpenCore to relax SIP/AMFI only for target disk firmlink assembly and is destroyed immediately afterward — your original donor disk, OpenCore image, and SIP settings are never modified.',
      guideStep2Title: 'Build or Import',
      guideStep2BuildLabel: 'Build from Donor: ',
      guideStep2BuildDesc: 'pick your stopped donor, local KDK (or cached), and auto-download or local 26B131 IPSW → enter a name → click Build and keep this panel open, or run reims-goldengate.exe in a foreground terminal.',
      guideStep2ImportLabel: 'Import Existing Disk: ',
      guideStep2ImportDesc: 'skips donor, PSP, and KDK — enter a name → pick your disk and OpenCore / EFI → click Import (also available via reims-goldengate.exe import in a terminal).',
      guideStep3Title: 'Launch & Maintain',
      guideStep3Line1: 'Always launch from Safe Launch on this page (not the main VM page) to protect custom OpenCore.',
      guideStep3Line2: 'After Reims-Go runtime updates, Safe Launch auto-syncs GPU kexts; use Repair Boot if the boot image is ever damaged.',
      guideKdkTitle: 'How to get the KDK (Kernel_Debug_Kit_26.7.3_build_25G342.dmg)',
      guideKdkStep1Pre: 'Sign in to Apple Developer Downloads at ',
      guideKdkStep1Post: '.',
      guideKdkStep2Pre: 'Search for ',
      guideKdkStep2Mid1: ', verify build ',
      guideKdkStep2Mid2: ', and download ',
      guideKdkStep2Post: '.',
      guideKdkStep3Pre: 'Select the downloaded ',
      guideKdkStep3Post: ' in the Local Tahoe KDK field below (the plugin never downloads the KDK automatically).',
      guideSshTitle: 'Donor passwordless SSH, sudo & toolchain setup (Build mode only)',
      guideSshStep1Lead: 'Enable Remote Login: ',
      guideSshStep1Pre: 'Boot the macOS 26 Tahoe (',
      guideSshStep1Post: ') donor VM and enable System Settings → General → Sharing → Remote Login.',
      guideSshStep2Lead: 'Generate a Windows SSH key',
      guideSshStep2Desc: ' (skip if you already have an unencrypted key):',
      guideSshStep3Lead: 'Authorize the key in the donor: ',
      guideSshStep3Pre: 'Append the line from ',
      guideSshPubKeyPath: 'C:\\Users\\<user>\\.ssh\\id_ed25519.pub',
      guideSshStep3Mid: ' into ',
      guideSshStep3Post: ' inside macOS, then run:',
      guideSshStep4Lead: 'Allow passwordless sudo: ',
      guideSshStep4Pre: 'Run this in donor macOS Terminal:',
      guideSshStep5Lead: 'Install Xcode Command Line Tools: ',
      guideSshStep5Desc: 'Install only Xcode Command Line Tools on the donor (the plugin automatically fetches pinned standalone CPython 3.14.10; no manual Python install needed):',
      guideSshStep6Lead: 'Verify over SSH & shut down cleanly: ',
      guideSshStep6Pre: 'Run this precheck using the actual passwordless SSH account, then ',
      guideSshStep6Strong: 'shut down',
      guideSshStep6Post: ' cleanly (no suspend state, installer ejected; builds run only in a one-time isolated snapshot and never modify the original donor disk, OpenCore, or SIP settings):',
      guideFootnote: 'Note: Experimental alpha — macOS 27 hybrid guest has known quirks (e.g., missing System Settings sidebar icons). For testing only.',
      statusTargetSpec: 'Target Spec',
      statusTargetSpecValue: 'macOS {version} ({build}) · Donor {donorBuild} · Disk ≥ {minDisk} GiB · Free ≥ {minFree} GiB',
      lockedVMsTitle: 'Installed Locked Custom OpenCore VMs',
      lockedVMsHint: 'Launch from here until the main app supports lock protection, so your custom OpenCore image is not overwritten.',
      launchSafely: 'Launch Safely',
      launching: 'Starting…',
      vmStateRunning: 'Running',
      vmStateStopped: 'Stopped',
      vmBuildTag: 'Build {build}',
      vmTampered: 'Boot overwritten · Auto-restores on launch',
      vmBackupProtected: 'Backup protected',
      vmNoBackup: 'No backup',
      vmGPUSyncNeeded: 'GPU driver auto-syncs on launch',
      vmGPUSyncNeededTitle: 'Guest Reims GPU kexts differ from the active runtime and will auto-sync automatically on launch.',
      syncGPUDriver: 'Sync GPU Driver',
      syncingGPUDriver: 'Syncing…',
      syncGPUSucceeded: 'Synced Reims GPU kexts for VM {name} to active runtime {commit}.',
      syncGPUSucceededNoCommit: 'Synced Reims GPU kexts for VM {name} to active runtime.',
      syncGPUFailed: 'Failed to sync GPU driver for VM {name}: {err}',
      launchSucceeded: 'VM {name} launched safely with locked OpenCore.',
      launchRestoredSucceeded: 'Detected overwritten boot image; automatically restored locked OpenCore and started VM {name}.',
      launchGPUSyncedSucceeded: 'Automatically synced Reims GPU kexts to the active runtime and launched VM {name}.',
      launchRestoredAndGPUSyncedSucceeded: 'Detected overwritten boot image; automatically restored locked OpenCore, synced Reims GPU kexts to the active runtime, and launched VM {name}.',
      launchFailed: 'Failed to launch VM {name}: {err}',
      repairBoot: 'Repair Boot',
      repairingBoot: 'Repairing…',
      repairApply: 'Apply Repair',
      repairCancel: 'Cancel',
      repairHint: 'Pick an OpenCore image (e.g. opencore-apfs.img) or EFI directory to rebuild locked boot; leave empty to restore directly from backup if available.',
      repairHintNoBackup: 'No locked backup exists yet. Pick an OpenCore image or EFI directory to repair and create a backup.',
      repairOpenCoreLabel: 'OpenCore Image (.qcow2 / .img / .raw)',
      repairEFILabel: 'EFI Directory',
      repairInjectGPU: 'Inject current runtime Reims GPU kexts',
      repairSucceeded: 'Repaired locked OpenCore boot for VM {name}.',
      repairFailed: 'Failed to repair boot for VM {name}: {err}',
      tabBuild: 'Build from Donor',
      tabImport: 'Import Existing Disk',
      sectionBasics: 'Basics & Target Directory',
      fieldName: 'VM Name',
      fieldNameHint: '1–64 letters, numbers, dots, underscores, or hyphens; cannot end with a dot.',
      errNameInvalid: 'Name must be 1–64 alphanumeric, dot, underscore, or hyphen characters and cannot start or end with a dot.',
      errNameReserved: 'Windows reserved device names (CON, PRN, AUX, NUL, COM1–9, LPT1–9) are not allowed.',
      errNameSameAsDonor: 'Target VM name cannot match the selected donor VM.',
      fieldTargetDir: 'Target Directory',
      fieldTargetDirDefault: 'Uses default Reims VM directory',
      sectionBuildInputs: 'Donor & System Image',
      donorEmptyTitle: 'No stopped donor VM found',
      donorEmptyDesc: 'Keep an existing macOS donor VM powered off to build from it, or switch directly to “Import Existing Disk”.',
      switchToImport: 'Switch to Import',
      fieldDonor: 'Donor VM',
      fieldDonorDesc: 'Stopped donor VM used to assemble macOS 27 (recommended donor {donorBuild}).',
      fieldSSHUser: 'SSH User (Optional Override)',
      fieldSSHUserDescDefault: 'Leave blank to use the donor VM’s saved SSH username.',
      fieldSSHUserDescSaved: 'Leave blank to use saved donor username: {user}',
      errSSHUserInvalid: 'SSH username may only contain letters, digits, dots, underscores, or hyphens.',
      fieldSSHKeyPath: 'Local SSH Private Key Path (Optional)',
      fieldSSHKeyPathDesc: 'Leave blank to use OpenSSH default identities or ssh-agent; only the local file path is passed, never the key contents.',
      fieldSSHKeyPathPlaceholder: 'C:\\Users\\<user>\\.ssh\\id_ed25519',
      fieldDownloadIPSW: 'Download macOS 27 IPSW Automatically',
      fieldDownloadIPSWDesc: 'Download and verify the required IPSW automatically, or turn off to pick a local IPSW.',
      fieldIPSW: 'Local IPSW Firmware',
      fieldIPSWDesc: 'Pick a local macOS 27 Restore IPSW, or leave empty to reuse a cached file.',
      inspectIPSW: 'Inspect IPSW',
      inspectingIPSW: 'Inspecting…',
      ipswValid: 'Supported IPSW: macOS {version} ({build}) · {size}',
      ipswInvalid: 'Unsupported IPSW: macOS {version} ({build}) {reason}',
      ipswError: 'IPSW inspection failed: {err}',
      fieldKDK: 'Local Tahoe KDK',
      fieldKDKDesc: 'Provide a local Tahoe {donorBuild} KDK (Kernel_Debug_Kit_26.7.3_build_25G342.dmg from Apple Developer Downloads), or pre-place it in the plugin cache directory; KDK is not downloaded automatically.',
      kdkCachedLabel: 'Cached KDK detected (leave blank to reuse it, or browse for a local DMG to override):',
      kdkCachePathLabel: 'Expected cache path (place the DMG here and refresh, or pick a local DMG below):',
      errKDKRequired: 'No cached KDK found. Please select a local Tahoe {donorBuild} KDK (.dmg) file.',
      sourceInputsManualTitle: 'Verified manual r44 source inputs',
      sourceInputsManualBody: 'Verified complete manual r44 source inputs. The build will reuse them directly and skip on-donor generation.',
      sourceInputsGeneratedTitle: 'Local generated cache ready',
      sourceInputsGeneratedBody: 'A complete locally generated repair set is ready. The build will verify your selected donor identity and reuse it.',
      sourceInputsOnDonorTitle: 'Kernel repairs will be built on your Tahoe donor',
      sourceInputsOnDonorBody: 'The first build automatically fetches pinned standalone CPython 3.14.10 and Dortania PatcherSupportPkg 2.0.5, and builds kernel repairs in a one-time isolated snapshot of your Tahoe donor (without modifying the original donor disk or SIP settings). Install Xcode Command Line Tools on the donor first. The first build takes longer.',
      sourceInputsUnknownTitle: 'Source inputs check pending',
      sourceInputsUnknownBody: 'The plugin data directory is unavailable or has not been checked yet. Refresh after checking host data directory settings; the build will verify again.',
      sourceInputsLegacyTitle: 'Backend generation support not reported',
      sourceInputsLegacyBody: 'The current backend does not report on-donor generation support; older builds may still require manual source-inputs.',
      sourceInputsPspCachedNote: 'Local PatcherSupportPkg 2.0.5 cache detected; it will be verified and reused during build.',
      sourceInputsLegacyUnverifiedHint: 'Legacy source-inputs files were found. They will be verified during build and automatically fall back to on-donor generation if invalid.',
      sourceInputsDirLabel: 'Source Inputs Directory:',
      sourceInputsDirMissing: 'Plugin data directory path is unavailable. Check the Reims-Go host data directory setup and refresh, or pass --data-dir in the terminal CLI.',
      sourceInputsMissingLabel: 'Missing Files:',
      sourceInputsErrorToggle: 'View directory check diagnostics',
      sourceInputsPspLabel: 'Dortania PSP 2.0.5 URL (selectable):',
      sectionAdvanced: 'Advanced Options (Custom Release Manifest)',
      fieldReleaseManifest: 'Release Manifest JSON',
      fieldReleaseManifestDesc: 'Optional: provide a custom release manifest (uses only its declared assets). Leave blank for default build: reuses verified cache/source-inputs/ or local generated cache, or automatically downloads PSP 2.0.5 and builds repairs on the Tahoe donor.',
      fieldReleaseSig: 'Manifest Signature (.sig)',
      fieldReleaseSigDesc: 'Required when using a custom manifest unless unsigned is explicitly allowed.',
      errReleaseSigRequired: 'Custom Release Manifest requires a signature file unless “Allow Unsigned Manifest” is enabled.',
      fieldAllowUnsigned: 'Allow Unsigned Manifest',
      fieldAllowUnsignedDesc: 'For local testing only; skips manifest signature verification.',
      sectionStorage: 'Storage & Work Directory',
      fieldDiskSize: 'Target Disk Size',
      fieldDiskSizeHint: 'Minimum {min} GiB; 128 GiB or 256 GiB recommended.',
      errDiskSizeInvalid: 'Disk size must be at least {min} GiB.',
      fieldWorkDir: 'Work Directory',
      fieldWorkDirDefault: 'Uses system temp directory (at least {minFree} GiB free space recommended).',
      sectionImportFiles: 'Existing Disk & Boot Files',
      fieldImportDisk: 'System Disk Image (Required)',
      fieldImportDiskDesc: 'Pick an existing macOS 27 disk image (.qcow2 / .img / .vmdk / .raw).',
      errImportDiskRequired: 'Please select a system disk image.',
      fieldOpenCore: 'OpenCore Image',
      fieldOpenCoreDesc: 'Pick an OpenCore image (.qcow2 / .img / .raw). Provide OpenCore image or EFI directory (both support GPU kext injection on import).',
      errImportBootRequired: 'Provide at least an OpenCore image or an EFI directory.',
      fieldOVMFDir: 'Companion OVMF Directory (Optional)',
      fieldOVMFDirRequired: 'Companion OVMF Directory (Required)',
      fieldOVMFDirDesc: 'Optional: OVMF firmware directory paired with the OpenCore image.',
      fieldOVMFDirRequiredDesc: 'Required when importing an existing OpenCore image without rebuilding from an EFI directory.',
      errImportOVMFRequired: 'Companion OVMF directory is required for an existing OpenCore image unless rebuilding from an EFI directory with Reims GPU injection.',
      fieldEFIDir: 'EFI Directory',
      fieldEFIDirDesc: 'Pick an EFI directory containing OpenCore boot files (enables GPU kext injection on import).',
      fieldImportIPSW: 'Source IPSW Firmware (Optional)',
      fieldImportIPSWDesc: 'Optional: pick the matching macOS 27 IPSW to verify its version and record the source filename.',
      sectionHardware: 'Hardware & Launch',
      hardwareSummaryGPUOn: 'GPU Kexts',
      hardwareSummaryGPUOff: 'No GPU Kexts',
      hardwareSummaryFmt: '{cpus} cores · {mem} GB · {res} · {gpu}',
      fieldCPUs: 'CPU Cores',
      fieldCPUsDesc: 'Host has {total} logical threads; {rec} cores recommended.',
      unitCores: 'cores',
      fieldMemory: 'Memory',
      fieldMemoryDesc: 'Host has {total} GB RAM; {rec} GB recommended.',
      fieldResolution: 'Display Resolution',
      fieldGPU: 'Graphics Adapter',
      fieldGPUAuto: 'Auto-select best GPU',
      fieldInjectGPU: 'Inject Reims GPU Kexts',
      fieldInjectGPUDesc: 'Inject prebuilt Reims Metal-over-Vulkan GPU drivers automatically.',
      fieldInjectGPUNoKexts: 'Prebuilt GPU kexts are not ready in this runtime.',
      fieldInjectGPUNeedsEFI: 'GPU kext injection in import mode requires selecting an OpenCore image or an EFI directory.',
      fieldStartAfter: 'Start VM Immediately After Registration',
      fieldStartAfterDesc: 'Off by default so you can review settings and launch safely afterwards.',
      submitBuild: 'Build macOS 27 VM',
      submitImport: 'Import macOS 27 VM',
      runningBuild: 'Building {name}…',
      runningImport: 'Importing {name}…',
      keepOpenHint: 'Keep this panel open during the build so the host keeps the plugin active.',
      cancelTask: 'Cancel',
      cancelingTask: 'Canceling…',
      stepDownload: 'Download',
      stepPrepare: 'Prepare',
      stepAssemble: 'Assemble',
      stepUpload: 'Import',
      stepComplete: 'Complete',
      canceledTitle: 'Canceled {name}',
      canceledDesc: 'Operation was canceled. Adjust settings and try again when ready.',
      interruptedTitle: 'Interrupted {name}',
      interruptedDefaultDesc: 'The operation process exited or disconnected before recording a final result. Check the VM list and target directory, then retry from this panel or run reims-goldengate.exe in a terminal.',
      interruptedNotFoundDesc: 'Operation "{id}" was no longer found on the sidecar. Check the VM list, then retry from this panel or run reims-goldengate.exe in a terminal.',
      interruptedMeta: 'Operation ID: {id} · Last step: {step} ({progress}%)',
      backToEdit: 'Back to Edit',
      rawDetailsToggle: 'Technical Details',
      resultTitle: 'VM {name} is ready',
      resultDir: 'Directory',
      resultDisk: 'Disk',
      resultOpenCore: 'OpenCore',
      resultEFI: 'EFI',
      newOperation: 'New',
      startFailedTitle: 'VM was created, but auto-start failed',
      retryStart: 'Retry Start',
      retryingStart: 'Starting…',
      startSucceeded: 'VM {name} started successfully.',
      footerReadyBuild: 'Builds and registers a new VM using the selected stopped donor.',
      footerReadyImport: 'Registers the existing disk image as a new Reims VM.',
      footerRunning: 'An operation is currently running…',
      footerCanceling: 'Canceling current operation…',
      footerUnsupported: 'Current runtime does not support Golden Gate. Check environment status above.',
      footerSourceInputsBlocked: 'Default build source inputs are missing. Add the listed files and refresh, or use a Release Manifest or Import mode.',
      footerKDKRequired: 'No cached KDK found. Select a local Tahoe {donorBuild} KDK (.dmg) file first.',
      footerBlocked: 'Complete required fields or resolve validation errors above.',
      footerError: 'Last operation failed. Review the error details above and retry.',
      footerErrorWithSummary: 'Failed (see details above): {err}',
      footerInterrupted: 'Last operation was interrupted. Review the details above and retry.',
      footerInterruptedWithSummary: 'Interrupted (see details above): {err}',
      pickTargetDirTitle: 'Choose VM Target Directory',
      pickSSHKeyTitle: 'Choose Local SSH Private Key File',
      pickWorkDirTitle: 'Choose Build Work Directory',
      pickIPSWTitle: 'Choose macOS 27 IPSW File',
      pickKDKTitle: 'Choose Local KDK Image (.dmg)',
      pickManifestTitle: 'Choose Release Manifest (.json)',
      pickSigTitle: 'Choose Release Signature (.sig)',
      pickDiskTitle: 'Choose System Disk Image',
      pickOpenCoreTitle: 'Choose OpenCore Image',
      pickEFITitle: 'Choose EFI Directory',
      pickOVMFTitle: 'Choose Companion OVMF Directory',
    },
  };

  function trimPath(value) {
    return String(value || '').trim();
  }

  function normalizeLocale(raw) {
    if (typeof raw === 'string' && raw.toLowerCase().startsWith('zh')) {
      return 'zh-CN';
    }
    return 'en-US';
  }

  function translate(locale, key, vars) {
    const lang = normalizeLocale(locale);
    const dict = MESSAGES[lang] || MESSAGES['en-US'];
    let text = dict[key] !== undefined ? dict[key] : (MESSAGES['en-US'][key] || key);
    if (vars && typeof vars === 'object') {
      for (const k of Object.keys(vars)) {
        text = text.split(`{${k}}`).join(String(vars[k] ?? ''));
      }
    }
    return text;
  }

  function formatBytes(bytes) {
    const n = Number(bytes);
    if (!Number.isFinite(n) || n <= 0) return '0 B';
    if (n >= 1e9) return `${(n / 1e9).toFixed(2)} GB`;
    if (n >= 1e6) return `${(n / 1e6).toFixed(1)} MB`;
    if (n >= 1e3) return `${(n / 1e3).toFixed(1)} KB`;
    return `${Math.round(n)} B`;
  }

  function recommendedCPUs(host) {
    const total = Math.max(Number(host?.logicalCPUs) || 4, 1);
    if (total <= 2) return total;
    if (total <= 4) return 2;
    if (total <= 8) return 4;
    if (total <= 16) return Math.min(8, Math.floor(total / 2));
    return Math.min(12, Math.floor(total / 2));
  }

  function recommendedMemoryGB(host) {
    const total = Math.max(Number(host?.totalRAMGB) || 16, 4);
    if (total <= 8) return 4;
    if (total <= 16) return 8;
    if (total <= 32) return 16;
    return 16;
  }

  function memoryMaxGB(host) {
    const total = Math.max(Number(host?.totalRAMGB) || 16, 8);
    return Math.max(4, Math.floor(total * 0.85));
  }

  function validateVMName(name, options) {
    const trimmed = String(name || '').trim();
    if (!trimmed || !VM_NAME_RE.test(trimmed) || trimmed.endsWith('.')) {
      return 'invalid';
    }
    if (WINDOWS_RESERVED_NAME_RE.test(trimmed)) {
      return 'reserved';
    }
    if (options && options.mode === 'build' && options.donorName) {
      if (trimmed.toLowerCase() === String(options.donorName).trim().toLowerCase()) {
        return 'sameAsDonor';
      }
    }
    return '';
  }

  function validateSSHUser(sshUser, mode) {
    if (mode !== 'build') return '';
    const trimmed = String(sshUser || '').trim();
    if (!trimmed) return '';
    return SSH_USER_RE.test(trimmed) ? '' : 'invalid';
  }

  function normalizeOperationStatus(raw) {
    if (raw === 'failed') return 'error';
    if (
      raw === 'done'
      || raw === 'error'
      || raw === 'canceled'
      || raw === 'interrupted'
      || raw === 'running'
      || raw === 'canceling'
    ) {
      return raw;
    }
    return '';
  }

  function isActiveOperationStatus(status) {
    return status === 'running' || status === 'canceling';
  }

  function isTerminalOperationStatus(status) {
    return status === 'done' || status === 'error' || status === 'canceled' || status === 'interrupted';
  }

  function isOperationNotFoundError(err, operationId) {
    const opId = String(operationId || '').trim();
    if (!err || !opId) return false;
    const code = typeof err.code === 'number'
      ? err.code
      : (typeof err.errorCode === 'number' ? err.errorCode : null);
    if (code === OP_NOT_FOUND_CODE) return true;
    const msg = typeof err === 'string' ? err : (err.message ? String(err.message) : String(err));
    return msg.includes(OP_NOT_FOUND_MARKER) && msg.includes(`operation "${opId}" not found`);
  }

  function resolveSourceInputsMode(status) {
    if (!status || typeof status.sourceInputsMode !== 'string' || !status.sourceInputsMode.trim()) {
      return 'legacy';
    }
    const mode = status.sourceInputsMode.trim();
    if (
      mode === 'manual-r44'
      || mode === 'generated-candidate'
      || mode === 'on-donor'
      || mode === 'unknown'
    ) {
      return mode;
    }
    return 'unknown';
  }

  function validateForm(state) {
    const status = state.status;
    const minDiskGiB = status && status.minDiskSizeGiB > 0 ? status.minDiskSizeGiB : 80;
    const kextsReady = Boolean(status && status.prebuiltKextsReady);
    const supported = Boolean(status && status.supported && !state.statusError);
    const opStatus = state.operation ? normalizeOperationStatus(state.operation.status) : '';
    const isRunning = isActiveOperationStatus(opStatus);

    const nameError = validateVMName(state.name, { mode: state.mode, donorName: state.donorName });
    const sshUserError = validateSSHUser(state.sshUser, state.mode);
    const hasManifest = Boolean(trimPath(state.releaseManifestPath));
    const hasSig = Boolean(trimPath(state.releaseSigPath));
    const releaseSigError = (state.mode === 'build' && hasManifest && !state.allowUnsignedRelease && !hasSig)
      ? 'required'
      : '';
    const diskNum = Number(state.diskSizeGiB);
    const diskSizeError = (state.mode === 'build' && (!Number.isFinite(diskNum) || diskNum < minDiskGiB))
      ? 'tooSmall'
      : '';

    const sourceInputsMode = resolveSourceInputsMode(status);
    const showSourceInputsNotice = state.mode === 'build' && !hasManifest;
    const sourceInputsBlocked = false;
    const kdkRequired = state.mode === 'build'
      && !trimPath(state.kdkPath)
      && !(status && status.cachedKDKPresent === true);

    const hasIpsw = Boolean(trimPath(state.ipswPath));
    const hasImportDisk = Boolean(trimPath(state.diskPath));
    const hasOpenCore = Boolean(trimPath(state.openCorePath));
    const hasEfiDir = Boolean(trimPath(state.efiDir));
    const hasOvmfDir = Boolean(trimPath(state.ovmfDir));
    const hasImportBoot = hasOpenCore || hasEfiDir;
    const willRebuildFromEFI = hasEfiDir && Boolean(state.importInjectGPU) && kextsReady;
    const ovmfRequired = state.mode === 'import' && hasOpenCore && !willRebuildFromEFI;
    const importDiskError = (state.mode === 'import' && state.importTouched && !hasImportDisk) ? 'required' : '';
    const importBootError = (state.mode === 'import' && state.importTouched && !hasImportBoot) ? 'required' : '';
    const importOvmfError = (ovmfRequired && !hasOvmfDir) ? 'required' : '';

    let canSubmit = false;
    if (supported && !state.statusLoading && !isRunning && !nameError) {
      if (state.mode === 'build') {
        const ipswOk = Boolean(state.downloadIPSW) || state.ipswInfo === null || Boolean(state.ipswInfo.supported);
        const gpuInjectOk = !state.buildInjectGPU || kextsReady;
        canSubmit = Boolean(state.donorName)
          && !kdkRequired
          && !sshUserError
          && !releaseSigError
          && !diskSizeError
          && ipswOk
          && gpuInjectOk;
      } else {
        const gpuInjectOk = !state.importInjectGPU || (hasImportBoot && kextsReady);
        const importIpswOk = !hasIpsw || state.ipswInfo === null || Boolean(state.ipswInfo.supported);
        canSubmit = hasImportDisk && hasImportBoot && !importOvmfError && gpuInjectOk && importIpswOk;
      }
    }

    return {
      canSubmit,
      supported,
      isRunning,
      kextsReady,
      minDiskGiB,
      sourceInputsMode,
      showSourceInputsNotice,
      sourceInputsBlocked,
      kdkRequired,
      nameError,
      sshUserError,
      releaseSigError,
      diskSizeError,
      importDiskError,
      importBootError,
      ovmfRequired,
      importOvmfError,
    };
  }

  function buildInvokeArgs(state, operationId) {
    const status = state.status || {};
    const kextsReady = Boolean(status.prebuiltKextsReady);
    const trimmedName = String(state.name || '').trim();
    const cpus = Math.max(1, Math.round(Number(state.cpus) || 4));
    const memGB = Math.max(4, Math.round(Number(state.memGB) || 8));
    const shared = {
      operationId,
      dataRoot: '',
      name: trimmedName,
      targetDir: trimPath(state.targetDir),
      cpus,
      memory: `${memGB}G`,
      resolution: state.resolution || '1920x1080',
      gpu: state.gpu || 'auto',
      start: Boolean(state.startAfter),
    };

    if (state.mode === 'build') {
      const hasManifest = Boolean(trimPath(state.releaseManifestPath));
      const sshKeyPath = trimPath(state.sshKeyPath);
      const buildArgs = Object.assign(shared, {
        donorName: state.donorName || '',
        sshUser: String(state.sshUser || '').trim(),
        downloadIPSW: Boolean(state.downloadIPSW),
        ipswPath: state.downloadIPSW ? '' : trimPath(state.ipswPath),
        kdkPath: trimPath(state.kdkPath),
        releaseManifestPath: hasManifest ? trimPath(state.releaseManifestPath) : '',
        releaseSigPath: (hasManifest && !state.allowUnsignedRelease) ? trimPath(state.releaseSigPath) : '',
        allowUnsignedRelease: Boolean(hasManifest && state.allowUnsignedRelease),
        diskSizeGiB: Math.round(Number(state.diskSizeGiB) || 128),
        workDir: trimPath(state.workDir),
        injectReimsGPU: Boolean(state.buildInjectGPU && kextsReady),
      });
      if (sshKeyPath) {
        buildArgs.sshKeyPath = sshKeyPath;
      }
      return buildArgs;
    }

    const openCorePath = trimPath(state.openCorePath);
    const efiDir = trimPath(state.efiDir);
    return Object.assign(shared, {
      diskPath: trimPath(state.diskPath),
      openCorePath,
      efiDir,
      ovmfDir: trimPath(state.ovmfDir),
      ipswPath: trimPath(state.ipswPath),
      injectReimsGPU: Boolean(state.importInjectGPU && (efiDir || openCorePath) && kextsReady),
    });
  }

  function generateOperationId() {
    const rand = Math.random().toString(36).slice(2, 8);
    return `op-${Date.now()}-${rand}`;
  }

  function createBridgeClient(win, parentWin) {
    const targetWin = win || (typeof window !== 'undefined' ? window : null);
    const targetParent = parentWin || (targetWin ? targetWin.parent : null);
    let seq = 0;
    const pending = new Map();
    const eventListeners = new Map();

    function emitEvent(eventName, data) {
      const set = eventListeners.get(eventName);
      if (!set) return;
      for (const fn of set) {
        try {
          fn(data);
        } catch {
          // Ignore listener errors to keep bridge alive.
        }
      }
    }

    function onMessage(e) {
      const msg = e && e.data;
      if (!msg || typeof msg !== 'object') return;
      if (msg.type === 'reims:rpc-result' && typeof msg.id === 'string') {
        const entry = pending.get(msg.id);
        if (!entry) return;
        pending.delete(msg.id);
        if (msg.ok) {
          entry.resolve(msg.result);
        } else {
          const err = new Error(typeof msg.error === 'string' && msg.error ? msg.error : 'RPC failed');
          err.detail = msg.errorDetail || '';
          if (typeof msg.code === 'number') {
            err.code = msg.code;
          } else if (typeof msg.errorCode === 'number') {
            err.code = msg.errorCode;
          }
          entry.reject(err);
        }
        return;
      }
      if (msg.type === 'reims:event' && typeof msg.event === 'string') {
        emitEvent(msg.event, msg.data);
        return;
      }
      if (msg.type === 'reims:theme') {
        emitEvent('theme.changed', { appearance: msg.appearance, tokens: msg.tokens });
        if (msg.locale) {
          emitEvent('locale.changed', { locale: msg.locale, dir: msg.dir });
        }
        return;
      }
      if (msg.type === 'reims:i18n' && msg.locale) {
        emitEvent('locale.changed', { locale: msg.locale, dir: msg.dir });
      }
    }

    if (targetWin && typeof targetWin.addEventListener === 'function') {
      targetWin.addEventListener('message', onMessage);
    }

    return {
      call(method, params) {
        const id = `gg-rpc-${++seq}`;
        return new Promise((resolve, reject) => {
          pending.set(id, { resolve, reject });
          if (!targetParent || typeof targetParent.postMessage !== 'function') {
            pending.delete(id);
            reject(new Error('Host bridge is unavailable'));
            return;
          }
          targetParent.postMessage({
            type: 'reims:rpc',
            id,
            method,
            params: params && typeof params === 'object' ? params : {},
          }, '*');
        });
      },
      on(eventName, fn) {
        if (!eventListeners.has(eventName)) {
          eventListeners.set(eventName, new Set());
        }
        eventListeners.get(eventName).add(fn);
        return () => {
          const set = eventListeners.get(eventName);
          if (set) set.delete(fn);
        };
      },
      destroy() {
        if (targetWin && typeof targetWin.removeEventListener === 'function') {
          targetWin.removeEventListener('message', onMessage);
        }
        for (const entry of pending.values()) {
          entry.reject(new Error('Bridge closed'));
        }
        pending.clear();
        eventListeners.clear();
      },
    };
  }

  function applyThemeToDocument(doc, appearance, tokens) {
    if (!doc || !doc.documentElement) return;
    if (appearance === 'dark' || appearance === 'light') {
      doc.documentElement.dataset.theme = appearance;
    }
    if (tokens && typeof tokens === 'object' && doc.documentElement.style) {
      for (const [k, v] of Object.entries(tokens)) {
        if (typeof k === 'string' && k.startsWith('--') && typeof v === 'string' && v.trim()) {
          doc.documentElement.style.setProperty(k, v.trim());
        }
      }
    }
  }

  function createPanelController(options) {
    const bridge = options.bridge;
    const doc = options.doc || null;
    const pollIntervalMs = typeof options.pollIntervalMs === 'number' ? options.pollIntervalMs : 2500;
    const idGenerator = options.generateOperationId || generateOperationId;
    const listeners = new Set();

    const state = {
      locale: 'zh-CN',
      dir: 'ltr',
      appearance: 'light',
      visible: true,
      helloInfo: null,
      status: null,
      statusLoading: true,
      statusError: '',
      mode: 'build',
      name: 'macos-goldengate',
      targetDir: '',
      cpus: 4,
      memGB: 8,
      resolution: '1920x1080',
      gpu: 'auto',
      startAfter: false,
      hardwareInitialized: false,

      // Build mode
      donorName: '',
      sshUser: '',
      sshKeyPath: '',
      downloadIPSW: false,
      ipswPath: '',
      ipswInspecting: false,
      ipswInfo: null,
      ipswError: '',
      kdkPath: '',
      releaseManifestPath: '',
      releaseSigPath: '',
      allowUnsignedRelease: false,
      diskSizeGiB: 128,
      workDir: '',
      buildInjectGPU: true,

      // Import mode
      diskPath: '',
      openCorePath: '',
      ovmfDir: '',
      efiDir: '',
      importInjectGPU: false,
      importTouched: false,

      // Operation & Result
      operation: null,
      canceling: false,
      startingVM: false,
      startedVM: false,
      startRetryError: '',

      // Locked VM launch, GPU sync & repair feedback
      launchingVMName: '',
      launchedVMName: '',
      launchedVMRestored: false,
      launchedVMGPUSynced: false,
      launchError: '',
      launchErrorVMName: '',
      syncingGPUVMName: '',
      syncedGPUVMName: '',
      syncedGPUCommit: '',
      syncGPUError: '',
      syncGPUErrorVMName: '',
      repairOpenVMName: '',
      repairOpenCorePath: '',
      repairEFIDir: '',
      repairInjectGPU: false,
      repairingVMName: '',
      repairedVMName: '',
      repairError: '',
      repairErrorVMName: '',
    };

    let ipswReqSeq = 0;
    let opPollSeq = 0;
    let inFlightPolls = 0;
    let pollTimer = null;
    let destroyed = false;
    let lastFailureScrollKey = '';
    const unsubs = [];

    function notify() {
      render();
      for (const fn of listeners) {
        try {
          fn(state);
        } catch {
          // Ignore subscriber errors.
        }
      }
    }

    function t(key, vars) {
      return translate(state.locale, key, vars);
    }

    function stopPolling() {
      if (pollTimer !== null) {
        clearInterval(pollTimer);
        pollTimer = null;
      }
    }

    function isOperationActive(op) {
      return Boolean(op && isActiveOperationStatus(normalizeOperationStatus(op.status)));
    }

    function startPolling() {
      stopPolling();
      if (destroyed || !state.visible || !isOperationActive(state.operation) || state.operation.accepted === false) {
        return;
      }
      if (pollIntervalMs <= 0) return;
      pollTimer = setInterval(() => {
        void pollOperationStatus();
      }, pollIntervalMs);
    }

    function applyActiveOperation(op, extra) {
      if (!op || typeof op !== 'object') return;
      const prev = state.operation;
      const nextOpId = op.operationId || (prev ? prev.operationId : '');
      const nextStatus = normalizeOperationStatus(op.status) || 'running';
      if (
        prev
        && prev.operationId
        && nextOpId === prev.operationId
        && isTerminalOperationStatus(normalizeOperationStatus(prev.status))
        && isActiveOperationStatus(nextStatus)
      ) {
        return;
      }
      const nextStep = (typeof op.step === 'string' && STEP_ORDER.includes(op.step))
        ? op.step
        : (prev && STEP_ORDER.includes(prev.step) ? prev.step : 'download');
      const autoStarted = (extra && extra.autoStarted !== undefined)
        ? Boolean(extra.autoStarted)
        : (prev ? Boolean(prev.autoStarted) : false);

      state.operation = {
        operationId: nextOpId,
        mode: op.mode === 'import' ? 'import' : (op.mode === 'build' ? 'build' : state.mode),
        vmName: op.vmName || (prev ? prev.vmName : state.name),
        status: nextStatus,
        step: nextStep,
        progress: Number.isFinite(Number(op.progress)) ? Math.max(0, Math.min(100, Math.round(Number(op.progress)))) : 0,
        message: op.message !== undefined ? (op.message || '') : (prev ? prev.message : ''),
        cancelable: nextStatus === 'canceling' ? false : (op.cancelable !== undefined ? Boolean(op.cancelable) : true),
        error: op.error || '',
        errorDetail: op.errorDetail || '',
        result: op.result || null,
        autoStarted,
        accepted: true,
      };
      if (state.operation.mode === 'build' || state.operation.mode === 'import') {
        state.mode = state.operation.mode;
      }
      if (isActiveOperationStatus(state.operation.status)) {
        if (state.operation.status === 'canceling') {
          state.canceling = true;
        }
        startPolling();
      } else {
        stopPolling();
        state.canceling = false;
        if (state.operation.status === 'done' && state.operation.autoStarted && state.operation.result && !state.operation.result.startError) {
          state.startedVM = true;
        }
      }
    }

    async function pollOperationStatus(pollOptions) {
      const force = Boolean(pollOptions && pollOptions.force);
      if (
        destroyed
        || (!force && inFlightPolls > 0)
        || !isOperationActive(state.operation)
        || state.operation.accepted === false
      ) {
        return null;
      }
      const reqOpId = state.operation.operationId || '';
      const reqSeq = ++opPollSeq;
      inFlightPolls += 1;
      try {
        const res = await bridge.call('command.invoke', {
          command: 'operation-status',
          args: { operationId: reqOpId },
        });
        if (destroyed || reqSeq !== opPollSeq) return null;
        const cur = state.operation;
        if (!cur || (reqOpId && cur.operationId !== reqOpId)) return null;
        if (isTerminalOperationStatus(normalizeOperationStatus(cur.status))) return null;
        if (res && res.operation) {
          if (res.operation.operationId && reqOpId && res.operation.operationId !== reqOpId) {
            return null;
          }
          applyActiveOperation(res.operation);
          notify();
        }
        return res;
      } catch (err) {
        if (destroyed || reqSeq !== opPollSeq) return null;
        const cur = state.operation;
        if (!cur || !reqOpId || cur.operationId !== reqOpId) return null;
        if (isTerminalOperationStatus(normalizeOperationStatus(cur.status))) return null;
        if (isOperationNotFoundError(err, reqOpId)) {
          stopPolling();
          state.canceling = false;
          const errMsg = err && err.message ? err.message : String(err);
          const errDetail = (err && err.detail) || '';
          state.operation = Object.assign({}, cur, {
            status: 'interrupted',
            cancelable: false,
            message: t('interruptedNotFoundDesc', { id: reqOpId }),
            error: errMsg,
            errorDetail: errDetail,
            accepted: true,
          });
          notify();
        }
        return null;
      } finally {
        inFlightPolls = Math.max(0, inFlightPolls - 1);
      }
    }

    async function refreshStatus() {
      state.statusLoading = true;
      state.statusError = '';
      notify();
      try {
        const st = await bridge.call('command.invoke', { command: 'status', args: {} });
        if (destroyed) return null;
        state.status = st || null;
        state.statusError = '';

        const donors = Array.isArray(st && st.donors) ? st.donors : [];
        if (!state.donorName || !donors.some((d) => d.name === state.donorName)) {
          state.donorName = donors.length > 0 ? donors[0].name : '';
        }

        const minDisk = st && st.minDiskSizeGiB > 0 ? st.minDiskSizeGiB : 80;
        if (state.diskSizeGiB < minDisk) {
          state.diskSizeGiB = Math.max(128, minDisk);
        }

        if (st && !st.prebuiltKextsReady) {
          state.buildInjectGPU = false;
          state.importInjectGPU = false;
          state.repairInjectGPU = false;
        }

        if (st && st.host && !state.hardwareInitialized) {
          state.cpus = recommendedCPUs(st.host);
          state.memGB = recommendedMemoryGB(st.host);
          state.hardwareInitialized = true;
        }

        if (st && st.activeOperation) {
          applyActiveOperation(st.activeOperation);
        }

        return st;
      } catch (err) {
        if (destroyed) return null;
        state.statusError = err && err.message ? err.message : String(err);
        return null;
      } finally {
        if (!destroyed) {
          state.statusLoading = false;
          notify();
        }
      }
    }

    async function init() {
      unsubs.push(bridge.on('theme.changed', (data) => {
        if (data && (data.appearance === 'dark' || data.appearance === 'light')) {
          state.appearance = data.appearance;
        }
        applyThemeToDocument(doc, state.appearance, data && data.tokens);
        notify();
      }));

      unsubs.push(bridge.on('locale.changed', (data) => {
        if (data && data.locale) {
          state.locale = normalizeLocale(data.locale);
        }
        if (data && (data.dir === 'rtl' || data.dir === 'ltr')) {
          state.dir = data.dir;
        }
        if (doc && doc.documentElement) {
          doc.documentElement.lang = state.locale;
          doc.documentElement.dir = state.dir;
        }
        notify();
      }));

      unsubs.push(bridge.on('view.visibilityChanged', (data) => {
        const nextVisible = data ? Boolean(data.visible) : true;
        state.visible = nextVisible;
        if (nextVisible && isOperationActive(state.operation) && state.operation.accepted !== false) {
          void pollOperationStatus();
          startPolling();
        } else if (!nextVisible) {
          stopPolling();
        }
      }));

      try {
        const hello = await bridge.call('hello', {});
        if (!destroyed && hello) {
          state.helloInfo = hello;
          if (hello.locale) {
            state.locale = normalizeLocale(hello.locale);
          }
          if (hello.dir === 'rtl' || hello.dir === 'ltr') {
            state.dir = hello.dir;
          }
          if (doc && doc.documentElement) {
            doc.documentElement.lang = state.locale;
            doc.documentElement.dir = state.dir;
          }
        }
      } catch {
        // Continue with fallback locale if hello fails.
      }

      try {
        await bridge.call('events.subscribe', {
          events: ['view.visibilityChanged'],
        });
      } catch {
        // Non-fatal: polling still keeps progress synced.
      }

      await refreshStatus();
    }

    function setMode(nextMode) {
      if (isOperationActive(state.operation)) return;
      if (nextMode !== 'build' && nextMode !== 'import') return;
      state.mode = nextMode;
      if (state.operation && !isOperationActive(state.operation)) {
        opPollSeq += 1;
        state.operation = null;
        state.startedVM = false;
        state.startRetryError = '';
      }
      notify();
    }

    function invalidateIpswInspection() {
      ipswReqSeq += 1;
      state.ipswInspecting = false;
      state.ipswInfo = null;
      state.ipswError = '';
    }

    function setPath(field, value) {
      const next = String(value ?? '');
      if (field === 'targetDir') {
        state.targetDir = next;
      } else if (field === 'sshKeyPath') {
        state.sshKeyPath = next;
      } else if (field === 'ipswPath') {
        state.ipswPath = next;
        invalidateIpswInspection();
      } else if (field === 'kdkPath') {
        state.kdkPath = next;
      } else if (field === 'releaseManifestPath') {
        state.releaseManifestPath = next;
        if (!trimPath(next)) {
          state.releaseSigPath = '';
          state.allowUnsignedRelease = false;
        }
      } else if (field === 'releaseSigPath') {
        state.releaseSigPath = next;
      } else if (field === 'workDir') {
        state.workDir = next;
      } else if (field === 'diskPath') {
        state.importTouched = true;
        state.diskPath = next;
      } else if (field === 'openCorePath') {
        state.importTouched = true;
        state.openCorePath = next;
        if (!trimPath(state.openCorePath) && !trimPath(state.efiDir)) {
          state.importInjectGPU = false;
        }
      } else if (field === 'ovmfDir') {
        state.importTouched = true;
        state.ovmfDir = next;
      } else if (field === 'efiDir') {
        state.importTouched = true;
        state.efiDir = next;
        if (!trimPath(state.openCorePath) && !trimPath(state.efiDir)) {
          state.importInjectGPU = false;
        }
      }
      notify();
    }

    async function pickPath(field, kind, titleKey, filter) {
      if (isOperationActive(state.operation)) return null;
      const args = {
        kind: kind === 'dir' ? 'dir' : 'file',
        title: t(titleKey),
        initialPath: trimPath(state[field]),
      };
      if (args.kind === 'file' && filter) {
        args.filter = filter;
      }
      const picked = await bridge.call('command.invoke', {
        command: 'pick-path',
        args,
      });
      if (destroyed || !picked || picked.canceled || !trimPath(picked.path)) {
        return null;
      }
      setPath(field, picked.path);
      return picked;
    }

    async function inspectIPSW() {
      const targetPath = trimPath(state.ipswPath);
      if (!targetPath) return null;
      const seq = ++ipswReqSeq;
      state.ipswInspecting = true;
      state.ipswInfo = null;
      state.ipswError = '';
      notify();
      try {
        const info = await bridge.call('command.invoke', {
          command: 'inspect-ipsw',
          args: { ipswPath: targetPath },
        });
        if (destroyed || ipswReqSeq !== seq) return null;
        state.ipswInfo = info;
        return info;
      } catch (err) {
        if (destroyed || ipswReqSeq !== seq) return null;
        state.ipswError = err && err.message ? err.message : String(err);
        return null;
      } finally {
        if (!destroyed && ipswReqSeq === seq) {
          state.ipswInspecting = false;
          notify();
        }
      }
    }

    async function submit() {
      if (state.mode === 'import') {
        state.importTouched = true;
      }
      const v = validateForm(state);
      if (!v.canSubmit) {
        notify();
        return null;
      }

      const frozenMode = state.mode;
      const frozenName = String(state.name || '').trim();
      const frozenStart = Boolean(state.startAfter);
      const operationId = idGenerator();
      const args = buildInvokeArgs(state, operationId);

      opPollSeq += 1;
      stopPolling();
      state.canceling = false;
      state.startingVM = false;
      state.startedVM = false;
      state.startRetryError = '';
      state.operation = {
        operationId,
        mode: frozenMode,
        vmName: frozenName,
        status: 'running',
        step: frozenMode === 'build' ? 'download' : 'prepare',
        progress: 0,
        message: '',
        cancelable: true,
        error: '',
        errorDetail: '',
        result: null,
        autoStarted: frozenStart,
        accepted: false,
      };
      notify();
      scrollElementIntoView(el('panel-progress'));

      try {
        const res = await bridge.call('command.invoke', {
          command: frozenMode,
          args,
        });
        if (destroyed) return null;

        if (res && res.operation && typeof res.operation === 'object') {
          applyActiveOperation(res.operation, { autoStarted: frozenStart });
          notify();
          return res;
        }

        const resStatus = res ? normalizeOperationStatus(res.status) : '';
        if (isActiveOperationStatus(resStatus)) {
          applyActiveOperation({
            operationId: (res && res.operationId) || operationId,
            mode: frozenMode,
            vmName: frozenName,
            status: resStatus,
            step: frozenMode === 'build' ? 'download' : 'prepare',
            progress: 0,
            message: '',
            cancelable: resStatus !== 'canceling',
            error: '',
            errorDetail: '',
            result: null,
          }, { autoStarted: frozenStart });
          notify();
          return res;
        }

        // Fallback for synchronous terminal response
        opPollSeq += 1;
        stopPolling();
        state.canceling = false;
        state.operation = {
          operationId: (res && res.operationId) || operationId,
          mode: frozenMode,
          vmName: (res && res.name) || frozenName,
          status: 'done',
          step: 'complete',
          progress: 100,
          message: '',
          cancelable: false,
          error: '',
          errorDetail: '',
          result: res,
          autoStarted: frozenStart,
          accepted: true,
        };
        if (frozenStart && res && !res.startError) {
          state.startedVM = true;
        }
        notify();
        return res;
      } catch (err) {
        if (destroyed) return null;
        opPollSeq += 1;
        stopPolling();
        const rpcMsg = err && err.message ? err.message : String(err);
        const rpcDetail = (err && err.detail) || '';
        const wasCanceling = state.canceling;

        let snapshot = null;
        try {
          const statusRes = await bridge.call('command.invoke', {
            command: 'operation-status',
            args: { operationId },
          });
          if (!destroyed && statusRes && statusRes.operation) {
            const opSnap = statusRes.operation;
            if (!opSnap.operationId || opSnap.operationId === operationId) {
              snapshot = opSnap;
            }
          }
        } catch {
          // Fallback to RPC error when operation-status is unavailable or not found.
        }
        if (destroyed || !state.operation || state.operation.operationId !== operationId) {
          return null;
        }

        const snapStatus = snapshot ? normalizeOperationStatus(snapshot.status) : '';
        if (snapStatus === 'done') {
          applyActiveOperation(snapshot, { autoStarted: frozenStart });
          notify();
          return null;
        }
        const isInterrupted = snapStatus === 'interrupted';
        const isCanceled = snapStatus === 'canceled'
          || ((!snapStatus || isActiveOperationStatus(snapStatus)) && (wasCanceling || /\bcancel/i.test(rpcMsg)));
        const finalStatus = isInterrupted ? 'interrupted' : (isCanceled ? 'canceled' : 'error');
        const finalError = isCanceled ? '' : ((snapshot && snapshot.error) || rpcMsg);
        const finalDetail = isCanceled ? '' : ((snapshot && snapshot.errorDetail) || rpcDetail);
        const nextStep = (snapshot && typeof snapshot.step === 'string' && STEP_ORDER.includes(snapshot.step))
          ? snapshot.step
          : state.operation.step;

        state.canceling = false;
        state.operation = Object.assign({}, state.operation, {
          step: nextStep,
          progress: (snapshot && Number.isFinite(Number(snapshot.progress)))
            ? Math.max(0, Math.min(100, Math.round(Number(snapshot.progress))))
            : state.operation.progress,
          message: (snapshot && typeof snapshot.message === 'string') ? snapshot.message : state.operation.message,
          status: finalStatus,
          cancelable: false,
          error: finalError,
          errorDetail: finalDetail,
          accepted: Boolean(snapshot),
        });
        notify();
        return null;
      }
    }

    async function cancel() {
      if (
        !state.operation
        || normalizeOperationStatus(state.operation.status) !== 'running'
        || !state.operation.cancelable
        || state.canceling
      ) {
        return null;
      }
      state.canceling = true;
      notify();
      try {
        const res = await bridge.call('command.invoke', {
          command: 'cancel',
          args: { operationId: state.operation.operationId },
        });
        if (destroyed) return null;
        const resStatus = res ? normalizeOperationStatus(res.status) : '';
        if (resStatus === 'canceled') {
          opPollSeq += 1;
          stopPolling();
          state.canceling = false;
          state.operation = Object.assign({}, state.operation, {
            status: 'canceled',
            cancelable: false,
          });
          notify();
        } else if (resStatus === 'canceling') {
          state.operation = Object.assign({}, state.operation, {
            status: 'canceling',
            cancelable: false,
          });
          notify();
        }
        return res;
      } catch {
        if (!destroyed) {
          state.canceling = false;
          notify();
        }
        return null;
      }
    }

    async function launchVM(vmName) {
      const name = String(vmName || '').trim();
      if (!name || state.launchingVMName || state.repairingVMName || state.syncingGPUVMName) return null;
      const resultVMName = (state.operation && state.operation.status === 'done' && state.operation.result)
        ? (state.operation.result.name || state.operation.vmName)
        : '';
      const isResultVM = Boolean(resultVMName && resultVMName === name);

      state.launchingVMName = name;
      state.launchedVMRestored = false;
      state.launchedVMGPUSynced = false;
      state.launchError = '';
      state.launchErrorVMName = '';
      state.syncedGPUVMName = '';
      state.syncedGPUCommit = '';
      state.syncGPUError = '';
      state.syncGPUErrorVMName = '';
      state.repairedVMName = '';
      state.repairError = '';
      state.repairErrorVMName = '';
      if (isResultVM) {
        state.startingVM = true;
        state.startRetryError = '';
      }
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'launch-vm',
          args: { name },
        });
        if (destroyed) return null;
        if (out && out.started) {
          state.launchedVMName = name;
          state.launchedVMRestored = Boolean(out.restored);
          state.launchedVMGPUSynced = Boolean(out.gpuSynced);
          state.launchError = '';
          state.launchErrorVMName = '';
          if (state.repairOpenVMName === name) {
            state.repairOpenVMName = '';
          }
          if (state.status && Array.isArray(state.status.lockedVMs)) {
            for (const vm of state.status.lockedVMs) {
              if (vm && vm.name === name) {
                vm.state = 'running';
                if (out.restored) {
                  vm.opencoreTampered = false;
                }
                if (out.gpuSynced) {
                  vm.gpuSyncNeeded = false;
                  vm.reimsKextsInjected = true;
                  if (state.status.runtimeCommit) {
                    vm.runtimeCommit = state.status.runtimeCommit;
                  }
                }
              }
            }
          }
          if (isResultVM) {
            state.startedVM = true;
            state.startRetryError = '';
          }
        } else {
          const errMsg = (out && out.error) || 'Failed to start VM';
          state.launchedVMName = '';
          state.launchedVMRestored = false;
          state.launchedVMGPUSynced = false;
          state.launchError = errMsg;
          state.launchErrorVMName = name;
          if (isResultVM) {
            state.startRetryError = errMsg;
          }
        }
        return out;
      } catch (err) {
        if (destroyed) return null;
        const errMsg = err && err.message ? err.message : String(err);
        state.launchedVMName = '';
        state.launchedVMRestored = false;
        state.launchedVMGPUSynced = false;
        state.launchError = errMsg;
        state.launchErrorVMName = name;
        if (isResultVM) {
          state.startRetryError = errMsg;
        }
        return null;
      } finally {
        if (!destroyed) {
          state.launchingVMName = '';
          state.startingVM = false;
          notify();
        }
      }
    }

    function openRepair(vmName) {
      const name = String(vmName || '').trim();
      if (!name || state.repairingVMName || state.launchingVMName || state.syncingGPUVMName) return;
      if (isOperationActive(state.operation)) return;
      const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && String(target.state || '').toLowerCase() === 'running') return;

      if (state.repairOpenVMName !== name) {
        state.repairOpenVMName = name;
        state.repairOpenCorePath = '';
        state.repairEFIDir = '';
        state.repairInjectGPU = false;
        state.repairError = '';
        state.repairErrorVMName = '';
      }
      notify();
    }

    function closeRepair() {
      if (state.repairingVMName) return;
      state.repairOpenVMName = '';
      state.repairError = '';
      state.repairErrorVMName = '';
      notify();
    }

    function toggleRepair(vmName) {
      const name = String(vmName || '').trim();
      if (!name) return;
      if (state.repairOpenVMName === name) {
        closeRepair();
      } else {
        openRepair(name);
      }
    }

    function setRepairField(field, value) {
      if (field === 'repairOpenCorePath') {
        state.repairOpenCorePath = String(value ?? '');
      } else if (field === 'repairEFIDir') {
        state.repairEFIDir = String(value ?? '');
      } else if (field === 'repairInjectGPU') {
        state.repairInjectGPU = Boolean(value);
      }
      notify();
    }

    async function pickRepairPath(field, kind, titleKey, filter) {
      if (state.repairingVMName || state.syncingGPUVMName || isOperationActive(state.operation)) return null;
      const args = {
        kind: kind === 'dir' ? 'dir' : 'file',
        title: t(titleKey),
        initialPath: trimPath(state[field]),
      };
      if (args.kind === 'file' && filter) {
        args.filter = filter;
      }
      const picked = await bridge.call('command.invoke', {
        command: 'pick-path',
        args,
      });
      if (destroyed || !picked || picked.canceled || !trimPath(picked.path)) {
        return null;
      }
      setRepairField(field, picked.path);
      return picked;
    }

    async function repairOpenCore(vmName) {
      const name = String(vmName || state.repairOpenVMName || '').trim();
      if (!name || state.repairingVMName || state.launchingVMName || state.syncingGPUVMName) return null;
      if (isOperationActive(state.operation)) return null;

      const kextsReady = Boolean(state.status && state.status.prebuiltKextsReady);
      const openCorePath = trimPath(state.repairOpenCorePath);
      const efiDir = trimPath(state.repairEFIDir);
      const injectReimsGPU = Boolean(state.repairInjectGPU && kextsReady);

      state.repairingVMName = name;
      state.repairedVMName = '';
      state.repairError = '';
      state.repairErrorVMName = '';
      state.syncedGPUVMName = '';
      state.syncedGPUCommit = '';
      state.syncGPUError = '';
      state.syncGPUErrorVMName = '';
      state.launchedVMName = '';
      state.launchedVMRestored = false;
      state.launchedVMGPUSynced = false;
      state.launchError = '';
      state.launchErrorVMName = '';
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'repair-opencore',
          args: {
            name,
            openCorePath,
            efiDir,
            injectReimsGPU,
          },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          const errMsg = out.error || 'Failed to repair OpenCore';
          state.repairError = errMsg;
          state.repairErrorVMName = name;
          state.repairingVMName = '';
          notify();
          return out;
        }
        state.repairedVMName = name;
        state.repairError = '';
        state.repairErrorVMName = '';
        state.repairOpenVMName = '';
        state.repairOpenCorePath = '';
        state.repairEFIDir = '';
        state.repairInjectGPU = false;
        state.repairingVMName = '';
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.repairedVMName = '';
        state.repairError = err && err.message ? err.message : String(err);
        state.repairErrorVMName = name;
        state.repairingVMName = '';
        notify();
        return null;
      }
    }

    async function syncGPUDriver(vmName) {
      const name = String(vmName || '').trim();
      if (!name || state.syncingGPUVMName || state.repairingVMName || state.launchingVMName) return null;
      if (isOperationActive(state.operation)) return null;
      if (!state.status || !state.status.prebuiltKextsReady) return null;
      const lockedVMs = Array.isArray(state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && String(target.state || '').toLowerCase() === 'running') return null;

      state.syncingGPUVMName = name;
      state.syncedGPUVMName = '';
      state.syncedGPUCommit = '';
      state.syncGPUError = '';
      state.syncGPUErrorVMName = '';
      state.launchedVMName = '';
      state.launchedVMRestored = false;
      state.launchedVMGPUSynced = false;
      state.launchError = '';
      state.launchErrorVMName = '';
      state.repairedVMName = '';
      state.repairError = '';
      state.repairErrorVMName = '';
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'repair-opencore',
          args: {
            name,
            openCorePath: '',
            efiDir: '',
            injectReimsGPU: true,
          },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          state.syncGPUError = out.error || 'Failed to sync GPU driver';
          state.syncGPUErrorVMName = name;
          state.syncingGPUVMName = '';
          notify();
          return out;
        }
        const commit = (out && out.runtimeCommit) || (state.status && state.status.runtimeCommit) || '';
        state.syncedGPUVMName = name;
        state.syncedGPUCommit = commit;
        state.syncGPUError = '';
        state.syncGPUErrorVMName = '';
        state.syncingGPUVMName = '';
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.syncedGPUVMName = '';
        state.syncedGPUCommit = '';
        state.syncGPUError = err && err.message ? err.message : String(err);
        state.syncGPUErrorVMName = name;
        state.syncingGPUVMName = '';
        notify();
        return null;
      }
    }

    async function retryStart() {
      const res = state.operation && state.operation.result;
      if (!res || state.startingVM || state.launchingVMName) return null;
      const vmName = res.name || state.operation.vmName;
      return launchVM(vmName);
    }

    function clearOperation() {
      if (isOperationActive(state.operation)) return;
      opPollSeq += 1;
      state.operation = null;
      state.startedVM = false;
      state.startRetryError = '';
      notify();
    }

    // ---- DOM Binding & Rendering ----
    function el(id) {
      return doc ? doc.getElementById(id) : null;
    }

    function setHidden(node, hidden) {
      if (!node || !node.classList) return;
      if (hidden) node.classList.add('is-hidden');
      else node.classList.remove('is-hidden');
    }

    function setText(node, text) {
      if (node) node.textContent = text;
    }

    function scrollElementIntoView(node) {
      if (node && typeof node.scrollIntoView === 'function') {
        node.scrollIntoView({ behavior: 'smooth', block: 'start' });
      }
    }

    function bindDOM() {
      if (!doc) return;

      const on = (id, ev, fn) => {
        const node = el(id);
        if (node) node.addEventListener(ev, fn);
      };

      on('btn-refresh', 'click', () => { void refreshStatus(); });
      on('btn-status-retry', 'click', () => { void refreshStatus(); });
      on('btn-unsupported-refresh', 'click', () => { void refreshStatus(); });
      on('btn-donor-refresh', 'click', () => { void refreshStatus(); });
      on('btn-source-inputs-refresh', 'click', () => { void refreshStatus(); });
      on('btn-switch-import', 'click', () => setMode('import'));

      on('tab-build', 'click', () => setMode('build'));
      on('tab-import', 'click', () => setMode('import'));

      on('btn-cancel-op', 'click', () => { void cancel(); });
      on('btn-canceled-back', 'click', () => clearOperation());
      on('btn-interrupted-back', 'click', () => clearOperation());
      on('btn-error-back', 'click', () => clearOperation());
      on('btn-result-new', 'click', () => clearOperation());
      on('btn-result-launch', 'click', () => { void retryStart(); });
      on('btn-retry-start', 'click', () => { void retryStart(); });

      const lockedList = el('locked-vms-list');
      if (lockedList) {
        lockedList.addEventListener('click', (e) => {
          const target = e.target;
          if (!target || typeof target.closest !== 'function') return;

          const launchBtn = target.closest('[data-launch-vm]');
          if (launchBtn && !launchBtn.disabled) {
            void launchVM(launchBtn.getAttribute('data-launch-vm'));
            return;
          }
          const syncBtn = target.closest('[data-sync-gpu]');
          if (syncBtn && !syncBtn.disabled) {
            void syncGPUDriver(syncBtn.getAttribute('data-sync-gpu'));
            return;
          }
          const toggleRepairBtn = target.closest('[data-toggle-repair]');
          if (toggleRepairBtn && !toggleRepairBtn.disabled) {
            toggleRepair(toggleRepairBtn.getAttribute('data-toggle-repair'));
            return;
          }
          const pickBtn = target.closest('[data-repair-pick]');
          if (pickBtn && !pickBtn.disabled) {
            const kind = pickBtn.getAttribute('data-repair-pick');
            if (kind === 'openCore') {
              void pickRepairPath('repairOpenCorePath', 'file', 'pickOpenCoreTitle', FILE_FILTERS.openCore);
            } else if (kind === 'efi') {
              void pickRepairPath('repairEFIDir', 'dir', 'pickEFITitle');
            }
            return;
          }
          const clearBtn = target.closest('[data-repair-clear]');
          if (clearBtn && !clearBtn.disabled) {
            const kind = clearBtn.getAttribute('data-repair-clear');
            if (kind === 'openCore') setRepairField('repairOpenCorePath', '');
            else if (kind === 'efi') setRepairField('repairEFIDir', '');
            return;
          }
          const cancelBtn = target.closest('[data-repair-cancel]');
          if (cancelBtn && !cancelBtn.disabled) {
            closeRepair();
            return;
          }
          const applyBtn = target.closest('[data-repair-apply]');
          if (applyBtn && !applyBtn.disabled) {
            void repairOpenCore(applyBtn.getAttribute('data-repair-apply'));
          }
        });

        lockedList.addEventListener('input', (e) => {
          const target = e.target;
          if (!target || typeof target.getAttribute !== 'function') return;
          const field = target.getAttribute('data-repair-input');
          if (field !== 'repairOpenCorePath' && field !== 'repairEFIDir') return;
          state[field] = String(target.value ?? '');
          syncRepairPanelControlsInPlace(lockedList);
        });

        lockedList.addEventListener('change', (e) => {
          const target = e.target;
          if (!target || typeof target.hasAttribute !== 'function') return;
          if (target.hasAttribute('data-repair-inject-gpu')) {
            setRepairField('repairInjectGPU', Boolean(target.checked));
          }
        });
      }

      on('input-name', 'input', (e) => {
        state.name = e.target.value;
        notify();
      });

      on('input-target-dir', 'input', (e) => { setPath('targetDir', e.target.value); });
      on('btn-pick-target-dir', 'click', () => { void pickPath('targetDir', 'dir', 'pickTargetDirTitle'); });
      on('btn-clear-target-dir', 'click', () => { setPath('targetDir', ''); });

      on('select-donor', 'change', (e) => {
        state.donorName = e.target.value;
        notify();
      });

      on('input-ssh-user', 'input', (e) => {
        state.sshUser = e.target.value;
        notify();
      });

      on('build-ssh-key-path', 'input', (e) => { setPath('sshKeyPath', e.target.value); });
      on('btn-pick-ssh-key', 'click', () => { void pickPath('sshKeyPath', 'file', 'pickSSHKeyTitle'); });
      on('btn-clear-ssh-key', 'click', () => { setPath('sshKeyPath', ''); });

      on('toggle-download-ipsw', 'change', (e) => {
        state.downloadIPSW = Boolean(e.target.checked);
        invalidateIpswInspection();
        notify();
      });

      on('input-ipsw', 'input', (e) => { setPath('ipswPath', e.target.value); });
      on('btn-pick-ipsw', 'click', () => { void pickPath('ipswPath', 'file', 'pickIPSWTitle', FILE_FILTERS.ipsw); });
      on('btn-clear-ipsw', 'click', () => { setPath('ipswPath', ''); });
      on('btn-inspect-ipsw', 'click', () => { void inspectIPSW(); });

      on('input-kdk', 'input', (e) => { setPath('kdkPath', e.target.value); });
      on('btn-pick-kdk', 'click', () => { void pickPath('kdkPath', 'file', 'pickKDKTitle', FILE_FILTERS.kdk); });
      on('btn-clear-kdk', 'click', () => { setPath('kdkPath', ''); });

      on('input-manifest', 'input', (e) => { setPath('releaseManifestPath', e.target.value); });
      on('btn-pick-manifest', 'click', () => { void pickPath('releaseManifestPath', 'file', 'pickManifestTitle', FILE_FILTERS.manifest); });
      on('btn-clear-manifest', 'click', () => { setPath('releaseManifestPath', ''); });

      on('input-sig', 'input', (e) => { setPath('releaseSigPath', e.target.value); });
      on('btn-pick-sig', 'click', () => { void pickPath('releaseSigPath', 'file', 'pickSigTitle', FILE_FILTERS.sig); });
      on('btn-clear-sig', 'click', () => { setPath('releaseSigPath', ''); });

      on('toggle-allow-unsigned', 'change', (e) => {
        state.allowUnsignedRelease = Boolean(e.target.checked);
        notify();
      });

      on('input-disk-size', 'input', (e) => {
        state.diskSizeGiB = Number(e.target.value);
        notify();
      });

      const diskPresets = el('disk-presets');
      if (diskPresets) {
        diskPresets.addEventListener('click', (e) => {
          const btn = e.target && e.target.closest ? e.target.closest('[data-disk]') : null;
          if (!btn || btn.disabled) return;
          state.diskSizeGiB = Number(btn.dataset.disk);
          notify();
        });
      }

      on('input-work-dir', 'input', (e) => { setPath('workDir', e.target.value); });
      on('btn-pick-work-dir', 'click', () => { void pickPath('workDir', 'dir', 'pickWorkDirTitle'); });
      on('btn-clear-work-dir', 'click', () => { setPath('workDir', ''); });

      on('input-import-disk', 'input', (e) => { setPath('diskPath', e.target.value); });
      on('btn-pick-import-disk', 'click', () => { void pickPath('diskPath', 'file', 'pickDiskTitle', FILE_FILTERS.disk); });
      on('btn-clear-import-disk', 'click', () => { setPath('diskPath', ''); });

      on('input-opencore', 'input', (e) => { setPath('openCorePath', e.target.value); });
      on('btn-pick-opencore', 'click', () => { void pickPath('openCorePath', 'file', 'pickOpenCoreTitle', FILE_FILTERS.openCore); });
      on('btn-clear-opencore', 'click', () => { setPath('openCorePath', ''); });

      on('input-ovmf-dir', 'input', (e) => { setPath('ovmfDir', e.target.value); });
      on('btn-pick-ovmf-dir', 'click', () => { void pickPath('ovmfDir', 'dir', 'pickOVMFTitle'); });
      on('btn-clear-ovmf-dir', 'click', () => { setPath('ovmfDir', ''); });

      on('input-efi-dir', 'input', (e) => { setPath('efiDir', e.target.value); });
      on('btn-pick-efi-dir', 'click', () => { void pickPath('efiDir', 'dir', 'pickEFITitle'); });
      on('btn-clear-efi-dir', 'click', () => { setPath('efiDir', ''); });

      on('input-import-ipsw', 'input', (e) => { setPath('ipswPath', e.target.value); });
      on('btn-pick-import-ipsw', 'click', () => { void pickPath('ipswPath', 'file', 'pickIPSWTitle', FILE_FILTERS.ipsw); });
      on('btn-clear-import-ipsw', 'click', () => { setPath('ipswPath', ''); });
      on('btn-inspect-import-ipsw', 'click', () => { void inspectIPSW(); });

      on('range-cpus', 'input', (e) => {
        state.cpus = Number(e.target.value);
        notify();
      });
      on('input-cpus', 'input', (e) => {
        state.cpus = Number(e.target.value);
        notify();
      });

      on('input-mem', 'input', (e) => {
        state.memGB = Number(e.target.value);
        notify();
      });

      const memPresets = el('mem-presets');
      if (memPresets) {
        memPresets.addEventListener('click', (e) => {
          const btn = e.target && e.target.closest ? e.target.closest('[data-mem]') : null;
          if (!btn || btn.disabled) return;
          state.memGB = Number(btn.dataset.mem);
          notify();
        });
      }

      on('select-resolution', 'change', (e) => {
        state.resolution = e.target.value;
        notify();
      });

      on('select-gpu', 'change', (e) => {
        state.gpu = e.target.value;
        notify();
      });

      on('toggle-inject-gpu', 'change', (e) => {
        if (state.mode === 'build') state.buildInjectGPU = Boolean(e.target.checked);
        else state.importInjectGPU = Boolean(e.target.checked);
        notify();
      });

      on('toggle-start', 'change', (e) => {
        state.startAfter = Boolean(e.target.checked);
        notify();
      });

      on('btn-submit', 'click', () => {
        void submit();
      });

      on('gg-form', 'submit', (e) => {
        e.preventDefault();
        void submit();
      });
    }

    function syncPathInput(inputId, clearBtnId, pickBtnId, value, placeholder, disabled) {
      const input = el(inputId);
      if (input) {
        if (input.value !== value) input.value = value;
        if (placeholder !== undefined) input.placeholder = placeholder;
        input.disabled = disabled;
      }
      const hasVal = Boolean(trimPath(value));
      setHidden(el(clearBtnId), !hasVal);
      if (el(clearBtnId)) el(clearBtnId).disabled = disabled;
      if (el(pickBtnId)) el(pickBtnId).disabled = disabled;
    }

    function syncRepairPanelControlsInPlace(lockedList) {
      if (!lockedList || typeof lockedList.querySelector !== 'function') return;
      const kextsReady = Boolean(state.status && state.status.prebuiltKextsReady);
      const hasOC = Boolean(trimPath(state.repairOpenCorePath));
      const hasEFI = Boolean(trimPath(state.repairEFIDir));
      const clearOC = lockedList.querySelector('[data-repair-clear="openCore"]');
      if (clearOC) setHidden(clearOC, !hasOC);
      const clearEFI = lockedList.querySelector('[data-repair-clear="efi"]');
      if (clearEFI) setHidden(clearEFI, !hasEFI);
      const gpuCheck = lockedList.querySelector('[data-repair-inject-gpu]');
      if (gpuCheck) {
        const canInject = kextsReady && !state.repairingVMName && !state.syncingGPUVMName;
        gpuCheck.disabled = !canInject;
        gpuCheck.checked = Boolean(state.repairInjectGPU && kextsReady);
        if (gpuCheck.parentElement && gpuCheck.parentElement.classList) {
          gpuCheck.parentElement.classList.toggle('is-disabled', !canInject);
        }
      }
      const applyBtn = lockedList.querySelector('[data-repair-apply]');
      if (applyBtn) {
        const vmName = applyBtn.getAttribute('data-repair-apply');
        const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
        const vm = lockedVMs.find((item) => item && item.name === vmName);
        const needsSource = Boolean(vm && vm.backupReady === false);
        const canSyncGPUOnly = Boolean(state.repairInjectGPU && kextsReady);
        applyBtn.disabled = Boolean(state.repairingVMName) || Boolean(state.syncingGPUVMName) || Boolean(state.launchingVMName) || (needsSource && !hasOC && !hasEFI && !canSyncGPUOnly);
      }
    }

    function render() {
      if (!doc) return;
      const v = validateForm(state);
      const st = state.status;
      const targetVersion = (st && st.targetVersion) || '27.2.1';
      const targetBuild = (st && st.targetBuild) || '26B131';
      const donorBuild = (st && st.donorBuild) || '25G342';
      const minDisk = v.minDiskGiB;
      const minFree = (st && st.minFreeSpaceGiB > 0) ? st.minFreeSpaceGiB : 120;
      const donors = Array.isArray(st && st.donors) ? st.donors : [];
      const lockedVMs = Array.isArray(st && st.lockedVMs) ? st.lockedVMs : [];
      const host = (st && st.host) || { logicalCPUs: 8, totalRAMGB: 16, gpus: [] };
      const locked = v.isRunning;
      const filePh = t('pathPlaceholderFile');
      const dirPh = t('pathPlaceholderDir');

      // Static i18n nodes
      if (typeof doc.querySelectorAll === 'function') {
        const i18nNodes = doc.querySelectorAll('[data-i18n]');
        for (const node of i18nNodes) {
          const key = node.getAttribute('data-i18n');
          if (key) node.textContent = t(key);
        }
      }

      setText(el('risk-summary'), t('riskSummary', { version: targetVersion, build: targetBuild, donorBuild, minDisk, minFree }));
      setText(el('risk-body'), t('riskBody', { version: targetVersion, build: targetBuild, donorBuild, minDisk, minFree }));
      setText(el('kv-target-spec'), t('statusTargetSpecValue', {
        version: targetVersion,
        build: targetBuild,
        donorBuild,
        minDisk,
        minFree,
      }));

      const refreshBtn = el('btn-refresh');
      if (refreshBtn) {
        refreshBtn.disabled = state.statusLoading || locked || Boolean(state.repairingVMName) || Boolean(state.syncingGPUVMName);
        refreshBtn.title = t('refresh');
        refreshBtn.setAttribute('aria-label', t('refresh'));
      }
      const refreshIcon = el('btn-refresh-icon');
      if (refreshIcon && refreshIcon.classList) {
        refreshIcon.classList.toggle('is-spinning', state.statusLoading);
      }

      // Status banners
      setHidden(el('status-loading'), !state.statusLoading);
      setHidden(el('status-error'), state.statusLoading || !state.statusError);
      setText(el('status-error-text'), state.statusError);
      setHidden(el('status-unsupported'), state.statusLoading || Boolean(state.statusError) || !st || Boolean(st.supported));
      setText(el('status-unsupported-reason'), (st && st.reason) || '');

      const showStatusCard = !state.statusLoading && !state.statusError && Boolean(st);

      // 4-up KPI cards (matching Reims-Go HostView .tiles)
      const kpiRuntimeIcon = el('kpi-runtime-icon');
      const kpiRuntimeVal = el('kpi-runtime-val');
      const kpiRuntimeSub = el('kpi-runtime-sub');
      const kpiKextsIcon = el('kpi-kexts-icon');
      const kpiKextsVal = el('kpi-kexts-val');
      const kpiKextsSub = el('kpi-kexts-sub');
      const kpiDonorsIcon = el('kpi-donors-icon');
      const kpiDonorsVal = el('kpi-donors-val');
      const kpiDonorsSub = el('kpi-donors-sub');
      const kpiTargetVal = el('kpi-target-val');
      const kpiTargetSub = el('kpi-target-sub');

      setText(kpiTargetVal, targetVersion);
      setText(kpiTargetSub, t('kpiTargetSub', { build: targetBuild, minDisk }));

      if (state.statusLoading) {
        if (kpiRuntimeIcon) kpiRuntimeIcon.className = 'gg-kpi-icon';
        if (kpiRuntimeVal) {
          kpiRuntimeVal.className = 'gg-kpi-value';
          kpiRuntimeVal.textContent = t('kpiChecking');
        }
        setText(kpiRuntimeSub, '');

        if (kpiKextsIcon) kpiKextsIcon.className = 'gg-kpi-icon';
        if (kpiKextsVal) {
          kpiKextsVal.className = 'gg-kpi-value';
          kpiKextsVal.textContent = t('kpiChecking');
        }
        setText(kpiKextsSub, '');

        if (kpiDonorsIcon) kpiDonorsIcon.className = 'gg-kpi-icon';
        if (kpiDonorsVal) {
          kpiDonorsVal.className = 'gg-kpi-value';
          kpiDonorsVal.textContent = t('kpiChecking');
        }
        setText(kpiDonorsSub, '');
      } else if (showStatusCard) {
        if (kpiRuntimeIcon) {
          kpiRuntimeIcon.className = st.supported ? 'gg-kpi-icon ok' : 'gg-kpi-icon danger';
        }
        if (kpiRuntimeVal) {
          kpiRuntimeVal.className = st.supported
            ? (st.runtimeCommit ? 'gg-kpi-value is-ok gg-mono' : 'gg-kpi-value is-ok')
            : 'gg-kpi-value is-danger';
          kpiRuntimeVal.textContent = st.supported
            ? (st.runtimeCommit || t('statusRuntimeReadyShort'))
            : t('statusRuntimeUnavailable');
        }
        if (kpiRuntimeSub) {
          const rtSub = st.supported
            ? (st.runtimeCommit ? t('statusRuntimeReadyShort') : '')
            : (st.reason || '');
          kpiRuntimeSub.textContent = rtSub;
          kpiRuntimeSub.title = rtSub;
        }

        if (kpiKextsIcon) {
          kpiKextsIcon.className = st.prebuiltKextsReady ? 'gg-kpi-icon ok' : 'gg-kpi-icon warn';
        }
        if (kpiKextsVal) {
          kpiKextsVal.className = st.prebuiltKextsReady ? 'gg-kpi-value is-ok' : 'gg-kpi-value is-warn';
          kpiKextsVal.textContent = st.prebuiltKextsReady ? t('statusKextsReady') : t('statusKextsMissing');
        }
        if (kpiKextsSub) {
          const kextSub = st.prebuiltKextsReady ? t('kpiKextsSubReady') : (st.prebuiltKextsReason || '');
          kpiKextsSub.textContent = kextSub;
          kpiKextsSub.title = kextSub;
        }

        const tipKextsReason = el('tip-kexts-reason');
        if (tipKextsReason) {
          const showReason = !st.prebuiltKextsReady && Boolean(st.prebuiltKextsReason);
          setHidden(tipKextsReason, !showReason);
          setText(tipKextsReason, showReason ? st.prebuiltKextsReason : '');
        }

        if (kpiDonorsIcon) {
          kpiDonorsIcon.className = donors.length > 0 ? 'gg-kpi-icon accent' : 'gg-kpi-icon warn';
        }
        if (kpiDonorsVal) {
          kpiDonorsVal.className = donors.length > 0 ? 'gg-kpi-value' : 'gg-kpi-value is-warn';
          kpiDonorsVal.textContent = donors.length > 0
            ? t('statusDonorsCount', { n: donors.length })
            : t('kpiDonorsNoneShort');
        }
        if (kpiDonorsSub) {
          const donorNames = donors.map((d) => d.name).join(', ');
          const donorSub = donors.length > 0 ? donorNames : t('kpiDonorRec', { donorBuild });
          kpiDonorsSub.textContent = donorSub;
          kpiDonorsSub.title = donorSub;
        }
      } else {
        if (kpiRuntimeIcon) kpiRuntimeIcon.className = 'gg-kpi-icon danger';
        if (kpiRuntimeVal) {
          kpiRuntimeVal.className = 'gg-kpi-value is-danger';
          kpiRuntimeVal.textContent = '—';
        }
        setText(kpiRuntimeSub, '');

        if (kpiKextsIcon) kpiKextsIcon.className = 'gg-kpi-icon';
        if (kpiKextsVal) {
          kpiKextsVal.className = 'gg-kpi-value';
          kpiKextsVal.textContent = '—';
        }
        setText(kpiKextsSub, '');

        if (kpiDonorsIcon) kpiDonorsIcon.className = 'gg-kpi-icon';
        if (kpiDonorsVal) {
          kpiDonorsVal.className = 'gg-kpi-value';
          kpiDonorsVal.textContent = '—';
        }
        setText(kpiDonorsSub, '');
      }

      // Locked VMs card
      const showLockedVMs = showStatusCard && lockedVMs.length > 0;
      setHidden(el('locked-vms-card'), !showLockedVMs);
      if (showLockedVMs) {
        const list = el('locked-vms-list');
        if (list) {
          list.textContent = '';
          const busyLockedAction = locked || Boolean(state.launchingVMName) || Boolean(state.repairingVMName) || Boolean(state.syncingGPUVMName);
          for (const vm of lockedVMs) {
            const item = doc.createElement('div');
            item.className = 'gg-locked-vm-item';

            const row = doc.createElement('div');
            row.className = 'gg-row';

            const info = doc.createElement('div');
            info.className = 'gg-row-info';

            const titleRow = doc.createElement('div');
            titleRow.className = 'gg-locked-vm-meta';

            const title = doc.createElement('span');
            title.className = 'gg-row-title';
            title.textContent = vm.name || '';
            titleRow.appendChild(title);

            const isVMRunning = String(vm.state || '').toLowerCase() === 'running';
            const stateBadge = doc.createElement('span');
            stateBadge.className = isVMRunning ? 'gg-badge gg-badge-ok' : 'gg-badge';
            stateBadge.textContent = isVMRunning ? t('vmStateRunning') : (vm.state === 'stopped' || !vm.state ? t('vmStateStopped') : vm.state);
            titleRow.appendChild(stateBadge);

            if (vm.build) {
              const buildBadge = doc.createElement('span');
              buildBadge.className = 'gg-badge gg-badge-muted gg-mono-sm';
              buildBadge.textContent = t('vmBuildTag', { build: vm.build });
              titleRow.appendChild(buildBadge);
            }

            if (vm.opencoreTampered) {
              const tamperedBadge = doc.createElement('span');
              tamperedBadge.className = 'gg-badge gg-badge-tampered';
              tamperedBadge.setAttribute('data-vm-tampered-badge', vm.name || '');
              tamperedBadge.textContent = t('vmTampered');
              titleRow.appendChild(tamperedBadge);
            } else if (vm.backupReady === true) {
              const backupBadge = doc.createElement('span');
              backupBadge.className = 'gg-badge gg-badge-ok';
              backupBadge.setAttribute('data-vm-backup-badge', vm.name || '');
              backupBadge.textContent = t('vmBackupProtected');
              titleRow.appendChild(backupBadge);
            }

            if (vm.backupReady === false) {
              const noBackupBadge = doc.createElement('span');
              noBackupBadge.className = 'gg-badge gg-badge-muted';
              noBackupBadge.setAttribute('data-vm-nobackup-badge', vm.name || '');
              noBackupBadge.textContent = t('vmNoBackup');
              titleRow.appendChild(noBackupBadge);
            }

            const showGPUSync = Boolean(vm.gpuSyncNeeded === true && v.kextsReady);
            if (showGPUSync) {
              const gpuSyncBadge = doc.createElement('span');
              gpuSyncBadge.className = 'gg-badge gg-badge-warn';
              gpuSyncBadge.setAttribute('data-vm-gpusync-badge', vm.name || '');
              gpuSyncBadge.textContent = t('vmGPUSyncNeeded');
              gpuSyncBadge.title = t('vmGPUSyncNeededTitle');
              titleRow.appendChild(gpuSyncBadge);
            }

            info.appendChild(titleRow);
            if (vm.dir) {
              const dirEl = doc.createElement('div');
              dirEl.className = 'gg-row-desc gg-mono-sm gg-locked-vm-dir';
              dirEl.textContent = vm.dir;
              dirEl.title = vm.dir;
              info.appendChild(dirEl);
            }

            const ctrl = doc.createElement('div');
            ctrl.className = 'gg-row-ctrl gg-hstack';

            const isRepairOpen = state.repairOpenVMName === vm.name;
            const isRepairingThis = state.repairingVMName === vm.name;
            const launchBtn = doc.createElement('button');
            launchBtn.type = 'button';
            launchBtn.className = 'gg-btn gg-btn-primary gg-btn-sm';
            launchBtn.setAttribute('data-launch-vm', vm.name || '');
            const isLaunchingThis = state.launchingVMName === vm.name;
            launchBtn.disabled = busyLockedAction || isVMRunning || isRepairOpen;
            launchBtn.textContent = isLaunchingThis ? t('launching') : t('launchSafely');
            ctrl.appendChild(launchBtn);

            const repairBtn = doc.createElement('button');
            repairBtn.type = 'button';
            repairBtn.className = 'gg-btn gg-btn-sm';
            repairBtn.setAttribute('data-toggle-repair', vm.name || '');
            repairBtn.disabled = isVMRunning || busyLockedAction;
            repairBtn.textContent = isRepairingThis ? t('repairingBoot') : t('repairBoot');
            ctrl.appendChild(repairBtn);

            row.appendChild(info);
            row.appendChild(ctrl);
            item.appendChild(row);

            if (isRepairOpen) {
              const repairPanel = doc.createElement('div');
              repairPanel.className = 'gg-repair-panel';
              repairPanel.setAttribute('data-repair-panel', vm.name || '');

              const hint = doc.createElement('div');
              hint.className = 'gg-repair-hint';
              hint.textContent = vm.backupReady === false ? t('repairHintNoBackup') : t('repairHint');
              repairPanel.appendChild(hint);

              // OpenCore image field
              const ocField = doc.createElement('div');
              ocField.className = 'gg-repair-field';
              const ocLabel = doc.createElement('label');
              ocLabel.className = 'gg-repair-label';
              ocLabel.textContent = t('repairOpenCoreLabel');
              ocField.appendChild(ocLabel);

              const ocBar = doc.createElement('div');
              ocBar.className = 'gg-path-bar';
              const ocInput = doc.createElement('input');
              ocInput.type = 'text';
              ocInput.className = 'gg-input gg-input-path gg-mono';
              ocInput.setAttribute('data-repair-input', 'repairOpenCorePath');
              ocInput.placeholder = filePh;
              ocInput.value = state.repairOpenCorePath;
              ocInput.disabled = Boolean(state.repairingVMName);
              ocBar.appendChild(ocInput);

              const ocBtns = doc.createElement('div');
              ocBtns.className = 'gg-hstack';
              const ocClear = doc.createElement('button');
              ocClear.type = 'button';
              ocClear.className = 'gg-btn gg-btn-ghost gg-btn-sm' + (trimPath(state.repairOpenCorePath) ? '' : ' is-hidden');
              ocClear.setAttribute('data-repair-clear', 'openCore');
              ocClear.disabled = Boolean(state.repairingVMName);
              ocClear.textContent = t('clear');
              ocBtns.appendChild(ocClear);

              const ocPick = doc.createElement('button');
              ocPick.type = 'button';
              ocPick.className = 'gg-btn gg-btn-sm';
              ocPick.setAttribute('data-repair-pick', 'openCore');
              ocPick.disabled = Boolean(state.repairingVMName);
              ocPick.textContent = t('browse');
              ocBtns.appendChild(ocPick);
              ocBar.appendChild(ocBtns);
              ocField.appendChild(ocBar);
              repairPanel.appendChild(ocField);

              // EFI directory field
              const efiField = doc.createElement('div');
              efiField.className = 'gg-repair-field';
              const efiLabel = doc.createElement('label');
              efiLabel.className = 'gg-repair-label';
              efiLabel.textContent = t('repairEFILabel');
              efiField.appendChild(efiLabel);

              const efiBar = doc.createElement('div');
              efiBar.className = 'gg-path-bar';
              const efiInput = doc.createElement('input');
              efiInput.type = 'text';
              efiInput.className = 'gg-input gg-input-path gg-mono';
              efiInput.setAttribute('data-repair-input', 'repairEFIDir');
              efiInput.placeholder = dirPh;
              efiInput.value = state.repairEFIDir;
              efiInput.disabled = Boolean(state.repairingVMName);
              efiBar.appendChild(efiInput);

              const efiBtns = doc.createElement('div');
              efiBtns.className = 'gg-hstack';
              const efiClear = doc.createElement('button');
              efiClear.type = 'button';
              efiClear.className = 'gg-btn gg-btn-ghost gg-btn-sm' + (trimPath(state.repairEFIDir) ? '' : ' is-hidden');
              efiClear.setAttribute('data-repair-clear', 'efi');
              efiClear.disabled = Boolean(state.repairingVMName);
              efiClear.textContent = t('clear');
              efiBtns.appendChild(efiClear);

              const efiPick = doc.createElement('button');
              efiPick.type = 'button';
              efiPick.className = 'gg-btn gg-btn-sm';
              efiPick.setAttribute('data-repair-pick', 'efi');
              efiPick.disabled = Boolean(state.repairingVMName);
              efiPick.textContent = t('browse');
              efiBtns.appendChild(efiPick);
              efiBar.appendChild(efiBtns);
              efiField.appendChild(efiBar);
              repairPanel.appendChild(efiField);

              // Footer: GPU inject checkbox + Cancel / Apply Repair
              const repairFooter = doc.createElement('div');
              repairFooter.className = 'gg-repair-footer';

              const hasRepairEFI = Boolean(trimPath(state.repairEFIDir));
              const canInjectRepairGPU = v.kextsReady && !state.repairingVMName && !state.syncingGPUVMName;
              const checkWrap = doc.createElement('label');
              checkWrap.className = 'gg-repair-check' + (canInjectRepairGPU ? '' : ' is-disabled');
              const checkInput = doc.createElement('input');
              checkInput.type = 'checkbox';
              checkInput.setAttribute('data-repair-inject-gpu', '1');
              checkInput.checked = Boolean(state.repairInjectGPU && v.kextsReady);
              checkInput.disabled = !canInjectRepairGPU;
              const checkText = doc.createElement('span');
              checkText.textContent = t('repairInjectGPU');
              checkWrap.appendChild(checkInput);
              checkWrap.appendChild(checkText);
              repairFooter.appendChild(checkWrap);

              const repairActions = doc.createElement('div');
              repairActions.className = 'gg-hstack';

              const cancelRepairBtn = doc.createElement('button');
              cancelRepairBtn.type = 'button';
              cancelRepairBtn.className = 'gg-btn gg-btn-ghost gg-btn-sm';
              cancelRepairBtn.setAttribute('data-repair-cancel', '1');
              cancelRepairBtn.disabled = Boolean(state.repairingVMName);
              cancelRepairBtn.textContent = t('repairCancel');
              repairActions.appendChild(cancelRepairBtn);

              const needsSource = vm.backupReady === false;
              const hasAnySource = Boolean(trimPath(state.repairOpenCorePath) || hasRepairEFI);
              const canSyncGPUOnly = Boolean(state.repairInjectGPU && v.kextsReady);
              const applyRepairBtn = doc.createElement('button');
              applyRepairBtn.type = 'button';
              applyRepairBtn.className = 'gg-btn gg-btn-primary gg-btn-sm';
              applyRepairBtn.setAttribute('data-repair-apply', vm.name || '');
              applyRepairBtn.disabled = Boolean(state.repairingVMName) || Boolean(state.syncingGPUVMName) || Boolean(state.launchingVMName) || (needsSource && !hasAnySource && !canSyncGPUOnly);
              applyRepairBtn.textContent = isRepairingThis ? t('repairingBoot') : t('repairApply');
              repairActions.appendChild(applyRepairBtn);

              repairFooter.appendChild(repairActions);
              repairPanel.appendChild(repairFooter);

              item.appendChild(repairPanel);
            }

            list.appendChild(item);
          }
        }

        const launchFeedbackKey = (restored, gpuSynced, fallbackKey) => {
          if (restored && gpuSynced) return 'launchRestoredAndGPUSyncedSucceeded';
          if (restored) return 'launchRestoredSucceeded';
          if (gpuSynced) return 'launchGPUSyncedSucceeded';
          return fallbackKey;
        };

        const fbWrap = el('locked-vm-feedback-wrap');
        const fbBox = el('locked-vm-feedback');
        const hasFeedback = Boolean(
          state.launchedVMName
          || state.launchError
          || state.syncedGPUVMName
          || state.syncGPUError
          || state.repairedVMName
          || state.repairError,
        );
        setHidden(fbWrap, !hasFeedback);
        if (hasFeedback && fbBox) {
          fbBox.classList.remove('gg-notice-ok', 'gg-notice-error');
          if (state.launchError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('launchFailed', {
              name: state.launchErrorVMName || '',
              err: state.launchError,
            }));
          } else if (state.syncGPUError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('syncGPUFailed', {
              name: state.syncGPUErrorVMName || '',
              err: state.syncGPUError,
            }));
          } else if (state.repairError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('repairFailed', {
              name: state.repairErrorVMName || '',
              err: state.repairError,
            }));
          } else if (state.launchedVMName) {
            fbBox.classList.add('gg-notice-ok');
            setText(
              el('locked-vm-feedback-text'),
              t(launchFeedbackKey(state.launchedVMRestored, state.launchedVMGPUSynced, 'launchSucceeded'), {
                name: state.launchedVMName,
              }),
            );
          } else if (state.syncedGPUVMName) {
            fbBox.classList.add('gg-notice-ok');
            setText(
              el('locked-vm-feedback-text'),
              state.syncedGPUCommit
                ? t('syncGPUSucceeded', {
                  name: state.syncedGPUVMName,
                  commit: state.syncedGPUCommit,
                })
                : t('syncGPUSucceededNoCommit', {
                  name: state.syncedGPUVMName,
                }),
            );
          } else if (state.repairedVMName) {
            fbBox.classList.add('gg-notice-ok');
            setText(el('locked-vm-feedback-text'), t('repairSucceeded', {
              name: state.repairedVMName,
            }));
          }
        }
      }

      // Tabs
      const tabBuild = el('tab-build');
      const tabImport = el('tab-import');
      if (tabBuild) {
        tabBuild.classList.toggle('is-active', state.mode === 'build');
        tabBuild.setAttribute('aria-selected', String(state.mode === 'build'));
        tabBuild.disabled = locked || state.startingVM;
      }
      if (tabImport) {
        tabImport.classList.toggle('is-active', state.mode === 'import');
        tabImport.setAttribute('aria-selected', String(state.mode === 'import'));
        tabImport.disabled = locked || state.startingVM;
      }

      // Operation panels
      const op = state.operation;
      const opStatus = op ? normalizeOperationStatus(op.status) : '';
      const showProgress = Boolean(op && isActiveOperationStatus(opStatus));
      const showCanceled = Boolean(op && opStatus === 'canceled');
      const showInterrupted = Boolean(op && opStatus === 'interrupted');
      const showError = Boolean(op && opStatus === 'error');
      const showResult = Boolean(op && opStatus === 'done' && op.result);

      setHidden(el('panel-progress'), !showProgress);
      if (showProgress) {
        setText(el('op-title'), t(op.mode === 'build' ? 'runningBuild' : 'runningImport', { name: op.vmName }));
        setText(el('op-message'), op.message || '');
        setText(el('op-percent'), `${op.progress}%`);
        const fill = el('op-progress-fill');
        if (fill && fill.style) fill.style.width = `${op.progress}%`;

        const isCanceling = state.canceling || opStatus === 'canceling';
        const cancelBtn = el('btn-cancel-op');
        if (cancelBtn) {
          cancelBtn.disabled = !op.cancelable || isCanceling;
          cancelBtn.textContent = isCanceling ? t('cancelingTask') : t('cancelTask');
        }

        const stepper = el('op-stepper');
        if (stepper && typeof stepper.querySelectorAll === 'function') {
          const activeIdx = Math.max(0, STEP_ORDER.indexOf(op.step));
          for (const li of stepper.querySelectorAll('.gg-step')) {
            const stepName = li.getAttribute('data-step');
            const idx = STEP_ORDER.indexOf(stepName);
            li.classList.toggle('is-done', idx >= 0 && idx < activeIdx);
            li.classList.toggle('is-active', idx === activeIdx);
          }
        }
      }

      setHidden(el('panel-canceled'), !showCanceled);
      if (showCanceled) {
        setText(el('canceled-title'), t('canceledTitle', { name: op.vmName }));
      }

      setHidden(el('panel-interrupted'), !showInterrupted);
      if (showInterrupted) {
        setText(el('interrupted-title'), t('interruptedTitle', { name: op.vmName }));
        setText(el('interrupted-message'), op.message || t('interruptedDefaultDesc'));
        const stepKey = op.step === 'download'
          ? 'stepDownload'
          : op.step === 'prepare'
            ? 'stepPrepare'
            : op.step === 'assemble'
              ? 'stepAssemble'
              : op.step === 'upload'
                ? 'stepUpload'
                : 'stepComplete';
        setText(el('interrupted-meta'), t('interruptedMeta', {
          id: op.operationId || '—',
          step: t(stepKey),
          progress: Number.isFinite(Number(op.progress)) ? op.progress : 0,
        }));
        const detailText = [op.error, op.errorDetail].filter(Boolean).join('\n\n');
        setHidden(el('interrupted-detail-wrap'), !detailText);
        setText(el('interrupted-detail'), detailText);
      }

      setHidden(el('panel-error'), !showError);
      if (showError) {
        setText(el('error-summary'), op.error || 'Operation failed');
        setHidden(el('error-detail-wrap'), !op.errorDetail);
        setText(el('error-detail'), op.errorDetail || '');
      }

      if (showError || showInterrupted) {
        const failureScrollKey = `${opStatus}:${op.operationId || ''}`;
        if (lastFailureScrollKey !== failureScrollKey) {
          lastFailureScrollKey = failureScrollKey;
          scrollElementIntoView(el(showError ? 'panel-error' : 'panel-interrupted'));
        }
      } else {
        lastFailureScrollKey = '';
      }

      setHidden(el('panel-result'), !showResult);
      if (showResult) {
        const res = op.result;
        const resultVMName = res.name || op.vmName;
        setText(el('result-title'), t('resultTitle', { name: resultVMName }));
        setText(el('result-dir'), res.dir || '');
        setHidden(el('result-disk-row'), !res.diskPath);
        setText(el('result-disk'), res.diskPath || '');
        setHidden(el('result-oc-row'), !res.openCorePath);
        setText(el('result-oc'), res.openCorePath || '');
        setHidden(el('result-efi-row'), !res.efiPath);
        setText(el('result-efi'), res.efiPath || '');

        setHidden(el('result-started-msg'), !state.startedVM);
        if (state.startedVM) {
          const startedKey = (state.launchedVMRestored && state.launchedVMGPUSynced)
            ? 'launchRestoredAndGPUSyncedSucceeded'
            : state.launchedVMRestored
              ? 'launchRestoredSucceeded'
              : state.launchedVMGPUSynced
                ? 'launchGPUSyncedSucceeded'
                : 'startSucceeded';
          setText(
            el('result-started-msg'),
            t(startedKey, { name: resultVMName }),
          );
        }

        const startErrText = state.startedVM ? '' : (state.startRetryError || res.startError || '');
        setHidden(el('panel-start-error'), !startErrText);
        if (startErrText) {
          setText(el('start-error-text'), startErrText);
          const retryBtn = el('btn-retry-start');
          if (retryBtn) {
            retryBtn.disabled = state.startingVM || Boolean(state.launchingVMName);
            retryBtn.textContent = state.startingVM ? t('retryingStart') : t('retryStart');
          }
        }

        const showResultLaunchBtn = !state.startedVM && !startErrText;
        const resultLaunchBtn = el('btn-result-launch');
        setHidden(resultLaunchBtn, !showResultLaunchBtn);
        if (resultLaunchBtn && showResultLaunchBtn) {
          resultLaunchBtn.disabled = state.startingVM || Boolean(state.launchingVMName);
          resultLaunchBtn.textContent = state.startingVM ? t('launching') : t('launchSafely');
        }
      }

      // Form sections
      setHidden(el('section-build'), state.mode !== 'build');
      setHidden(el('section-import'), state.mode !== 'import');

      // Basics
      const nameInput = el('input-name');
      if (nameInput) {
        if (nameInput.value !== state.name) nameInput.value = state.name;
        nameInput.disabled = locked;
      }
      const nameErrMsg = v.nameError === 'invalid'
        ? t('errNameInvalid')
        : v.nameError === 'reserved'
          ? t('errNameReserved')
          : v.nameError === 'sameAsDonor'
            ? t('errNameSameAsDonor')
            : '';
      setHidden(el('err-name'), !nameErrMsg);
      setText(el('err-name'), nameErrMsg);

      setText(el('desc-target-dir'), t('fieldTargetDirDefault'));
      syncPathInput('input-target-dir', 'btn-clear-target-dir', 'btn-pick-target-dir', state.targetDir, dirPh, locked);

      // Build section
      const showEmptyDonor = Boolean(st && !state.statusLoading && !state.statusError && st.supported && donors.length === 0);
      setHidden(el('empty-donor-notice'), !showEmptyDonor);
      setHidden(el('row-donor'), donors.length === 0);

      // Default Build source-inputs status notice (non-blocking; visible only in default Build mode without releaseManifestPath)
      const sourceInputsMissingArr = Array.isArray(st && st.sourceInputsMissing)
        ? st.sourceInputsMissing.filter((item) => typeof item === 'string' && item.trim())
        : null;
      const sourceInputsMissing = sourceInputsMissingArr || [];
      const sourceInputsError = (st && typeof st.sourceInputsError === 'string') ? st.sourceInputsError.trim() : '';
      const sourceInputsDir = (st && typeof st.sourceInputsDir === 'string') ? st.sourceInputsDir.trim() : '';
      const cachedPSPReady = Boolean(st && st.cachedPSPReady === true);
      const sourceInputsMode = v.sourceInputsMode;
      const showSourceInputsNotice = showStatusCard && v.showSourceInputsNotice;
      const sourceNoticeWrap = el('source-inputs-notice');
      const sourceNoticeCard = el('source-inputs-card');
      const sourceErrWrap = el('source-inputs-error-wrap');

      setHidden(sourceNoticeWrap, !showSourceInputsNotice);
      if (sourceNoticeCard && sourceNoticeCard.classList) {
        sourceNoticeCard.classList.remove(
          'gg-notice-ok',
          'gg-notice-info',
          'gg-notice-warn',
          'gg-notice-error',
          'gg-source-notice-neutral',
        );
      }

      if (showSourceInputsNotice) {
        let toneClass = 'gg-source-notice-neutral';
        let titleKey = 'sourceInputsLegacyTitle';
        let bodyKey = 'sourceInputsLegacyBody';

        if (sourceInputsMode === 'manual-r44') {
          toneClass = 'gg-notice-ok';
          titleKey = 'sourceInputsManualTitle';
          bodyKey = 'sourceInputsManualBody';
        } else if (sourceInputsMode === 'generated-candidate') {
          toneClass = 'gg-notice-ok';
          titleKey = 'sourceInputsGeneratedTitle';
          bodyKey = 'sourceInputsGeneratedBody';
        } else if (sourceInputsMode === 'on-donor') {
          toneClass = 'gg-notice-info';
          titleKey = 'sourceInputsOnDonorTitle';
          bodyKey = 'sourceInputsOnDonorBody';
        } else if (sourceInputsMode === 'unknown') {
          toneClass = 'gg-source-notice-neutral';
          titleKey = 'sourceInputsUnknownTitle';
          bodyKey = 'sourceInputsUnknownBody';
        }

        if (sourceNoticeCard && sourceNoticeCard.classList) {
          sourceNoticeCard.classList.add(toneClass);
        }
        setText(el('source-inputs-title'), t(titleKey));
        setText(el('source-inputs-body'), t(bodyKey));

        const showPspNote = cachedPSPReady
          && (sourceInputsMode === 'on-donor' || sourceInputsMode === 'generated-candidate' || sourceInputsMode === 'unknown');
        const pspNoteEl = el('source-inputs-psp-note');
        setHidden(pspNoteEl, !showPspNote);
        setText(pspNoteEl, showPspNote ? t('sourceInputsPspCachedNote') : '');

        const hasUnverifiedLegacyFiles = sourceInputsMode === 'on-donor'
          && Boolean(sourceInputsDir)
          && !sourceInputsError
          && sourceInputsMissingArr !== null
          && sourceInputsMissingArr.length < 4;
        const legacyHintEl = el('source-inputs-legacy-hint');
        setHidden(legacyHintEl, !hasUnverifiedLegacyFiles);
        setText(legacyHintEl, hasUnverifiedLegacyFiles ? t('sourceInputsLegacyUnverifiedHint') : '');

        const dirWrap = el('source-inputs-dir-wrap');
        const dirPathEl = el('source-inputs-dir');
        const dirMissingEl = el('source-inputs-dir-missing');
        if (sourceInputsDir) {
          setHidden(dirWrap, false);
          setText(dirPathEl, sourceInputsDir);
          setHidden(dirMissingEl, true);
          setText(dirMissingEl, '');
        } else {
          setHidden(dirWrap, true);
          setText(dirPathEl, '');
          const showDirMissing = sourceInputsMode === 'unknown' || Boolean(sourceInputsError);
          setHidden(dirMissingEl, !showDirMissing);
          setText(dirMissingEl, showDirMissing ? t('sourceInputsDirMissing') : '');
        }

        setHidden(sourceErrWrap, !sourceInputsError);
        setText(el('source-inputs-error-text'), sourceInputsError);
        if (!sourceInputsError && sourceErrWrap && 'open' in sourceErrWrap) {
          sourceErrWrap.open = false;
        }

        const showLegacyMissing = sourceInputsMode === 'legacy' && sourceInputsMissing.length > 0;
        const missingWrap = el('source-inputs-missing-wrap');
        const missingList = el('source-inputs-missing-list');
        setHidden(missingWrap, !showLegacyMissing);
        if (missingList) {
          missingList.textContent = '';
          if (showLegacyMissing) {
            for (const filename of sourceInputsMissing) {
              const li = doc.createElement('li');
              const code = doc.createElement('code');
              code.className = 'gg-source-code';
              code.textContent = filename;
              li.appendChild(code);
              missingList.appendChild(li);
            }
          }
        }

        const pspWrap = el('source-inputs-psp-wrap');
        setHidden(pspWrap, !showLegacyMissing);
        setText(el('source-inputs-psp-url'), showLegacyMissing ? PSP_DOWNLOAD_URL : '');

        const srcRefreshBtn = el('btn-source-inputs-refresh');
        if (srcRefreshBtn) {
          srcRefreshBtn.disabled = state.statusLoading || locked || Boolean(state.repairingVMName) || Boolean(state.syncingGPUVMName);
        }
      } else if (sourceErrWrap && 'open' in sourceErrWrap) {
        sourceErrWrap.open = false;
      }

      const donorSelect = el('select-donor');
      if (donorSelect) {
        donorSelect.textContent = '';
        for (const d of donors) {
          const opt = doc.createElement('option');
          opt.value = d.name;
          opt.textContent = d.macOSVersion ? `${d.name} (macOS ${d.macOSVersion})` : d.name;
          if (d.name === state.donorName) opt.selected = true;
          donorSelect.appendChild(opt);
        }
        donorSelect.disabled = locked || state.statusLoading;
      }
      setText(el('desc-donor'), t('fieldDonorDesc', { donorBuild }));

      const selectedDonor = donors.find((d) => d.name === state.donorName);
      setText(
        el('desc-ssh-user'),
        selectedDonor && selectedDonor.sshUser
          ? t('fieldSSHUserDescSaved', { user: selectedDonor.sshUser })
          : t('fieldSSHUserDescDefault'),
      );
      const sshInput = el('input-ssh-user');
      if (sshInput) {
        if (sshInput.value !== state.sshUser) sshInput.value = state.sshUser;
        sshInput.placeholder = (selectedDonor && selectedDonor.sshUser) || 'admin';
        sshInput.disabled = locked;
      }
      setHidden(el('err-ssh-user'), !v.sshUserError);
      setText(el('err-ssh-user'), v.sshUserError ? t('errSSHUserInvalid') : '');

      syncPathInput(
        'build-ssh-key-path',
        'btn-clear-ssh-key',
        'btn-pick-ssh-key',
        state.sshKeyPath,
        t('fieldSSHKeyPathPlaceholder'),
        locked,
      );

      const dlToggle = el('toggle-download-ipsw');
      if (dlToggle) {
        dlToggle.checked = state.downloadIPSW;
        dlToggle.disabled = locked;
      }
      setHidden(el('row-ipsw'), state.downloadIPSW);

      const hasIpsw = Boolean(trimPath(state.ipswPath));
      syncPathInput('input-ipsw', 'btn-clear-ipsw', 'btn-pick-ipsw', state.ipswPath, filePh, locked);
      const inspectBtn = el('btn-inspect-ipsw');
      if (inspectBtn) {
        inspectBtn.disabled = locked || state.ipswInspecting || !hasIpsw;
        inspectBtn.textContent = state.ipswInspecting ? t('inspectingIPSW') : t('inspectIPSW');
      }

      const renderIpswInspectBox = (boxId, titleId, subId) => {
        const inspectResultBox = el(boxId);
        if (!inspectResultBox) return;
        const hasInspect = Boolean(state.ipswInfo || state.ipswError);
        setHidden(inspectResultBox, !hasInspect);
        if (hasInspect) {
          inspectResultBox.classList.remove('gg-notice-ok', 'gg-notice-error');
          if (state.ipswError) {
            inspectResultBox.classList.add('gg-notice-error');
            setText(el(titleId), t('ipswError', { err: state.ipswError }));
            setText(el(subId), '');
          } else if (state.ipswInfo) {
            inspectResultBox.classList.add(state.ipswInfo.supported ? 'gg-notice-ok' : 'gg-notice-error');
            setText(el(titleId), state.ipswInfo.supported
              ? t('ipswValid', {
                version: state.ipswInfo.version || '',
                build: state.ipswInfo.build || '',
                size: formatBytes(state.ipswInfo.sizeBytes),
              })
              : t('ipswInvalid', {
                version: state.ipswInfo.version || '',
                build: state.ipswInfo.build || '',
                reason: state.ipswInfo.reason || '',
              }));
            setText(el(subId), state.ipswInfo.name || '');
          }
        }
      };

      renderIpswInspectBox('ipsw-inspect-result', 'ipsw-inspect-title', 'ipsw-inspect-sub');

      setText(el('desc-kdk'), t('fieldKDKDesc', { donorBuild }));
      const cachedKDKPresent = Boolean(st && st.cachedKDKPresent === true);
      const cachedKDKPath = (st && typeof st.cachedKDKPath === 'string') ? st.cachedKDKPath.trim() : '';
      const kdkHintWrap = el('kdk-cache-hint');
      if (kdkHintWrap) {
        const showKdkHint = showStatusCard && (cachedKDKPresent || Boolean(cachedKDKPath));
        setHidden(kdkHintWrap, !showKdkHint);
        if (showKdkHint) {
          kdkHintWrap.classList.toggle('is-cached', cachedKDKPresent);
          setText(
            el('kdk-cache-label'),
            cachedKDKPresent ? t('kdkCachedLabel') : t('kdkCachePathLabel'),
          );
          setHidden(el('kdk-cache-path'), !cachedKDKPath);
          setText(el('kdk-cache-path'), cachedKDKPath);
        }
      }
      const showKdkRequiredErr = showStatusCard && state.mode === 'build' && v.kdkRequired;
      setHidden(el('err-kdk'), !showKdkRequiredErr);
      setText(el('err-kdk'), showKdkRequiredErr ? t('errKDKRequired', { donorBuild }) : '');
      syncPathInput('input-kdk', 'btn-clear-kdk', 'btn-pick-kdk', state.kdkPath, filePh, locked);

      // Advanced release manifest
      const hasManifest = Boolean(trimPath(state.releaseManifestPath));
      setText(el('desc-manifest'), t('fieldReleaseManifestDesc'));
      syncPathInput('input-manifest', 'btn-clear-manifest', 'btn-pick-manifest', state.releaseManifestPath, filePh, locked);

      setText(el('desc-sig'), t('fieldReleaseSigDesc'));
      const sigDisabled = locked || !hasManifest || state.allowUnsignedRelease;
      syncPathInput('input-sig', 'btn-clear-sig', 'btn-pick-sig', state.releaseSigPath, filePh, sigDisabled);
      if (el('row-release-sig')) el('row-release-sig').classList.toggle('is-disabled', sigDisabled);
      setHidden(el('err-release-sig'), !v.releaseSigError);
      setText(el('err-release-sig'), v.releaseSigError ? t('errReleaseSigRequired') : '');

      const unsignedToggle = el('toggle-allow-unsigned');
      if (unsignedToggle) {
        unsignedToggle.checked = state.allowUnsignedRelease;
        unsignedToggle.disabled = locked || !hasManifest;
      }
      if (el('row-allow-unsigned')) el('row-allow-unsigned').classList.toggle('is-disabled', locked || !hasManifest);

      // Storage
      setText(el('desc-disk-size'), t('fieldDiskSizeHint', { min: minDisk }));
      setHidden(el('err-disk-size'), !v.diskSizeError);
      setText(el('err-disk-size'), v.diskSizeError ? t('errDiskSizeInvalid', { min: minDisk }) : '');
      const diskInput = el('input-disk-size');
      if (diskInput) {
        diskInput.min = String(minDisk);
        if (Number(diskInput.value) !== state.diskSizeGiB) diskInput.value = String(state.diskSizeGiB);
        diskInput.disabled = locked;
      }
      const diskPresets = el('disk-presets');
      if (diskPresets && typeof diskPresets.querySelectorAll === 'function') {
        for (const btn of diskPresets.querySelectorAll('[data-disk]')) {
          btn.classList.toggle('is-active', Number(btn.dataset.disk) === Number(state.diskSizeGiB));
          btn.disabled = locked;
        }
      }

      setText(el('desc-work-dir'), t('fieldWorkDirDefault', { minFree }));
      syncPathInput('input-work-dir', 'btn-clear-work-dir', 'btn-pick-work-dir', state.workDir, dirPh, locked);

      // Import section
      setText(el('desc-import-disk'), t('fieldImportDiskDesc'));
      syncPathInput('input-import-disk', 'btn-clear-import-disk', 'btn-pick-import-disk', state.diskPath, filePh, locked);
      setHidden(el('err-import-disk'), !v.importDiskError);
      setText(el('err-import-disk'), v.importDiskError ? t('errImportDiskRequired') : '');

      setText(el('desc-opencore'), t('fieldOpenCoreDesc'));
      syncPathInput('input-opencore', 'btn-clear-opencore', 'btn-pick-opencore', state.openCorePath, filePh, locked);
      setHidden(el('err-import-boot'), !v.importBootError);
      setText(el('err-import-boot'), v.importBootError ? t('errImportBootRequired') : '');

      setText(el('title-ovmf-dir'), v.ovmfRequired ? t('fieldOVMFDirRequired') : t('fieldOVMFDir'));
      setText(
        el('desc-ovmf-dir'),
        v.ovmfRequired ? t('fieldOVMFDirRequiredDesc') : t('fieldOVMFDirDesc'),
      );
      syncPathInput('input-ovmf-dir', 'btn-clear-ovmf-dir', 'btn-pick-ovmf-dir', state.ovmfDir, dirPh, locked);
      setHidden(el('err-ovmf-dir'), !v.importOvmfError);
      setText(el('err-ovmf-dir'), v.importOvmfError ? t('errImportOVMFRequired') : '');

      setText(el('desc-efi-dir'), t('fieldEFIDirDesc'));
      syncPathInput('input-efi-dir', 'btn-clear-efi-dir', 'btn-pick-efi-dir', state.efiDir, dirPh, locked);

      syncPathInput('input-import-ipsw', 'btn-clear-import-ipsw', 'btn-pick-import-ipsw', state.ipswPath, filePh, locked);
      const importInspectBtn = el('btn-inspect-import-ipsw');
      if (importInspectBtn) {
        importInspectBtn.disabled = locked || state.ipswInspecting || !hasIpsw;
        importInspectBtn.textContent = state.ipswInspecting ? t('inspectingIPSW') : t('inspectIPSW');
      }
      renderIpswInspectBox('import-ipsw-inspect-result', 'import-ipsw-inspect-title', 'import-ipsw-inspect-sub');

      // Hardware section
      const maxThreads = Math.max(Number(host.logicalCPUs) || 16, 1);
      const recCPU = recommendedCPUs(host);
      setText(el('desc-cpus'), t('fieldCPUsDesc', { total: maxThreads, rec: recCPU }));
      const cpuRange = el('range-cpus');
      const cpuNum = el('input-cpus');
      if (cpuRange) {
        cpuRange.max = String(maxThreads);
        cpuRange.value = String(state.cpus);
        cpuRange.disabled = locked;
      }
      if (cpuNum) {
        cpuNum.max = String(maxThreads);
        if (Number(cpuNum.value) !== state.cpus) cpuNum.value = String(state.cpus);
        cpuNum.disabled = locked;
      }

      const maxMem = memoryMaxGB(host);
      const recMem = recommendedMemoryGB(host);
      const totalMemLabel = Math.round((Number(host.totalRAMGB) || 16) * 10) / 10;
      setText(el('desc-mem'), t('fieldMemoryDesc', { total: totalMemLabel, rec: recMem }));
      const memNum = el('input-mem');
      if (memNum) {
        memNum.max = String(maxMem);
        if (Number(memNum.value) !== state.memGB) memNum.value = String(state.memGB);
        memNum.disabled = locked;
      }
      const memPresets = el('mem-presets');
      if (memPresets && typeof memPresets.querySelectorAll === 'function') {
        for (const btn of memPresets.querySelectorAll('[data-mem]')) {
          const val = Number(btn.dataset.mem);
          btn.classList.toggle('is-active', val === Number(state.memGB));
          btn.disabled = locked || val > maxMem;
        }
      }

      const resSelect = el('select-resolution');
      if (resSelect) {
        resSelect.value = state.resolution;
        resSelect.disabled = locked;
      }

      const gpus = (Array.isArray(host.gpus) ? host.gpus : []).filter((g) => g && g.kind !== 'virtual');
      const gpuSelect = el('select-gpu');
      if (gpuSelect) {
        gpuSelect.textContent = '';
        const autoOpt = doc.createElement('option');
        autoOpt.value = 'auto';
        autoOpt.textContent = t('fieldGPUAuto');
        if (state.gpu === 'auto') autoOpt.selected = true;
        gpuSelect.appendChild(autoOpt);
        for (const g of gpus) {
          const opt = doc.createElement('option');
          opt.value = g.name;
          opt.textContent = g.name;
          if (state.gpu === g.name) opt.selected = true;
          gpuSelect.appendChild(opt);
        }
        gpuSelect.disabled = locked;
      }
      const selectedGPU = gpus.find((g) => g.name === state.gpu);
      const compatText = selectedGPU && selectedGPU.compat ? selectedGPU.compat : '';
      setHidden(el('desc-gpu-compat'), !compatText);
      setText(el('desc-gpu-compat'), compatText);

      // GPU Kext injection
      const hasImportBootSource = Boolean(trimPath(state.efiDir) || trimPath(state.openCorePath));
      const injectDisabled = locked || !v.kextsReady || (state.mode === 'import' && !hasImportBootSource);
      const injectToggle = el('toggle-inject-gpu');
      if (injectToggle) {
        injectToggle.checked = state.mode === 'build'
          ? Boolean(state.buildInjectGPU && v.kextsReady)
          : Boolean(state.importInjectGPU && v.kextsReady && hasImportBootSource);
        injectToggle.disabled = injectDisabled;
      }
      if (el('row-inject-gpu')) el('row-inject-gpu').classList.toggle('is-disabled', injectDisabled);
      setText(
        el('desc-inject-gpu'),
        !v.kextsReady
          ? ((st && st.prebuiltKextsReason) || t('fieldInjectGPUNoKexts'))
          : (state.mode === 'import' && !hasImportBootSource)
            ? t('fieldInjectGPUNeedsEFI')
            : t('fieldInjectGPUDesc'),
      );

      const startToggle = el('toggle-start');
      if (startToggle) {
        startToggle.checked = state.startAfter;
        startToggle.disabled = locked;
      }

      const hwInjectOn = state.mode === 'build'
        ? Boolean(state.buildInjectGPU && v.kextsReady)
        : Boolean(state.importInjectGPU && v.kextsReady && hasImportBootSource);
      const resLabel = String(state.resolution || '1920x1080').replace('x', '×');
      setText(el('hardware-summary'), t('hardwareSummaryFmt', {
        cpus: Math.max(1, Math.round(Number(state.cpus) || 4)),
        mem: Math.max(4, Math.round(Number(state.memGB) || 8)),
        res: resLabel,
        gpu: t(hwInjectOn ? 'hardwareSummaryGPUOn' : 'hardwareSummaryGPUOff'),
      }));

      // Footer & Submit
      const submitBtn = el('btn-submit');
      if (submitBtn) submitBtn.disabled = !v.canSubmit;
      setText(el('btn-submit-label'), t(state.mode === 'build' ? 'submitBuild' : 'submitImport'));
      let footerHintText = '';
      let footerHintIsError = false;
      if (v.isRunning) {
        footerHintText = (state.canceling || opStatus === 'canceling')
          ? t('footerCanceling')
          : t('footerRunning');
      } else if (state.statusLoading) {
        footerHintText = t('statusLoading');
      } else if (!v.supported) {
        footerHintText = t('footerUnsupported');
      } else if (v.kdkRequired) {
        footerHintText = t('footerKDKRequired', { donorBuild });
      } else if (!v.canSubmit) {
        footerHintText = t('footerBlocked');
      } else if (showError || showInterrupted) {
        footerHintIsError = true;
        const summary = String(showError ? (op.error || '') : (op.error || op.message || ''))
          .replace(/\s+/g, ' ')
          .trim();
        if (showError) {
          footerHintText = summary
            ? t('footerErrorWithSummary', { err: summary })
            : t('footerError');
        } else {
          footerHintText = summary
            ? t('footerInterruptedWithSummary', { err: summary })
            : t('footerInterrupted');
        }
      } else {
        footerHintText = t(state.mode === 'build' ? 'footerReadyBuild' : 'footerReadyImport');
      }
      const footerHintEl = el('footer-hint');
      setText(footerHintEl, footerHintText);
      if (footerHintEl) {
        if (footerHintEl.classList) {
          footerHintEl.classList.toggle('is-error', footerHintIsError);
        }
        footerHintEl.title = footerHintIsError ? footerHintText : '';
      }
    }

    bindDOM();

    return {
      state,
      getState: () => state,
      subscribe(fn) {
        listeners.add(fn);
        return () => listeners.delete(fn);
      },
      init,
      refreshStatus,
      pollOperationStatus,
      applyActiveOperation,
      setMode,
      setPath,
      pickPath,
      inspectIPSW,
      submit,
      cancel,
      launchVM,
      syncGPUDriver,
      openRepair,
      closeRepair,
      toggleRepair,
      setRepairField,
      pickRepairPath,
      repairOpenCore,
      retryStart,
      clearOperation,
      render,
      destroy() {
        destroyed = true;
        stopPolling();
        for (const u of unsubs) u();
        unsubs.length = 0;
        listeners.clear();
      },
    };
  }

  function boot() {
    if (typeof window === 'undefined' || typeof document === 'undefined') return null;
    const bridge = createBridgeClient(window, window.parent);
    const controller = createPanelController({ bridge, doc: document });
    void controller.init();
    return { bridge, controller };
  }

  if (
    typeof window !== 'undefined'
    && typeof document !== 'undefined'
    && !window.__GOLDENGATE_DISABLE_AUTOBOOT__
  ) {
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', () => { boot(); });
    } else {
      boot();
    }
  }

  return {
    STEP_ORDER,
    PSP_DOWNLOAD_URL,
    OP_NOT_FOUND_MARKER,
    OP_NOT_FOUND_CODE,
    FILE_FILTERS,
    MESSAGES,
    normalizeLocale,
    translate,
    formatBytes,
    recommendedCPUs,
    recommendedMemoryGB,
    memoryMaxGB,
    validateVMName,
    validateSSHUser,
    normalizeOperationStatus,
    isActiveOperationStatus,
    isTerminalOperationStatus,
    isOperationNotFoundError,
    resolveSourceInputsMode,
    validateForm,
    buildInvokeArgs,
    createBridgeClient,
    createPanelController,
    boot,
  };
});
