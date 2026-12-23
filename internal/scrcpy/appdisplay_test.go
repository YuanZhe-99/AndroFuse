package scrcpy

import (
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// TestGrantResult rejects partial, contradictory and unrelated Android approval messages.
func TestGrantResult(t *testing.T) {
	for input, want := range map[string]error{"log\r\nAFGRANT1|READY\r\n": nil, "AFGRANT1|READYx": ErrIsolation, "prefix AFGRANT1|READY": ErrIsolation, "AFGRANT1|READY\nAFGRANT1|DENIED": ErrIsolation, "AFGRANT1|REVOKED": ErrIsolation, "AFGRANT1|STALE": ErrGrantStale, "AFGRANT1|UNSUPPORTED": ErrGrantUnsupported, "AFGRANT1|LOCKED": ErrGrantLocked} {
		if got := grantResult(input, "AFGRANT1|READY"); got != want {
			t.Fatalf("%q: got %v, want %v", input, got, want)
		}
	}
}

// TestShortStream checks every waiter sees a premature end, even after a clean decoder flush.
func TestShortStream(t *testing.T) {
	s := &Session{doneCh: make(chan struct{}), lastErr: io.EOF, stats: SessionStats{FramesDecoded: 1}}
	close(s.doneCh)
	for range 2 {
		if _, err := s.WaitDecoded(2, time.Second); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("short stream returned %v", err)
		}
	}
	if _, err := s.WaitDecoded(1, time.Second); err != nil {
		t.Fatal(err)
	}
}

// TestWindowReceiptPolicy keeps the two backends distinct even if a transport sends stale data.
func TestWindowReceiptPolicy(t *testing.T) {
	const gen = "0123456789abcdef"
	const basic = "AFAPP2|" + gen + "|basic|44|0|interactive|stream|ok"
	for _, tc := range []struct {
		line  string
		allow bool
		want  error
	}{
		{basic, false, ErrIsolation}, {basic, true, nil}, {"AFAPP2|" + gen + "|locked", true, ErrGrantLocked},
		{"AFAPP2|" + gen + "|vdm|44|0|isolated|stream|ok", true, ErrIsolation},
		{"AFAPP2|" + gen + "|basic|44|0|isolated|stream|ok", true, ErrIsolation},
		{"AFAPP2|" + gen + "|basic|43|0|interactive|stream|ok", true, ErrIsolation},
		{"AFAPP2|0123456789abcdee|basic|44|0|interactive|stream|ok", true, ErrIsolation},
	} {
		client, server := net.Pipe()
		cfg := LaunchConfig{Generation: gen, AppReceipt: tc.line, DisplayID: 44, AllowInteractive: tc.allow, NewDisplay: "640x1120/220", StartAppPackage: "fixture.test"}
		s := &Session{cfg: cfg, ctrlConn: client, doneCh: make(chan struct{}), vdReadyCh: make(chan struct{})}
		got := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(server); got <- b }()
		err := s.launchApp()
		client.Close()
		data := <-got
		server.Close()
		if err != tc.want || (len(data) > 0) != (tc.want == nil) || (s.BasicGeneration() == gen) != (tc.want == nil) {
			t.Fatalf("bad disposition %q %v", tc.line, err)
		}
	}
}

// TestLaunchRequiresReceipt verifies no control bytes precede the authoritative child receipt.
func TestLaunchRequiresReceipt(t *testing.T) {
	for _, ok := range []bool{false, true} {
		client, server := net.Pipe()
		cfg := LaunchConfig{Generation: "0123456789abcdef", NewDisplay: "640x1120/220", StartAppPackage: "example.calculator", receipt: make(chan string, 1)}
		sess := &Session{cfg: cfg, ctrlConn: client, doneCh: make(chan struct{}), vdReadyCh: make(chan struct{})}
		result := make(chan error, 1)
		go func() { result <- sess.launchApp() }()
		if err := sess.InjectText("test"); err == nil {
			t.Fatal("accepted input before verification")
		}
		w := serverLogWriter{receipt: cfg.receipt}
		_, _ = w.Write([]byte("New display: 640x1120/220 (id=37)\nAFAPP2|0123456789abcdef|vdm|46|"))
		if ok {
			_, _ = w.Write([]byte("3|isolated|stream|ok\r\n"))
		} else {
			_, _ = w.Write([]byte("0|shared|stream|ok\r\n"))
		}
		_ = server.SetReadDeadline(time.Now().Add(2 * time.Second))
		want := EncodeStartApp(cfg.StartAppPackage)
		if ok {
			got := make([]byte, len(want))
			if _, err := io.ReadFull(server, got); err != nil || !bytes.Equal(got, want) || sess.VirtualDisplayID() != 46 {
				t.Fatal("invalid launch", err)
			}
		}
		if err := <-result; (err == nil) != ok {
			t.Fatalf("receipt accepted=%v, err=%v", ok, err)
		}
		if sess.SendControl(want) == nil || sess.SetDisplayPower(false) == nil {
			t.Fatal("permitted second launch or panel power")
		}
		client.Close()
		remaining, _ := io.ReadAll(server)
		server.Close()
		if len(remaining) > 0 {
			t.Fatal("unexpected input")
		}
	}
}
