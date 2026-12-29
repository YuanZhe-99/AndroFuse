# User Guide

This guide walks through installing AndroFuse on Windows, connecting your Android or Samsung Galaxy phone, running independent app windows, launching Samsung DeX or phone mirroring, sharing files, notifications, and clipboard text through the optional Companion app, connecting across networks, and using command-line tools.

## 1. Installation

Download the package matching your Windows CPU architecture (`arm64` for Windows on ARM, `amd64` for 64-bit Intel/AMD) from [GitHub Releases](https://github.com/YuanZhe-99/AndroFuse/releases):

| Platform | Package | Installation |
|---|---|---|
| **Windows** (`x64`, `ARM64`) | `androfuse-<version>-windows-<arch>-setup.exe` or `androfuse-<version>-windows-<arch>-portable.zip` | Run the setup installer for standard installation and signed in-app updates, or extract the portable `.zip` archive into a folder you control and run `androfuse.exe`. |
| **Android Companion (Optional)** (`ARM64`, Android 8.0+) | `AndroFuse-<version>-android-arm64.apk` | Installed automatically over USB when you choose **Install AndroFuse Companion**, or side-loaded directly on your phone. |

> **Tip**: Always install the native `arm64` build on Windows 11 ARM64 PCs rather than running the `amd64` build under emulation. You can verify native execution under **Settings › Diagnostics**.

Windows packages bundle official Android Platform Tools (`adb`). If `adb` is missing in a custom or portable setup, AndroFuse offers one-click HTTPS download and verification automatically.

## 2. Connecting Your Phone

Base phone mirroring, Samsung Native DeX, camera streaming, and awake/unlocked app windows work over USB or encrypted Wi-Fi ADB without installing any app on your phone. Installing the optional **AndroFuse Companion** adds screen-off app windows (on eligible Android 14+ devices), wireless streaming without leaving Wireless debugging enabled, notifications, clipboard sync, file transfers, and cross-network access.

Click **+** in the sidebar (or **Add a phone** on **My phones**) and choose one of three guided methods:

| Method | Best For | Steps |
|---|---|---|
| **USB cable** | First-time setup and lowest latency | On your phone, open **Settings › About phone**, tap **Build number** 7 times, then enable **USB debugging** in **Settings › Developer options**. Plug in a USB data cable, check **Always allow from this computer**, and tap **Allow**. |
| **Same Wi-Fi** | Cable-free local use without an APK | Connect your phone and PC to the same Wi-Fi network. On your phone, open **Settings › Developer options › Wireless debugging** and tap **Pair device with pairing code**. AndroFuse detects the pairing window automatically—enter the 6-digit code shown on your phone. |
| **Cross-network** | Connecting from another Wi-Fi network, Tailscale, or mobile data | Join the same network via **EasyTier MyGo** App Network Assistant (EasyTier or Tailscale, enabled by default) or add a built-in network in **Settings › Network** on your PC and in **AndroFuse Companion** on your phone, then click **Pair & connect** (or enter the phone's 4×4 `NodeID`) and tap the matching 6-digit code on your phone. |

If mDNS discovery is blocked on a restricted Wi-Fi network, expand **Advanced: Connect by address and port** in the Add a phone dialog to enter your phone's 4×4 `NodeID`, IP address, hostname (`.local`, `*.ts.net`, `*.et.net`), or URL (`https://...`, `http://...`, `tcp://...`, `androfuse://...`). For a manually entered Wireless debugging port, **Cancel** stops the current attempt. Closing the wizard also cancels its pending lookup.

### Unified Phone Identity & Route Priority

When the same phone is reachable over multiple paths, AndroFuse merges them into one device entry and prefers **USB**, then local **encrypted Wi-Fi ADB**, and then the authenticated **Companion** route. Plaintext `adb tcpip` (port 5555) is rejected by default to protect local network security.

## 3. Workspace Navigation, Apps, Samsung DeX, Phone Screen & Camera

Press `Ctrl+,` to open Settings. Choose **General › Language** to follow the system or use English, Simplified Chinese, Traditional Chinese or Japanese. The Android Companion has its own language setting under **Security**. On a narrow window, open the Settings menu to search. Drag the strip above Settings to move the window. Clicking outside keeps your edits. Use **Close settings** or `Esc` to return to your work.

Use `Ctrl+K` to search across phones, apps, open sessions and settings. Move with `↑` and `↓`, then press `Enter` to open the highlighted result. The Apps search field filters just the selected phone. On Files, Notifications and Clipboard, choose **More** beside the phone to start a screen or camera session.

AndroFuse provides three desktop navigation layouts that keep your phone inventory, current target phone, phone capabilities, and active streams clearly organized (switch anytime from the top bar toggle button or **Settings › General › Navigation layout**):

- **Expanded Sidebar (default)**: Places **My phones** (with online/total count) and the **Current Target Phone Switcher Card** at the top, followed by subordinated **Current phone** capabilities (**Apps**, **Files**, **Notifications**, **Clipboard**), scrollable **Active streams** (including split-screen group cards with one-click unsplit and independent windows), and a fixed footer with network status, **Settings**, and global search (`Ctrl+K`).
- **Collapsed Icon Rail**: Automatically activates on narrower windows (or when collapsed manually), exposing the current phone avatar switcher and a compact switcher chip in the workspace header.
- **Top Bar Mode**: A compact 40-DIP frameless top bar grouping **My phones**, the **Current Phone Switcher** + capability tabs (automatically collapsing labels to icon + tooltip on narrower windows), an **Active streams** tab strip with close/unsplit and overflow controls, `+` quick picker, network status, search, theme toggle, **Settings**, and a single set of window caption buttons. On Windows, main and split panes use four-point corners. Settings keeps its own rounding. Hover over Maximize for Snap Layouts where supported.

Every capability page (**Apps**, **Files**, **Notifications**, **Clipboard**) displays a **Phone Context Hero Strip** (phone avatar, online/network status pill, copyable 4×4 `NodeID`, live route/battery/temperature summary, and compact **Start Samsung DeX**, **Large screen**, **Phone screen**, and **Camera** launch buttons) when the selected phone is reachable—including phones reachable over **EasyTier MyGo** (`EasyTier` or `Tailscale`). If the selected phone goes offline, AndroFuse stays on your chosen page and displays a **Non-Hijacking Offline Phone Banner** with **Reconnect** and quick switch-to-online-phone controls while keeping cached apps and session history accessible.

### Independent App Windows (`Apps`)
- **Browse, search & organize**: **Apps** loads your phone's launchable apps with localized titles and icons (click **Reload apps** if you recently installed new apps). Filter by app name or package ID, switch between **Grid view** and **List view**, right-click any app to **Add to favorites**, or choose **Create desktop shortcut** to place a Windows `.lnk` launcher on your Desktop.
- **Window layout & landscape rotation**: By default, apps open in separate chromeless Windows windows (`vd_system_decorations=false`) that integrate with Windows Snap Layouts, `Alt+Tab`, and multi-monitor DPI scaling. Standalone app windows automatically adapt between portrait and landscape when video players or games rotate (eliminating top/bottom letterboxing), and the `⋯` menu also includes **Rotate** to swap portrait/landscape manually when an app keeps a letterboxed layout. You can also dock streams inside the main window, **Split right** / **Split down** beside another stream, or pop a docked pane out without reconnecting (configure defaults in **Settings › Phones and picture › Where things open**).
- **Bounded Back**: App window headers provide a single **Back** button (plus right-click Back) that navigates backward inside the app and stops at the app's main screen instead of exiting to a black virtual display.
- **Per-app audio separation**: On Android 13+, each independent app window captures only that app's sound for your PC while other apps on your phone (such as music players) continue playing through your phone speaker or Bluetooth headphones. On Android 11–12, app-window sound stays on the phone rather than taking over phone or Bluetooth audio. Phone mirroring and desktop mode (`Samsung DeX` / `Android desktop mode`) continue forwarding full device audio.
- **Awake vs. screen-off app windows**:
  - **Without the Companion**: App windows run while your phone is awake and unlocked. Locking the phone or turning off its screen closes the window until you unlock and reconnect.
  - **With the Companion (Android 14+)**: Confirming the 6-digit pairing code on an eligible Android 14+ phone also sets up isolated **screen-off access** when the phone firmware assigns a separate display group, allowing app windows to run while the phone remains locked with its physical screen dark. You can revoke screen-off access at any time from the phone settings or desktop device menu.

### Samsung DeX & Android Desktop Mode (`Desktop`)
- **Samsung Native DeX**: On supported Samsung Galaxy phones and foldables running One UI, clicking **Desktop** activates genuine Samsung DeX via rootless local loopback (`127.0.0.1:7236`), providing the full DeX taskbar, freeform multi-window workspace, Recents, mouse hover/right-click/scroll wheel, dynamic window resizing, and device audio.
- **Android desktop mode fallback**: On non-Samsung phones (or if you switch **DeX Mode Route** to **Fallback**), AndroFuse launches a clearly labeled **Android desktop mode** virtual display and never misrepresents it as Samsung DeX.
- **USB unplug handoff**: When **Keep going when USB is unplugged** is enabled in **Settings › Phones and picture**, unplugging a USB cable parks an active Native DeX desktop for up to 30 seconds and seamlessly reattaches it over paired Wi-Fi ADB or the Companion's Enhanced mode.
- **Note on Miracast**: Direct Windows Miracast receiver mode is intentionally disabled across all platforms because third-party Miracast sinks require an undocumented Windows WLAN API that triggers kernel crashes in certain Wi-Fi drivers. Wireless DeX uses encrypted Wi-Fi ADB or Companion Enhanced mode instead.

### Phone Screen Mirroring & Capture (`Mirror`)
- Click **Mirror** (or **Phone screen**) to stream and control your phone's primary screen (`Display 0`). Standalone mirror windows automatically follow portrait/landscape rotation (such as full-screen video playback) without top/bottom black bars.
- Use the header controls to trigger **Back**, **Home**, **Recents**, **Rotate**, **Phone screen off** (turns off the physical OLED/LCD panel while mirroring continues), **Play sound / Mute**, **Fullscreen (`F11`)**, **Save PNG Screenshot**, or **Record MP4** (saves zero-reencode fragmented `.mp4` video).
- Press `Ctrl+Alt+Esc` at any time to release keyboard and mouse focus from a stream window.

### Phone Camera & Microphone (`Phone Camera`)
- Choose **Phone Camera** from the `+` picker or device actions to stream your phone's rear or front camera and microphone at low latency.
- Camera panes start **muted** to prevent speaker feedback; use **Switch camera** in the header to toggle between front and rear lenses inside the same window, or unmute audio when needed.
- To send your **PC microphone** to the phone, enable **Receive computer microphone** in the Android Companion's **Permissions** tab and toggle **Send this computer's microphone to the phone** in **Settings › Camera and microphone**.

## 4. Companion Sharing & Wi-Fi Security

### Pairing & Background Readiness
1. Connect your phone via USB (or join a shared network in **Settings › Network**) and choose **Install and pair AndroFuse Companion**.
2. Open the pairing prompt on your phone and tap the **matching 6-digit code** out of the three choices shown.
3. On Android, keep **Background standby** enabled (default) and tap **Open battery settings** if reminded to set AndroFuse's battery usage to **Unrestricted**—otherwise OEM power savers may freeze background connections while the phone screen is off. With standby off, background networking through the Assistant and built-in network can suspend after the last stream and an idle grace period. Stop the service on the phone to shut down the Companion listener.

The bottom bar switches between three main pages. **Home** shows connections, paired computers and networks. **Permissions** controls what computers can use. **Security** holds language, standby, notification and battery settings, app information, the certificate fingerprint and recent activity. Unfolding the phone shows two columns of the selected page. Switching pages preserves each page's scroll position.

To see the connection in the notification shade, go to **Security › Notifications** and allow AndroFuse notifications and the standby channel. With **Background standby** on, one quiet notification shows startup, waiting or **Computer connected**. After a short status check, the connected message can remain for up to 70 seconds. Clearing the notification restores the current status while standby is running. This works independently of sharing phone notifications with Windows.

After an update or process restart, Android may let a paired phone or a phone with a saved network resume standby automatically. If Android restricts the start, open the Companion to retry. A manual stop stays in effect until you tap **Start Companion**.

With automatic reconnect enabled, Windows responds to network and device changes. An idle visible window checks about once a minute. When all windows are minimized, hidden or locked and no session needs the phone, the fallback interval is about ten minutes. Reopen the window or choose **Reconnect** for an immediate check. Streaming keeps its normal latency and quality settings.

Once **Enhanced mode** is active (attached via USB or a one-time Wireless debugging bootstrap after a phone reboot), the Companion streams apps, Phone screen, Samsung DeX, and Camera over authenticated TLS 1.3 without needing Wireless debugging. If you turn on **Enhance Wi-Fi security** in **Settings › Security and privacy**, AndroFuse automatically turns off Android's **Wireless debugging** toggle once the Companion has verified an independent LAN or cross-network connection and wireless sessions are idle.

### Files, Notifications & Clipboard
Each sharing feature is off by default on the phone until enabled in the Companion's **Permissions** tab:

- **Files** (`Files` in the sidebar):
  - **Companion inbox**: Send files (up to **16 MiB per file**) between your PC and the phone's private Companion inbox. Interrupted uploads can be paused and resumed from the last acknowledged byte offset within 5 minutes, and PNG/JPEG images in the inbox can be previewed before downloading.
  - **Shared folder**: Tap **Share a folder for reading…** in the phone's Companion app to grant temporary read-only access to one folder via Android's system picker without exposing the rest of phone storage.
- **Notifications**. Grant notification access on the phone, then choose **Sync notifications for this session** in the sidebar's Notifications page. The phone sends changes in batches. Older versions refresh the list periodically. You can mark items read locally or send **inline replies**. Stopping sync or receiving a permission revocation clears notification data from desktop memory.
- **Clipboard** (`Clipboard` in the sidebar): Explicitly fetch the phone's current clipboard text (**Get from phone**—Android 10+ may require the Companion to be in the foreground) or push text to the phone. Up to 10 shared text entries are kept in volatile memory only and never written to disk.

## 5. Cross-Network Connectivity & Android on this PC

### Connecting Across Different Networks (`Settings › Network`)

If EasyTier MyGo pauses the matching network on Trusted Wi-Fi, the Companion leaves that mesh paused too. Use the router's existing routes. Incoming connections still need a route back to the phone and suitable firewall rules.
Both Windows PCs and the Android Companion display their deterministic unified **4×4 `NodeID`** (`xxxx xxxx xxxx xxxx`, with a one-click **Copy** button) and support three complementary wireless networking channels:

1. **App Network Assistant** (enabled by default). In **Settings › Network**, choose **Pair & connect** or **Connect** beside a phone on a shared EasyTier or Tailscale network. The Assistant supports system routes and userspace forwarding. A managed network can be available while its duplicate built-in instance is paused. Leaving the built-in network clears its automatic join preference.
2. **Built-in EasyTier networks**: Click **Add a network**, enter a **Network name**, a strong **Network secret** (12+ characters recommended), and one or more **Servers** (`tcp://host:11010`), then turn on **Join**. Discovered phones appear directly beneath each connected built-in network with **Copy ID** and **Pair & connect / Connect** actions. When pairing over USB, check **Join the network** so the phone seals the secret in Android Keystore and rejoins in low-power **Save battery** mode (or enter it in the Companion's **Security** tab). The built-in engine runs strictly in userspace (`no_tun`), installing no virtual network driver on Windows and never occupying Android's VPN slot.
3. **LAN discovery and direct connections**. Open the Companion in the foreground to announce its current port over mDNS. Backgrounding it withdraws that announcement. You can also enter an IP address, hostname, URL or 4×4 `NodeID`. A listed address is a connection candidate. Windows initiates the connection and offers no inbound Companion port.

For network pairing, compare the six digits on the PC with the choices on the intended phone. Choose the match only on that phone. If none matches, cancel. Once confirmation starts, a failed request needs a new pairing attempt. If the saved certificate fingerprint is missing, pair again. If the phone identity has changed, verify the device before forgetting the old pairing.

The phone can replace or withdraw saved addresses after authentication. When its port changes, reopen the Companion and reconnect. Windows can add a new IPv4 forward to an already joined network while another phone is streaming. If the core cannot confirm the new forward, choose another available route.

### Running Android Apps Without a Phone (`Settings › Android on this PC`)
Open **Settings › Android on this PC** and click **Download** to provision an official headless Android 16 virtual machine (`arm64-v8a` on Windows ARM64, `x86_64` on Windows x64) under `%LOCALAPPDATA%\AndroFuse\vm\`. Click **Start** to boot it silently in the background; it appears in your sidebar like a connected phone so you can launch independent Android app windows and delete the VM cleanly whenever you want to reclaim disk space.

## 6. Tray Quick Panel, Command-Line & Local Assistant

### Windows System Tray
- **Single-click** the AndroFuse tray icon to open the **Quick panel**. Switch phones, launch a favorite or return to a running session. **More** opens the list of phone features and network settings. For screenshots and screen power, right-click the tray icon and open the phone’s menu.
- **Double-click** the tray icon to restore the main window.
- **Right-click** the tray icon for per-phone menus, network settings, stopping the local assistant, or quitting AndroFuse. **Close all** closes session windows and releases their activity lease. Joined networks and discovery remain available. **Quit AndroFuse** also shuts down desktop networking.

### Command-Line Reference

| Command | Purpose |
|---|---|
| `androfuse.exe --open-app=<32-hex-id>` | Launches the app bound to a desktop shortcut created via **Create desktop shortcut** |
| `ANDROFUSE_PROFILE=<name> androfuse.exe` | Runs an isolated desktop configuration and device list under `%APPDATA%\AndroFuse-<name>` |
| `androfuse-svc.exe version` | Prints the single product version |
| `androfuse-svc.exe check [--json]` | Runs passive host diagnostics (native vs. emulated CPU, Media Foundation H.264/HEVC HW decode, ADB) |
| `androfuse-svc.exe probe [--json]` | Probes connected ADB devices for Android SDK, One UI version, `/dev/uhid`, and `SemWifiDisplayConfig` DeX support |
| `androfuse-svc.exe run [--socket <path>]` | Runs the headless per-user `AF_UNIX` local API server, virtual-display `leases.json` recovery, and VM manager |

### Opt-In Local Assistant (`Settings › Security and privacy`)
For local AI agents or automation tools supporting the Model Context Protocol (MCP), **Let the local assistant control phones** is **off by default**. Turning it on starts a loopback-only (`127.0.0.1`) HTTP server with a temporary 30-minute bearer token:
- Tools ticked under **What it may do without asking** (`see the phones and their state`, `run this computer's checks`, or `open an app`) run immediately.
- Unticked actions display an approval card at the top of the main window requiring **Allow once** or **Deny**, and every request is recorded in **Recent actions** (or stopped immediately from Settings or the tray menu).

## 7. Troubleshooting & Diagnostics

- **Blurry or stuttering stream**: Click the **fps measured** chip in any stream header to inspect negotiated resolution versus your target limit, measured frame rate (which drops to `0 fps` on static screens when the phone sends no new frames), connection route, and whether **hardware** or **software** decoding is active. Over relayed mobile-data routes, AndroFuse automatically lowers resolution and frame rate to prevent multi-second queue lag.
- **Phone disconnects when its screen turns off**: Open **AndroFuse Companion** on your phone, verify **Background standby** is on, and set Android battery usage for AndroFuse to **Unrestricted**.
- **Enhanced mode inactive after restarting the phone**: Android clears UID 2000 shell daemons on reboot. Connect the phone once via USB (or turn on Wireless debugging briefly while on the same Wi-Fi) so AndroFuse re-activates Enhanced mode automatically.
- **Exporting scrubbed logs**: Open **Settings › Diagnostics** and click **Save logs…** to export recent diagnostic entries and host checks with serial numbers, IP addresses, and secrets redacted.
