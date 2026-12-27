package companion

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"time"
)

// TunnelRequest asks the Companion to join this connection to its own Wireless debugging port.
type TunnelRequest struct {
	Port int `json:"port"`
}

// serveTunnel answers "tunnel.open": after a successful reply the connection stops carrying
// NDJSON and becomes a byte pipe to the phone's Wireless debugging port, until either side closes.
// Notes: needs the cross-network port helper permission; the handler only accepts the port that
// answers as Wireless debugging (`INV-07`). The desktop sends nothing until it reads the reply, so
// no tunnel bytes sit in the line scanner.
func (s *Server) serveTunnel(conn net.Conn, enc *json.Encoder, env Envelope) {
	var req TunnelRequest
	_ = json.Unmarshal(env.Payload, &req)
	if !s.permissions().ADBBeacon || s.handler.OnTunnel == nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "tunnel.res", Error: "cross-network port helper permission disabled"})
		return
	}
	target, err := s.handler.OnTunnel(req.Port)
	if err != nil {
		_ = enc.Encode(Envelope{ID: env.ID, Type: "tunnel.res", Error: err.Error()})
		return
	}
	defer target.Close()
	if err := enc.Encode(Envelope{ID: env.ID, Type: "tunnel.res"}); err != nil {
		return
	}
	pipe(conn, target)
}

func unwrapTCPConn(c net.Conn) *net.TCPConn {
	for c != nil {
		switch x := c.(type) {
		case *net.TCPConn:
			return x
		case *tls.Conn:
			c = x.NetConn()
		case *bufferedConn:
			c = x.Conn
		case *forwardConn:
			c = x.Conn
		default:
			return nil
		}
	}
	return nil
}

// tuneTunnelConn allows a parked ADB connection to stay quiet between real commands.
func tuneTunnelConn(c net.Conn) {
	if tcp := unwrapTCPConn(c); tcp != nil {
		_ = tcp.SetNoDelay(true)
		_ = tcp.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 5 * time.Minute, Interval: 30 * time.Second, Count: 3})
	}
}

// tuneStreamConn disables Nagle's algorithm and enables fast TCP keepalive on TCP/TLS stream
// sockets so small packets flow immediately and half-open cellular/Wi-Fi switches fail fast.
func tuneStreamConn(c net.Conn) {
	if tcp := unwrapTCPConn(c); tcp != nil {
		_ = tcp.SetNoDelay(true)
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(3 * time.Second)
	}
}

// tuneVideoConn applies low-latency stream socket options and caps kernel send buffering on video
// streams so slow 5G or relay paths exert backpressure instead of queuing seconds of frames.
func tuneVideoConn(c net.Conn) {
	tuneStreamConn(c)
	if tcp := unwrapTCPConn(c); tcp != nil {
		_ = tcp.SetWriteBuffer(64 * 1024)
	}
}

// pipe copies both ways between a and b until one side ends, then closes both.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		buf := make([]byte, 32*1024)
		_, _ = io.CopyBuffer(a, b, buf)
		done <- struct{}{}
	}()
	go func() {
		buf := make([]byte, 32*1024)
		_, _ = io.CopyBuffer(b, a, buf)
		done <- struct{}{}
	}()
	<-done
	_ = a.Close()
	_ = b.Close()
	<-done
}

// DialTunnel opens a new authenticated connection to the Companion at addr and turns it into a
// byte pipe to the phone's Wireless debugging port (see serveTunnel).
// Returns: the connection, which the caller closes.
func DialTunnel(ctx context.Context, addr, token, fingerprint string, port int) (net.Conn, error) {
	c, err := Dial(ctx, addr, token, fingerprint)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	tuneTunnelConn(c.conn)
	err = c.call(ctx, "tunnel.open", TunnelRequest{Port: port}, nil)
	if !stop() || ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return c.hijackConn(), nil
}

// ServeTunnels opens the first authenticated remote tunnel before publishing its loopback
// address. The first local client takes that tunnel, including any buffered banner bytes.
// Returns: the loopback address; the listener and its tunnels stop when ctx ends.
func ServeTunnels(ctx context.Context, addr, token, fingerprint string, port int) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	dial := func() (net.Conn, error) {
		dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return DialTunnel(dctx, addr, token, fingerprint, port)
	}
	first, err := dial()
	if err != nil {
		_ = ln.Close()
		return "", err
	}
	if ctx.Err() != nil {
		_ = first.Close()
		_ = ln.Close()
		return "", ctx.Err()
	}
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	go func() {
		defer stop()
		defer ln.Close()
		for {
			local, err := ln.Accept()
			if err != nil {
				if first != nil {
					_ = first.Close()
				}
				return
			}
			go func(remote net.Conn) {
				stopLocal := context.AfterFunc(ctx, func() { _ = local.Close() })
				defer stopLocal()
				if remote == nil {
					var err error
					remote, err = dial()
					if err != nil {
						_ = local.Close()
						return
					}
				}
				stopRemote := context.AfterFunc(ctx, func() { _ = remote.Close() })
				defer stopRemote()
				pipe(local, remote)
			}(first)
			first = nil
		}
	}()
	return ln.Addr().String(), nil
}
