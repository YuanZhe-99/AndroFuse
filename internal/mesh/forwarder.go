package mesh

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/dialer"
)

// BridgeForwarder maps remote App Network Assistant overlay endpoints (Tailscale or EasyTier
// virtual IPs and *.mygo.internal scoped domains) onto reusable local 127.0.0.1:<ephemeral> TCP
// listeners backed by MyGo-Network/dialer. When the hub runs in userspace SOCKS5 or Android
// non-VPN coexistence mode (`android_userspace` / `CallerRouted == false`), connections tunnel
// transparently over bridge.Client.OpenSOCKS5 so Companion TLS, DeX, app windows, mirroring,
// audio, clipboard, file transfers, and ADB tunnels work without occupying a VPN slot.
type BridgeForwarder struct {
	client *bridge.Client

	mu       sync.Mutex
	status   bridge.Status
	dialer   *dialer.Dialer
	forwards map[string]*forwardEntry // keyed by normalized remote target "host:port"
	localSet map[string]bool          // active "127.0.0.1:<port>" addresses
	closed   bool
}

type forwardEntry struct {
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
		client:   client,
		forwards: map[string]*forwardEntry{},
		localSet: map[string]bool{},
	}
}

// UpdateStatus refreshes the cached bridge.Status used to select direct TUN vs SOCKS5 tunneling
// and Hub DNS resolution.
func (f *BridgeForwarder) UpdateStatus(st bridge.Status) {
	f.mu.Lock()
	if f.status.Dataplane != st.Dataplane ||
		f.status.CallerRouted != st.CallerRouted ||
		f.status.Socks5Addr != st.Socks5Addr ||
		f.status.DNSAddr != st.DNSAddr {
		f.dialer = nil
	}
	f.status = st
	f.mu.Unlock()
}

func (f *BridgeForwarder) dialerLocked() *dialer.Dialer {
	if f.dialer != nil {
		return f.dialer
	}
	st := f.status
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
	d := f.dialerLocked()
	f.mu.Unlock()
	return d.DialContext(ctx, "tcp", strings.TrimSpace(remoteAddr))
}

// Forward ensures a local 127.0.0.1:<ephemeral> loopback TCP listener exists for remoteAddr and
// returns its address. Repeated calls for the same remoteAddr reuse the existing listener.
func (f *BridgeForwarder) Forward(remoteAddr string) (string, error) {
	target := strings.TrimSpace(remoteAddr)
	if target == "" {
		return "", errors.New("mesh: empty forward target")
	}

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return "", errors.New("mesh: bridge forwarder closed")
	}
	if e, ok := f.forwards[target]; ok {
		addr := e.localAddr
		f.mu.Unlock()
		return addr, nil
	}
	f.mu.Unlock()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	localAddr := ln.Addr().String()
	lctx, cancel := context.WithCancel(context.Background())

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		cancel()
		_ = ln.Close()
		return "", errors.New("mesh: bridge forwarder closed")
	}
	if e, ok := f.forwards[target]; ok {
		addr := e.localAddr
		f.mu.Unlock()
		cancel()
		_ = ln.Close()
		return addr, nil
	}
	entry := &forwardEntry{localAddr: localAddr, ln: ln, cancel: cancel}
	f.forwards[target] = entry
	f.localSet[localAddr] = true
	f.mu.Unlock()

	go f.serve(lctx, ln, target)
	return localAddr, nil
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
	entries := f.forwards
	f.forwards = map[string]*forwardEntry{}
	f.localSet = map[string]bool{}
	f.mu.Unlock()
	for _, e := range entries {
		e.cancel()
		_ = e.ln.Close()
	}
}

// Close permanently stops all loopback forwarders.
func (f *BridgeForwarder) Close() {
	f.mu.Lock()
	f.closed = true
	entries := f.forwards
	f.forwards = map[string]*forwardEntry{}
	f.localSet = map[string]bool{}
	f.mu.Unlock()
	for _, e := range entries {
		e.cancel()
		_ = e.ln.Close()
	}
}

func (f *BridgeForwarder) serve(ctx context.Context, ln net.Listener, target string) {
	for {
		local, err := ln.Accept()
		if err != nil {
			return
		}
		go func(lc net.Conn) {
			tuneTCP(lc)
			dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			remote, err := f.DialOverlay(dctx, target)
			cancel()
			if err != nil {
				_ = lc.Close()
				return
			}
			tuneTCP(remote)
			pipeConns(lc, remote)
		}(local)
	}
}

func tuneTCP(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(3 * time.Second)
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
