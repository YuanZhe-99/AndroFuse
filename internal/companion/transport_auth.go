package companion

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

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

// handleConn authenticates a transport and owns it through the last request or stream.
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
	if err := json.Unmarshal(authEnv.Payload, &authReq); err != nil || !compatibleComputerIDs(authReq.ComputerID, authReq.NodeID) {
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
	if s.handler.OnPeerEndpoints != nil && authReq.AdvertisedEndpoints != nil {
		peerID := strings.TrimSpace(authReq.NodeID)
		if peerID == "" {
			peerID = strings.TrimSpace(authReq.ComputerID)
		}
		s.handler.OnPeerEndpoints(peerID, slices.Clone(authReq.AdvertisedEndpoints))
	}
	devName, maker, brand := s.identityExtras()
	if err := writeEnvelope(enc, authEnv.ID, "auth.res", AuthResponse{
		OK:                  true,
		NoticeWatch:         s.handler.WatchNotifications != nil && s.handler.ListNotifications != nil,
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
		EndpointVersion:     EndpointSnapshotVersion,
	}, ""); err != nil {
		return
	}
	var lastStatus time.Time
	if s.handler.OnAuthenticated != nil {
		closed := s.handler.OnAuthenticated(ownerHash)
		defer func() { closed(lastStatus) }()
	}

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
		switch env.Type {
		case "notification.watch":
			s.serveNoticeWatch(ctx, streamConn, enc, env)
		case "tunnel.open":
			tuneTunnelConn(streamConn)
			s.serveTunnel(streamConn, enc, env)
		case "daemon.open":
			tuneStreamConn(streamConn)
			s.serveDaemonOpen(streamConn, enc, env, ownerHash)
		case "daemon.ctrl":
			tuneStreamConn(streamConn)
			s.serveDaemonCtrl(streamConn, enc, env, ownerHash)
		case "daemon.file":
			s.serveDaemonFile(streamConn, enc, env)
		default:
			var resp Envelope
			if env.Type == "file.slice" {
				resp = s.acceptSlice(ownerHash, env)
			} else {
				resp = s.dispatch(env)
			}
			if err := enc.Encode(resp); err != nil {
				return
			}
			if env.Type == "status.get" && resp.Error == "" {
				lastStatus = time.Now()
			}
			if rErr != nil {
				return
			}
			continue
		}
		// Streams own the transport until disconnect, even after an initial status.get.
		lastStatus = time.Time{}
		return
	}
}
