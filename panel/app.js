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
  const DISK_CONTROLLERS = ['nvme', 'virtio', 'ahci'];
  const HIGH_RESOLUTIONS = ['2560x1440', '2560x1600', '3840x2160'];
  const RESOLUTION_OPTIONS = ['1280x800', '1440x900', '1920x1080', '2560x1440', '2560x1600', '3840x2160'];
  const CACHE_SCOPES = ['downloads', 'partial', 'generated', 'staleWorkspaces'];
  const PLUGIN_VERSION = '0.1.0-alpha.12';
  const PSP_DOWNLOAD_URL = 'https://github.com/dortania/PatcherSupportPkg/releases/download/2.0.5/Universal-Binaries.dmg';
  const GUIDE_DOC_URLS = {
    'zh-CN': {
      guide: 'https://github.com/reiasu2/reims-goldengate/blob/main/docs/guide.zh-CN.md',
      troubleshooting: 'https://github.com/reiasu2/reims-goldengate/blob/main/docs/troubleshooting.zh-CN.md',
      kdk: 'https://developer.apple.com/download/all/?q=25G342',
      releases: 'https://github.com/reiasu2/reims-goldengate/releases',
    },
    'en-US': {
      guide: 'https://github.com/reiasu2/reims-goldengate/blob/main/docs/guide.md',
      troubleshooting: 'https://github.com/reiasu2/reims-goldengate/blob/main/docs/troubleshooting.md',
      kdk: 'https://developer.apple.com/download/all/?q=25G342',
      releases: 'https://github.com/reiasu2/reims-goldengate/releases',
    },
  };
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
      guideSubtitle: '4 步上手构建、导入与防卡顿启动',
      guideFactSpaceLabel: '所需空间',
      guideFactSpaceVal: '约 245 GiB',
      guideFactSpaceSub: '默认 128 GiB 同盘含空缓存，看下方预算',
      guideFactDownloadLabel: '首次下载',
      guideFactDownloadVal: '约 44 GB',
      guideFactDownload273: '约 45 GB',
      guideFactDownloadSub: '开自动 IPSW，支持断点续传',
      guideFactTimeLabel: '首次耗时',
      guideFactTimeVal: '1.5–2 小时',
      guideFactTimeSub: '保持本页打开，关闭系统休眠',
      guideStep1Title: '准备供体和 KDK',
      guideStep1Body: '准备一台正常关机的 macOS 26 Tahoe（25G342）供体（无需扩容、不改原盘）和本地 25G342 KDK。',
      guideStep1P1: '准备一台正常关机的 macOS 26 Tahoe（',
      guideStep1P2: '）供体（无需扩容、不改原盘）和本地 ',
      guideStep1P3: ' KDK。',
      guideStep2Title: '选择系统版本并开始构建',
      guideStep2Body: '选择 macOS 版本、供体虚拟机、SSH 用户名和本地 Tahoe KDK，开启自动下载 IPSW 或选择匹配的本地固件，然后点击「开始构建 macOS 27」。',
      guideStep2P1: '确认系统版本（默认 27.3，也可选 27.2.1），再选 ',
      guideStep2F1: '供体虚拟机',
      guideStep2Sep1: '、',
      guideStep2F2: 'SSH 用户名',
      guideStep2Sep2: '、',
      guideStep2F3: '本地 Tahoe KDK',
      guideStep2P2: '，开启 ',
      guideStep2F4: '自动下载 macOS 27 IPSW',
      guideStep2P3: '（或选本地），其余保持默认点 ',
      guideStep2F5: '开始构建 macOS 27',
      guideStep2P4: '。',
      guideStep3Title: '等待完成别休眠',
      guideStep3Body: '构建期间保持本页打开，并临时关闭 Windows 自动睡眠/休眠，避免中途断连。',
      guideStep4Title: '锁定启动与清缓存',
      guideStep4Body: '完成后点击下方「锁定启动」。确认可用后，到「缓存与临时文件」查看可清理的空间。',
      guideStep4P1: '完成后务必点下方 ',
      guideStep4F1: '锁定启动',
      guideStep4P2: '（切勿从主列表直接开）；如觉卡顿可在 macOS「辅助功能 → 显示」开启降低透明与动态效果，确认可用后到底部 ',
      guideStep4F2: '缓存与临时文件',
      guideStep4P3: ' 清理构建缓存（自动下载的大文件合计约 ',
      guideStep4P4: '，具体以卡片估算为准）。',
      guideImportNoteP1: '已有 macOS 27 磁盘？返回首页，点 ',
      guideImportNoteLead: '选择系统盘',
      guideImportNoteP2: '，插件会查找 OpenCore 或 ',
      guideImportNoteP3: '。无需供体和 KDK。',
      guidePackageNoteP1: '升级或下载插件包时，请从 GitHub ',
      guidePackageNoteReleases: 'Releases',
      guidePackageNoteP2: ' 页面下载 ',
      guidePackageNoteP3: '（带点号），不要从 Tags 页面下载 ',
      guidePackageNoteP4: '（否则导入时会被 ',
      guidePackageNoteP5: ' 拦截）。',
      guideOpenReleases: '打开 GitHub Releases ↗',
      guideKdkTitle: 'KDK 获取教程（Kernel_Debug_Kit_26.7.3_build_25G342.dmg）',
      guideOpenKdk: '打开 Apple 下载页 ↗',
      guideKdkStep1Pre: '打开 ',
      guideKdkStep1Post: '，使用普通免费 Apple ID 登录。',
      guideKdkStep2Pre: '搜索 ',
      guideKdkStep2Mid1: '，确认构建号为 ',
      guideKdkStep2Mid2: '，下载 ',
      guideKdkStep2Post: '（约 1.10 GiB）。',
      guideKdkStep3Pre: '回到下方「本地 Tahoe KDK」点「浏览」选中该 ',
      guideKdkStep3Post: ' 即可（插件不会自动下载 KDK）。',
      guideSshTitle: '供体免密 SSH、sudo 与工具链配置教程（仅「从供体构建」需要）',
      guideEnvMac: 'macOS 供体终端',
      guideEnvWin: 'Windows PowerShell',
      guideCopy: '复制',
      guideCopied: '已复制',
      guideCopyFailed: '复制失败',
      guideSshStep1Title: '开启远程登录并装工具链',
      guideSshStep1Pre: '先在 Tahoe（',
      guideSshStep1Post: '）供体打开「系统设置 → 通用 → 共享 → 远程登录」，再复制运行下方命令（无需手动装 Python）：',
      guideSshStep2Title: '先跑等待公钥的授权脚本',
      guideSshStep2Pre: '复制粘贴到 macOS 终端回车；终端会停在提示处等你贴公钥，',
      guideSshStep2Strong: '先不要关闭该终端',
      guideSshStep2Post: '：',
      guideSshStep3Title: '生成并复制公钥，再切回 macOS 粘贴',
      guideSshStep3Pre: '复制运行（遇 passphrase 口令提示',
      guideSshStep3Strong: '直接按两次回车留空',
      guideSshStep3Post: '）：',
      guideSshStep3CalloutLead: '下一步动作：',
      guideSshStep3CalloutBody: '切回上一步的 macOS 终端按 ⌘V 粘贴公钥并回车，再按提示输入一次 macOS 登录密码即可完成。',
      guideSshStep4Title: '跑通自检并正常关机',
      guideSshStep4Pre: '复制运行，',
      guideSshStep4Strong1: '记下第一行输出的用户名',
      guideSshStep4Mid: '（下方填 SSH 用户名用）；全部通过后弹出安装盘并',
      guideSshStep4Strong: '正常关机',
      guideSshStep4Post: '（切勿挂起）：',
      guideLinkDocs: '完整新手教程',
      guideLinkTroubleshoot: '卡顿优化与排障',
      guideLinkCopied: '已复制链接',
      guideFootnote: '提示：当前为实验测试版，macOS 27 混合环境存在已知小瑕疵（如「系统设置」侧边栏部分图标缺失），仅供尝鲜与测试。',
      statusTargetSpec: '目标规格',
      statusTargetSpecValue: 'macOS {version} ({build}) · 供体 {donorBuild} · 磁盘 ≥ {minDisk} GiB · 空间 ≥ {minFree} GiB',
      lockedVMsTitle: '我的虚拟机',
      lockedVMsHint: '锁定启动会检查自定义引导，并在需要时同步 GPU 驱动。',
      launchSafely: '锁定启动',
      launching: '正在启动…',
      vmStateRunning: '运行中',
      vmStatePaused: '已暂停',
      vmStateStopped: '已停机',
      vmStateSuspended: '已挂起',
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
      launchFixedDisplaySuffix: '（已按固定分辨率启动）',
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
      homeRisk: 'macOS 27 · 实验版',
      homeRiskBody: '支持 27.3 和 27.2.1。请使用可信的系统盘和与它配套的引导文件。',
      installTitle: '安装 macOS 27',
      addVM: '添加虚拟机',
      hideInstall: '收起安装选项',
      quickImportTitle: '已有系统盘',
      quickImportDesc: '选择磁盘，自动查找配套引导和固件。无需 macOS 26。',
      freshTitle: '还没有系统盘',
      freshDesc: '通过已关机的 Tahoe 26.7.3 虚拟机和 KDK 制盘。',
      chooseDisk: '选择系统盘',
      tabBuild: '从零安装',
      tabImport: '手动选择磁盘与引导',
      backHome: '返回',
      pickVersion: '请选择磁盘版本',
      bootOptions: '引导与固件',
      bootMissing: '请补充 OpenCore 或 EFI',
      firmwareMissing: '请选择配套的 OVMF 目录',
      autoVersion: '已根据同目录的版本标记选择，请确认。',
      diskPickError: '无法识别系统盘。{err}',
      quickSubmit: '一键导入 macOS {version}',
      usingKDK: '已找到缓存，可直接使用。',
      sshTitle: 'SSH 连接',
      sshRequired: '请输入供体的 SSH 用户名',
      moreBuild: '更多构建选项',
      moreBuildHint: '工作目录、缓存与修补材料',
      budgetShort: '同盘需 {same} GiB，另留 {missing} 下载空间。',
      budgetBase: '工作目录和目标在同一盘时需 {same} GiB。',
      sectionBasics: '基本信息与目标目录',
      fieldName: '虚拟机名称',
      fieldNameHint: '1–64 个字母、数字、点、下划线或连字符，不能以句点结尾。',
      errNameInvalid: '名称需为 1–64 个字母、数字、点、下划线或连字符，且不能以句点开头或结尾。',
      errNameReserved: '不能使用 Windows 保留设备名（如 CON、PRN、AUX、NUL、COM1–9、LPT1–9）。',
      errNameSameAsDonor: '目标虚拟机名称不能与所选供体虚拟机相同。',
      fieldTargetDir: '目标目录',
      fieldTargetDirDefault: '默认保存在 Reims 虚拟机目录中',
      sectionBuildInputs: '供体与系统镜像',
      fieldBuildTarget: '构建系统版本',
      fieldBuildTargetDesc: '使用匹配的 IPSW，或由插件自动下载。',
      target273: '27.3 (26C62) · 实验性',
      target273Note: '实测 27.3 一键制盘后可启动至设置助手，vGPU 显示和键盘输入正常。另一块实验盘已进入桌面。应用兼容性尚未全面测试。',
      build273Inputs: '请准备已安装 Xcode Command Line Tools 的 Tahoe {donorBuild} 供体和同版本 KDK。插件自动获取 CPython 和 PSP，在供体的隔离快照中生成 27.3 修补材料，无需旧版 IPSW。暂不支持自定义发布清单。',
      build273TimeLabel: '使用缓存制盘',
      build273Duration: '约 79 分钟',
      build273TimeSub: '单次实测，不含首次下载',
      donorEmptyTitle: '未找到停机的供体虚拟机',
      donorEmptyDesc: '从零安装需要已关机的 Tahoe 26.7.3（25G342）。有成品盘可直接导入。',
      switchToImport: '选择系统盘',
      fieldDonor: '供体虚拟机',
      fieldDonorDesc: '需要已关机的 Tahoe 26.7.3（{donorBuild}）。',
      fieldSSHUser: 'SSH 用户名',
      fieldSSHUserDescDefault: '使用供体上已配置免密 SSH 和 sudo 的账户。',
      fieldSSHUserDescSaved: '留空将使用供体已保存用户名：{user}',
      errSSHUserInvalid: 'SSH 用户名仅支持字母、数字、点、下划线或连字符。',
      fieldSSHKeyPath: '本机 SSH 私钥路径（可选）',
      fieldSSHKeyPathDesc: '留空则使用 OpenSSH 默认密钥或 ssh-agent；仅传入本地文件路径，不会读取私钥内容。',
      fieldSSHKeyPathPlaceholder: 'C:\\Users\\<user>\\.ssh\\id_ed25519',
      fieldDownloadIPSW: '自动下载 macOS 27 IPSW',
      fieldDownloadIPSWDesc: '构建时下载并校验 {version}（{build}）。有本地固件可关闭。',
      fieldIPSW: '本地 IPSW 固件',
      fieldIPSWDesc: '选择 macOS {version}（{build}）恢复固件，或留空使用已缓存文件。',
      inspectIPSW: '检查 IPSW',
      inspectingIPSW: '检查中…',
      ipswValid: '受支持的 IPSW：macOS {version} ({build}) · {size}',
      ipswBuildMismatch: '固件为 macOS {version}（{build}），与目标 {target} 不符。请切换构建版本或更换固件。',
      ipswImportMismatch: '固件为 macOS {version}（{build}）。请选择与磁盘版本一致的固件，或清除该可选文件。',
      ipswInvalid: '不支持的 IPSW：macOS {version} ({build}) {reason}',
      ipswError: '检查 IPSW 失败：{err}',
      fieldKDK: '本地 Tahoe KDK',
      fieldKDKDesc: '需本地提供 Tahoe {donorBuild} KDK（Kernel_Debug_Kit_26.7.3_build_25G342.dmg，可从 Apple Developer Downloads 获取），或提前预置在插件缓存目录中；构建流程不会自动下载 KDK。',
      kdkCachedLabel: '已检测到缓存 KDK（留空即可直接使用，或浏览选择本地 DMG 覆盖）：',
      kdkCachePathLabel: '预期缓存路径（可放入此处后点刷新，或直接在下方选择本地 DMG）：',
      errKDKRequired: '请选择 {donorBuild} 对应的 KDK 镜像。',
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
      sectionStorage: '存储空间',
      fieldDiskSize: '目标磁盘大小',
      fieldDiskSizeHint: '最小 {min} GiB，推荐 128 GiB 或 256 GiB。',
      errDiskSizeInvalid: '磁盘大小不能小于 {min} GiB。',
      fieldWorkDir: '临时工作目录',
      fieldWorkDirDefault: '留空默认使用插件数据目录（<pluginDataDir>），建议按下方空间预算预留可用空间。',
      sectionImportFiles: '已有磁盘与引导文件',
      fieldImportBuild: '磁盘系统版本',
      fieldImportBuildDesc: '按磁盘已安装的版本选择，并提供对应版本的 EFI 或 OpenCore 镜像。导入不会升级系统。',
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
      fieldMemoryDescWithAvail: '宿主总内存 {total} GB（当前可用 {avail} GB），建议分配 {rec} GB。',
      fieldMemoryDescTight: '宿主总内存 {total} GB（当前可用 {avail} GB）— 当前宿主可用内存偏紧，建议先关闭占用内存的程序（表单默认按最低 4 GB 占位）。',
      fieldDiskController: '磁盘控制器',
      fieldDiskControllerDesc: '默认使用 NVMe 控制器；若遇旧版运行时不支持将自动回退到 AHCI。',
      diskControllerNvme: 'NVMe（推荐，兼容性与性能均衡）',
      diskControllerVirtio: 'VirtIO（实验，配合新版运行时 I/O 更快）',
      diskControllerAhci: 'AHCI / SATA（兼容回退，较慢）',
      diskControllerShortNvme: 'NVMe',
      diskControllerShortVirtio: 'VirtIO',
      diskControllerShortAhci: 'AHCI',
      fieldResolution: '显示分辨率',
      fieldResolutionDesc: '推荐 1920×1080 或 1440×900；高分辨率（2.5K/4K）叠加 macOS 27 Liquid Glass 实时模糊容易卡顿。',
      resOpt1280x800: '1280 × 800',
      resOpt1440x900: '1440 × 900（低负载流畅推荐）',
      resOpt1920x1080: '1920 × 1080（推荐默认 · Full HD）',
      resOpt2560x1440: '2560 × 1440 (QHD)',
      resOpt2560x1600: '2560 × 1600 (Retina)',
      resOpt3840x2160: '3840 × 2160 (4K UHD)',
      fieldFixedDisplayMode: '锁定客体渲染分辨率（防 4K/HiDPI 放大卡顿）',
      fieldFixedDisplayModeDesc: '开启后以固定像素渲染并缩放适配窗口，可将全屏纹理从 4K（31.6 MiB）压回 1080p（7.9 MiB）/ 1440×900（4.9 MiB），大幅减轻 Liquid Glass 卡顿。',
      fieldFixedDisplayModeUnsupported: '当前运行时不支持固定客体分辨率模式（所选分辨率仅作为窗口初始尺寸），请更新运行时后启用。',
      fieldFixedDisplayModeSVGAHint: '仅在 Reims vGPU 模式下生效；当前未勾选注入 Reims GPU 驱动（默认使用 VMware SVGA），勾选后仅保存为偏好。',
      fieldLogsEnabled: '启用诊断串口日志',
      fieldLogsEnabledDesc: '默认关闭（日用安静模式）以减少高频串口写盘 I/O 开销，仍保留宿主错误日志；排障时可随时开启。',
      vmDisplayModeFixed: '固定像素',
      vmDisplayModeFixedSVGAPref: '固定像素（仅 Reims vGPU 生效 / 偏好）',
      vmDisplayModeWindow: '跟随窗口',
      vmLoggingQuiet: '安静模式',
      vmLoggingEnabled: '串口日志',
      vmTogglesLabel: '运行选项',
      vmDisplayModeSwitchToFixed: '锁定固定像素',
      vmDisplayModeSwitchToWindow: '切回跟随窗口',
      vmDisplayModeApplying: '切换中…',
      vmDisplayModeUnsupportedHint: '当前运行时不支持固定分辨率模式',
      vmDisplayModeSucceededFixed: '已为虚拟机 {name} 开启固定客体分辨率（下次冷启生效）。',
      vmDisplayModeSucceededWindow: '已将虚拟机 {name} 切回跟随窗口分辨率（下次冷启生效）。',
      vmDisplayModeFailed: '切换虚拟机 {name} 显示模式失败：{err}',
      vmLoggingEnable: '开启串口日志',
      vmLoggingDisable: '关闭串口日志',
      vmLoggingApplying: '切换中…',
      vmLoggingSucceededOn: '已为虚拟机 {name} 开启诊断串口日志。',
      vmLoggingSucceededOff: '已为虚拟机 {name} 关闭串口日志（日用安静模式）。',
      vmLoggingFailed: '切换虚拟机 {name} 串口日志失败：{err}',
      vmBootMenuAuto: '自动引导（跳过启动菜单）',
      vmBootMenuShown: '显示 OpenCore 启动菜单',
      vmBootMenuShowBtn: '显示启动菜单',
      vmBootMenuAutoBtn: '跳过启动菜单',
      vmBootMenuApplying: '切换中…',
      vmBootMenuSuspendedHint: '虚拟机已挂起，恢复并停机后可切换启动菜单',
      vmBootMenuUnavailableHint: '当前不可切换启动菜单（需停机且存在已保存的 OpenCore EFI；缺少 EFI 时请先执行「修复引导」）',
      vmBootMenuSucceededAuto: '已将虚拟机 {name} 设为自动引导（跳过 OpenCore 启动菜单）。',
      vmBootMenuSucceededShow: '已为虚拟机 {name} 开启 OpenCore 启动菜单（方便选择 Recovery 26.7.3；若菜单里未显示，按 Space 空格显示辅助项）。',
      vmBootMenuFailed: '切换虚拟机 {name} 启动菜单失败：{err}',
      vmCtrlLabel: '磁盘控制器',
      vmCtrlApply: '切换控制器',
      vmCtrlApplying: '切换中…',
      vmCtrlSuspendedHint: '虚拟机已挂起，恢复并停机后可切换',
      vmCtrlUnavailableHint: '当前状态不可切换（请确认虚拟机已完全停机）',
      vmCtrlSucceeded: '已将虚拟机 {name} 的磁盘控制器切换为 {to}（原 {from}）。',
      vmCtrlSucceededNoPrev: '已将虚拟机 {name} 的磁盘控制器切换为 {to}。',
      vmCtrlFailed: '切换虚拟机 {name} 磁盘控制器失败：{err}',
      vmSpecCores: '{n} 核',
      opElapsed: '已用时间 {dur}',
      copyDiagnostics: '复制诊断摘要',
      copyDiagnosticsDone: '已复制诊断摘要',
      copyDiagnosticsFailed: '复制失败',
      resultGPUInjected: 'GPU 驱动已注入',
      resultZeroCopyTakeover: '同卷零复制接管',
      resultControllerFallbackTitle: '磁盘控制器已回退到 AHCI',
      resultTipsTitle: '首启防卡顿建议',
      resultTipIndexing: '首次启动后 macOS 会在后台执行 Spotlight 索引与 Photos 分析，建议静置数分钟待 CPU 占用回落后再操作。',
      resultTipBootMenu: '新构建虚拟机默认自动跳过 OpenCore 启动菜单直进 macOS；如需进入 Recovery 26.7.3，可在开机时按 Esc / 0，或在停机后于上方卡片切换「显示 OpenCore 启动菜单」；若菜单里未显示 Recovery（例如 HideAuxiliary=true），按 Space（空格）显示辅助项。',
      resultTipBootMenuBuildShown: '当前已为该虚拟机开启 OpenCore 启动菜单（停机后可在上方卡片一键切换为自动跳过）；如需进入 Recovery 26.7.3 但菜单里未显示（例如 HideAuxiliary=true），按 Space（空格）显示辅助项。',
      resultTipBootMenuImportShown: '该导入虚拟机当前保留显示 OpenCore 启动菜单（停机后可在上方卡片一键切换为自动跳过）；如需进入 Recovery 26.7.3 但菜单里未显示（例如 HideAuxiliary=true），按 Space（空格）显示辅助项。',
      resultTipBootMenuImportAuto: '该导入虚拟机当前已设为自动跳过 OpenCore 启动菜单直进 macOS；如需进入 Recovery 26.7.3，可在开机时按 Esc / 0，或在停机后于上方卡片切换「显示 OpenCore 启动菜单」；若菜单里未显示 Recovery（例如 HideAuxiliary=true），按 Space（空格）显示辅助项。',
      resultTipBootMenuImportUnknown: '导入时若未指定，沿用原 EFI 的启动菜单设置；如需进入 Recovery 26.7.3，可在开机时按 Esc / 0（若菜单里未显示 Recovery 26.7.3，例如 HideAuxiliary=true，按 Space（空格）显示辅助项）；如需在卡片上直接切换 OpenCore 启动菜单，请先在停机后通过「修复引导」提供对应的 EFI 目录。',
      resultTipBootMenuUnknown: '如需进入 Recovery 26.7.3，可在开机时按 Esc / 0，或在停机后于上方卡片开启「显示 OpenCore 启动菜单」；若菜单里未显示 Recovery（例如 HideAuxiliary=true），按 Space（空格）显示辅助项。',
      resultTipLiquidGlass: '如遇 UI 闪烁（macOS 27 Liquid Glass）或高分辨率卡顿，可在客体「系统设置 → 辅助功能 → 显示」开启「降低透明度」与「减少动态效果」、切换 1920×1080 + 固定客体分辨率，或在更新引擎后，在「修复引导」中勾选「注入当前运行时 Reims GPU 驱动」再应用修复。',
      cacheTitle: '缓存与临时文件',
      cacheSafetyNote: '安全清理仅删除插件缓存与残留临时目录，绝不会删除虚拟机磁盘、OpenCore 引导或你手动选择的外部 KDK/IPSW 文件。',
      cacheDirLabel: '缓存目录：',
      cacheWorkDirLabel: '数据目录：',
      cacheSummarySub: '{n} 项可清理',
      cacheSummaryEmpty: '暂无可清理缓存',
      cacheScopeDownloads: '自动下载缓存',
      cacheScopeDownloadsDesc: 'IPSW、Tahoe 安装器、PSP 与独立版 CPython',
      cacheScopePartial: '中断下载残留 (.part)',
      cacheScopePartialDesc: '未完成下载留下的临时分片文件',
      cacheScopeGenerated: '供体现场生成缓存',
      cacheScopeGeneratedDesc: '可复用的内核修补生成产物（保留手工 source-inputs）',
      cacheScopeStaleWorkspaces: '残留临时工作目录',
      cacheScopeStaleWorkspacesDesc: '中断构建留下的 goldengate-* 临时目录',
      cacheBucketCount: '{n} 项',
      cacheCleanOne: '清理',
      cacheCleanSelected: '清理所选',
      cacheCleanAll: '一键清理全部缓存',
      cacheCleaning: '清理中…',
      cacheConfirmYes: '确认清理',
      cacheConfirmPrompt: '确认安全清理所选缓存（预计释放 {size}）？不会影响虚拟机磁盘或外部文件。',
      cacheCleanSucceeded: '已安全清理 {count} 项缓存，释放 {size}。',
      cacheCleanFailed: '清理缓存失败：{err}',
      cacheExternalBusy: '检测到其它进程正在执行任务，缓存清理已暂时禁用；任务结束后可刷新状态以解锁。',
      cacheRefreshLock: '刷新状态',
      spaceBudgetNote: '空间与耗时预期：独立工作卷 ≥ {sep} GiB、独立目标卷 ≥ {target} GiB、工作与目标同卷 ≥ {same} GiB{zeroCopyNote}{missingNote}；首次联网下载约 44 GB，首次冷构建约 1.5–2 小时。',
      spaceBudget273: '独立工作卷 ≥ {sep} GiB、独立目标卷 ≥ {target} GiB、工作与目标同卷 ≥ {same} GiB{zeroCopyNote}{missingNote}。首次下载的主要文件约 45 GB。使用已缓存的材料制盘，单次实测耗时 79 分 18 秒。',
      spaceBudgetZeroCopySuffix: '（同卷零复制接管）',
      spaceBudgetMissingSuffix: '（若缓存与工作/目标同卷再叠加缺失缓存 {missing}；独立缓存卷单独计入）',
      fieldWorkDirBudget: '留空默认使用插件数据目录（<pluginDataDir>）；独立工作卷约需 {sep} GiB，独立目标卷约需 {target} GiB，与目标同卷约需 {same} GiB{zeroCopyNote}{missingNote}。',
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
      guideSubtitle: '4 steps to build, import & launch smoothly',
      guideFactSpaceLabel: 'Disk Space',
      guideFactSpaceVal: '~245 GiB',
      guideFactSpaceSub: '128 GiB same drive + cache; see live budget',
      guideFactDownloadLabel: 'First Download',
      guideFactDownloadVal: '~44 GB',
      guideFactDownload273: '~45 GB',
      guideFactDownloadSub: 'With auto IPSW; resumable',
      guideFactTimeLabel: 'First Build',
      guideFactTimeVal: '1.5–2 hours',
      guideFactTimeSub: 'Keep open; disable PC sleep',
      guideStep1Title: 'Prepare Donor & KDK',
      guideStep1Body: 'Prepare a cleanly shut-down macOS 26 Tahoe (25G342) donor (no disk resize; original disk untouched) and a local 25G342 KDK.',
      guideStep1P1: 'Prepare a cleanly shut-down macOS 26 Tahoe (',
      guideStep1P2: ') donor (no disk resize; original disk untouched) and a local ',
      guideStep1P3: ' KDK.',
      guideStep2Title: 'Choose a version and build',
      guideStep2Body: 'Select the macOS version, donor VM, SSH user and local Tahoe KDK. Download the IPSW automatically or choose a matching local file, then click Build macOS 27 VM.',
      guideStep2P1: 'Keep 27.3 (experimental) or select 27.2.1. Pick ',
      guideStep2F1: 'Donor VM',
      guideStep2Sep1: ', enter ',
      guideStep2F2: 'SSH User',
      guideStep2Sep2: ', select ',
      guideStep2F3: 'Local Tahoe KDK',
      guideStep2P2: ', and enable ',
      guideStep2F4: 'Download macOS 27 IPSW Automatically',
      guideStep2P3: ' (or pick local); keep defaults and click ',
      guideStep2F5: 'Build macOS 27 VM',
      guideStep2P4: '.',
      guideStep3Title: 'Wait Without Sleep',
      guideStep3Body: 'Keep this page open during the build and temporarily disable Windows automatic sleep/hibernation to avoid interruptions.',
      guideStep4Title: 'Launch Safely & Clean Up',
      guideStep4Body: 'After the build, click Launch Safely. Once the VM works, check Cache & Temp Storage to see how much space you can reclaim.',
      guideStep4P1: 'When finished, always click ',
      guideStep4F1: 'Launch Safely',
      guideStep4P2: ' below (never start from the main list). If sluggish, enable Reduce transparency & motion in macOS Accessibility → Display. Once working, clean build cache in ',
      guideStep4F2: 'Cache & Temp Storage',
      guideStep4P3: ' (~',
      guideStep4P4: ' for the main downloads, see the cache estimate).',
      guideImportNoteP1: 'Have a macOS 27 disk? Go back and click ',
      guideImportNoteLead: 'Choose Disk',
      guideImportNoteP2: ' to find OpenCore or ',
      guideImportNoteP3: '. No donor or KDK needed.',
      guidePackageNoteP1: 'When downloading or upgrading the plugin, open GitHub ',
      guidePackageNoteReleases: 'Releases',
      guidePackageNoteP2: ' and download ',
      guidePackageNoteP3: ' (with a dot); do not download ',
      guidePackageNoteP4: ' from the Tags page (otherwise import fails with ',
      guidePackageNoteP5: ').',
      guideOpenReleases: 'Open GitHub Releases ↗',
      guideKdkTitle: 'How to get the KDK (Kernel_Debug_Kit_26.7.3_build_25G342.dmg)',
      guideOpenKdk: 'Open Apple Downloads ↗',
      guideKdkStep1Pre: 'Open ',
      guideKdkStep1Post: ' and sign in with a free Apple ID.',
      guideKdkStep2Pre: 'Search for ',
      guideKdkStep2Mid1: ', verify build ',
      guideKdkStep2Mid2: ', and download ',
      guideKdkStep2Post: ' (~1.10 GiB).',
      guideKdkStep3Pre: 'Return to “Local Tahoe KDK” below and click Browse to select the ',
      guideKdkStep3Post: ' file (the plugin never auto-downloads the KDK).',
      guideSshTitle: 'Donor passwordless SSH, sudo & toolchain setup (Build mode only)',
      guideEnvMac: 'macOS Donor Terminal',
      guideEnvWin: 'Windows PowerShell',
      guideCopy: 'Copy',
      guideCopied: 'Copied',
      guideCopyFailed: 'Copy failed',
      guideSshStep1Title: 'Enable Remote Login & Install CLT',
      guideSshStep1Pre: 'On your Tahoe (',
      guideSshStep1Post: ') donor, enable System Settings → General → Sharing → Remote Login, then copy and run below (no manual Python install needed):',
      guideSshStep2Title: 'Start Waiting Auth Script First',
      guideSshStep2Pre: 'Paste and run in macOS Terminal; it will pause waiting for your public key — ',
      guideSshStep2Strong: 'keep this Terminal window open',
      guideSshStep2Post: ':',
      guideSshStep3Title: 'Generate & Copy Key, Then Paste in macOS',
      guideSshStep3Pre: 'Copy and run in PowerShell (press ',
      guideSshStep3Strong: 'Enter twice',
      guideSshStep3Post: ' to leave the passphrase empty):',
      guideSshStep3CalloutLead: 'Next step: ',
      guideSshStep3CalloutBody: 'Switch back to the macOS Terminal from Step 2, press ⌘V and Enter to paste the public key, then enter your macOS login password once.',
      guideSshStep4Title: 'Run Precheck & Shut Down Cleanly',
      guideSshStep4Pre: 'Copy and run, and ',
      guideSshStep4Strong1: 'note the username on the first line',
      guideSshStep4Mid: ' (for the SSH User field below). Once it passes, eject installer media and ',
      guideSshStep4Strong: 'shut down cleanly',
      guideSshStep4Post: ' (do not suspend):',
      guideLinkDocs: 'Full Beginner Guide',
      guideLinkTroubleshoot: 'Performance & Troubleshooting',
      guideLinkCopied: 'Link copied',
      guideFootnote: 'Note: Experimental alpha — macOS 27 hybrid guest has known quirks (e.g., missing System Settings sidebar icons). For testing only.',
      statusTargetSpec: 'Target Spec',
      statusTargetSpecValue: 'macOS {version} ({build}) · Donor {donorBuild} · Disk ≥ {minDisk} GiB · Free ≥ {minFree} GiB',
      lockedVMsTitle: 'My VMs',
      lockedVMsHint: 'Locked launch checks OpenCore and syncs the GPU driver if needed.',
      launchSafely: 'Launch Safely',
      launching: 'Starting…',
      vmStateRunning: 'Running',
      vmStatePaused: 'Paused',
      vmStateStopped: 'Stopped',
      vmStateSuspended: 'Suspended',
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
      launchFixedDisplaySuffix: ' (fixed display resolution active)',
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
      homeRisk: 'macOS 27 · Experimental',
      homeRiskBody: 'Supports 27.3 and 27.2.1. Use a trusted system disk and its matching boot files.',
      installTitle: 'Install macOS 27',
      addVM: 'Add VM',
      hideInstall: 'Hide installation options',
      quickImportTitle: 'I have a system disk',
      quickImportDesc: 'Choose a disk to find its boot files and firmware. No macOS 26 VM needed.',
      freshTitle: 'I need a new disk',
      freshDesc: 'Build with a stopped Tahoe 26.7.3 VM and its KDK.',
      chooseDisk: 'Choose Disk',
      tabBuild: 'Build a Disk',
      tabImport: 'Select disk and boot files manually',
      backHome: 'Back',
      pickVersion: 'Select the installed version',
      bootOptions: 'Boot files and firmware',
      bootMissing: 'Choose OpenCore or EFI',
      firmwareMissing: 'Choose the matching OVMF folder',
      autoVersion: 'Check the version read from the files next to the disk.',
      diskPickError: 'Could not identify the system disk. {err}',
      quickSubmit: 'Import macOS {version}',
      usingKDK: 'Ready to use the cached KDK.',
      sshTitle: 'SSH connection',
      sshRequired: 'Enter the donor SSH username',
      moreBuild: 'More build options',
      moreBuildHint: 'Workspace, cache and repair files',
      budgetShort: 'Allow {same} GiB on one drive plus {missing} for downloads.',
      budgetBase: 'Allow {same} GiB if the workspace and target share a drive.',
      sectionBasics: 'Basics & Target Directory',
      fieldName: 'VM Name',
      fieldNameHint: '1–64 letters, numbers, dots, underscores, or hyphens; cannot end with a dot.',
      errNameInvalid: 'Name must be 1–64 alphanumeric, dot, underscore, or hyphen characters and cannot start or end with a dot.',
      errNameReserved: 'Windows reserved device names (CON, PRN, AUX, NUL, COM1–9, LPT1–9) are not allowed.',
      errNameSameAsDonor: 'Target VM name cannot match the selected donor VM.',
      fieldTargetDir: 'Target Directory',
      fieldTargetDirDefault: 'Uses default Reims VM directory',
      sectionBuildInputs: 'Donor & System Image',
      fieldBuildTarget: 'macOS version to build',
      fieldBuildTargetDesc: 'Choose a matching IPSW or let the plugin download it.',
      target273: '27.3 (26C62) · Experimental',
      target273Note: 'A 27.3 disk built by the plugin reached Setup Assistant with working vGPU output and keyboard input. A separate test disk reached the desktop. App compatibility testing is still limited.',
      build273Inputs: 'Use a Tahoe {donorBuild} donor with Xcode Command Line Tools and a matching KDK. The plugin fetches CPython and PSP and builds 27.3 repairs in an isolated donor snapshot. No older IPSW is needed. Custom release manifests are unavailable for 27.3.',
      build273TimeLabel: 'Cached Build',
      build273Duration: '~79 min',
      build273TimeSub: 'One test, excluding downloads',
      donorEmptyTitle: 'No stopped donor VM found',
      donorEmptyDesc: 'Building needs a stopped Tahoe 26.7.3 (25G342) VM. You can also import an existing disk.',
      switchToImport: 'Choose Disk',
      fieldDonor: 'Donor VM',
      fieldDonorDesc: 'Requires a stopped Tahoe 26.7.3 ({donorBuild}) VM.',
      fieldSSHUser: 'SSH username',
      fieldSSHUserDescDefault: 'Use a donor account configured for passwordless SSH and sudo.',
      fieldSSHUserDescSaved: 'Leave blank to use saved donor username: {user}',
      errSSHUserInvalid: 'SSH username may only contain letters, digits, dots, underscores, or hyphens.',
      fieldSSHKeyPath: 'Local SSH Private Key Path (Optional)',
      fieldSSHKeyPathDesc: 'Leave blank to use OpenSSH default identities or ssh-agent; only the local file path is passed, never the key contents.',
      fieldSSHKeyPathPlaceholder: 'C:\\Users\\<user>\\.ssh\\id_ed25519',
      fieldDownloadIPSW: 'Download macOS 27 IPSW Automatically',
      fieldDownloadIPSWDesc: 'Download and verify the macOS {version} ({build}) IPSW automatically.',
      fieldIPSW: 'Local IPSW Firmware',
      fieldIPSWDesc: 'Pick a macOS {version} ({build}) restore IPSW, or leave empty to reuse a cached file.',
      inspectIPSW: 'Inspect IPSW',
      inspectingIPSW: 'Inspecting…',
      ipswValid: 'Supported IPSW: macOS {version} ({build}) · {size}',
      ipswBuildMismatch: 'The macOS {version} ({build}) IPSW does not match the {target} target. Change the build version or choose another IPSW.',
      ipswImportMismatch: 'This IPSW is for macOS {version} ({build}). Choose one matching the disk version or clear this optional file.',
      ipswInvalid: 'Unsupported IPSW: macOS {version} ({build}) {reason}',
      ipswError: 'IPSW inspection failed: {err}',
      fieldKDK: 'Local Tahoe KDK',
      fieldKDKDesc: 'Provide a local Tahoe {donorBuild} KDK (Kernel_Debug_Kit_26.7.3_build_25G342.dmg from Apple Developer Downloads), or pre-place it in the plugin cache directory; KDK is not downloaded automatically.',
      kdkCachedLabel: 'Cached KDK detected (leave blank to reuse it, or browse for a local DMG to override):',
      kdkCachePathLabel: 'Expected cache path (place the DMG here and refresh, or pick a local DMG below):',
      errKDKRequired: 'Choose the KDK disk image for {donorBuild}.',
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
      sectionStorage: 'Storage',
      fieldDiskSize: 'Target Disk Size',
      fieldDiskSizeHint: 'Minimum {min} GiB; 128 GiB or 256 GiB recommended.',
      errDiskSizeInvalid: 'Disk size must be at least {min} GiB.',
      fieldWorkDir: 'Work Directory',
      fieldWorkDirDefault: 'Leave blank to use the plugin data directory (<pluginDataDir>) by default.',
      sectionImportFiles: 'Existing Disk & Boot Files',
      fieldImportBuild: 'Installed macOS version',
      fieldImportBuildDesc: 'Select the version installed on the disk and provide its matching EFI or OpenCore image. Importing keeps the installed version.',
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
      fieldMemoryDescWithAvail: 'Host has {total} GB RAM ({avail} GB available); {rec} GB recommended.',
      fieldMemoryDescTight: 'Host has {total} GB RAM ({avail} GB available) — host available memory is tight; close memory-heavy apps first (form defaults to the 4 GB minimum).',
      fieldDiskController: 'Disk Controller',
      fieldDiskControllerDesc: 'Defaults to NVMe; older runtimes without controller switching fall back to AHCI automatically.',
      diskControllerNvme: 'NVMe (Recommended — balanced compatibility & speed)',
      diskControllerVirtio: 'VirtIO (Experimental — faster I/O on newer runtimes)',
      diskControllerAhci: 'AHCI / SATA (Compatibility fallback, slower)',
      diskControllerShortNvme: 'NVMe',
      diskControllerShortVirtio: 'VirtIO',
      diskControllerShortAhci: 'AHCI',
      fieldResolution: 'Display Resolution',
      fieldResolutionDesc: 'Prefer 1920×1080 or 1440×900; high resolutions (2.5K/4K) with macOS 27 Liquid Glass live blur can feel sluggish.',
      resOpt1280x800: '1280 × 800',
      resOpt1440x900: '1440 × 900 (Low-load smooth)',
      resOpt1920x1080: '1920 × 1080 (Recommended · Full HD)',
      resOpt2560x1440: '2560 × 1440 (QHD)',
      resOpt2560x1600: '2560 × 1600 (Retina)',
      resOpt3840x2160: '3840 × 2160 (4K UHD)',
      fieldFixedDisplayMode: 'Lock guest display resolution',
      fieldFixedDisplayModeDesc: 'Renders at fixed guest pixels and scales to fit, cutting fullscreen textures from 4K (31.6 MiB) down to 1080p (7.9 MiB) / 1440×900 (4.9 MiB) to reduce Liquid Glass lag.',
      fieldFixedDisplayModeUnsupported: 'Current runtime does not support fixed guest display mode (resolution is only used as initial window size). Update runtime to enable.',
      fieldFixedDisplayModeSVGAHint: 'Only takes effect in Reims vGPU mode; Reims GPU kext injection is currently off (VMware SVGA default), so enabling this only saves a preference.',
      fieldLogsEnabled: 'Enable diagnostic serial log',
      fieldLogsEnabledDesc: 'Off by default (quiet mode) to avoid frequent serial disk I/O while keeping host error logs; enable anytime for troubleshooting.',
      vmDisplayModeFixed: 'Fixed pixels',
      vmDisplayModeFixedSVGAPref: 'Fixed pixels (Reims vGPU only / preference)',
      vmDisplayModeWindow: 'Follow window',
      vmLoggingQuiet: 'Quiet mode',
      vmLoggingEnabled: 'Serial log',
      vmTogglesLabel: 'Runtime options',
      vmDisplayModeSwitchToFixed: 'Lock Pixels',
      vmDisplayModeSwitchToWindow: 'Follow Window',
      vmDisplayModeApplying: 'Switching…',
      vmDisplayModeUnsupportedHint: 'Runtime does not support fixed display mode',
      vmDisplayModeSucceededFixed: 'Enabled fixed guest display resolution for VM {name} (takes effect on next cold boot).',
      vmDisplayModeSucceededWindow: 'Switched VM {name} back to window-following display resolution (takes effect on next cold boot).',
      vmDisplayModeFailed: 'Failed to switch display mode for VM {name}: {err}',
      vmLoggingEnable: 'Enable Serial Log',
      vmLoggingDisable: 'Disable Serial Log',
      vmLoggingApplying: 'Switching…',
      vmLoggingSucceededOn: 'Enabled diagnostic serial log for VM {name}.',
      vmLoggingSucceededOff: 'Disabled serial log for VM {name} (quiet mode).',
      vmLoggingFailed: 'Failed to switch serial logging for VM {name}: {err}',
      vmBootMenuAuto: 'Auto-boot (skip menu)',
      vmBootMenuShown: 'Show OpenCore boot menu',
      vmBootMenuShowBtn: 'Show Boot Menu',
      vmBootMenuAutoBtn: 'Auto-boot (Skip Menu)',
      vmBootMenuApplying: 'Switching…',
      vmBootMenuSuspendedHint: 'VM is suspended; resume and shut down before changing boot menu',
      vmBootMenuUnavailableHint: 'Cannot change boot menu right now (requires a stopped VM with saved OpenCore EFI; run Repair Boot if EFI is missing)',
      vmBootMenuSucceededAuto: 'Set VM {name} to auto-boot (skip OpenCore boot menu).',
      vmBootMenuSucceededShow: 'Enabled OpenCore boot menu for VM {name} (for Recovery 26.7.3 selection; press Space if auxiliary entries are hidden).',
      vmBootMenuFailed: 'Failed to switch OpenCore boot menu for VM {name}: {err}',
      vmCtrlLabel: 'Disk controller',
      vmCtrlApply: 'Switch',
      vmCtrlApplying: 'Switching…',
      vmCtrlSuspendedHint: 'VM is suspended; resume and shut down before switching',
      vmCtrlUnavailableHint: 'Controller cannot be switched in the current state (ensure the VM is fully stopped)',
      vmCtrlSucceeded: 'Switched VM {name} disk controller to {to} (was {from}).',
      vmCtrlSucceededNoPrev: 'Switched VM {name} disk controller to {to}.',
      vmCtrlFailed: 'Failed to switch disk controller for VM {name}: {err}',
      vmSpecCores: '{n} cores',
      opElapsed: 'Elapsed {dur}',
      copyDiagnostics: 'Copy Diagnostics',
      copyDiagnosticsDone: 'Copied!',
      copyDiagnosticsFailed: 'Copy failed',
      resultGPUInjected: 'GPU kexts injected',
      resultZeroCopyTakeover: 'Zero-copy takeover',
      resultControllerFallbackTitle: 'Disk controller fell back to AHCI',
      resultTipsTitle: 'First-Boot Smoothness Tips',
      resultTipIndexing: 'After first boot, macOS runs Spotlight indexing and Photos analysis in the background — give it a few minutes for CPU usage to settle.',
      resultTipBootMenu: 'New builds skip the OpenCore boot menu by default to boot straight into macOS; to enter Recovery 26.7.3, press Esc / 0 at boot or toggle “Show OpenCore boot menu” on the stopped VM card above. If Recovery is not listed in the menu (e.g. HideAuxiliary=true), press Space to show auxiliary entries.',
      resultTipBootMenuBuildShown: 'The OpenCore boot menu is enabled for this VM (once stopped, you can switch it to auto-boot on the VM card above); if Recovery 26.7.3 is not listed in the menu (e.g. HideAuxiliary=true), press Space to show auxiliary entries.',
      resultTipBootMenuImportShown: 'This imported VM currently keeps the OpenCore boot menu visible (once stopped, you can switch it to auto-boot on the VM card above); if Recovery 26.7.3 is not listed in the menu (e.g. HideAuxiliary=true), press Space to show auxiliary entries.',
      resultTipBootMenuImportAuto: 'This imported VM is currently set to skip the OpenCore boot menu and boot straight into macOS; to enter Recovery 26.7.3, press Esc / 0 at boot or toggle “Show OpenCore boot menu” on the stopped VM card above. If Recovery is not listed in the menu (e.g. HideAuxiliary=true), press Space to show auxiliary entries.',
      resultTipBootMenuImportUnknown: 'When omitted during import, the original EFI boot menu setting is preserved; to enter Recovery 26.7.3, press Esc / 0 at boot (if Recovery 26.7.3 is not listed in the menu, e.g. HideAuxiliary=true, press Space to show auxiliary entries). To toggle the OpenCore boot menu directly on the VM card, stop the VM and provide the corresponding EFI directory via “Repair Boot” first.',
      resultTipBootMenuUnknown: 'To enter Recovery 26.7.3, press Esc / 0 at boot or enable “Show OpenCore boot menu” on the stopped VM card above. If Recovery is not listed in the menu (e.g. HideAuxiliary=true), press Space to show auxiliary entries.',
      resultTipLiquidGlass: 'If you see UI flicker (macOS 27 Liquid Glass) or high-res lag, enable “Reduce transparency” and “Reduce motion” in guest System Settings → Accessibility → Display, switch to 1920×1080 with fixed guest display mode, or after updating the engine, run “Repair Boot” with “Inject current runtime Reims GPU kexts” checked and apply repair.',
      cacheTitle: 'Cache & Temp Storage',
      cacheSafetyNote: 'Safe cleanup only removes plugin caches and stale temp folders; it never touches VM disks, OpenCore images, or external files you picked manually.',
      cacheDirLabel: 'Cache dir:',
      cacheWorkDirLabel: 'Data dir:',
      cacheSummarySub: '{n} item(s)',
      cacheSummaryEmpty: 'No cached files',
      cacheScopeDownloads: 'Auto-downloaded files',
      cacheScopeDownloadsDesc: 'IPSW, Tahoe installer, PSP, and standalone CPython',
      cacheScopePartial: 'Partial downloads (.part)',
      cacheScopePartialDesc: 'Incomplete temporary download files',
      cacheScopeGenerated: 'Generated repair cache',
      cacheScopeGeneratedDesc: 'Reusable on-donor generated repair outputs (keeps manual source-inputs)',
      cacheScopeStaleWorkspaces: 'Stale temp workspaces',
      cacheScopeStaleWorkspacesDesc: 'Leftover goldengate-* directories from interrupted builds',
      cacheBucketCount: '{n} item(s)',
      cacheCleanOne: 'Clean',
      cacheCleanSelected: 'Clean Selected',
      cacheCleanAll: 'Clean All Cache',
      cacheCleaning: 'Cleaning…',
      cacheConfirmYes: 'Confirm Clean',
      cacheConfirmPrompt: 'Confirm safe cleanup of selected cache (~{size})? VM disks and external files are never touched.',
      cacheCleanSucceeded: 'Safely removed {count} cached item(s), freeing {size}.',
      cacheCleanFailed: 'Failed to clear cache: {err}',
      cacheExternalBusy: 'Another process is currently running an operation, so cache cleanup is temporarily disabled. Refresh status once it finishes.',
      cacheRefreshLock: 'Refresh Status',
      spaceBudgetNote: 'Space & time estimate: separate work volume ≥ {sep} GiB, separate target volume ≥ {target} GiB, same volume ≥ {same} GiB{zeroCopyNote}{missingNote}; first online download ~44 GB, first cold build ~1.5–2 hours.',
      spaceBudget273: 'Separate work volume ≥ {sep} GiB, separate target volume ≥ {target} GiB, same volume ≥ {same} GiB{zeroCopyNote}{missingNote}. The main downloads total about 45 GB. One test build took 79 min 18 s with the files already cached.',
      spaceBudgetZeroCopySuffix: ' (zero-copy takeover)',
      spaceBudgetMissingSuffix: ' (add {missing} missing cache if cache shares that volume; separate cache volume is budgeted separately)',
      fieldWorkDirBudget: 'Leave blank to use the plugin data directory (<pluginDataDir>); separate work volume ~{sep} GiB, separate target volume ~{target} GiB, same volume ~{same} GiB{zeroCopyNote}{missingNote}.',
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

  function formatDuration(seconds) {
    const n = Number(seconds);
    if (!Number.isFinite(n) || n < 0) return '';
    const total = Math.floor(n);
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    if (h > 0) {
      return `${h}h ${String(m).padStart(2, '0')}m ${String(s).padStart(2, '0')}s`;
    }
    if (m > 0) {
      return `${m}m ${String(s).padStart(2, '0')}s`;
    }
    return `${s}s`;
  }

  function normalizeDiskControllerOrEmpty(raw) {
    const val = String(raw || '').trim().toLowerCase();
    return DISK_CONTROLLERS.includes(val) ? val : '';
  }

  function normalizeDiskController(raw) {
    return normalizeDiskControllerOrEmpty(raw) || 'nvme';
  }

  function diskControllerShortLabel(locale, ctrl) {
    const c = normalizeDiskControllerOrEmpty(ctrl);
    if (c === 'virtio') return translate(locale, 'diskControllerShortVirtio');
    if (c === 'ahci') return translate(locale, 'diskControllerShortAhci');
    if (c === 'nvme') return translate(locale, 'diskControllerShortNvme');
    return String(ctrl || '').trim();
  }

  function canChangeVMDiskController(vm) {
    if (!vm || typeof vm !== 'object') return false;
    if (typeof vm.canChangeDiskController === 'boolean') {
      return vm.canChangeDiskController;
    }
    return String(vm.state || '').toLowerCase() === 'stopped' && !vm.suspended;
  }

  function canChangeVMDisplayMode(vm) {
    if (!vm || typeof vm !== 'object') return false;
    if (typeof vm.canChangeDisplayMode === 'boolean') {
      return vm.canChangeDisplayMode;
    }
    return canChangeVMDiskController(vm);
  }

  function canChangeVMLogging(vm) {
    if (!vm || typeof vm !== 'object') return false;
    return vm.canChangeLogging === true;
  }

  function canChangeVMBootMenu(vm) {
    if (!vm || typeof vm !== 'object') return false;
    if (vm.canChangeBootMenu !== true) return false;
    const st = String(vm.state || '').toLowerCase();
    if (st === 'running' || vm.suspended) return false;
    return true;
  }

  function resolveResultBootMenuTipKey(mode, showBootMenu) {
    const isImport = String(mode || '').trim().toLowerCase() === 'import';
    if (showBootMenu === false) {
      return isImport ? 'resultTipBootMenuImportAuto' : 'resultTipBootMenu';
    }
    if (showBootMenu === true) {
      return isImport ? 'resultTipBootMenuImportShown' : 'resultTipBootMenuBuildShown';
    }
    return isImport ? 'resultTipBootMenuImportUnknown' : 'resultTipBootMenuUnknown';
  }

  function isDisplayFixedModeSupported(status) {
    return Boolean(status && status.displayFixedModeSupported === true);
  }

  function isBuildLogsOptionSupported(status) {
    return Boolean(status && typeof status.displayFixedModeSupported === 'boolean');
  }

  function isSVGAOnlyGraphics(graphics) {
    return String(graphics || '').trim().toLowerCase() === 'vmware-svga';
  }

  function isSameVolumeZeroCopy(status) {
    const sb = (status && status.spaceBudget && typeof status.spaceBudget === 'object') ? status.spaceBudget : null;
    if (!sb) return false;
    return sb.sameVolumeUsesZeroCopy === true || Number(sb.sameVolumeDiskMultiplier) === 1;
  }

  function computeSpaceBudget(status, diskSizeGiB) {
    const st = status || {};
    const sb = (st.spaceBudget && typeof st.spaceBudget === 'object') ? st.spaceBudget : null;
    const minDisk = (Number(st.minDiskSizeGiB) > 0) ? Math.round(Number(st.minDiskSizeGiB)) : 80;
    const parsedDisk = Number(diskSizeGiB);
    const disk = (Number.isFinite(parsedDisk) && parsedDisk >= minDisk) ? Math.round(parsedDisk) : minDisk;
    const sepOverhead = (sb && Number(sb.workSeparateOverheadGiB) > 0) ? Math.round(Number(sb.workSeparateOverheadGiB)) : 72;
    const targetOverhead = (sb && Number(sb.targetOverheadGiB) > 0) ? Math.round(Number(sb.targetOverheadGiB)) : 8;
    const zeroCopy = isSameVolumeZeroCopy(st);
    const sameDiskMult = (sb && Number(sb.sameVolumeDiskMultiplier) > 0) ? Number(sb.sameVolumeDiskMultiplier) : (zeroCopy ? 1 : 2);
    const sameExtra = (sb && Number(sb.sameVolumeExtraGiB) > 0) ? Math.round(Number(sb.sameVolumeExtraGiB)) : (zeroCopy ? sepOverhead : 8);
    const targetFloorGiB = (sb && Number(sb.targetMinFreeGiB) > 0)
      ? Math.round(Number(sb.targetMinFreeGiB))
      : ((Number(st.minFreeSpaceGiB) > 0) ? Math.round(Number(st.minFreeSpaceGiB)) : 120);
    const sepGiB = disk + sepOverhead;
    const targetGiB = Math.max(targetFloorGiB, disk + targetOverhead);
    const sameGiB = zeroCopy
      ? Math.max(sepGiB, targetGiB)
      : Math.max(sepGiB, targetGiB, Math.round(sameDiskMult * disk) + sameExtra);
    const cacheMissingBytes = (sb && Number(sb.cacheMissingBytes) > 0) ? Number(sb.cacheMissingBytes) : 0;
    return { sepGiB, targetGiB, sameGiB, targetMinFreeGiB: targetGiB, cacheMissingBytes };
  }

  function normalizeTimings(raw) {
    if (!Array.isArray(raw)) return [];
    const out = [];
    for (const item of raw) {
      if (!item || typeof item !== 'object') continue;
      const dur = Number(item.durationSeconds);
      if (!Number.isFinite(dur) || dur < 0) continue;
      out.push({
        step: String(item.step || '').trim(),
        label: String(item.label || item.step || '').trim(),
        durationSeconds: Math.floor(dur),
      });
    }
    return out;
  }

  function targetOS(state, build = state.mode === 'import' ? state.importBuild : state.targetBuild) {
    return build === '26C62'
      ? { version: '27.3', build: '26C62' }
      : { version: '27.2.1', build: '26B131' };
  }

  function releaseManifestPath(state) {
    return state.targetBuild === '26C62' ? '' : trimPath(state.releaseManifestPath);
  }

  function buildDiagnosticSummary(state) {
    const st = (state && state.status) || {};
    const host = st.host || {};
    const op = state && state.operation;
    const res = op && op.result;
    const lines = [];
    const target = targetOS(state, res?.build || op?.targetBuild);
    const donor = state.mode === 'import' ? '' : ` · Donor ${st.donorBuild || '25G342'}`;
    const rt = st.runtimeCommit || 'unknown';
    const pluginVer = (st && st.pluginVersion) || PLUGIN_VERSION;
    lines.push(`Golden Gate v${pluginVer} · macOS ${target.version} (${target.build})${donor} · Runtime ${rt}`);
    if (op) {
      const opLine = [
        `Mode: ${op.mode || state.mode || 'build'}`,
        `VM: ${op.vmName || state.name || ''}`,
        `Status: ${op.status || ''}`,
        `Step: ${op.step || ''} (${Number.isFinite(Number(op.progress)) ? op.progress : 0}%)`,
      ].join(' · ');
      lines.push(opLine);
      if (op.substep) lines.push(`Substep: ${op.substep}`);
      if (op.elapsedSeconds !== null && op.elapsedSeconds !== undefined && Number.isFinite(Number(op.elapsedSeconds))) {
        lines.push(`Elapsed: ${formatDuration(op.elapsedSeconds)}`);
      }
      const timings = normalizeTimings(op.timings);
      if (timings.length > 0) {
        lines.push(`Timings: ${timings.map((tm) => `${tm.label || tm.step}=${formatDuration(tm.durationSeconds)}`).join(', ')}`);
      }
    }
    const submittedCtrl = (op && op.requestedDiskController)
      ? normalizeDiskControllerOrEmpty(op.requestedDiskController)
      : '';
    const requestedCtrl = submittedCtrl || normalizeDiskController(state && state.diskController);
    const hasResult = Boolean(res && typeof res === 'object');
    const effectiveCtrl = hasResult ? normalizeDiskControllerOrEmpty(res.diskController) : '';
    const ctrl = hasResult ? (effectiveCtrl || 'unknown') : requestedCtrl;
    const resolution = (res && res.resolution) || (state && state.resolution) || '1920x1080';
    const cpus = (res && res.cpus) || (state && state.cpus) || 4;
    const mem = (res && res.memory) || `${(state && state.memGB) || 8}G`;
    const graphics = (res && res.graphics)
      || (state && ((state.mode === 'import' ? state.importInjectGPU : state.buildInjectGPU) && st.prebuiltKextsReady ? 'reims-vgpu' : 'default'))
      || 'default';
    const gpu = (res && res.gpu) || (state && state.gpu) || 'auto';
    const fixedDisplayVal = (hasResult && typeof res.fixedDisplayMode === 'boolean')
      ? res.fixedDisplayMode
      : (op && typeof op.requestedFixedDisplayMode === 'boolean')
        ? op.requestedFixedDisplayMode
        : (!hasResult ? Boolean(state && state.fixedDisplayMode && isDisplayFixedModeSupported(st)) : 'unknown');
    const logsVal = (hasResult && typeof res.logsEnabled === 'boolean')
      ? res.logsEnabled
      : (op && typeof op.requestedLogsEnabled === 'boolean')
        ? op.requestedLogsEnabled
        : (!hasResult ? Boolean(state && state.logsEnabled) : 'unknown');
    const configParts = [`diskController=${ctrl}`];
    if (hasResult && !effectiveCtrl && submittedCtrl) {
      configParts.push(`requestedDiskController=${submittedCtrl}`);
    }
    configParts.push(
      `resolution=${resolution}`,
      `fixedDisplayMode=${fixedDisplayVal}`,
      `logsEnabled=${logsVal}`,
      `cpus=${cpus}`,
      `memory=${mem}`,
      `graphics=${graphics}`,
      `gpu=${gpu}`,
    );
    if (hasResult && res.zeroCopyTakeover === true) {
      configParts.push('zeroCopyTakeover=true');
    }
    lines.push(`Config: ${configParts.join(' · ')}`);
    if (res && res.diskControllerFallback) {
      lines.push(`Controller fallback: ${res.diskControllerFallback}`);
    }
    const availRam = Number(host.availableRAMGB);
    const ramDesc = (Number.isFinite(availRam) && availRam > 0)
      ? `${host.totalRAMGB || '?'} GB (${Math.round(availRam * 10) / 10} GB available)`
      : `${host.totalRAMGB || '?'} GB`;
    lines.push(`Host: ${host.os || 'unknown'}/${host.arch || 'unknown'} · ${host.logicalCPUs || '?'} threads · RAM ${ramDesc}`);
    if (op && op.error) {
      lines.push(`Error: ${op.error}`);
    }
    return lines.join('\n');
  }

  function recommendedCPUs(host) {
    const total = Math.max(Number(host?.logicalCPUs) || 4, 1);
    let rec;
    if (total <= 2) rec = total;
    else if (total <= 4) rec = 2;
    else if (total <= 8) rec = 4;
    else if (total <= 16) rec = Math.min(8, Math.floor(total / 2));
    else rec = Math.min(12, Math.floor(total / 2));

    const avail = Number(host?.availableRAMGB);
    if (Number.isFinite(avail) && avail > 0 && avail < 10) {
      return Math.min(rec, 4);
    }
    return rec;
  }

  function isAvailableMemoryTight(host) {
    const avail = Number(host && host.availableRAMGB);
    if (!Number.isFinite(avail) || avail <= 0) return false;
    return Math.floor(avail * 0.55) < 4;
  }

  function recommendedMemoryGB(host) {
    const total = Math.max(Number(host?.totalRAMGB) || 16, 4);
    let base;
    if (total <= 8) base = 4;
    else if (total <= 16) base = 8;
    else base = 16;

    const avail = Number(host?.availableRAMGB);
    if (Number.isFinite(avail) && avail > 0) {
      const availCap = Math.max(4, Math.floor(avail * 0.55));
      return Math.max(4, Math.min(base, availCap));
    }
    return base;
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
    const donor = status?.donors?.find(d => d.name === state.donorName);
    const sshUserError = state.mode === 'build' && donor && !donor.sshUser && !state.sshUser.trim()
      ? 'required'
      : validateSSHUser(state.sshUser, state.mode);
    const hasManifest = Boolean(releaseManifestPath(state));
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

    const useLocalIpsw = trimPath(state.ipswPath) && !(state.mode === 'build' && state.downloadIPSW);
    const ipswMismatch = state.ipswInfo?.supported && state.ipswInfo.build !== targetOS(state).build;
    const ipswOk = !useLocalIpsw || (!state.ipswInspecting && !state.ipswError && !ipswMismatch
      && (state.ipswInfo === null || state.ipswInfo.supported));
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
    if (supported && !state.statusLoading && !isRunning && !nameError && ipswOk) {
      if (state.mode === 'build') {
        const gpuInjectOk = !state.buildInjectGPU || kextsReady;
        canSubmit = Boolean(state.donorName)
          && !kdkRequired
          && !sshUserError
          && !releaseSigError
          && !diskSizeError
          && gpuInjectOk;
      } else {
        const gpuInjectOk = !state.importInjectGPU || (hasImportBoot && kextsReady);
        canSubmit = state.importBuild !== '' && hasImportDisk && hasImportBoot && !importOvmfError && gpuInjectOk;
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
      ipswMismatch,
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
      targetBuild: targetOS(state).build,
      name: trimmedName,
      targetDir: trimPath(state.targetDir),
      cpus,
      memory: `${memGB}G`,
      resolution: state.resolution || '1920x1080',
      gpu: state.gpu || 'auto',
      diskController: normalizeDiskController(state.diskController),
      fixedDisplayMode: Boolean(state.fixedDisplayMode && isDisplayFixedModeSupported(status)),
      logsEnabled: Boolean(state.logsEnabled && isBuildLogsOptionSupported(status)),
      start: Boolean(state.startAfter),
    };

    if (state.mode === 'build') {
      const manifestPath = releaseManifestPath(state);
      const sshKeyPath = trimPath(state.sshKeyPath);
      const buildArgs = Object.assign(shared, {
        donorName: state.donorName || '',
        sshUser: String(state.sshUser || '').trim(),
        downloadIPSW: Boolean(state.downloadIPSW),
        ipswPath: state.downloadIPSW ? '' : trimPath(state.ipswPath),
        kdkPath: trimPath(state.kdkPath),
        releaseManifestPath: manifestPath,
        releaseSigPath: (manifestPath && !state.allowUnsignedRelease) ? trimPath(state.releaseSigPath) : '',
        allowUnsignedRelease: Boolean(manifestPath && state.allowUnsignedRelease),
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
      if (!targetParent || !e || e.source !== targetParent) return;
      const msg = e.data;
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
    const clipboard = options.clipboard || null;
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
      setupOpen: false,
      addingVM: false,
      buildVisited: false,
      autoBootFiles: false,
      pickingDisk: false,
      diskPickError: '',
      detectedBuild: '',
      mode: 'build',
      name: 'macos-goldengate',
      targetDir: '',
      cpus: 4,
      memGB: 8,
      diskController: 'nvme',
      resolution: '1920x1080',
      fixedDisplayMode: false,
      logsEnabled: false,
      gpu: 'auto',
      startAfter: false,
      hardwareInitialized: false,

      // Build mode
      targetBuild: '26B131',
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
      importBuild: '26B131',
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
      launchedVMFixedDisplayMode: false,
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

      // Locked VM disk controller switching
      vmDiskControllerDrafts: {},
      changingControllerVMName: '',
      changedControllerVMName: '',
      changedControllerTo: '',
      changedControllerFrom: '',
      changeControllerError: '',
      changeControllerErrorVMName: '',

      // Locked VM display mode & serial logging switching
      changingDisplayModeVMName: '',
      changedDisplayModeVMName: '',
      changedDisplayModeTo: false,
      changeDisplayModeError: '',
      changeDisplayModeErrorVMName: '',
      changingLoggingVMName: '',
      changedLoggingVMName: '',
      changedLoggingTo: false,
      changeLoggingError: '',
      changeLoggingErrorVMName: '',
      changingBootMenuVMName: '',
      changedBootMenuVMName: '',
      changedBootMenuTo: false,
      changeBootMenuError: '',
      changeBootMenuErrorVMName: '',

      // Diagnostic & guide command copy feedback
      diagCopied: false,
      diagCopyError: '',
      guideCopyStates: {},
      guideDocStates: {},

      // Cache cleanup state
      cacheSelectedScopes: {},
      cacheConfirmScopes: null,
      clearingCache: false,
      cacheFeedback: null,
    };

    let ipswReqSeq = 0;
    let opPollSeq = 0;
    let statusReqSeq = 0;
    let inFlightPolls = 0;
    let pollTimer = null;
    let vmTimer = null;
    let checkingVMs = false;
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
      if (!op || typeof op !== 'object') return false;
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
        return false;
      }
      const nextStep = (typeof op.step === 'string' && STEP_ORDER.includes(op.step))
        ? op.step
        : (prev && STEP_ORDER.includes(prev.step) ? prev.step : 'download');
      const autoStarted = (extra && extra.autoStarted !== undefined)
        ? Boolean(extra.autoStarted)
        : (prev && prev.operationId === nextOpId ? Boolean(prev.autoStarted) : false);
      const requestedDiskController = (extra && extra.requestedDiskController !== undefined)
        ? normalizeDiskControllerOrEmpty(extra.requestedDiskController)
        : (op.requestedDiskController !== undefined
          ? normalizeDiskControllerOrEmpty(op.requestedDiskController)
          : (prev && prev.operationId === nextOpId ? normalizeDiskControllerOrEmpty(prev.requestedDiskController) : ''));
      const requestedFixedDisplayMode = (extra && typeof extra.requestedFixedDisplayMode === 'boolean')
        ? extra.requestedFixedDisplayMode
        : (typeof op.requestedFixedDisplayMode === 'boolean'
          ? op.requestedFixedDisplayMode
          : (prev && prev.operationId === nextOpId && typeof prev.requestedFixedDisplayMode === 'boolean'
            ? prev.requestedFixedDisplayMode
            : undefined));
      const requestedLogsEnabled = (extra && typeof extra.requestedLogsEnabled === 'boolean')
        ? extra.requestedLogsEnabled
        : (typeof op.requestedLogsEnabled === 'boolean'
          ? op.requestedLogsEnabled
          : (prev && prev.operationId === nextOpId && typeof prev.requestedLogsEnabled === 'boolean'
            ? prev.requestedLogsEnabled
            : undefined));
      const accepted = (extra && extra.accepted !== undefined)
        ? Boolean(extra.accepted)
        : true;

      const nextElapsed = (op.elapsedSeconds !== undefined && op.elapsedSeconds !== null && Number.isFinite(Number(op.elapsedSeconds)) && Number(op.elapsedSeconds) >= 0)
        ? Math.floor(Number(op.elapsedSeconds))
        : (prev && prev.elapsedSeconds !== undefined ? prev.elapsedSeconds : null);
      const nextTimings = Array.isArray(op.timings)
        ? normalizeTimings(op.timings)
        : (prev && Array.isArray(prev.timings) ? prev.timings : []);
      const isTerminal = isTerminalOperationStatus(nextStatus);

      state.operation = {
        operationId: nextOpId,
        mode: op.mode === 'import' ? 'import' : (op.mode === 'build' ? 'build' : state.mode),
        targetBuild: op.result?.build || op.targetBuild || (prev?.operationId === nextOpId ? prev.targetBuild : undefined),
        vmName: op.vmName || (prev ? prev.vmName : state.name),
        status: nextStatus,
        step: nextStep,
        progress: Number.isFinite(Number(op.progress)) ? Math.max(0, Math.min(100, Math.round(Number(op.progress)))) : 0,
        message: op.message !== undefined ? (op.message || '') : (prev ? prev.message : ''),
        substep: op.substep !== undefined ? String(op.substep || '') : '',
        elapsedSeconds: nextElapsed,
        timings: nextTimings,
        cancelable: (isTerminal || nextStatus === 'canceling') ? false : (op.cancelable !== undefined ? Boolean(op.cancelable) : true),
        error: op.error || '',
        errorDetail: op.errorDetail || '',
        result: op.result || null,
        autoStarted,
        requestedDiskController,
        requestedFixedDisplayMode,
        requestedLogsEnabled,
        accepted,
      };
      if (state.operation.mode === 'build' || state.operation.mode === 'import') {
        state.mode = state.operation.mode;
      }
      if (state.operation.targetBuild) {
        if (state.mode === 'import') state.importBuild = state.operation.targetBuild;
        else state.targetBuild = state.operation.targetBuild;
      }
      if (isActiveOperationStatus(state.operation.status)) {
        if (state.operation.status === 'canceling') {
          state.canceling = true;
        }
        startPolling();
      } else {
        stopPolling();
        state.canceling = false;
        if (state.operation.status === 'done' && state.operation.result) {
          state.startRetryError = state.operation.result.startError || '';
          state.startedVM = state.operation.autoStarted && !state.startRetryError;
        }
      }
      return true;
    }

    async function settleOperationState(op, extra) {
      const applied = applyActiveOperation(op, extra);
      if (!applied) return false;
      const isTerminal = isTerminalOperationStatus(normalizeOperationStatus(state.operation && state.operation.status));
      if (isTerminal) {
        opPollSeq += 1;
        stopPolling();
      }
      notify();
      if (isTerminal && !destroyed && !(extra && extra.skipStatusRefresh)) {
        await refreshStatus();
      }
      return true;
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
      let shouldRefreshAfterTerminal = false;
      let pollResult = null;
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
          const applied = applyActiveOperation(res.operation);
          if (applied) {
            const isTerminal = isTerminalOperationStatus(normalizeOperationStatus(state.operation && state.operation.status));
            if (isTerminal) {
              opPollSeq += 1;
              stopPolling();
              shouldRefreshAfterTerminal = true;
            }
            notify();
          }
        }
        pollResult = res;
      } catch (err) {
        if (destroyed || reqSeq !== opPollSeq) return null;
        const cur = state.operation;
        if (!cur || !reqOpId || cur.operationId !== reqOpId) return null;
        if (isTerminalOperationStatus(normalizeOperationStatus(cur.status))) return null;
        if (isOperationNotFoundError(err, reqOpId)) {
          const errMsg = err && err.message ? err.message : String(err);
          const errDetail = (err && err.detail) || '';
          const applied = applyActiveOperation({
            operationId: cur.operationId,
            mode: cur.mode,
            vmName: cur.vmName,
            status: 'interrupted',
            step: cur.step,
            progress: cur.progress,
            message: t('interruptedNotFoundDesc', { id: reqOpId }),
            substep: '',
            cancelable: false,
            error: errMsg,
            errorDetail: errDetail,
            result: null,
          });
          if (applied) {
            opPollSeq += 1;
            stopPolling();
            notify();
            shouldRefreshAfterTerminal = true;
          }
        }
        pollResult = null;
      } finally {
        inFlightPolls = Math.max(0, inFlightPolls - 1);
      }
      if (shouldRefreshAfterTerminal && !destroyed) {
        await refreshStatus();
      }
      return pollResult;
    }

    function hasLiveProcess(vm) {
      const state = String(vm.state || '').toLowerCase();
      return state === 'running' || state === 'paused';
    }

    function syncVMPolling() {
      if (vmTimer !== null) clearInterval(vmTimer);
      vmTimer = null;
      if (!destroyed && state.visible && pollIntervalMs > 0 && state.status?.lockedVMs?.some(hasLiveProcess)) {
        vmTimer = setInterval(checkVMStates, pollIntervalMs);
      }
    }

    async function checkVMStates() {
      if (vmTimer === null || checkingVMs || state.statusLoading || isLockedVMActionBusy()) return;
      const timer = vmTimer;
      const seq = statusReqSeq;
      const current = () => timer === vmTimer && seq === statusReqSeq && !isLockedVMActionBusy();
      checkingVMs = true;
      try {
        const { vmStates } = await bridge.call('command.invoke', {
          command: 'status', args: { vmStatesOnly: true },
        });
        if (!current() || state.status.lockedVMs.every((vm) => vmStates[vm.name] === vm.state)) return;

        // Re-read suspension and permissions before restoring stopped-VM controls.
        const st = await readStatus();
        if (!current() || !st.supported) return;
        state.status.lockedVMs = st.lockedVMs;
        reconcileVMs();
        notify();
      } catch (err) {
        // A failed inventory query is not evidence of a shutdown. Retry on the next tick.
        if (current()) console.warn('Golden Gate VM status check failed', err);
      } finally {
        checkingVMs = false;
      }
    }

    function reconcileVMs() {
      const isLive = (name) => state.status?.lockedVMs?.some((vm) => vm.name === name && hasLiveProcess(vm));
      if (state.launchedVMName && !isLive(state.launchedVMName)) clearLaunchSuccess();
      const op = state.operation;
      if (state.startedVM && !isLive(op?.result?.name || op?.vmName)) state.startedVM = false;
      syncVMPolling();
    }

    function readStatus() {
      const args = state.targetBuild === '26C62' ? { targetBuild: state.targetBuild } : {};
      return bridge.call('command.invoke', { command: 'status', args });
    }

    async function refreshStatus() {
      const reqSeq = ++statusReqSeq;
      state.statusLoading = true;
      state.statusError = '';
      notify();
      try {
        const st = await readStatus();
        if (destroyed || reqSeq !== statusReqSeq) return null;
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

        if (!isDisplayFixedModeSupported(st)) {
          state.fixedDisplayMode = false;
        }

        if (st && st.host && !state.hardwareInitialized) {
          state.cpus = recommendedCPUs(st.host);
          state.memGB = recommendedMemoryGB(st.host);
          state.hardwareInitialized = true;
        }

        if (st && st.activeOperation) {
          applyActiveOperation(st.activeOperation);
        }
        reconcileVMs();

        return st;
      } catch (err) {
        if (destroyed || reqSeq !== statusReqSeq) return null;
        state.statusError = err && err.message ? err.message : String(err);
        return null;
      } finally {
        if (!destroyed && reqSeq === statusReqSeq) {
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
        if (state.visible !== nextVisible) {
          state.visible = nextVisible;
          syncVMPolling();
          if (nextVisible) void checkVMStates();
        }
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
      if (isOperationActive(state.operation) || state.pickingDisk) return;
      if (nextMode !== 'build' && nextMode !== 'import') return;
      state.setupOpen = true;
      state.diskPickError = '';
      state.mode = nextMode;
      if (state.operation && !isOperationActive(state.operation)) {
        opPollSeq += 1;
        state.operation = null;
        state.startedVM = false;
        state.startRetryError = '';
      }
      notify();
    }

    async function chooseSystemDisk() {
      if (state.pickingDisk || isOperationActive(state.operation)) return;
      state.pickingDisk = true;
      state.diskPickError = '';
      notify();
      let picked;
      try {
        picked = await bridge.call('command.invoke', {
          command: 'pick-path',
          args: { kind: 'file', importDisk: true, title: t('pickDiskTitle'), filter: FILE_FILTERS.disk, initialPath: trimPath(state.diskPath) },
        });
      } catch (err) {
        state.diskPickError = err.message;
      } finally {
        state.pickingDisk = false;
      }
      if (destroyed) return;
      if (!picked || picked.canceled || !picked.path || isOperationActive(state.operation)) {
        notify();
        return;
      }
      const files = picked.import;
      state.autoBootFiles = true;
      state.diskPath = picked.path;
      state.detectedBuild = files.build || '';
      state.importBuild = state.detectedBuild;
      state.openCorePath = files.openCorePath || '';
      state.efiDir = files.efiDir || '';
      state.ovmfDir = files.ovmfDir || '';
      state.importTouched = true;
      state.importInjectGPU = Boolean(state.status.prebuiltKextsReady && (state.efiDir || state.openCorePath));
      state.ipswPath = '';
      invalidateIpswInspection();
      const boot = el('import-details');
      if (boot) boot.open = !state.efiDir && !(state.openCorePath && state.ovmfDir);
      setMode('import');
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
        if (state.diskPath !== next && state.autoBootFiles) {
          state.openCorePath = state.efiDir = state.ovmfDir = '';
          state.importInjectGPU = false;
          state.importBuild = state.detectedBuild = '';
          state.autoBootFiles = false;
        }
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
      if (state.pickingDisk) return null;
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
        targetBuild: args.targetBuild,
        vmName: frozenName,
        status: 'running',
        step: frozenMode === 'build' ? 'download' : 'prepare',
        progress: 0,
        message: '',
        substep: '',
        elapsedSeconds: null,
        timings: [],
        cancelable: true,
        error: '',
        errorDetail: '',
        result: null,
        autoStarted: frozenStart,
        requestedDiskController: normalizeDiskController(args.diskController),
        requestedFixedDisplayMode: Boolean(args.fixedDisplayMode),
        requestedLogsEnabled: Boolean(args.logsEnabled),
        accepted: false,
      };
      notify();
      scrollElementIntoView(el('panel-progress'));

      const submittedDiskController = normalizeDiskController(args.diskController);
      const submittedFixedDisplayMode = Boolean(args.fixedDisplayMode);
      const submittedLogsEnabled = Boolean(args.logsEnabled);
      const submitExtra = {
        autoStarted: frozenStart,
        requestedDiskController: submittedDiskController,
        requestedFixedDisplayMode: submittedFixedDisplayMode,
        requestedLogsEnabled: submittedLogsEnabled,
      };
      try {
        const res = await bridge.call('command.invoke', {
          command: frozenMode,
          args,
        });
        if (destroyed) return null;

        if (res && res.operation && typeof res.operation === 'object') {
          await settleOperationState(res.operation, submitExtra);
          return res;
        }

        const resStatus = res ? normalizeOperationStatus(res.status) : '';
        if (isActiveOperationStatus(resStatus)) {
          await settleOperationState({
            operationId: (res && res.operationId) || operationId,
            mode: frozenMode,
            vmName: frozenName,
            status: resStatus,
            step: frozenMode === 'build' ? 'download' : 'prepare',
            progress: 0,
            message: '',
            substep: '',
            cancelable: resStatus !== 'canceling',
            error: '',
            errorDetail: '',
            result: null,
          }, submitExtra);
          return res;
        }

        // Fallback for synchronous terminal response
        const terminalStatus = isTerminalOperationStatus(resStatus) ? resStatus : 'done';
        await settleOperationState({
          operationId: (res && res.operationId) || operationId,
          mode: frozenMode,
          vmName: (res && res.name) || frozenName,
          status: terminalStatus,
          step: (res && typeof res.step === 'string' && STEP_ORDER.includes(res.step))
            ? res.step
            : (terminalStatus === 'done' ? 'complete' : state.operation.step),
          progress: (res && Number.isFinite(Number(res.progress)))
            ? Number(res.progress)
            : (terminalStatus === 'done' ? 100 : state.operation.progress),
          message: (res && typeof res.message === 'string') ? res.message : '',
          substep: (res && typeof res.substep === 'string') ? res.substep : '',
          cancelable: false,
          error: (res && res.error) || '',
          errorDetail: (res && res.errorDetail) || '',
          result: terminalStatus === 'done' ? res : null,
        }, submitExtra);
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
          await settleOperationState(snapshot, { autoStarted: frozenStart });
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

        await settleOperationState({
          operationId: state.operation.operationId,
          mode: state.operation.mode,
          vmName: (snapshot && snapshot.vmName) || state.operation.vmName,
          step: nextStep,
          progress: (snapshot && Number.isFinite(Number(snapshot.progress)))
            ? Math.max(0, Math.min(100, Math.round(Number(snapshot.progress))))
            : state.operation.progress,
          message: (snapshot && typeof snapshot.message === 'string') ? snapshot.message : state.operation.message,
          substep: (snapshot && typeof snapshot.substep === 'string') ? snapshot.substep : '',
          elapsedSeconds: (snapshot && snapshot.elapsedSeconds !== undefined && snapshot.elapsedSeconds !== null && Number.isFinite(Number(snapshot.elapsedSeconds)))
            ? Math.floor(Number(snapshot.elapsedSeconds))
            : state.operation.elapsedSeconds,
          timings: (snapshot && Array.isArray(snapshot.timings)) ? normalizeTimings(snapshot.timings) : (state.operation.timings || []),
          status: finalStatus,
          cancelable: false,
          error: finalError,
          errorDetail: finalDetail,
          result: null,
        }, { autoStarted: frozenStart, accepted: Boolean(snapshot) });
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
      const cancelOpId = state.operation.operationId;
      state.canceling = true;
      notify();
      try {
        const res = await bridge.call('command.invoke', {
          command: 'cancel',
          args: { operationId: cancelOpId },
        });
        if (destroyed) return null;
        const cur = state.operation;
        if (!cur || cur.operationId !== cancelOpId) {
          return null;
        }
        if (isTerminalOperationStatus(normalizeOperationStatus(cur.status))) {
          return res;
        }
        if (res && res.operation && typeof res.operation === 'object') {
          if (res.operation.operationId && res.operation.operationId !== cancelOpId) {
            return null;
          }
          await settleOperationState(res.operation);
          return res;
        }
        const resStatus = res ? normalizeOperationStatus(res.status) : '';
        if (isTerminalOperationStatus(resStatus)) {
          await settleOperationState({
            operationId: (res && res.operationId) || cancelOpId,
            mode: cur.mode,
            vmName: cur.vmName,
            status: resStatus,
            step: (res && typeof res.step === 'string' && STEP_ORDER.includes(res.step))
              ? res.step
              : cur.step,
            progress: (res && Number.isFinite(Number(res.progress)))
              ? Number(res.progress)
              : cur.progress,
            message: (res && typeof res.message === 'string') ? res.message : cur.message,
            substep: (res && typeof res.substep === 'string') ? res.substep : '',
            cancelable: false,
            error: (res && res.error) || (resStatus === 'error' ? cur.error : ''),
            errorDetail: (res && res.errorDetail) || (resStatus === 'error' ? cur.errorDetail : ''),
            result: (res && res.result) || null,
          });
        } else if (resStatus === 'canceling') {
          state.operation = Object.assign({}, cur, {
            status: 'canceling',
            cancelable: false,
          });
          notify();
        }
        return res;
      } catch {
        if (!destroyed && state.operation && state.operation.operationId === cancelOpId && !isTerminalOperationStatus(normalizeOperationStatus(state.operation.status))) {
          state.canceling = false;
          notify();
        }
        return null;
      }
    }

    function clearLaunchSuccess() {
      state.launchedVMName = '';
      state.launchedVMRestored = false;
      state.launchedVMGPUSynced = false;
      state.launchedVMFixedDisplayMode = false;
    }

    function clearLockedVMFeedback() {
      clearLaunchSuccess();
      state.launchError = '';
      state.launchErrorVMName = '';
      state.syncedGPUVMName = '';
      state.syncedGPUCommit = '';
      state.syncGPUError = '';
      state.syncGPUErrorVMName = '';
      state.repairedVMName = '';
      state.repairError = '';
      state.repairErrorVMName = '';
      state.changedControllerVMName = '';
      state.changedControllerTo = '';
      state.changedControllerFrom = '';
      state.changeControllerError = '';
      state.changeControllerErrorVMName = '';
      state.changedDisplayModeVMName = '';
      state.changedDisplayModeTo = false;
      state.changeDisplayModeError = '';
      state.changeDisplayModeErrorVMName = '';
      state.changedLoggingVMName = '';
      state.changedLoggingTo = false;
      state.changeLoggingError = '';
      state.changeLoggingErrorVMName = '';
      state.changedBootMenuVMName = '';
      state.changedBootMenuTo = false;
      state.changeBootMenuError = '';
      state.changeBootMenuErrorVMName = '';
    }

    function isLockedVMActionBusy() {
      return Boolean(
        state.launchingVMName
        || state.repairingVMName
        || state.syncingGPUVMName
        || state.changingControllerVMName
        || state.changingDisplayModeVMName
        || state.changingLoggingVMName
        || state.changingBootMenuVMName,
      );
    }

    async function launchVM(vmName) {
      const name = String(vmName || '').trim();
      if (!name || isLockedVMActionBusy()) return null;
      const op = state.operation;
      const isResultVM = () => op === state.operation && op?.status === 'done' && op.result
        && (op.result.name || op.vmName) === name;

      state.launchingVMName = name;
      clearLockedVMFeedback();
      if (isResultVM()) {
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
          state.launchedVMFixedDisplayMode = Boolean(out.fixedDisplayModeApplied);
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
          if (isResultVM()) {
            state.startedVM = true;
            state.startRetryError = '';
          }
          syncVMPolling();
          // An inventory requested before this launch can still report the VM as stopped.
          if (state.statusLoading) await refreshStatus();
        } else {
          const errMsg = (out && out.error) || 'Failed to start VM';
          state.launchError = errMsg;
          state.launchErrorVMName = name;
          if (isResultVM()) {
            state.startRetryError = errMsg;
          }
        }
        return out;
      } catch (err) {
        if (destroyed) return null;
        const errMsg = err && err.message ? err.message : String(err);
        state.launchError = errMsg;
        state.launchErrorVMName = name;
        if (isResultVM()) {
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
      if (!name || isLockedVMActionBusy()) return;
      if (isOperationActive(state.operation)) return;
      const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && hasLiveProcess(target)) return;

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
      if (!name || isLockedVMActionBusy()) return null;
      if (isOperationActive(state.operation)) return null;

      const kextsReady = Boolean(state.status && state.status.prebuiltKextsReady);
      const openCorePath = trimPath(state.repairOpenCorePath);
      const efiDir = trimPath(state.repairEFIDir);
      const injectReimsGPU = Boolean(state.repairInjectGPU && kextsReady);

      state.repairingVMName = name;
      clearLockedVMFeedback();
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
      if (!name || isLockedVMActionBusy()) return null;
      if (isOperationActive(state.operation)) return null;
      if (!state.status || !state.status.prebuiltKextsReady) return null;
      const lockedVMs = Array.isArray(state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && hasLiveProcess(target)) return null;

      state.syncingGPUVMName = name;
      clearLockedVMFeedback();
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

    function setDiskController(ctrl) {
      if (isOperationActive(state.operation)) return;
      state.diskController = normalizeDiskController(ctrl);
      notify();
    }

    function setFixedDisplayMode(enabled) {
      if (isOperationActive(state.operation)) return;
      if (!isDisplayFixedModeSupported(state.status)) {
        state.fixedDisplayMode = false;
      } else {
        state.fixedDisplayMode = Boolean(enabled);
      }
      notify();
    }

    function setLogsEnabled(enabled) {
      if (isOperationActive(state.operation)) return;
      if (!isBuildLogsOptionSupported(state.status)) {
        state.logsEnabled = false;
      } else {
        state.logsEnabled = Boolean(enabled);
      }
      notify();
    }

    function setVMDiskControllerDraft(vmName, ctrl) {
      const name = String(vmName || '').trim();
      if (!name) return;
      state.vmDiskControllerDrafts[name] = normalizeDiskController(ctrl);
      notify();
    }

    async function setVMDiskController(vmName, ctrl) {
      const name = String(vmName || '').trim();
      const targetCtrl = normalizeDiskControllerOrEmpty(ctrl || state.vmDiskControllerDrafts[name]);
      if (!name || !targetCtrl) return null;
      if (isLockedVMActionBusy()) return null;
      if (isOperationActive(state.operation)) return null;
      const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && !canChangeVMDiskController(target)) return null;

      state.changingControllerVMName = name;
      clearLockedVMFeedback();
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'set-vm-disk-controller',
          args: { name, diskController: targetCtrl, dataRoot: '' },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          state.changeControllerError = out.error || 'Failed to change disk controller';
          state.changeControllerErrorVMName = name;
          state.changingControllerVMName = '';
          notify();
          return out;
        }
        const appliedCtrl = normalizeDiskControllerOrEmpty(out && out.diskController) || targetCtrl;
        const prevCtrl = normalizeDiskControllerOrEmpty(out && out.previousDiskController) || '';
        state.changedControllerVMName = name;
        state.changedControllerTo = appliedCtrl;
        state.changedControllerFrom = prevCtrl;
        state.changeControllerError = '';
        state.changeControllerErrorVMName = '';
        delete state.vmDiskControllerDrafts[name];
        if (target) {
          target.diskController = appliedCtrl;
        }
        state.changingControllerVMName = '';
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.changedControllerVMName = '';
        state.changedControllerTo = '';
        state.changedControllerFrom = '';
        state.changeControllerError = err && err.message ? err.message : String(err);
        state.changeControllerErrorVMName = name;
        state.changingControllerVMName = '';
        notify();
        return null;
      }
    }

    async function setVMDisplayMode(vmName, fixedDisplayMode) {
      const name = String(vmName || '').trim();
      if (!name) return null;
      if (isLockedVMActionBusy() || isOperationActive(state.operation)) return null;
      if (!isDisplayFixedModeSupported(state.status)) return null;
      const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && !canChangeVMDisplayMode(target)) return null;
      const nextVal = typeof fixedDisplayMode === 'boolean'
        ? fixedDisplayMode
        : !(target && Boolean(target.fixedDisplayMode));

      state.changingDisplayModeVMName = name;
      clearLockedVMFeedback();
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'set-vm-display-mode',
          args: { name, fixedDisplayMode: nextVal, dataRoot: '' },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          state.changeDisplayModeError = out.error || 'Failed to switch display mode';
          state.changeDisplayModeErrorVMName = name;
          state.changingDisplayModeVMName = '';
          notify();
          return out;
        }
        const applied = (out && typeof out.fixedDisplayMode === 'boolean') ? out.fixedDisplayMode : nextVal;
        state.changedDisplayModeVMName = name;
        state.changedDisplayModeTo = applied;
        state.changeDisplayModeError = '';
        state.changeDisplayModeErrorVMName = '';
        if (target) {
          target.fixedDisplayMode = applied;
        }
        state.changingDisplayModeVMName = '';
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.changedDisplayModeVMName = '';
        state.changedDisplayModeTo = false;
        state.changeDisplayModeError = err && err.message ? err.message : String(err);
        state.changeDisplayModeErrorVMName = name;
        state.changingDisplayModeVMName = '';
        notify();
        return null;
      }
    }

    async function setVMLogging(vmName, logsEnabled) {
      const name = String(vmName || '').trim();
      if (!name) return null;
      if (isLockedVMActionBusy() || isOperationActive(state.operation)) return null;
      const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (target && !canChangeVMLogging(target)) return null;
      const nextVal = typeof logsEnabled === 'boolean'
        ? logsEnabled
        : !(target && Boolean(target.logsEnabled));

      state.changingLoggingVMName = name;
      clearLockedVMFeedback();
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'set-vm-logging',
          args: { name, logsEnabled: nextVal, dataRoot: '' },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          state.changeLoggingError = out.error || 'Failed to switch serial logging';
          state.changeLoggingErrorVMName = name;
          state.changingLoggingVMName = '';
          notify();
          return out;
        }
        const applied = (out && typeof out.logsEnabled === 'boolean') ? out.logsEnabled : nextVal;
        state.changedLoggingVMName = name;
        state.changedLoggingTo = applied;
        state.changeLoggingError = '';
        state.changeLoggingErrorVMName = '';
        if (target) {
          target.logsEnabled = applied;
        }
        state.changingLoggingVMName = '';
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.changedLoggingVMName = '';
        state.changedLoggingTo = false;
        state.changeLoggingError = err && err.message ? err.message : String(err);
        state.changeLoggingErrorVMName = name;
        state.changingLoggingVMName = '';
        notify();
        return null;
      }
    }

    async function setVMBootMenu(vmName, showBootMenu) {
      const name = String(vmName || '').trim();
      if (!name) return null;
      if (isLockedVMActionBusy() || isOperationActive(state.operation)) return null;
      const lockedVMs = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
      const target = lockedVMs.find((vm) => vm && vm.name === name);
      if (!target || !canChangeVMBootMenu(target)) return null;
      const nextVal = typeof showBootMenu === 'boolean'
        ? showBootMenu
        : !Boolean(target.showBootMenu);

      state.changingBootMenuVMName = name;
      clearLockedVMFeedback();
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'set-vm-boot-menu',
          args: { name, showBootMenu: nextVal, dataRoot: '' },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          state.changeBootMenuError = out.error || 'Failed to switch OpenCore boot menu';
          state.changeBootMenuErrorVMName = name;
          state.changingBootMenuVMName = '';
          notify();
          return out;
        }
        const applied = (out && typeof out.showBootMenu === 'boolean') ? out.showBootMenu : nextVal;
        state.changedBootMenuVMName = name;
        state.changedBootMenuTo = applied;
        state.changeBootMenuError = '';
        state.changeBootMenuErrorVMName = '';
        const latestLocked = Array.isArray(state.status && state.status.lockedVMs) ? state.status.lockedVMs : [];
        const latestTarget = latestLocked.find((vm) => vm && vm.name === name) || target;
        if (latestTarget) {
          latestTarget.showBootMenu = applied;
        }
        state.changingBootMenuVMName = '';
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.changedBootMenuVMName = '';
        state.changedBootMenuTo = false;
        state.changeBootMenuError = err && err.message ? err.message : String(err);
        state.changeBootMenuErrorVMName = name;
        state.changingBootMenuVMName = '';
        notify();
        return null;
      }
    }

    async function writeClipboardText(text, shouldContinue) {
      let ok = false;
      const bridgeInvoke = bridge && (typeof bridge.invoke === 'function'
        ? bridge.invoke.bind(bridge)
        : (typeof bridge.call === 'function' ? bridge.call.bind(bridge) : null));
      if (bridgeInvoke) {
        try {
          const bridgeRes = await bridgeInvoke('ui.copy', { text });
          if (bridgeRes === undefined || bridgeRes === true || (bridgeRes && bridgeRes.ok !== false)) {
            ok = true;
          }
        } catch {
          ok = false;
        }
      }
      if (!ok) {
        if (destroyed || (typeof shouldContinue === 'function' && !shouldContinue())) {
          return false;
        }
        try {
          if (clipboard && typeof clipboard.writeText === 'function') {
            await clipboard.writeText(text);
            ok = true;
          } else if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
            await navigator.clipboard.writeText(text);
            ok = true;
          } else if (doc && typeof doc.createElement === 'function' && doc.body && typeof doc.execCommand === 'function') {
            const ta = doc.createElement('textarea');
            ta.value = text;
            ta.setAttribute('readonly', 'readonly');
            if (ta.style) {
              ta.style.position = 'fixed';
              ta.style.opacity = '0';
            }
            doc.body.appendChild(ta);
            if (typeof ta.select === 'function') ta.select();
            ok = Boolean(doc.execCommand('copy'));
            if (typeof doc.body.removeChild === 'function') doc.body.removeChild(ta);
          }
        } catch {
          ok = false;
        }
      }
      return ok;
    }

    let clipboardActionSeq = 0;

    let diagCopyTimer = null;
    let diagCopySeq = 0;
    async function copyDiagnosticSummary() {
      clipboardActionSeq += 1;
      const seq = clipboardActionSeq;
      diagCopySeq = seq;
      const text = buildDiagnosticSummary(state);
      const ok = await writeClipboardText(text, () => !destroyed && seq === clipboardActionSeq);
      if (destroyed || seq !== diagCopySeq) return { ok: false, text };
      state.diagCopied = ok;
      state.diagCopyError = ok ? '' : 'copy_failed';
      notify();
      if (diagCopyTimer !== null) {
        clearTimeout(diagCopyTimer);
      }
      diagCopyTimer = setTimeout(() => {
        diagCopyTimer = null;
        if (!destroyed && seq === diagCopySeq) {
          state.diagCopied = false;
          state.diagCopyError = '';
          notify();
        }
      }, 2400);
      return { ok, text };
    }

    const guideCopyTimers = new Map();
    const guideCopySeqs = new Map();
    async function copyGuideCommand(cmdId) {
      const id = String(cmdId || '').trim();
      if (!id) return { ok: false, text: '' };
      const codeEl = el(id);
      const text = codeEl ? String(codeEl.textContent || '').trim() : '';
      if (!text) return { ok: false, text: '' };
      clipboardActionSeq += 1;
      const seq = clipboardActionSeq;
      guideCopySeqs.set(id, seq);
      const ok = await writeClipboardText(text, () => !destroyed && seq === clipboardActionSeq);
      if (destroyed || guideCopySeqs.get(id) !== seq) return { ok: false, text };
      state.guideCopyStates[id] = ok ? 'copied' : 'failed';
      notify();
      if (guideCopyTimers.has(id)) {
        clearTimeout(guideCopyTimers.get(id));
      }
      const timer = setTimeout(() => {
        guideCopyTimers.delete(id);
        if (!destroyed && guideCopySeqs.get(id) === seq) {
          delete state.guideCopyStates[id];
          notify();
        }
      }, 1800);
      guideCopyTimers.set(id, timer);
      return { ok, text };
    }

    const guideDocTimers = new Map();
    async function openGuideDoc(docKey) {
      const key = String(docKey || '').trim();
      const guideUrls = GUIDE_DOC_URLS[normalizeLocale(state.locale)] || GUIDE_DOC_URLS['en-US'];
      const url = key && Object.prototype.hasOwnProperty.call(guideUrls, key) ? guideUrls[key] : '';
      if (!url) return { ok: false, opened: false, copied: false, url: '' };

      clipboardActionSeq += 1;
      const seq = clipboardActionSeq;

      let opened = false;
      const bridgeInvoke = bridge && (typeof bridge.invoke === 'function'
        ? bridge.invoke.bind(bridge)
        : (typeof bridge.call === 'function' ? bridge.call.bind(bridge) : null));
      if (bridgeInvoke) {
        try {
          const bridgeRes = await bridgeInvoke('ui.openExternal', { url });
          if (bridgeRes === undefined || bridgeRes === true || (bridgeRes && bridgeRes.ok !== false)) {
            opened = true;
          }
        } catch {
          opened = false;
        }
      }
      if (destroyed) return { ok: opened, opened, copied: false, url };
      if (opened) {
        if (seq === clipboardActionSeq) {
          if (guideDocTimers.has(key)) {
            clearTimeout(guideDocTimers.get(key));
            guideDocTimers.delete(key);
          }
          if (state.guideDocStates[key]) {
            delete state.guideDocStates[key];
            notify();
          }
        }
        return { ok: true, opened: true, copied: false, url };
      }

      if (seq !== clipboardActionSeq) {
        return { ok: false, opened: false, copied: false, url };
      }

      const copied = await writeClipboardText(url, () => !destroyed && seq === clipboardActionSeq);
      if (destroyed || seq !== clipboardActionSeq) return { ok: false, opened: false, copied: false, url };
      state.guideDocStates[key] = copied ? 'copied' : 'failed';
      notify();
      if (guideDocTimers.has(key)) {
        clearTimeout(guideDocTimers.get(key));
      }
      const timer = setTimeout(() => {
        guideDocTimers.delete(key);
        if (!destroyed) {
          delete state.guideDocStates[key];
          notify();
        }
      }, 1800);
      guideDocTimers.set(key, timer);
      return { ok: copied, opened: false, copied, url };
    }

    function isCacheBusy() {
      const cs = state.status && state.status.cacheSummary;
      return Boolean(state.clearingCache || isOperationActive(state.operation) || (cs && cs.activeOperation));
    }

    function toggleCacheScope(scope, checked) {
      if (!CACHE_SCOPES.includes(scope) || isCacheBusy()) return;
      state.cacheSelectedScopes[scope] = Boolean(checked);
      notify();
    }

    function requestClearCache(scopes) {
      if (isCacheBusy()) return;
      const list = Array.isArray(scopes)
        ? scopes.filter((s) => s === 'all' || CACHE_SCOPES.includes(s))
        : [];
      if (list.length === 0) return;
      state.cacheConfirmScopes = list;
      state.cacheFeedback = null;
      notify();
    }

    function cancelClearCache() {
      if (state.clearingCache) return;
      state.cacheConfirmScopes = null;
      notify();
    }

    async function confirmClearCache() {
      const scopes = Array.isArray(state.cacheConfirmScopes) ? state.cacheConfirmScopes.slice() : [];
      if (scopes.length === 0 || isCacheBusy()) return null;

      state.clearingCache = true;
      state.cacheFeedback = null;
      notify();

      try {
        const out = await bridge.call('command.invoke', {
          command: 'clear-cache',
          args: { scopes, dataRoot: '' },
        });
        if (destroyed) return null;
        if (out && out.ok === false) {
          state.cacheConfirmScopes = null;
          state.clearingCache = false;
          state.cacheFeedback = { ok: false, error: out.error || 'Failed to clear cache' };
          notify();
          return out;
        }
        state.cacheConfirmScopes = null;
        if (scopes.includes('all')) {
          state.cacheSelectedScopes = {};
        } else {
          for (const s of scopes) {
            delete state.cacheSelectedScopes[s];
          }
        }
        if (out && out.cacheSummary && state.status) {
          state.status.cacheSummary = out.cacheSummary;
        }
        state.cacheFeedback = {
          ok: true,
          freedBytes: Number(out && out.freedBytes) || 0,
          removedCount: Number(out && out.removedCount) || 0,
        };
        state.clearingCache = false;
        await refreshStatus();
        return out;
      } catch (err) {
        if (destroyed) return null;
        state.cacheConfirmScopes = null;
        state.clearingCache = false;
        state.cacheFeedback = { ok: false, error: err && err.message ? err.message : String(err) };
        notify();
        return null;
      }
    }

    function clearOperation() {
      if (isOperationActive(state.operation)) return;
      opPollSeq += 1;
      state.operation = null;
      state.startedVM = false;
      state.startRetryError = '';
      state.diagCopied = false;
      state.diagCopyError = '';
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
      on('btn-quick-import', 'click', chooseSystemDisk);
      on('btn-add-vm', 'click', () => {
        state.addingVM = !state.addingVM;
        state.diskPickError = '';
        notify();
        if (state.addingVM) scrollElementIntoView(el('install-start'));
      });
      on('btn-switch-import', 'click', chooseSystemDisk);
      on('btn-home', 'click', () => {
        if (isOperationActive(state.operation) || state.pickingDisk) return;
        state.setupOpen = false;
        state.diskPickError = '';
        clearOperation();
      });
      on('tab-build', 'click', () => {
        if (!state.buildVisited) {
          state.buildVisited = true;
          state.targetBuild = '26C62';
          state.downloadIPSW = !trimPath(state.ipswPath);
          void refreshStatus();
        }
        setMode('build');
      });
      on('tab-import', 'click', () => {
        const boot = el('import-details');
        if (boot) boot.open = true;
        setMode('import');
      });

      on('btn-cancel-op', 'click', () => { void cancel(); });
      on('btn-copy-diag', 'click', () => { void copyDiagnosticSummary(); });
      on('btn-copy-interrupted-diag', 'click', () => { void copyDiagnosticSummary(); });
      on('btn-copy-error-diag', 'click', () => { void copyDiagnosticSummary(); });
      on('btn-copy-result-diag', 'click', () => { void copyDiagnosticSummary(); });

      const guideDetails = el('guide-details');
      if (guideDetails) {
        guideDetails.addEventListener('click', (e) => {
          const target = e && e.target;
          if (!target) return;
          const copyBtn = typeof target.closest === 'function'
            ? target.closest('[data-guide-copy]')
            : (typeof target.getAttribute === 'function' && target.getAttribute('data-guide-copy') ? target : null);
          if (!copyBtn || copyBtn.disabled) return;
          const cmdId = copyBtn.getAttribute('data-guide-copy');
          if (cmdId) {
            void copyGuideCommand(cmdId);
          }
        });
      }
      on('guide-open-kdk', 'click', () => { void openGuideDoc('kdk'); });
      on('btn-get-kdk', 'click', () => { void openGuideDoc('kdk'); });
      on('guide-open-releases', 'click', () => { void openGuideDoc('releases'); });
      on('guide-link-docs', 'click', () => { void openGuideDoc('guide'); });
      on('guide-link-troubleshoot', 'click', () => { void openGuideDoc('troubleshooting'); });
      on('btn-canceled-back', 'click', () => clearOperation());
      on('btn-interrupted-back', 'click', () => clearOperation());
      on('btn-error-back', 'click', () => clearOperation());
      on('btn-result-new', 'click', () => {
        state.setupOpen = false;
        state.addingVM = true;
        clearOperation();
      });
      on('btn-result-launch', 'click', () => { void retryStart(); });
      on('btn-retry-start', 'click', () => { void retryStart(); });

      const cacheBucketsList = el('cache-buckets-list');
      if (cacheBucketsList) {
        cacheBucketsList.addEventListener('change', (e) => {
          const target = e.target;
          if (!target || typeof target.getAttribute !== 'function') return;
          const scope = target.getAttribute('data-cache-scope');
          if (scope) {
            toggleCacheScope(scope, Boolean(target.checked));
          }
        });
        cacheBucketsList.addEventListener('click', (e) => {
          const target = e.target;
          if (!target || typeof target.closest !== 'function') return;
          const cleanBtn = target.closest('[data-cache-clean-scope]');
          if (cleanBtn && !cleanBtn.disabled) {
            requestClearCache([cleanBtn.getAttribute('data-cache-clean-scope')]);
          }
        });
      }
      on('btn-cache-clean-selected', 'click', () => {
        const selected = CACHE_SCOPES.filter((s) => Boolean(state.cacheSelectedScopes[s]));
        if (selected.length > 0) requestClearCache(selected);
      });
      on('btn-cache-clean-all', 'click', () => {
        requestClearCache(['all']);
      });
      on('btn-cache-confirm-yes', 'click', () => {
        void confirmClearCache();
      });
      on('btn-cache-confirm-no', 'click', () => {
        cancelClearCache();
      });
      on('btn-cache-refresh', 'click', () => {
        void refreshStatus();
      });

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
            return;
          }
          const applyCtrlBtn = target.closest('[data-vm-ctrl-apply]');
          if (applyCtrlBtn && !applyCtrlBtn.disabled) {
            const vmName = applyCtrlBtn.getAttribute('data-vm-ctrl-apply');
            void setVMDiskController(vmName);
            return;
          }
          const displayToggleBtn = target.closest('[data-vm-display-toggle]');
          if (displayToggleBtn && !displayToggleBtn.disabled) {
            const vmName = displayToggleBtn.getAttribute('data-vm-display-toggle');
            void setVMDisplayMode(vmName);
            return;
          }
          const loggingToggleBtn = target.closest('[data-vm-logging-toggle]');
          if (loggingToggleBtn && !loggingToggleBtn.disabled) {
            const vmName = loggingToggleBtn.getAttribute('data-vm-logging-toggle');
            void setVMLogging(vmName);
            return;
          }
          const bootMenuToggleBtn = target.closest('[data-vm-boot-menu-toggle]');
          if (bootMenuToggleBtn && !bootMenuToggleBtn.disabled) {
            const vmName = bootMenuToggleBtn.getAttribute('data-vm-boot-menu-toggle');
            void setVMBootMenu(vmName);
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
            return;
          }
          if (typeof target.getAttribute === 'function') {
            const vmName = target.getAttribute('data-vm-ctrl-select');
            if (vmName) {
              setVMDiskControllerDraft(vmName, target.value);
            }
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

      on('select-build-target', 'change', (e) => {
        state.targetBuild = e.target.value;
        void refreshStatus();
      });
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

      on('select-import-build', 'change', (e) => {
        state.importBuild = e.target.value;
        notify();
      });
      on('input-import-disk', 'input', (e) => { setPath('diskPath', e.target.value); });
      on('btn-pick-import-disk', 'click', () => {
        if (state.autoBootFiles) void chooseSystemDisk();
        else void pickPath('diskPath', 'file', 'pickDiskTitle', FILE_FILTERS.disk);
      });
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

      on('select-disk-controller', 'change', (e) => {
        setDiskController(e.target.value);
      });

      on('select-resolution', 'change', (e) => {
        state.resolution = e.target.value;
        notify();
      });

      on('toggle-fixed-display-mode', 'change', (e) => {
        setFixedDisplayMode(Boolean(e.target.checked));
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

      on('toggle-logs-enabled', 'change', (e) => {
        setLogsEnabled(Boolean(e.target.checked));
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
      const { version: targetVersion, build: targetBuild } = targetOS(state);
      const experimental = targetBuild === '26C62';
      const donorBuild = (st && st.donorBuild) || '25G342';
      const minDisk = v.minDiskGiB;
      const minFree = (st && st.minFreeSpaceGiB > 0) ? st.minFreeSpaceGiB : 120;
      const donors = Array.isArray(st && st.donors) ? st.donors : [];
      const lockedVMs = Array.isArray(st && st.lockedVMs) ? st.lockedVMs : [];
      const home = !state.setupOpen && !state.operation;
      const building = !home && state.mode === 'build';
      const noDonor = building && donors.length === 0 && !state.operation;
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

        // Guide command copy button feedback (applied after [data-i18n] so active feedback persists across renders/locale changes)
        const guideCopyBtns = doc.querySelectorAll('[data-guide-copy]');
        for (const btn of guideCopyBtns) {
          const cmdId = btn.getAttribute('data-guide-copy');
          const copyState = cmdId ? state.guideCopyStates[cmdId] : '';
          if (copyState === 'copied') {
            btn.textContent = t('guideCopied');
            if (btn.classList) {
              btn.classList.add('is-copied');
              btn.classList.remove('is-failed');
            }
          } else if (copyState === 'failed') {
            btn.textContent = t('guideCopyFailed');
            if (btn.classList) {
              btn.classList.remove('is-copied');
              btn.classList.add('is-failed');
            }
          } else {
            btn.textContent = t('guideCopy');
            if (btn.classList) {
              btn.classList.remove('is-copied', 'is-failed');
            }
          }
        }
      }

      // Guide external doc buttons (locale-aware, opened via ui.openExternal with clipboard fallback)
      const guideUrls = GUIDE_DOC_URLS[normalizeLocale(state.locale)] || GUIDE_DOC_URLS['en-US'];
      const guideDocButtons = [
        { el: el('guide-open-kdk'), key: 'kdk', labelKey: 'guideOpenKdk', url: guideUrls.kdk },
        { el: el('guide-open-releases'), key: 'releases', labelKey: 'guideOpenReleases', url: guideUrls.releases },
        { el: el('guide-link-docs'), key: 'guide', labelKey: 'guideLinkDocs', url: guideUrls.guide },
        { el: el('guide-link-troubleshoot'), key: 'troubleshooting', labelKey: 'guideLinkTroubleshoot', url: guideUrls.troubleshooting },
      ];
      for (const item of guideDocButtons) {
        const btn = item.el;
        if (!btn) continue;
        btn.setAttribute('data-url', item.url);
        btn.title = item.url;
        const docState = state.guideDocStates[item.key] || '';
        const labelEl = typeof btn.querySelector === 'function' ? (btn.querySelector('[data-i18n]') || btn) : btn;
        if (docState === 'copied') {
          labelEl.textContent = t('guideLinkCopied');
          if (btn.classList) {
            btn.classList.add('is-copied');
            btn.classList.remove('is-failed');
          }
        } else if (docState === 'failed') {
          labelEl.textContent = t('guideCopyFailed');
          if (btn.classList) {
            btn.classList.remove('is-copied');
            btn.classList.add('is-failed');
          }
        } else {
          labelEl.textContent = t(item.labelKey);
          if (btn.classList) {
            btn.classList.remove('is-copied', 'is-failed');
          }
        }
      }

      setText(el('guide-download-value'), t(experimental ? 'guideFactDownload273' : 'guideFactDownloadVal'));
      setText(el('guide-time-label'), t(experimental ? 'build273TimeLabel' : 'guideFactTimeLabel'));
      setText(el('guide-time-value'), t(experimental ? 'build273Duration' : 'guideFactTimeVal'));
      setText(el('guide-time-sub'), t(experimental ? 'build273TimeSub' : 'guideFactTimeSub'));
      setText(el('guide-download-size'), experimental ? '42.1 GiB' : '41.8 GiB');
      const budget = computeSpaceBudget(st, state.diskSizeGiB);
      const zeroCopyNote = isSameVolumeZeroCopy(st) ? t('spaceBudgetZeroCopySuffix') : '';
      const missingNote = budget.cacheMissingBytes > 0
        ? t('spaceBudgetMissingSuffix', { missing: formatBytes(budget.cacheMissingBytes) })
        : '';
      const budgetNoteText = t(experimental ? 'spaceBudget273' : 'spaceBudgetNote', {
        sep: budget.sepGiB,
        target: budget.targetGiB,
        same: budget.sameGiB,
        zeroCopyNote,
        missingNote,
      });

      const overview = home || noDonor || (state.mode === 'import' && !state.importBuild);
      setText(el('risk-summary'), overview ? t('homeRisk') : t('riskSummary', { version: targetVersion, build: targetBuild, donorBuild, minDisk, minFree }));
      const riskKey = experimental ? 'target273Note' : state.mode === 'import' ? 'fieldImportBuildDesc' : 'riskBody';
      setText(el('risk-body'), t(overview ? 'homeRiskBody' : riskKey, { version: targetVersion, build: targetBuild, donorBuild, minDisk, minFree }));
      setHidden(el('kv-target-spec'), overview);
      setHidden(el('space-time-expectation'), !building || noDonor);
      setText(el('kv-target-spec'), t(state.mode === 'import' ? 'targetLabel' : 'statusTargetSpecValue', {
        version: targetVersion,
        build: targetBuild,
        donorBuild,
        minDisk,
        minFree,
      }));
      setText(el('space-time-expectation'), budgetNoteText);
      setText(el('space-budget-note'), budgetNoteText);
      setText(el('budget-summary'), t(budget.cacheMissingBytes ? 'budgetShort' : 'budgetBase', {
        same: budget.sameGiB, missing: formatBytes(budget.cacheMissingBytes),
      }));

      const refreshBtn = el('btn-refresh');
      if (refreshBtn) {
        refreshBtn.disabled = state.statusLoading || locked || isLockedVMActionBusy() || state.clearingCache;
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
      const addVM = el('btn-add-vm');
      if (addVM) {
        setHidden(addVM, !st?.supported);
        addVM.setAttribute('aria-expanded', String(state.addingVM));
        setText(addVM, t(state.addingVM ? 'hideInstall' : 'addVM'));
      }
      setHidden(el('install-start'), !home || !showStatusCard || !st.supported || (lockedVMs.length > 0 && !state.addingVM));
      setHidden(el('guide-details'), !building);
      setHidden(el('btn-home'), home || locked);
      setHidden(el('disk-pick-error'), !state.diskPickError);
      setText(el('disk-pick-error'), state.diskPickError ? t('diskPickError', { err: state.diskPickError }) : '');
      setHidden(el('gg-form'), home || !st?.supported || noDonor || locked || Boolean(state.operation?.result));
      setHidden(el('empty-donor-notice'), !noDonor || !showStatusCard || !st.supported);
      const shell = el('app');
      if (shell) shell.dataset.page = home ? 'home' : building ? 'build' : 'import';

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
      setText(kpiTargetSub, state.mode === 'import' ? targetBuild : t('kpiTargetSub', { build: targetBuild, minDisk }));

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
      const showLockedVMs = home && showStatusCard && lockedVMs.length > 0;
      setHidden(el('locked-vms-card'), !showLockedVMs);
      if (showLockedVMs) {
        const list = el('locked-vms-list');
        if (list) {
          list.textContent = '';
          const busyLockedAction = locked || isLockedVMActionBusy();
          const displayFixedSupported = isDisplayFixedModeSupported(st);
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
            const live = hasLiveProcess(vm);
            const isVMSuspended = Boolean(vm.suspended === true);
            const canChangeCtrl = canChangeVMDiskController(vm);
            const stateBadge = doc.createElement('span');
            stateBadge.className = isVMRunning ? 'gg-badge gg-badge-ok' : 'gg-badge';
            stateBadge.textContent = live ? t(isVMRunning ? 'vmStateRunning' : 'vmStatePaused')
              : (vm.state === 'stopped' || !vm.state ? t('vmStateStopped') : vm.state);
            titleRow.appendChild(stateBadge);

            if (isVMSuspended) {
              const suspendedBadge = doc.createElement('span');
              suspendedBadge.className = 'gg-badge gg-badge-warn';
              suspendedBadge.setAttribute('data-vm-suspended-badge', vm.name || '');
              suspendedBadge.textContent = t('vmStateSuspended');
              titleRow.appendChild(suspendedBadge);
            }

            if (vm.build) {
              const buildBadge = doc.createElement('span');
              buildBadge.className = 'gg-badge gg-badge-muted gg-mono-sm';
              buildBadge.textContent = ['26C62', '26B131'].includes(vm.build)
                ? t('targetLabel', targetOS(state, vm.build))
                : t('vmBuildTag', { build: vm.build });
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
            const vmCtrl = normalizeDiskControllerOrEmpty(vm.diskController);
            const vmSpecs = [];
            if (vmCtrl) {
              vmSpecs.push({
                text: diskControllerShortLabel(state.locale, vmCtrl),
                cls: vmCtrl === 'ahci' ? 'gg-badge gg-badge-warn gg-mono-sm' : 'gg-badge gg-badge-accent gg-mono-sm',
                attr: ['data-vm-controller-badge', vm.name || ''],
              });
            }
            if (Number(vm.cpus) > 0) {
              vmSpecs.push({ text: t('vmSpecCores', { n: Math.round(Number(vm.cpus)) }), cls: 'gg-badge gg-badge-muted' });
            }
            if (vm.memory) {
              vmSpecs.push({ text: String(vm.memory), cls: 'gg-badge gg-badge-muted gg-mono-sm' });
            }
            if (vm.resolution) {
              vmSpecs.push({ text: String(vm.resolution).replace('x', '×'), cls: 'gg-badge gg-badge-muted gg-mono-sm' });
            }
            if (vm.graphics || vm.gpu) {
              vmSpecs.push({ text: String(vm.graphics || vm.gpu), cls: 'gg-badge gg-badge-muted gg-mono-sm' });
            }
            const hasFixedDisplayField = typeof vm.fixedDisplayMode === 'boolean';
            const vmFixedDisplay = vm.fixedDisplayMode === true;
            const vmIsSVGA = isSVGAOnlyGraphics(vm.graphics);
            if (hasFixedDisplayField) {
              vmSpecs.push({
                text: vmFixedDisplay
                  ? t(vmIsSVGA ? 'vmDisplayModeFixedSVGAPref' : 'vmDisplayModeFixed')
                  : t('vmDisplayModeWindow'),
                cls: (vmFixedDisplay && !vmIsSVGA) ? 'gg-badge gg-badge-accent' : 'gg-badge gg-badge-muted',
                attr: ['data-vm-display-mode-badge', vm.name || ''],
              });
            }
            const hasLogsField = typeof vm.logsEnabled === 'boolean';
            const vmLogsOn = vm.logsEnabled === true;
            if (hasLogsField) {
              vmSpecs.push({
                text: t(vmLogsOn ? 'vmLoggingEnabled' : 'vmLoggingQuiet'),
                cls: vmLogsOn ? 'gg-badge gg-badge-warn' : 'gg-badge gg-badge-muted',
                attr: ['data-vm-logging-badge', vm.name || ''],
              });
            }
            const hasBootMenuField = typeof vm.showBootMenu === 'boolean';
            const vmShowBootMenu = vm.showBootMenu === true;
            if (hasBootMenuField) {
              vmSpecs.push({
                text: t(vmShowBootMenu ? 'vmBootMenuShown' : 'vmBootMenuAuto'),
                cls: vmShowBootMenu ? 'gg-badge gg-badge-warn' : 'gg-badge gg-badge-muted',
                attr: ['data-vm-boot-menu-badge', vm.name || ''],
              });
            }
            if (vmSpecs.length > 0) {
              const specsRow = doc.createElement('div');
              specsRow.className = 'gg-locked-vm-specs';
              for (const sp of vmSpecs) {
                const badge = doc.createElement('span');
                badge.className = sp.cls;
                if (sp.attr) badge.setAttribute(sp.attr[0], sp.attr[1]);
                badge.textContent = sp.text;
                specsRow.appendChild(badge);
              }
              info.appendChild(specsRow);
            }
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
            launchBtn.disabled = busyLockedAction || live || isVMSuspended || isRepairOpen;
            launchBtn.textContent = isLaunchingThis ? t('launching') : t('launchSafely');
            ctrl.appendChild(launchBtn);

            const repairBtn = doc.createElement('button');
            repairBtn.type = 'button';
            repairBtn.className = 'gg-btn gg-btn-sm';
            repairBtn.setAttribute('data-toggle-repair', vm.name || '');
            repairBtn.disabled = live || busyLockedAction;
            repairBtn.textContent = isRepairingThis ? t('repairingBoot') : t('repairBoot');
            ctrl.appendChild(repairBtn);

            row.appendChild(info);
            row.appendChild(ctrl);
            item.appendChild(row);

            if (!live) {
              const ctrlBar = doc.createElement('div');
              ctrlBar.className = 'gg-vm-ctrl-bar';
              ctrlBar.setAttribute('data-vm-ctrl-bar', vm.name || '');

              const ctrlLabel = doc.createElement('span');
              ctrlLabel.className = 'gg-vm-ctrl-label';
              ctrlLabel.textContent = t('vmCtrlLabel');
              ctrlBar.appendChild(ctrlLabel);

              const ctrlActions = doc.createElement('div');
              ctrlActions.className = 'gg-vm-ctrl-actions';

              const currentCtrl = normalizeDiskControllerOrEmpty(vm.diskController);
              const draftCtrl = normalizeDiskController(state.vmDiskControllerDrafts[vm.name] || currentCtrl || 'nvme');
              const isChangingThis = state.changingControllerVMName === vm.name;

              const selectWrap = doc.createElement('div');
              selectWrap.className = 'gg-select-wrap';
              const ctrlSelect = doc.createElement('select');
              ctrlSelect.className = 'gg-select gg-select-sm';
              ctrlSelect.setAttribute('data-vm-ctrl-select', vm.name || '');
              ctrlSelect.disabled = busyLockedAction || !canChangeCtrl;
              for (const c of DISK_CONTROLLERS) {
                const opt = doc.createElement('option');
                opt.value = c;
                opt.textContent = diskControllerShortLabel(state.locale, c);
                if (c === draftCtrl) opt.selected = true;
                ctrlSelect.appendChild(opt);
              }
              ctrlSelect.value = draftCtrl;
              selectWrap.appendChild(ctrlSelect);
              ctrlActions.appendChild(selectWrap);

              const applyCtrlBtn = doc.createElement('button');
              applyCtrlBtn.type = 'button';
              applyCtrlBtn.className = 'gg-btn gg-btn-sm';
              applyCtrlBtn.setAttribute('data-vm-ctrl-apply', vm.name || '');
              applyCtrlBtn.disabled = busyLockedAction || !canChangeCtrl || Boolean(currentCtrl && draftCtrl === currentCtrl);
              applyCtrlBtn.textContent = isChangingThis ? t('vmCtrlApplying') : t('vmCtrlApply');
              ctrlActions.appendChild(applyCtrlBtn);

              ctrlBar.appendChild(ctrlActions);
              if (!canChangeCtrl) {
                const ctrlHint = doc.createElement('div');
                ctrlHint.className = 'gg-vm-ctrl-hint gg-warn-text';
                ctrlHint.setAttribute('data-vm-ctrl-hint', vm.name || '');
                ctrlHint.textContent = isVMSuspended ? t('vmCtrlSuspendedHint') : t('vmCtrlUnavailableHint');
                ctrlBar.appendChild(ctrlHint);
              }
              item.appendChild(ctrlBar);

              const hasDisplayCapability = Boolean(st && typeof st.displayFixedModeSupported === 'boolean');
              const hasLoggingCapability = typeof vm.canChangeLogging === 'boolean';
              const hasBootMenuCapability = typeof vm.canChangeBootMenu === 'boolean' || typeof vm.showBootMenu === 'boolean';
              if (hasDisplayCapability || hasLoggingCapability || hasBootMenuCapability) {
                const togglesBar = doc.createElement('div');
                togglesBar.className = 'gg-vm-toggles-bar';
                togglesBar.setAttribute('data-vm-toggles-bar', vm.name || '');

                const togglesLabel = doc.createElement('span');
                togglesLabel.className = 'gg-vm-ctrl-label';
                togglesLabel.textContent = t('vmTogglesLabel');
                togglesBar.appendChild(togglesLabel);

                const togglesActions = doc.createElement('div');
                togglesActions.className = 'gg-vm-ctrl-actions';

                if (hasDisplayCapability) {
                  const canChangeDisplay = canChangeVMDisplayMode(vm);
                  const isChangingDisplay = state.changingDisplayModeVMName === vm.name;
                  const displayToggleBtn = doc.createElement('button');
                  displayToggleBtn.type = 'button';
                  displayToggleBtn.className = 'gg-btn gg-btn-sm';
                  displayToggleBtn.setAttribute('data-vm-display-toggle', vm.name || '');
                  displayToggleBtn.disabled = busyLockedAction || !canChangeDisplay || !displayFixedSupported;
                  displayToggleBtn.textContent = isChangingDisplay
                    ? t('vmDisplayModeApplying')
                    : (vmFixedDisplay ? t('vmDisplayModeSwitchToWindow') : t('vmDisplayModeSwitchToFixed'));
                  if (!displayFixedSupported) {
                    displayToggleBtn.title = t('vmDisplayModeUnsupportedHint');
                  }
                  togglesActions.appendChild(displayToggleBtn);
                }

                if (hasLoggingCapability) {
                  const canChangeLog = canChangeVMLogging(vm);
                  const isChangingLog = state.changingLoggingVMName === vm.name;
                  const loggingToggleBtn = doc.createElement('button');
                  loggingToggleBtn.type = 'button';
                  loggingToggleBtn.className = 'gg-btn gg-btn-sm';
                  loggingToggleBtn.setAttribute('data-vm-logging-toggle', vm.name || '');
                  loggingToggleBtn.disabled = busyLockedAction || !canChangeLog;
                  loggingToggleBtn.textContent = isChangingLog
                    ? t('vmLoggingApplying')
                    : (vmLogsOn ? t('vmLoggingDisable') : t('vmLoggingEnable'));
                  togglesActions.appendChild(loggingToggleBtn);
                }

                const canChangeBoot = hasBootMenuCapability ? canChangeVMBootMenu(vm) : false;
                if (hasBootMenuCapability) {
                  const isChangingBoot = state.changingBootMenuVMName === vm.name;
                  const bootMenuToggleBtn = doc.createElement('button');
                  bootMenuToggleBtn.type = 'button';
                  bootMenuToggleBtn.className = 'gg-btn gg-btn-sm';
                  bootMenuToggleBtn.setAttribute('data-vm-boot-menu-toggle', vm.name || '');
                  bootMenuToggleBtn.disabled = busyLockedAction || !canChangeBoot;
                  bootMenuToggleBtn.textContent = isChangingBoot
                    ? t('vmBootMenuApplying')
                    : (vmShowBootMenu ? t('vmBootMenuAutoBtn') : t('vmBootMenuShowBtn'));
                  if (!canChangeBoot) {
                    bootMenuToggleBtn.title = isVMSuspended ? t('vmBootMenuSuspendedHint') : t('vmBootMenuUnavailableHint');
                  }
                  togglesActions.appendChild(bootMenuToggleBtn);
                }

                togglesBar.appendChild(togglesActions);
                if (hasDisplayCapability && !displayFixedSupported) {
                  const displayHint = doc.createElement('div');
                  displayHint.className = 'gg-vm-ctrl-hint gg-warn-text';
                  displayHint.setAttribute('data-vm-display-hint', vm.name || '');
                  displayHint.textContent = t('vmDisplayModeUnsupportedHint');
                  togglesBar.appendChild(displayHint);
                }
                if (hasBootMenuCapability && !canChangeBoot) {
                  const bootMenuHint = doc.createElement('div');
                  bootMenuHint.className = 'gg-vm-ctrl-hint gg-warn-text';
                  bootMenuHint.setAttribute('data-vm-boot-menu-hint', vm.name || '');
                  bootMenuHint.textContent = isVMSuspended ? t('vmBootMenuSuspendedHint') : t('vmBootMenuUnavailableHint');
                  togglesBar.appendChild(bootMenuHint);
                }
                item.appendChild(togglesBar);
              }
            }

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
          || state.repairError
          || state.changedControllerVMName
          || state.changeControllerError
          || state.changedDisplayModeVMName
          || state.changeDisplayModeError
          || state.changedLoggingVMName
          || state.changeLoggingError
          || state.changedBootMenuVMName
          || state.changeBootMenuError,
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
          } else if (state.changeControllerError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('vmCtrlFailed', {
              name: state.changeControllerErrorVMName || '',
              err: state.changeControllerError,
            }));
          } else if (state.changeDisplayModeError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('vmDisplayModeFailed', {
              name: state.changeDisplayModeErrorVMName || '',
              err: state.changeDisplayModeError,
            }));
          } else if (state.changeLoggingError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('vmLoggingFailed', {
              name: state.changeLoggingErrorVMName || '',
              err: state.changeLoggingError,
            }));
          } else if (state.changeBootMenuError) {
            fbBox.classList.add('gg-notice-error');
            setText(el('locked-vm-feedback-text'), t('vmBootMenuFailed', {
              name: state.changeBootMenuErrorVMName || '',
              err: state.changeBootMenuError,
            }));
          } else if (state.launchedVMName) {
            fbBox.classList.add('gg-notice-ok');
            const launchText = t(launchFeedbackKey(state.launchedVMRestored, state.launchedVMGPUSynced, 'launchSucceeded'), {
              name: state.launchedVMName,
            });
            setText(
              el('locked-vm-feedback-text'),
              state.launchedVMFixedDisplayMode ? `${launchText}${t('launchFixedDisplaySuffix')}` : launchText,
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
          } else if (state.changedControllerVMName) {
            fbBox.classList.add('gg-notice-ok');
            const toLabel = diskControllerShortLabel(state.locale, state.changedControllerTo);
            const fromLabel = state.changedControllerFrom
              ? diskControllerShortLabel(state.locale, state.changedControllerFrom)
              : '';
            setText(
              el('locked-vm-feedback-text'),
              fromLabel
                ? t('vmCtrlSucceeded', { name: state.changedControllerVMName, to: toLabel, from: fromLabel })
                : t('vmCtrlSucceededNoPrev', { name: state.changedControllerVMName, to: toLabel }),
            );
          } else if (state.changedDisplayModeVMName) {
            fbBox.classList.add('gg-notice-ok');
            setText(
              el('locked-vm-feedback-text'),
              t(state.changedDisplayModeTo ? 'vmDisplayModeSucceededFixed' : 'vmDisplayModeSucceededWindow', {
                name: state.changedDisplayModeVMName,
              }),
            );
          } else if (state.changedLoggingVMName) {
            fbBox.classList.add('gg-notice-ok');
            setText(
              el('locked-vm-feedback-text'),
              t(state.changedLoggingTo ? 'vmLoggingSucceededOn' : 'vmLoggingSucceededOff', {
                name: state.changedLoggingVMName,
              }),
            );
          } else if (state.changedBootMenuVMName) {
            fbBox.classList.add('gg-notice-ok');
            setText(
              el('locked-vm-feedback-text'),
              t(state.changedBootMenuTo ? 'vmBootMenuSucceededShow' : 'vmBootMenuSucceededAuto', {
                name: state.changedBootMenuVMName,
              }),
            );
          }
        }
      }

      // Cache Storage & Safe Cleanup card
      const cacheSummary = (showStatusCard && st && st.cacheSummary && typeof st.cacheSummary === 'object')
        ? st.cacheSummary
        : null;
      setHidden(el('cache-card'), !cacheSummary);
      if (cacheSummary) {
        const cacheBusy = isCacheBusy();
        const isExternalCacheBusy = Boolean(cacheSummary.activeOperation && !isOperationActive(state.operation) && !state.clearingCache);
        setHidden(el('cache-busy-bar'), !isExternalCacheBusy);
        const cacheRefreshBtn = el('btn-cache-refresh');
        if (cacheRefreshBtn) {
          cacheRefreshBtn.disabled = state.statusLoading;
        }
        const bucketsRaw = Array.isArray(cacheSummary.buckets) ? cacheSummary.buckets : [];
        const bucketMap = new Map();
        for (const b of bucketsRaw) {
          if (b && typeof b.scope === 'string') bucketMap.set(b.scope, b);
        }
        const totalBytes = Number(cacheSummary.totalBytes) || 0;
        let totalCount = 0;
        for (const scope of CACHE_SCOPES) {
          const b = bucketMap.get(scope);
          totalCount += Number(b && b.fileCount) || 0;
        }
        setText(el('cache-total-size'), formatBytes(totalBytes));
        setText(
          el('cache-summary-sub'),
          totalCount > 0 || totalBytes > 0
            ? t('cacheSummarySub', { n: totalCount })
            : t('cacheSummaryEmpty'),
        );

        const hasCacheDir = Boolean(cacheSummary.cacheDir);
        const hasWorkDir = Boolean(cacheSummary.workDir);
        setHidden(el('cache-paths'), !hasCacheDir && !hasWorkDir);
        setHidden(el('cache-dir-row'), !hasCacheDir);
        setText(el('cache-dir-val'), cacheSummary.cacheDir || '');
        setHidden(el('cache-work-dir-row'), !hasWorkDir);
        setText(el('cache-work-dir-val'), cacheSummary.workDir || '');

        const scopeMeta = {
          downloads: ['cacheScopeDownloads', 'cacheScopeDownloadsDesc'],
          partial: ['cacheScopePartial', 'cacheScopePartialDesc'],
          generated: ['cacheScopeGenerated', 'cacheScopeGeneratedDesc'],
          staleWorkspaces: ['cacheScopeStaleWorkspaces', 'cacheScopeStaleWorkspacesDesc'],
        };

        const bucketsList = el('cache-buckets-list');
        if (bucketsList) {
          bucketsList.textContent = '';
          for (const scope of CACHE_SCOPES) {
            const b = bucketMap.get(scope) || { scope, bytes: 0, fileCount: 0, items: [] };
            const bytes = Number(b.bytes) || 0;
            const count = Number(b.fileCount) || 0;
            const isEmpty = bytes <= 0 && count <= 0;
            const itemDisabled = cacheBusy || isEmpty;

            const row = doc.createElement('div');
            row.className = 'gg-cache-bucket';
            row.setAttribute('data-cache-bucket', scope);

            const left = doc.createElement('label');
            left.className = 'gg-cache-bucket-left' + (itemDisabled ? ' is-disabled' : '');

            const cb = doc.createElement('input');
            cb.type = 'checkbox';
            cb.setAttribute('data-cache-scope', scope);
            cb.checked = Boolean(!isEmpty && state.cacheSelectedScopes[scope]);
            cb.disabled = itemDisabled;
            left.appendChild(cb);

            const infoDiv = doc.createElement('div');
            infoDiv.className = 'gg-cache-bucket-info';
            const titleEl = doc.createElement('span');
            titleEl.className = 'gg-cache-bucket-title';
            titleEl.textContent = t(scopeMeta[scope][0]);
            const subEl = doc.createElement('span');
            subEl.className = 'gg-cache-bucket-sub';
            subEl.textContent = `${t(scopeMeta[scope][1])} · ${t('cacheBucketCount', { n: count })}`;
            infoDiv.appendChild(titleEl);
            infoDiv.appendChild(subEl);
            left.appendChild(infoDiv);

            const right = doc.createElement('div');
            right.className = 'gg-cache-bucket-right';
            const sizeEl = doc.createElement('span');
            sizeEl.className = 'gg-cache-bucket-size gg-mono-sm';
            sizeEl.textContent = formatBytes(bytes);
            right.appendChild(sizeEl);

            const cleanBtn = doc.createElement('button');
            cleanBtn.type = 'button';
            cleanBtn.className = 'gg-btn gg-btn-ghost gg-btn-sm';
            cleanBtn.setAttribute('data-cache-clean-scope', scope);
            cleanBtn.disabled = itemDisabled;
            cleanBtn.textContent = state.clearingCache ? t('cacheCleaning') : t('cacheCleanOne');
            right.appendChild(cleanBtn);

            row.appendChild(left);
            row.appendChild(right);
            bucketsList.appendChild(row);
          }
        }

        const selectedScopes = CACHE_SCOPES.filter((s) => {
          const b = bucketMap.get(s);
          const hasData = b && ((Number(b.bytes) || 0) > 0 || (Number(b.fileCount) || 0) > 0);
          return Boolean(hasData && state.cacheSelectedScopes[s]);
        });
        const hasAnyCache = totalBytes > 0 || totalCount > 0;
        setHidden(el('cache-card'), !hasAnyCache && !cacheBusy && !state.cacheFeedback);

        const cleanSelectedBtn = el('btn-cache-clean-selected');
        if (cleanSelectedBtn) {
          cleanSelectedBtn.disabled = cacheBusy || selectedScopes.length === 0;
          cleanSelectedBtn.textContent = state.clearingCache ? t('cacheCleaning') : t('cacheCleanSelected');
        }
        const cleanAllBtn = el('btn-cache-clean-all');
        if (cleanAllBtn) {
          cleanAllBtn.disabled = cacheBusy || !hasAnyCache;
          cleanAllBtn.textContent = state.clearingCache ? t('cacheCleaning') : t('cacheCleanAll');
        }

        const confirmScopes = Array.isArray(state.cacheConfirmScopes) && state.cacheConfirmScopes.length > 0
          ? state.cacheConfirmScopes
          : null;
        const confirmBar = el('cache-confirm-bar');
        setHidden(confirmBar, !confirmScopes);
        if (confirmScopes) {
          let estBytes = 0;
          if (confirmScopes.includes('all')) {
            estBytes = totalBytes;
          } else {
            for (const s of confirmScopes) {
              const b = bucketMap.get(s);
              estBytes += Number(b && b.bytes) || 0;
            }
          }
          setText(el('cache-confirm-text'), t('cacheConfirmPrompt', { size: formatBytes(estBytes) }));
          const yesBtn = el('btn-cache-confirm-yes');
          if (yesBtn) {
            yesBtn.disabled = cacheBusy;
            yesBtn.textContent = state.clearingCache ? t('cacheCleaning') : t('cacheConfirmYes');
          }
          const noBtn = el('btn-cache-confirm-no');
          if (noBtn) noBtn.disabled = state.clearingCache;
        }

        const cacheFb = el('cache-feedback');
        setHidden(cacheFb, !state.cacheFeedback);
        if (state.cacheFeedback && cacheFb) {
          cacheFb.classList.remove('gg-notice-ok', 'gg-notice-error');
          if (state.cacheFeedback.ok) {
            cacheFb.classList.add('gg-notice-ok');
            setText(el('cache-feedback-text'), t('cacheCleanSucceeded', {
              count: state.cacheFeedback.removedCount,
              size: formatBytes(state.cacheFeedback.freedBytes),
            }));
          } else {
            cacheFb.classList.add('gg-notice-error');
            setText(el('cache-feedback-text'), t('cacheCleanFailed', {
              err: state.cacheFeedback.error || '',
            }));
          }
        }
      }

      for (const id of ['btn-quick-import', 'btn-switch-import', 'tab-build', 'tab-import', 'btn-home', 'btn-add-vm']) {
        const button = el(id);
        if (button) button.disabled = locked || state.pickingDisk || isLockedVMActionBusy();
      }

      // Operation panels
      const op = state.operation;
      const opStatus = op ? normalizeOperationStatus(op.status) : '';
      const showProgress = Boolean(op && isActiveOperationStatus(opStatus));
      const showCanceled = Boolean(op && opStatus === 'canceled');
      const showInterrupted = Boolean(op && opStatus === 'interrupted');
      const showError = Boolean(op && opStatus === 'error');
      const showResult = Boolean(op && opStatus === 'done' && op.result);

      const diagBtnLabel = state.diagCopied
        ? t('copyDiagnosticsDone')
        : state.diagCopyError
          ? t('copyDiagnosticsFailed')
          : t('copyDiagnostics');
      for (const diagBtnId of ['btn-copy-diag', 'btn-copy-interrupted-diag', 'btn-copy-error-diag', 'btn-copy-result-diag']) {
        setText(el(diagBtnId), diagBtnLabel);
      }

      const renderTimingChips = (containerId, timingsList, elapsedSecs) => {
        const container = el(containerId);
        if (!container) return;
        const list = normalizeTimings(timingsList);
        const hasElapsed = elapsedSecs !== null && elapsedSecs !== undefined && Number.isFinite(Number(elapsedSecs));
        setHidden(container, list.length === 0 && !hasElapsed);
        container.textContent = '';
        for (const tm of list) {
          const chip = doc.createElement('span');
          chip.className = 'gg-timing-chip';
          const lbl = doc.createElement('span');
          lbl.textContent = tm.label || tm.step;
          const dur = doc.createElement('span');
          dur.className = 'gg-timing-dur';
          dur.textContent = formatDuration(tm.durationSeconds);
          chip.appendChild(lbl);
          chip.appendChild(dur);
          container.appendChild(chip);
        }
        if (list.length === 0 && hasElapsed) {
          const chip = doc.createElement('span');
          chip.className = 'gg-timing-chip';
          chip.textContent = t('opElapsed', { dur: formatDuration(elapsedSecs) });
          container.appendChild(chip);
        }
      };

      setHidden(el('panel-progress'), !showProgress);
      if (showProgress) {
        setText(el('op-title'), t(op.mode === 'build' ? 'runningBuild' : 'runningImport', { name: op.vmName }));
        setText(el('op-message'), op.message || '');
        const hasSubstep = Boolean(op.substep && String(op.substep).trim());
        setHidden(el('op-substep'), !hasSubstep);
        setText(el('op-substep'), hasSubstep ? String(op.substep).trim() : '');

        const hasElapsed = op.elapsedSeconds !== null && op.elapsedSeconds !== undefined && Number.isFinite(Number(op.elapsedSeconds));
        setHidden(el('op-elapsed'), !hasElapsed);
        setText(el('op-elapsed'), hasElapsed ? t('opElapsed', { dur: formatDuration(op.elapsedSeconds) }) : '');

        const opTimings = normalizeTimings(op.timings);
        const opTimingsEl = el('op-timings');
        if (opTimingsEl) {
          setHidden(opTimingsEl, opTimings.length === 0);
          opTimingsEl.textContent = '';
          for (const tm of opTimings) {
            const chip = doc.createElement('span');
            chip.className = 'gg-timing-chip';
            const lbl = doc.createElement('span');
            lbl.textContent = tm.label || tm.step;
            const dur = doc.createElement('span');
            dur.className = 'gg-timing-dur';
            dur.textContent = formatDuration(tm.durationSeconds);
            chip.appendChild(lbl);
            chip.appendChild(dur);
            opTimingsEl.appendChild(chip);
          }
        }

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

        const resConfigEl = el('result-config');
        if (resConfigEl) {
          resConfigEl.textContent = '';
          const badges = [];
          const resCtrl = normalizeDiskControllerOrEmpty(res.diskController);
          if (resCtrl) {
            badges.push({
              text: diskControllerShortLabel(state.locale, resCtrl),
              cls: resCtrl === 'ahci' ? 'gg-badge gg-badge-warn gg-mono-sm' : 'gg-badge gg-badge-accent gg-mono-sm',
            });
          }
          if (Number(res.cpus) > 0) {
            badges.push({ text: t('vmSpecCores', { n: Math.round(Number(res.cpus)) }), cls: 'gg-badge gg-badge-muted' });
          }
          if (res.memory) {
            badges.push({ text: String(res.memory), cls: 'gg-badge gg-badge-muted gg-mono-sm' });
          }
          if (res.resolution) {
            badges.push({ text: String(res.resolution).replace('x', '×'), cls: 'gg-badge gg-badge-muted gg-mono-sm' });
          }
          const resGraphics = (res.graphics && String(res.graphics).trim()) || '';
          const resGPU = (res.gpu && String(res.gpu).trim()) || '';
          if (resGraphics) {
            badges.push({ text: resGraphics, cls: 'gg-badge gg-badge-muted gg-mono-sm' });
          }
          if (resGPU && resGPU !== resGraphics) {
            badges.push({ text: resGPU, cls: 'gg-badge gg-badge-muted gg-mono-sm' });
          }
          if (res.reimsGPUInjected) {
            badges.push({ text: t('resultGPUInjected'), cls: 'gg-badge gg-badge-ok' });
          }
          if (res.zeroCopyTakeover === true) {
            badges.push({
              text: t('resultZeroCopyTakeover'),
              cls: 'gg-badge gg-badge-ok',
              attr: ['data-result-zero-copy', '1'],
            });
          }
          if (typeof res.fixedDisplayMode === 'boolean') {
            const resIsSVGA = isSVGAOnlyGraphics(resGraphics);
            badges.push({
              text: res.fixedDisplayMode
                ? t(resIsSVGA ? 'vmDisplayModeFixedSVGAPref' : 'vmDisplayModeFixed')
                : t('vmDisplayModeWindow'),
              cls: (res.fixedDisplayMode && !resIsSVGA) ? 'gg-badge gg-badge-accent' : 'gg-badge gg-badge-muted',
              attr: ['data-result-display-mode', res.fixedDisplayMode ? (resIsSVGA ? 'fixed-svga-pref' : 'fixed') : 'window'],
            });
          }
          if (typeof res.logsEnabled === 'boolean') {
            badges.push({
              text: t(res.logsEnabled ? 'vmLoggingEnabled' : 'vmLoggingQuiet'),
              cls: res.logsEnabled ? 'gg-badge gg-badge-warn' : 'gg-badge gg-badge-muted',
              attr: ['data-result-logging', res.logsEnabled ? 'on' : 'quiet'],
            });
          }
          if (typeof res.showBootMenu === 'boolean') {
            badges.push({
              text: t(res.showBootMenu ? 'vmBootMenuShown' : 'vmBootMenuAuto'),
              cls: res.showBootMenu ? 'gg-badge gg-badge-warn' : 'gg-badge gg-badge-muted',
              attr: ['data-result-boot-menu', res.showBootMenu ? 'shown' : 'auto'],
            });
          }
          setHidden(resConfigEl, badges.length === 0);
          for (const b of badges) {
            const span = doc.createElement('span');
            span.className = b.cls;
            if (b.attr) span.setAttribute(b.attr[0], b.attr[1]);
            span.textContent = b.text;
            resConfigEl.appendChild(span);
          }
        }

        const fallbackMsg = (res.diskControllerFallback && String(res.diskControllerFallback).trim()) || '';
        setHidden(el('result-controller-fallback'), !fallbackMsg);
        setText(el('result-controller-fallback-text'), fallbackMsg);

        setText(el('result-tip-boot-menu'), t(resolveResultBootMenuTipKey(op.mode || state.mode, res.showBootMenu)));

        renderTimingChips('result-timings', op.timings, op.elapsedSeconds);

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
          const startedText = t(startedKey, { name: resultVMName });
          setText(
            el('result-started-msg'),
            state.launchedVMFixedDisplayMode ? `${startedText}${t('launchFixedDisplaySuffix')}` : startedText,
          );
        }

        const startErrText = state.startedVM ? '' : state.startRetryError;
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
      const buildTarget = el('select-build-target');
      if (buildTarget) {
        buildTarget.value = state.targetBuild;
        buildTarget.disabled = locked;
      }
      setText(el('desc-build-target'), t('fieldBuildTargetDesc'));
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
      const showSourceInputsNotice = showStatusCard && v.showSourceInputsNotice && donors.length > 0;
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
          bodyKey = experimental ? 'build273Inputs' : 'sourceInputsOnDonorBody';
        } else if (sourceInputsMode === 'unknown') {
          toneClass = 'gg-source-notice-neutral';
          titleKey = 'sourceInputsUnknownTitle';
          bodyKey = 'sourceInputsUnknownBody';
        }

        if (sourceNoticeCard && sourceNoticeCard.classList) {
          sourceNoticeCard.classList.add(toneClass);
        }
        setText(el('source-inputs-title'), t(titleKey));
        setText(el('source-inputs-body'), t(bodyKey, { donorBuild }));

        const showPspNote = cachedPSPReady
          && (sourceInputsMode === 'on-donor' || sourceInputsMode === 'generated-candidate' || sourceInputsMode === 'unknown');
        const pspNoteEl = el('source-inputs-psp-note');
        setHidden(pspNoteEl, !showPspNote);
        setText(pspNoteEl, showPspNote ? t('sourceInputsPspCachedNote') : '');

        const hasUnverifiedLegacyFiles = !experimental && sourceInputsMode === 'on-donor'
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
          srcRefreshBtn.disabled = state.statusLoading || locked || isLockedVMActionBusy();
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
      const sshDetails = el('ssh-details');
      if (sshDetails && v.sshUserError) sshDetails.open = true;
      setText(el('ssh-summary'), state.sshUser.trim() || selectedDonor?.sshUser || t('sshRequired'));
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
      setText(el('err-ssh-user'), v.sshUserError ? t(v.sshUserError === 'required' ? 'sshRequired' : 'errSSHUserInvalid') : '');

      syncPathInput(
        'build-ssh-key-path',
        'btn-clear-ssh-key',
        'btn-pick-ssh-key',
        state.sshKeyPath,
        t('fieldSSHKeyPathPlaceholder'),
        locked,
      );

      const dlToggle = el('toggle-download-ipsw');
      setText(el('desc-download-ipsw'), t('fieldDownloadIPSWDesc', { version: targetVersion, build: targetBuild }));
      setText(el('desc-ipsw'), t('fieldIPSWDesc', { version: targetVersion, build: targetBuild }));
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
          } else if (v.ipswMismatch) {
            inspectResultBox.classList.add('gg-notice-error');
            setText(el(titleId), t(state.mode === 'build' ? 'ipswBuildMismatch' : 'ipswImportMismatch', {
              version: state.ipswInfo.version, build: state.ipswInfo.build, target: targetVersion,
            }));
            setText(el(subId), state.ipswInfo.name);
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
      const showKdkRequiredErr = showStatusCard && donors.length > 0 && v.kdkRequired;
      setHidden(el('btn-get-kdk'), !showKdkRequiredErr);
      setHidden(el('kdk-using-cache'), !cachedKDKPresent || Boolean(trimPath(state.kdkPath)));
      setHidden(el('err-kdk'), !showKdkRequiredErr);
      setText(el('err-kdk'), showKdkRequiredErr ? t('errKDKRequired', { donorBuild }) : '');
      syncPathInput('input-kdk', 'btn-clear-kdk', 'btn-pick-kdk', state.kdkPath, filePh, locked);

      // Advanced release manifest
      setHidden(el('advanced-details'), state.targetBuild === '26C62');
      const hasManifest = Boolean(releaseManifestPath(state));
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

      setText(el('desc-work-dir'), t('fieldWorkDirBudget', {
        sep: budget.sepGiB,
        target: budget.targetGiB,
        same: budget.sameGiB,
        zeroCopyNote,
        missingNote,
      }));
      syncPathInput('input-work-dir', 'btn-clear-work-dir', 'btn-pick-work-dir', state.workDir, dirPh, locked);

      // Import section
      const importBuild = el('select-import-build');
      if (importBuild) {
        importBuild.value = state.importBuild;
        importBuild.disabled = locked;
      }
      setText(el('desc-import-build'), t(state.detectedBuild && state.importBuild === state.detectedBuild
        ? 'autoVersion' : state.importBuild === '26C62' ? 'target273Note' : 'fieldImportBuildDesc'));
      const missingBoot = !trimPath(state.efiDir) && !trimPath(state.openCorePath);
      const bootSummary = missingBoot ? t('bootMissing') : v.importOvmfError ? t('firmwareMissing')
        : [state.openCorePath && 'OpenCore', state.efiDir && 'EFI', state.ovmfDir && 'OVMF'].filter(Boolean).join(' + ');
      setText(el('import-boot-summary'), bootSummary);
      const bootDetails = el('import-details');
      if (bootDetails && (v.importBootError || v.importOvmfError || (state.mode === 'import' && (v.ipswMismatch || state.ipswError)))) bootDetails.open = true;
      setText(el('desc-import-disk'), t('fieldImportDiskDesc'));
      syncPathInput('input-import-disk', 'btn-clear-import-disk', 'btn-pick-import-disk', state.diskPath, filePh, locked || state.pickingDisk);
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
      const availMemRaw = Number(host.availableRAMGB);
      const hasAvailMem = Number.isFinite(availMemRaw) && availMemRaw > 0;
      const availMemLabel = hasAvailMem ? Math.round(availMemRaw * 10) / 10 : 0;
      const memTight = hasAvailMem && isAvailableMemoryTight(host);
      const descMemEl = el('desc-mem');
      setText(
        descMemEl,
        memTight
          ? t('fieldMemoryDescTight', { total: totalMemLabel, avail: availMemLabel })
          : hasAvailMem
            ? t('fieldMemoryDescWithAvail', { total: totalMemLabel, avail: availMemLabel, rec: recMem })
            : t('fieldMemoryDesc', { total: totalMemLabel, rec: recMem }),
      );
      if (descMemEl && descMemEl.classList) {
        descMemEl.classList.toggle('gg-warn-text', memTight);
      }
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

      const diskCtrlSelect = el('select-disk-controller');
      if (diskCtrlSelect) {
        const ctrlLabels = {
          nvme: t('diskControllerNvme'),
          virtio: t('diskControllerVirtio'),
          ahci: t('diskControllerAhci'),
        };
        diskCtrlSelect.textContent = '';
        for (const c of DISK_CONTROLLERS) {
          const opt = doc.createElement('option');
          opt.value = c;
          opt.textContent = ctrlLabels[c];
          if (c === normalizeDiskController(state.diskController)) opt.selected = true;
          diskCtrlSelect.appendChild(opt);
        }
        diskCtrlSelect.value = normalizeDiskController(state.diskController);
        diskCtrlSelect.disabled = locked;
      }

      const resSelect = el('select-resolution');
      if (resSelect) {
        const resLabels = {
          '1280x800': t('resOpt1280x800'),
          '1440x900': t('resOpt1440x900'),
          '1920x1080': t('resOpt1920x1080'),
          '2560x1440': t('resOpt2560x1440'),
          '2560x1600': t('resOpt2560x1600'),
          '3840x2160': t('resOpt3840x2160'),
        };
        resSelect.textContent = '';
        for (const r of RESOLUTION_OPTIONS) {
          const opt = doc.createElement('option');
          opt.value = r;
          opt.textContent = resLabels[r] || r;
          if (r === state.resolution) opt.selected = true;
          resSelect.appendChild(opt);
        }
        resSelect.value = state.resolution;
        resSelect.disabled = locked;
      }
      const descRes = el('desc-resolution');
      if (descRes && descRes.classList) {
        descRes.classList.toggle('gg-warn-text', HIGH_RESOLUTIONS.includes(state.resolution));
      }

      const hasImportBootSource = Boolean(trimPath(state.efiDir) || trimPath(state.openCorePath));
      const hwInjectOn = state.mode === 'build'
        ? Boolean(state.buildInjectGPU && v.kextsReady)
        : Boolean(state.importInjectGPU && v.kextsReady && hasImportBootSource);

      const fixedDisplaySupported = isDisplayFixedModeSupported(st);
      const fixedDisplayDisabled = locked || !fixedDisplaySupported;
      const fixedDisplayToggle = el('toggle-fixed-display-mode');
      if (fixedDisplayToggle) {
        fixedDisplayToggle.checked = Boolean(state.fixedDisplayMode && fixedDisplaySupported);
        fixedDisplayToggle.disabled = fixedDisplayDisabled;
      }
      if (el('row-fixed-display-mode')) {
        el('row-fixed-display-mode').classList.toggle('is-disabled', fixedDisplayDisabled);
      }
      const descFixedDisplay = el('desc-fixed-display-mode');
      setText(
        descFixedDisplay,
        fixedDisplaySupported ? t('fieldFixedDisplayModeDesc') : t('fieldFixedDisplayModeUnsupported'),
      );
      if (descFixedDisplay && descFixedDisplay.classList) {
        descFixedDisplay.classList.toggle('gg-warn-text', !fixedDisplaySupported);
      }
      const hintFixedDisplaySVGA = el('hint-fixed-display-svga');
      const showFixedDisplaySVGAHint = fixedDisplaySupported && !hwInjectOn;
      setHidden(hintFixedDisplaySVGA, !showFixedDisplaySVGAHint);
      setText(hintFixedDisplaySVGA, showFixedDisplaySVGAHint ? t('fieldFixedDisplayModeSVGAHint') : '');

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
      const injectDisabled = locked || !v.kextsReady || (state.mode === 'import' && !hasImportBootSource);
      const injectToggle = el('toggle-inject-gpu');
      if (injectToggle) {
        injectToggle.checked = hwInjectOn;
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

      const logsSupported = isBuildLogsOptionSupported(st);
      const logsDisabled = locked || !logsSupported;
      const logsToggle = el('toggle-logs-enabled');
      if (logsToggle) {
        logsToggle.checked = logsSupported && Boolean(state.logsEnabled);
        logsToggle.disabled = logsDisabled;
      }
      if (el('row-logs-enabled')) {
        el('row-logs-enabled').classList.toggle('is-disabled', logsDisabled);
      }

      const startToggle = el('toggle-start');
      if (startToggle) {
        startToggle.checked = state.startAfter;
        startToggle.disabled = locked;
      }

      const resLabel = String(state.resolution || '1920x1080').replace('x', '×');
      setText(el('hardware-summary'), t('hardwareSummaryFmt', {
        cpus: Math.max(1, Math.round(Number(state.cpus) || 4)),
        mem: Math.max(4, Math.round(Number(state.memGB) || 8)),
        res: resLabel,
        gpu: t(hwInjectOn ? 'hardwareSummaryGPUOn' : 'hardwareSummaryGPUOff'),
      }));

      // Footer & Submit
      const submitBtn = el('btn-submit');
      if (submitBtn) submitBtn.disabled = !v.canSubmit || state.pickingDisk;
      setText(el('btn-submit-label'), state.mode === 'import' && state.importBuild
        ? t('quickSubmit', { version: targetVersion }) : t(state.mode === 'build' ? 'submitBuild' : 'submitImport'));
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
      } else if (state.mode === 'import' && !state.importBuild) {
        footerHintText = t('pickVersion');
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
      setDiskController,
      setFixedDisplayMode,
      setLogsEnabled,
      setVMDiskControllerDraft,
      setVMDiskController,
      setVMDisplayMode,
      setVMLogging,
      setVMBootMenu,
      copyDiagnosticSummary,
      copyGuideCommand,
      openGuideDoc,
      toggleCacheScope,
      requestClearCache,
      cancelClearCache,
      confirmClearCache,
      clearOperation,
      render,
      destroy() {
        destroyed = true;
        opPollSeq += 1;
        statusReqSeq += 1;
        stopPolling();
        syncVMPolling();
        if (diagCopyTimer !== null) {
          clearTimeout(diagCopyTimer);
          diagCopyTimer = null;
        }
        for (const timer of guideCopyTimers.values()) {
          clearTimeout(timer);
        }
        guideCopyTimers.clear();
        for (const timer of guideDocTimers.values()) {
          clearTimeout(timer);
        }
        guideDocTimers.clear();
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
    DISK_CONTROLLERS,
    HIGH_RESOLUTIONS,
    RESOLUTION_OPTIONS,
    CACHE_SCOPES,
    PLUGIN_VERSION,
    PSP_DOWNLOAD_URL,
    GUIDE_DOC_URLS,
    OP_NOT_FOUND_MARKER,
    OP_NOT_FOUND_CODE,
    FILE_FILTERS,
    MESSAGES,
    normalizeLocale,
    translate,
    formatBytes,
    formatDuration,
    normalizeDiskController,
    normalizeDiskControllerOrEmpty,
    canChangeVMDiskController,
    canChangeVMDisplayMode,
    canChangeVMLogging,
    canChangeVMBootMenu,
    resolveResultBootMenuTipKey,
    isDisplayFixedModeSupported,
    isSVGAOnlyGraphics,
    isSameVolumeZeroCopy,
    computeSpaceBudget,
    buildDiagnosticSummary,
    recommendedCPUs,
    isAvailableMemoryTight,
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
