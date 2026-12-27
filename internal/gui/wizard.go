package gui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-UI/forms"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// addWizardState holds the state of the guided "+ Add a phone" modal dialog.
type addWizardState struct {
	Open         bool
	Tab          int // 0 USB cable, 1 Same Wi-Fi, 2 Cross-network
	WifiPairCode string
	ManualOpen   bool
	Busy         bool
	Notice       string
	cancel       context.CancelFunc
}

// activateState holds the state of the guided one-time "Activate Enhanced mode" or manual
// "Pair Wireless debugging (ADB)" modal dialog.
type activateState struct {
	Open        bool
	Hash        string
	PairADBOnly bool
	AdvOpen     bool
	PairCode    string
	Busy        bool
	Notice      string
	Done        bool
	ThenOpen    int
	cancel      context.CancelFunc
}

// OpenAddWizard opens the guided "+ Add a phone" modal at tab (0 USB, 1 Same Wi-Fi, 2 Cross-network).
// Side effects: triggers a device/mDNS scan so nearby phones appear immediately.
func (a *App) OpenAddWizard(tab int) {
	a.update(func() {
		a.addWizard.Open = true
		if tab >= 0 && tab <= 2 {
			a.addWizard.Tab = tab
		}
		a.addWizard.Notice = ""
		a.searchOpen = false
		a.picker.Open = false
	})
	if a.mainWindow() != nil {
		a.Focus()
	}
	a.RefreshDevices()
}

// CloseAddWizard closes the "+ Add a phone" modal and cancels any in-flight Wi-Fi pairing.
func (a *App) CloseAddWizard() {
	a.mu.Lock()
	a.cancelWizardConnectLocked()
	cancel := a.addWizard.cancel
	a.addWizard.Open = false
	a.addWizard.Busy = false
	a.addWizard.Notice = ""
	a.addWizard.cancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.update(func() {})
}

// unpairedPairMDNSServices returns `_adb-tls-pairing._tcp` mDNS entries that are currently open
// on the local Wi-Fi network and not already connected as an online ADB device.
func (a *App) unpairedPairMDNSServices() []adb.MDNSService {
	a.mu.Lock()
	defer a.mu.Unlock()
	online := make(map[string]bool, len(a.devices))
	for _, d := range a.devices {
		if d.Target.State == "device" {
			online[d.HardwareHash] = true
		}
	}
	var out []adb.MDNSService
	for _, s := range a.mdnsServices {
		if !s.CanPair || s.Addr == "" {
			continue
		}
		if s.HardwareHash != "" && online[s.HardwareHash] {
			continue
		}
		out = append(out, s)
	}
	return out
}

func sameIPHost(aAddr, bAddr string) bool {
	ah := aAddr
	if h, _, err := net.SplitHostPort(aAddr); err == nil {
		ah = h
	}
	bh := bAddr
	if h, _, err := net.SplitHostPort(bAddr); err == nil {
		bh = h
	}
	return ah != "" && strings.EqualFold(ah, bh)
}

func hostFromAddr(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// PairWifiMDNS pairs with an auto-discovered `_adb-tls-pairing._tcp` phone on the local Wi-Fi
// using the 6-digit pairing code shown on the phone, then connects to its `_adb-tls-connect._tcp`
// port without asking the user to type any IP address or port.
// Side effects: closes the Add Phone modal and opens the connected phone screen once ready.
func (a *App) PairWifiMDNS(svc adb.MDNSService, rawCode string) {
	code := strings.ReplaceAll(strings.TrimSpace(rawCode), " ", "")
	if !validPairCode(code) {
		a.update(func() { a.addWizard.Notice = L.PairCodeError() })
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	a.mu.Lock()
	if a.addWizard.Busy {
		a.mu.Unlock()
		cancel()
		return
	}
	if a.addWizard.cancel != nil {
		a.addWizard.cancel()
	}
	a.addWizard.cancel = cancel
	a.addWizard.Busy = true
	a.addWizard.Notice = ""
	a.mu.Unlock()
	a.update(func() {})

	go func() {
		defer cancel()
		client, _, err := a.ensureADBAndLeases()
		if err != nil {
			a.update(func() {
				a.addWizard.Busy = false
				if errors.Is(err, adb.ErrNotFound) {
					a.addWizard.Notice = L.CheckToolsMissing()
					go a.InstallADB()
				} else {
					a.addWizard.Notice = a.failed(L.FailPair(), err)
				}
			})
			return
		}
		pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
		_, err = client.PairTLS(pctx, svc.Addr, code)
		pcancel()
		if err != nil {
			if ctx.Err() == nil {
				a.update(func() {
					a.addWizard.Busy = false
					a.addWizard.Notice = a.failed(L.FailPair(), err)
				})
			}
			return
		}
		// Locate the phone's `_adb-tls-connect._tcp` port via mDNS, polling briefly in case it
		// takes a second to advertise after pairing succeeds.
		var connectAddr string
		for i := 0; i < 6 && ctx.Err() == nil; i++ {
			svcs, _ := client.MDNSServices(ctx)
			for _, cs := range svcs {
				if !cs.CanConnect || cs.Addr == "" {
					continue
				}
				if (svc.HardwareHash != "" && cs.HardwareHash == svc.HardwareHash) || sameIPHost(cs.Addr, svc.Addr) {
					connectAddr = cs.Addr
					break
				}
			}
			if connectAddr != "" {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
		if connectAddr != "" {
			cctx, ccancel := context.WithTimeout(ctx, 12*time.Second)
			_, cerr := client.ConnectTLS(cctx, connectAddr, false)
			ccancel()
			if cerr == nil {
				a.update(func() {
					a.addWizard.Open = false
					a.addWizard.Busy = false
					a.addWizard.WifiPairCode = ""
					a.addWizard.Notice = ""
					a.addWizard.cancel = nil
				})
				a.afterConnect(connectAddr, openAsScreen)
				return
			}
		}
		serial, _, cerr := a.findAndConnect(ctx, hostFromAddr(svc.Addr), 0)
		if serial != "" {
			a.update(func() {
				a.addWizard.Open = false
				a.addWizard.Busy = false
				a.addWizard.WifiPairCode = ""
				a.addWizard.Notice = ""
				a.addWizard.cancel = nil
			})
			a.afterConnect(serial, openAsScreen)
			return
		}
		a.update(func() {
			a.addWizard.Busy = false
			a.addWizard.Notice = a.connectFailure(cerr)
		})
	}()
}

// OpenActivateModal opens the live-polling guided activation modal for Enhanced mode on hash,
// remembering thenOpen (`openAsDeX`, `openAsApp`, `openAsScreen`) to continue once ready.
// Side effects: starts background 2s polling of Companion status and USB/Wi-Fi ADB availability.
func (a *App) OpenActivateModal(hash string, thenOpen int) {
	a.openActivateFlow(hash, thenOpen, false)
}

func (a *App) openActivateFlow(hash string, thenOpen int, adbOnly bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	a.update(func() {
		if a.activate.cancel != nil {
			a.activate.cancel()
		}
		a.activate = activateState{
			Open:        true,
			Hash:        hash,
			PairADBOnly: adbOnly,
			ThenOpen:    thenOpen,
			cancel:      cancel,
		}
	})
	go a.startActivatePoll(ctx, hash)
}

func (a *App) hasOnlineWirelessADB(hash string) bool {
	if hash == "" || a.isADBAuthNeeded(hash) {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range a.devices {
		if d.HardwareHash != hash && d.Target.DeviceHash != hash {
			continue
		}
		for _, tr := range d.Transports {
			if tr.State == "device" && (tr.Transport == adb.TransportTLSWiFi || tr.Transport == adb.TransportTCP) {
				return true
			}
		}
	}
	return false
}

// CloseActivateModal closes the Enhanced mode activation modal and stops its background poll.
func (a *App) CloseActivateModal() {
	a.mu.Lock()
	cancel := a.activate.cancel
	a.activate.Open = false
	a.activate.PairADBOnly = false
	a.activate.AdvOpen = false
	a.activate.Busy = false
	a.activate.Notice = ""
	a.activate.cancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.update(func() {})
}

// startActivatePoll polls Companion status and ADB availability every 2 seconds while the
// Activation or Wireless debugging modal is open, automatically bootstrapping or marking paired
// as soon as USB or trusted Wi-Fi Debugging becomes reachable (`INV-07`).
func (a *App) startActivatePoll(ctx context.Context, hash string) {
	var nextScan time.Time
	poll := func() bool {
		a.mu.Lock()
		adbOnly := a.activate.PairADBOnly
		visible := a.desktop.changed == nil || a.desktopDemandLocked().interactive
		a.mu.Unlock()
		if !visible || ctx.Err() != nil {
			return false
		}
		// The device tracker handles arrivals. Avoid repeated full DeX, VM and LAN scans.
		if time.Now().After(nextScan) {
			a.scanDevices(ctx, true)
			nextScan = time.Now().Add(30 * time.Second)
		}
		r, ok := a.RememberedFor(hash)
		if !ok {
			return false
		}
		var st companion.DeviceStatus
		if r.Companion != nil {
			if tok, err := openSecret(r.Companion.SealedToken); err == nil {
				dctx, dcancel := context.WithTimeout(ctx, 4*time.Second)
				c, _, cerr := a.findCompanion(dctx, hash, *r.Companion, string(tok))
				dcancel()
				if cerr == nil && c != nil {
					sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
					if gst, serr := a.authenticatedStatus(sctx, r, c); serr == nil {
						st = gst
						a.mu.Lock()
						if a.peerStatus == nil {
							a.peerStatus = make(map[string]companion.DeviceStatus)
						}
						prev, had := a.peerStatus[hash]
						changed := !had || !companionStatusEqual(prev, gst)
						a.peerStatus[hash] = gst
						if a.compHash == hash {
							a.compStatus = gst
						}
						a.mu.Unlock()
						if changed {
							a.refreshViews()
						}
					}
					scancel()
					_ = c.Close()
				}
			}
		}
		if !adbOnly && st.DaemonReady && st.DaemonTrustedDisplay {
			a.update(func() {
				a.activate.Done = true
				a.activate.Busy = false
				a.activate.Notice = ""
			})
			return true
		}
		if adbOnly && a.hasOnlineWirelessADB(hash) {
			if r.Companion != nil && !st.DaemonReady {
				bctx, bcancel := context.WithTimeout(ctx, 12*time.Second)
				if cand, found := a.discoverAndConnectADB(bctx, hash, false); found {
					if client, _, err := a.ensureADBAndLeases(); err == nil {
						apkPath, localHash := a.localCompanionAPK()
						needsAPK := apkPath != "" && localHash != "" && st.AppBuildHash != "" && !strings.EqualFold(st.AppBuildHash, localHash)
						_ = a.bootstrapDaemonOverSerial(bctx, client, r, cand.Serial, apkPath, needsAPK, true)
					}
				}
				bcancel()
			}
			a.setADBAuthNeeded(hash, false)
			a.RefreshDevices()
			a.update(func() {
				a.activate.Done = true
				a.activate.Busy = false
				a.activate.Notice = ""
			})
			return true
		}
		onlineADB := a.hasOnlineADB(hash)
		if (!adbOnly && onlineADB) || (st.NetworkType == "wifi" && st.WirelessADBPort > 0 && !a.isADBAuthNeeded(hash)) {
			bctx, bcancel := context.WithTimeout(ctx, 18*time.Second)
			cand, found := a.discoverAndConnectADB(bctx, hash, false)
			if found {
				if adbOnly && !strings.Contains(cand.Serial, ":") {
					bcancel()
					return false
				}
				if client, _, err := a.ensureADBAndLeases(); err == nil {
					apkPath, localHash := a.localCompanionAPK()
					needsAPK := apkPath != "" && localHash != "" && st.AppBuildHash != "" && !strings.EqualFold(st.AppBuildHash, localHash)
					bootOK := adbOnly && r.Companion == nil
					if r.Companion != nil {
						bootOK = a.bootstrapDaemonOverSerial(bctx, client, r, cand.Serial, apkPath, needsAPK, !st.DaemonReady)
					}
					if bootOK || adbOnly {
						bcancel()
						a.setADBAuthNeeded(hash, false)
						a.RefreshDevices()
						a.update(func() {
							a.activate.Done = true
							a.activate.Busy = false
							a.activate.Notice = ""
						})
						return true
					}
				}
			}
			bcancel()
		}
		return false
	}
	if poll() {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
			if poll() {
				return
			}
		}
	}
}

// ActivatePairAndBootstrap pairs desktop ADB to the phone using the 6-digit Wireless debugging
// pairing code (either directly via LAN mDNS/Wi-Fi IP or tunneled through Companion when
// WirelessADBPairPort is reported), then starts the Enhanced mode daemon once (`dex.StartDaemon`)
// unless PairADBOnly is requested and Enhanced mode is already ready or absent.
func (a *App) ActivatePairAndBootstrap() {
	a.mu.Lock()
	if a.activate.Busy {
		a.mu.Unlock()
		return
	}
	hash := a.activate.Hash
	adbOnly := a.activate.PairADBOnly
	code := strings.ReplaceAll(strings.TrimSpace(a.activate.PairCode), " ", "")
	svcs := append([]adb.MDNSService(nil), a.mdnsServices...)
	a.mu.Unlock()
	if !validPairCode(code) {
		a.update(func() { a.activate.Notice = L.PairCodeError() })
		return
	}
	r, ok := a.RememberedFor(hash)
	if !ok {
		return
	}
	a.update(func() {
		a.activate.Busy = true
		a.activate.Notice = ""
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		client, _, err := a.ensureADBAndLeases()
		if err != nil {
			a.update(func() {
				a.activate.Busy = false
				if errors.Is(err, adb.ErrNotFound) {
					a.activate.Notice = L.CheckToolsMissing()
					go a.InstallADB()
				} else {
					a.activate.Notice = a.failed(L.FailPair(), err)
				}
			})
			return
		}
		st, _ := a.peerStatusFor(hash)
		var pairAddr string
		for _, s := range svcs {
			if s.CanPair && s.Addr != "" && ((s.HardwareHash != "" && s.HardwareHash == hash) || (st.WifiIPv4 != "" && sameIPHost(s.Addr, st.WifiIPv4))) {
				pairAddr = s.Addr
				break
			}
		}
		if pairAddr == "" {
			if unpaired := a.unpairedPairMDNSServices(); len(unpaired) == 1 {
				pairAddr = unpaired[0].Addr
			}
		}
		var pairErr error
		paired := false
		if pairAddr != "" {
			pctx, pcancel := context.WithTimeout(ctx, 12*time.Second)
			_, pairErr = client.PairTLS(pctx, pairAddr, code)
			pcancel()
			paired = pairErr == nil
		}
		if !paired && st.WirelessADBPairPort > 0 && st.WifiIPv4 != "" && st.NetworkType == "wifi" && !a.isMeshAddress(st.WifiIPv4) {
			directPair := net.JoinHostPort(st.WifiIPv4, strconv.Itoa(st.WirelessADBPairPort))
			pctx, pcancel := context.WithTimeout(ctx, 8*time.Second)
			_, pairErr = client.PairTLS(pctx, directPair, code)
			pcancel()
			if pairErr == nil {
				paired = true
				pairAddr = directPair
			}
		}
		// Fall back to tunneling the pairing port through Companion if direct LAN is blocked/unavailable.
		if !paired && st.WirelessADBPairPort > 0 && r.Companion != nil {
			if tok, serr := openSecret(r.Companion.SealedToken); serr == nil {
				c, compAddr, cerr := a.findCompanion(ctx, hash, *r.Companion, string(tok))
				if cerr == nil && c != nil {
					_ = c.Close()
					tctx, tcancel := context.WithCancel(ctx)
					localPair, terr := companion.ServeTunnels(tctx, compAddr, string(tok), r.Companion.Fingerprint, st.WirelessADBPairPort)
					if terr == nil {
						pctx, pcancel := context.WithTimeout(ctx, 12*time.Second)
						_, pairErr = client.PairTLS(pctx, localPair, code)
						pcancel()
						paired = pairErr == nil
					} else {
						pairErr = terr
					}
					tcancel()
				}
			}
		}
		if !paired {
			if pairErr == nil {
				pairErr = errors.New(L.WizardWifiNone())
			}
			a.update(func() {
				a.activate.Busy = false
				a.activate.Notice = a.failed(L.FailPair(), pairErr)
			})
			return
		}
		a.setADBAuthNeeded(hash, false)
		cand, found := a.discoverAndConnectADB(ctx, hash, true)
		if !found && pairAddr != "" {
			host := hostFromAddr(pairAddr)
			for i := 0; i < 3 && ctx.Err() == nil && !found; i++ {
				curSvcs, _ := client.MDNSServices(ctx)
				for _, cs := range curSvcs {
					if cs.CanConnect && cs.Addr != "" && ((cs.HardwareHash != "" && cs.HardwareHash == hash) || sameIPHost(cs.Addr, pairAddr)) {
						cctx, ccancel := context.WithTimeout(ctx, 8*time.Second)
						_, cerr := client.ConnectTLS(cctx, cs.Addr, false)
						ccancel()
						if cerr == nil {
							a.noteWirelessEndpoint(hash, cs.Addr)
							cand = adb.Device{Serial: cs.Addr, State: "device", Transport: adb.TransportTLSWiFi, DeviceHash: hash}
							found = true
							break
						}
					}
				}
				if !found {
					time.Sleep(700 * time.Millisecond)
				}
			}
			if !found && host != "" && !strings.HasPrefix(host, "127.") {
				if ser, _, cerr := a.findAndConnect(ctx, host, 0); cerr == nil && ser != "" {
					a.noteWirelessEndpoint(hash, ser)
					cand = adb.Device{Serial: ser, State: "device", Transport: adb.TransportTLSWiFi, DeviceHash: hash}
					found = true
				}
			}
		}
		if !found {
			a.update(func() {
				a.activate.Busy = false
				a.activate.Notice = L.ConnectNoAnswerHint()
			})
			return
		}
		if adbOnly && (r.Companion == nil || (st.DaemonReady && st.DaemonTrustedDisplay)) {
			a.RefreshDevices()
			a.update(func() {
				a.activate.Done = true
				a.activate.Busy = false
				a.activate.Notice = ""
			})
			return
		}
		apkPath, localHash := a.localCompanionAPK()
		needsAPK := apkPath != "" && localHash != "" && st.AppBuildHash != "" && !strings.EqualFold(st.AppBuildHash, localHash)
		if r.Companion != nil && !a.bootstrapDaemonOverSerial(ctx, client, r, cand.Serial, apkPath, needsAPK, !st.DaemonReady) && !adbOnly {
			a.update(func() {
				a.activate.Busy = false
				a.activate.Notice = L.FailDeX()
			})
			return
		}
		a.RefreshDevices()
		a.update(func() {
			a.activate.Done = true
			a.activate.Busy = false
			a.activate.Notice = ""
		})
	}()
}

// addWizardModal renders the guided "+ Add a phone" 3-tab modal dialog while keeping its
// ScrollView and active pairing inputs mounted across background refreshes.
func (a *App) addWizardModal(rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	a.mu.Lock()
	open := a.addWizard.Open
	a.mu.Unlock()
	if !open {
		return
	}
	k := tok()

	forms.FormDialog(ui.NewSignal(true), a.CloseAddWizard, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.28)), style.Align(style.Center), style.Justify(style.Center))
		panel.Style(dialogSize(580), style.Radius(cardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 18, Blur: 48, Color: paneShadow}), style.Overflow(style.Clip))

		// Header
		ui.Row().Key("wiz-head").Style(style.Width(style.Fill), style.Padding(18, 22, 14, 22), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(L.WizardTitle()).Style(style.FontWeight(style.Bold), style.FontSize(sizeTitle))
				ui.Text(L.WizardSubtitle()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
			})
			iconBtn("wiz-close", winClose, L.PaneClose(), false).OnClick(func() {
				a.CloseAddWizard()
			})
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))

		scrolls.Track(ui.ScrollView().Key("wiz-scroll").Style(style.Grow(1), style.Width(style.Fill), style.Padding(18, 22)), "wiz-scroll").Children(func() {
			ui.Column().Key("wiz-body").Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
				tabSig := a.selection(&a.addWizard.Tab)
				forms.Choices("wiz-tabs", L.WizardTitle(), tabSig, []string{L.WizardTabUSB(), L.WizardTabWifi(), L.WizardTabMesh()}, func(int) {})

				ui.DynamicOn(tabSig.Get, func(tab int) {
					switch tab {
					case 0:
						ui.Dynamic(func() { rev.Get(); a.wizardUSBTab(k) })
					case 1:
						a.wizardWifiTab(k, rev)
					default:
						ui.Dynamic(func() { rev.Get(); a.wizardMeshTab(k) })
					}
				})

				ui.DynamicOn(func() string {
					rev.Get()
					a.mu.Lock()
					defer a.mu.Unlock()
					return a.addWizard.Notice
				}, func(notice string) {
					if notice != "" {
						ui.Text(notice).Key("wiz-notice").Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
					}
				})

				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))

				ui.Collapsible(L.WizardAdvancedTitle(), a.toggleValue(&a.addWizard.ManualOpen), func() {
					a.connectAdvancedBody(k, rev)
				}).Key("wiz-adv")
			})
		})
	})
}

func (a *App) wizardStepRow(k tokens, key string, num int, title, sub string) {
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Padding(4, 0), style.Gap(gap), style.Align(style.Start)).Children(func() {

		ui.Box().Style(style.Width(24), style.Height(24), style.Radius(12), style.Background(k.brandSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {

			ui.Textf("%d", num).Style(style.FontWeight(style.Bold), style.FontSize(sizeSmall), style.TextColor(k.brandSoftText), style.FontFeatures("tnum"))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))

			ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
		})
	})
}

func (a *App) wizardUSBTab(k tokens) {

	ui.Text(L.WizardTabUSBSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
	a.wizardStepRow(k, "wiz-usb-1", 1, L.WizardUSBStep1Title(), L.WizardUSBStep1Sub())
	a.wizardStepRow(k, "wiz-usb-2", 2, L.WizardUSBStep2Title(), L.WizardUSBStep2Sub())
	a.wizardStepRow(k, "wiz-usb-3", 3, L.WizardUSBStep3Title(), L.WizardUSBStep3Sub())

	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	a.mu.Unlock()
	usbReady := false
	for _, d := range devs {
		if d.Target.Transport == adb.TransportUSB && d.Target.State == "device" {
			usbReady = true
			break
		}
	}
	ui.Row().Key("wiz-usb-stat").Style(style.Width(style.Fill), style.Padding(8, 2, 0, 2), style.Gap(8), style.Align(style.Center)).Children(func() {
		if usbReady {

			ui.Icon(iconCheck).Style(style.Width(16), style.Height(16), style.TextColor(k.goodText))

			ui.Text(L.CheckOK()).Style(style.FontWeight(style.Bold), style.FontSize(sizeSmall), style.TextColor(k.goodText))
		} else {
			ui.Spinner().Style(style.Width(16), style.Height(16))

			ui.Text(L.WizardUSBWaiting()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.Grow(1))
			ui.Button(L.DevicesRefresh()).Key("wiz-usb-ref").OnClick(func() {
				a.RefreshDevices()
			})
		}
	})
}

func (a *App) wizardWifiTab(k tokens, rev *ui.Signal[uint64]) {
	ui.Text(L.WizardTabWifiSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
	a.wizardStepRow(k, "wiz-wifi-1", 1, L.WizardWifiStep1Title(), L.WizardWifiStep1Sub())

	type wifiPairKey struct {
		addrs    string
		lanPeers string
		busy     bool
	}
	ui.DynamicOn(func() wifiPairKey {
		rev.Get()
		svcs := a.unpairedPairMDNSServices()
		addrs := make([]string, len(svcs))
		for i, s := range svcs {
			addrs[i] = s.Addr
		}
		var lanIDs []string
		for _, p := range a.othersInNetworks() {
			if p.DirectLAN {
				lanIDs = append(lanIDs, p.NodeID+":"+strconv.Itoa(int(p.Port)))
			}
		}
		a.mu.Lock()
		busy := a.addWizard.Busy
		a.mu.Unlock()
		return wifiPairKey{addrs: strings.Join(addrs, ","), lanPeers: strings.Join(lanIDs, ","), busy: busy}
	}, func(wk wifiPairKey) {
		c := ui.Current()
		svcs := a.unpairedPairMDNSServices()
		var lanCompanions []networkPhone
		for _, p := range a.othersInNetworks() {
			if p.DirectLAN {
				lanCompanions = append(lanCompanions, p)
			}
		}
		for _, p := range lanCompanions {
			p := p
			devID := p.NodeID
			formattedID := mesh.FormatNodeID(devID)
			key := "wiz-lan-p-" + devID
			meta := wayWords(true, p.Latency)
			if formattedID != "" {
				meta = formattedID + " · " + meta
			}
			ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(8), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(k.brand)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
					phoneAvatar(avatarSmall, phoneLogo(p.Name), nil, p.Name)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(p.Name).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.SingleLine(true))
							pill(key+"-net", L.NetChannelLAN(), k.brandSoft, k.brandSoftText)
						})
						ui.Text(meta).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Font("monospace"), style.FontFeatures("tnum"), style.SingleLine(true))
					})
					if formattedID != "" {
						ui.Button(L.ActionCopyID()).Key(key + "-copy").OnClick(func() {
							c.WriteClipboard(formattedID)
							c.Toast(L.Copied())
						})
					}
					ui.PrimaryButton(L.NetworkPairConnect()).Key(key + "-pair").OnClick(func() {
						a.PairMeshPhone(p)
					})
				})
				a.cardWorkLine(k, key, "net:"+devID)
			})
		}
		if len(svcs) == 0 && len(lanCompanions) == 0 {
			ui.Row().Key("wiz-wifi-none").Style(style.Width(style.Fill), style.Padding(14), style.Gap(10), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center)).Children(func() {
				ui.Spinner().Style(style.Width(16), style.Height(16))
				ui.Text(L.WizardWifiNone()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.Grow(1))
				ui.Button(L.DevicesRefresh()).Key("wiz-wifi-scan").OnClick(func() {
					a.RefreshDevices()
				})
			})
			return
		}

		for i, s := range svcs {
			s := s
			key := fmt.Sprintf("wiz-mdns-%d", i)
			ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(14), style.Gap(10), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(k.brand)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(iconWifi).Style(style.Width(18), style.Height(18), style.TextColor(k.brand))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						ui.Text(L.HomeDiscoveredSameWifi()).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))
						ui.Text(L.WizardWifiPairFound()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
					})
				})
				pin := a.draft(&a.addWizard.WifiPairCode)
				ui.Row().Key(key+"-in").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {

					in := ui.TextInput(pin)
					in.Label(L.PairCodeLabel()).Placeholder(L.PairCodeLabel()).Key(key+"-code").Style(style.Grow(1), style.MinWidth(0))
					valid := func() bool { return validPairCode(strings.ReplaceAll(strings.TrimSpace(pin.Get()), " ", "")) }
					in.OnSubmit(func() {
						if valid() && !wk.busy {
							a.PairWifiMDNS(s, pin.Peek())
						}
					})
					ui.PrimaryButton(L.PairAndConnect()).Key(key + "-go").Disabled(func() bool { return wk.busy || !valid() }).OnClick(func() {
						a.PairWifiMDNS(s, pin.Peek())
					})
				})
				ui.Show(func() bool {
					return pin.Get() != "" && !validPairCode(strings.ReplaceAll(strings.TrimSpace(pin.Get()), " ", ""))
				}, func() { ui.Text(L.PairCodeError()).Style(style.TextColor(k.warnText)) })
			})
		}
	})
}

func (a *App) wizardMeshTab(k tokens) {

	ui.Text(L.WizardTabMeshSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
	a.wizardStepRow(k, "wiz-mesh-1", 1, L.WizardMeshStep1Title(), L.WizardMeshStep1Sub())
	peers := a.othersInNetworks()
	ast := a.assistantSnapshot()
	hasNets := len(a.networks()) > 0 || (ast.Enabled && ast.Available && len(ast.SharedNetworks) > 0)

	if len(peers) == 0 {
		ui.Column().Key("wiz-mesh-empty").Style(style.Width(style.Fill), style.Padding(14), style.Gap(10), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			msg := L.WizardMeshNone()
			if !hasNets {
				msg = L.WizardMeshNeedNet()
			}

			ui.Text(msg).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Button(L.WizardOpenNetSettings()).Key("wiz-mesh-net").OnClick(func() {
					a.CloseAddWizard()
					a.openSettings(setNetwork)
				})
			})
		})
		return
	}

	c := ui.Current()
	for _, p := range peers {
		p := p
		devID := p.NodeID
		if devID == "" {
			_, devID, _, _ = mesh.ParseHostname(p.Peer)
		}
		formattedID := mesh.FormatNodeID(devID)
		key := "wiz-mesh-p-" + p.Peer
		if devID != "" {
			key = "wiz-mesh-p-" + devID
		}
		meta := wayWords(p.Direct, p.Latency)
		if formattedID != "" {
			meta = formattedID + " · " + meta
		}
		ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(8), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
				phoneAvatar(avatarSmall, phoneLogo(p.Name), nil, p.Name)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Text(p.Name).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.SingleLine(true))
						if p.Network != "" {
							pill(key+"-net", p.Network, k.brandSoft, k.brandSoftText)
						}
					})
					ui.Text(meta).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Font("monospace"), style.FontFeatures("tnum"), style.SingleLine(true))
				})
				if formattedID != "" {
					ui.Button(L.ActionCopyID()).Key(key + "-copy").OnClick(func() {
						c.WriteClipboard(formattedID)
						c.Toast(L.Copied())
					})
				}
				ui.PrimaryButton(L.NetworkPairConnect()).Key(key + "-pair").OnClick(func() {
					a.PairMeshPhone(p)
				})
			})
			a.cardWorkLine(k, key, "net:"+devID)
		})
	}
}

// activateModal renders the guided one-time "Activate Enhanced mode" or manual
// "Pair Wireless debugging (ADB)" dialog with live status chips while keeping its ScrollView and
// pairing-code input mounted across the 2 s status polls.
func (a *App) activateModal(rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	a.mu.Lock()
	act := a.activate
	a.mu.Unlock()
	if !act.Open {
		return
	}
	r, ok := a.RememberedFor(act.Hash)
	if !ok {
		return
	}

	k := tok()
	name := r.displayName()
	adbOnly := act.PairADBOnly
	hash := act.Hash
	thenOpen := act.ThenOpen
	title, sub := L.ActivateTitle(name), L.ActivateSub()
	if adbOnly {
		title, sub = L.PairADBModalTitle(name), L.PairADBModalSub()
	}

	forms.FormDialog(ui.NewSignal(true), a.CloseActivateModal, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.28)), style.Align(style.Center), style.Justify(style.Center))
		panel.Style(dialogSize(560), style.Radius(cardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 18, Blur: 48, Color: paneShadow}), style.Overflow(style.Clip))

		ui.Row().Key("act-head").Style(style.Width(style.Fill), style.Padding(18, 22, 14, 22), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeTitle))
				ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
			})
			iconBtn("act-close", winClose, L.PaneClose(), false).OnClick(func() {
				a.CloseActivateModal()
			})
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))

		scrolls.Track(ui.ScrollView().Key("act-scroll").Style(style.Grow(1), style.Width(style.Fill), style.Padding(18, 22)), "act-scroll").Children(func() {
			ui.Column().Key("act-body").Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
				type chipsKey struct {
					done       bool
					hasSt      bool
					wifi       bool
					wirelessOn bool
					hasPairWin bool
				}
				ui.DynamicOn(func() chipsKey {
					rev.Get()
					a.mu.Lock()
					done := a.activate.Done
					svcs := append([]adb.MDNSService(nil), a.mdnsServices...)
					a.mu.Unlock()
					if done {
						return chipsKey{done: true}
					}
					st, hasSt := a.peerStatusFor(hash)
					hasPairWin := hasSt && st.WirelessADBPairPort > 0
					if !hasPairWin {
						for _, s := range svcs {
							if s.CanPair && ((s.HardwareHash != "" && s.HardwareHash == hash) || (hasSt && sameIPHost(s.Addr, st.WifiIPv4))) {
								hasPairWin = true
								break
							}
						}
					}
					return chipsKey{
						hasSt:      hasSt,
						wifi:       hasSt && st.NetworkType == "wifi",
						wirelessOn: hasSt && (st.WirelessDebugOn || st.WirelessADBPort > 0),
						hasPairWin: hasPairWin,
					}
				}, func(ck chipsKey) {
					if ck.done {
						return
					}
					ui.Row().Key("act-chips").Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true)).Children(func() {
						if ck.hasSt {
							if ck.wifi {
								pill("act-net-chip", L.ChipWifiOn(), k.good.Alpha(0.14), k.goodText)
							} else {
								pill("act-net-chip", L.ChipCellularOn(), k.warn.Alpha(0.16), k.warnText)
							}
							if ck.wirelessOn {
								pill("act-adb-chip", L.ChipWirelessADBOn(), k.good.Alpha(0.14), k.goodText)
							} else {
								pill("act-adb-chip", L.ChipWirelessADBOff(), k.sunk, k.text2)
							}
						}
						if ck.hasPairWin {
							pill("act-pair-chip", L.ChipPairWindowFound(), k.brandSoft, k.brandSoftText)
						}
					})
				})

				type bodyModeKey struct {
					mode int // 0 done, 1 cellular, 2 wifiPair, 3 usbFirst
					busy bool
				}
				ui.DynamicOn(func() bodyModeKey {
					rev.Get()
					a.mu.Lock()
					done, busy := a.activate.Done, a.activate.Busy
					a.mu.Unlock()
					if done {
						return bodyModeKey{mode: 0}
					}
					st, hasSt := a.peerStatusFor(hash)
					wirelessOn := hasSt && (st.WirelessDebugOn || st.WirelessADBPort > 0 || st.WirelessADBPairPort > 0)
					switch {
					case hasSt && st.NetworkType != "wifi":
						return bodyModeKey{mode: 1, busy: busy}
					case adbOnly || !hasSt || wirelessOn:
						return bodyModeKey{mode: 2, busy: busy}
					default:
						return bodyModeKey{mode: 3, busy: busy}
					}
				}, func(bk bodyModeKey) {
					switch bk.mode {
					case 0:
						doneTitle, doneSub, btnLabel := L.ActivateDoneTitle(), L.ActivateDoneSub(), L.ActivateOpenNow()
						if adbOnly {
							doneTitle, doneSub, btnLabel = L.PairADBDoneTitle(), L.PairADBDoneSub(), L.ActionDone()
						}
						ui.Column().Key("act-done").Style(style.Width(style.Fill), style.Padding(16), style.Gap(10), style.Radius(radiusMD), style.Background(k.good.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(k.good)).Children(func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Icon(iconCheck).Style(style.Width(18), style.Height(18), style.TextColor(k.goodText))
								ui.Text(doneTitle).Style(style.FontWeight(style.Bold), style.FontSize(sizeHeading), style.TextColor(k.goodText))
							})
							ui.Text(doneSub).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
							ui.Row().Style(style.Padding(4, 0, 0, 0), style.Gap(8)).Children(func() {
								ui.PrimaryButton(btnLabel).Key("act-cont").OnClick(func() {
									a.CloseActivateModal()
									if !adbOnly {
										a.runAfterEnhanced(hash, thenOpen)
									}
								})
							})
						})
					case 1:
						ui.Column().Key("act-cell").Style(style.Width(style.Fill), style.Padding(14), style.Gap(6), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
							ui.Text(L.ActivateCellularTitle()).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))
							ui.Text(L.ActivateCellularBody()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
						})
						if !adbOnly {
							a.wizardStepRow(k, "act-cell-usb", 1, L.WizardUSBStep1Title(), L.ActivateUSBSub())
							a.wizardStepRow(k, "act-cell-wifi", 2, L.ActivateWifiOffOptionA(), L.ActivateWifiOffOptionASub())
						} else {
							a.wizardStepRow(k, "act-cell-wifi", 1, L.ActivateWifiOffOptionA(), L.ActivateWifiOffOptionASub())
						}
					case 2:
						stepTitle, stepSub, btnText := L.ActivateWifiPairStep1(), L.ActivateWifiPairStep1Sub(), L.ActivateWifiPairBtn()
						if adbOnly {
							stepTitle, stepSub, btnText = L.WizardWifiStep1Title(), L.WizardWifiStep1Sub(), L.PairADBModalBtn()
						}
						a.wizardStepRow(k, "act-w-1", 1, stepTitle, stepSub)
						ui.Column().Key("act-w-pair").Style(style.Width(style.Fill), style.Padding(14), style.Gap(8), style.Radius(radiusMD), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
							ui.Text(L.ActivateWifiPairStep2()).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))
							ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
								pin := a.draft(&a.activate.PairCode)
								in := ui.TextInput(pin)
								in.Label(L.PairCodeLabel()).Placeholder("123456").Key("act-code").Style(style.Grow(1), style.MinWidth(0))
								valid := func() bool { return validPairCode(strings.ReplaceAll(strings.TrimSpace(pin.Get()), " ", "")) }
								in.OnSubmit(func() {
									if valid() && !bk.busy {
										a.ActivatePairAndBootstrap()
									}
								})
								ui.PrimaryButton(btnText).Key("act-go").Disabled(func() bool { return bk.busy || !valid() }).OnClick(func() {
									a.ActivatePairAndBootstrap()
								})
							})
						})
						if !adbOnly {
							a.wizardStepRow(k, "act-w-usb", 2, L.ActivateOptionUSBBrief(), L.ActivateUSBSub())
						}
					default:
						// USB first: it needs nothing left open on the phone afterwards.
						a.wizardStepRow(k, "act-off-1", 1, L.WizardUSBStep1Title(), L.ActivateUSBSub())
						a.wizardStepRow(k, "act-off-2", 2, L.ActivateWifiOffOptionA(), L.ActivateWifiOffOptionASub())
					}
				})

				ui.DynamicOn(func() bool {
					rev.Get()
					a.mu.Lock()
					defer a.mu.Unlock()
					return a.activate.Done
				}, func(done bool) {
					if done {
						return
					}
					if adbOnly {
						ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
						ui.Collapsible(L.WizardAdvancedTitle(), a.toggleValue(&a.activate.AdvOpen), func() {
							a.connectAdvancedBody(k, rev)
						}).Key("act-adv")
					}
					ui.DynamicOn(func() string {
						rev.Get()
						a.mu.Lock()
						defer a.mu.Unlock()
						return a.activate.Notice
					}, func(notice string) {
						if notice != "" {
							ui.Text(notice).Key("act-notice").Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
						}
					})
					ui.Row().Key("act-foot").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Spinner().Style(style.Width(14), style.Height(14))
						ui.Text(L.ChipWaitingPairWindow()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Grow(1))
						ui.Button(L.ActionLater()).Key("act-later").OnClick(func() {
							a.CloseActivateModal()
						})
					})
				})
			})
		})
	})
}
