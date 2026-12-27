package androidbridge

import (
	"sync"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// latestEvent moves native callbacks off MyGo's event loop. A single worker applies
// the newest pending value after a slow transition, without any idle goroutine.
func latestEvent[T any](apply func(T)) func(T) {
	var mu sync.Mutex
	var pending T
	var busy, dirty bool
	return func(value T) {
		mu.Lock()
		defer mu.Unlock()
		pending, dirty = value, true
		if busy {
			return
		}
		busy = true
		go func() {
			mu.Lock()
			defer mu.Unlock()
			for dirty {
				v := pending
				dirty = false
				mu.Unlock()
				apply(v)
				mu.Lock()
			}
			busy = false
		}()
	}
}

// InitMyGoNetwork registers AndroFuse's Android platform providers with MyGo-Network
// (`nodeid.RegisterAndroidProvider`, `bridge.RegisterPlatformDialer`, and
// `netaddr.RegisterInterfaceProvider`) and delivers live runtime NodeID convergence
// updates from MyGoIdentityConsensus without restarting the Companion.
// Side effects: On Android registers global MyGo-Network hooks and subscribes to Kotlin events;
// on desktop platforms it is a safe no-op.
func InitMyGoNetwork(onNodeIDChanged func(nodeid.NodeID)) func() {
	return initMyGoNetworkPlatform(onNodeIDChanged)
}

// RefreshNodeID triggers an asynchronous MyGoIdentityConsensus pass on Android (honoring the
// 10-minute cooldown cache) so any newly installed or updated sibling MyGo app converges.
func RefreshNodeID() {
	refreshNodeIDPlatform()
}

// WatchForeground subscribes fn to Android Activity foreground/background transitions emitted
// by MyGoBridgeClient.attachLifecycle (`foregroundChanged`), driving bridge.Manager.SetForeground
// and LAN advertising lifecycle. On desktop platforms it is a safe no-op.
func WatchForeground(fn func(bool)) (stop func()) {
	return watchForegroundPlatform(fn)
}

// CloseBridge unbinds Android's Easytier-MyGo BridgeService immediately (`MyGoBridgeClient.close`),
// allowing Easytier-MyGo to enter zero-power StateStandby and Android's Cached-App Freezer to
// freeze the backgrounded Companion at 0% CPU. On desktop platforms it is a safe no-op.
func CloseBridge() {
	closeBridgePlatform()
}

// WakeBridge clears idle-suspended state in Android's MyGoBridgeClient (`MyGoBridgeClient.wake`)
// before resuming active bridge sessions. On desktop platforms it is a safe no-op.
func WakeBridge() {
	wakeBridgePlatform()
}
