# PLAN：AndroFuse 技术架构与完整项目计划

> 文档日期：2026-11-23  
> 项目名称：**AndroFuse**；图标：`resources/icon.svg`（原根目录 `AndroFuse-icon.svg` 已规范迁入）；许可证：**GPL-3.0-only**。  
> 本文已完整融合原需求文档的全部目标、边界、安全约束与验收标准，作为开发阶段的唯一权威实施蓝图；长期稳定的架构契约与平台实测记录同步维护在 `doc/en-us/` 与 `doc/zh-cn/`。

---

## 0. 项目目标与核心决策

开发一款开源、现代化的 Windows Android 桌面集成客户端，以停更的 **Samsung DeX for PC** 的替代与增强为核心，同时兼容三星 DeX 设备及普通 Android 设备。优先实现稳定、低延迟、易用的本地连接，**全程无需 Root**，不得通过削弱 Android 或 Windows 系统安全性来实现兼容。

| 决策维度 | 工程决策 | 说明与依据 |
|---|---|---|
| 前端与桌面框架 | **MyGo `v0.10.0` 原生 UI**（`package ui`，Windows 启用 `mygo_nowebview`） | 纯 Go + GPU（Direct3D 11）渲染，支持 `ui.Bitmap.UpdateYUV` NV12 硬解直出与多独立原生窗口；零 WebView / JS 视频帧转发 |
| 桌面与移动统一架构 | **参照 Kyokai `v0.8.1` 双端同仓模型** | 同一仓库构建 Windows 桌面端（`cmd/androfuse` + `cmd/androfuse-svc`）与可选 Android Companion APK（M3 `internal/androidhost`），共用 Go 状态模型与 Rust 核心库 `core/androfuse-core` |
| 操作系统支持 | **Windows 11 `x64` 与原生 `ARM64`**（同等首版硬门槛）；Windows 10（`19045+`）在 M4 评估并实测 | 不得以 `x64` 转译运行宣称 `ARM64` 支持；自检模块内置 `IsWow64Process2` 检测 |
| Android 支持范围 | Android 11–17（基础镜像与独立窗口）；Samsung DeX 重点覆盖 One UI 5.1–9；Companion APK 目标 `minSdk 26` / `arm64-v8a` / 16 KB 对齐 | 与 MyGo `v0.10.0` 及 `scrcpy v5.0.1` 能力对齐 |
| 整体开源许可证 | **GPL-3.0-only**（与 `Easytier-MyGo`、`Nextcloud-MyGo`、`WSLPilot`、`Kotomo` 一致） | 兼容 MIT（MyGo、DeXDesk、DX-Manager、MyDeX）、Apache-2.0（scrcpy、ScrcpyDeX、adb）、BSD-3-Clause 与 GPL-3.0-or-later（DeXter）；绝不直接复制 AGPL 或商业闭源源码 |
| 上游安全边界 | 仅通过公开接口观察商业产品行为 | 严禁反编译、复制或重分发商业 APK、字节码、源码或资源 |

---

## 1. 参考项目源码、许可证与技术调研

以下结论均基于 2026-11-23 对各项目最新公开仓库与本地 `Kyokai`（已拉取至 `01321d7` / `0.8.1`）的实际核查：

| 项目 | 核查版本 | 许可证 | 语言 | 核心技术方案与可复用能力 | 已知限制与规避点 |
|---|---|---|---|---|---|
| **MyGo** (`egoist/mygo`) | `v0.10.0` | MIT | Go | 原生 D3D11 UI、`ui.Bitmap.UpdateYUV`（NV12/I420 GPU 着色器直转 RGBA，零 CPU 色彩转换）、`MYGO_UNCAPPED` 低延迟帧调度、`mygo_nowebview`、Android `//mygo:native` Kotlin 模块 | Windows ARM64 走 D3D11；多窗口高频 `UpdateYUV` 调度需在 Spike S1 实测 |
| **Kyokai** (`YuanZhe-99/Kyokai`) | `v0.8.1` | AGPL-3.0-only | Go + Rust + Kotlin | 桌面 + Android 同仓结构、`internal/core`（`LoadLibraryEx` + `purego` + 堆 `outSlot`）、`androfuse-svc` 子进程模型、`tools/checkdocs`、自适应图标与 16 KB APK 打包 | 本项目采用 `GPL-3.0-only`，**不得**复制 Kyokai 中 AGPL 的 RustDesk 衍生 crate |
| **scrcpy** (`Genymobile/scrcpy`) | `v5.0.1` | Apache-2.0 | C / Java | `scrcpy-server-v5.0.1` 协议、硬件编码流（H.264/HEVC/AV1）、`--new-display`、`--flex-display`（动态改虚拟屏尺寸）、`--start-app`、`/dev/uhid` 物理键鼠、熄屏投屏、原生 `win64` + `winarm64` 构建 | 普通 `--new-display` 在 One UI 7–8.5 上不是完整 DeX；单设备硬件编码器并发数量有限 |
| **DeXDesk** (`adirh3/DeXDesk`) | `v0.1.1` | MIT | Rust | Wi-Fi Direct Sink：`WiFiDirectAdvertisementPublisher` + `WFDOpenHandle` + `wlanapi.dll!WlanNotifyVsIeProviderInt`（GUID `b7d94b4d-5db1-4e70-b5c3-dd003eeebe66`），RTSP 协商、RTP/MPEG-TS H.264 Media Foundation 硬解、UIBC 输入 | `WlanNotifyVsIeProviderInt` 为 Windows 未公开入口；实测手机常锁定 30 FPS；Miracast 拒绝原生 HID 鼠标（右键需 720ms 长按模拟、滚轮转触摸滑动）；v0.1.1 无音频；与系统“无线显示器”抢占端口 |
| **ScrcpyDeX** (`Aureliano021/ScrcpyDex`) | `v2.1.0` | Apache-2.0 | C# + Java | `scrcpydex-server.jar`（`app_process` UID 2000，无 Root）反射调用三星 `SemWifiDisplayConfig$Builder` 启动 `127.0.0.1:7236` 无线 DeX 本地回环，拿真实 `display_id` 后用 `scrcpy --mouse=uhid` 投出；`ACTION_STOP_DESKTOP_MODE` 广播恢复；Win32 Job Object 防孤儿 | 依赖三星固件保留 `SemWifiDisplayConfig`；必须开启 ADB（USB 或无线） |
| **DX-Manager** (`maze-mei/DX-Manager`) | `v3.0.1` | MIT | C# + Kotlin | 多手机会话注册、One UI 版本探针（`ro.build.version.oneui`/`sem`）、Native DeX 30 秒断线宽限复用、DPI ≥ 160 初始化规则、独立应用槽位、`overlay_display_devices` 回退、可选 `DX Companion` 负责手机→PC 传输与异常显示清理 | Native DeX 已在 One UI 9 / Android 17 验证；老版本或非标准固件需走回退路径并给出诊断证据 |
| **MyDeX** (`Keremerk/MyDeX`) | `v0.3.0` | MIT | C# | 验证了 One UI 7/8.5 下 `--new-display` 的边界：普通虚拟屏下 DeX 最近任务（`|||`）为空且应用强制全屏；揭示 Android 全局音频单流归属与 `adb tcpip` 明文风险 | 普通 `--new-display` 只能作“虚拟桌面回退”或“独立 APP 窗口”，不可冒充完整 DeX |
| **DeXter** (`fabriciolima77/DeXter`) | `v0.5.0` | GPL-3.0-or-later | C# + Java | 备用研究参考：融合 `ScrcpyDeX` 回环、`overlay_display_devices` 兼容模式及会话中途 USB 拔线转 Wi-Fi 续接 | 仅单托盘入口且为葡萄牙语；思路可供 M2 借鉴 |

---

## 2. 「功能 × 连接方式 × Android/One UI × Windows 架构」兼容性矩阵

> **诚实标注原则**：`[上游源码/规范证实]` 表示已有明确源码/文档依据但仍需在本项目真机复验；`[待实机 Spike 验证]` 表示 M1/M2 真机测试前不得标记为“已支持”；`[系统/架构限制]` 表示已确认的平台约束。

| 功能模式 | 连接方式 | One UI 5.1–6.1.1（Android 13–14） | One UI 7（Android 15） | One UI 8 / 8.5 / 9（Android 16–17） | 普通 Android 11–17（非三星） | Windows 11 x64 / 原生 ARM64 |
|---|---|---|---|---|---|---|
| **Samsung DeX 完整桌面（无线 Miracast — 已隐藏搁置）** | Wi-Fi Direct / Miracast | `[已隐藏搁置]` 依赖微软未公开私有接口 `wlanapi.dll!WlanNotifyVsIeProviderInt` | `[已隐藏搁置]` 同左 | **`[已隐藏搁置]`** 真机复测证实第三方调用未公开 `WlanNotifyVsIeProviderInt` 在高通 `qcwlan8280.sys`（`1.0.4122.4000` WiFiCx）关联时触发内核 `BugCheck 0x0000007E`（`0xC0000005`） | `[系统限制]` 不适用 | **全平台隐藏禁用**（拒绝依赖未公开且可致系统蓝屏的私有驱动接口；无线 DeX 统一由加密 TLS Wi-Fi ADB Native DeX 承担） |
| **Samsung DeX 完整桌面（ADB 原生回环）** | USB / TLS Wi-Fi ADB（`SemWifiDisplayConfig` `127.0.0.1:7236`） | `[上游证实]` SDK 30+ 存在该 API（需确认旧版 One UI 多窗口/指针行为） | `[上游证实]` 替代停更官方 DeX for PC 的主力方案 | **`[本仓 Fold 8 真机已验证]`** One UI 9.0 / Android 17 有线 USB 与加密 TLS Wi-Fi ADB 均实测通过（1080p60、DXVA 硬解、鼠标悬停/右键/滚轮/动态缩放） | `[系统限制]` 不适用（检测非三星或无 `SemWifiDisplayConfig` 时拒绝并提示回退） | **`windows/arm64` 已真机验证通过**，`x64` 待 M4 真机验证（纯 TCP/ADB 转发，零未公开无线驱动崩溃风险） |
| **DeX 桌面回退方案（虚拟/模拟显示）** | USB / TLS Wi-Fi ADB（`--new-display` 或 `overlay_display_devices`） | `[上游证实]` `overlay_display_devices` 可触发完整 DeX（手机端有悬浮窗） | `[上游证实]` `--new-display` 无任务栏/最近任务；`overlay_display_devices` 保留多窗口 | `[上游证实]` 仅作兼容回退，UI 明确标注“兼容/虚拟桌面模式，非完整原生 DeX” | `[可用]` 启动 AOSP 自由窗口桌面模式（非 DeX） | **x64 与原生 ARM64 均可用** |
| **Android 手机主屏镜像（Display 0）** | USB / TLS Wi-Fi ADB（`scrcpy-server v5.0.1`） | `[上游证实]` 60+ FPS、音频、剪贴板、熄屏投屏均可用 | `[上游证实]` 同左 | `[上游证实]` 同左（DRM/`FLAG_SECURE` 应用呈黑屏提示） | `[上游证实]` 全面兼容 Android 11–17 | **x64 与原生 ARM64 原生支持**（Media Foundation DXVA NV12 硬解） |
| **独立 APP 原生窗口（每应用独立窗口）** | USB / TLS Wi-Fi ADB（`--new-display` + `--flex-display` + `--start-app`） | `[待实机验证]` 支持独立虚拟显示；旧系统动态 resize 表现待测 | `[待实机验证]` 单应用隔离可行；不占用手机主屏 | `[上游证实]` `scrcpy v5.0.1` `--flex-display` 支持 Snap Layouts 动态调分辨率；硬件编码器并发上限约 2–4 路（待 Spike S4 实测） | `[上游证实]` 支持 Android 11+（`resizeableActivity=false` 或系统独占应用除外） | **x64 与原生 ARM64 原生支持**（Win32 独立窗口、任务栏、Alt+Tab、Snap Layouts） |

### Windows 10 兼容性评估范围（M4 定论）
- **Media Foundation + Direct3D 11 + ADB**：Windows 10 22H2 (`19045+`) 具备基础能力（MyGo 自动回退无 Mica 材质）；
- **Miracast Wi-Fi Direct Sink**：Windows 10 部分旧版无线网卡驱动缺少 NDIS 6.3+ / WDDM 1.3+ 接收能力或 `WlanNotifyVsIeProviderInt` 行为差异，将在 M4 实测后明确标注“支持/有条件支持/不支持”，不预先承诺。

---

## 3. 系统安全与工程不变量（`INV-01` – `INV-13`）

编码 Agent 必须将以下不变量落实为架构边界、运行时检查或自动化测试：

| 编号 | 不变量 | 约束说明 |
|---|---|---|
| `INV-01` | **三模式架构零人为互斥** | Samsung DeX、手机镜像、独立 APP 窗口可同时存在（例如：物理手机正常使用 + DeX 窗口 + 2 个独立 APP 窗口，或手机镜像 + 独立 APP 窗口）；仅在硬件编码器上限、单路音频独占或系统策略冲突时探测提示并安全回退 |
| `INV-02` | **单设备集中资源仲裁** | 同一物理设备（合并 USB 序列号与 TLS Wi-Fi ADB 地址）由 `androfuse-svc` 集中管理 ADB 连接、端口转发池、唯一 `scid`、音频归属切换与焦点路由，严禁多窗口各自拉起冲突的 `adb` 进程 |
| `INV-03` | **虚拟显示与 UHID 租约账本** | 每次创建虚拟显示、`SemWifiDisplayConfig` 回环、`overlay_display_devices` 或 `/dev/uhid` 设备前持久化写入 `leases.json`；正常退出、断线重连或进程崩溃重启时自动回收残留状态，禁止手机端遗留“幽灵屏幕” |
| `INV-04` | **零 JS 视频帧转发与零每帧分配** | 所有视频解码通过 Windows 原生 Media Foundation（硬解优先，软解显式回退）输出 NV12 平面直接送入 MyGo D3D11 `ui.Bitmap.UpdateYUV`，热路径零 `image.RGBA` 拷贝、零 GC 抖动、零 WebView/JS 转发 |
| `INV-05` | **诚实性能遥测** | 界面严格区分「目标设置（如 1080p60 / 120 FPS）」与「实际协商分辨率、实测解码/渲染 FPS、解码耗时 ms、当前运行方案（Miracast / ADB Native DeX / Virtual Display Fallback）」 |
| `INV-06` | **真伪 DeX 严格区分** | 激活 DeX 后必须校验桌面启动器包、任务栏、Freeform 多窗口能力与最近任务可用性；无法提供完整 DeX 时明确提示当前处于虚拟/模拟回退模式，绝不以普通虚拟桌面冒充完整 Samsung DeX |
| `INV-07` | **加密无线优先与最小暴露面** | 无线 ADB 优先使用 Android 11+ TLS 配对（`_adb-tls-pairing._tcp` / `_adb-tls-connect._tcp`）；旧式明文 `adb tcpip` **默认禁用**，启用需单独风险警告与二次确认，退出时提供一键切回 USB；已开启增强协同的手机不再自行使用无线调试，无线调试仅作一次性激活入口，激活后由 AndroFuse 关闭；远程访问与 MCP 控制**默认关闭** |
| `INV-08` | **凭据本地加密与诊断脱敏** | 配对凭据与密钥仅存本地（Windows DPAPI / Android Keystore），绝不写入明文日志或随诊断包泄漏；日志导出默认脱敏设备序列号、局域网 IP、用户主目录与剪贴板内容 |
| `INV-09` | **安全边界零妥协** | 不要求 Root，绝不绕过 `FLAG_SECURE`/DRM 或 Android 沙箱限制；遇到受保护画面显示明确的「受版权/安全策略保护（DRM）」提示；Companion 增强权限（通知、无障碍、Shizuku）采用分级显式授权且可随时关闭 |
| `INV-10` | **原生 ARM64 硬门槛** | `windows/arm64` 构建中的所有 EXE、DLL、捆绑 `adb` / 工具链均须为纯原生 ARM64 PE，CI 自动校验并内置运行时 WOW64 转译告警 |
| `INV-11` | **基础能力零 APK 依赖** | 基础 Miracast DeX 无需开启 USB 调试且无需 APK；基础 USB/Wi-Fi ADB 镜像、ADB Native DeX 与基础独立窗口无需安装 Companion APK；仅在触发增强能力时引导安装并取得用户授权 |
| `INV-12` | **窗口级输入焦点隔离** | 多窗口并发时按窗口句柄 → `scid` / `display_id` 精确路由键鼠；Miracast 仅在指针位于画面区域且窗口激活时投递 UIBC，保留 Windows `Alt+Tab` / `Win` 快捷键；提供紧急释放组合键（`Ctrl+Alt+Esc`） |
| `INV-13` | **开源合规与商业隔离** | 完整保留第三方署名与许可证文本，严禁复制或重分发专有代码或 APK。原始对照材料仅限仓库外临时目录 |

---

## 4. 模块化系统架构、FFI 与 IPC 契约

### 4.1 模块拓扑

```mermaid
flowchart TB
    subgraph WIN["Windows 11 Desktop (x64 / ARM64)"]
        UI["MyGo Native UI (cmd/androfuse)\n设备主页 · 三模式入口 · 独立原生窗口 · 托盘 · 设置/日志"]
        SVC["androfuse-svc (Per-User Engine)\n设备合并 · 端口/SCID 池 · 租约账本 · 单路音频仲裁"]
        CORE["androfuse-core (Rust DLL, C ABI)\nMedia Foundation NV12 · WASAPI · Miracast Sink · scrcpy/ADB 线协议"]
        UI <-->|"AF_UNIX NDJSON + 二进制媒体通道"| SVC
        UI -->|"Direct3D 11 UpdateYUV"| CORE
        SVC -->|"LoadLibraryEx"| CORE
    end

    subgraph TRANS["三种连接后端"]
        WFD["Miracast / Wi-Fi Direct\n(无需 USB 调试)"]
        WADB["加密 TLS Wi-Fi ADB\n(mDNS + QR/6位码配对)"]
        UADB["USB ADB\n(有线低延迟)"]
    end

    subgraph PHONE["Android / Samsung Galaxy (无需 Root)"]
        DEX["Samsung DeX\n(WFD Sink 或 SemWifiDisplayConfig 127.0.0.1:7236)"]
        MIR["主屏 Display 0 / 虚拟屏\n(scrcpy-server v5.0.1 + /dev/uhid)"]
        COMP["可选开源 Companion APK (M3)\nMyGo + Kotlin //mygo:native + Rust Core"]
    end

    CORE <--> WFD --> DEX
    SVC <--> WADB --> MIR
    SVC <--> UADB --> MIR
    SVC <-->|"TLS/Noise 加密通道 (M3)"| COMP
```

### 4.2 八大模块职责边界

| 模块 | 位置（M0–M3 渐进落地） | 负责内容 | 禁止跨越边界 |
|---|---|---|---|
| **MyGo UI** | `internal/gui` | 设备主页、三模式切换、独立应用窗口管理、悬浮状态 HUD、系统托盘、设置/日志/自检与自动更新 | 不直接调用 `adb.exe` 命令行或维护底层 socket |
| **设备与会话管理** | `cmd/androfuse-svc` + `internal/engine` | 统一设备表（USB/Wi-Fi 序列号合并）、会话生命周期、单设备多路视频/单路音频仲裁、`leases.json` 崩溃回收 | 不负责 UI 布局与像素渲染 |
| **传输层** | `internal/transport` + `androfuse-core` | USB ADB、TLS Wi-Fi ADB（QR/配对码/mDNS）、Miracast Wi-Fi Direct 发现配对与 USB↔Wi-Fi 自动热切换 | 不关心上层是 DeX 还是单应用窗口 |
| **DeX 引擎** | `internal/dex` + `server/`（Java `app_process`） | Miracast DeX 协商、ADB `SemWifiDisplayConfig` 回环激活、One UI 探针、DeX 完整性校验与虚拟显示安全回退 | 不强迫普通 Android 设备伪装 DeX |
| **镜像引擎** | `internal/mirror` | Display `0` 投屏、熄屏控制（`SET_DISPLAY_POWER`）、横竖屏跟随、PNG 截图、无重编码 MP4 录屏 | 不侵入 DeX 专属广播控制 |
| **独立 APP 引擎** | `internal/appwin` | `--new-display` / `--flex-display` / `--start-app` 调度、Win32 任务栏 `AppUserModelID` 与图标映射、Snap Layouts 自适应重调分辨率、单实例迁移与关闭恢复策略 | 不把单个 APP 窗口与物理手机主屏幕锁死 |
| **原生音视频渲染** | `core/androfuse-core` + `ui.Bitmap.UpdateYUV` | H.264/HEVC Media Foundation DXVA NV12 硬解、软解回退（带提示）、WASAPI 音频播放、真实 FPS 与解码耗时统计 | 禁止每帧堆分配或 JS 中转 |
| **Android Companion** | `internal/androidhost`（M3） | 应用图标清单、通知同步回复、双向剪贴板协助、SAF 文件传输/拖放、电量/温控状态、应用接力、断线显示回收 | 基础镜像与 Miracast 不得强依赖 APK |

### 4.3 C-ABI 与本地 IPC 规划
- **M0 已落地 ABI v1**：`androfuse_abi_version() -> u32`、`androfuse_start`、`androfuse_call`、`androfuse_free`、`androfuse_stop`（已包含真实 `diagnostics.self_check`）。
- **M1 扩展 ABI v2（媒体零拷贝路径）**：增加 `androfuse_decoder_open`、`androfuse_decoder_decode_yuv`（直接填充借用 NV12 平面供 Go `ui.Bitmap.UpdateYUV` 零拷贝上传 D3D11 纹理）、`androfuse_decoder_info`、`androfuse_decoder_close` 与 `androfuse_audio_*`。
- **GUI ↔ `androfuse-svc` 本地 API**：沿用 Kyokai 已验证的 Windows AF_UNIX NDJSON 协议（`SIO_AF_UNIX_GETPEERPID` 校验同用户身份），状态快照节流推送，不阻塞主线程。

---

## 5. 三种工作模式详细设计与并存方案

### 5.1 模式一：Samsung DeX 桌面
1. **有线 + 加密无线 ADB 双通道与安全回退（Miracast 因依赖未公开接口已隐藏）**：
   - 设备通过 **有线 USB ADB** 或 **加密 TLS Wi-Fi ADB（`_adb-tls-connect._tcp`）** 连接且检测为支持 `SemWifiDisplayConfig` 的三星设备 → 默认走 **ADB Native DeX 回环**（支持真 60 FPS、原生鼠标悬停/右键/滚轮、动态缩放、音频与剪贴板，零未公开 Windows 无线驱动崩溃风险），同时允许手动切换至 **虚拟/模拟显示回退**；
   - **Miracast 方案已全平台隐藏搁置**：第三方 Windows Miracast Sink 必须调用未公开私有接口 `wlanapi.dll!WlanNotifyVsIeProviderInt`，真机实测引发 `qcwlan8280.sys` 内核 `BugCheck 0x0000007E` 蓝屏，故不在界面暴露或运行期启用。
2. **完整 DeX 验收探针**：启动后校验三星设备身份与 `SemWifiDisplayConfig` 活跃桌面显示、多窗口 Freeform 调整、底部任务栏、最近任务（`|||`）和右键/滚轮/悬停行为；若仅能以 `--new-display` 启动虚拟桌面，UI 必须明确标识为「虚拟桌面兼容模式」（`INV-06`）。

### 5.2 模式二：Android 手机主屏镜像
- 基于 `scrcpy-server v5.0.1` Display `0`；
- 支持：USB / TLS Wi-Fi ADB、UHID 真键盘鼠标或触控模拟切换、设备音频透传、双向剪贴板同步、横竖屏自适应窗口大小、无边框全屏、PNG 截图与直存 MP4 录屏；
- **亮屏 / 熄屏投屏开关**：通过 `SET_DISPLAY_POWER` 熄灭物理面板同时保持系统未锁屏（提示用户不要按物理电源键以免连带锁屏 DeX），断开时自动恢复亮屏。

### 5.3 模式三：独立 APP 原生窗口（`Pixel_9a_API_36` 已验证，息屏方案见 §9.4）
1. **真实应用图标与名称提取器（无需等待 APK 亦可工作）**：`server/dexhelper` `apps` 子命令（`ActivityThread.systemMain()` + `PackageManager` + `96x96` PNG 渲染）提取真实本地化应用名称、`resizeMode` 与高清 PNG 图标并过滤 WebAPK/十六进制哈希噪声；`internal/dex.ListAppsWithIcons` 落盘缓存并在 `internal/gui` 以 **独立应用启动器网格（App Launcher Grid）** 呈现，单点即刻启动；
2. **无系统边框纯应用融合窗口（`vd_system_decorations=false`）**：默认以 16 像素对齐的 `640x1120/220` 竖屏比例启动 `scrcpy-server v5.0.1`（隐藏虚拟屏 Android 状态栏、导航栏与桌面壁纸），动态缩放按 `1.5×` 像素倍率（`16 px` 对齐）同步至 `TYPE_RESIZE_DISPLAY` 以保持清晰桌面级密度，通过 `TitleBarHidden` 将应用图标、应用名、返回/旋转/截图/录屏/静音与 Windows Snap Layouts 最大化按钮融入原生标题栏；
3. **多窗口并发、Snap Layouts 与单实例迁移**：拖动或 Windows Snap Layouts 改变原生窗口宽高时按 `16 px` 对齐并防抖触发 `TYPE_RESIZE_DISPLAY`。当前 `+pkg` 会先强停再启动，已有任务迁移与回退见 §9.4。

### 5.4 三模式并存真值表
- **主屏镜像 + 独立 APP 窗口（≥2 个）**：允许并存，音频默认跟随当前激活或用户指定的窗口。
- **ADB Native DeX + 独立 APP 窗口**：允许并存（各自占用独立 `display_id` 与编码通道），当总虚拟显示数接近手机硬件编码器上限（Spike S4 探测）时给出警告并阻止静默黑屏。
- **Miracast DeX + ADB 独立 APP 窗口**：技术上可并存（无线 WFD 编码器 + 1–2 路 `scrcpy` 编码器），开启前探测编码器余量并提示延迟/带宽权衡。

---

## 6. 连接后端、自检诊断与音视频管线

1. **三后端统一接入**：
   - **Miracast / Wi-Fi Direct**：动态探测 `wlanapi.dll` 与设备无线状态；若检测到系统自带“无线显示器”占用端口 `7236` 或驱动不支持，自检向导直接给出可执行排查提示。
   - **TLS Wi-Fi ADB**：内嵌 mDNS 监听 `_adb-tls-pairing._tcp` 与 `_adb-tls-connect._tcp`，提供“扫码配对”和“6 位配对码”两种引导；USB 插入后支持“一键转为加密无线 ADB”。
   - **USB ADB**：自动识别厂商提示与授权对话框引导；不支持时诊断驱动/线缆（例如仅充电线缆速率或连接失败）。
2. **自动重连与热切换**：记录设备物理硬件序列号关联；USB 意外拔线时在 30 秒宽限期内尝试切至同设备的已配对 TLS Wi-Fi ADB 续接 DeX 或虚拟显示会话（防止重新登录或丢失应用状态）。
3. **原生视频解码与渲染**：Rust 核心直接调用 Windows Media Foundation `IMFTransform`（DXVA2/D3D11 硬件解码输出 NV12），经零拷贝切片传给 MyGo `ui.Bitmap.UpdateYUV` 由 Direct3D 11 渲染着色器完成色彩空间转换与显示；硬件解码失败时明确回退软解并在 HUD 标注 `[SW]`。
4. **异网与 5G 远程连接架构（手机 Companion App + 用户自有 VPN / EasyTier 组网，M3–M4 规划）**：
   - **场景 A：不同 Wi-Fi / 跨子网 + VPN 或 EasyTier**：原生 Android 无线调试（`_adb-tls-connect._tcp`）在切换 Wi-Fi 后随机分配端口。已提前配对密钥的情况下，Android Companion APK（M3）在手机端通过 `NsdManager` 监听本机 `_adb-tls-connect._tcp` 端口变化，并通过 VPN/EasyTier 加密隧道将最新 `<vpn_ip>:<tls_port>` 告知桌面端，直接驱动完整 `scrcpy v5.0.1`、独立 APP 窗口与 **ADB Native DeX**（M1b 桌面端现已支持直接输入 VPN/EasyTier `host:port` 连接）；
   - **场景 B：纯 5G 蜂窝网络（无 Wi-Fi，无 Root）**：诚实受限于 Android 系统策略（原厂非 Root `adbd` 无线调试要求 `TRANSPORT_WIFI` 网络接口，纯蜂窝链路下原生 `adbd` 无线调试不可开启）；因此纯 5G 场景由手机 Companion APK 通过用户自有 VPN（Tailscale/WireGuard）或 **EasyTier 组网**建立原生 `MediaProjection` + `MediaCodec` H.264/HEVC 视频通道与分级授权 `AccessibilityService` 触控回传通道（全程不绕过 `FLAG_SECURE`/DRM，`INV-09`）；
   - **EasyTier `--no-tun` 用户态避让设计**：由于 Android 仅允许同时激活一个系统级 `VpnService`，`core/androfuse-core` 集成的 EasyTier 以 **用户态（`--no-tun` + 局部代理/端口映射，不接管全局 `VpnService`）** 运行且默认关闭（`INV-07`），既允许用户继续保留原有 WireGuard/Tailscale/校园 VPN，也可零冲突实现 P2P UDP 打洞直连或私有节点中继，并在广域网高抖动下按 RTT/丢包自适应调节码率与 `TYPE_RESET_VIDEO` IDR 恢复。

### 6.5 Android 模拟器（AVD）持续迭代与 Fold 8 阶段测试分工

| 验证项 | 无真机期间用 Android 模拟器（`Pixel_9a_API_36` 等）覆盖 | 必须真实 Samsung Fold 8 / DeX 硬件（本次已完成实测，发布前复验） |
|---|---|---|
| ADB TLS 发现/配对、Emulator 与 VPN 地址连接、`--user 0` 应用清单与权限 | **可全程开发与回归** | 验证 One UI `--user 0` 特殊包行为 |
| `scrcpy v5.0.1` Display `0` 主屏镜像、独立 APP 窗口（`--flex-display` 多窗口与 Snap Layouts）、Mouse/Touch/IME 控制 | **可全程开发与回归**（非三星设备亦可用于验证 `INV-06` 虚拟回退提示） | 验证 Snapdragon 8850（`SM8850`）多路编码器实测并发上限 |
| Media Foundation NV12 + `ui.Bitmap.UpdateYUV` 多窗口渲染、HUD、剪贴板、音频、录屏、Companion APK (`M3`) | **可全程开发与回归** | 长期烤机稳定性（30 min 压测） |
| Samsung Native DeX（`SemWifiDisplayConfig` `127.0.0.1:7236`）、Miracast Wireless DeX（`0.0.0.0:7236`） | **无法替代**（AOSP 模拟器无三星 `SemWifiDisplayConfig` 与无线网卡 P2P） | **本次已采集完整实测数据，后续改动相关协议需保留离线单测，并在正式发布前由用户带真机复测** |

### 6.6 内建可下载 Android 虚拟机（Built-in Downloadable Android VM，M3–M4 规划）
- **定位与体积控制**：基础安装包零内置镜像膨胀；提供按需一键下载并校验 SHA-256 的内置轻量 Android 虚拟机运行环境（存放于 `%LOCALAPPDATA%\AndroFuse\vm\`），让没有实体 Android 手机的用户也能直接在 Windows 上以「独立 APP 原生窗口」和虚拟桌面运行 Android 应用。
- **架构对等（`INV-10`）**：Windows 11 原生 `ARM64` 下载原生 `arm64-v8a` 系统镜像并通过 WHPX 硬件加速运行；Windows `x64` 下载 `x86_64` 镜像并通过 WHPX/AEHD 加速运行（严禁以跨架构模拟宣称原生支持）。
- **无头托管与无缝接入**：由 `androfuse-svc` 提供 `vm.download` / `vm.start` / `vm.stop` / `vm.status` 控制，默认以无窗口模式（`-no-window`）在后台启动并自动接入 AndroFuse 统一设备中心与租约账本（`INV-02`、`INV-03`），支持冷启动一键下载、启停与镜像清理。

---

## 7. Android Companion APK（可选增强，同仓构建）

沿用 Kyokai `0.8.1` 的统一工程模式，在 M3 于本仓库引入 `internal/androidhost`（`//mygo:native` Kotlin + `libandrofuse_core.so` arm64-v8a，16 KB 页对齐），共用 Go 逻辑与图标资产；**所有基础镜像与 Miracast DeX 绝不强制安装此 APK**。

### 7.1 优先能力（P1，随 M3 交付）
1. **应用信息与高清图标**：拉取已安装可启动应用列表、自适应图标、`resizeableActivity` 兼容属性及是否受 `FLAG_SECURE`/工作资料限制，供桌面端 APP 启动器展示与标注；
2. **通知同步与快捷回复**：通过用户明确授权的 `NotificationListenerService`，将手机通知同步为 Windows 原生通知并支持内联回复与点击直接以「独立 APP 窗口」打开对应应用；
3. **双向剪贴板**：弥补 Android 10+ 后台剪贴板读取限制，配合桌面端双向同步文本/图片，并提供系统分享菜单“发送到电脑”；
4. **文件浏览、传输与拖放**：基于 SAF 授权访问指定目录，支持断点续传；桌面向独立窗口或设备卡片拖放文件/APK 直接传输或触发安装引导，手机端可将文件/文件夹发往 PC；
5. **实时设备状态**：电量、充电状态、温度/过热告警、当前连接方式、折叠屏铰链姿态与当前可用编码器状态；
6. **APP 接力（Continuity）**：一键将手机当前前台应用无缝迁移到桌面「独立 APP 窗口」，或将桌面独立窗口无缝迁回手机主屏；
7. **虚拟显示异常恢复守护**：当手机因断网、崩溃残留未销毁虚拟显示或 `overlay_display_devices` 时，通过 Companion 守护机制清理（支持无感本地检测，涉及跨应用清理需明确说明并在用户可选开关下采用 ADB `WRITE_SECURE_SETTINGS` 或 Shizuku 分级授权，绝不要求 Root）。

### 7.2 后续能力（P2，M5 规划）
- **Android Widget**：桌面与锁屏快速连接微件、Quick Settings 磁贴；
- **手机摄像头作为 Windows 摄像头**：通过 Companion `Camera2` 编码流配合 Windows 虚拟摄像头源输出；
- **PC 摄像头 / 麦克风传入 Android**：在授权前提下将 PC 音视频桥接至手机端输入通道（需评估系统合规路径，不依赖破坏系统安全性的 Hook）；
- **可授权 MCP 控制接口**：默认严格关闭，开启需显式生成短期局部令牌、限制允许动作白名单并在 UI 显示实时操作审计日志与一键急停。

---

## 8. 界面体验、自检诊断与国际化要求

- **UI 设计**：现代简洁的 MyGo 原生界面（深/浅色、跟随系统、中/英文切换、高 DPI 与跨屏不同缩放比适配）；包含「设备主页」「三模式入口与并存面板」「APP 启动器」「环境自检与日志」「设置」与「系统托盘」；支持 MyGo Ed25519 签名自动更新。
- **真实遥测悬浮 HUD**：每个投屏/DeX/独立 APP 窗口提供可折叠浮动状态条，实时展示：
  - 连接方式（USB ADB / TLS Wi-Fi ADB / Miracast）与当前 DeX 实现方案（Native Loopback / Miracast / Fallback）；
  - **预设目标 vs 实际协商分辨率与实测 FPS**、编解码器（H.264/HEVC + HW/SW）、解码耗时（ms）与码率。
- **环境自检与排障中心**：主动检测本机架构是否原生（禁止 x64 转译跑 ARM64）、Media Foundation H.264/HEVC 硬解可用性、Wi-Fi Direct / Miracast IE 接口状态、系统无线显示器冲突、ADB 路径与设备属性（`ro.build.version.oneui` / SDK）。

---

## 9. 里程碑规划、先行 Spike 与交付顺序

### M0：项目初始化、深度调研与自检基线（✅ 已完成）
- **已完成**：仓库初始化（`GPL-3.0-only`）、参考项目代码/许可证审计、`PLAN.md` 与 `doc/en-us/` ↔ `doc/zh-cn/` 双语文档体系、`resources/icon.svg` 全平台 PNG 管线、`core/androfuse-core` ABI v1 + 真实主机自检（Windows 11 ARM64 原生验证、Media Foundation MFT 探针、Wi-Fi Direct 探针）、MyGo 原生 UI 外壳与 `androfuse-svc check`。

### M1a：协议引擎、原生 NV12 解码、双通道 DeX 与真机 Spike 验证（✅ 协议、离线回放与 Fold 8 实时 S1/S2/S4 均已实测通过）
- **已完成**：
  1. `tools/fetchdeps`（固定 SHA-256 校验下载 Apache-2.0 `scrcpy-server-v5.0.1` 至 `.dev/cache/`）与 `tools/builddex` + `server/dexhelper`（无 Root UID 2000 `androfuse-dex-helper.jar`：`probe`/`serve`/`recover`，`SemWifiDisplayConfig` 回环、`127.0.0.1:7236` RTSP M1–M7 与初始 DPI ≥ 160 规则）；
  2. `core/androfuse-core` **C-ABI v2**：`scrcpy.rs`（`scrcpy v5.0.1` 线协议 + UHID 键鼠描述符）、`miracast.rs`（RTSP/RTP/MPEG-TS/UIBC + Windows `WiFiDirectAdvertisementPublisher`/`WlanNotifyVsIeProviderInt` 接收端广播）、`mf_video.rs`（Media Foundation + D3D11 DXVA H.264/HEVC NV12 解码与 `MF_MT_FRAME_SIZE`/`MF_MT_MINIMUM_DISPLAY_APERTURE` 对齐）及 `androfuse_decoder_open/push/pull_nv12/close`；
  3. Go 运行时包：`internal/core`（`NV12Ring` 零分配双缓冲）、`internal/lease`（`leases.json` 原子租约账本 `INV-03`）、`internal/adb`（`MaskSerial`/`DeviceHash`/`--user 0` 安全探测）、`internal/scrcpy`（协议编解码、直连 `Session`、脱敏回放样本与 `ui.Bitmap.UpdateYUV` 渲染闭环测试）与 `internal/dex`（回环会话与 One UI 9 `EvaluateTruth` 校验 `INV-06`）；`androfuse-svc probe [--json] [--test-miracast]`；
  4. **真机与主机实测结果（Fold 8 `SM-F971U1`，Android 17 / SDK 37，One UI 9.0 `90000`，`SM8850` + Windows 11 ARM64 build `26300`）**：
     - **`Spike S1`（Display 0 → Media Foundation DXVA → `ui.Bitmap.UpdateYUV`）**：H.264（`810x1280`，`hw=true`，`avg_decode_us=4454`）与 HEVC（`810x1280`，`hw=true`，`avg_decode_us=3227`）均在真机实测通过；离线 64×48 回放与稳态 0 分配测试常驻通过；
     - **`Spike S2`（ADB Native DeX 回环 + UHID）**：`androfuse-dex-helper.jar` 在 One UI 9.0 成功调用 `SemWifiDisplayConfig$Builder` 拉起完整 DeX（`id=12`、`wfd=2`、`1920x1080`、`hw=true`、注入 UHID 鼠标移动；首测发现息屏冷启动偶发连接中止，亮屏后稳定连接，已同步提示至平台文档）；
     - **`Spike S3`（Miracast 接收端调研结论 — 已全平台隐藏搁置）**：第三方 Windows Miracast 接收必须依赖微软未公开的私有接口 `wlanapi.dll!WlanNotifyVsIeProviderInt`；2026-11-24 在 Windows 11 ARM64（`build 26300`）+ Fold 8 真机实测与重写复测中，外部手机发起 P2P Miracast 关联均直接触发高通无线网卡内核驱动 **`qcwlan8280.sys`（`1.0.4122.4000` WiFiCx）`BugCheck 0x0000007E`（`0xC0000005`，WER 事件 `1019`）蓝屏重启**。鉴于依赖未公开系统内部接口违反稳定性原则，Miracast 方案已在全平台 UI 中隐藏并在运行期禁用，无线 DeX 统一采用已真机验证稳定的 **加密 TLS Wi-Fi ADB Native DeX**；
     - **`Spike S4`（四路并发 + `flex_display` + `INV-03` 清理）**：真机同屏稳定并发 4 路流（Native DeX `1920x1080` + 计算器 `1080x720` + 时钟 `1080x720` + 主屏 `1080x814`），并实测 `flex_display` 动态 resize 至 `1280x800`（`resizedAck=true`）；退出后 `dumpsys display`（`activeDisplayState=0`）、`adb forward --list` 与 `leases.json` 均为零残留。

### M1b：桌面可用闭环（`0.1.0` — ✅ 核心闭环、模拟器无边框独立窗口、本地守护与音视频采集均已实测通过）
- **已完成**：
  1. **有线 + 无线双通道真实窗口闭环**：`internal/adb` 接入 TLS 无线 mDNS 发现/配对/直连、`MaskEndpoint`（`INV-08`）、`WakeScreen` 冷启动唤醒、`emulator-*` 识别与 `--user 0` 应用枚举；`internal/scrcpy` 接入 `PointerIDMouse`（分显示路由悬停/左键/右键/拖拽）、定点数滚轮、`InjectKeycode`/`InjectText` 与熄屏控制；
  2. **Rust `androfuse-core` C ABI v4 与桌面原生窗口验证**：桌面端 `androfuse.exe` 在 Fold 8 真机上实测验证了有线 USB 与加密 TLS Wi-Fi ADB 下的手机主屏镜像与 **Samsung Native DeX 桌面窗口**（`TestLiveFold8WirelessAndInteractiveDeX`：`id=27`、`1920x1080`、DXVA 硬解 `decode_us=3198`、动态 `Resize` 至 `1600x900`）；Miracast Sink 因触发 Win11 ARM64 高通网卡驱动 `BugCheck 0x0000007E` 已在代码层默认熔断并在界面移除入口；
  3. **独立 APP 原生窗口重构（`Pixel_9a_API_36` 实测通过）**：
     - `server/dexhelper` 新增 `apps` 子命令，通过 `ActivityThread.systemMain()` + `PackageManager` 提取真实本地化应用名称、`resizeMode` 与 `96x96` PNG 图标并过滤 WebAPK/十六进制哈希噪声（`18/18` 实测通过），由 `internal/dex.ListAppsWithIcons` 落盘缓存并在 `internal/gui` 渲染为 **应用启动器网格**；
     - `SessionModeApp` 默认启用 `544x960/200`（16 像素对齐）、`vd_system_decorations=false`、`flex_display=true` 与 `TitleBarHidden` 自定义应用标题栏（绑定应用 PNG 图标、名称、返回/旋转/截图/录屏/静音与 Windows Snap Layouts 最大化按钮），动态 resize 网格按 `16 px` 对齐并实测 `544x960 -> 720x1280`（`resizedAck=true`、DXVA `hw=true`、退出零残留）；
  4. **`androfuse-svc run` + `internal/localapi`**：Windows AF_UNIX NDJSON 守护服务，内置 `SIO_AF_UNIX_GETPEERPID` + Windows SID 同用户校验与启动期 `leases.json` 自动恢复；
  5. **音视频与输入完善**：Rust `wasapi_audio.rs` 共享模式 WASAPI PCM 播放器（C ABI v4）+ `scrcpy` `audio_codec=raw` 音频透传（不支持音频时安全降级）、双向剪贴板同步（设备→PC 与 `Ctrl+V`/按钮 PC→设备）、`SaveNV12AsPNG` 截图与 `MP4Recorder` 零重编码分片 MP4 录屏。

### M2：Samsung DeX 完整体验完善与多设备稳态（`0.2.0` — 🚧 2026-11-25 热切换根因已修复，Wi-Fi 断连实测通过，待物理 USB 拔线复测）
- **已落地（基础能力）**：
  1. **单设备多传输去重聚合（`INV-02`）**：`internal/adb` 通过 `getprop ro.serialno` 硬件哈希将同一台手机的有线 USB 与加密 TLS 无线 ADB 合并为一张统一设备卡片（`MergeDevices`/`UnifiedDevice`，`localapi` 同步返回 `unified_devices`）；
  2. **路由策略选择器与编码器并发余量保护（`INV-01`、`INV-06`）**：`FormatOneUIVersion` + `SelectRoute` 与编码通道计数保护已在 Fold 8 自动化测试通过。
- **热切换**：根因与修复见 `doc/en-us/protocols.md`（`serve` 脱离 adb 会话启动）；剩余物理 USB 拔线复测（§9.1 第 1 项）。

### M3：Android Companion APK 与跨端协同（`0.3.0` — 🚧 协议/宿主/UI/EasyTier `--no-tun` 托管与 APK 构建工具已就绪，待真机系统权限联调）
- **M3a 已落地（内建可下载 Android 虚拟机，§6.6）**：
  - 新增 `internal/vm`（`NativeABIForArch`、`Provision` 官方仓库清单解析与校验下载、`Start` `-no-window` 无头启动、`Stop` `adb emu kill` 干净清理、`DeleteManaged` 镜像回收）、`localapi` `vm.*` 控制接口、`androfuse-svc run` 托管以及 GUI「内建 Android 虚拟机」一键下载/无头启停卡片；
- **M3b 已落地（同仓 Companion 协议/宿主/UI、EasyTier `--no-tun` 与 APK 构建工具）**：
  1. 新增 `internal/companion`（TLS 1.3 + 自签证书 SHA-256 指纹固定 + 常量时间配对码校验 + 遥测/剪贴板/通知回复/文件防穿越传输/应用接力/显示守护/无线 ADB 信标协议，全链路回环单测通过）与 `internal/androidhost`（Android sysfs 电量温控探针、`companion.json` 持久化、脱敏审计日志及 MyGo 移动端分级授权界面）；
  2. 新增 `internal/androidbridge`（安全权限状态探测接口）与 `packaging/android/kotlin/com/yuanzhe/androfuse/CompanionServices.kt`（`NotificationListenerService`、`TileService`、`MediaProjection` 与 `ACTION_OPEN_DOCUMENT_TREE` Kotlin 桥接骨架）；
  3. 新增 `internal/mesh`（默认关闭、用户态 EasyTier `--no-tun` 端口转发与密钥/IP 脱敏，全单测通过）及 `tools/buildapk`（支持 Linux/Windows 构建 `arm64-v8a` APK 并校验 `zipalign -c -P 16 4`）；
  4. 桌面 GUI 接入可选「Android Companion 协同与异网直连」卡片（不强制安装 APK，`INV-11`）；后续仅余物理真机上的系统权限端到端联调。
- **Done When**：内建 VM 支持原生架构下载/无头启停并无缝运行独立 APP 窗口；卸载 Companion APK 时基础有线/无线 ADB 模式 100% 正常；安装并显式授权后 P1 全部跨端协同功能通过真机端到端验收。

### M4：双架构正式发布、Windows 10 评估与长稳打磨（`0.4.0` — 🚧 签名/PE 校验/打包脚本与 GitHub CI/Release 工作流已落地，待真机 x64/Win10，30 分钟压测已在模拟器通过）
- **已落地（工程与 CI/CD 基础设施）**：
  1. 新增 `internal/bundlesig` + `tools/sign`（对齐 Kyokai 的 Ed25519 `bundle.json` + `bundle.sig` 辅助包签名与 `keygen` 工具）与 `scripts/build.sh`（许可随包、核心 DLL、PE 校验、Bundle 签名、NSIS 安装包/ZIP）；
  2. 新增 `tools/checkpe`（逐一验证输出 `.exe` / `.dll` 为原生 `0xAA64` / `0x8664` PE，拒绝转译，`INV-10`）；
  3. 新增 `.github/workflows/ci.yml` 与 `.github/workflows/release.yml`（Win11 ARM64 + Win11 x64 + Android arm64 构建、`govulncheck`、`gitleaks`、`cargo deny` 与 `SHA256SUMS.txt` 发布流程；不自动打 Tag）。
- **待真机硬件验收**：Windows 11 `x64` 真机与 Windows 10（`19045+`）安装/运行实测、多显示器跨屏高 DPI、休眠唤醒，以及真机上的 30 分钟连续烤机压测（模拟器 30 分钟压测已通过，见 `doc/en-us/platform-notes.md`，`internal/scrcpy` 的 `TestLiveSoak` 可复用）。
- **Done When**：双 Windows 架构均在真实硬件完成安装、升级、卸载与全套验收清单。

### M5：后续增强（`0.5.0+` — ✅ 软件主干已落地，待真机权限联调与独立 COM 驱动评估）
- **已落地（M5 本地 MCP 控制面，`INV-07`、`INV-08`）**：新增 `internal/mcp`（默认关闭、仅绑定 `127.0.0.1`、30 分钟临时密钥常量时间校验、按工具白名单与一键紧急停止、脱敏审计日志）并接入 Settings 面板，退出主窗口时自动执行 `EmergencyStop()`。
- **已落地（M5 Android 小组件与双向音视频桥接）**：
  1. 新增 `AndroFuseWidgetProvider`（`CompanionServices.kt`）与 `internal/androidbridge.SyncCompanionWidget` 状态联动；
  2. 扩展 `internal/scrcpy` 支持 `video_source=camera`（前后摄切换/分辨率/帧率）与 `audio_source=mic` 采集；
  3. 新增 `internal/avbridge`（本机防越权 MJPEG 流、`MFCreateVirtualCamera` 系统能力诚实探测与 `StreamMic` 经 Companion `MediaBridge` 加密隧道回传 WASAPI 采集 PCM 帧）及 C ABI v5 真实 WASAPI `WasapiMicCapturer`（`androfuse_mic_*`）；
  4. 新增 `packaging/android/AndroidManifest.services.xml` 与桌面 Settings 页 EasyTier（`--no-tun`）托管配置卡片、Companion 面板 PC 麦克风一键回传按钮；
  5. **诚实边界**：尚未打包需要管理员签名/安装的独立 Windows COM `MFCreateVirtualCamera` Media Source 驱动，当前通过原生预览窗口 + 本机防越权 MJPEG 流提供通用接入能力；PC→Android 在非 Root 手机上通过 Companion App 会话内接入，暂未做全系统 HAL 虚拟设备注入；真实硬件验收需接真机。
  6. **独立虚拟摄像头驱动评估结论（2026-11-25）**：`MFCreateVirtualCamera` 仅 Windows 11 可用，帧服务器（Frame Server）加载的 Media Source COM 组件只能注册在 HKLM（需管理员、`regsvr32` 或安装程序写注册表），不能注册在 HKCU；「所有用户」可见的虚拟摄像头同样要求管理员。因此可行做法是：单独的原生 Media Source DLL（x64 与 ARM64 各一份，保持 `INV-10` 原生对等），由 Windows 安装包的可选组件在用户明确同意后以管理员身份注册，运行时由 `internal/avbridge` 以「仅当前会话」方式创建摄像头并把手机画面送入；Windows 10 只能走 DirectShow 滤镜路线，不作为重点。实现前该能力保持「未支持」。

---

### §9.1 下一阶段重点规划（2026-11-25 实测反馈后修订）

内置 EasyTier 组网、首次配对自动入网与随机端口、Companion 待机与省电模式、`serve` 热切换根因修复、`devices.json` 设备记忆与经组网重连、桌面端与手机端前端重做、安装包附带伴侣 APK 均已落地，行为见 `doc/en-us/architecture.md`、`doc/en-us/protocols.md` §6，实测证据见 `doc/en-us/platform-notes.md`。以下为仍未完成的部分：

#### 1. 跨网与真机联调
1. ~~经公网中继的 Companion TLS~~ 已于 2026-11-26 在 Fold 8（5G）实测通过（见 `doc/en-us/platform-notes.md`）；仍待实测：5G 下「通过伴侣共享屏幕」的完整画面流，以及 adb 离线时经组网自动重连无线调试（伴侣隧道）的整套流程；
2. 真机 Wi-Fi ↔ 蜂窝切换时的 `NetworkCallback` 事件与「省电」模式下的整机耗电（模拟器无法断开虚拟网络，也无法归因射频耗电）；
3. **物理 USB 拔线复测**：在 `androfuse.exe` 中 USB 启动 DeX 后拔线，确认自动切到 Wi-Fi。

#### 2. 手机端自连本地无线调试（`INV-09`、`INV-13` 合规）
- **已知结论**：无线调试仅在连接 Wi-Fi 时运行，纯蜂窝网络下无法自连，跨 5G 场景由内置 EasyTier 直接转发到手机的 `adbd`；首次配对必须由用户在系统「无线调试 › 使用配对码配对」中看到 6 位码（SPAKE2 + TLS，AOSP `adb pairing`，Apache-2.0）。
- **AVD 结论（2026-11-25）**：伴侣在保存无线调试端口前从 App 进程向 `127.0.0.1:<port>` 发送 CNXN 探测；在 `Pixel_9a_API_36` 上 App 域可连到 adbd 的 TCP 监听（明文 5555，按 `INV-07` 拒绝保存），说明 SELinux 不阻断回环连接；该镜像没有 Wi-Fi 射频，无线调试会被系统立即关闭，TLS 端口无法在模拟器上试。
- **设计**：自连仅用于手机端自愈（断线后清理残留虚拟显示、保持端口信标准确），远程运维走 EasyTier 端口转发；ADB RSA 密钥存于 Android Keystore 包装的私有存储（`INV-08`），每次配对需用户确认（`INV-09`）。
- **待实测**：Fold 8 上在安全页填入无线调试端口，确认显示「无线调试在此端口应答」（STLS），以及 One UI 9 是否对回环连接另有限制；通过后再实现 App 内配对与自连。

#### 3. 前端重做（V3，参照 Kyokai）
- **已实现（2026-11-26）**：按 [design/README.md](design/README.md) 重写原生界面、ARB 文案目录与文档（行为见 `doc/en-us/architecture.md` 的 `internal/gui` 行与 `doc/en-us/protocols.md` §6）：只填地址连接与端口查找、手机名称/改名/厂商标志、Kyokai 式外壳（单标题栏窗格、决定卡、设置面板与搜索、+ 选择器、`Ctrl K`）、最多 8 个网络（核心多实例）、经伴侣隧道使用无线调试（`tunnel.open`）与 NsdManager 自动发现端口、移动网络下伴侣共享屏幕（`share.open`）、托盘子菜单、MyGo 签名自动更新、本机助手逐次允许卡片。
- **仍未完成**：
  1. 供其他应用使用的手机摄像头组件（M5 第 6 项：单独的原生 Media Source DLL，安装包以管理员身份注册）——界面标为「尚未提供」；
  2. 移动网络下共享屏幕时的点按与输入：MyGo 插件无法附带无障碍服务所需的 XML（`canPerformGestures`），目前只有返回、主屏幕、最近任务；需要 MyGo 支持插件资源后再做；
  3. 手机通知在 Windows 通知中内联回复：MyGo 通知不支持回复输入，伴侣协议也还没有通知推送通道；
  4. 真机验证：隧道与 NsdManager 需要有 Wi-Fi 的真机（模拟器没有 Wi-Fi 射频）；`androfuse.exe` 中实测窗格停靠、弹出与分屏；Fold 8 展开态（`>= 680dp`）双栏布局。


#### 4. 2026-11-26 实测反馈与 v0.1.0 收尾现状
以下项已在 `v0.1.0` 收尾中完成并通过全套自动化测试、`vet`、`i18n`、`checkdocs` 与渲染测试：
- 自检不再停止共享核心、伴侣证书密封持久化、由设备 ID 派生伴侣端口、每台电脑单独配对、伴侣服务自启、连接后自动同步伴侣/组网、失效无线 adb 连接 10 秒内断开、在网手机显示「网络在线」、电量取自 `BatteryManager`、摄像头原位切换、手机端全部分区（含权限与安全页）与语言/通知点击打开应用；
- EasyTier 主机名缩写为紧凑格式 `AF-<p|c>-<id> <name>`（兼容旧 `AndroFuse-<kind>-<id>`），避免 32 字符截断；
- `watchScrcpyEnd`、「连接手机」卡片、本机助手的残余 `err.Error()` 均改为通俗提示与脱敏日志；
- Fold 8 真机的摄像头切换、新版手机端界面与展开态双栏已部分实测通过（记入 `platform-notes.md`）。

仍延后至 `0.1.0+` 后续迭代的事项：
1. **5G 免线持久化方案（见下方 §9.2）**：在 Wi-Fi/USB 时拉起脱离 `adbd` 的自建轻量 `uid=2000` 常驻守护进程（`PLAN.md` §9.2）。
2. **真机补充联调**：物理 USB 拔线热切换复测；5G 下「通过伴侣共享屏幕」完整画面流与约 10 秒状态切换；经 OpenWRT 路由先直连后退回隧道的实测；Fold 8 上 `AF-p-` 新格式主机名与安全页局部回环探测复测。
3. **纯在网手机实时状态**：为仅通过组网可达（尚未建立即时伴侣会话）的手机维持按需低功耗状态查询，以显示实时电量与温度。
4. **手机端开机自启**：确认 MyGo 插件清单是否支持 `BOOT_COMPLETED` 接收器。

---

### §9.2 v0.2.0 架构路线：自建轻量 `uid=2000` 常驻守护进程与三层状态机（Deep Research 结论落地）

基于对 Android 14–17（API 34–37）与三星 One UI 7–9 的底层调研与源码核实，`v0.2.0` 采用**「自建权限收敛轻量 `uid=2000` 守护进程 + 零端口 Binder/Socketpair 本机 IPC + 三层无感降级状态机」**：

1. **三层运行态状态机**：
   - **Tier 1（激活引导态 — 支持仅 USB 调试、免开无线调试）**：用户保持「USB 调试」开启与「默认 USB 配置 = 仅充电/不传输数据」，插一次 USB 线（2 秒）即可拉起脱离 `adb shell` 会话的 `uid=2000` 常驻守护进程（`server/dexhelper daemon`），**无需开启无线调试，也绝不启用明文 `adb tcpip 5555`**；若用户在 Wi-Fi 下想免线重激活，无线调试作为可选入口。
   - **Tier 2（纯 5G / 跨网常驻高权态）**：离开 Wi-Fi 切入纯 5G 后，只要「USB 调试」仍开，`AdbService.stopAdbd()` 不会重启 `adbd`，守护进程在同 cgroup 内以零主动唤醒状态常驻。PC 经内置 EasyTier → Companion TLS 1.3 → 本地 `Binder + socketpair FD` 驱动 Native DeX、独立应用窗口、`scrcpy` 与 UHID 输入，免疫未来可能封堵 `127.0.0.1` ADB 的策略风险；Companion 异常退出时通过 `IBinder.linkToDeath()` 立即销毁残留虚拟显示。
   - **Tier 3（纯 5G 重启冷启动降级态）**：手机在纯 5G 下重启后 `adbd` 无合法 STA Wi-Fi（`AdbDebuggingManager` 硬校验 `WifiInfo.getNetworkId() != -1`），通过 `binderDied` 诚实降级为已落地的 `MediaProjection` + `AccessibilityService`（`share.open` / `input.key`），待重连 Wi-Fi 或 USB 后自动恢复 Tier 1。
2. **本机跨沙箱 IPC（SELinux Enforcing 合规）**：
   - `untrusted_app` 主动 `connectto` `shell` 抽象套接字受 SELinux 拦截，因此由 `uid=2000` 守护进程经 `IActivityManager.getContentProviderExternal` + `IContentProvider.call("sendBinder")` 向 Companion 的 `AndroFuseDaemonProvider` 推送受限 `IBinder`。
   - 守护进程对所有 Binder 调用强制执行内核级 `Binder.getCallingUid() == expectedAppUid` 校验（不暴露通用 Shell 执行接口），并通过 `Os.socketpair` + `ParcelFileDescriptor` 传递零拷贝流通道；若遇特定 OEM Knox 拦截 FD 传递，保留「经已认证 Binder 通道交换一次性令牌 + 随机回环端口」回退方案。
3. **版本断层与 One UI 体检**：
   - 运行时探测 `ADD_TRUSTED_DISPLAY`（规避 Android 15 / API 35 回归，兼容 Android 14 / 16 / 17 与 One UI 8–9 原生 DeX）。
   - 分阶段推进：**Phase 1–3 与真实机体验闭环优化已落地，并在 `Pixel_9a_API_36`（Android 16）与 Galaxy Z Fold 8（`SM-F971U1`，Android 17 / One UI 9）端到端实测通过**：`dexhelper daemon`、`ContentProvider` + `Binder` + `Os.socketpair` FD 零拷贝桥接（Fold 8 `pid=31485`、`trusted_display=true`、`fd_verified=true`、零 `avc: denied`）、`daemon.open` / `daemon.ctrl` 经 Companion TLS 串流主屏交互镜像、**真 Samsung Native DeX**（`dex:1920x1080/160`，12 帧、`1920x1080`、DXVA `hw=true`）与 `1920x1080/200` `FlexDisplay` 虚拟桌面（11 帧、DXVA `hw=true`）及模拟器 `544x960/200` 无边框独立应用窗口；随后补齐 Companion 端 `start_app` 独立应用窗口与本地 `apps.json` 缓存对称能力、桌面端无线连接策略选择（`仅 Companion` / `双通道 ADB 优先` / `双通道 Companion 优先` + `自动快速切换并升回 ADB`）、Android `WatchNetwork` 网络切换组网防抖重绑、TCP Keepalive `3s`、5G ⇄ Wi-Fi 会话顶部状态反馈与一键重连及自动升回 ADB 逻辑；仅充电 USB 拔线与 Doze 息屏唤醒存活待补测。

---

### §9.3 v0.2.6 增强协同与无线调试统一：待真机验证

行为见 `doc/en-us/protocols.md` §8「Daemon feature level 2」与 `doc/en-us/architecture.md`，模拟器与 Fold 8（经 EasyTier）证据见 `doc/en-us/platform-notes.md`。仍待 Galaxy Z Fold 8 实测：下一个版本发布时，在 Fold 8 上经守护进程安装伴侣更新（模拟器上调试签名与发布签名均已通过）。

### §9.4 独立应用息屏运行（2026-12-23，研究完成，尚未集成）

**目标**　仅改变 `SessionModeApp`。手机已息屏时冷启或迁移已有任务，两块物理面板均不得闪亮。亮屏启动后按电源键，窗口应持续渲染并响应输入，可并行、多次缩放、重置、断线重连。手机仍可独立锁定、唤醒、解锁。关闭任一窗口只回收该会话，最后一窗关闭后尊重手机此刻的用户选择。遵守 `INV-01/03/04/05/07/08/09/10/12/13`。禁止全局唤醒、强制睡眠、先亮后关、调低亮度、遮罩、循环唤醒、代解锁或采集受保护内容。

**决策**　先把守护器改成默认不干预电源，再给共享组设备增加可选的 **VirtualDeviceManager（VDM）关联显示**，复用 scrcpy 编码 Surface 与控制协议。普通虚拟显示在已证实隔离的系统上仍是低成本路径。Fold 8 的普通路径不可承诺双面板 OFF 时可用。VDM 原型已证明显示与传输可行，首次授权、锁屏期间的访问边界和产品可部署性仍是发布阻塞项。未通过时明确提示当前设备无法安全息屏运行，允许用户自行亮屏后继续。不得自动降级为旧唤醒策略。

#### 9.4.1 已定位的调用链和实机证据

依据为 `main@204bcd6`、版本 `0.2.6`、固定 `scrcpy-server v5.0.1`。详见[双语实测记录](doc/zh-cn/platform-notes.md)与[逐版本源码依据](doc/zh-cn/upstream.md)。数据来自本项目代码与独立原型。时间和组号是观测样本，不写入业务判断。

1. **直连**　`internal/gui/runtime.go:LaunchAppWindow` 组装 `+pkg`、`640x1120/220`、flex、无系统装饰。`internal/scrcpy/session.go:StartADB → BuildServerArgs` 推送会话副本，建立 `adb forward`，独立应用 `power_on=false`。握手后 `StartFromConns` 打开解码器并立即发送 `protocol.go:EncodeStartApp`（类型 16，1 字节长度）。`serverLogWriter` 解析新显示，`gui/session_win.go:startADBAppGuardAsync` 等待 ID 后经 `internal/dex/appguard.go:StartAppGuard` 启动 `Main appguard`。**启动包与守护器并发，现有组检查晚于发包和取锁。** `internal/adb.Client.WakeScreen` 的 `224` 位于 `internal/dex/dex.go:StartNativeLoopback`，不在此路径。Rust `scrcpy.rs`、`mf_video.rs`、`internal/core` 负责帧和硬解，不发手机电源命令。
2. **增强协同**　无线且已有伴侣绑定时 `LaunchAppWindow` 可转入 `LaunchDaemonAppWindow`。`daemon_session.go:daemonAppOpen → openDaemon → companion.OpenDaemonStream` 经 TLS `daemon.open/ctrl`、`internal/androidhost/host.go`、`internal/androidbridge/power_android.go`、`android/Daemon.kt:TX_OPEN_SESSION` 到 `Daemon.java`。`isAppMode` 时同样 `power_on=false`。`start_app=` 作为服务端参数在 v5.0.1 仅触发未知参数警告，实际启动仍由 `startDaemonScrcpy → StartFromConns` 发类型 16。日志异步附加守护器，缺日志时按新增同名显示猜测 ID（并发竞态）。守护器可比直连更早取锁，不得把直连时间顺序硬套到守护进程。
3. **建屏和首帧**　`NewDisplayCapture.startNew` 经 `wrappers/DisplayManager.createNewVirtualDisplay` 直接创建 VirtualDisplay。`Controller.startApp` 等待显示映射，`Device.startApp` 遇 `+` 先 `forceStopPackage`，再 `NEW_TASK + setLaunchDisplayId`。Activity 提交缓冲区、窗口可见、编码器输出和 PC 解码是四个不同事件。`Controller` 仅在 `powerOn && displayId==0` 执行启动电源键。还要防止应用的 `turnScreenOn`、`BACK_OR_SCREEN_ON`、显式电源键、输入焦点回落到默认屏或关闭时恢复面板。禁止在组未确认时先启动目标活动。
4. **实测因果**　原实现先取 CPU 锁、`SCREEN_BRIGHT_WAKE_LOCK | ACQUIRE_CAUSES_WAKEUP`，再 `userActivity`，最后 `queryDisplayGroupId`。反射失败返回 0，初始对象缺失又可保留 `shared=false`。Fold 8 上 `dumpsys display`、`PowerGroup`、锁的 `displayId/powerGroupId` 独立证明真实共享。以计算器 `wm_create_activity` 为零，双面板 OFF 的直连显示 50 在 +147.63 ms 提交首缓冲，+564.55 ms 取亮屏锁，+565.04 ms 组 0 因同名锁唤醒，+577.58 ms `wakeUpWithDisplayId`，+584.82 ms 内置屏 ON。带 `--display-id` 的命令仍作用于该屏所属组。单独执行该命令也会亮屏。退出时已有锁释放，手机仍锁定且亮着，`goToSleep` 尝试不保证恢复。
5. **二次唤醒**　`AppGuard.java:onDisplayChanged` 监听目标虚拟屏，180 ms 后重取锁和刷新活动，再过 160 ms 可命令唤醒。亮屏启动显示 56 后发送 `KEYCODE_SLEEP`，物理屏 OFF 后 +205.01 ms 重取唤醒锁，+238.85 ms 物理屏重新 ON，不需要命令。单独触发无亮屏锁的延迟恢复路径，约 357 ms 后组 0 也会被命令唤醒。初始化分支还有直接命令。任务检查 600/1500 ms、栈变动防抖、恢复最近任务和重启包也会重新触发 Activity 策略。`stallGuard` 在 3 秒无首帧或输入后 1.5 秒无新帧时请求重置，最短间隔 5 秒。Go 与 Daemon 的重置日志和 flex 请求分别延迟 150/500 ms 对目标屏 `power-off/power-reset`。后者可扰动显示状态，未见其导致本轮首次物理 ON。旧版关闭物理面板曾冻结虚拟屏，见 v0.2.4 历史记录，本轮未重复强关面板。
6. **桌面与空闲复核**　MyGo 临时启动器走真实 `LaunchAppWindow`，原显示 59/组 0 亮屏，原型显示 60/组 30 双 OFF、缩放至 `608x1088` 后硬解计数 39→92，退出后租约清空。独立组 28 无锁和组 29 被动持锁分别空闲至少 44 秒后均正常响应。优先选无锁，离电深睡仍需验证。所有时间线均排除人工碰触的采样段。

#### 9.4.2 可复现的变量与路线选择

公共条件为同一台 Fold 8、UID 2000、非 Root、锁屏、H.264、无音频、`power_on=false`。数字为 `VirtualDisplayConfig` 请求掩码和 `dumpsys display` 适配器 `mFlags`，非 `DisplayInfo.flags`。除 A 外不取唤醒型锁。虚拟屏 `committedState=UNKNOWN` 时以 SF、焦点及变化帧交叉核实。B 的 DOZE 对照能出 79 帧，但两块物理屏真正 OFF 时为零。不能将 DOZE 或 `mWakefulness=Awake` 直接翻译成物理亮灭。

| 组别 | 创建方式与请求 → 生效 | OWN / DEVICE / FOCUS 请求 | 实机结论（均从双面板 OFF 启动） |
|---|---|---|---|
| A | 普通 `0xfdcb → 0xfdcb`，当前守护器 | 是 / 是 / 是 | 组 0 被唤醒，外屏与虚拟屏 ON。Go + DXVA 四检查点累计 21/63/71/111 帧 |
| B | 普通 `0xfdcb → 0xfdcb`，无守护器 | 是 / 是 / 是 | 组 0，虚拟屏 OFF，任务存在但无窗口焦点，零帧。仅 CPU、CPU 加用户活动、CPU 加无唤醒位亮屏锁也均零帧 |
| C、D | 普通 `0x7dcb → 0x7dcb`、`0x3dcb → 0x3dcb` | 是 / 否 / 是、否 | 均组 0，虚拟屏 OFF，零帧。单删 DEVICE 或再删 FOCUS 均无效 |
| E | 同 C，仅隔离后定向唤醒 | 是 / 否 / 是 | 组 0，正确跳过命令，零帧。另在已隔离显示 34 和 46 发单次定向命令，无组 0 唤醒，未证明能从独立组深睡恢复 |
| F | 普通私有 `0x65ca`，无分组位 | 否 / 否 / 是 | 组 0，`NEVER_BLANK` 与 SF ON，无焦点零帧。去 PUBLIC `0x7dca`、去 PRESENTATION `0x7dc9`、去 ALWAYS_UNLOCKED `0x6dcb`、仅 DEVICE `0xf5cb` 均仍共享且零帧 |
| V1、V2 | VDM `0x05cb` 或 `0x65cb → 0xe5cb` | 否 / 否 / 否或是 | 组 11、12，独立供电 ON，手机锁定时任务 `RESUMED`，`visibleRequested=false`，无窗口焦点零帧。定向唤醒也未改变结果 |
| V3 | VDM `0x15cb → 0xf5cb`，无主动唤醒 | 否 / 否 / 否 | 自动增加设备组、独立焦点和触摸反馈禁用。显示 32/组 13，组 0 Dozing，双面板 OFF，虚拟屏 ON。键、数字文本、鼠标主键、缩放、再次按键后的新增帧 19/19/28/21/20，累计 162 帧。Go + DXVA 复测显示 51/组 23，30/67/88/115 帧 |
| V4 | VDM `0x1dcb → 0x7dcb` | 是 / 否 / 否 | 仍有虚拟设备归属，但显示 33 回组 0，虚拟屏 OFF、零帧。VDM 对象本身不足以证明隔离 |

**关键机制**　API 34+ 上游同时请求 OWN 与 DEVICE。无关联时系统日志明确忽略设备组关联，位仍可保留。Android 14–16 映射通常优先 OWN。Android 17 的 `separate_timeouts=true`、空布局组名和 `REASON_FALLBACK=3` 可使映射器预选现有主组。在 `needsDeviceDisplayGroup=false` 时该预选值可优先于 OWN。实机标志、原因码、VDM 加回 OWN 的反例均符合此解释，未读取厂商私有实现。V3 使用真实关联、受信任且仅自有内容的虚拟屏，明确不请求 OWN、DEVICE 或 AUTO_MIRROR，由系统补齐设备组。不要按机型或版本硬编码组号。

**锁屏边界**　V3 复用现有 scrcpy 的显示级 `ALWAYS_UNLOCKED`，虚拟设备参数仍为默认 `mLockState=0`。它允许获准的虚拟屏在物理锁屏显示时单独可用，不能作为身份验证。仅限系统授权、用户在已解锁手机上明确许可的电脑和范围。不得扩大到其他用户、工作资料或安全文件夹。未授权、设备策略不允许、重启后尚未首解锁、凭据存储不可用或权限撤销时，停止输入和视频并等待用户。若产品要求所有虚拟屏也同步锁定，V1 是边界，锁定期间不提供可操作内容。严禁发送解锁事件、修改锁屏配置、请求安全采集、放宽系统活动策略或绕过 `FLAG_SECURE`。

| 路线 | 最低范围、权限与部署 | 兼容、并行、功耗和代价 |
|---|---|---|
| 现有普通屏 + 被动守护器 | `VirtualDisplay` API 19，指定启动屏 API 26，本版受信任分组从 API 33；UID 2000 需系统授予相应显示权限，无需 APK 或新增串流关联 | 旧 API 36 AVD 有隔离记录，Fold 8 双 OFF 失败。按窗一屏，低改动，只有隔离与画面验证同时通过才可采用 |
| **关联 VDM + 保留 scrcpy 编码器** | API 33 有系统接口，首轮以 34–37 为目标，先做 37。需本用户本包的有效 CDM 应用串流关联、`CREATE_VIRTUAL_DEVICE`、`ADD_TRUSTED_DISPLAY`、显示级策略另需 `ADD_ALWAYS_UNLOCKED_DISPLAY`，输入需 `INJECT_EVENTS`。本机已持角色的 UID 2000 通过，无需额外 APK 才能建屏。远程仍依赖伴侣与守护进程 | 本机同一测试关联下每窗一设备一屏，双路通过。其他 ROM 及首次授权未知。独立电源组和编码器按窗耗电，关闭即销毁，改动集中在创建、鉴权、协议与打包 |
| dexhelper 自建 VDM/普通屏，原版服务端捕获指定 `display_id` | 版本与权限随上述创建方式，普通建屏不会改变分组。UID 2000 需捕获与输入权限，直连可无 APK | 仅在定制服务端无法维护时验证。需持有生产 Surface 或中间消费者，重测二次捕获、独立输入映射与缩放 ACK，额外合成、延迟和生命周期成本，中高，未实测 |
| 自管 Surface + MediaCodec | `createInputSurface` API 18、虚拟显示 API 19、任务定向 API 26、分组仍依赖 33+ 能力。相同权限，直连无必需 APK | 每窗一个编码器，避免读回。自行实现 CSD、关键帧、尺寸、重置、旋转、控制及退出，高成本。没有独立分组收益，未实测 |
| 系统授权的伴侣持有 VDM | CDM API 26 不能单独提供串流。需 API 33+ 合格角色、合法关联及用户批准，普通第三方 APK 安装无此保证。不能借用 shell 的关联或令牌 | OEM/企业授权备选，需 APK、Binder 所有权和死亡处理，按窗释放，未验证普通发行可用性 |
| 面板电源或 OEM 私有控制 | `SurfaceControl` 无可承诺的公开最低版本，shell 能力依 ROM，无 APK 也可能被拒 | 已有冻结和恢复风险，干扰折叠屏及其他窗口。禁止作为生产回退。仅使用受支持且不改变物理电源的厂商隔离能力，未发现可移植替代 |

#### 9.4.3 分阶段实施，按依赖顺序完成

以下均为待实现设计。A–E 和 V 系列仅为实验编号。不要把诊断脚本、测试关联或开发机状态发布到客户端。

- [ ] **P0　先封住所有主动唤醒入口**（独立提交，后续共用）。在 `server/dexhelper/src/com/androfuse/dexhelper/{AppGuard,Main,Daemon}.java` 建立 `UNKNOWN / SHARED / ISOLATED` 三态。先验证存活的会话拥有该 `TYPE_VIRTUAL` 显示，再用 `Display.getDisplayInfo` 读取实际组，枚举默认及全部内置屏组。查询失败、负值、显示消失、所有者不符或关联未完成均为 UNKNOWN。组相同为 SHARED，组号大于零不足以证明隔离。保留 `AFAPP1` 兼容解析，不把 `shared=false` 升格为隔离证据。
  - [ ] 删除应用模式启动亮屏锁、`ACQUIRE_CAUSES_WAKEUP`、`userActivity`、`cmd power wakeup`、重取锁、延迟兜底和关闭时全局 `goToSleep`。先验证无锁生命周期，确需保活时只在活跃会话持有限时 CPU 锁。独立组超时另测无唤醒位的显示锁，默认不取。监听显示变化、设备移除和任务事件，状态改变时取消待执行任务，禁止循环唤醒。
  - [ ] 保留有限返回和 Home/Recents 拦截。任务恢复只针对本会话已验证的 taskId，移除按包名从其他窗口或物理屏抢任务的可能。锁定、撤权或显示丢失时禁止 `startActivityFromRecents` 和重启包。`internal/gui/{runtime,panes,session_win}.go` 对应用去掉 `ScreenOffCap` 面板菜单和关闭恢复，控制侧拒绝面板电源、POWER/WAKEUP/SLEEP、`BACK_OR_SCREEN_ON`，镜像、原生 DeX 和虚拟桌面保持原行为。
- [ ] **P1　验证授权可部署性**（与 P0 并行，阻塞默认开启）。由手机端区分系统服务存在、权限、关联所有权、用户已解锁过、`ScreenShare`、许可范围和系统策略。先在无既有角色的干净 AVD、再在干净真机验证合法授权、取消、撤销、重启和升级。UID 2000 不代表已有角色。测试用 `cmd companiondevice associate` 不做生产授权，禁止借用、枚举后擅选或删除其他程序的 shell 关联。无法可靠证明归属时返回不可用。记录用户授权与撤销路径，无合规途径则仅开放已授权部署。
- [ ] **P2　建屏原型产品化**（依赖 P0、P1）。以 v5.0.1 源码可复现构建仅用于独立应用的扩展，改 `video/NewDisplayCapture` 的创建与释放点，新增设备所有者对象，保留 `SurfaceEncoder`、原 Surface、`DisplayMonitor`、`PositionMapper`、`Controller` 和流格式。直连和守护进程调用相同代码。每窗一个 VDM 设备、一个显示、一个编码器，拒绝 `null` Surface、失效 Binder、错误用户或权限，关闭顺序为停止输入及回调、释放显示、关闭设备、释放编码器和 CPU 租约。每步幂等，建屏中途异常也要执行。
  - [ ] 测试入口使用 shell 上下文与正确的 `AttributionSource`，经 `virtualdevice` 系统服务、`VirtualDeviceManager.createVirtualDevice(associationId, params)`、`VirtualDevice.createVirtualDisplay(config, executor, callback)`。`VirtualDisplayConfig.Builder(name,w,h,dpi).setSurface(encoderSurface)`，保留 `PUBLIC | PRESENTATION | OWN_CONTENT_ONLY | SUPPORTS_TOUCH | ROTATES_WITH_CONTENT | DESTROY_CONTENT_ON_REMOVAL | TRUSTED`，仅已授权策略增加 `ALWAYS_UNLOCKED`。不要把 `0xf5cb` 生效值当作请求。14–17 按签名与能力探测，缺失立即释放。对照默认锁态、按窗设备和不同配置，勿设置全局剪贴板共享或跨资料匹配。
  - [ ] `tools/fetchdeps`、`tools/builddex`、打包脚本、CI、`internal/scrcpy/protocol.go`、`internal/dex/dex.go`、`Daemon.java` 的固定摘要与副本修复须区分原版和扩展版。固定来源、补丁、许可、构建版本、独立文件名及校验值。不得跳过签名、属主或哈希检查。保留原版给其他模式，避免并发覆盖和 `cleanup=true` 误删共享文件。无需改 Rust ABI v6。
- [ ] **P3　握手和启动顺序**（依赖 P2）。在 `internal/scrcpy/{session,protocol}.go` 拆分握手与发包。先接通视频、控制和可选音频，开始排空视频并等待可信建屏回执，再发一次类型 16。不要等待应用首帧才发启动包，也不要在服务端等待客户端连流之前等待建屏。保留旧握手和视频头。缺回执、超时、未授权、组共享或未知时不得发送启动包或输入。默认 `pkg`，已运行任务检查原显示与所有者，迁移及关闭可能丢状态时先告知。`+pkg` 只用于明确同意的重启，失败不可静默强停。
  - [ ] 新增带版本的应用会话回执（建议 `AFAPP2`），含 `session_id`、`generation`、`backend`、`display_id`、可空 `group_id`、`isolation`、`policy` 和 `reason`。只接受当前子进程/已认证控制端匹配的一次回执。用实际设备归属和当前拓扑校验，移除 `findNewScrcpyDisplayId` 的同名猜测。串流中拓扑变化立即停控、重新核验或终止。进程启动和组确认分别限时，记录设备事件和主机首帧耗时。失败原因本地化，详细信息只进脱敏诊断。
  - [ ] `internal/companion/{protocol,transport}.go`、`internal/androidhost/host.go`、`internal/androidbridge/{power,power_android}.go`、`android/Daemon.kt`、`Daemon.java` 同步提高功能级别并协商 `app_display_v2`。在 `TX_OPEN_SESSION` 末尾追加可选字段，版本和 `dataAvail()` 双重校验。`daemon.open` 传 `app_display_policy` 与 `generation`，响应带已核验的回执。守护器先连齐子进程套接字并排空元数据，再回 Binder。`daemon.ctrl` 继续校验发起方令牌摘要和接入时限。旧守护器不得收到会忽略新策略的息屏请求。删除冗余 CLI `start_app=`，显式测试一窗仅发一次启动包。
- [ ] **P4　生命周期与传输**（依赖 P3）。`internal/dex/appguard.go`、`internal/lease/lease.go`、`internal/gui/{session_win,daemon_session,companion_pair,runtime}.go` 以会话和代次管理 `creating → verified → launching → streaming → closing`。发布实际显示 ID 后更新租约，禁止凭 ID 清理复用后的显示。停止输入，撤销定时器和监听器，关闭控制/音视频、Binder、进程、转发与租约。关闭、错误、进程死亡、撤权和断网共用清理路径。重连新代次重新查组、任务和授权，忽略迟到回调，禁止重复强停。不同窗口不共用电源状态。
  - [ ] 关联后端默认禁用 ADB 和守护进程两处 `repowerVirtualDisplay`，以同屏 `setSurface`、尺寸 ACK 与变化帧恢复。首帧超时只允许一次受限采集重置，静止、受保护窗口或策略拒绝不反复重置。连续失败结束该窗口并告知，保留其他会话。对旧后端仅在能证明归属且独立、确有 SF 脱节时才评估单次虚拟屏恢复，禁止操作任何内置屏。
  - [ ] 保留 EasyTier `no_tun`、本机环回转发、TLS 1.3、证书指纹、用户授权和默认离线。`companionRoutes` 会优先 ADB 转发及 LAN，测试必须用 `isMeshRoute`、`mesh.Manager.Info`、`Peer.Direct` 和实际流量辨别路由，不能根据已入网或存在 VPN 判断。手机端决定显示策略，桌面仅协商能力、画质、重连和提示。`daemonAppOpen` 当前没有把返回的 `maxSize` 放入建屏请求，核查初始尺寸与后续缩放对上限的执行。区分网络积压、静态帧和显示睡眠，不用网络超时触发电源命令。

#### 9.4.4 只有模拟器时的复现和交接

按顺序做以下工作。离线与模拟器可交付 P0–P4 的逻辑和协议，不得据此勾选 Fold 8 光学、首次授权或跨网实测。

先读取 [27 组实机 CSV](tools/displayprobe/testdata/fold8.csv)，列定义见[平台验证记录](doc/zh-cn/platform-notes.md)。在没有手机的开发机上用 `Import-Csv tools/displayprobe/testdata/fold8.csv | Format-Table run,adapter,group,after_0,sf_virtual,focus,decoded,wake0_us,on_us` 对照。对 `J` 与 `V3` 应得到相同适配器掩码、不同归组。`V1` 和 `V3` 均独立，只有 V3 得到焦点和帧。`B-doze` 和 `B` 证明主屏环境显示状态是混杂因素。`B-wakelock` 与 `B-command` 分别定位独立唤醒源。用于回归时按相对时间重放，不依赖原始设备、任务编号或私有日志。

- [ ] **离线重放**　从 `go test -v ./tools/displayprobe` 开始。`TestSharedAndUnknown` 覆盖非零内屏、保留 OWN 却在组 0 的虚拟屏、缺失组号、显示锁与组的关联。`TestIsolated` 覆盖全局 Awake、物理组 Dozing、独立组 Awake、虚拟提交状态 UNKNOWN、焦点和任务。用这些合成输入加测产品状态机，记录虚拟屏创建、启动、输入、重置、暂停、释放的调用顺序。对共享、未知、关联未定、空组、双内屏之一同组、权限不足、重复 ID、旧代次回调、并发错绑和首帧前断线，断言发包与电源副作用为零。允许的恢复动作必须只命中同代次已验证显示。
- [ ] **AVD 基线**　优先 `Pixel_9a_API_36`，另建 API 37，按可用性补 API 34/35。使用可丢弃用户数据及测试包，记录镜像、ABI、`adb shell id -u`（要求 2000）、系统补丁和 `separate_timeouts`。不启用 Root。先执行 `go run ./tools/fetchdeps`、`go run ./tools/builddex` 和 `cargo build --manifest-path core/Cargo.toml --workspace`。单独连接一台 AVD 后运行 `ANDROFUSE_LIVE_EMULATOR=1 go test -count=1 -v ./internal/dex -run '^TestLiveAppWindowScreenOffAndBoundedBack$'`。此旧测只在多组时断言物理 ON，且使用 `+com.android.settings`，通过仅为历史基线。补成按显示和状态判定的测试。宿主没有 Windows 原生解码库时先测 Android 端和协议，不把收包当解码。
- [ ] **重建对照**　检出 `Genymobile/scrcpy` 标签 `v5.0.1` 到仓库外，按 `server/build_without_gradle.sh` 用 JDK 17、SDK 36、AIDL、D8 构建临时副本。首轮仅替换 `NewDisplayCapture.startNew` 传入的 flags，其他配置一致。VDM 轮在同一处改为 P2 的关联创建，保留 `setCurrentVirtualDisplay`、新显示 ID 日志、监听与 `onNewVirtualDisplay`。在 `release` 的清理路径关闭设备。请求值和最终值分别记录。直接用测试覆盖层选择临时 JAR 和跳过 AppGuard，不改变生产摘要、设备守护进程副本或已安装应用。切换回官方 JAR 再现 A。按 A/B、B/C、C/D、C/E、V1/V3、V3/V4 单变量对比，除目标变量外保持包、初始状态、编解码和路由不变。
  - [ ] **权限复现**　先核对 `service list`、`cmd companiondevice help`、`dumpsys package com.android.shell` 的 granted 权限及 `cmd companiondevice list 0`。只在获准的临时测试环境用系统 CDM 测试入口新建本轮专用、可精确撤销的 `android.app.role.COMPANION_DEVICE_APP_STREAMING` 自管理关联。此 ROM 帮助列出命名选项但实测解析旧式位置参数，先核对该版本 `CompanionDeviceShellCommand`。保留操作前后集合差，若不能唯一归属则停测，禁止使用现有 ID、批量撤销或为日常环境自动提权。没有角色、关联或安全锁屏限制时记录拒绝并测试回退。`cmd virtualdevice create-device` 要求不安全锁屏，不为测试降低锁屏强度。
  - [ ] **服务端复现**　使用独立 `scid` 和临时路径，`app_process / com.genymobile.scrcpy.Server 5.0.1`，配置 `tunnel_forward=true video=true audio=false control=true video_codec=h264 video_bit_rate=8000000 power_on=false new_display=640x1120/220 flex_display=true vd_system_decorations=false clipboard_autosync=false`。转发 `localabstract:scrcpy_<8位十六进制scid>`，先接视频哑字节再接控制，读设备名和 codec，按协议 §1 解包。测试 `cleanup=false` 时由测试方回收副本。直连使用 `scrcpy.StartADB` 和 `Session.WaitVirtualDisplayID`，A 调 `dex.StartAppGuard`，B–E、V 系列跳过该调用或注入受控变体。现有 `StartFromConns` 会抢先发包，验证新握手时必须显式拆出，勿发两次。临时测试用 `go test -overlay`，映射和输出全部在仓库外。
  - [ ] **采证**　`go run ./tools/displayprobe -t <传输号>` 在启动前、建屏、第一帧、输入、缩放、息屏、唤醒、关闭和异常退出后各采一次。`dumpsys activity displays` 在本 ROM 返回未知命令，改用 `activity activities`。`SurfaceFlinger --display-id` 只辅助识别硬件，电源用完整 SF 转储。按物理 ID/类型和组配对，不以打印顺序推断。虚拟设备列表须包含目标显示。比较 `window policy`、`window displays`、`input`、按显示任务、`gfxinfo` 与实际解码统计。不在设备上留常驻采样器。
  - [ ] **时间线**　启动前开限时 `adb logcat -T 1 -b system -b main -b events -v epoch -v usec`，限 `LogicalDisplayMapper`、`DisplayManagerService`、`DisplayDeviceRepository`、`VirtualDisplayAdapter`、`PowerManagerService`、`PowerGroup`、`SurfaceFlinger`、`WindowManager`、`ActivityTaskManager`、`wm_create_activity`、`wm_task_moved`、`wm_activity_launch_time`、`screen_toggled`。不清空用户日志。以同包同显示同任务首次创建或迁移为零，追踪 `setTransactionState with the first frame`、亮屏锁标签、组唤醒原因和各内置屏 ON。桌面用独立单调时钟记录收到 session、首个非配置包、首帧解码和实际绘制。若需跨端对齐，用往返时间上下界记录误差。人工按键、系统通知、折叠或传输切换污染的样本单列。
  - [ ] **重放负载**　测试包用只绘制移动条纹的 `View`，`postInvalidateOnAnimation` 持续更新。计数键盘按下、鼠标悬停、滚轮、触摸与 `onDraw`，不记键值或文本。发类型 0、1、2、3、21、17，再发一次输入。逐帧只统计 `80×140` 灰度缩略图的变化数与空间标准差。由应用自行开启 `FLAG_SECURE`，确保画面不再泄露，允许纯色、阻止或停止送帧。关闭、断流及失败均在 `finally` 释放测试专属关联、ADB forward、JAR、测试 APK 和临时环境显示抑制令牌。常亮显示原本开启时保持 DOZE 另测，不能计作双 OFF。原始数据限仓库外，仓库仅留匿名独立实验汇总。

#### 9.4.5 远程与验收清单

- [ ] **本地模拟跨端**　复用 `internal/mesh/easytier.go` 和 `core/androfuse-core/src/mesh.rs`。临时测试在一个进程内启动相互隔离的 EasyTier 实例，共用本轮随机网络和密钥，`no_tun=true`，只监听环回。读取 `mesh.status.info.my_node_info.listeners[].url` 的 `ring://` 地址，直连让 PC 指向模拟手机，中继让两端仅指向第三节点并禁用 P2P。等待 DHCP 和路由稳定后把本地临时 TCP 端口转到模拟手机的 mesh IP 和伴侣监听端口。用 `Manager.Info` 检查目标 `Direct` 与 peers 数，不能仅看 `running`。此环境用 TCP/UDP 本机回环对等端未形成路由，进程内 ring 可复现。
  - [ ] 通过真实 `companion.NewServer`、`Dial`、`OpenDaemonStream` 和 `scrcpy.StartFromConns` 测 TLS 视频与控制，测试适配器只把 `OnDaemonStream` 对接已选 ADB 目标的临时视频和控制套接字。先启动对应临时服务端，关闭反向自动重连。直连和中继各发送文本、缩放和删除键，断开核验资源。换成 AVD 也能复测传输，严格区分传输实验与手机端 Binder。已有测试 `TestEmbeddedMeshLifecycle`、`TestMeshPairEndToEndLoopback`、`TestDirectLANRoutesAndAdaptiveStreamProfile`、`TestScreenShareGatesDaemonAndAppsAndCtrlOwnership`、`TestDaemonStreamsAudioFileAndWirelessOff` 必须通过。
- [ ] **真跨网**　独立测试设备上跑 `TestLiveEmulatorDaemon` 与适配后的 `TestLiveFold8EnhancedOverMesh`，后者会更新 APK、配对并关闭无线调试，先保留独立恢复通道。覆盖 USB、TLS ADB、伴侣 LAN、EasyTier 直连（延迟低于及不低于 35 ms）、中继、Wi-Fi↔5G、网络休眠、丢包、电脑睡眠、权限撤销及双电脑争用。确认无 ADB/LAN 偷跑。独立应用当前目标为 LAN 6、快直连 5、慢直连 2、中继 1 Mbit/s，慢直连和中继默认上限 30 fps、1080/960 像素，中继无音频。记录协商值、实测解码和渲染、输入延迟、丢帧与重连次数。独立验证 H.264/HEVC、声音和路由切换，不依赖外部 VPN、远程 ADB 端口或改动系统网络配置。
- [ ] **实机放行**　折叠及展开分别重复冷启、已有后台任务、亮屏启动再按实键息屏、锁定后启动、主动唤醒并由本人解锁再锁定、双窗乱序关闭、与镜像/原生 DeX/虚拟桌面并行。另测休眠期间空闲超时、30 分钟离电、热降频与编码器耗尽。每轮标注系统版本、权限、原始面板模式、被测包类型、事件顺序、首帧和资源差。建议每个关键初始状态至少 10 次，按状态分别报告成功/失败/无效次数。
  - [ ] **零闪亮**　从发请求前一直记录到最后一窗关闭后，保持用户原有 AOD 策略。双 OFF 组要求所有物理屏无非人工 ON、提交 ON 或 SF ON。同步高速摄像或光传感器覆盖内外屏，记录采样率、暗场基线、曝光、检出阈值和掉样。任何非预期发光失败，缺外部证据仍为未验收。手动唤醒不应被窗口反向熄灭。任何单次快照、全局 Awake、独立组、首缓冲或纯色编码帧均不能单独判定通过。
  - [ ] **交互与安全**　实际绘制连续变化，键盘、鼠标悬停/滚轮/右键、触摸、英文与中文 IME、旋转和双向缩放正确，不串窗或影响物理焦点。锁屏和安全内容遵循系统，测试用户切换、撤权、认证弹窗、设备重启前后、工作资料、拒绝外屏及单实例任务。关闭及断线后虚拟屏、设备、锁、转发、守护子进程和租约恢复基线，原有合法关联和用户电源状态不变。补 x64、Android 14–17 原生及至少另一家 OEM，按实际结果登记支持范围。

### §9.5 前端重设计与 MyGo 1.0 迁移（先评审，后迁移）

评审资产为 [本地交互原型](design/ui-redesign/index.html)、[交互规范](design/ui-redesign/interaction.md)、[入口迁移表](design/ui-redesign/feature-mapping.md)和[验证记录](design/ui-redesign/validation.md)。HTML 只作评审，不打包进应用。应用优先、独立窗口、状态栏快捷面板、手机授权边界与 §9.4 的显示策略分层处理。新原生设计以 **MyGo `v1.0.0` 正式版** 为目标，保留本项目的品牌和具体业务流程。

2026-12-23 检查 Go 模块索引与远端标签，未找到 `github.com/egoist/mygo@v1.0.0`，最高为 `v1.0.0-beta.15`。当前主项目 Go 1.27.4、MyGo `v0.10.0`。`MyGo-UI v0.1.1` 使用 Go 1.27.5 与 MyGo `v1.0.0-beta.14`，`MyGo-Helper v0.1.0` 使用 Go 1.27.5 且无 GUI 依赖。两者均为独立 MIT 模块。本轮在临时 `-modfile` 中以 Go 1.27.5 和 beta.15 编译，组件库 10 个包测试通过，主应用在 `internal/androidhost/view.go` 遇到 `ui.Column(c)`、`c.Key`、`Fill`、`ui.Scroll` 等旧 API 错误。官方 `migrate-ui .` 只读预检列出 15 个文件、466 条待审提示，不能靠修改版本号完成。

- [ ] **U0 版本基线**　正式标签可解析后核对 MyGo 的 `docs/ui/migration.md`、MyGo-UI 的兼容版本，统一 Go 工具链、CI、打包与本地说明，冻结当前 `TestViewsRender`、会话切换、帧率、内存、中文输入、托盘和 Android 伴侣基线。预发布版只用于独立兼容性试验，避免两个 MyGo 版本同时作为同一应用的 UI 类型来源。使用公共模块路径，禁止将本机 `replace` 或私有地址写入构建配置。引入共享代码时补 MIT 许可和对应声明。
- [ ] **U1 窗口所有权**　先迁 `cmd/androfuse`、`internal/gui/{app,style,shell,icons,vendorlogo}.go`、`internal/androidhost/view.go`、图标工具和测试。以稳定 ID 绑定设备、包和会话。1.0 的 `func()` 只构建一次，用 `ui.NewSignal`、`ui.NewMemo`、`ui.Show/For/Dynamic` 和 `style` 属性完成增量更新。`OnClick/OnSubmit` 替代逐帧检查，输入草稿在所属窗口，后台用 `Context.Post` 或 `Window.Update` 发布快照，`ui.OnCleanup` 解绑。迁移前核对 1.0 的维护指南，更新本项目依赖旧 API 的操作说明。原生中英文继续走 ARB。
- [ ] **U2 入口和快捷面板**　先接入 `chrome.DesktopShell`、`theme`、`forms`、`reactive` 的必要能力。`home.go/search.go/wizard.go/devices.go` 用 `ui.GridView`、`CellSize`、`Reorder`、`ContextMenu` 展示应用、收藏、最近和其他已开设备。`tray.go` 使用 `tray.ClickRouter` 和 `FlyoutHost`，每个挂载单独订阅，`Tray.Bounds()` 配合 `Screen.DisplayMatching(...).WorkArea` 定位，`SetSkipTaskbar`、`OnBlur` 与二次点击去抖。验证任务栏溢出区、焦点、不同 DPI、多显示器和原生右键菜单只弹一次。Windows 文件拖入由 `Window.OnFileDrop` 接收。
- [ ] **U3 工作窗口**　`session_win.go`、`panes.go`、`input_map.go` 保留 Rust C ABI、原生 `Bitmap.UpdateYUV` 和 NV12 缓冲区所有权，不让每帧经过通用信号树。测试失焦、关闭、替换 Surface 和过期回调。保持有界返回、并排、停靠、真实遥测、最小化、摄像头及键鼠输入，独立应用与物理屏电源控制分开。等待 §9.4 的能力契约再启用锁屏交互。
- [ ] **U4 协同与设置**　按入口表核对 `settings.go`、`network.go`、`companion_pair.go`、`daemon_session.go` 和手机端权限。目录访问、反向取文件、可恢复任务、通知订阅及回复、跨端剪贴板历史按真实能力逐项开放，服务返回或撤权时同步更新主窗口和快捷面板。`MyGo-Helper` 只在独立的 IPC、文件或更新任务中评估，前端迁移不改服务信任边界。
- [ ] **U5 验收**　保留旧用户窗口偏好，覆盖无设备、离线、重连、权限拒绝、双机同名、USB / LAN / EasyTier 直连和中继、输入法、受保护内容、托盘急停。用 `ui.NewTester` 和 `uitest` 做英中、浅深、主窗/窄窗、浮层与手机折叠/展开测试，验证旧入口无遗漏。实测 Windows x64、原生 ARM64、Android 伴侣及长时间窗口切换，记录仍未实现或未验证的差异。

## 10. 关键验收标准与风险控制

### 验收硬门槛（任一未实测项严禁标为“已支持”）
1. **双架构真机运行**：Windows 11 `x64` 真机与 Windows 11 原生 `ARM64` 真机分别完成安装、启动、投屏与全套回归；
2. **双类型真机覆盖**：至少 1 台支持 DeX 的三星手机（验证真 DeX 完整性与并存）+ 1 台普通 Android 手机（验证镜像、独立窗口与 DeX 不可用时的安全提示）；
3. **异常恢复**：拔线、熄屏、休眠唤醒、强杀 `androfuse` / `androfuse-svc` 进程后重连，确认手机无残留虚拟显示、无 `overlay_display_devices` 遗留、无孤儿 `adb` / `scrcpy-server`；
4. **并发与隔离**：≥ 2 个独立 APP 原生窗口并发输入不串台、Snap Layouts 缩放正常、物理手机主屏幕可同步流畅操作其他应用；
5. **性能与真实性**：记录连续 30 分钟运行下的实测 FPS、解码耗时、CPU/GPU 与内存占用；DRM 受保护界面明确提示黑屏原因而不绕过安全机制。

### 核心技术风险与缓解预案
| 风险项 | 影响 | 缓解预案 |
|---|---|---|
| Windows `WlanNotifyVsIeProviderInt` 未公开接口缺乏稳定性契约且触发高通 `qcwlan8280.sys` 内核蓝屏 | 第三方 Miracast 接收方案不可靠 | **已在全平台隐藏禁用 Miracast 方案**，无线 DeX 统一采用公开稳定的 **加密 TLS Wi-Fi ADB Native DeX** |
| 三星未来 One UI 更新移除或限制 `SemWifiDisplayConfig` 回环 | ADB Native DeX 失效 | 通过 `CompatCheck` 精确检测并自动提示切换至 Miracast DeX 或透明标注的虚拟/模拟显示回退 |
| 多独立 APP 窗口触发手机硬件编码器并发上限 | 第 3/4 个窗口初始化失败或黑屏 | Spike S4 实测各芯片典型上限，界面实时显示编码通道余量，超限时拦截新窗口并提示关闭闲置窗口 |
| Windows 11 ARM64 上第三方工具链夹带 x64 二进制 | 违反原生 ARM64 承诺 | CI 校验所有输出 PE 机器码为 `IMAGE_FILE_MACHINE_ARM64` (`0xAA64`)，且核心自检暴露转译告警 |
