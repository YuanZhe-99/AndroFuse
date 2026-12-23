package companion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// TestRevokedDuringRead drops data when the phone permission changes inside a provider call.
func TestRevokedDuringRead(t *testing.T) {
	var allowed bool
	s := Server{handler: Handler{
		GetPermissions: func() Permissions {
			return Permissions{FileTransfer: allowed, Notifications: allowed, Clipboard: allowed}
		},
		ListFiles:         func() ([]InboxEntry, error) { allowed = false; return []InboxEntry{{Name: "fixture.txt"}}, nil },
		ReadFile:          func(string) ([]byte, error) { allowed = false; return []byte("fixture"), nil },
		ListNotifications: func() ([]NotificationEvent, error) { allowed = false; return []NotificationEvent{{ID: "fixture"}}, nil },
		ReadClipboard:     func() (string, error) { allowed = false; return "fixture", nil },
	}}
	for _, action := range []string{"file.list", "file.read", "notification.list", "clipboard.get"} {
		allowed = true
		resp := s.dispatch(Envelope{Type: action, Payload: json.RawMessage(`{"name":"fixture.txt"}`)})
		if allowed || resp.Error == "" || len(resp.Payload) != 0 {
			t.Fatalf("%s returned revoked data", action)
		}
	}
}

// TestSharingOverTLS exercises permission changes on a previously authenticated connection.
func TestSharingOverTLS(t *testing.T) {
	var enabled atomic.Bool
	data := []byte("fixture inbox text")
	server, err := NewServer("fixture-shared", "test", "17", 37, Handler{
		GetPermissions: func() Permissions {
			v := enabled.Load()
			return Permissions{FileTransfer: v, Notifications: v, Clipboard: v}
		},
		ListFiles: func() ([]InboxEntry, error) { return []InboxEntry{{Name: "draft.txt", Size: int64(len(data))}}, nil },
		ListFolder: func(handle string) ([]InboxEntry, error) {
			if handle != "" {
				return nil, errors.New("expired handle")
			}
			return []InboxEntry{{Name: "report.txt", Handle: "fixture-item"}}, nil
		},
		ReadDocument: func(handle string) ([]byte, error) {
			if handle != "fixture-item" {
				return nil, errors.New("missing selection")
			}
			return []byte("report"), nil
		},
		ReadFile: func(name string) ([]byte, error) {
			if name != "draft.txt" {
				t.Error("unexpected name")
			}
			return data, nil
		},
		ListNotifications: func() ([]NotificationEvent, error) {
			return []NotificationEvent{{ID: "fixture-notice", Title: "fixture", CanReply: true}}, nil
		},
		ReadClipboard: func() (string, error) { return "fixture", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go server.Serve(ctx)
	defer server.Close()
	c, err := Dial(ctx, server.Addr(), "fixture-shared", server.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, allowed := range []bool{false, true, false} {
		enabled.Store(allowed)
		files, e1 := c.Inbox(ctx)
		content, e2 := c.ReadInbox(ctx, "draft.txt")
		notices, e3 := c.Notifications(ctx)
		clip, e4 := c.PhoneClipboard(ctx)
		folder, e5 := c.SharedFolder(ctx, "")
		report, e6 := c.Download(ctx, InboxEntry{Name: "report.txt", Handle: "fixture-item"})
		for _, e := range []error{e1, e2, e3, e4, e5, e6} {
			if (e == nil) != allowed {
				t.Fatalf("allowed %v err %v", allowed, e)
			}
		}
		if allowed && (len(folder) != 1 || string(report) != "report") {
			t.Fatal("folder did not round-trip")
		}
		if _, err := c.Download(ctx, InboxEntry{Name: "report.txt", Handle: "fixture-unknown"}); err == nil {
			t.Fatal("accepted unknown folder handle")
		}
		if allowed && (len(files) != 1 || !bytes.Equal(content, data) || len(notices) != 1 || clip != "fixture") {
			t.Fatal("incomplete shared data")
		}
		if _, err = c.ReadInbox(ctx, "../draft.txt"); err == nil {
			t.Fatal("accepted traversal")
		}
		if err = c.ReplyNotification(ctx, "fixture-notice", "sample"); err == nil {
			t.Fatal("acknowledged an unwired reply")
		}
	}
}

// TestStopStreams releases attached and pending streams on phone-side revocation.
func TestStopStreams(t *testing.T) {
	video, reader := net.Pipe()
	defer reader.Close()
	ctrl, writer := net.Pipe()
	defer writer.Close()
	s := &Server{activeStreams: map[string]DaemonStream{"fixture": {Video: video, Ctrl: ctrl}}, pendingCtrl: map[string]pendingCtrlEntry{"fixture": {conn: ctrl}}}
	s.StopStreams()
	s.StopStreams()
	if len(s.pendingCtrl) != 0 || len(s.activeStreams) != 0 {
		t.Fatal("retained revoked stream")
	}
	if _, err := reader.Read(make([]byte, 1)); err == nil {
		t.Fatal("video still open")
	}
	if _, err := writer.Write([]byte{1}); err == nil {
		t.Fatal("control still open")
	}
}

// TestForgetStopsOnlyOwner exercises the paired-computer revocation path with two independent clients.
func TestForgetStopsOnlyOwner(t *testing.T) {
	srv, err := NewServer("fixture-first", "fixture", "17", 37, Handler{CheckToken: func(a AuthRequest) bool { return a.Token == "fixture-first" || a.Token == "fixture-second" }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ctx)
	defer srv.Close()
	first, err := Dial(ctx, srv.Addr(), "fixture-first", srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Dial(ctx, srv.Addr(), "fixture-second", srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	srv.DisconnectComputer(tokenOwnerHash("fixture-first"))
	if _, err = first.GetStatus(ctx); err == nil {
		t.Fatal("revoked session survived")
	}
	if _, err = second.GetStatus(ctx); err != nil {
		t.Fatal("other computer lost access", err)
	}
}

// TestResumeUpload reopens a TLS connection and verifies the phone's confirmed prefix and exact final bytes.
func TestResumeUpload(t *testing.T) {
	data := bytes.Repeat([]byte("fixture-transfer"), 50000)
	var enabled atomic.Bool
	enabled.Store(true)
	var commits atomic.Int32
	srv, err := NewServer("fixture-resume", "fixture", "17", 37, Handler{GetPermissions: func() Permissions { return Permissions{FileTransfer: enabled.Load()} }, OnFilePush: func(name string, body []byte, digest string) (FilePushResponse, error) {
		if name != "test.txt" || !bytes.Equal(body, data) {
			t.Error("wrong bytes")
		}
		commits.Add(1)
		return FilePushResponse{BytesWritten: int64(len(body)), SHA256: digest}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ctx)
	defer srv.Close()
	dial := func() *Client {
		c, err := Dial(ctx, srv.Addr(), "fixture-resume", srv.Fingerprint())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := dial()
	done, err := c.Upload(ctx, "test.txt", data, func(n int) (bool, bool) { return n >= sliceBytes, false })
	c.Close()
	if err != nil || done || commits.Load() != 0 {
		t.Fatal("committed partial", err)
	}
	c = dial()
	defer c.Close()
	first := -1
	done, err = c.Upload(ctx, "test.txt", data, func(n int) (bool, bool) {
		if first < 0 {
			first = n
		}
		return false, false
	})
	if err != nil || !done || first != sliceBytes || commits.Load() != 1 {
		t.Fatal("resume", first, done, err)
	}
	done, err = c.Upload(ctx, "test.txt", data, func(n int) (bool, bool) { return false, n >= sliceBytes })
	if err != nil || done {
		t.Fatal("cancel", err)
	}
	_, err = c.Upload(ctx, "test.txt", data, func(n int) (bool, bool) {
		if n != 0 {
			t.Error("canceled data survived")
		}
		enabled.Store(false)
		return false, false
	})
	srv.DiscardUploads()
	if err == nil || commits.Load() != 1 {
		t.Fatal("revocation not enforced")
	}
}
