package gui

import (
	"context"
	"testing"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
)

// TestPermissionCommitOwnership delivers a denial after another probe or share has taken over.
func TestPermissionCommitOwnership(t *testing.T) {
	r := RememberedDevice{HardwareHash: "fixture", AutoReconnect: true, Companion: &CompanionBinding{Fingerprint: "fixture"}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st := sharingState{Generation: 2, Revision: 3, Busy: true, operation: pageClips, cancel: cancel, History: []string{"fixture"}}
	a := &App{remembered: []RememberedDevice{r}, sharing: map[string]sharingState{r.HardwareHash: st}}
	old := a.beginHealth(t.Context(), r)
	next := a.reserveHealth(t.Context(), r, healthTopology)
	if old == nil || next == nil {
		t.Fatal("missing probe")
	}
	defer a.finishHealth(r, next)
	denied := companion.Permissions{}
	if a.applyHealthPermissions(r, old, st, denied) {
		t.Fatal("obsolete probe accepted")
	}
	prior := st
	prior.Revision--
	a.applyHealthPermissions(r, next, prior, denied)
	if a.applyRequestPermissions(ctx, r, 1, denied) {
		t.Fatal("obsolete request accepted")
	}
	if got := a.sharing[r.HardwareHash]; ctx.Err() != nil || !got.Busy || len(got.History) != 1 || got.Revision != st.Revision {
		t.Fatal("stale permissions changed current sharing state")
	}
	a.applyHealthPermissions(r, next, st, denied)
	if got := a.sharing[r.HardwareHash]; ctx.Err() == nil || got.Busy || len(got.History) != 0 {
		t.Fatal("current denial ignored")
	}
}

// TestNetworkPollCommit changes intent between sampling and publication without timing sleeps.
func TestNetworkPollCommit(t *testing.T) {
	a := New("test", t.TempDir())
	const id = "fixture"
	a.prefs.Mesh = &MeshPrefs{Networks: []MeshNetwork{{ID: id, Join: true}}}
	var running netView
	running.Status.Running = true
	for _, action := range []string{"rejoin", "delegate", "leave"} {
		a.netViews[id] = netView{}
		if !a.pollNetworkView(t.Context(), id, func() netView { return running }) {
			t.Fatal("current sample rejected")
		}
		changed := a.pollNetworkView(t.Context(), id, func() netView {
			if action != "delegate" {
				a.setMeshIntent(id, false)
				if action == "rejoin" {
					a.setMeshIntent(id, true)
				}
			}
			a.netViews[id] = netView{Delegated: action == "delegate", Err: "fixture"}
			return running
		})
		if got := a.netViews[id]; changed || got.Status.Running || got.Err != "fixture" || got.Delegated != (action == "delegate") {
			t.Fatalf("old sample survived %s", action)
		}
	}
}
