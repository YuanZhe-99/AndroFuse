package companion

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestOpenDaemonStreamPreservesCoalescedHandshakeBytes verifies that when the server immediately
// pipes scrcpy video handshake bytes (dummy byte + 64B device name + 4B codec ID) and raw audio
// codec header right after daemon.open.res / daemon.ctrl.res, Client's bufio.Reader-backed
// hijackConn preserves every byte without loss or shift.
func TestOpenDaemonStreamPreservesCoalescedHandshakeBytes(t *testing.T) {
	tok, err := GeneratePairingToken()
	if err != nil {
		t.Fatal(err)
	}

	const wantName = "Galaxy Z Fold8"
	const wantVideoCodec uint32 = 0x68323634 // h264
	const wantAudioCodec uint32 = 0x00726177 // raw PCM
	wantCtrlPing := []byte("CTRL-OK-PING")

	// Prepare exact scrcpy video handshake (1 dummy + 64 name + 4 codec = 69 bytes).
	var videoHS [69]byte
	videoHS[0] = 0x00
	copy(videoHS[1:65], wantName)
	binary.BigEndian.PutUint32(videoHS[65:69], wantVideoCodec)

	var audioHS [4]byte
	binary.BigEndian.PutUint32(audioHS[:], wantAudioCodec)

	// Closing the client does not wait for the server to retire the old
	// video stream. Give each open its own ID, as the daemon does.
	var session atomic.Uint64
	srv, err := NewServer(tok, wantName, "16", 36, Handler{
		GetPermissions: func() Permissions { return Permissions{ScreenShare: true} },
		OnDaemonStream: func(req DaemonStreamRequest) (DaemonStream, error) {
			vSrv, vApp := net.Pipe()
			cSrv, cApp := net.Pipe()
			aSrv, aApp := net.Pipe()
			// Push handshake bytes concurrently as scrcpy-server does right after socket accept
			// so they coalesce immediately behind daemon.open.res / daemon.ctrl.res.
			go func() {
				_, _ = vApp.Write(videoHS[:])
				_, _ = vApp.Write([]byte("FRAME1"))
			}()
			go func() {
				_, _ = aApp.Write(audioHS[:])
				_, _ = aApp.Write([]byte("PCM!"))
			}()
			go func() {
				buf := make([]byte, len(wantCtrlPing))
				if _, err := io.ReadFull(cApp, buf); err == nil {
					_, _ = cApp.Write(buf)
				}
			}()
			return DaemonStream{
				SessionID: "sess-coalesce-" + strconv.FormatUint(session.Add(1), 10),
				Video:     vSrv,
				Ctrl:      cSrv,
				Audio:     aSrv,
				DisplayID: 7,
				DexToken:  "dex-tok-1",
				Close: func() {
					_ = vApp.Close()
					_ = cApp.Close()
					_ = aApp.Close()
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	defer srv.Close()

	// Repeat several iterations to catch timing-dependent TLS/TCP coalescing.
	for i := range 5 {
		ds, err := DialDaemonStream(ctx, srv.Addr(), tok, srv.Fingerprint(), DaemonStreamRequest{
			NewDisplay: "dex:1920x1080/160",
			Control:    true,
			Audio:      true,
		})
		if err != nil {
			t.Fatalf("iter %d: DialDaemonStream failed: %v", i, err)
		}
		if ds.Video == nil || ds.Ctrl == nil || ds.Audio == nil {
			t.Fatalf("iter %d: missing streams video=%v ctrl=%v audio=%v", i, ds.Video != nil, ds.Ctrl != nil, ds.Audio != nil)
		}

		gotVideo := make([]byte, len(videoHS)+6)
		if _, err := io.ReadFull(ds.Video, gotVideo); err != nil {
			t.Fatalf("iter %d: read video handshake: %v", i, err)
		}
		if !bytes.Equal(gotVideo[:len(videoHS)], videoHS[:]) || string(gotVideo[len(videoHS):]) != "FRAME1" {
			t.Fatalf("iter %d: video handshake corrupted: got %x want %x", i, gotVideo[:len(videoHS)], videoHS[:])
		}

		gotAudio := make([]byte, len(audioHS)+4)
		if _, err := io.ReadFull(ds.Audio, gotAudio); err != nil {
			t.Fatalf("iter %d: read audio handshake: %v", i, err)
		}
		if !bytes.Equal(gotAudio[:len(audioHS)], audioHS[:]) || string(gotAudio[len(audioHS):]) != "PCM!" {
			t.Fatalf("iter %d: audio handshake corrupted: got %x want %x", i, gotAudio[:len(audioHS)], audioHS[:])
		}

		if _, err := ds.Ctrl.Write(wantCtrlPing); err != nil {
			t.Fatalf("iter %d: write ctrl: %v", i, err)
		}
		gotCtrl := make([]byte, len(wantCtrlPing))
		if _, err := io.ReadFull(ds.Ctrl, gotCtrl); err != nil {
			t.Fatalf("iter %d: read ctrl: %v", i, err)
		}
		if !bytes.Equal(gotCtrl, wantCtrlPing) {
			t.Fatalf("iter %d: ctrl mismatch got %q want %q", i, gotCtrl, wantCtrlPing)
		}

		_ = ds.Video.Close()
		_ = ds.Ctrl.Close()
		_ = ds.Audio.Close()
	}
}

// TestOpenDaemonStreamSurvivesSingleWaiterBridgeAndFlakyCtrl simulates an EasyTier MyGo userspace
// forwarder where the first auxiliary connection is rejected/dropped during a slow DeX startup,
// verifying OpenDaemonStream retries control and sequentially attaches audio cleanly.
func TestOpenDaemonStreamSurvivesSingleWaiterBridgeAndFlakyCtrl(t *testing.T) {
	tok, err := GeneratePairingToken()
	if err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(tok, "Galaxy Z Fold8", "16", 36, Handler{
		GetPermissions: func() Permissions { return Permissions{ScreenShare: true} },
		OnDaemonStream: func(req DaemonStreamRequest) (DaemonStream, error) {
			// Simulate Samsung Native DeX loopback startup latency (>150ms backoff + 45ms idle drop)
			// so both the initial unbind drop and the mid-wait idle drop are exercised.
			time.Sleep(260 * time.Millisecond)
			vSrv, vApp := net.Pipe()
			cSrv, cApp := net.Pipe()
			aSrv, aApp := net.Pipe()
			go func() { _, _ = vApp.Write([]byte("VIDEO-OK")) }()
			go func() { _, _ = cApp.Write([]byte("CTRL-OK")) }()
			go func() { _, _ = aApp.Write([]byte("AUD-OK")) }()
			return DaemonStream{
				SessionID: "sess-retry",
				Video:     vSrv,
				Ctrl:      cSrv,
				Audio:     aSrv,
				DisplayID: 3,
				DexToken:  "dex-retry",
				Close: func() {
					_ = vApp.Close()
					_ = cApp.Close()
					_ = aApp.Close()
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	defer srv.Close()

	// Proxy simulating EasyTier MyGo Android userspace single-waiter gap:
	// - Conn #1 (status + daemon.open video): passes through normally.
	// - Conn #2 (first pre-dialed ctrl): immediately closed (simulating unbind gap).
	// - Conn #3 (retried pre-dialed ctrl): allowed to auth, then severed mid-wait (simulating idle drop during DeX startup).
	// - Conn #4+ (fresh ctrl redial & sequential audio attach): passes through cleanly.
	proxyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxyLn.Close()

	var connNum atomic.Int32
	var wg sync.WaitGroup
	go func() {
		for {
			lc, err := proxyLn.Accept()
			if err != nil {
				return
			}
			n := connNum.Add(1)
			wg.Add(1)
			go func(c net.Conn, idx int32) {
				defer wg.Done()
				if idx == 2 {
					_ = c.Close()
					return
				}
				rc, err := net.DialTimeout("tcp", srv.Addr(), 5*time.Second)
				if err != nil {
					_ = c.Close()
					return
				}
				if idx == 3 {
					// Let TLS + auth succeed, then drop while daemon.open is still starting.
					time.AfterFunc(45*time.Millisecond, func() {
						_ = c.Close()
						_ = rc.Close()
					})
				}
				pipe(c, rc)
			}(lc, n)
		}
	}()

	// Connection #1: status check reused by OpenDaemonStream (exact reachDaemon -> openDaemon path).
	c, err := Dial(ctx, proxyLn.Addr().String(), tok, srv.Fingerprint())
	if err != nil {
		t.Fatalf("initial Dial failed: %v", err)
	}
	ds, err := OpenDaemonStream(ctx, c, proxyLn.Addr().String(), tok, srv.Fingerprint(), DaemonStreamRequest{
		NewDisplay: "dex:1920x1080/160",
		Control:    true,
		Audio:      true,
	})
	if err != nil {
		t.Fatalf("OpenDaemonStream failed across flaky proxy: %v", err)
	}
	defer ds.Video.Close()
	if ds.Ctrl == nil || ds.Audio == nil {
		t.Fatalf("expected Video+Ctrl+Audio, got ctrl=%v audio=%v", ds.Ctrl != nil, ds.Audio != nil)
	}
	defer ds.Ctrl.Close()
	defer ds.Audio.Close()

	readWant := func(name string, r io.Reader, want string) {
		t.Helper()
		buf := make([]byte, len(want))
		if _, err := io.ReadFull(r, buf); err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(buf) != want {
			t.Fatalf("%s = %q, want %q", name, string(buf), want)
		}
	}
	readWant("video", ds.Video, "VIDEO-OK")
	readWant("ctrl", ds.Ctrl, "CTRL-OK")
	readWant("audio", ds.Audio, "AUD-OK")
	if got := connNum.Load(); got < 5 {
		t.Fatalf("expected retries to exercise proxy drops (got %d total dials)", got)
	}
}

// TestDialTunnelPreservesPipelinedBytes verifies DialTunnel does not lose initial bytes written by
// the tunneled target immediately after tunnel.res.
func TestDialTunnelPreservesPipelinedBytes(t *testing.T) {
	tok, err := GeneratePairingToken()
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(tok, "Fold", "16", 36, Handler{
		GetPermissions: func() Permissions { return Permissions{ADBBeacon: true} },
		OnTunnel: func(port int) (net.Conn, error) {
			if port != 37111 {
				return nil, errors.New("wrong port")
			}
			a, b := net.Pipe()
			go func() {
				_, _ = b.Write([]byte("CNXN-TUNNEL-BANNER"))
				_ = b.Close()
			}()
			return a, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	defer srv.Close()

	conn, err := DialTunnel(ctx, srv.Addr(), tok, srv.Fingerprint(), 37111)
	if err != nil {
		t.Fatalf("DialTunnel failed: %v", err)
	}
	defer conn.Close()
	got, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read tunnel: %v", err)
	}
	if string(got) != "CNXN-TUNNEL-BANNER" {
		t.Fatalf("tunnel bytes = %q, want CNXN-TUNNEL-BANNER", string(got))
	}
}
