# 上游项目调研

对参考项目源码、许可证与实测行为的核查记录（核查日期：`2026-11-23`）。

## 调研总表

| 项目 | 版本 / 标签 | 许可证 | 主要语言 | 核心复用 / 参考价值 | 已知限制与风险 |
|---|---|---|---|---|---|
| `egoist/mygo` | `v1.0.0-beta.15` | MIT | Go | 原生 D3D11 UI（`package ui`）、`ui.Bitmap.UpdateYUV` NV12 GPU 着色器、`mygo_nowebview`、`MYGO_UNCAPPED`、`//mygo:native` Kotlin Android 构建 | Windows ARM64 走 D3D11；需在 Spike S1 实测多窗口与 `MYGO_UNCAPPED` 帧调度 |
| `YuanZhe-99/Kyokai` | `v0.8.1`（`01321d7`） | AGPL-3.0-only | Go + Rust + Kotlin | 桌面 + Android 同仓结构、`internal/core` `LoadLibraryEx`/`purego` ABI 模式、`tools/checkdocs`、`tools/icon`、`internal/androidhost` | AGPL-3.0-only（同作者）；AndroFuse 采用 `GPL-3.0-only`，不复制 Kyokai 中 AGPL 的 RustDesk 代码 |
| `Genymobile/scrcpy` | `v5.0.1` | Apache-2.0 | C / Java | `scrcpy-server-v5.0.1` 线协议、`--new-display`、`--flex-display`、`--start-app`、`/dev/uhid` 键鼠、`SET_DISPLAY_POWER`、原生 `win64` + `winarm64` | 普通 `--new-display` 在 One UI 7–8.5 上缺少完整 DeX 多窗口与最近任务；受限于手机硬件编码器并发上限 |
| `EasyTier/EasyTier` | `v2.7.1`（`0d9c52b`） | LGPL-3.0 | Rust | 经 `easytier-ffi` 内置无 TUN 组网（`run_network_instance`、`delete_network_instance`、`collect_network_infos`、`get_error_msg`/`free_string`）；TOML `[network_identity]`、`[[peer]]`、`[[port_forward]]`、`[flags] no_tun` |
| `adirh3/DeXDesk` | `v0.1.1` | MIT | Rust | Wi-Fi Direct Sink（`WiFiDirectAdvertisementPublisher` + `WFDOpenHandle` + `wlanapi.dll!WlanNotifyVsIeProviderInt` GUID `b7d94b4d-5db1-4e70-b5c3-dd003eeebe66`）、RTSP CEA 协商、RTP/MPEG-TS H.264 Media Foundation 解码、UIBC `GENERIC` 指针 + `HIDC` 键盘 | `WlanNotifyVsIeProviderInt` 为未公开入口，在 Win11 ARM64 高通 WCN685x 主动连接时触发内核 `BugCheck 0x7E`；锁定 30 FPS；v0.1.1 无原生 HID 鼠标与音频 |
| `Aureliano021/ScrcpyDex` | `v2.1.0` | Apache-2.0 | C# + Java | `scrcpydex-server.jar`（`app_process` UID 2000，无需 Root）反射调用 `SemWifiDisplayConfig$Builder` 本地回环（`127.0.0.1:7236`）创建真 DeX 虚拟屏（`DEX_ACTIVATED_DISPLAY_ID`）、`/dev/uhid` 鼠标、`ACTION_STOP_DESKTOP_MODE` 清理、Win32 Job Object | 依赖三星固件保留 `SemWifiDisplayConfig`；需要开启 USB 或无线 ADB |
| `maze-mei/DX-Manager` | `v3.0.1` | MIT | C# + Kotlin | 多手机会话注册表、One UI 版本诊断（`ro.build.version.oneui`/`sem`）、Native DeX 30 秒重连宽限期、DPI ≥ 160 初始化规则、最多 3 个独立应用窗口、`overlay_display_devices` 回退、可选 Companion 守护清理与手机→PC 文件传输 | Native DeX 已在 One UI 9 / Android 17 验证；老版本 One UI 需走兼容路径或明确报错 |
| `Keremerk/MyDeX` | `v0.3.0` | MIT | C# | One UI 7/8.5 下 `--new-display` 与 `overlay_display_devices` 的实际表现差异、Android 单路音频归属规则、明文 `adb tcpip` 安全风险说明 | 普通 `--new-display` 下 DeX 最近任务（`|||`）为空且应用默认全屏 |
| `fabriciolima77/DeXter` | `v0.5.0` | GPL-3.0-or-later | C# + Java | 备用研究参考：`ScrcpyDeX` 回环激活 + `overlay_display_devices` 兼容模式 + 会话中途 USB 转 Wi-Fi 重连 | 单窗口托盘工具，葡萄牙语界面 |

## 独立应用显示契约（2026-12-23）

[v5.0.1 服务端](https://github.com/Genymobile/scrcpy/tree/v5.0.1/server/src/main/java/com/genymobile/scrcpy) 由 `video/NewDisplayCapture.startNew` 经 `wrappers/DisplayManager.createNewVirtualDisplay` 使用 shell 身份和编码 Surface 建屏。重置时 `start` 更换 Surface，`release` 释放显示。`control/Controller.startApp` 最多等待显示信息 1 秒。`device/Device.startApp` 使用 `NEW_TASK` 和 `ActivityOptions.setLaunchDisplayId`，带 `+` 时先强停。位置事件使用 `PositionMapper` 与当前虚拟屏 ID。非摄像头会话启动电源键要求 `powerOn && displayId == 0`。`BACK_OR_SCREEN_ON` 也可能独立发送电源键。

API 34+ 独立应用默认请求掩码为 `0xfdcb`。位号来自 [`DisplayManager`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/core/java/android/hardware/display/DisplayManager.java)。适配器 `mFlags`、`DisplayDeviceInfo.flags` 与逻辑 `DisplayInfo.flags` 的含义和位布局不同。

| 请求位 | 系统语义 |
|---|---|
| 0 `PUBLIC`、1 `PRESENTATION`、3 `OWN_CONTENT_ONLY` | 公开可见与演示资格。自有内容抑制自动镜像，自动镜像会清除 `OWN_DISPLAY_GROUP`。 |
| 6 `SUPPORTS_TOUCH`、7 `ROTATES_WITH_CONTENT`、8 `DESTROY_CONTENT_ON_REMOVAL`、9 `SHOULD_SHOW_SYSTEM_DECORATIONS` | 触摸能力、旋转和内容生命周期。移除显示可能销毁任务。应用窗口不请求装饰，非受信任屏会被清除此位。触摸能力本身不授予注入权限。 |
| 10 `TRUSTED`、11 `OWN_DISPLAY_GROUP`、12 `ALWAYS_UNLOCKED`、13 `TOUCH_FEEDBACK_DISABLED` | 本服务端从 API 33 起添加。shell 请求受信任或独立组均需 `ADD_TRUSTED_DISPLAY`。始终解锁的虚拟屏需要 `ADD_ALWAYS_UNLOCKED_DISPLAY`，有单独的锁屏策略，不授予受保护内容的采集权限。 |
| 14 `OWN_FOCUS`、15 `DEVICE_DISPLAY_GROUP` | 从 API 34 起同时添加。独立焦点要求受信任。设备分组依赖真实的虚拟设备关联，仅设置标志无法创建关联。 |

对照 `frameworks/base` 的 [14](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-14.0.0_r1/services/core/java/com/android/server/display/)、[15](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-15.0.0_r1/services/core/java/com/android/server/display/)、[16](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r1/services/core/java/com/android/server/display/)、[17](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/display/) 各 `r1` 标签。`DisplayManagerService` 合并虚拟设备默认值、整理标志，在通知映射器前绑定有效虚拟设备。未请求 `OWN_DISPLAY_GROUP` 时，Android 14 对虚拟设备自动添加设备分组，15 排除镜像，16–17 又要求受信任。16–17 清除非受信任屏的独立焦点，缺少两个分组位时移除 `ALWAYS_UNLOCKED`。`VirtualDisplayAdapter` 转换设备标志并处理显示电源请求。即使适配器保留两位，实际归组仍由 `DisplayGroup` 和 `LogicalDisplayMapper` 决定。

14–16 的映射器优先独立组或命名组。17 在开启 `separate_timeouts` 且无布局组名时，[`DisplayGroupAllocator`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/display/DisplayGroupAllocator.java) 可预选已有主组（`REASON_FALLBACK=3`）。[`assignDisplayGroupIdLocked`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/display/LogicalDisplayMapper.java#1468) 在 `needsDeviceDisplayGroup` 为假时优先返回该预选值。例外分支要求存在设备关联且未要求独立组。这与 Fold 8 轨迹一致，厂商实现仍可能不同。

[`PowerManagerService`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/power/PowerManagerService.java#1876) 将屏幕锁和 `wakeUpWithDisplayId` 映射到电源组。未关联显示且获准引发唤醒的屏幕锁可唤醒全部组。`userActivityInternal` 向组报告活动。`PowerGroup.updateLocked` 经 `DisplayPowerController` 请求显示电源。仅新增组也可能改变全局唤醒状态。`ActivityTaskManagerService`、`ActivityTaskSupervisor` 与 `WindowManagerService` 还限制任务放置和唤醒，`ActivityRecord.canTurnScreenOn` 可请求唤醒对应显示。[`KeyguardController`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/core/java/com/android/server/wm/KeyguardController.java#188) 单独处理始终解锁的显示。[`VirtualDeviceManagerService`](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-17.0.0_r1/services/companion/java/com/android/server/companion/virtual/VirtualDeviceManagerService.java#609) 检查 `CREATE_VIRTUAL_DEVICE`、调用用户和包、关联及配置类型。`VirtualDeviceImpl` 检查所有者，提供窗口策略和默认标志。单独安装普通 APK 不会获得这些权限。

## 核心技术结论

1. **为什么 AndroFuse 主推 ADB Native DeX 并隐藏 Miracast 方案**：
   - **Miracast（`DeXDesk` — 在 AndroFuse 中已隐藏搁置）** 虽无需 USB 调试，但必须依赖微软未公开的私有接口 `wlanapi.dll!WlanNotifyVsIeProviderInt`（在 Windows 11 ARM64 上触发高通 `qcwlan8280.sys` 内核 `BugCheck 0x0000007E` 蓝屏），且实测常锁定 30 FPS、无原生鼠标悬停/滚轮与音频。为保证系统稳定性与公开 API 边界，AndroFuse 将该方案隐藏禁用。
   - **ADB Native DeX（`ScrcpyDeX` / `DX-Manager` — 正式主力方案）** 基于 `SemWifiDisplayConfig` 回环（`127.0.0.1:7236`）+ `scrcpy`，在有线 USB 或加密 TLS 无线 ADB 下提供真 60 FPS、原生桌面指针/悬停/右键/滚轮、动态缩放与音频回传，全程零 Root 且无需触碰未公开 Windows 无线驱动接口。
   - **普通 `--new-display`（`MyDeX`）** 非常适合 **模式三（独立 APP 窗口）**（配合 `--flex-display` 与 `--start-app`），但在缺少 DeX 任务栏、自由多窗口和最近任务（`|||`）时，绝不能将其冒充为完整 Samsung DeX。
