package gui

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// maxNetworks is how many networks the desktop keeps (one EasyTier instance each, like Kyokai).
const maxNetworks = 8

// MeshNetwork is one EasyTier network kept in gui.json (Settings › Network). The secret is stored
// only sealed with DPAPI for the current Windows user (`INV-08`); Join remembers whether the user
// joined it, which is off until they switch it on (`INV-07`).
type MeshNetwork struct {
	ID           string   `json:"id"` // EasyTier instance name, "net-<hex>"
	Label        string   `json:"label,omitempty"`
	NetworkName  string   `json:"network_name"`
	Servers      []string `json:"servers,omitempty"`
	SealedSecret []byte   `json:"sealed_secret,omitempty"`
	Join         bool     `json:"join"`
	// ListenPort is this network's OS-allocated dynamic port for direct connections while
	// Settings › Network accepts them: chosen on first start and reused while free.
	ListenPort int `json:"listen_port,omitempty"`
}

// shownName is what the interface calls a network.
func (n MeshNetwork) shownName() string {
	if n.Label != "" {
		return n.Label
	}
	return n.NetworkName
}

// MeshPrefs holds the desktop's networks and the settings shared by all of them.
type MeshPrefs struct {
	Networks []MeshNetwork `json:"networks,omitempty"`
	// Accept lets other devices connect directly to every joined network's ListenPort.
	Accept bool `json:"accept,omitempty"`
	// NoDirect never builds direct links (Settings › Network › Try direct connections, off).
	NoDirect     bool `json:"no_direct,omitempty"`
	LatencyFirst bool `json:"latency_first,omitempty"`
	// PairNetwork is the ID of the network a newly paired phone joins ("" for none).
	PairNetwork string `json:"pair_network,omitempty"`
	// DeviceID is this computer's canonical 16-hex unified NodeID (or legacy 8-hex id before upgrade).
	DeviceID string `json:"device_id,omitempty"`
	// LegacyDeviceID retains a pre-v0.4.0 8-hex DeviceID after in-place upgrade to unified NodeID.
	LegacyDeviceID string `json:"legacy_device_id,omitempty"`
	// ServicePort is this desktop's OS-allocated dynamic TCP port advertised to EasyTier MyGo
	// and peers (persisted across restarts without fixed port tables).
	ServicePort int `json:"service_port,omitempty"`
	// UseAppAssistant enables EasyTier MyGo App Network Assistant integration (default true when nil).
	UseAppAssistant *bool `json:"use_app_assistant,omitempty"`

	// Legacy single network (before V3), migrated into Networks on load.
	On           bool   `json:"on,omitempty"`
	NetworkName  string `json:"network_name,omitempty"`
	Peer         string `json:"peer,omitempty"`
	SealedSecret []byte `json:"sealed_secret,omitempty"`
	ListenPort   int    `json:"listen_port,omitempty"`
}

// netView is what the UI shows about one network, refreshed in the background (pollNetworks).
type netView struct {
	Status          mesh.Status
	Info            mesh.Info
	Err             string // the last start error in words, when joining failed
	Delegated       bool   // true when EasyTier MyGo already owns this network (arbitrator)
	MatchedHubNetID string // EasyTier MyGo network ID managing this network while delegated
}

// newNetworkID returns a fresh EasyTier instance name.
func newNetworkID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "net-" + hex.EncodeToString(b[:])
}

// migrateMeshLocked turns a pre-V3 single network into the first entry of Networks; the caller
// holds a.mu.
func (a *App) migrateMeshLocked() {
	p := a.prefs.Mesh
	if p == nil || p.NetworkName == "" {
		return
	}
	n := MeshNetwork{ID: newNetworkID(), NetworkName: p.NetworkName, SealedSecret: p.SealedSecret, Join: p.On, ListenPort: p.ListenPort}
	if p.Peer != "" {
		n.Servers = []string{p.Peer}
	}
	p.Networks = append(p.Networks, n)
	if p.PairNetwork == "" {
		p.PairNetwork = n.ID
	}
	p.On, p.NetworkName, p.Peer, p.SealedSecret, p.ListenPort = false, "", "", nil, 0
	a.savePrefs()
}

// meshHostname is the EasyTier hostname this computer joins every network under: its unified
// 16-hex NodeID and Windows computer name trimmed safely to EasyTier's 32-byte UTF-8 limit.
func (a *App) meshHostname() string {
	name, _ := os.Hostname()
	return mesh.Hostname(mesh.KindPC, a.deviceID(), name)
}

// deviceID returns this computer's deterministic unified 16-hex NodeID from MyGo-Network/nodeid,
// upgrading any legacy 8-hex DeviceID in-place (preserving it in LegacyDeviceID) so phones and
// EasyTier MyGo identify this machine consistently across reinstalls.
func (a *App) deviceID() string {
	if id, err := mesh.LocalNodeID(); err == nil && !id.IsZero() {
		hexID := id.Hex()
		a.mu.Lock()
		p := a.meshPrefsLocked()
		if !strings.EqualFold(p.DeviceID, hexID) {
			if p.DeviceID != "" && !mesh.IsUnifiedNodeID(p.DeviceID) && p.LegacyDeviceID == "" {
				p.LegacyDeviceID = p.DeviceID
			}
			p.DeviceID = hexID
			a.savePrefs()
		}
		a.mu.Unlock()
		return hexID
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.meshPrefsLocked()
	if p.DeviceID == "" {
		seed := a.stateDir
		if seed == "" {
			seed = "androfuse-desktop-fallback"
		}
		p.DeviceID = nodeid.Derive("desktop", seed).Hex()
		a.savePrefs()
	}
	return p.DeviceID
}

// nodeIDFormatted returns this computer's unified 4x4 formatted NodeID ("xxxx xxxx xxxx xxxx").
func (a *App) nodeIDFormatted() string {
	return mesh.FormatNodeID(a.deviceID())
}
