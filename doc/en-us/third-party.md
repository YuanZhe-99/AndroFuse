# Third-Party Notices & Licensing

AndroFuse is licensed under **GNU General Public License v3.0 only** (`GPL-3.0-only`, see [LICENSE](../../LICENSE) and [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md)).

## License Compatibility

| Component | License | Usage | Notes |
|---|---|---|---|
| `github.com/egoist/mygo` (`v1.0.0-beta.18`) | MIT | Bundled (Go) | Native Direct3D 11 UI framework, `ui.Bitmap.UpdateYUV` NV12 shader, localization, and packaging |
| `github.com/YuanZhe-99/MyGo-UI` (`v0.3.1`), `MyGo-Helper` (`v0.1.2`) & `MyGo-Network` (`v0.4.0`) | MIT | Bundled (Go) | Desktop shell components, tray Quick panel, reactive bindings, bounded reads, atomic file writes, unified 4×4 `NodeID`, `mygo-netbridge/v1` `bridge.Manager` IPC, duplicate-network `arbitrator`, `endpoints.ListenDynamicTCP`, `peerdisc` unified discovery, `landisc` LAN mDNS, and proxy-clean `netaddr` discovery |
| `github.com/ebitengine/purego` (`v0.11.3`) | Apache-2.0 | Bundled (Go) | Zero-cgo dynamic library loader on Unix/Android |
| `golang.org/x/sys` (`v0.51.0`) | BSD-3-Clause | Bundled (Go) | Operating system calls and Windows security/process APIs |
| Rust `serde`, `serde_json`, `windows-sys`, `windows`, `windows-future` | MIT OR Apache-2.0 | Bundled (Rust) | Verified via `cargo deny check licenses bans sources advisories` |
| `Genymobile/scrcpy` (`scrcpy-server` v5.0.1 & source) | Apache-2.0 | Bundled (JAR) | Official server JAR and source archive verified by SHA-256 via `tools/fetchdeps`; `tools/builddex` compiles the isolated app-display extension (`androfuse-app-server.jar`) and ships `licenses/scrcpy-LICENSE.txt` |
| Android Platform Tools (`adb`) | Apache-2.0 | Bundled / On-demand | Official `adb.exe`, USB DLLs, and `NOTICE.txt` shipped under `platform-tools/` in Windows packages and downloaded over Google HTTPS when absent |
| `EasyTier/EasyTier` (`v2.7.2`, rev `2d5d1c9`) | LGPL-3.0 | Linked in `androfuse_core` | Statically linked through `easytier-ffi` (`no_tun` userspace mode, compatible with `GPL-3.0-only`); `packet.dll` is delay-loaded on Windows and never shipped; upstream transitive advisories are tracked explicitly in `core/deny.toml` |
| Transitive Rust crates of EasyTier | 0BSD, CDLA-Permissive-2.0, bzip2-1.0.6, CC0-1.0, WTFPL | Linked in `androfuse_core` | All GPL-3.0-compatible and explicitly audited in `core/deny.toml` |
| `protocolbuffers/protobuf` (`protoc` 37.1) | BSD-3-Clause | Build-time only | Fetched with pinned SHA-256 into `.dev/cache/` by `tools/fetchdeps`; never distributed |
| `Aureliano021/ScrcpyDex` | Apache-2.0 | Technical reference | Reference for clean-room `SemWifiDisplayConfig` loopback DeX activation |
| `maze-mei/DX-Manager` | MIT | Technical reference | Reference for multi-session registry, 30-second grace windows, and initial DPI ≥ 160 bootstrap rules |
| `adirh3/DeXDesk` | MIT | Technical reference | Reference for Media Foundation DXVA NV12 decoding and WFD/RTSP protocol analysis |
| `Keremerk/MyDeX` & `fabriciolima77/DeXter` | MIT / GPL-3.0-or-later | Technical reference | Empirical One UI virtual-display boundary findings and USB→Wi-Fi session continuation concepts |
| Phone manufacturer marks ([Simple Icons](https://simpleicons.org/)) | CC0 1.0 | Bundled SVG | Nominative identification of phone makers (`samsung`, `google`, `xiaomi`, `huawei`, `sony`, `lg`, `lenovo`, `asus`); sources documented in `internal/gui/assets/logos/SOURCES.md` |

## Trademarks

"Samsung", "Samsung DeX", "Galaxy", and "One UI" are trademarks of Samsung Electronics Co., Ltd.
"Android" is a trademark of Google LLC.
"Windows" is a trademark of Microsoft Corporation.
AndroFuse is an independent open-source project and is not affiliated with or endorsed by Samsung, Google, or Microsoft.
