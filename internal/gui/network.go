package gui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// maxNetworks is how many networks the desktop keeps (one EasyTier instance each, like Kyokai).
const maxNetworks = 8

// MeshNetwork is one EasyTier network kept in gui.json (Settings › Network). The secret is stored
// only sealed with DPAPI for the current Windows user (`INV-08`); Join remembers whether the user
// joined it, which is off until they switch it on (`INV-07`).
type MeshNetwork struct {
	ID           string   `json:"id"` // EasyTier instance name, "net-<hex>"
	Label        string   `json:"label,omitempty"`
	NetworkName  string   `json:"network_name"`
	Servers      []string `json:"servers,omitempty"`
	SealedSecret []byte   `json:"sealed_secret,omitempty"`
	Join         bool     `json:"join"`
	// ListenPort is this network's port for direct connections while Settings › Network accepts
	// them: a random high port chosen the first time and kept while it stays free.
	ListenPort int `json:"listen_port,omitempty"`
}

// shownName is what the interface calls a network.
func (n MeshNetwork) shownName() string {
	if n.Label != "" {
		return n.Label
	}
	return n.NetworkName
}

// MeshPrefs holds the desktop's networks and the settings shared by all of them.
type MeshPrefs struct {
	Networks []MeshNetwork `json:"networks,omitempty"`
	// Accept lets other devices connect directly to every joined network's ListenPort.
	Accept bool `json:"accept,omitempty"`
	// NoDirect never builds direct links (Settings › Network › Try direct connections, off).
	NoDirect     bool `json:"no_direct,omitempty"`
	LatencyFirst bool `json:"latency_first,omitempty"`
	// PairNetwork is the ID of the network a newly paired phone joins ("" for none).
	PairNetwork string `json:"pair_network,omitempty"`
	// DeviceID is this computer's canonical 16-hex unified NodeID (or legacy 8-hex id before upgrade).
	DeviceID string `json:"device_id,omitempty"`
	// LegacyDeviceID retains a pre-v0.4.0 8-hex DeviceID after in-place upgrade to unified NodeID.
	LegacyDeviceID string `json:"legacy_device_id,omitempty"`
	// UseAppAssistant enables EasyTier MyGo App Network Assistant integration (default true when nil).
	UseAppAssistant *bool `json:"use_app_assistant,omitempty"`

	// Legacy single network (before V3), migrated into Networks on load.
	On           bool   `json:"on,omitempty"`
	NetworkName  string `json:"network_name,omitempty"`
	Peer         string `json:"peer,omitempty"`
	SealedSecret []byte `json:"sealed_secret,omitempty"`
	ListenPort   int    `json:"listen_port,omitempty"`
}

// netView is what the UI shows about one network, refreshed in the background (pollNetworks).
type netView struct {
	Status          mesh.Status
	Info            mesh.Info
	Err             string // the last start error in words, when joining failed
	Delegated       bool   // true when EasyTier MyGo already owns this network (arbitrator)
	MatchedHubNetID string // EasyTier MyGo network ID managing this network while delegated
}

// newNetworkID returns a fresh EasyTier instance name.
func newNetworkID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "net-" + hex.EncodeToString(b[:])
}

// migrateMeshLocked turns a pre-V3 single network into the first entry of Networks; the caller
// holds a.mu.
func (a *App) migrateMeshLocked() {
	p := a.prefs.Mesh
	if p == nil || p.NetworkName == "" {
		return
	}
	n := MeshNetwork{ID: newNetworkID(), NetworkName: p.NetworkName, SealedSecret: p.SealedSecret, Join: p.On, ListenPort: p.ListenPort}
	if p.Peer != "" {
		n.Servers = []string{p.Peer}
	}
	p.Networks = append(p.Networks, n)
	if p.PairNetwork == "" {
		p.PairNetwork = n.ID
	}
	p.On, p.NetworkName, p.Peer, p.SealedSecret, p.ListenPort = false, "", "", nil, 0
	a.savePrefs()
}

// meshHostname is the EasyTier hostname this computer joins every network under: its unified
// 16-hex NodeID and Windows computer name trimmed safely to EasyTier's 32-byte UTF-8 limit.
func (a *App) meshHostname() string {
	name, _ := os.Hostname()
	return mesh.Hostname(mesh.KindPC, a.deviceID(), name)
}

// deviceID returns this computer's deterministic unified 16-hex NodeID from MyGo-Network/nodeid,
// upgrading any legacy 8-hex DeviceID in-place (preserving it in LegacyDeviceID) so phones and
// EasyTier MyGo identify this machine consistently across reinstalls.
func (a *App) deviceID() string {
	if id, err := mesh.LocalNodeID(); err == nil && !id.IsZero() {
		hexID := id.Hex()
		a.mu.Lock()
		p := a.meshPrefsLocked()
		if !strings.EqualFold(p.DeviceID, hexID) {
			if p.DeviceID != "" && !mesh.IsUnifiedNodeID(p.DeviceID) && p.LegacyDeviceID == "" {
				p.LegacyDeviceID = p.DeviceID
			}
			p.DeviceID = hexID
			a.savePrefs()
		}
		a.mu.Unlock()
		return hexID
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.meshPrefsLocked()
	if p.DeviceID == "" {
		seed := a.stateDir
		if seed == "" {
			seed = "androfuse-desktop-fallback"
		}
		p.DeviceID = nodeid.Derive("desktop", seed).Hex()
		a.savePrefs()
	}
	return p.DeviceID
}

// nodeIDFormatted returns this computer's unified 4x4 formatted NodeID ("xxxx xxxx xxxx xxxx").
func (a *App) nodeIDFormatted() string {
	return mesh.FormatNodeID(a.deviceID())
}

// useAppAssistant reports whether connecting via EasyTier MyGo App Network Assistant is enabled
// (default true when unset).
func (a *App) useAppAssistant() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.Mesh == nil || a.prefs.Mesh.UseAppAssistant == nil || *a.prefs.Mesh.UseAppAssistant
}

// SetUseAppAssistant enables or disables EasyTier MyGo App Network Assistant integration,
// persisting gui.json and immediately reconciling duplicate-network arbitration and bridge leases.
func (a *App) SetUseAppAssistant(on bool) {
	a.update(func() {
		p := a.meshPrefsLocked()
		p.UseAppAssistant = &on
		a.savePrefs()
	})
	go a.reconcileAssistantNow()
}

// SetAssistantClient replaces the bridge client used by App (intended for deterministic tests
// exercising EasyTier MyGo arbitration, Tailscale peer resolution, and userspace forwarding).
func (a *App) SetAssistantClient(c *bridge.Client, opts arbitrator.Options) {
	a.rt.coreMu.Lock()
	if a.rt.assistantFwd != nil {
		a.rt.assistantFwd.Close()
	}
	a.rt.assistant = mesh.NewAssistant(c, opts)
	a.rt.assistantFwd = mesh.NewBridgeForwarder(c)
	a.rt.coreMu.Unlock()
}

// ensureAssistant lazily initializes the EasyTier MyGo App Network Assistant and loopback forwarder.
func (a *App) ensureAssistant() (*mesh.Assistant, *mesh.BridgeForwarder) {
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	if a.rt.assistant == nil {
		a.rt.assistant = mesh.NewAssistant(nil, arbitrator.Options{})
	}
	if a.rt.assistantFwd == nil {
		a.rt.assistantFwd = mesh.NewBridgeForwarder(a.rt.assistant.Client())
	}
	return a.rt.assistant, a.rt.assistantFwd
}

// assistantSnapshot returns the latest polled EasyTier MyGo App Network Assistant snapshot.
func (a *App) assistantSnapshot() mesh.AssistantSnapshot {
	a.mu.Lock()
	snap := a.assistantSnap
	a.mu.Unlock()
	return snap
}

func (a *App) builtInArbitratorConfigs() []arbitrator.NetworkConfig {
	nets := a.networks()
	out := make([]arbitrator.NetworkConfig, 0, len(nets))
	for _, n := range nets {
		if !n.Join || strings.TrimSpace(n.NetworkName) == "" {
			continue
		}
		secret := ""
		if len(n.SealedSecret) > 0 {
			if raw, err := openSecret(n.SealedSecret); err == nil {
				secret = string(raw)
			}
		}
		out = append(out, arbitrator.NetworkConfig{
			ID:          n.ID,
			Name:        n.NetworkName,
			Secret:      secret,
			PublicNetID: mesh.PublicNetID(n.NetworkName, secret),
		})
	}
	return out
}

func assistantSnapVisibleEqual(x, y mesh.AssistantSnapshot) bool {
	if x.Enabled != y.Enabled ||
		x.Available != y.Available ||
		x.Status.Dataplane != y.Status.Dataplane ||
		x.Status.CallerRouted != y.Status.CallerRouted ||
		x.UserspaceMode != y.UserspaceMode ||
		x.AndroidNonVPN != y.AndroidNonVPN ||
		len(x.SharedNetworks) != len(y.SharedNetworks) ||
		len(x.Peers) != len(y.Peers) {
		return false
	}
	for i := range x.SharedNetworks {
		if x.SharedNetworks[i] != y.SharedNetworks[i] {
			return false
		}
	}
	for i := range x.Peers {
		px, py := x.Peers[i], y.Peers[i]
		if px.NodeID != py.NodeID || px.DisplayName != py.DisplayName || px.ScopedDomain != py.ScopedDomain ||
			!slices.Equal(px.IPv4s, py.IPv4s) || len(px.Services) != len(py.Services) {
			return false
		}
	}
	return true
}

// reconcileAssistantNow runs one bounded App Network Assistant probe and arbitration pass.
func (a *App) reconcileAssistantNow() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a.reconcileAssistant(ctx)
}

// reconcileAssistant queries EasyTier MyGo's bridge status/peers, maintains the desktop "androfuse"
// service registration and session lease, and arbitrates built-in EasyTier instances against
// active EasyTier MyGo networks with a 3-second disconnect debounce.
func (a *App) reconcileAssistant(ctx context.Context) {
	enabled := a.useAppAssistant()
	ast, fwd := a.ensureAssistant()
	configs := a.builtInArbitratorConfigs()
	snap, debouncePending := ast.Probe(ctx, enabled, configs)

	if snap.Available {
		fwd.UpdateStatus(snap.Status)
	} else {
		fwd.Reset()
	}

	var toStop []string
	var toResume []string
	visibleChanged := false

	a.mu.Lock()
	if !assistantSnapVisibleEqual(a.assistantSnap, snap) {
		visibleChanged = true
	}
	a.assistantSnap = snap

	for _, cfg := range configs {
		ev, ok := snap.Delegated[cfg.ID]
		delegated := ok && ev.Decision == arbitrator.DelegatedToHub
		prev := a.netViews[cfg.ID]
		if prev.Delegated != delegated || prev.MatchedHubNetID != ev.MatchedHubNetworkID {
			visibleChanged = true
		}
		if delegated {
			v := prev
			v.Delegated = true
			v.MatchedHubNetID = ev.MatchedHubNetworkID
			v.Err = ""
			v.Status.Running = false
			a.netViews[cfg.ID] = v
			toStop = append(toStop, cfg.ID)
		} else {
			if prev.Delegated {
				v := prev
				v.Delegated = false
				v.MatchedHubNetID = ""
				a.netViews[cfg.ID] = v
				toResume = append(toResume, cfg.ID)
			}
		}
	}
	a.mu.Unlock()

	a.rt.coreMu.Lock()
	if debouncePending {
		if a.rt.assistantDebounce != nil {
			a.rt.assistantDebounce.Stop()
		}
		a.rt.assistantDebounce = time.AfterFunc(arbitrator.DefaultDisconnectDebounce+150*time.Millisecond, func() {
			go a.reconcileAssistantNow()
		})
	} else if a.rt.assistantDebounce != nil {
		a.rt.assistantDebounce.Stop()
		a.rt.assistantDebounce = nil
	}
	mgr := a.rt.meshMgr
	var actualStop []string
	for _, id := range toStop {
		if _, running := a.rt.meshCfgs[id]; running {
			delete(a.rt.meshCfgs, id)
			actualStop = append(actualStop, id)
		}
	}
	var actualResume []string
	for _, id := range toResume {
		if _, running := a.rt.meshCfgs[id]; !running {
			actualResume = append(actualResume, id)
		}
	}
	a.rt.coreMu.Unlock()

	if mgr != nil {
		for _, id := range actualStop {
			_ = mgr.Stop(id)
		}
	}
	for _, id := range actualResume {
		go a.startBuiltInNetwork(id)
	}

	if enabled && snap.Available {
		a.ensureAssistantService(ctx, ast)
		a.syncAssistantLease()
	} else {
		a.closeAssistantSessions()
	}

	if visibleChanged {
		a.refreshViews()
		a.refreshTray()
	}
}

func (a *App) ensureAssistantService(ctx context.Context, ast *mesh.Assistant) {
	devID := a.deviceID()
	host, _ := os.Hostname()
	port := uint16(companion.DevicePorts(devID)[0])
	a.mu.Lock()
	if a.prefs.Mesh != nil {
		for _, n := range a.prefs.Mesh.Networks {
			if n.Join && n.ListenPort >= companion.PortMin && n.ListenPort <= companion.PortMax {
				port = uint16(n.ListenPort)
				break
			}
		}
	}
	a.mu.Unlock()

	a.rt.coreMu.Lock()
	svc := a.rt.assistantSvc
	need := svc == nil || a.rt.assistantSvcID != devID
	if !need {
		select {
		case <-svc.Done():
			need = true
		default:
		}
	}
	a.rt.coreMu.Unlock()
	if !need {
		return
	}
	if svc != nil {
		_ = svc.Close()
	}
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	newSvc, err := ast.RegisterService(rctx, port, mesh.KindPC, devID, host)
	cancel()
	a.rt.coreMu.Lock()
	if err == nil {
		a.rt.assistantSvc = newSvc
		a.rt.assistantSvcID = devID
	} else {
		a.rt.assistantSvc = nil
		a.rt.assistantSvcID = ""
	}
	a.rt.coreMu.Unlock()
}

// syncAssistantLease acquires an "androfuse-session" lease on EasyTier MyGo while one or more
// desktop streaming sessions (DeX, mirror, app window, camera) are active and releases it once idle.
func (a *App) syncAssistantLease() {
	a.mu.Lock()
	active := len(a.sessions) > 0
	avail := a.assistantSnap.Enabled && a.assistantSnap.Available
	a.mu.Unlock()

	a.rt.coreMu.Lock()
	ast := a.rt.assistant
	lease := a.rt.assistantLease
	leaseDead := false
	if lease != nil {
		select {
		case <-lease.Done():
			leaseDead = true
		default:
		}
	}
	a.rt.coreMu.Unlock()

	if !active || !avail || ast == nil {
		if lease != nil {
			_ = lease.Close()
			a.rt.coreMu.Lock()
			if a.rt.assistantLease == lease {
				a.rt.assistantLease = nil
			}
			a.rt.coreMu.Unlock()
		}
		return
	}
	if lease != nil && !leaseDead {
		return
	}
	if lease != nil {
		_ = lease.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	newLease, err := ast.AcquireLease(ctx, mesh.LeaseReasonSession)
	cancel()
	a.rt.coreMu.Lock()
	if err == nil {
		a.rt.assistantLease = newLease
	} else if a.rt.assistantLease == lease {
		a.rt.assistantLease = nil
	}
	a.rt.coreMu.Unlock()
}

func (a *App) closeAssistantSessions() {
	a.rt.coreMu.Lock()
	svc := a.rt.assistantSvc
	a.rt.assistantSvc = nil
	a.rt.assistantSvcID = ""
	lease := a.rt.assistantLease
	a.rt.assistantLease = nil
	a.rt.coreMu.Unlock()
	if svc != nil {
		_ = svc.Close()
	}
	if lease != nil {
		_ = lease.Close()
	}
}

func (a *App) stopAssistant() {
	a.closeAssistantSessions()
	a.rt.coreMu.Lock()
	if a.rt.assistantDebounce != nil {
		a.rt.assistantDebounce.Stop()
		a.rt.assistantDebounce = nil
	}
	fwd := a.rt.assistantFwd
	a.rt.assistantFwd = nil
	a.rt.coreMu.Unlock()
	if fwd != nil {
		fwd.Close()
	}
}

// assistantPhoneFor resolves paired phone b on EasyTier MyGo's EasyTier and Tailscale networks
// by canonical NodeID (falling back to the device ID parsed from b.MeshHost).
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
	for _, p := range companion.DevicePorts(nodeID) {
		if !slices.Contains(fallbackPorts, p) {
			fallbackPorts = append(fallbackPorts, p)
		}
	}
	return a.assistantSnapshot().ResolvePhoneByNodeID(nodeID, fallbackPorts...)
}

// assistantTargetAddr returns a TCP dial address for an EasyTier MyGo overlay target ("host:port").
// When EasyTier MyGo runs in userspace SOCKS5 / non-VPN mode (CallerRouted == false) or target
// is an overlay domain (such as *.mygo.internal or *.ts.net), it maps target onto a reusable
// local 127.0.0.1:<ephemeral> loopback forwarder backed by MyGo-Network/dialer + bridge.OpenSOCKS5.
func (a *App) assistantTargetAddr(target string) (string, error) {
	snap := a.assistantSnapshot()
	if !snap.Enabled || !snap.Available {
		return "", errors.New(L.CompanionNoRoute())
	}
	_, fwd := a.ensureAssistant()
	fwd.UpdateStatus(snap.Status)
	if snap.UserspaceMode || netaddr.IsHostname(target) {
		return fwd.Forward(target)
	}
	return target, nil
}

// meshPrefsLocked returns the network settings, creating them; the caller holds a.mu.
func (a *App) meshPrefsLocked() *MeshPrefs {
	if a.prefs.Mesh == nil {
		a.prefs.Mesh = &MeshPrefs{}
	}
	return a.prefs.Mesh
}

// networks returns a copy of the kept networks.
func (a *App) networks() []MeshNetwork {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.prefs.Mesh == nil {
		return nil
	}
	return slices.Clone(a.prefs.Mesh.Networks)
}

// network returns the kept network id.
func (a *App) network(id string) (MeshNetwork, bool) {
	for _, n := range a.networks() {
		if n.ID == id {
			return n, true
		}
	}
	return MeshNetwork{}, false
}

// ensureMeshMgr returns the mesh manager, loading the core on first use.
func (a *App) ensureMeshMgr() (*mesh.Manager, error) {
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	lib, err := a.ensureCoreLocked()
	if err != nil {
		return nil, err
	}
	if a.rt.meshMgr == nil {
		a.rt.meshMgr = mesh.NewManager(lib)
		a.rt.meshCfgs = map[string]mesh.Config{}
	}
	return a.rt.meshMgr, nil
}

// JoinNetwork starts the network id (the Join switch) and remembers it as joined. When EasyTier
// MyGo already manages the matching network (`arbitrator.DelegatedToHub`), the built-in engine
// stays paused to avoid duplicate P2P tunnels.
// Side effects: opens outbound connections to its servers and, while Settings › Network accepts
// direct connections, TCP and UDP listeners on its random high port (see companion.PickPort).
func (a *App) JoinNetwork(id string) {
	n, ok := a.network(id)
	if !ok {
		return
	}
	secret := ""
	if len(n.SealedSecret) > 0 {
		b, err := openSecret(n.SealedSecret)
		if err != nil {
			a.setNetErr(id, err.Error())
			return
		}
		secret = string(b)
	}
	if a.useAppAssistant() {
		ast, _ := a.ensureAssistant()
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		snap, _ := ast.Probe(ctx, true, []arbitrator.NetworkConfig{{
			ID:          n.ID,
			Name:        n.NetworkName,
			Secret:      secret,
			PublicNetID: mesh.PublicNetID(n.NetworkName, secret),
		}})
		cancel()
		if ev, matched := snap.Delegated[n.ID]; matched && ev.Decision == arbitrator.DelegatedToHub {
			a.rt.coreMu.Lock()
			mgr := a.rt.meshMgr
			delete(a.rt.meshCfgs, id)
			a.rt.coreMu.Unlock()
			if mgr != nil {
				_ = mgr.Stop(id)
			}
			a.update(func() {
				if i := a.netIndexLocked(id); i >= 0 {
					a.prefs.Mesh.Networks[i].Join = true
					a.savePrefs()
				}
				a.assistantSnap = snap
				a.netViews[id] = netView{
					Delegated:       true,
					MatchedHubNetID: ev.MatchedHubNetworkID,
				}
			})
			a.refreshTray()
			return
		}
	}
	a.startBuiltInNetwork(id)
}

// startBuiltInNetwork starts the embedded androfuse-core EasyTier instance for network id.
func (a *App) startBuiltInNetwork(id string) {
	n, ok := a.network(id)
	if !ok {
		return
	}
	mgr, err := a.ensureMeshMgr()
	if err != nil {
		a.setNetErr(id, err.Error())
		return
	}
	secret := ""
	if len(n.SealedSecret) > 0 {
		b, err := openSecret(n.SealedSecret)
		if err != nil {
			a.setNetErr(id, err.Error())
			return
		}
		secret = string(b)
	}
	a.mu.Lock()
	p := *a.meshPrefsLocked()
	a.mu.Unlock()
	cfg := mesh.Config{Instance: n.ID, Enabled: true, NetworkName: n.NetworkName, NetworkSecret: secret, DeviceName: a.meshHostname(),
		Peers: n.Servers, DisableP2P: p.NoDirect, LatencyFirst: p.LatencyFirst}
	if p.Accept {
		port, err := companion.PickPort(n.ListenPort)
		if err != nil {
			a.setNetErr(id, err.Error())
			return
		}
		n.ListenPort = port
		cfg.Listeners = []string{fmt.Sprintf("tcp://0.0.0.0:%d", port), fmt.Sprintf("udp://0.0.0.0:%d", port)}
	}
	a.rt.coreMu.Lock()
	if old, ok := a.rt.meshCfgs[id]; ok {
		cfg.PortForwards = old.PortForwards // keep the Companion forwards across a restart
	}
	a.rt.coreMu.Unlock()
	err = mgr.Start(cfg)
	a.update(func() {
		if i := a.netIndexLocked(id); i >= 0 {
			a.prefs.Mesh.Networks[i].Join = true
			a.prefs.Mesh.Networks[i].ListenPort = n.ListenPort
			a.savePrefs()
		}
		v := a.netViews[id]
		v.Status = mgr.Status(id)
		v.Delegated = false
		v.MatchedHubNetID = ""
		v.Err = ""
		if err != nil {
			v.Err = err.Error()
		}
		a.netViews[id] = v
	})
	if err == nil {
		a.rt.coreMu.Lock()
		a.rt.meshCfgs[id] = cfg
		a.rt.coreMu.Unlock()
	}
	a.refreshTray()
}

// LeaveNetwork stops the network id and remembers it as not joined.
func (a *App) LeaveNetwork(id string) {
	a.rt.coreMu.Lock()
	mgr := a.rt.meshMgr
	delete(a.rt.meshCfgs, id)
	a.rt.coreMu.Unlock()
	var err error
	if mgr != nil {
		err = mgr.Stop(id)
	}
	a.update(func() {
		if i := a.netIndexLocked(id); i >= 0 {
			a.prefs.Mesh.Networks[i].Join = false
			a.savePrefs()
		}
		v := netView{}
		if err != nil {
			v.Err = err.Error()
		}
		a.netViews[id] = v
	})
	a.refreshTray()
}

// netIndexLocked returns the index of network id, or -1; the caller holds a.mu.
func (a *App) netIndexLocked(id string) int {
	if a.prefs.Mesh == nil {
		return -1
	}
	return slices.IndexFunc(a.prefs.Mesh.Networks, func(n MeshNetwork) bool { return n.ID == id })
}

func (a *App) setNetErr(id, msg string) {
	a.update(func() {
		v := a.netViews[id]
		v.Err = msg
		a.netViews[id] = v
	})
}

// netForm is the Add network / Edit form under a network's row.
type netForm struct {
	ID          string // "" while adding
	Label       string
	NetworkName string
	Servers     string // one URL per line
	Secret      string // write-only: empty keeps the stored secret
}

// weakSecret reports whether a network secret is too short to keep strangers out.
func weakSecret(s string) bool { return s != "" && len([]rune(s)) < 12 }

// SaveNetwork adds or updates a network from the form.
// Returns: a sentence for the form when the settings cannot be saved.
// Side effects: saves gui.json (the secret sealed with DPAPI); a joined network restarts with them.
func (a *App) SaveNetwork(f netForm) error {
	name := strings.TrimSpace(f.NetworkName)
	if name == "" {
		return errors.New(L.NetNameRequired())
	}
	var servers []string
	for _, l := range strings.Split(f.Servers, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if !strings.Contains(l, "://") {
			return errors.New(L.NetServerInvalid(l))
		}
		servers = append(servers, l)
	}
	var sealed []byte
	if f.Secret != "" {
		s, err := sealSecret([]byte(f.Secret))
		if err != nil {
			return err
		}
		sealed = s
	}
	rejoin := ""
	var saveErr error
	a.update(func() {
		p := a.meshPrefsLocked()
		i := a.netIndexLocked(f.ID)
		if i < 0 {
			if len(p.Networks) >= maxNetworks {
				saveErr = errors.New(L.NetTooMany(maxNetworks))
				return
			}
			if f.Secret == "" {
				saveErr = errors.New(L.NetSecretRequired())
				return
			}
			p.Networks = append(p.Networks, MeshNetwork{ID: newNetworkID()})
			i = len(p.Networks) - 1
			if p.PairNetwork == "" {
				p.PairNetwork = p.Networks[i].ID
			}
		}
		n := &p.Networks[i]
		n.Label, n.NetworkName, n.Servers = strings.TrimSpace(f.Label), name, servers
		if sealed != nil {
			n.SealedSecret = sealed
		}
		a.savePrefs()
		if n.Join {
			rejoin = n.ID
		}
	})
	if saveErr != nil {
		return saveErr
	}
	if rejoin != "" {
		go a.JoinNetwork(rejoin)
	}
	return nil
}

// RemoveNetwork leaves the network id and forgets its servers, name and secret.
func (a *App) RemoveNetwork(id string) {
	a.LeaveNetwork(id)
	a.update(func() {
		p := a.meshPrefsLocked()
		if i := a.netIndexLocked(id); i >= 0 {
			p.Networks = slices.Delete(p.Networks, i, i+1)
		}
		if p.PairNetwork == id {
			p.PairNetwork = ""
			if len(p.Networks) > 0 {
				p.PairNetwork = p.Networks[0].ID
			}
		}
		delete(a.netViews, id)
		a.savePrefs()
	})
}

// SetNetworkOptions applies the settings shared by every network and restarts the joined ones.
func (a *App) SetNetworkOptions(fn func(p *MeshPrefs)) {
	var joined []string
	a.update(func() {
		p := a.meshPrefsLocked()
		fn(p)
		a.savePrefs()
		for _, n := range p.Networks {
			if n.Join {
				joined = append(joined, n.ID)
			}
		}
	})
	go func() {
		for _, id := range joined {
			a.JoinNetwork(id)
		}
	}()
}

// resumeNetworks joins the networks the user left joined, at launch.
func (a *App) resumeNetworks() {
	for _, n := range a.networks() {
		if n.Join {
			a.JoinNetwork(n.ID)
		}
	}
}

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

// pollNetworks refreshes EasyTier MyGo App Network Assistant state, proxy-clean local LAN
// endpoints, and any joined built-in EasyTier networks every few seconds while AndroFuse runs,
// so Home, Settings › Network, and the tray stay current without asking the core per frame.
func (a *App) pollNetworks(ctx context.Context) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	present := map[string]bool{}      // paired phones seen in a network at the last poll
	lastRoutes := map[string]string{} // per-phone mesh/assistant route key to detect 5G <-> Wi-Fi shifts promptly
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}

		// 1. Reconcile EasyTier MyGo App Network Assistant & duplicate-network arbitration.
		a.reconcileAssistant(ctx)

		// 2. Refresh proxy-clean detected local addresses (LAN IPv4, .local, *.ts.net, *.et.net,
		// *.mygo.internal, plus active built-in EasyTier virtual IPv4s).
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

		// 3. Poll running built-in EasyTier instances (if any).
		a.rt.coreMu.Lock()
		mgr := a.rt.meshMgr
		ids := make([]string, 0, len(a.rt.meshCfgs))
		for id := range a.rt.meshCfgs {
			ids = append(ids, id)
		}
		a.rt.coreMu.Unlock()
		if mgr != nil && len(ids) > 0 {
			views := make(map[string]netView, len(ids))
			for _, id := range ids {
				v := netView{Status: mgr.Status(id)}
				v.Info, _ = mgr.Info(id)
				views[id] = v
			}
			visibleChanged := false
			a.mu.Lock()
			for id, v := range views {
				prev, had := a.netViews[id]
				v.Err = prev.Err
				v.Delegated = prev.Delegated
				v.MatchedHubNetID = prev.MatchedHubNetID
				if v.Status.Running {
					v.Err = ""
				}
				if !had || !netViewVisibleEqual(prev, v) {
					visibleChanged = true
				}
				a.netViews[id] = v
			}
			a.mu.Unlock()
			if visibleChanged {
				a.refreshViews()
			}
		}

		// A paired phone that just appeared in EasyTier MyGo or a built-in network, or switched
		// routes (e.g. 5G <-> Wi-Fi), triggers an immediate device scan & reconnect check.
		now := map[string]bool{}
		routesNow := map[string]string{}
		var nudge []RememberedDevice
		changed := false
		for _, r := range a.rememberedList() {
			if way, in := a.networkWay(r); in {
				now[r.HardwareHash] = true
				direct, _, _ := a.peerRouteInfo(r.Companion)
				sig := fmt.Sprintf("%v|%s", direct, way)
				routesNow[r.HardwareHash] = sig
				if !present[r.HardwareHash] || lastRoutes[r.HardwareHash] != sig {
					changed = true
					nudge = append(nudge, r)
				}
			}
		}
		present = now
		lastRoutes = routesNow
		if changed {
			a.RefreshDevices()
			for _, r := range nudge {
				r := r
				go a.checkCompanionHealthOnce(ctx, r)
			}
		}
	}
}

// peerRouteInfo reports whether b is reachable on EasyTier MyGo (EasyTier/Tailscale) or a
// running built-in EasyTier network, along with whether the path is direct and its RTT in ms.
func (a *App) peerRouteInfo(b *CompanionBinding) (direct bool, latencyMs float64, ok bool) {
	if b == nil {
		return false, 0, false
	}
	if ap, found := a.assistantPhoneFor(*b); found {
		return true, float64(ap.RTTMs), true
	}
	return a.meshPeerRoute(b.MeshHost)
}

// meshPeerRoute reports whether hostname is in a running network (including EasyTier MyGo
// peers matched by unified NodeID) along with whether its route is direct and its RTT in ms.
func (a *App) meshPeerRoute(hostname string) (direct bool, latencyMs float64, ok bool) {
	if hostname == "" {
		return false, 0, false
	}
	if _, devID, _, parsed := mesh.ParseHostname(hostname); parsed && mesh.IsUnifiedNodeID(devID) {
		if ap, found := a.assistantSnapshot().ResolvePhoneByNodeID(devID); found {
			return true, float64(ap.RTTMs), true
		}
	} else if mesh.IsUnifiedNodeID(hostname) {
		if ap, found := a.assistantSnapshot().ResolvePhoneByNodeID(hostname); found {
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
		}
	}
	return false, 0, false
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

// meshForwards returns loopback ports that reach ip at each of ports through network id, adding
// the missing forwards with a single restart of that network's instance.
func (a *App) meshForwards(id, ip string, ports []int) ([]int, error) {
	a.rt.coreMu.Lock()
	mgr := a.rt.meshMgr
	cfg, ok := a.rt.meshCfgs[id]
	a.rt.coreMu.Unlock()
	if mgr == nil || !ok {
		return nil, errors.New(L.CompanionNoRoute())
	}
	locals := make([]int, len(ports))
	added := false
	cfg.PortForwards = slices.Clone(cfg.PortForwards)
	for i, port := range ports {
		for _, pf := range cfg.PortForwards {
			if pf.RemoteHost == ip && pf.RemotePort == port {
				locals[i] = pf.LocalPort
			}
		}
		if locals[i] != 0 {
			continue
		}
		local, err := companion.PickPort(0)
		if err != nil {
			return nil, err
		}
		cfg.PortForwards = append(cfg.PortForwards, mesh.PortForward{LocalPort: local, RemoteHost: ip, RemotePort: port})
		locals[i], added = local, true
	}
	if !added {
		return locals, nil
	}
	if err := mgr.Start(cfg); err != nil {
		return nil, err
	}
	a.rt.coreMu.Lock()
	a.rt.meshCfgs[id] = cfg
	a.rt.coreMu.Unlock()
	return locals, nil
}

// localDetectedAddresses returns this PC's cached proxy-clean detected local addresses
// (LAN IPv4, .local, *.ts.net, *.et.net, *.mygo.internal) for self-filtering and UI chips.
func (a *App) localDetectedAddresses() []string {
	a.mu.Lock()
	cached := slices.Clone(a.localLANAddrs)
	a.mu.Unlock()
	if len(cached) > 0 {
		return cached
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	return a.detectLocalAddresses(ctx)
}

// detectLocalAddresses queries MyGo-Network/netaddr alongside active EasyTier MyGo and built-in
// EasyTier status to collect proxy-clean local addresses free of Fake-IPs, Hyper-V switches,
// Fusion sentinels, and bare DNS zone suffixes.
func (a *App) detectLocalAddresses(ctx context.Context) []string {
	snap := a.assistantSnapshot()
	var hubStatus *bridge.Status
	if snap.Enabled && snap.Available {
		cp := snap.Status
		hubStatus = &cp
	}
	var builtInIPs []string
	a.mu.Lock()
	for _, v := range a.netViews {
		if v.Status.Running && v.Info.IPv4 != "" {
			builtInIPs = append(builtInIPs, v.Info.IPv4)
		}
	}
	a.mu.Unlock()
	return mesh.DetectLocalAddresses(ctx, hubStatus, builtInIPs...)
}

// advertisedLocalEndpoints returns proxy-clean `host:port` endpoints for this desktop, shared
// strictly inside authenticated Companion AuthRequest frames.
func (a *App) advertisedLocalEndpoints() []string {
	port := companion.DevicePorts(a.deviceID())[0]
	a.mu.Lock()
	if a.prefs.Mesh != nil {
		for _, n := range a.prefs.Mesh.Networks {
			if n.Join && n.ListenPort >= companion.PortMin && n.ListenPort <= companion.PortMax {
				port = n.ListenPort
				break
			}
		}
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	snap := a.assistantSnapshot()
	var hubStatus *bridge.Status
	if snap.Enabled && snap.Available {
		cp := snap.Status
		hubStatus = &cp
	}
	var builtInIPs []string
	a.mu.Lock()
	for _, v := range a.netViews {
		if v.Status.Running && v.Info.IPv4 != "" {
			builtInIPs = append(builtInIPs, v.Info.IPv4)
		}
	}
	a.mu.Unlock()
	return mesh.DetectAdvertisedEndpoints(ctx, port, hubStatus, builtInIPs...)
}

// pairNetworkConfig returns the running network a newly paired phone joins, with its secret.
func (a *App) pairNetworkConfig() (mesh.Config, bool) {
	a.mu.Lock()
	id := ""
	if a.prefs.Mesh != nil {
		id = a.prefs.Mesh.PairNetwork
	}
	a.mu.Unlock()
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	cfg, ok := a.rt.meshCfgs[id]
	return cfg, ok && cfg.NetworkName != ""
}

// pairNetworkName is the shown name of the network a newly paired phone would join, or "" when
// that network is not joined.
func (a *App) pairNetworkName() string {
	cfg, ok := a.pairNetworkConfig()
	if !ok {
		return ""
	}
	if n, found := a.network(cfg.Instance); found {
		return n.shownName()
	}
	return cfg.NetworkName
}
