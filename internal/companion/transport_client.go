package companion

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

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
					return ErrFingerprint
				}
				return nil
			},
		},
	}
	rawConn, err := dialCompanionTLS(ctx, dialer, strings.TrimSpace(addr))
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
	stopAuth := context.AfterFunc(ctx, func() { _ = tlsConn.Close() })
	defer stopAuth()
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
		EndpointVersion:     EndpointSnapshotVersion,
		ProtocolVersion:     ProtocolVersion,
	}, &authRes); err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	if !stopAuth() || ctx.Err() != nil {
		_ = tlsConn.Close()
		return nil, ctx.Err()
	}
	if !authRes.OK {
		_ = tlsConn.Close()
		msg := authRes.Error
		if msg == "" {
			msg = "companion authentication failed"
		}
		return nil, errors.New(msg)
	}
	if authRes.CertFingerprint != "" && !strings.EqualFold(authRes.CertFingerprint, certFingerprint(tlsConn.ConnectionState().PeerCertificates[0].Raw)) {
		_ = tlsConn.Close()
		return nil, ErrFingerprint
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
	if err == nil && !compatibleComputerIDs(c.peer.NodeID, st.NodeID) {
		return DeviceStatus{}, ErrIdentity
	}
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
