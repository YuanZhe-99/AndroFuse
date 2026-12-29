# Translation Guide

## 1. Scope

`doc/en-us/` is the authoritative English documentation tree and `doc/zh-cn/` is its complete Simplified Chinese mirror. User-interface strings live separately in the ARB localization catalogs (`locales/en.json`, `locales/zh-Hans.json`, `locales/zh-Hant.json`, and `locales/ja.json`, compiled into `locales/catalog_gen.go`).

The same `Languages()` order drives the desktop and Companion pickers. Keep the system choice separate from the resolved display language. Localize notification channels in the catalogs and the optional Android service and widget labels in `packaging/android/res`.

## 2. Structural parity

Every language directory under `doc/` must contain the exact same Markdown files, with the exact same heading count and heading level sequence, table row count, and byte-identical fenced code blocks. `go run ./tools/checkdocs` enforces this automatically in CI and local verification.

## 3. Never translated

Source code, CLI commands and flags, file paths, JSON/TOML keys, Go/Rust/Java/Kotlin package and symbol names, invariant codes (`INV-01`–`INV-13`), version numbers, product names (`AndroFuse`, `MyGo`, `MyGo-UI`, `MyGo-Helper`, `MyGo-Network`, `EasyTier`, `EasyTier MyGo`, `Tailscale`, `scrcpy`, `Samsung DeX`, `One UI`), and wire protocol tokens (`AFAPP2`, `AFDEX1`, `daemon.open`, …) always remain in their original form.

## 4. Style

Write clear, natural, idiomatic Chinese aimed at users and external developers rather than word-for-word literal translations. Use standard Chinese full-width punctuation in prose, keep technical precision intact, and never inject progress-report or debugging-diary phrasing.

## 5. Glossary

| English | Simplified Chinese | Notes |
|---|---|---|
| user guide | 用户指南 | Task-oriented end-user guide (`user-guide.md`) |
| Function Explanation Layer | 函数说明层 | Structured doc comments on exported and non-trivial declarations |
| Samsung DeX Desktop | Samsung DeX 桌面 | Genuine Samsung DeX workspace |
| Android desktop mode | Android 桌面模式 | Virtual-display desktop fallback on non-DeX devices; never called DeX |
| Android Phone Mirroring / Phone screen | Android 手机镜像 / 手机屏幕 | Primary display (`Display 0`) streaming and control |
| Independent App Windows / App window | 独立应用窗口 / 应用窗口 | Per-app chromeless native Windows window on a virtual display |
| Apps (launcher) | 应用（应用库） | Main-window app library with search, favorites, recents, and shortcuts |
| Quick panel / flyout | 快捷面板 / 浮窗 | Native Windows system tray single-click flyout |
| navigation island / icon rail / side rail | 导航岛 / 折叠图标栏 / 侧边导航栏 | Desktop shell navigation layouts (`MyGo-UI`) |
| Virtual Display | 虚拟显示 | Android `DisplayManager` / `scrcpy --new-display` screen |
| Display group | 显示组 | Actual `DisplayInfo.displayGroupId`, verified independently of requested flags |
| Power group | 电源组 | Android `PowerGroup` with its own wakefulness state |
| Virtual device | 虚拟设备 | Android `VirtualDeviceManager` device associated with isolated displays |
| Isolated display | 隔离显示 | Verified virtual device and separate display group (`DisplayGroup > 0`) |
| Interactive window | 亮屏窗口 | App window requiring the phone to stay awake and unlocked |
| Screen-off access | 息屏使用权限 | Included in Companion pairing confirmation on eligible Android 14+ phones |
| Simulated Display | 模拟显示 | Android `overlay_display_devices` display mechanism |
| Native DeX Loopback | 原生 DeX 回环 | Rootless `SemWifiDisplayConfig` `127.0.0.1:7236` activation |
| DeX Truth Verification | DeX 真伪校验 | Validates genuine Samsung DeX vs. Android desktop mode fallback |
| Miracast Sink | Miracast 接收端 | Wi-Fi Direct + RTSP + RTP/MPEG-TS + UIBC receiver (disabled across platforms) |
| Android Companion / Companion APK | Android 伴侣（Companion）/ 伴侣 APK | Optional same-repository ARM64 Android app |
| Enhanced mode | 增强协同 | Persistent UID 2000 daemon bridged through the Companion without Wireless debugging |
| Enhance Wi-Fi security | 增强 Wi-Fi 安全性 | Optional automatic shutdown of Wireless debugging once Companion has an independent route |
| Companion inbox | 伴侣收件箱 | Private app storage for bidirectional 16 MiB file transfers |
| Shared folder | 共享文件夹 | Read-only directory chosen in Android's Storage Access Framework picker |
| Resumable upload | 断点续传 | Continues chunked upload from the last byte offset acknowledged by the phone |
| Inline reply | 内联回复 | Replying directly through an Android notification's `RemoteInput` action |
| Desktop shortcut | 桌面快捷方式 | Windows `.lnk` launcher bound to one remembered phone and one app |
| Cross-network | 跨网络 | Built-in userspace (`no_tun`) EasyTier networks in Settings |
| Direct / Relayed | 直连 / 中继 | Whether a cross-network peer is reached directly or via a relay server |
| Android on this PC | 电脑上的 Android | Optional managed headless Android 16 virtual machine (`internal/vm`) |
| Android emulator | Android 模拟器 | An external AVD discovered over ADB (`emulator-*`) |
| Local assistant | 本机助手 | Opt-in loopback (`127.0.0.1`) MCP server with 30-minute token and approval cards |
| Lease Ledger | 租约账本 | Crash-safe `leases.json` virtual display and port-forward tracker |
| Self-Check Diagnostics | 主机自检诊断 | Passive CPU architecture, Media Foundation, Wi-Fi Direct, and ADB checks |
| Negotiated Resolution | 实际协商分辨率 | Actual stream dimensions delivered by the encoder/decoder |
| Measured FPS | 实测帧率 | Actual decoded/presented frame rate (drops to `0` on idle static screens) |
| Zero-Allocation NV12 Ring | 零分配 NV12 环形缓冲 | Reusable double buffer feeding Direct3D 11 `ui.Bitmap.UpdateYUV` |
| Protocol Replay Fixture | 协议回放样本 | Sanitized synthetic H.264 stream for offline tests |
| Mouse Mode / Touch Mode | 鼠标模式 / 触控模式 | `PointerIDMouse` desktop hover/click/wheel vs. `PointerIDGenericFinger` touch input |
| Chromeless App Window | 无系统边框独立应用窗口 | Virtual-display app window launched with `vd_system_decorations=false` |
| Bounded Back / predictive back | 有限返回 / 预测式返回 | Single-app Back navigation that inspects Android predictive-back state and stops at the root screen |
| Fragmented MP4 Recording | 分片 MP4 直存录屏 | Zero-reencode H.264 Annex-B muxing into fragmented `.mp4` |
| Background Standby / on-demand standby | 后台待机 / 按需待机 | Quiet `connectedDevice` foreground service and event-driven passive inbound standby |
| Computer connected | 电脑已连接 | An authenticated Companion session or a recent successful status check |
| Unrestricted (battery usage) | 不受限制 | Android battery setting allowing background operation while screen is off |
| Activity Lease | 活动租约 | Reference-counted Assistant activity or a time-limited request for Android wake and Wi-Fi locks |
| Endpoint snapshot | 端点快照 | A replacement list of connection addresses (`[]` withdraws previous addresses) |
| Idle grace period | 空闲宽限期 | Delay before suspending background networking after activity ends |
| Headless recovery | 无界面恢复 | Restarting a saved service without opening the Activity |
| Notification subscription | 通知订阅 | Explicit, session-scoped delivery of notification changes |
| trust anchor / peer credentials | 信任锚点 / 对端凭据 | Pinned certificate / allowlist roots and kernel-verified local IPC caller identities (`SID` / `SO_PEERCRED`) |
| annotated tag | 附注标签 | Signed or annotated `vX.Y.Z` Git tag verified by `release.yml` preflight |
| Delay-Load | 延迟加载 | DLL import resolved only on first symbol call (such as `packet.dll`) |
| Remembered phones | 记住的手机 | Persisted paired/known phone records in `devices.json` |
| Reload apps | 重新获取应用 | App library action that re-fetches localized app titles and icons |
| App Network Assistant | App 组网助手 | EasyTier MyGo `mygo-netbridge/v1` shared overlay service (UI label in `locales/zh-Hans.json`: `组网助手`) |
| Trusted Wi-Fi | 受信任的 Wi-Fi | User-selected Wi-Fi where the assistant pauses the matching mesh |
| NodeID | 节点 ID / NodeID | Deterministic unified 4×4 (16-hex) device identifier across MyGo-Network |
| Managed by EasyTier MyGo | 已由组网助手接管 | Badge shown when `arbitrator` pauses a duplicate built-in EasyTier network |
| Non-VPN coexistence | 非 VPN 共存模式 | Android userspace mode forwarding virtual streams via `ListenInbound` without occupying VPN |

## 6. Review checklist

- `go run ./tools/checkdocs` passes (identical file list, heading counts and levels, table row counts, and fenced code blocks).
- Glossary terms are applied consistently and read naturally in Chinese.
- Internal document and section links point to the corresponding files and headings inside `doc/zh-cn/`.
