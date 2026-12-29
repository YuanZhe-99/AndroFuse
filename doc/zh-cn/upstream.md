# 上游项目与系统契约调研

本文汇总 AndroFuse 所审计与集成的上游基础框架、开源参考项目以及 Android 系统显示/电源服务底层契约。

## 上游项目汇总矩阵

| 项目 | 版本 / 标签 | 许可证 | 语言 | 核心复用 / 技术参考价值 | 已知边界与架构说明 |
|---|---|---|---|---|---|
| `egoist/mygo` | `v1.0.0-beta.18` | MIT | Go | 原生 Direct3D 11 保留式界面（`package ui`）、`ui.Bitmap.UpdateYUV` NV12 GPU 着色器、`mygo_nowebview`、`//mygo:native` Kotlin Android 集成 | Android 的 `HostImpl.startHeadless` 在每个进程中只启动一次 Go。`MyGoActivity.onResume` 和 `onStop` 会同步等待 Go 处理前后台事件。伴侣在后台任务中调用插件，保持事件循环畅通。 |
| `YuanZhe-99/MyGo-UI`、`MyGo-Helper` 与 `MyGo-Network` | `v0.3.1` / `v0.1.2` / `v0.4.0` | MIT | Go | 桌面外壳框架、托盘快捷面板辅助组件、响应式绑定、`os.Root` 作用域原子写入、有界文件读取、统一 4×4 `nodeid`、`mygo-netbridge/v1` `bridge.Manager` IPC、重复组网去重 `arbitrator`、`endpoints.ListenDynamicTCP`、`peerdisc` / `landisc` 发现及代理纯净地址过滤 `netaddr` | 在同系列 MyGo 桌面与移动应用间共享通用模块；Android 桥接 Kotlin 模板通过 `tools/check-androidbridge.ps1` 校验同步 |
| `YuanZhe-99/Kyokai` | `v0.8.1`（`01321d7`） | AGPL-3.0-only | Go + Rust + Kotlin | 桌面与 Android 同仓工程结构、`LoadLibraryEx`/`purego` C-ABI 加载模式、`tools/checkdocs`、`tools/icon`、Ed25519 辅助包签名 | 同一作者项目；AndroFuse 采用 `GPL-3.0-only`，未复制任何 AGPL 第三方代码 |
| `Genymobile/scrcpy` | `v5.0.1` | Apache-2.0 | C / Java | `scrcpy-server-v5.0.1` 线协议帧、`--new-display`、`--flex-display`、`--start-app`、`/dev/uhid` HID 键鼠、原始 PCM 音频，以及 `server/appdisplay` 的基础 Java 源码 | 原版 `--new-display` 在 One UI 上不含完整 Samsung DeX 任务栏/最近任务，且在 Android 17 上未绑定 `VirtualDeviceManager` 设备时会落入共享的 `DisplayGroup 0` |
| `EasyTier/EasyTier` | `v2.7.2`（`2d5d1c9`） | LGPL-3.0 | Rust | 经 `easytier-ffi` 内嵌的用户态（`no_tun`）组网引擎（`run_network_instance`、`delete_network_instance`、`collect_network_infos`、`parse_config`）；支持 `[network_identity]`、`[[peer]]`、`[[port_forward]]` 及 `[flags] no_tun` + `enable_kcp_proxy` | 全程不安装 TUN 驱动、不占用 Android `VpnService`，仅使用本机回环端口转发 |
| `Aureliano021/ScrcpyDex` | `v2.1.0` | Apache-2.0 | C# + Java | 免 Root UID 2000 `app_process` 反射调用三星 `SemWifiDisplayConfig$Builder` 本地回环（`127.0.0.1:7236`）创建原生 DeX 显示 | 需要暴露 `SemWifiDisplayConfig` 接口的三星 One UI 固件并连接 USB 或无线 ADB |
| `maze-mei/DX-Manager` | `v3.0.1` | MIT | C# + Kotlin | 多设备会话管理、One UI 版本探测（`ro.build.version.oneui`/`sem`）、原生 DeX 30 秒断线宽限期与初始 DPI ≥ 160 引导规则 | 旧版或非三星固件需诚实回退至虚拟桌面模式 |
| `Keremerk/MyDeX` | `v0.3.0` | MIT | C# | One UI 虚拟显示行为边界实测（`--new-display` 与 `overlay_display_devices` 差异）、Android 单路音频归属与明文 `adb tcpip` 安全风险总结 | 证实普通 `--new-display` 绝不能冒充完整 Samsung DeX |
| `adirh3/DeXDesk` | `v0.1.1` | MIT | Rust | Wi-Fi Direct 接收端（`WiFiDirectAdvertisementPublisher`、`WFDOpenHandle`、`wlanapi.dll!WlanNotifyVsIeProviderInt`）、RTSP 协商、RTP/MPEG-TS H.264 Media Foundation DXVA 解码与 UIBC 输入 | `WlanNotifyVsIeProviderInt` 为未公开私有接口，在 Windows 11 ARM64 上触发高通 `qcwlan8280.sys` 内核 `BugCheck 0x0000007E` 蓝屏；且帧率锁 30 FPS、无原生 HID 悬停与音频 |
| `fabriciolima77/DeXter` | `v0.5.0` | GPL-3.0-or-later | C# + Java | 结合 `SemWifiDisplayConfig` 回环与会话中途 USB → Wi-Fi ADB 续接的参考实现 | 传输层热切换机制思路参考 |

## 独立应用显示系统契约

上游 [`scrcpy-server` v5.0.1](https://github.com/Genymobile/scrcpy/tree/v5.0.1/server/src/main/java/com/genymobile/scrcpy) 在 `shell`（`UID 2000`）身份下通过 `video/NewDisplayCapture.startNew` 与 `wrappers/DisplayManager.createNewVirtualDisplay` 绑定编码器 `Surface` 创建虚拟显示。`Controller.startApp` 最多等待 1 秒确认显示就绪后，由 `Device.startApp` 携带 `FLAG_ACTIVITY_NEW_TASK` 与 `ActivityOptions.setLaunchDisplayId` 启动目标应用包；坐标类触控/指针事件经 `PositionMapper` 映射到当前虚拟显示 ID，而自动唤醒按键仅在 `powerOn && displayId == 0` 时发送（`BACK_OR_SCREEN_ON` 除外）。

在 Android API 34+ 上，原版 `scrcpy` 请求的虚拟显示标志掩码为 `0xfdcb`（定义于 [`android.hardware.display.DisplayManager`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/core/java/android/hardware/display/DisplayManager.java)；需注意适配器 `mFlags`、`DisplayDeviceInfo.flags` 与逻辑 `DisplayInfo.flags` 各自使用不同的位布局）：

| 请求标志位 | Android 框架语义解释 |
|---|---|
| `0 PUBLIC`、`1 PRESENTATION`、`3 OWN_CONTENT_ONLY` | 公开可见性与演示屏幕资格；`OWN_CONTENT_ONLY` 禁止自动镜像主屏（若开启自动镜像会清除 `OWN_DISPLAY_GROUP`）。 |
| `6 SUPPORTS_TOUCH`、`7 ROTATES_WITH_CONTENT`、`8 DESTROY_CONTENT_ON_REMOVAL`、`9 SHOULD_SHOW_SYSTEM_DECORATIONS` | 触控支持、随内容旋转、移除显示时清理任务及是否显示系统状态栏/导航栏（无边框应用窗口通过 `vd_system_decorations=false` 关闭第 9 位；非可信显示也会被系统强制剥离系统栏）。 |
| `10 TRUSTED`、`11 OWN_DISPLAY_GROUP`、`12 ALWAYS_UNLOCKED`、`13 TOUCH_FEEDBACK_DISABLED` | API 33+ 引入。`TRUSTED` 与 `OWN_DISPLAY_GROUP` 需要 `shell` 持有的 `ADD_TRUSTED_DISPLAY` 权限；`ALWAYS_UNLOCKED` 需要 `ADD_ALWAYS_UNLOCKED_DISPLAY`，赋予该虚拟显示独立于主屏锁屏界面的解锁策略，但绝不绕过 `FLAG_SECURE`。 |
| `14 OWN_FOCUS`、`15 DEVICE_DISPLAY_GROUP` | API 34+ 引入。`OWN_FOCUS` 依赖 `TRUSTED`；`DEVICE_DISPLAY_GROUP` 必须关联真实的 `VirtualDeviceManager` 虚拟设备实例才会生效，仅传裸标志位无法创建设备显示组。 |

对比审计 Android [14](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-14.0.0_r1/services/core/java/com/android/server/display/)、[15](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-15.0.0_r1/services/core/java/com/android/server/display/)、[16](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r1/services/core/java/com/android/server/display/) 与 [17](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/display/)（均为 `r1` 标签）的 AOSP `frameworks/base` 源码，解释了为何 `server/appdisplay` 必须绑定 `VirtualDeviceManager` 虚拟设备才能实现可靠的息屏隔离：

- **显示组分配机制**：`DisplayManagerService` 先合并虚拟设备默认标志、规范化信任与分组位并绑定有效的 `IVirtualDevice`，随后才通知 `LogicalDisplayMapper`（在 Android 16–17 中，若两个分组标志均缺失，系统会直接剥离 `ALWAYS_UNLOCKED`）。Android 14–16 优先采纳 `OWN_DISPLAY_GROUP`，而在 Android 17 中，当启用 `separate_timeouts` 且无布局组名时，[`DisplayGroupAllocator`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/display/DisplayGroupAllocator.java) 会预选主屏所在的 `DisplayGroup 0`（`REASON_FALLBACK=3`），且 [`assignDisplayGroupIdLocked`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/display/LogicalDisplayMapper.java#1468) 只有在存在真实 `VirtualDevice` 关联且未请求 `OWN_DISPLAY_GROUP`（即 `needsDeviceDisplayGroup` 为真）时才会跳出该预选分支并分配独立显示组。
- **电源组、锁屏与虚拟设备权限边界**：[`PowerManagerService`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/power/PowerManagerService.java#1876) 将显示唤醒状态与 `userActivityInternal` 严格映射至各自的 `PowerGroup`（而未绑定显示 ID 的唤醒型亮屏锁会一并唤醒所有电源组，导致手机物理屏幕亮起）。[`KeyguardController`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/wm/KeyguardController.java#188) 对具备 `ALWAYS_UNLOCKED` 的虚拟显示单独评估锁屏状态，使应用可在手机主锁屏未解开时正常绘制。[`VirtualDeviceManagerService`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/companion/java/com/android/server/companion/virtual/VirtualDeviceManagerService.java#609) 则严格核验 `CREATE_VIRTUAL_DEVICE`、调用方 UID/包名归属以及有效的 Companion Device Manager 应用串流关联——这些权限仅在手机本地完成注册后由 `shell` 持有，单独安装普通无特权 APK 不会自动获得。

## 关键技术结论

1. **采用 ADB / 伴侣原生 DeX 回环并弃用未公开的 Miracast 接收端**：
   - **Miracast 接收端（`DeXDesk` — 在 AndroFuse 中已停用）**依赖微软未公开的 `wlanapi.dll!WlanNotifyVsIeProviderInt` 入口（在 Windows 11 ARM64 上引发高通 `qcwlan8280.sys` 内核 `BugCheck 0x0000007E` 蓝屏），在 Galaxy 机型上通常锁 30 FPS，且缺少原生 HID 鼠标悬停、滚轮与音频传输。
   - **免 Root 原生 DeX 本地回环（`ScrcpyDeX` / `DX-Manager` — 当前主力路径）**将 `SemWifiDisplayConfig` 本地回环（`127.0.0.1:7236`）与 `scrcpy-server v5.0.1` 结合，在有线 USB、加密 Wi-Fi ADB 或 TLS 1.3 伴侣守护进程上均可实现 60 FPS 硬件解码、原生 HID 鼠标悬停/右键/滚轮、动态调整分辨率、音频转发与 30 秒断线热切换，全程零 Root 且零未公开 Windows 无线驱动调用。
2. **经拓扑校验的隔离应用显示与诚实的桌面回退**：
   - 独立应用窗口通过 `androfuse-app-server.jar`（`server/appdisplay`）严格核验真实的 `DisplayGroup` 隔离回执（`AFAPP2` `vdm`），在已完成本地授权的 Android 14+ 设备上实现息屏独立运行；在未建立串流关联的设备上平滑支持亮屏解锁应用窗口（`auto`），并将非 DeX 设备的全屏虚拟桌面诚实标注为 **Android 桌面模式**。
