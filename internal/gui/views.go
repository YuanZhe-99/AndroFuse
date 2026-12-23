package gui

import (
	"sync/atomic"

	"github.com/YuanZhe-99/MyGo-UI/tray"
	"github.com/egoist/mygo/ui"
)

// overlayState makes form lifetime independent of unrelated background refreshes.
type overlayState struct {
	settings, search, wizard, activation bool
	page, networkError                   string
	form                                 *netForm
	dark                                 bool
	width, height                        float32
	refresh                              uint64
}

// overlayKey preserves the active editor and its selection while devices or networks are polled.
func (a *App) overlayKey(rev *ui.Signal[uint64]) overlayState {
	current := rev.Get()
	ctx := ui.Current()
	size := ctx.Size().Get()
	dark := ctx.Theme().Dark
	a.mu.Lock()
	defer a.mu.Unlock()
	key := overlayState{settings: a.settingsOpen, search: a.searchOpen, wizard: a.addWizard.Open, activation: a.activate.Open, page: a.settingsPage, form: a.netForm, networkError: a.netFormErr, width: size.Width, height: size.Height, dark: dark}
	switch {
	case a.addWizard.Open || a.activate.Open:
		key.refresh = current
	case a.settingsOpen && a.netForm == nil:
		key.refresh = current
	}
	return key
}

// viewSet delivers model changes to each window without sharing its signal or context.
type viewSet struct{ mounts tray.FlyoutHost[viewMount] }

// viewMount coalesces background notifications until its own window handles the update.
type viewMount struct {
	context        *ui.Context
	revision       *ui.Signal[uint64]
	queued, closed atomic.Bool
}

// mount subscribes for the lifetime of the current subtree.
func (v *viewSet) mount() *ui.Signal[uint64] {
	m := v.mounts.Mount(func() *viewMount { return &viewMount{context: ui.Current(), revision: ui.NewSignal(uint64(0))} })
	ui.Watch(func() bool { return m.context.Theme().Dark }, func(dark, old bool) {
		if old != dark {
			m.revision.Set(m.revision.Peek() + 1)
		}
	})
	ui.OnCleanup(func() { m.closed.Store(true) })
	return m.revision
}

// refresh schedules one delivery per live mount, rejecting late callbacks.
func (v *viewSet) refresh() {
	for _, m := range v.mounts.Snapshot() {
		if !m.closed.Load() && !m.queued.Swap(true) {
			m.context.Post(func() {
				m.queued.Store(false)
				if !m.closed.Load() {
					m.revision.Set(m.revision.Peek() + 1)
				}
			})
		}
	}
}

// refreshViews updates the launcher and any mounted tray panel together.
func (a *App) refreshViews() { a.views.refresh() }

// draft keeps typing local to a mounted editor and stores edits for later actions.
func (a *App) draft(value *string) *ui.Signal[string] {
	a.mu.Lock()
	text := ui.NewSignal(*value)
	a.mu.Unlock()
	first := true
	ui.Watch(text.Get, func(v, _ string) {
		if first {
			first = false
			return
		}
		a.mu.Lock()
		*value = v
		a.mu.Unlock()
	})
	return text
}

// selection binds a segmented control that switches a form or picker section.
func (a *App) selection(value *int) *ui.Signal[int] {
	a.mu.Lock()
	index := ui.NewSignal(*value)
	a.mu.Unlock()
	ui.Watch(index.Get, func(v, _ int) {
		a.mu.Lock()
		changed := *value != v
		*value = v
		a.mu.Unlock()
		if changed {
			a.refreshViews()
		}
	})
	return index
}

// toggleValue preserves a disclosure across asynchronous model changes.
func (a *App) toggleValue(value *bool) *ui.Signal[bool] {
	a.mu.Lock()
	open := ui.NewSignal(*value)
	a.mu.Unlock()
	ui.Watch(open.Get, func(v, _ bool) { a.mu.Lock(); *value = v; a.mu.Unlock() })
	return open
}

// overlay synchronizes dismissal by Escape or outside click with the application model.
func (a *App) overlay(value *bool) *ui.Signal[bool] {
	open := a.toggleValue(value)
	ui.Watch(open.Get, func(v, previous bool) {
		if !v && previous {
			switch value {
			case &a.addWizard.Open:
				a.CloseAddWizard()
			case &a.activate.Open:
				a.CloseActivateModal()
			default:
				a.refreshViews()
			}
		}
	})
	return open
}
