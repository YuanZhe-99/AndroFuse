package androidhost

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// activityConn wraps an active tunneled net.Conn so its bridge.Manager activity lease
// releases immediately when the connection closes.
type activityConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *activityConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

// UseAppAssistant reports whether connecting via EasyTier MyGo's App Network Assistant is enabled
// (default true when unset in companion.json).
func (h *Host) UseAppAssistant() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant
}

// SetUseAppAssistant toggles EasyTier MyGo App Network Assistant integration and persists it.
// Side effects: saves companion.json, updates bridge.Manager enabled state, and triggers
// duplicate-network arbitration immediately.
func (h *Host) SetUseAppAssistant(on bool) {
	h.mu.Lock()
	h.cfg.UseAppAssistant = &on
	h.appendAuditLocked(fmt.Sprintf("app network assistant=%v", on))
	h.saveConfigLocked()
	mgr := h.bridgeMgr
	h.mu.Unlock()
	if mgr != nil {
		mgr.SetEnabled(on)
		mgr.TriggerArbitrate()
	}
	h.notify()
}

// SetForeground updates whether the Android Companion Activity is currently visible in the
// foreground (wired from MyGoBridgeClient.attachLifecycle `foregroundChanged` events).
// Side effects: drives bridge.Manager.SetForeground so leaving foreground transitions after
// IdleGrace into zero-timer BackgroundPassiveInbound (when Standby is on) or full
// BackgroundSuspend + CloseBridge() (when Standby is off), and toggles foreground-only LAN mDNS.
func (h *Host) SetForeground(fg bool) {
	h.mu.Lock()
	if h.foreground == fg {
		h.mu.Unlock()
		return
	}
	h.foreground = fg
	mgr := h.bridgeMgr
	standby := h.cfg.Standby
	running := h.running
	useAst := h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant
	idleGrace := h.idleGrace
	if idleGrace == 0 {
		idleGrace = bridge.DefaultIdleGrace
	} else if idleGrace < 0 {
		idleGrace = 0
	}
	if fg && h.standaloneSuspend != nil {
		h.standaloneSuspend.Stop()
		h.standaloneSuspend = nil
	} else if !fg && !standby && running && (!useAst || mgr == nil) {
		if h.standaloneSuspend != nil {
			h.standaloneSuspend.Stop()
		}
		h.standaloneSuspend = time.AfterFunc(idleGrace, h.suspendStandaloneChannel2)
	}
	h.mu.Unlock()

	if mgr != nil {
		mgr.SetForeground(fg)
	}
	h.syncLANAdvertising()
	if fg {
		androidbridge.RefreshNodeID()
		if running && !useAst {
			go h.resumeMesh()
		}
	}
	h.notify()
}

// Foreground reports whether the Companion Activity is currently in the foreground.
func (h *Host) Foreground() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.foreground
}

// AssistantSnapshot returns the latest EasyTier MyGo App Network Assistant status snapshot.
func (h *Host) AssistantSnapshot() mesh.AssistantSnapshot {
	h.mu.Lock()
	mgr := h.bridgeMgr
	last := h.lastAssistantSnap
	delegated := make(map[string]arbitrator.Evaluation, len(h.lastDelegated))
	for k, v := range h.lastDelegated {
		delegated[k] = v
	}
	enabled := h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant
	h.mu.Unlock()
	if mgr == nil {
		last.Enabled = enabled
		if last.Delegated == nil {
			last.Delegated = delegated
		}
		return last
	}
	return mesh.AssistantSnapshotFromManager(mgr.Snapshot(), delegated)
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
// unit tests exercising bridge.Manager arbitration, activity leases, BackgroundPassiveInbound,
// BackgroundSuspend, and ListenInbound without a system hub).
func (h *Host) SetAssistantClient(c *bridge.Client, opts arbitrator.Options) {
	h.mu.Lock()
	oldMgr := h.bridgeMgr
	h.bridgeMgr = nil
	h.assistantClient = c
	h.arb = arbitrator.New(opts)
	running := h.running
	h.mu.Unlock()
	if oldMgr != nil {
		_ = oldMgr.Close()
	}
	if running {
		h.startAssistantManager()
	}
}

// OnNodeIDConverged applies a live MyGoIdentityConsensus NodeID update on Android without
// restarting the Companion: updates persisted MeshID (preserving any prior legacy 8-hex ID),
// refreshes EasyTier MyGo service metadata via bridge.Manager.SetService, restarts standalone
// EasyTier if running, refreshes foreground LAN advertising, and redraws.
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
	mgr := h.bridgeMgr
	hasMesh := h.cfg.Mesh != nil && !h.meshDelegated && h.running
	h.mu.Unlock()

	if mgr != nil {
		mgr.SetService(h.desiredServiceReg())
	}
	h.syncLANAdvertising()
	if hasMesh {
		go h.resumeMesh()
	}
	h.notify()
}

// isAssistantPeerAddr reports whether addr belongs to an active verified EasyTier MyGo peer
// (Tailscale or EasyTier), permitting TLS 1.3 SAS pairing in Android Mode A VPN mode.
func (h *Host) isAssistantPeerAddr(addr net.Addr) bool {
	return h.AssistantSnapshot().HasPeerIP(addr)
}

// desiredBackgroundPolicyLocked selects BackgroundPassiveInbound when the Companion server is
// running with Standby enabled (0 timers, OpWatch closed in background, no idle AcquireLease,
// ServiceRegistration + userspace ListenInbound kept open), or BackgroundSuspend otherwise.
func (h *Host) desiredBackgroundPolicyLocked() bridge.BackgroundPolicy {
	if h.running && h.cfg.Standby {
		return bridge.BackgroundPassiveInbound
	}
	return bridge.BackgroundSuspend
}

func (h *Host) desiredServiceReg() *bridge.ServiceRegistration {
	h.mu.Lock()
	running := h.running
	port := h.ListenPortLocked()
	h.mu.Unlock()
	if !running || port <= 0 {
		return nil
	}
	nodeHex := h.nodeIDHex()
	devName, _, _, _ := deviceIdentity()
	meta := map[string]string{
		"kind": mesh.KindPhone,
	}
	if nodeHex != "" {
		meta["node_id"] = nodeHex
	}
	if clean := strings.TrimSpace(devName); clean != "" {
		meta["name"] = clean
	}
	return &bridge.ServiceRegistration{
		AppID:   mesh.AssistantAppID,
		AppName: mesh.AssistantAppName,
		Service: mesh.AssistantService,
		Port:    uint16(port),
		Protos:  []string{"tcp"},
		Meta:    meta,
	}
}

func (h *Host) startAssistantManager() {
	reg := h.desiredServiceReg()

	h.mu.Lock()
	if h.bridgeMgr != nil {
		mgr := h.bridgeMgr
		policy := h.desiredBackgroundPolicyLocked()
		enabled := h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant
		fg := h.foreground
		h.mu.Unlock()
		mgr.SetBackgroundPolicy(policy)
		mgr.SetService(reg)
		mgr.SetForeground(fg)
		mgr.SetEnabled(enabled)
		mgr.TriggerArbitrate()
		return
	}
	client := h.assistantClient
	if h.arb == nil {
		h.arb = arbitrator.New(arbitrator.Options{})
	}
	arb := h.arb
	policy := h.desiredBackgroundPolicyLocked()
	enabled := h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant
	fg := h.foreground
	idleGrace := h.idleGrace
	h.mu.Unlock()

	mgr := bridge.NewManager(bridge.ManagerConfig{
		Client:            client,
		AppID:             mesh.AssistantAppID,
		AppName:           mesh.AssistantAppName,
		Service:           reg,
		InitialForeground: fg,
		BackgroundPolicy:  policy,
		Disabled:          !enabled,
		IdleGrace:         idleGrace,
		ListenFilter:      bridge.DataplaneNeedsInboundForward,
		OnInbound:         h.handleBridgeInbound,
		Arbitrate:         arb.ManagerHook(h.builtInArbitratorConfigs, h.applyAssistantArbitration),
		OnUpdate:          h.onBridgeManagerUpdate,
		OnIdleSuspend:     h.handleBridgeIdleSuspend,
		OnWake:            h.handleBridgeWake,
	})

	h.mu.Lock()
	if h.bridgeMgr != nil {
		h.mu.Unlock()
		_ = mgr.Close()
		return
	}
	h.bridgeMgr = mgr
	h.mu.Unlock()
}

func (h *Host) stopAssistantManager() {
	h.mu.Lock()
	mgr := h.bridgeMgr
	h.bridgeMgr = nil
	h.meshDelegated = false
	h.lastDelegated = map[string]arbitrator.Evaluation{}
	h.lastAssistantSnap = mesh.AssistantSnapshot{Enabled: h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant}
	h.mu.Unlock()
	if mgr != nil {
		_ = mgr.Close()
	}
}

// syncBridgeManagerPolicy updates bridge.Manager's BackgroundPolicy and ServiceRegistration
// whenever Standby or server running state changes.
func (h *Host) syncBridgeManagerPolicy() {
	h.mu.Lock()
	mgr := h.bridgeMgr
	policy := h.desiredBackgroundPolicyLocked()
	h.mu.Unlock()
	if mgr == nil {
		return
	}
	mgr.SetBackgroundPolicy(policy)
	mgr.SetService(h.desiredServiceReg())
}

// acquireStreamActivity acquires a reference-counted "androfuse-stream" activity lease on
// bridge.Manager strictly while an active Companion stream/tunnel/file transfer runs, releasing
// the hub AcquireLease immediately on close so Android returns to zero-timer PassiveInbound or
// BackgroundSuspend.
func (h *Host) acquireStreamActivity() func() {
	h.mu.Lock()
	mgr := h.bridgeMgr
	h.mu.Unlock()
	if mgr == nil {
		return func() {}
	}
	return mgr.AcquireActivity("androfuse-stream")
}

// handleBridgeInbound serves one virtual TCP stream accepted via bridge.Manager's ListenInbound
// directly on the TLS 1.3 Companion Server (used in Android non-VPN userspace mode or when
// CallerRouted is false).
func (h *Host) handleBridgeInbound(conn net.Conn) {
	if conn == nil {
		return
	}
	h.mu.Lock()
	srv := h.srv
	ctx := h.srvCtx
	running := h.running
	h.mu.Unlock()
	if !running || srv == nil {
		_ = conn.Close()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	srv.ServeBridgeConn(ctx, conn)
}

func (h *Host) handleBridgeIdleSuspend() {
	h.suspendStandaloneChannel2()
	h.mu.Lock()
	fn := h.onIdleSuspend
	h.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (h *Host) handleBridgeWake() {
	h.mu.Lock()
	fn := h.onWake
	shouldResume := h.running && h.cfg.Mesh != nil && !h.meshDelegated
	h.mu.Unlock()
	if fn != nil {
		fn()
	}
	if shouldResume {
		go h.resumeMesh()
	}
}

func (h *Host) suspendStandaloneChannel2() {
	h.mu.Lock()
	shouldStop := !h.foreground && (!h.cfg.Standby || !h.running)
	meshMgr := h.mesh.mgr
	h.mu.Unlock()
	if shouldStop && meshMgr != nil && meshMgr.Status("").Running {
		_ = meshMgr.Stop("")
		h.mu.Lock()
		h.appendAuditLocked("built-in EasyTier suspended for background power saving")
		h.mu.Unlock()
		h.notify()
	}
}

func (h *Host) onBridgeManagerUpdate(ms bridge.ManagerSnapshot) {
	h.mu.Lock()
	prevSnap := h.lastAssistantSnap
	delegated := make(map[string]arbitrator.Evaluation, len(h.lastDelegated))
	for k, v := range h.lastDelegated {
		delegated[k] = v
	}
	snap := mesh.AssistantSnapshotFromManager(ms, delegated)
	h.lastAssistantSnap = snap
	h.mu.Unlock()

	if !assistantSnapVisibleEqual(prevSnap, snap) {
		h.notify()
	}
}

func (h *Host) applyAssistantArbitration(evals []arbitrator.Evaluation) {
	delegatedMap := make(map[string]arbitrator.Evaluation, len(evals))
	for _, ev := range evals {
		delegatedMap[ev.NetworkID] = ev
	}
	ev, hasEval := delegatedMap["companion-mesh"]

	h.mu.Lock()
	hasMesh := h.cfg.Mesh != nil
	delegated := hasMesh && hasEval && ev.Decision == arbitrator.DelegatedToHub
	prevDelegated := h.meshDelegated
	h.lastDelegated = delegatedMap
	h.meshDelegated = delegated
	running := h.running
	suspendedForPower := !h.foreground && (!h.cfg.Standby || !h.running)
	meshMgr := h.mesh.mgr
	h.mu.Unlock()

	if suspendedForPower || !running {
		if meshMgr != nil && meshMgr.Status("").Running {
			_ = meshMgr.Stop("")
		}
	} else if delegated {
		if meshMgr != nil && meshMgr.Status("").Running {
			_ = meshMgr.Stop("")
			h.mu.Lock()
			h.appendAuditLocked("built-in EasyTier paused (managed by EasyTier MyGo)")
			h.mu.Unlock()
		}
	} else if hasMesh && (prevDelegated || meshMgr == nil || !meshMgr.Status("").Running) {
		go h.resumeMesh()
	}

	if prevDelegated != delegated {
		h.notify()
	}
}

// SetLANConfig overrides the landisc.Config used for Channel 3 foreground-only LAN mDNS
// advertising (intended for deterministic unit tests using loopback or ephemeral ports).
func (h *Host) SetLANConfig(cfg landisc.Config) {
	cp := cfg
	h.mu.Lock()
	old := h.lanSvc
	h.lanSvc = nil
	h.lanCfg = &cp
	running := h.running
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if running {
		h.syncLANAdvertising()
	}
}

// LANAdvertising reports whether the Android Companion is currently advertising its
// dynamic TCP port over Channel 3 LAN mDNS (_mygo._tcp.local.).
func (h *Host) LANAdvertising() bool {
	h.mu.Lock()
	svc := h.lanSvc
	h.mu.Unlock()
	return svc != nil && svc.IsAdvertising()
}

// syncLANAdvertising starts or updates Channel 3 LAN mDNS advertising (_mygo._tcp.local.)
// STRICTLY while the Companion server is running AND the Activity is in the foreground
// (h.running && h.foreground && port > 0). Leaving foreground or stopping the server
// immediately sends a 1-shot TTL=0 goodbye packet and closes the UDP :5353 socket for
// zero background Wi-Fi multicast battery drain.
func (h *Host) syncLANAdvertising() {
	h.mu.Lock()
	active := h.running && h.foreground
	port := h.ListenPortLocked()
	svc := h.lanSvc
	cfgOverride := h.lanCfg
	h.mu.Unlock()

	if !active || port <= 0 || port > 65535 {
		if svc != nil {
			_ = svc.StopResponder()
		}
		return
	}

	if svc == nil {
		var lcfg landisc.Config
		if cfgOverride != nil {
			lcfg = *cfgOverride
		}
		if strings.TrimSpace(lcfg.Service) == "" {
			lcfg.Service = mesh.AssistantService
		}
		if strings.TrimSpace(lcfg.AppID) == "" {
			lcfg.AppID = mesh.AssistantAppID
		}
		if lcfg.SelfNodeID == nil {
			lcfg.SelfNodeID = func() nodeid.NodeID {
				id, _ := nodeid.Parse(h.nodeIDHex())
				return id
			}
		}
		created := landisc.New(lcfg)
		h.mu.Lock()
		if h.lanSvc == nil {
			h.lanSvc = created
			svc = created
		} else {
			svc = h.lanSvc
			_ = created.Close()
		}
		h.mu.Unlock()
	}

	id, err := nodeid.Parse(h.nodeIDHex())
	if err != nil || id.IsZero() {
		return
	}
	devName, _, _, _ := deviceIdentity()
	_ = svc.SetAdvertising(&landisc.Advertisement{
		NodeID:      id,
		Service:     mesh.AssistantService,
		AppID:       mesh.AssistantAppID,
		DisplayName: strings.TrimSpace(devName),
		Platform:    "android",
		Port:        uint16(port),
		Meta: map[string]string{
			"kind": mesh.KindPhone,
		},
	})
}

// closeLANAdvertising permanently tears down the Channel 3 LAN mDNS responder socket on StopServer.
func (h *Host) closeLANAdvertising() {
	h.mu.Lock()
	svc := h.lanSvc
	h.lanSvc = nil
	h.mu.Unlock()
	if svc != nil {
		_ = svc.Close()
	}
}

// reconcileAssistantNow wakes bridge.Manager (when active) and triggers an immediate
// duplicate-network arbitration pass.
func (h *Host) reconcileAssistantNow() {
	h.mu.Lock()
	mgr := h.bridgeMgr
	h.mu.Unlock()
	if mgr == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, _ = mgr.EnsureAwake(ctx)
	cancel()
	mgr.TriggerArbitrate()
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
// already covered by EasyTier MyGo's active connected networks using bridge.Manager's status.
func (h *Host) shouldDelegateBuiltInMesh(name, secret string) bool {
	if !h.UseAppAssistant() {
		return false
	}
	h.mu.Lock()
	mgr := h.bridgeMgr
	arb := h.arb
	h.mu.Unlock()
	if mgr == nil || arb == nil {
		return false
	}
	st := mgr.Status()
	if st == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		st, _ = mgr.EnsureAwake(ctx)
		cancel()
	}
	evals := arb.Evaluate([]arbitrator.NetworkConfig{{
		ID:          "companion-mesh",
		Name:        name,
		Secret:      secret,
		PublicNetID: mesh.PublicNetID(name, secret),
	}}, st)
	return len(evals) > 0 && evals[0].Decision == arbitrator.DelegatedToHub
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
