package androidhost

import (
	"testing"
	"time"
)

// TestDefaultWiFiReplacement distinguishes a new default network from repeated capability events.
func TestDefaultWiFiReplacement(t *testing.T) {
	h := New(t.TempDir(), nil)
	h.running, h.foreground = true, true
	h.cfg.Mesh = &MeshSettings{NetworkName: "fixture"}
	h.meshRebindDelay = time.Hour
	defer h.StopServer()
	h.onNetworkChanged("wifi:1")
	first := h.mesh.path
	h.onNetworkChanged("wifi:1")
	if h.mesh.path != first || h.meshRebindTimer != nil {
		t.Fatal("duplicate started rebind")
	}
	h.onNetworkChanged("wifi:2")
	timer := h.meshRebindTimer
	if timer == nil || h.mesh.path != first+1 || h.network != "wifi" {
		t.Fatal("same-kind replacement missed")
	}
	h.onNetworkChanged("wifi:2")
	h.onNetworkChanged("none:1")
	h.onNetworkChanged("none")
	if h.meshRebindTimer != timer || h.mesh.path != first+1 || h.network != "wifi" {
		t.Fatal("duplicate or stale event replaced pending rebind")
	}
	h.onNetworkChanged("none:3")
	if h.meshRebindTimer != nil || h.network != "none" {
		t.Fatal("loss left a pending rebind")
	}
	h.foreground, h.cfg.Standby = false, false
	h.onNetworkChanged("wifi:4")
	h.onNetworkChanged("wifi:5")
	if h.meshRebindTimer != nil {
		t.Fatal("idle replacement woke mesh")
	}
	h.network = ""
	h.onNetworkChanged("wifi:5")
	if h.network != "wifi" || h.meshRebindTimer != nil {
		t.Fatal("new listener lost initial snapshot")
	}
}
