<p align="center">
  <img src="resources/icon.svg" width="96" height="96" alt="AndroFuse icon" />
</p>

<h1 align="center">AndroFuse</h1>

<p align="center">
  <a href="https://github.com/YuanZhe-99/AndroFuse/actions/workflows/ci.yml">
    <img src="https://github.com/YuanZhe-99/AndroFuse/actions/workflows/ci.yml/badge.svg" alt="CI" />
  </a>
</p>

<p align="center">
  <strong>Open-source Samsung DeX, Android phone mirroring, and independent Android app windows for Windows</strong><br>
  Built with <a href="https://github.com/egoist/mygo">MyGo</a> native Direct3D 11 UI, Go orchestration, and a shared Rust core — no Root required.
</p>

<p align="center">
  <strong><a href="doc/en-us/README.md">English Documentation</a></strong> ·
  <strong><a href="doc/zh-cn/README.md">中文文档</a></strong> ·
  <strong><a href="doc/en-us/user-guide.md">User Guide</a></strong> ·
  <strong><a href="doc/zh-cn/user-guide.md">用户指南</a></strong> ·
  <strong><a href="doc/en-us/version-history.md">Changelog</a></strong>
</p>

---

## Overview & Use Cases

**AndroFuse** integrates Samsung Galaxy and general Android devices into the Windows desktop without requiring Root or modifying device firmware. Video frames decode directly through Windows Media Foundation / DXVA into Direct3D 11 shaders with zero WebView overhead and zero steady-state heap allocations per frame.

Primary workflows include:

- **Running phone apps as native Windows windows**: Open individual Android apps in chromeless desktop windows (or docked/split workspace panes) alongside Windows applications, with per-app audio separation on Android 13+ and optional screen-off isolation on eligible Android 14+ devices.
- **Using Samsung DeX or Android desktop mode without cables or Root**: Launch genuine Samsung Native DeX over USB, encrypted Wi-Fi ADB, or the paired Companion app with full taskbar, freeform multi-window, HID mouse hover/right-click/scroll, dynamic resize, and 30-second USB-unplug handoff.
- **Mirroring your phone screen or streaming its camera**: Control `Display 0` with physical screen-off power saving, WASAPI audio, PNG screenshots, and zero-reencode MP4 recording, or stream front and rear phone cameras with live lens switching.
- **Sharing and connecting across networks**: Pair the optional ARM64 **Android Companion** for file transfers, session notification sync with inline replies, clipboard sharing, and remote streaming across **EasyTier MyGo** (`EasyTier` / `Tailscale`) or built-in userspace EasyTier networks—or provision an on-demand headless **Android on this PC** virtual machine when no physical phone is attached.

## Supported Platforms

| Platform | System Requirements | Architectures | Package Formats | Implementation Highlights & Role |
|---|---|---|---|---|
| **Windows** | Windows 10 22H2 (`build 19045+`) & Windows 11 | `x64` (`amd64`), `ARM64` (`arm64`) | NSIS installer (`.exe`), portable `.zip` | Native PE binaries verified by `tools/checkpe` (no WOW64 emulation required on ARM64), Direct3D 11 UI, Media Foundation DXVA NV12 video, shared-mode WASAPI audio, bundled `adb` |
| **Android Devices (No APK)** | Android 11+ (API 30+; Samsung One UI for Native DeX) | Any Android ABI over USB or TLS Wi-Fi ADB | Pushed on demand (zero app installation) | Primary phone mirroring, rootless Samsung Native DeX loopback (or clearly labeled **Android desktop mode** fallback), camera streaming, and awake/unlocked app windows |
| **Android Companion (Optional)** | Android 8.0+ (API 26+) | `ARM64` (`arm64-v8a`, 16 KB page-aligned) | `.apk` (standalone & bundled in Windows packages) | TLS 1.3 session-bound pairing, isolated screen-off app windows (eligible Android 14+), Enhanced mode without keeping Wireless debugging enabled, cross-network connectivity, notifications, clipboard, and file sharing |
| **Android on this PC (Optional)** | Windows 10 22H2+ / Windows 11 with WHPX / AEHD | Host-native (`arm64-v8a` on ARM64, `x86_64` on x64) | On-demand download (`%LOCALAPPDATA%\AndroFuse\vm\`) | Managed headless Android 16 SDK `emulator` (`-no-window`) for running independent Android app windows without a physical phone |

For per-platform OS mechanisms, automated and hardware verification coverage, and known limitations, see [Platform Notes](doc/en-us/platform-notes.md) ([平台说明](doc/zh-cn/platform-notes.md)).

## Core Capabilities

### Three Concurrent Work Modes
- **Independent App Windows**: Browse and search your phone's installed apps with localized names and high-resolution `96x96` icons, pin favorites, and create Windows `.lnk` desktop shortcuts. Apps open in chromeless native windows (`vd_system_decorations=false`, `flex_display`) or docked/split main-window panes, automatically resize for portrait/landscape video rotation, and use **Bounded Back** navigation that stops cleanly at the app's main screen. Awake/unlocked app windows require no APK; pairing the Companion on eligible Android 14+ devices enables isolated screen-off app windows (`DisplayGroup > 0`) while the phone's physical screen stays dark.
- **Samsung DeX & Android Desktop Mode**: Activates genuine rootless Samsung Native DeX via local `SemWifiDisplayConfig` loopback (`127.0.0.1:7236`) over USB, encrypted Wi-Fi ADB, or Companion **Enhanced mode**—preserving the DeX taskbar, freeform multi-window desktop, Recents, HID mouse hover/right-click/scroll, dynamic resize, and 30-second transport handoff. Non-DeX devices run a clearly labeled **Android desktop mode** virtual display and are never misrepresented as Samsung DeX.
- **Phone Screen Mirroring & Camera**: Streams the phone's primary display (`Display 0`) with physical screen-off control, shared-mode 48 kHz WASAPI audio playback, bidirectional clipboard sync, PNG screenshots, and zero-reencode fragmented MP4 recording. Also streams front or rear phone cameras with in-window lens switching, muted-by-default speaker feedback protection, optional PC-to-phone microphone uplink, and an optional loopback-only token-gated MJPEG HTTP stream.

### Flexible Connectivity & Optional Companion
- **Zero-Setup USB & Encrypted Wi-Fi ADB**: Windows packages bundle official Android Platform Tools (`adb`, staged under `%LOCALAPPDATA%\AndroFuse\platform-tools-staged` to prevent file locks during updates) and download them on demand over HTTPS if missing. A guided **Add a phone** wizard handles USB authorization, automatic same-Wi-Fi 6-digit TLS pairing (`_adb-tls-pairing._tcp`), and single-device deduplication across USB, Wi-Fi ADB, and Companion routes.
- **Authenticated Android Companion**: Optional same-version ARM64 APK paired via a TLS 1.3 session-bound 6-digit confirmation prompt (verified on a second pinned connection before saving). Unlocks **Enhanced mode** streaming without keeping Wireless debugging on, optional **Enhance Wi-Fi security** (turns off Wireless debugging automatically once the Companion has an independent verified route and wireless work is idle), background standby with quiet connection status, live battery and thermal status, session-scoped notification sync with inline replies, volatile clipboard sharing, resumable 16 MiB inbox file transfers, and read-only folder sharing via Android's Storage Access Framework.
- **Unified 4×4 `NodeID` & Three-Channel Networking**: Reach your phone by deterministic 4×4 `NodeID` (`xxxx xxxx xxxx xxxx`) or direct address across three complementary channels: **EasyTier MyGo** App Network Assistant (enabled by default for shared EasyTier and Tailscale networks, respecting Trusted Wi-Fi pauses and Android non-VPN coexistence), up to eight built-in userspace (`no_tun`) EasyTier networks (off by default, requiring no Windows virtual NIC driver and no Android VPN slot), and foreground LAN mDNS (`_mygo._tcp.local.`) or manual IP/hostname/URL dialing. Windows initiates Companion connections and exposes no inbound Companion listener.

### Native Windows Performance & Desktop Integration
- **Direct3D 11 & Media Foundation Pipeline**: Decodes H.264 and HEVC through hardware-accelerated Media Foundation / DXVA directly into reusable NV12 ring buffers and `ui.Bitmap.UpdateYUV` GPU shaders. Every stream header displays honest live telemetry: negotiated resolution versus target cap, measured frame rate (dropping to `0 fps` on static screens), and hardware/software decoder status.
- **Adaptive Workspace, Tray Quick Panel & Opt-In Local Assistant**: Switch between **Expanded Sidebar**, **Collapsed Icon Rail**, and **Top Bar** navigation layouts. Single-click the Windows system tray icon to switch phones, launch favorite or recent apps, or jump to open streams; closing all sessions keeps discovery and joined networks active until you choose **Quit AndroFuse**. An opt-in, default-disabled loopback MCP server (`127.0.0.1`, 30-minute bearer token, per-tool approval cards, and emergency stop) supports controlled local automation.
- **Four-Language Interface & Themes**: English (`en`), Simplified Chinese (`zh-Hans`), Traditional Chinese (`zh-Hant`), and Japanese (`ja`) on both Windows and the Android Companion, with light, dark, and system-following themes.

## Download, Installation & Quick Start

Download the latest release matching your Windows architecture (`arm64` for Windows on ARM, `amd64` for 64-bit x64) from [GitHub Releases](https://github.com/YuanZhe-99/AndroFuse/releases):

- **Windows Installer**: Run `androfuse-<version>-windows-arm64-setup.exe` or `androfuse-<version>-windows-amd64-setup.exe` for standard per-user installation and Ed25519-signed in-app updates.
- **Windows Portable**: Extract `androfuse-<version>-windows-arm64-portable.zip` or `androfuse-<version>-windows-amd64-portable.zip` into a folder you control and run `androfuse.exe`.
- **Android Companion (Optional)**: When connecting a phone over USB for the first time, AndroFuse can install and pair the bundled same-version Companion APK (`companion/AndroFuse-<version>-android-arm64.apk`) automatically, or you can install `AndroFuse-<version>-android-arm64.apk` directly on your phone. Verify downloads against `SHA256SUMS.txt`.

### First Connection
1. Launch **AndroFuse** and click **`+`** (or **Add a phone** on **My phones**).
2. Connect your phone with a **USB data cable** (enable **USB debugging** under Android **Settings › Developer options** and tap **Allow** on the phone), or select **Same Wi-Fi** and pair using Android's 6-digit **Wireless debugging** code.
3. Click any app in **Apps** to open it in its own window, or start **Phone screen**, **Start Samsung DeX** / **Large screen**, or **Camera** from the phone hero strip or tray **Quick panel**.

For step-by-step workflows, screen-off app windows, Companion sharing, cross-network setup, credential management, and troubleshooting, see the **[User Guide](doc/en-us/user-guide.md)** ([中文用户指南](doc/zh-cn/user-guide.md)).

## CLI & Shortcut Quick Reference

```bash
androfuse.exe --open-app=<32-hex-id>       # Launch the remembered phone + app bound to a desktop shortcut
ANDROFUSE_PROFILE=<name> androfuse.exe     # Run an isolated profile under %APPDATA%\AndroFuse-<name>
androfuse-svc.exe version                  # Print the single AndroFuse engine version
androfuse-svc.exe check [--json]           # Check native CPU architecture, Media Foundation HW decode, and ADB
androfuse-svc.exe probe [--json]           # Probe connected Android devices, One UI version, and DeX capability
androfuse-svc.exe run [--socket <path>]    # Run the per-user AF_UNIX local API, lease recovery, and VM daemon
```

| Shortcut | Action |
|---|---|
| `Ctrl+,` | Open **Settings** (language, navigation layout, picture quality, network, security, diagnostics) |
| `Ctrl+K` | Global search across remembered phones, installed apps, active streams, and settings |
| `F11` | Toggle fullscreen on the active stream window |
| `Ctrl+Alt+Esc` | Release keyboard and pointer capture from the active stream surface |

## Build from Source

### Prerequisites

- **Go 1.27.5+** (`CGO_ENABLED=0` on desktop; `mygo v1.0.0-beta.18` is invoked via `go tool mygo`).
- **Rust 1.101.0** (`rust-toolchain.toml`, 2024 edition) with `rustfmt`, `clippy`, and `cargo-deny`.
- **Windows C/C++ & LLVM Toolchain**: Visual Studio Build Tools (`aarch64-pc-windows-msvc` / `x86_64-pc-windows-msvc`) with host-architecture LLVM `clang.exe` on `PATH` (required to compile `ring` inside the embedded EasyTier engine), plus NSIS (`makensis`) when building setup installers locally.
- **Android SDK & NDK** (for device helper JARs and the Companion APK): JDK 17, Android SDK Platform 36, Build Tools `36.0.0` (plus `35.0.0` for Gradle), and NDK `29.0.14206865`.

### Build Commands

```bash
# 1. Fetch and SHA-256 verify scrcpy v5.0.1 binary/source and build-time protoc 37.1 into .dev/cache/
go run ./tools/fetchdeps

# 2. Compile the UID 2000 DeX/icon helper and isolated app-display server JARs into build/
go run ./tools/builddex

# 3. (Optional) Build the Android ARM64 Rust core and 16 KB page-aligned Companion APK
bash scripts/build-android-core.sh arm64-v8a
go run ./tools/buildapk

# 4. Package native Windows desktop builds (x64 and/or ARM64) into build/
bash scripts/build.sh windows/amd64 windows/arm64
```

For iterative local builds, UI snapshot tests, `tools/check-androidbridge.ps1`, `tools/displayprobe`, gated live device suites, and CI/release signing, see [Development Guide](doc/en-us/development.md) ([开发指南](doc/zh-cn/development.md)).

## Network Access, Permissions, Local Storage & Privacy

AndroFuse includes **zero telemetry, analytics, or crash-reporting uploads**. Basic USB operation is completely offline, Windows binaries run as the standard logged-in user (never elevated), and Android device helpers run under `shell` (`UID 2000`, never requiring Root or bypassing `FLAG_SECURE`).

Network access occurs only for features you use:

- **GitHub** (`api.github.com`, `github.com`): Only when checking for or downloading Ed25519-signed desktop updates (configurable or disabled in **Settings › About and updates**).
- **Google** (`dl.google.com`): Only if bundled Android Platform Tools (`adb`) are missing and downloaded on demand, or when you explicitly download **Android on this PC** in **Settings › Android on this PC**.
- **Local discovery & paired peers**: Optional LAN mDNS (`_mygo._tcp.local.`), **EasyTier MyGo** shared networks, and built-in userspace EasyTier networks discover and connect your own devices. Non-local Companion pairing derives a TLS 1.3 session-bound 6-digit code, verifies the phone's pinned ECDSA P-256 certificate on a second authenticated connection before saving, and filters proxy Fake-IPs, unverified CGNAT ranges, and public WAN addresses.

Phone manufacturer marks are bundled offline. Desktop preferences, cached app icons, and Windows DPAPI-sealed tokens/secrets live under `%APPDATA%\AndroFuse\` (`%LOCALAPPDATA%\AndroFuse\` holds staged `platform-tools`, `leases.json`, and any optional VM); Android Companion certificates and mesh secrets are sealed in Android Keystore. Exported diagnostic bundles (**Settings › Diagnostics › Save logs…**) redact device serial numbers, non-loopback IP addresses, and secrets, and never record notification replies or clipboard text.

## Documentation

- **For Users**: [Documentation Index](doc/en-us/README.md) · [User Guide](doc/en-us/user-guide.md) · [Platform Notes](doc/en-us/platform-notes.md) · [Third-Party Notices](doc/en-us/third-party.md) · [Version History](doc/en-us/version-history.md)
- **For Developers**: [Architecture](doc/en-us/architecture.md) · [Wire & Core Protocols](doc/en-us/protocols.md) · [Functions Index](doc/en-us/functions/INDEX.md) · [Development](doc/en-us/development.md) · [Upstream Research](doc/en-us/upstream.md) · [Translation Guide](doc/en-us/translation-guide.md)
- **中文文档**: [文档首页](doc/zh-cn/README.md) · [用户指南](doc/zh-cn/user-guide.md) · [平台说明](doc/zh-cn/platform-notes.md) · [系统架构](doc/zh-cn/architecture.md) · [线协议与核心引擎](doc/zh-cn/protocols.md) · [模块与函数索引](doc/zh-cn/functions/INDEX.md) · [开发指南](doc/zh-cn/development.md) · [上游契约调研](doc/zh-cn/upstream.md) · [第三方声明](doc/zh-cn/third-party.md) · [翻译与术语指南](doc/zh-cn/translation-guide.md) · [版本历史](doc/zh-cn/version-history.md)

## Acknowledgments & Referenced Projects

AndroFuse builds on these open-source projects and technical references:

| Project | License | Role in AndroFuse |
|---|---|---|
| **[MyGo](https://github.com/egoist/mygo)** | `MIT` | Native Direct3D 11 UI framework, `ui.Bitmap.UpdateYUV` NV12 GPU shader path, ARB localization (`mygo i18n`), and Windows/Android packaging |
| **[MyGo-UI](https://github.com/YuanZhe-99/MyGo-UI)**, **[MyGo-Helper](https://github.com/YuanZhe-99/MyGo-Helper)** & **[MyGo-Network](https://github.com/YuanZhe-99/MyGo-Network)** | `MIT` | Desktop shell chrome, tray Quick panel, reactive scroll/signal bindings, bounded reads, atomic writes, unified 4×4 `NodeID`, `mygo-netbridge/v1` App Network Assistant IPC, duplicate-network `arbitrator`, dynamic port binding, LAN mDNS, and proxy-clean endpoint detection |
| **[scrcpy](https://github.com/Genymobile/scrcpy)** | `Apache-2.0` | `scrcpy-server v5.0.1` wire protocol, `--flex-display`, `vd_system_decorations`, `/dev/uhid` pointer/keyboard injection, raw audio streaming, and base sources for the isolated app-display extension |
| **[EasyTier](https://github.com/EasyTier/EasyTier)** | `LGPL-3.0` | Optional embedded userspace (`no_tun`) cross-network engine (`v2.7.2`) linked through `easytier-ffi` |
| **[ScrcpyDeX](https://github.com/Aureliano021/ScrcpyDex)** | `Apache-2.0` | Technical reference for rootless Samsung `SemWifiDisplayConfig` local loopback DeX activation (`127.0.0.1:7236`) via UID 2000 `app_process` |
| **[DX-Manager](https://github.com/maze-mei/DX-Manager)** | `MIT` | Reference for multi-session registries, One UI version probing, 30-second disconnect grace windows, and initial DPI ≥ 160 initialization rules |
| **[MyDeX](https://github.com/Keremerk/MyDeX)** | `MIT` | Empirical reference on One UI virtual display boundaries and plaintext `adb tcpip` security risks |
| **[DeXDesk](https://github.com/adirh3/DeXDesk)** | `MIT` | Research reference for Wi-Fi Direct / Miracast RTSP, RTP, MPEG-TS, UIBC, and Media Foundation DXVA pipelines |
| **[DeXter](https://github.com/fabriciolima77/DeXter)** | `GPL-3.0-or-later` | Research reference for mid-session USB → Wi-Fi ADB session continuation |
| **[Kyokai](https://github.com/YuanZhe-99/Kyokai)** | `AGPL-3.0-only` | Architecture reference (same author) for unified desktop + Android repository layout, `purego` C-ABI loading, `AF_UNIX` `localapi`, `checkdocs`, and Ed25519 bundle signing (no AGPL third-party code copied) |
| **[purego](https://github.com/ebitengine/purego)** & **[windows-rs](https://github.com/microsoft/windows-rs)** | `Apache-2.0` / `MIT OR Apache-2.0` | Zero-cgo dynamic C-ABI loading and Rust bindings for Windows Media Foundation, Direct3D 11, and WASAPI |

Commercial closed-source **AndroMeld** served strictly as high-level UX inspiration for independent app windows; zero APK, bytecode, source code, or assets from AndroMeld are used or redistributed.

## License & Trademarks

AndroFuse is licensed under **GPL-3.0-only** ([LICENSE](LICENSE)). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and [doc/en-us/third-party.md](doc/en-us/third-party.md) for full license attributions.

"Samsung", "Samsung DeX", "Galaxy", and "One UI" are trademarks of Samsung Electronics Co., Ltd. "Android" is a trademark of Google LLC. "Windows" is a trademark of Microsoft Corporation. AndroFuse is an independent open-source project and is not affiliated with or endorsed by Samsung, Google, or Microsoft.
