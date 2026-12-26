package gui

import (
	"context"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// ensurePeerDisc lazily constructs the unified Channel 1 + Channel 2 + Channel 3 (LAN mDNS
// _mygo._tcp.local.) NodeID discovery engine for AndroFuse phones.
func (a *App) ensurePeerDisc() *peerdisc.Engine {
	a.rt.coreMu.Lock()
	if a.rt.peerDisc != nil {
		eng := a.rt.peerDisc
		a.rt.coreMu.Unlock()
		return eng
	}
	client := a.rt.assistantClient
	if client == nil && a.rt.bridgeMgr != nil {
		client = a.rt.bridgeMgr.Client()
	}
	lanCfg := a.rt.lanConfig
	a.rt.coreMu.Unlock()

	eng := peerdisc.New(peerdisc.Config{
		Service:        mesh.AssistantService,
		AppID:          mesh.AssistantAppID,
		ServiceAliases: []string{"af"},
		EnableLAN:      true,
		LANConfig:      lanCfg,
		SelfNodeID: func() nodeid.NodeID {
			id, _ := nodeid.Parse(a.deviceID())
			return id
		},
		BridgeClient: client,
		ParseCustomHostname: func(raw string) (peerdisc.HostIdentity, bool) {
			kind, id, name, port, ok := mesh.ParseHostnameWithPort(raw)
			if !ok {
				return peerdisc.HostIdentity{}, false
			}
			hi := peerdisc.HostIdentity{
				Service:     "af",
				Kind:        kind,
				Port:        port,
				DisplayName: name,
				Raw:         raw,
			}
			if parsed, err := nodeid.Parse(id); err == nil {
				hi.NodeID = parsed
			} else {
				hi.LegacyID = id
			}
			return hi, true
		},
		FilterService: func(reg bridge.ServiceRegistration) bool {
			if !strings.EqualFold(strings.TrimSpace(reg.Service), mesh.AssistantService) {
				return false
			}
			kind := strings.ToLower(strings.TrimSpace(reg.Meta["kind"]))
			return kind == "" || kind == mesh.KindPhone
		},
		FilterLANPeer: func(lp landisc.Peer) bool {
			if !strings.EqualFold(strings.TrimSpace(lp.Service), mesh.AssistantService) {
				return false
			}
			kind := strings.ToLower(strings.TrimSpace(lp.Meta["kind"]))
			return kind == "" || kind == mesh.KindPhone
		},
	})

	a.rt.coreMu.Lock()
	if a.rt.peerDisc != nil {
		existing := a.rt.peerDisc
		a.rt.coreMu.Unlock()
		_ = eng.Close()
		return existing
	}
	a.rt.peerDisc = eng
	a.rt.coreMu.Unlock()
	return eng
}

// buildPeerDiscInput assembles current Channel 1 (EasyTier MyGo) and Channel 2 (built-in EasyTier)
// peer tables for pure in-memory O(N) Snapshot construction or on-demand ResolveNodeID.
func (a *App) buildPeerDiscInput() peerdisc.Input {
	ast := a.assistantSnapshot()
	in := peerdisc.Input{DisableBridge: !a.useAppAssistant()}
	if ast.Enabled && ast.Available {
		st := ast.Status
		in.HubStatus = &st
		in.BridgePeers = slices.Clone(ast.Peers)
	}

	netMeta := make(map[string]MeshNetwork)
	for _, n := range a.networks() {
		netMeta[n.ID] = n
	}

	a.mu.Lock()
	views := make(map[string]netView, len(a.netViews))
	for id, v := range a.netViews {
		views[id] = v
	}
	a.mu.Unlock()

	for netID, v := range views {
		if !v.Status.Running {
			continue
		}
		meta := netMeta[netID]
		netName := meta.shownName()
		if netName == "" {
			netName = netID
		}
		for _, p := range v.Info.Peers {
			kind, devID, parsedName, port, ok := mesh.ParseHostnameWithPort(p.Hostname)
			if !ok || kind != mesh.KindPhone {
				continue
			}
			dispName := a.meshPeerName(p.Hostname)
			if dispName == "" {
				dispName = parsedName
			}
			if dispName == "" {
				dispName = devID
			}
			var ports []uint16
			if port > 0 {
				ports = []uint16{port}
			}
			in.StandalonePeers = append(in.StandalonePeers, peerdisc.StandalonePeer{
				NetworkID:   netID,
				NetworkName: netName,
				Hostname:    p.Hostname,
				DisplayName: dispName,
				Platform:    "android",
				IPv4:        p.IPv4,
				Direct:      p.Direct,
				RTTMs:       int(math.Round(p.Latency)),
				Ports:       ports,
			})
		}
	}
	return in
}

// refreshPeerDiscSnapshot rebuilds the unified passive discovery Snapshot in O(N) memory.
func (a *App) refreshPeerDiscSnapshot() peerdisc.Snapshot {
	a.mu.Lock()
	a.discoverySeq++
	seq := a.discoverySeq
	a.mu.Unlock()
	snap := a.ensurePeerDisc().BuildSnapshot(a.buildPeerDiscInput())
	a.mu.Lock()
	if a.discoverySeq == seq {
		a.peerDiscSnap = snap
	} else {
		snap = a.peerDiscSnap
	}
	a.mu.Unlock()
	return snap
}

// peerDiscSnapshot builds and returns the up-to-date passive Channel 1 + Channel 2 + Channel 3
// (cached LAN mDNS) discovery Snapshot.
func (a *App) peerDiscSnapshot() peerdisc.Snapshot {
	a.mu.Lock()
	snap := a.peerDiscSnap
	a.mu.Unlock()
	if time.Now().Before(snap.ValidUntil) {
		return snap
	}
	return a.refreshPeerDiscSnapshot()
}

// refreshPeerDiscovery executes a strictly on-demand, coalesced non-blocking Channel 3 LAN mDNS
// query (<450ms ephemeral UDP socket) alongside passive Channel 1/2 snapshot rebuild, refreshing
// views only if discovered peers or endpoints changed. Zero background polling timers.
func (a *App) refreshPeerDiscovery() {
	if runtime.GOOS == "android" {
		return
	}
	if !a.rt.lanRefreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.rt.lanRefreshing.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		a.mu.Lock()
		prev := a.peerDiscSnap
		a.discoverySeq++
		seq := a.discoverySeq
		a.mu.Unlock()
		snap := a.ensurePeerDisc().Refresh(ctx, a.buildPeerDiscInput())
		a.mu.Lock()
		stale := seq != a.discoverySeq
		if !stale {
			a.peerDiscSnap = snap
		}
		a.mu.Unlock()
		if stale {
			snap = a.refreshPeerDiscSnapshot()
		}
		if !peerDiscSnapSummaryEqual(prev, snap) {
			a.refreshViews()
			a.refreshTray()
		}
	}()
}

func peerDiscSnapSummaryEqual(x, y peerdisc.Snapshot) bool {
	if len(x.Peers) != len(y.Peers) {
		return false
	}
	for i := range x.Peers {
		px, py := x.Peers[i], y.Peers[i]
		if px.NodeID != py.NodeID || px.LegacyID != py.LegacyID || px.DisplayName != py.DisplayName || len(px.Endpoints) != len(py.Endpoints) || !reflect.DeepEqual(px.Meta, py.Meta) || !reflect.DeepEqual(px.Services, py.Services) {
			return false
		}
		for j := range px.Endpoints {
			left, right := px.Endpoints[j], py.Endpoints[j]
			left.RTTMs, right.RTTMs = 0, 0
			if !reflect.DeepEqual(left, right) {
				return false
			}
		}
	}
	return true
}

// resolveNodeIDOnDemand runs peerdisc.Engine.ResolveNodeID with Refresh: true across Channel 1
// (EasyTier MyGo EasyTier+Tailscale), Channel 2 (built-in EasyTier dynamic-port hostnames), and
// parallel Channel 3 LAN mDNS (_mygo._tcp.local., <450ms) so newly online phones are discovered
// within ~1s when the user enters a 4x4 NodeID.
func (a *App) resolveNodeIDOnDemand(ctx context.Context, target nodeid.NodeID) ([]peerdisc.ResolvedEndpoint, error) {
	var client *bridge.Client
	if a.useAppAssistant() {
		mgr, _ := a.ensureBridgeManager()
		wctx, wcancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		_, _ = mgr.EnsureAwake(wctx)
		wcancel()
		client = mgr.Client()
	}
	eng := a.ensurePeerDisc()
	eps, err := eng.ResolveNodeID(ctx, target, client, a.buildPeerDiscInput())
	if err != nil {
		return nil, err
	}
	a.refreshPeerDiscSnapshot()
	return eps, nil
}

// assistantPhoneFor resolves paired phone b on EasyTier MyGo's EasyTier and Tailscale networks
// by canonical NodeID (falling back to the device ID parsed from b.MeshHost). Uses only the
// advertised live dynamic port and b.Port (never deterministic DevicePorts).
func (a *App) assistantPhoneFor(b CompanionBinding) (mesh.AssistantPhone, bool) {
	nodeID := strings.TrimSpace(b.NodeID)
	if nodeID == "" && b.MeshHost != "" {
		if _, id, _, ok := mesh.ParseHostname(b.MeshHost); ok && mesh.IsUnifiedNodeID(id) {
			nodeID = id
		}
	}
	if nodeID == "" {
		return mesh.AssistantPhone{}, false
	}
	var fallbackPorts []int
	if b.Port > 0 {
		fallbackPorts = append(fallbackPorts, b.Port)
	}
	return a.assistantSnapshot().ResolvePhoneByNodeID(nodeID, fallbackPorts...)
}

// assistantTargetAddr returns a TCP dial address for an EasyTier MyGo overlay target ("host:port").
// When EasyTier MyGo runs in userspace SOCKS5 / non-VPN mode (CallerRouted == false) or target
// is an overlay domain (such as *.mygo.internal or *.ts.net), it maps target onto a reusable
// local 127.0.0.1:<ephemeral> loopback forwarder backed by MyGo-Network/dialer + bridge.OpenSOCKS5.
func (a *App) assistantTargetAddr(target string) (string, error) {
	return a.assistantNetworkTarget("", target)
}

// assistantNetworkTarget keeps an explicit network on the proxy handshake and rejects ambiguity.
func (a *App) assistantNetworkTarget(network, target string) (string, error) {
	a.rt.coreMu.Lock()
	fwd := a.rt.assistantFwd
	a.rt.coreMu.Unlock()
	if fwd == nil {
		return "", bridge.ErrUnavailable
	}
	return fwd.Target(network, target)
}
