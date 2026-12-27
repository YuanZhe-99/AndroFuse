package gui

import "context"

// setMeshIntent is the only writer of user join intent. Native callbacks cannot restore it.
func (a *App) setMeshIntent(id string, join bool) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := a.netIndexLocked(id)
	if i < 0 {
		return 0
	}
	if a.meshEpoch == nil {
		a.meshEpoch = make(map[string]uint64)
	}
	a.meshEpoch[id]++
	if a.prefs.Mesh.Networks[i].Join != join {
		a.prefs.Mesh.Networks[i].Join = join
		a.desktopChangedLocked()
		a.savePrefs()
	}
	return a.meshEpoch[id]
}

// currentMeshIntent rejects a stale operation even after a leave followed by a new join.
func (a *App) currentMeshIntent(id string, epoch uint64, joined bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := a.netIndexLocked(id)
	return i >= 0 && a.meshEpoch[id] == epoch && a.prefs.Mesh.Networks[i].Join == joined && !a.quitting && !a.update_.Installing && (!joined || !a.desktop.sleeping)
}

// startNetworkWorkers starts one supervisor per runtime, including after a failed update.
func (a *App) startNetworkWorkers() {
	a.networkLife.Lock()
	defer a.networkLife.Unlock()
	a.mu.Lock()
	if a.quitting || a.update_.Installing || a.networkCancel != nil {
		a.mu.Unlock()
		return
	}
	changed := make(chan struct{}, 1)
	a.desktop.changed = changed
	a.desktop.healthWake = make(chan struct{}, 1)
	a.desktop.updateWake = make(chan struct{}, 1)
	a.desktop.adbWake = make(chan struct{}, 1)
	a.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	a.networkCancel = cancel
	a.networkWorkers.Go(func() { a.runDesktop(ctx, changed) })
}

// stopNetworkWorkers waits for observations to stop before releasing core handles.
func (a *App) stopNetworkWorkers() {
	a.networkLife.Lock()
	defer a.networkLife.Unlock()
	if a.networkCancel != nil {
		a.mu.Lock()
		a.desktop.changed = nil
		a.desktop.healthWake = nil
		a.desktop.updateWake = nil
		a.desktop.adbWake = nil
		a.mu.Unlock()
		a.networkCancel()
		a.networkWorkers.Wait()
		a.networkCancel = nil
	}
}
