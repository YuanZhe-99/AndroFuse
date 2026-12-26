package gui

import (
	"slices"
	"strings"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// peerRouteInfo reports whether b is reachable on EasyTier MyGo (EasyTier/Tailscale) or a
// running built-in EasyTier network, along with whether the path is direct and its RTT in ms.
func (a *App) peerRouteInfo(b *CompanionBinding) (direct bool, latencyMs float64, ok bool) {
	if b == nil {
		return false, 0, false
	}
	if ap, found := a.assistantPhoneFor(*b); found {
		return true, float64(ap.RTTMs), true
	}
	if b.NodeID != "" {
		if d, lat, found := a.meshPeerRoute(b.NodeID); found {
			return d, lat, true
		}
	}
	return a.meshPeerRoute(b.MeshHost)
}

// meshPeerRoute reports whether hostname or canonical NodeID is in a running network (including
// EasyTier MyGo peers matched by unified NodeID) along with whether its route is direct and its RTT in ms.
func (a *App) meshPeerRoute(hostname string) (direct bool, latencyMs float64, ok bool) {
	if hostname == "" {
		return false, 0, false
	}
	wantID := ""
	if _, devID, _, parsed := mesh.ParseHostname(hostname); parsed && mesh.IsUnifiedNodeID(devID) {
		wantID = devID
		if ap, found := a.assistantSnapshot().ResolvePhoneByNodeID(devID); found {
			return true, float64(ap.RTTMs), true
		}
	} else if mesh.IsUnifiedNodeID(hostname) {
		wantID = strings.ToLower(strings.TrimSpace(hostname))
		if ap, found := a.assistantSnapshot().ResolvePhoneByNodeID(wantID); found {
			return true, float64(ap.RTTMs), true
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range a.netViews {
		for _, p := range v.Info.Peers {
			if p.Hostname == hostname || mesh.SameDevice(p.Hostname, hostname) {
				return p.Direct, p.Latency, true
			}
			if wantID != "" {
				if kind, pid, _, parsed := mesh.ParseHostname(p.Hostname); parsed && kind == mesh.KindPhone && strings.EqualFold(pid, wantID) {
					return p.Direct, p.Latency, true
				}
			}
		}
	}
	return false, 0, false
}

// meshPeerWithPort finds a phone peer matching targetNodeID or meshHost across running Channel 2
// built-in EasyTier networks, returning its network ID, virtual IPv4, and any dynamic port decoded
// from its "af-<16hex>-<4hexport>" hostname (0 for legacy hostnames).
func (a *App) meshPeerWithPort(targetNodeID, meshHost string) (netID, ip string, port int, ok bool) {
	wantID := strings.ToLower(strings.TrimSpace(targetNodeID))
	if wantID == "" && meshHost != "" {
		if _, id, _, parsed := mesh.ParseHostname(meshHost); parsed {
			wantID = strings.ToLower(id)
		}
	}
	a.mu.Lock()
	views := make(map[string]netView, len(a.netViews))
	for id, v := range a.netViews {
		views[id] = v
	}
	a.mu.Unlock()

	ids := make([]string, 0, len(views))
	for id := range views {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		v := views[id]
		if !v.Status.Running {
			continue
		}
		for _, p := range v.Info.Peers {
			if p.IPv4 == "" {
				continue
			}
			kind, pid, _, pPort, parsed := mesh.ParseHostnameWithPort(p.Hostname)
			matched := false
			if meshHost != "" && (p.Hostname == meshHost || mesh.SameDevice(p.Hostname, meshHost)) {
				matched = true
			} else if wantID != "" && parsed && kind == mesh.KindPhone && strings.EqualFold(pid, wantID) {
				matched = true
			}
			if matched {
				return id, p.IPv4, int(pPort), true
			}
		}
	}
	if meshHost != "" {
		if id, mip, found := a.meshPeerIPv4(meshHost); found {
			return id, mip, 0, true
		}
	}
	return "", "", 0, false
}

// meshPeerIPv4 finds hostname in the running networks.
// Returns: the network ID and the peer's mesh address.
func (a *App) meshPeerIPv4(hostname string) (string, string, bool) {
	if hostname == "" {
		return "", "", false
	}
	a.rt.coreMu.Lock()
	mgr := a.rt.meshMgr
	var ids []string
	for id := range a.rt.meshCfgs {
		ids = append(ids, id)
	}
	a.rt.coreMu.Unlock()
	if mgr == nil {
		return "", "", false
	}
	slices.Sort(ids)
	for _, id := range ids {
		if ip, ok := mgr.PeerIPv4(id, hostname); ok {
			return id, ip, true
		}
	}
	return "", "", false
}
