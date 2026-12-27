package gui

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// netViewVisibleEqual reports whether two polled network snapshots produce the same visible UI
// state, ignoring sub-millisecond latency jitter so idle polls do not trigger unnecessary redraws.
func netViewVisibleEqual(x, y netView) bool {
	if x.Err != y.Err ||
		x.Delegated != y.Delegated ||
		x.MatchedHubNetID != y.MatchedHubNetID ||
		x.Status.Running != y.Status.Running ||
		x.Status.LastError != y.Status.LastError ||
		x.Info.IPv4 != y.Info.IPv4 ||
		x.Info.NAT != y.Info.NAT ||
		len(x.Info.Peers) != len(y.Info.Peers) {
		return false
	}
	for i := range x.Info.Peers {
		a, b := x.Info.Peers[i], y.Info.Peers[i]
		if a.Hostname != b.Hostname || a.IPv4 != b.IPv4 || a.Direct != b.Direct {
			return false
		}
		if (a.Latency > 0) != (b.Latency > 0) || int(math.Round(a.Latency)) != int(math.Round(b.Latency)) {
			return false
		}
	}
	return true
}

// checkOverlayRouteTransitions detects when a remembered phone appears or switches overlay routes
// across EasyTier MyGo or built-in EasyTier networks and triggers an immediate health check.
func (a *App) checkOverlayRouteTransitions(ctx context.Context) {
	a.routeChanges.Lock()
	defer a.routeChanges.Unlock()
	if ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	snapshot := a.peerDiscSnap
	a.mu.Unlock()
	byDevice := overlayRoutes(snapshot)
	now := map[string]bool{}
	routesNow := map[string]string{}
	var nudge []RememberedDevice
	changed := false

	a.rt.coreMu.Lock()
	if a.rt.presentNet == nil {
		a.rt.presentNet = map[string]bool{}
	}
	if a.rt.lastNetRoutes == nil {
		a.rt.lastNetRoutes = map[string]string{}
	}
	prevPresent := a.rt.presentNet
	prevRoutes := a.rt.lastNetRoutes
	a.rt.coreMu.Unlock()

	for _, r := range a.rememberedList() {
		if r.Companion == nil {
			continue
		}
		id := firstDeviceID(*r.Companion, r.NodeID)
		if sig, in := byDevice[id]; in {
			now[r.HardwareHash] = true
			routesNow[r.HardwareHash] = sig
			if !prevPresent[r.HardwareHash] || prevRoutes[r.HardwareHash] != sig {
				changed = true
				nudge = append(nudge, r)
			}
		}
	}

	a.rt.coreMu.Lock()
	a.rt.presentNet = now
	a.rt.lastNetRoutes = routesNow
	a.rt.coreMu.Unlock()

	if changed {
		a.refreshViews()
		for _, r := range nudge {
			if a.desktopHealthWanted(r) {
				a.refreshCompanionHealth(ctx, r)
			}
		}
	}
}

// firstDeviceID extracts a stable device identifier from a current or legacy pairing.
func firstDeviceID(b CompanionBinding, fallback string) string {
	id := strings.TrimSpace(b.NodeID)
	if id == "" {
		id = strings.TrimSpace(fallback)
	}
	if id == "" {
		_, id, _, _ = mesh.ParseHostname(b.MeshHost)
	}
	if parsed, err := nodeid.Parse(id); err == nil {
		return parsed.Hex()
	}
	return strings.ToLower(id)
}

// overlayRoutes compares scoped addresses rather than localized labels, sample order or RTT.
func overlayRoutes(snapshot peerdisc.Snapshot) map[string]string {
	out := make(map[string]string, len(snapshot.Peers))
	for _, p := range snapshot.Peers {
		id := p.NodeID.Hex()
		if id == "" {
			id = p.LegacyID
		}
		if id == "" {
			continue
		}
		var parts []string
		for _, ep := range p.Endpoints {
			if ep.Channel == peerdisc.ChannelLAN {
				continue
			}
			parts = append(parts, fmt.Sprintf("%s|%s|%s|%s|%d|%t", ep.Channel, ep.NetworkID, ep.PublicNetID, ep.Addr, ep.Port, ep.Direct))
		}
		if len(parts) != 0 {
			slices.Sort(parts)
			out[id] = strings.Join(parts, "\n")
		}
	}
	return out
}

// pollNetworkView samples outside the UI lock, then commits only to the same joined instance.
func (a *App) pollNetworkView(ctx context.Context, id string, sample func() netView) bool {
	a.mu.Lock()
	epoch := a.meshEpoch[id]
	eligible := func() bool {
		i := a.netIndexLocked(id)
		return ctx.Err() == nil && i >= 0 && a.prefs.Mesh.Networks[i].Join && a.meshEpoch[id] == epoch &&
			!a.netViews[id].Delegated && !a.desktop.sleeping && !a.quitting && !a.update_.Installing
	}
	ready := eligible()
	a.mu.Unlock()
	if !ready {
		return false
	}
	v := sample()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !eligible() {
		return false
	}
	prev, had := a.netViews[id]
	if !v.Status.Running {
		v.Err = prev.Err
	}
	v.MatchedHubNetID = prev.MatchedHubNetID
	a.netViews[id] = v
	return !had || !netViewVisibleEqual(prev, v)
}

// pollNetworks refreshes proxy-clean local LAN addresses and any running built-in EasyTier
// instances. EasyTier MyGo App Network Assistant state is strictly event-driven over bridge.Manager's
// single OpWatch stream (zero bridge Status/Peers polling).
func (a *App) pollNetworks(ctx context.Context, d desktopDemand) {
	refreshLAN := func() {
		if !a.desktopLANWanted() {
			return
		}
		lanAddrs := a.detectLocalAddresses(ctx)
		lanChanged := false
		a.mu.Lock()
		if !slices.Equal(a.localLANAddrs, lanAddrs) {
			a.localLANAddrs = lanAddrs
			lanChanged = true
		}
		a.mu.Unlock()
		if lanChanged {
			a.refreshViews()
		}
	}
	refreshLAN()

	var builtIn, lan <-chan time.Time
	if d.joined {
		period := 3 * time.Second
		if !d.interactive && !d.sessions {
			period = time.Minute
		}
		tick := time.NewTicker(period)
		defer tick.Stop()
		builtIn = tick.C
	}
	if d.interactive {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		lan = tick.C
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-lan:
			refreshLAN()
		case <-builtIn:
			a.rt.coreMu.Lock()
			mgr := a.rt.meshMgr
			ids := make([]string, 0, len(a.rt.meshCfgs))
			for id := range a.rt.meshCfgs {
				ids = append(ids, id)
			}
			a.rt.coreMu.Unlock()
			if mgr == nil || len(ids) == 0 {
				continue
			}
			visibleChanged := false
			for _, id := range ids {
				release, err := a.lockMeshChange(ctx, id)
				if err != nil {
					return
				}
				a.rt.coreMu.Lock()
				_, running := a.rt.meshCfgs[id]
				current := a.rt.meshMgr == mgr && running
				a.rt.coreMu.Unlock()
				if current && a.pollNetworkView(ctx, id, func() netView {
					status, info := mgr.Snapshot(id)
					return netView{Status: status, Info: info}
				}) {
					visibleChanged = true
				}
				release()
			}
			if visibleChanged {
				a.refreshPeerDiscSnapshot()
				a.checkOverlayRouteTransitions(ctx)
				a.refreshViews()
			}
		}
	}
}
