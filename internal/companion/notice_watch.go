package companion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

// ErrNoticesUnavailable signals permission loss or an unavailable system listener.
var ErrNoticesUnavailable = errors.New("notification access unavailable")

// noticeChanged coalesces bursts without delaying the Android callback.
func noticeChanged(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// NotificationsChanged wakes subscribers for a local permission change.
func (s *Server) NotificationsChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.noticeWatches {
		noticeChanged(ch)
	}
}

// serveNoticeWatch transfers ownership of this authenticated connection to a one-way
// snapshot stream. The reader detects disconnects without a heartbeat or an activity lease.
func (s *Server) serveNoticeWatch(ctx context.Context, conn net.Conn, enc *json.Encoder, env Envelope) {
	fail := Envelope{ID: env.ID, Type: "notification.watch.res", Error: ErrNoticesUnavailable.Error()}
	if s.handler.WatchNotifications == nil || !s.permissions().Notifications {
		_ = enc.Encode(fail)
		return
	}
	if tcp := unwrapTCPConn(conn); tcp != nil {
		_ = tcp.SetKeepAlive(false)
	}
	changes := make(chan struct{}, 1)
	s.mu.Lock()
	if s.noticeWatches == nil {
		s.noticeWatches = make(map[chan struct{}]struct{})
	}
	s.noticeWatches[changes] = struct{}{}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.noticeWatches, changes); s.mu.Unlock() }()
	stop := s.handler.WatchNotifications(func() { noticeChanged(changes) })
	defer stop()
	done := make(chan struct{})
	_ = conn.SetReadDeadline(time.Now().Add(11 * time.Minute))
	go func() {
		defer close(done)
		var b [1]byte
		_, _ = conn.Read(b[:])
	}()
	defer func() { _ = conn.Close(); <-done }()
	var last []byte
	for ctx.Err() == nil {
		resp := s.readShared(Envelope{ID: env.ID, Type: "notification.list"}, s.permissions())
		_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
		if resp.Error != "" || !s.permissions().Notifications {
			_ = enc.Encode(fail)
			return
		}
		if !bytes.Equal(resp.Payload, last) {
			_ = conn.SetReadDeadline(time.Now().Add(11 * time.Minute))
			resp.Type = fail.Type
			if enc.Encode(resp) != nil {
				return
			}
			last = resp.Payload
		}
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-changes:
		}
		// Batch a burst of posts and removals. No timer runs during quiet periods.
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-time.After(250 * time.Millisecond):
		}
		select {
		case <-changes:
		default:
		}
	}
}

// WatchNotifications exclusively owns c until cancellation or disconnect. A long idle
// deadline lets a lost route be revalidated without periodic application heartbeats.
func (c *Client) WatchNotifications(ctx context.Context, receive func([]NotificationEvent)) error {
	if !c.peer.NoticeWatch || !c.peer.Permissions.Notifications {
		return ErrNoticesUnavailable
	}
	if tcp := unwrapTCPConn(c.conn); tcp != nil {
		_ = tcp.SetKeepAlive(false)
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	_ = c.conn.SetDeadline(time.Now().Add(8 * time.Second))
	if err := c.enc.Encode(Envelope{ID: "watch", Type: "notification.watch"}); err != nil {
		return err
	}
	for ctx.Err() == nil {
		line, err := readJSONLine(c.br, maxAuthLineBytes)
		if err != nil {
			return err
		}
		var resp Envelope
		if json.Unmarshal(line, &resp) != nil || resp.ID != "watch" || resp.Type != "notification.watch.res" || resp.Error != "" {
			return ErrNoticesUnavailable
		}
		var items []NotificationEvent
		if json.Unmarshal(resp.Payload, &items) != nil || len(items) > 100 {
			return ErrNoticesUnavailable
		}
		receive(items)
		_ = c.conn.SetReadDeadline(time.Now().Add(10 * time.Minute))
	}
	return ctx.Err()
}
