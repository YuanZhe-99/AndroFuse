package mesh

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/dialer"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
)

// BridgeForwarder maps remote App Network Assistant overlay endpoints (Tailscale or EasyTier
// virtual IPs and *.mygo.internal scoped domains) onto reusable local 127.0.0.1:<ephemeral> TCP
// listeners backed by MyGo-Network/dialer. When the hub runs in userspace SOCKS5 or Android
// non-VPN coexistence mode (`android_userspace` / `CallerRouted == false`), connections tunnel
// transparently over bridge.Client.OpenSOCKS5 so Companion TLS, DeX, app windows, mirroring,
// audio, clipboard, file transfers, and ADB tunnels work without occupying a VPN slot.
type BridgeForwarder struct {
	client *bridge.Client

	mu         sync.Mutex
	snapshot   AssistantSnapshot
	dialer     *dialer.Dialer
	forwards   map[forwardKey]*forwardEntry
	localSet   map[string]bool // active "127.0.0.1:<port>" addresses
	closed     bool
	generation uint64
	idleLimit  time.Duration
}

// forwardKey retains the selected network even on hubs without scoped SOCKS5.
type forwardKey struct {
	addr, network, scope string
	managed, advertised  bool
}

// forwardEntry owns the listener and all streams opened through this target.
type forwardEntry struct {
	active    int
	timer     *time.Timer
	until     time.Time
	localAddr string
	ln        net.Listener
	cancel    context.CancelFunc
}

// NewBridgeForwarder creates a BridgeForwarder for client.
func NewBridgeForwarder(client *bridge.Client) *BridgeForwarder {
	if client == nil {
		client = bridge.NewDefaultClient()
	}
	return &BridgeForwarder{
		client:    client,
		idleLimit: time.Minute,
		forwards:  map[forwardKey]*forwardEntry{},
		localSet:  map[string]bool{},
	}
}

// UpdateStatus refreshes the cached bridge.Status used to select direct TUN vs SOCKS5 tunneling
// and Hub DNS resolution.
func (f *BridgeForwarder) UpdateStatus(st bridge.Status) {
	f.UpdateSnapshot(AssistantSnapshot{Enabled: true, Available: true, Status: st, UserspaceMode: UsesUserspaceDataplane(st)})
}

// UpdateSnapshot retires only listeners whose transport or target ownership changed.
// The manager publishes immutable peer records, including complete empty withdrawals.
func (f *BridgeForwarder) UpdateSnapshot(s AssistantSnapshot) {
	if !s.Enabled || !s.Available {
		f.Reset()
		return
	}
	s.Status.Networks = slices.Clone(s.Status.Networks)
	s.Peers = bridge.SplitPeerPaths(s.Peers)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	old, st := f.snapshot.Status, s.Status
	changed := old.Dataplane != st.Dataplane || old.CallerRouted != st.CallerRouted || old.Socks5Addr != st.Socks5Addr || old.DNSAddr != st.DNSAddr
	if changed {
		f.dialer = nil
		f.generation++
	}
	f.snapshot = s
	for key, e := range f.forwards {
		if !changed && key.valid(s) && sameNetwork(old, st, key.network) {
			continue
		}
		delete(f.forwards, key)
		delete(f.localSet, e.localAddr)
		e.timer.Stop()
		e.cancel()
		_ = e.ln.Close()
	}
}

// sameNetwork ignores display metadata and changes to other networks.
func sameNetwork(before, after bridge.Status, id string) bool {
	if id == "" {
		// Old hubs can omit peer network IDs. A single live network can still be withdrawn.
		for _, n := range before.Networks {
			if !n.Connected || n.ID == "" {
				continue
			}
			if id != "" {
				return true
			}
			id = n.ID
		}
		if id == "" {
			return true
		}
	}
	lookup := func(st bridge.Status) bridge.NetworkStatus {
		for _, n := range st.Networks {
			if n.ID == id {
				return n
			}
		}
		return bridge.NetworkStatus{}
	}
	a, b := lookup(before), lookup(after)
	return a.Connected == b.Connected && a.PublicNetID == b.PublicNetID && a.Kind == b.Kind &&
		a.SelfIPv4 == b.SelfIPv4 && a.SelfIPv6 == b.SelfIPv6 && a.ScopedSOCKS5 == b.ScopedSOCKS5
}

// targetKey distinguishes a manually supplied address from a previously advertised path.
func (s AssistantSnapshot) targetKey(network, addr string) (forwardKey, error) {
	if !s.Enabled || !s.Available {
		return forwardKey{}, bridge.ErrUnavailable
	}
	if network == "" {
		network = s.endpointNetworkFromPaths(addr)
	}
	scope, err := bridge.ProxyScope(s.Status, network, addr, s.Peers)
	if err != nil {
		return forwardKey{}, err
	}
	host := EndpointHost(addr)
	advertised := slices.ContainsFunc(s.Peers, func(p bridge.PeerRecord) bool {
		return (network == "" || slices.Contains(p.NetworkIDs, network)) && peerHasHost(p, host)
	})
	return forwardKey{addr: addr, network: network, scope: scope, managed: true, advertised: advertised}, nil
}

// valid rechecks a managed listener before reuse after a topology change.
func (key forwardKey) valid(s AssistantSnapshot) bool {
	if !key.managed {
		return true
	}
	next, err := s.targetKey(key.network, key.addr)
	return err == nil && next == key
}

// Target selects a direct TUN address or a listener from the latest manager snapshot.
func (f *BridgeForwarder) Target(network, addr string) (string, error) {
	return f.forward(forwardKey{addr: strings.TrimSpace(addr), network: network}, true)
}

func (f *BridgeForwarder) dialerLocked() *dialer.Dialer {
	if f.dialer != nil {
		return f.dialer
	}
	st := f.snapshot.Status
	useProxy := UsesUserspaceDataplane(st)
	var opener dialer.ProxyConnOpener
	if useProxy {
		opener = f.client.OpenSOCKS5
	} else if st.Socks5Addr != "" {
		opener = dialer.TCPProxyOpener(st.Socks5Addr, nil)
	}
	f.dialer = dialer.New(dialer.Config{
		Bridge:        f.client,
		OpenProxyConn: opener,
		HubDNSAddr:    st.DNSAddr,
		ForceProxy:    useProxy,
	})
	return f.dialer
}

// DialOverlay opens one TCP connection to remoteAddr (IP:port or domain:port) using the current
// EasyTier MyGo dataplane: direct TUN with Fake-IP blocking & Hub DNS when CallerRouted in TUN/VPN
// mode, or tunneled via bridge.Client.OpenSOCKS5 in userspace / Android non-VPN coexistence mode.
func (f *BridgeForwarder) DialOverlay(ctx context.Context, remoteAddr string) (net.Conn, error) {
	f.mu.Lock()
	if f.closed || ctx.Err() != nil {
		f.mu.Unlock()
		return nil, net.ErrClosed
	}
	d := f.dialerLocked()
	f.mu.Unlock()
	return d.DialContext(ctx, "tcp", strings.TrimSpace(remoteAddr))
}

// Forward ensures a local 127.0.0.1:<ephemeral> loopback TCP listener exists for remoteAddr and
// returns its address. Repeated calls for the same remoteAddr reuse the existing listener.
func (f *BridgeForwarder) Forward(remoteAddr string) (string, error) {
	return f.forward(forwardKey{addr: strings.TrimSpace(remoteAddr)}, false)
}

// ForwardForNetwork exposes a separate loopback entry for one confirmed hub network.
func (f *BridgeForwarder) ForwardForNetwork(networkID, remoteAddr string) (string, error) {
	if networkID == "" || strings.ContainsRune(networkID, 0) {
		return "", bridge.ErrInvalidRequest
	}
	return f.forward(forwardKey{network: networkID, scope: networkID, addr: strings.TrimSpace(remoteAddr)}, false)
}

// forward prevents overlapping targets on different networks sharing a listener.
func (f *BridgeForwarder) forward(target forwardKey, allowDirect bool) (string, error) {
	if target.addr == "" || strings.ContainsRune(target.addr, 0) {
		return "", errors.New("mesh: empty forward target")
	}

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return "", errors.New("mesh: bridge forwarder closed")
	}
	if allowDirect || f.snapshot.Available {
		key, err := f.snapshot.targetKey(target.network, target.addr)
		if err != nil || target.scope != "" && target.scope != key.scope {
			f.mu.Unlock()
			if err != nil {
				return "", err
			}
			return "", bridge.ErrUnavailable
		}
		target = key
		if allowDirect && key.scope == "" && !f.snapshot.UserspaceMode && !netaddr.IsHostname(key.addr) {
			f.mu.Unlock()
			return key.addr, nil
		}
	}
	if e, ok := f.forwards[target]; ok {
		f.armIdleLocked(target, e)
		addr := e.localAddr
		f.mu.Unlock()
		return addr, nil
	}
	generation := f.generation
	status := f.snapshot.Status
	f.mu.Unlock()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	localAddr := ln.Addr().String()
	lctx, cancel := context.WithCancel(context.Background())

	f.mu.Lock()
	// Check ownership again after Listen without discarding work on unrelated updates.
	if f.closed || generation != f.generation || !sameNetwork(status, f.snapshot.Status, target.network) || !target.valid(f.snapshot) {
		f.mu.Unlock()
		cancel()
		_ = ln.Close()
		return "", errors.New("mesh: bridge forwarder closed")
	}
	if e, ok := f.forwards[target]; ok {
		f.armIdleLocked(target, e)
		addr := e.localAddr
		f.mu.Unlock()
		cancel()
		_ = ln.Close()
		return addr, nil
	}
	if len(f.forwards) >= 128 {
		f.mu.Unlock()
		cancel()
		_ = ln.Close()
		return "", errors.New("mesh: too many active forwards")
	}
	entry := &forwardEntry{localAddr: localAddr, ln: ln, cancel: cancel}
	f.forwards[target] = entry
	f.localSet[localAddr] = true
	f.armIdleLocked(target, entry)
	f.mu.Unlock()

	go f.serve(lctx, entry, target)
	return localAddr, nil
}

// armIdleLocked expires unused listeners without polling or interrupting a live stream.
func (f *BridgeForwarder) armIdleLocked(target forwardKey, e *forwardEntry) {
	if e.active != 0 || f.forwards[target] != e {
		return
	}
	e.until = time.Now().Add(f.idleLimit)
	if e.timer != nil {
		e.timer.Reset(f.idleLimit)
		return
	}
	e.timer = time.AfterFunc(f.idleLimit, func() {
		f.mu.Lock()
		if f.forwards[target] != e || e.active != 0 || time.Now().Before(e.until) {
			f.mu.Unlock()
			return
		}
		delete(f.forwards, target)
		delete(f.localSet, e.localAddr)
		f.mu.Unlock()
		e.cancel()
		_ = e.ln.Close()
	})
}

// OwnsAddr reports whether addr is an active loopback listener managed by this BridgeForwarder.
func (f *BridgeForwarder) OwnsAddr(addr string) bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.localSet[strings.TrimSpace(addr)]
}

// Reset closes all active loopback forwarders without closing the forwarder permanently (used
// when EasyTier MyGo disconnects or changes dataplane).
func (f *BridgeForwarder) Reset() {
	f.mu.Lock()
	f.generation++
	f.snapshot = AssistantSnapshot{}
	f.dialer = nil
	entries := f.forwards
	for _, e := range entries {
		e.cancel()
		if e.timer != nil {
			e.timer.Stop()
		}
	}
	f.forwards = map[forwardKey]*forwardEntry{}
	f.localSet = map[string]bool{}
	f.mu.Unlock()
	for _, e := range entries {
		_ = e.ln.Close()
	}
}

// Close permanently stops all loopback forwarders.
func (f *BridgeForwarder) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	f.Reset()
}

// serve counts accepted streams until both directions exit or the owning generation is canceled.
func (f *BridgeForwarder) serve(ctx context.Context, e *forwardEntry, target forwardKey) {
	for {
		local, err := e.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		if f.forwards[target] != e || f.closed {
			f.mu.Unlock()
			_ = local.Close()
			return
		}
		e.active++
		e.timer.Stop()
		f.mu.Unlock()
		go func(lc net.Conn) {
			defer func() { f.mu.Lock(); e.active--; f.armIdleLocked(target, e); f.mu.Unlock() }()
			stopLocal := context.AfterFunc(ctx, func() { _ = lc.Close() })
			defer stopLocal()
			tuneTCP(lc)
			dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			var remote net.Conn
			var err error
			if target.scope != "" {
				d := dialer.New(dialer.Config{ForceProxy: true, OpenProxyConn: func(ctx context.Context) (net.Conn, error) { return f.client.OpenSOCKS5ForNetwork(ctx, target.scope) }})
				remote, err = d.DialContext(dctx, "tcp", target.addr)
			} else {
				remote, err = f.DialOverlay(dctx, target.addr)
			}
			cancel()
			if err != nil {
				_ = lc.Close()
				return
			}
			tuneTCP(remote)
			stopRemote := context.AfterFunc(ctx, func() { _ = remote.Close() })
			defer stopRemote()
			pipeConns(lc, remote)
		}(local)
	}
}

// tuneTCP keeps forwarding immediate. A forward may carry a quiet subscription,
// so only the actual streaming protocol should request fast keepalive probes.
func tuneTCP(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 5 * time.Minute, Interval: 30 * time.Second, Count: 3})
	}
}

func pipeConns(a, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		buf := make([]byte, 32*1024)
		_, _ = io.CopyBuffer(a, b, buf)
		done <- struct{}{}
	}()
	go func() {
		buf := make([]byte, 32*1024)
		_, _ = io.CopyBuffer(b, a, buf)
		done <- struct{}{}
	}()
	<-done
	_ = a.Close()
	_ = b.Close()
	<-done
}
