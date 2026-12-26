package mesh

import (
	"net"
	"testing"
	"time"
)

// TestScopedForwardReuse prevents overlapping address spaces from sharing a loopback listener.
func TestScopedForwardReuse(t *testing.T) {
	f := NewBridgeForwarder(nil)
	defer f.Close()
	const remote = "10.1.2.3:42001"
	a, err := f.ForwardForNetwork("first", remote)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.ForwardForNetwork("second", remote)
	if err != nil || a == b {
		t.Fatal("scope collapsed", err)
	}
	c, err := f.ForwardForNetwork("first", remote)
	if err != nil || a != c {
		t.Fatal("same scope not reused", err)
	}
	f.Reset()
	if f.OwnsAddr(a) || f.OwnsAddr(b) {
		t.Fatal("retained retired listeners")
	}
}

// TestForwarderRetiresUnusedTarget verifies an expired listener is removed from both indexes.
func TestForwarderRetiresUnusedTarget(t *testing.T) {
	f := NewBridgeForwarder(nil)
	defer f.Close()
	f.idleLimit = 20 * time.Millisecond
	addr, err := f.Forward("10.1.2.3:23456")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for f.OwnsAddr(addr) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if f.OwnsAddr(addr) {
		t.Fatal("unused forward remained registered")
	}
}

// TestForwarderResetClosesStreams confirms that an established stream stops with its owner.
func TestForwarderResetClosesStreams(t *testing.T) {
	srv, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	f := NewBridgeForwarder(nil)
	defer f.Close()
	addr, err := f.Forward(srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	local, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	_ = srv.(*net.TCPListener).SetDeadline(time.Now().Add(2 * time.Second))
	remote, err := srv.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	f.Reset()
	_ = local.SetReadDeadline(time.Now().Add(time.Second))
	var b [1]byte
	if _, err = local.Read(b[:]); err == nil {
		t.Fatal("accepted data after reset")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("stream outlived reset")
	}
}
