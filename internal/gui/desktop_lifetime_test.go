package gui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// TestDesktopSurfaces combines independent windows and treats lock separately from sleep.
func TestDesktopSurfaces(t *testing.T) {
	a := &App{}
	a.desktop.changed = make(chan struct{}, 1)
	main, panel := new(mygo.Window), new(mygo.Window)
	a.desktop.visible = map[*mygo.Window]bool{main: true, panel: true}
	delete(a.desktop.visible, main)
	if !a.desktopLANWanted() || !a.desktopAssistantForeground() {
		t.Fatal("open panel lost its observations when the launcher hid")
	}
	a.desktop.locked = true
	if a.desktopLANWanted() || a.desktopAssistantForeground() {
		t.Fatal("locked idle desktop still observing")
	}
	a.prefs.Mesh = &MeshPrefs{Accept: true, Networks: []MeshNetwork{{ID: "fixture", Join: true}}}
	if !a.desktopAssistantForeground() || a.desktopLANWanted() {
		t.Fatal("joined listener needs arbitration without LAN presentation")
	}
	a.setDesktopSleep(true)
	a.setDesktopSleep(true)
	if a.currentMeshIntent("fixture", 0, true) || a.desktopAssistantForeground() {
		t.Fatal("suspend allowed a network start")
	}
	a.setDesktopSleep(false)
	if !a.currentMeshIntent("fixture", 0, true) || !a.desktopAssistantForeground() || a.desktopLANWanted() || a.desktop.suspends != 1 {
		t.Fatal("wake lost join intent, cleared the lock or duplicated suspend")
	}
	if len(a.desktop.changed) != 1 {
		t.Fatal("rapid events did not coalesce")
	}
}

// TestDesktopBackgroundConsumers restricts hidden health probes to the owning phones.
func TestDesktopBackgroundConsumers(t *testing.T) {
	a := &App{}
	a.desktop.changed = make(chan struct{}, 1)
	phone := RememberedDevice{HardwareHash: "fixture-phone", Companion: &CompanionBinding{}}
	a.remembered = []RememberedDevice{phone}
	if a.desktopHealthWanted(phone) || a.desktopAssistantForeground() {
		t.Fatal("pairing alone requested polling")
	}
	a.sessions = map[string]*SessionWindow{"fixture": newSessionWindow(a, SessionSpec{DeviceKey: phone.HardwareHash})}
	if !a.desktopHealthWanted(phone) || a.desktopHealthWanted(RememberedDevice{HardwareHash: "fixture-other"}) {
		t.Fatal("session demand escaped its phone")
	}
	clear(a.sessions)
	a.remembered[0] = RememberedDevice{HardwareHash: phone.HardwareHash, AutoReconnect: true}
	d := a.desktopDemandLocked()
	if !d.reconnect || d.assistant() {
		t.Fatal("ADB-only reconnect acquired an Assistant watch")
	}
	a.remembered[0].Companion = phone.Companion
	if !a.desktopHealthWanted(a.remembered[0]) || !a.desktopAssistantForeground() {
		t.Fatal("paired reconnect lost discovery")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.remembered[0].health = &companionHealthCheck{ctx: ctx, cancel: cancel}
	a.setDesktopSleep(true)
	if ctx.Err() == nil || a.remembered[0].health != nil || a.desktopHealthWanted(a.remembered[0]) || a.desktopDemandLocked().reconnect {
		t.Fatal("suspend retained a health reservation or reconnect work")
	}
}

// TestDesktopLifetimeRestart checks update exclusion and one supervisor per runtime without I/O.
func TestDesktopLifetimeRestart(t *testing.T) {
	a := &App{}
	a.setDesktopSleep(true)
	a.startNetworkWorkers()
	defer a.stopNetworkWorkers()
	first := a.desktop.changed
	a.startNetworkWorkers()
	if first == nil || first != a.desktop.changed {
		t.Fatal("duplicate worker generation")
	}
	a.stopNetworkWorkers()
	a.update_.Installing = true
	a.startNetworkWorkers()
	if a.desktop.changed != nil {
		t.Fatal("started observers during install")
	}
	a.update_.Installing = false
	a.startNetworkWorkers()
	if a.desktop.changed == nil || first == a.desktop.changed {
		t.Fatal("rollback did not create a fresh lifetime")
	}
}

// TestDesktopAccessExpires prevents an expired local control grant keeping discovery alive.
func TestDesktopAccessExpires(t *testing.T) {
	a := &App{}
	a.mcpStatus.Enabled = true
	a.mcpStatus.ExpiresAt = time.Now().Add(time.Minute)
	if !a.desktopDemandLocked().interactive {
		t.Fatal("active control grant lost discovery")
	}
	a.mcpStatus.ExpiresAt = time.Now().Add(-time.Minute)
	if a.desktopDemandLocked().interactive {
		t.Fatal("expired grant retained discovery")
	}
}
