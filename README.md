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

**AndroFuse** integrates Samsung Galaxy and general Android devices into the Windows desktop without requiring Root or modifying device firmware. It lets you run independent Android app windows, genuine Samsung Native DeX, and primary phone screen mirroring side by side, rendered directly through Windows Media Foundation hardware decoding and Direct3D 11 shaders with zero WebView overhead.

## Supported Platforms

| Platform | Architectures | Package Formats | Notes |
|---|---|---|---|
| **Windows** | `x64`, `ARM64` | NSIS installer (`.exe`), portable `.zip` | Native PE binaries for both architectures, Direct3D 11 UI, Media Foundation DXVA NV12 video, WASAPI audio, bundled `adb` |
| **Android Devices (No APK)** | Android 11+ (Samsung One UI for Native DeX) | Over USB or encrypted Wi-Fi ADB | Phone screen mirroring, Samsung Native DeX, camera streaming, and awake/unlocked app windows with zero app installation |
| **Android Companion (Optional)** | `ARM64` (`arm64-v8a`, Android 8.0+) | `.apk` (also bundled in Windows packages) | TLS 1.3 pairing, screen-off app windows (Android 14+), cross-network connectivity, notifications, clipboard, and file sharing |

For per-platform OS mechanisms, tested configurations, and known limitations, see [Platform Notes](doc/en-us/platform-notes.md) ([平台说明](doc/zh-cn/platform-notes.md)).

## Key Features

### Three Concurrent Work Modes
- **Independent App Windows**: Browse and search your phone's installed apps with localized names and high-resolution icons, pin favorites, and create Windows desktop shortcuts. Apps open in chromeless native windows (`vd_system_decorations=false`, `flex_display`) or docked/split main-window panes with **Bounded Back** navigation that stops cleanly at the app's main screen. Awake/unlocked app windows work without an APK; pairing the optional Companion on eligible Android 14+ devices enables isolated screen-off app windows while the phone's physical screen stays dark.
- **Samsung DeX & Android Desktop Mode**: Launches genuine rootless Samsung Native DeX via local `SemWifiDisplayConfig` loopback over USB, encrypted Wi-Fi ADB, or the paired Companion—preserving the DeX taskbar, freeform multi-window desktop, Recents, HID mouse hover/right-click/scroll, dynamic resize, and 30-second transport handoff. Devices without Samsung DeX run a clearly labeled **Android desktop mode** virtual display instead.
- **Phone Screen Mirroring & Camera**: Streams the phone's primary display (`Display 0`) with physical screen-off control, shared-mode WASAPI audio playback, bidirectional clipboard sync, PNG screenshots, and zero-reencode fragmented MP4 recording. Also streams front or rear phone cameras with live lens switching and optional local MJPEG output.

### Flexible Connectivity & Optional Companion
- **Zero-Setup USB & Encrypted Wi-Fi ADB**: Windows packages include official Android Platform Tools (`adb`) and download them on demand if missing. A guided **Add a phone** wizard handles USB authorization, automatic same-Wi-Fi 6-digit TLS pairing (`_adb-tls-pairing._tcp`), and unified device deduplication across USB, Wi-Fi, and Companion routes.
- **Authenticated Android Companion**: Optional same-version ARM64 APK paired via a TLS 1.3 session-bound 6-digit confirmation prompt. Enables **Enhanced mode** streaming without keeping Wireless debugging enabled, optional **Enhance Wi-Fi security** (automatically turns off Wireless debugging once the Companion has an independent route and wireless work is idle), live battery and thermal status, session-scoped notification sync with inline replies, explicit clipboard sharing, resumable 16 MiB inbox file transfers, and read-only folder sharing via Android's Storage Access Framework.
- **Unified 4×4 `NodeID`, EasyTier MyGo Assistant & Three-Channel Networking**: Both Windows PCs and the Android Companion derive a deterministic unified 4×4 `NodeID` (`xxxx xxxx xxxx xxxx`) via `MyGo-Network` and support three complementary connectivity channels: (1) **EasyTier MyGo App Network Assistant** (enabled by default, sharing active **EasyTier** and **Tailscale** networks across kernel TUN and userspace/Android non-VPN Clash-coexistence modes while automatically pausing duplicate built-in EasyTier tunnels), (2) **built-in userspace EasyTier** (`no_tun`, disabled by default, supporting up to 8 independent networks), and (3) **direct IP / hostname / URL connection** with automatic authenticated exchange of proxy-clean local endpoints (`LAN`, `.local`, `*.ts.net`, `*.et.net`).

### Native Windows Performance & Desktop Integration
- **Direct3D 11 & Media Foundation Pipeline**: Decodes H.264 and HEVC streams through hardware-accelerated Media Foundation / DXVA directly into reusable NV12 ring buffers and `ui.Bitmap.UpdateYUV` GPU shaders with zero steady-state heap allocations per frame. Every session header displays honest live telemetry: negotiated resolution versus target, measured frame rate, and hardware/software decoder status.
- **Android on this PC**: Optional on-demand headless Android 16 virtual machine (`arm64-v8a` on Windows ARM64, `x86_64` on Windows x64) stored under `%LOCALAPPDATA%\AndroFuse\vm\` so you can run Android app windows without a physical phone.
- **Tray Quick Panel & Opt-In Local Assistant**: Single-click the Windows tray icon to switch phones, launch favorite or recent apps, capture a phone screenshot, or put the phone screen to sleep. An opt-in, default-disabled loopback MCP server (`127.0.0.1`, 30-minute bearer token, per-tool approval cards, and emergency stop) allows controlled local automation.
- **Bilingual Interface**: English and Simplified Chinese (简体中文), with light, dark, and system-following themes.

## Installation & Quick Start

Download the latest release for your Windows architecture (`arm64` or `amd64`) from [GitHub Releases](https://github.com/YuanZhe-99/AndroFuse/releases):

- **Windows Installer**: Run `AndroFuse-Setup-<version>-windows-<arch>.exe` (or the Architecture-matched setup executable).
- **Windows Portable**: Extract `AndroFuse-<version>-windows-<arch>.zip` into a folder you control and launch `androfuse.exe`.
- **Android Companion (Optional)**: When you connect a phone over USB for the first time, AndroFuse can install and pair the bundled same-version Companion APK automatically, or you can install `AndroFuse-<version>-android-arm64.apk` manually on your phone.

### First Connection
1. Open **AndroFuse** and click **+** (or **Add a phone**).
2. Connect your phone with a **USB cable** (with **USB debugging** enabled in Android **Developer options**) and tap **Allow** on the phone, or choose **Same Wi-Fi** and pair with Android's 6-digit **Wireless debugging** code.
3. Click any app in **Apps** to open it in its own window, or launch **Mirror**, **Desktop** (Samsung DeX / Android desktop mode), or **Phone Camera** from the header or tray **Quick panel**.

For full setup instructions, screen-off app windows, file/notification/clipboard sharing, and cross-network configuration, see the **[User Guide](doc/en-us/user-guide.md)** ([中文用户指南](doc/zh-cn/user-guide.md)).

### Command-Line & Shortcut Quick Reference

```bash
androfuse.exe --open-app=<32-hex-id>       # Open a specific phone + app from a Windows desktop shortcut
androfuse-svc.exe version                  # Print the AndroFuse engine version
androfuse-svc.exe check [--json]           # Check native CPU architecture, Media Foundation HW decode, and ADB
androfuse-svc.exe probe [--json]           # Probe connected Android devices, One UI version, and DeX capability
androfuse-svc.exe run [--socket <path>]    # Run the per-user local API and virtual-display lease recovery daemon
```

Set `ANDROFUSE_PROFILE=<name>` in the environment to run an isolated desktop profile under `%APPDATA%\AndroFuse-<name>`.

## Build from Source

### Prerequisites

- **Go 1.27.5+** (`mygo` is invoked automatically via `go tool mygo`).
- **Rust 1.99.1+** (`rust-toolchain.toml`) with `rustfmt`, `clippy`, and `cargo-deny`.
- **Windows C/C++ & LLVM Toolchain**: Visual Studio Build Tools (`x86_64-pc-windows-msvc` / `aarch64-pc-windows-msvc`) with architecture-matched LLVM `clang.exe` on `PATH` (required to compile `ring` inside the embedded EasyTier engine).
- **Android SDK & NDK** (for device helper JARs and the Companion APK): JDK 17, Android SDK Platform 36, Build Tools `36.0.0` (plus `35.0.0` for Gradle), and NDK `29.0.14206865`.

### Build Commands

```bash
# 1. Fetch and SHA-256 verify scrcpy v5.0.1 artifacts and build-time protoc 36.2 into .dev/cache/
go run ./tools/fetchdeps

# 2. Compile the UID 2000 DeX/icon helper and isolated app-display server JARs into build/
go run ./tools/builddex

# 3. (Optional) Build the Android ARM64 Rust core and Companion APK
bash scripts/build-android-core.sh arm64-v8a
go run ./tools/buildapk

# 4. Package native Windows desktop builds (x64 and/or ARM64) into build/
bash scripts/build.sh windows/amd64 windows/arm64
```

For local development loops, UI render tests, `tools/displayprobe`, and live device integration suites, see [doc/en-us/development.md](doc/en-us/development.md).

## Network Access & Privacy

AndroFuse operates locally by default and makes external network connections only when explicitly configured or requested:

- **GitHub** (`api.github.com`, `github.com`) when checking for or downloading Ed25519-signed desktop updates (configurable or disabled in **Settings › About and updates**).
- **Google** (`dl.google.com`) only if bundled Android Platform Tools (`adb`) are missing and downloaded on demand, or when you download the optional **Android on this PC** virtual machine.
- **EasyTier MyGo / EasyTier / Tailscale peers** only when you connect via an active local **EasyTier MyGo** App Network Assistant session or explicitly add and join a **Cross-network** in **Settings › Network** (or on the Android Companion).

Phone vendor logos are bundled offline. Companion pairing tokens and network secrets are sealed locally with Windows DPAPI and Android Keystore. Saved diagnostic logs (`Settings › About and updates › Save logs…`) scrub device serial numbers, non-loopback IP addresses, and credentials, and never record notification replies or clipboard text.

## Documentation

- **For Users**: [User Guide](doc/en-us/user-guide.md) · [Platform Notes](doc/en-us/platform-notes.md) · [Version History](doc/en-us/version-history.md)
- **For Developers**: [Architecture](doc/en-us/architecture.md) · [Wire & Core Protocols](doc/en-us/protocols.md) · [Package & Function Index](doc/en-us/functions/INDEX.md) · [Development](doc/en-us/development.md) · [Translation Guide](doc/en-us/translation-guide.md)
- **Upstream & Licensing**: [Upstream Research](doc/en-us/upstream.md) · [Third-Party Notices](doc/en-us/third-party.md)
- **中文文档**: [文档首页](doc/zh-cn/README.md) · [用户指南](doc/zh-cn/user-guide.md) · [系统架构](doc/zh-cn/architecture.md) · [线协议与核心引擎](doc/zh-cn/protocols.md) · [平台说明](doc/zh-cn/platform-notes.md) · [开发指南](doc/zh-cn/development.md)

## Acknowledgments & Referenced Projects

AndroFuse builds on these open-source projects and technical references:

| Project | License | Role in AndroFuse |
|---|---|---|
| **[MyGo](https://github.com/egoist/mygo)** | `MIT` | Native Direct3D 11 UI framework, `ui.Bitmap.UpdateYUV` NV12 GPU shader path, ARB localization (`mygo i18n`), and Windows/Android packaging |
| **[MyGo-UI](https://github.com/YuanZhe-99/MyGo-UI)** & **[MyGo-Helper](https://github.com/YuanZhe-99/MyGo-Helper)** | `MIT` | Desktop shell, tray Quick panel, reactive bindings, bounded file reads, and atomic file writes |
| **[scrcpy](https://github.com/Genymobile/scrcpy)** | `Apache-2.0` | `scrcpy-server v5.0.1` wire protocol, `--flex-display`, `vd_system_decorations`, `/dev/uhid` pointer/keyboard injection, raw audio streaming, and base sources for the isolated app-display extension |
| **[EasyTier](https://github.com/EasyTier/EasyTier)** | `LGPL-3.0` | Optional embedded userspace (`no_tun`) cross-network engine linked through `easytier-ffi` |
| **[ScrcpyDeX](https://github.com/Aureliano021/ScrcpyDex)** | `Apache-2.0` | Technical reference for rootless Samsung `SemWifiDisplayConfig` local loopback DeX activation (`127.0.0.1:7236`) via UID 2000 `app_process` |
| **[DX-Manager](https://github.com/maze-mei/DX-Manager)** | `MIT` | Reference for multi-session registries, One UI version probing, 30-second disconnect grace windows, and initial DPI ≥ 160 initialization rules |
| **[MyDeX](https://github.com/Keremerk/MyDeX)** | `MIT` | Empirical reference on One UI virtual display boundaries and plaintext `adb tcpip` security risks |
| **[DeXDesk](https://github.com/adirh3/DeXDesk)** | `MIT` | Research reference for Wi-Fi Direct / Miracast RTSP, RTP, MPEG-TS, UIBC, and Media Foundation DXVA pipelines |
| **[DeXter](https://github.com/fabriciolima77/DeXter)** | `GPL-3.0-or-later` | Research reference for mid-session USB → Wi-Fi ADB session continuation |
| **[Kyokai](https://github.com/YuanZhe-99/Kyokai)** | `AGPL-3.0-only` | Architecture reference (same author) for unified desktop + Android repository layout, `purego` C-ABI loading, AF_UNIX `localapi`, `checkdocs`, and Ed25519 bundle signing (no AGPL third-party code copied) |
| **[purego](https://github.com/ebitengine/purego)** & **[windows-rs](https://github.com/microsoft/windows-rs)** | `Apache-2.0` / `MIT OR Apache-2.0` | Zero-cgo dynamic C-ABI loading and Rust bindings for Windows Media Foundation, Direct3D 11, and WASAPI |

Commercial closed-source **AndroMeld** served strictly as high-level UX inspiration for independent app windows; zero APK, bytecode, source code, or assets from AndroMeld are used or redistributed.

## License & Trademarks

AndroFuse is licensed under **GPL-3.0-only** ([LICENSE](LICENSE)). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and [doc/en-us/third-party.md](doc/en-us/third-party.md) for full license attributions.

"Samsung", "Samsung DeX", "Galaxy", and "One UI" are trademarks of Samsung Electronics Co., Ltd. "Android" is a trademark of Google LLC. "Windows" is a trademark of Microsoft Corporation. AndroFuse is an independent open-source project and is not affiliated with or endorsed by Samsung, Google, or Microsoft.
