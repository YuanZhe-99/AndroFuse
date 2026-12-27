package gui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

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
// direct connections, TCP and UDP listeners on its OS-allocated dynamic port.
func (a *App) JoinNetwork(id string) {
	a.joinNetwork(id, true)
}

// joinNetwork distinguishes explicit joins from queued refreshes of existing networks.
func (a *App) joinNetwork(id string, explicit bool) {
	if explicit {
		a.setMeshIntent(id, true)
	}
	a.mu.Lock()
	epoch := a.meshEpoch[id]
	a.mu.Unlock()
	n, ok := a.network(id)
	if !ok || !n.Join || !a.currentMeshIntent(id, epoch, true) {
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
		mgr, _ := a.ensureBridgeManager()
		st := mgr.Status()
		if st == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
			st, _ = mgr.EnsureAwake(ctx)
			cancel()
		}
		a.rt.coreMu.Lock()
		arb := a.rt.assistantArb
		a.rt.coreMu.Unlock()
		if arb != nil && st != nil {
			evals := arb.Evaluate(a.builtInArbitratorConfigs(), st)
			idx := slices.IndexFunc(evals, func(ev arbitrator.Evaluation) bool {
				return ev.NetworkID == id && ev.PublicNetID == mesh.PublicNetID(n.NetworkName, secret)
			})
			if idx >= 0 && evals[idx].Decision == arbitrator.DelegatedToHub {
				release, _ := a.lockMeshChange(context.Background(), id)
				defer release()
				if !a.currentMeshIntent(id, epoch, true) {
					return
				}
				a.rt.coreMu.Lock()
				meshMgr := a.rt.meshMgr
				if a.rt.lastDelegated == nil {
					a.rt.lastDelegated = map[string]arbitrator.Evaluation{}
				}
				a.rt.lastDelegated[id] = evals[idx]
				a.rt.coreMu.Unlock()
				if meshMgr != nil {
					if err := a.stopMeshInstance(id, meshMgr); err != nil {
						a.meshStopFailed(id, err)
						return
					}
				}
				a.update(func() {
					if a.meshEpoch[id] != epoch {
						return
					}
					a.netViews[id] = netView{
						Delegated:       true,
						MatchedHubNetID: evals[idx].MatchedHubNetworkID,
					}
				})
				a.refreshTray()
				return
			}
		}
	}
	release, _ := a.lockMeshChange(context.Background(), id)
	defer release()
	a.startMeshLocked(id, epoch)
}

// startBuiltInNetwork resumes a formerly delegated instance only while still joined.
func (a *App) startBuiltInNetwork(id string) {
	release, _ := a.lockMeshChange(context.Background(), id)
	defer release()
	a.rt.coreMu.Lock()
	_, running := a.rt.meshCfgs[id]
	delegated := a.rt.lastDelegated[id].Decision == arbitrator.DelegatedToHub
	a.rt.coreMu.Unlock()
	if !running && !delegated {
		a.mu.Lock()
		epoch := a.meshEpoch[id]
		a.mu.Unlock()
		a.startMeshLocked(id, epoch)
	}
}

// startMeshLocked rechecks user intent after acquiring the network change lock.
func (a *App) startMeshLocked(id string, epoch uint64) {
	n, ok := a.network(id)
	if !ok || !a.currentMeshIntent(id, epoch, true) {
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
		port, err := companion.PickDynamicPort("", n.ListenPort)
		if err != nil {
			a.setNetErr(id, err.Error())
			return
		}
		n.ListenPort = port
		cfg.Listeners = []string{fmt.Sprintf("tcp://0.0.0.0:%d", port), fmt.Sprintf("udp://0.0.0.0:%d", port)}
	}
	a.rt.coreMu.Lock()
	if a.rt.lastDelegated[id].Decision == arbitrator.DelegatedToHub {
		a.rt.coreMu.Unlock()
		return
	}
	if old, ok := a.rt.meshCfgs[id]; ok {
		cfg.PortForwards = old.PortForwards // keep the Companion forwards across a restart
	}
	a.rt.coreMu.Unlock()
	err = startMeshForwards(mgr, cfg)
	a.rt.coreMu.Lock()
	stale := a.rt.meshMgr != mgr || a.rt.lastDelegated[id].Decision == arbitrator.DelegatedToHub
	a.rt.coreMu.Unlock()
	if stale || !a.currentMeshIntent(id, epoch, true) {
		if e := a.stopMeshInstance(id, mgr); e != nil {
			a.meshStopFailed(id, e)
		}
		return
	}
	if err != nil {
		err = errors.Join(err, a.stopMeshInstance(id, mgr))
	}
	status := mgr.Status(id)
	a.update(func() {
		if a.meshEpoch[id] != epoch {
			return
		}
		if i := a.netIndexLocked(id); i >= 0 {
			if err == nil && a.prefs.Mesh.Networks[i].ListenPort != n.ListenPort {
				a.prefs.Mesh.Networks[i].ListenPort = n.ListenPort
				a.savePrefs()
			}
		}
		v := a.netViews[id]
		v.Status = status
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

// stopMeshInstance removes a runtime entry only after a confirmed native stop.
func (a *App) stopMeshInstance(id string, mgr *mesh.Manager) error {
	if err := mgr.Stop(id); err != nil {
		return err
	}
	a.rt.coreMu.Lock()
	if a.rt.meshMgr == mgr {
		delete(a.rt.meshCfgs, id)
	}
	a.rt.coreMu.Unlock()
	return nil
}

// meshStopFailed retains ownership and makes a failed handoff visible.
func (a *App) meshStopFailed(id string, err error) {
	a.update(func() {
		v := a.netViews[id]
		v.Err = err.Error()
		v.Delegated = false
		v.MatchedHubNetID = ""
		a.netViews[id] = v
	})
}

// LeaveNetwork stops the network id and remembers it as not joined.
func (a *App) LeaveNetwork(id string) {
	epoch := a.setMeshIntent(id, false)
	release, _ := a.lockMeshChange(context.Background(), id)
	defer release()
	if !a.currentMeshIntent(id, epoch, false) {
		return
	}
	a.rt.coreMu.Lock()
	mgr := a.rt.meshMgr
	delete(a.rt.lastDelegated, id)
	a.rt.coreMu.Unlock()
	var err error
	if mgr != nil {
		err = a.stopMeshInstance(id, mgr)
	}
	a.update(func() {
		if a.meshEpoch[id] != epoch {
			return
		}
		v := netView{}
		if err != nil {
			v.Err = err.Error()
		}
		a.netViews[id] = v
	})
	a.refreshPeerDiscSnapshot()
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
			return errors.New(L.NetworkSaveFailed())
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
		go a.joinNetwork(rejoin, false)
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
			a.joinNetwork(id, false)
		}
	}()
}

// resumeNetworks joins the networks the user left joined, at launch.
func (a *App) resumeNetworks() {
	for _, n := range a.networks() {
		if n.Join {
			a.joinNetwork(n.ID, false)
		}
	}
}
