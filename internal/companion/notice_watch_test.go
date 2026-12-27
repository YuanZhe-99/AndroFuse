package companion

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// TestNoticeWatch verifies quiet, batched delivery and live revocation on one pinned TLS socket.
func TestNoticeWatch(t *testing.T) {
	var allowed atomic.Bool
	allowed.Store(true)
	var reads, auth atomic.Int32
	thirdRead := make(chan struct{})
	var body atomic.Value
	body.Store("before")
	subscribed := make(chan func(), 1)
	stopped := make(chan struct{})
	closed := make(chan time.Time, 1)
	s, err := NewServer("fixture-notices", "fixture", "17", 37, Handler{
		OnAuthenticated: func(hash string) func(time.Time) {
			if hash != tokenOwnerHash("fixture-notices") {
				t.Error("wrong owner for authenticated session")
			}
			return func(status time.Time) { closed <- status }
		},
		CheckToken:         func(req AuthRequest) bool { auth.Add(1); return req.Token == "fixture-notices" },
		GetPermissions:     func() Permissions { return Permissions{Notifications: allowed.Load()} },
		WatchNotifications: func(fn func()) func() { subscribed <- fn; return func() { close(stopped) } },
		ListNotifications: func() ([]NotificationEvent, error) {
			if reads.Add(1) == 3 {
				close(thirdRead)
			}
			return []NotificationEvent{{ID: "fixture", Text: body.Load().(string)}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go s.Serve(ctx)
	c, err := Dial(ctx, s.Addr(), "fixture-notices", s.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.PeerInfo().NoticeWatch {
		t.Fatal("missing capability")
	}
	if _, err := c.GetStatus(ctx); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 5)
	done := make(chan error, 1)
	go func() { done <- c.WatchNotifications(ctx, func(items []NotificationEvent) { events <- items[0].Text }) }()
	var changed func()
	select {
	case changed = <-subscribed:
	case <-ctx.Done():
		t.Fatal("not subscribed")
	}
	receive := func(want string) {
		t.Helper()
		select {
		case got := <-events:
			if got != want {
				t.Fatal("wrong notification state", got)
			}
		case <-ctx.Done():
			t.Fatal("snapshot missing")
		}
	}
	receive("before")
	body.Store("after")
	for range 100 {
		changed()
	}
	receive("after")
	changed()
	select {
	case <-thirdRead:
	case <-ctx.Done():
		t.Fatal("invalidation did not reach provider")
	}
	if len(events) != 0 || reads.Load() != 3 || auth.Load() != 1 {
		t.Fatal("duplicate notification or connection", len(events), reads.Load(), auth.Load())
	}
	allowed.Store(false)
	s.NotificationsChanged()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNoticesUnavailable) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("permission revocation was ignored")
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("watch leaked")
	}
	if reads.Load() != 3 || len(events) != 0 {
		t.Fatal("queried notices after revocation")
	}
	select {
	case status := <-closed:
		if !status.IsZero() {
			t.Fatal("a closed subscription retained the preceding health check")
		}
	case <-ctx.Done():
		t.Fatal("authenticated session outlived the subscription")
	}
}

// TestListenerFailureRetiresAll closes a single listener independently of the owning context.
func TestListenerFailureRetiresAll(t *testing.T) {
	s, err := NewServer("fixture-listener", "fixture", "17", 37, Handler{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for range 2 {
		if err := s.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
	}
	first := s.listeners[0]
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.Background()) }()
	_ = first.Close()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) || s.Addr() != "" {
			t.Fatal("stale listener after accept failure", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("other listener kept failed service alive")
	}
}
