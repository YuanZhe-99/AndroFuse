# User Guide

This guide covers installing AndroFuse on Windows, connecting your Android or Samsung Galaxy phone, using independent app windows, launching Samsung DeX or phone mirroring, sharing files, notifications, and clipboard text through the optional Companion app, connecting across networks, managing local data and updates, and troubleshooting common issues.

## 1. Installation

Download the package matching your Windows CPU architecture (`arm64` for Windows on ARM, `amd64` for 64-bit Intel/AMD) from [GitHub Releases](https://github.com/YuanZhe-99/AndroFuse/releases), and verify downloads against `SHA256SUMS.txt`:

| Platform | Package | Installation |
|---|---|---|
| **Windows** (`x64`, `ARM64`, Windows 10 22H2+ / Windows 11) | `androfuse-<version>-windows-<arch>-setup.exe` or `androfuse-<version>-windows-<arch>-portable.zip` | Run the setup installer for standard per-user installation and signed in-app updates, or extract the portable `.zip` archive into a folder you control and run `androfuse.exe`. |
| **Android Companion (Optional)** (`ARM64` / `arm64-v8a`, Android 8.0+) | `AndroFuse-<version>-android-arm64.apk` | Installed automatically over USB when you choose **Install AndroFuse Companion**, or installed manually on your phone (each Windows package also includes a byte-identical copy under `companion/`). |

> **Tip**: Always install the native `arm64` build on Windows on ARM PCs rather than running the `amd64` build under WOW64 emulation. You can verify native execution under **Settings › Diagnostics**.

Windows packages bundle official Android Platform Tools (`adb`). If `adb` is missing in a custom or portable directory, AndroFuse offers one-click HTTPS download and SHA-256/Zip-Slip-safe extraction automatically.

## 2. Connecting Your Phone

Base phone mirroring, Samsung Native DeX, camera streaming, and awake/unlocked app windows work over USB or encrypted Wi-Fi ADB without installing any app on your phone. Installing the optional **AndroFuse Companion** adds screen-off app windows (on eligible Android 14+ devices), wireless **Enhanced mode** streaming without leaving Wireless debugging enabled, notifications, clipboard sync, file transfers, and cross-network access.

Click **`+`** in the navigation bar (or **Add a phone** on **My phones**) and choose one of three guided methods:

| Method | Best For | Steps |
|---|---|---|
| **USB cable** | First-time setup and lowest latency | On your phone, open **Settings › About phone**, tap **Build number** 7 times, then enable **USB debugging** in **Settings › Developer options**. Plug in a USB data cable, check **Always allow from this computer**, and tap **Allow**. |
| **Same Wi-Fi** | Cable-free local use without an APK | Connect your phone and PC to the same Wi-Fi network. On your phone, open **Settings › Developer options › Wireless debugging** and tap **Pair device with pairing code**. AndroFuse detects the pairing window automatically—enter the 6-digit code shown on your phone. |
| **Cross-network** | Connecting from another Wi-Fi network, Tailscale, or mobile data | Join the same network via **EasyTier MyGo** App Network Assistant (EasyTier or Tailscale, enabled by default) or add a built-in network in **Settings › Network** on your PC and in **AndroFuse Companion** on your phone, then click **Pair and connect** (or enter the phone's 4×4 `NodeID`) and tap the matching 6-digit code on your phone. |

If multicast (mDNS) discovery is blocked on a restricted Wi-Fi network, expand **Advanced: Connect by address and port** in the Add a phone dialog to enter your phone's 4×4 `NodeID`, IP address, hostname (`.local`, `*.ts.net`, `*.et.net`), or URL (`https://...`, `http://...`, `tcp://...`, `androfuse://...`). Clicking **Cancel** stops an in-flight manual Wireless debugging probe, and closing the wizard cancels any pending lookup.

### Unified Phone Identity & Route Priority

When the same phone is reachable over multiple paths, AndroFuse merges them into one device entry and prefers **USB**, then local **encrypted Wi-Fi ADB**, and then the authenticated **Companion** route. Plaintext `adb tcpip` (port 5555) is disabled by default to protect local network security.

## 3. Workspace Navigation, Apps, Samsung DeX, Phone Screen & Camera

### Navigation Layouts, Search & Settings

AndroFuse provides three desktop navigation layouts that keep your phone inventory, current target phone, phone capabilities, and active streams organized (switch anytime from the top bar toggle button or **Settings › General › Navigation layout**):

- **Expanded Sidebar (default)**: Places **My phones** (with `online/total` count) and the **Current Target Phone Switcher Card** at the top, followed by subordinated **Current phone** capabilities (**Apps**, **Files**, **Notifications**, **Clipboard**), scrollable **Active streams** (including split-screen group cards with one-click unsplit and independent windows), and a fixed footer with network status, **Settings**, and global search (`Ctrl+K`).
- **Collapsed Icon Rail**: Activates automatically on narrower windows (or when collapsed manually), exposing the current phone avatar switcher and a compact phone switcher chip in the workspace header.
- **Top Bar Mode**: A compact frameless top bar grouping **My phones**, the **Current Phone Switcher** + capability tabs (automatically collapsing labels to icon + tooltip on narrow widths), an **Active streams** tab strip with close/unsplit and overflow controls, `+` quick picker, network status, search, theme toggle, **Settings**, and a single set of window caption buttons. On Windows, main and split panes use 4-DIP corners while the Settings sheet keeps its own rounding, and hovering over Maximize supports Windows Snap Layouts.

Keyboard shortcuts and workspace headers streamline daily navigation:

- **Global Search (`Ctrl+K`)**: Searches across remembered phones, installed apps, open streams, and settings. Navigate results with `↑` and `↓` and press `Enter` to open the highlighted item; the **Apps** page search box filters only the currently selected phone.
- **Settings & Language (`Ctrl+,`)**: Choose **General › Language** to follow the system locale or select **English**, **Simplified Chinese**, **Traditional Chinese**, or **Japanese** (the Android Companion has its own independent language picker under **Security**). On narrow windows, open the Settings section menu to search preferences. Drag the top strip above Settings to move the window; clicking outside the sheet preserves unsaved edits, while **Close settings** or `Esc` returns to your workspace.
- **Phone Context Hero Strip & Offline Continuity**: Every capability page (**Apps**, **Files**, **Notifications**, **Clipboard**) displays a **Phone Context Hero Strip** (brand avatar, online/network status pill, copyable 4×4 `NodeID`, live route/battery/temperature summary, and **Start Samsung DeX**, **Large screen**, **Phone screen**, and **Camera** actions; on Files, Notifications, and Clipboard, **More** beside the phone also starts screen or camera sessions). If the selected phone goes offline, AndroFuse stays on your current page and displays a **Non-Hijacking Offline Phone Banner** with **Reconnect** and quick switch-to-online-phone controls while retaining cached apps and session state.

### Independent App Windows (`Apps`)
- **Browse, search & organize**: **Apps** loads your phone's launchable apps with localized titles and `96x96` icons (click **Reload apps** after installing new apps). Filter by app name or package ID, switch between **Grid view** and **List view**, right-click any app to **Add to favorites**, or choose **Create desktop shortcut** to place a Windows `.lnk` launcher on your Desktop.
- **Window layout & landscape rotation**: By default, apps open in separate chromeless Windows windows (`vd_system_decorations=false`) that integrate with Windows Snap Layouts, `Alt+Tab`, and multi-monitor DPI scaling. Standalone app windows automatically adapt between portrait and landscape when video players or games rotate (eliminating top/bottom letterboxing), and the `⋯` menu includes **Rotate** for apps that letterbox inside portrait mode. You can also dock streams inside the main window, **Split right** / **Split down** beside another stream, or pop a docked pane out without reconnecting (**Settings › Phones and picture › Where things open**).
- **Bounded Back**: App window headers provide a dedicated **Back** button (plus right-click Back) that navigates backward inside the app and stops at the app's main screen instead of exiting to a black virtual display.
- **Per-app audio separation**: On Android 13+, each independent app window captures only that app's sound for your PC while other apps on your phone (such as music players) continue playing through your phone speaker or Bluetooth headphones. On Android 11–12, app-window sound stays on the phone rather than hijacking phone or Bluetooth audio. Phone mirroring and desktop mode (`Samsung DeX` / `Android desktop mode`) forward full device audio.
- **Awake vs. screen-off app windows**:
  - **Without the Companion**: App windows run while your phone is awake and unlocked. Locking the phone or turning off its screen closes the window until you unlock and reconnect.
  - **With the Companion (Android 14+)**: Confirming the 6-digit pairing code on an eligible Android 14+ phone sets up isolated **screen-off access** when device firmware assigns a separate display group (`DisplayGroup > 0`), allowing app windows to run while the phone remains locked with its physical screen dark. You can revoke screen-off access at any time from the phone or desktop device menu.

### Samsung DeX & Android Desktop Mode (`Desktop`)
- **Samsung Native DeX**: On supported Samsung Galaxy phones and foldables running One UI, clicking **Start Samsung DeX** (or **Desktop**) activates genuine Samsung DeX via rootless local loopback (`127.0.0.1:7236`), providing the full DeX taskbar, freeform multi-window workspace, Recents, mouse hover/right-click/scroll wheel, dynamic window resizing, and device audio.
- **Android desktop mode fallback**: On non-Samsung phones (or if you switch **DeX Mode Route** to **Fallback**), AndroFuse launches a clearly labeled **Android desktop mode** virtual display and never misrepresents it as Samsung DeX.
- **USB unplug handoff**: When **Keep going when USB is unplugged** is enabled in **Settings › Phones and picture**, unplugging a USB cable parks an active Native DeX desktop for up to 30 seconds and reattaches it over paired Wi-Fi ADB or Companion **Enhanced mode**.
- **Note on Miracast**: Direct Windows Miracast receiver mode is intentionally disabled across all platforms because third-party Miracast sinks require an undocumented Windows WLAN API that triggers kernel crashes in certain Wi-Fi drivers. Wireless DeX uses encrypted Wi-Fi ADB or Companion Enhanced mode instead.

### Phone Screen Mirroring & Capture (`Mirror`)
- Click **Phone screen** (or **Mirror**) to stream and control your phone's primary screen (`Display 0`). Standalone mirror windows automatically follow portrait/landscape rotation without top/bottom black bars.
- Use the header controls for **Back**, **Home**, **Recents**, **Rotate**, **Phone screen off** (turns off the physical OLED/LCD panel while mirroring continues), **Play sound / Mute**, **Fullscreen (`F11`)**, **Save PNG Screenshot**, or **Record MP4** (saves zero-reencode fragmented `.mp4` video).
- Press `Ctrl+Alt+Esc` at any time to release keyboard and mouse focus from a stream window.

### Phone Camera & Microphone (`Phone Camera`)
- Choose **Phone Camera** from the `+` picker or device actions to stream your phone's rear or front camera and microphone at low latency.
- Camera panes start **muted** to prevent speaker feedback; use **Switch camera** in the header to toggle between front and rear lenses inside the same window, or unmute audio when needed.
- To send your **PC microphone** to the phone, enable **Receive computer microphone** in the Android Companion's **Permissions** tab and toggle **Send this computer's microphone to the phone** in **Settings › Camera and microphone**.

## 4. Companion Sharing & Wi-Fi Security

### Pairing, Navigation & Background Readiness
1. Connect your phone via USB (or join a shared network in **Settings › Network**) and choose **Install and pair AndroFuse Companion**.
2. Open the pairing prompt on your phone and tap the **matching 6-digit code** out of the three shuffled choices shown.
3. On Android, keep **Background standby** enabled (default) and tap **Open battery settings** if reminded to set AndroFuse's battery usage to **Unrestricted** so OEM power savers do not freeze background connections while the screen is off.

Understanding the Companion interface, standby lifecycle, and **Enhanced mode**:

- **Three-tab Companion layout**: A single bottom bar switches between **Home** (connection status, paired computers, and networks), **Permissions** (per-feature sharing toggles), and **Security** (language, standby, notifications, battery settings, app version, TLS certificate fingerprint, and recent activity). Unfolding a foldable phone displays two columns for the active page, and each tab preserves its own scroll position without adding extra Android Back history entries.
- **Standby notification & recovery**: Under **Security › Notifications**, allow AndroFuse notifications and the standby channel to view startup, waiting, or **Computer connected** status in one quiet ongoing notification (a short desktop status check keeps **Computer connected** visible for up to 70 seconds, independent of sharing phone notifications with Windows; dismissing the notification restores the current state while standby is running). After an app update or process restart, a paired phone or a phone with a saved network can resume standby automatically when Android permits; if restricted, open the Companion once to retry. Turning **Background standby** off allows background networking to suspend after the last stream and an idle grace period, and manually stopping the service stays in effect until you tap **Start Companion**.
- **Desktop automatic reconnect cadence**: With automatic reconnect enabled, Windows reacts immediately to local device and network changes, probes idle phones roughly once per minute while a window is visible, and slows fallback probes to roughly once every ten minutes when all windows are minimized, hidden, or locked with no active session (reopening the window or clicking **Reconnect** checks immediately).
- **Enhanced mode & Enhance Wi-Fi security**: Once **Enhanced mode** is attached (via USB or a one-time Wireless debugging bootstrap after a phone reboot), the Companion streams apps, Phone screen, Samsung DeX, and Camera over authenticated TLS 1.3 without requiring Wireless debugging. Enabling **Enhance Wi-Fi security** in **Settings › Security and privacy** automatically turns off Android's **Wireless debugging** toggle once the Companion has verified an independent LAN or cross-network route and wireless work is idle.

### Files, Notifications & Clipboard
Each sharing capability is off by default on the phone until enabled in the Companion's **Permissions** tab:

- **Files** (`Files` in the sidebar):
  - **Companion inbox**: Transfer files (up to **16 MiB per file**, SHA-256 verified) between your PC and the phone's private Companion inbox. Interrupted uploads can be paused and resumed from the last acknowledged byte offset within 5 minutes, and PNG/JPEG inbox images can be previewed before downloading.
  - **Shared folder**: Tap **Share a folder for reading…** in the phone's Companion app to grant temporary read-only access to one folder via Android's system picker without exposing the rest of phone storage.
- **Notifications** (`Notifications` in the sidebar): Grant system notification access on the phone, then click **Sync notifications for this session** on Windows. The phone pushes batched changes over the authenticated connection (older Companions fall back to periodic refresh). You can mark items read locally or send **inline replies**; stopping sync or revoking permission clears notification data from desktop memory immediately.
- **Clipboard** (`Clipboard` in the sidebar): Explicitly fetch the phone's current clipboard text (**Get from phone**—Android 10+ may require the Companion to be in the foreground) or send text to the phone. Up to 10 shared text entries stay in volatile memory only and are never written to disk.

## 5. Cross-Network Connectivity & Android on this PC

### Connecting Across Different Networks (`Settings › Network`)

Both Windows PCs and the Android Companion display their deterministic unified **4×4 `NodeID`** (`xxxx xxxx xxxx xxxx`, with a one-click **Copy** button) and coordinate three complementary wireless channels:

1. **App Network Assistant** (enabled by default): Connects through **EasyTier MyGo** over shared EasyTier or Tailscale networks across both system TUN routes and userspace/Android non-VPN forwarding. In **Settings › Network**, click **Pair and connect** or **Connect** beside a discovered phone. When the Assistant manages a shared EasyTier network, any duplicate built-in network with the same identity pauses automatically; if EasyTier MyGo pauses a network on **Trusted Wi-Fi**, the Companion leaves its matching built-in mesh paused as well so traffic uses the local router directly (direct inbound connections still require a routable local path and firewall rules).
2. **Built-in EasyTier networks**: Click **Add a network**, enter a **Network name**, a strong **Network secret** (12+ characters recommended), and one or more **Servers** (`tcp://host:11010`), then turn on **Join** (leaving a built-in network clears its automatic-join preference). Discovered phones appear beneath each connected network with **Copy ID** and **Pair and connect / Connect** actions. Checking **Join the network** during USB pairing seals the secret in Android Keystore so the phone rejoins in low-power **Save battery** mode. The built-in engine runs strictly in userspace (`no_tun`), installing no Windows virtual network driver and occupying no Android VPN slot.
3. **LAN discovery and direct connections**: Bringing the Companion to the foreground announces its live dynamic TCP port over LAN mDNS (`_mygo._tcp.local.`); backgrounding withdraws that announcement immediately. You can also enter an IP address, hostname, URL, or 4×4 `NodeID` as a connection candidate. Windows always initiates Companion connections and opens no inbound Companion port.

Pairing verification and live address updates:

- **Six-digit verification**: During network pairing, compare the 6-digit code shown on the PC against the three choices on the intended phone and tap the match only on that phone (if none matches, cancel). Once confirmation begins, any failed attempt requires starting a fresh pairing request. Re-pair if a legacy record lacks a pinned certificate fingerprint, and verify the physical device before forgetting an old record if a phone's identity changes.
- **Dynamic ports & live forwards**: After authentication, the phone can update or withdraw its saved endpoint list; if its port changes while offline, bring the Companion to the foreground and click **Reconnect**. Windows can add new IPv4 port forwards to an already-joined built-in network without interrupting streams running on another phone.

### Running Android Apps Without a Phone (`Settings › Android on this PC`)
Open **Settings › Android on this PC** and click **Download** to provision an official headless Android 16 virtual machine (`arm64-v8a` on Windows ARM64, `x86_64` on Windows x64) under `%LOCALAPPDATA%\AndroFuse\vm\`. Click **Start** to boot it silently in the background; it appears in your device list like a connected phone so you can run independent Android app windows and delete the VM cleanly whenever you want to reclaim disk space.

## 6. Tray Quick Panel, Command-Line & Local Assistant

### Windows System Tray
- **Single-click** the AndroFuse tray icon to open the **Quick panel**: switch phones, launch favorite apps, return to open streams, or click **More** for phone features and network settings.
- **Double-click** the tray icon to restore the main window.
- **Right-click** the tray icon for per-phone menus (including phone screenshots and screen sleep), network settings, stopping the local assistant, **Close all** (closes stream windows and releases their activity lease while keeping discovery and joined networks active), or **Quit AndroFuse** (shuts down all sessions, local helpers, and desktop networking).

### Command-Line & Keyboard Shortcut Reference

| Command / Shortcut | Purpose |
|---|---|
| `androfuse.exe --open-app=<32-hex-id>` | Launches the remembered phone and app bound to a desktop shortcut created via **Create desktop shortcut** |
| `ANDROFUSE_PROFILE=<name> androfuse.exe` | Runs an isolated desktop configuration and device list under `%APPDATA%\AndroFuse-<name>` |
| `androfuse-svc.exe version` | Prints the single product version |
| `androfuse-svc.exe check [--json]` | Runs passive host diagnostics (native vs. emulated CPU, Media Foundation H.264/HEVC HW decode, ADB) |
| `androfuse-svc.exe probe [--json]` | Probes connected ADB devices for Android SDK, One UI version, `/dev/uhid`, and `SemWifiDisplayConfig` DeX support |
| `androfuse-svc.exe run [--socket <path>]` | Runs the headless per-user `AF_UNIX` local API server, virtual-display `leases.json` recovery, and VM manager |
| `Ctrl+,` / `Ctrl+K` / `F11` / `Ctrl+Alt+Esc` | Open **Settings** / open global search / toggle stream fullscreen / release stream keyboard & pointer focus |

### Opt-In Local Assistant (`Settings › Security and privacy`)
For local AI agents or automation scripts supporting the Model Context Protocol (MCP), **Let the local assistant control phones** is **off by default**. Turning it on starts a loopback-only (`127.0.0.1`) HTTP server with a temporary 30-minute bearer token:
- Tools ticked under **What it may do without asking** (`see the phones and their state`, `run this computer's checks`, or `open an app`) execute immediately.
- Unticked actions display a 2-minute approval card at the top of the main window requiring **Allow once** or **Deny**, and every request is logged in **Recent actions** (with immediate stop available in Settings or the tray menu).

## 7. Local Data, Credentials, Updates & Uninstallation

### Local Data & Sealed Credentials
- **Windows configuration & credentials (`%APPDATA%\AndroFuse\` or `%APPDATA%\AndroFuse-<profile>\`)**: Stores UI preferences (`gui.json`), remembered phones (`devices.json`, with Companion pairing tokens and built-in EasyTier secrets encrypted via Windows DPAPI for the current Windows user), cached `96x96` app icons (`icon-cache/`), and scrubbed logs (`logs/`).
- **Windows runtime & VM cache (`%LOCALAPPDATA%\AndroFuse\`)**: Stores content-hashed staged `platform-tools` (`platform-tools-staged/`), the crash-recovery virtual-display ledger (`leases.json`), and the optional **Android on this PC** virtual machine (`vm/`).
- **Android Companion storage**: Seals the phone's ECDSA P-256 TLS identity (`identity.sealed`) and joined mesh secrets inside Android Keystore, stores paired computer digests and permission toggles in private app storage (`companion.json`), and isolates transferred inbox files inside the app's private sandbox.
- **Revoking pairings**: Choose **Forget phone** from a phone's `⋯` menu on Windows, or remove a paired computer / rotate pairing keys under **Home** or **Security** in the Android Companion to invalidate tokens immediately.

### Updating AndroFuse
- **Windows desktop**: Standard setup installations check for Ed25519-signed updates (`Settings › About and updates`), stop staged `adb.exe` cleanly before replacing binaries, and relaunch automatically; portable users can extract a newer `-portable.zip` archive over their portable folder after quitting AndroFuse.
- **Android Companion**: AndroFuse can push and install same-signer Companion APK updates over USB/Wi-Fi ADB or wirelessly through an active Enhanced mode daemon (`pm install -r`), or you can install `AndroFuse-<version>-android-arm64.apk` manually. If you previously installed a local debug-signed build, uninstall it once before installing an official release-signed APK.

### Uninstallation
1. If you downloaded **Android on this PC**, open **Settings › Android on this PC** and click **Delete…** (or remove `%LOCALAPPDATA%\AndroFuse\vm\`) after stopping the VM.
2. Quit AndroFuse from the Windows tray menu, then uninstall **AndroFuse** from Windows **Settings › Apps › Installed apps** (or delete your extracted portable directory). Remove `%APPDATA%\AndroFuse\` and `%LOCALAPPDATA%\AndroFuse\` if you also want to erase all remembered phones, cached icons, and logs.
3. On your phone, uninstall **AndroFuse** like any ordinary Android app if installed. Temporary UID 2000 helpers under `/data/local/tmp/` make zero permanent system changes and clear automatically on phone reboot.

## 8. Troubleshooting & Diagnostics

- **Blurry or stuttering stream**: Click the **fps measured** chip in any stream header to inspect negotiated resolution versus your target cap, measured frame rate (which naturally drops to `0 fps` on static screens when the phone sends no new frames), active route, and whether **hardware** or **software** decoding is active. Over relayed mobile-data routes, AndroFuse automatically lowers resolution and frame-rate caps to prevent multi-second queue lag.
- **Phone disconnects when its screen turns off**: Open **AndroFuse Companion** on your phone, verify **Background standby** is enabled, and set Android battery usage for AndroFuse to **Unrestricted**.
- **Enhanced mode inactive after restarting the phone**: Android clears UID 2000 shell daemons on reboot. Connect the phone once via USB (or turn on Wireless debugging briefly on the same Wi-Fi) so AndroFuse re-attaches Enhanced mode automatically.
- **Exporting scrubbed logs**: Open **Settings › Diagnostics** and click **Save logs…** to export recent diagnostic entries and host checks with device serial numbers, non-loopback IP addresses, and secrets redacted.
