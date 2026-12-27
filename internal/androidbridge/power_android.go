//go:build android

package androidbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/egoist/mygo"
)

// power is the Kotlin half in android/Power.kt (mygo-plugin.json id "androfusePower").
var power = mygo.Native("androfusePower")

// CaptureScreen reads one bounded Android PNG from the daemon's pipe and closes the adopted descriptor.
func CaptureScreen() ([]byte, error) {
	fd := -1
	if err := SharedContent("captureScreen", nil, &fd); err != nil || fd < 0 {
		return nil, errors.New("screen capture unavailable")
	}
	f := os.NewFile(uintptr(fd), "screen capture")
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, (16<<20)+1))
}

// SleepScreen asks Android to sleep only on a user's explicit tray action.
func SleepScreen() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	var ok bool
	return power.Call(ctx, "sleepScreen", nil, &ok) == nil && ok
}

// ManageWindowAccess asks the local shell service to apply a confirmation made on this phone.
func ManageWindowAccess(enable bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	var ok bool
	return power.Call(ctx, "windowAccess", map[string]bool{"enable": enable}, &ok) == nil && ok
}

// SharedContent sends a user-requested sharing operation to the Android main thread.
func SharedContent(method string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return power.Call(ctx, method, args, out)
}

func callPower(method string, args any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return power.Call(ctx, method, args, nil)
}

// applyActive reads the actual lock states even when Android denied one of them.
func applyActive(generation int64, on bool) (activeReceipt, error) {
	method := "releaseActive"
	args := map[string]int64{"generation": generation}
	if on {
		method = "acquireActive"
		args["timeoutMs"] = activeHardTimeout.Milliseconds()
	}
	// Missing lock fields must fail confirmation for releases as well as acquisitions.
	receipt := activeReceipt{Wake: !on, WiFi: !on}
	err := SharedContent(method, args, &receipt)
	return receipt, err
}

// SetStandby starts or stops the opt-in foreground standby service (minimum-importance
// notification titled title / text).
func SetStandby(on bool, title, text string) error {
	if !on {
		return callPower("stopStandby", nil)
	}
	return callPower("startStandby", map[string]string{"title": title, "text": text, "channel": L.StandbyChannel()})
}

// WatchNetwork calls fn with "wifi", "cellular", "ethernet", "other" or "none" whenever the
// default network changes (ConnectivityManager.NetworkCallback; no polling).
// Returns: a function that stops delivering events.
func WatchNetwork(fn func(kind string)) (stop func()) {
	dispatch := latestEvent(fn)
	off := power.On("network", func(data []byte) {
		var kind string
		if json.Unmarshal(data, &kind) == nil {
			dispatch(kind)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var kind string
	if err := power.Call(ctx, "watchNetwork", nil, &kind); err == nil && kind != "" {
		fn(kind)
	}
	return func() { off(); _ = callPower("unwatchNetwork", nil) }
}

// WatchWirelessDebugging calls fn with this phone's Wireless debugging port whenever the system
// advertises it (NsdManager discovery of its own _adb-tls-connect._tcp service), and with 0 when
// the advertisement goes away (Wireless debugging off, or Wi-Fi lost).
// Returns: a function that stops delivering events.
func WatchWirelessDebugging(fn func(port int)) (stop func()) {
	dispatch := latestEvent(fn)
	off := power.On("adbPort", func(data []byte) {
		var port int
		if json.Unmarshal(data, &port) == nil {
			dispatch(port)
		}
	})
	return off
}

// WatchWirelessPairing calls fn with this phone's temporary `_adb-tls-pairing._tcp` port while
// Android's Wireless debugging pairing dialog is open, and with 0 when it closes.
// Returns: a function that stops delivering events.
func WatchWirelessPairing(fn func(port int)) (stop func()) {
	off := power.On("adbPairPort", func(data []byte) {
		var port int
		if json.Unmarshal(data, &port) == nil {
			fn(port)
		}
	})
	return off
}

// SetDiscovery permits local ADB discovery only for a listening, authorized host.
func SetDiscovery(on bool) { _ = callPower("wirelessDiscovery", map[string]bool{"enabled": on}) }

// StandbyRunning observes the promoted service and its listener acknowledgement together.
func StandbyRunning() bool {
	var running bool
	return SharedContent("standbyRunning", nil, &running) == nil && running
}

// WatchNotifications subscribes only while a desktop is reading the authenticated stream.
func WatchNotifications(changed func()) func() {
	off := power.On("noticesChanged", func([]byte) { changed() })
	_ = callPower("subscribeNotices", map[string]bool{"enabled": true})
	return func() {
		off()
		_ = callPower("subscribeNotices", map[string]bool{"enabled": false})
	}
}

// Identity is what the phone calls itself: name is the device name its person set in Settings ›
// About phone (Build.MODEL when unset), model the model number, and release and sdk Android's
// version.
func Identity() (name, model, release string, sdk int) {
	name, _, _, model, release, sdk = DeviceDetails()
	return name, model, release, sdk
}

// DeviceDetails returns full hardware/OS naming for the Android device: user-configured name,
// manufacturer, brand, model, Android release string, and SDK level.
func DeviceDetails() (name, manufacturer, brand, model, release string, sdk int) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var r struct {
		Name         string `json:"name"`
		Manufacturer string `json:"manufacturer"`
		Brand        string `json:"brand"`
		Model        string `json:"model"`
		Release      string `json:"release"`
		SDK          int    `json:"sdk"`
	}
	_ = power.Call(ctx, "identity", nil, &r)
	return r.Name, r.Manufacturer, r.Brand, r.Model, r.Release, r.SDK
}

// ADBSettings reads the developer settings and the phone's Wi-Fi link address in a single plugin call.
func ADBSettings() (usbDebug, wirelessDebug bool, wifiIPv4 string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var r struct {
		USBDebug      bool   `json:"usbDebug"`
		WirelessDebug bool   `json:"wirelessDebug"`
		WiFiIPv4      string `json:"wifiIPv4"`
	}
	_ = power.Call(ctx, "adbSettings", nil, &r)
	return r.USBDebug, r.WirelessDebug, r.WiFiIPv4
}

// Battery is the phone's charge in percent (-1 when unknown), whether it charges, and its battery
// temperature in °C (ok false when Android did not report one), from BatteryManager's sticky
// broadcast; apps cannot read /sys/class/power_supply.
func Battery() (pct int, charging bool, tempC float64, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var r struct {
		Pct        int  `json:"pct"`
		Charging   bool `json:"charging"`
		TempTenths int  `json:"tempTenths"`
	}
	r.Pct = -1
	if err := power.Call(ctx, "battery", nil, &r); err != nil {
		return -1, false, 0, false
	}
	return r.Pct, r.Charging, float64(r.TempTenths) / 10, r.TempTenths > -1000
}

// OpenNotificationSettings opens Android's notification settings for AndroFuse.
func OpenNotificationSettings() { _ = callPower("openNotificationSettings", nil) }

// BatteryRestricted reports whether Android may restrict AndroFuse in the background (battery
// optimization on; Samsung's "Optimized" or "Restricted"), so it can be frozen and stop answering.
func BatteryRestricted() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var on bool
	if err := power.Call(ctx, "batteryRestricted", nil, &on); err != nil {
		return false
	}
	return on
}

// OpenBatterySettings asks Android to let AndroFuse run in the background (the system's one-tap
// dialog where offered, otherwise App info, where Battery is set to Unrestricted).
func OpenBatterySettings() { _ = callPower("openBatterySettings", nil) }

// GetDaemonStatus queries the current state of the persistent UID 2000 daemon (`PLAN` §9.2).
func GetDaemonStatus() DaemonStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var st DaemonStatus
	_ = power.Call(ctx, "daemonStatus", nil, &st)
	return st
}

// WatchDaemon calls fn whenever the UID 2000 daemon attaches or detaches, and invokes fn once
// immediately if a daemon is already attached.
func WatchDaemon(fn func(DaemonStatus)) (stop func()) {
	dispatch := latestEvent(fn)
	off := power.On("daemon", func(data []byte) {
		var st DaemonStatus
		if json.Unmarshal(data, &st) == nil {
			dispatch(st)
		}
	})
	if cur := GetDaemonStatus(); cur.Ready {
		fn(cur)
	}
	return off
}

// TestDaemonFD verifies that an `Os.socketpair` FD transferred over Binder is readable and
// writable by the UID 2000 daemon (`TX_ECHO_FD`).
func TestDaemonFD() (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := power.Call(ctx, "daemonTestFD", nil, &res); err != nil {
		return false, err
	}
	return res.OK, nil
}

// StopDaemon asks the attached UID 2000 daemon to shut down cleanly (`TX_STOP`).
func StopDaemon() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ok bool
	_ = power.Call(ctx, "daemonStop", nil, &ok)
	return ok
}

// OpenDaemonSession launches a `scrcpy-server` stream inside the UID 2000 daemon and adopts the
// local ends of its `Os.socketpair` descriptors as connections (`PLAN` §9.2).
// Notes: the descriptors come straight from the plugin in this process, so stream bytes go from
// the daemon to the Companion's TLS connection without another local socket or copy thread.
func OpenDaemonSession(cfg DaemonSessionConfig) (DaemonSession, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	var h daemonSessionHandles
	if err := power.Call(ctx, "daemonOpenSession", cfg, &h); err != nil {
		return DaemonSession{}, err
	}
	if !h.OK {
		msg := h.Error
		if msg == "" {
			msg = "daemon failed to open session"
		}
		return DaemonSession{}, errors.New(msg)
	}
	conns := make([]net.Conn, 3)
	var adoptErr error
	for i, fd := range []int{h.VideoFD, h.CtrlFD, h.AudioFD} {
		if fd <= 2 { // -1: not asked for; 0-2 never come from a detached socketpair
			continue
		}
		f := os.NewFile(uintptr(fd), fmt.Sprintf("androfuse-daemon-%s-%d", h.SessionID, i))
		c, err := net.FileConn(f)
		_ = f.Close()
		if err != nil && adoptErr == nil {
			adoptErr = err
		}
		conns[i] = c
	}
	if adoptErr != nil || conns[0] == nil {
		for _, c := range conns {
			if c != nil {
				_ = c.Close()
			}
		}
		CloseDaemonSession(h.SessionID)
		if adoptErr == nil {
			adoptErr = errors.New("daemon returned no video stream")
		}
		return DaemonSession{}, adoptErr
	}
	return DaemonSession{
		AppReceipt: h.AppReceipt,
		SessionID:  h.SessionID,
		Video:      conns[0],
		Ctrl:       conns[1],
		Audio:      conns[2],
		DisplayID:  h.DisplayID,
		DexResumed: h.DexResumed,
		DexToken:   h.DexToken,
	}, nil
}

// DropDaemonDeX ends the Native DeX desktop the daemon keeps after its stream ended, when token
// names it (the desktop closed that window on purpose).
func DropDaemonDeX(token string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ok bool
	_ = power.Call(ctx, "daemonDropDeX", map[string]string{"token": token}, &ok)
	return ok
}

// ResizeDaemonDeX resizes the active Native DeX loopback identified by token through the UID 2000 daemon.
func ResizeDaemonDeX(token string, width, height, dpi int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ok bool
	_ = power.Call(ctx, "daemonResizeDeX", map[string]any{"token": token, "width": width, "height": height, "dpi": dpi}, &ok)
	return ok
}

// DaemonWirelessDebugOff asks the UID 2000 daemon to turn Wireless debugging off (`INV-07`).
// Returns: whether Android reports it off afterwards.
func DaemonWirelessDebugOff() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var ok bool
	_ = power.Call(ctx, "daemonWirelessDebugOff", nil, &ok)
	return ok
}

// DaemonSendFile streams the file at path to the UID 2000 daemon: kind "scrcpy" or "helper"
// restores that copy (only the pinned original is accepted), "apk" installs a Companion update.
// Returns: the SHA-256 the daemon received.
func DaemonSendFile(kind, path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var res struct {
		OK     bool   `json:"ok"`
		SHA256 string `json:"sha256"`
		Error  string `json:"error"`
	}
	if err := power.Call(ctx, "daemonSendFile", map[string]string{"kind": kind, "path": path}, &res); err != nil {
		return "", err
	}
	if !res.OK {
		if res.Error == "" {
			res.Error = "daemon refused the file"
		}
		return "", errors.New(res.Error)
	}
	return res.SHA256, nil
}

// CloseDaemonSession stops a running daemon scrcpy-server session cleanly (`INV-03`).
func CloseDaemonSession(sessionID string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ok bool
	_ = power.Call(ctx, "daemonCloseSession", map[string]string{"sessionId": sessionID}, &ok)
	return ok
}

// APKHash returns the SHA-256 hex digest of the installed Companion APK binary.
func APKHash() string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var sum string
	_ = power.Call(ctx, "apkHash", nil, &sum)
	return sum
}

// ListDaemonApps queries the JSON array of launchable apps from the attached UID 2000 daemon,
// omitting icons for any comma-separated package names listed in knownCSV.
func ListDaemonApps(knownCSV string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var raw string
	if err := power.Call(ctx, "daemonListApps", map[string]string{"knownIcons": knownCSV}, &raw); err != nil {
		return "", err
	}
	return raw, nil
}

// ShowPairNotification posts a high-importance Android notification alerting the user to confirm
// an incoming pairing request in the Companion UI.
// Side effects: posts notification ID 0x4147 under channel `androfuse_pair` (best-effort).
func ShowPairNotification(title, body string) {
	_ = callPower("showPairNotification", map[string]string{"title": title, "body": body, "channel": L.PairChannel()})
}

// CancelPairNotification dismisses any active pairing confirmation notification.
// Side effects: cancels notification ID 0x4147 on Android.
func CancelPairNotification() {
	_ = callPower("cancelPairNotification", nil)
}
