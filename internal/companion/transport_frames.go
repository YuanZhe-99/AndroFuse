package companion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/netaddr"
)

// JoinMesh asks the phone to join the desktop's EasyTier network (sent only when the user chose
// to during pairing, `INV-07`).
func (c *Client) JoinMesh(ctx context.Context, req MeshJoinRequest) (MeshJoinResponse, error) {
	var res MeshJoinResponse
	err := c.call(ctx, "mesh.join", req, &res)
	return res, err
}

// PushMediaFrame delivers a PC mic PCM or webcam JPEG frame to Android Companion (`INV-09`).
func (c *Client) PushMediaFrame(ctx context.Context, req MediaFrameRequest) (MediaFrameResponse, error) {
	var res MediaFrameResponse
	err := c.call(ctx, "av.push", req, &res)
	return res, err
}

func (c *Client) call(ctx context.Context, typ string, payload any, dst any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(8 * time.Second))
	}
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()

	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	id := fmt.Sprintf("r%d", c.reqID.Add(1))
	if err := c.enc.Encode(Envelope{ID: id, Type: typ, Payload: b}); err != nil {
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
	if resp.ID != id {
		return errors.New("unexpected companion response id")
	}
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	if (typ == "auth" && resp.Type != "auth.res") || (typ == "pair.request" && resp.Type != "pair.res") || (typ == "tunnel.open" && resp.Type != "tunnel.res") {
		return errors.New("unexpected companion acknowledgement")
	}
	if dst != nil && len(resp.Payload) > 0 {
		if err := json.Unmarshal(resp.Payload, dst); err != nil {
			return err
		}
	}
	return nil
}

// isLocal reports whether a peer reached the server over the local socket or loopback, which is
// how `adb forward` delivers it.
func isLocal(a net.Addr) bool {
	if a == nil {
		return false
	}
	if a.Network() == "unix" {
		return true
	}
	ap, err := netip.ParseAddrPort(a.String())
	return err == nil && ap.Addr().Unmap().IsLoopback()
}

var fusionULA = netip.MustParsePrefix("fd4d:7947:6f00::/48")

// isPrivateLAN reports whether a is an RFC 1918 or non-Fusion IPv6 ULA private LAN peer,
// explicitly rejecting proxy Fake-IPs (198.18.0.0/15), cellular CGNAT (100.64.0.0/10), EasyTier
// MyGo Fusion sentinels (100.100.100.x, fd4d:7947:6f00::/48), loopback, link-local, and WAN (`INV-07`).
func isPrivateLAN(a net.Addr) bool {
	if a == nil || a.Network() == "unix" {
		return false
	}
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return false
	}
	addr := ap.Addr().Unmap()
	if addr.Is6() && fusionULA.Contains(addr) {
		return false
	}
	ip := net.IP(addr.AsSlice())
	if ip == nil || ip.IsLoopback() || !ip.IsPrivate() {
		return false
	}
	return !netaddr.IsInvalidProxyOrReservedIP(ip) && !netaddr.IsCGNATIP(ip)
}

func (s *Server) advertisedEndpoints() []string {
	if s.handler.AdvertisedEndpoints == nil {
		return nil
	}
	return slices.Clone(s.handler.AdvertisedEndpoints())
}

// tcpPort returns the port of the server's TCP listener, or 0 without one.
func (s *Server) tcpPort() int {
	if ap, err := netip.ParseAddrPort(s.Addr()); err == nil {
		return int(ap.Port())
	}
	return 0
}
