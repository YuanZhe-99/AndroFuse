package companion

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/endpoints"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// Handler supplies device callbacks invoked by the authenticated TLS Companion Server.
type Handler struct {
	// Identity is the server's kept certificate (MarshalIdentity), so the fingerprint a desktop pinned
	// when pairing still matches after the Companion restarts; nil draws a new one.
	Identity       *tls.Certificate
	GetPermissions func() Permissions
	// NodeID returns the phone's canonical 16-hex MyGo NodeID; nil when unavailable.
	NodeID func() string
	// MeshHost returns the EasyTier hostname the phone joins networks under; nil for none.
	MeshHost func() string
	// IsTrustedPairPeer optionally reports whether a remote TCP address belongs to a verified
	// App Network Assistant overlay peer (Tailscale or EasyTier) permitted to request TLS SAS pairing.
	IsTrustedPairPeer func(net.Addr) bool
	// AdvertisedEndpoints optionally returns proxy-clean connectable host:port endpoints for this
	// Companion (LAN, .local, *.ts.net, *.et.net, *.mygo.internal), shared strictly after auth.
	AdvertisedEndpoints func() []string
	// OnPeerEndpoints optionally receives proxy-clean endpoints shared by an authenticated PC.
	OnPeerEndpoints func(computerID string, endpoints []string)
	// GetIdentity optionally supplies the phone's user-facing name, manufacturer, and brand for
	// AuthResponse and PairResponse so mesh-first pairings render proper device metadata at once.
	GetIdentity         func() (deviceName, manufacturer, brand string)
	GetStatus           func() DeviceStatus
	CaptureScreen       func() ([]byte, error)
	SleepScreen         func() bool
	OnClipboard         func(ClipboardMessage) error
	ReadClipboard       func() (string, error)
	ListNotifications   func() ([]NotificationEvent, error)
	ListFiles           func() ([]InboxEntry, error)
	ReadFile            func(string) ([]byte, error)
	ListFolder          func(string) ([]InboxEntry, error)
	ReadDocument        func(string) ([]byte, error)
	OnNotificationReply func(NotificationReply) error
	OnAppContinuity     func(AppContinuityRequest) (AppContinuityResponse, error)
	OnFilePush          func(name string, data []byte, shaHex string) (FilePushResponse, error)
	OnDisplayGuard      func(DisplayGuardRequest) (DisplayGuardResponse, error)
	OnMediaFrame        func(MediaFrameRequest) (MediaFrameResponse, error)
	OnMeshJoin          func(MeshJoinRequest) (MeshJoinResponse, error)
	// OnTunnel opens a loopback connection to this phone's Wireless debugging port for a
	// "tunnel.open" request; it refuses any other port (`INV-07`).
	OnTunnel func(port int) (net.Conn, error)
	// OnDaemonStream opens a scrcpy-server video (and optional control and audio) stream through
	// the persistent UID 2000 daemon for a `daemon.open` request (`PLAN` §9.2).
	OnDaemonStream func(DaemonStreamRequest) (DaemonStream, error)
	// OnDaemonDropDeX ends the Native DeX desktop the daemon keeps after its stream ended, when
	// token names it (`daemon.dex.drop`).
	OnDaemonDropDeX func(token string)
	// OnDaemonResizeDeX resizes the active Native DeX loopback named by token (`daemon.dex.resize`).
	OnDaemonResizeDeX func(token string, width, height, dpi int) bool
	// OnWirelessDebugOff turns the phone's Wireless debugging off through the daemon and reports
	// whether it is off (`adb.wireless_off`, `INV-07`).
	OnWirelessDebugOff func() bool
	// OnDaemonFile receives req.Size bytes from r, already checked against req.SHA256, and hands
	// them to the daemon (`daemon.file`).
	OnDaemonFile func(req DaemonFileRequest, r io.Reader) error
	// OnListApps returns launchable applications on the phone for an `apps.list` request.
	OnListApps func(AppListRequest) ([]DaemonAppEntry, error)
	// OnPairRequest asks the phone's user to allow an adb-connected desktop; it blocks until
	// they answer (or the host gives up) and reports whether they allowed it.
	OnPairRequest func(PairRequest) bool
	// IssueToken returns a new token for the computer req names once its pairing was allowed,
	// and CheckToken whether token belongs to a paired computer (recording that it connected);
	// both nil means one shared token (the Server's own) for every computer.
	IssueToken func(req PairRequest) (string, error)
	CheckToken func(req AuthRequest) bool
}

const (
	maxPreAuthLineBytes = 8 << 10
	maxAuthLineBytes    = 24 << 20
	maxUnauthConns      = 32
)

// Server serves authenticated TLS 1.3 Companion NDJSON requests.
type Server struct {
	cert        tls.Certificate
	fingerprint string
	model       string
	androidRel  string
	sdkInt      int
	handler     Handler
	unauthSem   chan struct{}

	mu                sync.Mutex
	token             string
	listeners         []net.Listener
	pendingCtrl       map[string]pendingCtrlEntry
	activeStreams     map[string]DaemonStream
	clients           map[net.Conn]string
	uploads           map[string]*upload
	authFailures      map[string]authFailEntry
	pairFails         int
	pairCooldownUntil time.Time
	closed            bool
	wg                sync.WaitGroup
}

type authFailEntry struct {
	count        int
	windowStart  time.Time
	blockedUntil time.Time
}

type pendingCtrlEntry struct {
	conn      net.Conn
	ownerHash string
}

// DaemonStream is one daemon session the phone side opened: its streams (Ctrl and Audio nil when
// not asked for), what DaemonStreamResponse reports, and Close, which ends the session.
type DaemonStream struct {
	AppReceipt         string
	SessionID          string
	Video, Ctrl, Audio net.Conn
	DisplayID          int
	DexResumed         bool
	DexToken           string
	Close              func()
}

// DaemonStreams is the desktop side of a daemon session (OpenDaemonStream).
type DaemonStreams struct {
	AppReceipt         string
	Video, Ctrl, Audio net.Conn
	DisplayID          int
	DexResumed         bool
	DexToken           string
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

func (b *bufferedConn) NetConn() net.Conn {
	return b.Conn
}

// ErrFingerprint means the Companion answered with another certificate than the one pinned at
// pairing: it was reinstalled, or is another phone.
var ErrFingerprint = errors.New("companion cert fingerprint mismatch")

// GenerateSelfSignedCert creates an in-memory ECDSA P-256 certificate and colon-separated SHA-256 fingerprint.
func GenerateSelfSignedCert(commonName string) (tls.Certificate, string, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNum, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	now := time.Now().Add(-1 * time.Hour)
	tmpl := x509.Certificate{
		SerialNumber: serialNum,
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    now,
		NotAfter:     now.Add(20 * 365 * 24 * time.Hour), // kept for the pairing's life; peers pin it, not its dates
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"androfuse.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	fp := certFingerprint(der)
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
		Leaf:        leaf,
	}
	return cert, fp, nil
}

func certFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// NewServer constructs an authenticated TLS 1.3 Companion Server.
func NewServer(token, deviceModel, androidRel string, sdk int, handler Handler) (*Server, error) {
	if strings.TrimSpace(token) == "" {
		var err error
		token, err = GeneratePairingToken()
		if err != nil {
			return nil, err
		}
	}
	var cert tls.Certificate
	var fp string
	if handler.Identity != nil && len(handler.Identity.Certificate) > 0 {
		cert, fp = *handler.Identity, certFingerprint(handler.Identity.Certificate[0])
	} else {
		var err error
		if cert, fp, err = GenerateSelfSignedCert("AndroFuse Companion"); err != nil {
			return nil, err
		}
	}
	return &Server{
		cert:         cert,
		fingerprint:  fp,
		token:        strings.TrimSpace(token),
		model:        deviceModel,
		androidRel:   androidRel,
		sdkInt:       sdk,
		handler:      handler,
		unauthSem:    make(chan struct{}, maxUnauthConns),
		authFailures: make(map[string]authFailEntry),
	}, nil
}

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

func readJSONLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > maxBytes {
			return nil, fmt.Errorf("frame exceeds %d byte limit", maxBytes)
		}
		if len(frag) > 0 {
			if len(buf) == 0 && err != bufio.ErrBufferFull {
				return bytes.TrimRight(frag, "\r\n"), err
			}
			buf = append(buf, frag...)
		}
		if err != bufio.ErrBufferFull {
			return bytes.TrimRight(buf, "\r\n"), err
		}
	}
}

func remoteIPKey(a net.Addr) string {
	if a == nil {
		return "unknown"
	}
	if a.Network() == "unix" {
		return "unix"
	}
	if ap, err := netip.ParseAddrPort(a.String()); err == nil {
		return ap.Addr().Unmap().String()
	}
	if h, _, err := net.SplitHostPort(a.String()); err == nil && h != "" {
		return h
	}
	return a.String()
}

func tokenOwnerHash(tok string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(tok)))
	return hex.EncodeToString(sum[:])
}

func (s *Server) authBlocked(ipKey string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.authFailures == nil {
		return false
	}
	e, ok := s.authFailures[ipKey]
	return ok && now.Before(e.blockedUntil)
}

func (s *Server) recordAuthFailure(ipKey string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.authFailures == nil {
		s.authFailures = make(map[string]authFailEntry)
	}
	e := s.authFailures[ipKey]
	if e.windowStart.IsZero() || now.Sub(e.windowStart) > time.Minute {
		e = authFailEntry{count: 1, windowStart: now}
	} else {
		e.count++
	}
	if e.count >= 5 {
		backoff := time.Duration(e.count-4) * 5 * time.Second
		if backoff > time.Minute {
			backoff = time.Minute
		}
		e.blockedUntil = now.Add(backoff)
	}
	s.authFailures[ipKey] = e
}

func (s *Server) clearAuthFailures(ipKey string) {
	s.mu.Lock()
	if s.authFailures != nil {
		delete(s.authFailures, ipKey)
	}
	s.mu.Unlock()
}

func (s *Server) handleConn(ctx context.Context, conn net.Conn, trustedOverlay bool) {
	defer conn.Close()
	if s.unauthSem != nil {
		timer := time.NewTimer(2 * time.Second)
		select {
		case s.unauthSem <- struct{}{}:
			timer.Stop()
		case <-timer.C:
			return
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}
	var releaseOnce sync.Once
	releaseUnauth := func() {
		releaseOnce.Do(func() {
			if s.unauthSem != nil {
				<-s.unauthSem
			}
		})
	}
	defer releaseUnauth()

	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(conn, maxPreAuthLineBytes)
	enc := json.NewEncoder(conn)

	firstLine, err := readJSONLine(br, maxPreAuthLineBytes)
	if len(firstLine) == 0 && err != nil {
		return
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return
	}
	var authEnv Envelope
	if uErr := json.Unmarshal(firstLine, &authEnv); uErr == nil && authEnv.Type == "pair.request" {
		s.handlePair(conn, enc, authEnv, trustedOverlay)
		return
	}
	if authEnv.Type != "auth" {
		_ = enc.Encode(Envelope{Type: "auth.res", Error: "auth frame required"})
		return
	}
	var authReq AuthRequest
	if err := json.Unmarshal(authEnv.Payload, &authReq); err != nil {
		_ = enc.Encode(Envelope{ID: authEnv.ID, Type: "auth.res", Error: "invalid auth payload"})
		return
	}
	ipKey := remoteIPKey(conn.RemoteAddr())
	now := time.Now()
	if s.authBlocked(ipKey, now) {
		_ = writeEnvelope(enc, authEnv.ID, "auth.res", AuthResponse{OK: false, Error: "too many authentication failures; try again shortly"}, "too many authentication failures; try again shortly")
		return
	}
	// Register the transport before the permission check to close the revocation race.
	ownerHash := tokenOwnerHash(authReq.Token)
	s.mu.Lock()
	if s.clients != nil {
		s.clients[conn] = ownerHash
	}
	s.mu.Unlock()
	if !s.tokenOK(authReq) {
		s.recordAuthFailure(ipKey, now)
		_ = writeEnvelope(enc, authEnv.ID, "auth.res", AuthResponse{OK: false, Error: "invalid pairing token"}, "invalid pairing token")
		return
	}
	s.clearAuthFailures(ipKey)
	releaseUnauth()
	_ = conn.SetDeadline(time.Time{})
	if s.handler.OnPeerEndpoints != nil && len(authReq.AdvertisedEndpoints) > 0 {
		peerID := strings.TrimSpace(authReq.NodeID)
		if peerID == "" {
			peerID = strings.TrimSpace(authReq.ComputerID)
		}
		s.handler.OnPeerEndpoints(peerID, append([]string(nil), authReq.AdvertisedEndpoints...))
	}
	devName, maker, brand := s.identityExtras()
	_ = writeEnvelope(enc, authEnv.ID, "auth.res", AuthResponse{
		OK:                  true,
		FileChunks:          s.handler.OnFilePush != nil,
		DeviceModel:         s.model,
		DeviceName:          devName,
		Manufacturer:        maker,
		Brand:               brand,
		AndroidRelease:      s.androidRel,
		SDKInt:              s.sdkInt,
		CertFingerprint:     s.fingerprint,
		Permissions:         s.permissions(),
		NodeID:              s.nodeIDHex(),
		MeshHost:            s.meshHost(),
		AdvertisedEndpoints: s.advertisedEndpoints(),
	}, "")

	for {
		line, rErr := readJSONLine(br, maxAuthLineBytes)
		if len(line) == 0 && rErr != nil {
			return
		}
		if ctx.Err() != nil {
			return
		}
		var env Envelope
		if err := json.Unmarshal(line, &env); err != nil {
			_ = enc.Encode(Envelope{Type: "error", Error: fmt.Sprintf("invalid json: %v", err)})
			if rErr != nil {
				return
			}
			continue
		}
		streamConn := net.Conn(&bufferedConn{Conn: conn, r: br})
		if env.Type == "tunnel.open" {
			tuneStreamConn(streamConn)
			s.serveTunnel(streamConn, enc, env)
			return
		}
		if env.Type == "daemon.open" {
			tuneStreamConn(streamConn)
			s.serveDaemonOpen(streamConn, enc, env, ownerHash)
			return
		}
		if env.Type == "daemon.ctrl" {
			tuneStreamConn(streamConn)
			s.serveDaemonCtrl(streamConn, enc, env, ownerHash)
			return
		}
		if env.Type == "daemon.file" {
			s.serveDaemonFile(streamConn, enc, env)
			return
		}
		var resp Envelope
		if env.Type == "file.slice" {
			resp = s.acceptSlice(ownerHash, env)
		} else {
			resp = s.dispatch(env)
		}
		if err := enc.Encode(resp); err != nil {
			return
		}
		if rErr != nil {
			return
		}
	}
}

func (s *Server) dispatch(env Envelope) Envelope {
	perms := s.permissions()
	switch env.Type {
	case "file.list", "file.read", "folder.list", "folder.read", "clipboard.get", "notification.list":
		return s.readShared(env, perms)
	case "status.get":
		var st DeviceStatus
		if (perms.Telemetry || perms.ScreenShare) && s.handler.GetStatus != nil {
			st = s.handler.GetStatus()
		}
		if !perms.Telemetry {
			// Preserve only screen capabilities. A battery permission must not decide whether a window opens.
			st = DeviceStatus{BatteryPct: -1, ScreenShareAllowed: perms.ScreenShare && st.ScreenShareAllowed,
				DaemonReady: st.DaemonReady, DaemonProto: st.DaemonProto, DaemonTrustedDisplay: st.DaemonTrustedDisplay, DaemonFDVerified: st.DaemonFDVerified}
		}
		st.Permissions = &perms
		if !perms.ADBBeacon {
			st.WirelessADBPort = 0
			st.WirelessADBPairPort = 0
			st.WifiIPv4 = ""
		}
		if len(st.AdvertisedEndpoints) == 0 {
			st.AdvertisedEndpoints = s.advertisedEndpoints()
		}
		return mustEnvelope(env.ID, "status.res", st)

	case "screen.capture":
		failure := Envelope{ID: env.ID, Type: "screen.capture.res", Error: "screen capture unavailable"}
		if !perms.ScreenShare || s.handler.CaptureScreen == nil {
			return failure
		}
		png, err := s.handler.CaptureScreen()
		if err != nil || !validScreenPNG(png) || !s.permissions().ScreenShare {
			return failure
		}
		return mustEnvelope(env.ID, "screen.capture.res", png)
	case "screen.sleep":
		if !perms.ScreenShare || s.handler.SleepScreen == nil || !s.handler.SleepScreen() {
			return Envelope{ID: env.ID, Type: "screen.sleep.res", Error: "screen control unavailable"}
		}
		return mustEnvelope(env.ID, "screen.sleep.res", true)
	case "apps.list":
		if !perms.ScreenShare {
			return Envelope{ID: env.ID, Type: "apps.list.res", Error: "screen sharing permission disabled"}
		}
		if s.handler.OnListApps == nil {
			return Envelope{ID: env.ID, Type: "apps.list.res", Error: "app list unavailable"}
		}
		var req AppListRequest
		if len(env.Payload) > 0 {
			_ = json.Unmarshal(env.Payload, &req)
		}
		apps, err := s.handler.OnListApps(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "apps.list.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "apps.list.res", AppListResponse{Apps: apps})

	case "clipboard.set":
		if !perms.Clipboard {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: "clipboard permission disabled"}
		}
		var msg ClipboardMessage
		if err := json.Unmarshal(env.Payload, &msg); err != nil {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: err.Error()}
		}
		if s.handler.OnClipboard == nil || len(msg.Text) > 64<<10 || msg.Text == "" {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: "clipboard unavailable"}
		}
		if err := s.handler.OnClipboard(msg); err != nil {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: "phone clipboard unavailable"}
		}
		return mustEnvelope(env.ID, "clipboard.res", map[string]any{"ok": true})

	case "notification.reply":
		if !perms.Notifications {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: "notification permission disabled"}
		}
		var rep NotificationReply
		if err := json.Unmarshal(env.Payload, &rep); err != nil {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: err.Error()}
		}
		if s.handler.OnNotificationReply == nil || len(rep.ID) > 1024 || rep.ID == "" || rep.ReplyText == "" || len(rep.ReplyText) > 4096 {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: "reply unavailable"}
		}
		if err := s.handler.OnNotificationReply(rep); err != nil {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: "phone reply unavailable"}
		}
		return mustEnvelope(env.ID, "notification.reply.res", map[string]any{"ok": true})

	case "app.continuity":
		if !perms.AppContinuity {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: "app continuity permission disabled"}
		}
		var req AppContinuityRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: err.Error()}
		}
		if s.handler.OnAppContinuity == nil {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: "app continuity unavailable"}
		}
		res, err := s.handler.OnAppContinuity(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "app.continuity.res", res)

	case "file.push":
		if !perms.FileTransfer {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file transfer permission disabled"}
		}
		var req FilePushRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: err.Error()}
		}
		cleanName, err := SanitizeFileName(req.Name)
		if err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: err.Error()}
		}
		if req.Size < 0 || req.Size > MaxFilePushBytes {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file size out of bounds"}
		}
		raw, err := base64.StdEncoding.DecodeString(req.DataBase64)
		if err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: fmt.Sprintf("decode file payload: %v", err)}
		}
		if len(raw) > MaxFilePushBytes || int64(len(raw)) != req.Size {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "decoded file exceeds size cap"}
		}
		sum := sha256.Sum256(raw)
		sumHex := hex.EncodeToString(sum[:])
		if req.SHA256 != "" && !strings.EqualFold(req.SHA256, sumHex) {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file SHA-256 mismatch"}
		}
		if s.handler.OnFilePush == nil || !s.permissions().FileTransfer {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file transfer unavailable"}
		}
		res, err := s.handler.OnFilePush(cleanName, raw, sumHex)
		if err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file save failed"}
		}
		return mustEnvelope(env.ID, "file.push.res", res)

	case "mesh.join":
		var req MeshJoinRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "mesh.join.res", Error: err.Error()}
		}
		if s.handler.OnMeshJoin == nil {
			return Envelope{ID: env.ID, Type: "mesh.join.res", Error: "this companion cannot join a mesh"}
		}
		res, err := s.handler.OnMeshJoin(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "mesh.join.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "mesh.join.res", res)

	case "display.guard":
		if !perms.DisplayGuard {
			return Envelope{ID: env.ID, Type: "display.guard.res", Error: "display guard permission disabled"}
		}
		var req DisplayGuardRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "display.guard.res", Error: err.Error()}
		}
		if s.handler.OnDisplayGuard == nil {
			return mustEnvelope(env.ID, "display.guard.res", DisplayGuardResponse{CleanedCount: 0, Message: "no orphan displays found"})
		}
		res, err := s.handler.OnDisplayGuard(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "display.guard.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "display.guard.res", res)

	case "av.push":
		if !perms.MediaBridge {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: "media bridge permission disabled"}
		}
		var req MediaFrameRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: err.Error()}
		}
		if req.Kind != "mic_pcm" && req.Kind != "camera_jpeg" {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: "unsupported media frame kind"}
		}
		raw, err := base64.StdEncoding.DecodeString(req.DataBase64)
		if err != nil || len(raw) == 0 || len(raw) > MaxMediaFrameBytes {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: "invalid or oversized media frame payload"}
		}
		if s.handler.OnMediaFrame == nil {
			return mustEnvelope(env.ID, "av.push.res", MediaFrameResponse{
				OK:            true,
				ReceivedBytes: len(raw),
				Message:       "accepted",
			})
		}
		res, err := s.handler.OnMediaFrame(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "av.push.res", res)

	case "daemon.dex.drop":
		var req struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(env.Payload, &req)
		if perms.ScreenShare && s.handler.OnDaemonDropDeX != nil && req.Token != "" {
			s.handler.OnDaemonDropDeX(req.Token)
		}
		return mustEnvelope(env.ID, "daemon.dex.drop.res", map[string]any{"ok": true})

	case "daemon.dex.resize":
		var req DaemonResizeDeXRequest
		_ = json.Unmarshal(env.Payload, &req)
		ok := false
		if perms.ScreenShare && s.handler.OnDaemonResizeDeX != nil && req.Token != "" &&
			req.Width >= 320 && req.Width <= 7680 && req.Height >= 320 && req.Height <= 4320 && req.DPI >= 72 && req.DPI <= 640 {
			ok = s.handler.OnDaemonResizeDeX(req.Token, req.Width, req.Height, req.DPI)
		}
		return mustEnvelope(env.ID, "daemon.dex.resize.res", map[string]bool{"ok": ok})

	case "adb.wireless_off":
		// Recheck screen access on the phone in case it changed since the desktop's probe.
		if !perms.ScreenShare || s.handler.OnWirelessDebugOff == nil {
			return Envelope{ID: env.ID, Type: "adb.wireless_off.res", Error: "uid=2000 daemon is unavailable"}
		}
		return mustEnvelope(env.ID, "adb.wireless_off.res", map[string]bool{"off": s.handler.OnWirelessDebugOff()})

	default:
		return Envelope{ID: env.ID, Type: "error", Error: fmt.Sprintf("unknown request %q", env.Type)}
	}
}

func mustEnvelope(id, typ string, payload any) Envelope {
	b, _ := json.Marshal(payload)
	return Envelope{ID: id, Type: typ, Payload: b}
}

func writeEnvelope(enc *json.Encoder, id, typ string, payload any, errMsg string) error {
	b, _ := json.Marshal(payload)
	return enc.Encode(Envelope{ID: id, Type: typ, Payload: b, Error: errMsg})
}

// Client is an authenticated TLS 1.3 connection to an Android Companion server.
type Client struct {
	conn *tls.Conn
	br   *bufio.Reader
	enc  *json.Encoder
	peer AuthResponse

	mu    sync.Mutex
	reqID atomic.Uint64
}

// hijackConn returns a net.Conn reading any bytes already buffered in c.br before reading from
// c.conn, ensuring coalesced video/audio/tunnel handshake bytes following an NDJSON reply are
// never discarded.
func (c *Client) hijackConn() net.Conn {
	if c == nil || c.conn == nil {
		return nil
	}
	if c.br == nil {
		return c.conn
	}
	return &bufferedConn{Conn: c.conn, r: c.br}
}

// Dial connects to addr over TLS 1.3 (verifying expectedFingerprint when supplied) and authenticates with token.
func Dial(ctx context.Context, addr, token, expectedFingerprint string) (*Client, error) {
	dialer := &tls.Dialer{
		Config: &tls.Config{
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, // Verified explicitly via SHA-256 fingerprint pin below (INV-07).
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("missing companion peer certificate")
				}
				gotFP := certFingerprint(cs.PeerCertificates[0].Raw)
				if expectedFingerprint != "" && !strings.EqualFold(strings.TrimSpace(expectedFingerprint), gotFP) {
					return fmt.Errorf("%w: got %s", ErrFingerprint, gotFP)
				}
				return nil
			},
		},
	}
	rawConn, err := dialer.DialContext(ctx, "tcp", strings.TrimSpace(addr))
	if err != nil {
		return nil, err
	}
	tlsConn := rawConn.(*tls.Conn)
	br := bufio.NewReaderSize(tlsConn, 64*1024)

	c := &Client{
		conn: tlsConn,
		br:   br,
		enc:  json.NewEncoder(tlsConn),
	}
	var authRes AuthResponse
	cid := clientID()
	nid := ""
	if parsed, err := nodeid.Parse(cid); err == nil {
		nid = parsed.Hex()
	}
	if err := c.call(ctx, "auth", AuthRequest{
		Token:               strings.TrimSpace(token),
		ClientName:          clientName(),
		ComputerID:          cid,
		NodeID:              nid,
		AdvertisedEndpoints: localEndpoints(),
		ProtocolVersion:     ProtocolVersion,
	}, &authRes); err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	if !authRes.OK {
		_ = tlsConn.Close()
		msg := authRes.Error
		if msg == "" {
			msg = "companion authentication failed"
		}
		return nil, errors.New(msg)
	}
	tuneStreamConn(tlsConn)
	c.peer = authRes
	return c, nil
}

// PeerInfo returns the authenticated server metadata and granted permission set.
func (c *Client) PeerInfo() AuthResponse {
	return c.peer
}

// Close closes the underlying TLS 1.3 connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// validScreenPNG bounds the screenshot and rejects truncated pipes before storage or transmission.
func validScreenPNG(p []byte) bool {
	return len(p) <= 16<<20 && bytes.HasPrefix(p, []byte("\x89PNG\r\n\x1a\n")) && bytes.HasSuffix(p, []byte("\x00\x00\x00\x00IEND\xaeB`\x82"))
}

// CaptureScreen requests the Android primary screen through the paired screen-sharing service.
func (c *Client) CaptureScreen(ctx context.Context) ([]byte, error) {
	var png []byte
	if err := c.call(ctx, "screen.capture", struct{}{}, &png); err != nil {
		return nil, err
	}
	if !validScreenPNG(png) {
		return nil, errors.New("invalid screenshot")
	}
	return png, nil
}

// SleepScreen requests the same non-toggling sleep key as the ADB tray action.
func (c *Client) SleepScreen(ctx context.Context) error {
	var ok bool
	if err := c.call(ctx, "screen.sleep", struct{}{}, &ok); err != nil {
		return err
	}
	if !ok {
		return errors.New("screen sleep unavailable")
	}
	return nil
}

// GetStatus queries live battery, thermal, foreground package, and wireless ADB port beacon.
func (c *Client) GetStatus(ctx context.Context) (DeviceStatus, error) {
	var st DeviceStatus
	err := c.call(ctx, "status.get", struct{}{}, &st)
	return st, err
}

// ListAppsWithKnown queries launchable applications through Enhanced mode, omitting PNG icon
// payloads for any packages already cached on the desktop.
func (c *Client) ListAppsWithKnown(ctx context.Context, knownIcons []string) ([]DaemonAppEntry, error) {
	var res AppListResponse
	if err := c.call(ctx, "apps.list", AppListRequest{KnownIcons: knownIcons}, &res); err != nil {
		return nil, err
	}
	return res.Apps, nil
}

// ListApps queries launchable applications on the phone through the attached Enhanced mode daemon.
func (c *Client) ListApps(ctx context.Context) ([]DaemonAppEntry, error) {
	return c.ListAppsWithKnown(ctx, nil)
}

// SendClipboard pushes clipboard text to the Companion host.
func (c *Client) SendClipboard(ctx context.Context, seq uint64, text string) error {
	var out struct {
		OK bool `json:"ok"`
	}
	return c.call(ctx, "clipboard.set", ClipboardMessage{Seq: seq, Text: text, Source: "desktop"}, &out)
}

// RequestContinuity asks Companion to hand off or return a foreground application package.
func (c *Client) RequestContinuity(ctx context.Context, action, pkg string) (AppContinuityResponse, error) {
	var res AppContinuityResponse
	err := c.call(ctx, "app.continuity", AppContinuityRequest{Action: action, Package: pkg}, &res)
	return res, err
}

// ReplyNotification submits an inline reply for a synced notification ID.
func (c *Client) ReplyNotification(ctx context.Context, id, text string) error {
	var out struct {
		OK bool `json:"ok"`
	}
	return c.call(ctx, "notification.reply", NotificationReply{ID: id, ReplyText: text}, &out)
}

// PushFile uploads a bounded file payload with SHA-256 integrity verification.
func (c *Client) PushFile(ctx context.Context, name string, data []byte) (FilePushResponse, error) {
	clean, err := SanitizeFileName(name)
	if err != nil {
		return FilePushResponse{}, err
	}
	if len(data) > MaxFilePushBytes {
		return FilePushResponse{}, fmt.Errorf("file size %d exceeds %d limit", len(data), MaxFilePushBytes)
	}
	sum := sha256.Sum256(data)
	req := FilePushRequest{
		Name:       clean,
		Size:       int64(len(data)),
		SHA256:     hex.EncodeToString(sum[:]),
		DataBase64: base64.StdEncoding.EncodeToString(data),
	}
	var res FilePushResponse
	err = c.call(ctx, "file.push", req, &res)
	if err == nil && (res.BytesWritten != req.Size || res.SHA256 != req.SHA256) {
		return FilePushResponse{}, errors.New("incomplete file acknowledgement")
	}
	return res, err
}

// RunDisplayGuard triggers virtual display cleanup via Companion (`INV-03`).
func (c *Client) RunDisplayGuard(ctx context.Context) (DisplayGuardResponse, error) {
	var res DisplayGuardResponse
	err := c.call(ctx, "display.guard", DisplayGuardRequest{Action: "cleanup_orphans"}, &res)
	return res, err
}

// DerivePairSAS derives a 6-digit Short Authentication String bound to the active TLS 1.3
// handshake and server certificate DER bytes (`RFC 5705` / `ExportKeyingMaterial`), so an active
// TLS MitM proxy produces distinct codes on client and server (`INV-07`).
func DerivePairSAS(cs tls.ConnectionState, certDER []byte) (string, error) {
	if len(certDER) == 0 {
		return "", errors.New("missing peer certificate for SAS derivation")
	}
	ekm, err := cs.ExportKeyingMaterial("androfuse-pair-sas-v1", certDER, 8)
	if err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint64(ekm) % 1_000_000
	return fmt.Sprintf("%06d", n), nil
}

// handlePair answers a `pair.request` frame over:
//   - a verified local socket or loopback (`adb forward` / embedded mesh forward),
//   - a verified App Network Assistant / overlay peer (`trustedOverlay` via bridge.ListenInbound
//     or `Handler.IsTrustedPairPeer`), or
//   - a private RFC 1918 / ULA LAN peer (excluding Fake-IPs, sentinels, and carrier CGNAT).
//
// Security (`INV-07`, `INV-09`): public WAN, carrier CGNAT, Fake-IP, and sentinel sources are
// rejected; every non-local pairing requires TLS 1.3 session-bound `UseSAS: true` (`DerivePairSAS`),
// 3-choice confirmation on the phone, and failure cooldown throttling.
func (s *Server) handlePair(conn net.Conn, enc *json.Encoder, env Envelope, trustedOverlay bool) {
	rawConn := conn
	if tc, ok := conn.(*tls.Conn); ok {
		rawConn = tc.NetConn()
	}
	localOK := isLocal(conn.RemoteAddr()) && verifyLocalPeerCred(rawConn)
	overlayOK := trustedOverlay || (s.handler.IsTrustedPairPeer != nil && s.handler.IsTrustedPairPeer(conn.RemoteAddr()))
	lanOK := isPrivateLAN(conn.RemoteAddr())
	if !localOK && !overlayOK && !lanOK {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "pairing requests are only accepted over local adb, verified overlay, or private LAN"})
		return
	}
	now := time.Now()
	s.mu.Lock()
	cooldownUntil := s.pairCooldownUntil
	s.mu.Unlock()
	if now.Before(cooldownUntil) {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "too many pairing requests; wait before trying again"})
		return
	}
	var req PairRequest
	if err := json.Unmarshal(env.Payload, &req); err != nil || s.handler.OnPairRequest == nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "pairing is not available"})
		return
	}
	req.ClientName = SanitizeClientName(req.ClientName)
	req.ComputerID = SanitizeComputerID(req.ComputerID)
	if parsed, err := nodeid.Parse(req.NodeID); err == nil {
		req.NodeID = parsed.Hex()
		if req.ComputerID == "" {
			req.ComputerID = req.NodeID
		}
	} else {
		req.NodeID = ""
	}
	req.Code = strings.TrimSpace(req.Code)

	recordPairFailure := func() {
		s.mu.Lock()
		s.pairFails++
		if s.pairFails >= 2 {
			d := time.Duration(s.pairFails) * 3 * time.Second
			if d > 30*time.Second {
				d = 30 * time.Second
			}
			s.pairCooldownUntil = time.Now().Add(d)
		}
		s.mu.Unlock()
	}

	// Non-local pairing (verified overlay or private LAN) strictly requires TLS 1.3 + SAS binding.
	if !localOK && !req.UseSAS {
		recordPairFailure()
		_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "TLS session-bound pairing (SAS) is required over network routes"})
		return
	}

	if tc, ok := conn.(*tls.Conn); ok && len(s.cert.Certificate) > 0 {
		serverSAS, sErr := DerivePairSAS(tc.ConnectionState(), s.cert.Certificate[0])
		if req.UseSAS {
			if sErr != nil || subtle.ConstantTimeCompare([]byte(req.Code), []byte(serverSAS)) != 1 {
				recordPairFailure()
				_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "pairing TLS session mismatch"})
				return
			}
			req.Code = serverSAS
		} else if !ValidPairCode(req.Code) {
			recordPairFailure()
			_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "invalid pairing code"})
			return
		}
	} else {
		if !localOK || !ValidPairCode(req.Code) {
			recordPairFailure()
			_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "invalid pairing code"})
			return
		}
	}

	_, secured := conn.(*tls.Conn)
	req.ScreenOff = secured && req.UseSAS && s.sdkInt >= 34 && s.permissions().ScreenShare
	_ = conn.SetDeadline(time.Now().Add(PairWait + 10*time.Second))
	// Pairing has exactly one request. EOF or another frame cancels the prompt. The caller
	// closes the connection after writing the reply, which also releases this reader.
	disconnected := make(chan struct{})
	req.Disconnected = disconnected
	go func() {
		var b [1]byte
		_, _ = conn.Read(b[:])
		close(disconnected)
	}()
	if !s.handler.OnPairRequest(req) {
		recordPairFailure()
		_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: "pairing was declined on the phone"})
		return
	}
	select {
	case <-disconnected:
		return
	default:
	}
	s.mu.Lock()
	s.pairFails = 0
	s.pairCooldownUntil = time.Time{}
	s.mu.Unlock()

	tok, err := s.issueToken(req)
	if err != nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "pair.res", Error: err.Error()})
		return
	}
	devName, maker, brand := s.identityExtras()
	perms := s.permissions()
	var initStatus *DeviceStatus
	if perms.Telemetry && s.handler.GetStatus != nil {
		st := s.handler.GetStatus()
		if !perms.ADBBeacon {
			st.WirelessADBPort = 0
			st.WirelessADBPairPort = 0
			st.WifiIPv4 = ""
		}
		initStatus = &st
	}
	_ = writeEnvelope(enc, env.ID, "pair.res", PairResponse{
		Token:               tok,
		CertFingerprint:     s.fingerprint,
		Port:                s.tcpPort(),
		Model:               s.model,
		DeviceName:          devName,
		Manufacturer:        maker,
		Brand:               brand,
		AndroidRelease:      s.androidRel,
		SDKInt:              s.sdkInt,
		NodeID:              s.nodeIDHex(),
		MeshHost:            s.meshHost(),
		AdvertisedEndpoints: s.advertisedEndpoints(),
		Status:              initStatus,
	}, "")
}

func (s *Server) identityExtras() (deviceName, manufacturer, brand string) {
	if s.handler.GetIdentity != nil {
		return s.handler.GetIdentity()
	}
	return "", "", ""
}

// RequestPairingSAS connects to the Companion at addr over TLS 1.3, derives a 6-digit Short
// Authentication String bound to the live TLS handshake (`DerivePairSAS`), passes that code to
// onCode for display on the desktop, and requests user confirmation on the phone (`INV-07`).
// Returns: the pairing token and certificate fingerprint verified against the TLS peer cert.
func RequestPairingSAS(ctx context.Context, addr, clientName string, onCode func(code string)) (PairResponse, error) {
	var gotFP string
	var peerDER []byte
	dialer := &tls.Dialer{Config: &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // The fingerprint is returned to the caller and pinned for Dial.
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("missing companion peer certificate")
			}
			peerDER = cs.PeerCertificates[0].Raw
			gotFP = certFingerprint(peerDER)
			return nil
		},
	}}
	raw, err := dialer.DialContext(ctx, "tcp", strings.TrimSpace(addr))
	if err != nil {
		return PairResponse{}, err
	}
	conn := raw.(*tls.Conn)
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	code, err := DerivePairSAS(conn.ConnectionState(), peerDER)
	if err != nil {
		return PairResponse{}, err
	}
	if onCode != nil {
		onCode(code)
	}
	br := bufio.NewReaderSize(conn, 64*1024)
	c := &Client{conn: conn, br: br, enc: json.NewEncoder(conn)}
	var res PairResponse
	cid := clientID()
	nid := ""
	if parsed, err := nodeid.Parse(cid); err == nil {
		nid = parsed.Hex()
	}
	if err := c.call(ctx, "pair.request", PairRequest{
		ClientName: SanitizeClientName(clientName),
		Code:       code,
		ComputerID: cid,
		NodeID:     nid,
		UseSAS:     true,
	}, &res); err != nil {
		return PairResponse{}, err
	}
	if !strings.EqualFold(res.CertFingerprint, gotFP) {
		return PairResponse{}, errors.New("companion certificate changed during pairing")
	}
	return res, nil
}

// RequestPairing asks the phone at addr (`adb forward` or mesh forward) to pair, showing
// clientName and code there and waiting for the phone's user to answer. When code is empty,
// RequestPairingSAS is used instead.
// Returns: the pairing token and the certificate fingerprint, already checked against the TLS
// connection, for Dial.
func RequestPairing(ctx context.Context, addr, clientName, code string) (PairResponse, error) {
	if strings.TrimSpace(code) == "" {
		return RequestPairingSAS(ctx, addr, clientName, nil)
	}
	var gotFP string
	dialer := &tls.Dialer{Config: &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // The fingerprint is returned to the caller and pinned for Dial.
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("missing companion peer certificate")
			}
			gotFP = certFingerprint(cs.PeerCertificates[0].Raw)
			return nil
		},
	}}
	raw, err := dialer.DialContext(ctx, "tcp", strings.TrimSpace(addr))
	if err != nil {
		return PairResponse{}, err
	}
	conn := raw.(*tls.Conn)
	defer conn.Close()
	br := bufio.NewReaderSize(conn, 64*1024)
	c := &Client{conn: conn, br: br, enc: json.NewEncoder(conn)}
	var res PairResponse
	cid := clientID()
	nid := ""
	if parsed, err := nodeid.Parse(cid); err == nil {
		nid = parsed.Hex()
	}
	if err := c.call(ctx, "pair.request", PairRequest{
		ClientName: SanitizeClientName(clientName),
		Code:       strings.TrimSpace(code),
		ComputerID: cid,
		NodeID:     nid,
	}, &res); err != nil {
		return PairResponse{}, err
	}
	if !strings.EqualFold(res.CertFingerprint, gotFP) {
		return PairResponse{}, errors.New("companion certificate changed during pairing")
	}
	return res, nil
}

// JoinMesh asks the phone to join the desktop's EasyTier network (sent only when the user chose
// to during pairing, `INV-07`).
func (c *Client) JoinMesh(ctx context.Context, req MeshJoinRequest) (MeshJoinResponse, error) {
	var res MeshJoinResponse
	err := c.call(ctx, "mesh.join", req, &res)
	return res, err
}

// PushMediaFrame delivers a PC mic PCM or webcam JPEG frame to Android Companion (`INV-09`).
func (c *Client) PushMediaFrame(ctx context.Context, req MediaFrameRequest) (MediaFrameResponse, error) {
	var res MediaFrameResponse
	err := c.call(ctx, "av.push", req, &res)
	return res, err
}

func (c *Client) call(ctx context.Context, typ string, payload any, dst any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(8 * time.Second))
	}
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()

	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	id := fmt.Sprintf("r%d", c.reqID.Add(1))
	if err := c.enc.Encode(Envelope{ID: id, Type: typ, Payload: b}); err != nil {
		return err
	}
	line, err := readJSONLine(c.br, maxAuthLineBytes)
	if len(line) == 0 && err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("companion closed connection")
		}
		return err
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var resp Envelope
	if err := json.Unmarshal(line, &resp); err != nil {
		return err
	}
	if resp.ID != id {
		return errors.New("unexpected companion response id")
	}
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	if dst != nil && len(resp.Payload) > 0 {
		if err := json.Unmarshal(resp.Payload, dst); err != nil {
			return err
		}
	}
	return nil
}

// isLocal reports whether a peer reached the server over the local socket or loopback, which is
// how `adb forward` delivers it.
func isLocal(a net.Addr) bool {
	if a == nil {
		return false
	}
	if a.Network() == "unix" {
		return true
	}
	ap, err := netip.ParseAddrPort(a.String())
	return err == nil && ap.Addr().Unmap().IsLoopback()
}

var fusionULA = netip.MustParsePrefix("fd4d:7947:6f00::/48")

// isPrivateLAN reports whether a is an RFC 1918 or non-Fusion IPv6 ULA private LAN peer,
// explicitly rejecting proxy Fake-IPs (198.18.0.0/15), cellular CGNAT (100.64.0.0/10), EasyTier
// MyGo Fusion sentinels (100.100.100.x, fd4d:7947:6f00::/48), loopback, link-local, and WAN (`INV-07`).
func isPrivateLAN(a net.Addr) bool {
	if a == nil || a.Network() == "unix" {
		return false
	}
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return false
	}
	addr := ap.Addr().Unmap()
	if addr.Is6() && fusionULA.Contains(addr) {
		return false
	}
	ip := net.IP(addr.AsSlice())
	if ip == nil || ip.IsLoopback() || !ip.IsPrivate() {
		return false
	}
	return !netaddr.IsInvalidProxyOrReservedIP(ip) && !netaddr.IsCGNATIP(ip)
}

func (s *Server) advertisedEndpoints() []string {
	if s.handler.AdvertisedEndpoints == nil {
		return nil
	}
	eps := s.handler.AdvertisedEndpoints()
	if len(eps) == 0 {
		return nil
	}
	return append([]string(nil), eps...)
}

// tcpPort returns the port of the server's TCP listener, or 0 without one.
func (s *Server) tcpPort() int {
	if ap, err := netip.ParseAddrPort(s.Addr()); err == nil {
		return int(ap.Port())
	}
	return 0
}

// TunnelRequest asks the Companion to join this connection to its own Wireless debugging port.
type TunnelRequest struct {
	Port int `json:"port"`
}

// serveTunnel answers "tunnel.open": after a successful reply the connection stops carrying
// NDJSON and becomes a byte pipe to the phone's Wireless debugging port, until either side closes.
// Notes: needs the cross-network port helper permission; the handler only accepts the port that
// answers as Wireless debugging (`INV-07`). The desktop sends nothing until it reads the reply, so
// no tunnel bytes sit in the line scanner.
func (s *Server) serveTunnel(conn net.Conn, enc *json.Encoder, env Envelope) {
	var req TunnelRequest
	_ = json.Unmarshal(env.Payload, &req)
	if !s.permissions().ADBBeacon || s.handler.OnTunnel == nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "tunnel.res", Error: "cross-network port helper permission disabled"})
		return
	}
	target, err := s.handler.OnTunnel(req.Port)
	if err != nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "tunnel.res", Error: err.Error()})
		return
	}
	defer target.Close()
	if err := enc.Encode(Envelope{ID: env.ID, Type: "tunnel.res"}); err != nil {
		return
	}
	pipe(conn, target)
}

func unwrapTCPConn(c net.Conn) *net.TCPConn {
	for c != nil {
		switch x := c.(type) {
		case *net.TCPConn:
			return x
		case *tls.Conn:
			c = x.NetConn()
		case *bufferedConn:
			c = x.Conn
		default:
			return nil
		}
	}
	return nil
}

// tuneStreamConn disables Nagle's algorithm and enables fast TCP keepalive on TCP/TLS stream
// sockets so small packets flow immediately and half-open cellular/Wi-Fi switches fail fast.
func tuneStreamConn(c net.Conn) {
	if tcp := unwrapTCPConn(c); tcp != nil {
		_ = tcp.SetNoDelay(true)
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(3 * time.Second)
	}
}

// tuneVideoConn applies low-latency stream socket options and caps kernel send buffering on video
// streams so slow 5G or relay paths exert backpressure instead of queuing seconds of frames.
func tuneVideoConn(c net.Conn) {
	tuneStreamConn(c)
	if tcp := unwrapTCPConn(c); tcp != nil {
		_ = tcp.SetWriteBuffer(64 * 1024)
	}
}

// pipe copies both ways between a and b until one side ends, then closes both.
func pipe(a, b net.Conn) {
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

// DialTunnel opens a new authenticated connection to the Companion at addr and turns it into a
// byte pipe to the phone's Wireless debugging port (see serveTunnel).
// Returns: the connection, which the caller closes.
func DialTunnel(ctx context.Context, addr, token, fingerprint string, port int) (net.Conn, error) {
	c, err := Dial(ctx, addr, token, fingerprint)
	if err != nil {
		return nil, err
	}
	if err := c.call(ctx, "tunnel.open", TunnelRequest{Port: port}, nil); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c.hijackConn(), nil
}

// ServeTunnels listens on a free loopback port and joins each connection to a new tunnel to the
// Companion at addr, so adb can reach the phone's Wireless debugging port as 127.0.0.1:<port>.
// Returns: the loopback address; the listener and its tunnels stop when ctx ends.
func ServeTunnels(ctx context.Context, addr, token, fingerprint string, port int) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	go func() {
		for {
			local, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
				remote, err := DialTunnel(dctx, addr, token, fingerprint, port)
				cancel()
				if err != nil {
					_ = local.Close()
					return
				}
				pipe(local, remote)
			}()
		}
	}()
	return ln.Addr().String(), nil
}

// DisconnectComputer closes every authenticated transport belonging to a forgotten client.
func (s *Server) DisconnectComputer(hash string) {
	if hash != "" {
		s.mu.Lock()
		s.discardLocked(hash)
		s.mu.Unlock()
		s.disconnectClients(hash)
	}
}

// disconnectClients closes matching connections outside the server mutex, including idle requests.
func (s *Server) disconnectClients(hash string) {
	s.mu.Lock()
	var conns []net.Conn
	for c, owner := range s.clients {
		if hash == "" || hash == owner {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

// StopStreams interrupts active video, control and audio when access is revoked on the phone.
func (s *Server) StopStreams() {
	s.mu.Lock()
	live := s.activeStreams
	s.activeStreams = nil
	s.pendingCtrl = nil
	s.mu.Unlock()
	for _, ds := range live {
		for _, stream := range []net.Conn{ds.Ctrl, ds.Audio, ds.Video} {
			if stream != nil {
				_ = stream.Close()
			}
		}
	}
}

func (s *Server) serveDaemonOpen(conn net.Conn, enc *json.Encoder, env Envelope, ownerHash string) {
	if !s.permissions().ScreenShare {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.open.res", Error: "screen sharing permission disabled"})
		return
	}
	if s.handler.OnDaemonStream == nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.open.res", Error: "uid=2000 daemon streaming is unavailable"})
		return
	}
	var req DaemonStreamRequest
	if json.Unmarshal(env.Payload, &req) != nil || req.StartApp != "" && (req.Generation == "" || (req.AppDisplayPolicy != "isolated" && req.AppDisplayPolicy != "auto") || req.NewDisplay == "" || !req.Control) {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.open.res", Error: "invalid stream or app display policy"})
		return
	}
	_ = conn.SetDeadline(time.Time{})
	ds, err := s.handler.OnDaemonStream(req)
	if err != nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.open.res", Error: err.Error()})
		return
	}
	defer func() {
		_ = ds.Video.Close()
		if ds.Close != nil {
			ds.Close()
		}
	}()
	pending := map[string]net.Conn{}
	if ds.Ctrl != nil {
		pending[ds.SessionID] = ds.Ctrl
	}
	if ds.Audio != nil {
		pending[ds.SessionID+"/audio"] = ds.Audio
	}
	s.mu.Lock()
	if s.activeStreams == nil {
		s.activeStreams = make(map[string]DaemonStream)
	}
	if _, duplicate := s.activeStreams[ds.SessionID]; duplicate || ds.SessionID == "" || s.closed {
		s.mu.Unlock()
		for _, side := range pending {
			_ = side.Close()
		}
		return
	}
	s.activeStreams[ds.SessionID] = ds
	if s.pendingCtrl == nil {
		s.pendingCtrl = make(map[string]pendingCtrlEntry)
	}
	for key, c := range pending {
		s.pendingCtrl[key] = pendingCtrlEntry{conn: c, ownerHash: ownerHash}
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.activeStreams[ds.SessionID].Video == ds.Video {
			delete(s.activeStreams, ds.SessionID)
		}
		s.mu.Unlock()
	}()
	if !s.permissions().ScreenShare {
		s.StopStreams()
		return
	}
	dropPending := func() {
		s.mu.Lock()
		var stale []net.Conn
		for key := range pending {
			if e, ok := s.pendingCtrl[key]; ok && e.conn == pending[key] {
				delete(s.pendingCtrl, key)
				stale = append(stale, e.conn)
			}
		}
		s.mu.Unlock()
		for _, c := range stale {
			_ = c.Close()
		}
	}
	if len(pending) > 0 {
		time.AfterFunc(30*time.Second, dropPending)
	}
	res := DaemonStreamResponse{
		AppReceipt: ds.AppReceipt,
		SessionID:  ds.SessionID,
		DisplayID:  ds.DisplayID,
		DexResumed: ds.DexResumed,
		DexToken:   ds.DexToken,
		Audio:      ds.Audio != nil,
	}
	if err := writeEnvelope(enc, env.ID, "daemon.open.res", res, ""); err != nil {
		dropPending()
		return
	}
	tuneVideoConn(conn)
	pipe(conn, ds.Video)
	// The session is over: an audio or control stream nobody attached goes too.
	dropPending()
}

func (s *Server) serveDaemonCtrl(conn net.Conn, enc *json.Encoder, env Envelope, ownerHash string) {
	if !s.permissions().ScreenShare {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.ctrl.res", Error: "screen sharing permission disabled"})
		return
	}
	var req DaemonCtrlRequest
	_ = json.Unmarshal(env.Payload, &req)
	key := req.SessionID
	switch req.Stream {
	case "", "control":
	case "audio":
		key += "/audio"
	default:
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.ctrl.res", Error: "unknown daemon stream"})
		return
	}
	s.mu.Lock()
	e, ok := s.pendingCtrl[key]
	if !ok {
		s.mu.Unlock()
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.ctrl.res", Error: "daemon control session not found or timed out"})
		return
	}
	if subtle.ConstantTimeCompare([]byte(e.ownerHash), []byte(ownerHash)) != 1 {
		s.mu.Unlock()
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.ctrl.res", Error: "daemon control session unauthorized"})
		return
	}
	delete(s.pendingCtrl, key)
	s.mu.Unlock()
	defer e.conn.Close()
	_ = conn.SetDeadline(time.Time{})
	if err := enc.Encode(Envelope{ID: env.ID, Type: "daemon.ctrl.res"}); err != nil {
		return
	}
	if req.Stream == "audio" {
		tuneVideoConn(conn)
	}
	pipe(conn, e.conn)
}

// serveDaemonFile answers "daemon.file": it reads exactly req.Size raw bytes after the request,
// checks their SHA-256 and passes them to the handler, then replies.
// Notes: needs ScreenShare (Enhanced mode); the daemon itself accepts only its pinned copies or an
// update of this Companion's own package and signer.
func (s *Server) serveDaemonFile(conn net.Conn, enc *json.Encoder, env Envelope) {
	var req DaemonFileRequest
	if err := json.Unmarshal(env.Payload, &req); err != nil || req.Size <= 0 || req.Size > MaxDaemonFileBytes ||
		(req.Kind != "scrcpy" && req.Kind != "app-server" && req.Kind != "helper" && req.Kind != "apk") || len(req.SHA256) != 64 {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.file.res", Error: "invalid daemon file request"})
		return
	}
	if !s.permissions().ScreenShare || s.handler.OnDaemonFile == nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.file.res", Error: "uid=2000 daemon file transfer is unavailable"})
		return
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Minute))
	// The desktop waits for this go-ahead, so no file bytes sit in the line reader.
	if err := enc.Encode(Envelope{ID: env.ID, Type: "daemon.file.ready"}); err != nil {
		return
	}
	h := sha256.New()
	err := s.handler.OnDaemonFile(req, &digestReader{r: io.LimitReader(conn, req.Size), h: h, want: req.SHA256, size: req.Size})
	if err != nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.file.res", Error: err.Error()})
		return
	}
	_ = enc.Encode(Envelope{ID: env.ID, Type: "daemon.file.res"})
}

// digestReader reads exactly size bytes and fails the final read unless their SHA-256 is want.
type digestReader struct {
	r    io.Reader
	h    hash.Hash
	want string
	size int64
	n    int64
}

func (d *digestReader) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	d.h.Write(p[:n])
	d.n += int64(n)
	if errors.Is(err, io.EOF) {
		if d.n != d.size {
			return n, io.ErrUnexpectedEOF
		}
		if !strings.EqualFold(hex.EncodeToString(d.h.Sum(nil)), d.want) {
			return n, errors.New("file SHA-256 mismatch")
		}
	}
	return n, err
}

// dialDaemonSideWithRetry dials an auxiliary control/audio stream connection with brief backoff
// on transient overlay or single-waiter bridge accept gaps, aborting immediately on cancellation
// or certificate mismatch.
func dialDaemonSideWithRetry(ctx context.Context, addr, token, fingerprint string, maxAttempts int) (*Client, error) {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := range maxAttempts {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		sc, err := Dial(dctx, addr, token, fingerprint)
		cancel()
		if err == nil {
			return sc, nil
		}
		lastErr = err
		if errors.Is(err, ErrFingerprint) || ctx.Err() != nil || attempt == maxAttempts-1 {
			break
		}
		delay := time.Duration(attempt+1) * 150 * time.Millisecond
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, lastErr
}

func isPermanentDaemonCtrlErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") ||
		strings.Contains(msg, "timed out") ||
		strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "permission disabled") ||
		strings.Contains(msg, "unknown daemon stream") ||
		errors.Is(err, ErrFingerprint)
}

// OpenDaemonStream turns c, an authenticated connection, into the video stream of a new daemon
// session. Control is pre-dialed in parallel (with retry and fresh-redial fallback if the link
// drops while DeX starts), and optional audio is attached after control so auxiliary streams
// never collide on single-waiter userspace bridge listeners.
// Returns: the streams, which the caller closes; c is consumed either way.
func OpenDaemonStream(ctx context.Context, c *Client, addr, token, fingerprint string, req DaemonStreamRequest) (DaemonStreams, error) {
	type side struct {
		c   *Client
		err error
	}
	ctrlDialCtx, ctrlDialCancel := context.WithCancel(ctx)
	defer ctrlDialCancel()

	ctrlCh := make(chan side, 1)
	if !req.Control {
		ctrlCh <- side{}
	} else {
		go func() {
			sc, err := dialDaemonSideWithRetry(ctrlDialCtx, addr, token, fingerprint, 3)
			ctrlCh <- side{sc, err}
		}()
	}

	wait, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var res DaemonStreamResponse
	if err := c.call(wait, "daemon.open", req, &res); err != nil {
		_ = c.Close()
		ctrlDialCancel()
		if s := <-ctrlCh; s.c != nil {
			_ = s.c.Close()
		}
		return DaemonStreams{}, err
	}
	out := DaemonStreams{
		AppReceipt: res.AppReceipt,
		Video:      c.hijackConn(),
		DisplayID:  res.DisplayID,
		DexResumed: res.DexResumed,
		DexToken:   res.DexToken,
	}

	attachStream := func(pre *Client, stream string) (net.Conn, error) {
		tryClient := func(sc *Client) (net.Conn, error) {
			cWait, cCancel := context.WithTimeout(ctx, 12*time.Second)
			defer cCancel()
			if err := sc.call(cWait, "daemon.ctrl", DaemonCtrlRequest{SessionID: res.SessionID, Stream: stream}, nil); err != nil {
				_ = sc.Close()
				return nil, err
			}
			return sc.hijackConn(), nil
		}
		var lastErr error
		if pre != nil {
			conn, err := tryClient(pre)
			if err == nil {
				return conn, nil
			}
			lastErr = err
			if isPermanentDaemonCtrlErr(err) || ctx.Err() != nil {
				return nil, err
			}
		}
		for attempt := range 2 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if attempt > 0 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(200 * time.Millisecond):
				}
			}
			sc, err := dialDaemonSideWithRetry(ctx, addr, token, fingerprint, 2)
			if err != nil {
				lastErr = err
				if errors.Is(err, ErrFingerprint) {
					return nil, err
				}
				continue
			}
			conn, err := tryClient(sc)
			if err == nil {
				return conn, nil
			}
			lastErr = err
			if isPermanentDaemonCtrlErr(err) {
				return nil, err
			}
		}
		return nil, lastErr
	}

	if req.Control {
		s := <-ctrlCh
		ctrl, err := attachStream(s.c, "")
		if err != nil {
			_ = out.Video.Close()
			return DaemonStreams{}, err
		}
		out.Ctrl = ctrl
	} else if s := <-ctrlCh; s.c != nil {
		_ = s.c.Close()
	}

	if res.Audio && req.Audio {
		// Dial optional audio after control attaches so single-waiter userspace bridge acceptors
		// never race control vs audio; a session without sound still shows the screen.
		out.Audio, _ = attachStream(nil, "audio")
	}
	return out, nil
}

// DialDaemonStream connects to the Companion at addr and opens a daemon session on it
// (OpenDaemonStream).
func DialDaemonStream(ctx context.Context, addr, token, fingerprint string, req DaemonStreamRequest) (DaemonStreams, error) {
	c, err := Dial(ctx, addr, token, fingerprint)
	if err != nil {
		return DaemonStreams{}, err
	}
	return OpenDaemonStream(ctx, c, addr, token, fingerprint, req)
}

// DropDaemonDeX asks the phone to end the Native DeX desktop its daemon keeps after a stream
// ended (the desktop closed that window), when token names it.
func (c *Client) DropDaemonDeX(ctx context.Context, token string) error {
	return c.call(ctx, "daemon.dex.drop", map[string]string{"token": token}, nil)
}

// ResizeDaemonDeX asks the phone's daemon to resize the active Native DeX loopback identified by token.
// Returns: whether the active DeX helper accepted the resize request.
func (c *Client) ResizeDaemonDeX(ctx context.Context, token string, width, height, dpi int) (bool, error) {
	var res struct {
		OK bool `json:"ok"`
	}
	err := c.call(ctx, "daemon.dex.resize", DaemonResizeDeXRequest{Token: token, Width: width, Height: height, DPI: dpi}, &res)
	return res.OK, err
}

// WirelessDebugOff asks the phone to turn Wireless debugging off through its daemon.
// Returns: whether the phone reports it off.
func (c *Client) WirelessDebugOff(ctx context.Context) (bool, error) {
	var res struct {
		Off bool `json:"off"`
	}
	err := c.call(ctx, "adb.wireless_off", struct{}{}, &res)
	return res.Off, err
}

// SendDaemonFile streams data to the phone's daemon (`daemon.file`): kind "scrcpy", "app-server" or "helper"
// restores that copy, "apk" installs a Companion update. c cannot be used afterwards.
func (c *Client) SendDaemonFile(ctx context.Context, kind string, data []byte) error {
	sum := sha256.Sum256(data)
	if err := c.call(ctx, "daemon.file", DaemonFileRequest{Kind: kind, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}, nil); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	}
	if _, err := c.conn.Write(data); err != nil {
		return err
	}
	line, err := readJSONLine(c.br, maxAuthLineBytes)
	if len(line) == 0 && err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("companion closed connection")
		}
		return err
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var resp Envelope
	if err := json.Unmarshal(line, &resp); err != nil {
		return err
	}
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	return nil
}

// MarshalIdentity encodes cert (certificate and private key) as PEM, for the phone to keep sealed.
func MarshalIdentity(cert tls.Certificate) ([]byte, error) {
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		return nil, err
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	return append(out, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})...), nil
}

// ParseIdentity decodes what MarshalIdentity wrote.
func ParseIdentity(b []byte) (tls.Certificate, error) {
	return tls.X509KeyPair(b, b)
}

// tokenOK checks an auth request's token: with the phone's own pairings (Handler.CheckToken), else
// against the one shared token, in constant time.
func (s *Server) tokenOK(req AuthRequest) bool {
	if s.handler.CheckToken != nil {
		return s.handler.CheckToken(req)
	}
	s.mu.Lock()
	expected := s.token
	s.mu.Unlock()
	return subtle.ConstantTimeCompare([]byte(req.Token), []byte(expected)) == 1
}

// issueToken is the token an allowed pairing returns: the computer's own (Handler.IssueToken),
// else the shared one.
func (s *Server) issueToken(req PairRequest) (string, error) {
	if s.handler.IssueToken != nil {
		return s.handler.IssueToken(req)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token, nil
}

// self is how this process introduces itself to Companions (SetClient).
var self struct {
	sync.Mutex
	id, name    string
	endpointsFn func() []string
}

// SetClient sets the id and name this computer gives Companions when it pairs and connects, so a
// phone keeps one pairing per computer and lists it by name.
func SetClient(id, name string) {
	self.Lock()
	self.id, self.name = id, name
	self.Unlock()
}

// SetLocalEndpointsProvider configures a callback returning this desktop's proxy-clean
// AdvertisedEndpoints for authenticated AuthRequest frames.
func SetLocalEndpointsProvider(fn func() []string) {
	self.Lock()
	self.endpointsFn = fn
	self.Unlock()
}

func localEndpoints() []string {
	self.Lock()
	fn := self.endpointsFn
	self.Unlock()
	if fn == nil {
		return nil
	}
	eps := fn()
	if len(eps) == 0 {
		return nil
	}
	return append([]string(nil), eps...)
}

func clientID() string {
	self.Lock()
	defer self.Unlock()
	return self.id
}

func clientName() string {
	self.Lock()
	defer self.Unlock()
	if self.name == "" {
		return "AndroFuse-Desktop"
	}
	return self.name
}
