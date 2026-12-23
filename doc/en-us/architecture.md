# Architecture

## Processes

On Windows a single status-icon click toggles a native quick panel. Double-click restores the main window. Right-click opens the native menu once. The panel uses the icon's monitor work area and drops its own subscriptions on close. Windows app shortcuts store a local device-and-package digest. A request expires after 30 seconds if no live inventory entry matches. An existing link is never overwritten.

The notification page starts session-only synchronization on request. While the phone is reachable the health check refreshes authorized snapshots every 15 seconds. Read markers are local. A reply targets a currently active Android notification and is never logged. On the next permission report, revocation cancels the affected request and clears its desktop data. A late result cannot restore dismissed notifications or a forgotten phone's data. Clipboard history is limited to ten explicitly shared texts. The shared folder is read-only, selected on Android, and distinct from the upload inbox.

While an app is opening, additional requests for that phone and package share the outstanding launch. Other apps and phones remain independent. A phone without a streaming association can use a normal virtual app display while the phone is awake and unlocked. Locking or sleeping closes that display. The user can reconnect after unlocking. The desktop never starts mirroring automatically.

USB ADB, encrypted Wi-Fi ADB and the Companion share one phone identity, launcher, display policy and feature set. The desktop prefers USB, then an available local TLS ADB connection, then the authenticated Companion. Pairing leaves the user's Wireless debugging setting alone. Android permissions, encoder limits and the availability of the phone service still apply on every route.

The optional **Enhance Wi-Fi security** setting is off by default. When enabled, the desktop asks the phone to turn off Wireless debugging only over a separately authenticated LAN or mesh route with a verified protocol 4 screen service. The check excludes ADB forwards and waits for active wireless sessions, pairing and transfers to finish. Turning this setting off never turns Android debugging on. Android reports the Wi-Fi link address via `ConnectivityManager`. The desktop keeps a working LAN address in the paired phone's `devices.json` entry for reconnects. Every new connection still requires the pinned certificate and token.

The Companion explains screen-off access in its existing code confirmation. Choosing the matching code approves pairing and the device's dedicated streaming association together. The Companion passes this decision to the phone's authorized shell service over local Binder, including when that service attaches just after pairing. No network command grants this access. Pairing survives enrollment failure. Re-pairing can restore access. Opening an app or reconnecting a stream never creates an association.

Forgetting a phone clears its app preferences, cancels pending sharing operations and drops its private snapshots. Undo restores the remembered device and app library without restoring notification drafts or clipboard content. When an initially remote device is identified over USB, the desktop carries its selection, favorites and recents to the hardware identity.

| Process | Binary | Runs as | Role |
|---|---|---|---|
| Desktop GUI | `AndroFuse` (MyGo) | the user, never elevated | Main device/mode/diagnostics hub, system tray, and independent native `mygo.Window` instances for Samsung DeX, phone mirroring, and each independent Android app window. |
| Headless Engine | `androfuse-svc` | the user, child/service | Host & ADB/DeX capability prober (`probe`, `check`) in M1a; centralized device discovery, single-device multiplexer, `leases.json` recovery daemon (`run`), and local AF_UNIX NDJSON API in M1b+. |
| Android Companion | `AndroFuse` (Android APK) | Android user | Optional MyGo, Kotlin and Rust service for authenticated streams, permissions, notifications, clipboard and the private file inbox. |

## Packages, Crates, and Device Helpers

| Package / Crate | Role |
|---|---|
| `cmd/androfuse` | Unified MyGo native UI entry point (`mygo_nowebview` on Windows) |
| `cmd/androfuse-svc` | Headless engine CLI (`version`, `check [--json]`, `probe [--json]`, `run [--socket <path>]`) |
| `internal/version` | Single product version (`Version`), verified against `mygo.json` |
| `internal/core` | `LoadLibraryEx` / `purego` loader for `androfuse_core` C ABI v6, `NV12Ring` zero-alloc frames, `AudioPlayer` & `MicCapturer` |
| `internal/localapi` | Per-user AF_UNIX NDJSON IPC server (`SIO_AF_UNIX_GETPEERPID` + Windows SID peer verification) exposing `devices` (including `unified_devices`) and `vm.*` control |
| `internal/vm` | On-demand downloadable headless Android VM manager (`%LOCALAPPDATA%\AndroFuse\vm`, native `arm64-v8a` / `x86_64`, `INV-03`, `INV-10`) |
| `internal/companion` | Encrypted TLS 1.3 NDJSON Companion protocol shared by desktop and Android APK (telemetry, clipboard, notifications, files, continuity, display guard, ADB beacon & pairing-port tunnel; `INV-07`, `INV-09`); `PermDefaultsV2` (`Telemetry`, `ADBBeacon`, and `ScreenShare` on by default); `pair.request` (adb forward or EasyTier mesh loopback with `SO_PEERCRED` UID gating, TLS 1.3 `ExportKeyingMaterial` 6-digit SAS code verified via 3-choice confirmation, 160-bit tokens, pre-auth `8 KiB` frame cap, and cooldown/rate-limiting) and `mesh.join` (carries the computer's network `label`; guards against silently switching an already-joined network); `tunnel.open` turns a connection into a pipe to the phone's own Wireless debugging connect or non-expired pairing port (`ServeTunnels`); `apps.list`, `daemon.open` / `daemon.ctrl` (`DialDaemonStream`, TCP keepalive `3s` + `TCP_NODELAY`, gated on `ScreenShare` and bound to the initiating computer's token digest) stream full `scrcpy-server` mirroring, Samsung Native DeX, and `start_app` independent app windows (`INV-01`) through the attached UID 2000 daemon without Wireless debugging; `OpenDaemonStream` opens a session on an already authenticated connection and dials its control and audio (`daemon.ctrl` `stream: "audio"`) connections in parallel; `DaemonProtoAV` (`daemon_proto`) adds sound and camera sessions, `daemon.dex.drop`, `adb.wireless_off` (off only) and `daemon.file` (SHA-256-checked copy restore and Companion updates) |
| `internal/androidhost` | Optional Companion service with per-computer pairing, permissions, an audit log and a MyGo UI (`INV-09`, `INV-11`). Background standby defaults on and respects later changes. `BatteryRestricted` and `OpenBatterySettings` help with OEM power restrictions. Transfers hold a temporary activity lease. The Companion seals mesh credentials in Android Keystore, rejoins in low-power mode and debounces network changes. It discovers both TLS ADB ports with NsdManager, verifies tunnels, bridges `daemon.open` and `daemon.ctrl` over Binder and stages `daemon.file` transfers. The phone shows Wireless debugging status. The desktop holds the single automatic shutdown preference. The phone saves pending revocation as `revoke_windows` if the service is offline and retries on verified attachment. Pairing approval stays in memory. |
| `internal/androidbridge` | Platform-safe Android OS service capability probe paired with `Sharing.kt` (`NotificationListenerService`, `RemoteInput`, `ClipboardManager`); MyGo mobile plugin `androfusePower` (`android/Power.kt`: standby foreground service, `batteryRestricted` / `openBatterySettings` (`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`), `NetworkCallback` events, activity lease, NsdManager discovery of `_adb-tls-connect._tcp` + `_adb-tls-pairing._tcp`, `adbSettings` developer-toggle readback, and `showPairNotification` / `cancelPairNotification`; `android/Daemon.kt`: exported `AndroFuseDaemonProvider` accepting `sendBinder` only from UID 2000/0, `linkToDeath`, and `Os.socketpair` `ParcelFileDescriptor` IPC verification; `OpenDaemonSession` adopts the detached socketpair descriptors (video, control, audio) with `net.FileConn`, and `DropDaemonDeX`, `DaemonWirelessDebugOff` and `DaemonSendFile` reach the matching daemon transactions) |
| `internal/androidcore` | MyGo Kotlin native module that packs `libandrofuse_core.so` with the embedded EasyTier (built by `scripts/build-android-core.sh`) into the APK and loads it, plus Android Keystore sealing (`Vault`) |
| `internal/avbridge` | M5 phone-camera MJPEG loopback bridge, honest Windows `MFCreateVirtualCamera` probe, and encrypted PC→Android mic/camera uplink |
| `internal/mcp` | Opt-in, default-disabled loopback (`127.0.0.1`) HTTP JSON-RPC 2.0 MCP server with ephemeral 30-min bearer token, emergency stop, and scrubbed audit log (`INV-07`, `INV-08`); the allowlist names the tools that run without asking, and every other call waits for the user's Allow once or Deny (`Handlers.Approve`, a card above the panes) |
| `internal/mesh` | Client for the default-disabled EasyTier v2.7.1 mesh embedded in the core (`androfuse_call` `mesh.*`; no TUN, loopback port forwards only; port-forwarded TCP rides EasyTier's KCP proxy over UDP where both ends allow it, falling back to TCP; `INV-07`, `INV-08`); one named instance per network (`Config.Instance`), `Info` with this node's mesh address, NAT type and each peer's address, direct or relayed, and latency; the compact `AF-<p|c>-<id> <name>` hostname (with legacy `AndroFuse-<kind>-<id>` compatibility) every AndroFuse device joins under, which tells them from relay servers (`Hostname`, `ParseHostname`, `SameDevice`) |
| `internal/bundlesig` | Ed25519 manifest (`bundle.json` + `bundle.sig`) helper signer/verifier matching Kyokai's release bundle layout |
| `internal/adb` | `StagePlatformTools` runs bundled ADB from a content-hashed copy in `%LOCALAPPDATA%\AndroFuse\platform-tools-staged` so updates can replace the installation. `InstallPlatformTools` downloads missing tools over HTTPS. `ForwardReuse` shares forwards by phone and target. `MergeDevices` deduplicates USB and TLS Wi-Fi (`INV-02`). mDNS discovery and pairing map devices to `HardwareHash` for handoff. `MaskSerial` and `MaskEndpoint` scrub diagnostics. `ProbeADB` and `FindWirelessPort` identify Wireless debugging. The client also identifies emulators, reads the primary user's app list and uses `ExecOut` for binary data. |
| `internal/sysproc` | `HideConsole`: every console child (adb, emulator, sdkmanager) starts with `CREATE_NO_WINDOW`, so no console or Windows Terminal window opens |
| `internal/lease` | Atomic `leases.json` ledger guaranteeing cleanup of virtual displays, DeX loopbacks, and port forwards (`INV-03`) |
| `internal/scrcpy` | scrcpy v5.0.1 framing, video and audio, MP4 recording and measured statistics. Independent windows require the pinned app server and its per-generation receipt. The video reader starts before control writes. The initial capture gets at most one reset. Static frames, input and resize never trigger a power cycle. |
| `internal/dex` | Samsung Native DeX orchestration (`server/dexhelper` loopback + 30s grace-period `Reattach`, and `HandoffSpec` / `Release` to hand a desktop to the Enhanced mode daemon), real app label + 96x96 PNG icon cache (`ListAppsWithIcons`), `SelectRoute`, and `EvaluateTruth` (`INV-06`; Miracast hidden) |
| `internal/gui` | Retained native MyGo launcher, sessions and Companion host. The selected phone, per-phone favorites, recent launches and view preferences persist in `gui.json`. Search matches titles and package names. Settings, pairing and diagnostics remain in the main window. MyGo-UI provides shell layout, captions, filtering, scroll retention, theme roles, click routing and mount lifetimes. MyGo-Helper provides bounded file access and atomic writes. `Context.Post` delivers updates to each active mount. `Window.Update` presents NV12 independently. The tray and main window use the same device selection. Notification snapshots and clipboard history stay in memory. |
| `locales` | English (`en`) and Simplified Chinese (`zh-Hans`) ARB catalogs + generated accessors |
| `server/dexhelper` | UID 2000 helper for Samsung DeX loopback, app icons, bounded Back and the Companion daemon. Protocol 4 adds phone-local enrollment and interactive windows. Protocol 3 accepts only isolated app displays. The guard monitors tasks without relaunching them or changing screen power. |
| `server/appdisplay` | Application-only scrcpy extension. Owns the Android virtual device, display, topology checks and one-time launch guard. |
| `tools/fetchdeps` | SHA-256 verified scrcpy v5.0.1 binary, source archive and protoc 36.2. |
| `tools/builddex` | Builds `androfuse-dex-helper.jar` and `androfuse-app-server.jar` with the Android toolchain. |
| `tools/buildapk` | Builds the `arm64-v8a` Android Companion APK: on Windows supplies `gradlew.bat` (forwarding MyGo's `ORG_GRADLE_PROJECT_*` properties as `-P` arguments), prefers a JDK 17, fails when `lib/arm64-v8a/*.so` is missing, and checks `zipalign -c -P 16 4` |
| `tools/sign` | Ed25519 release keygen & helper bundle signing CLI (`ANDROFUSE_SIGNING_KEY`, Kyokai format) |
| `tools/checkpe` | Verifies every `.exe` and `.dll` matches target native PE machine (`0xAA64` / `0x8664`, `INV-10`), and that `androfuse.exe` uses the Windows GUI subsystem |
| `tools/icon` | Renders `resources/icon.svg` into desktop, UI, tray, and Android adaptive icon PNGs |
| `tools/checkdocs` | Verifies 1:1 structural parity between `doc/en-us/` and `doc/zh-cn/` |
| `tools/displayprobe` | One-shot read-only ADB diagnostics for logical displays, physical panel states, power groups, window and input focus, and virtual device membership. No control operations or raw dump files. |
| `core/androfuse-core` | Rust 2024 `cdylib`/`rlib` core library: C ABI v6, host diagnostics, embedded EasyTier mesh (`mesh.rs` via upstream `easytier-ffi`), `scrcpy v5.0.1` wire framing, Media Foundation DXVA NV12 decode (`mf_video.rs`), WASAPI audio render & mic capture (`wasapi_audio.rs`), and hidden Miracast protocol module (`miracast.rs`) |

## Transport and recovery

`UnifiedDevice` groups USB and wireless transports by the hash of `ro.serialno` (`INV-02`). For DeX the desktop can reattach to a parked loopback session within its 30-second grace period. Independent apps require a new display receipt on reconnect. The window discards buffered frames from the old session and ignores its later callbacks. `Session.WaitDecoded` reports an error if a stream ends before the requested number of decoded frames.

The optional Companion reports changes to `_adb-tls-connect._tcp` and can relay the attached UID 2000 daemon's video, control and audio streams over authenticated TLS. A reachable LAN, user VPN or embedded userspace EasyTier mesh provides the route. See [platform notes](platform-notes.md) for the routes tested on hardware.

## FFI

Windows decoder handles point to individually locked decoder instances. Looking up a handle acquires the registry lock only long enough to clone an `Arc`. Opening or releasing a different window never waits for that lock across a Media Foundation push or NV12 read. Closing removes the handle immediately. In-flight calls keep their instance alive until they return. The wire and C ABI are unchanged.

`androfuse-core` exports a versioned C ABI (`androfuse_abi_version() -> u32`, currently `6`):

| Export | Does |
|---|---|
| `androfuse_abi_version() -> u32` | Returns ABI version (`6`); Go refuses mismatches |
| `androfuse_start(json, len, *out, *out_len) -> i32` | Initializes core with `{version, state_dir, profile?}` |
| `androfuse_call(json, len, *out, *out_len) -> i32` | Dispatches `{method, params}` (`status`, `diagnostics.self_check`, `miracast.test_sink`, `mesh.start`, `mesh.stop`, `mesh.status`) |
| `androfuse_free(ptr, len)` | Frees response buffer allocated by `androfuse_start` / `androfuse_call` |
| `androfuse_stop()` | Stops core, destroys active decoders, audio players, mic capturers, and Miracast sessions, and clears in-memory state |
| `androfuse_decoder_open(codec_id, w, h, *out_handle) -> i32` | Opens a Media Foundation H.264/HEVC decoder preferring `MF_SA_D3D11_AWARE` hardware acceleration |
| `androfuse_decoder_push(handle, data, len, pts_us, flags) -> i32` | Submits an Annex-B access unit (`flags` bit 0: discontinuity, bit 1: drain) |
| `androfuse_decoder_pull_nv12(handle, dst, dst_cap, *out_meta) -> i32` | Copies decoded planar NV12 frame into caller-owned ring buffer (`0` ok, `1` grow buffer, `2` need input) |
| `androfuse_decoder_close(handle)` | Closes decoder handle and flushes Media Foundation / D3D11 resources |
| `androfuse_miracast_start(rtsp_port, *out_handle) -> i32` | Hidden / disabled at runtime (undocumented `WlanNotifyVsIeProviderInt` API) |
| `androfuse_miracast_poll_nv12(handle, dst, dst_cap, *out_meta, *out_state) -> i32` | Polls decoded Miracast NV12 frame into ring buffer (hidden / disabled) |
| `androfuse_miracast_input(handle, action, x_norm, y_norm) -> i32` | Forwards UIBC `GENERIC` pointer packet (hidden / disabled) |
| `androfuse_miracast_stop(handle)` | Tears down Miracast handle if opened (hidden / disabled) |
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
| `%APPDATA%\AndroFuse\` (`AndroFuse-<profile>`) | Per-user GUI preferences (`gui.json`), remembered devices (`devices.json`, Companion tokens sealed with DPAPI) and logs (`logs/`) |
| `%LOCALAPPDATA%\AndroFuse\` | Device profiles, paired credentials (DPAPI-protected), and virtual-display lease ledger (`leases.json`) |
| `%LOCALAPPDATA%\AndroFuse\vm\` | Optional on-demand built-in Android VM (`sdk/` and `avd/`), deleted cleanly via VM manager |
