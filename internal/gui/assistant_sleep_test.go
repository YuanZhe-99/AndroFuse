package gui

import (
	"testing"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
)

// TestAssistantLeaseHandoff interrupts acquisition before the manager returns its release function.
func TestAssistantLeaseHandoff(t *testing.T) {
	for _, action := range []string{"replace", "sleep", "wake", "end", "hide"} {
		t.Run(action, func(t *testing.T) {
			a := &App{sessions: map[string]*SessionWindow{"active": {}}}
			a.rt.bridgeMgr = new(bridge.Manager)
			released := 0
			a.syncAssistantLeaseWith(func(m *bridge.Manager) func() {
				switch action {
				case "replace":
					a.rt.bridgeMgr = new(bridge.Manager)
				case "sleep":
					a.setDesktopSleep(true)
				case "wake":
					a.setDesktopSleep(true)
					a.setDesktopSleep(false)
				case "end":
					clear(a.sessions)
				case "hide":
					a.desktop.locked = true
				}
				return func() { released++ }
			})
			if action == "hide" {
				if released != 0 || a.rt.sessionActivityRelease == nil {
					t.Fatal("hidden active session lost its lease")
				}
				a.setDesktopSleep(true)
			}
			if a.desktop.sleeping {
				a.syncAssistantLeaseWith(func(*bridge.Manager) func() { t.Fatal("acquired during suspend"); return nil })
			}
			if released != 1 || a.rt.sessionActivityRelease != nil {
				t.Fatal("stale lease survived handoff")
			}
		})
	}
}
