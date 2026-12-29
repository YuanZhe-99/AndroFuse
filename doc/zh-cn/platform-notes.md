# 平台说明

AndroFuse 支持 **Windows**（`x64` 与原生 `ARM64`）、**通过 USB 或加密 Wi-Fi ADB 连接的 Android 设备**（Android 11+，并在支持的 One UI 设备上提供 Samsung Native DeX）、可选的 **Android 伴侣（Companion）应用**（`ARM64` / `arm64-v8a`），以及可选的**电脑上的 Android** 无头虚拟机。本文客观说明各平台的系统集成机制、测试验证范围与当前已知的技术限制。

## 平台概览

| 平台 | 处理器架构 | 核心二进制 / 运行产物 | 音视频与传输技术栈 | 交付形式 |
|---|---|---|---|---|
| **Windows** | `x64`（`amd64`）、`ARM64`（`arm64`） | `androfuse.exe`、`androfuse-svc.exe`、`androfuse_core.dll` | Direct3D 11（`ui.Bitmap.UpdateYUV`）、Media Foundation DXVA NV12 硬解、共享模式 WASAPI、隔离副本 `adb`、内嵌用户态 EasyTier（`no_tun`）、DPAPI + `AF_UNIX` 本地 IPC | NSIS 安装程序（`.exe`）与绿色便携包（`.zip`） |
| **Android 设备（ADB 免安装）** | 运行 Android 11+ 的任意架构（`arm64-v8a`、`x86_64`） | `scrcpy-server-v5.0.1`、`androfuse-dex-helper.jar`、`androfuse-app-server.jar`（UID 2000 `app_process`） | 基于 USB ADB 或加密 TLS Wi-Fi ADB（`_adb-tls-connect._tcp`）的 `MediaCodec` H.264/HEVC + 48 kHz 原始 PCM；三星 One UI 下通过 `SemWifiDisplayConfig` 回环激活原生 DeX | 按需推送至 `/data/local/tmp`（无需安装任何 APK） |
| **Android 伴侣（可选增强）** | `ARM64`（`arm64-v8a`，Android 8.0+ / API 26+） | `AndroFuse` APK（含 16 KB 页对齐的 `libmygoapp.so` 与 `libandrofuse_core.so`） | ECDSA P-256 TLS 1.3 服务、Android Keystore 硬件密封、`AndroFuseStandbyService`（`connectedDevice` 前台待机）、UID 2000 Binder + `Os.socketpair` `ParcelFileDescriptor` 零拷贝桥接、内嵌 EasyTier（`no_tun`） | 签名 `arm64-v8a` `.apk`（独立发布并随 Windows 安装包内置） |
| **电脑上的 Android（可选虚拟机）** | 与宿主一致（Windows ARM64 为 `arm64-v8a`，Windows x64 为 `x86_64`） | 由 `internal/vm` 托管的官方 Android 16 SDK `emulator`（`-no-window`） | WHPX / AEHD 硬件加速无头 AVD，直接接入标准 ADB 与独立应用窗口管线 | 按需下载至 `%LOCALAPPDATA%\AndroFuse\vm\` |

## Windows

- **原生 `x64` 与 `ARM64` 对等构建**：`windows/amd64`（`0x8664`）与 `windows/arm64`（`0xAA64`）均交付经 `tools/checkpe` 校验的纯原生 Go 可执行文件与原生 Rust `androfuse_core.dll`。`androfuse.exe` 采用 Windows GUI 子系统（`-H=windowsgui`、`mygo_nowebview`），拉起所有控制台子工具（`adb`、`emulator`、`sdkmanager`、PowerShell `.lnk` 快捷方式写入器）时均附加 `CREATE_NO_WINDOW` 标志以避免弹出终端窗口，并在运行期通过 `IsWow64Process2` 检测 WOW64 转译状态（若在 Windows on ARM 上误装 `x64` 版本会主动提示切换至原生 `ARM64` 安装包）。
- **Direct3D 11 与 Media Foundation 媒体管线**：`androfuse_core.dll` 优先调用支持 `MF_SA_D3D11_AWARE` 的 Media Foundation DXVA 硬件解码器（不可用时显式回退软件解码并在标题栏遥测中标注）将 H.264 / HEVC 解码为平面 NV12 帧（`NV12Ring`），直接通过 `ui.Bitmap.UpdateYUV`（`ui.NV12`、`ui.BT709`）上传至 Direct3D 11 着色器渲染，稳态每帧零堆内存分配。各窗口解码器实例采用独立互斥锁隔离，新建、缩放或关闭单个窗口不会阻塞其他并发视频流。音频播放与麦克风采集均采用 48 kHz 共享模式 WASAPI 环形缓冲。
- **隔离运行 ADB、本地 IPC 与安全更新**：随包附带的 Google 官方 `platform-tools`（位于独立的 `platform-tools/` 目录下的官方 32 位 x86 Windows `adb.exe` 与 USB 驱动 DLL）在运行前会按内容哈希复制到 `%LOCALAPPDATA%\AndroFuse\platform-tools-staged` 下启动，防止后台常驻的 `adb.exe` 在应用内自动更新时锁死安装目录。`androfuse-svc run` 监听同用户 `AF_UNIX` 本地套接字，通过 `SIO_AF_UNIX_GETPEERPID` 与 Windows 令牌 SID 严格校验调用方身份。配对令牌与网络密钥使用 Windows DPAPI 本地加密密封，`bin/` 辅助目录附带 Ed25519 签名清单（`bundle.json` + `bundle.sig`）。
- **内嵌 EasyTier 链接策略**：`easytier-ffi`（`v2.7.2`）静态链接进 `androfuse_core.dll`，其中 `packet.dll` 配置为延迟加载（Delay-Load）导入项且从不调用或随包分发，因为 AndroFuse 始终固定以 `no_tun = true` 纯用户态运行组网。
- **Windows 10 兼容性**：Direct3D 11 渲染、Media Foundation H.264/HEVC 解码、WASAPI 音频、`AF_UNIX` 本地套接字以及 USB / TLS Wi-Fi ADB 均可在 Windows 10 22H2（`build 19045+`）上运行；MyGo 在 Windows 10 上会自动从 Windows 11 Mica 云母材质平滑回退为纯色主题背景。

## Android 设备与伴侣 APK

- **Samsung Native DeX 与 Android 桌面模式**：在暴露 `SemWifiDisplayConfig` 接口的三星 Galaxy 设备（如运行 Android 13–17 的 One UI 机型，包括将 DeX 整合进 `SystemUI`/桌面启动器的 One UI 9）上，`server/dexhelper` 在免 Root 的 UID 2000 下通过本地回环（`127.0.0.1:7236`）激活完整原生 DeX（含初始 DPI ≥ 160 引导、底部任务栏、自由多窗口、最近任务、`/dev/uhid` 鼠标悬停/右键/滚轮、动态缩放以及支持 30 秒拔线热切换的脱离式 `serve` / `attach` 守护）。不具备 `SemWifiDisplayConfig` 的设备启动明确标注为 **Android 桌面模式**的虚拟桌面（`--new-display`），绝不冒充 Samsung DeX。
- **独立应用窗口（亮屏模式与息屏隔离模式）**：
  - **亮屏解锁路径（`auto`）**：适用于通过 USB、加密 Wi-Fi ADB 或伴侣连接的 Android 11–17 设备，无需安装 APK 或建立虚拟设备关联。当手机固件将普通虚拟显示放入与内置屏幕共享电源状态的 `DisplayGroup 0` 时，窗口在手机亮屏且解锁期间正常运行，手机锁屏或休眠时干净关闭。
  - **息屏隔离路径（`isolated`，Android 14+）**：在符合条件的 Android 14+ 手机上，确认伴侣 6 位配对码时会在手机本地建立 `VirtualDeviceManager` 应用串流关联（`AFAPP2|...|vdm|...|isolated`），由 `androfuse-app-server.jar` 创建拥有独立 `DisplayGroup (> 0)` 且具备单显示级 `ALWAYS_UNLOCKED` 属性的可信虚拟显示。这使得手机所有物理屏幕保持 `OFF` / `Dozing` 息屏锁屏状态的同时，桌面独立应用窗口依然可正常渲染与交互，全程不持有唤醒主屏的亮屏锁，也不强行操作 `SurfaceControl` 面板电源。
  - **按应用隔离音频（Android 13+）**：`isolated` 与 `auto` 两种独立应用窗口均通过绑定目标包主用户 UID 的 `AudioPolicy`（`RULE_MATCH_UID` + `ROUTE_FLAG_LOOP_BACK`）采集音频，不影响手机上其他应用的扬声器或蓝牙输出，并在关闭窗口时立即注销策略。在 Android 11–12 上直接返回禁用音频标记（`0x00000000`），绝不回退到全局 `REMOTE_SUBMIX`。
- **Android 伴侣与增强协同守护进程**：面向 `arm64-v8a` 构建（`minSdk 26`、`targetSdk 36`，通过 `zipalign -c -P 16 4` 校验 16 KB ELF 页对齐）。内置 `MyGoIdentityProvider`（`${applicationId}.mygo.netid`，配备官方 SHA-256 签名证书白名单、`Earliest-Timestamp Wins` 共识与运行期 `NodeID` 热更新）、`MyGoBridgeClient`（通过 Binder `Os.socketpair` FD 与 `com.yuanzhe.easytiermygo.BridgeService` 通信以支持 Android 非 VPN 与 Clash 共存的 `ListenInbound`）及 `MyGoNetworkSnapshot`（在 Android 11+ SELinux 限制下通过 `ConnectivityManager` 采集链路快照）。采用 Android Keystore 密封的 TLS 1.3 证书、`AndroFuseStandbyService`（`connectedDevice` 类型前台待机服务，传输活动租约单独管理），以及低功耗 `no_tun` EasyTier（**省电**模式采用单工作线程、`lazy_p2p`、KCP 代理并保留对称 NAT 打洞；助手接管取决于 `PublicNetID` 匹配、服务注册及入站就绪状态）。通过本地 Binder（`AndroFuseDaemonProvider`）附着 UID 2000 `dexhelper daemon` 后，伴侣直接在 Go 层接管 `Os.socketpair` `ParcelFileDescriptor` 数据流（`net.FileConn`），即使在关闭 **无线调试** 的情况下（如纯 5G 移动数据或开启**增强 Wi-Fi 安全性**后）也能经局域网、Tailscale、EasyTier MyGo 或内置 EasyTier 完整传输手机镜像、原生 DeX、独立应用窗口、声音与摄像头。
- **后台与停机**：切离前台后立即撤回局域网 mDNS 通告；无线调试发现要求端口信标权限、Wi-Fi 连接与 Android 无线调试开关同时就绪。空闲宽限期届满后，`BackgroundPassiveInbound` 仅保留组网助手注册、必要的入站监听与能力变化回调，既不持有活动租约也不持续订阅完整网络拓扑（缺少签名可信的组网助手时暂停重试直至安装包发生变化）。关闭后台待机时，`BackgroundSuspend` 释放助手桥接并允许内置组网休眠，同时保持常规伴侣监听器独立运作。`StopByUser` 持久化记录手动停机状态并在重启后继续生效；主动停机与监听异常共用清理路径，旧监听退出回调绝不误停替换后的新监听。空闲 ADB 隧道在 `12 秒`后释放串流租约，共享传输锁在停止续期 `30 秒`后自动释放。
- **服务自恢复**：应用更新覆盖、通知监听器挂接与经校验的守护进程交接均可请求无界面恢复待机。Android 系统决定当前是否允许启动前台服务；`AndroFuseStandbyService` 先提升为前台服务再拉起 MyGo，若 `30 秒`内未确认就绪则自动退出。`standby_running` 要求监听器与前台服务同时确认（Doze 与厂商省电策略仍可能延迟入站连接，单纯进程空闲或存在通知不足以证明网络可达）。
- **待机常驻通知**：在允许用户划掉常驻通知的 Android 版本上，应用内私有删除广播接收器及从系统设置返回时的自检逻辑会在服务存活且应用与待机通知类别均开启的前提下自动恢复当前状态通知。在 Android 13+ 上，即便用户拒绝通知权限，前台待机服务仍可正常运行并按用户意愿保持通知栏空白。
- **传输期电源锁**：守护进程串流、无线调试隧道、守护进程文件修复及收件箱上传共用 `20 秒`续期定时器，并在各自关闭时释放组网助手租约（最后一条流结束时停止定时器）。Android 唤醒锁与 Wi-Fi 锁需求在最后一次活动信号 `30 秒`后到期，持续活跃期间由单工作协程每分钟续期（平台超时上限 `2 分钟`）。`ActiveHeld` 要求当前代次回执同时确认 CPU 唤醒锁与 Wi-Fi 锁；释放锁会使在途回执立即失效、忽略过时代次操作，并在停机时安排异步清理。
- **Binder 签名核验与移交**：包发现阶段可缓存安装存在性，而绑定与连接回调会遍历外部 UID 所属全部包及其全部有效签名重新核验组网助手证书（仅可调试宿主允许匹配白名单以外但与宿主完全一致的签名集合）。应用包变更会使身份缓存失效并关闭旧助手绑定。`dialBridgeFD` 共用单一原生调用槽位，等待上限取调用方截止时间与 `3 秒`中的较小值，并在取消或停机后立即关闭迟到返回的描述符。
- **Android 模拟器特性**：官方 Android Emulator（`arm64-v8a` / `x86_64`）系统镜像不含虚拟 Wi-Fi 射频模块（导致系统 **无线调试** 开关开启后会因无 Wi-Fi 连接被自动关闭），且默认不挂载虚拟摄像头传感器（除非在 AVD 中额外配置），但可完整运行有线 ADB 镜像、独立 `DisplayGroup` 应用窗口、音频转发及伴侣本地套接字 / EasyTier 组网测试。

## 测试与验证覆盖

- **持续集成流水线（`ci.yml` 与 `release.yml`）**：`main` 推送与拉取请求自动执行 `actionlint`、`.github/scripts` Python 单元测试、`gofmt`、`GOOS=windows go vet`、`mygo i18n check`（`en`、`zh-Hans`、`zh-Hant`、`ja` 四语词条）、`checkdocs`、`tools/check-androidbridge.ps1`、`cargo fmt`、`cargo deny`（许可证、禁用项、来源与安全通告）、`govulncheck` v1.11.0 与 `gitleaks` v8.30.1 扫描；涉及代码变更时在原生 Windows `arm64`（`windows-11-arm`）与 Windows `amd64`（`windows-latest`）运行器上编译测试 Rust 核心库、`CGO_ENABLED=0` Go 测试套件、`mygo vet` 与 `tools/checkpe` 原生 PE 头校验，同时在 Ubuntu 运行器上通过 NDK 与 Gradle 构建 `arm64-v8a` Android 伴侣 APK 并执行 16 KB `zipalign -c -P 16 4` 页对齐检查。
- **界面渲染、媒体与协议离线测试**：
  - **桌面与核心离线套件**：通过 `ui.NewTester` 检查主窗口、应用库和托盘快捷面板在四种界面语言、深浅色主题及常规和紧凑视口下的渲染布局；验证稳态零堆分配 NV12 解码（`TestNV12RingZeroAllocSteadyState`）、脱敏 H.264 会话回放、TLS 1.3 会话绑定 SAS 配对、分片断点续传、SAF 临时句柄生命周期以及同进程多实例内嵌 EasyTier 直连互通。
  - **宿主虚拟时钟与生命周期测试**：Windows ARM64 套件通过虚拟时钟覆盖整日空闲探测调度、半日隧道闲置回收、重建 Go 宿主后的真实回环 TLS 重连、通知推送中途撤销权限、组网助手安装包变更、受信任 Wi-Fi 暂停匹配以及过期回调丢弃（宿主 Go 测试不模拟 Android 主线程 `Looper` 或硬件 Keystore）。
  - **Android 伴侣界面与通知验证**：Android 16 ARM64 模拟器测试覆盖紧凑单栏与折叠屏展开双栏导航、固定证书 TLS 配对、等待连接与**电脑已连接**状态切换、点击**全部清除**移除配对弹窗同时保留待机通知、划掉常驻通知后的自动恢复、应用或通知类别开关显隐联动，以及手动停止服务后跨 `Activity` 重启持久保持停机状态（不同手机厂商对常驻通知的清除行为可能存在差异）。
- **真机与模拟器实测验证**：已在 Windows 11 ARM64（`build 26300`，含原生 `aarch64` 安装包及模拟 `x64` 安装包对账校验）配合三星 Galaxy Z Fold 8 真机（`SM-F971U1`，Android 17 / SDK 37，One UI 9.0，SELinux Enforcing）以及 Android 16 ARM64 虚拟机（`Pixel_9a_API_36` WHPX，含连续 30 分钟长稳流式压测、零内存增长与亚毫秒级 DXVA 硬解耗时）上完成实测：
  - 四路并发 DXVA 硬件解码（Samsung Native DeX + 多个独立应用窗口 + 手机主屏镜像）、`flex_display` 动态缩放及零残留 `leases.json` 退出回收。
  - 2 秒内经静态资源优先路径提取 150 余个 One UI 应用本地化名称与 `96x96` PNG 图标，并验证遇到系统动态图标时的 `--resume` 自动恢复。
  - 基于 `VirtualDeviceManager` 的息屏隔离应用窗口（折叠屏内外双物理面板全程保持 `OFF`、应用运行于独立 `DisplayGroup > 0`）、免安装伴侣的亮屏解锁 `auto` 应用窗口、多窗口并发按 UID 音频隔离（`RULE_MATCH_UID` + `MIX_ROUTE_FLAG_LOOP_BACK` 且关窗零策略残留）、根页面有限返回拦截以及 `FLAG_SECURE` 受保护画面黑屏合规表现。
  - 伴侣 TLS 1.3 核码配对、局域网直连与 EasyTier 跨网络增强协同串流（带声音镜像、Native DeX 30 秒暂存恢复与 USB 拔线接管、独立应用窗口、前后摄像头原位切换、3 MiB 分片断点续传及自动关闭无线调试），以及 `internal/vm` 无头虚拟机启停闭环。

## 已知限制

- **全平台停用 Miracast 接收端**：第三方 Windows Miracast 接收端依赖微软未公开的 `wlanapi.dll!WlanNotifyVsIeProviderInt` 接口，在 Windows 11 ARM64 高通 WiFiCx 无线驱动（`qcwlan8280.sys`）关联时会触发内核 `BugCheck 0x0000007E` 蓝屏。无线 Samsung DeX 与无线投屏统一采用加密 Wi-Fi ADB 或伴侣应用。
- **息屏运行独立应用窗口的系统前提**：在手机锁屏息屏状态下运行独立应用窗口，要求手机为 Android 14 及以上版本、已在手机端确认伴侣配对码、系统支持 `shell` 应用串流角色关联，且固件将该虚拟设备显示分配至独立的 `DisplayGroup (> 0)`。未建立关联或固件强制归入 `DisplayGroup 0` 的设备将在手机亮屏解锁状态下运行应用窗口。
- **手机重启后需重新激活增强协同**：由于全程免 Root，脱离会话运行的 UID 2000 增强协同守护进程在手机重启后不会自启动；重启手机后只需插一次 USB 线（或在 Wi-Fi 下临时开一次无线调试）即可自动重新挂接。
- **`FLAG_SECURE` 与 DRM 受保护画面**：银行、密码管理器及受版权保护的流媒体画面按 Android 系统安全规范呈现为黑屏或拒绝截图，AndroFuse 绝不绕过 `FLAG_SECURE`。
- **独立应用音频隔离边界**：按应用隔离音频依赖 Android 13+ 的 `MODIFY_AUDIO_ROUTING` 动态 `AudioPolicy`；在 Android 11–12 上，独立应用窗口有意不采集音频以避免劫持手机扬声器或蓝牙耳机。由于 Android 动态音频策略按应用 UID 路由且系统默认共用单一音频焦点栈，两个不同应用的声音可分别走电脑与手机/蓝牙，但若两侧同时申请排他音频焦点，系统仍可能暂停先播的一方（在手机上启用三星 SoundAssistant「多声道 / Multi sound」等系统多音频焦点功能后可同时播放）。
- **Windows 系统级虚拟摄像头驱动**：手机摄像头画面目前在原生 AndroFuse 窗口及可选的本机回环令牌鉴权 MJPEG HTTP 流（`127.0.0.1`）中输出；暂未内置需管理员权限注册的 Windows 全局虚拟摄像头 COM 媒体源驱动。
- **跨机型与物理主机实测覆盖范围**：目前真机深度测试主要集中在 Windows 11 ARM64、Android 16 ARM64 虚拟设备与三星 One UI 9 机型（该机型系统 `shell` 已预置应用串流角色）；更多非三星品牌 Android 14–17 固件上的首次角色分配行为以及物理 Windows 11 `x64` / Windows 10 主机上的长时压测仍在持续扩展中。
