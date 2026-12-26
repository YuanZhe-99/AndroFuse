package companion

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"
)

// forwardUsers counts live loopback dials, including TLS handshakes and hijacked streams.
// A negative count reserves an idle listener during an embedded network restart.
var forwardUsers = struct {
	sync.Mutex
	counts map[string]int
}{counts: make(map[string]int)}

// ReserveIdleForwards excludes new Companion dials until release, or returns nil if any
// requested listener is busy. The caller must release once after publishing or restoring.
func ReserveIdleForwards(addrs []string) func() {
	forwardUsers.Lock()
	defer forwardUsers.Unlock()
	for _, addr := range addrs {
		if forwardUsers.counts[addr] != 0 {
			return nil
		}
	}
	for _, addr := range addrs {
		forwardUsers.counts[addr] = -1
	}
	return func() {
		forwardUsers.Lock()
		defer forwardUsers.Unlock()
		for _, addr := range addrs {
			delete(forwardUsers.counts, addr)
		}
	}
}

// forwardConn keeps the lease on the underlying socket across protocol upgrades.
type forwardConn struct {
	net.Conn
	addr string
	once sync.Once
}

// Close releases exactly one dial, including failed TCP and TLS handshakes.
func (c *forwardConn) Close() (err error) {
	c.once.Do(func() {
		if c.Conn != nil {
			err = c.Conn.Close()
		}
		forwardUsers.Lock()
		defer forwardUsers.Unlock()
		forwardUsers.counts[c.addr]--
		if forwardUsers.counts[c.addr] == 0 {
			delete(forwardUsers.counts, c.addr)
		}
	})
	return err
}

// dialCompanionTLS tracks loopback usage before TCP connect so a restart cannot race a dial.
func dialCompanionTLS(ctx context.Context, d *tls.Dialer, addr string) (net.Conn, error) {
	host, _, _ := net.SplitHostPort(addr)
	if host != "127.0.0.1" {
		return d.DialContext(ctx, "tcp", addr)
	}
	forwardUsers.Lock()
	if forwardUsers.counts[addr] < 0 {
		forwardUsers.Unlock()
		return nil, errors.New("companion forward restarting")
	}
	forwardUsers.counts[addr]++
	forwardUsers.Unlock()
	c := &forwardConn{addr: addr}
	var err error
	c.Conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	conn := tls.Client(c, d.Config)
	if err = conn.HandshakeContext(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return conn, nil
}
