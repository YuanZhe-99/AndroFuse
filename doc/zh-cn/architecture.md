# 系统架构

AndroFuse 由原生 GPU 渲染的 Windows 桌面应用、同用户无头引擎进程、按需推送的免 Root UID 2000 Java 设备辅助器，以及同仓构建的可选 Android 伴侣（Companion）应用组成。Windows（`x64` 与原生 `ARM64`）和 Android（`arm64-v8a`）两端共用同一个零 cgo 动态加载的 Rust 核心库（`core/androfuse-core`）。

## 进程模型

| 进程 | 二进制 / 产物 | 运行身份 | 职责 |
|---|---|---|---|
| **桌面图形界面** | `androfuse.exe`（MyGo） | 当前 Windows 登录用户（从不提权） | 保留式原生应用库启动器、手机管理、协同共享工作区（文件、通知、剪贴板）、设置面板、Windows 系统托盘快捷面板，以及承载独立应用窗口、Samsung DeX、手机镜像和摄像头画面的 Direct3D 11 `mygo.Window` 实例。 |
| **无头引擎** | `androfuse-svc.exe` | 当前 Windows 登录用户 | 本机与 ADB/DeX 能力探测（`check`、`probe`）、虚拟显示租约账本崩溃回收（`leases.json`）、内建无头 Android 虚拟机托管，以及同用户 `AF_UNIX` NDJSON 本地 API 服务（`run`）。 |
| **设备端辅助器** | `androfuse-dex-helper.jar`、`androfuse-app-server.jar`、`scrcpy-server-v5.0.1` | Android `shell`（`UID 2000`，免 Root） | 一次性与常驻 UID 2000 `app_process` 服务，负责三星原生 DeX 回环激活、本地化应用图标提取、隔离虚拟显示创建与拓扑校验、有限返回任务守护，以及向伴侣应用提供本地 Binder 画面流。 |
| **Android 伴侣** | `AndroFuse`（`.apk`，可选） | 普通 Android 应用用户 | 可选的单进程 MyGo + Kotlin（`//mygo:native`）+ Rust 核心应用，提供 TLS 1.3 双向认证配对、息屏显示关联确认、增强协同画面桥接、跨网络连接、通知同步回复、剪贴板共享及私有文件收件箱 / SAF 只读共享文件夹。 |

## 包、Crate 与设备端辅助组件

| 包 / Crate | 职责 |
|---|---|
| `cmd/androfuse` | 统一 MyGo 原生 UI 入口（Windows 启用 `mygo_nowebview`）、单实例锁、`androfuse://` URL 协议处理与桌面快捷方式 `--open-app` 分发。 |
| `cmd/androfuse-svc` | 无头引擎命令行工具（`version`、`check [--json]`、`probe [--json]`、`run [--socket <path>]`）。 |
| `internal/version` | 全局唯一版本号常量（`Version`），由单测强制与 `mygo.json` 保持一致。 |
| `internal/core` | `androfuse_core` C ABI v6 的 `LoadLibraryEx` / `purego` 加载器、堆池化 FFI 输出槽位、零分配 `NV12Ring` 帧缓冲、`AudioPlayer` 与 `MicCapturer`。 |
| `internal/localapi` | 同用户 `AF_UNIX` NDJSON 本地进程通信服务（`SIO_AF_UNIX_GETPEERPID` + Windows SID 对端身份校验），提供统一设备清单、租约回收与 `vm.*` 控制。 |
| `internal/vm` | 按需下载的无头 Android 16 虚拟机配置与生命周期管理器（`%LOCALAPPDATA%\AndroFuse\vm`，ARM64 主机采用原生 `arm64-v8a`，x64 主机采用 `x86_64`）。 |
| `internal/companion` | 桌面端与 Android 共用的 TLS 1.3 NDJSON 认证协议：会话绑定的 6 位 SAS 配对码（`ExportKeyingMaterial` + 乱序三选一确认，支持本地套接字、经核验的组网助手/覆盖网含 Android 非 VPN `ServeBridgeConn` 及私有局域网）、160 位令牌、认证后 `AdvertisedEndpoints` 端点快照、`mesh.join`、经校验的无线调试隧道、`daemon.open` / `daemon.ctrl` / `daemon.file` 增强协同串流、支持断点续传的 256 KiB 分片收件箱传输（`file.slice`）、SAF 只读共享文件夹浏览、会话级通知与内联回复及显式剪贴板同步。 |
| `internal/androidhost` | Android 伴侣宿主服务、`companion.json` 持久化配置、Keystore 密封身份与组网凭据、操作系统动态端口绑定（`endpoints.ListenDynamicTCP`）、统一 4×4 `NodeID` 运行期热更新（`OnNodeIDConverged`）、事件驱动 `bridge.Manager` 集成（`BackgroundPassiveInbound` / `BackgroundSuspend`、仅活跃传输期持有的 `"androfuse-stream"` 租约、模式 B `ListenInbound` 入站转发与 `arbitrator` 重复组网去重）、严格前台启用的通道三局域网 mDNS 广播（`_mygo._tcp.local.`）、sysfs 电池与温度探针、分级权限开关、`AndroFuseStandbyService` 待机协调、NSD `_adb-tls-*` 端口发现、本地 Binder 息屏窗口授权交接与三标签移动界面（主页、权限、安全）。 |
| `internal/androidbridge` | 跨平台安全的 Go ↔ Kotlin 桥接层（`Power.kt`、`Daemon.kt`、`Sharing.kt`、`FolderPicker.kt`、`CompanionServices.kt`、`MyGoCertAllowlist.kt`、`MyGoIdentityProvider.kt`、`MyGoBridgeClient.kt`、`MyGoNetworkSnapshot.kt`）：统一 `NodeID` 共识提供者（`${applicationId}.mygo.netid`，含 10 分钟冷却缓存）、连接 EasyTier MyGo 的 Binder `Os.socketpair` 桥接（含 `attachLifecycle` 前后台回调、`wake()` 与空闲 `close()`）、`ConnectivityManager` 链路快照、后台待机前台服务、电池优化状态检测、传输期活动租约、NsdManager 服务发现、`AndroFuseDaemonProvider` UID 2000/0 Binder 接收与 `Os.socketpair` `ParcelFileDescriptor` 零拷贝接管（`net.FileConn`）、`NotificationListenerService` + `RemoteInput`、`ClipboardManager` 及 SAF 目录选择器。 |
| `internal/androidcore` | 打包并加载 `libandrofuse_core.so`（由 `scripts/build-android-core.sh` 构建）、声明 EasyTier MyGo 发现所需的 Android `<queries>` 清单及提供 Android Keystore AES-GCM 密封（`Vault`）的 MyGo Kotlin 原生模块。 |
| `internal/avbridge` | 手机摄像头本地回环令牌鉴权 MJPEG HTTP 服务（`127.0.0.1`）、Windows `MFCreateVirtualCamera` 能力探测及 TLS 1.3 加密 PC→Android 麦克风/画面上行桥接。 |
| `internal/mcp` | 默认关闭的本机回环（`127.0.0.1`）HTTP JSON-RPC 2.0 MCP 服务，具备 30 分钟短期令牌、分工具白名单、界面交互审批钩子、紧急停止与脱敏审计日志。 |
| `internal/mesh` | 统一 4×4 `NodeID` 工具、EasyTier MyGo 应用组网助手（`mygo-netbridge/v1`）状态快照与加固后的手机服务匹配（`Phones`、`ResolvePhoneByNodeID`）、面向用户态/非 VPN 覆盖网协同的 `BridgeForwarder` 本地回环转发器（基于 `bridge.OpenSOCKS5`）、代理纯净 `netaddr` 地址检测与净化，以及内置 EasyTier v2.7.2 用户态引擎客户端（`no_tun`、最多 8 个命名实例、编码动态端口的 `af-<16hex>-<4hexport>` 及兼容旧版的 32 字节 UTF-8 安全 `AF-<p|c>-<id> <name>` 节点名）。 |
| `internal/bundlesig` | Ed25519 辅助程序包清单（`bundle.json` + `bundle.sig`）签名与校验器。 |
| `internal/adb` | 参数数组式 ADB 客户端：`%LOCALAPPDATA%\AndroFuse\platform-tools-staged` 内容哈希副本运行（防止应用更新时锁死安装目录）、按需 HTTPS 下载 `platform-tools`、分设备 `ForwardReuse` 转发复用、USB + TLS Wi-Fi 硬件序列号去重合并（`MergeDevices`）、mDNS TLS 发现与配对、`ProbeADB` 握手识别以及序列号/IP 脱敏。 |
| `internal/sysproc` | Windows `CREATE_NO_WINDOW` 子进程属性辅助包（`HideConsole`），确保拉起 `adb`、`emulator` 或 `sdkmanager` 时绝不弹出控制台黑框。 |
| `internal/atomicfile` | 每次更新在目标目录使用单独的临时文件，写入失败时保留旧文件。 |
| `internal/lease` | 原子写入的 `leases.json` 崩溃恢复租约账本，按设备哈希追踪活跃的主屏镜像、虚拟显示与三星原生 DeX 会话。 |
| `internal/scrcpy` | `scrcpy-server v5.0.1` 线协议帧解析、音视频会话管理、`androfuse-app-server.jar` `AFAPP2` 显示回执校验、按窗口隔离的键鼠/触控/缩放注入、分片 `MP4Recorder` 录屏、脱敏离线回放样本以及实测帧率与解码耗时统计。 |
| `internal/dex` | Samsung Native DeX 调度器（`server/dexhelper` 脱离会话回环启动、30 秒宽限期 `Reattach` 续接及向增强协同移交的 `HandoffSpec`）、本地化应用信息与 `96x96` PNG 图标缓存（`ListAppsWithIcons`）、`AppGuard` 有限返回监督、`SelectRoute` 路由选择与 `EvaluateTruth` 真伪校验。 |
| `internal/gui` | 保留式原生 MyGo 桌面应用库启动器、托盘快捷面板、多窗格工作区（停靠、分屏、弹出独立窗口）、协同页面（文件、通知、剪贴板）、三标签添加手机向导、设置面板、Windows `.lnk` 应用快捷方式生成器以及 `SessionWindow` Direct3D 11 NV12 视频呈现。 |
| `locales` | 英语（`en`）、简体中文（`zh-Hans`）、繁体中文（`zh-Hant`）和日语（`ja`）ARB 本地化词条目录及自动生成的访问代码（`catalog_gen.go`）。 |
| `server/dexhelper` | 洁净室实现的 Java UID 2000 `app_process` 辅助器（`probe`、`apps`、`serve`、`attach`、`recover`、`appguard`、`daemon` 协议 5），驱动 `SemWifiDisplayConfig` 回环、防崩溃的资源优先图标渲染、有限返回任务栈检测与零空闲唤醒的增强协同 Binder 守护进程。 |
| `server/appdisplay` | 专用于独立应用窗口的 `scrcpy` 显示与音频扩展，负责 `VirtualDeviceManager` 本地关联注册、隔离 `DisplayGroup` 拓扑校验、亮屏解锁交互窗口回退检查、单次启动包门控，以及按 UID 隔离应用声音的 `AudioPolicy`（`RULE_MATCH_UID`）。 |
| `tools/fetchdeps` | 下载并以固定 SHA-256 校验 `scrcpy-server-v5.0.1`、`scrcpy-source-v5.0.1.zip` 与构建期 `protoc` 37.1 至 `.dev/cache/`；`-check-upstream` 检查是否有更新的 EasyTier 正式版。 |
| `tools/builddex` | 将 `server/dexhelper` 编译打包为 `build/androfuse-dex-helper.jar`，并基于经校验的 `scrcpy` v5.0.1 源码包与 `server/appdisplay` 构建 `build/androfuse-app-server.jar`。 |
| `tools/buildapk` | 构建 `arm64-v8a` Android 伴侣 APK：自动定位 JDK 17、在 Windows 上转发 `gradlew.bat` 属性、校验原生 `.so` 库存在性并执行 16 KB 页对齐 `zipalign` 检查。 |
| `tools/sign` | Ed25519 发布密钥生成与辅助程序包清单签名命令行工具（`ANDROFUSE_SIGNING_KEY`）。 |
| `tools/checkpe` | 校验所有交付 `.exe` 与 `.dll` 是否匹配目标原生 PE 机器码（`0xAA64` 或 `0x8664`），并验证 `androfuse.exe` 使用 Windows GUI 子系统。 |
| `tools/icon` | 将 `resources/icon.svg` 渲染为 Windows `.ico`、界面图标、系统托盘图标与 Android 自适应图标 PNG 资产。 |
| `tools/checkdocs` | 校验 `doc/en-us/` 与 `doc/zh-cn/` 的 1:1 结构一致性（文件列表、标题数、表格行数与围栏代码块）。 |
| `tools/displayprobe` | 只读的一次性 ADB 诊断工具，汇总逻辑显示、物理面板电源状态、电源组、窗口与输入焦点、虚拟设备归属及活跃唤醒锁快照。 |
| `core/androfuse-core` | Rust 2024 `cdylib`/`rlib` 核心库：C ABI v6、原生主机自检、内嵌 EasyTier v2.7.2 用户态组网（`mesh.rs`）、`scrcpy v5.0.1` 帧解析、独立加锁的 Media Foundation DXVA NV12 解码器（`mf_video.rs`）、共享模式 WASAPI 播放与麦克风采集（`wasapi_audio.rs`）及已禁用的参考 Miracast 编解码模块（`miracast.rs`）。 |

## 桌面界面、应用库与伴侣生命周期

Android 伴侣在助手实时通告 `android.trusted_wifi` 且 EasyTier `PublicNetID` 匹配时暂停该网络的独立组网。冷启动恢复已保存网络时，最多等待三秒以获取助手首次状态。手动加入无需等待，已有会话可正常结束。暂停不代表已委托组网、入站可用或已验证对端身份。没有匹配网络、禁用助手或助手断开后恢复原有仲裁。

Android 伴侣可独立于窗口启动。系统重建前台服务时，通过 MyGo 的进程级无界面入口启动，等待 Go 绑定监听器期间仅显示启动提示。自动恢复要求已配对电脑或保存网络，且用户没有手动停止。后台恢复还要求启用待机。绑定失败或启动超时会移除启动提示。Activity 仅上报可见性，由后台任务处理最新状态，界面渲染只读取缓存的身份和地址，避免同步调用原生插件。

伴侣在三个平级页面之外挂载一个底部导航栏。导航高亮和整页内容共用同一选择状态，宽屏下两栏同时切换。滚动区域止于导航栏上方，键盘弹出时导航栏隐藏并让出空间。切换标签不会增加 Android 返回栈的层级。每个页面在不同布局下分别保留滚动位置。每个页面都能处理待确认的配对请求。

主页和待机通知共用当前监听器与配对记录对应的连接状态。认证成功后，会话持续到传输连接关闭。短连接成功完成 `status.get` 后，状态可保留到桌面可见时的一分钟检查间隔结束，再留十秒余量。记录仅保存在内存中，到期自动失效，无需心跳、写盘或申请传输锁。仅配对不会显示已连接。忘记电脑或重新配对会移除对应状态，停止监听会清除所有会话。Android 按当前状态恢复被清除的待机通知，恢复过程不会启动服务，也不会显示电脑名称。

- **保留式原生外壳与托盘快捷面板**：桌面端与 Android 伴侣视图将各滚动容器单次挂载在响应式内容块之外，由窗口级 `reactive.ScrollRegistry` 持久保留滚动偏移，并在后台网络、伴侣健康检查、虚拟机与守护进程轮询无可见变化时跳过无效重绘，确保定时刷新绝不把页面弹回顶部或打断表单输入。后台状态变更经 `Context.Post` 投递，解码后的 NV12 视频帧通过 `Window.Update` 独立上屏。在 Windows 上，单击系统托盘图标会在图标所在显示器的工作区内弹出或收起原生快捷面板（关闭时自动解绑信号订阅），双击恢复主窗口，右键打开原生菜单。主窗口与快捷面板实时共享当前选中的手机、收藏列表（`gui.json`）、最近打开的应用和已开启的窗口。
- **语言和输入焦点**。每次安装独立在 `gui.json` 中记录用户选择的语言标签，空标签表示跟随系统。桌面窗口标题及托盘随实际语言更新。伴侣更新通知渠道和已有通知时无需重新启动待机服务。系统组件名称由 Android 资源决定。键盘输入发往当前获得焦点的画面，切换焦点或按 `Ctrl+Alt+Esc` 即可释放输入。 桌面主窗口以隐藏状态创建，先保存引用并注册生命周期回调，再按启动方式显示。这样查询可见性触发首帧绘制时，三键已经绑定正确窗口。
- **自适应横竖屏的独立会话窗口**：独立应用窗口、手机镜像与摄像头窗口在收到非客户端触发的画面方向/尺寸变更（`client_resized=false`）时，会自动在所属显示器工作区内居中调整窗口内容区比例以匹配新画面，同时取消待发的旧方向缩放定时器并抑制自动缩放回环；桌面模式（DeX / Android 桌面模式）与用户手动拖拽调整的尺寸则始终保留用户控制权。
- **桌面快捷方式与并发启动合并**：Windows `.lnk` 桌面快捷方式保存绑定单台已记住手机与单个应用包名的 32 位十六进制本地摘要（`--open-app=<id>`），若 30 秒内无匹配的在线应用清单则自动过期，且绝不覆盖桌面已有同名快捷方式。针对同一手机同一应用的重复启动请求会合并复用正在建立的会话，不同应用与不同手机之间互不阻塞。
- **息屏权限注册与应用显示策略**：在符合条件的 Android 14+ 手机上确认伴侣配对码时，手机端在完成 TLS 配对的同时经本地 Binder 向 UID 2000 守护进程一并授权 `VirtualDeviceManager` 应用串流关联（若守护进程在配对后才连接也会在内存有效期内自动完成交接；任何网络请求均无法凭空发起窗口授权）。持有有效关联回执的手机使用独立显示组（`DisplayGroup > 0`）开启息屏隔离窗口；无关联回执的手机在亮屏且解锁状态下开启普通虚拟应用显示，手机锁屏或休眠时自动关闭该显示，且桌面端绝不会擅自拉起主屏镜像。
- **临时共享与权限撤销**。手动开启通知同步后，复用经过认证的请求连接，合并推送通知变化。旧版手机在检查状态时一并刷新通知快照。已读标记保留在本地，内联回复内容不会写入日志。剪贴板历史最多在内存中保留 10 条显式共享的文本。只读共享文件夹采用独立于 16 MiB 断点续传收件箱的临时 SAF 句柄。桌面端获知权限撤销时，中止对应请求并清空内存数据。忘记手机会取消订阅和传输并丢弃快照。撤销操作只恢复设备记录与应用库偏好。

## 传输路由与故障恢复

精确的对端地址或覆盖网专用域名可用于识别助手路径。仅与虚拟接口处在同一网段不足以证明归属。重连时先在每张网络上各试一个候选，再尝试其他别名。手填地址匹配时保留其原有网络范围和优先级。码流参数由实际通过认证的路径决定。路由或权限回执仅在对应的加入或共享请求仍有效时更新桌面状态。

手机可以区分连续切换的两张 Wi-Fi 网络，按顺序过滤重复及迟到的默认网络回调。停止或挂起请求优先于排队中的重新绑定操作。

`UnifiedDevice` 按硬件身份合并 USB、加密 Wi-Fi ADB 和伴侣路径。跨网络配对可先创建临时记录，合并前须核对各身份别名与固定证书。设备选择依次优先使用 USB、加密 Wi-Fi ADB、伴侣。

桌面 GUI 负责设备发现、订阅组网助手状态、管理内置 EasyTier 实例和检查伴侣健康状态。桌面主动连接伴侣，`desktopServiceReg` 返回 nil，并发送空端点快照。本地转发和组网传输端口另有用途。主窗口关闭到托盘后，GUI 仍在运行。可见窗口、会话、已配对手机的自动重连与通知同步，以及需要仲裁的已加入网络共同决定是否订阅组网助手。

桌面为每个配对单独安排下一次检查。活动会话和旧版通知同步的间隔为 15 秒，窗口可见且空闲时为 1 分钟，无人操作时的自动重连为 10 分钟。隐藏、最小化或锁定最后一个可见窗口会推迟探测。网络恢复、有效路径变化或用户操作可提前触发检查。后台检查每轮对同一网络内的相同目标只尝试一次，失败后采用带抖动的指数退避，最长 15 分钟，成功后重置。已验证的独立连接可复用于可选的无线调试关闭操作，仍会检查权限和会话状态。只有活动媒体连接使用快速保活。

需要实时设备列表时，桌面通过本地 ADB 服务的 `host:track-devices` 接收设备增减事件。自定义或不支持订阅的服务回退到带退避的命令行查询。重连时合并 mDNS 和保存地址中的重复目标。设备列表没有变化时，避免重复扫描设备、虚拟机、应用和 DeX。内置网络的状态与路由通过一次核心调用取得。更新检查等待下一次到期或相关状态变化。

- **发现与健康检查**。组网助手、内置网络和局域网 mDNS 提供候选路径。开启自动重连后，已记住的手机即使只剩发现路径或过滤后的缓存端点，也可接受探测。同一配对的重复检查会合并。路径变化可替换旧探测，仅 RTT 变化不会触发新的拓扑检查。迟到的失败不会覆盖更新的健康状态。即使设备数量不变，服务、角色或地址变化也可刷新界面。
- **桌面生命周期**。会话窗口共享组网助手活动租约。通过托盘关闭全部会话后，设备发现和已加入的网络继续运行。用户每次加入或退出都会更新对应网络的代次，防止迟到的仲裁结果恢复已取消的加入操作。退出应用或替换程序文件时，先取消并等待网络任务结束，再关闭会话与隧道、停止助手并释放核心资源。设置和托盘均显示网络接管状态。汇总时每个已连接的共享网络只计一次，跳过已加入且由该网络接管的配置。
- **手机生命周期**。服务注册、内置组网手机主机名和前台局域网通告都取用运行中的 TLS 监听端口。保存的端口仅供下次优先尝试绑定。助手接管要求网络身份匹配、服务已注册，且具备系统入站路由或受支持且正常的虚拟监听。仅尝试旧版入站接口不足以证明可接管。切网时手机重新评估当前状态，并忽略已停止监听的回调。

配对过程本身绝不改动用户的无线调试开关状态。仅当用户在桌面端主动开启默认关闭的**增强 Wi-Fi 安全性**设置时，桌面端才会在确认存在独立于 ADB 转发的已认证局域网或跨网络伴侣路由、已连接协议 5 守护进程且当前无活跃无线会话/配对/传输的前提下，请求手机关闭无线调试；关闭该设置绝不会反向开启手机调试功能。

传输链路中断时，Samsung Native DeX 会话可在 30 秒宽限期内重新附着到脱离 ADB 会话存活的 `dexhelper serve` 回环实例（或在拔掉 USB 线后平滑移交至伴侣增强协同）。独立应用窗口在重连时必须重新校验新的 `AFAPP2` 会话代际回执，并立即丢弃旧会话残留的缓冲帧与延迟回调。

## FFI

`androfuse-core` 导出带版本号的 C ABI（`androfuse_abi_version() -> u32`，当前版本为 `6`）。解码器句柄通过仅在克隆 `Arc` 期间短暂持有的注册表锁指向各自独立加锁的解码器实例，因此打开、送帧或关闭任意一个窗口均不会阻塞其他并发窗口的视频解码：

| 导出符号 | 功能说明 |
|---|---|
| `androfuse_abi_version() -> u32` | 返回当前 ABI 版本号（`6`）；Go 端检测到版本不匹配时拒绝加载 |
| `androfuse_start(json, len, *out, *out_len) -> i32` | 使用 `{version, state_dir, profile?}` 初始化核心库 |
| `androfuse_call(json, len, *out, *out_len) -> i32` | 分发 `{method, params}` 控制调用（`status`、`diagnostics.self_check`、`miracast.test_sink`、`mesh.start`、`mesh.stop`、`mesh.status`） |
| `androfuse_free(ptr, len)` | 释放由 `androfuse_start` / `androfuse_call` 分配的响应缓冲区 |
| `androfuse_stop()` | 停止核心库，销毁活跃的解码器、音频播放器、麦克风采集器与组网实例并清空内存状态 |
| `androfuse_decoder_open(codec_id, w, h, *out_handle) -> i32` | 打开优先启用 `MF_SA_D3D11_AWARE` 硬件加速的 Media Foundation H.264/HEVC 解码器 |
| `androfuse_decoder_push(handle, data, len, pts_us, flags) -> i32` | 提交一个 Annex-B 访问单元（`flags` 第 0 位：流不连续，第 1 位：排空缓冲区） |
| `androfuse_decoder_pull_nv12(handle, dst, dst_cap, *out_meta) -> i32` | 将解码后的平面 NV12 帧拷入调用方环形缓冲区（`0` 成功，`1` 需扩容缓冲区，`2` 需继续送入数据） |
| `androfuse_decoder_close(handle)` | 立即移除解码器句柄，并在当前进行中的调用返回后释放 Media Foundation / D3D11 资源 |
| `androfuse_miracast_start(rtsp_port, *out_handle) -> i32` | 运行期已禁用（依赖未公开的 `WlanNotifyVsIeProviderInt` Windows 接口） |
| `androfuse_miracast_poll_nv12(handle, dst, dst_cap, *out_meta, *out_state) -> i32` | 运行期已禁用 |
| `androfuse_miracast_input(handle, action, x_norm, y_norm) -> i32` | 运行期已禁用 |
| `androfuse_miracast_stop(handle)` | 若句柄存在则清理（运行期已禁用） |
| `androfuse_audio_open(sample_rate, channels, *out_handle) -> i32` | 打开共享模式 WASAPI PCM 音频播放器（`48000 Hz`，立体声 `s16le`） |
| `androfuse_audio_push_pcm(handle, data, len) -> i32` | 将交错排列的 `s16le` PCM 音频帧推入有界 WASAPI 环形缓冲区 |
| `androfuse_audio_close(handle)` | 关闭 WASAPI 音频播放器并回收渲染线程 |
| `androfuse_mic_open(sample_rate, channels, *out_handle) -> i32` | 打开共享模式 WASAPI 麦克风 PCM 采集流（`48000 Hz`，单声道/立体声 `s16le`） |
| `androfuse_mic_read_pcm(handle, dst, dst_cap, *out_len) -> i32` | 将已采集的 `s16le` PCM 字节拷入调用方缓冲区 `dst` 并将字节数写入 `*out_len` |
| `androfuse_mic_close(handle)` | 关闭 WASAPI 麦克风采集句柄并回收采集线程 |

在 Windows 上，`internal/core` 使用绝对路径配合 `LoadLibraryEx(LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32)` 安全加载 `androfuse_core.dll`。C 调用的输出指针槽位统一存放在堆内存 `sync.Pool` 中，确保 Go 协程栈扩容绝不会导致跨 FFI 指针失效。

## 状态目录

| 路径 | 存放内容 |
|---|---|
| `%APPDATA%\AndroFuse\`（`AndroFuse-<profile>`） | 当前用户的界面偏好（`gui.json`）、记住的手机列表（`devices.json`，伴侣令牌与组网密钥经 Windows DPAPI 加密密封）、`96x96` 应用图标缓存（`icon-cache/`）及脱敏日志（`logs/`） |
| `%LOCALAPPDATA%\AndroFuse\` | 内容哈希隔离的 `platform-tools` 运行副本（`platform-tools-staged/`）与虚拟显示原子租约账本（`leases.json`） |
| `%LOCALAPPDATA%\AndroFuse\vm\` | 可选按需下载的无头 Android 16 虚拟机（`sdk/` 与 `avd/`），可通过设置面板或 VM 管理器完整清理 |

## 全局工程不变量

- **`INV-01` — 三模式并存零人为互斥**：只要手机硬件编码器余量允许，Samsung DeX、手机镜像与独立应用窗口可同时运行；达到编码通道上限时给出明确提示，避免静默黑屏。
- **`INV-02` — 单设备多传输集中仲裁**：同一台物理手机的 USB ADB、加密 Wi-Fi ADB 与伴侣通道共享统一的硬件身份、复用的 `adb forward` 转发项与会话注册表。
- **`INV-03` — 崩溃安全的虚拟显示租约账本**：每次创建虚拟显示、原生 DeX 回环或端口转发前均先持久化记录到 `leases.json`，并在正常关闭、断线或进程重启恢复时自动清理残留。
- **`INV-04` — 零分配原生 GPU 视频路径**：视频经 Media Foundation / DXVA 解码后直接写入可复用 NV12 缓冲区并交由 Direct3D 11 `ui.Bitmap.UpdateYUV` 渲染，全程零 WebView/JS 转发、热路径零每帧堆分配。
- **`INV-05` — 诚实的实时性能遥测**：目标分辨率与帧率上限绝不伪装成承诺值；标题栏始终展示实际协商分辨率、实测帧率（静止画面无新帧时真实归零）及软/硬件解码状态。
- **`INV-06` — 严格区分真伪 DeX**：绝不将普通虚拟显示冒充为完整 Samsung DeX；`EvaluateTruth` 校验三星设备身份与 `SemWifiDisplayConfig` 桌面归属，非原生 DeX 路径一律明确标注为 **Android 桌面模式**。
- **`INV-07` — 加密无线优先与最小暴露面**：无线连接优先采用 TLS 无线调试与 TLS 1.3 伴侣通道；明文 `adb tcpip` 默认禁用；跨网络 EasyTier（`no_tun`）、本机助手（MCP）与**增强 Wi-Fi 安全性**均默认关闭、按需显式开启。
- **`INV-08` — 凭据本地密封与诊断脱敏**：配对令牌与网络密钥经 Windows DPAPI 或 Android Keystore 本地加密密封，绝不写入日志；导出的诊断日志默认脱敏设备序列号、非回环 IP 与密钥。
- **`INV-09` — 零 Root 与严守系统安全边界**：全程无需 Root，绝不绕过 `FLAG_SECURE`、DRM 或 Android 权限沙箱；伴侣各项协同能力在手机端独立授权、随时可关。
- **`INV-10` — 原生 ARM64 与 x64 对等交付**：Windows `arm64`（`0xAA64`）与 `amd64`（`0x8664`）安装包交付经 `tools/checkpe` 校验的纯原生 PE 二进制，并在运行期主动检测 WOW64 模拟转译。
- **`INV-11` — 基础模式零 APK 依赖**：有线 USB 与加密 Wi-Fi ADB 下的手机镜像、Samsung Native DeX、摄像头串流及亮屏解锁应用窗口无需安装伴侣 APK 即可完整工作。
- **`INV-12` — 窗口级输入焦点隔离**：键盘、鼠标指针与滚轮事件严格路由至当前激活窗口对应的 `display_id` / 会话，并提供 `Ctrl+Alt+Esc` 紧急释放组合键。
- **`INV-13` — 开源许可证与洁净室合规**：完整保留所有上游署名与许可证文本，严禁复制或重分发任何商业闭源软件的代码、字节码或资源。
