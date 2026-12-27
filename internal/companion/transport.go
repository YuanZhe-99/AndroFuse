package companion

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"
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
	WatchNotifications  func(changed func()) (stop func())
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
	// OnAuthenticated tracks a live transport by its verified token digest. The returned
	// callback runs once on close with the last successful status reply, or zero for streams.
	OnAuthenticated func(ownerHash string) func(lastStatus time.Time)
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
	noticeWatches     map[chan struct{}]struct{}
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

// ErrIdentity indicates conflicting application identities on an authenticated session.
var ErrIdentity = errors.New("companion identity mismatch")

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
