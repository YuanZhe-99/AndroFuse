package companion

import (
	"bufio"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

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
	if err := json.Unmarshal(env.Payload, &req); err != nil || s.handler.OnPairRequest == nil || !compatibleComputerIDs(req.ComputerID, req.NodeID) {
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
		EndpointVersion:     EndpointSnapshotVersion,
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
	res, _, err := AttemptPairingSAS(ctx, ctx, addr, clientName, onCode)
	return res, err
}

// AttemptPairingSAS limits TCP and TLS setup to dialCtx, then uses ctx on the same
// connection for user confirmation. Once started is true, never retry automatically.
func AttemptPairingSAS(ctx, dialCtx context.Context, addr, clientName string, onCode func(string)) (res PairResponse, started bool, err error) {
	if ctx.Err() != nil {
		return res, false, ctx.Err()
	}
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
	raw, err := dialCompanionTLS(dialCtx, dialer, strings.TrimSpace(addr))
	if err != nil {
		return res, false, err
	}
	conn := raw.(*tls.Conn)
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	code, err := DerivePairSAS(conn.ConnectionState(), peerDER)
	if err != nil {
		return res, false, err
	}
	if dialCtx.Err() != nil {
		return res, false, dialCtx.Err()
	}
	if ctx.Err() != nil {
		return res, false, ctx.Err()
	}
	if onCode != nil {
		onCode(code)
	}
	br := bufio.NewReaderSize(conn, 64*1024)
	c := &Client{conn: conn, br: br, enc: json.NewEncoder(conn)}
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
		return PairResponse{}, true, err
	}
	if !strings.EqualFold(res.CertFingerprint, gotFP) {
		return PairResponse{}, true, errors.New("companion certificate changed during pairing")
	}
	if strings.TrimSpace(res.Token) == "" {
		return PairResponse{}, true, errors.New("missing pairing token")
	}
	return res, true, ctx.Err()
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
	raw, err := dialCompanionTLS(ctx, dialer, strings.TrimSpace(addr))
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
