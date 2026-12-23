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
  <strong>Open-source Samsung DeX, Android phone mirroring, and independent Android app windows for Windows 11 (x64 &amp; native ARM64)</strong><br>
  Built with <a href="https://github.com/egoist/mygo">MyGo</a> native GPU (Direct3D 11) UI, Go orchestration, and a shared Rust core — no Root required.
</p>

---

> **[AndroFuse v0.3.0](https://github.com/YuanZhe-99/AndroFuse/releases/tag/v0.3.0)**  The native launcher opens on the connected phone's app library. Search by name or package, right-click to pin an app or create a desktop shortcut, and switch phones from the sidebar. Click the Windows tray icon once for the quick panel, twice for the main window, or right-click for the menu.
>
> **App windows** work over USB or encrypted Wi-Fi ADB while the phone is awake and unlocked. On eligible Android 14+ devices, confirming the Companion pairing code on the phone also sets up screen-off access. The tested Fold 8 already had Android's app-streaming role. See [platform notes](doc/en-us/platform-notes.md) for the test conditions.

[Project Plan (中文)](PLAN.md) · [Documentation (English)](doc/en-us/README.md) · [中文文档](doc/zh-cn/README.md)

## Implemented Work Modes & Capabilities

1. **Samsung DeX Desktop (`SemWifiDisplayConfig` Loopback + Honest Fallback)**:
   - Launches genuine Samsung Native DeX over wired USB ADB or encrypted TLS Wi-Fi ADB (`_adb-tls-connect._tcp`) with multi-window, taskbar, Recents, right-click/wheel/hover mouse behavior, dynamic resize (`RESIZE`), 30s grace-period USB→TLS Wi-Fi hot handoff (`dexhelper attach`), One UI version route selector, and transparent Virtual Display Compatibility fallback (`INV-06`).
   - *Note on Miracast*: Intentionally hidden and disabled across all platforms because third-party Windows Miracast sinks rely on undocumented `wlanapi.dll!WlanNotifyVsIeProviderInt`, which triggers kernel-mode `BugCheck 0x0000007E` (`qcwlan8280.sys`) on Windows 11 ARM64.
2. **Android Phone Mirroring (`Display 0`)**:
   - Direct Windows Media Foundation DXVA/D3D11 NV12 decoding straight into `ui.Bitmap.UpdateYUV` (`INV-04`, zero per-frame allocations), shared-mode WASAPI audio, bidirectional clipboard sync (`Ctrl+V` pre-sync), screen-off streaming (`SET_DISPLAY_POWER`), PNG screenshot (`SaveNV12AsPNG`), and zero-reencode fragmented MP4 recording (`MP4Recorder`).
3. **Independent App Windows (`vd_system_decorations=false` + `--flex-display`)**:
   - Dock, split or pop out apps from the same library over USB, Wi-Fi ADB or the authenticated Companion. Ordinary windows close when the phone locks or sleeps. Screen-off windows require a verified virtual device and a display group separate from every built-in panel. Closing a window leaves the phone's screen power alone.
4. **Built-in Downloadable Headless Android VM (`internal/vm`)**:
   - Optional on-demand provisioning under `%LOCALAPPDATA%\AndroFuse\vm\` using the host ABI (`arm64-v8a` on Windows ARM64, `x86_64` on Windows x64). The same streaming approval and display checks apply to a virtual phone.
5. **Optional Android Companion APK & Cross-Network (`internal/companion`, `internal/androidhost`, `internal/mesh`)**:
   - USB and Wi-Fi mirroring and DeX work without an APK (`INV-11`). The optional ARM64 Companion uses authenticated TLS 1.3 over LAN, VPN or an opt-in EasyTier network. Enable additional access on the phone for clipboard text, notification snapshots and inline replies, resumable inbox uploads or read-only folder access. The per-file limit is 16 MiB.
   - The desktop prefers USB, then local encrypted Wi-Fi ADB, then the Companion. **Enhance Wi-Fi security** is off by default. Turn it on to close Wireless debugging once the Companion can connect independently and wireless work is idle.
6. **Native ARM64 & x64 Verification & Release Signing**:
   - Enforces native PE `Machine` headers (`0xAA64` / `0x8664`) via `tools/checkpe`, Ed25519 helper bundle signing via `internal/bundlesig` + `tools/sign`, and same-user AF_UNIX NDJSON IPC via `androfuse-svc run` + `internal/localapi`.

## Quick Verification

```bash
gofmt -l cmd internal tools
go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
go tool mygo vet .
go tool mygo i18n check
go run ./tools/checkdocs
cargo fmt --manifest-path core/Cargo.toml --all --check
cargo clippy --manifest-path core/Cargo.toml --workspace --all-targets -- -D warnings
cargo test --manifest-path core/Cargo.toml --workspace
cargo deny --manifest-path core/Cargo.toml check licenses bans sources advisories
go run ./tools/checkpe -dir build/windows-arm64/bin -arch arm64
go run ./tools/checkpe -dir build/windows-amd64/bin -arch amd64
```

## Acknowledgments & Referenced Projects

AndroFuse stands on the shoulders of these open-source projects and technical references. We gratefully acknowledge their authors and communities:

| Project | License | How It Helped AndroFuse |
|---|---|---|
| **[MyGo](https://github.com/egoist/mygo)** | `MIT` | Native Direct3D 11 UI framework, `ui.Bitmap.UpdateYUV` NV12 GPU shader path, ARB localization (`mygo i18n`), and Windows/Android packaging |
| **[MyGo-UI](https://github.com/YuanZhe-99/MyGo-UI)** and **[MyGo-Helper](https://github.com/YuanZhe-99/MyGo-Helper)** | `MIT` | Native shell and tray components, reactive view helpers, bounded file reads and atomic writes |
| **[scrcpy](https://github.com/Genymobile/scrcpy)** | `Apache-2.0` | `scrcpy-server v5.0.1` wire protocol, `--flex-display`, `vd_system_decorations`, `/dev/uhid` pointer/keyboard injection, and raw audio streaming |
| **[ScrcpyDeX](https://github.com/Aureliano021/ScrcpyDex)** | `Apache-2.0` | Research reference demonstrating rootless Samsung `SemWifiDisplayConfig` loopback DeX activation (`127.0.0.1:7236`) via UID 2000 `app_process` |
| **[DX-Manager](https://github.com/maze-mei/DX-Manager)** | `MIT` | Reference for multi-session registries, One UI version probing, 30-second disconnect grace windows, and initial DPI ≥ 160 initialization rules |
| **[MyDeX](https://github.com/Keremerk/MyDeX)** | `MIT` | Empirical reference documenting One UI 7/8.5 virtual display boundaries (taskbar/Recents behavior) and plaintext `adb tcpip` security risks |
| **[DeXDesk](https://github.com/adirh3/DeXDesk)** | `MIT` | Research reference for Windows Miracast / Wi-Fi Direct Sink RTSP, RTP, MPEG-TS, UIBC, and Media Foundation DXVA pipelines |
| **[DeXter](https://github.com/fabriciolima77/DeXter)** | `GPL-3.0-or-later` | Research reference for mid-session USB → Wi-Fi ADB continuation ideas |
| **[Kyokai](https://github.com/YuanZhe-99/Kyokai)** | `AGPL-3.0-only` | Architecture reference (same author) for unified desktop+Android repo structure, `purego` C-ABI loading, AF_UNIX `localapi`, `checkdocs`, Ed25519 bundle signing, and GitHub CI/Release workflows (no AGPL RustDesk code is copied) |
| **[EasyTier](https://github.com/EasyTier/EasyTier)** | `LGPL-3.0` | Optional user-supplied external userspace (`--no-tun`) cross-network transport driven by `internal/mesh` (never bundled or statically linked) |
| **[purego](https://github.com/ebitengine/purego)** & **[windows-rs](https://github.com/microsoft/windows-rs)** | `Apache-2.0` / `MIT OR Apache-2.0` | Zero-cgo dynamic C-ABI loading (`androfuse_core.dll`) and native Rust bindings for Windows Media Foundation & WASAPI |

Commercial closed-source **AndroMeld** served strictly as high-level UX inspiration for independent app windows; zero APK, bytecode, code, or assets from AndroMeld are used or redistributed.

## License & Trademarks

AndroFuse is licensed under **GPL-3.0-only** ([LICENSE](LICENSE)). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and [doc/en-us/third-party.md](doc/en-us/third-party.md) for complete attributions.

"Samsung", "Samsung DeX", "Galaxy", and "One UI" are trademarks of Samsung Electronics Co., Ltd. "Android" is a trademark of Google LLC. "Windows" is a trademark of Microsoft Corporation. AndroFuse is an independent open-source project.
