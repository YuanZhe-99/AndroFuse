package gui

import (
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
)

// streamProfileForRoute applies launch preferences to the path that passed authentication.
// An assistant advertisement alone proves neither directness nor relay use. Unknown paths
// use the balanced tier, and only a positive RTT on a known direct path earns the fast tier.
func (a *App) streamProfileForRoute(route companionRoute, desktop bool) (bitRate, maxFPS, maxSize int, codecStr string, codecID uint32, relayed bool) {
	sp := a.streamPrefs()
	a.mu.Lock()
	hevcHW := a.diag.SelfCheck.HEVCHWDecoder
	a.mu.Unlock()
	maxFPS, maxSize = int(sp.fps), sp.size
	fast := route.direct && route.latencyMs > 0 && route.latencyMs < 35
	relayed = route.isMesh && route.builtin && !route.direct
	var desktopRate int
	switch {
	case !route.isMesh:
		bitRate, desktopRate = 6_000_000, 8_000_000
	case fast:
		bitRate, desktopRate = 5_000_000, 6_000_000
	default:
		bitRate, desktopRate = 2_000_000, 2_500_000
		capSize := 1080
		if relayed {
			bitRate, desktopRate, capSize = 1_000_000, 1_500_000, 960
		}
		maxFPS = min(maxFPS, 30)
		if !desktop && maxSize == 0 {
			maxSize = capSize
		}
	}
	if desktop {
		bitRate = desktopRate
	}
	codecStr, codecID = "h264", scrcpy.CodecH264
	if sp.codec == scrcpy.CodecH265 || route.isMesh && hevcHW && (relayed || route.latencyMs >= 35) {
		codecStr, codecID = "h265", scrcpy.CodecH265
	}
	return
}

// routeHost compares DNS names without resolving them and normalizes equivalent IP spellings.
func routeHost(endpoint string) string {
	h := mesh.EndpointHost(endpoint)
	if ip := net.ParseIP(h); ip != nil {
		return ip.String()
	}
	return strings.ToLower(h)
}

// builtinOwnsHost checks actual virtual peer addresses across all running instances.
func (a *App) builtinOwnsHost(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range a.netViews {
		if !v.Status.Running {
			continue
		}
		for _, peer := range v.Info.Peers {
			if ip.Equal(net.ParseIP(peer.IPv4)) {
				return true
			}
		}
	}
	return false
}

// preferEnteredRoute promotes only existing candidates, preserving their transport and scope.
func preferEnteredRoute(routes []companionRoute, input string) []companionRoute {
	host, port, ok := mesh.NormalizeDirectTarget(input)
	if !ok || !mesh.LooksLikeDirectTarget(input) {
		return routes
	}
	want := routeHost(host)
	var preferred, rest []companionRoute
	for _, r := range routes {
		if r.port > 0 && (port == 0 || r.port == port) && routeHost(r.addr) == want {
			preferred = append(preferred, r)
		} else {
			rest = append(rest, r)
		}
	}
	return append(preferred, rest...)
}

// firstPerNetwork gives each network one attempt before aliases on earlier networks.
func firstPerNetwork(routes []companionRoute) []companionRoute {
	seen := make(map[string]bool)
	var first, aliases []companionRoute
	for _, r := range routes {
		if seen[r.network] {
			aliases = append(aliases, r)
		} else {
			seen[r.network] = true
			first = append(first, r)
		}
	}
	return append(first, aliases...)
}

// destination excludes volatile measurements from duplicate and retry detection.
func (r companionRoute) destination() companionRoute {
	if _, port, err := net.SplitHostPort(r.addr); err == nil {
		r.addr = net.JoinHostPort(routeHost(r.addr), port)
	}
	r.direct, r.latencyMs = false, 0
	return r
}

// assistantPhoneRoutes resolves each directory record independently so duplicate NodeIDs
// retain all targets. A merged record cannot attribute an address or RTT to one network.
func assistantPhoneRoutes(snap mesh.AssistantSnapshot, b CompanionBinding) []companionRoute {
	live, cached := assistantRouteGroups(snap, b)
	return append(live, cached...)
}

// assistantRouteGroups keeps stale port guesses behind live services on every channel.
func assistantRouteGroups(snap mesh.AssistantSnapshot, b CompanionBinding) ([]companionRoute, []companionRoute) {
	id := normalizePeerNodeID(b.NodeID, b.MeshHost)
	if id == "" || !snap.Enabled || !snap.Available {
		return nil, nil
	}
	var routes, fallback []companionRoute
	peers := bridge.SplitPeerPaths(snap.Peers)
	for i, peer := range peers {
		one := snap
		one.Peers = peers[i : i+1]
		var ports []int
		if kind, _, _, port, ok := mesh.ParseHostnameWithPort(peer.Hostname); ok && kind == mesh.KindPhone && port > 0 {
			ports = append(ports, int(port))
		}
		for _, svc := range peer.Services {
			if svc.Service == mesh.AssistantService && svc.Port != 0 && !strings.EqualFold(svc.Meta["kind"], mesh.KindPC) {
				ports = append(ports, int(svc.Port))
			}
		}
		ap, ok := one.ResolvePhoneByNodeID(id, append(ports, b.Port)...)
		if !ok {
			continue
		}
		latency := float64(ap.RTTMs)
		if ap.NetworkID == "" {
			latency = 0
		}
		for _, target := range ap.Targets {
			_, raw, err := net.SplitHostPort(target)
			port, e := strconv.Atoi(raw)
			if err != nil || e != nil || port <= 0 || port > 65535 {
				continue
			}
			r := companionRoute{addr: target, port: port, network: ap.NetworkID, isMesh: true, viaAssistant: true, latencyMs: latency}
			if port == b.Port && !slices.Contains(ports, port) {
				fallback = append(fallback, r)
			} else {
				routes = append(routes, r)
			}
		}
	}
	return firstPerNetwork(routes), firstPerNetwork(fallback)
}

// builtinPhoneRoutes retains the network owning each forward, even for overlapping subnets.
// A zero advertised port is filled from the binding only after all live ports are tried.
func (a *App) builtinPhoneRoutes(b CompanionBinding) []companionRoute {
	want := b.NodeID
	if want == "" {
		_, want, _, _ = mesh.ParseHostname(b.MeshHost)
	}
	var routes []companionRoute
	a.mu.Lock()
	for network, v := range a.netViews {
		if !v.Status.Running {
			continue
		}
		for _, peer := range v.Info.Peers {
			if peer.IPv4 == "" {
				continue
			}
			kind, id, _, port, ok := mesh.ParseHostnameWithPort(peer.Hostname)
			byID := ok && kind == mesh.KindPhone && want != "" && strings.EqualFold(id, want)
			if !byID && (b.MeshHost == "" || peer.Hostname != b.MeshHost && !mesh.SameDevice(peer.Hostname, b.MeshHost)) {
				continue
			}
			routes = append(routes, companionRoute{network: network, addr: net.JoinHostPort(peer.IPv4, strconv.Itoa(int(port))), port: int(port), builtin: true, isMesh: true, direct: peer.Direct, latencyMs: peer.Latency})
		}
	}
	a.mu.Unlock()
	slices.SortFunc(routes, func(x, y companionRoute) int {
		if x.network != y.network {
			return strings.Compare(x.network, y.network)
		}
		return strings.Compare(x.addr, y.addr)
	})
	return firstPerNetwork(routes)
}

// legacyBuiltinRoutes checks every running instance while a legacy hostname is settling.
// Wait only when there is no other candidate and the peer has no unified discovery ID.
func (a *App) legacyBuiltinRoutes(ctx context.Context, b CompanionBinding, wait bool) []companionRoute {
	a.rt.coreMu.Lock()
	mgr := a.rt.meshMgr
	var ids []string
	for id := range a.rt.meshCfgs {
		ids = append(ids, id)
	}
	a.rt.coreMu.Unlock()
	if mgr == nil || len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	deadline := time.Now().Add(5 * time.Second)
	var routes []companionRoute
	for ctx.Err() == nil {
		for _, id := range ids {
			if ip, ok := mgr.PeerIPv4(id, b.MeshHost); ok {
				routes = append(routes, companionRoute{network: id, addr: net.JoinHostPort(ip, "0"), builtin: true, isMesh: true})
			}
		}
		if len(routes) > 0 || !wait || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(300 * time.Millisecond):
		}
		if paths := a.builtinPhoneRoutes(b); len(paths) > 0 {
			return paths
		}
	}
	return routes
}

// discoveredLANRoutes reads only the current LAN discovery cache, without probing a phone.
func discoveredLANRoutes(snap peerdisc.Snapshot, b CompanionBinding) []companionRoute {
	id, err := nodeid.Parse(normalizePeerNodeID(b.NodeID, b.MeshHost))
	if err != nil {
		return nil
	}
	var routes []companionRoute
	for _, p := range snap.ByNetwork[peerdisc.LANNetworkID] {
		if p.NodeID != id {
			continue
		}
		for _, ep := range p.Endpoints {
			if ep.Channel == peerdisc.ChannelLAN && ep.Host != "" && ep.Port != 0 {
				routes = append(routes, companionRoute{addr: net.JoinHostPort(ep.Host, strconv.Itoa(int(ep.Port))), port: int(ep.Port), directLAN: true})
			}
		}
	}
	return routes
}

// refreshPhoneRoutes performs one bounded lookup after passive candidates fail authentication.
func (a *App) refreshPhoneRoutes(ctx context.Context, b CompanionBinding, previous []companionRoute) []companionRoute {
	id, err := nodeid.Parse(normalizePeerNodeID(b.NodeID, b.MeshHost))
	if err != nil || ctx.Err() != nil {
		return nil
	}
	probe, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	eps, _ := a.resolveNodeIDOnDemand(probe, id)
	seen := make(map[companionRoute]bool)
	for _, r := range previous {
		seen[r.destination()] = true
	}
	var fresh []companionRoute
	builtin := a.builtinPhoneRoutes(b)
	for _, ep := range eps {
		if ep.Port == 0 {
			continue
		}
		for _, r := range appendPairEndpoint(nil, ep.Channel, ep.NetworkID, ep.Host, ep.Addr, int(ep.Port), id.Hex()) {
			if r.directLAN {
				r.network = ""
				r.directLAN = net.ParseIP(mesh.EndpointHost(r.addr)) != nil
			}
			if seen[r.destination()] {
				continue
			}
			seen[r.destination()] = true
			r.latencyMs = float64(ep.RTTMs)
			if r.builtin {
				for _, p := range builtin {
					if p.destination() == r.destination() {
						r = p
						break
					}
				}
			}
			fresh = append(fresh, r)
		}
	}
	return a.preferReadyRoutes(fresh)
}
