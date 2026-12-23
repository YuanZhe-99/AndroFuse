# Third-Party Notices

AndroFuse is licensed under **GNU General Public License v3.0 only** (`GPL-3.0-only`). See [LICENSE](LICENSE).

## Active Dependencies (M0–M1a)

### Go Modules
- **MyGo-UI v0.1.1 and MyGo-Helper v0.1.0** (github.com/YuanZhe-99) use the following MIT License.

```text
Copyright (c) 2026 YuanZhe-99

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

- **MyGo** (`github.com/egoist/mygo`) — MIT License. Native GPU UI toolkit, `ui.Bitmap.UpdateYUV` NV12 shader, windowing, tray, and Android/Windows build pipeline.
- **purego** (`github.com/ebitengine/purego`) — Apache-2.0 License. Zero-cgo C ABI loader on Unix/Android.
- **golang.org/x/sys** — BSD-3-Clause License. Low-level OS system calls.

### Rust Crates
- **serde**, **serde_json** — MIT OR Apache-2.0.
- **windows**, **windows-sys** — MIT OR Apache-2.0. Windows Media Foundation, D3D11/DXGI, Wi-Fi Direct WinRT, and Win32 system APIs.
- **EasyTier** v2.7.1 (`easytier-ffi`, `easytier`, `easytier-core`, `easytier-proto`, and the EasyTier organisation's forks of `tun`, `tokio-websockets`, `kcp-sys`, `windivert`, `service-manager`, `thunk`) — LGPL-3.0, Copyright (C) EasyTier contributors (https://github.com/EasyTier/EasyTier). Statically linked into `androfuse_core` as the embedded no-TUN mesh; AndroFuse as a whole is distributed under GPL-3.0-only, and the corresponding source of the pinned revision is available upstream. Its transitive crates add 0BSD, CDLA-Permissive-2.0, bzip2-1.0.6, CC0-1.0 and WTFPL licences (see `core/deny.toml`).
- **protoc** 36.2 (Protocol Buffers) — BSD-3-Clause. Build-time tool only, fetched by `tools/fetchdeps`; not distributed.

## Integrated Protocols & Upstream References (M1a–M4)

Every reused or adapted component retains its upstream license text and attribution:
- **AndroFuse app server** incorporates the Apache-2.0 sources of Genymobile/scrcpy v5.0.1. AndroFuse modifies `NewDisplayCapture.java` and `Controller.java` at build time to create a verified per-application display and restrict its controls. The bundled distribution includes the upstream Apache License in `licenses/scrcpy-LICENSE.txt`.
- **Genymobile/scrcpy** (`scrcpy-server` v5.0.1 / wire protocol) — Apache-2.0. Downloaded dynamically into `.dev/cache/` by `tools/fetchdeps` with pinned SHA-256 verification.
- **Android Platform Tools (`adb`)** — Apache-2.0. Minimal official runtime binaries (`adb.exe`, `AdbWinApi.dll`, `AdbWinUsbApi.dll`, `libwinpthread-1.dll`, `NOTICE.txt`) are bundled under `platform-tools/` in Windows release packages and downloaded on demand from `dl.google.com` when absent.
- **EasyTier** (optional user-supplied external binary driven in `--no-tun` userspace mode via `internal/mesh`) — LGPL-3.0. Never statically linked or bundled directly inside the AndroFuse Go/Rust binaries.
- **adirh3/DeXDesk** (Miracast / Wi-Fi Direct Sink, RTSP/RTP/MPEG-TS, UIBC, Media Foundation DXVA reference) — MIT License.
- **Aureliano021/ScrcpyDex** (`SemWifiDisplayConfig` loopback DeX activator reference) — Apache-2.0 License.
- **maze-mei/DX-Manager** (multi-session registry, initial DPI ≥ 160 bootstrap & companion UX reference) — MIT License.
- **Simple Icons** phone makers' marks (`internal/gui/assets/logos/`: Samsung, Google, Xiaomi, Huawei, Sony, LG, Lenovo, ASUS) — CC0 1.0. Each mark is a trademark of its owner, used only to identify a phone's maker (nominative use, no affiliation or endorsement implied) and removed if its owner asks; see `internal/gui/assets/logos/SOURCES.md`.
- **Keremerk/MyDeX** (virtual display behavior findings) — MIT License.
- **fabriciolima77/DeXter** (fallback research reference) — GPL-3.0-or-later License.
- **YuanZhe-99/Kyokai** — AGPL-3.0-only (same author). Only architectural patterns and author-owned scaffolding are adapted; no AGPL RustDesk vendored code is copied into AndroFuse.

## Trademarks

"Samsung", "Samsung DeX", "Galaxy", and "One UI" are trademarks of Samsung Electronics Co., Ltd.
"Android" is a trademark of Google LLC.
"Windows" is a trademark of Microsoft Corporation.
AndroFuse is an independent open-source project and is not affiliated with or endorsed by Samsung, Google, or Microsoft.
