# 版本历史

## v0.5.7（2026-12-27）

- **Android 导航**。主页、权限和安全现在是三个平级页面，共用一个底部导航栏。折叠或展开手机时，导航高亮和两栏内容保持一致。各页分别保留滚动位置，底栏不再遮挡控件。切换页面不会增加按返回键的次数。
- **连接状态**。开启后台待机并允许 Android 通知后，主页和同一条静默常驻通知会显示正在等待连接或“电脑已连接”。电脑通过短连接成功查询状态后，已连接提示最多保留 70 秒，无需额外轮询或心跳。
- **通知恢复**。待机期间清除常驻通知后，AndroFuse 会自动恢复当前状态。关闭应用通知或待机通知类别后，提醒会隐藏。手动停止服务后，需点按**启动伴侣服务**才会恢复。显示连接状态无需开启向 Windows 同步手机通知的权限。

## v0.5.6（2026-12-27）

- 将网络发现和耗时的 Binder 调用移出界面线程，降低 Android 恢复前台时无响应的风险。应用更新或进程重建后，伴侣可在不打开界面的情况下恢复后台待机，监听器启动后才显示就绪。手动停止后，需在手机上再次启动服务。
- Windows 根据设备和网络变化触发重连。没有活动会话时，窗口可见时约每分钟检查一次手机状态，隐藏到托盘后约每 10 分钟检查一次。重新打开窗口或选择重新连接可提前检查。连接失败后逐步延长重试间隔，活动串流保持原有画质设置。
- 空闲的 ADB 隧道会释放活动租约。Android 按需发现无线调试端口，继续遵守 EasyTier MyGo 在受信任 Wi-Fi 上对匹配网络的暂停策略。
- 手动开启通知同步后，伴侣通过已认证的连接合并推送通知变化，无需应用层心跳。旧版本仍可定期刷新通知列表。

## v0.5.5（2026-12-27）

- Android 伴侣会遵守 EasyTier MyGo 在受信任的 Wi-Fi 上对同一 EasyTier 网络的暂停策略。启动时，已保存的网络最多等待三秒获取助手首次状态，避免重复启动组网引擎。手动加入无需等待，已有传输可正常结束。
- 更新 MyGo-Network 至 `v0.4.0`。已核对 Go `1.27.5`、MyGo `v1.0.0-beta.17`、MyGo-UI `v0.3.1`、MyGo-Helper `v0.1.2` 和 EasyTier `v2.7.2`，版本均未变化。

## v0.5.4（2026-12-27）

- 修复 Windows 主窗口首次打开时最小化、最大化、还原和关闭按钮无法响应的问题。主窗格与分屏采用 4 DIP 圆角，设置面板保留独立圆角。 关闭设置后也会恢复 Windows 贴靠区域。
- 更新 MyGo-UI 至 `v0.3.1`。核对 Go `1.27.5`、MyGo `v1.0.0-beta.17`、MyGo-Helper `v0.1.2`、MyGo-Network `v0.3.2`、EasyTier `v2.7.2`、Rust `1.99.1`、scrcpy-server `v5.0.1`。

## v0.5.3（2026-12-26）

- 桌面端和 Android 伴侣新增繁体中文与日语。可跟随系统，或选用英语、简体中文、繁体中文和日语。
- 点击设置外侧会保留当前页，窄窗也能搜索和调整偏好。设备、应用、文件、通知和剪贴板页面标明目标手机和当前可用操作。
- 更新 MyGo-UI 至 `v0.3.0`、MyGo-Network 至 `v0.3.2`。核对 Go `1.27.5`、MyGo `v1.0.0-beta.17`、MyGo-Helper `v0.1.2`、EasyTier `v2.7.2`、Rust `1.99.1` 和 `scrcpy-server` `v5.0.1`。

## v0.5.2（2026-12-26）

- 租约、设备状态和图标缓存分别使用独立临时文件写入。截图和依赖下载失败后清理各自产生的残留文件。开发与测试构建保留行号，减少依赖调试符号。
- 地址列表达到上限时保留手动选择和其他网络的备用路径。
- MyGo-Network 升至 `v0.3.1`，MyGo 升至 `v1.0.0-beta.17`。已核对 Go `1.27.5`、MyGo-UI `v0.2.0`、MyGo-Helper `v0.1.2`、EasyTier `v2.7.2`、Rust `1.99.1` 和 `scrcpy-server` `v5.0.1`，版本未变。

## v0.5.1（2026-12-26）

- **配对与重连**。桌面端在保存配对前再次连接手机，验证证书和令牌。重连时先在每个网络尝试一个地址，再尝试其他别名。迟到的探测结果不会覆盖较新的状态，增强模式根据通过认证的实际连接路径选择画质。
- **Android 网络切换与电源管理**。手机伴侣能识别不同 Wi-Fi 网络之间的切换，挂起或停止后会忽略迟到的回调。只有最新回执确认 CPU 唤醒锁和 Wi-Fi 锁均已获取时，才会显示持锁状态。释放锁时，尚未返回的回执随即失效。
- **增量端口转发**。`mesh.add_forward` 可向运行中的 EasyTier 实例添加单条 TCP 规则并检查本地端口绑定。现有会话保持连接，添加失败也不会影响其他规则。
- **代理路由**。多个网络的网段重叠时，网络助手按网络分别匹配地址和端口。指定网络的代理须先确认所选网络，才能收到目标地址。重命名网络或调整顺序不会中断正在传输的流。
- **Windows 托盘**。从托盘关闭全部会话后，设备发现和已加入的网络继续运行。托盘与设置页会标明由网络助手接管的网络，汇总时每个共享连接只计一次。从托盘退出时，清理工作在后台执行。
- **已按项目文件核对依赖版本**。Go `1.27.5` / MyGo `v1.0.0-beta.16` / MyGo-UI `v0.2.0` / MyGo-Helper `v0.1.2` / MyGo-Network `v0.3.0` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`。

## v0.5.0（2026-12-26）

- **A+B 四级层次桌面界面重构（侧边栏 / 图标栏 / 顶栏三布局）**：
  - 按四级 A+B 视觉层次重构 Windows 桌面外壳（`internal/gui/shell.go`、`style.go`、`icons.go`、`settings.go`、`panes.go`）：顶部置顶**我的手机**（附带 `在线/总数` 计数徽章）与**当前目标手机切换卡片**；其下以左竖线视觉归属展示**当前手机**协同能力（**应用库**、带 `已完成/总数` 传输徽章的**文件互传**、带未读计数徽章的**通知协同**、**剪贴板**）；中间为可滚动的**活跃画面**区域（分屏分组卡片支持一键取消分屏，独立窗口单列展示）；底部固定展示跨网络状态胶囊、**设置**、快捷搜索（`Ctrl+K`）及按需显示的本机助手紧急停止入口。
  - 新增完整**顶栏模式**（`Prefs.NavLayout = "top"`，支持在**设置 › 通用 › 导航布局**、顶栏/侧边栏切换按钮与 `Ctrl+K` 搜索中即时切换）：48 DIP 无边框可拖拽顶栏集成**我的手机**、聚合的**当前手机切换器**与四项能力标签（窄窗口下自动将能力文字折叠为图标与悬浮提示，杜绝裁剪与换行）、带关闭/取消分屏与溢出菜单的**活跃画面标签条**、`+` 快捷选择器、网络状态、搜索、主题切换、**设置**以及全局唯一的一组窗口控制按钮（顶栏模式下自动隐藏**我的手机**、工作区及停靠单窗格/分屏窗格内部的重复窗口按钮，独立弹出窗口保留自带控制按钮）。
  - 同步升级**折叠图标栏**：新增切换顶栏按钮、带在线状态点的当前手机头像切换徽章，并在工作区标题栏提供紧凑手机切换胶囊。
- **统一设备可达性判定与非劫持工作区（`launcher.go`、`home.go`、`sharing.go`）**：
  - 修复在零轮询空闲超过 45 秒后，通过 **EasyTier MyGo** 在线（`inNet`）的手机从 `launcherPhones()` 中消失，导致点击侧边栏**应用库 / 文件互传 / 通知协同 / 剪贴板**时被静默劫持回**我的手机**页面的缺陷。
  - 统一**我的手机**（含**仅在线**筛选以及卡片上的**当前选中**标识与**进入工作区**按钮）与工作区的设备可达性逻辑（`launcherPhones` + `selectablePhones`）：支持在手机切换器中同时保留在线与离线已记住手机，选中尚未拉取会话状态的网络在线手机时触发非阻塞一次性状态探测（保持零后台轮询）。
  - 以紧凑的**手机上下文概览条**（品牌头像、在线/网络状态胶囊、可一键复制的 4×4 `NodeID`、实时路由/电量/温度/增强协同摘要，以及**启动三星 DeX / 大屏桌面 / 手机屏幕 / 相机**按钮）取代旧版占位过大的快捷模式大方块；手机离线时留在当前页并展示**非劫持离线提示条**（含**重新连接**与**切换到其他在线手机**按钮），同时保留已缓存应用（点击自动重连并启动）与已有会话协同内容。
- **修复经 EasyTier MyGo 启动三星 DeX 失败与多流传输稳定性（`internal/companion`、`internal/mesh`、`internal/androidbridge`、`internal/gui`、`internal/scrcpy`）**：
  - 将 `companion.Client` 的行读取器从 `bufio.Scanner` 替换为 `bufio.Reader` + `hijackConn()`（`bufferedConn`），覆盖 `OpenDaemonStream`（视频、控制、音频）与 `DialTunnel`，彻底消除在高速或代理合包场景下紧随 `daemon.open.res` / `daemon.ctrl.res` 到达的 scrcpy 视频握手与音频编解码头字节被丢弃的问题。
  - 针对 EasyTier MyGo 用户态/Android 非 VPN 单等待者入站桥接场景加固多流建立流程：控制流并发预建连增加有界重试以及 DeX 慢启动期间断连后的全新重连兜底，音频流改为在控制流附着完成后顺序建连以避免与控制流争抢入站槽位；在 `mesh.BridgeForwarder` 中复用缓存的 `dialer.Dialer` 消除并发建连时的冗余桥接状态 IPC 风暴；同步放宽 DeX 启动超时（Android `OpenDaemonSession` `15s -> 35s`、桌面 `OpenDaemonStream` `20s -> 40s`、服务端 `pendingCtrl` `15s -> 30s`、`launchDaemonSession` `45s -> 65s`）。
  - 优化 `daemonDesktopOpen`、`daemonCopiesBroken`、`repairDaemon`、`scrcpy.FindCachedServer`（补充 `bin/` 目录查找）与 `writeLogs`（在**保存日志…**中输出 `[errors]` 段落），在回退虚拟桌面时保留原生 DeX 原始错误记录并提升跨版本 OTA 更新后的守护进程文件自愈能力。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.16` / MyGo-UI `v0.1.3` / MyGo-Helper `v0.1.1` / MyGo-Network `v0.2.1` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-26`）。

## v0.4.1（2026-12-25）

- **Android 运行态隔离与手机服务匹配加固**：
  - 在 `cmd/androfuse/main.go` 与 `internal/gui/app.go` 中严格隔离 `gui.App.Start()`，确保 `runtime.GOOS == "android"` 时绝不启动桌面端组网、EasyTier MyGo 注册、ADB、虚拟机或伴侣健康轮询协程；Android 端的网络管理、服务注册与电源生命周期完全由 `internal/androidhost.Host` 独占负责，彻底修复 Android 伴侣在 EasyTier MyGo 中被桌面循环误覆盖为 `kind: "pc", name: "localhost"` 进而导致桌面端显示离线与 DeX 失败的问题。
  - 加固 `internal/mesh/assistant.go`（`selectPhoneService`、`Phones`、`ResolvePhoneByNodeID`）：扫描全部 `peer.Services` 并优先匹配 `meta["kind"] == "phone"`，保留 `peer.DisplayName` 避免回退 `"localhost"`，且对已配对设备（按 `NodeID` 匹配并通过固定 TLS 证书指纹校验）绝不因历史残留的 `kind == "pc"` 元数据丢弃其覆盖网路由。
- **操作系统动态空闲端口（`endpoints.ListenDynamicTCP`）与抗端口冲突故障切换**：
  - 移除 Android 伴侣（`Server.ListenDynamic`）与 Windows 桌面（`desktopServicePort`）对固定哈希端口区间（`20000–48999`）的依赖，全面改用 `MyGo-Network/endpoints.ListenDynamicTCP`：优先复用上次保存且仍空闲的动态端口，若端口被其他应用占用则自动回退 `:0` 由系统分配全新空闲端口，落盘持久化并即时通过通道一（`EasyTier MyGo` `ServiceRegistration`）、通道二（`peerdisc.FormatMeshHostname("af", nodeHex, port)` → `af-<16hex>-<4hexport>`，同时兼容解析旧版 `AF-p-<16hex>` 主机名）与通道三（认证后 `AdvertisedEndpoints` 及局域网 mDNS）广播真实监听端口。
  - 优化 `companionRoutes` 与 `findCompanion` / `findCompanionOnRoutes`：当通道一、通道二或通道三局域网 mDNS 实时通告的动态端口与旧缓存 `b.Port` 不同时，优先尝试实时动态端口路由；且在其他候选路由或端口尚未试尽前绝不因旧端口命中其他应用的 `companion.ErrFingerprint` 而提前中止，连上真实伴侣后自动更新本地缓存端口。
- **零轮询事件驱动 `bridge.Manager`、Android 极致后台省电与统一三通道设备发现（`peerdisc` + `landisc`）**：
  - 删除 Android 端 4 秒 `runAssistantLoop` 定时器与桌面端 3 秒桥接轮询，统一接入 `MyGo-Network v0.2.1` `bridge.Manager`（`OpWatch` 事件流 + `arbitrator.ManagerHook`），同步更新 `MyGoIdentityProvider.kt`（10 分钟 `MyGoIdentityConsensus` 冷却缓存）、`MyGoBridgeClient.kt`（`attachLifecycle`、`wake()`、`close()`）与 `Power.kt`（将 `foregroundChanged` 生命周期事件转发至 `Host.SetForeground`）。
  - 实现按角色分级的 Android 后台省电策略：伴侣运行且开启**后台待机**时采用 `bridge.BackgroundPassiveInbound`（零后台定时器、切入后台后关闭 `OpWatch`、空闲期零 `AcquireLease`，仅在 `bridge.DataplaneNeedsInboundForward` 为真时保持用户态 `ListenInbound` 与服务注册待命）；关闭后台待机或停止服务时采用 `bridge.BackgroundSuspend`（回收桥接会话、暂停通道二并调用 `CloseBridge()` / `unbindService`）。Android 端（`"androfuse-stream"`）与桌面端（`"androfuse-session"`）均严格仅在活跃画面流、隧道或文件传输期间按需持有唤醒租约并在结束时立即释放。
  - 集成 `MyGo-Network/peerdisc.Engine` 与 `MyGo-Network/landisc`（`_mygo._tcp.local.` 通道三局域网 mDNS）：Android 伴侣严格仅在前台可见时开启局域网 mDNS 广播（退入后台立即发送 `TTL=0` 离线包并关闭 UDP 套接字，零后台多播耗电）；Windows 桌面端在**我的手机**、**+ 添加手机**、**设置 › 网络**（每个已连 EasyTier MyGo 共享网络、内置 EasyTier 网络及局域网发现区块正下方均列出发现的手机，附带**复制 ID**与**配对并连接 / 连接**按钮）以及输入 `4×4 NodeID` 时按需并发查询通道一、通道二与 `<450ms` 通道三局域网设备（`peerdisc.ResolveNodeID` `Refresh: true`）。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.16` / MyGo-UI `v0.1.3` / MyGo-Helper `v0.1.1` / MyGo-Network `v0.2.1` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-25`）。

## v0.4.0（2026-12-25）

- **Windows 桌面与 Android 伴侣统一 4×4 `NodeID`**：
  - 将随机 8 位组网设备标识全面升级为来自 `MyGo-Network/nodeid` 的确定性统一 **`4×4` `NodeID`**（标准 16 位十六进制，格式化显示为 `xxxx xxxx xxxx xxxx`），覆盖 `internal/mesh`、`internal/adb`、`internal/companion`、`internal/localapi`、`internal/androidbridge`、`internal/androidhost` 与 `internal/gui`。
  - 确保 `mesh.Hostname` 严格不超过 EasyTier 32 字节 UTF-8 上限且绝不截断多字节字符（`AF-p-<16hex>` 搭配安全截断的设备名），同时 `mesh.ParseHostname` 与 `mesh.SameDevice` 保持向后兼容 `<= v0.3.4` 旧节点的 8 位设备 ID。
  - 原地平滑升级已配对手机与电脑记录（`UnifiedDevice`、`CompanionBinding`、`PairedComputer`、固定 TLS 证书指纹与旧版监听端口兼容），从 `v0.3.4` 升级无需重新配对。
- **Android 伴侣原生桥接（`internal/androidbridge` 与 `internal/androidcore`）**：
  - 新增 `MyGoCertAllowlist.kt`（内置经核验的官方 SHA-256 签名证书白名单）、`MyGoIdentityProvider.kt`（导出 `${applicationId}.mygo.netid` ContentProvider，支持 `queryIntentContentProviders` 与 `GET_PROVIDERS` 双重发现、带 `Binder.clearCallingIdentity()` 的无锁 IPC、严格绑定本机 `selfAndroidId` 的双向 `Earliest-Timestamp Wins` 共识、`onConverged` 推送及 `onActivityResumed` 刷新）、`MyGoBridgeClient.kt`（经 Binder `Os.socketpair` FD 连接 `com.yuanzhe.easytiermygo.BridgeService`）、`MyGoNetworkSnapshot.kt`（适配 Android 11+ `targetSdk 36` 的 `ConnectivityManager` 链路快照）与 `<queries>` 清单声明。
  - 接入 `nodeid.RegisterAndroidProvider`、`bridge.RegisterPlatformDialer`、`netaddr.RegisterInterfaceProvider` 以及无需重启伴侣的运行期 `NodeID` 热更新（`Host.OnNodeIDConverged`）。
- **EasyTier MyGo App 组网助手、`arbitrator` 重复组网去重、Tailscale 协同与统一三通道架构**：
  - 集成 `MyGo-Network/bridge` 与 `MyGo-Network/arbitrator`（PC 与 Android 端默认开启 `UseAppAssistant`）：注册 `"androfuse"` 服务（`AppID: "com.yuanzhe.androfuse"`），在活跃期持有 `"androfuse-session"` / `"androfuse-standby"` 租约，并在 EasyTier MyGo 已接入相同 `PublicNetID` 网络时自动暂停重复的内置 `androfuse-core` EasyTier 实例（断开后经 3 秒防抖自动恢复独立连接）。
  - 通过 `mesh.BridgeForwarder`（`127.0.0.1:<随机端口>` → `bridge.OpenSOCKS5`）与 `Server.ServeBridgeListener`（`bridge.ListenInbound`）全面打通内核 TUN 及用户态 / Android 非 VPN（与 Clash 共存）模式，使 **Samsung DeX、独立应用窗口、手机屏幕镜像、音频、剪贴板与伴侣文件协同**可在 **EasyTier MyGo 的 EasyTier 与 Tailscale** 网络上无缝运行。
  - 补齐通过 IP / 主机名（`.local`、`*.ts.net`、`*.et.net`、`*.mygo.internal`）/ URL（`http://`、`https://`、`tcp://`、`tls://`、`androfuse://`）与 4×4 `NodeID` 的直连能力，以及认证后自动双向交换代理纯净 `AdvertisedEndpoints`（自动过滤 Fake-IP `198.18.0.0/15`、蜂窝 CGNAT、本地化 Hyper-V 虚拟交换机、EasyTier 融合哨兵 `100.100.100.x` / `fd4d:7947:6f00::/48`、裸 DNS 区域后缀与本机自身 IP，且在本地启用 EasyTier MyGo 时仍广播通用 Tailscale/EasyTier IP 与主机域名以兼容独立对端），并在启动加载时自动清理历史残留的无效缓存端点。
  - 扩展 `Server.handlePair` 支持经核验的组网助手覆盖网与私有局域网发起配对（非本地路由强制要求 TLS 1.3 `UseSAS: true` 会话绑定），严格拒绝 Fake-IP、未核验运营商 CGNAT、融合哨兵与公网 WAN 地址。
- **Windows 桌面与 Android 伴侣网络界面与双语本地化**：
  - 在双端网络界面新增统一 4×4 `NodeID` 展示与复制按钮、**通过 EasyTier MyGo 组网助手接入**开关、实时连接状态胶囊、Android 非 VPN 共存模式标识、共享 EasyTier 与 Tailscale 网络清单、单网络**已由组网助手接管**徽章以及只读的代理纯净本机可用地址胶囊，同步更新中英文词条（各 `705` 条）。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.16` / MyGo-UI `v0.1.2` / MyGo-Helper `v0.1.1` / MyGo-Network `v0.1.4` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-25`）。

## v0.3.4（2026-12-24）

- **ADB 与伴侣增强协同功能对齐（守护进程协议 5）**：
  - 将 UID 2000 增强协同守护进程协议版本由 `4` 升级至 `5`（`companion.DaemonProtoAppAudio`），使桌面端在伴侣模式下能准确识别手机守护进程是否已支持按应用 UID 独立音频隔离。
  - 在 `daemonAppOpen` 中按 `DaemonProto >= 5` 门控独立应用窗口音频：新守护进程与 ADB 一致启用按应用 UID 隔离音频，尚未升级的旧版守护进程显式关闭应用音频采集，绝不回退到全局 `REMOTE_SUBMIX` 劫持手机扬声器或蓝牙播放。
  - 更新 `phoneNeedsAction`、`independentScreenReady`、`syncCompanion`、`ensurePhoneReady`、`waitDaemonReady` 与 `EnsureEnhancedAndRun`，在 USB 或 Wi-Fi ADB 可达时自动完成守护进程升级（修复伴侣 APK 更新重启后的竞态提前返回问题，并避免**增强 Wi-Fi 安全性**在守护进程升级完成前过早关闭无线调试）。
  - 为伴侣模式补齐原生 Samsung DeX 实时窗口分辨率缩放（`TX_RESIZE_DEX` / `daemon.dex.resize`），两端统一启用 Android 虚拟桌面实时缩放，并将伴侣手机卡片与 ADB 卡片在视觉与操作上完整对齐（实色卡片外观、正常连接绿点状态、卡片操作栏补齐摄像头与发送文件按钮，以及旧版守护进程更新提示与菜单项）。
- **窄窗口界面排版修复**：
  - 修复**我的手机**页面顶部 `homeHero` 在窄窗口（`520–600 px`）下左侧中文标题与副标题被工具栏按钮挤压成单字竖排的问题：按实际侧栏/图标栏宽度计算内容区宽度，低于 `720` DIP 时将标题与工具栏改为上下堆叠并为标题固定单行显示。
  - 同步修正 `phonesSection` 列数计算、为卡片操作栏 `phoneActions` 增加自动换行，并让顶部通知卡片 `noticeCard` 在窄窗口下自动将操作控件折行堆叠。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.15` / MyGo-UI `v0.1.1` / MyGo-Helper `v0.1.0` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-24`）。

## v0.3.3（2026-12-23）

- **独立应用窗口按应用独立分流音频**：
  - 将 `androfuse-app-server.jar`（`server/appdisplay/AppDisplay.java`，由 `tools/builddex/appserver.go` 接入 `Server.java`）中的全局 `REMOTE_SUBMIX` 音频采集替换为 Android 13+ 上的按应用 UID 动态 `AudioPolicy`（`MIX_ROLE_PLAYERS`、绑定目标 `AF_PACKAGE` 用户 0 UID 的 `RULE_MATCH_UID` 与 `ROUTE_FLAG_LOOP_BACK`）。
  - 在 Windows 上打开独立应用窗口（例如 Chrome）时，现在仅将该应用自身的声音路由到电脑播放，手机上同时运行的其他应用（例如 Apple Music）继续正常从手机扬声器或蓝牙设备输出；同时支持多开多个独立应用窗口各自持有互不冲突的 UID 策略，并在关闭窗口或虚拟显示失效时立即注销 `AudioPolicy`（`unregisterAudioPolicyAsyncStatic`）。
  - 在 Android 11–12（或动态 `AudioPolicy` 不可用）上，独立应用窗口会优雅禁用音频采集（返回 `0x00000000`），绝不回退到全局 `REMOTE_SUBMIX` 劫持手机或蓝牙声音；手机屏幕镜像与桌面模式（`Samsung DeX` / `Android 桌面模式`）保持原有全机音频转发行为。
  - 同步更新 `internal/scrcpy/appdisplay.go` 与 `server/dexhelper/src/com/androfuse/dexhelper/Daemon.java` 中锁定的 `androfuse-app-server.jar` SHA-256 摘要，并补充离线单测（`TestAudioLoopDisabledStreamClosesCleanly`）与 Android 13+ 真机测试（`TestLiveIsolatedAppAudio`）。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.15` / MyGo-UI `v0.1.1` / MyGo-Helper `v0.1.0` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-23`）。

## v0.3.2（2026-12-23）

- **横屏视频自适应窗口与旋转逻辑修复**：
  - 将 `scrcpy.LaunchConfig.OnSession` 与 `SessionStats.LastClientResized` 接入 `SessionWindow`，使独立的**独立应用窗口**、**手机屏幕镜像**与**摄像头**窗口在收到设备或应用触发的方向切换（`client_resized=false`）时，自动在所在显示器工作区内居中调整窗口宽高比，彻底修复视频类应用全屏横屏播放时「竖屏里套横屏、上下超大黑边」的问题。
  - 检测到应用或手机主动旋转时立即取消待发的旧方向缩放定时器、在窗口自适应期间抑制回弹 `s.Resize`、忽略解码管线中旋转前的尾帧，将远端尺寸计算改为保比例且区分横竖屏上限的 `fitRemoteSize`（横屏 `2560×1600` / 竖屏 `1600×2560`），让弹出独立窗口（`PopOut`）与初始开窗尺寸遵循当前画面方向，并在独立应用窗口 `⋯` 菜单中补充**旋转**操作（`rotateAppWindow`）。
- **修复桌面端与手机端滚动界面定时刷新回到顶部的问题**：
  - 移除 Android 伴侣最外层导致整页重建的 `ui.Dynamic` 包裹，并将 Android 伴侣（`companion-scroll`）及 Windows 桌面端所有可滚动区域（侧边栏 `side-scroll`、`+` 选择器 `picker-list` / `apps-grid`、我的手机 `home-scroll`、应用库 `apps-scroll`、协同页面 `share-scroll`、设置 `set-nav` / `set-page`、添加手机与激活弹窗 `wiz-scroll` / `act-scroll`、全局搜索 `search-list` 及托盘快捷面板 `tray-scroll`）统一单次挂载于响应式内容块外并通过 `MyGo-UI` `reactive.ScrollRegistry` 持久保留滚动位置。
  - 在后台轮询期间保持已打开弹窗与表单输入焦点不被打断（网络配置表单 `netForm`、无线配对码输入框、高级连接输入框以及手机端组网与重命名编辑器），同时对无可见变化的 EasyTier 组网轮询、伴侣健康检查、虚拟机状态刷新以及手机端守护进程/端口/网络回调跳过无效重绘。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.15` / MyGo-UI `v0.1.1` / MyGo-Helper `v0.1.0` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-23`）。

## v0.3.1（2026-12-23）

- **内嵌 EasyTier 升级至 v2.7.2**：将内置的用户态（`no_tun`）跨网络组网引擎（`easytier-ffi`）从 `v2.7.1` 更新至正式版 `v2.7.2`，包含上游针对含大写字母主机名误报离线与重复重连、TCP/KCP 代理连接及时释放、空闲内存与离线节点重试开销优化以及握手/会话安全加固的多项修复（同时将 `sha2` 更新至 `0.11.3`）。
- **新增用户指南与全套文档重写**：新增面向普通用户的双语[用户指南](user-guide.md)，并全面重写与整理根目录 `README.md` 及 `doc/en-us/`、`doc/zh-cn/` 下的系统架构、线协议、平台说明、开发指南、上游契约、许可证声明、单包单行模块索引与术语对照表。
- **已核对上游版本**：Go `1.27.5` / MyGo `v1.0.0-beta.15` / MyGo-UI `v0.1.1` / MyGo-Helper `v0.1.0` / Rust `1.99.1` / EasyTier `v2.7.2` / `scrcpy-server` `v5.0.1`（`2026-12-23`）。

## v0.3.0（2026-12-23）

- 原生应用库与快捷面板共享设备选择、收藏、最近使用和已开窗口。新配置默认独立开窗，保留旧用户偏好。固定 Go 1.27.5、MyGo `v1.0.0-beta.15`、MyGo-UI `v0.1.1` 和 MyGo-Helper `v0.1.0`。
- 支持普通虚拟显示的手机在亮屏解锁时无需伴侣即可打开应用窗口。符合条件的 Android 14+ 手机在伴侣配对核码时一并确认息屏权限。协议 4 新增手机端关联，USB、加密 Wi-Fi ADB 与伴侣共用应用窗口策略。配对保留无线调试设置。AppGuard 不发起屏幕电源操作。
- 可选的「增强 Wi-Fi 安全性」会在确认伴侣能独立连接、无线任务结束后关闭无线调试。应用库、设备页和托盘共享连接状态。允许画面共享后，托盘也可通过伴侣截图或让手机休眠。
- 伴侣新增授权剪贴板文本、通知快照与内联回复、双向收件箱传输以及批次控制。Rust ABI 保持 6，锁文件更新 `snow` 至 0.10.3 和 `serde_json` 至 1.0.157。验收范围见[平台记录](platform-notes.md)。
- Windows 快捷方式绑定单台手机及应用。手机可选择一个只读共享目录。收件箱上传可在内存保留的五分钟内从已确认偏移继续。通知同步需为本次会话主动开启。

## v0.2.6（2026-11-30）

- **已配对手机用增强协同取代无线调试**：开启了增强协同的手机只走 USB 数据线或伴侣与 UID 2000 守护进程，AndroFuse 不再自行连接无线调试（`mayUseWirelessADB`）；移除三选一的无线连接策略设置。开启增强协同时优先引导插 USB 线；若用户改为临时开启无线调试完成一次激活，守护进程运行后 AndroFuse 会重新将其关闭（`adb_wifi_enabled 0`）。已开启增强协同的手机不再提示配对无线调试；未安装伴侣的手机仍可在「添加手机 › 高级」中使用无线调试。
- **守护进程功能级别 2**（`Daemon.java` `PROTO 2`、`companion.DaemonProtoAV`）：会话可传输手机声音（原始 PCM，中继线路不传），并可传输手机摄像头与麦克风；三星原生 DeX 桌面在画面流结束后保留 30 秒，下一次 DeX 会话直接恢复，关闭窗口则立即结束（`daemon.dex.drop`）；拔掉 USB 后守护进程接管 adb 启动的 DeX 辅助进程（`attach:<token>:<port>`），同一桌面经增强协同继续；守护进程可按请求关闭无线调试（`adb.wireless_off`，绝不开启）；可从电脑恢复它的 scrcpy-server 或辅助程序副本（`daemon.file`，只接受锁定的原始文件），并在没有 adb 时安装伴侣更新（只接受伴侣自身包名与签名）。
- **增强协同画面流更快**：伴侣直接接管守护进程的 socketpair 描述符（`net.FileConn`），每条流少一跳本地套接字和两个拷贝线程；会话复用状态查询所用的连接，控制流与音频流并行建立。
- **伴侣**：增强协同运行时显示「不需要无线调试」并提供「关闭」按钮，并说明手机重启后需用 USB 连接一次。

## v0.2.5（2026-11-28）

- **应用选择器（`+`）名称与图标可靠性修复**：
  - 在应用选择器中新增「**重新获取应用**」按钮（`fetchApps`）：手动刷新时优先尝试 ADB（在线时）再走伴侣端并重新下载全部图标，自动拉取在上次尝试后至少间隔 20 秒重试。
  - 当 `dex.ListAppsWithIcons` 失败而回退到仅含包名的 `ListLaunchableApps` 时，通过 `withCachedDetails` 与已有缓存合并，不再覆盖已缓存的应用名称与图标；当超过四分之一的已缓存应用缺少图标时自动触发伴侣端刷新。
  - 获取失败时直接在选择器中显示提示（不再无限转圈），并将完整错误记入「保存日志」。

## v0.2.4（2026-11-27）

- **Windows 安装包恢复可用**：安装包现在在 `androfuse.exe` 旁附带固定 SHA-256 的 `scrcpy-server-v5.0.1`，并能找到 `bin/androfuse-dex-helper.jar`（缺少任一项构建即失败）；0.2.3 安装版无法显示手机画面，也无法激活增强协同。
- **增强协同守护进程自动修复**：直接 ADB 会话与一次性辅助命令使用各自的副本（`androfuse-scrcpy-session.jar`、`androfuse-dex-tool.jar`），不再删除或替换守护进程锁定的文件；守护进程副本缺失、过期或被改写时桌面端会重启它（`dex.DaemonOutdated`），scrcpy-server 崩溃时 `daemon.open` 会重试一次。
- **手机休眠时应用窗口保持刷新**：AppGuard 不再关闭手机面板电源（这会冻结窗口，并可能让屏幕无法点亮）；窗口关闭时让仍处于锁屏的手机重新休眠；每次采集重置或 flex 缩放后对应用显示重新上电（`cmd display power-off` / `power-reset`），卡顿守护在窗口无响应时请求新的编码会话，修复了需要锁屏再解锁才出现画面的空白窗口（三星 One UI）。
- **移动网络**：组网 TCP 走 EasyTier 的 KCP 代理；省电模式保留对称 NAT 打洞；慢速链路上的应用窗口缩放时不超过链路尺寸上限。
- **伴侣**：默认开启后台待机，提醒把电池设为「不受限制」，并在手机上显示和编辑电脑上的网络名称；移除只能观看的屏幕共享回退（MediaProjection、无障碍服务）。
- **修复**：每台手机复用一条 `adb forward`（此前会不断累积）；更新前先停止 adb 和安装目录中的进程（"Access is denied"）。

## v0.2.3（2026-11-27）

- **独立应用窗口物理息屏保活与双层「有限返回」（`AppGuard.java`、`internal/dex/appguard.go`）**：
  - 新增 UID 2000 `AppGuard` 守护进程监控每个 `SessionModeApp` 虚拟显示（`display_id > 0`）：免 Root 持有 `PARTIAL_WAKE_LOCK` 与绑定该虚拟屏的 `SCREEN_BRIGHT_WAKE_LOCK | ACQUIRE_CAUSES_WAKEUP`（`PowerManager.newWakeLock(int, String, int)`）并刷新 `IPowerManager.userActivity(displayId, ...)`；通过 `DisplayManager.DisplayListener` 感知物理主屏 `Display 0` 熄屏后唤醒虚拟屏（`cmd power wakeup --display-id <id> --restore-wakelocks`），在独立 `DisplayGroup`（`> 0`）下保持主屏 `Display 0` 熄灭，在共享 `DisplayGroup 0` 系统下回退通过 `SurfaceControl.setDisplayPowerMode(POWER_MODE_OFF)` 熄灭物理面板并在退出时恢复，使独立应用窗口可持续交互。
  - 实现双层「**有限返回**」与纯净应用标题栏：从 `SessionModeApp` 工具栏、菜单与快捷键中移除主页、最近任务和旋转按钮（在任意宽度下始终保留有限返回按钮），在控制流与 `Daemon.java`（`pumpCtrlForAppSession`）拦截 `KeycodeHome` / `KeycodeAppSwitch`，返回前综合检测 Activity 任务栈与预测性返回回调（主页面拦截并轻提示「已在应用主页面」），并在旧应用意外关闭根任务时通过 `ITaskStackListener` 自动拉回，避免黑屏。
- **增强协同流式应用图标与独立应用头像（`Daemon.java`、`Daemon.kt`）**：
  - 将 `TX_LIST_APPS` 改为经 `Os.socketpair` `ParcelFileDescriptor` 流式传输完整 UTF-8 应用清单与 `96x96` PNG 图标，绕开 Android Binder 1 MB 事务上限，并支持按桌面已缓存列表过滤（`known_icons` / `--skip-icons`）及复用 One UI `--resume` 防崩溃恢复逻辑；桌面端检测到无图标旧缓存时自动补拉图标。
  - 对 `mesh:<devID>` 缓存目录名执行 Windows NTFS 安全转义（`sanitizeCacheKey`），并在 `mergeMeshRememberedLocked` 合并真实硬件哈希时迁移已缓存图标。
  - `SessionModeApp` 在侧栏与窗格标题栏（`sessionIcon`）始终展示真实应用图标（支持后台加载完成后自动补绘）或应用首字/应用徽标，绝不再退回显示手机品牌头像。
- **侧栏单加号简化与双端互助配对引导**：
  - 移除侧栏重复的「添加手机」入口（`internal/gui/shell.go`），只保留顶部单一 `+` 选择器并为其内置一键「添加手机…」入口。
  - 在仅配对增强协同或仅配对无线 ADB 的手机卡片上显示温和的互助配对提示条，并在每台手机（在线/离线）卡片 `⋯` 菜单中提供手动「配对/重新配对增强协同…」与「配对/重新配对无线调试 (ADB)…」选项（配套 `OpenPairADBModal` 与 `RepairMeshCompanion`）。

## v0.2.2（2026-11-27）

- **增强协同（Companion）配对与会话安全加固（`INV-07`、`INV-09`）**：
  - 新增基于 TLS 1.3 `ExportKeyingMaterial` 的会话绑定 6 位校验码（`DerivePairSAS` / `RequestPairingSAS`），配合手机端乱序三选一数字确认按钮（`AnswerPairChoice`，通知正文隐藏校验码、过滤 `ClientName` 控制字符与换行注入、连续失败自动冷却）以及 `@androfuse-companion` 内核 `SO_PEERCRED` UID 校验。
  - 将配对令牌从 40 位升级为 160 位（32 字符）密码学随机串（`GeneratePairingToken`），移除硬编码兜底令牌，限制未鉴权并发握手数（32）与鉴权前单行帧上限（`8 KiB`），并增加按源 IP 维度的认证失败限流。
  - 将 `daemon.open`、`daemon.ctrl` 与 `apps.list` 统一纳入手机端 `ScreenShare` 开关门控，将 `daemon.ctrl` 控制通道绑定至发起电脑的令牌摘要；关闭 `ADBBeacon` 时在 `status.get` / `pair.res` 中一并脱敏 `WirelessADBPairPort` 与 `WifiIPv4` 并为配对端口设置 3 分钟 TTL；阻止远端 `mesh.join` 静默覆盖已加入的其他网络；`Daemon.java` 对 `/data/local/tmp` 助手与服务端 JAR 强制执行 `chmod 600` 与启动前 SHA-256 完整性锁定。
- **修复应用内更新无法自动退出并重启的问题（`internal/gui/update.go`）**：`InstallUpdate` 现在在替换文件前先安全停止内置 `platform-tools/adb.exe` 并暂停设备轮询，在更新完成后设置 `App.quitting = true`，避免关闭到托盘拦截窗口关闭事件，确保 `mygo.App.Relaunch()` 顺利退出并重启至新版本。

## v0.2.1（2026-11-27）

- **零配置托管 ADB（`internal/adb` 与发行打包）**：Windows 发行包现在将官方 Android Platform Tools 随附于 `resources/windows/platform-tools/`（含 `NOTICE.txt` 且与 `bin/` 隔离），同时桌面端通过 `adb.FindClient` 与 `adb.InstallPlatformTools` 在普通用户电脑缺少 ADB 时自动经 Google HTTPS 下载并安全校验（防 Zip-Slip）解压；主页在工具就绪时保持安静，仅在缺失或下载中显示清晰提示与重试入口。
- **免 ADB 跨网络首次配对与事后无损合并（`PairMeshPhone`）**：新增 `PairMeshPhone` 与 `rememberMeshPhone` / `mergeMeshRememberedLocked`，使已加入 EasyTier 组网且尚未插线的手机可直接经组网发起首次配对，手机端弹出 `IMPORTANCE_HIGH` 悬浮通知（`Power.showPairNotification`）并随 `PairResponse` 返回身份与实时状态，桌面先记入临时 `mesh:<devID>`，日后连上 ADB 时无损合并为真实硬件哈希（`ro.serialno`）。
- **手机端 ADB 状态反馈与按需一次拉起增强协同**：新装伴侣按 `PermDefaultsV2` 默认开启遥测、无线调试信标与移动网络投屏；`Power.kt` 上报 `USBDebugOn`、`WirelessDebugOn` 及 NSD 发现的 `_adb-tls-pairing._tcp` 配对端口（`WirelessADBPairPort`），`tunnel.open` 支持连接与配对双重端口转发；桌面通过静默连接或实时轮询的「开启增强协同」弹窗（`EnsureEnhancedAndRun` / `ActivatePairAndBootstrap`）一次引导拉起 `dex.StartDaemon`。
- **面向普通用户的界面与文案重制**：重构精简主页（「我的手机」标题栏、USB 授权提示、免裸 IP 的自动「发现的新手机」区域），新增侧栏「添加手机」与三标签添加向导弹窗（USB / 同 Wi-Fi 免输 IP 配对 / 跨网络组网及可折叠高级连接，`internal/gui/wizard.go`），配对等待卡片支持取消，将本机技术概览收纳到「设置 › 关于与更新」，并全面重写 604 条 `en` / `zh-Hans` 消费级交互文案。
- **已知边界与已核对上游**：Android 伴侣真机端到端配对实测（`Power.kt`）与 CI 打包流水线随本次标签发布验证。已核对上游版本：Go `1.27.4` / MyGo `v0.10.0` / Rust `1.99.1` / scrcpy `v5.0.1` / EasyTier `v2.7.1` / Kyokai `v0.8.1`（核对日期 `2026-11-27`）。

## v0.2.0（2026-11-27）

- **UID 2000 常驻增强协同守护进程（`INV-01`、`INV-03`）**：新增 `server/dexhelper` `Daemon.java`、`Daemon.kt` 与 `AndroFuseDaemonProvider`，通过内核 UID 校验的作用域 `IBinder` 交接（`getContentProviderExternal`）、`ADD_TRUSTED_DISPLAY` 探测、`Os.socketpair` `ParcelFileDescriptor` 零拷贝通道（`TX_ECHO_FD`）及 `linkToDeath` 自动重连，在免无线调试下经 Companion TLS 1.3 提供完整交互式手机镜像、三星原生 DeX（`dex:1920x1080/160` / `FlexDisplay`）与无边框独立应用窗口（`start_app` + `apps.list` / `TX_LIST_APPS` + 分设备 `icon-cache/<hwHash>/apps.json`）。
- **桌面端连接策略与无感自动切换**：在「设置 › 手机与画面」新增连接策略（`both_adb`、`both_companion`、`companion_only`）与自动切换开关，支持切到 5G 时快速切换至 Companion、`both_adb` 下回 Wi-Fi 后自动升回健康 ADB，并在会话窗口顶部显示状态条与手动重连按钮。
- **完整手机状态上报与自愈引导**：`status.get` 新增上报 `wifi_ipv4`、`wireless_adb_port`、`app_version`、`app_build_hash`、`companion_port`、`standby_running`、`accessibility_on` 与 `daemon_*`；`Power.kt` 在 Wi-Fi 切换时重启 `_adb-tls-connect._tcp` NSD 发现；桌面端支持跨子网感知动态无线调试端口（辅以限频 `adb.FindWirelessPort` 回退探测），并在安装包哈希不一致或增强协同未激活时按需至少拉起一次 ADB 完成自愈安装与引导。
- **局域网直连优先与 5G 中继低积压视频管线**：`companionRoutes` 优先尝试 `WifiIPv4` / `Endpoint` 局域网直连 TLS 1.3 TCP 再回退 EasyTier 组网转发（`isMeshRoute`）；`companionStreamProfile` 按实际链路适配码率、分辨率与编码（5G 中继路径降为 `1.0–1.5 Mbps` / `960`px 或 `1280×720` 并优先硬件 H.265）；`tuneVideoConn`、`Daemon.java` 与 `Daemon.kt` 将视频 Socket 收发缓冲限制为 `64 KB`、拷贝缓冲限制为 `32 KB`，消除多秒队列积压。
- **已知边界与已核对上游**：在带宽受限的 5G 公网中继下执行全屏动画时仍可能短暂降帧，基于拥塞反馈的动态码率调节留待后续版本实现。已核对上游版本：Go `1.27.4` / MyGo `v0.10.0` / Rust `1.99.1` / scrcpy `v5.0.1` / EasyTier `v2.7.1` / Kyokai `v0.8.1`（核对日期 `2026-11-27`）。

## v0.1.0（2026-11-26）

- **原生桌面端与核心库（`windows/arm64` 与 `windows/amd64`）**：基于 `GPL-3.0-only` 构建统一的 Go（`1.27`）、MyGo（`v0.10.0`）与 Rust 2024（`core/androfuse-core`，C ABI v6）应用，配套 Ed25519 辅助程序包签名（`tools/sign`）、MyGo 签名更新配置与原生 PE 机器码校验（`tools/checkpe`）。
- **Media Foundation 硬解与音频管线**：零分配 DXVA/D3D11 H.264/HEVC NV12 视频解码直连 `ui.Bitmap.UpdateYUV`、WASAPI 共享模式 PCM 播放与麦克风采集（`androfuse_mic_*`）、PNG 截图及零重编码分片 MP4 录制。
- **三星原生 DeX、手机镜像、独立应用窗口与摄像头**：基于 `SemWifiDisplayConfig` 的原生 DeX 回环（`server/dexhelper`、UHID 键鼠/滚轮交互、动态缩放、脱离 ADB 会话的宽限期热切换 `Reattach`）、并发手机镜像、带真实应用图标的无边框独立应用窗口（支持跳过 One UI 动态图标崩溃并恢复列表），以及支持前后置原位切换的手机摄像头串流。
- **Kyokai 风格 V3 桌面界面**：主窗口停靠窗格、分屏视图、免重连弹出与放回、只填地址查找端口连接、`+` 选择器、`Ctrl K` 全局搜索、记住的手机（`devices.json`）、多网络 EasyTier 设置（最多 8 个网络）、托盘分机子菜单，以及由脱敏「保存日志…」兜底的通俗错误提示。
- **内置 EasyTier v2.7.1 组网与伴侣 APK（`arm64-v8a`）**：桌面与 Android 核心均内置用户态 `--no-tun` 组网，支持紧凑 `AF-<p|c>-<id>` 对端过滤与移动端省电模式；可选 ECDSA P-256 TLS 1.3 Android 伴侣端（`AndroFuse-0.1.0-android-arm64.apk`），具备 Keystore 密封身份、多电脑独立配对、后台待机服务、无线调试自动发现/隧道与移动网络下屏幕共享（`MediaProjection`）。
- **内建无头 Android 虚拟机与默认关闭的本机 MCP**：支持按需下载并原生运行 Android 16 虚拟机（`internal/vm`），以及默认关闭、仅绑定 `127.0.0.1` 并支持逐次审批卡片的本地 MCP 控制面。
- **已知边界**：Miracast 接收端因依赖未公开 Windows 接口且触发 `qcwlan8280.sys` 内核蓝屏已全平台隐藏禁用；Windows 11 `x64` / Windows 10 真机验证、物理 USB 拔线复测与 5G 重启后免线方案留待后续版本完成。
- **已核对上游版本**：Go `1.27.4` / MyGo `v0.10.0` / Rust `1.99.1` / scrcpy `v5.0.1` / EasyTier `v2.7.1` / Kyokai `v0.8.1`（核对日期 `2026-11-26`）。
