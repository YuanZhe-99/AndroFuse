package androidhost

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/orchestrator"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// activityConn holds a stream lease only while the ADB tunnel carries application data.
// A paired but idle adb server can leave its transport open for hours.
type activityConn struct {
	net.Conn
	mu      sync.Mutex
	closed  bool
	acquire func() func()
	release func()
	expiry  *time.Timer
	last    time.Time
}

const tunnelIdle = 12 * time.Second

// tunnelActivity keeps an idle socket usable without renewing the transfer locks indefinitely.
func (h *Host) tunnelActivity(ctx context.Context, conn net.Conn, release func()) *activityConn {
	c := &activityConn{Conn: conn, acquire: func() func() { return h.streamActivity(ctx) }, release: release}
	c.touch()
	return c
}

// touch records progress without allocating or resetting a timer on each packet.
func (c *activityConn) touch() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if c.release == nil {
		c.release = c.acquire()
	}
	c.last = time.Now()
	if c.expiry == nil {
		c.expiry = time.AfterFunc(tunnelIdle, c.expire)
	}
}

// expire checks for intervening data before releasing the tunnel's own contribution.
func (c *activityConn) expire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.release == nil {
		return
	}
	if remaining := tunnelIdle - time.Since(c.last); remaining > 0 {
		c.expiry.Reset(remaining)
		return
	}
	c.release()
	c.release, c.expiry = nil, nil
}

// Read renews activity on bytes from adbd, never on a blocked read.
func (c *activityConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.touch()
	}
	return n, err
}

// Write renews activity on bytes delivered to adbd.
func (c *activityConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.touch()
	}
	return n, err
}

// Close cancels idle expiration and prevents pending I/O from reacquiring a lease.
func (c *activityConn) Close() error {
	err := c.Conn.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.expiry != nil {
		c.expiry.Stop()
	}
	if c.release != nil {
		c.release()
		c.release = nil
	}
	return err
}

// assistantPackageChanged suspends retries while the signed provider is absent.
// User intent is independent of package availability and survives replacement.
func (h *Host) assistantPackageChanged(installed bool) {
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	h.mu.Lock()
	h.assistantAbsent = !installed
	enabled := installed && (h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant)
	mgr := h.bridgeMgr
	h.mu.Unlock()
	if mgr != nil {
		mgr.SetEnabled(enabled)
		mgr.TriggerArbitrate()
	}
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
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	h.mu.Lock()
	h.cfg.UseAppAssistant = &on
	if !on {
		h.finishInitialStatusLocked()
		h.arb.Reset()
		h.reconsiderMeshLocked()
	}
	h.appendAuditLocked(L.NetAssistantSection, fmt.Sprintf("app network assistant=%v", on))
	h.saveConfigLocked()
	mgr := h.bridgeMgr
	enabled := on && !h.assistantAbsent
	h.mu.Unlock()
	if mgr != nil {
		mgr.SetEnabled(enabled)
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
	if !fg {
		h.addresses = nil
	}
	h.updateGraceLocked()
	h.mu.Unlock()

	h.syncBridgeManagerPolicy()
	h.syncLANAdvertising()
	if fg {
		androidbridge.RefreshNodeID()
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
	return phoneSnapshot(mgr.Snapshot(), delegated)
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

// refreshAddresses coalesces topology changes into a single worker. No native or Rust calls
// run under the view lock. Discard a result if the topology changed while it was read.
func (h *Host) refreshAddresses() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.foreground {
		return
	}
	if h.addressReading {
		h.addressDirty = true
		return
	}
	h.addressReading = true
	go func() {
		for {
			h.meshID()
			addrs := uniqueStrings(h.DetectedLocalAddresses())
			h.mu.Lock()
			if h.addressDirty && h.foreground {
				h.addressDirty = false
				h.mu.Unlock()
				continue
			}
			h.addressDirty, h.addressReading = false, false
			visible := h.foreground
			if visible {
				h.addresses = addrs
			}
			h.mu.Unlock()
			if visible {
				h.notify()
			}
			return
		}
	}()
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

// endpointSnapshot shares interface and core reads between authentication and its immediate
// status request. Every path change invalidates the cache, even within the same transport.
type endpointSnapshot struct {
	path      uint64
	port      int
	instance  orchestrator.Instance
	hub       *bridge.Status
	until     time.Time
	addresses []string
}

// AdvertisedEndpoints returns proxy-clean connectable `host:port` endpoints for this Companion
// (LAN IPv4, `.local`, `*.ts.net`, `*.et.net`, `*.mygo.internal`), exchanged only after TLS auth.
func (h *Host) AdvertisedEndpoints() []string {
	h.mu.Lock()
	srv, path := h.srv, h.mesh.path
	port := h.servicePortLocked()
	hubStatus, instance := h.advertisingPathsLocked()
	cache := h.endpointCache
	if port > 0 && cache.port == port && cache.path == path && cache.instance == instance && time.Now().Before(cache.until) && reflect.DeepEqual(hubStatus, cache.hub) {
		h.mu.Unlock()
		return slices.Clone(cache.addresses)
	}
	mgr := h.mesh.mgr
	h.mu.Unlock()
	if port <= 0 {
		return []string{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	var extras []string
	_, _, wifi := androidbridge.ADBSettings()
	if mesh.IsSafeDirectLANIP(wifi) {
		extras = append(extras, wifi)
	}
	if mgr != nil && instance.Generation != 0 {
		if info, ok := mgr.Info(""); ok && info.IPv4 != "" {
			extras = append(extras, info.IPv4)
		}
	}
	eps := mesh.DetectAdvertisedEndpoints(ctx, port, hubStatus, extras...)
	h.mu.Lock()
	defer h.mu.Unlock()
	current, live := h.advertisingPathsLocked()
	if srv != h.srv || path != h.mesh.path || port != h.servicePortLocked() || instance != live || !reflect.DeepEqual(current, hubStatus) {
		return nil
	}
	if eps == nil {
		eps = []string{}
	}
	h.endpointCache = endpointSnapshot{path: path, port: port, instance: instance, hub: hubStatus, until: time.Now().Add(2 * time.Second), addresses: slices.Clone(eps)}
	return eps
}

// SetAssistantClient replaces the bridge client used by this Host (intended for deterministic
// unit tests exercising bridge.Manager arbitration, activity leases, BackgroundPassiveInbound,
// BackgroundSuspend, and ListenInbound without a system hub).
func (h *Host) SetAssistantClient(c *bridge.Client, opts arbitrator.Options) {
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	h.mu.Lock()
	h.assistantSeq++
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
	h.appendAuditLocked(L.NetNodeIDLabel, "unified NodeID converged")
	h.saveConfigLocked()
	h.mesh.pending = true
	h.applyMeshLocked()
	h.mu.Unlock()

	h.syncBridgeManagerPolicy()
	h.syncLANAdvertising()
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

// desiredServiceReg derives metadata only from the active TCP listener.
func (h *Host) desiredServiceReg() *bridge.ServiceRegistration {
	h.mu.Lock()
	port := h.servicePortLocked()
	h.mu.Unlock()
	if port <= 0 {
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

// startAssistantManager publishes ownership before enabling the first wake callback.
func (h *Host) startAssistantManager() {
	reg := h.desiredServiceReg()

	h.mu.Lock()
	if h.bridgeMgr != nil {
		h.mu.Unlock()
		h.syncBridgeManagerPolicy()
		return
	}
	client := h.assistantClient
	if h.arb == nil {
		h.arb = arbitrator.New(arbitrator.Options{})
	}
	h.assistantSeq++
	seq := h.assistantSeq
	policy := h.desiredBackgroundPolicyLocked()
	enabled := !h.assistantAbsent && (h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant)
	fg := h.foreground
	idleGrace := h.idleGrace
	if enabled && h.cfg.Mesh != nil && h.mesh.eval.PublicNetID == "" && (fg || h.cfg.Standby) {
		h.mesh.firstStatus = make(chan struct{})
	}
	h.mu.Unlock()

	mgr := bridge.NewManager(bridge.ManagerConfig{
		Client:            client,
		AppID:             mesh.AssistantAppID,
		AppName:           mesh.AssistantAppName,
		Service:           reg,
		InitialForeground: fg,
		BackgroundPolicy:  policy,
		Disabled:          true,
		IdleGrace:         idleGrace,
		ReconnectInitial:  time.Second + rand.N(500*time.Millisecond),
		ReconnectMax:      4*time.Minute + rand.N(time.Minute),
		ListenFilter:      phoneListenFilter,
		OnInbound:         func(c net.Conn) { h.handleBridgeInbound(seq, c) },
		Arbitrate: func(*bridge.Status) bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			if seq != h.assistantSeq || !h.running {
				return false
			}
			h.reconsiderMeshLocked()
			return h.mesh.eval.DebouncePending
		},
		OnUpdate:      func(ms bridge.ManagerSnapshot) { h.onBridgeManagerUpdate(seq, ms) },
		OnIdleSuspend: func() { h.bridgePower(seq, false) },
		OnWake:        func() { h.bridgePower(seq, true) },
	})

	h.mu.Lock()
	if h.bridgeMgr != nil || !h.running || h.assistantSeq != seq {
		h.mu.Unlock()
		_ = mgr.Close()
		return
	}
	h.bridgeMgr = mgr
	h.mu.Unlock()
	h.syncBridgeManagerPolicy()
	mgr.SetEnabled(enabled)
	mgr.TriggerArbitrate()
}

// stopAssistantManager invalidates callbacks before draining the manager and unbinding Android.
func (h *Host) stopAssistantManager() {
	h.mu.Lock()
	h.assistantSeq++
	h.arb.Reset()
	mgr := h.bridgeMgr
	h.bridgeMgr = nil
	h.meshDelegated = false
	h.mesh.policyPaused = false
	h.finishInitialStatusLocked()
	h.lastDelegated = map[string]arbitrator.Evaluation{}
	h.lastAssistantSnap = mesh.AssistantSnapshot{Enabled: h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant}
	h.mu.Unlock()
	if mgr != nil {
		_ = mgr.Close()
		androidbridge.CloseBridge()
	}
}

// syncBridgeManagerPolicy updates bridge.Manager's BackgroundPolicy and ServiceRegistration
// whenever Standby or server running state changes.
func (h *Host) syncBridgeManagerPolicy() {
	h.bridgePolicyMu.Lock()
	defer h.bridgePolicyMu.Unlock()
	h.mu.Lock()
	mgr := h.bridgeMgr
	fg := h.foreground
	policy := h.desiredBackgroundPolicyLocked()
	h.mu.Unlock()
	if mgr == nil {
		return
	}
	mgr.SetBackgroundPolicy(policy)
	mgr.SetForeground(fg)
	mgr.SetService(h.desiredServiceReg())
}

// acquireStreamActivity acquires a reference-counted "androfuse-stream" activity lease on
// bridge.Manager strictly while an active Companion stream/tunnel/file transfer runs, releasing
// the hub AcquireLease immediately on close so Android returns to zero-timer PassiveInbound or
// BackgroundSuspend.
func (h *Host) acquireStreamActivity() func() {
	return h.streamActivity(nil)
}

// streamActivity admits a stream only in its originating listener lifetime.
func (h *Host) streamActivity(expected context.Context) func() {
	h.mu.Lock()
	if !h.running || expected != nil && expected != h.srvCtx {
		h.mu.Unlock()
		return func() {}
	}
	ctx := h.srvCtx
	h.mesh.active++
	first := h.mesh.active == 1
	if h.mesh.active == 1 {
		parent := ctx
		if parent == nil {
			parent = context.Background()
		}
		h.streamCtx, h.stopRenewal = context.WithCancel(parent)
		go h.renewStreams(h.streamCtx)
	}
	lease := h.streamCtx
	h.updateGraceLocked()
	var unpin func()
	if o := h.mesh.owner; o != nil {
		unpin = o.Acquire(o.Status(phoneMeshID).Instance)
	}
	mgr := h.bridgeMgr
	h.mu.Unlock()
	var release func()
	if mgr != nil {
		release = mgr.AcquireActivity("androfuse-stream")
	}
	if first {
		h.views.refresh()
	}
	h.touchActive(lease)
	return sync.OnceFunc(func() {
		if release != nil {
			release()
		}
		if unpin != nil {
			unpin()
		}
		h.mu.Lock()
		if h.running && h.srvCtx == ctx && h.streamCtx == lease {
			h.mesh.active--
			if h.mesh.active == 0 {
				defer h.views.refresh()
				h.endRenewalLocked()
			}
			h.updateGraceLocked()
		}
		h.mu.Unlock()
	})
}

// handleBridgeInbound serves one virtual TCP stream accepted via bridge.Manager's ListenInbound
// directly on the TLS 1.3 Companion Server (used in Android non-VPN userspace mode or when
// CallerRouted is false).
func (h *Host) handleBridgeInbound(seq uint64, conn net.Conn) {
	if conn == nil {
		return
	}
	h.mu.Lock()
	srv := h.srv
	ctx := h.srvCtx
	running := h.running && h.assistantSeq == seq && (h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant)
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

// bridgePower accepts callbacks only from the current manager lifetime.
func (h *Host) bridgePower(seq uint64, wake bool) {
	h.mu.Lock()
	if !h.running || seq != h.assistantSeq {
		h.mu.Unlock()
		return
	}
	fn := h.onIdleSuspend
	if wake {
		fn = h.onWake
	}
	h.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// updateGraceLocked arms a single identity-checked deadline after the last activity.
func (h *Host) updateGraceLocked() {
	if h.standaloneSuspend != nil {
		h.standaloneSuspend.Stop()
		h.standaloneSuspend = nil
	}
	if h.running && !h.foreground && !h.cfg.Standby && h.mesh.active == 0 {
		delay := h.idleGrace
		if delay == 0 {
			delay = bridge.DefaultIdleGrace
		}
		var timer *time.Timer
		timer = time.AfterFunc(delay, func() {
			h.mu.Lock()
			if h.standaloneSuspend != timer {
				h.mu.Unlock()
				return
			}
			h.standaloneSuspend = nil
			h.applyMeshLocked()
			h.mu.Unlock()
			h.notify()
		})
		h.standaloneSuspend = timer
	}
	h.applyMeshLocked()
}

// finishInitialStatusLocked releases only the pending startup for this listener.
func (h *Host) finishInitialStatusLocked() {
	if h.mesh.firstStatus != nil {
		close(h.mesh.firstStatus)
		h.mesh.firstStatus = nil
	}
}

// onBridgeManagerUpdate also rechecks registration and inbound resource changes.
func (h *Host) onBridgeManagerUpdate(seq uint64, ms bridge.ManagerSnapshot) {
	h.mu.Lock()
	if seq != h.assistantSeq || !h.running {
		h.mu.Unlock()
		return
	}
	if ms.Enabled && (ms.Connected && ms.Status != nil || ms.LastError != nil || ms.Suspended) {
		h.finishInitialStatusLocked()
	}
	h.reconsiderMeshLocked()
	prevSnap := h.lastAssistantSnap
	delegated := make(map[string]arbitrator.Evaluation, len(h.lastDelegated))
	for k, v := range h.lastDelegated {
		delegated[k] = v
	}
	snap := phoneSnapshot(ms, delegated)
	h.lastAssistantSnap = snap
	h.mu.Unlock()

	if !assistantSnapVisibleEqual(prevSnap, snap) {
		if !reflect.DeepEqual(prevSnap.SharedNetworks, snap.SharedNetworks) {
			h.refreshAddresses()
		}
		h.notify()
	}
}

// trustedMeshPause recognizes a live policy hold only for the exact local mesh.
// The hint gives no evidence of a peer, a phone route or an inbound listener.
func trustedMeshPause(ms bridge.ManagerSnapshot, public string) bool {
	if !ms.Enabled || !ms.Connected || ms.Status == nil || public == "" || !slices.Contains(ms.Status.Capabilities, "android.trusted_wifi") {
		return false
	}
	matched := false
	for _, n := range ms.Status.Networks {
		if n.Kind != "easytier" || n.PublicNetID != public {
			continue
		}
		if n.Connected {
			return false
		}
		matched = true
	}
	return matched
}

// reconsiderMeshLocked evaluates current evidence instead of replaying a queued hub snapshot.
func (h *Host) reconsiderMeshLocked() {
	public := h.mesh.eval.PublicNetID
	h.mesh.policyPaused = false
	if public == "" || !h.running {
		return
	}
	var hub *bridge.Status
	if h.bridgeMgr != nil && (h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant) {
		ms := h.bridgeMgr.Snapshot()
		h.mesh.policyPaused = trustedMeshPause(ms, public)
		if h.mesh.policyPaused {
			h.arb.Reset()
		} else if phoneInboundReady(ms) {
			hub = ms.Status
		} else if ms.Connected && ms.Status != nil {
			h.arb.Reset()
		}
	}
	h.mesh.eval = h.arb.Evaluate([]arbitrator.NetworkConfig{{ID: phoneMeshID, PublicNetID: public, RequireInboundTCP: true}}, hub)[0]
	h.lastDelegated = map[string]arbitrator.Evaluation{phoneMeshID: h.mesh.eval}
	h.applyMeshLocked()
}

// SetLANConfig overrides the landisc.Config used for Channel 3 foreground-only LAN mDNS
// advertising (intended for deterministic unit tests using loopback or ephemeral ports).
func (h *Host) SetLANConfig(cfg landisc.Config) {
	h.lanMu.Lock()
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
	h.lanMu.Unlock()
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
	h.lanMu.Lock()
	defer h.lanMu.Unlock()
	h.mu.Lock()
	active := h.running && h.foreground
	port := h.servicePortLocked()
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
	h.lanMu.Lock()
	defer h.lanMu.Unlock()
	h.mu.Lock()
	svc := h.lanSvc
	h.lanSvc = nil
	h.mu.Unlock()
	if svc != nil {
		_ = svc.Close()
	}
}

// reconcileAssistantNow requests fresh arbitration without waking a suspended manager.
func (h *Host) reconcileAssistantNow() {
	h.mu.Lock()
	mgr := h.bridgeMgr
	allowed := h.meshAwakeLocked()
	h.mu.Unlock()
	if mgr == nil || !allowed {
		return
	}
	mgr.TriggerArbitrate()
}

// phoneSnapshot keeps service ownership scoped to the address path that announced it.
func phoneSnapshot(ms bridge.ManagerSnapshot, delegated map[string]arbitrator.Evaluation) mesh.AssistantSnapshot {
	ms.Peers = bridge.SplitPeerPaths(ms.Peers)
	return mesh.AssistantSnapshotFromManager(ms, delegated)
}

// phoneListenFilter permits legacy v1 accept attempts without treating them as delegation evidence.
func phoneListenFilter(st bridge.Status) bool {
	return bridge.SupportsInboundTCP(st) || len(st.Capabilities) == 0 && bridge.DataplaneNeedsInboundForward(st)
}

// phoneInboundReady accepts a routed caller or an advertised, healthy virtual listener.
// InboundConfirmed only becomes true after the first accepted stream.
func phoneInboundReady(ms bridge.ManagerSnapshot) bool {
	return ms.Enabled && ms.Connected && ms.ServiceRegistered && ms.Status != nil && (ms.Status.CallerRouted || bridge.SupportsInboundTCP(*ms.Status) && ms.InboundError == nil && (ms.InboundListening || ms.InboundConfirmed))
}

// advertisingPathsLocked excludes retiring runners and unregistered hub paths from new connections.
func (h *Host) advertisingPathsLocked() (*bridge.Status, orchestrator.Instance) {
	var hub *bridge.Status
	var instance orchestrator.Instance
	if h.bridgeMgr != nil && (h.cfg.UseAppAssistant == nil || *h.cfg.UseAppAssistant) {
		ms := h.bridgeMgr.Snapshot()
		if phoneInboundReady(ms) {
			hub = ms.Status
			hub.ConnectedApps = nil
		}
	}
	if h.mesh.owner != nil {
		st := h.mesh.owner.Status(phoneMeshID)
		if st.Mode == orchestrator.Standalone && st.Phase == orchestrator.Running {
			instance = st.Instance
		}
	}
	return hub, instance
}

// assistantSnapVisibleEqual includes equal-size route and service replacements.
func assistantSnapVisibleEqual(a, b mesh.AssistantSnapshot) bool {
	if a.Enabled != b.Enabled ||
		a.Available != b.Available ||
		a.Status.Dataplane != b.Status.Dataplane ||
		a.Status.CallerRouted != b.Status.CallerRouted ||
		a.UserspaceMode != b.UserspaceMode ||
		a.AndroidNonVPN != b.AndroidNonVPN ||
		len(a.SharedNetworks) != len(b.SharedNetworks) ||
		!reflect.DeepEqual(a.Peers, b.Peers) || !reflect.DeepEqual(a.Delegated, b.Delegated) || !reflect.DeepEqual(a.Status.Capabilities, b.Status.Capabilities) {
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
