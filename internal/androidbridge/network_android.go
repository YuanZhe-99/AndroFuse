//go:build android

package androidbridge

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"sync"
	"time"

	netandroidbridge "github.com/YuanZhe-99/MyGo-Network/androidbridge"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

var (
	netInitMu   sync.Mutex
	netInitDone bool
	netStopFn   func()
	netOwner    *bridgeRegistration
	nodeCBs     []func(nodeid.NodeID)
)

// bridgeRegistration owns dial admission for one installation of the platform hooks.
type bridgeRegistration struct {
	awake chan struct{}
}

// dial passes the remaining budget to Kotlin and drains the reply even if Go stops waiting.
func (owner *bridgeRegistration) dial(ctx context.Context) (net.Conn, error) {
	netInitMu.Lock()
	if netOwner != owner {
		netInitMu.Unlock()
		return nil, bridge.ErrUnavailable
	}
	awake := owner.awake
	netInitMu.Unlock()
	return dialBridgeFD(ctx, awake, func(ms int64) (net.Conn, error) {
		fd := -1
		// NativePlugin.Call discards the reply on context cancellation. Only the
		// bounded drain worker may wait here since a successful reply owns an FD.
		if err := power.Call(context.Background(), "openBridgeFd", map[string]int64{"timeoutMs": ms}, &fd); err != nil {
			return nil, err
		}
		return netandroidbridge.ConnFromFD(fd, "androfuse-mygo-bridge")
	}, func() { _ = callPower("closeBridge", nil) })
}

func resolveAndroidNodeID() (nodeid.NodeID, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var res struct {
		NodeID string `json:"nodeId"`
	}
	if err := power.Call(ctx, "resolveNodeId", nil, &res); err != nil {
		return nodeid.NodeID{}, err
	}
	return nodeid.Parse(res.NodeID)
}

func initMyGoNetworkPlatform(onNodeIDChanged func(nodeid.NodeID)) func() {
	netInitMu.Lock()
	if onNodeIDChanged != nil {
		nodeCBs = append(nodeCBs, onNodeIDChanged)
	}
	if netInitDone {
		stop := netStopFn
		netInitMu.Unlock()
		return stop
	}
	netInitDone = true

	nodeid.RegisterAndroidProvider(resolveAndroidNodeID)

	owner := &bridgeRegistration{awake: make(chan struct{})}
	netOwner = owner
	bridge.RegisterPlatformDialer(owner.dial)

	netaddr.RegisterInterfaceProvider(func() ([]netaddr.InterfaceSnapshot, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var raw string
		if err := power.Call(ctx, "networkSnapshot", nil, &raw); err != nil {
			return nil, err
		}
		var links []netandroidbridge.LinkSnapshot
		if err := json.Unmarshal([]byte(raw), &links); err != nil {
			return nil, err
		}
		return netandroidbridge.ToInterfaceSnapshots(links), nil
	})

	off := power.On("nodeIdConverged", latestEvent(func(data []byte) {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return
		}
		parsed, err := nodeid.Parse(raw)
		if err != nil {
			return
		}
		// Re-registering the Android provider invalidates nodeid's cached LocalNodeID immediately.
		nodeid.RegisterAndroidProvider(resolveAndroidNodeID)
		netInitMu.Lock()
		cbs := slices.Clone(nodeCBs)
		netInitMu.Unlock()
		for _, cb := range cbs {
			cb(parsed)
		}
	}))

	netStopFn = func() {
		netInitMu.Lock()
		if netOwner != owner {
			netInitMu.Unlock()
			return
		}
		active := owner.awake != nil
		if active {
			bridgeClosing.Add(1)
			defer bridgeClosing.Add(-1)
			close(owner.awake)
		}
		netOwner, netStopFn, nodeCBs = nil, nil, nil
		netInitDone = false
		bridge.RegisterPlatformDialer(nil)
		netInitMu.Unlock()
		if off != nil {
			off()
		}
		if active {
			_ = callPower("closeBridge", nil)
		}
	}
	stop := netStopFn
	netInitMu.Unlock()
	_ = callPower("initMyGoNetwork", nil)
	return stop
}

func refreshNodeIDPlatform() {
	go func() {
		id, err := resolveAndroidNodeID()
		if err != nil || id.IsZero() {
			return
		}
		prev, prevErr := nodeid.LocalNodeID()
		if prevErr == nil && prev == id {
			return
		}
		nodeid.RegisterAndroidProvider(resolveAndroidNodeID)
		netInitMu.Lock()
		cbs := slices.Clone(nodeCBs)
		netInitMu.Unlock()
		for _, cb := range cbs {
			cb(id)
		}
	}()
}

// WatchAssistantPackage follows signed package installation events without polling Binder.
func WatchAssistantPackage(fn func(bool)) func() {
	check := func() {
		var installed bool
		if SharedContent("assistantInstalled", nil, &installed) == nil {
			fn(installed)
		}
	}
	changed := latestEvent(func([]byte) { check() })
	off := power.On("assistantPackage", changed)
	check()
	return off
}

func watchForegroundPlatform(fn func(bool)) func() {
	if fn == nil {
		return func() {}
	}
	dispatch := latestEvent(fn)
	off := power.On("foregroundChanged", func(data []byte) {
		var fg bool
		if json.Unmarshal(data, &fg) == nil {
			dispatch(fg)
		}
	})
	// Subscribe before requesting the current state. Kotlin emits it on the
	// same main queue as later Activity callbacks, including a headless start.
	_ = callPower("watchForeground", nil)
	return off
}

func closeBridgePlatform() {
	netInitMu.Lock()
	if netOwner == nil || netOwner.awake == nil {
		netInitMu.Unlock()
		return
	}
	bridgeClosing.Add(1)
	defer bridgeClosing.Add(-1)
	close(netOwner.awake)
	netOwner.awake = nil
	netInitMu.Unlock()
	_ = callPower("closeBridge", nil)
}

func wakeBridgePlatform() {
	netInitMu.Lock()
	if netOwner == nil || netOwner.awake != nil {
		netInitMu.Unlock()
		return
	}
	netOwner.awake = make(chan struct{})
	netInitMu.Unlock()
	_ = callPower("wakeBridge", nil)
}
