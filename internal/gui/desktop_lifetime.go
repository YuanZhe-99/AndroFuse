package gui

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// desktopLifetime records native events under App.mu, even during an update rollback.
type desktopLifetime struct {
	visible          map[*mygo.Window]bool
	locked, sleeping bool
	suspends         uint64
	changed          chan struct{}
	scanCancel       context.CancelFunc
	scanDone         chan struct{}
}

// desktopDemand separates presentation work from unattended transport ownership.
type desktopDemand struct {
	interactive, sessions, joined, reconnect, paired bool
	sleeping                                         bool
	suspends                                         uint64
	expires                                          time.Time
}

// desktopDemandLocked treats screen lock like hiding all surfaces. Only suspend overrides sessions.
func (a *App) desktopDemandLocked() desktopDemand {
	d := desktopDemand{sleeping: a.desktop.sleeping, suspends: a.desktop.suspends}
	if d.sleeping || a.quitting || a.update_.Installing {
		return d
	}
	d.interactive = (!a.desktop.locked && len(a.desktop.visible) > 0) || a.shortcut != "" || a.pendingOpen != nil
	if a.mcpStatus.Enabled && time.Now().Before(a.mcpStatus.ExpiresAt) {
		d.interactive = true
		d.expires = a.mcpStatus.ExpiresAt
	}
	// A new session while the launcher is open must not restart a device scan.
	d.sessions = !d.interactive && (len(a.sessions) > 0 || a.micUplinkActive)
	if a.prefs.Mesh != nil {
		for _, n := range a.prefs.Mesh.Networks {
			d.joined = d.joined || n.Join
		}
	}
	if !d.interactive {
		for _, r := range a.remembered {
			d.reconnect = d.reconnect || r.AutoReconnect
			d.paired = d.paired || r.Companion != nil && (r.AutoReconnect || a.sharing[r.HardwareHash].SyncNotices)
		}
	}
	return d
}

// assistant reports when a watch is needed for discovery or duplicate network arbitration.
func (d desktopDemand) assistant() bool {
	return d.interactive || d.joined || d.paired || d.sessions
}

// desktopAssistantForeground also supports standalone managers without a desktop event loop.
func (a *App) desktopAssistantForeground() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.desktop.sleeping && !a.quitting && !a.update_.Installing && (a.desktop.changed == nil || a.desktopDemandLocked().assistant())
}

// desktopLANWanted limits local address presentation to visible surfaces.
func (a *App) desktopLANWanted() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.desktop.sleeping && !a.desktop.locked && len(a.desktop.visible) > 0
}

// desktopHealthWanted limits hidden probes to phones with an actual background consumer.
func (a *App) desktopHealthWanted(r RememberedDevice) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.desktop.sleeping || a.quitting || a.update_.Installing {
		return false
	}
	if a.desktop.changed == nil || r.AutoReconnect || a.sharing[r.HardwareHash].SyncNotices || a.desktopDemandLocked().interactive || (a.micUplinkActive && a.compHash == r.HardwareHash) {
		return true
	}
	for _, sw := range a.sessions {
		if sw.spec.DeviceKey == r.HardwareHash {
			return true
		}
	}
	return false
}

// desktopChangedLocked coalesces notifications without waiting on a worker from the UI thread.
func (a *App) desktopChangedLocked() {
	select {
	case a.desktop.changed <- struct{}{}:
	default:
	}
}

// observeDesktopWindow tracks each launcher and flyout independently through native close.
func (a *App) observeDesktopWindow(w *mygo.Window) {
	set := func(visible bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if visible == a.desktop.visible[w] {
			return
		}
		if visible {
			if a.desktop.visible == nil {
				a.desktop.visible = make(map[*mygo.Window]bool)
			}
			a.desktop.visible[w] = true
		} else {
			delete(a.desktop.visible, w)
		}
		a.desktopChangedLocked()
	}
	refresh := func() { set(w.IsVisible() && !w.IsMinimized()) }
	hide := func() { set(false) }
	w.OnShow(refresh)
	w.OnRestore(refresh)
	w.OnMinimize(hide)
	w.OnHide(hide)
	w.OnClosed(hide)
	refresh()
}

// observeDesktopPower keeps power events attached across failed installs and detaches on exit.
func (a *App) observeDesktopPower() {
	lock := func(on bool) {
		a.mu.Lock()
		a.desktop.locked = on
		a.desktopChangedLocked()
		a.mu.Unlock()
	}
	off := []func(){
		mygo.Power.OnLockScreen(func() { lock(true) }), mygo.Power.OnUnlockScreen(func() { lock(false) }),
		mygo.Power.OnSuspend(func() { a.setDesktopSleep(true) }), mygo.Power.OnResume(func() { a.setDesktopSleep(false) }),
	}
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		for _, detach := range off {
			detach()
		}
	})
}

// setDesktopSleep remembers even a suspend/resume pair delivered before the supervisor runs.
func (a *App) setDesktopSleep(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.desktop.sleeping == on {
		return
	}
	a.desktop.sleeping = on
	if on {
		a.desktop.suspends++
		if a.desktop.scanCancel != nil {
			a.desktop.scanCancel()
		}
		for i := range a.remembered {
			a.remembered[i].cancelHealthLocked()
		}
	}
	a.desktopChangedLocked()
}

// desktopWorkers owns one cancellable set of tasks and drains it before reuse.
type desktopWorkers struct {
	sync.WaitGroup
	cancel context.CancelFunc
}

// stop waits for callbacks to release the previous generation's resources.
func (w *desktopWorkers) stop() {
	if w.cancel != nil {
		w.cancel()
		w.Wait()
		w.cancel = nil
	}
}

// runDesktop keeps update checks and network joins independent of surface changes.
func (a *App) runDesktop(ctx context.Context, changed <-chan struct{}) {
	var previous desktopDemand
	var workers, awake desktopWorkers
	defer awake.stop()
	defer workers.stop()
	var expiry <-chan time.Time
	for ctx.Err() == nil {
		a.mu.Lock()
		d := a.desktopDemandLocked()
		a.mu.Unlock()
		if workers.cancel == nil || d != previous {
			workers.stop()
			if ctx.Err() != nil {
				return
			}
			if d.sleeping || d.suspends != previous.suspends {
				awake.stop()
				a.suspendDesktopNetworks(ctx)
			}
			var work context.Context
			work, workers.cancel = context.WithCancel(ctx)
			expiry = nil
			if !d.expires.IsZero() {
				expiry = time.After(time.Until(d.expires))
			}
			if !d.sleeping && ctx.Err() == nil {
				resume := awake.cancel == nil
				a.applyDesktopDemand(work, &workers.WaitGroup, d, resume)
				if resume {
					var active context.Context
					active, awake.cancel = context.WithCancel(ctx)
					awake.Go(func() { a.updateLoop(active) })
					if d.joined {
						awake.Go(func() { a.resumeDesktopNetworks(active) })
					}
				}
			}
			previous = d
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-expiry:
		}
	}
}

// applyDesktopDemand starts only the observation loops with a current consumer.
func (a *App) applyDesktopDemand(ctx context.Context, workers *sync.WaitGroup, d desktopDemand, resume bool) {
	a.rt.coreMu.Lock()
	mgr := a.rt.bridgeMgr
	a.rt.coreMu.Unlock()
	if d.assistant() && mgr == nil {
		mgr, _ = a.ensureBridgeManager()
	}
	if mgr != nil {
		mgr.SetForeground(d.assistant())
		a.syncAssistantLease()
	}
	if d.interactive || d.joined && (d.sessions || d.paired) {
		workers.Go(func() { a.pollNetworks(ctx) })
	}
	if d.interactive || d.sessions || d.paired {
		workers.Go(func() { a.watchDesktopHealth(ctx) })
	}
	if d.interactive || d.sessions {
		workers.Go(func() { a.watchDevices(ctx) })
	} else if d.reconnect || resume {
		workers.Go(func() { a.watchDesktopReconnect(ctx, d.reconnect) })
	}
}

// resumeDesktopNetworks retries only failed joins from the same user intent generation.
func (a *App) resumeDesktopNetworks(ctx context.Context) {
	pending := make(map[string]uint64)
	a.mu.Lock()
	if a.prefs.Mesh != nil {
		for _, n := range a.prefs.Mesh.Networks {
			if n.Join {
				pending[n.ID] = a.meshEpoch[n.ID]
			}
		}
	}
	a.mu.Unlock()
	for _, delay := range []time.Duration{0, 2 * time.Second, 8 * time.Second} {
		if len(pending) == 0 {
			return
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		for id, epoch := range pending {
			if ctx.Err() != nil {
				return
			}
			if !a.currentMeshIntent(id, epoch, true) {
				delete(pending, id)
				continue
			}
			a.joinNetwork(id, false)
			a.mu.Lock()
			view := a.netViews[id]
			a.mu.Unlock()
			if view.Err == "" || view.Delegated || view.Status.Running {
				delete(pending, id)
			}
		}
	}
}

// suspendDesktopNetworks releases watches, session leases and native listeners without changing Join.
func (a *App) suspendDesktopNetworks(ctx context.Context) {
	a.stopTunnels()
	a.stopAssistant()
	a.rt.coreMu.Lock()
	clear(a.rt.lastDelegated)
	mgr := a.rt.meshMgr
	ids := make([]string, 0, len(a.rt.meshCfgs))
	for id := range a.rt.meshCfgs {
		ids = append(ids, id)
	}
	a.rt.coreMu.Unlock()
	if mgr == nil {
		return
	}
	for _, id := range ids {
		release, err := a.lockMeshChange(ctx, id)
		if err != nil {
			return
		}
		if err := a.stopMeshInstance(id, mgr); err != nil {
			a.meshStopFailed(id, err)
		}
		release()
	}
}

// watchDesktopHealth joins every poll before the next observation lifetime can take ownership.
func (a *App) watchDesktopHealth(ctx context.Context) {
	var probes sync.WaitGroup
	defer probes.Wait()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		for _, r := range a.rememberedList() {
			if ctx.Err() == nil && r.Companion != nil && a.desktopHealthWanted(r) && a.shouldPollCompanion(r) {
				probes.Go(func() { a.checkCompanionHealthOnce(ctx, r) })
			}
		}
		timer.Reset(15 * time.Second)
	}
}

// watchDesktopReconnect checks stale leases once, then only services opted-in wireless phones.
func (a *App) watchDesktopReconnect(ctx context.Context, reconnect bool) {
	for ctx.Err() == nil {
		client, store, err := a.ensureADBAndLeases()
		want := reconnect && a.wantsReconnect(nil)
		a.rt.coreMu.Lock()
		recoverLeases := !a.rt.recoverRan && store != nil && len(store.List()) > 0
		if err == nil && !recoverLeases {
			a.rt.recoverRan = true
		}
		a.rt.coreMu.Unlock()
		if err == nil && (want || recoverLeases) {
			probe, cancel := context.WithTimeout(ctx, 4*time.Second)
			devs, err := client.Devices(probe)
			cancel()
			if err == nil && ctx.Err() == nil {
				a.rt.coreMu.Lock()
				if !a.rt.recoverRan {
					a.rt.recoverRan = true
					a.recoverStaleLeases(ctx, client, store, devs)
				}
				a.rt.coreMu.Unlock()
				if want && a.wantsReconnect(devs) {
					retry, done := context.WithTimeout(ctx, 6*time.Second)
					svcs, _ := client.MDNSServices(retry)
					connected := a.reconnectRemembered(retry, client, a.onlineHashes(devs), svcs)
					done()
					if connected {
						a.scanDevices(ctx, false)
					}
				}
			}
		}
		if !reconnect {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
