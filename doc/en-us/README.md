# AndroFuse Documentation

AndroFuse is an open-source Windows desktop integration client (`x64` and native `ARM64`) for Samsung DeX devices and general Android devices, paired with an optional ARM64 Android Companion app and an optional headless Android virtual machine, built with [MyGo](https://github.com/egoist/mygo), Go, and a shared Rust core.

`doc/en-us/` is the authoritative English reference and `doc/zh-cn/` is its complete Simplified Chinese mirror.

## Guides and Reference

| Document | Audience | Covers |
|---|---|---|
| [user-guide.md](user-guide.md) | Users | Installation, connecting phones over USB / Wi-Fi / cross-network, workspace navigation, app windows, Samsung DeX, phone mirroring, camera, Companion sharing, built-in Android VM, CLI & shortcuts, local data & uninstallation, troubleshooting |
| [platform-notes.md](platform-notes.md) | Users & Developers | Per-platform OS integration details for Windows (`x64` & `ARM64`) and Android/One UI, automated and hardware verification coverage, and known limitations |
| [architecture.md](architecture.md) | Developers | Process topology, repository packages and helpers, shared `MyGo-*` modules, Rust core (`androfuse-core`), C ABI v6, state directories, and cross-cutting invariants |
| [protocols.md](protocols.md) | Developers | `scrcpy-server v5.0.1` wire protocol, isolated app displays, Samsung Native DeX loopback, persistent UID 2000 daemon, Companion TLS 1.3 protocol, Media Foundation / WASAPI pipeline, camera/mic bridge, local MCP, and disabled Miracast notes |
| [functions/INDEX.md](functions/INDEX.md) | Developers | Single-row-per-package/crate directory of responsibilities and primary entry declarations |
| [development.md](development.md) | Developers | Toolchain prerequisites, build and verification commands, Android bridge template checks, `tools/displayprobe`, gated live device tests, release signing, and CI/release pipelines |
| [upstream.md](upstream.md) | Developers | Verified contracts and technical findings across MyGo, MyGo-UI/Helper/Network, Kyokai, scrcpy, EasyTier, ScrcpyDeX, DX-Manager, MyDeX, DeXDesk, DeXter, and Android display/power services |
| [third-party.md](third-party.md) | Users & Developers | Open-source license compatibility matrix and trademark notices |
| [translation-guide.md](translation-guide.md) | Contributors | Structural parity rules between `doc/en-us/` and `doc/zh-cn/`, translation style, and English–Chinese glossary |
| [version-history.md](version-history.md) | Users & Developers | Release changelog and historical upstream version pins |

## Pinned Versions

| Component | Version | Source of Truth |
|---|---|---|
| AndroFuse | 0.5.7 | `internal/version/version.go`, `mygo.json`, `core/androfuse-core/Cargo.toml` |
| Go | 1.27.5 | `go.mod` |
| MyGo | v1.0.0-beta.18 | `go.mod` |
| MyGo-UI / MyGo-Helper / MyGo-Network | v0.3.1 / v0.1.2 / v0.4.0 | `go.mod` |
| purego / `golang.org/x/sys` | v0.11.3 / v0.51.0 | `go.mod` |
| Rust | 1.101.0 (2024 edition, `rust-version = "1.99"`) | `rust-toolchain.toml`, `core/Cargo.toml` |
| EasyTier (embedded `easytier-ffi`, `no_tun`) | v2.7.2 (`2d5d1c9`) | `core/androfuse-core/Cargo.toml`, `tools/fetchdeps/main.go` |
| scrcpy (`scrcpy-server` & app-display base source) | v5.0.1 | `tools/fetchdeps/main.go`, `tools/builddex/appserver.go` |
| Protocol Buffers (`protoc`, build-time only) | 37.1 | `tools/fetchdeps/main.go` |
| Android Companion SDK / NDK | `minSdk 26`, `targetSdk 36`, NDK `29.0.14206865` | `mygo.json`, `internal/androidcore/kotlin/build.gradle.kts`, `scripts/build-android-core.sh` |
