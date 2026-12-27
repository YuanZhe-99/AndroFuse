package gui

import (
	"context"
	"sync"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/egoist/mygo"
)

// desktopLifetime records native events under App.mu, even during an update rollback.
type desktopLifetime struct {
	visible          map[*mygo.Window]bool
	locked, sleeping bool
	suspends         uint64
	network          uint64
	changed          chan struct{}
	healthWake       chan struct{}
	updateWake       chan struct{}
	updatePlan       updatePlan
	adbWake          chan struct{}
	fastADB          bool
	scanCancel       context.CancelFunc
	scanDone         chan struct{}
}

// desktopDemand separates presentation work from unattended transport ownership.
type desktopDemand struct {
	interactive, sessions, joined, reconnect, paired bool
	sleeping                                         bool
	suspends                                         uint64
	network                                          uint64
	expires                                          time.Time
}

// desktopDemandLocked treats screen lock like hiding all surfaces. Only suspend overrides sessions.
func (a *App) desktopDemandLocked() desktopDemand {
	d := desktopDemand{sleeping: a.desktop.sleeping, suspends: a.desktop.suspends, network: a.desktop.network}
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
	return a.healthIntervalLocked(r) != 0
}

const (
	activeHealth  = 15 * time.Second
	visibleHealth = time.Minute
	trayHealth    = 10 * time.Minute
)

// healthIntervalLocked scopes fast checks to the actual consumer of each phone.
func (a *App) healthIntervalLocked(r RememberedDevice) time.Duration {
	if a.desktop.sleeping || a.quitting || a.update_.Installing {
		return 0
	}
	share := a.sharing[r.HardwareHash]
	if share.SyncNotices && share.watch == nil || a.micUplinkActive && a.compHash == r.HardwareHash {
		return activeHealth
	}
	for _, sw := range a.sessions {
		if sw.spec.DeviceKey == r.HardwareHash {
			return activeHealth
		}
	}
	if a.desktop.changed == nil || a.desktopDemandLocked().interactive {
		return visibleHealth
	}
	if r.AutoReconnect || share.SyncNotices {
		return trayHealth
	}
	return 0
}

// desktopChangedLocked coalesces notifications without waiting on a worker from the UI thread.
func (a *App) desktopChangedLocked() {
	a.wakeHealthLocked()
	if fast := a.fastADBLocked(); fast != a.desktop.fastADB {
		a.desktop.fastADB = fast
		select {
		case a.desktop.adbWake <- struct{}{}:
		default:
		}
	}
	if plan := a.updatePlanLocked(); plan != a.desktop.updatePlan {
		a.desktop.updatePlan = plan
		select {
		case a.desktop.updateWake <- struct{}{}:
		default:
		}
	}
	select {
	case a.desktop.changed <- struct{}{}:
	default:
	}
}

// fastADBLocked preserves wireless failure detection during a live session or setup.
func (a *App) fastADBLocked() bool {
	return len(a.sessions) > 0 || a.activate.Open || a.addWizard.Open || a.micUplinkActive
}

// wakeHealthLocked recalculates deadlines without starting another dial or resetting backoff.
func (a *App) wakeHealthLocked() {
	select {
	case a.desktop.healthWake <- struct{}{}:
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
		mygo.Network.OnChanged(func(s mygo.NetworkStatus) {
			if s.Online {
				a.mu.Lock()
				a.desktop.network++
				a.desktopChangedLocked()
				a.mu.Unlock()
			}
		}),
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
		a.closeNoticeWatchesLocked()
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
				restored := d.network != previous.network || d.suspends != previous.suspends || previous.sleeping
				a.applyDesktopDemand(work, &workers.WaitGroup, d, resume, restored)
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
func (a *App) applyDesktopDemand(ctx context.Context, workers *sync.WaitGroup, d desktopDemand, resume, restored bool) {
	if d.interactive || d.sessions {
		a.mu.Lock()
		ready := a.diagReady
		a.mu.Unlock()
		if !ready {
			a.RefreshDiagnostics()
		}
	}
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
		workers.Go(func() { a.pollNetworks(ctx, d) })
	}
	if d.interactive || d.sessions || d.paired {
		workers.Go(func() { a.watchDesktopHealth(ctx, restored) })
	}
	if d.interactive || d.sessions {
		workers.Go(func() { a.watchDevices(ctx) })
	} else if d.reconnect || resume {
		if d.reconnect {
			workers.Go(func() { a.watchTrayADB(ctx) })
		}
		workers.Go(func() { a.watchDesktopReconnect(ctx, d.reconnect, resume, restored) })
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

// watchDesktopHealth sleeps until the earliest phone deadline or an actual state change.
// A transition to the tray never triggers a final burst of probes.
func (a *App) watchDesktopHealth(ctx context.Context, restored bool) {
	var probes sync.WaitGroup
	defer probes.Wait()
	started := time.Now()
	for ctx.Err() == nil {
		a.mu.Lock()
		wake := a.desktop.healthWake
		now := time.Now()
		var earliest time.Time
		var due []RememberedDevice
		for i := range a.remembered {
			r := &a.remembered[i]
			if r.Companion == nil || r.health != nil || a.activate.Open && !a.activate.Done && a.activate.Hash == r.HardwareHash {
				continue
			}
			period := a.healthIntervalLocked(*r)
			if period == 0 {
				continue
			}
			at := r.schedule.due(started, period, restored)
			if !at.After(now) {
				due = append(due, *r)
				r.schedule.checked = now
				r.schedule.watchRetry = false
				at = now.Add(period)
			}
			if earliest.IsZero() || at.Before(earliest) {
				earliest = at
			}
		}
		a.mu.Unlock()
		for _, r := range due {
			if ctx.Err() == nil && a.shouldPollCompanion(r) {
				if h := a.reserveHealth(ctx, r, healthScheduled); h != nil {
					probes.Go(func() { a.runCompanionHealth(r, h) })
				}
			}
		}
		var deadline <-chan time.Time
		if !earliest.IsZero() {
			deadline = time.After(time.Until(earliest))
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-deadline:
		}
	}
}

// watchTrayADB listens only to an already running local server. Ignore its initial snapshot
// and never start a server or retry a failed subscription in an otherwise quiet tray.
func (a *App) watchTrayADB(ctx context.Context) {
	first := true
	var last string
	_ = adb.TrackDevices(ctx, func(devs []adb.Device) {
		sig := deviceListSignature(devs)
		if first || sig == last {
			first, last = false, sig
			return
		}
		last = sig
		online := a.onlineHashes(devs)
		for _, r := range a.rememberedList() {
			if r.AutoReconnect && online[r.HardwareHash] != a.hasOnlineADB(r.HardwareHash) {
				a.scanDevices(ctx, false)
				return
			}
		}
	})
}

// watchDesktopReconnect checks stale leases once, then only services opted-in wireless phones.
func (a *App) watchDesktopReconnect(ctx context.Context, reconnect, recoverStartup, restored bool) {
	var failures int
	for ctx.Err() == nil {
		if !recoverStartup && !restored {
			select {
			case <-ctx.Done():
				return
			case <-time.After(retryDelay(trayHealth, failures)):
			}
		}
		// Lease recovery is local. Starting hidden or hiding the last window
		// does not itself require any wireless connection attempt.
		want := reconnect && (!recoverStartup || restored) && a.wantsReconnect(nil)
		if !want && !recoverStartup && !reconnect {
			return
		}
		if !want && !recoverStartup {
			restored = false
			continue
		}
		recoverStartup, restored = false, false
		client, store, err := a.ensureADBAndLeases()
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
						failures = 0
						a.scanDevices(ctx, false)
					} else {
						failures++
					}
				}
			}
		}
		if !reconnect {
			return
		}
	}
}
