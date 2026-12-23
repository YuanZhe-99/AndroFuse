# 模块与包索引

| 包 / Crate | 职责 | 关键导出 / 符号 |
|---|---|---|
| `cmd/androfuse` | 统一 MyGo 原生 UI 入口 | `main` |
| `cmd/androfuse-svc` | 无头引擎命令行（`version`、`check`、`probe`、`run`） | `main`、`runFullProbe`、`runDaemon` |
| `internal/version` | 全局唯一版本号（`0.3.0`） | `Version` |
| `internal/core` | Rust 核心 C-ABI v6 加载器、零分配 NV12 环形缓冲与 WASAPI 播放/采集 | `Open`、`Lib.Start`、`Lib.SelfCheck`、`Lib.OpenDecoder`、`Lib.OpenAudioPlayer`、`Lib.OpenMicCapture`、`Decoder.PullInto`、`NV12Ring`、`AudioPlayer`、`MicCapturer` |
| `internal/localapi` | 同用户 AF_UNIX NDJSON 服务（Windows SID 校验） | `Listen`、`Server.Serve`、`RecoverLeases`、`Call` |
| `internal/vm` | 按需下载的轻量无头 Android 虚拟机管理器（`INV-03`、`INV-10`） | `NewManager`、`NativeABIForArch`、`DefaultVMRoot`、`ParseCmdlineToolsManifest`、`Manager.Status`、`Manager.Provision`、`Manager.Start`、`Manager.Stop`、`Manager.DeleteManaged` |
| `internal/companion` | TLS 1.3 加密 Companion NDJSON 协议栈（`INV-07`、`INV-09`） | `NewServer`、`PickPort`、`Dial`、`GenerateSelfSignedCert`、`GeneratePairingToken`、`DerivePairSAS`、`RequestPairingSAS`、`SanitizeClientName`、`SanitizeFileName`、`Client.GetStatus`、`Client.ListAppsWithKnown`、`Client.CaptureScreen`、`Client.SleepScreen`、`Client.PushFile`、`Client.Upload`、`Client.SharedFolder`、`Client.Download`、`Client.Inbox`、`Client.ReadInbox`、`Client.Notifications`、`Client.PhoneClipboard`、`Server.StopStreams`、`Client.RequestContinuity`、`Client.RunDisplayGuard`、`RequestPairing`、`Client.JoinMesh`、`OpenDaemonStream`、`DialDaemonStream`、`Client.SendDaemonFile`、`Client.WirelessDebugOff`、`Client.DropDaemonDeX` |
| `internal/androidhost` | Android 伴侣宿主状态、配对确认、授权管理与 MyGo 移动界面（`INV-09`） | `New`、`Host.StartServer`、`Host.StopServer`、`Host.SetPermission`、`Host.listInbox`、`Host.readInbox`、`Host.SetStandby`、`Host.Resumed`、`Host.JoinMesh`、`Host.LeaveMesh`、`Host.SetMeshFullSpeed`、`Host.answerPrompt`、`Host.applyWindowConsent`、`Host.revokeWindowConsent`、`Host.AnswerPairChoice`、`Host.PendingPairChoices`、`Host.RotateToken`、`Host.SetWirelessADBPort`、`Host.SetWirelessADBPairPort`、`RenderCompanionView` |
| `internal/androidbridge` | Android 系统服务、本地 Binder 事务与桌面小组件状态 | `Capabilities`、`WidgetState`、`Probe`、`UpdateGranted`、`SyncCompanionWidget`、`CurrentWidgetState`、`TouchActive`、`BatteryRestricted`、`OpenBatterySettings`、`ReleaseActive`、`ActiveHeld`、`SetStandby`、`WatchNetwork`、`ADBSettings`、`SharedContent`、`AndroFuseFolderPicker`、`AndroFuseNotices`、`OpenDaemonSession`、`ManageWindowAccess`、`CaptureScreen`、`SleepScreen`、`DropDaemonDeX`、`DaemonWirelessDebugOff`、`DaemonSendFile` |
| `internal/androidcore` | 在 APK 中携带并加载 Android 核心库，提供 Keystore 密封 | `NewLibrary`、`Library.Load`、`NewVault`、`Vault.Seal`、`Vault.Open` |
| `internal/avbridge` | M5 手机摄像头本地 MJPEG 服务、`MFCreateVirtualCamera` 探测与 PC→Android 音频/视频传入 | `ProbeVirtualCamera`、`NewMJPEGServer`、`MJPEGServer.Start`、`MJPEGServer.PushNV12`、`NewUplinkBridge`、`UplinkBridge.PushMicPCM`、`UplinkBridge.PushCameraJPEG`、`UplinkBridge.StreamMic` |
| `internal/mcp` | 默认关闭的本机回环 MCP 服务（TTL 令牌、白名单、紧急停止与脱敏审计，`INV-07`、`INV-08`） | `NewServer`、`Server.Enable`、`Server.EmergencyStop`、`Server.Status`、`Server.ServeHTTP`、`Allowlist`、`AuditEntry` |
| `internal/mesh` | 内置于核心库的 EasyTier v2.7.1 组网客户端（无 TUN，`INV-07`） | `NewManager`、`Manager.Start`、`Manager.Stop`、`Manager.Status`、`Manager.PeerIPv4`、`Hostname`、`ParseHostname`、`SameDevice` |
| `internal/bundlesig` | Ed25519 辅助包签名与校验器（`bundle.json` / `bundle.sig`） | `Sign`、`Verify`、`Manifest` |
| `internal/adb` | 无 Shell `adb` 客户端、内置与按需下载 `platform-tools`、多传输去重聚合、mDNS TLS 无线连接配对与 `--user 0` 设备探测 | `FindClient`、`DefaultPlatformToolsDir`、`InstallPlatformTools`、`StagePlatformTools`、`Client.ForwardReuse`、`MaskSerial`、`MaskEndpoint`、`MergeDevices`、`UnifiedDevice`、`Client.Devices`、`Client.MDNSServices`、`Client.ConnectTLS`、`Client.PairTLS`、`Client.WakeScreen`、`Client.ListLaunchableApps`、`IsNoisyAppPackage` |
| `internal/sysproc` | Windows 下无控制台窗口的子进程 | `HideConsole` |
| `internal/lease` | 原子 `leases.json` 崩溃回收租约账本 | `Open`、`Store.Acquire`、`Store.Release`、`Store.List`、`Store.RecoverAll` |
| `internal/scrcpy` | `scrcpy-server v5.0.1` 线协议、交互控制、音频/剪贴板、MP4 录屏与回放样本 | `BuildServerArgs`、`StartADB`、`FindAppServer`、`ManageGrant`、`grantResult`、`verifiedDisplay`、`Session.BasicGeneration`、`Session.launchApp`、`Session.WaitDecoded`、`FindCachedServer`、`Session.Resize`、`Session.SetClipboard`、`Session.StartRecording`、`MP4Recorder`、`StartMockFixture` |
| `internal/dex` | Samsung Native DeX 调度器（`server/dexhelper` 回环与宽限重连）、应用图标缓存与 `AppGuard` | `PushAndProbe`、`StartNativeLoopback`、`LoopbackSession.Reattach`、`LoopbackSession.Resize`、`Recover`、`SelectRoute`、`FormatOneUIVersion`、`EvaluateTruth`、`ListAppsWithIcons`、`StartAppGuard`、`StartWindowGuard`、`StartDaemon`、`DaemonOutdated`、`LoopbackSession.HandoffSpec`、`LoopbackSession.Release` |
| `internal/gui` | MyGo 保留式应用库、设备选择、协同、向导、设置、托盘面板和 NV12 交互窗口 | `App.workspace`、`App.OpenShortcut`、`App.launcherPhones`、`App.appGrid`、`App.launchSelected`、`App.sharingPage`、`Tray.panelView`、`SessionWindow.content`、`viewSet`、`App.revokeDisplay`、`New`、`ApplyTheme`、`RunDiagnostics`、`NewTray`、`SessionWindow`、`EncoderHeadroom`、`SaveNV12AsPNG`、`InputTracker`、`App.LaunchDeX`、`App.LaunchCompanionMirror`、`App.InstallUpdate`、`App.LaunchAppWindow`、`App.PairCompanionOverADB`、`App.PairMeshPhone`、`App.RepairMeshCompanion`、`App.EnsureEnhancedAndRun`、`App.OpenAddWizard`、`App.OpenActivateModal`、`App.InstallADB`、`App.HandleURL`、`App.ReconnectCompanion`、`App.ForgetDevice`、`App.fetchApps`、`SessionWindow.PopOut`、`SessionWindow.Dock`、`App.LaunchDaemonCamera`、`App.mayUseWirelessADB`、`App.verifyWirelessReplacement`、`App.noteCompanionRoute` |
| `locales` | 英文与简体中文 ARB 词条目录 | `catalog_gen.go` |
| `server/dexhelper` | UID 2000 Java `app_process` 辅助器（`probe`、`apps`、`serve`、`attach`、`recover`、`appguard`、`daemon`） | `com.androfuse.dexhelper.Main`、`com.androfuse.dexhelper.AppGuard`、`com.androfuse.dexhelper.Daemon` |
| `server/appdisplay` | 手机本地授权、亮屏和隔离窗口的生命周期 | `AppDisplay.enroll`、`ownedGrant`、`interactive`、`create`、`ready`、`allow`、`close` |
| `tools/fetchdeps` | 带 SHA-256 校验的 `scrcpy-server-v5.0.1` 与构建期 `protoc` 下载器；EasyTier 上游版本检查 | `main`、`fetchProtoc`、`runUpstreamCheck` |
| `tools/builddex` | 编译并 dex 打包 `androfuse-dex-helper.jar` + `androfuse-app-server.jar` | `main`, `buildAppServer` |
| `tools/buildapk` | Android `arm64-v8a` Companion APK 构建、原生库存在性与 16 KB `zipalign` 校验器 | `main`、`ensureGradlewBat`、`findJDK17`、`requireNativeLibs` |
| `tools/sign` | Ed25519 发布密钥生成与 `bundle.json`/`bundle.sig` 签名器 | `main`、`keygen`、`bundle` |
| `tools/checkpe` | 原生 Windows PE 机器码（`0xAA64`/`0x8664`）与 GUI 子系统校验器（`INV-10`） | `CheckDir`、`ExpectedMachine` |
| `tools/icon` | SVG 转 PNG 图标渲染器 | `main` |
| `tools/checkdocs` | 校验 `doc/en-us` ↔ `doc/zh-cn` 文档 1:1 一致性 | `main` |
| `tools/displayprobe` | 通过 ADB 只读采集显示组、电源组、焦点、锁屏、虚拟设备关联及屏幕唤醒锁快照 | `main`、`collect`、`parse` |
| `core/androfuse-core` | Rust 核心库（C ABI v6、自检、`scrcpy`、Miracast 接收器、独立加锁的 MF NV12 解码器、WASAPI 音频与麦克风采集） | `mesh::start`、`mesh::stop`、`mesh::status`、`androfuse_abi_version`、`decoder_for`、`androfuse_decoder_*`、`androfuse_audio_*`、`androfuse_mic_*`、`androfuse_miracast_*`、`wasapi_audio::WasapiAudioPlayer`、`wasapi_audio::WasapiMicCapturer`、`mf_video` |
