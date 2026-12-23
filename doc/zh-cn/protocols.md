# 线协议与核心引擎（M1a–M1b）

0.3 桌面仅通过已经认证的伴侣连接请求 `file.list`、`file.read`、`notification.list` 和 `clipboard.get`。每次请求都检查当前授权。文件名仅限伴侣收件箱中的单级名称，每个文件最多 16 MiB，读取结果包含内容和 SHA-256 摘要。通知访问还需 Android 系统单独授权。回复成功表示 Android 已接受待处理意图。剪贴板由用户主动读取，系统可能要求伴侣位于前台。配对不会开启这些权限。

AndroFuse 在 Rust（`core/androfuse-core`）与 Go（`internal/adb`、`internal/scrcpy`、`internal/dex`、`internal/lease`）内直接实现协议引擎，不通过命令行派生 `scrcpy.exe`。

## 1. `scrcpy-server v5.0.1` 线协议

`tools/fetchdeps` 校验官方 scrcpy-server-v5.0.1（`764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536`）和 v5.0.1 源码归档（`79cd9d6eaf874f41cbff081014ddc15a4e4a3e156c7b338dd199b3bcb701302d`）。镜像、桌面与摄像头使用原版。`tools/builddex` 构建另行固定摘要的 `bin/androfuse-app-server.jar`。应用直连使用每窗独立的临时副本，守护进程保留专属校验副本。连接使用 `adb forward` 或已授权伴侣传输。

1. **音视频 Socket 握手**：首个 Socket 读取可选 `0x00` 占位字节（`tunnel_forward=true`）、64 字节 NUL 填充 UTF-8 设备名与 4 字节大端视频 `codec_id`（`0x68323634` H.264、`0x68323635` H.265）。启用 `audio=true audio_codec=raw` 时，紧随其后的音频 Socket 读取 4 字节 `codec_id`（`0x00726177` 原始 48kHz 双声道 s16le PCM），若设备返回 `0x00000000`（关闭）或 `0x00000001`（不支持）则静默退出音频协程而不影响视频。
2. **12 字节包头**：
   - **Session 包**（`byte[0] & 0x80 != 0`）：`client_resized = (byte[3] & 1) != 0`、`width = BE u32(4..8)`、`height = BE u32(8..12)`。
   - **Media 包**（`byte[0] & 0x80 == 0`）：`is_config`（第 62 位）、`is_keyframe`（第 61 位）、`pts_us`（低 61 位）、`size = BE u32(8..12)`。客户端自动缓存最近的配置包（CSD）并在关键帧前补齐，录屏开启时同步写入 `MP4Recorder`。
3. **交互控制、无边框应用窗口与启动参数规则**：
   - 手机本地确定 TLS 核码配对的授权范围。允许画面共享时，正确核码可让伴侣通过守护协议 4 发起一次关联。本机 Binder 操作验证调用方 UID，只执行固定摘要的显示助手。主用户必须解锁，且 Android shell 已具备系统管理权限。CDM 必须返回与本次新虚拟适配器地址匹配的全新自管理应用串流关联。本地回执绑定关联 ID 和批准时间。撤销只针对该回执，旧版对端不能通过网络发起授权。
   - 显式 `auto` 应用策略允许在没有本地授权时使用 `AFAPP2|generation|basic|display|group|interactive|stream|ok`。此显示可与物理屏共享组 0，须归属本次启动、保持原分组且手机亮屏解锁。普通路径不申请常解锁策略。默认 `isolated` 策略拒绝此回执。已授权显示校验失败时不会静默切换为普通路径。
   - `display_id` 与 `new_display` 互斥。独立应用仅在校验成功后接收一次 `TYPE_START_APP`。客户端发送不带强停前缀的包名，任务复用由 Android 决定。
   - 应用默认配置为 `640x1120/220`、`flex_display=true`、`vd_system_decorations=false` 和 `power_on=false`。初始与缩放尺寸都遵守路由上限。息屏运行只接受本次子进程或其已认证守护进程返回的 `AFAPP2|generation|vdm|display|group|isolated|stream|ok`。16 位十六进制代次标识本次启动，显示和组号都必须为正。手机端还检查虚拟设备归属及全部内置屏分组，数据缺失或矛盾时拒绝启动。
   - 桌面交互按窗口级别隔离路由（`INV-12`）：通过 `TYPE_INJECT_TOUCH_EVENT`（`2`，支持 `PointerIDMouse = -1` 与 `PointerIDGenericFinger = -2`）、`TYPE_INJECT_SCROLL_EVENT`（`3`，`i16` 定点数）、`TYPE_INJECT_KEYCODE`（`0`）、`TYPE_INJECT_TEXT`（`1`）、`TYPE_SET_CLIPBOARD`（`9`，配合设备→电脑剪贴板回传）、`TYPE_SET_DISPLAY_POWER`（`10`）、`TYPE_ROTATE_DEVICE`（`11`）、`TYPE_UHID_*`（`12–14`）、`TYPE_START_APP`（`16`）与 `TYPE_RESIZE_DISPLAY`（`21`）发送。

## 2. Samsung Native DeX 本地回环、应用图标提取与 AppGuard（`server/dexhelper`）

`tools/builddex` 将 `server/dexhelper/src/com/androfuse/dexhelper/*.java` 编译打包为 `build/androfuse-dex-helper.jar`（`--min-api 30`，零 Root，UID 2000 `shell`）。

- **`probe`**：初始化 `Looper` 与 `ActivityThread`（`com.android.shell`）兼容壳，反射检测 `SemWifiDisplayConfig$Builder` 与 `IDisplayManager.connectWifiDisplayWithConfig`，输出 `AFDEX1|PROBE|{json}`。
- **`apps [--no-icons] [--skip-icons <csv>] [--resume <package>]`**：通过 `ActivityThread.systemMain()` 获取系统上下文，调用 `PackageManager` 查询 `ACTION_MAIN` / `CATEGORY_LAUNCHER`，过滤 WebAPK/十六进制哈希噪声包名，提取本地化应用名与 `resizeMode` 并渲染 `96x96` ARGB_8888 PNG 图标（传入 `--skip-icons` 时跳过电脑端已缓存图标的包名），逐行输出 `AFDEX1|APP|{json}` 与 `AFDEX1|APPS_DONE|<count>`。图标先取应用自身的图标资源，之后才用 `PackageManager.loadIcon`，因为在 One UI 上 `loadIcon` 会运行应用的「动态图标」代码（日历、时钟），在 shell uid 下会失败或让 `app_process` 在原生层中止。助手在绘制每个图标前输出 `AFDEX1|ICON|<package>`；若进程在此退出，电脑或守护进程保留已得到的应用并运行 `apps --resume <package>`（最多三次），该应用不带图标列出，然后继续其后的应用。在 Galaxy Z Fold8（One UI 9）上，全部 158 个应用连同图标在 1.9 秒内返回。
- **`appguard <display_id> <package> [generation]`** 验证虚拟显示后在任务根页拦截返回。普通显示还需核对本次代次专属的显示名称。分组未知时拒绝。守护器不取唤醒锁、不更改屏幕电源、不移动任务。应用子进程在关闭或拓扑失效时释放自己的显示及持有的 VDM 设备。
- **`serve <token> <w> <h> <dpi> <grace_sec>`**：先通过 `KEYCODE_WAKEUP` 唤醒息屏设备，持有 `/data/local/tmp/androfuse-dex.lock` 后调用 `disconnectWifiDisplay()`，绑定本地 UDP 排空端口与本地控制监听端口（`127.0.0.1:<ctrlPort>`，作为 `AFDEX1|<token>|READY|<id>|<w>|<h>|<dpi>|<type>|<flags>|<pid>|<ctrlPort>` 的第 8 字段返回），并调用 `connectWifiDisplayWithConfig`（`127.0.0.1:7236`、`"AndroFuseDeX"`、`mode=2`）完成 WFD RTSP 状态机并遵循**初始 DPI ≥ 160 引导规则**；支持运行期 `RESIZE <w> <h> <dpi>`，在 stdin 意外断开时进入 `grace_sec` 宽限保活窗口（输出 `AFDEX1|<token>|GRACE|<grace_sec>`），并在收到 `STOP` 或宽限到期后完整清理。PC 以脱离会话方式启动 `serve`（`setsid -w nohup`；toybox 不支持 `setsid -w` 时退回普通启动）：传输断开（USB 拔线、Wi-Fi 中断）时 adbd 会结束 shell 所在进程组，此前助手因此在宽限期开始前即被终止。
- **`attach <token> <ctrl_port>`**：在 USB→TLS Wi-Fi 热切换期间（`INV-02`）连接仍在存活的 `127.0.0.1:<ctrl_port>`，发送 `AUTH <token>` 鉴权后接收 `AFDEX1|<token>|REATTACHED|<id>|<w>|<h>|<dpi>`，无缝接管后续 `PING` / `RESIZE` / `STOP` 指令。
- **`SelectRoute` 与 `EvaluateTruth`（`INV-06`）**：One UI 9.0（`SDK 37`）将 DeX 合并进 SystemUI/Launcher（无独立 `com.sec.android.app.desktoplauncher` 包），因此 `internal/dex` 通过三星厂商身份、活跃 `SemWifiDisplayConfig` 与显示属性进行真伪判定与自动选路，并支持在“原生 DeX”与明确标注的“虚拟桌面兼容模式”间手动切换。

## 3. Miracast / Wi-Fi Direct 接收端（`core/androfuse-core/src/miracast.rs` — 已隐藏搁置）

- **全平台隐藏原因**：Windows 第三方应用无法仅凭公开 WinRT API 充当 Miracast 接收端，必须调用微软未公开的私有接口 `wlanapi.dll!WlanNotifyVsIeProviderInt`（`GUID b7d94b4d-5db1-4e70-b5c3-dd003eeebe66`）。在 Windows 11 ARM64（`build 26300`，高通 WCN685x WiFiCx 驱动 `qcwlan8280.sys` `1.0.4122.4000`）真机复测证实，外部手机对注入 `WlanNotifyVsIeProviderInt` 的 Wi-Fi Direct GO 接收端发起 Miracast 关联时，会直接触发 `qcwlan8280.sys` 内核工作线程访问违例蓝屏（`BugCheck 0x0000007E`，`0xC0000005`）。鉴于依赖未公开系统内部接口不具备稳定性保障，Miracast 方案已在全部平台界面中隐藏并在运行期禁用；有线 USB ADB 与 **加密 TLS 无线 ADB（`_adb-tls-connect._tcp`）** 作为正式支持的 DeX 双通道。
- **保留的纯协议离线单测**：`miracast.rs` 中的纯 Rust WFD RTSP 状态机、RTP 乱序重排、MPEG-TS H.264 解复用与 UIBC 报文编解码仍保留离线单元测试作为技术归档，不触碰任何无线网卡驱动。

## 4. C-ABI v6 NV12 / WASAPI 管线、本地 IPC 与租约账本（`leases.json`）

| 组件 | 契约说明 |
|---|---|
| `androfuse_decoder_*` 与 `androfuse_audio_*` | Media Foundation H.264/HEVC DXVA/D3D11 硬解或软解输出 NV12 平面（按 `MF_MT_FRAME_SIZE` 与 `MF_MT_MINIMUM_DISPLAY_APERTURE` 裁剪）以及共享模式 WASAPI 48kHz 双声道 PCM 播放 |
| `androfuse_call` `mesh.start` / `mesh.stop` / `mesh.status` | 内置 EasyTier v2.7.1（`easytier-ffi`，无 TUN）。`mesh.start` 接收 `{network_name, network_secret, device_name, peers[], port_forwards[{local_port, remote_host, remote_port}]}`（`remote_host` 为组网 IP），生成 `flags.no_tun = true`、`dhcp = true`、无监听端口且转发仅绑定 `127.0.0.1` 的 TOML；`mesh.status` 返回 `{running, engine}`，运行详情从不写入日志（`INV-08`） |
| `internal/core.NV12Ring` 与 `SessionWindow` | 可复用 NV12 缓冲槽直喂 `ui.Bitmap.UpdateYUV`（`ui.NV12`、`ui.BT709`），稳态每帧零堆分配（`INV-04`），并支持按需 `SaveNV12AsPNG` 截图与 `MP4Recorder` 直存录屏 |
| `internal/localapi` 与 `internal/lease.Store` | 同用户 AF_UNIX NDJSON 守护服务（`SIO_AF_UNIX_GETPEERPID` + SID 校验）及原子写入 `leases.json`（仅记录 SHA-256 `device_hash`，不写原始序列号或 IP，`INV-03`、`INV-08`） |

## 5. 离线回放样本与真机验证套件

- 离线测试使用脱敏 64×48 H.264 数据（`internal/scrcpy/testdata/fold8_scrcpy_session.json`），经本地回环 Socket 跑通 Media Foundation NV12 → `ui.Bitmap.UpdateYUV`（`ui.NewTester`）全链路，不含任何真机屏幕图像或序列号。
- 真机实时串流测试（`Spike S1、S2、S4`）通过环境变量 `$env:ANDROFUSE_LIVE_DEVICE = "1"` 在 `internal/scrcpy` 与 `internal/dex` 中按需触发，结束时自动断言无残留显示与端口转发。

## 6. 可选 Android Companion TLS 1.3 协同协议（`internal/companion`）

手机可通过 Android 存储访问框架另外选择一个只读共享目录。`folder.list` 和 `folder.read` 仅接受本次选择生成的临时句柄，每次最多返回 512 个子项。文档 URI 保留在手机端。重新选择、停止共享或重启手机进程后句柄失效。上传仅写入伴侣私有收件箱。

伴侣在共享期间只保留读取权限，系统选择器退出后仍可读取。更换目录、停止共享或撤权时释放该授权，进程异常结束时在下次启动清理遗留授权。服务端读取文件、剪贴板和通知后会在返回内容前再次检查权限。

忘记电脑或与同一台电脑重新配对时，伴侣使旧令牌失效，断开该令牌的存量 TLS 会话并丢弃未完成的上传。其他独立配对的电脑保留自己的会话。若被替换的配对使用旧版共享令牌，伴侣也会更换该令牌。

认证时声明 `file_chunks` 后，`file.slice` 每次最多接收 256 KiB。服务端逐次检查文件权限，使用电脑身份、文件名、总大小及 SHA-256 绑定未完成的上传。偏移为零的空请求查询后续偏移。只有完整校验通过的文件才能写入收件箱。暂停或断线后，每台电脑可保留一份未完成上传，最长五分钟。旧版对端仍可使用 `file.push`。进度按已确认字节计算。桌面可预览大小受限的 PNG 和 JPEG 收件箱图片。

- **认证加密通道（`INV-07`）**：`internal/androidhost` 托管可选 ECDSA P-256 TLS 1.3 服务，共两个监听：在所有网卡上监听 TCP，端口取由手机设备 ID 得出的 20000–48999 内四个端口中第一个空闲的（`companion.DevicePorts`，对 ID 做 SHA-256；`companion.PickDevicePort`，四个都被占用时才用随机空闲端口；保存在 `companion.json`，伴侣界面会显示），以及在 Linux/Android 上通过内核 `SO_PEERCRED` 限定仅 UID `0`、`2000` 或伴侣自身 UID 访问的抽象本地套接字 `@androfuse-companion`（经 `adb forward tcp:0 localabstract:androfuse-companion` 连接，无需固定端口）。证书仅生成一次并经 Android Keystore 密封保存（`identity.sealed`，`companion.MarshalIdentity`），指纹由调用方固定；服务端在鉴权前限制未认证并发数（`32`）与单帧上限（`8 KiB`）并按源 IP 对失败次数限流，经 160 位配对令牌常量时间校验（`subtle.ConstantTimeCompare`）通过后再放开至 `24 MiB`。
- **分级授权开关与异网 ADB 端口信标（`INV-09`、`INV-11`）**：`status.get`（关闭 `ADBBeacon` 时自动清零 `WirelessADBPort`、`WirelessADBPairPort` 与 `WifiIPv4`）、`apps.list` 与 `daemon.open`/`daemon.ctrl`（受 `ScreenShare` 开关门控）、`clipboard.set`、`notification.reply`、`app.continuity`、`file.push`（路径穿越拦截 + SHA-256 校验）、`display.guard` 与动态 `_adb-tls-connect._tcp` 端口信标均由手机伴侣端独立开关门控；卸载 Companion APK 时基础有线/无线投屏与 DeX 仍完全可用。
- **经 adb 或已加入组网首次配对（TLS 会话绑定 SAS 与三选一数字确认，`INV-09`）**：经 adb 或已加入的 EasyTier 组网（`PairMeshPhone`）配对时，`RequestPairingSAS` 通过 TLS 1.3 `ExportKeyingMaterial`（`DerivePairSAS`，绑定对端证书 DER）在两端独立导出 6 位确认码防止中间人双端欺骗，对 `ClientName` 过滤控制字符与换行注入（`SanitizeClientName`），并对连续失败实施冷却限流。伴侣只在**通过校验的本地套接字或回环连接**上接受 `pair.request`，发出不含确认码明文的 `IMPORTANCE_HIGH` 悬浮通知（`Power.showPairNotification`），并在界面展示随机乱序的三选一数字按钮（1 个真实确认码 + 2 个干扰码，`AnswerPairChoice`），确认后返回 160 位 `token`、证书指纹、设备身份与初始状态；桌面先记入 `mesh:<devID>`，连接 ADB 后无损合并进 `HardwareHash`。
- **组网交接（`mesh.join`，`INV-07`、`INV-08`）**：仅在电脑用户勾选加入且组网运行时发送 `{network_name, network_secret, peers, label}`（`label` 是电脑上为该网络显示的名称，手机同样显示；电脑未发送时保留手机原有名称，手机的网络编辑器也可修改）。若手机当前已加入另一名称的网络，远端 `mesh.join` 会拒绝静默覆盖切换，需由手机端用户主动退出原网络后才可切换。手机用 Android Keystore AES-GCM 密封保存密钥，无 TUN、无监听端口加入，可随时退出。
- **重连**使用 `pair.res` 的 `port`、`model`、`mesh_host`，以及 `auth.res` 的 `mesh_host`、`device_name`、`manufacturer` 和 `brand`。桌面将固定指纹与 DPAPI 密封的 160 位令牌存入 `devices.json`，经 ADB 本地套接字、局域网直连或 EasyTier 回环转发重连（`INV-07`）。
- **通过伴侣转发无线调试与配对端口（`tunnel.open`，`INV-07`）**：`tunnel.open {port}` 只接受手机已核实的无线调试连接端口（`_adb-tls-connect._tcp`）或活跃且未过期（`3 分钟` TTL）的无线配对端口（`_adb-tls-pairing._tcp`），并在转发前校验本机回环可达性（`companion.ServeTunnels`）。
- **无线调试端口自动发现，不必手填**：`Power.kt` 通过 Android NsdManager 同时发现 `_adb-tls-connect._tcp` 与 `_adb-tls-pairing._tcp`，核实本机地址后在 `status.get` 中上报 `wireless_adb_port` 与 `wireless_adb_pair_port`。
- **引导添加与高级手动回退（`wizard.go`）**：+ 添加手机弹窗依次引导 USB 数据线、同 Wi-Fi 免输 IP 六位配对码（`_adb-tls-pairing._tcp`）与跨网络一键配对；原始 IP/端口填写与 `adb.FindWirelessPort`（30000–60999）收纳在可折叠的高级选项中。

## 7. 默认关闭的可授权本地 MCP 控制接口（`internal/mcp`）

- **默认关闭与本机回环绑定（`INV-07`、`INV-08`）**：进程启动时默认关闭（`Enabled=false`）；用户仅在设置页主动开启后才监听 `127.0.0.1:0` HTTP（`POST`），生成 30 分钟有效期随机 Bearer 令牌并通过常量时间校验（`subtle.ConstantTimeCompare`）。
- **白名单门控、紧急停止与脱敏审计**：`tools/list` 与 `tools/call` 严格遵循按工具 `Allowlist` 开关（启用时默认开放只读的 `list_devices` 与 `run_diagnostics`，`launch_app` 需单独授权）。`EmergencyStop()`（应用退出时自动调用）立即吊销密钥并关闭端口；审计日志永不记录令牌或原始设备序列号。 自 V3 起桌面端还会提供 `Handlers.Approve`：`tools/list` 因而列出全部工具，白名单只表示无需询问即可运行的工具（设置 › 安全与隐私），其余每次调用都会在窗格上方显示卡片（并发出通知），最多等待两分钟让用户选择「允许一次」或「拒绝」；结果写入审计（`approval`、`user_allowed_once` 或 `user_denied`）。

## 8. 双向摄像头与麦克风桥接协议（`internal/avbridge`，`M5`）

- **手机摄像头 + 麦克风回传**：`internal/scrcpy` 支持 `video_source=camera`（`camera_facing`、`camera_size`、`camera_fps`，强制 `control=false`）与 `audio_source=mic` 直采进入桌面 `SessionWindow` 及仅绑定 `127.0.0.1` 的随机路径令牌 MJPEG 服务（`avbridge.MJPEGServer`，无本地订阅客户端时零编码开销）；同时通过 `ProbeVirtualCamera` 诚实探测系统 `MFCreateVirtualCamera` 接口并明确提示未安装独立 COM 虚拟摄像头驱动。摄像头启动立即失败时会再尝试两次、间隔 1.5 秒，因为刚结束另一个摄像头会话时手机可能仍占用摄像头，其 scrcpy-server 会因此中止。摄像头窗格打开时为静音（手机麦克风在电脑扬声器上很响），标题栏提供「切换前后摄像头」、声音开关、截图与全屏，而不是手机按键；scrcpy 在启动时选定摄像头，因此「切换前后摄像头」保留同一个窗格或窗口、声音设置与 MJPEG 桥，在最后一帧上显示「正在切换到前置摄像头…」，关闭视频流（释放摄像头）后把另一个摄像头接入同一会话（`startCameraStream`）。
- **持久 UID 2000 守护进程。** `dex.StartDaemon` 分开部署辅助器、原版与应用专用服务端。伴侣接收 Binder，并为每个协商串流创建套接字对。
  - `Daemon.java` 核验属主 UID（`shell`/`root`）、拒绝全局可写副本，在派生子进程前锁定 SHA-256 摘要。它持有 `/data/local/tmp/androfuse-daemon.lock`，经 `IActivityManager.getContentProviderExternal` 和 `IContentProvider.call` 向 `com.yuanzhe.androfuse.daemon`（`AndroFuseDaemonProvider`、`sendBinder`）提供受限 `IBinder`（`com.androfuse.daemon.IDaemon`）。强制校验 `Binder.getCallingUid() == expectedAppUid`，探测 `ADD_TRUSTED_DISPLAY`，验证 `Os.socketpair` 描述符传输（`TX_ECHO_FD`），注册 `linkToDeath`，在 `status.get` 上报 `daemon_ready`、`daemon_pid`、`daemon_trusted_display` 和 `daemon_fd_verified`。
  - `apps.list`（`TX_LIST_APPS`）接受 `known_icons`，经 `ParcelFileDescriptor` 套接字对传输含元数据和 `96x96` PNG 图标的 UTF-8 JSON，避免 Binder 的 1 MB 限制，支持 `--resume`。图标缺失超过四分之一时 `fetchApps` 每 20 秒最多自动重试一次。仅含包名的 ADB 清单不覆盖已缓存的名称和图标。
  - `daemon.open`（`DaemonStreamRequest`，可选 `start_app`）触发 `TX_OPEN_SESSION`，无需无线调试即可打开镜像、DeX 或应用。`daemon.ctrl` 连接辅助流。`ScreenShare` 和发起电脑的令牌摘要控制访问。`OpenDaemonStream` 使用 3 秒保活和 `TCP_NODELAY`。设置 `cleanup=false` 后，进程退出或 Binder 断开会释放虚拟屏并保留 v5.0.1 JAR（`INV-01`、`INV-03`）。
  - `app_display_v2` 从协议 3 起支持 `isolated`，从协议 4 起支持 `auto`。`daemon.open` 传入 `generation` 和 `app_display_policy`。伴侣在 `TX_OPEN_SESSION` 音频字段后追加版本、策略、代次。守护进程先连齐视频、可选音频和控制套接字，再等子进程回执并返回 `app_receipt` 和 `display_id`。服务端拒绝重复启动和电源操作。撤销屏幕权限会关闭已接通和待接入的流。`daemon.file` 以 `app-server` 标识单独固定摘要的扩展。
  - `TX_WINDOW_ACCESS` 仅供伴侣本机调用。配对授权在内存中最多等待两分钟，直至 Binder 和文件描述符验证通过。忘记电脑、关闭画面共享或停止服务会取消待处理的授权。已保存的令牌或串流请求都无法创建新授权。
  - 取消配对时关闭本次 TLS 连接，同时收起对应的手机提示。关闭遥测后，`status.get` 只返回权限和已授权的画面服务能力，不提供网络、前台应用、电量、温度和调试信息。
  - 托盘中主动选择的 `screen.capture` 和 `screen.sleep` 操作要求已认证且允许 `ScreenShare`。协议 4 仅执行固定的主屏截图和休眠操作，遵循 Android 受保护内容规则。截图经管道传输，PNG 上限为 16 MiB，返回前再次检查权限。应用启动、缩放和恢复都不会调用这两项操作。
  - `companionRoutes` 优先 ADB 转发和局域网（`WifiIPv4` / `Endpoint`），其次 EasyTier。`companionStreamProfile` 为应用/桌面选择的目标码率分别为本地 6/8 Mbit/s、快速组网 5/6、较慢组网直连 2/2.5、中继 1/1.5。较慢直连和中继上限 30 fps，可选硬件 HEVC。`tuneVideoConn` 将发送缓冲限制为 64 KB，`Daemon.java` 与 `companion.Server` 使用 32 KB 拷贝缓冲，守护进程请求 256 KB 视频接收缓冲。
- **守护进程功能级别 2（`PROTO 2`、`companion.DaemonProtoAV`；在 `status.get` 中以 `daemon_proto` 上报）**：
  - *直接交接描述符*：`Daemon.kt` 把每个会话 socketpair 的本端以脱离的描述符（`video_fd`、`ctrl_fd`、`audio_fd`）返回，同进程中的 Go 伴侣用 `net.FileConn` 接管（`androidbridge.OpenDaemonSession`），守护进程与 TLS 连接之间不再有本地套接字或 Kotlin 拷贝线程。
  - *声音与摄像头*：`DaemonStreamRequest.Audio`（`audio_source` 为 `output`、`playback` 或 `mic`）把 scrcpy 的原始 PCM 音频作为第三条流，像控制流一样经 `daemon.ctrl {session_id, stream: "audio"}` 接入，并通过 `Session.AttachAudio` 播放；设置开启声音且线路不是中继时桌面端才请求它（`daemonAudio`）。`video_source: "camera"`（`camera_facing` 为 front/back/external，`camera_size`、`camera_fps`）改为传输手机摄像头。较旧的守护进程两者都不支持：伴侣会去掉 `Audio` 并拒绝摄像头请求。
  - *打开会话的应答*：`TX_OPEN_SESSION` 返回 `{display_id, dex_resumed, dex_token}`，连同 `audio` 一起写入 `daemon.open.res`。`OpenDaemonStream` 在状态查询所用的连接上打开会话，并行建立控制流与音频流连接；无人接入的流会在会话结束或 15 秒后丢弃。
  - *原生 DeX 宽限与交接*：画面流结束的 DeX `serve` 辅助进程会保留 30 秒，下一次 DeX 请求直接恢复该桌面（`dex_resumed`），并先唤醒期间已休眠的手机（`KEYCODE_WAKEUP`，否则桌面不发画面）；关闭窗口时发送 `daemon.dex.drop {token}`（`TX_DROP_DEX`）立即结束。NewDisplay 为 `attach:<token>:<ctrl_port>`（`LoopbackSession.HandoffSpec`）时，守护进程对 adb 会话启动的 `serve` 运行 `attach`；拔掉 USB 后桌面端关闭该 adb 管道（`Release`，触发辅助进程的宽限窗口），并经增强协同继续同一桌面（`handoffDeXToDaemon`）。
  - `adb.wireless_off`（`TX_WIFI_DEBUG_OFF`）关闭无线调试并读回确认（`INV-07`）。桌面端仅在用户开启「增强 Wi-Fi 安全性」且伴侣可独立提供服务时发起请求。激活过程保留原设置。已验证的局域网地址保存为 `companion.lan_host`，供后续核验证书的连接使用。
  - *文件*：`daemon.file {kind, size, sha256}` 先等待 `daemon.file.ready`，再读取恰好 `size` 字节原始数据并校验 SHA-256（`MaxDaemonFileBytes` 256 MiB，受 `ScreenShare` 门控），在伴侣存储中暂存后经 socketpair 交给守护进程。`scrcpy`（`TX_RESTORE_FILE`）只接受官方 scrcpy-server v5.0.1（SHA-256 `764eb6f7…`），`helper` 只接受守护进程启动时所用的同一份辅助程序，因此守护进程只能修复、不能替换它运行的文件。`apk`（`TX_INSTALL_APK`）只在 `PackageManager.getPackageArchiveInfo` 显示为伴侣自身包名时接受；应答后执行 `pm install -r`（签名不同时 Android 会拒绝），再用 `am start` 重新打开伴侣，守护进程会在 2 秒内重新推送 Binder。增强协同运行且没有插 USB 时，桌面端以这种方式发送更新，每台手机最多每 30 分钟一次（`updateCompanionViaDaemon`）。
