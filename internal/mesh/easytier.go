// Package mesh drives the optional, default-disabled EasyTier user-space mesh that is embedded in
// the Rust core (`androfuse_call` methods `mesh.start`, `mesh.add_forward`, `mesh.stop`, `mesh.status`, ABI v6).
// It never installs a TAP/TUN adapter or takes Android's VpnService; remote services are reached
// through loopback port forwards only (`INV-07`), and secrets are never logged (`INV-08`).
// The desktop runs one EasyTier instance per joined network; the Companion runs one.
package mesh

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/YuanZhe-99/MyGo-Network/netkey"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"

	"github.com/YuanZhe-99/AndroFuse/internal/core"
)

// PortForward maps one local loopback TCP port across the mesh to a peer's mesh IP and port.
type PortForward struct {
	LocalPort  int    `json:"local_port"`
	RemoteHost string `json:"remote_host"`
	RemotePort int    `json:"remote_port"`
}

// Config configures one mesh network. It is only applied when Enabled is true (`INV-07`).
type Config struct {
	// Instance names the EasyTier instance (one per network); empty is the single default one.
	Instance      string   `json:"instance,omitempty"`
	Enabled       bool     `json:"enabled"`
	NetworkName   string   `json:"network_name"`
	NetworkSecret string   `json:"-"`
	DeviceName    string   `json:"device_name,omitempty"`
	Peers         []string `json:"peers,omitempty"`
	// Listeners are addresses this node accepts connections on; empty by default (`INV-07`).
	Listeners    []string      `json:"listeners,omitempty"`
	PortForwards []PortForward `json:"port_forwards,omitempty"`
	// LowPower trades connection set-up speed for fewer background wakeups (see the core's
	// MeshConfig.low_power); the Companion uses it on battery.
	LowPower bool `json:"low_power,omitempty"`
	// DisableP2P never builds direct links; LatencyFirst prefers the lowest-latency route.
	DisableP2P   bool `json:"disable_p2p,omitempty"`
	LatencyFirst bool `json:"latency_first,omitempty"`
}

// Status summarizes one mesh network for the UI.
type Status struct {
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	Engine    string `json:"engine,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

// Peer is another node a running network routes to.
type Peer struct {
	Hostname string
	IPv4     string  // its mesh address, "" until it has one
	Direct   bool    // connected directly rather than through a relay
	Latency  float64 // milliseconds; 0 when not measured yet
}

// HostPrefix starts the EasyTier hostname of every AndroFuse device. Other nodes in a network,
// such as public relay servers or EasyTier on other machines, have none and are never shown.
// EasyTier truncates hostnames to MaxHostnameBytes (32 UTF-8 bytes), so Hostname emits
// "AF-<p|c>-<16hex>[ <name>]" (21 bytes before name, trimming any optional friendly suffix on
// UTF-8 rune boundaries to <= 32 bytes); ParseHostname accepts both unified 16-hex NodeIDs and
// legacy 8-hex IDs / "AndroFuse-<phone|pc>-<id>" hostnames from <= v0.3.4 peers.
const HostPrefix = "AF-"

// MaxHostnameBytes is EasyTier's hard UTF-8 byte ceiling for node hostnames.
const MaxHostnameBytes = 32

const legacyHostPrefix = "AndroFuse-"

// Kinds of AndroFuse device in a hostname.
const (
	KindPhone = "phone"
	KindPC    = "pc"
)

// LocalNodeID returns this device's deterministic unified 64-bit NodeID from MyGo-Network/nodeid.
// Returns: the non-zero NodeID, or an error when platform identity is unavailable.
func LocalNodeID() (nodeid.NodeID, error) {
	return nodeid.LocalNodeID()
}

// LocalDeviceID returns this device's canonical 16-hex NodeID string, or "" if unavailable.
func LocalDeviceID() string {
	id, err := nodeid.LocalNodeID()
	if err != nil || id.IsZero() {
		return ""
	}
	return id.Hex()
}

// FormatNodeID formats a 16-hex NodeID into four 4-hex groups ("xxxx xxxx xxxx xxxx"),
// returning "" when raw is not a valid non-zero unified NodeID.
func FormatNodeID(raw string) string {
	return nodeid.FormatHex(raw)
}

// IsUnifiedNodeID reports whether raw is a valid non-zero canonical 16-hex NodeID.
func IsUnifiedNodeID(raw string) bool {
	_, err := nodeid.Parse(raw)
	return err == nil
}

// PublicNetID computes the non-reversible 32-hex public network identifier for an EasyTier
// network name and secret using MyGo-Network/netkey (matching Easytier-MyGo's bridge status
// without ever exposing network_secret).
func PublicNetID(networkName, networkSecret string) string {
	return netkey.EasyTierKey(strings.TrimSpace(networkName), strings.TrimSpace(networkSecret)).PublicID()
}

// normalizeDeviceID canonicalizes a unified NodeID to lowercase 16-hex while preserving legacy
// 8-hex or custom peer IDs in trimmed lowercase form.
func normalizeDeviceID(id string) string {
	if parsed, err := nodeid.Parse(id); err == nil {
		return parsed.Hex()
	}
	return strings.ToLower(strings.TrimSpace(id))
}

// trimUTF8Bytes truncates s to at most maxBytes UTF-8 bytes without splitting any multi-byte rune,
// trimming trailing whitespace after truncation.
func trimUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || s == "" {
		return ""
	}
	if len(s) <= maxBytes {
		return strings.TrimSpace(s)
	}
	end := 0
	for i, r := range s {
		rl := utf8.RuneLen(r)
		if rl < 0 {
			rl = 1
		}
		if i+rl > maxBytes {
			break
		}
		end = i + rl
	}
	return strings.TrimSpace(s[:end])
}

// PhoneMeshHostname encodes an Android Companion's canonical 16-hex NodeID and actual
// OS-allocated dynamic TCP port into EasyTier's compact 32-byte hostname budget using
// MyGo-Network/peerdisc: "af-<16hex>-<4hexport>" (or "af-<16hex>" when port is 0).
func PhoneMeshHostname(nodeIDHex string, port uint16) string {
	return peerdisc.FormatMeshHostname("af", nodeIDHex, port)
}

// Hostname builds the EasyTier hostname an AndroFuse device joins every network under:
// "AF-<p|c>-<id>[ <name>]", where id is the device's canonical 16-hex NodeID (or legacy ID)
// and name is an optional friendly label trimmed on UTF-8 rune boundaries so the resulting
// hostname never exceeds EasyTier's 32-byte limit.
func Hostname(kind, id, name string) string {
	tag := kind
	switch kind {
	case KindPhone:
		tag = "p"
	case KindPC:
		tag = "c"
	}
	cleanID := normalizeDeviceID(id)
	h := HostPrefix + tag + "-" + cleanID
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return h
	}
	rem := MaxHostnameBytes - len(h) - 1
	if rem <= 0 {
		return h
	}
	if trimmed := trimUTF8Bytes(name, rem); trimmed != "" {
		h += " " + trimmed
	}
	return h
}

// ParseHostnameWithPort reads an AndroFuse hostname back alongside any dynamic TCP port
// encoded via peerdisc.FormatMeshHostname ("af-<16hex>-<4hexport>" or "af-<16hex>"), while
// continuing to parse legacy "AF-<p|c>-<id>[ <name>]" (16-hex and 8-hex) and
// "AndroFuse-<phone|pc>-<id>[ <name>]" hostnames with port=0.
// Returns: ok false for a node that is not an AndroFuse device.
func ParseHostnameWithPort(h string) (kind, id, name string, port uint16, ok bool) {
	trimmed := strings.TrimSpace(h)
	if trimmed == "" {
		return "", "", "", 0, false
	}
	if hi, parsed := peerdisc.ParseMeshHostname(trimmed); parsed && !hi.NodeID.IsZero() && (hi.Service == "af" || hi.Service == "androfuse") {
		switch hi.Kind {
		case "":
			if hi.Service == "af" {
				disp := strings.TrimSpace(hi.DisplayName)
				if hi.Port == 0 && strings.EqualFold(disp, "af") && !strings.ContainsAny(trimmed, " \t") {
					disp = ""
				}
				return KindPhone, hi.NodeID.Hex(), disp, hi.Port, true
			}
		case "p", KindPhone:
			return KindPhone, hi.NodeID.Hex(), strings.TrimSpace(hi.DisplayName), hi.Port, true
		case "c", KindPC:
			return KindPC, hi.NodeID.Hex(), strings.TrimSpace(hi.DisplayName), hi.Port, true
		}
	}
	var rest string
	switch {
	case strings.HasPrefix(trimmed, HostPrefix):
		rest = trimmed[len(HostPrefix):]
	case strings.HasPrefix(trimmed, legacyHostPrefix):
		rest = trimmed[len(legacyHostPrefix):]
	default:
		return "", "", "", 0, false
	}
	tag, after, found := strings.Cut(rest, "-")
	if !found {
		return "", "", "", 0, false
	}
	switch tag {
	case "p", KindPhone:
		kind = KindPhone
	case "c", KindPC:
		kind = KindPC
	default:
		return "", "", "", 0, false
	}
	rawID, rawName, _ := strings.Cut(after, " ")
	id = normalizeDeviceID(rawID)
	if id == "" {
		return "", "", "", 0, false
	}
	return kind, id, strings.TrimSpace(rawName), 0, true
}

// ParseHostname reads an AndroFuse hostname back, accepting dynamic-port "af-<16hex>-<4hexport>"
// phone hostnames, unified 16-hex NodeIDs, legacy 8-hex IDs from <= v0.3.4 peers, compact
// "AF-<p|c>-<id>" hostnames, and legacy "AndroFuse-<phone|pc>-<id>" hostnames. EasyTier hostnames
// are whatever a node chose, so name is only a display label.
// Returns: ok false for a node that is not an AndroFuse device.
func ParseHostname(h string) (kind, id, name string, ok bool) {
	kind, id, name, _, ok = ParseHostnameWithPort(h)
	return kind, id, name, ok
}

// SameDevice reports whether hostnames a and b name the same AndroFuse device: the same kind and
// canonical device id, whatever friendly name each carries now; other hostnames only when equal.
func SameDevice(a, b string) bool {
	ka, ia, _, oka := ParseHostname(a)
	kb, ib, _, okb := ParseHostname(b)
	if oka && okb {
		return ka == kb && ia == ib
	}
	return a == b
}

// Info is what a running network knows about itself and its peers (never logged, `INV-08`).
type Info struct {
	IPv4  string // this node's mesh address
	NAT   string // EasyTier's UDP NAT type name, for example "Symmetric"; "" when unknown
	Peers []Peer
}

// startParams is the `mesh.start` wire payload; unlike Config it carries the secret to the core.
type startParams struct {
	Instance      string        `json:"instance,omitempty"`
	NetworkName   string        `json:"network_name"`
	NetworkSecret string        `json:"network_secret"`
	DeviceName    string        `json:"device_name,omitempty"`
	Peers         []string      `json:"peers,omitempty"`
	Listeners     []string      `json:"listeners,omitempty"`
	PortForwards  []PortForward `json:"port_forwards,omitempty"`
	LowPower      bool          `json:"low_power,omitempty"`
	DisableP2P    bool          `json:"disable_p2p,omitempty"`
	LatencyFirst  bool          `json:"latency_first,omitempty"`
}

type instanceRef struct {
	Instance string `json:"instance,omitempty"`
}

type ipv4Addr struct {
	Address *struct {
		Addr uint32 `json:"addr"`
	} `json:"address"`
}

func (a *ipv4Addr) String() string {
	if a == nil || a.Address == nil || a.Address.Addr == 0 {
		return ""
	}
	v := a.Address.Addr
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}).String()
}

// coreStatus mirrors the core's MeshStatus result. Info, EasyTier's running info, is read only
// for the UI and peer lookups and never logged (`INV-08`).
type coreStatus struct {
	Running bool   `json:"running"`
	Engine  string `json:"engine"`
	Error   string `json:"error,omitempty"`
	Info    struct {
		MyNode struct {
			VirtualIPv4 *ipv4Addr `json:"virtual_ipv4"`
			Stun        struct {
				UDPNAT string `json:"udp_nat_type"`
			} `json:"stun_info"`
		} `json:"my_node_info"`
		Routes []struct {
			Hostname string    `json:"hostname"`
			IPv4     *ipv4Addr `json:"ipv4_addr"`
		} `json:"routes"`
		Pairs []struct {
			Peer *struct {
				Conns []struct {
					Stats struct {
						LatencyUs string `json:"latency_us"`
					} `json:"stats"`
				} `json:"conns"`
				Direct []any `json:"directly_connected_conns"`
			} `json:"peer"`
			Route *struct {
				Hostname    string    `json:"hostname"`
				IPv4        *ipv4Addr `json:"ipv4_addr"`
				Cost        int       `json:"cost"`
				PathLatency float64   `json:"path_latency"`
			} `json:"route"`
		} `json:"peer_route_pairs"`
	} `json:"info"`
}

// Manager controls the embedded mesh networks of a loaded core library.
type Manager struct {
	lib    *core.Lib
	mu     sync.Mutex
	status map[string]Status
}

// NewManager returns an idle Manager for lib; nothing runs until Start is called.
func NewManager(lib *core.Lib) *Manager {
	return &Manager{lib: lib, status: map[string]Status{}}
}

// Start applies cfg to its network's instance, replacing a running instance of the same name and
// leaving other networks alone.
// Returns: the core's validation or start error (also kept in Status(cfg.Instance).LastError).
// Side effects: opens outbound peer connections and 127.0.0.1 listeners for cfg.PortForwards.
func (m *Manager) Start(cfg Config) error {
	if !cfg.Enabled {
		return errors.New("the mesh is disabled by default (INV-07)")
	}
	var st coreStatus
	err := m.lib.Call("mesh.start", startParams{
		Instance:      cfg.Instance,
		NetworkName:   cfg.NetworkName,
		NetworkSecret: cfg.NetworkSecret,
		DeviceName:    cfg.DeviceName,
		Peers:         cfg.Peers,
		Listeners:     cfg.Listeners,
		PortForwards:  cfg.PortForwards,
		LowPower:      cfg.LowPower,
		DisableP2P:    cfg.DisableP2P,
		LatencyFirst:  cfg.LatencyFirst,
	}, &st)
	s := Status{Enabled: err == nil, Running: st.Running, Engine: st.Engine, LastError: st.Error}
	if err != nil {
		s.LastError = err.Error()
	}
	m.mu.Lock()
	m.status[cfg.Instance] = s
	m.mu.Unlock()
	return err
}

// forwardParams carries one peer endpoint, with no network credentials or bind controls.
type forwardParams struct {
	Instance   string `json:"instance"`
	RemoteHost string `json:"remote_host"`
	RemotePort int    `json:"remote_port"`
}

// AddForward returns a confirmed TCP loopback port on an existing instance.
// Older cores reject this method. Never fall back to replacing the running network.
func (m *Manager) AddForward(instance, host string, port int) (int, error) {
	return addForward(m.lib.Call, instance, host, port)
}

// addForward validates the target and requires an exact acknowledgement before publishing a port.
func addForward(call func(string, any, any) error, instance, host string, port int) (int, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || port < 1 || port > 65535 || instance == "" || strings.TrimSpace(instance) != instance {
		return 0, errors.New("invalid mesh forward target")
	}
	var pf PortForward
	if err := call("mesh.add_forward", forwardParams{Instance: instance, RemoteHost: host, RemotePort: port}, &pf); err != nil {
		return 0, err
	}
	if pf.RemoteHost != host || pf.RemotePort != port || pf.LocalPort < 1 || pf.LocalPort > 65535 {
		return 0, errors.New("mesh forward unconfirmed")
	}
	return pf.LocalPort, nil
}

// Stop shuts one network's instance down; stopping one that is not running is not an error.
func (m *Manager) Stop(instance string) error {
	var st coreStatus
	err := m.lib.Call("mesh.stop", instanceRef{Instance: instance}, &st)
	s := Status{Running: st.Running, Engine: st.Engine}
	if err != nil {
		s.LastError = err.Error()
	}
	m.mu.Lock()
	m.status[instance] = s
	m.mu.Unlock()
	return err
}

// read asks the core for one instance's status and running info.
func (m *Manager) read(instance string) (coreStatus, error) {
	var st coreStatus
	err := m.lib.Call("mesh.status", instanceRef{Instance: instance}, &st)
	return st, err
}

// Status refreshes and returns one network's state from the core.
func (m *Manager) Status(instance string) Status {
	st, err := m.read(instance)
	return m.recordStatus(instance, st, err)
}

// Snapshot reads status and routes in one native transaction for the desktop observer.
func (m *Manager) Snapshot(instance string) (Status, Info) {
	st, err := m.read(instance)
	status := m.recordStatus(instance, st, err)
	info, _ := meshInfo(st, err)
	return status, info
}

// recordStatus publishes a completed sample under the manager lock.
func (m *Manager) recordStatus(instance string, st coreStatus, err error) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status[instance]
	if err == nil {
		s.Running, s.Engine, s.LastError = st.Running, st.Engine, st.Error
	}
	m.status[instance] = s
	return s
}

// Info returns what a running network knows about itself and its peers.
// Returns: false while the network is down.
func (m *Manager) Info(instance string) (Info, bool) {
	return meshInfo(m.read(instance))
}

// meshInfo extracts the live peer routes from a single native response.
func meshInfo(st coreStatus, err error) (Info, bool) {
	if err != nil || !st.Running {
		return Info{}, false
	}
	out := Info{IPv4: st.Info.MyNode.VirtualIPv4.String(), NAT: st.Info.MyNode.Stun.UDPNAT}
	for _, p := range st.Info.Pairs {
		if p.Route == nil {
			continue
		}
		peer := Peer{Hostname: p.Route.Hostname, IPv4: p.Route.IPv4.String(), Direct: p.Route.Cost == 1, Latency: p.Route.PathLatency}
		if p.Peer != nil && len(p.Peer.Direct) > 0 {
			peer.Direct = true
			for _, c := range p.Peer.Conns {
				if us, err := strconv.ParseFloat(c.Stats.LatencyUs, 64); err == nil && us > 0 {
					peer.Latency = us / 1000
					break
				}
			}
		}
		out.Peers = append(out.Peers, peer)
	}
	return out, true
}

// PeerIPv4 returns the mesh IPv4 address of the peer that joined instance's network as hostname
// (the same AndroFuse device under any name, SameDevice).
// Returns: false while the network is down, the peer is unknown, or it has no address yet.
func (m *Manager) PeerIPv4(instance, hostname string) (string, bool) {
	st, err := m.read(instance)
	if err != nil || !st.Running {
		return "", false
	}
	for _, r := range st.Info.Routes {
		if SameDevice(r.Hostname, hostname) {
			if ip := r.IPv4.String(); ip != "" {
				return ip, true
			}
		}
	}
	for _, p := range st.Info.Pairs {
		if p.Route != nil && SameDevice(p.Route.Hostname, hostname) {
			if ip := p.Route.IPv4.String(); ip != "" {
				return ip, true
			}
		}
	}
	return "", false
}
