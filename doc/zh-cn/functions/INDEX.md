# 模块与函数索引

严格采用单包（或单 Crate）单行结构，列出每个模块的职责以及阅读代码时应首先查看的核心类型与入口函数。所有导出符号及非平凡声明均在源码中附有函数说明层（Function Explanation Layer）文档注释（首句说明用途，并按需附带 `Inputs:`、`Returns:`、`Side effects:` 与 `Notes:`）。

| 包 / Crate | 职责 | 关键符号 |
|---|---|---|
| `cmd/androfuse` | 统一 MyGo 原生图形界面入口、单实例锁、URL 协议与桌面快捷方式分发 | `main` |
| `cmd/androfuse-svc` | 同用户无头引擎命令行入口（`version`、`check`、`probe`、`run`） | `main`、`runFullProbe`、`runDaemon` |
| `internal/version` | 与 `mygo.json` 同步校验的单一产品版本号常量 | `Version` |
| `internal/core` | Rust 核心库 C-ABI v6 加载器、零分配 NV12 环形缓冲、WASAPI 音频播放与麦克风采集 | `Open`、`Lib.Start`、`Lib.SelfCheck`、`Lib.OpenDecoder`、`Lib.OpenAudioPlayer`、`Lib.OpenMicCapture`、`Decoder.PullInto`、`NV12Ring`、`AudioPlayer`、`MicCapturer` |
| `internal/localapi` | 带 Windows 对端 SID 身份校验的同用户 `AF_UNIX` NDJSON 进程通信服务 | `Listen`、`Server.Serve`、`RecoverLeases`、`Call` |
| `internal/vm` | 采用宿主原生 ABI 按需下载并托管的无头 Android 16 虚拟机管理器 | `NewManager`、`NativeABIForArch`、`DefaultVMRoot`、`ParseCmdlineToolsManifest`、`Manager.Status`、`Manager.Provision`、`Manager.Start`、`Manager.Stop`、`Manager.DeleteManaged` |
| `internal/companion` | 双向认证的 TLS 1.3 NDJSON 伴侣客户端/服务端协议及画面与文件多路传输 | `NewServer`、`PickPort`、`DevicePorts`、`Dial`、`GenerateSelfSignedCert`、`GeneratePairingToken`、`DerivePairSAS`、`RequestPairingSAS`、`SanitizeClientName`、`SanitizeFileName`、`Client.GetStatus`、`Client.ListAppsWithKnown`、`Client.CaptureScreen`、`Client.SleepScreen`、`Client.PushFile`、`Client.Upload`、`Client.SharedFolder`、`Client.Download`、`Client.Inbox`、`Client.ReadInbox`、`Client.Notifications`、`Client.PhoneClipboard`、`Server.StopStreams`、`Client.RequestContinuity`、`Client.RunDisplayGuard`、`Client.JoinMesh`、`OpenDaemonStream`、`DialDaemonStream`、`Client.SendDaemonFile`、`Client.WirelessDebugOff`、`Client.DropDaemonDeX`、`Client.ResizeDaemonDeX` |
| `internal/androidhost` | Android 伴侣宿主状态、配对核码授权、分级权限管理、收件箱与 MyGo 移动界面 | `New`、`Host.StartServer`、`Host.StopServer`、`Host.SetPermission`、`Host.listInbox`、`Host.readInbox`、`Host.SetStandby`、`Host.Resumed`、`Host.JoinMesh`、`Host.LeaveMesh`、`Host.SetMeshFullSpeed`、`Host.answerPrompt`、`Host.applyWindowConsent`、`Host.revokeWindowConsent`、`Host.AnswerPairChoice`、`Host.PendingPairChoices`、`Host.RotateToken`、`Host.SetWirelessADBPort`、`Host.SetWirelessADBPairPort`、`RenderCompanionView` |
| `internal/androidbridge` | Go ↔ Kotlin Android 系统服务桥接、本地 Binder 守护会话、通知、剪贴板与 SAF 文件夹选择器 | `Capabilities`、`WidgetState`、`Probe`、`UpdateGranted`、`SyncCompanionWidget`、`CurrentWidgetState`、`TouchActive`、`BatteryRestricted`、`OpenBatterySettings`、`ReleaseActive`、`ActiveHeld`、`SetStandby`、`WatchNetwork`、`ADBSettings`、`SharedContent`、`AndroFuseFolderPicker`、`AndroFuseNotices`、`OpenDaemonSession`、`ManageWindowAccess`、`CaptureScreen`、`SleepScreen`、`DropDaemonDeX`、`ResizeDaemonDeX`、`DaemonWirelessDebugOff`、`DaemonSendFile` |
| `internal/androidcore` | 在 APK 中携带并加载 `libandrofuse_core.so` 以及封装 Android Keystore 加密密封的原生模块 | `NewLibrary`、`Library.Load`、`NewVault`、`Vault.Seal`、`Vault.Open` |
| `internal/avbridge` | 手机摄像头本地回环 MJPEG 服务、Windows `MFCreateVirtualCamera` 探测与 PC→Android 音视频上行传输 | `ProbeVirtualCamera`、`NewMJPEGServer`、`MJPEGServer.Start`、`MJPEGServer.PushNV12`、`NewUplinkBridge`、`UplinkBridge.PushMicPCM`、`UplinkBridge.PushCameraJPEG`、`UplinkBridge.StreamMic` |
| `internal/mcp` | 默认关闭的本机回环 MCP 服务（30 分钟短期令牌、白名单、交互审批钩子与紧急停止） | `NewServer`、`Server.Enable`、`Server.EmergencyStop`、`Server.Status`、`Server.ServeHTTP`、`Allowlist`、`Handlers`、`AuditEntry` |
| `internal/mesh` | 内嵌于核心库的 EasyTier v2.7.2 用户态（`no_tun`）跨网络组网客户端 | `NewManager`、`Manager.Start`、`Manager.Stop`、`Manager.Status`、`Manager.Info`、`Manager.PeerIPv4`、`Hostname`、`ParseHostname`、`SameDevice` |
| `internal/bundlesig` | Ed25519 辅助程序包清单签名与校验器（`bundle.json` / `bundle.sig`） | `Sign`、`Verify`、`Manifest` |
| `internal/adb` | 参数数组式 ADB 客户端、隔离副本与按需下载 `platform-tools`、多传输合并去重、mDNS TLS 无线配对及设备探测 | `FindClient`、`DefaultPlatformToolsDir`、`InstallPlatformTools`、`StagePlatformTools`、`Client.ForwardReuse`、`MaskSerial`、`MaskEndpoint`、`MergeDevices`、`UnifiedDevice`、`Client.Devices`、`Client.MDNSServices`、`Client.ConnectTLS`、`Client.PairTLS`、`ProbeADB`、`FindWirelessPort`、`Client.WakeScreen`、`Client.ListLaunchableApps`、`IsNoisyAppPackage` |
| `internal/sysproc` | Windows 下无控制台窗口的子进程启动辅助包（`CREATE_NO_WINDOW`） | `HideConsole` |
| `internal/lease` | 原子写入的 `leases.json` 虚拟显示与端口转发崩溃回收账本 | `Open`、`Store.Acquire`、`Store.Release`、`Store.List`、`Store.RecoverAll` |
| `internal/scrcpy` | `scrcpy-server v5.0.1` 线协议帧处理、经校验的 `AFAPP2` 应用显示会话、输入/音频/剪贴板、MP4 封装器与离线回放样本 | `BuildServerArgs`、`StartADB`、`StartFromConns`、`FindAppServer`、`ManageGrant`、`Session.BasicGeneration`、`Session.WaitDecoded`、`FindCachedServer`、`Session.Resize`、`Session.SetClipboard`、`Session.AttachAudio`、`Session.StartRecording`、`MP4Recorder`、`StartMockFixture` |
| `internal/dex` | Samsung Native DeX 回环调度、宽限期续接、本地化应用图标缓存、`AppGuard` 与 UID 2000 守护进程引导 | `PushAndProbe`、`StartNativeLoopback`、`LoopbackSession.Reattach`、`LoopbackSession.Resize`、`LoopbackSession.HandoffSpec`、`LoopbackSession.Release`、`Recover`、`SelectRoute`、`FormatOneUIVersion`、`EvaluateTruth`、`ListAppsWithIcons`、`StartAppGuard`、`StartWindowGuard`、`StartDaemon`、`DaemonOutdated` |
| `internal/gui` | 保留式 MyGo 应用库启动器、手机选择器、协同共享页、添加向导、设置、托盘快捷面板、桌面快捷方式与 NV12 会话窗口 | `New`、`ApplyTheme`、`RunDiagnostics`、`App.workspace`、`App.OpenShortcut`、`App.launcherPhones`、`App.appGrid`、`App.launchSelected`、`App.sharingPage`、`App.NewTray`、`Tray.panelView`、`SessionWindow`、`SessionWindow.PopOut`、`SessionWindow.Dock`、`EncoderHeadroom`、`SaveNV12AsPNG`、`InputTracker`、`App.LaunchDeX`、`App.LaunchAppWindow`、`App.LaunchCompanionMirror`、`App.LaunchDaemonCamera`、`App.PairCompanionOverADB`、`App.PairMeshPhone`、`App.OpenAddWizard`、`App.InstallUpdate`、`App.ForgetDevice`、`App.fetchApps` |
| `locales` | 英文（`en`）与简体中文（`zh-Hans`）ARB 词条目录及生成的 Go 访问函数 | `catalog_gen.go` |
| `server/dexhelper` | UID 2000 Java `app_process` 设备辅助器（`probe`、`apps`、`serve`、`attach`、`recover`、`appguard`、`daemon`） | `com.androfuse.dexhelper.Main`、`com.androfuse.dexhelper.AppGuard`、`com.androfuse.dexhelper.Daemon` |
| `server/appdisplay` | 手机本地 `VirtualDeviceManager` 串流关联注册、隔离/亮屏应用显示生命周期与按 UID 独立应用音频隔离扩展 | `AppDisplay.enroll`、`ownedGrant`、`interactive`、`create`、`ready`、`allow`、`audioCapture`、`close` |
| `tools/fetchdeps` | 带 SHA-256 校验的 `scrcpy` v5.0.1 二进制/源码包与构建期 `protoc` 下载工具；EasyTier 上游检查器 | `main`、`fetchProtoc`、`runUpstreamCheck` |
| `tools/builddex` | 编译打包 `androfuse-dex-helper.jar` 与 `androfuse-app-server.jar` 的 `javac` + `d8` 构建工具 | `main`、`buildAppServer` |
| `tools/buildapk` | Android `arm64-v8a` 伴侣 APK 构建工具（含 JDK 17 查找、原生 `.so` 校验与 16 KB `zipalign` 检查） | `main`、`ensureGradlewBat`、`findJDK17`、`requireNativeLibs` |
| `tools/sign` | Ed25519 发布密钥生成与 `bundle.json` / `bundle.sig` 清单签名工具 | `main`、`keygen`、`bundle` |
| `tools/checkpe` | 原生 Windows PE 机器码（`0xAA64` / `0x8664`）与 GUI 子系统校验工具 | `CheckDir`、`ExpectedMachine` |
| `tools/icon` | 多尺寸 PNG 与 `.ico` 图标资产渲染工具 | `main` |
| `tools/checkdocs` | `doc/en-us` 与 `doc/zh-cn` 结构镜像一致性校验工具 | `main`、`read` |
| `tools/displayprobe` | 通过 ADB 只读采集显示组、电源组、焦点、锁屏、虚拟设备归属与唤醒锁快照的诊断工具 | `main`、`collect`、`parse` |
| `core/androfuse-core` | Rust 2024 核心库（C ABI v6、主机自检、内嵌 EasyTier 组网、`scrcpy` 帧解析、独立加锁的 MF NV12 解码器、WASAPI 音频/麦克风、参考 Miracast） | `androfuse_abi_version`、`androfuse_start`、`androfuse_call`、`mesh::start`、`mesh::stop`、`mesh::status`、`decoder_for`、`androfuse_decoder_*`、`androfuse_audio_*`、`androfuse_mic_*`、`mf_video`、`wasapi_audio` |
