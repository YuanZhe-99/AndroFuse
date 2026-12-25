//go:build android

package androidbridge

import (
	"context"
	"encoding/json"
	"errors"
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
	nodeCBs     []func(nodeid.NodeID)
)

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

	bridge.RegisterPlatformDialer(func(ctx context.Context) (net.Conn, error) {
		dctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		var fd int
		if err := power.Call(dctx, "openBridgeFd", map[string]int64{"timeoutMs": 3000}, &fd); err != nil {
			return nil, err
		}
		if fd < 0 {
			return nil, errors.New("androidbridge: invalid bridge socketpair FD")
		}
		return netandroidbridge.ConnFromFD(fd, "androfuse-mygo-bridge")
	})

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

	off := power.On("nodeIdConverged", func(data []byte) {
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
	})

	_ = callPower("initMyGoNetwork", nil)
	netStopFn = func() {
		if off != nil {
			off()
		}
		_ = callPower("closeBridge", nil)
	}
	stop := netStopFn
	netInitMu.Unlock()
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

func watchForegroundPlatform(fn func(bool)) func() {
	if fn == nil {
		return func() {}
	}
	_ = callPower("initMyGoNetwork", nil)
	return power.On("foregroundChanged", func(data []byte) {
		var fg bool
		if json.Unmarshal(data, &fg) == nil {
			fn(fg)
		}
	})
}

func closeBridgePlatform() {
	_ = callPower("closeBridge", nil)
}

func wakeBridgePlatform() {
	_ = callPower("wakeBridge", nil)
}
