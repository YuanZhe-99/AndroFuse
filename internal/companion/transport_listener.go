package companion

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"

	"github.com/YuanZhe-99/MyGo-Network/endpoints"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// Listen adds a TLS 1.3 listener on addr: a TCP address (for example `0.0.0.0:34567` or
// `127.0.0.1:0`), or `@name` for a Linux abstract local socket, which `adb forward
// localabstract:name` reaches without a fixed TCP port (see LocalSocket).
// Notes: call it once per address before Serve; every listener shares the certificate and token.
func (s *Server) Listen(addr string) error {
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{s.cert},
	}
	network := "tcp"
	if strings.HasPrefix(addr, "@") {
		network = "unix"
	}
	raw, err := net.Listen(network, addr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.listeners = append(s.listeners, tls.NewListener(raw, cfg))
	s.closed = false
	s.mu.Unlock()
	return nil
}

// ListenDynamic binds a TLS 1.3 TCP listener on host using endpoints.ListenDynamicTCP:
// when preferredPort > 0 and free it reuses that port so cached peers reconnect immediately;
// when preferredPort == 0 or occupied by another app it falls back to :0 for a kernel-assigned
// free dynamic port. Returns the actual bound TCP port.
func (s *Server) ListenDynamic(host string, preferredPort int) (int, error) {
	raw, port, err := endpoints.ListenDynamicTCP(host, preferredPort)
	if err != nil {
		return 0, err
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{s.cert},
	}
	s.mu.Lock()
	s.listeners = append(s.listeners, tls.NewListener(raw, cfg))
	s.closed = false
	s.mu.Unlock()
	return int(port), nil
}

// Serve accepts authenticated TLS clients on every listener until ctx is cancelled or Close is
// called.
// Returns: nil after Close, or the first accept error that was not caused by closing.
func (s *Server) Serve(ctx context.Context) error {
	s.mu.Lock()
	lns := append([]net.Listener(nil), s.listeners...)
	s.mu.Unlock()
	if len(lns) == 0 {
		return errors.New("companion server not listening")
	}

	go func() {
		<-ctx.Done()
		_ = s.Close()
	}()

	errs := make(chan error, len(lns))
	for _, ln := range lns {
		go func() { errs <- s.accept(ctx, ln) }()
	}
	var first error
	for range lns {
		if err := <-errs; err != nil && first == nil {
			first = err
			_ = s.Close()
		}
	}
	s.wg.Wait()
	return first
}

// ServeBridgeListener wraps rawLn (for example bridge.Client.ListenInbound in Android non-VPN
// userspace mode) in TLS 1.3 and serves authenticated Companion and verified-overlay pairing
// connections until ctx ends or rawLn closes, without closing the Server's primary listeners.
func (s *Server) ServeBridgeListener(ctx context.Context, rawLn net.Listener) error {
	if rawLn == nil {
		return errors.New("companion bridge listener is nil")
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{s.cert},
	}
	ln := tls.NewListener(rawLn, cfg)
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	return s.acceptTrusted(ctx, ln, true)
}

// ServeBridgeConn wraps one inbound virtual stream accepted by bridge.Manager's OnInbound
// callback in TLS 1.3 and serves it with trustedOverlay=true on the Server's certificate.
func (s *Server) ServeBridgeConn(ctx context.Context, rawConn net.Conn) {
	if rawConn == nil {
		return
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{s.cert},
	}
	tlsConn := tls.Server(rawConn, cfg)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = tlsConn.Close()
		return
	}
	if s.clients == nil {
		s.clients = make(map[net.Conn]string)
	}
	s.clients[tlsConn] = ""
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		defer func() { s.mu.Lock(); delete(s.clients, tlsConn); s.mu.Unlock() }()
		s.handleConn(ctx, tlsConn, true)
	}()
}

// accept serves connections from ln until it is closed.
func (s *Server) accept(ctx context.Context, ln net.Listener) error {
	return s.acceptTrusted(ctx, ln, false)
}

// acceptTrusted serves connections from ln, marking connections accepted from a verified
// App Network Assistant inbound channel with trustedOverlay=true.
func (s *Server) acceptTrusted(ctx context.Context, ln net.Listener, trustedOverlay bool) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			return err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return nil
		}
		if s.clients == nil {
			s.clients = make(map[net.Conn]string)
		}
		s.clients[conn] = ""
		s.wg.Add(1)
		s.mu.Unlock()
		go func(c net.Conn) {
			defer s.wg.Done()
			defer func() { s.mu.Lock(); delete(s.clients, c); s.mu.Unlock() }()
			s.handleConn(ctx, c, trustedOverlay)
		}(conn)
	}
}

// ListenAndServe binds addr and serves until ctx expires or Close is called.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	if err := s.Listen(addr); err != nil {
		return err
	}
	return s.Serve(ctx)
}

// Close closes every TLS listener and waits for active client handlers.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	lns := s.listeners
	s.listeners = nil
	s.mu.Unlock()
	var err error
	for _, ln := range lns {
		err = errors.Join(err, ln.Close())
	}
	s.StopStreams()
	s.DiscardUploads()
	s.disconnectClients("")
	s.wg.Wait()
	return err
}

// Addr returns the bound TCP listener address, or "" if stopped or listening only locally.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ln := range s.listeners {
		if ln.Addr().Network() == "tcp" {
			return ln.Addr().String()
		}
	}
	return ""
}

// Fingerprint returns the server's SHA-256 certificate fingerprint.
func (s *Server) Fingerprint() string {
	return s.fingerprint
}

// Token returns the current pairing token.
func (s *Server) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

// RotateToken replaces the pairing token with a fresh cryptographic token.
func (s *Server) RotateToken() (string, error) {
	tok, err := GeneratePairingToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.token = tok
	s.mu.Unlock()
	return tok, nil
}

// nodeIDHex is the phone's canonical 16-hex NodeID from the handler, "" when unavailable.
func (s *Server) nodeIDHex() string {
	if s.handler.NodeID != nil {
		if id, err := nodeid.Parse(s.handler.NodeID()); err == nil {
			return id.Hex()
		}
	}
	return ""
}

// meshHost is the phone's EasyTier hostname from the handler, "" when it has none.
func (s *Server) meshHost() string {
	if s.handler.MeshHost != nil {
		return s.handler.MeshHost()
	}
	return ""
}

func (s *Server) permissions() Permissions {
	if s.handler.GetPermissions != nil {
		return s.handler.GetPermissions()
	}
	return DefaultPermissions()
}
