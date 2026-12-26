package gui

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

var errMeshNeedsCompanion = errors.New("mesh needs companion")

// connectFailure formats a connection error into plain interface wording (`INV-08`).
func (a *App) connectFailure(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errMeshNeedsCompanion) {
		return L.ConnectMeshNeedsCompanion()
	}
	return a.failed(L.FailConnect(), err)
}

// connectPhase is where Home's "Connect a phone" stands.
type connectPhase int

const (
	connectIdle     connectPhase = iota
	connectLooking               // finding the phone's port (progress)
	connectNeedPair              // Wireless debugging answers but this computer is not paired yet
	connectNoAnswer              // nothing answered; the user may type the port shown on the phone
)

// Open-as kinds of Home's "Connect a phone" and the + picker.
const (
	openAsDeX = iota
	openAsScreen
	openAsApp
	openAsCamera
)

// connectFlow is the state of Home's "Connect a phone" card.
type connectFlow struct {
	Input      string // what the user typed: an IP address, a domain or a phone's name
	OpenAs     int
	Phase      connectPhase
	Progress   float64
	Host       string
	Port       int // the Wireless debugging port found, 0 when none
	PairCode   string
	PairPort   string
	ManualPort string
	Notice     string
	cancel     context.CancelFunc
	ctx        context.Context
	target     string
	wizard     bool
	activation bool
	card       string
}

// beginConnect publishes the worker's unique context before it can report progress.
func (a *App) beginConnect(timeout time.Duration, host string, port int) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	a.update(func() {
		f := &a.connect
		a.stopConnectLocked()
		f.ctx, f.cancel, f.target, f.wizard = ctx, cancel, f.Input, a.addWizard.Open
		f.activation = a.activate.Open
		f.Phase, f.Progress, f.Host, f.Port, f.Notice = connectLooking, 0, host, port, ""
		a.pendingOpen = nil
	})
	return ctx, cancel
}

// stopConnectLocked releases only work owned by the current attempt.
func (a *App) stopConnectLocked() {
	f := &a.connect
	if f.cancel != nil {
		f.cancel()
	}
	if f.card != "" {
		delete(a.cardWork, f.card)
	}
	f.ctx, f.cancel, f.card = nil, nil, ""
}

// cancelWizardConnectLocked invalidates the advanced form when its wizard closes.
func (a *App) cancelWizardConnectLocked() {
	if a.connect.wizard {
		a.resetConnectLocked()
	}
}

// resetConnectLocked retains only editable input and the selected launch mode.
func (a *App) resetConnectLocked() {
	a.stopConnectLocked()
	a.connect = connectFlow{Input: a.connect.Input, OpenAs: a.connect.OpenAs}
}

// ownsConnectLocked checks the request identity and target in the same critical section as publication.
func (a *App) ownsConnectLocked(ctx context.Context) bool {
	f := &a.connect
	return f.ctx == ctx && ctx.Err() == nil && f.Input == f.target && (!f.wizard || a.addWizard.Open) && (!f.activation || a.activate.Open)
}

// connectProgress isolates wizard and activation probes from the advanced form.
func (a *App) connectProgress(ctx context.Context, change func()) {
	a.mu.Lock()
	current := a.ownsConnectLocked(ctx)
	if current {
		change()
	}
	a.mu.Unlock()
	if current {
		a.refreshViews()
	}
}

// finishConnect commits a single result and schedules a scan only for an accepted success.
func (a *App) finishConnect(ctx context.Context, serial string, needPair bool, err error) {
	scan := false
	a.update(func() {
		if a.connect.ctx != ctx {
			return
		}
		if !a.ownsConnectLocked(ctx) {
			a.resetConnectLocked()
			return
		}
		a.stopConnectLocked()
		switch {
		case serial != "":
			a.queueConnectedLocked(serial, a.connect.OpenAs)
			scan = true
		case needPair:
			a.connect.Phase = connectNeedPair
			if err != nil {
				a.connect.Notice = a.failed(L.FailPair(), err)
			}
		default:
			a.connect.Phase, a.connect.Notice = connectNoAnswer, a.connectFailure(err)
		}
	})
	if scan {
		a.RefreshDevices()
	}
}

// runConnect delivers probing results through the same gate for every port source.
func (a *App) runConnect(ctx context.Context, host string, port int) {
	if ctx.Err() != nil {
		a.finishConnect(ctx, "", false, ctx.Err())
		return
	}
	serial, needPair, err := a.findAndConnect(ctx, host, port)
	if needPair {
		err = nil
	}
	a.finishConnect(ctx, serial, needPair, err)
}

// splitAddress splits what the user typed (IP, hostname, host:port, [ipv6]:port, or URL such as
// http://, https://, tcp://, tls://, androfuse://) into a host and an optional port.
// Returns: port 0 when none was typed; ok false when there is no usable host.
func splitAddress(s string) (host string, port int, ok bool) {
	return mesh.NormalizeDirectTarget(s)
}

// looksLikeAddress reports whether s is an IP address, hostname, host:port, or URL rather than
// a phone's friendly display name.
func looksLikeAddress(s string) bool {
	return mesh.LooksLikeDirectTarget(s)
}

// validPort parses a port the user typed (1024–65535).
func validPort(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n >= 1024 && n <= 65535
}

// unpairedMeshPhoneByQuery matches an unpaired phone seen in EasyTier MyGo or a running
// built-in EasyTier network by 4x4/16-hex NodeID, IPv4, overlay domain, URL host, or display name.
func (a *App) unpairedMeshPhoneByQuery(q string) (networkPhone, bool) {
	q = strings.TrimSpace(q)
	if q == "" {
		return networkPhone{}, false
	}
	wantNodeID := ""
	if parsed, err := nodeid.Parse(q); err == nil {
		wantNodeID = parsed.Hex()
	}
	normHost := q
	if h, _, ok := splitAddress(q); ok && h != "" {
		normHost = h
	}
	for _, p := range a.othersInNetworks() {
		if wantNodeID != "" {
			if strings.EqualFold(p.NodeID, wantNodeID) {
				return p, true
			}
			continue
		}
		if (p.IPv4 != "" && (p.IPv4 == q || p.IPv4 == normHost)) ||
			(p.ScopedDomain != "" && strings.EqualFold(p.ScopedDomain, normHost)) ||
			strings.EqualFold(p.Name, q) {
			return p, true
		}
	}
	return networkPhone{}, false
}

// rememberedByNodeID matches a remembered phone by its canonical 16-hex NodeID.
func (a *App) rememberedByNodeID(nodeHex string) (RememberedDevice, bool) {
	if nodeHex == "" {
		return RememberedDevice{}, false
	}
	for _, r := range a.rememberedList() {
		if strings.EqualFold(r.NodeID, nodeHex) || (r.Companion != nil && strings.EqualFold(r.Companion.NodeID, nodeHex)) {
			return r, true
		}
		if r.Companion != nil && r.Companion.MeshHost != "" {
			if _, id, _, ok := mesh.ParseHostname(r.Companion.MeshHost); ok && strings.EqualFold(id, nodeHex) {
				return r, true
			}
		}
	}
	return RememberedDevice{}, false
}

// ConnectByAddress runs Home's / Advanced wizard's address connect: a phone's name or 4x4 NodeID
// opens it, an unpaired EasyTier MyGo / built-in mesh phone triggers PairMeshPhone directly
// (without requiring local ADB), a paired mesh phone opens via its Companion, and other addresses
// resolve wireless ADB ports.
func (a *App) ConnectByAddress() {
	a.mu.Lock()
	in, openAs := a.connect.Input, a.connect.OpenAs
	a.resetConnectLocked()
	a.mu.Unlock()
	in = strings.TrimSpace(in)
	if in == "" {
		return
	}
	if target, err := nodeid.ParseTarget(in); err == nil && target.Kind == nodeid.KindNodeID {
		nid := target.NodeID.Hex()
		if r, ok := a.rememberedByNodeID(nid); ok {
			a.CloseAddWizard()
			a.connectRemembered(r, openAs)
			return
		}
		if p, ok := a.unpairedMeshPhoneByQuery(nid); ok {
			a.CloseAddWizard()
			a.PairMeshPhone(p)
			a.resetConnect()
			return
		}
		// Not yet in the passive snapshot: trigger bounded on-demand peerdisc.ResolveNodeID
		// (Refresh: true) so newly online phones are discovered within ~1s over Channel 1 or 2.
		formatted := target.NodeID.Format()
		ctx, cancel := a.beginConnect(6*time.Second, formatted, 0)
		go func() {
			defer cancel()
			p, ok := a.resolveUnpairedByNodeID(ctx, target.NodeID)
			if ok {
				a.pairMeshPhone(p, ctx)
				return
			}
			a.update(func() {
				if a.connect.ctx != ctx {
					return
				}
				current := a.ownsConnectLocked(ctx)
				a.resetConnectLocked()
				if current {
					a.connect.Notice = L.ConnectNoSuchPhone(formatted)
				}
			})
		}()
		return
	}
	if d, ok := a.onlineByName(in); ok {
		a.openAs(d, openAs)
		a.resetConnect()
		return
	}
	if p, ok := a.unpairedMeshPhoneByQuery(in); ok {
		a.CloseAddWizard()
		a.PairMeshPhone(p)
		a.resetConnect()
		return
	}
	if !looksLikeAddress(in) {
		if r, ok := a.rememberedByName(in); ok {
			a.connectRemembered(r, openAs)
			return
		}
		a.update(func() { a.connect.Notice = L.ConnectNoSuchPhone(in) })
		return
	}
	host, port, ok := splitAddress(in)
	if !ok {
		a.update(func() { a.connect.Notice = L.ConnectBadAddress() })
		return
	}
	if r, ok := a.rememberedAtAddress(host); ok && r.Companion != nil && (port == 0 || a.companionHasPort(*r.Companion, host, port)) {
		a.CloseAddWizard()
		a.connectRemembered(r, openAs)
		a.resetConnect()
		return
	}
	if port == 0 && a.isMeshAddress(host) {
		if p, ok := a.unpairedMeshPhoneByQuery(host); ok {
			a.CloseAddWizard()
			a.PairMeshPhone(p)
			a.resetConnect()
			return
		}
	}
	ctx, cancel := a.beginConnect(90*time.Second, host, 0)
	go func() {
		defer cancel()
		a.runConnect(ctx, host, port)
	}()
}

// resolveUnpairedByNodeID runs on-demand peerdisc.ResolveNodeID (Refresh: true) across Channel 1
// (EasyTier MyGo), Channel 2 (built-in EasyTier), and Channel 3 LAN mDNS (_mygo._tcp.local.) to
// locate a phone not yet in the passive snapshot and convert its resolved endpoints into a
// pairable networkPhone.
func (a *App) resolveUnpairedByNodeID(ctx context.Context, target nodeid.NodeID) (networkPhone, bool) {
	eps, err := a.resolveNodeIDOnDemand(ctx, target)
	if err != nil || len(eps) == 0 {
		return networkPhone{}, false
	}
	first := eps[0]
	var pairRoutes []companionRoute
	var targets []string
	var ipv4 string
	for _, ep := range eps {
		pairRoutes = appendPairEndpoint(pairRoutes, ep.Channel, ep.NetworkID, ep.Host, ep.Addr, int(ep.Port), target.Hex())
		if ep.Channel != first.Channel {
			continue
		}
		if ep.Addr != "" && !strings.ContainsAny(ep.Addr, " \t") {
			targets = append(targets, ep.Addr)
		}
		if ipv4 == "" && net.ParseIP(ep.Host) != nil && net.ParseIP(ep.Host).To4() != nil {
			ipv4 = ep.Host
		}
	}
	name := strings.TrimSpace(first.DisplayName)
	if name == "" {
		name = target.Format()
	}
	netLabel := strings.TrimSpace(first.NetworkName)
	netKind := ""
	switch first.Channel {
	case peerdisc.ChannelLAN:
		netLabel = L.NetChannelLAN()
		netKind = peerdisc.LANNetworkID
	case peerdisc.ChannelBridge:
		if netLabel == "" {
			netLabel = "EasyTier MyGo"
		}
	default:
		if netLabel == "" {
			netLabel = first.NetworkID
		}
	}
	return networkPhone{
		pairRoutes:   pairRoutes,
		ViaAssistant: first.Channel == peerdisc.ChannelBridge,
		DirectLAN:    first.Channel == peerdisc.ChannelLAN,
		NodeID:       target.Hex(),
		Port:         first.Port,
		NetworkID:    first.NetworkID,
		Network:      netLabel,
		NetworkKind:  netKind,
		Peer:         mesh.PhoneMeshHostname(target.Hex(), first.Port),
		Name:         name,
		IPv4:         ipv4,
		Targets:      targets,
		Direct:       true,
		Latency:      float64(first.RTTMs),
	}, true
}

// findAndConnect connects adb to the phone at host, finding its port when port is 0.
// Returns: the adb serial on success; needPair when Wireless debugging answers but refused this
// computer (pair first); the last error otherwise.
func (a *App) findAndConnect(ctx context.Context, host string, port int) (string, bool, error) {
	client, _, err := a.ensureADBAndLeases()
	if err != nil {
		return "", false, err
	}
	try := func(p int) (string, error) {
		addr := net.JoinHostPort(host, strconv.Itoa(p))
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if _, err := client.ConnectTLS(cctx, addr, false); err != nil {
			return "", err
		}
		return addr, nil
	}
	if port > 0 {
		s, err := try(port)
		if err == nil {
			return s, false, nil
		}
		if ans, _ := adb.ProbeADB(ctx, net.JoinHostPort(host, strconv.Itoa(port))); ans == adb.AnswerTLS {
			a.connectProgress(ctx, func() { a.connect.Port = port })
			return "", true, err
		}
		return "", false, err
	}

	// 1. A remembered phone last reached at this address.
	for _, r := range a.rememberedList() {
		if h, p, err := net.SplitHostPort(r.Endpoint); err == nil && strings.EqualFold(h, host) {
			if n, _ := strconv.Atoi(p); n > 0 {
				if s, err := try(n); err == nil {
					return s, false, nil
				}
			}
		}
	}
	// 2. A paired Companion at this address, or the phone holding this address in a network.
	if r, ok := a.rememberedAtAddress(host); ok && r.Companion != nil {
		if s, err := a.adbOverCompanion(ctx, r.HardwareHash); err == nil {
			return s, false, nil
		}
	}
	// 3. The usual Wireless debugging range, on addresses this computer can route to.
	if a.isMeshAddress(host) {
		return "", false, errMeshNeedsCompanion
	}
	found := adb.FindWirelessPort(ctx, host, func(p float64) {
		a.connectProgress(ctx, func() { a.connect.Progress = p })
	})
	if found == 0 {
		return "", false, nil
	}
	a.connectProgress(ctx, func() { a.connect.Port = found })
	s, err := try(found)
	if err != nil {
		return "", true, err
	}
	return s, false, nil
}

// PairAndConnect pairs with the code and pairing port the phone shows, then connects to the
// Wireless debugging port found earlier (or searches again).
func (a *App) PairAndConnect() {
	a.mu.Lock()
	f := a.connect
	a.mu.Unlock()
	pp, okPort := validPort(f.PairPort)
	code := strings.ReplaceAll(strings.TrimSpace(f.PairCode), " ", "")
	if !okPort || !validPairCode(code) {
		return
	}
	ctx, cancel := a.beginConnect(90*time.Second, f.Host, f.Port)
	go func() {
		defer cancel()
		client, _, err := a.ensureADBAndLeases()
		if err == nil {
			pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
			_, err = client.PairTLS(pctx, net.JoinHostPort(f.Host, strconv.Itoa(pp)), code)
			pcancel()
		}
		if err != nil {
			a.finishConnect(ctx, "", true, err)
			return
		}
		a.runConnect(ctx, f.Host, f.Port)
	}()
}

// ConnectManualPort connects to the port the user read off the phone's Wireless debugging page.
func (a *App) ConnectManualPort() {
	a.connectManualPort(a.runConnect)
}

// connectManualPort registers the deadline and cancellation before dispatching the worker.
func (a *App) connectManualPort(run func(context.Context, string, int)) {
	a.mu.Lock()
	f := a.connect
	a.mu.Unlock()
	p, ok := validPort(f.ManualPort)
	if !ok {
		return
	}
	ctx, cancel := a.beginConnect(20*time.Second, f.Host, p)
	go func() {
		defer cancel()
		run(ctx, f.Host, p)
	}()
}

// CancelConnect stops a running search and resets the card.
func (a *App) CancelConnect() {
	a.resetConnect()
}

// resetConnect invalidates the active request and clears the advanced form.
func (a *App) resetConnect() {
	a.update(a.resetConnectLocked)
}

// queueConnectedLocked transfers a completed attempt to the next device scan.
func (a *App) queueConnectedLocked(serial string, openAs int) {
	a.connect = connectFlow{OpenAs: openAs}
	a.pendingOpen = &pendingOpen{Serial: serial, OpenAs: openAs}
}

// afterConnect clears the card and opens the phone at serial as openAs once a scan shows it.
func (a *App) afterConnect(serial string, openAs int) {
	a.mu.Lock()
	if a.connect.ctx != nil {
		a.mu.Unlock()
		return
	}
	a.queueConnectedLocked(serial, openAs)
	a.mu.Unlock()
	a.refreshViews()
	a.RefreshDevices()
}

// pendingOpen is a phone to open as soon as a device scan lists it.
type pendingOpen struct {
	Serial string
	OpenAs int
}

// openPending opens the pending phone when devs list it; called after each scan.
func (a *App) openPending(devs []DiscoveredDevice) {
	a.mu.Lock()
	p := a.pendingOpen
	a.mu.Unlock()
	if p == nil {
		return
	}
	for _, d := range devs {
		for _, tr := range d.Transports {
			if tr.Serial == p.Serial && tr.State == "device" {
				a.mu.Lock()
				if a.pendingOpen != p {
					a.mu.Unlock()
					return
				}
				a.pendingOpen = nil
				a.mu.Unlock()
				a.openAs(d, p.OpenAs)
				return
			}
		}
	}
}

// openAs opens d as kind (an openAs* constant), falling back to the phone screen when the phone
// cannot do it (Samsung DeX on another maker).
func (a *App) openAs(d DiscoveredDevice, kind int) {
	switch kind {
	case openAsDeX:
		if genuineDeX(d) {
			a.LaunchDeX(d, false, OpenDefault)
			return
		}
		a.LaunchMirror(d, OpenDefault)
	case openAsApp:
		a.openPicker(openAsApp, d.HardwareHash)
	case openAsCamera:
		a.LaunchPhoneCamera(d, a.cameraFacing(), OpenDefault)
	default:
		a.LaunchMirror(d, OpenDefault)
	}
}

// onlineByName finds an online device by the name the interface shows for it.
func (a *App) onlineByName(name string) (DiscoveredDevice, bool) {
	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	a.mu.Unlock()
	for _, d := range devs {
		if d.Target.State == "device" && strings.EqualFold(a.phoneName(d), name) {
			return d, true
		}
	}
	return DiscoveredDevice{}, false
}

func (a *App) rememberedList() []RememberedDevice {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]RememberedDevice(nil), a.remembered...)
}

// rememberedByName finds a remembered phone by the name the interface shows for it.
func (a *App) rememberedByName(name string) (RememberedDevice, bool) {
	for _, r := range a.rememberedList() {
		if strings.EqualFold(r.displayName(), name) {
			return r, true
		}
	}
	return RememberedDevice{}, false
}

// rememberedAtAddress finds the remembered phone last reached at host (by ADB endpoint,
// verified LANHost, authenticated peer-synced AdvertisedEndpoints, EasyTier MyGo EasyTier/Tailscale
// peer address/domain, or running built-in EasyTier mesh IPv4).
func (a *App) rememberedAtAddress(host string) (RememberedDevice, bool) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return RememberedDevice{}, false
	}
	list := a.rememberedList()
	for _, r := range list {
		if h, _, err := net.SplitHostPort(r.Endpoint); err == nil && strings.EqualFold(h, host) {
			return r, true
		}
		if r.Companion != nil {
			if r.Companion.LANHost != "" && strings.EqualFold(r.Companion.LANHost, host) {
				return r, true
			}
			for _, ep := range r.Companion.AdvertisedEndpoints {
				if strings.EqualFold(mesh.EndpointHost(ep), host) {
					return r, true
				}
			}
		}
	}
	for _, r := range list {
		if r.Companion == nil {
			continue
		}
		if ap, ok := a.assistantPhoneFor(*r.Companion); ok {
			for _, ip := range ap.IPv4s {
				if ip == host {
					return r, true
				}
			}
			if ap.ScopedDomain != "" && strings.EqualFold(ap.ScopedDomain, host) {
				return r, true
			}
		}
		if r.Companion.MeshHost == "" {
			continue
		}
		if _, ip, ok := a.meshPeerIPv4(r.Companion.MeshHost); ok && ip == host {
			return r, true
		}
	}
	return RememberedDevice{}, false
}

// companionHasPort reports whether port matches b's Companion port or any synced endpoint port at host.
func (a *App) companionHasPort(b CompanionBinding, host string, port int) bool {
	if port <= 0 {
		return true
	}
	if b.Port == port {
		return true
	}
	for _, ep := range b.AdvertisedEndpoints {
		if h, p, ok := mesh.NormalizeDirectTarget(ep); ok && strings.EqualFold(h, host) && p == port {
			return true
		}
	}
	return false
}

// isMeshAddress reports whether host is a peer address in EasyTier MyGo or one of the running
// built-in EasyTier networks.
func (a *App) isMeshAddress(host string) bool {
	if ip := net.ParseIP(strings.TrimSpace(host)); ip != nil {
		if a.assistantSnapshot().HasPeerIP(&net.TCPAddr{IP: ip}) {
			return true
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range a.netViews {
		for _, p := range v.Info.Peers {
			if p.IPv4 == host {
				return true
			}
		}
	}
	return false
}

// connectRemembered reconnects an offline remembered phone: a phone with Enhanced mode opens
// openAs through its Companion and daemon, without Wireless debugging (`INV-07`); a phone
// without it reconnects over the Wireless debugging address it was added with.
func (a *App) connectRemembered(r RememberedDevice, openAs int) {
	if r.Companion != nil {
		switch openAs {
		case openAsApp:
			a.openPicker(openAsApp, r.HardwareHash)
		case openAsDeX:
			a.LaunchDaemonDesktop(r.HardwareHash, OpenDefault)
		default:
			a.LaunchCompanionMirror(r.HardwareHash, OpenDefault)
		}
		return
	}
	ctx, cancel := a.beginConnect(45*time.Second, r.displayName(), 0)
	a.connectProgress(ctx, func() {
		a.connect.card, a.connect.OpenAs = r.HardwareHash, openAs
		if a.cardWork == nil {
			a.cardWork = map[string]cardWork{}
		}
		a.cardWork[r.HardwareHash] = cardWork{Busy: L.CardConnecting(r.displayName())}
	})
	go func() {
		defer cancel()
		client, _, err := a.ensureADBAndLeases()
		if err == nil && r.Endpoint != "" {
			cctx, ccancel := context.WithTimeout(ctx, 3*time.Second)
			_, err = client.ConnectTLS(cctx, r.Endpoint, false)
			ccancel()
			if err == nil {
				a.finishConnect(ctx, r.Endpoint, false, nil)
				return
			}
		}
		if err == nil {
			err = errors.New("no Wireless debugging address")
		}
		a.update(func() {
			if a.connect.ctx != ctx {
				return
			}
			current := a.ownsConnectLocked(ctx)
			a.resetConnectLocked()
			if current {
				a.cardWork[r.HardwareHash] = cardWork{Note: a.failed(L.CardCantReach(r.displayName()), err)}
			}
		})
	}()
}

// adbOverCompanion connects adb to the remembered phone hash through its Companion: the Companion
// reports its Wireless debugging port and joins a loopback listener here to it over its own
// authenticated TLS link (companion.ServeTunnels), so it works on the LAN and across networks
// without a port forward per port (`INV-07`: only that port, only after it answers as Wireless
// debugging on the phone).
// Returns: the adb serial (127.0.0.1:<port>).
// Side effects: keeps the tunnel listener until AndroFuse quits or the phone is forgotten.
func (a *App) adbOverCompanion(ctx context.Context, hash string) (string, error) {
	r, ok := a.RememberedFor(hash)
	if !ok || r.Companion == nil {
		return "", errors.New(L.CompanionNotPaired())
	}
	b := *r.Companion
	tok, err := openSecret(b.SealedToken)
	if err != nil {
		return "", err
	}
	c, addr, err := a.findCompanion(ctx, hash, b, string(tok))
	if err != nil {
		return "", err
	}
	st, err := a.authenticatedStatus(ctx, r, c)
	_ = c.Close()
	if err != nil {
		return "", err
	}
	if st.WirelessADBPort <= 0 {
		return "", errors.New(L.ConnectWirelessOff(r.displayName()))
	}
	client, _, err := a.ensureADBAndLeases()
	if err != nil {
		return "", err
	}
	// The port changes each time Wireless debugging turns on, so the remembered address is often
	// stale while the phone's Wi-Fi address may not be: when the phone is on Wi-Fi, try its
	// reported WifiIPv4 (and remembered host) with the current port first.
	if st.NetworkType == "wifi" {
		var wifiHosts []string
		if mesh.IsSafeDirectLANIP(st.WifiIPv4) && !a.isMeshAddress(st.WifiIPv4) {
			wifiHosts = append(wifiHosts, st.WifiIPv4)
		}
		if host, _, err := net.SplitHostPort(r.Endpoint); err == nil && mesh.IsSafeDirectLANIP(host) && !a.isMeshAddress(host) {
			if len(wifiHosts) == 0 || !strings.EqualFold(wifiHosts[0], host) {
				wifiHosts = append(wifiHosts, host)
			}
		}
		for _, host := range wifiHosts {
			direct := net.JoinHostPort(host, strconv.Itoa(st.WirelessADBPort))
			dctx, dcancel := context.WithTimeout(ctx, 4*time.Second)
			if _, err := client.ConnectTLS(dctx, direct, false); err == nil {
				if prof, err := client.ProbeDevice(dctx, direct); err == nil && ctx.Err() == nil && (prof.HardwareHash == hash || prof.DeviceHash == hash) {
					dcancel()
					a.noteWirelessEndpoint(hash, direct)
					return direct, nil
				}
				_ = client.Disconnect(dctx, direct)
			}
			dcancel()
		}
	}
	// Keep the current tunnel until the replacement has passed remote and ADB authentication.
	tctx, stop := context.WithCancel(context.Background())
	stopSetup := context.AfterFunc(ctx, stop)
	defer stopSetup()
	local, err := companion.ServeTunnels(tctx, addr, string(tok), b.Fingerprint, st.WirelessADBPort)
	if err != nil {
		stop()
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := client.ConnectTLS(cctx, local, false); err != nil {
		stop()
		return "", err
	}
	disconnect := func(serial string) {
		dctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = client.Disconnect(dctx, serial)
	}
	prof, err := client.ProbeDevice(cctx, local)
	if err == nil && !strings.HasPrefix(hash, "mesh:") && prof.HardwareHash != hash && prof.DeviceHash != hash {
		err = errors.New("wireless device identity mismatch")
	}
	a.rt.coreMu.Lock()
	a.mu.Lock()
	if err != nil || !stopSetup() || ctx.Err() != nil || a.quitting || !a.samePairingLocked(hash, b) {
		a.mu.Unlock()
		a.rt.coreMu.Unlock()
		stop()
		go disconnect(local)
		if err != nil {
			return "", err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New(L.CompanionNotPaired())
	}
	oldStop, old := a.rt.tunnels[hash], a.rt.tunnelAddrs[hash]
	if a.rt.tunnels == nil {
		a.rt.tunnels = map[string]context.CancelFunc{}
	}
	if a.rt.tunnelAddrs == nil {
		a.rt.tunnelAddrs = map[string]string{}
	}
	a.rt.tunnels[hash], a.rt.tunnelAddrs[hash] = stop, local
	a.mu.Unlock()
	a.rt.coreMu.Unlock()
	if oldStop != nil {
		oldStop()
		if old != "" {
			go disconnect(old)
		}
	}
	return local, nil
}

// stopTunnels closes every Wireless debugging tunnel (at quit).
func (a *App) stopTunnels() {
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	for h, stop := range a.rt.tunnels {
		stop()
		delete(a.rt.tunnels, h)
		delete(a.rt.tunnelAddrs, h)
	}
}

// discoverAndConnectADB locates or re-establishes a healthy ADB transport for hardwareHash even
// when Wireless Debugging changed ports across Wi-Fi/5G switches or routed subnets.
// Order: (1) verify existing online ADB transport, (2) same-LAN mDNS, (3) Companion `status.get`
// (`wifi_ipv4` + `wireless_adb_port`) or rate-limited `adb.FindWirelessPort` scan when on Wi-Fi,
// (4) Companion ADB tunnel fallback, or (5) last remembered endpoint when Companion is offline.
func (a *App) discoverAndConnectADB(ctx context.Context, hash string, allowPortScan bool) (adb.Device, bool) {
	if hash == "" {
		return adb.Device{}, false
	}
	client, _, err := a.ensureADBAndLeases()
	if err != nil {
		return adb.Device{}, false
	}
	wirelessOK := a.mayUseWirelessADB(hash)
	if cand, ok := a.findLiveTransportFor(ctx, client, hash, ""); ok {
		if cand.Transport == adb.TransportUSB || cand.Transport == adb.TransportEmulator {
			return cand, true
		}
		if !wirelessOK {
			// The user opted into the already verified independent route.
			return adb.Device{}, false
		}
		pctx, pcancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		_, sErr := client.Shell(pctx, cand.Serial, "echo")
		pcancel()
		if sErr == nil {
			a.noteWirelessEndpoint(hash, cand.Serial)
			return cand, true
		}
		dctx, dcancel := context.WithTimeout(ctx, 2*time.Second)
		_ = client.Disconnect(dctx, cand.Serial)
		dcancel()
	}
	if !wirelessOK {
		return adb.Device{}, false
	}
	if a.connectWirelessFor(ctx, client, hash) {
		if cand, ok := a.findLiveTransportFor(ctx, client, hash, ""); ok {
			a.noteWirelessEndpoint(hash, cand.Serial)
			return cand, true
		}
	}

	r, hasRem := a.RememberedFor(hash)
	if !hasRem {
		return adb.Device{}, false
	}

	tryVerifiedTLS := func(addr string, wait time.Duration) (adb.Device, bool) {
		dctx, dcancel := context.WithTimeout(ctx, wait)
		defer dcancel()
		if _, err := client.ConnectTLS(dctx, addr, false); err != nil {
			return adb.Device{}, false
		}
		if prof, pErr := client.ProbeDevice(dctx, addr); pErr == nil && (prof.HardwareHash == hash || prof.DeviceHash == hash) {
			a.noteWirelessEndpoint(hash, addr)
			if cand, ok := a.findLiveTransportFor(dctx, client, hash, ""); ok {
				return cand, true
			}
			return adb.Device{Serial: addr, State: "device", Transport: adb.TransportTLSWiFi, DeviceHash: hash}, true
		}
		_ = client.Disconnect(dctx, addr)
		return adb.Device{}, false
	}

	var remHost string
	if h, _, err := net.SplitHostPort(r.Endpoint); err == nil && mesh.IsSafeDirectLANIP(h) && !a.isMeshAddress(h) {
		remHost = h
	}

	usedCompanion := false
	if r.Companion != nil {
		if tok, err := openSecret(r.Companion.SealedToken); err == nil {
			cctx, ccancel := context.WithTimeout(ctx, 4*time.Second)
			c, _, cerr := a.findCompanion(cctx, hash, *r.Companion, string(tok))
			ccancel()
			if cerr == nil && c != nil {
				sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
				st, stErr := a.authenticatedStatus(sctx, r, c)
				_ = c.Close()
				scancel()
				if stErr == nil {
					usedCompanion = true
					if st.NetworkType == "wifi" {
						var hosts []string
						if mesh.IsSafeDirectLANIP(st.WifiIPv4) && !a.isMeshAddress(st.WifiIPv4) {
							hosts = append(hosts, st.WifiIPv4)
						}
						if remHost != "" && (len(hosts) == 0 || !strings.EqualFold(hosts[0], remHost)) {
							hosts = append(hosts, remHost)
						}
						if st.WirelessADBPort > 0 {
							for _, h := range hosts {
								if cand, ok := tryVerifiedTLS(net.JoinHostPort(h, strconv.Itoa(st.WirelessADBPort)), 3*time.Second); ok {
									return cand, true
								}
							}
						}
						if allowPortScan && len(hosts) > 0 && a.portScanDue(hash) {
							scanCtx, scanCancel := context.WithTimeout(ctx, 11*time.Second)
							found := adb.FindWirelessPort(scanCtx, hosts[0], nil)
							scanCancel()
							if found > 0 {
								if cand, ok := tryVerifiedTLS(net.JoinHostPort(hosts[0], strconv.Itoa(found)), 3*time.Second); ok {
									return cand, true
								}
							}
						}
					}
					if st.WirelessADBPort > 0 {
						if serial, err := a.adbOverCompanion(ctx, hash); err == nil {
							if cand, ok := a.findLiveTransportFor(ctx, client, hash, ""); ok {
								return cand, true
							}
							if serial != "" {
								return adb.Device{Serial: serial, State: "device", Transport: adb.TransportTLSWiFi, DeviceHash: hash}, true
							}
						}
					}
				}
			}
		}
	}

	if !usedCompanion {
		if r.Endpoint != "" {
			if cand, ok := tryVerifiedTLS(r.Endpoint, 2500*time.Millisecond); ok {
				return cand, true
			}
		}
		if allowPortScan && remHost != "" && a.portScanDue(hash) {
			scanCtx, scanCancel := context.WithTimeout(ctx, 11*time.Second)
			found := adb.FindWirelessPort(scanCtx, remHost, nil)
			scanCancel()
			if found > 0 {
				if cand, ok := tryVerifiedTLS(net.JoinHostPort(remHost, strconv.Itoa(found)), 3*time.Second); ok {
					return cand, true
				}
			}
		}
	}
	return adb.Device{}, false
}
