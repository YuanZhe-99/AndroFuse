package mesh

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

const (
	// AssistantAppID identifies AndroFuse when registering services and leases with EasyTier MyGo.
	AssistantAppID = "com.yuanzhe.androfuse"
	// AssistantAppName is the human-readable application name reported to EasyTier MyGo.
	AssistantAppName = "AndroFuse"
	// AssistantService is the shared overlay service key advertised by AndroFuse PCs and phones.
	AssistantService = "androfuse"
	// LeaseReasonSession is acquired on the hub while an active desktop/Companion stream runs.
	LeaseReasonSession = "androfuse-session"
	// LeaseReasonStandby is acquired on Android Companion while background wake listening is on.
	LeaseReasonStandby = "androfuse-standby"
)

// AssistantPhone summarizes one Android Companion phone discovered via EasyTier MyGo across
// its connected EasyTier and Tailscale networks.
type AssistantPhone struct {
	NodeID       string   // canonical 16-hex NodeID
	Name         string   // peer display name or service metadata name
	NetworkID    string   // primary hub network ID
	NetworkName  string   // human-readable hub network name
	NetworkKind  string   // "easytier" or "tailscale"
	Port         int      // advertised Companion TLS port (0 if unknown)
	Targets      []string // candidate overlay host:port targets in preference order
	IPv4s        []string // proxy-clean overlay IPv4 addresses
	ScopedDomain string
	RTTMs        int
}

// AssistantSnapshot is an immutable snapshot of EasyTier MyGo App Network Assistant state,
// shared EasyTier/Tailscale networks, overlay peers, and duplicate-network arbitration.
type AssistantSnapshot struct {
	Enabled        bool
	Available      bool
	Status         bridge.Status
	Peers          []bridge.PeerRecord
	SharedNetworks []bridge.NetworkStatus
	Delegated      map[string]arbitrator.Evaluation
	UserspaceMode  bool
	AndroidNonVPN  bool
}

// UsesUserspaceDataplane reports whether st requires SOCKS5 / bridge loopback forwarding rather
// than direct kernel TUN routing (desktop No-privileges, Android non-VPN Clash coexistence, or
// Android per-app VPN exclusion where CallerRouted is false).
func UsesUserspaceDataplane(st bridge.Status) bool {
	switch st.Dataplane {
	case bridge.DataplaneUserspaceSOCKS5, bridge.DataplaneAndroidUserspace:
		return true
	case bridge.DataplaneAndroidVPN:
		return !st.CallerRouted
	default:
		return false
	}
}

// Assistant coordinates communication with EasyTier MyGo's App Network Assistant (`mygo-netbridge/v1`)
// and runs duplicate-network arbitration (`MyGo-Network/arbitrator`) against AndroFuse's embedded
// `no_tun` EasyTier networks.
type Assistant struct {
	client *bridge.Client
	arb    *arbitrator.Arbitrator

	mu   sync.RWMutex
	snap AssistantSnapshot
}

// NewAssistant constructs an Assistant backed by client (defaulting to bridge.NewDefaultClient())
// and an Arbitrator configured with opts (defaulting to 3s disconnect debounce).
func NewAssistant(client *bridge.Client, opts arbitrator.Options) *Assistant {
	if client == nil {
		client = bridge.NewDefaultClient()
	}
	return &Assistant{
		client: client,
		arb:    arbitrator.New(opts),
		snap:   AssistantSnapshot{Delegated: map[string]arbitrator.Evaluation{}},
	}
}

// Client returns the underlying mygo-netbridge/v1 bridge client.
func (a *Assistant) Client() *bridge.Client {
	return a.client
}

// Snapshot returns the most recently probed AssistantSnapshot.
func (a *Assistant) Snapshot() AssistantSnapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	cp := a.snap
	cp.Peers = slices.Clone(a.snap.Peers)
	cp.SharedNetworks = slices.Clone(a.snap.SharedNetworks)
	if a.snap.Delegated != nil {
		cp.Delegated = make(map[string]arbitrator.Evaluation, len(a.snap.Delegated))
		for k, v := range a.snap.Delegated {
			cp.Delegated[k] = v
		}
	}
	return cp
}

// Probe queries EasyTier MyGo status and overlay peers (when enabled) and evaluates duplicate-
// network arbitration for configs.
// Inputs: ctx bounds the hub IPC call; enabled mirrors UseAppAssistant; configs lists active
// built-in EasyTier networks whose secrets are hashed locally into non-reversible PublicNetIDs.
// Returns: the updated AssistantSnapshot and whether any network currently has a 3s disconnect
// debounce pending.
func (a *Assistant) Probe(ctx context.Context, enabled bool, configs []arbitrator.NetworkConfig) (AssistantSnapshot, bool) {
	if !enabled {
		a.arb.Reset()
		snap := AssistantSnapshot{
			Enabled:   false,
			Delegated: map[string]arbitrator.Evaluation{},
		}
		for _, cfg := range configs {
			snap.Delegated[cfg.ID] = arbitrator.Evaluation{
				NetworkID:   cfg.ID,
				PublicNetID: cfg.PublicNetID,
				Decision:    arbitrator.RunStandalone,
			}
		}
		a.mu.Lock()
		a.snap = snap
		a.mu.Unlock()
		return a.Snapshot(), false
	}

	pctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()

	var hubStatus *bridge.Status
	var peers []bridge.PeerRecord
	var shared []bridge.NetworkStatus
	avail := false

	if st, err := a.client.Status(pctx); err == nil {
		avail = true
		cp := st
		hubStatus = &cp
		for _, n := range st.Networks {
			if n.Connected {
				shared = append(shared, n)
			}
		}
		if ps, pErr := a.client.Peers(pctx); pErr == nil {
			peers = ps
		}
	}

	evals := a.arb.Evaluate(configs, hubStatus)
	delegated := make(map[string]arbitrator.Evaluation, len(evals))
	debouncePending := false
	for _, ev := range evals {
		delegated[ev.NetworkID] = ev
		if ev.DebouncePending {
			debouncePending = true
		}
	}

	snap := AssistantSnapshot{
		Enabled:        true,
		Available:      avail,
		Peers:          peers,
		SharedNetworks: shared,
		Delegated:      delegated,
	}
	if hubStatus != nil {
		snap.Status = *hubStatus
		snap.UserspaceMode = UsesUserspaceDataplane(*hubStatus)
		snap.AndroidNonVPN = hubStatus.Dataplane == bridge.DataplaneAndroidUserspace
	}

	a.mu.Lock()
	a.snap = snap
	a.mu.Unlock()
	return a.Snapshot(), debouncePending
}

// RegisterService advertises this AndroFuse node ("pc" or "phone") on EasyTier MyGo's service
// registry so verified peers on shared EasyTier and Tailscale networks discover it and Android
// non-VPN userspace mode forwards inbound virtual streams to its Companion port.
func (a *Assistant) RegisterService(ctx context.Context, port uint16, kind, nodeIDHex, displayName string) (*bridge.Session, error) {
	meta := map[string]string{
		"kind": kind,
	}
	if id := normalizeDeviceID(nodeIDHex); id != "" {
		meta["node_id"] = id
	}
	if clean := sanitizeMetaName(displayName); clean != "" {
		meta["name"] = clean
	}
	return a.client.RegisterServiceSession(ctx, bridge.ServiceRegistration{
		AppID:   AssistantAppID,
		AppName: AssistantAppName,
		Service: AssistantService,
		Port:    port,
		Protos:  []string{"tcp"},
		Meta:    meta,
	})
}

// AcquireLease acquires a hub standby keep-awake lease (LeaseReasonSession or LeaseReasonStandby).
func (a *Assistant) AcquireLease(ctx context.Context, reason string) (*bridge.Session, error) {
	return a.client.AcquireLease(ctx, bridge.LeaseRequest{
		AppID:   AssistantAppID,
		AppName: AssistantAppName,
		Reason:  reason,
	})
}

// AssistantSnapshotFromManager converts a bridge.ManagerSnapshot and its latest duplicate-
// network arbitration evaluations into an immutable AssistantSnapshot for UI and routing.
func AssistantSnapshotFromManager(ms bridge.ManagerSnapshot, delegated map[string]arbitrator.Evaluation) AssistantSnapshot {
	out := AssistantSnapshot{
		Enabled:   ms.Enabled,
		Available: ms.Enabled && ms.Connected && ms.Status != nil,
		Peers:     slices.Clone(ms.Peers),
		Delegated: make(map[string]arbitrator.Evaluation, len(delegated)),
	}
	for k, v := range delegated {
		out.Delegated[k] = v
	}
	if ms.Status != nil {
		out.Status = *ms.Status
		out.UserspaceMode = UsesUserspaceDataplane(*ms.Status)
		out.AndroidNonVPN = ms.Status.Dataplane == bridge.DataplaneAndroidUserspace
		for _, n := range ms.Status.Networks {
			if n.Connected {
				out.SharedNetworks = append(out.SharedNetworks, n)
			}
		}
	}
	return out
}

// selectPhoneService scans all peer.Services for AssistantService, preferring meta["kind"]=="phone",
// then empty kind, and (when allowStalePC is true, e.g. for an already-paired RememberedDevice
// verified by pinned TLS certificate or a peer whose Platform is explicitly "android") falling back
// to any AssistantService entry so stale/legacy "pc" metadata never hides a real phone.
func selectPhoneService(peer bridge.PeerRecord, allowStalePC bool) (*bridge.ServiceRegistration, bool) {
	var phoneSvc, untypedSvc, stalePCSvc *bridge.ServiceRegistration
	sawPC := false
	for i := range peer.Services {
		svc := &peer.Services[i]
		if svc.Service != AssistantService {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(svc.Meta["kind"]))
		switch kind {
		case KindPhone:
			if phoneSvc == nil {
				phoneSvc = svc
			}
		case KindPC:
			sawPC = true
			if stalePCSvc == nil {
				stalePCSvc = svc
			}
		default:
			if untypedSvc == nil {
				untypedSvc = svc
			}
		}
	}
	if phoneSvc != nil {
		return phoneSvc, false
	}
	isAndroid := strings.EqualFold(strings.TrimSpace(peer.Platform), "android")
	if untypedSvc != nil && (!sawPC || isAndroid || allowStalePC) {
		return untypedSvc, false
	}
	if stalePCSvc != nil && (allowStalePC || isAndroid) {
		return stalePCSvc, true
	}
	return nil, sawPC
}

// Phones returns separate candidates for each path so fingerprint probes retain ownership.
func (snap AssistantSnapshot) Phones(selfNodeID string) []AssistantPhone {
	if !snap.Enabled || !snap.Available {
		return nil
	}
	selfID := normalizeDeviceID(selfNodeID)
	netByID := make(map[string]bridge.NetworkStatus, len(snap.Status.Networks))
	for _, n := range snap.Status.Networks {
		netByID[n.ID] = n
	}

	var out []AssistantPhone
	for _, peer := range bridge.SplitPeerPaths(snap.Peers) {
		id := peer.NodeID.Hex()
		afSvc, stalePC := selectPhoneService(peer, false)
		hostKind, hostID, _, hostPort, hasHost := ParseHostnameWithPort(peer.Hostname)
		if id == "" && afSvc != nil {
			id = normalizeDeviceID(afSvc.Meta["node_id"])
		}
		if id == "" && hasHost {
			id = hostID
		}
		if id == "" || (selfID != "" && id == selfID) {
			continue
		}
		if afSvc == nil && (!hasHost || hostKind != KindPhone || hostPort == 0) {
			continue
		}

		var fallbackPorts []int
		if hostKind == KindPhone && hostPort > 0 {
			fallbackPorts = append(fallbackPorts, int(hostPort))
		}
		ap := buildAssistantPhone(id, peer, afSvc, stalePC, netByID, fallbackPorts...)
		if len(ap.IPv4s) > 0 || ap.ScopedDomain != "" || len(ap.Targets) > 0 {
			out = append(out, ap)
		}
	}
	return out
}

// ResolvePhoneByNodeID looks up a paired Android Companion by its canonical 16-hex NodeID across
// all connected EasyTier and Tailscale networks in snap. For an already-paired RememberedDevice
// (matched by NodeID and verified via pinned TLS certificate), it scans all peer.Services
// preferring meta["kind"]=="phone" and NEVER discards the peer's overlay route even if legacy or
// stale metadata carried kind=="pc".
func (snap AssistantSnapshot) ResolvePhoneByNodeID(targetNodeID string, fallbackPorts ...int) (AssistantPhone, bool) {
	if !snap.Enabled || !snap.Available {
		return AssistantPhone{}, false
	}
	want := normalizeDeviceID(targetNodeID)
	if want == "" {
		return AssistantPhone{}, false
	}
	netByID := make(map[string]bridge.NetworkStatus, len(snap.Status.Networks))
	for _, n := range snap.Status.Networks {
		netByID[n.ID] = n
	}

	for _, peer := range bridge.SplitPeerPaths(snap.Peers) {
		id := peer.NodeID.Hex()
		afSvc, stalePC := selectPhoneService(peer, true)
		hostKind, hostID, _, hostPort, hasHost := ParseHostnameWithPort(peer.Hostname)
		if id == "" && afSvc != nil {
			id = normalizeDeviceID(afSvc.Meta["node_id"])
		}
		if id == "" && hasHost {
			id = hostID
		}
		if id != want {
			continue
		}
		ports := make([]int, 0, len(fallbackPorts)+1)
		if hostKind == KindPhone && hostPort > 0 {
			ports = append(ports, int(hostPort))
		}
		for _, p := range fallbackPorts {
			if p > 0 && !slices.Contains(ports, p) {
				ports = append(ports, p)
			}
		}
		ap := buildAssistantPhone(id, peer, afSvc, stalePC, netByID, ports...)
		if len(ap.Targets) > 0 || len(ap.IPv4s) > 0 || ap.ScopedDomain != "" {
			return ap, true
		}
	}
	return AssistantPhone{}, false
}

// peerHasHost compares a normalized host with the addresses of one split path.
func peerHasHost(p bridge.PeerRecord, host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return host != "" && strings.EqualFold(host, strings.TrimSuffix(strings.TrimSpace(p.ScopedDomain), "."))
	}
	equal := func(raw string) bool { return ip.Equal(net.ParseIP(strings.TrimSpace(raw))) }
	return slices.ContainsFunc(p.IPv4s, equal) || slices.ContainsFunc(p.IPv6s, equal)
}

// EndpointNetwork returns a unique live owner, leaving manual and ambiguous targets unselected.
func (snap AssistantSnapshot) EndpointNetwork(endpoint string) string {
	snap.Peers = bridge.SplitPeerPaths(snap.Peers)
	return snap.endpointNetworkFromPaths(endpoint)
}

// endpointNetworkFromPaths examines records already separated by SplitPeerPaths.
func (snap AssistantSnapshot) endpointNetworkFromPaths(endpoint string) string {
	host := EndpointHost(endpoint)
	owner := ""
	for _, p := range snap.Peers {
		if !peerHasHost(p, host) {
			continue
		}
		if len(p.NetworkIDs) != 1 || p.NetworkIDs[0] == "" {
			return ""
		}
		id := p.NetworkIDs[0]
		if !slices.ContainsFunc(snap.Status.Networks, func(n bridge.NetworkStatus) bool { return n.Connected && n.ID == id }) {
			continue
		}
		if owner != "" && owner != id {
			return ""
		}
		owner = id
	}
	return owner
}

// HasPeerIP reports whether addr's IP belongs to a live peer reported by EasyTier MyGo (across
// Tailscale or EasyTier), rejecting proxy Fake-IPs, sentinels, and unspecified addresses.
func (snap AssistantSnapshot) HasPeerIP(addr net.Addr) bool {
	if !snap.Enabled || !snap.Available || addr == nil {
		return false
	}
	host := addr.String()
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(host), "[]"))
	if ip == nil || ip.IsLoopback() || netaddr.IsInvalidProxyOrReservedIP(ip) {
		return false
	}
	return slices.ContainsFunc(bridge.SplitPeerPaths(snap.Peers), func(p bridge.PeerRecord) bool { return peerHasHost(p, ip.String()) })
}

// MatchesOverlayEndpoint requires a reserved overlay target or an exact advertised host.
// A local interface address gives no prefix or ownership proof for neighboring hosts.
// Retained path evidence still forbids system fallback while the bridge is unavailable.
func (snap AssistantSnapshot) MatchesOverlayEndpoint(endpoint string) bool {
	if IsOverlayEndpoint(endpoint) {
		return true
	}
	h := EndpointHost(endpoint)
	return slices.ContainsFunc(bridge.SplitPeerPaths(snap.Peers), func(p bridge.PeerRecord) bool { return peerHasHost(p, h) })
}

// LocalLANIPv4s returns proxy-clean local LAN IPv4 addresses detected via MyGo-Network/netaddr,
// excluding Clash/Mihomo/Sing-box Fake-IP TUNs (198.18.0.0/15), cellular CGNAT (rmnet), VM/Docker
// bridges, and EasyTier MyGo Fusion sentinels (100.100.100.1/2/53/100/101, fd4d:7947:6f00::/48).
func LocalLANIPv4s(ctx context.Context) []string {
	eps := netaddr.DetectLocalEndpoints(ctx, "1", nil)
	var out []string
	for _, ep := range eps {
		if ep.Kind != netaddr.KindLAN {
			continue
		}
		host, _, err := net.SplitHostPort(ep.Addr)
		if err != nil {
			continue
		}
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() == nil || IsDisallowedIP(ip) || netaddr.IsCGNATIP(ip) {
			continue
		}
		s := ip.String()
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// IsSafeDirectLANIP reports whether raw is a valid direct private/global LAN IPv4 address free of
// proxy Fake-IPs (198.18.0.0/15), cellular CGNAT (100.64.0.0/10), and EasyTier MyGo sentinels.
func IsSafeDirectLANIP(raw string) bool {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() {
		return false
	}
	return !IsDisallowedIP(ip) && !netaddr.IsCGNATIP(ip)
}

func buildAssistantPhone(id string, peer bridge.PeerRecord, afSvc *bridge.ServiceRegistration, stalePC bool, netByID map[string]bridge.NetworkStatus, fallbackPorts ...int) AssistantPhone {
	name := strings.TrimSpace(peer.DisplayName)
	if afSvc != nil {
		if metaName := strings.TrimSpace(afSvc.Meta["name"]); metaName != "" && (!strings.EqualFold(metaName, "localhost") || name == "") {
			name = metaName
		}
	}
	if name == "" {
		if f := nodeid.FormatHex(id); f != "" {
			name = f
		} else {
			name = id
		}
	}

	var netID, netName, netKind string
	if len(peer.NetworkIDs) == 1 {
		netID = peer.NetworkIDs[0]
		if ns, ok := netByID[netID]; ok && ns.Connected {
			netName = strings.TrimSpace(ns.Name)
			netKind = strings.ToLower(strings.TrimSpace(ns.Kind))
			if netName == "" {
				netName = ns.ID
			}
		}
	}

	var ports []int
	svcPort := 0
	if afSvc != nil && afSvc.Port > 0 && !stalePC {
		svcPort = int(afSvc.Port)
		ports = append(ports, svcPort)
	}
	for _, p := range fallbackPorts {
		if p > 0 && !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	// If only a legacy stale kind=="pc" service entry existed, still try its port after fallbackPorts.
	if afSvc != nil && afSvc.Port > 0 && stalePC {
		if !slices.Contains(ports, int(afSvc.Port)) {
			ports = append(ports, int(afSvc.Port))
		}
		if svcPort == 0 {
			svcPort = int(afSvc.Port)
		}
	}
	if svcPort == 0 && len(ports) > 0 {
		svcPort = ports[0]
	}

	var ipv4s []string
	var hosts []string
	addHost := func(h string) {
		h = strings.TrimSuffix(strings.TrimSpace(h), ".")
		if h == "" {
			return
		}
		if ip := net.ParseIP(h); ip != nil {
			if IsDisallowedIP(ip) {
				return
			}
			h = ip.String()
			if ip.To4() != nil && !slices.Contains(ipv4s, h) {
				ipv4s = append(ipv4s, h)
			}
		} else if IsBareOverlayZone(h) || isLikelyBareMyGoNetZone(h) {
			return
		}
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	for _, ip := range peer.IPv4s {
		addHost(ip)
	}
	scoped := strings.TrimSuffix(strings.TrimSpace(peer.ScopedDomain), ".")
	if scoped != "" && !IsBareOverlayZone(scoped) && !isLikelyBareMyGoNetZone(scoped) {
		addHost(scoped)
	} else {
		scoped = ""
	}
	for _, ip := range peer.IPv6s {
		addHost(ip)
	}

	var targets []string
	for _, h := range hosts {
		for _, p := range ports {
			t := net.JoinHostPort(h, itoa(p))
			if !slices.Contains(targets, t) {
				targets = append(targets, t)
			}
		}
	}

	return AssistantPhone{
		NodeID:       id,
		Name:         name,
		NetworkID:    netID,
		NetworkName:  netName,
		NetworkKind:  netKind,
		Port:         svcPort,
		Targets:      targets,
		IPv4s:        ipv4s,
		ScopedDomain: scoped,
		RTTMs:        peer.RTTMs,
	}
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func sanitizeMetaName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(clean)
	if len(runes) > 96 {
		return string(runes[:96])
	}
	return clean
}
