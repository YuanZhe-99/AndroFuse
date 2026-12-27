# Architecture

AndroFuse combines a native GPU-rendered Windows desktop application, a per-user headless engine, rootless UID 2000 Java device helpers pushed on demand, and an optional same-repository Android Companion app. Both Windows (`x64` and native `ARM64`) and Android (`arm64-v8a`) share a common Rust core (`core/androfuse-core`) loaded without cgo.

## Processes

| Process | Binary | Runs as | Role |
|---|---|---|---|
| **Desktop GUI** | `androfuse.exe` (MyGo) | Current Windows user (never elevated) | Retained native app launcher, device manager, sharing workspace (Files, Notifications, Clipboard), Settings, Windows system tray Quick panel, and independent Direct3D 11 `mygo.Window` instances for app windows, Samsung DeX, phone mirroring, and camera streams. |
| **Headless Engine** | `androfuse-svc.exe` | Current Windows user | Host and ADB/DeX capability prober (`check`, `probe`), virtual-display lease recovery (`leases.json`), headless Android VM controller, and per-user `AF_UNIX` NDJSON local API server (`run`). |
| **Device Helpers** | `androfuse-dex-helper.jar`, `androfuse-app-server.jar`, `scrcpy-server-v5.0.1` | Android `shell` (`UID 2000`, no Root) | Ephemeral and persistent UID 2000 `app_process` services handling Samsung Native DeX loopback, localized app icon extraction, isolated virtual-display ownership, Bounded Back task guarding, and local Binder streaming to the Companion. |
| **Android Companion** | `AndroFuse` (`.apk`, optional) | Normal Android app user | Optional single-process MyGo + Kotlin (`//mygo:native`) + Rust core app providing TLS 1.3 authenticated pairing, screen-off display enrollment consent, Enhanced mode stream bridging, cross-network connectivity, notifications, clipboard sharing, and private file inbox / SAF folder access. |

## Packages, Crates, and Device Helpers

| Package / Crate | Role |
|---|---|
| `cmd/androfuse` | Unified MyGo native UI entry point (`mygo_nowebview` on Windows), single-instance lock, `androfuse://` URL handler, and desktop shortcut `--open-app` dispatch. |
| `cmd/androfuse-svc` | Headless engine CLI (`version`, `check [--json]`, `probe [--json]`, `run [--socket <path>]`). |
| `internal/version` | Single product version constant (`Version`), verified against `mygo.json`. |
| `internal/core` | `LoadLibraryEx` / `purego` loader for `androfuse_core` C ABI v6, heap-pooled FFI output slots, zero-allocation `NV12Ring` frame buffers, `AudioPlayer`, and `MicCapturer`. |
| `internal/localapi` | Per-user `AF_UNIX` NDJSON IPC server (`SIO_AF_UNIX_GETPEERPID` + Windows SID peer verification) exposing unified device inventory, lease recovery, and `vm.*` control. |
| `internal/vm` | On-demand headless Android 16 VM provisioner and lifecycle manager (`%LOCALAPPDATA%\AndroFuse\vm`, native `arm64-v8a` on ARM64 and `x86_64` on x64). |
| `internal/companion` | Authenticated TLS 1.3 NDJSON protocol shared by desktop and Android: session-bound 6-digit SAS pairing (`ExportKeyingMaterial` + 3-choice confirmation over local socket, verified Assistant/overlay routes including Android non-VPN `ServeBridgeConn`, or private LAN), 160-bit tokens, authenticated `AdvertisedEndpoints` snapshots, `mesh.join`, verified Wireless debugging tunnels, `daemon.open` / `daemon.ctrl` / `daemon.file` Enhanced mode streaming, resumable 256 KiB chunked inbox transfers (`file.slice`), read-only SAF folder browsing, session notifications with inline replies, and explicit clipboard sync. |
| `internal/androidhost` | Android Companion host service, persistent `companion.json` configuration, Keystore-sealed identity and mesh credentials, OS dynamic port binding (`endpoints.ListenDynamicTCP`), unified 4×4 `NodeID` live convergence (`OnNodeIDConverged`), event-driven `bridge.Manager` integration (`BackgroundPassiveInbound` / `BackgroundSuspend`, strictly active-stream `"androfuse-stream"` leases, Mode-B `ListenInbound` serving, and `arbitrator` deduplication), foreground-only Channel 3 LAN mDNS advertising (`_mygo._tcp.local.`), sysfs battery/thermal probe, graded permission switches, `AndroFuseStandbyService` coordination, NSD `_adb-tls-*` port discovery, local Binder window-access consent handoff, and three-tab mobile UI (Home, Permissions, Security). |
| `internal/androidbridge` | Platform-safe Go ↔ Kotlin bridge (`Power.kt`, `Daemon.kt`, `Sharing.kt`, `FolderPicker.kt`, `CompanionServices.kt`, `MyGoCertAllowlist.kt`, `MyGoIdentityProvider.kt`, `MyGoBridgeClient.kt`, `MyGoNetworkSnapshot.kt`): unified `NodeID` consensus provider (`${applicationId}.mygo.netid` with 10-minute cooldown cache), Binder `Os.socketpair` bridge to EasyTier MyGo (`attachLifecycle` foreground callbacks, `wake()`, and idle `close()`), `ConnectivityManager` link snapshots, standby foreground service, battery optimization checks, transfer activity leases, NsdManager discovery, `AndroFuseDaemonProvider` UID 2000/0 Binder receiver with `Os.socketpair` `ParcelFileDescriptor` adoption via `net.FileConn`, `NotificationListenerService` + `RemoteInput`, `ClipboardManager`, and SAF directory picker. |
| `internal/androidcore` | MyGo Kotlin native module packaging `libandrofuse_core.so` (built by `scripts/build-android-core.sh`), Android `<queries>` manifest declarations for EasyTier MyGo discovery, and Android Keystore AES-GCM sealing (`Vault`). |
| `internal/avbridge` | Phone-camera loopback token-gated MJPEG HTTP server (`127.0.0.1`), Windows `MFCreateVirtualCamera` capability probe, and TLS 1.3 PC-to-Android microphone/camera uplink. |
| `internal/mcp` | Opt-in, default-disabled loopback (`127.0.0.1`) HTTP JSON-RPC 2.0 MCP server with 30-minute bearer tokens, per-tool allowlist, interactive user approval hooks, emergency stop, and scrubbed audit log. |
| `internal/mesh` | Unified 4×4 `NodeID` helpers, EasyTier MyGo App Network Assistant (`mygo-netbridge/v1`) snapshot & hardened phone matching (`Phones`, `ResolvePhoneByNodeID`), `BridgeForwarder` loopback TCP forwarders over `bridge.OpenSOCKS5` for userspace/non-VPN overlay synergy, proxy-clean `netaddr` endpoint detection/sanitization, and client for the embedded EasyTier v2.7.2 userspace engine (`no_tun`, up to 8 named instances, dynamic-port `af-<16hex>-<4hexport>` and legacy 32-byte UTF-8-safe `AF-<p|c>-<id> <name>` peer hostnames). |
| `internal/bundlesig` | Ed25519 manifest (`bundle.json` + `bundle.sig`) helper bundle signer and verifier. |
| `internal/adb` | Argument-vector ADB client: content-hashed staging under `%LOCALAPPDATA%\AndroFuse\platform-tools-staged` (preventing file locks during updates), on-demand HTTPS `platform-tools` installation, per-phone `ForwardReuse`, USB + TLS Wi-Fi hardware-serial deduplication (`MergeDevices`), mDNS TLS discovery/pairing, `ProbeADB` CNXN classification, and serial/IP scrubbing. |
| `internal/sysproc` | Windows `CREATE_NO_WINDOW` process attribute helper (`HideConsole`) preventing console flashes when spawning `adb`, `emulator`, or `sdkmanager`. |
| `internal/atomicfile` | Writes each update to its own temporary file in the destination directory. A failed write leaves the previous file in place. |
| `internal/lease` | Atomic `leases.json` crash-recovery ledger tracking active mirroring, virtual display, and Samsung Native DeX sessions by hashed device identity. |
| `internal/scrcpy` | `scrcpy-server v5.0.1` wire framing, video/audio session management, `androfuse-app-server.jar` `AFAPP2` display-receipt verification, per-window mouse/touch/keyboard/resize injection, fragmented `MP4Recorder`, sanitized offline replay fixtures, and measured FPS / decode-time telemetry. |
| `internal/dex` | Samsung Native DeX orchestration (`server/dexhelper` detached loopback, 30-second grace `Reattach`, and `HandoffSpec` transfer to Enhanced mode), localized app metadata and `96x96` PNG icon cache (`ListAppsWithIcons`), `AppGuard` Bounded Back supervision, `SelectRoute`, and `EvaluateTruth` verification. |
| `internal/gui` | Retained native MyGo desktop launcher, tray Quick panel, multi-pane workspace (dock, split, pop out), sharing views (Files, Notifications, Clipboard), guided 3-tab Add a phone wizard, Settings sheet, Windows `.lnk` app shortcut creator, and `SessionWindow` Direct3D 11 NV12 presentation. |
| `locales` | English (`en`), Simplified Chinese (`zh-Hans`), Traditional Chinese (`zh-Hant`) and Japanese (`ja`) ARB localization catalogs and generated accessors (`catalog_gen.go`). |
| `server/dexhelper` | Clean-room Java UID 2000 `app_process` helper (`probe`, `apps`, `serve`, `attach`, `recover`, `appguard`, `daemon` protocol 5) driving `SemWifiDisplayConfig` loopback, crash-resilient resource-first icon rendering, Bounded Back task checking, and the zero-idle-wakeup Enhanced mode Binder daemon. |
| `server/appdisplay` | Application-only `scrcpy` display and audio extension owning `VirtualDeviceManager` enrollment, isolated `DisplayGroup` topology verification, interactive awake/unlocked fallback checks, single-launch package guards, and per-UID `AudioPolicy` (`RULE_MATCH_UID`) app audio isolation. |
| `tools/fetchdeps` | Downloads and SHA-256 verifies `scrcpy-server-v5.0.1`, `scrcpy-source-v5.0.1.zip`, and build-time `protoc` 36.2 into `.dev/cache/`; `-check-upstream` checks for newer EasyTier releases. |
| `tools/builddex` | Compiles and dexes `server/dexhelper` into `build/androfuse-dex-helper.jar` and builds `build/androfuse-app-server.jar` from the verified `scrcpy` v5.0.1 source archive plus `server/appdisplay`. |
| `tools/buildapk` | Builds the `arm64-v8a` Android Companion APK with JDK 17 discovery, Windows `gradlew.bat` property forwarding, native `.so` presence checks, and 16 KB page-aligned `zipalign` verification. |
| `tools/sign` | Ed25519 release key generator and helper bundle manifest signer (`ANDROFUSE_SIGNING_KEY`). |
| `tools/checkpe` | Verifies that every shipped `.exe` and `.dll` matches the target native PE machine (`0xAA64` or `0x8664`) and that `androfuse.exe` uses the Windows GUI subsystem. |
| `tools/icon` | Renders `resources/icon.svg` into Windows `.ico`, UI, system tray, and Android adaptive icon PNG assets. |
| `tools/checkdocs` | Verifies 1:1 structural parity (file list, heading count, table row count, and fenced code blocks) across `doc/en-us/` and `doc/zh-cn/`. |
| `tools/displayprobe` | Read-only one-shot ADB diagnostic tool summarizing logical displays, physical panel states, power groups, window/input focus, virtual device membership, and active wake locks. |
| `core/androfuse-core` | Rust 2024 `cdylib`/`rlib` core library: C ABI v6, native host self-checks, embedded EasyTier v2.7.2 userspace mesh (`mesh.rs`), `scrcpy v5.0.1` packet framing, independently locked Media Foundation DXVA NV12 decoders (`mf_video.rs`), shared-mode WASAPI playback and microphone capture (`wasapi_audio.rs`), and disabled reference Miracast codecs (`miracast.rs`). |

## Desktop UI, launcher, and Companion lifecycle

On Android a live `android.trusted_wifi` capability and matching EasyTier `PublicNetID` suspend standalone startup for the paused network. A saved mesh waits up to three seconds for the assistant's first status during cold startup. Explicit joins do not wait. Existing sessions drain normally. This pause cannot establish delegation, inbound readiness or peer identity. A missing match, disabled assistant or disconnected status returns control to ordinary arbitration.

- **Retained native shell & tray Quick panel**: Desktop views and the Android Companion mount scrollable containers once outside reactive content blocks, tracking scroll offsets in per-window `reactive.ScrollRegistry` instances while skipping no-op background poll redraws (for unchanged network, Companion health, VM, and daemon snapshots) so scrolling and active form inputs never reset on periodic updates. Background updates deliver via `Context.Post`, and decoded NV12 video frames present independently via `Window.Update`. On Windows, single-clicking the tray status icon toggles a native Quick panel positioned within the icon's monitor work area (detaching signal subscriptions on close), double-clicking restores the main window, and right-clicking opens the context menu. Both the main window and Quick panel share the active phone selection, favorites (`gui.json`), recent apps, and open windows.
- **Language and input ownership.** Each installation saves the explicit language tag in `gui.json`. An empty tag follows the system. Desktop captions and the tray update with the active locale. The Companion refreshes notification channels and existing notifications without restarting standby. System component labels use Android resources. The active video surface owns keyboard input until it loses focus or the user presses `Ctrl+Alt+Esc`. The main desktop window is created hidden. Its owner and lifecycle hooks are installed before showing it so a visibility query cannot mount caption actions without a window.
- **Orientation-aware standalone session windows**: Standalone app, mirror, and camera windows automatically resize and recenter their content bounds within the hosting monitor's work area when a non-client stream orientation change arrives (`client_resized=false`), canceling queued resize timers and suppressing auto-resize feedback loops while preserving user-controlled sizing for desktop modes (DeX / Android desktop mode) and manual drags.
- **Desktop shortcuts & deduplicated app launches**: Windows `.lnk` shortcuts store a 32-hex local digest binding one remembered phone and package (`--open-app=<id>`), expiring after 30 seconds if no matching inventory entry is online and never overwriting an existing shortcut file. Concurrent launch requests for the same phone and package join the in-flight launch, while different apps and phones launch independently.
- **Screen-off enrollment & app display policy**: Confirming the Companion pairing code on an eligible Android 14+ phone authorizes both TLS pairing and a local `VirtualDeviceManager` app-streaming association over local Binder (retrying automatically if the UID 2000 daemon attaches shortly after pairing; no network command can mint window consent). Phones with a verified association open isolated screen-off app displays (`DisplayGroup > 0`); phones without an association open interactive virtual app displays while the phone is awake and unlocked, closing cleanly when the phone locks or sleeps without starting full-screen mirroring automatically.
- **Volatile sharing & revocation**: Notifications synchronize only on explicit per-session request (refreshing every 15 seconds while reachable, keeping read markers local, and never logging inline replies). Clipboard history holds at most 10 explicitly shared text entries in memory. Shared folders use temporary read-only SAF handles separate from the 16 MiB resumable upload inbox. Revoking a permission on the phone immediately cancels active desktop requests and purges corresponding in-memory data; forgetting a phone clears app preferences, cancels pending transfers, and drops snapshots (Undo restores remembered device metadata and app library preferences without restoring clipboard or notification content).

## Transport and recovery

An exact peer address or a reserved overlay name can identify an Assistant path. Sharing a subnet with a virtual interface does not establish ownership. Reconnection tries one candidate per network before additional aliases, while a matching manual address keeps its original scope and priority. Only the authenticated winning path supplies the stream profile. A route or permission response can update the desktop only while the corresponding join or sharing request is still current.

The phone distinguishes consecutive default networks even when both are Wi-Fi. Ordered network observations discard duplicate and delayed callbacks. A stop or suspend request takes precedence over pending rebind work.

`UnifiedDevice` groups USB, encrypted Wi-Fi ADB and Companion routes by hardware identity. A network pairing can start with a provisional entry. Its aliases and pinned certificate must be consistent before a merge. Device selection prefers USB, then encrypted Wi-Fi ADB, then Companion.

The desktop GUI owns discovery, the Assistant watch, built-in EasyTier instances and Companion health checks. It initiates Companion connections. `desktopServiceReg` returns nil and the desktop sends an empty endpoint snapshot. Local forwards and mesh transport ports serve other purposes. The standalone service does not own these GUI tasks. Closing the main window to the tray leaves the GUI running. The desktop Assistant starts in foreground mode. Window visibility alone does not suspend the watch.

- **Discovery and health.** The Assistant, built-in networks and LAN mDNS supply candidates. With automatic reconnection enabled, a remembered phone with only a discovered route or filtered saved endpoint can still be probed. Health checks coalesce per pairing. Route changes can supersede a probe, while RTT changes alone do not trigger a new topology check. A late failure cannot replace a newer health observation. Service, role and address changes can refresh the UI even when peer counts stay constant.
- **Desktop lifetime.** Session windows share an Assistant activity lease. Closing all sessions from the tray leaves discovery and joined networks running. Explicit join and leave operations advance a per-network generation so delayed arbitration cannot restore a canceled join. Quit and binary replacement cancel and wait for network workers, close sessions and tunnels, stop the Assistant and retire the core. Settings and the tray show delegated networks as managed. The summary counts a connected shared network once, skipping joined profiles delegated to that network.
- **Phone lifetime.** The running TLS listener supplies the port for service registration, the built-in phone hostname and foreground LAN announcements. A saved port is only a bind preference. Delegation requires matching network identity, service registration and inbound readiness through system routing or a healthy supported virtual listener. A legacy inbound attempt alone supplies insufficient evidence. The phone rechecks current state on network changes and ignores callbacks from retired listeners.

Pairing never alters the user's Wireless debugging toggle. When the opt-in **Enhance Wi-Fi security** setting (off by default) is enabled on the desktop, AndroFuse asks the phone to turn off Wireless debugging only over an independently authenticated LAN or cross-network Companion route with a verified protocol-5 daemon, after waiting for all active wireless sessions, pairings, and transfers to finish; disabling the setting never turns debugging back on.

On transport interruption, Samsung Native DeX sessions can reattach to a detached `dexhelper serve` loopback within its 30-second grace window (or hand off from USB ADB to Enhanced mode). Independent app windows require a fresh verified `AFAPP2` generation receipt on reconnect, discarding buffered frames and late callbacks from any superseded stream.

## FFI

`androfuse-core` exports a versioned C ABI (`androfuse_abi_version() -> u32`, currently `6`). Decoder handles map to individually locked decoder instances behind a short-held registry lock (`Arc`), so opening, pushing frames to, or closing one window never blocks concurrent decoding in other windows:

| Export | Does |
|---|---|
| `androfuse_abi_version() -> u32` | Returns ABI version (`6`); Go refuses mismatches |
| `androfuse_start(json, len, *out, *out_len) -> i32` | Initializes core with `{version, state_dir, profile?}` |
| `androfuse_call(json, len, *out, *out_len) -> i32` | Dispatches `{method, params}` (`status`, `diagnostics.self_check`, `miracast.test_sink`, `mesh.start`, `mesh.stop`, `mesh.status`) |
| `androfuse_free(ptr, len)` | Frees response buffer allocated by `androfuse_start` / `androfuse_call` |
| `androfuse_stop()` | Stops core, destroys active decoders, audio players, mic capturers, and mesh instances, and clears in-memory state |
| `androfuse_decoder_open(codec_id, w, h, *out_handle) -> i32` | Opens a Media Foundation H.264/HEVC decoder preferring `MF_SA_D3D11_AWARE` hardware acceleration |
| `androfuse_decoder_push(handle, data, len, pts_us, flags) -> i32` | Submits an Annex-B access unit (`flags` bit 0: discontinuity, bit 1: drain) |
| `androfuse_decoder_pull_nv12(handle, dst, dst_cap, *out_meta) -> i32` | Copies decoded planar NV12 frame into caller-owned ring buffer (`0` ok, `1` grow buffer, `2` need input) |
| `androfuse_decoder_close(handle)` | Removes and closes decoder handle, releasing Media Foundation / D3D11 resources once in-flight calls return |
| `androfuse_miracast_start(rtsp_port, *out_handle) -> i32` | Disabled at runtime (undocumented `WlanNotifyVsIeProviderInt` Windows API) |
| `androfuse_miracast_poll_nv12(handle, dst, dst_cap, *out_meta, *out_state) -> i32` | Disabled at runtime |
| `androfuse_miracast_input(handle, action, x_norm, y_norm) -> i32` | Disabled at runtime |
| `androfuse_miracast_stop(handle)` | Tears down Miracast handle if opened (disabled at runtime) |
| `androfuse_audio_open(sample_rate, channels, *out_handle) -> i32` | Opens a shared-mode WASAPI PCM render player (`48000 Hz`, stereo s16le) |
| `androfuse_audio_push_pcm(handle, data, len) -> i32` | Enqueues interleaved s16le PCM audio frames into the bounded WASAPI ring buffer |
| `androfuse_audio_close(handle)` | Closes the WASAPI audio player and joins its render thread |
| `androfuse_mic_open(sample_rate, channels, *out_handle) -> i32` | Opens a shared-mode WASAPI microphone PCM capture stream (`48000 Hz`, mono/stereo s16le) |
| `androfuse_mic_read_pcm(handle, dst, dst_cap, *out_len) -> i32` | Copies queued captured s16le PCM bytes into caller buffer `dst` and writes count into `*out_len` |
| `androfuse_mic_close(handle)` | Closes the WASAPI microphone capture handle and joins its capture thread |

On Windows, `internal/core` loads `androfuse_core.dll` by absolute path with `LoadLibraryEx(LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32)`. Response output slots live in a heap `sync.Pool` so Go stack growth never invalidates pointers across C calls.

## State

| Path | Holds |
|---|---|
| `%APPDATA%\AndroFuse\` (`AndroFuse-<profile>`) | Per-user GUI preferences (`gui.json`), remembered phones (`devices.json`, Companion tokens and network secrets sealed with Windows DPAPI), cached `96x96` app icons (`icon-cache/`), and scrubbed logs (`logs/`) |
| `%LOCALAPPDATA%\AndroFuse\` | Content-hashed staged `platform-tools` (`platform-tools-staged/`) and atomic virtual-display lease ledger (`leases.json`) |
| `%LOCALAPPDATA%\AndroFuse\vm\` | Optional on-demand headless Android 16 VM (`sdk/` and `avd/`), removable via Settings or VM manager |

## Cross-cutting invariants

- **`INV-01` — Concurrent modes without artificial mutual exclusion**: Samsung DeX, phone mirroring, and independent app windows run side by side whenever device hardware encoders allow; encoder headroom limits trigger clear warnings rather than silent black screens.
- **`INV-02` — Single-device transport arbitration**: USB ADB, encrypted Wi-Fi ADB, and Companion routes for the same physical device share one hardware identity, reused `adb forward` pool, and session registry.
- **`INV-03` — Crash-safe virtual display lease ledger**: Every virtual display, Native DeX loopback, and port forward is recorded in `leases.json` before activation and cleaned up on close, disconnect, or startup recovery.
- **`INV-04` — Zero-allocation native GPU video path**: Media Foundation / DXVA decodes directly into reusable NV12 buffers uploaded to Direct3D 11 `ui.Bitmap.UpdateYUV` with zero WebView/JS forwarding and zero per-frame heap allocations.
- **`INV-05` — Honest live telemetry**: Target resolution and FPS caps are never presented as guarantees; headers display negotiated stream dimensions, measured FPS (dropping to `0` on idle static screens), and hardware/software decode mode.
- **`INV-06` — Genuine DeX vs. fallback truth**: Plain virtual displays are never labeled as Samsung DeX; `EvaluateTruth` verifies Samsung OEM identity and `SemWifiDisplayConfig` display ownership and labels non-DeX sessions as **Android desktop mode**.
- **`INV-07` — Encrypted wireless defaults & minimal attack surface**: TLS wireless ADB and TLS 1.3 Companion links are preferred; plaintext `adb tcpip` is rejected by default; cross-network EasyTier (`no_tun`), Local assistant (MCP), and **Enhance Wi-Fi security** are all opt-in and off by default.
- **`INV-08` — Sealed credentials & scrubbed diagnostics**: Pairing tokens and network secrets are sealed with Windows DPAPI or Android Keystore and never written to logs; diagnostic exports redact device serials, non-loopback IPs, and secrets.
- **`INV-09` — Zero root & Android security respect**: Never requires Root and never bypasses `FLAG_SECURE`, DRM, or Android permission boundaries; Companion capabilities are individually toggleable on the phone.
- **`INV-10` — Native ARM64 and x64 parity**: Windows `arm64` (`0xAA64`) and `amd64` (`0x8664`) packages ship verified native PE binaries (`tools/checkpe`) and detect WOW64 emulation at runtime.
- **`INV-11` — Zero APK requirement for base modes**: Wired USB and encrypted Wi-Fi ADB mirroring, Samsung Native DeX, camera streaming, and awake/unlocked app windows work without installing the Companion APK.
- **`INV-12` — Per-window input focus isolation**: Keyboard, pointer, and scroll events route strictly to the focused window's `display_id` / session, with `Ctrl+Alt+Esc` emergency focus release.
- **`INV-13` — Open-source license & clean-room compliance**: Preserves all upstream attributions and license texts and never copies proprietary code, bytecode, or assets.
