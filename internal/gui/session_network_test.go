package gui

import (
	"testing"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
)

// TestMeshIntentRejectsDelayedStart ensures old start acknowledgments cannot overwrite leave or rejoin.
func TestMeshIntentRejectsDelayedStart(t *testing.T) {
	a := New("test", t.TempDir())
	a.prefs.Mesh = &MeshPrefs{Networks: []MeshNetwork{{ID: "local"}}}
	old := a.setMeshIntent("local", true)
	if !a.currentMeshIntent("local", old, true) {
		t.Fatal("missing join")
	}
	leave := a.setMeshIntent("local", false)
	if a.currentMeshIntent("local", old, true) || !a.currentMeshIntent("local", leave, false) {
		t.Fatal("stale join")
	}
	next := a.setMeshIntent("local", true)
	if a.currentMeshIntent("local", old, true) || !a.currentMeshIntent("local", next, true) {
		t.Fatal("reused prior generation")
	}
}

// TestDesktopIsOutboundOnly keeps saved mesh transport ports out of business service advertisements.
func TestDesktopIsOutboundOnly(t *testing.T) {
	a := New("test", t.TempDir())
	a.prefs.Mesh = &MeshPrefs{ServicePort: 45980, Networks: []MeshNetwork{{ID: "local", Join: true, ListenPort: 45981}}}
	if a.desktopServiceReg() != nil || len(a.advertisedLocalEndpoints()) > 0 {
		t.Fatal("published unbound peer service")
	}
}

// TestNetworkProjectionChanges ignores RTT samples but observes replacement paths and service data.
func TestNetworkProjectionChanges(t *testing.T) {
	snapshot := func(port uint16, role, v6 string, rtt int) mesh.AssistantSnapshot {
		return mesh.AssistantSnapshot{Enabled: true, Available: true, SharedNetworks: []bridge.NetworkStatus{{ID: "shared", Connected: true}}, Peers: []bridge.PeerRecord{{NodeID: nodeid.NodeID{1}, Paths: []bridge.PeerPath{{NetworkID: "shared", IPv6: v6, RTTMs: rtt, Services: []bridge.ServiceRegistration{{Service: mesh.AssistantService, Port: port, Meta: map[string]string{"kind": role}}}}}}}}
	}
	a := snapshot(45678, "phone", "fd01::1", 10)
	if !assistantSnapVisibleEqual(a, snapshot(45678, "phone", "fd01::1", 11)) {
		t.Fatal("jitter changed view")
	}
	for _, b := range []mesh.AssistantSnapshot{snapshot(45679, "phone", "fd01::1", 10), snapshot(45678, "pc", "fd01::1", 10), snapshot(45678, "phone", "fd01::2", 10)} {
		if assistantSnapVisibleEqual(a, b) {
			t.Fatal("missed changed service or path")
		}
	}
	views := map[string]netView{"a": {Delegated: true, MatchedHubNetID: "shared"}, "b": {Delegated: true, MatchedHubNetID: "shared"}}
	if total, up := networkCounts([]MeshNetwork{{ID: "a", Join: true}, {ID: "b", Join: true}}, views, a); total != 1 || up != 1 {
		t.Fatal("double counted a shared network", total, up)
	}
}

// TestCloseAllKeepsJoinedNetworks checks the tray action leaves both standalone and delegated networks available.
func TestCloseAllKeepsJoinedNetworks(t *testing.T) {
	a := New("test", t.TempDir())
	defer a.stopAssistant()
	d := peerdisc.New(peerdisc.Config{})
	a.rt.peerDisc = d
	a.rt.meshCfgs = map[string]mesh.Config{"local": {Instance: "local", Enabled: true}}
	a.prefs.Mesh = &MeshPrefs{Networks: []MeshNetwork{{ID: "local", Join: true}, {ID: "shared", Join: true}}}
	a.netViews["shared"] = netView{Delegated: true, MatchedHubNetID: "hub"}
	for _, id := range []string{"first", "second"} {
		a.sessions[id] = newSessionWindow(a, SessionSpec{ID: id, DeviceKey: id})
	}
	a.CloseAllSessions()
	a.mu.Lock()
	closed := len(a.sessions) == 0
	delegated := a.netViews["shared"].Delegated
	a.mu.Unlock()
	a.rt.coreMu.Lock()
	active := a.rt.peerDisc == d && len(a.rt.meshCfgs) == 1
	a.rt.coreMu.Unlock()
	if !closed || !delegated || !active {
		t.Fatal("session close changed network ownership", closed, delegated, active)
	}
}
