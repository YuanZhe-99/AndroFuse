# 线协议与核心引擎

AndroFuse 直接在 Rust（`core/androfuse-core`）、Go（`internal/adb`、`internal/scrcpy`、`internal/dex`、`internal/companion`、`internal/mcp`、`internal/avbridge`、`internal/lease`）以及洁净室实现的 Java UID 2000 辅助器（`server/dexhelper`、`server/appdisplay`）中实现了全部底层线协议，不调用外部 `scrcpy.exe` 可执行文件。

## 1. `scrcpy-server v5.0.1` 与隔离应用显示协议

`tools/fetchdeps` 下载并按固定 SHA-256 校验官方 `scrcpy-server-v5.0.1` JAR（`764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536`）以及 `v5.0.1` 源码归档包（`79cd9d6eaf874f41cbff081014ddc15a4e4a3e156c7b338dd199b3bcb701302d`）。未经修改的原版服务端用于手机主屏镜像、Samsung Native DeX 画面抓取与手机摄像头串流；`tools/builddex` 基于经校验的源码归档包与 `server/appdisplay` 编译专用于独立应用窗口的 `androfuse-app-server.jar`。直接通过 ADB 启动的会话会推送独立的临时副本（`androfuse-scrcpy-session.jar`，`cleanup=true` 退出自删），不会触碰常驻 UID 2000 守护进程锁定的服务端文件。

1. **音视频套接字握手**：
   - 首条套接字可选读取 1 字节 `0x00` 占位字节（`tunnel_forward=true`），随后读取 64 字节 NUL 填充的 UTF-8 设备名与 4 字节大端序视频 `codec_id`（`0x68323634` H.264、`0x68323635` H.265）。
   - 请求 `audio=true audio_codec=raw` 时，音频套接字读取 4 字节 `codec_id`（`0x00726177` 原始 48 kHz 立体声 `s16le` PCM）；若设备返回 `0x00000000`（已禁用）或 `0x00000001`（系统不支持）则平滑关闭音频通道。手机屏幕镜像与 Samsung DeX 采集全机音频；独立应用窗口（`androfuse-app-server.jar`）改用按应用隔离的 `AudioPolicy` 路由。
2. **12 字节媒体与会话包头格式**：
   - **会话控制包**（`byte[0] & 0x80 != 0`）：`client_resized = (byte[3] & 1) != 0`、`width = BE u32(4..8)`、`height = BE u32(8..12)`。`LaunchConfig.OnSession` 会在收到会话控制包时立即回调，使独立应用、手机镜像和摄像头窗口能够准确区分设备/应用主动横竖屏切换（`client_resized=false`）与客户端拖拽缩放（`client_resized=true`），及时取消过期的待发缩放请求、忽略旋转前的尾帧，并按新宽高比自适应调整窗口边界。
   - **媒体数据包**（`byte[0] & 0x80 == 0`）：`is_config`（第 62 位）、`is_keyframe`（第 61 位）、`pts_us`（低 61 位微秒时间戳）、`size = BE u32(8..12)`。编解码参数集（CSD）配置包会被缓存，自动拼接到后续关键帧前并同步传给 `MP4Recorder`。
3. **隔离显示与亮屏交互显示（`AFAPP2` 回执机制）**：
   - 独立应用窗口以 16 像素对齐的尺寸启动（默认 `640x1120/220`，调整窗口大小时按 `1.5x` 密度动态计算但不超过当前链路尺寸上限：中继链路上限 `960` px，慢速直连组网链路上限 `1080` px），固定开启 `flex_display=true`、`vd_system_decorations=false` 与 `power_on=false`。严禁同时传入 `display_id` 与 `new_display`，且必须在发送任何控制包前先启动视频读取协程。
   - **手机本地注册与隔离策略（`isolated`）**：在符合条件的 Android 14+ 手机上（已开启画面共享权限）确认与 TLS 会话绑定的伴侣配对码时，伴侣通过本地 Binder（`TX_WINDOW_ACCESS`）授权一次 `VirtualDeviceManager` 关联注册。注册要求主用户处于已解锁状态并具备系统 `shell` 关联管理权限，将新建的自托管应用串流关联 ID 与授权时间绑定为手机本地回执。息屏应用窗口必须收到本次启动子进程或已认证守护进程返回的 `AFAPP2|<16-hex-generation>|vdm|<display>|<group>|isolated|stream|ok` 回执，要求 `display` 与 `group` 均为正整数、归属于该虚拟设备，且与所有内置物理面板所在的显示组完全分离。隔离校验不通过时直接拒绝启动，绝不静默降级。
   - **亮屏解锁回退策略（`auto`）**：当不存在本地息屏授权回执时，`auto` 策略允许在手机处于亮屏且已解锁的前提下接受 `AFAPP2|<16-hex-generation>|basic|<display>|<group>|interactive|stream|ok` 回执（该显示可共享 `DisplayGroup 0`，不请求 `ALWAYS_UNLOCKED` 策略）。一旦手机锁屏或熄屏休眠，该虚拟显示即安全关闭。
   - **按应用隔离的音频路由（`AppDisplay.audioCapture`）**：`androfuse-app-server.jar` 不再打开全局 `REMOTE_SUBMIX`（否则会劫持整机媒体输出并切断手机扬声器或蓝牙耳机），而是在 `AppDisplay.ready()` 完成显示校验后，在 Android 13+（API 33+）上注册仅匹配目标应用用户 `0` UID 的动态回环 `AudioPolicy`（`MIX_ROLE_PLAYERS`、`RULE_MATCH_UID`、`ROUTE_FLAG_LOOP_BACK`）。仅该独立窗口对应应用的声音发往电脑，手机上其他正在播放的应用（如音乐播放器）保持原有扬声器或蓝牙输出，多开不同独立应用窗口时各自持有互不干扰的 UID 策略；关闭窗口或失去显示校验时立即调用 `unregisterAudioPolicyAsyncStatic` 注销策略。在 Android 11–12（或动态策略不可用）上，独立应用窗口直接返回 `0x00000000`（禁用音频），绝不回退到全局 `REMOTE_SUBMIX` 劫持整机声音。
   - 回执校验通过后，客户端仅发送一次不含强制停止 `+` 前缀的 `TYPE_START_APP` 包（交由 Android 系统自行复用已有任务栈）。画面静止、输入交互与动态缩放绝不触发显示上下电循环，初始采集至多执行一次编码重置。
4. **按窗口隔离的控制消息（`INV-12`）**：
   - 桌面交互按窗口精确路由：`TYPE_INJECT_KEYCODE`（`0`）、`TYPE_INJECT_TEXT`（`1`）、`TYPE_INJECT_TOUCH_EVENT`（`2`，`PointerIDMouse = -1` 用于桌面鼠标悬停/左右键点击，`PointerIDGenericFinger = -2` 用于触控模式）、`TYPE_INJECT_SCROLL_EVENT`（`3`，定点数 `i16`）、`TYPE_SET_CLIPBOARD`（`9`，配合设备→电脑剪贴板回调）、`TYPE_SET_DISPLAY_POWER`（`10`，仅限主屏幕）、`TYPE_ROTATE_DEVICE`（`11`）、`TYPE_UHID_*`（`12–14`）、`TYPE_START_APP`（`16`）与 `TYPE_RESIZE_DISPLAY`（`21`）。

## 2. 三星原生 DeX 回环、应用图标提取与 AppGuard

`tools/builddex` 将 `server/dexhelper` 编译为 `build/androfuse-dex-helper.jar`（`--min-api 30`，通过 `app_process` 在免 Root 的 UID 2000 `shell` 身份下运行）。一次性 ADB 辅助命令统一使用独立副本 `/data/local/tmp/androfuse-dex-tool.jar`：

- **`probe`**：初始化 `Looper` 与 `ActivityThread`（`com.android.shell`），反射检测 `SemWifiDisplayConfig$Builder` 与 `IDisplayManager.connectWifiDisplayWithConfig`，输出 `AFDEX1|PROBE|{json}`。
- **`apps [--no-icons] [--skip-icons <csv>] [--resume <package>]`**：查询主用户 `--user 0` 的 `ACTION_MAIN` / `CATEGORY_LAUNCHER` 应用列表，过滤 WebAPK 与哈希噪声包名，读取本地化标题与 `resizeMode`，渲染 `96x96` `ARGB_8888` PNG 图标（跳过 `--skip-icons` 中桌面已缓存的包名），依次输出 `AFDEX1|APP|{json}` 与 `AFDEX1|APPS_DONE|<count>`。提取图标时优先直接读取应用包内的静态图标资源，仅在失败时才回退调用 `PackageManager.loadIcon`，从而规避部分系统动态图标（如日历、时钟）在 `shell` UID 下引发原生层崩溃。每次绘制前先输出 `AFDEX1|ICON|<package>`，即使遇到崩溃也能保留已获取条目并通过 `--resume <package>` 自动续传（最多重试三次）。
- **`appguard <display_id> <package> [generation]`**：先核验虚拟显示归属（亮屏窗口同时核验含代际标识的显示名称；显示组拓扑未知时直接拒绝），随后通过读取 `IActivityTaskManager.getAllRootTaskInfosOnDisplay` 及窗口预测性返回回调、输入法与浮层状态实现**有限返回（Bounded Back）**，在根页面自动拦截返回键以免退成黑屏。`AppGuard` 绝不申请屏幕唤醒锁、绝不改动手机屏幕电源状态、也不强行搬移或重启任务；应用子进程退出或拓扑失效时自动释放虚拟显示及关联的虚拟设备。
- **`serve <token> <w> <h> <dpi> <grace_sec>`**：唤醒屏幕（`KEYCODE_WAKEUP`），获取 `/data/local/tmp/androfuse-dex.lock` 互斥锁，调用 `disconnectWifiDisplay()`，绑定本地回环 UDP 排空端口及回环 TCP 控制监听端口（`127.0.0.1:<ctrlPort>`，随 `AFDEX1|<token>|READY|<id>|<w>|<h>|<dpi>|<type>|<flags>|<pid>|<ctrlPort>` 上报），调用 `connectWifiDisplayWithConfig`（`127.0.0.1:7236`、`"AndroFuseDeX"`、`mode=2`），驱动 Wi-Fi Display RTSP `OPTIONS` → `GET_PARAMETER` → `SET_PARAMETER` → `SETUP` → `PLAY` 状态机，执行**初始 DPI ≥ 160 引导规则**（`wm size` + `wm density`），支持运行期 `RESIZE <w> <h> <dpi>`，在传输意外断开时进入 `grace_sec` 宽限保留期（`AFDEX1|<token>|GRACE|<grace_sec>`），并在收到 `STOP` 或宽限期届满时干净销毁。桌面端以脱离会话方式（`setsid -w nohup`，兼容不支持 `-w` 的 toybox 环境）启动 `serve`，防止 `adbd` 在拔线断连时连带杀死整个 shell 进程组。
- **`attach <token> <ctrl_port>`**：在 USB→无线热切换期间连接存活的 `127.0.0.1:<ctrl_port>`，通过 `AUTH <token>` 鉴权后收到 `AFDEX1|<token>|REATTACHED|<id>|<w>|<h>|<dpi>` 并无缝接管 `PING` / `RESIZE` / `STOP` 控制流。
- **`SelectRoute` 与 `EvaluateTruth`（`INV-06`）**：由于新版 One UI 已将 DeX 融入 `SystemUI`/桌面启动器而不再包含独立的 `com.sec.android.app.desktoplauncher` 包，`EvaluateTruth` 结合三星厂商身份与活跃的 `SemWifiDisplayConfig` 显示归属判定原生 DeX，并将非原生 DeX 的虚拟桌面诚实标注为 **Android 桌面模式**。

## 3. 常驻 UID 2000 增强协同守护进程

`dex.StartDaemon` 分别部署权限为 `chmod 600` 的 `androfuse-dex-helper.jar`、`androfuse-scrcpy-server.jar` 与 `androfuse-app-server.jar`，并以脱离终端方式在 UID 2000（`shell`）下启动协议版本为 `5` 的 `dexhelper daemon`：

- **完整性锁定与本地 Binder 交接**：`Daemon.java` 校验文件属主 UID（`shell`/`root`）、拒绝全局可写权限并在拉起子进程前锁定三份 JAR 的 SHA-256 摘要。获取 `/data/local/tmp/androfuse-daemon.lock` 后，通过 `IActivityManager.getContentProviderExternal` + `IContentProvider.call` 向伴侣的 `com.yuanzhe.androfuse.daemon`（`AndroFuseDaemonProvider`、`sendBinder`）主动推送受限 `IBinder`（`com.androfuse.daemon.IDaemon`），强制校验 `Binder.getCallingUid() == expectedAppUid`，探测 `ADD_TRUSTED_DISPLAY`，执行 `Os.socketpair` `ParcelFileDescriptor` 回声自检（`TX_ECHO_FD`），注册 `linkToDeath`，并在 `status.get` 中上报 `daemon_ready`、`daemon_proto`、`daemon_pid`、`daemon_trusted_display` 与 `daemon_fd_verified`。
- **零拷贝描述符接管与多路串流（`daemon.open` / `daemon.ctrl`）**：`Daemon.kt` 将每个会话 socketpair 的本地端描述符（`video_fd`、`ctrl_fd`、`audio_fd`）分离返回，由同进程 Go 代码直接通过 `net.FileConn`（`androidbridge.OpenDaemonSession`）接管，省去本地中转套接字与双拷贝线程。`OpenDaemonStream` 复用已认证 TLS 连接发起 `TX_OPEN_SESSION`（受手机 `ScreenShare` 开关与发起电脑令牌摘要双重门控，启用 `3 s` TCP keepalive 与 `TCP_NODELAY`），并行建立控制流与原始 PCM 音频流（`stream: "audio"`），完整支持主屏镜像、Samsung Native DeX（含 30 秒桌面暂存恢复 `dex_resumed`、实时窗口缩放 `daemon.dex.resize` / `TX_RESIZE_DEX`、关闭窗口即时销毁 `daemon.dex.drop` 及拔掉 USB 后的 `attach:<token>:<ctrl_port>` 无缝接管）、`app_display_v2` 独立应用窗口（`isolated` 与 `auto` 策略、`AFAPP2` 回执以及按协议 `5` 门控的按应用 UID 独立音频隔离，避免旧版守护进程劫持手机声音）以及手机摄像头与麦克风串流（`video_source: "camera"`）。手机端关闭 `ScreenShare` 会立即切断所有活跃与等待中的画面流。
- **流式应用清单传输（`apps.list` / `TX_LIST_APPS`）**：接收桌面已缓存的 `known_icons` 列表，通过 `ParcelFileDescriptor` socketpair 流式传回 UTF-8 应用元数据与 `96x96` PNG 图标 JSON 数组，突破 Android Binder 1 MB 事务大小限制并保留 `--resume` 崩溃续传能力。
- **手机本地息屏窗口授权（`TX_WINDOW_ACCESS`）**：仅在用户在手机屏幕上确认伴侣配对码时由伴侣进程在本地发起（在内存中最多等待 2 分钟直至 Binder 与描述符自检就绪，网络层无法调用）。若撤销权限时守护进程未在线，手机会持久化标记 `revoke_windows` 并在守护进程下次连接时立即补执行撤销。
- **托盘控制、关闭无线调试与完整性自愈**：
  - `screen.capture` 与 `screen.sleep` 执行固定的主屏幕 PNG 截图（16 MiB 上限、二次核验 `ScreenShare` 权限并严格遵守 Android `FLAG_SECURE` 保护规则）与息屏休眠操作。
  - `adb.wireless_off`（`TX_WIFI_DEBUG_OFF`）将 `adb_wifi_enabled` 置为 `0` 并回读确认，绝不提供开启无线调试的能力；桌面端仅在开启**增强 Wi-Fi 安全性**、具备独立伴侣路由且无线任务全部空闲时调用。
  - `daemon.file {kind, size, sha256}`（单文件上限 `256 MiB`，受 `ScreenShare` 门控）在严格匹配原始锁定 SHA-256 摘要的前提下修复缺失或损坏的服务端副本（`scrcpy`、`app-server`、`helper`），或通过 `pm install -r` 免线升级同包名、同签名的伴侣 APK（升级后自动重连 Binder）。
- **路径选择**：`companionRoutes` 优先使用 ADB 转发，并将新通告的动态端口排在旧缓存之前。同一手机分别保留局域网、组网助手与内置组网候选路径；即使网段重叠，内置转发也归属于具体网络，组网助手按路径保留服务目标（无法唯一归属网络时将网络与 RTT 留空）。`dialCompanionRoutes` 自动跳过证书指纹不匹配的路径，并在被动候选全部失败后执行一次有界发现刷新；只有匹配当前配对并完成认证的路径才能更新持久化端口。由于组网助手最终按主机与端口拨号，暴露同一目标的两张网络可能共用转发；TLS 握手成功可确认对端身份，底层承载网络仍可能不唯一。
- **转发生命周期**：优先复用已有路径。`mesh.add_forward` 通过 `PatchConfig` 向指定运行实例增量添加单条 IPv4 TCP 规则，并使用 `ListPortForward` 核对本地回环绑定（提交前最多等待 `2 秒`获取节点就绪快照）。已有连接继续运行在该实例上，添加失败或不支持时不影响其余规则。内置转发保留至实例停止；组网助手监听器按网络与目标复用，空闲 `1 分钟`后回收。
- **网络归属**：发现与重新配对均将每张网络的地址与服务端口成组维护。限定网络的代理必须先确认所属网络才能接收目标地址，归属不明确的旧记录不能用于选定网络。快照更新时，已撤回或变更归属的路径会立即回收对应监听与数据流，而单纯重命名或调整网络顺序不会中断未受影响的连接。
- **增强协同画质档位**：`reachDaemon` 将完成认证的路径与状态连接直接移交给首条画面流。`streamProfileForRoute` 对本地路径采用 `6/8 Mbit/s` 目标码率（应用窗口或镜像/桌面），对已知直连且 `0 < RTT < 35 ms` 的覆盖网采用 `5/6 Mbit/s`，对其余覆盖网（含类型未知的助手路径）采用 `2/2.5 Mbit/s`，对标记为非直连的内置路径采用 `1/1.5 Mbit/s`（后两档帧率上限 `30 fps`）。目录排列顺序本身绝不决定建流路径。

## 4. 可选 Android 伴侣 TLS 1.3 协议

- **多端点监听、系统动态端口、统一 4×4 `NodeID` 与固定身份（`INV-07`）**：`internal/androidhost` 通过 `MyGo-Network/nodeid` 与 Android `MyGoIdentityProvider`（`${applicationId}.mygo.netid`，校验官方签名证书白名单，具备 10 分钟 `MyGoIdentityConsensus` 冷却缓存，基于本机 `selfAndroidId` 执行 `Earliest-Timestamp Wins` 共识并支持 `OnNodeIDConverged` 运行期热更新）派生确定性 16 位统一 `NodeID`（格式化为 `xxxx xxxx xxxx xxxx`）。服务端通过 `endpoints.ListenDynamicTCP`（`Server.ListenDynamic`）绑定纯操作系统分配的动态 TCP 端口（优先复用上次持久化且空闲的 `ListenPort`，若被其他应用占用则自动回退 `:0`），同时监听受内核 `SO_PEERCRED` 限制的抽象域本地套接字 `@androfuse-companion`（仅允许 UID `0`、`2000` 或伴侣自身 UID），并经 `Server.ServeBridgeConn` 接入虚拟 TCP 入站流。`phoneListenFilter` 接受声明支持入站 TCP 的路径，旧端未提供能力列表且需要转发时也允许尝试。仅当前台可见时，Android 伴侣还会通过通道三局域网 mDNS（`_mygo._tcp.local.`）广播实时动态端口，切入后台时请求发送 `TTL=0` 离线包并关闭响应器。服务端证书首次生成后即加密密封在 Android Keystore（`identity.sealed`）中，确保配对锁定的 SHA-256 指纹在重启、升级或手机重启后保持不变。未鉴权阶段限制最多 `32` 个并发握手与 `8 KiB` 单行帧长并按源 IP 限流；通过 160 位令牌常量时间校验后帧上限放宽至 `24 MiB`。
- **绑定 TLS 会话的核码配对（`pair.request`、`INV-09`）**：接受来自受保护本地套接字、组网回环转发、经核验的组网助手覆盖网（`ServeBridgeConn` / `ServeBridgeListener` 或实时 `IsTrustedPairPeer` 匹配的 EasyTier/Tailscale 节点）以及私有局域网的配对请求（严格拒绝 Fake-IP `198.18.0.0/15`、未核验运营商 CGNAT `100.64.0.0/10`、EasyTier 融合哨兵 `100.100.100.x` / `fd4d:7947:6f00::/48`、链路本地与公网 WAN 地址）。所有非本地配对均强制要求 TLS 1.3 `ExportKeyingMaterial` SAS 绑定（`UseSAS: true`，`DerivePairSAS` 绑定对端证书 DER），过滤 `ClientName` 控制字符，弹出不含明文校验码的 `IMPORTANCE_HIGH` 通知，并在手机界面展示乱序三选一按钮（`AnswerPairChoice`）。取消配对立即关闭 TLS 连接并收起手机弹窗；重新配对或忘记电脑会立即使旧令牌失效、断开活跃会话并清理未完成上传，不影响其他已配对电脑。
- **配对核验与重连**：桥接与常规连接进入同一 TLS 服务端。`pairOnRoutes` 设定 `15 秒`建连总时限与 `2.5 秒`单路径时限（本地转发接受 TCP 连接后仍须完成远端 TLS 握手并由此派生 6 位 SAS 校验码）。经 ADB 配对伴侣在本地套接字转发上遵循同一确认与证书复核流程（启动等待另设超时）。一旦 `pair.request` 发出，即使结果未明也不再自动重试。配对回执必须同时包含令牌与当次会话观测到的证书指纹，桌面随后向同一目标建立第二条锁定证书指纹的连接并用令牌完成认证。落盘保存跨网络配对前，桌面交叉核对所选 ID、配对回执、实时状态、结构化手机主机名、认证应答与已有别名；同类 ID 冲突、证书指纹冲突或命中多条记录时拒绝保存（旧版 ID 与统一 `NodeID` 分别比对）。
- **当前绑定复核**：常规选路要求本地已存证书指纹与密封令牌。客户端在发送凭据前先校验对端证书指纹，并复核 `auth.res` 返回的指纹。更新路径或端点列表前再次校验当前有效配对的指纹与令牌，防止已取消请求或陈旧观测覆盖较新快照。
- **端点快照同步**：认证、配对与状态消息携带 `endpoint_version: 1` 与完整 `advertised_endpoints` 数组。省略该字段时保留同一身份既有候选地址；字段存在时以过滤后的列表整体替换（传入 `[]` 表示撤回全部地址）。Windows 固定发送 `[]` 且不注册伴侣入站服务；Android 对缓存的电脑端点设定 24 小时独立有效期。手机按实时监听端口与合规路径即时生成自身地址列表，采集期间监听或路径发生变化则略去当次快照（与前台局域网 mDNS 撤回相互独立）。
- **组网凭据交接（`mesh.join`）与无线调试安全隧道（`tunnel.open`）**：`mesh.join` 仅在用户显式勾选加入网络时传输 `{network_name, network_secret, peers, label}`，且绝不静默覆盖手机已加入的其他不同名网络；手机将密钥密封于 Android Keystore 并以 `no_tun` 低功耗模式自动重连。`tunnel.open` 要求配置的连接端口在本机响应无线调试 TLS 探测，或目标为仍可连接且未超过三分钟有效期的 NSD 配对端口。`ServeTunnels` 先建立首条已认证的远端隧道，再公布本地地址，并将缓冲数据交给首个客户端。
- **分级授权的数据协同接口（`INV-08`、`INV-09`）**：每次调用在执行前和读取数据返回前均二次核验实时权限开关（关闭 `Telemetry` 时，`status.get` 隐去网络、前台应用、电量、温度与调试状态；关闭 `ADBBeacon` 时脱敏 `WifiIPv4` 与无线调试端口）：
  - **断点续传收件箱（`file.slice`、`file.list`、`file.read`）**：限定私有收件箱目录下的单级文件名、**单文件 16 MiB 上限**与完整 SHA-256 校验。`file.slice` 每次传输至多 `256 KiB` 并绑定 `(电脑身份, 文件名, 总大小, sha256)`；向偏移 `0` 发送空探针可查询已确认偏移，每台电脑可在内存中保留一份暂停的未完成上传长达 5 分钟，校验完整后原子落盘。
  - **只读 SAF 共享文件夹（`folder.list`、`folder.read`）**：通过 Android 系统存储访问框架（SAF）选择器授权单个只读目录（单目录最多返回 `512` 项）。底层 Document URI 绝不离开手机，桌面端仅持有绑定当次选择会话的临时句柄；更改目录、停止共享、撤销权限或进程重启均使旧句柄立即失效（启动时自动清理异常中断遗留的 URI 授权）。
  - **通知与剪贴板（`notification.list`、`notification.reply`、`clipboard.get`、`clipboard.set`）**：通知读取与 `RemoteInput` 内联回复需用户在 Android 系统设置中授予 `NotificationListenerService` 权限；读取手机剪贴板仅按显式点击触发，并遵守 Android 前台剪贴板访问规则。
  - **可选的 `notification.watch`**：当 `auth.res` 返回 `notification_watch: true` 且用户显式开启会话通知同步时，客户端可将该锁定证书的连接转为单向通知事件流。服务端以原请求 ID 发送与 `notification.list` 同结构的有界数组 `notification.watch.res`，按 `250 ms` 窗口合并变更、跳过重复快照并在每次读取前后核验权限。终止性错误会清空桌面通知内存，取消订阅则直接关闭连接。静默期不发送应用层心跳也不持有传输锁（客户端在 `10 分钟`无数据时结束读取，服务端在 `11 分钟`后回收遗留读取协程）；未声明该能力的旧端继续在健康检查连接上调用 `notification.list`。

## 5. C-ABI v6 音视频管线、内嵌组网、本地 IPC 与租约账本

| 组件 | 协议与契约 |
|---|---|
| `androfuse_decoder_*` 与 `androfuse_audio_*` / `androfuse_mic_*` | 独立加锁的 Media Foundation H.264/HEVC DXVA/D3D11 硬件解码器（或显式软件回退），按 `MF_MT_FRAME_SIZE` + `MF_MT_MINIMUM_DISPLAY_APERTURE` 裁剪输出平面 NV12；配合共享模式 WASAPI 48 kHz `s16le` 音频播放与麦克风采集 |
| `androfuse_call` `mesh.start` / `mesh.stop` / `mesh.status` | 内嵌 EasyTier v2.7.2（`easytier-ffi`，最多并发 8 个命名实例）。生成的 TOML 强制 `flags.no_tun = true`、`enable_kcp_proxy = true`、`dhcp = true`、可选 `low_power`（单线程、`lazy_p2p`、禁用 UPnP、保留对称 NAT 打洞）以及仅绑定 `127.0.0.1` 的端口转发，且绝不将运行态节点信息写入日志 |
| `internal/core.NV12Ring` 与 `SessionWindow` | 双缓冲可复用 NV12 平面直接送入 Direct3D 11 `ui.Bitmap.UpdateYUV`（`ui.NV12`、`ui.BT709`），稳态运行每帧零堆内存分配；同时支持按需 `SaveNV12AsPNG` 截图与零重编码 `MP4Recorder` 封装 |
| `internal/localapi` 与 `internal/lease.Store` | 通过 `SIO_AF_UNIX_GETPEERPID` + Windows 令牌 SID 校验调用方身份的同用户 `AF_UNIX` NDJSON 服务，配合按设备哈希记录 `mirror`、`virtual_display` 与 `native_dex` 会话的原子 `leases.json` 账本 |

## 6. 双向摄像头与麦克风桥接

- **手机摄像头与麦克风采集**：以 `video_source=camera`（`camera_facing`、`camera_size`、`camera_fps`、`control=false`）与 `audio_source=mic` 启动 `scrcpy-server v5.0.1`（若前序会话刚释放传感器导致瞬时失败，自动间隔 `1.5 s` 重试两次）。摄像头窗格默认静音启动，支持在同一窗口内原位切换前后镜头（`startCameraStream` 保留上一帧画面直至新镜头出帧），并可选开启仅绑定本机回环（`127.0.0.1`）且带随机令牌校验的 MJPEG HTTP 流服务（`avbridge.MJPEGServer`，无本地客户端连接时自动跳过 JPEG 编码）。`ProbeVirtualCamera` 诚实探测 Windows 11 `MFCreateVirtualCamera` 接口可用性，不在无管理员权限时注册独立的 COM 虚拟摄像头驱动。
- **免 Root 电脑到手机音视频上行**：仅在手机伴侣明确开启 `MediaBridge` 权限开关期间，通过 TLS 1.3 `av.push` 传输有界（`<= 2 MiB`）的 `mic_pcm` 或 `camera_jpeg` 数据帧。

## 7. 可选的本机 MCP 控制接口

- **仅限回环绑定与短期令牌（`internal/mcp`）**：默认严格关闭（`Enabled=false`）。在设置中手动开启**本机助手**后，仅在 `127.0.0.1:0` 上监听 HTTP（`POST`），生成 32 字符随机 Bearer 令牌并以常量时间比对校验，令牌 **30 分钟**到期自动失效。
- **分工具白名单、交互审批卡片与紧急停止**：`tools/list` 列出可用工具；`tools/call` 对勾选免询问白名单的工具（如 `list_devices`、`run_diagnostics` 及可选的 `launch_app`）直接放行，其余调用均在主窗口顶部弹出限时 2 分钟的审批卡片等待用户点击**允许一次**或**拒绝**。调用 `EmergencyStop()`（应用退出时亦自动触发）会立即清空令牌并关闭监听端口；审计日志绝不记录令牌原文或未脱敏的设备序列号。

## 8. Miracast / Wi-Fi Direct 接收端（全平台已停用）

- **全平台停用原因**：在 Windows 上广播第三方 Miracast 接收端无法仅靠公开的 WinRT 接口实现，必须调用微软未公开的私有接口 `wlanapi.dll!WlanNotifyVsIeProviderInt`（`GUID b7d94b4d-5db1-4e70-b5c3-dd003eeebe66`）。在 Windows 11 ARM64（`build 26300`）搭载高通 WiFiCx 无线驱动 `qcwlan8280.sys`（`1.0.4122.4000`）的硬件实测表明，外部手机与调用 `WlanNotifyVsIeProviderInt` 的 GO 接收端建立连接时，会直接触发无线网卡内核驱动 `BugCheck 0x0000007E`（`0xC0000005`）蓝屏崩溃。由于 AndroFuse 拒绝依赖不稳定且未公开的系统私有接口，Miracast 接收端已在所有平台的运行期禁用并从界面隐藏；无线 Samsung DeX 统一由加密 Wi-Fi ADB 或伴侣增强协同提供。
- **离线保留的参考协议栈**：纯 Rust 编写的 Wi-Fi Display RTSP 状态机、RTP 重排序、MPEG-TS H.264 解复用与 UIBC 输入编解码器作为不触碰无线驱动的离线参考代码保留在 `core/androfuse-core/src/miracast.rs` 中并由单元测试覆盖。

## 9. 离线回放样本与真机测试套件

- **脱敏离线回放样本**：单元测试通过回环 TCP 回放人工合成的 `64×48` H.264 Annex-B 视频帧（`internal/scrcpy/testdata/fold8_scrcpy_session.json`），完整跑通 Media Foundation NV12 解码与 `ui.Bitmap.UpdateYUV`（`ui.NewTester`）渲染闭环，样本不含任何真实手机画面或设备序列号。
- **环境变量门控的真机与模拟器套件**：实时 ADB、Native DeX 断线热切换、隔离应用显示拓扑校验及伴侣/EasyTier 端到端测试均由显式环境变量门控（`ANDROFUSE_LIVE_DEVICE`、`ANDROFUSE_LIVE_EMULATOR`、`ANDROFUSE_LIVE_COMPANION`、`ANDROFUSE_LIVE_SERIAL`、`ANDROFUSE_LIVE_SOAK`），并在退出时自动校验零残留虚拟显示、零残留唤醒锁与零残留端口转发。
