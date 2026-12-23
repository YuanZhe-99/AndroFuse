# 系统架构

## 进程模型

在 Windows 上，单击状态栏图标切换原生快捷面板，双击恢复主窗口，右击只显示一次系统菜单。面板定位在图标所在显示器的工作区内，关闭时释放自己的订阅。应用桌面快捷方式只记录本机设备与包名组合的摘要。30 秒内没有匹配到在线应用时请求过期，已有快捷方式不会被覆盖。

通知页由用户主动开启本次会话的同步。在手机可达时，健康检查每 15 秒刷新授权的通知快照。已读标记只保留在本机。回复仅针对仍处于活动状态的 Android 通知，正文不写入日志。撤权后桌面在下一次收到权限状态时取消对应请求、清空相关数据。迟到的结果不能恢复已关闭同步的通知或已忘记手机的数据。剪贴板历史最多保留十条主动共享的文字。共享目录由用户在 Android 上选择，只读访问，与上传收件箱分开。

应用启动期间，同一台手机上同一应用的重复请求共用一次启动。不同应用和手机仍可并行。系统不支持串流授权时，启动器提供由用户手动选择的手机镜像入口，授权失败不会自动开始镜像。

忘记手机时清除该手机的应用偏好、取消待处理的协同请求并清空私有快照。撤销操作会恢复设备记录与应用库，不恢复通知草稿和剪贴板内容。先通过远程连接添加的手机经 USB 识别后，桌面将选中状态、收藏和最近使用迁移到硬件标识下。

| 进程 | 二进制 | 运行身份 | 职责 |
|---|---|---|---|
| 桌面界面 | `AndroFuse`（MyGo） | 当前用户，永不提权 | 设备/模式/自检主页、系统托盘，以及分别承载 Samsung DeX、手机镜像和每个独立 Android 应用的原生 `mygo.Window`。 |
| 后台引擎 | `androfuse-svc` | 当前用户，子进程/服务 | M1a 阶段负责主机、ADB 与 DeX 能力探测（`probe`、`check`）；M1b+ 阶段负责集中式设备发现、单设备复用、`leases.json` 守护清理（`run`）及本地 AF_UNIX NDJSON API。 |
| Android 辅助端 | `AndroFuse`（Android APK，M3+） | Android 用户 | 可选的同仓 MyGo + Kotlin（`//mygo:native`）+ Rust 核心应用，提供应用图标清单、通知同步、剪贴板协助、SAF 文件传输与断线显示回收。 |

## 包、Crate 与设备端辅助程序

| 包 / Crate | 职责 |
|---|---|
| `cmd/androfuse` | 统一 MyGo 原生 UI 入口（Windows 启用 `mygo_nowebview`） |
| `cmd/androfuse-svc` | 无头引擎命令行（`version`、`check [--json]`、`probe [--json]`、`run [--socket <path>]`） |
| `internal/version` | 全局唯一产品版本号（`Version`），测试强制与 `mygo.json` 一致 |
| `internal/core` | `androfuse_core` C ABI v6 加载器、`NV12Ring` 零分配帧环、`AudioPlayer` 与 `MicCapturer` |
| `internal/localapi` | 同用户 AF_UNIX NDJSON 服务（`SIO_AF_UNIX_GETPEERPID` + Windows SID 校验），提供含 `unified_devices` 的设备列表与 `vm.*` 虚拟机控制 |
| `internal/vm` | 按需下载的轻量无头 Android 虚拟机管理器（`%LOCALAPPDATA%\AndroFuse\vm`，原生 `arm64-v8a` / `x86_64`，`INV-03`、`INV-10`） |
| `internal/companion` | 桌面与 Android APK 共用的 TLS 1.3 加密 Companion NDJSON 协议（遥测、剪贴板、通知回复、文件传输、应用接力、显示守护、ADB 信标与配对端口隧道；`INV-07`、`INV-09`）；`PermDefaultsV2` 默认开启 `Telemetry`、`ADBBeacon` 与 `ScreenShare`；`pair.request`（支持 adb 本地转发或 EasyTier 组网回环，强制 `SO_PEERCRED` UID 校验、TLS 1.3 `ExportKeyingMaterial` 会话绑定 6 位校验码三选一点选确认、160 位令牌、鉴权前 `8 KiB` 帧上限与失败限流冷却）与 `mesh.join`（携带电脑上的网络名称 `label`；拒绝静默覆盖已加入的其他网络）；`tunnel.open` 把连接变成通往手机自身无线调试连接端口或未过期配对端口的管道（`ServeTunnels`）；受 `ScreenShare` 开关门控且绑定发起方令牌摘要的 `apps.list` 与 `daemon.open` / `daemon.ctrl`（`DialDaemonStream`，含 `3s` TCP Keepalive 与 `TCP_NODELAY`）经附着的 UID 2000 守护进程在不开无线调试下串流完整的 `scrcpy-server` 镜像、原生三星 DeX 与 `start_app` 独立应用窗口（`INV-01`）控制通道；`OpenDaemonStream` 在已认证的连接上打开会话，并行建立控制流与音频流（`daemon.ctrl` `stream: "audio"`）连接；`DaemonProtoAV`（`daemon_proto`）增加声音与摄像头会话、`daemon.dex.drop`、`adb.wireless_off`（只关闭）以及 `daemon.file`（经 SHA-256 校验的副本恢复与伴侣更新） |
| `internal/androidhost` | 可选 Android 伴侣端宿主服务、配置持久化、sysfs 电量/温控探针、脱敏审计日志与 MyGo 分级授权界面（`INV-09`、`INV-11`）；默认开启的后台待机（新装与升级的手机各开启一次，之后用户关闭即保持关闭；三星等厂商会冻结后台的伴侣）、提醒把电池设为「不受限制」的主页卡片与设置项（`BatteryRestricted` / `OpenBatterySettings`，应用回到前台或点按后自动复查），以及仅在传输期间持有的唤醒/Wi-Fi 活动租约；加入配对电脑交给它的组网（密钥用 Android Keystore 密封，启动时自动重新加入）并显示 `IMPORTANCE_HIGH` 悬浮通知形式的 adb/跨网配对确认；三标签伴侣界面（主页、权限、安全；680 dp 起双栏）显示「增强协同」状态，组网默认省电（单运行时线程、按需 P2P、关闭 UPnP，但保留对称 NAT 打洞，使使用移动网络的手机也能建立直连）；同时通过 NsdManager 自动发现 `_adb-tls-connect._tcp` 与 `_adb-tls-pairing._tcp`，在 `DeviceStatus` 中上报 `USBDebugOn` / `WirelessDebugOn` / `WirelessADBPairPort`，只将隧道接到已核实端口，在不开启无线调试时把 `daemon.open` / `daemon.ctrl` 串流交给 UID 2000 守护进程，在 `WatchNetwork` 监测到实时网络切换（`cellular` ↔ `wifi`）时防抖刷新组网绑定；对低于 `DaemonProtoAV` 的守护进程拒绝音频与摄像头，为守护进程暂存 `daemon.file` 传输（`sendDaemonFile`），并在增强协同运行时提供关闭无线调试的按钮 |
| `internal/androidbridge` | 平台安全的 Android 系统服务能力探测包，与 `Sharing.kt`（`NotificationListenerService`、`RemoteInput`、`ClipboardManager`）配合；MyGo 移动插件 `androfusePower`（`android/Power.kt`：待机前台服务、`batteryRestricted` / `openBatterySettings`（`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`）、`NetworkCallback` 事件、活动租约、用 NsdManager 发现本机 `_adb-tls-connect._tcp` 与 `_adb-tls-pairing._tcp`、读取开发者调试开关 `adbSettings`，以及 `showPairNotification` / `cancelPairNotification` 悬浮配对通知；`android/Daemon.kt`：导出仅允许 UID 2000/0 调用的 `AndroFuseDaemonProvider`、`linkToDeath` 与 `Os.socketpair` `ParcelFileDescriptor` 零端口通道校验）；`OpenDaemonSession` 用 `net.FileConn` 接管脱离的 socketpair 描述符（视频、控制、音频），`DropDaemonDeX`、`DaemonWirelessDebugOff` 与 `DaemonSendFile` 调用对应的守护进程事务 |
| `internal/androidcore` | MyGo Kotlin 原生模块：把内置 EasyTier 的 `libandrofuse_core.so`（`scripts/build-android-core.sh` 构建）打进 APK 并加载，另提供 Android Keystore 密封（`Vault`） |
| `internal/avbridge` | M5 双向音视频桥接：手机摄像头本地防越权 MJPEG 流、系统 `MFCreateVirtualCamera` 探测与加密 PC→Android 麦克风/摄像头传入链路 |
| `internal/mcp` | 默认关闭的本机回环（`127.0.0.1`）HTTP JSON-RPC 2.0 本地 MCP 服务，带 30 分钟临时密钥、紧急停止与脱敏审计（`INV-07`、`INV-08`）；白名单列出无需询问即可运行的工具，其他每次调用都等待用户「允许一次」或「拒绝」（`Handlers.Approve`，窗格上方的卡片） |
| `internal/mesh` | 内置于核心库、默认关闭的 EasyTier v2.7.1 组网客户端（`androfuse_call` `mesh.*`；无 TUN，仅回环端口转发；两端都允许时，端口转发的 TCP 经 EasyTier 的 KCP 代理以 UDP 传输，否则回退到 TCP；`INV-07`、`INV-08`）；每个网络一个命名实例（`Config.Instance`），`Info` 提供本机组网地址、NAT 类型，以及每个对端的地址、直连或中继和延迟；每台 AndroFuse 设备加入网络所用的紧凑 `AF-<p|c>-<id> <name>` 主机名（向后兼容旧版 `AndroFuse-<kind>-<id>`），用于与中继服务器区分（`Hostname`、`ParseHostname`、`SameDevice`） |
| `internal/bundlesig` | 沿用 Kyokai 规范的 Ed25519 辅助程序包清单（`bundle.json` + `bundle.sig`）签名与校验包 |
| `internal/adb` | 无 Shell 参数向量 `adb` 客户端（支持内置 `platform-tools` 查找（Windows 上从 `%LOCALAPPDATA%AndroFuseplatform-tools-staged` 下按内容哈希命名的副本运行，`StagePlatformTools`，adb 因而不会锁住更新要替换的安装目录）与运行期 Google 官方 HTTPS 自动下载解压 `InstallPlatformTools`、`DefaultPlatformToolsDir`）、`ForwardReuse`（每台手机每个目标只保留一条 `adb forward`）、`MergeDevices`（USB 与 TLS 无线去重合并，`INV-02`）、mDNS TLS 无线连接配对（`_adb-tls-connect._tcp` 与 `_adb-tls-pairing._tcp`）、`MaskSerial`/`MaskEndpoint` 脱敏、`emulator-*` 识别、`--user 0` 探测与应用列表；mDNS `adb-<ro.serialno>-…` 实例映射到 `HardwareHash` 用于热切换重连；手机的营销名称、品牌、自己的名称与模拟器标记；`ProbeADB`（CNXN 握手：无线调试、未加密 adb 或都不是）与 `FindWirelessPort`（在一个地址上查找无线调试使用的端口范围）；`ExecOut` 取原始输出（如截图） |
| `internal/sysproc` | `HideConsole`：所有控制台子进程（adb、emulator、sdkmanager）均以 `CREATE_NO_WINDOW` 启动，不再弹出控制台或 Windows Terminal 窗口 |
| `internal/lease` | 原子 `leases.json` 账本，确保虚拟显示、DeX 回环与端口转发完整回收（`INV-03`） |
| `internal/scrcpy` | scrcpy v5.0.1 帧协议、音视频、MP4 录制和实测统计。独立窗口要求校验专用服务端和本次回执，先排空视频再写控制通道。首帧超时最多重置一次采集，静止画面、输入和缩放均不触发电源操作。 |
| `internal/dex` | Samsung Native DeX 调度器（`server/dexhelper` 回环 + 30 秒宽限 `Reattach`）、真实应用名称与 96x96 PNG 图标缓存（`ListAppsWithIcons`）、`SelectRoute` 及 `EvaluateTruth` 校验（`INV-06`；Miracast 已隐藏）；`HandoffSpec` / `Release` 把桌面交给增强协同守护进程 |
| `internal/gui` | MyGo 保留式原生应用库、会话与伴侣宿主。`gui.json` 按手机保存收藏、最近启动与视图偏好，并记录当前选择。搜索支持名称与包名。设置、配对与诊断保留在主窗口。MyGo-UI 提供框架、标题按钮、过滤、滚动位置、配色、点击分流和挂载管理。MyGo-Helper 提供限量文件访问与原子写入。`Context.Post` 分发窗口更新，`Window.Update` 独立呈现 NV12。托盘与主窗口共享设备选择，通知快照和剪贴板历史仅存内存。 |
| `locales` | 英文（`en`）与简体中文（`zh-Hans`）ARB 词条目录及生成访问器 |
| `server/dexhelper` | UID 2000 Java 辅助器负责原生三星 DeX 回环、图标、有限返回和增强协同守护进程。协议 3 兼容旧版非应用会话，独立应用必须通过隔离校验。守护器只监测任务，不重新启动任务或改变屏幕电源。 |
| `server/appdisplay` | 仅供独立应用使用的 scrcpy 扩展。管理 Android 虚拟设备、显示、拓扑检查和单次启动限制。 |
| `tools/fetchdeps` | 校验 scrcpy v5.0.1 二进制、源码归档及 protoc 36.2 的 SHA-256。 |
| `tools/builddex` | 使用 Android 工具链构建 `androfuse-dex-helper.jar` 和 `androfuse-app-server.jar`。 |
| `tools/buildapk` | 构建 `arm64-v8a` Android Companion APK：在 Windows 上补充 `gradlew.bat`（将 MyGo 的 `ORG_GRADLE_PROJECT_*` 属性转为 `-P` 参数）、优先使用 JDK 17，缺少 `lib/arm64-v8a/*.so` 时报错，并校验 `zipalign -c -P 16 4` |
| `tools/sign` | Ed25519 发布密钥生成与辅助包签名命令行工具（`ANDROFUSE_SIGNING_KEY`，与 Kyokai 同格式） |
| `tools/checkpe` | 校验所有 `.exe` 与 `.dll` 是否为目标原生 PE 机器码（`0xAA64` / `0x8664`，`INV-10`），并校验 `androfuse.exe` 使用 Windows GUI 子系统 |
| `tools/icon` | 从 `resources/icon.svg` 渲染桌面、UI、托盘与 Android 自适应图标 PNG |
| `tools/checkdocs` | 校验 `doc/en-us/` 与 `doc/zh-cn/` 的 1:1 结构镜像一致性 |
| `tools/displayprobe` | 通过 ADB 单次只读采集逻辑显示、物理面板状态、电源组、窗口及输入焦点和虚拟设备关联，不执行控制操作或保存原始转储。 |
| `core/androfuse-core` | Rust 2024 `cdylib`/`rlib` 核心库：C ABI v6、主机自检、内置 EasyTier 组网（`mesh.rs`，经上游 `easytier-ffi`）、`scrcpy v5.0.1` 协议、Media Foundation DXVA NV12 解码（`mf_video.rs`）、WASAPI 音频播放与麦克风采集（`wasapi_audio.rs`）及已隐藏的 Miracast 协议模块（`miracast.rs`） |

## 传输与恢复

`UnifiedDevice` 按 `ro.serialno` 的哈希合并 USB 和无线传输（`INV-02`）。桌面可在 30 秒宽限期内重新连接已暂存的 DeX 回环会话。独立应用重连需取得新的显示回执。窗口丢弃旧会话排队的画面并忽略迟到的回调。如果串流在解码达到指定帧数前结束，`Session.WaitDecoded` 返回错误。

可选伴侣报告 `_adb-tls-connect._tcp` 的动态端口变化，可通过认证 TLS 转发已附着的 UID 2000 守护进程的视频、控制与音频流。传输可经由可达的局域网、用户 VPN 或内置用户态 EasyTier 网络。硬件已测路径见[平台记录](platform-notes.md)。

## FFI 边界

Windows 每个解码器使用独立锁。查找句柄时只在复制 `Arc` 时短暂持有注册表锁，Media Foundation 送帧和 NV12 读取期间不会以该锁阻塞其他窗口的创建或释放。关闭时立即移除句柄，已开始的调用在返回前保留对应实例。线协议和 C ABI 不变。

`androfuse-core` 导出带版本校验的 C ABI（`androfuse_abi_version() -> u32`，当前为 `6`）：

| 导出函数 | 作用 |
|---|---|
| `androfuse_abi_version() -> u32` | 返回 ABI 版本号（`6`）；Go 侧不匹配则拒绝加载 |
| `androfuse_start(json, len, *out, *out_len) -> i32` | 以 `{version, state_dir, profile?}` 初始化核心库 |
| `androfuse_call(json, len, *out, *out_len) -> i32` | 分发 `{method, params}` 请求（`status`、`diagnostics.self_check`、`miracast.test_sink`、`mesh.start`、`mesh.stop`、`mesh.status`） |
| `androfuse_free(ptr, len)` | 释放 `androfuse_start` / `androfuse_call` 分配的响应缓冲区 |
| `androfuse_stop()` | 停止核心库、销毁活跃解码器、音频播放器、麦克风采集器与 Miracast 会话并清理内存状态 |
| `androfuse_decoder_open(codec_id, w, h, *out_handle) -> i32` | 打开 Media Foundation H.264/HEVC 解码器（优先 `MF_SA_D3D11_AWARE` 硬解） |
| `androfuse_decoder_push(handle, data, len, pts_us, flags) -> i32` | 送入 Annex-B 帧单元（`flags` 第 0 位为不连续标记，第 1 位触发立即 drain） |
| `androfuse_decoder_pull_nv12(handle, dst, dst_cap, *out_meta) -> i32` | 将解码后 NV12 平面写入调用方环形缓冲区（`0` 成功、`1` 需扩容、`2` 需更多输入） |
| `androfuse_decoder_close(handle)` | 关闭解码器句柄并释放 Media Foundation / D3D11 资源 |
| `androfuse_miracast_start(rtsp_port, *out_handle) -> i32` | 运行期已隐藏禁用（依赖未公开 `WlanNotifyVsIeProviderInt` 接口） |
| `androfuse_miracast_poll_nv12(handle, dst, dst_cap, *out_meta, *out_state) -> i32` | 拉取解码后 Miracast NV12 平面（已隐藏禁用） |
| `androfuse_miracast_input(handle, action, x_norm, y_norm) -> i32` | 发送 UIBC `GENERIC` 指针控制包（已隐藏禁用） |
| `androfuse_miracast_stop(handle)` | 关闭已打开的 Miracast 句柄（已隐藏禁用） |
| `androfuse_audio_open(sample_rate, channels, *out_handle) -> i32` | 打开共享模式 WASAPI PCM 播放流（`48000 Hz` 双声道 s16le） |
| `androfuse_audio_push_pcm(handle, data, len) -> i32` | 将交错 s16le PCM 音频帧写入有界 WASAPI 环形缓冲区 |
| `androfuse_audio_close(handle)` | 关闭 WASAPI 音频播放器句柄并回收渲染线程 |
| `androfuse_mic_open(sample_rate, channels, *out_handle) -> i32` | 打开共享模式 WASAPI 麦克风 PCM 采集流（`48000 Hz` 单/双声道 s16le） |
| `androfuse_mic_read_pcm(handle, dst, dst_cap, *out_len) -> i32` | 从 WASAPI 采集缓冲区复制捕获的 s16le PCM 字节至 `dst` 并写入 `*out_len` |
| `androfuse_mic_close(handle)` | 关闭 WASAPI 麦克风采集句柄并回收采集线程 |

在 Windows 上，`internal/core` 使用 `LoadLibraryEx(LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32)` 按绝对路径加载 `androfuse_core.dll`。响应槽位通过堆上 `sync.Pool` 分配，防止 Go 协程栈迁移导致指针失效。

## 状态目录

| 路径 | 用途 |
|---|---|
| `%APPDATA%\AndroFuse\`（`AndroFuse-<profile>`） | 用户级界面偏好（`gui.json`）、已记住的设备（`devices.json`，伴侣令牌经 DPAPI 密封）与运行日志（`logs/`） |
| `%LOCALAPPDATA%\AndroFuse\` | 设备配置、DPAPI 加密凭据与虚拟显示租约账本（`leases.json`） |
| `%LOCALAPPDATA%\AndroFuse\vm\` | 按需下载的可选内建 Android 虚拟机（`sdk/` 与 `avd/`），支持通过虚拟机管理器一键清理 |
