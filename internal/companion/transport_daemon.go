package companion

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"net"
	"strings"
	"time"
)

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
	tuneStreamConn(c.conn)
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
			tuneStreamConn(sc.conn)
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
