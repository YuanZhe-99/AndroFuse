package gui

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/atomicfile"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// companionAPK locates the Companion installer: in companion/ next to the executable (packaged
// builds), next to it, or in build/ of a development checkout. Returns "" when there is none.
func companionAPK() string {
	name := fmt.Sprintf("AndroFuse-%s-android-arm64.apk", version.Version)
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, "companion", name), filepath.Join(dir, name))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "build", name))
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// PairCompanionOverADB installs the Companion on the adb device serial, pairs with it once the
// phone's user allows the code shown on both screens, and, when joinMesh is set and the desktop
// mesh is running, hands that mesh to the phone (PLAN §9.1-1).
// Side effects: saves the phone's binding and releases the temporary pairing forward when done.
func (a *App) PairCompanionOverADB(serial, model string, joinMesh bool) {
	a.CancelPairing()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	a.update(func() { a.pairingCancel = cancel })
	note := func(s string) {
		a.update(func() {
			if ctx.Err() == nil {
				a.compNotice = s
			}
		})
	}
	go func() {
		defer a.finishPairing(ctx, cancel)
		client, _, err := a.ensureADBAndLeases()
		if err != nil {
			note(a.failed(L.FailCompanion(), err))
			return
		}
		a.mu.Lock()
		apk := a.customAPK
		a.mu.Unlock()
		if apk == "" {
			apk = companionAPK()
		}
		installedOnPhone := isCompanionInstalledOnSerial(ctx, client, serial)
		if apk == "" && !installedOnPhone {
			note(L.CompanionApkMissing())
			return
		}
		c, addr, res, err := pairOverADB(ctx, client, serial, apk, note, func(code string) {
			a.update(func() {
				if ctx.Err() == nil {
					a.pairingCode, a.pairingModel = code, model
				}
			})
		})
		if err != nil {
			if ctx.Err() == nil {
				note(a.failed(L.FailCompanion(), err))
			}
			return
		}
		defer func() {
			_ = c.Close()
			if _, raw, e := net.SplitHostPort(addr); e == nil {
				cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
				defer done()
				if port, e := strconv.Atoi(raw); e == nil {
					_ = client.RemoveForward(cleanup, serial, port)
				}
			}
		}()
		a.update(func() {
			if ctx.Err() == nil {
				a.pairingCode = ""
				a.pairingModel = ""
			}
		})
		st, statusErr := c.GetStatus(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(statusErr, companion.ErrIdentity) {
			note(L.FailCompanion())
			return
		}
		cfg, inNet := a.pairNetworkConfig()
		a.mu.Lock()
		hash := ""
		for _, d := range a.devices {
			if d.Target.Serial == serial {
				hash = d.HardwareHash
				break
			}
			for _, tr := range d.Transports {
				if tr.Serial == serial {
					hash = d.HardwareHash
				}
			}
		}
		a.mu.Unlock()
		var identity phoneIdentity
		if !identity.add(st.NodeID, res.NodeID) || !identity.addHost(res.MeshHost) {
			note(L.FailCompanion())
			return
		}
		if r, ok := a.RememberedFor(hash); ok && !identity.addRemembered(r) {
			note(L.FailCompanion())
			return
		}
		var binding *CompanionBinding
		if hash != "" && res.Port > 0 {
			meshHost := res.MeshHost
			if meshHost == "" {
				meshHost = res.Model // a Companion from before mesh.Hostname
			}
			eps := res.AdvertisedEndpoints
			if eps == nil && res.Status != nil {
				eps = res.Status.AdvertisedEndpoints
			}
			// This status was requested after the independently authenticated receipt.
			if statusErr == nil && st.AdvertisedEndpoints != nil {
				eps = st.AdvertisedEndpoints
			}
			binding = a.bindActiveCompanion(ctx, hash, res.Port, res.CertFingerprint, res.Token, res.NodeID, meshHost, eps...)
			if binding == nil {
				return
			}
		}
		a.update(func() {
			if ctx.Err() != nil || binding != nil && !a.samePairingLocked(hash, *binding) {
				return
			}
			a.compConnected = true
			a.compHash = hash
			a.compStatus = st
			a.compNotice = L.CompanionPaired(model)
			if hash != "" {
				if a.companionSeen == nil {
					a.companionSeen = map[string]time.Time{}
				}
				a.companionSeen[hash] = time.Now()
				if a.peerStatus == nil {
					a.peerStatus = make(map[string]companion.DeviceStatus)
				}
				a.peerStatus[hash] = st
			}
		})
		if ctx.Err() != nil {
			return
		}
		a.notify(L.CompanionPaired(model))
		// Re-pairing may already be using the live service to apply the phone confirmation.
		// Restart only when the previous service cannot handle this build.
		start := !st.DaemonReady || st.DaemonProto < companion.DaemonProtoAppAudio
		if !start {
			outdated, _ := dex.DaemonOutdated(ctx, client, serial)
			start = outdated != ""
		}
		if start {
			if dErr := dex.StartDaemon(ctx, client, serial, companionPackage); dErr != nil {
				_ = a.failed(L.FailCompanion(), dErr)
			} else if refreshed, gErr := a.authenticatedStatus(ctx, RememberedDevice{HardwareHash: hash, Companion: binding}, c); gErr == nil {
				st = refreshed
				a.update(func() {
					if ctx.Err() != nil || binding != nil && !a.samePairingLocked(hash, *binding) {
						return
					}
					if a.compHash == hash {
						a.compStatus = refreshed
					}
					if hash != "" {
						a.peerStatus[hash] = refreshed
					}
				})
			}
		}
		if binding != nil && st.WifiIPv4 != "" {
			a.checkIndependentRoute(ctx, RememberedDevice{HardwareHash: hash, Companion: binding}, res.Token, st)
		}
		if !joinMesh || !inNet {
			a.RefreshDevices()
			return
		}
		jr, err := c.JoinMesh(ctx, companion.MeshJoinRequest{
			NetworkName:   cfg.NetworkName,
			NetworkSecret: cfg.NetworkSecret,
			Peers:         peersForPhone(cfg),
			Label:         a.pairNetworkName(),
		})
		switch {
		case err != nil:
			note(a.failed(L.FailCompanion(), err))
		case jr.Message != "":
			note(jr.Message)
		default:
			note(L.CompanionMeshJoined(model, a.pairNetworkName()))
		}
	}()
}

// formatPairCode formats a 6-digit pairing confirmation code as "123 456" for legibility.
func formatPairCode(code string) string {
	code = strings.TrimSpace(code)
	if len(code) == 6 {
		return code[:3] + " " + code[3:]
	}
	return code
}

// finishPairing leaves a replacement prompt alone when the previous operation was canceled.
func (a *App) finishPairing(ctx context.Context, cancel context.CancelFunc) {
	a.update(func() {
		if ctx.Err() != context.Canceled {
			a.pairingCode = ""
			a.pairingModel = ""
			a.pairingCancel = nil
		}
	})
	cancel()
}

// CancelPairing aborts any active desktop-initiated pairing prompt and clears the waiting card.
func (a *App) CancelPairing() {
	a.update(func() {
		if a.pairingCancel != nil {
			a.pairingCancel()
		}
		a.pairingCancel = nil
		a.pairingCode = ""
		a.pairingModel = ""
	})
}

// appendPairEndpoint retains network and transport ownership through TLS selection.
func appendPairEndpoint(routes []companionRoute, ch peerdisc.Channel, network, host, addr string, port int, devID string) []companionRoute {
	if ch == peerdisc.ChannelStandalone {
		if host == "" || network == "" {
			return routes
		}
		ports := []int{port}
		if port == 0 {
			ports = companion.DevicePorts(devID)
		}
		for _, p := range ports {
			routes = append(routes, companionRoute{network: network, addr: net.JoinHostPort(host, strconv.Itoa(p)), port: p, isMesh: true, builtin: true})
		}
		return routes
	}
	if ch != peerdisc.ChannelBridge && ch != peerdisc.ChannelLAN {
		return routes
	}
	if addr == "" && host != "" && port > 0 {
		addr = net.JoinHostPort(host, strconv.Itoa(port))
	}
	if addr == "" || strings.ContainsAny(addr, " \t\r\n") {
		return routes
	}
	bridge := ch == peerdisc.ChannelBridge
	return append(routes, companionRoute{network: network, addr: addr, port: port, isMesh: bridge, viaAssistant: bridge, directLAN: !bridge})
}

// pairOnRoutes retries only setup failures, never a submitted or ambiguous SAS request.
func (a *App) pairOnRoutes(ctx context.Context, routes []companionRoute, host string, onCode func(string)) (companion.PairResponse, error) {
	if len(routes) == 0 {
		return companion.PairResponse{}, errors.New(L.CompanionNoRoute())
	}
	setup, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	routes = a.preferReadyRoutes(routes)
	for setup.Err() == nil {
		for _, r := range routes {
			if setup.Err() != nil {
				break
			}
			attempt, cancel := context.WithTimeout(setup, 2500*time.Millisecond)
			addr, err := a.routeAddress(attempt, r)
			if err == nil {
				res, started, err := companion.AttemptPairingSAS(ctx, attempt, addr, host, onCode)
				cancel()
				if started {
					if err != nil {
						return companion.PairResponse{}, err
					}
					verify, done := context.WithTimeout(ctx, 5*time.Second)
					defer done()
					c, err := companion.Dial(verify, addr, res.Token, res.CertFingerprint)
					if err != nil {
						return companion.PairResponse{}, err
					}
					defer c.Close()
					if !confirmPairIdentity(&res, c.PeerInfo()) {
						return companion.PairResponse{}, companion.ErrIdentity
					}
					return res, ctx.Err()
				}
			} else {
				cancel()
			}
		}
		select {
		case <-setup.Done():
		case <-time.After(400 * time.Millisecond):
		}
	}
	return companion.PairResponse{}, setup.Err()
}

// confirmPairIdentity cross-checks the receipt with the independent pinned token exchange.
func confirmPairIdentity(res *companion.PairResponse, peer companion.AuthResponse) bool {
	var identity phoneIdentity
	if !identity.add(res.NodeID, peer.NodeID) || !identity.addHost(res.MeshHost) || !identity.addHost(peer.MeshHost) || res.Status != nil && !identity.add(res.Status.NodeID) {
		return false
	}
	if identity.unified != "" {
		res.NodeID = identity.unified
	}
	if res.MeshHost == "" {
		res.MeshHost = peer.MeshHost
	}
	if peer.AdvertisedEndpoints != nil {
		res.AdvertisedEndpoints = peer.AdvertisedEndpoints
	}
	return true
}

// PairMeshPhone initiates first-time Companion pairing directly over EasyTier MyGo (EasyTier or
// Tailscale), a built-in EasyTier mesh, or a discovered direct LAN mDNS dynamic port without
// requiring ADB on the desktop (`INV-07`, `INV-09`).
// Side effects: prepares bridge/mesh loopback forwards when needed, displays the 6-digit SAS code
// while the phone alerts its user, remembers the device under `mesh:<id>` with its unified NodeID,
// and checks readiness.
func (a *App) PairMeshPhone(p networkPhone) {
	a.pairMeshPhone(p, nil)
}

// pairMeshPhone transfers an optional address lookup to the pairing prompt atomically.
func (a *App) pairMeshPhone(p networkPhone, lookup context.Context) {
	devID := strings.TrimSpace(p.NodeID)
	name := strings.TrimSpace(p.Name)
	peerPort := int(p.Port)
	if !p.ViaAssistant && p.Peer != "" {
		kind, parsedID, parsedName, parsedPort, ok := mesh.ParseHostnameWithPort(p.Peer)
		if ok {
			var identity phoneIdentity
			if kind != mesh.KindPhone || !identity.add(devID, parsedID) {
				a.update(func() { a.deviceNotice = L.ConnectBadAddress() })
				return
			}
			if devID == "" {
				devID = parsedID
			}
			if name == "" {
				name = parsedName
			}
			if peerPort == 0 && parsedPort > 0 {
				peerPort = int(parsedPort)
			}
		} else if devID == "" {
			a.update(func() { a.deviceNotice = L.ConnectBadAddress() })
			return
		}
	}
	if devID == "" {
		a.update(func() { a.deviceNotice = L.ConnectBadAddress() })
		return
	}
	if name == "" {
		if formatted := mesh.FormatNodeID(devID); formatted != "" {
			name = formatted
		} else {
			name = devID
		}
	}
	key := "net:" + devID
	ctx, cancel := context.WithTimeout(context.Background(), companion.PairWait+25*time.Second)
	started := false
	a.update(func() {
		if lookup != nil {
			if a.connect.ctx != lookup {
				return
			}
			current := a.ownsConnectLocked(lookup)
			a.resetConnectLocked()
			if !current {
				return
			}
			a.addWizard.Open = false
			if a.addWizard.cancel != nil {
				a.addWizard.cancel()
				a.addWizard.cancel = nil
			}
			a.addWizard.Busy = false
			a.addWizard.Notice = ""
		}
		if a.pairingCancel != nil {
			a.pairingCancel()
		}
		a.pairingCode = ""
		started = true
		if a.cardWork == nil {
			a.cardWork = make(map[string]cardWork)
		}
		a.cardWork[key] = cardWork{Busy: L.MeshPairStarting(name)}
		a.pairingModel = name
		a.pairingCancel = func() { cancel(); delete(a.cardWork, key) }
		a.deviceNotice = ""
	})
	if !started {
		cancel()
		return
	}
	note := func(text string) {
		a.update(func() {
			if ctx.Err() != context.Canceled {
				a.cardWork[key] = cardWork{Note: text}
			}
		})
	}
	go func() {
		defer a.finishPairing(ctx, cancel)
		routes := p.pairRoutes
		switch {
		case len(routes) > 0:
		case p.ViaAssistant || p.DirectLAN:
			targets := slices.Clone(p.Targets)
			if len(targets) == 0 && p.IPv4 != "" && peerPort > 0 {
				targets = append(targets, net.JoinHostPort(p.IPv4, strconv.Itoa(peerPort)))
			}
			ch := peerdisc.ChannelLAN
			if p.ViaAssistant {
				ch = peerdisc.ChannelBridge
			}
			for _, t := range targets {
				routes = appendPairEndpoint(routes, ch, p.NetworkID, p.IPv4, t, peerPort, devID)
			}
		default:
			netID := p.NetworkID
			ip := p.IPv4
			if netID == "" || ip == "" || peerPort == 0 {
				id, resolvedIP, resolvedPort, found := a.meshPeerWithPort(devID, p.Peer)
				if !found && (netID == "" || ip == "") {
					note(L.MeshPairFailedHint(name))
					return
				}
				if found {
					if netID == "" {
						netID = id
					}
					if ip == "" {
						ip = resolvedIP
					}
					if peerPort == 0 && resolvedPort > 0 {
						peerPort = resolvedPort
					}
				}
			}
			routes = appendPairEndpoint(routes, peerdisc.ChannelStandalone, netID, ip, "", peerPort, devID)
		}
		host, _ := os.Hostname()
		res, pairErr := a.pairOnRoutes(ctx, routes, "AndroFuse · "+host, func(code string) {
			a.update(func() {
				if ctx.Err() != nil {
					return
				}
				a.pairingCode = code
				a.pairingModel = name
				a.cardWork[key] = cardWork{Busy: L.MeshPairWaiting(name, formatPairCode(code))}
			})
		})
		if pairErr != nil {
			switch {
			case ctx.Err() == context.Canceled:
				return
			case strings.Contains(strings.ToLower(pairErr.Error()), "declined"):
				note(L.MeshPairDeclined(name))
			default:
				_ = a.failed(L.FailCompanion(), pairErr)
				note(L.MeshPairFailedHint(name))
			}
			return
		}

		hash := a.storeMeshPhone(ctx, devID, name, res)
		if hash == "" {
			note(L.MeshPairFailedHint(name))
			return
		}
		a.update(func() {
			if ctx.Err() == nil {
				delete(a.cardWork, key)
			}
		})
		if ctx.Err() != nil {
			return
		}
		a.CloseAddWizard()
		if r, ok := a.RememberedFor(hash); ok {
			go a.checkCompanionHealthOnce(context.Background(), r)
		}
		a.notify(L.CompanionPaired(name))
		a.RefreshDevices()
	}()
}

// isCompanionInstalledOnSerial reports whether com.yuanzhe.androfuse is already installed on serial.
func isCompanionInstalledOnSerial(ctx context.Context, client *adb.Client, serial string) bool {
	if client == nil || serial == "" {
		return false
	}
	out, _ := client.Shell(ctx, serial, "pm path "+companionPackage)
	return strings.Contains(out, "package:")
}

// RepairMeshCompanion manually initiates Companion re-pairing for remembered device r across
// EasyTier MyGo (EasyTier / Tailscale) or a running built-in EasyTier mesh when reachable, or
// falls back to the Add Phone wizard otherwise.
func (a *App) RepairMeshCompanion(r RememberedDevice) {
	if r.Companion != nil {
		snap := a.assistantSnapshot()
		if routes := assistantPhoneRoutes(snap, *r.Companion); len(routes) > 0 {
			id := normalizePeerNodeID(r.Companion.NodeID, r.Companion.MeshHost)
			ap, _ := snap.ResolvePhoneByNodeID(id, r.Companion.Port)
			pName := ap.Name
			if pName == "" {
				pName = r.displayName()
			}
			a.PairMeshPhone(networkPhone{
				ViaAssistant: true,
				pairRoutes:   routes,
				NodeID:       id,
				Name:         pName,
			})
			return
		}
	}
	var devID string
	if r.Companion != nil && r.Companion.NodeID != "" {
		devID = r.Companion.NodeID
	} else if r.NodeID != "" {
		devID = r.NodeID
	}
	if devID == "" && r.Companion != nil && r.Companion.MeshHost != "" {
		if _, id, _, ok := mesh.ParseHostname(r.Companion.MeshHost); ok {
			devID = id
		}
	}
	if devID == "" {
		if rest, ok := strings.CutPrefix(r.HardwareHash, "mesh:"); ok {
			devID = rest
		}
	}
	if devID != "" {
		nets := map[string]string{}
		for _, n := range a.networks() {
			nets[n.ID] = n.shownName()
		}
		a.mu.Lock()
		for netID, v := range a.netViews {
			if !v.Status.Running {
				continue
			}
			for _, p := range v.Info.Peers {
				if kind, id, pName, pPort, ok := mesh.ParseHostnameWithPort(p.Hostname); ok && kind == mesh.KindPhone && id == devID {
					if pName == "" {
						pName = r.displayName()
					}
					a.mu.Unlock()
					a.PairMeshPhone(networkPhone{
						NetworkID: netID,
						Network:   nets[netID],
						NodeID:    id,
						Port:      pPort,
						Peer:      p.Hostname,
						Name:      pName,
						IPv4:      p.IPv4,
						Direct:    p.Direct,
						Latency:   p.Latency,
					})
					return
				}
			}
		}
		a.mu.Unlock()
	}
	a.OpenAddWizard(0)
}

// pairOverADB installs apk (when supplied, tolerance for already-installed release-signed APKs) on
// serial, starts its Companion service with the secret-free `androfuse://pair` link, forwards its
// local socket and requests pairing with a fresh code (reported through progress), retrying while
// the phone's service starts.
// Returns: the authenticated client, its forwarded loopback address and the pairing result.
// Side effects: `adb install -r` (when apk is present), `am start`, an `adb forward` kept for the session.
func pairOverADB(ctx context.Context, client *adb.Client, serial, apk string, progress, onCode func(string)) (*companion.Client, string, companion.PairResponse, error) {
	var res companion.PairResponse
	if apk != "" {
		progress(L.CompanionInstalling())
		out, err := client.Run(ctx, "-s", serial, "install", "-r", apk)
		if err != nil || !strings.Contains(out, "Success") {
			if !(strings.Contains(out, "INSTALL_FAILED_UPDATE_INCOMPATIBLE") && isCompanionInstalledOnSerial(ctx, client, serial)) {
				return nil, "", res, fmt.Errorf("install companion: %s %v", strings.TrimSpace(out), err)
			}
		}
	}
	_, _ = client.Shell(ctx, serial, "am start -a android.intent.action.VIEW -d androfuse://pair com.yuanzhe.androfuse")
	port, err := client.ForwardPort(ctx, serial, 0, "localabstract:"+companion.LocalSocket)
	if err != nil {
		return nil, "", res, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	host, _ := os.Hostname()
	for deadline := time.Now().Add(companion.PairWait + 30*time.Second); ; {
		pctx, pcancel := context.WithTimeout(ctx, companion.PairWait+5*time.Second)
		var started bool
		res, started, err = companion.AttemptPairingSAS(pctx, pctx, addr, "AndroFuse · "+host, func(code string) {
			progress(L.CompanionConfirmCode(formatPairCode(code)))
			if onCode != nil {
				onCode(code)
			}
		})
		pcancel()
		// Until the phone's service is up the forward refuses or drops the connection; retry.
		if started || ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	var c *companion.Client
	if err == nil {
		c, err = companion.Dial(ctx, addr, res.Token, res.CertFingerprint)
		if err == nil && !confirmPairIdentity(&res, c.PeerInfo()) {
			_ = c.Close()
			err = companion.ErrIdentity
		}
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = client.RemoveForward(cleanup, serial, port)
		return nil, "", res, err
	}
	return c, addr, res, nil
}

// peersForPhone lists how the phone reaches this desktop's mesh: the desktop's relays, plus each
// of its listeners with a wildcard host replaced by this computer's LAN addresses.
func peersForPhone(cfg mesh.Config) []string {
	peers := append([]string(nil), cfg.Peers...)
	for _, l := range cfg.Listeners {
		u, err := url.Parse(l)
		if err != nil || u.Port() == "" {
			continue
		}
		switch u.Hostname() {
		case "", "0.0.0.0", "::":
			for _, ip := range lanIPv4() {
				peers = append(peers, fmt.Sprintf("%s://%s", u.Scheme, net.JoinHostPort(ip, u.Port())))
			}
		default:
			peers = append(peers, l)
		}
	}
	return peers
}

// lanIPv4 returns this computer's proxy-clean direct LAN IPv4 addresses via MyGo-Network/netaddr,
// excluding Clash/Mihomo Fake-IP TUNs (198.18.0.0/15), cellular CGNAT, and EasyTier sentinels.
func lanIPv4() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	return mesh.LocalLANIPv4s(ctx)
}

// ReconnectCompanion reconnects a paired phone over its ADB socket, LAN address or mesh forward.
// Side effects: may add a mesh forward and refreshes this phone's status.
func (a *App) ReconnectCompanion(hash string) {
	r, ok := a.RememberedFor(hash)
	if !ok || r.Companion == nil {
		a.update(func() { a.compNotice = L.CompanionNotPaired() })
		return
	}
	b := *r.Companion
	request, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	h := a.reserveHealth(request, r, healthManual)
	if h == nil {
		cancel()
		return
	}
	note := func(s string) {
		a.update(func() {
			if a.healthCurrentLocked(r, h) {
				a.compNotice = s
				a.failHealthLocked(hash)
			}
		})
	}
	go func() {
		defer cancel()
		defer a.finishHealth(r, h)
		ctx := h.ctx
		tok, err := openSecret(b.SealedToken)
		if err != nil {
			note(a.failed(L.FailCompanion(), err))
			return
		}
		c, _, err := a.findCompanion(ctx, hash, b, string(tok))
		if err != nil {
			note(a.failed(L.FailCompanion(), err))
			return
		}
		defer c.Close()
		st, err := a.authenticatedStatus(ctx, r, c)
		if err != nil {
			note(a.failed(L.FailCompanion(), err))
			return
		}
		a.update(func() {
			if !a.healthCurrentLocked(r, h) {
				return
			}
			if a.companionSeen == nil {
				a.companionSeen = map[string]time.Time{}
			}
			a.companionSeen[hash] = time.Now()
			a.remembered[a.rememberedIndexLocked(hash)].schedule = healthSchedule{checked: a.companionSeen[hash]}
			a.compConnected = true
			a.compHash = hash
			a.compStatus = st
			if a.peerStatus == nil {
				a.peerStatus = make(map[string]companion.DeviceStatus)
			}
			a.peerStatus[hash] = st
			a.compNotice = L.CompanionPaired(r.Name)
		})
	}()
}

// companionRoute is an address that reaches a phone's Companion, the Companion port behind it
// (0 for adb's local socket, which has none), and whether it rides a mesh/assistant overlay or a
// direct LAN IP.
type companionRoute struct {
	direct       bool    // True only when this path was reported as direct.
	latencyMs    float64 // Zero means unknown.
	network      string
	builtin      bool
	addr         string
	port         int
	isMesh       bool
	viaAssistant bool
	directLAN    bool
}

// preferReadyRoutes keeps route order within each group and delays new native bindings.
func (a *App) preferReadyRoutes(routes []companionRoute) []companionRoute {
	a.mu.Lock()
	input := a.connect.Input
	a.mu.Unlock()
	if !slices.ContainsFunc(routes, func(r companionRoute) bool { return r.builtin }) {
		return preferEnteredRoute(routes, input)
	}
	a.rt.coreMu.Lock()
	ready := make([]companionRoute, 0, len(routes))
	var pending []companionRoute
	for _, r := range routes {
		if r.builtin {
			host, _, _ := net.SplitHostPort(r.addr)
			if !slices.ContainsFunc(a.rt.meshCfgs[r.network].PortForwards, func(p mesh.PortForward) bool { return p.RemoteHost == host && p.RemotePort == r.port }) {
				pending = append(pending, r)
				continue
			}
		}
		ready = append(ready, r)
	}
	a.rt.coreMu.Unlock()
	return preferEnteredRoute(append(ready, pending...), input)
}

// routeAddress creates a forward only for the route being attempted.
func (a *App) routeAddress(ctx context.Context, r companionRoute) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if r.viaAssistant {
		return a.assistantNetworkTarget(r.network, r.addr)
	}
	if !r.builtin {
		// Recheck ownership at the final dial boundary, including refreshed LAN discovery.
		host := mesh.EndpointHost(r.addr)
		if a.assistantSnapshot().MatchesOverlayEndpoint(r.addr) || a.builtinOwnsHost(host) {
			return "", errors.New(L.CompanionNoRoute())
		}
		if ip := net.ParseIP(host); ip != nil {
			if mesh.IsDisallowedIP(ip) && !(ip.IsLoopback() && r.port == 0) {
				return "", errors.New(L.CompanionNoRoute())
			}
		} else if mesh.IsBareOverlayZone(host) || strings.ContainsAny(host, ":%") {
			return "", errors.New(L.CompanionNoRoute())
		}
		return r.addr, nil
	}
	host, _, err := net.SplitHostPort(r.addr)
	if err != nil {
		return "", err
	}
	local, err := a.meshForward(ctx, r.network, host, r.port)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(local)), nil
}

// companionRoutes returns addresses that may reach b's Companion in priority order:
//  1. adb forward of its local socket when the phone is on adb,
//  2. when live Channel 1 (EasyTier MyGo Service.Port) or Channel 2 ("af-<16hex>-<4hexport>")
//     advertises a dynamic port differing from stale cached b.Port, live Channel 1 & Channel 2
//     routes are ranked AHEAD of stale cached b.Port / b.AdvertisedEndpoints ports so port moves
//     (e.g. away from a port occupied by another app) reconnect immediately without stalling on
//     a mismatched service,
//  3. direct proxy-clean Wi-Fi / LAN TCP and authenticated peer-synced AdvertisedEndpoints,
//  4. EasyTier MyGo App Network Assistant overlay endpoints (TUN or userspace SOCKS5 BridgeForwarder),
//  5. built-in EasyTier mesh loopback port forwards.
func (a *App) companionRoutes(ctx context.Context, hash string, b CompanionBinding) ([]companionRoute, error) {
	a.mu.Lock()
	if i := a.rememberedIndexLocked(hash); i >= 0 {
		if a.samePairingLocked(hash, b) {
			b.AdvertisedEndpoints = a.remembered[i].Companion.AdvertisedEndpoints
		}
		if b.NodeID == "" {
			b.NodeID = a.remembered[i].NodeID
		}
	}
	serial := ""
	for _, d := range a.devices {
		if d.HardwareHash == hash && d.Target.State == "device" && (d.Target.Transport == adb.TransportUSB || d.Target.Transport == adb.TransportEmulator || !a.secureRouteLocked(hash)) {
			serial = d.Target.Serial
		}
	}
	a.mu.Unlock()
	astSnap := a.assistantSnapshot()
	var routes []companionRoute
	seenRoute := make(map[companionRoute]bool)
	addRoute := func(r companionRoute) {
		if !r.isMesh && r.port > 0 && (astSnap.MatchesOverlayEndpoint(r.addr) || a.builtinOwnsHost(mesh.EndpointHost(r.addr))) {
			return
		}
		// Only literal addresses can be persisted as an authenticated LAN IP.
		if r.directLAN && net.ParseIP(mesh.EndpointHost(r.addr)) == nil {
			r.directLAN = false
		}
		key := r.destination()
		if r.addr == "" || seenRoute[key] {
			return
		}
		seenRoute[key] = true
		routes = append(routes, r)
	}

	if serial != "" {
		if client, _, err := a.ensureADBAndLeases(); err == nil {
			fctx, fcancel := context.WithTimeout(ctx, 2*time.Second)
			port, fErr := client.ForwardReuse(fctx, serial, "localabstract:"+companion.LocalSocket)
			fcancel()
			if fErr == nil {
				addRoute(companionRoute{addr: fmt.Sprintf("127.0.0.1:%d", port)})
			}
		}
	}

	// Inspect live Channel 1 (EasyTier MyGo), Channel 2 (built-in EasyTier), and Channel 3
	// (LAN mDNS _mygo._tcp.local.) advertisements first.
	assistant, cachedAssistant := assistantRouteGroups(astSnap, b)
	builtin := a.builtinPhoneRoutes(b)
	var lanDiscRoutes []companionRoute
	if normalizePeerNodeID(b.NodeID, b.MeshHost) != "" {
		lanDiscRoutes = discoveredLANRoutes(a.peerDiscSnapshot(), b)
	}
	var livePort int
	livePortChanged := false
	for _, group := range [][]companionRoute{assistant, builtin, lanDiscRoutes} {
		for _, r := range group {
			if r.port > 0 && (livePort == 0 || livePort == b.Port) {
				livePort = r.port
			}
			if b.Port > 0 && r.port > 0 && r.port != b.Port {
				livePortChanged = true
			}
		}
	}

	addAssistantRoutes := func() {
		for _, r := range assistant {
			addRoute(r)
		}
	}

	addBuiltInCh2Routes := func(preferLiveOnly bool) {
		if !preferLiveOnly && len(builtin) == 0 && b.MeshHost != "" && b.Port > 0 {
			builtin = a.legacyBuiltinRoutes(ctx, b, len(routes) == 0 && normalizePeerNodeID(b.NodeID, b.MeshHost) == "")
		}
		for _, r := range builtin {
			if r.port > 0 {
				addRoute(r)
			}
		}
		if preferLiveOnly {
			return
		}
		if p := b.Port; p > 0 {
			for _, r := range builtin {
				host, _, _ := net.SplitHostPort(r.addr)
				r.addr, r.port = net.JoinHostPort(host, strconv.Itoa(p)), p
				addRoute(r)
			}
		}
	}

	// Build direct LAN and cached AdvertisedEndpoints lists (splitting fresh live-port vs stale ports).
	var lanPorts []int
	if livePort > 0 {
		lanPorts = append(lanPorts, livePort)
	}
	if b.Port > 0 && !slices.Contains(lanPorts, b.Port) {
		lanPorts = append(lanPorts, b.Port)
	}
	var lanHosts []string
	addLANHost := func(raw string) {
		if !mesh.IsSafeDirectLANIP(raw) {
			return
		}
		s := net.ParseIP(strings.TrimSpace(raw)).String()
		if !slices.Contains(lanHosts, s) {
			lanHosts = append(lanHosts, s)
		}
	}
	if st, ok := a.peerStatusFor(hash); ok {
		addLANHost(st.WifiIPv4)
	}
	addLANHost(b.LANHost)
	if r, ok := a.RememberedFor(hash); ok && r.Endpoint != "" {
		if h, _, err := net.SplitHostPort(r.Endpoint); err == nil {
			addLANHost(h)
		}
	}

	var syncedDirect []companionRoute
	var syncedOverlay []companionRoute
	var syncedBuiltin []companionRoute
	for _, ep := range mesh.SanitizeCachedEndpoints(b.AdvertisedEndpoints) {
		h, p, ok := mesh.NormalizeDirectTarget(ep)
		if !ok || p <= 0 {
			continue
		}
		if astSnap.MatchesOverlayEndpoint(ep) {
			// Preserve each matching path's scope and measurements even when the
			// same address is advertised on multiple networks.
			start := len(syncedOverlay)
			for _, group := range [][]companionRoute{assistant, cachedAssistant} {
				for _, r := range group {
					if routeHost(r.addr) == routeHost(ep) {
						r.addr, r.port = ep, p
						syncedOverlay = append(syncedOverlay, r)
					}
				}
			}
			if len(syncedOverlay) == start {
				syncedOverlay = append(syncedOverlay, companionRoute{addr: ep, network: astSnap.EndpointNetwork(ep), port: p, isMesh: true, viaAssistant: true})
			}
			continue
		}
		if a.builtinOwnsHost(h) {
			for _, r := range builtin {
				if routeHost(r.addr) == routeHost(ep) {
					r.addr, r.port = ep, p
					syncedBuiltin = append(syncedBuiltin, r)
				}
			}
			continue
		}
		syncedDirect = append(syncedDirect, companionRoute{
			addr:      net.JoinHostPort(h, strconv.Itoa(p)),
			port:      p,
			directLAN: net.ParseIP(h) != nil,
		})
	}

	addDirectLANAndSynced := func() {
		for _, r := range lanDiscRoutes {
			addRoute(r)
		}
		for _, p := range lanPorts {
			for _, h := range lanHosts {
				addRoute(companionRoute{
					addr:      net.JoinHostPort(h, strconv.Itoa(p)),
					port:      p,
					directLAN: true,
				})
			}
		}
		for _, r := range syncedDirect {
			addRoute(r)
		}
	}

	if livePortChanged {
		// Phone moved to a new dynamic port: prioritize live Channel 1, Channel 2, and live
		// Channel 3 LAN mDNS advertised dynamic ports ahead of stale cached b.Port / AdvertisedEndpoints!
		addAssistantRoutes()
		addBuiltInCh2Routes(true)
		for _, r := range lanDiscRoutes {
			addRoute(r)
		}
		addDirectLANAndSynced()
	} else {
		addDirectLANAndSynced()
		addAssistantRoutes()
	}
	addBuiltInCh2Routes(false)
	for _, r := range cachedAssistant {
		addRoute(r)
	}
	for _, r := range firstPerNetwork(syncedOverlay) {
		addRoute(r)
	}
	for _, r := range syncedBuiltin {
		addRoute(r)
	}

	// Legacy v0.3.4 reconciliation: if a remembered phone has not yet stored its unified 16-hex
	// NodeID and no direct match succeeded above, probe live Assistant phones with pinned TLS
	// certificate verification (VerifyConnection rejects mismatches before auth).
	if len(assistant) == 0 && len(cachedAssistant) == 0 && b.NodeID == "" && b.Fingerprint != "" {
		if astSnap.Enabled && astSnap.Available {
			for _, phone := range astSnap.Phones(a.deviceID()) {
				for _, target := range phone.Targets {
					p := phone.Port
					if _, pStr, sErr := net.SplitHostPort(target); sErr == nil {
						if parsed, aErr := strconv.Atoi(pStr); aErr == nil && parsed > 0 {
							p = parsed
						}
					}
					addRoute(companionRoute{
						addr: target, network: phone.NetworkID,
						port:         p,
						isMesh:       true,
						viaAssistant: true,
					})
				}
			}
		}
	}
	if len(routes) == 0 {
		return nil, errors.New(L.CompanionNoRoute())
	}
	return a.preferReadyRoutes(routes), nil
}

// isMeshRoute reports whether addr traverses an EasyTier MyGo overlay (forwarder or TUN peer) or
// an active built-in EasyTier loopback port forward.
func (a *App) isMeshRoute(addr string) bool {
	trimmed := strings.TrimSpace(addr)
	a.rt.coreMu.Lock()
	fwd := a.rt.assistantFwd
	a.rt.coreMu.Unlock()
	if fwd != nil && fwd.OwnsAddr(trimmed) {
		return true
	}
	host, portStr, err := net.SplitHostPort(trimmed)
	if err != nil {
		return false
	}
	if host != "127.0.0.1" {
		if a.assistantSnapshot().HasPeerIP(&net.TCPAddr{IP: net.ParseIP(host)}) {
			return true
		}
		return false
	}
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	for _, cfg := range a.rt.meshCfgs {
		for _, pf := range cfg.PortForwards {
			if fmt.Sprintf("%d", pf.LocalPort) == portStr {
				return true
			}
		}
	}
	return false
}

// findCompanion connects to hash's Companion over the first of companionRoutes that answers,
// trying again for up to 12 s while a new mesh forward settles.
// Returns: the connected client and the address that reached it.
// Side effects: saves the authenticated host and port for subsequent connections.
// Notes: Never aborts early on companion.ErrFingerprint while other candidate routes or ports
// remain untried (a stale cached port may now be occupied by another sibling app while the
// Companion moved to a fresh OS dynamic port).
func (a *App) findCompanion(ctx context.Context, hash string, b CompanionBinding, tok string) (*companion.Client, string, error) {
	c, addr, _, err := a.findCompanionRoute(ctx, hash, b, tok)
	return c, addr, err
}

// findCompanionRoute returns the authenticated path together with its materialized dial address.
func (a *App) findCompanionRoute(ctx context.Context, hash string, b CompanionBinding, tok string) (*companion.Client, string, companionRoute, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", companionRoute{}, err
	}
	if r, ok := a.RememberedFor(hash); ok && b.NodeID == "" {
		b.NodeID = r.NodeID
	}
	routes, _ := a.companionRoutes(ctx, hash, b)
	return a.dialCompanionRoutes(ctx, hash, b, tok, routes, true)
}

// findCompanionOnRoutes restricts authentication to the supplied candidates.
func (a *App) findCompanionOnRoutes(ctx context.Context, hash string, b CompanionBinding, tok string, routes []companionRoute) (*companion.Client, string, error) {
	c, addr, _, err := a.dialCompanionRoutes(ctx, hash, b, tok, routes, false)
	return c, addr, err
}

// dialCompanionRoutes tries distinct destinations before retrying settling forwards.
// Refresh at most once, including when every passive candidate failed its identity check.
func (a *App) dialCompanionRoutes(ctx context.Context, hash string, b CompanionBinding, tok string, routes []companionRoute, refresh bool) (*companion.Client, string, companionRoute, error) {
	return a.tryCompanionRoutes(ctx, hash, b, tok, routes, refresh, true)
}

// tryCompanionRoutes permits settling retries for interactive connections. Background
// checks try each scoped destination once and leave the next attempt to the scheduler.
func (a *App) tryCompanionRoutes(ctx context.Context, hash string, b CompanionBinding, tok string, routes []companionRoute, refresh, retry bool) (*companion.Client, string, companionRoute, error) {
	if b.Fingerprint == "" || strings.TrimSpace(tok) == "" {
		return nil, "", companionRoute{}, errors.New(L.CompanionNotPaired())
	}
	ctx, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	skipAddr := make(map[companionRoute]bool)
	var lastErr error
	var fpErr error
	var adbFPErr error
	for {
		tried := false
		for i, r := range routes {
			if ctx.Err() != nil {
				break
			}
			key := r.destination()
			if skipAddr[key] {
				continue
			}
			if !retry {
				skipAddr[key] = true
			}
			tried = true
			timeout := 2500 * time.Millisecond
			if r.directLAN {
				timeout = 1000 * time.Millisecond
			}
			// Reserve time for later networks and a fresh lookup on short health deadlines.
			if deadline, ok := ctx.Deadline(); ok {
				remaining := len(routes) - i
				if refresh {
					remaining += 2
				}
				timeout = min(timeout, max(350*time.Millisecond, time.Until(deadline)/time.Duration(remaining)))
			}
			dctx, cancel := context.WithTimeout(ctx, timeout)
			addr, dErr := a.routeAddress(dctx, r)
			if dErr != nil {
				cancel()
				lastErr = dErr
				continue
			}
			started := time.Now()
			c, dErr := companion.Dial(dctx, addr, tok, b.Fingerprint)
			cancel()
			if dErr == nil {
				if !a.noteActiveCompanionRoute(ctx, hash, b, r, c.PeerInfo().NodeID, c.PeerInfo().MeshHost) {
					_ = c.Close()
					skipAddr[key] = true
					lastErr = errors.New(L.CompanionNotPaired())
					continue
				}
				a.syncActiveCompanionEndpoints(ctx, hash, b, c.PeerInfo().AdvertisedEndpoints, started)
				a.mu.Lock()
				current := a.samePairingLocked(hash, b)
				a.mu.Unlock()
				if !current || ctx.Err() != nil {
					_ = c.Close()
					if err := ctx.Err(); err != nil {
						return nil, "", companionRoute{}, err
					}
					return nil, "", companionRoute{}, errors.New(L.CompanionNotPaired())
				}
				return c, addr, r, nil
			}
			if errors.Is(dErr, companion.ErrFingerprint) {
				// Never abort early while untried candidate routes/ports remain: another app
				// may now occupy a stale cached port while AndroFuse moved to a dynamic port.
				fpErr = dErr
				if !r.directLAN && !r.isMesh && r.port == 0 {
					adbFPErr = dErr
				}
				skipAddr[key] = true
				continue
			}
			// A DHCP address may belong to another host; skip it on subsequent retries.
			if r.directLAN {
				skipAddr[key] = true
			}
			lastErr = dErr
		}
		if refresh && ctx.Err() == nil {
			refresh = false
			if fresh := a.refreshPhoneRoutes(ctx, b, routes); len(fresh) > 0 {
				routes = append(fresh, routes...)
				continue
			}
		}
		anyRemaining := false
		for _, r := range routes {
			if !skipAddr[r.destination()] {
				anyRemaining = true
				break
			}
		}
		if !tried || !anyRemaining || ctx.Err() != nil {
			if ctx.Err() == context.Canceled {
				return nil, "", companionRoute{}, ctx.Err()
			}
			if adbFPErr != nil {
				return nil, "", companionRoute{}, adbFPErr
			}
			if lastErr != nil {
				return nil, "", companionRoute{}, lastErr
			}
			if fpErr != nil {
				return nil, "", companionRoute{}, fpErr
			}
			return nil, "", companionRoute{}, errors.New(L.CompanionNoRoute())
		}
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ChooseCompanionAPK lets the user pick a Companion installer when none ships next to the app.
// Side effects: opens the system file dialog off the UI thread; the choice is used by later
// PairCompanionOverADB calls of this run.
func (a *App) ChooseCompanionAPK() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  a.mainWindow(),
			Title:   L.CompanionChooseApk(),
			Filters: []mygo.FileFilter{{Name: "Android", Extensions: []string{"apk"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() {
			a.customAPK = paths[0]
			a.compNotice = L.CompanionApkChosen(filepath.Base(paths[0]))
		})
	}()
}

// companionPackage is the Companion's Android application id.
const companionPackage = "com.yuanzhe.androfuse"

// syncCompanions checks, once each time a phone comes online over adb (USB, Wi-Fi or an address
// typed in), that its Companion is current, paired and in the network (syncCompanion).
func (a *App) syncCompanions(devs []DiscoveredDevice) {
	online := map[string]bool{}
	var todo []DiscoveredDevice
	a.rt.coreMu.Lock()
	if a.rt.synced == nil {
		a.rt.synced = map[string]bool{}
	}
	for _, d := range devs {
		if d.HardwareHash == "" || !d.Probed || d.Target.State != "device" || isEmulator(d) {
			continue
		}
		online[d.HardwareHash] = true
		if !a.rt.synced[d.HardwareHash] {
			a.rt.synced[d.HardwareHash] = true
			todo = append(todo, d)
		}
	}
	for h := range a.rt.synced {
		if !online[h] {
			delete(a.rt.synced, h)
		}
	}
	a.rt.coreMu.Unlock()
	for _, d := range todo {
		go a.syncCompanion(d)
	}
}

// syncCompanion brings d's installed Companion up to date: it installs the bundled Companion
// over an older or different one, pairs with it when this computer has not (the code shows on
// both screens, as for a first pairing), and, once paired, hands it the pairing network again
// when the phone is not in it, and (re)starts the Enhanced mode daemon when it is not running or
// is outdated (dex.DaemonOutdated). A phone without the Companion is left alone here; the first
// connection offers to install it (firstConnect).
// Side effects: `adb install -r`, `am start` and dex.StartDaemon on the phone; may pair and hand
// over the network; failures go to Save logs only.
func (a *App) syncCompanion(d DiscoveredDevice) {
	client, _, err := a.ensureADBAndLeases()
	if err != nil {
		return
	}
	ctx, cancel := a.adbWorkContext(2 * time.Minute)
	defer cancel()
	serial, name := d.Target.Serial, a.phoneName(d)
	out, _ := client.Shell(ctx, serial, "pm path "+companionPackage)
	installed := ""
	for _, l := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(l), "package:"); ok && strings.HasSuffix(p, "/base.apk") {
			installed = p
		}
	}
	a.mu.Lock()
	apk := a.customAPK
	a.mu.Unlock()
	if apk == "" {
		apk = companionAPK()
	}
	current := installed != "" && (apk == "" || sameAPK(ctx, client, serial, installed, apk))
	a.update(func() {
		if a.compInstalled == nil {
			a.compInstalled = map[string]compInstall{}
		}
		a.compInstalled[d.HardwareHash] = compInstall{Installed: installed != "", Current: current}
	})
	if installed == "" {
		return
	}
	r, _ := a.RememberedFor(d.HardwareHash)
	if r.Companion == nil {
		if a.adoptMeshCompanion(ctx, client, d) {
			r, _ = a.RememberedFor(d.HardwareHash)
		}
	}
	if r.Companion == nil {
		a.PairCompanionOverADB(serial, name, a.pairNetworkName() != "") // also installs the bundled one
		return
	}
	if !current {
		a.updateCompanion(ctx, client, d.HardwareHash, serial, name, apk)
	}
	// Refresh an outdated UID 2000 daemon over ADB right away, before dialing the Companion
	// (which may still be restarting after `adb install -r`).
	startedDaemon := false
	if outdated, _ := dex.DaemonOutdated(ctx, client, serial); !current || outdated != "" {
		if dErr := dex.StartDaemon(ctx, client, serial, companionPackage); dErr != nil {
			_ = a.failed(L.FailCompanion(), dErr)
		} else {
			startedDaemon = true
		}
	}
	cfg, inNet := a.pairNetworkConfig()
	if current && !startedDaemon && a.recentCompanionReady(r, cfg.NetworkName, inNet) {
		return
	}
	tok, err := openSecret(r.Companion.SealedToken)
	if err != nil {
		return
	}
	var c *companion.Client
	attempts := 1
	if !current || startedDaemon {
		attempts = 6
	}
	for i := range attempts {
		c, _, err = a.findCompanion(ctx, d.HardwareHash, *r.Companion, string(tok))
		if err == nil || errors.Is(err, companion.ErrFingerprint) || i == attempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	if errors.Is(err, companion.ErrFingerprint) {
		// The Companion has a new identity (reinstalled, or a build before it kept one): pair again.
		a.PairCompanionOverADB(serial, name, a.pairNetworkName() != "")
		return
	}
	if err != nil {
		a.failed(L.FailCompanion(), err)
		return
	}
	defer c.Close()
	if peer := c.PeerInfo(); peer.CertFingerprint != "" || peer.NodeID != "" || peer.MeshHost != "" {
		a.update(func() {
			if ctx.Err() == nil && a.samePairingLocked(d.HardwareHash, *r.Companion) && a.mergeMeshRememberedLocked(d.HardwareHash, peer.CertFingerprint, peer.NodeID, peer.MeshHost) {
				a.saveDevicesLocked()
			}
		})
	}
	st, err := a.authenticatedStatus(ctx, r, c)
	if err == nil {
		a.update(func() {
			if ctx.Err() != nil || !a.samePairingLocked(d.HardwareHash, *r.Companion) {
				return
			}
			if a.peerStatus == nil {
				a.peerStatus = make(map[string]companion.DeviceStatus)
			}
			a.peerStatus[d.HardwareHash] = st
			if a.companionSeen == nil {
				a.companionSeen = make(map[string]time.Time)
			}
			a.companionSeen[d.HardwareHash] = time.Now()
			a.remembered[a.rememberedIndexLocked(d.HardwareHash)].schedule = healthSchedule{checked: a.companionSeen[d.HardwareHash]}
		})
	}
	// Start the daemon if none was running yet or its protocol is still behind this build.
	if err == nil && !startedDaemon && (!st.DaemonReady || st.DaemonProto < companion.DaemonProtoAppAudio) {
		if dErr := dex.StartDaemon(ctx, client, serial, companionPackage); dErr != nil {
			_ = a.failed(L.FailCompanion(), dErr)
		} else {
			startedDaemon = true
		}
	}
	if startedDaemon {
		for range 12 {
			if refreshed, gErr := a.authenticatedStatus(ctx, r, c); gErr == nil {
				st = refreshed
				a.update(func() {
					if ctx.Err() != nil || !a.samePairingLocked(d.HardwareHash, *r.Companion) {
						return
					}
					if a.peerStatus == nil {
						a.peerStatus = make(map[string]companion.DeviceStatus)
					}
					a.peerStatus[d.HardwareHash] = refreshed
				})
				if refreshed.DaemonReady && refreshed.DaemonProto >= companion.DaemonProtoAppAudio {
					break
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
	if err != nil || !inNet || (st.MeshRunning && st.MeshNetwork == cfg.NetworkName) {
		return
	}
	jr, err := c.JoinMesh(ctx, companion.MeshJoinRequest{NetworkName: cfg.NetworkName, NetworkSecret: cfg.NetworkSecret, Peers: peersForPhone(cfg), Label: a.pairNetworkName()})
	switch {
	case err != nil:
		a.failed(L.FailCompanion(), err)
	case jr.Message != "":
		a.failed(L.FailCompanion(), errors.New(jr.Message))
	default:
		a.notify(L.CompanionMeshJoined(name, a.pairNetworkName()))
	}
}

// sameAPK reports whether the phone's installed Companion at path is byte for byte the APK at
// local (adb installs a single APK unchanged as base.apk).
func sameAPK(ctx context.Context, client *adb.Client, serial, path, local string) bool {
	sum, err := apkDigest(local)
	if err != nil {
		return true // nothing to update from
	}
	out, err := client.Shell(ctx, serial, "sha256sum "+path)
	if err != nil {
		return true
	}
	remote, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	return strings.EqualFold(remote, sum)
}

// apkDigest streams the installer into the digest instead of retaining the full APK in memory.
func apkDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// compInstall is what the last check found of a phone's Companion: installed, and whether it is
// the one bundled with this AndroFuse.
type compInstall struct {
	Installed, Current bool
}

// updateCompanion installs apk over the Companion on serial and starts it again, keeping its
// pairings and settings (adb install -r keeps the app's data).
// Side effects: progress and failure show on hash's phone card; a notification when done.
func (a *App) updateCompanion(ctx context.Context, client *adb.Client, hash, serial, name, apk string) {
	a.setCardWork(hash, cardWork{Busy: L.CompanionUpdating(name)})
	out, err := client.Run(ctx, "-s", serial, "install", "-r", apk)
	if err != nil || !strings.Contains(out, "Success") {
		a.setCardWork(hash, cardWork{Note: a.failed(L.CompanionUpdateFailed(name), fmt.Errorf("install -r: %s %v", strings.TrimSpace(out), err))})
		return
	}
	_, _ = client.Shell(ctx, serial, "am start -n "+companionPackage+"/dev.mygo.MyGoActivity")
	a.setCardWork(hash, cardWork{})
	a.update(func() { a.compInstalled[hash] = compInstall{Installed: true, Current: true} })
	a.notify(L.CompanionUpdated(name))
}

// UpdateCompanion installs the bundled Companion over d's (the phone card's Update item).
func (a *App) UpdateCompanion(d DiscoveredDevice) {
	go func() {
		client, _, err := a.ensureADBAndLeases()
		if err != nil {
			return
		}
		a.mu.Lock()
		apk := a.customAPK
		a.mu.Unlock()
		if apk == "" {
			apk = companionAPK()
		}
		if apk == "" {
			a.setCardWork(d.HardwareHash, cardWork{Note: L.CompanionApkMissing()})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		a.updateCompanion(ctx, client, d.HardwareHash, d.Target.Serial, a.phoneName(d), apk)
	}()
}

func (a *App) localCompanionAPK() (path, shaHex string) {
	a.mu.Lock()
	apk := a.customAPK
	a.mu.Unlock()
	if apk == "" {
		apk = companionAPK()
	}
	if apk == "" {
		return "", ""
	}
	a.rt.coreMu.Lock()
	if a.rt.localAPKPath == apk && a.rt.localAPKHash != "" {
		h := a.rt.localAPKHash
		a.rt.coreMu.Unlock()
		return apk, h
	}
	a.rt.coreMu.Unlock()

	h, err := apkDigest(apk)
	if err != nil {
		return apk, ""
	}
	a.rt.coreMu.Lock()
	a.rt.localAPKPath = apk
	a.rt.localAPKHash = h
	a.rt.coreMu.Unlock()
	return apk, h
}

func (a *App) peerStatusFor(hash string) (companion.DeviceStatus, bool) {
	if hash == "" {
		return companion.DeviceStatus{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if st, ok := a.peerStatus[hash]; ok {
		return st, true
	}
	if a.compConnected && a.compHash == hash {
		return a.compStatus, true
	}
	return companion.DeviceStatus{}, false
}

func (a *App) hasOnlineADB(hash string) bool {
	if hash == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range a.devices {
		if (d.HardwareHash == hash || d.Target.DeviceHash == hash) && d.Target.State == "device" {
			return true
		}
	}
	return false
}

// hasUSBADB reports whether hash is online over a USB cable or an emulator transport.
func (a *App) hasUSBADB(hash string) bool {
	if hash == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range a.devices {
		if d.HardwareHash != hash && d.Target.DeviceHash != hash {
			continue
		}
		for _, tr := range d.Transports {
			if tr.State == "device" && (tr.Transport == adb.TransportUSB || tr.Transport == adb.TransportEmulator) {
				return true
			}
		}
		if d.Target.State == "device" && (d.Target.Transport == adb.TransportUSB || d.Target.Transport == adb.TransportEmulator) {
			return true
		}
	}
	return false
}

// mayUseWirelessADB allows the faster local route until a separate secure connection is verified.
func (a *App) mayUseWirelessADB(hash string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.secureRouteLocked(hash)
}

// secureRouteLocked expires stale route information and leaves explicit pairing available.
func (a *App) secureRouteLocked(hash string) bool {
	return a.prefs.SecureWiFi && !a.activate.Open && time.Since(a.independent[hash]) < 45*time.Second
}

// preferCompanion never displaces USB or treats pairing alone as proof of a working route.
func (a *App) preferCompanion(d DiscoveredDevice, hash string) bool {
	return (d.Target.Transport == adb.TransportTLSWiFi || d.Target.Transport == adb.TransportTCP) && !a.mayUseWirelessADB(hash)
}

// canRetireWireless keeps an active window, transfer, pairing or activation on its existing route.
func (a *App) canRetireWireless(hash string) bool {
	a.mu.Lock()
	busy := !a.prefs.SecureWiFi || a.quitting || a.pairingCancel != nil || a.activate.Open || a.addWizard.Open || a.sharing[hash].Busy || a.cardWork[hash].Busy != "" || a.micUplinkActive
	for key := range a.openingApps {
		if key.phone == hash {
			busy = true
		}
	}
	a.mu.Unlock()
	if busy {
		return false
	}
	for _, sw := range a.sessionsSorted() {
		sw.mu.Lock()
		busy = sw.spec.DeviceKey == hash && (sw.spec.Transport != transportLabel(adb.TransportUSB) || sw.switching || sw.reconnecting)
		sw.mu.Unlock()
		if busy {
			return false
		}
	}
	return true
}

// checkIndependentRoute learns the phone's LAN route and separately checks whether Wi-Fi ADB may be retired.
func (a *App) checkIndependentRoute(ctx context.Context, r RememberedDevice, tok string, st companion.DeviceStatus) {
	hash := r.HardwareHash
	if r.Companion == nil || r.Companion.Fingerprint == "" || st.WirelessADBPairPort > 0 {
		return
	}
	learn := st.WifiIPv4 != "" && st.WifiIPv4 != r.Companion.LANHost
	if !learn && (!a.canRetireWireless(hash) || !st.WirelessDebugOn && st.WirelessADBPort == 0 && !a.hasOnlineWirelessADB(hash)) {
		return
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	routes, err := a.companionRoutes(probe, hash, *r.Companion)
	if err != nil {
		return
	}
	a.verifyWirelessReplacement(probe, r, tok, routes)
}

// independentScreenReady checks whether the Companion can preserve app windows and isolated audio without ADB.
func independentScreenReady(st companion.DeviceStatus) bool {
	return st.DaemonReady && st.DaemonFDVerified && st.DaemonTrustedDisplay && st.DaemonProto >= companion.DaemonProtoAppAudio &&
		st.ScreenShareAllowed && (st.Permissions == nil || st.Permissions.ScreenShare) && st.WirelessADBPairPort == 0
}

// verifyWirelessReplacement verifies the phone's identity and service on that exact connection.
func (a *App) verifyWirelessReplacement(probe context.Context, r RememberedDevice, tok string, routes []companionRoute) {
	hash := r.HardwareHash
	a.mu.Lock()
	previous := a.independent[hash]
	a.mu.Unlock()
	for _, route := range routes {
		if probe.Err() != nil {
			return
		}
		if !route.directLAN && (!route.isMesh || !a.canRetireWireless(hash)) {
			continue
		}
		dctx, done := context.WithTimeout(probe, 1500*time.Millisecond)
		addr, err := a.routeAddress(dctx, route)
		if err != nil {
			done()
			continue
		}
		started := time.Now()
		c, err := companion.Dial(dctx, addr, tok, r.Companion.Fingerprint)
		if err != nil {
			done()
			continue
		}
		live, err := a.authenticatedStatus(dctx, r, c)
		done()
		peer := c.PeerInfo()
		if err == nil && live.AdvertisedEndpoints == nil {
			a.syncActiveCompanionEndpoints(probe, hash, *r.Companion, peer.AdvertisedEndpoints, started)
		}
		if err != nil || !matchesPhoneStatus(r, peer, live) || !a.noteActiveCompanionRoute(probe, hash, *r.Companion, route, peer.NodeID, peer.MeshHost) || !independentScreenReady(live) || !peer.Permissions.ScreenShare {
			c.Close()
			continue
		}
		a.retireOnVerifiedRoute(probe, r, c, live, previous)
		c.Close()
		return
	}
	a.mu.Lock()
	if probe.Err() == nil && previous == a.independent[hash] && a.samePairingLocked(hash, *r.Companion) {
		delete(a.independent, hash)
	}
	a.mu.Unlock()
}

// retireOnVerifiedRoute reuses the exact pinned, independent connection that supplied live.
// Recheck user intent and wireless work immediately before the optional shutdown (INV-07).
func (a *App) retireOnVerifiedRoute(ctx context.Context, r RememberedDevice, c *companion.Client, live companion.DeviceStatus, previous time.Time) {
	hash := r.HardwareHash
	if !a.canRetireWireless(hash) || !independentScreenReady(live) || !c.PeerInfo().Permissions.ScreenShare {
		return
	}
	a.mu.Lock()
	if ctx.Err() != nil || previous != a.independent[hash] || !a.samePairingLocked(hash, *r.Companion) || !a.prefs.SecureWiFi {
		a.mu.Unlock()
		return
	}
	if a.independent == nil {
		a.independent = make(map[string]time.Time)
	}
	stamp := time.Now()
	a.independent[hash] = stamp
	a.mu.Unlock()
	if !live.WirelessDebugOn {
		return
	}
	if a.canRetireWireless(hash) {
		if off, err := c.WirelessDebugOff(ctx); err == nil && off {
			a.RefreshDevices()
			return
		}
	}
	a.mu.Lock()
	if a.independent[hash] == stamp {
		delete(a.independent, hash)
	}
	a.mu.Unlock()
}

// maintDue rate limits repeated maintenance for the same device.
func (a *App) maintDue(hash string, cooldown time.Duration) bool {
	if hash == "" {
		return false
	}
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	if a.rt.maintTried == nil {
		a.rt.maintTried = map[string]time.Time{}
	}
	if time.Since(a.rt.maintTried[hash]) < cooldown {
		return false
	}
	a.rt.maintTried[hash] = time.Now()
	return true
}

// phoneNeedsAction decides whether a remembered paired phone needs the Companion APK updated or
// Enhanced mode activated/upgraded, from its reported Companion status.
func phoneNeedsAction(st companion.DeviceStatus, localHash string) (needsAPK, needsDaemon bool) {
	needsAPK = localHash != "" && st.AppBuildHash != "" && !strings.EqualFold(st.AppBuildHash, localHash)
	needsDaemon = !st.DaemonReady || st.DaemonProto < companion.DaemonProtoAppAudio
	return needsAPK, needsDaemon
}

// fetchCompanionApps populates the per-device app list and 96x96 PNG icons directly from
// Companion Enhanced mode (`apps.list`), requesting only icons missing from disk (`known_icons`)
// so Independent App Windows and the App Launcher Grid have real icons without ADB. With
// allIcons set it asks for every icon again, so a damaged icon cache is replaced. Run it through
// fetchApps, which keeps one fetch per phone.
// Returns: why no list arrived, or nil once the list is saved and shown.
func (a *App) fetchCompanionApps(hash string, b CompanionBinding, allIcons bool) error {
	tok, err := openSecret(b.SealedToken)
	if err != nil {
		return err
	}
	iconDir := a.deviceIconDir(hash)
	if iconDir != "" {
		_ = os.MkdirAll(iconDir, 0o755)
	}
	var knownIcons []string
	if !allIcons {
		knownIcons = existingCachedIconPackages(a.appsForDevice(hash), iconDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	c, _, err := a.findCompanion(ctx, hash, b, string(tok))
	if err != nil {
		return fmt.Errorf("reach Companion: %w", err)
	}
	list, err := c.ListAppsWithKnown(ctx, knownIcons)
	_ = c.Close()
	if err != nil {
		return fmt.Errorf("apps.list: %w", err)
	}
	if len(list) == 0 {
		return errors.New("apps.list: Enhanced mode returned no apps (is its daemon running?)")
	}

	apps := make([]adb.AppEntry, 0, len(list))
	decoded := make(map[string]*ui.Bitmap)
	decodedByPkg := make(map[string]*ui.Bitmap)
	for _, ap := range list {
		pkg := strings.TrimSpace(ap.Package)
		if pkg == "" || adb.IsNoisyAppPackage(pkg) {
			continue
		}
		label := strings.TrimSpace(ap.Label)
		if label == "" {
			label = pkg
		}
		entry := adb.AppEntry{
			Package:    pkg,
			Label:      label,
			System:     ap.System,
			Resizeable: ap.Resizeable,
		}
		if iconDir != "" {
			p := filepath.Join(iconDir, sanitizeIconPkg(pkg)+".png")
			if ap.IconB64 != "" {
				if rawPNG, dErr := base64.StdEncoding.DecodeString(ap.IconB64); dErr == nil && len(rawPNG) > 0 {
					_ = atomicfile.WriteFile(p, rawPNG)
				}
			}
			if info, sErr := os.Stat(p); sErr == nil && info.Size() > 0 {
				entry.IconPath = p
				if raw, rErr := os.ReadFile(p); rErr == nil {
					if bmp, bErr := ui.DecodeBitmap(raw); bErr == nil {
						decoded[p] = bmp
						decodedByPkg[pkg] = bmp
					}
				}
			}
		}
		apps = append(apps, entry)
	}
	if len(apps) == 0 {
		return errors.New("apps.list: every listed app was filtered out")
	}
	slices.SortFunc(apps, func(x, y adb.AppEntry) int {
		if d := strings.Compare(strings.ToLower(x.Label), strings.ToLower(y.Label)); d != 0 {
			return d
		}
		return strings.Compare(x.Package, y.Package)
	})
	a.saveDeviceApps(hash, apps)
	a.showApps(hash, apps, decoded)
	a.backfillSessionAppIcons(hash, decodedByPkg)
	return nil
}

func existingCachedIconPackages(cached []adb.AppEntry, iconDir string) []string {
	var known []string
	seen := make(map[string]bool)
	for _, ap := range cached {
		if ap.Package == "" || seen[ap.Package] {
			continue
		}
		path := ap.IconPath
		if path == "" && iconDir != "" {
			path = filepath.Join(iconDir, sanitizeIconPkg(ap.Package)+".png")
		}
		if path == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			seen[ap.Package] = true
			known = append(known, ap.Package)
		}
	}
	return known
}

func (a *App) backfillSessionAppIcons(devKey string, byPkg map[string]*ui.Bitmap) {
	if devKey == "" || len(byPkg) == 0 {
		return
	}
	a.mu.Lock()
	var dirty []*SessionWindow
	for _, sw := range a.sessions {
		sw.mu.Lock()
		if sw.spec.DeviceKey == devKey && sw.spec.Mode == SessionModeApp && sw.spec.AppIcon == nil {
			if bmp := byPkg[sw.spec.AppPackage]; bmp != nil {
				sw.spec.AppIcon = bmp
				dirty = append(dirty, sw)
			}
		}
		sw.mu.Unlock()
	}
	a.mu.Unlock()
	for _, sw := range dirty {
		sw.redraw()
	}
}

// companionStatusEqual reports whether two Companion status payloads carry the same UI-visible
// device state, ignoring Timestamp and sub-degree temperature jitter so idle health polls do not
// trigger redundant view refreshes.
func companionStatusEqual(x, y companion.DeviceStatus) bool {
	if (x.Permissions == nil) != (y.Permissions == nil) {
		return false
	}
	if x.Permissions != nil && *x.Permissions != *y.Permissions {
		return false
	}
	return x.BatteryPct == y.BatteryPct &&
		x.Charging == y.Charging &&
		int(math.Round(x.TempC)) == int(math.Round(y.TempC)) &&
		x.ThermalWarning == y.ThermalWarning &&
		x.NetworkType == y.NetworkType &&
		x.WifiIPv4 == y.WifiIPv4 &&
		x.ForegroundPackage == y.ForegroundPackage &&
		x.WirelessADBPort == y.WirelessADBPort &&
		x.WirelessADBPairPort == y.WirelessADBPairPort &&
		x.USBDebugOn == y.USBDebugOn &&
		x.WirelessDebugOn == y.WirelessDebugOn &&
		x.ADBTunnelAllowed == y.ADBTunnelAllowed &&
		x.ScreenShareAllowed == y.ScreenShareAllowed &&
		x.MeshNetwork == y.MeshNetwork &&
		x.MeshRunning == y.MeshRunning &&
		x.DaemonReady == y.DaemonReady &&
		x.DaemonPID == y.DaemonPID &&
		x.DaemonTrustedDisplay == y.DaemonTrustedDisplay &&
		x.DaemonFDVerified == y.DaemonFDVerified &&
		x.DaemonProto == y.DaemonProto &&
		x.AppVersion == y.AppVersion &&
		x.AppBuildHash == y.AppBuildHash &&
		x.CompanionPort == y.CompanionPort &&
		x.StandbyRunning == y.StandbyRunning
}

// checkCompanionHealthOnce updates one paired phone's capabilities, connectivity and shared data.
func (a *App) checkCompanionHealthOnce(ctx context.Context, r RememberedDevice) {
	h := a.beginHealth(ctx, r)
	if h == nil {
		return
	}
	a.runCompanionHealth(r, h)
}

// runCompanionHealth publishes only while this request owns the current pairing.
func (a *App) runCompanionHealth(r RememberedDevice, h *companionHealthCheck) {
	defer a.finishHealth(r, h)
	a.mu.Lock()
	sharing := a.sharing[r.HardwareHash]
	period := a.healthIntervalLocked(r)
	a.mu.Unlock()
	ctx := h.ctx
	tok, err := openSecret(r.Companion.SealedToken)
	if err != nil {
		return
	}
	dctx, dcancel := context.WithTimeout(ctx, 5*time.Second)
	binding := *r.Companion
	if binding.NodeID == "" {
		binding.NodeID = r.NodeID
	}
	routes, _ := a.companionRoutes(dctx, r.HardwareHash, binding)
	c, _, route, err := a.tryCompanionRoutes(dctx, r.HardwareHash, binding, string(tok), routes, period != trayHealth || len(routes) == 0, false)
	dcancel()
	var st companion.DeviceStatus
	sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
	defer scancel()
	if err == nil && c != nil {
		// Avoid blocking a hide, wake or shutdown behind a stalled status read.
		stop := context.AfterFunc(sctx, func() { _ = c.Close() })
		st, err = a.authenticatedStatus(sctx, r, c)
		if !stop() && err == nil {
			err = sctx.Err()
		}
	}
	if err != nil || c == nil {
		_ = c.Close()
		changed := false
		a.mu.Lock()
		if !errors.Is(err, context.Canceled) && a.healthCurrentLocked(r, h) {
			changed = a.failHealthLocked(r.HardwareHash)
		}
		a.mu.Unlock()
		if changed {
			a.refreshViews()
		}
		return
	}
	permissions := c.PeerInfo().Permissions
	if st.Permissions != nil {
		permissions = *st.Permissions
	}
	if !a.applyHealthPermissions(r, h, sharing, permissions) {
		_ = c.Close()
		return
	}
	// Refresh only for a user who requested notification sync for this phone.
	if permissions.Notifications && sharing.SyncNotices && sharing.watch == nil && !sharing.Busy && !c.PeerInfo().NoticeWatch {
		if items, readErr := c.Notifications(sctx); readErr == nil {
			a.update(func() {
				if !a.healthCurrentLocked(r, h) {
					return
				}
				v := a.sharing[r.HardwareHash]
				if v.SyncNotices && v.Generation == sharing.Generation && v.Revision == sharing.Revision && !v.Busy && !slices.Equal(items, v.Notices) {
					v.setNotices(items)
					v.Revision++
					a.sharing[r.HardwareHash] = v
				}
			})
		}
	}
	adopted := false
	defer func() {
		if !adopted {
			_ = c.Close()
		}
	}()
	current := false
	changed := false
	a.mu.Lock()
	current = a.healthCurrentLocked(r, h)
	if current {
		wasLive := !a.companionSeen[r.HardwareHash].IsZero() && time.Since(a.companionSeen[r.HardwareHash]) < visibleHealth+10*time.Second
		if a.companionSeen == nil {
			a.companionSeen = map[string]time.Time{}
		}
		a.companionSeen[r.HardwareHash] = time.Now()
		a.remembered[a.rememberedIndexLocked(r.HardwareHash)].schedule = healthSchedule{checked: a.companionSeen[r.HardwareHash]}
		if !independentScreenReady(st) {
			delete(a.independent, r.HardwareHash)
		}
		if a.peerStatus == nil {
			a.peerStatus = make(map[string]companion.DeviceStatus)
		}
		prev, hadPrev := a.peerStatus[r.HardwareHash]
		if !wasLive || !hadPrev || !companionStatusEqual(prev, st) {
			changed = true
		}
		a.peerStatus[r.HardwareHash] = st
		if a.compHash == r.HardwareHash {
			if !a.compConnected {
				changed = true
			}
			a.compConnected = true
			a.compStatus = st
		}
	}
	a.mu.Unlock()
	if !current || ctx.Err() != nil {
		return
	}
	if changed {
		a.refreshViews()
	}
	if !a.hasOnlineADB(r.HardwareHash) {
		a.followShortcut()
	}
	if (route.directLAN || route.isMesh) && independentScreenReady(st) && c.PeerInfo().Permissions.ScreenShare {
		a.retireOnVerifiedRoute(ctx, r, c, st, h.independent)
	} else if independentScreenReady(st) || st.WifiIPv4 != "" && st.WifiIPv4 != r.Companion.LANHost {
		a.checkIndependentRoute(ctx, r, string(tok), st)
	}
	if permissions.ScreenShare && period != trayHealth {
		a.ensurePhoneReady(r, st)
	}
	if permissions.Notifications && sharing.SyncNotices && sharing.watch == nil && ctx.Err() == nil {
		a.mu.Lock()
		st := a.sharing[r.HardwareHash]
		if st.Generation == sharing.Generation && !st.Busy {
			adopted = a.adoptNoticeWatchLocked(&st, r, c)
			if adopted {
				a.sharing[r.HardwareHash] = st
			}
		}
		a.mu.Unlock()
	}
}

// ensurePhoneReady schedules necessary maintenance while the phone is in use.
func (a *App) ensurePhoneReady(r RememberedDevice, st companion.DeviceStatus) {
	if st.DaemonReady && a.needsCompanionAppFetch(r.HardwareHash) {
		go a.fetchApps(r.HardwareHash, false)
	}
	a.mu.Lock()
	active := a.activate.Open && a.activate.Hash == r.HardwareHash && !a.activate.PairADBOnly
	a.mu.Unlock()
	if active && st.DaemonReady && st.DaemonProto >= companion.DaemonProtoAppAudio {
		a.update(func() {
			if !a.activate.Open || a.activate.Hash != r.HardwareHash || a.activate.PairADBOnly {
				return
			}
			a.activate.Done = true
			a.activate.Busy = false
			a.activate.Notice = ""
		})
	}
	apkPath, localHash := a.localCompanionAPK()
	needsAPK, needsDaemon := phoneNeedsAction(st, localHash)
	if apkPath == "" {
		needsAPK = false
	}
	if !needsAPK && !needsDaemon {
		return
	}
	direct := a.hasUSBADB(r.HardwareHash) || a.hasOnlineWirelessADB(r.HardwareHash) && a.mayUseWirelessADB(r.HardwareHash)
	canADB := direct || (needsDaemon && st.NetworkType == "wifi" && st.WirelessADBPort > 0 && !a.isADBAuthNeeded(r.HardwareHash))
	if !canADB {
		if needsAPK && st.DaemonReady && st.DaemonProto >= companion.DaemonProtoAV {
			// Enhanced mode runs without ADB: install the Companion APK update itself. A 40 MB
			// transfer is not repeated often when it fails (a slow relay, the phone going away).
			if a.maintDue(r.HardwareHash+"/apk", 30*time.Minute) {
				go a.updateCompanionViaDaemon(r, apkPath)
			}
		}
		return
	}
	if !a.maintDue(r.HardwareHash, 45*time.Second) {
		return
	}
	go func() {
		// The completed health reservation is canceled as soon as this method returns.
		// Bind maintenance to the runtime's ADB lifetime and revalidate the pairing.
		mctx, cancel := a.adbWorkContext(90 * time.Second)
		defer cancel()
		a.mu.Lock()
		period := a.healthIntervalLocked(r)
		allowed := period != 0 && period != trayHealth && a.samePairingLocked(r.HardwareHash, *r.Companion)
		a.mu.Unlock()
		if !allowed {
			return
		}
		client, _, err := a.ensureADBAndLeases()
		if err != nil {
			return
		}
		cand, ok := a.discoverAndConnectADB(mctx, r.HardwareHash, true)
		if !ok {
			if st.NetworkType == "wifi" && st.WirelessADBPort > 0 && st.WifiIPv4 != "" {
				if ans, _ := adb.ProbeADB(mctx, fmt.Sprintf("%s:%d", st.WifiIPv4, st.WirelessADBPort)); ans == adb.AnswerTLS {
					a.setADBAuthNeeded(r.HardwareHash, true)
				}
			}
			return
		}
		a.mu.Lock()
		current := mctx.Err() == nil && !a.quitting && !a.desktop.sleeping && a.samePairingLocked(r.HardwareHash, *r.Companion)
		a.mu.Unlock()
		if !current {
			return
		}
		a.setADBAuthNeeded(r.HardwareHash, false)
		a.bootstrapDaemonOverSerial(mctx, client, r, cand.Serial, apkPath, needsAPK, needsDaemon)
		a.RefreshDevices()
	}()
}

// updateCompanionViaDaemon installs this AndroFuse's Companion APK over r's through its running
// Enhanced mode daemon (`daemon.file` "apk"), which accepts only an update of the Companion's own
// package and signer; the phone restarts the Companion afterwards.
// Side effects: progress and failure show on r's card; a notification when it was handed over.
func (a *App) updateCompanionViaDaemon(r RememberedDevice, apkPath string) {
	name := r.displayName()
	a.setCardWork(r.HardwareHash, cardWork{Busy: L.CompanionUpdating(name)})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	d, err := a.reachDaemon(ctx, r.HardwareHash)
	if err == nil {
		d.close()
		err = a.sendDaemonFile(ctx, d, "apk", apkPath)
	}
	if err != nil {
		a.setCardWork(r.HardwareHash, cardWork{Note: a.failed(L.CompanionUpdateFailed(name), err)})
		return
	}
	a.setCardWork(r.HardwareHash, cardWork{})
	a.notify(L.CompanionUpdated(name))
}

// bootstrapDaemonOverSerial pushes any updated Companion APK, starts the UID 2000 Enhanced mode
// daemon via dex.StartDaemon and refreshes Companion status/apps without changing Wireless debugging.
func (a *App) bootstrapDaemonOverSerial(ctx context.Context, client *adb.Client, r RememberedDevice, serial, apkPath string, needsAPK, needsDaemon bool) bool {
	if needsAPK && apkPath != "" {
		a.updateCompanion(ctx, client, r.HardwareHash, serial, r.displayName(), apkPath)
	}
	daemonOK := !needsDaemon
	if needsDaemon || needsAPK {
		a.setCardWork(r.HardwareHash, cardWork{Busy: L.CardActivatingEnhanced(r.displayName())})
		dErr := dex.StartDaemon(ctx, client, serial, companionPackage)
		if dErr != nil {
			a.setCardWork(r.HardwareHash, cardWork{Note: a.failed(L.FailCompanion(), dErr)})
		} else {
			a.setCardWork(r.HardwareHash, cardWork{})
			daemonOK = a.waitDaemonReady(ctx, r)
		}
	}
	return daemonOK
}

// waitDaemonReady polls r's Companion for up to 10 s until the daemon just started handed it its
// Binder, then refreshes the phone's status and apps.
// Returns: whether Enhanced mode runs.
func (a *App) waitDaemonReady(ctx context.Context, r RememberedDevice) bool {
	if r.Companion == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for range 20 {
		wctx, wcancel := context.WithTimeout(ctx, 4*time.Second)
		d, err := a.reachDaemon(wctx, r.HardwareHash)
		wcancel()
		if err == nil {
			d.close()
			if d.st.DaemonReady && d.st.DaemonProto >= companion.DaemonProtoAppAudio {
				go a.fetchApps(r.HardwareHash, false)
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
	return false
}

// adoptMeshCompanion checks whether the ADB device d's installed Companion already trusts one of
// our provisional `mesh:*` bindings by dialing its local socket and verifying identity, merging
// the entries without requiring a second pairing prompt.
func (a *App) adoptMeshCompanion(ctx context.Context, client *adb.Client, d DiscoveredDevice) bool {
	var meshEntries []RememberedDevice
	for _, r := range a.rememberedList() {
		if strings.HasPrefix(r.HardwareHash, "mesh:") && r.Companion != nil {
			meshEntries = append(meshEntries, r)
		}
	}
	if len(meshEntries) == 0 {
		return false
	}
	port, err := client.ForwardPort(ctx, d.Target.Serial, 0, "localabstract:"+companion.LocalSocket)
	if err != nil {
		return false
	}
	defer func() { _ = client.RemoveForward(ctx, d.Target.Serial, port) }()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for _, m := range meshEntries {
		tok, err := openSecret(m.Companion.SealedToken)
		if err != nil {
			continue
		}
		dctx, dcancel := context.WithTimeout(ctx, 3*time.Second)
		started := time.Now()
		c, derr := companion.Dial(dctx, addr, string(tok), m.Companion.Fingerprint)
		dcancel()
		if derr == nil && c != nil {
			peer := c.PeerInfo()
			_ = c.Close()
			var identity phoneIdentity
			if !identity.addRemembered(m) || !identity.add(peer.NodeID) || !identity.addHost(peer.MeshHost) {
				continue
			}
			a.syncActiveCompanionEndpoints(ctx, m.HardwareHash, *m.Companion, peer.AdvertisedEndpoints, started)
			merged := false
			a.update(func() {
				if ctx.Err() == nil && a.samePairingLocked(m.HardwareHash, *m.Companion) && a.mergeMeshRememberedLocked(d.HardwareHash, m.Companion.Fingerprint, peer.NodeID, peer.MeshHost) {
					merged = true
					a.saveDevicesLocked()
				}
			})
			return merged
		}
	}
	return false
}

func (a *App) isADBAuthNeeded(hash string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.adbAuthNeeded != nil && a.adbAuthNeeded[hash]
}

func (a *App) setADBAuthNeeded(hash string, need bool) {
	if hash == "" {
		return
	}
	a.mu.Lock()
	if a.adbAuthNeeded == nil {
		a.adbAuthNeeded = make(map[string]bool)
	}
	if need {
		a.adbAuthNeeded[hash] = true
	} else {
		delete(a.adbAuthNeeded, hash)
	}
	a.mu.Unlock()
}

// EnsureEnhancedAndRun activates Enhanced mode (`dex.StartDaemon`) once when needed, then launches
// the requested mode (`openAsDeX`, `openAsApp`, or `openAsScreen`). If ADB can already connect,
// activation runs silently; otherwise it opens the live-polling Activation modal.
func (a *App) EnsureEnhancedAndRun(hash string, thenOpen int) {
	r, ok := a.RememberedFor(hash)
	if !ok {
		return
	}
	if st, has := a.peerStatusFor(hash); has && st.DaemonReady && st.DaemonTrustedDisplay && st.DaemonProto >= companion.DaemonProtoAppAudio {
		a.runAfterEnhanced(hash, thenOpen)
		return
	}
	name := r.displayName()
	a.setCardWork(hash, cardWork{Busy: L.CardActivatingEnhanced(name)})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		apkPath, localHash := a.localCompanionAPK()
		st, _ := a.peerStatusFor(hash)
		needsAPK := apkPath != "" && localHash != "" && st.AppBuildHash != "" && !strings.EqualFold(st.AppBuildHash, localHash)
		cand, found := a.discoverAndConnectADB(ctx, hash, false)
		if found {
			client, _, err := a.ensureADBAndLeases()
			if err == nil && a.bootstrapDaemonOverSerial(ctx, client, r, cand.Serial, apkPath, needsAPK, true) {
				a.setADBAuthNeeded(hash, false)
				a.setCardWork(hash, cardWork{})
				a.RefreshDevices()
				a.runAfterEnhanced(hash, thenOpen)
				return
			}
		}
		a.setCardWork(hash, cardWork{})
		a.OpenActivateModal(hash, thenOpen)
	}()
}

func (a *App) runAfterEnhanced(hash string, thenOpen int) {
	switch thenOpen {
	case openAsDeX:
		a.LaunchDaemonDesktop(hash, OpenDefault)
	case openAsApp:
		a.openPicker(openAsApp, hash)
	case openAsScreen:
		a.LaunchCompanionMirror(hash, OpenDefault)
	}
}
