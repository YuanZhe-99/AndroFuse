//go:build !android

package androidbridge

import (
	"errors"
)

// Outside Android there are no wake locks, standby services or network callbacks.

// CaptureScreen is unavailable outside Android.
func CaptureScreen() ([]byte, error) { return nil, errors.New("Android screen capture unavailable") }

// SleepScreen is unavailable outside Android.
func SleepScreen() bool { return false }

// ManageWindowAccess is unavailable outside Android.
func ManageWindowAccess(bool) bool { return false }

// SharedContent reports that this process has no Android content provider.
func SharedContent(string, any, any) error { return errors.New("Android sharing unavailable") }

// applyActive preserves the in-memory transfer lease on platforms without Android locks.
func applyActive(generation int64, on bool) (activeReceipt, error) {
	return activeReceipt{Generation: generation, Wake: on, WiFi: on}, nil
}

// SetStandby is a no-op outside Android.
func SetStandby(bool, string, string) error { return nil }

// SetDiscovery does nothing outside Android.
func SetDiscovery(bool) {}

// StandbyRunning reports no Android foreground service on desktop.
func StandbyRunning() bool { return false }

// WatchNotifications has no Android listener outside the Companion.
func WatchNotifications(func()) func() { return func() {} }

// WatchNetwork never fires outside Android.
func WatchNetwork(func(kind string)) (stop func()) { return func() {} }

// WatchWirelessDebugging never fires outside Android.
func WatchWirelessDebugging(func(port int)) (stop func()) { return func() {} }

// WatchWirelessPairing never fires outside Android.
func WatchWirelessPairing(func(port int)) (stop func()) { return func() {} }

// Identity is empty outside Android.
func Identity() (name, model, release string, sdk int) { return "", "", "", 0 }

// DeviceDetails is empty outside Android.
func DeviceDetails() (name, manufacturer, brand, model, release string, sdk int) {
	return "", "", "", "", "", 0
}

// ADBSettings returns no Android debugging settings or Wi-Fi link outside Android.
func ADBSettings() (usbDebug, wirelessDebug bool, wifiIPv4 string) { return false, false, "" }

// Battery is unknown outside Android.
func Battery() (pct int, charging bool, tempC float64, ok bool) { return -1, false, 0, false }

// OpenNotificationSettings is a no-op outside Android.
func OpenNotificationSettings() {}

// BatteryRestricted is false outside Android.
func BatteryRestricted() bool { return false }

// OpenBatterySettings is a no-op outside Android.
func OpenBatterySettings() {}

// GetDaemonStatus returns an empty status outside Android.
func GetDaemonStatus() DaemonStatus { return DaemonStatus{} }

// WatchDaemon never fires outside Android.
func WatchDaemon(func(DaemonStatus)) (stop func()) { return func() {} }

// TestDaemonFD is unavailable outside Android.
func TestDaemonFD() (bool, error) { return false, nil }

// StopDaemon is a no-op outside Android.
func StopDaemon() bool { return false }

// OpenDaemonSession is unavailable outside Android.
func OpenDaemonSession(DaemonSessionConfig) (DaemonSession, error) {
	return DaemonSession{}, errors.New("daemon sessions run on Android only")
}

// CloseDaemonSession is a no-op outside Android.
func CloseDaemonSession(string) bool { return false }

// DropDaemonDeX is a no-op outside Android.
func DropDaemonDeX(string) bool { return false }

// ResizeDaemonDeX is a no-op outside Android.
func ResizeDaemonDeX(string, int, int, int) bool { return false }

// DaemonWirelessDebugOff is unavailable outside Android.
func DaemonWirelessDebugOff() bool { return false }

// DaemonSendFile is unavailable outside Android.
func DaemonSendFile(string, string) (string, error) {
	return "", errors.New("the daemon runs on Android only")
}

// APKHash returns "" outside Android.
func APKHash() string { return "" }

// ListDaemonApps returns an empty JSON array outside Android.
func ListDaemonApps(string) (string, error) { return "[]", nil }

// ShowPairNotification is a no-op outside Android.
func ShowPairNotification(string, string) {}

// CancelPairNotification is a no-op outside Android.
func CancelPairNotification() {}
