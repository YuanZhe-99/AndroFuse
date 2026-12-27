package gui

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// useAppAssistant reports whether connecting via EasyTier MyGo App Network Assistant is enabled
// (default true when unset).
func (a *App) useAppAssistant() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.Mesh == nil || a.prefs.Mesh.UseAppAssistant == nil || *a.prefs.Mesh.UseAppAssistant
}

// SetUseAppAssistant enables or disables EasyTier MyGo App Network Assistant integration,
// persisting gui.json and immediately updating bridge.Manager + duplicate-network arbitration.
func (a *App) SetUseAppAssistant(on bool) {
	a.update(func() {
		p := a.meshPrefsLocked()
		p.UseAppAssistant = &on
		a.savePrefs()
	})
	mgr, _ := a.ensureBridgeManager()
	mgr.SetEnabled(on)
	mgr.TriggerArbitrate()
}

// SetAssistantClient replaces the bridge client used by App (intended for deterministic tests
// exercising EasyTier MyGo OpWatch updates, arbitration, Tailscale peer resolution, and
// userspace forwarding).
func (a *App) SetAssistantClient(c *bridge.Client, opts arbitrator.Options) {
	a.rt.coreMu.Lock()
	oldMgr := a.rt.bridgeMgr
	oldFwd := a.rt.assistantFwd
	oldRel := a.rt.sessionActivityRelease
	oldPD := a.rt.peerDisc
	a.rt.bridgeMgr = nil
	a.rt.assistantFwd = nil
	a.rt.sessionActivityRelease = nil
	a.rt.peerDisc = nil
	a.rt.assistantClient = c
	a.rt.assistantArb = arbitrator.New(opts)
	a.rt.lastDelegated = map[string]arbitrator.Evaluation{}
	a.rt.coreMu.Unlock()

	if oldRel != nil {
		oldRel()
	}
	if oldMgr != nil {
		_ = oldMgr.Close()
	}
	if oldFwd != nil {
		oldFwd.Close()
	}
	if oldPD != nil {
		_ = oldPD.Close()
	}
}

// SetLANConfig overrides the Channel 3 landisc.Config used by peerdisc.Engine (intended for
// deterministic unit tests exercising LAN mDNS discovery over loopback or ephemeral ports).
func (a *App) SetLANConfig(cfg *landisc.Config) {
	var cp *landisc.Config
	if cfg != nil {
		c := *cfg
		cp = &c
	}
	a.rt.coreMu.Lock()
	oldPD := a.rt.peerDisc
	a.rt.peerDisc = nil
	a.rt.lanConfig = cp
	a.rt.coreMu.Unlock()
	if oldPD != nil {
		_ = oldPD.Close()
	}
}

// desktopServiceReg returns no dialable service for an outbound-only desktop.
func (a *App) desktopServiceReg() *bridge.ServiceRegistration { return nil }

// ensureBridgeManager lazily constructs the zero-polling event-driven bridge.Manager and
// companion BridgeForwarder for EasyTier MyGo integration.
func (a *App) ensureBridgeManager() (*bridge.Manager, *mesh.BridgeForwarder) {
	a.rt.coreMu.Lock()
	if a.rt.bridgeMgr != nil && a.rt.assistantFwd != nil {
		mgr, fwd := a.rt.bridgeMgr, a.rt.assistantFwd
		a.rt.coreMu.Unlock()
		return mgr, fwd
	}
	client := a.rt.assistantClient
	if client == nil {
		client = bridge.NewDefaultClient()
		a.rt.assistantClient = client
	}
	if a.rt.assistantArb == nil {
		a.rt.assistantArb = arbitrator.New(arbitrator.Options{})
	}
	arb := a.rt.assistantArb
	if a.rt.assistantFwd == nil {
		a.rt.assistantFwd = mesh.NewBridgeForwarder(client)
	}
	fwd := a.rt.assistantFwd
	if a.rt.lastDelegated == nil {
		a.rt.lastDelegated = map[string]arbitrator.Evaluation{}
	}
	a.rt.coreMu.Unlock()

	reg := a.desktopServiceReg()
	enabled := a.useAppAssistant()

	mgr := bridge.NewManager(bridge.ManagerConfig{
		Client:            client,
		AppID:             mesh.AssistantAppID,
		AppName:           mesh.AssistantAppName,
		Service:           reg,
		InitialForeground: a.desktopAssistantForeground(),
		IdleGrace:         -1,
		BackgroundPolicy:  bridge.BackgroundSuspend,
		Disabled:          !enabled,
		Arbitrate:         arb.ManagerHook(a.builtInArbitratorConfigs, a.applyDesktopArbitration),
		OnUpdate:          a.onBridgeManagerUpdate,
	})

	a.rt.coreMu.Lock()
	if a.rt.bridgeMgr != nil {
		existing := a.rt.bridgeMgr
		a.rt.coreMu.Unlock()
		_ = mgr.Close()
		return existing, fwd
	}
	a.rt.bridgeMgr = mgr
	a.rt.coreMu.Unlock()
	a.syncAssistantLease()
	return mgr, fwd
}

// startAssistantManager initializes the zero-polling event-driven bridge.Manager and waits
// briefly for the initial OpWatch snapshot on desktop startup.
func (a *App) startAssistantManager() {
	mgr, _ := a.ensureBridgeManager()
	if a.useAppAssistant() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = mgr.EnsureAwake(ctx)
		cancel()
	}
	mgr.TriggerArbitrate()
}

// assistantSnapshot returns the latest EasyTier MyGo App Network Assistant snapshot.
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

// networkCounts counts each shared network once even if several profiles delegate to it.
func networkCounts(nets []MeshNetwork, views map[string]netView, ast mesh.AssistantSnapshot) (total, up int) {
	shared := map[string]bool{}
	if ast.Enabled && ast.Available {
		for _, n := range ast.SharedNetworks {
			if n.Connected {
				shared[n.ID] = true
			}
		}
	}
	total, up = len(shared), len(shared)
	for _, n := range nets {
		v := views[n.ID]
		if n.Join && v.Delegated && shared[v.MatchedHubNetID] {
			continue
		}
		total++
		if n.Join && v.Status.Running {
			up++
		}
	}
	return total, up
}

// assistantSnapVisibleEqual compares topology without turning per-packet delay changes into UI events.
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
		if !slices.EqualFunc(px.Paths, py.Paths, func(a, b bridge.PeerPath) bool { a.RTTMs, b.RTTMs = 0, 0; return reflect.DeepEqual(a, b) }) {
			return false
		}
		px.Paths, py.Paths = nil, nil
		px.RTTMs, py.RTTMs = 0, 0
		if !reflect.DeepEqual(px, py) {
			return false
		}
	}
	return true
}

// reconcileAssistantNow wakes bridge.Manager and triggers one immediate arbitration pass.
func (a *App) reconcileAssistantNow() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a.reconcileAssistant(ctx)
}

// reconcileAssistant ensures bridge.Manager is awake (when enabled), synchronizes snapshot state,
// and runs duplicate-network arbitration on demand without any periodic polling ticker.
func (a *App) reconcileAssistant(ctx context.Context) {
	enabled := a.useAppAssistant()
	mgr, _ := a.ensureBridgeManager()
	mgr.SetEnabled(enabled)
	if enabled {
		_, _ = mgr.EnsureAwake(ctx)
	}
	mgr.TriggerArbitrate()
	a.onBridgeManagerUpdate(mgr.Snapshot())
}

// onBridgeManagerUpdate processes coalesced event-driven OpWatch updates from bridge.Manager,
// refreshes BridgeForwarder and peerdisc.Engine snapshots, and nudges paired phones whose overlay
// route just appeared or changed.
func (a *App) onBridgeManagerUpdate(ms bridge.ManagerSnapshot) {
	a.rt.coreMu.Lock()
	fwd := a.rt.assistantFwd
	delegated := make(map[string]arbitrator.Evaluation, len(a.rt.lastDelegated))
	for k, v := range a.rt.lastDelegated {
		delegated[k] = v
	}
	a.rt.coreMu.Unlock()

	snap := mesh.AssistantSnapshotFromManager(ms, delegated)
	a.mu.Lock()
	if fwd != nil {
		fwd.UpdateSnapshot(snap)
	}
	visibleChanged := !assistantSnapVisibleEqual(a.assistantSnap, snap)
	// The built-in directory changes independently of the Assistant. A lease
	// event can be the first observation after a native network became ready.
	rebuild := visibleChanged || len(a.netViews) != 0
	a.assistantSnap = snap
	a.mu.Unlock()

	if rebuild {
		a.refreshPeerDiscSnapshot()
		a.checkOverlayRouteTransitions(context.Background())
	}
	if visibleChanged {
		a.refreshViews()
		a.refreshTray()
	}
}

func (a *App) applyDesktopArbitration(evals []arbitrator.Evaluation) {
	delegatedMap := make(map[string]arbitrator.Evaluation, len(evals))
	for _, ev := range evals {
		delegatedMap[ev.NetworkID] = ev
	}

	var toStop []string
	var toResume []string
	visibleChanged := false

	a.mu.Lock()
	for _, ev := range evals {
		if i := a.netIndexLocked(ev.NetworkID); i < 0 || !a.prefs.Mesh.Networks[i].Join {
			delete(delegatedMap, ev.NetworkID)
			continue
		}
		delegated := ev.Decision == arbitrator.DelegatedToHub
		prev := a.netViews[ev.NetworkID]
		if prev.Delegated != delegated || prev.MatchedHubNetID != ev.MatchedHubNetworkID {
			visibleChanged = true
		}
		if delegated {
			v := prev
			v.Delegated = true
			v.MatchedHubNetID = ev.MatchedHubNetworkID
			v.Err = ""
			v.Status.Running = false
			a.netViews[ev.NetworkID] = v
			toStop = append(toStop, ev.NetworkID)
		} else if prev.Delegated {
			v := prev
			v.Delegated = false
			v.MatchedHubNetID = ""
			a.netViews[ev.NetworkID] = v
			toResume = append(toResume, ev.NetworkID)
		}
	}
	a.assistantSnap.Delegated = maps.Clone(delegatedMap)
	a.mu.Unlock()

	a.rt.coreMu.Lock()
	a.rt.lastDelegated = delegatedMap
	var actualResume []string
	for _, id := range toResume {
		if _, running := a.rt.meshCfgs[id]; !running {
			actualResume = append(actualResume, id)
		}
	}
	a.rt.coreMu.Unlock()

	for _, id := range toStop {
		release, _ := a.lockMeshChange(context.Background(), id)
		a.rt.coreMu.Lock()
		mgr := a.rt.meshMgr
		_, running := a.rt.meshCfgs[id]
		stop := running && a.rt.lastDelegated[id].Decision == arbitrator.DelegatedToHub
		a.rt.coreMu.Unlock()
		if mgr != nil && stop {
			if err := a.stopMeshInstance(id, mgr); err != nil {
				a.meshStopFailed(id, err)
			}
		}
		release()
	}
	for _, id := range actualResume {
		go a.startBuiltInNetwork(id)
	}
	if visibleChanged {
		a.refreshViews()
		a.refreshTray()
	}
}

// syncAssistantLease keeps active sessions independent of launcher visibility.
func (a *App) syncAssistantLease() {
	a.syncAssistantLeaseWith(func(m *bridge.Manager) func() { return m.AcquireActivity(mesh.LeaseReasonSession) })
}

// assistantLeaseWantedLocked requires App.mu. A screen lock can leave streams running.
func (a *App) assistantLeaseWantedLocked() bool {
	return len(a.sessions) > 0 && !a.desktop.sleeping && !a.quitting && !a.update_.Installing
}

// syncAssistantLeaseWith calls the manager outside both locks because acquisition can run callbacks.
func (a *App) syncAssistantLeaseWith(acquire func(*bridge.Manager) func()) {
	a.rt.coreMu.Lock()
	a.mu.Lock()
	active, epoch := a.assistantLeaseWantedLocked(), a.desktop.suspends
	a.mu.Unlock()
	mgr := a.rt.bridgeMgr
	rel := a.rt.sessionActivityRelease
	if !active {
		a.rt.sessionActivityRelease = nil
		a.rt.coreMu.Unlock()
		if rel != nil {
			rel()
		}
		return
	}
	if rel != nil || mgr == nil {
		a.rt.coreMu.Unlock()
		return
	}
	a.rt.coreMu.Unlock()

	newRel := acquire(mgr)
	a.rt.coreMu.Lock()
	a.mu.Lock()
	keep := a.rt.bridgeMgr == mgr && a.rt.sessionActivityRelease == nil && a.desktop.suspends == epoch && a.assistantLeaseWantedLocked()
	if keep {
		a.rt.sessionActivityRelease = newRel
	}
	a.mu.Unlock()
	a.rt.coreMu.Unlock()
	if !keep {
		newRel()
	}
}

func (a *App) stopAssistant() {
	a.rt.coreMu.Lock()
	rel := a.rt.sessionActivityRelease
	a.rt.sessionActivityRelease = nil
	mgr := a.rt.bridgeMgr
	a.rt.bridgeMgr = nil
	fwd := a.rt.assistantFwd
	a.rt.assistantFwd = nil
	pd := a.rt.peerDisc
	a.rt.peerDisc = nil
	a.rt.coreMu.Unlock()

	if rel != nil {
		rel()
	}
	if mgr != nil {
		_ = mgr.Close()
	}
	if fwd != nil {
		fwd.Close()
	}
	if pd != nil {
		_ = pd.Close()
	}
}
