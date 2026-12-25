package androidhost

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// UseAppAssistant reports whether connecting via EasyTier MyGo's App Network Assistant is enabled
// (default true when unset in companion.json).
func (h *Host) UseAppAssistant() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant
}

// SetUseAppAssistant toggles EasyTier MyGo App Network Assistant integration and persists it.
// Side effects: saves companion.json, reconciles bridge registration/leases/inbound forwarding,
// and starts or pauses built-in EasyTier accordingly.
func (h *Host) SetUseAppAssistant(on bool) {
	h.mu.Lock()
	h.cfg.UseAppAssistant = &on
	h.appendAuditLocked(fmt.Sprintf("app network assistant=%v", on))
	h.saveConfigLocked()
	h.mu.Unlock()
	go h.reconcileAssistantNow()
	h.notify()
}

// AssistantSnapshot returns the latest EasyTier MyGo App Network Assistant status snapshot.
func (h *Host) AssistantSnapshot() mesh.AssistantSnapshot {
	h.mu.Lock()
	a := h.assistant
	h.mu.Unlock()
	if a == nil {
		return mesh.AssistantSnapshot{Enabled: h.UseAppAssistant()}
	}
	return a.Snapshot()
}

// MeshDelegated reports whether the phone's configured built-in EasyTier network is currently
// managed by EasyTier MyGo (so no duplicate built-in P2P tunnel is running).
func (h *Host) MeshDelegated() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.meshDelegated
}

// NodeIDHex returns this phone's canonical 16-hex MyGo NodeID (or legacy ID if unavailable).
func (h *Host) NodeIDHex() string {
	return h.meshID()
}

// NodeIDFormatted returns this phone's unified 4x4 formatted NodeID ("xxxx xxxx xxxx xxxx"),
// or "" if no unified NodeID is currently available.
func (h *Host) NodeIDFormatted() string {
	return mesh.FormatNodeID(h.meshID())
}

// DirectLANAddrs returns proxy-clean direct LAN IPv4 addresses for this phone, excluding
// proxy Fake-IP TUNs (198.18.0.0/15), cellular CGNAT (rmnet), and EasyTier MyGo sentinels.
func (h *Host) DirectLANAddrs() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	addrs := mesh.LocalLANIPv4s(ctx)
	if len(addrs) == 0 {
		_, _, wifi := androidbridge.ADBSettings()
		if mesh.IsSafeDirectLANIP(wifi) {
			addrs = append(addrs, wifi)
		}
	}
	return addrs
}

// DetectedLocalAddresses returns proxy-clean detected local addresses for this phone (LAN IPv4,
// `.local`, `*.ts.net`, `*.et.net`, `*.mygo.internal`) for read-only display chips and peer sync.
func (h *Host) DetectedLocalAddresses() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	snap := h.AssistantSnapshot()
	var hubStatus *bridge.Status
	if snap.Enabled && snap.Available {
		cp := snap.Status
		hubStatus = &cp
	}
	var extras []string
	_, _, wifi := androidbridge.ADBSettings()
	if mesh.IsSafeDirectLANIP(wifi) {
		extras = append(extras, wifi)
	}
	h.mu.Lock()
	mgr := h.mesh.mgr
	h.mu.Unlock()
	if mgr != nil {
		if info, ok := mgr.Info(""); ok && info.IPv4 != "" {
			extras = append(extras, info.IPv4)
		}
	}
	return mesh.DetectLocalAddresses(ctx, hubStatus, extras...)
}

// AdvertisedEndpoints returns proxy-clean connectable `host:port` endpoints for this Companion
// (LAN IPv4, `.local`, `*.ts.net`, `*.et.net`, `*.mygo.internal`), exchanged only after TLS auth.
func (h *Host) AdvertisedEndpoints() []string {
	port := h.ListenPort()
	if port <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	snap := h.AssistantSnapshot()
	var hubStatus *bridge.Status
	if snap.Enabled && snap.Available {
		cp := snap.Status
		hubStatus = &cp
	}
	var extras []string
	_, _, wifi := androidbridge.ADBSettings()
	if mesh.IsSafeDirectLANIP(wifi) {
		extras = append(extras, wifi)
	}
	h.mu.Lock()
	mgr := h.mesh.mgr
	h.mu.Unlock()
	if mgr != nil {
		if info, ok := mgr.Info(""); ok && info.IPv4 != "" {
			extras = append(extras, info.IPv4)
		}
	}
	return mesh.DetectAdvertisedEndpoints(ctx, port, hubStatus, extras...)
}

// SetAssistantClient replaces the bridge client used by this Host (intended for deterministic
// unit tests exercising arbitration, leases, and ListenInbound without a system hub).
func (h *Host) SetAssistantClient(c *bridge.Client, opts arbitrator.Options) {
	h.mu.Lock()
	h.assistant = mesh.NewAssistant(c, opts)
	h.mu.Unlock()
}

// OnNodeIDConverged applies a live MyGoIdentityConsensus NodeID update on Android without
// restarting the Companion: updates persisted MeshID (preserving any prior legacy 8-hex ID),
// refreshes EasyTier MyGo service metadata, restarts standalone EasyTier if running, and redraws.
func (h *Host) OnNodeIDConverged(newID nodeid.NodeID) {
	hexID := newID.Hex()
	if hexID == "" {
		return
	}
	h.mu.Lock()
	prev := strings.TrimSpace(h.cfg.MeshID)
	if strings.EqualFold(prev, hexID) {
		h.mu.Unlock()
		return
	}
	if prev != "" && !mesh.IsUnifiedNodeID(prev) && h.cfg.LegacyMeshID == "" {
		h.cfg.LegacyMeshID = prev
	}
	h.convergedNodeID = hexID
	h.cfg.MeshID = hexID
	h.appendAuditLocked("unified NodeID converged: " + newID.Format())
	h.saveConfigLocked()
	svc := h.assistantSvc
	h.assistantSvc = nil
	h.assistantSvcNodeID = ""
	hasMesh := h.cfg.Mesh != nil && !h.meshDelegated
	h.mu.Unlock()

	if svc != nil {
		_ = svc.Close()
	}
	if hasMesh {
		go h.resumeMesh()
	}
	go h.reconcileAssistantNow()
	h.notify()
}

// isAssistantPeerAddr reports whether addr belongs to an active verified EasyTier MyGo peer
// (Tailscale or EasyTier), permitting TLS 1.3 SAS pairing in Android Mode A VPN mode.
func (h *Host) isAssistantPeerAddr(addr net.Addr) bool {
	return h.AssistantSnapshot().HasPeerIP(addr)
}

// runAssistantLoop periodically reconciles EasyTier MyGo App Network Assistant status, service
// registration, standby wake leases, Android non-VPN userspace inbound forwarding, and
// duplicate-network arbitration while the Companion server runs.
func (h *Host) runAssistantLoop(ctx context.Context) {
	h.reconcileAssistant(ctx)
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			h.stopAssistantResources()
			return
		case <-t.C:
			h.reconcileAssistant(ctx)
		}
	}
}

// reconcileAssistantNow triggers one bounded reconciliation pass immediately.
func (h *Host) reconcileAssistantNow() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h.reconcileAssistant(ctx)
}

func (h *Host) builtInArbitratorConfigs() []arbitrator.NetworkConfig {
	h.mu.Lock()
	ms := h.cfg.Mesh
	h.mu.Unlock()
	if ms == nil || strings.TrimSpace(ms.NetworkName) == "" {
		return nil
	}
	secret := ""
	if len(ms.SealedSecret) > 0 {
		if raw, err := unseal(ms.SealedSecret); err == nil {
			secret = string(raw)
		}
	}
	return []arbitrator.NetworkConfig{{
		ID:          "companion-mesh",
		Name:        ms.NetworkName,
		Secret:      secret,
		PublicNetID: mesh.PublicNetID(ms.NetworkName, secret),
	}}
}

// shouldDelegateBuiltInMesh evaluates whether a built-in EasyTier network (name, secret) is
// already covered by EasyTier MyGo's active connected networks.
func (h *Host) shouldDelegateBuiltInMesh(name, secret string) bool {
	if !h.UseAppAssistant() {
		return false
	}
	h.mu.Lock()
	a := h.assistant
	h.mu.Unlock()
	if a == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	snap, _ := a.Probe(ctx, true, []arbitrator.NetworkConfig{{
		ID:          "companion-mesh",
		Name:        name,
		Secret:      secret,
		PublicNetID: mesh.PublicNetID(name, secret),
	}})
	ev, ok := snap.Delegated["companion-mesh"]
	return ok && ev.Decision == arbitrator.DelegatedToHub
}

func assistantSnapVisibleEqual(a, b mesh.AssistantSnapshot) bool {
	if a.Enabled != b.Enabled ||
		a.Available != b.Available ||
		a.Status.Dataplane != b.Status.Dataplane ||
		a.Status.CallerRouted != b.Status.CallerRouted ||
		a.UserspaceMode != b.UserspaceMode ||
		a.AndroidNonVPN != b.AndroidNonVPN ||
		len(a.SharedNetworks) != len(b.SharedNetworks) ||
		len(a.Peers) != len(b.Peers) {
		return false
	}
	for i := range a.SharedNetworks {
		if a.SharedNetworks[i] != b.SharedNetworks[i] {
			return false
		}
	}
	return true
}

func (h *Host) reconcileAssistant(ctx context.Context) {
	enabled := h.UseAppAssistant()
	h.mu.Lock()
	a := h.assistant
	if a == nil {
		a = mesh.NewAssistant(nil, arbitrator.Options{})
		h.assistant = a
	}
	prevSnap := h.lastAssistantSnap
	prevDelegated := h.meshDelegated
	running := h.running
	srv := h.srv
	listenPort := h.ListenPortLocked()
	standby := h.cfg.Standby
	hasMesh := h.cfg.Mesh != nil
	h.mu.Unlock()

	configs := h.builtInArbitratorConfigs()
	snap, debouncePending := a.Probe(ctx, enabled, configs)

	ev, hasEval := snap.Delegated["companion-mesh"]
	delegated := hasMesh && hasEval && ev.Decision == arbitrator.DelegatedToHub

	h.mu.Lock()
	h.lastAssistantSnap = snap
	h.meshDelegated = delegated
	if debouncePending {
		if h.meshDebounceTimer != nil {
			h.meshDebounceTimer.Stop()
		}
		h.meshDebounceTimer = time.AfterFunc(arbitrator.DefaultDisconnectDebounce+150*time.Millisecond, func() {
			go h.reconcileAssistantNow()
		})
	} else if h.meshDebounceTimer != nil {
		h.meshDebounceTimer.Stop()
		h.meshDebounceTimer = nil
	}
	mgr := h.mesh.mgr
	h.mu.Unlock()

	// Duplicate-network arbitration: pause built-in EasyTier when EasyTier MyGo covers the same
	// network, and automatically resume standalone after the 3s disconnect debounce.
	if delegated {
		if mgr != nil && mgr.Status("").Running {
			_ = mgr.Stop("")
			h.mu.Lock()
			h.appendAuditLocked("built-in EasyTier paused (managed by EasyTier MyGo)")
			h.mu.Unlock()
		}
	} else if hasMesh && (prevDelegated || (mgr == nil || !mgr.Status("").Running)) && running {
		go h.resumeMesh()
	}

	if !enabled || !snap.Available || !running || srv == nil || listenPort <= 0 {
		h.stopAssistantResources()
	} else {
		h.syncAssistantSessions(ctx, a, srv, snap, listenPort, standby)
	}

	if !assistantSnapVisibleEqual(prevSnap, snap) || prevDelegated != delegated {
		h.notify()
	}
}

func (h *Host) syncAssistantSessions(
	ctx context.Context,
	a *mesh.Assistant,
	srv interface {
		ServeBridgeListener(context.Context, net.Listener) error
	},
	snap mesh.AssistantSnapshot,
	listenPort int,
	standby bool,
) {
	nodeHex := h.nodeIDHex()
	devName, _, _, _ := deviceIdentity()

	// 1. Maintain "androfuse" service registration (re-registering if port/NodeID changed or EOF).
	h.mu.Lock()
	svc := h.assistantSvc
	needSvc := svc == nil || h.assistantSvcPort != listenPort || h.assistantSvcNodeID != nodeHex
	if !needSvc {
		select {
		case <-svc.Done():
			needSvc = true
		default:
		}
	}
	h.mu.Unlock()

	if needSvc {
		if svc != nil {
			_ = svc.Close()
		}
		rctx, rcancel := context.WithTimeout(ctx, 2*time.Second)
		newSvc, err := a.RegisterService(rctx, uint16(listenPort), mesh.KindPhone, nodeHex, devName)
		rcancel()
		h.mu.Lock()
		if err == nil {
			h.assistantSvc = newSvc
			h.assistantSvcPort = listenPort
			h.assistantSvcNodeID = nodeHex
		} else {
			h.assistantSvc = nil
			h.assistantSvcPort = 0
			h.assistantSvcNodeID = ""
		}
		h.mu.Unlock()
	}

	// 2. Acquire "androfuse-standby" wake lease while standby/background listening is enabled.
	h.mu.Lock()
	lease := h.assistantLease
	leaseDead := false
	if lease != nil {
		select {
		case <-lease.Done():
			leaseDead = true
		default:
		}
	}
	h.mu.Unlock()

	if standby {
		if lease == nil || leaseDead {
			if lease != nil {
				_ = lease.Close()
			}
			lctx, lcancel := context.WithTimeout(ctx, 2*time.Second)
			newLease, err := a.AcquireLease(lctx, mesh.LeaseReasonStandby)
			lcancel()
			h.mu.Lock()
			if err == nil {
				h.assistantLease = newLease
			} else {
				h.assistantLease = nil
			}
			h.mu.Unlock()
		}
	} else if lease != nil {
		_ = lease.Close()
		h.mu.Lock()
		h.assistantLease = nil
		h.mu.Unlock()
	}

	// 3. In Android non-VPN userspace mode (Clash coexistence) or per-app VPN exclusion
	// (CallerRouted == false), accept inbound virtual streams via bridge.ListenInbound and serve
	// them directly through the TLS 1.3 Companion Server.
	wantInbound := snap.UserspaceMode
	h.mu.Lock()
	haveInbound := h.inboundCancel != nil && h.inboundPort == listenPort
	oldInboundCancel := h.inboundCancel
	if !wantInbound && oldInboundCancel != nil {
		h.inboundCancel = nil
		h.inboundPort = 0
	}
	h.mu.Unlock()

	if !wantInbound {
		if oldInboundCancel != nil {
			oldInboundCancel()
		}
		return
	}
	if haveInbound {
		return
	}
	if oldInboundCancel != nil {
		oldInboundCancel()
	}
	bctx, bcancel := context.WithCancel(context.Background())
	ln := a.Client().ListenInbound(bctx, bridge.ListenRequest{
		AppID:   mesh.AssistantAppID,
		Service: mesh.AssistantService,
		Port:    uint16(listenPort),
		Proto:   "tcp",
	})
	h.mu.Lock()
	if !h.running || h.srv == nil {
		h.mu.Unlock()
		bcancel()
		_ = ln.Close()
		return
	}
	h.inboundCancel = bcancel
	h.inboundPort = listenPort
	h.mu.Unlock()

	go func() {
		_ = srv.ServeBridgeListener(bctx, ln)
		h.mu.Lock()
		if h.inboundPort == listenPort {
			h.inboundCancel = nil
			h.inboundPort = 0
		}
		h.mu.Unlock()
	}()
}

func (h *Host) stopAssistantResources() {
	h.mu.Lock()
	svc := h.assistantSvc
	h.assistantSvc = nil
	h.assistantSvcPort = 0
	h.assistantSvcNodeID = ""
	lease := h.assistantLease
	h.assistantLease = nil
	inboundCancel := h.inboundCancel
	h.inboundCancel = nil
	h.inboundPort = 0
	h.mu.Unlock()

	if inboundCancel != nil {
		inboundCancel()
	}
	if svc != nil {
		_ = svc.Close()
	}
	if lease != nil {
		_ = lease.Close()
	}
}

// sharedNetworkKindLabel formats a hub network kind ("tailscale", "easytier") for display.
func sharedNetworkKindLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "tailscale":
		return "Tailscale"
	case "easytier":
		return "EasyTier"
	default:
		if kind == "" {
			return "Overlay"
		}
		return kind
	}
}

// uniqueStrings deduplicates non-empty strings preserving order.
func uniqueStrings(in []string) []string {
	var out []string
	for _, s := range in {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
