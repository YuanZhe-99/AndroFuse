package mesh

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
)

const maxAdvertisedEndpoints = 12

var (
	fakeIPv4     = netip.MustParsePrefix("198.18.0.0/15")
	cgnatIPv4    = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleULA = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// IsFusionSentinelIP reports whether ip is one of EasyTier MyGo's internal Fusion TUN, gateway,
// or local DNS sentinel addresses (`100.100.100.1/2/53/100/101`, `127.0.0.153`, `169.254.53.53`,
// or `fd4d:7947:6f00::/48`).
func IsFusionSentinelIP(ip net.IP) bool {
	return netaddr.IsEasyTierSentinelIP(ip)
}

// IsDisallowedIP reports whether ip must never be advertised, cached, or dialed as a direct or
// overlay peer endpoint (loopback, unspecified, link-local, multicast, Fake-IP 198.18.0.0/15,
// EasyTier MyGo Fusion sentinels, or invalid/reserved proxy addresses).
func IsDisallowedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return true
	}
	if addr.Is4() && fakeIPv4.Contains(addr) {
		return true
	}
	if IsFusionSentinelIP(ip) {
		return true
	}
	return netaddr.IsInvalidProxyOrReservedIP(ip)
}

// IsBareOverlayZone reports whether host is empty or a bare DNS zone suffix rather than a
// connectable host FQDN (`et.net`, `ts.net`, 3-label `<tailnet>.ts.net`, `mygo.internal`, `local`).
func IsBareOverlayZone(host string) bool {
	if strings.TrimSpace(host) == "" {
		return true
	}
	return netaddr.IsBareOverlayZone(host)
}

// isLikelyBareMyGoNetZone reports whether host is a 3-label "<net>.mygo.internal" zone rather
// than a 4-label "<host>.<net>.mygo.internal" host FQDN (used when checking bridge network
// ScopedDomain fields from older hubs that returned bare network subzones).
func isLikelyBareMyGoNetZone(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if !strings.HasSuffix(h, ".mygo.internal") {
		return false
	}
	return len(strings.Split(h, ".")) < 4
}

// NormalizeDirectTarget parses user-entered IP addresses, hostnames (`.local`, `*.ts.net`,
// `*.et.net`, `*.mygo.internal`, DDNS), `host:port`, `[ipv6]:port`, or URLs (`http://`,
// `https://`, `tcp://`, `tls://`, `androfuse://`) into a clean host and optional port.
func NormalizeDirectTarget(raw string) (host string, port int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0, false
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "", 0, false
		}
		switch strings.ToLower(u.Scheme) {
		case "http", "https", "tcp", "tls", "androfuse":
		default:
			return "", 0, false
		}
		s = u.Host
	} else if idx := strings.IndexAny(s, "/?#"); idx >= 0 {
		// Reject bare paths unless there's an explicit host before '/', e.g. "host:port/path".
		head := strings.TrimSpace(s[:idx])
		if head == "" || strings.Contains(head, " ") {
			return "", 0, false
		}
		s = head
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", 0, false
	}
	// Bare IPv6 address without brackets (e.g. "fd7a::1").
	if addr, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return addr.Unmap().String(), 0, true
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", 0, false
		}
		h = strings.TrimSuffix(strings.Trim(strings.TrimSpace(h), "[]"), ".")
		if h == "" {
			return "", 0, false
		}
		return h, n, true
	}
	// Reject host:badport (a single colon that is not valid IPv6).
	if strings.Count(s, ":") == 1 {
		return "", 0, false
	}
	h := strings.TrimSuffix(strings.Trim(s, "[]"), ".")
	if h == "" {
		return "", 0, false
	}
	return h, 0, true
}

// LooksLikeDirectTarget reports whether raw looks like a direct IP, hostname, `host:port`,
// or URL rather than a phone's friendly display name.
func LooksLikeDirectTarget(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if strings.Contains(s, "://") {
		_, _, ok := NormalizeDirectTarget(s)
		return ok
	}
	if _, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return true
	}
	if _, _, err := net.SplitHostPort(s); err == nil {
		return true
	}
	return strings.Contains(s, ".") && !strings.ContainsAny(s, " \t\r\n")
}

// DetectLocalAddresses returns proxy-clean detected local addresses for this device (for read-
// only display chips in Network Settings and for building AdvertisedEndpoints), covering:
//   - private LAN IPv4 addresses (excluding Fake-IP TUNs, cellular CGNAT, Hyper-V/VM switches,
//     link-local, and Fusion sentinels),
//   - local mDNS (`.local`) hostnames,
//   - active Tailscale (`*.ts.net`) and EasyTier (`*.et.net` / `*.mygo.internal`) host FQDNs
//     and verified overlay IPv4s from EasyTier MyGo (`hubStatus`) and `MyGo-Network/netaddr`.
func DetectLocalAddresses(ctx context.Context, hubStatus *bridge.Status, extraAddrs ...string) []string {
	var lanIPs, mdnsHosts, tsHosts, etHosts, mygoHosts, overlayIPs []string

	addUnique := func(dst *[]string, v string) {
		v = strings.TrimSuffix(strings.TrimSpace(v), ".")
		if v == "" {
			return
		}
		for _, cur := range *dst {
			if strings.EqualFold(cur, v) {
				return
			}
		}
		*dst = append(*dst, v)
	}

	classifyHost := func(raw string, allowOverlayIP bool) {
		h := strings.TrimSuffix(strings.Trim(strings.TrimSpace(raw), "[]"), ".")
		if h == "" || strings.ContainsAny(h, " \t\r\n") {
			return
		}
		if ip := net.ParseIP(h); ip != nil {
			if IsDisallowedIP(ip) {
				return
			}
			addr, ok := netip.AddrFromSlice(ip)
			if !ok {
				return
			}
			addr = addr.Unmap()
			if !addr.Is4() {
				return
			}
			if cgnatIPv4.Contains(addr) {
				if allowOverlayIP {
					addUnique(&overlayIPs, addr.String())
				}
				return
			}
			if ip.IsPrivate() {
				addUnique(&lanIPs, addr.String())
			} else if allowOverlayIP {
				addUnique(&overlayIPs, addr.String())
			}
			return
		}
		if IsBareOverlayZone(h) {
			return
		}
		low := strings.ToLower(h)
		switch {
		case strings.HasSuffix(low, ".local"):
			addUnique(&mdnsHosts, h)
		case strings.HasSuffix(low, ".ts.net"):
			addUnique(&tsHosts, h)
		case strings.HasSuffix(low, ".et.net"):
			addUnique(&etHosts, h)
		case strings.HasSuffix(low, ".mygo.internal"):
			if !isLikelyBareMyGoNetZone(low) {
				addUnique(&mygoHosts, h)
			}
		}
	}

	for _, ep := range netaddr.DetectLocalEndpoints(ctx, "1", hubStatus) {
		host := ep.Addr
		if h, _, err := net.SplitHostPort(ep.Addr); err == nil {
			host = h
		}
		allowOverlay := ep.Kind == netaddr.KindTailscale || ep.Kind == netaddr.KindEasyTier
		classifyHost(host, allowOverlay)
	}

	if hubStatus != nil {
		for _, n := range hubStatus.Networks {
			if !n.Connected {
				continue
			}
			classifyHost(n.MagicDNSDomain, true)
			classifyHost(n.ScopedDomain, true)
			classifyHost(n.SelfIPv4, true)
			if ip6 := net.ParseIP(strings.TrimSpace(n.SelfIPv6)); ip6 != nil && ip6.To4() == nil && !IsDisallowedIP(ip6) {
				addUnique(&overlayIPs, ip6.String())
			}
		}
	}

	for _, extra := range extraAddrs {
		extra = strings.TrimSpace(extra)
		if extra == "" {
			continue
		}
		if h, _, err := net.SplitHostPort(extra); err == nil {
			extra = h
		}
		if IsSafeDirectLANIP(extra) {
			classifyHost(extra, false)
		} else if ip := net.ParseIP(extra); ip != nil && !IsDisallowedIP(ip) && ip.To4() != nil {
			// Caller-supplied built-in EasyTier virtual IPv4.
			addUnique(&overlayIPs, ip.String())
		} else if !IsBareOverlayZone(extra) {
			classifyHost(extra, true)
		}
	}

	out := make([]string, 0, len(lanIPs)+len(mdnsHosts)+len(tsHosts)+len(etHosts)+len(overlayIPs)+len(mygoHosts))
	out = append(out, lanIPs...)
	out = append(out, mdnsHosts...)
	out = append(out, tsHosts...)
	out = append(out, etHosts...)
	out = append(out, overlayIPs...)
	out = append(out, mygoHosts...)
	if len(out) > maxAdvertisedEndpoints {
		out = out[:maxAdvertisedEndpoints]
	}
	return out
}

// DetectAdvertisedEndpoints returns up to 12 proxy-clean `host:port` endpoints for authenticated
// peer exchange between a paired PC and Android Companion (`AdvertisedEndpoints`).
func DetectAdvertisedEndpoints(ctx context.Context, port int, hubStatus *bridge.Status, extraAddrs ...string) []string {
	if port < 1 || port > 65535 {
		return nil
	}
	addrs := DetectLocalAddresses(ctx, hubStatus, extraAddrs...)
	if len(addrs) == 0 {
		return nil
	}
	pStr := strconv.Itoa(port)
	out := make([]string, 0, len(addrs))
	for _, h := range addrs {
		out = append(out, net.JoinHostPort(h, pStr))
	}
	return out
}

// SanitizeCachedEndpoints removes stale or invalid cached `host:port` endpoints on load
// (loopback, Fake-IP 198.18.0.0/15, link-local 169.254.0.0/16, EasyTier MyGo Fusion sentinels,
// bare DNS zone suffixes, and malformed ports).
func SanitizeCachedEndpoints(raw []string) []string {
	return FilterPeerEndpoints(raw, nil)
}

// FilterPeerEndpoints validates peer-advertised `host:port` endpoints before storing or dialing,
// discarding invalid/reserved/Fake-IP/sentinel addresses, bare overlay zones, malformed ports,
// and any endpoint whose host matches one of this device's own local addresses (selfAddrs).
func FilterPeerEndpoints(raw []string, selfAddrs []string) []string {
	if len(raw) == 0 {
		return nil
	}
	selfSet := make(map[string]bool, len(selfAddrs))
	for _, s := range selfAddrs {
		h := strings.TrimSuffix(strings.Trim(strings.TrimSpace(s), "[]"), ".")
		if sh, _, err := net.SplitHostPort(h); err == nil {
			h = strings.TrimSuffix(strings.Trim(sh, "[]"), ".")
		}
		if h != "" {
			selfSet[strings.ToLower(h)] = true
		}
	}

	var out []string
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		h, p, ok := NormalizeDirectTarget(item)
		if !ok || p < 1 || p > 65535 {
			continue
		}
		low := strings.ToLower(h)
		if selfSet[low] {
			continue
		}
		if ip := net.ParseIP(h); ip != nil {
			if IsDisallowedIP(ip) {
				continue
			}
			h = ip.String()
		} else {
			if IsBareOverlayZone(h) || isLikelyBareMyGoNetZone(h) {
				continue
			}
			if !strings.Contains(h, ".") {
				continue
			}
		}
		canon := net.JoinHostPort(h, strconv.Itoa(p))
		key := strings.ToLower(canon)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, canon)
		if len(out) >= maxAdvertisedEndpoints {
			break
		}
	}
	return out
}

// IsOverlayEndpoint reports whether endpoint ("host:port" or "host") targets an overlay network
// (`*.ts.net`, `*.et.net`, `*.mygo.internal`, Tailscale CGNAT `100.64.0.0/10`, or Tailscale IPv6
// `fd7a:115c:a1e0::/48`) that should traverse EasyTier MyGo's userspace SOCKS5 forwarder when
// CallerRouted is false.
func IsOverlayEndpoint(endpoint string) bool {
	h := strings.TrimSpace(endpoint)
	if sh, _, err := net.SplitHostPort(h); err == nil {
		h = sh
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	if h == "" {
		return false
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		addr = addr.Unmap()
		if addr.Is4() {
			return cgnatIPv4.Contains(addr) && !IsFusionSentinelIP(net.IP(addr.AsSlice()))
		}
		return tailscaleULA.Contains(addr) && !IsFusionSentinelIP(net.IP(addr.AsSlice()))
	}
	low := strings.ToLower(h)
	return strings.HasSuffix(low, ".ts.net") ||
		strings.HasSuffix(low, ".et.net") ||
		strings.HasSuffix(low, ".mygo.internal")
}

// EndpointHost returns the normalized host portion of a `host:port` or `host` endpoint string.
func EndpointHost(endpoint string) string {
	h := strings.TrimSpace(endpoint)
	if sh, _, err := net.SplitHostPort(h); err == nil {
		h = sh
	}
	return strings.TrimSuffix(strings.Trim(h, "[]"), ".")
}

// EqualEndpointLists reports whether two endpoint slices have the same elements in order.
func EqualEndpointLists(a, b []string) bool {
	return slices.Equal(a, b)
}
