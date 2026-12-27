package gui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
	"github.com/YuanZhe-99/MyGo-UI/forms"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	"github.com/YuanZhe-99/AndroFuse/internal/vm"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// homePane is the consumer Home pane: hero header with network & Add a phone controls,
// conditional ADB/USB-auth banners, remembered/online phone cards, and automatically
// discovered Wi-Fi/network phones ready to pair.
// Notes: Keeps home-scroll mounted and tracked in scrolls so background polling never resets
// the user's scroll position back to the top.
func (a *App) homePane(rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	ui.Column().Key("home-pane").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Radius(paneRadius), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Dynamic(func() {
			rev.Get()
			if a.isTopTabs() {
				return
			}
			ui.Row().Key("home-head").Style(style.Height(paneHeaderH), style.NoShrink(true), style.Width(style.Fill), style.Padding(0, 0, 0, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Icon(iconHome).Style(style.Width(18), style.Height(18), style.TextColor(tok().text2))
				ui.Text(L.HomeMyPhones()).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody)).DragWindow()
				ui.Box().Key("home-drag").Style(style.Grow(1), style.Height(style.Fill)).DragWindow()
				a.windowButtons()
			})
			ui.Box().Key("home-line").Style(style.Height(1), style.Width(style.Fill), style.Background(style.Palette.Border))
		})
		scrolls.Track(ui.ScrollView().Key("home-scroll").Style(style.Grow(1), style.Width(style.Fill)), "home-scroll").Children(func() {
			ui.Column().Key("home-body").Style(style.Width(style.Fill), style.MaxWidth(homeMaxW), style.Padding(24, 28, 32, 28), style.Gap(14), style.AlignSelf(style.Center)).Children(func() {
				ui.Dynamic(func() {
					rev.Get()
					ui.Current().Size().Get()
					k := tok()
					a.homeHero(k)
					a.adbBanner(k)
				})
				a.renameSlot(rev, "")
				ui.Dynamic(func() {
					rev.Get()
					ui.Current().Size().Get()
					k := tok()
					a.phonesSection(k)
				})
			})
		})
	})
}

// homeInnerWidth returns the usable content width inside Home's scroll body, accounting for the
// active sidebar, collapsed icon rail, or top bar, pane margins, and horizontal padding.
func (a *App) homeInnerWidth() float32 {
	c := ui.Current()
	w := c.Size().Peek().Width
	a.mu.Lock()
	navLayout := a.prefs.NavLayout
	rail := a.prefs.SidebarRail
	a.mu.Unlock()
	navW := sidebarW
	switch {
	case navLayout == "top":
		navW = 0
	case rail || w < railBreak:
		navW = railW
	}
	return max(0, min(w-navW-2*paneMargin, homeMaxW)-56)
}

// homeHero renders Home's clean top header: "My phones", phone count pill, network status, All/Online
// filter, refresh, and the primary "+ Add a phone" action.
func (a *App) homeHero(k tokens) {
	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	onlineOnly := a.prefs.HomeOnlineOnly
	scanning := a.scanningDevices
	a.mu.Unlock()
	offline := a.offlineRemembered(devs)
	if onlineOnly {
		devs = slices.DeleteFunc(devs, func(d DiscoveredDevice) bool { return d.Target.State != "device" })
		offline = slices.DeleteFunc(offline, func(r RememberedDevice) bool {
			_, inNet := a.networkWay(r)
			return !a.compHashConnected(r.HardwareHash) && !inNet
		})
	}
	count := len(devs) + len(offline)
	dot, netWords := a.networkSummary(k)

	stack := a.homeInnerWidth() < homeHeroStackW
	heroDir := ui.Row
	heroAlign := style.Center
	heroGap := gap
	if stack {
		heroDir = ui.Column
		heroAlign = style.Start
		heroGap = 10
	}

	heroDir().Key("home-hero").Style(style.Width(style.Fill), style.Gap(heroGap), style.Align(heroAlign)).Children(func() {
		left := ui.Column().Key("home-hero-l").Style(style.Gap(2))
		if stack {
			left.Style(style.Width(style.Fill))
		} else {
			left.Style(style.Grow(1), style.MinWidth(homeHeroMinW))
		}
		left.Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(L.HomeMyPhones()).Style(style.FontWeight(style.Bold), style.FontSize(sizeTitle), style.SingleLine(true))
				pill("home-count", strconv.Itoa(count), k.sunk, k.text2)
			})

			ui.Text(L.HomeMyPhonesSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		})
		right := ui.Row().Key("home-hero-r").Style(style.Gap(8), style.Align(style.Center), style.Wrap(true))
		if stack {
			right.Style(style.Width(style.Fill))
		} else {
			right.Style(style.NoShrink(true))
		}
		right.Children(func() {
			nb := ui.ButtonBase().Key("home-net-btn").Style(style.Height(32), style.Padding(0, 10), style.Radius(radiusMD), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Label(netWords)

			nb.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			nb.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					statusDot(dot)
					ui.Text(netWords).Style(style.FontSize(sizeSmall), style.SingleLine(true))
				})
			})
			nb.OnClick(func() {
				a.openSettings(setNetwork)
			})

			idx := 0
			if onlineOnly {
				idx = 1
			}

			{
				choice := ui.NewSignal(idx)
				ui.Segmented(choice, L.HomeAll(), L.HomeOnline()).Key("phones-filter").OnChange(func() {
					idx = choice.Peek()

					a.mu.Lock()
					a.prefs.HomeOnlineOnly = idx == 1
					a.savePrefs()
					a.mu.Unlock()

					a.refreshViews()
				})
			}
			rb := iconBtn("phones-refresh", iconRefresh, L.DevicesRefresh(), false)
			if scanning {
				rb.Disabled(true)
			}
			rb.OnClick(func() {
				a.RefreshDevices()
			})
			ui.PrimaryButton("+ " + L.NavAddPhone()).Key("home-add-btn").OnClick(func() {
				a.OpenAddWizard(0)
			})
		})
	})
}

// adbBanner shows a quiet progress or retry card on Home ONLY when managed phone connection tools
// (ADB) are missing, currently downloading, or failed to download (`INV-10`). When ready, renders nothing.
func (a *App) adbBanner(k tokens) {
	a.mu.Lock()
	missing, installing, pct, errMsg := a.adbMissing, a.adbInstalling, a.adbInstallPct, a.adbInstallErr
	a.mu.Unlock()
	if !missing && !installing && errMsg == "" {
		return
	}

	ui.Row().Key("adb-banner").Style(style.Width(style.Fill), style.Radius(cardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Overflow(style.Clip)).Children(func() {
		edge := k.brand
		if !installing {
			edge = k.warn
		}

		ui.Box().Style(style.Width(noticeEdge), style.Height(style.Fill), style.Background(edge))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(12, 16), style.Gap(8)).Children(func() {
			switch {
			case installing:
				ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(16), style.Height(16))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(L.ADBDownloadingTitle(pct)).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))

						ui.Text(L.ADBDownloadingSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
					})
				})
				ui.ProgressBar(float64(pct) / 100.0).Key("adb-dl-prog").Style(style.Width(style.Fill))
			case errMsg != "":
				ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Icon(iconWarn).Style(style.Width(18), style.Height(18), style.TextColor(k.warnText))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(errMsg).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))

						ui.Text(L.ADBDownloadFailedSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
					})
					ui.PrimaryButton(L.ADBActionRetry()).Key("adb-retry-btn").OnClick(func() {
						a.InstallADB()
					})
				})
			default:
				ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Icon(iconDownload).Style(style.Width(18), style.Height(18), style.TextColor(k.warnText))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(L.CheckToolsMissing()).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))

						ui.Text(L.ADBDownloadingSub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
					})
					ui.PrimaryButton(L.ADBActionDownload()).Key("adb-dl-btn").OnClick(func() {
						a.InstallADB()
					})
				})
			}
		})
	})
}

// usbAuthBanner prompts the user cleanly on Home whenever a plugged USB phone is awaiting
// the phone-side "Allow USB debugging" confirmation.
func (a *App) usbAuthBanner(k tokens, devs []DiscoveredDevice) {
	for _, d := range devs {
		hasUnauth := false
		for _, tr := range d.Transports {
			if tr.Transport == adb.TransportUSB && tr.State == "unauthorized" {
				hasUnauth = true
				break
			}
		}
		if !hasUnauth {
			continue
		}
		noticeCard(k, "usb-auth-"+d.HardwareHash, iconShield, true, L.USBAuthBannerTitle(), L.USBAuthBannerSub(a.phoneName(d)), func() {
			ui.Button(L.DevicesRefresh()).Key("usb-auth-ref-" + d.HardwareHash).OnClick(func() {
				a.RefreshDevices()
			})
		})
		break
	}
}

// vmStateWords is the managed VM's state in words.
// vmLive corrects the VM's state with what adb sees now: an emulator adb lists but that is still
// booting is starting, an online one is running (also one started outside AndroFuse), so this
// card agrees with the emulator's phone card.
func (a *App) vmLive(st vm.Status) vm.Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range a.devices {
		if d.Target.Transport != adb.TransportEmulator {
			continue
		}
		switch {
		case d.Target.State == "device":
			st.State, st.RunningSerial = vm.StateRunning, d.Target.Serial
		case st.State != vm.StateRunning:
			st.State = vm.StateStarting
		}
	}
	return st
}

func vmStateWords(st vm.Status) string {
	switch st.State {
	case vm.StateDownloading:
		return L.VMStateDownloading(st.ProgressPct)
	case vm.StateStarting:
		return L.VMStateStarting()
	case vm.StateRunning:
		return L.VMStateRunningNow()
	case vm.StateStopped:
		return L.VMStateStopped()
	case vm.StateError:
		return L.VMStateError()
	default:
		return L.VMStateNotInstalled()
	}
}

// vmAction is the one button that moves the managed VM on: Download, Start or Stop.
func (a *App) vmAction(key string, st vm.Status) {
	busy := st.State == vm.StateDownloading || st.State == vm.StateStarting
	switch {
	case st.State == vm.StateRunning:
		ui.Button(L.VMActionStop()).Key(key).OnClick(func() {
			a.StopVM()
		})
	case len(st.AvailableAVDs) > 0:
		ui.Button(L.VMActionStart()).Key(key).Disabled(busy).OnClick(func() {
			a.StartVM(st.AVDName)
		})
	default:
		ui.Button(L.VMActionDownload()).Key(key).Disabled(busy).OnClick(func() {
			a.ProvisionVM()
		})
	}
}

// connectAdvancedBody renders the manual wireless address/port and pairing fields inside the
// "+ Add a phone" wizard's collapsible Advanced section while keeping text inputs mounted across
// background refreshes.
func (a *App) connectAdvancedBody(k tokens, rev *ui.Signal[uint64]) {
	ui.Column().Key("home-connect").Style(style.Width(style.Fill), style.Gap(gap)).Children(func() {
		a.mu.Lock()
		address := ui.NewSignal(a.connect.Input)
		a.mu.Unlock()
		first := true
		ui.Watch(address.Get, func(value, previous string) {
			if first {
				first = false
				return
			}
			a.mu.Lock()
			changed := a.connect.Phase != connectIdle || a.connect.Notice != ""
			a.connect.Input = value
			if changed {
				a.resetConnectLocked()
			}
			a.mu.Unlock()
			if changed {
				a.refreshViews()
			}
		})
		ui.OnCleanup(func() {
			a.mu.Lock()
			if a.connect.card == "" {
				a.resetConnectLocked()
			}
			a.mu.Unlock()
		})
		ui.Row().Key("conn-row").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			in := ui.TextInput(address)
			in.Label(L.ConnectPlaceholder()).Placeholder(L.ConnectPlaceholder()).Key("conn-input").Style(style.Grow(1), style.MinWidth(0))
			in.OnSubmit(func() {
				a.ConnectByAddress()
			})

			ui.DynamicOn(func() bool {
				rev.Get()
				a.mu.Lock()
				defer a.mu.Unlock()
				return a.connect.Phase == connectLooking
			}, func(looking bool) {
				if looking {
					ui.Button(L.ActionCancel()).Key("conn-cancel").OnClick(func() {
						a.CancelConnect()
					})
				} else {
					ui.PrimaryButton(L.ConnectGo()).Key("conn-go").Disabled(func() bool { return strings.TrimSpace(address.Get()) == "" }).OnClick(func() {
						a.ConnectByAddress()
					})
				}
			})
		})
		ui.Row().Key("conn-as").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(L.ConnectOpenAs()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
			forms.Choices("conn-as-seg", L.ConnectOpenAs(), a.selection(&a.connect.OpenAs), []string{L.KindDeX(), L.KindScreen(), L.KindApp(), L.KindCamera()}, func(int) {})
		})

		type connectPhaseKey struct {
			phase    connectPhase
			host     string
			progress float64
		}
		ui.DynamicOn(func() connectPhaseKey {
			rev.Get()
			a.mu.Lock()
			f := a.connect
			a.mu.Unlock()
			prog := float64(0)
			if f.Phase == connectLooking {
				prog = f.Progress
			}
			return connectPhaseKey{phase: f.Phase, host: f.Host, progress: prog}
		}, func(_ connectPhaseKey) {
			a.mu.Lock()
			f := a.connect
			a.mu.Unlock()
			switch f.Phase {
			case connectLooking:
				ui.Row().Key("conn-looking").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(16), style.Height(16))
					ui.Text(L.ConnectLooking(f.Host)).Style(style.FontSize(sizeBody), style.Grow(1), style.SingleLine(true))
				})
				if f.Progress > 0 {
					ui.ProgressBar(f.Progress).Key("conn-progress").Style(style.Width(style.Fill))
				}
			case connectNeedPair:
				a.pairForm(k, f)
			case connectNoAnswer:
				ui.Text(L.ConnectNoAnswer(f.Host)).Key("conn-none").Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))
				ui.Text(L.ConnectNoAnswerHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
				manual := a.draft(&a.connect.ManualPort)
				ui.Row().Key("conn-manual").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(f.Host+" :").Style(style.FontSize(sizeBody), style.TextColor(k.text3), style.NoShrink(true))
					ui.TextInput(manual).Label(L.ConnectPortPlaceholder()).Placeholder(L.ConnectPortPlaceholder()).Key("conn-port").Style(style.Width(120))
					invalid := func() bool { _, ok := validPort(manual.Get()); return !ok }
					ui.Button(L.ConnectGo()).Key("conn-port-go").Disabled(invalid).OnClick(func() {
						a.ConnectManualPort()
					})
					ui.Button(L.ConnectRetry()).Key("conn-retry").OnClick(func() {
						a.ConnectByAddress()
					})
				})
				ui.Dynamic(func() {
					raw := strings.TrimSpace(manual.Get())
					if raw != "" {
						if _, ok := validPort(raw); !ok {
							ui.Text(L.PortRangeError()).Style(style.FontSize(sizeSmall), style.TextColor(k.badText))
						}
					}
				})
			}
		})

		ui.DynamicOn(func() string {
			rev.Get()
			a.mu.Lock()
			defer a.mu.Unlock()
			return a.connect.Notice
		}, func(notice string) {
			if notice != "" {
				ui.Text(notice).Key("conn-notice").Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			}
		})
	})
}

// pairForm asks for the code and pairing port the phone shows under Wireless debugging › Pair
// device with pairing code.
func (a *App) pairForm(k tokens, f connectFlow) {
	pin, port := a.draft(&a.connect.PairCode), a.draft(&a.connect.PairPort)

	ui.Text(L.PairNotYet()).Key("pair-title").Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))

	ui.Text(L.PairSteps()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
	ui.Row().Key("pair-fields").Style(style.Width(style.Fill), style.Gap(10), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Text(L.PairCodeLabel()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))

			ui.TextInput(pin).Placeholder("123456").Key("pair-code").Style(style.Width(style.Fill))
		})
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Text(L.PairPortLabel()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
			ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(f.Host+" :").Style(style.FontSize(sizeBody), style.TextColor(k.text3), style.NoShrink(true))

				ui.TextInput(port).Key("pair-port").Style(style.Grow(1), style.MinWidth(0))
			})
		})
		invalid := func() bool {
			_, ok := validPort(port.Get())
			return !ok || !validPairCode(strings.ReplaceAll(strings.TrimSpace(pin.Get()), " ", ""))
		}
		ui.PrimaryButton(L.PairAndConnect()).Key("pair-go").Disabled(invalid).OnClick(func() {
			a.PairAndConnect()
		})
	})

	if code := strings.ReplaceAll(strings.TrimSpace(f.PairCode), " ", ""); code != "" && !validPairCode(code) {
		ui.Text(L.PairCodeError()).Style(style.FontSize(sizeSmall), style.TextColor(k.badText))
	}
}

// phonesSection renders Home's phone cards grid, optional Rename editor, empty state, and
// automatic "Found nearby or in your networks" section for unpaired Wi-Fi and mesh phones.
func (a *App) phonesSection(k tokens) {
	c := ui.Current()
	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	hideDiscovered, onlineOnly := a.prefs.HideOthersInNetworks, a.prefs.HomeOnlineOnly
	notice := a.deviceNotice
	a.mu.Unlock()
	offline := a.offlineRemembered(devs)
	a.usbAuthBanner(k, devs)
	filtered := onlineOnly && (len(offline) > 0 || len(devs) > 0)
	if onlineOnly {
		devs = slices.DeleteFunc(devs, func(d DiscoveredDevice) bool { return d.Target.State != "device" })
		offline = slices.DeleteFunc(offline, func(r RememberedDevice) bool {
			_, inNet := a.networkWay(r)
			return !a.compHashConnected(r.HardwareHash) && !inNet
		})
	}
	count := len(devs) + len(offline)

	if notice != "" {
		ui.Text(notice).Key("phones-notice").Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
	}

	if count == 0 {
		ui.Column().Key("phones-empty").Style(style.Width(style.Fill), style.Padding(28, 20), style.Gap(10), style.Radius(cardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center)).Children(func() {
			ui.Icon(iconDevices).Style(style.Width(32), style.Height(32), style.TextColor(k.text3))
			if filtered {
				ui.Text(L.NoOnlinePhones()).Style(style.FontSize(sizeHeading), style.FontWeight(style.Bold))
				ui.Text(L.ShowRemembered())
				ui.Button(L.HomeAll()).OnClick(func() { a.update(func() { a.prefs.HomeOnlineOnly = false; a.savePrefs() }) })
				return
			}
			ui.Text(L.HomeEmptyTitle()).Style(style.FontWeight(style.Bold), style.FontSize(sizeHeading))

			ui.Text(L.HomeEmptySub()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
			ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.Justify(style.Center), style.Wrap(true)).Children(func() {
				for i, label := range []string{L.WizardTabUSB(), L.WizardTabWifi(), L.WizardTabMesh(), L.WizardAdvancedTitle()} {
					ui.Button(label).Key(fmt.Sprintf("first-%d", i)).OnClick(func() {
						if i == 3 {
							a.update(func() { a.addWizard.ManualOpen = true })
							a.OpenAddWizard(0)
						} else {
							a.OpenAddWizard(i)
						}
					})
				}
			})
		})
	}
	// Two columns across Home, four when wide enough, one when narrow.

	w := c.Size().Peek().Width
	inner := a.homeInnerWidth()
	cols := 2
	switch {
	case inner < 2*devCardMinW+homeGap:
		cols = 1
	case w >= 1000 && inner >= 4*devCardMinW+3*homeGap:
		cols = 4
	}
	renderGrid := func(prefix string, cards []func()) {
		for row := 0; row*cols < len(cards); row++ {
			ui.Row().Key(prefix+strconv.Itoa(row)).Style(style.Width(style.Fill), style.Gap(homeGap), style.Align(style.Stretch)).Children(func() {
				for i := row * cols; i < row*cols+cols; i++ {
					if i < len(cards) {
						cards[i]()
					} else {
						ui.Box().Style(style.Grow(1), style.Basis(0))
					}
				}
			})
		}
	}

	cards := make([]func(), 0, count)
	for _, d := range devs {
		d := d
		cards = append(cards, func() { a.phoneCard(k, d) })
	}
	for _, r := range offline {
		cards = append(cards, func() { a.offlineCard(k, r) })
	}
	if len(cards) > 0 {
		renderGrid("phones-row-", cards)
	}

	if !hideDiscovered {
		wifiPairs := a.unpairedPairMDNSServices()
		meshPeers := a.othersInNetworks()
		if len(wifiPairs)+len(meshPeers) > 0 {
			ui.Row().Key("found-head").Style(style.Width(style.Fill), style.Padding(10, 0, 0, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(L.HomeFoundNew()).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.TextColor(k.text2))
				pill("found-count", strconv.Itoa(len(wifiPairs)+len(meshPeers)), k.sunk, k.text2)
			})
			discovered := make([]func(), 0, len(wifiPairs)+len(meshPeers))
			for idx, svc := range wifiPairs {
				idx, svc := idx, svc
				discovered = append(discovered, func() { a.mdnsWifiCard(k, idx, svc) })
			}
			for _, p := range meshPeers {
				p := p
				discovered = append(discovered, func() { a.networkPhoneCard(k, p) })
			}
			renderGrid("found-row-", discovered)
		}
	}
}

// phoneShell is a phone card's frame.
func phoneShell(key string, dashed bool) ui.Element {
	k := tok()
	e := ui.Column().Key(key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(14), style.Gap(12), style.Radius(cardRadius))
	if dashed {
		return e.Style(style.BorderWidth(1), style.BorderColor(k.text3.Alpha(0.5)))
	}

	return e.Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
}

// phoneHeader is a card's avatar, name, detail line, state pill and ⋯.
func phoneHeader(k tokens, key string, avatar func(), name, detail string, state func(), more func()) {
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
		avatar()
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(name).Tooltip(name).Style(style.FontWeight(style.Bold), style.FontSize(sizeHeading), style.Ellipsis("…"), style.SingleLine(true))
			if detail != "" {
				ui.Text(detail).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true))
			}
		})
		if more != nil {
			more()
		}
	})
	if state != nil {
		ui.Row().Key(key+"-status").Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true)).Children(state)
	}
}

// genuineDeX reports whether d offers real Samsung DeX (`INV-06`).
func genuineDeX(d DiscoveredDevice) bool {
	r := d.Route
	return r.Backend == dex.BackendADBLoopback && r.IsGenuineDeX && !isEmulator(d)
}

// routeLine is how an online device is connected, in words ("USB · switches to Wi-Fi when
// unplugged", "Wi-Fi", "Through the Companion").
func (a *App) routeLine(d DiscoveredDevice) (string, bool) {
	usb, wifi, tunnel := false, false, false
	for _, tr := range d.Transports {
		if tr.State != "device" {
			continue
		}
		switch tr.Transport {
		case adb.TransportUSB:
			usb = true
		case adb.TransportTLSWiFi, adb.TransportTCP:
			if strings.HasPrefix(tr.Serial, "127.0.0.1:") {
				tunnel = true
			} else {
				wifi = true
			}
		}
	}
	switch {
	case isEmulator(d):
		return L.RouteThisComputer(), false
	case usb && wifi && a.mayUseWirelessADB(d.HardwareHash):
		return L.RouteUSBWithWiFi(), false
	case usb && a.hasCompanion(d.HardwareHash):
		return L.RouteUSBWithEnhanced(), false
	case usb && (wifi || a.hasWirelessMemory(d.HardwareHash)):
		return L.RouteUSBWithWiFi(), false
	case usb:
		return L.RouteUSB(), false
	case a.preferCompanion(d, d.HardwareHash):
		return L.RouteCompanion(), false
	case tunnel:
		return L.RouteCompanion(), true
	case wifi:
		return L.RouteWiFi(), false
	}
	return adbStateWords(d.Target.State), true
}

// adbStateWords says what adb's state for a phone means for the person, never the raw word.
func adbStateWords(state string) string {
	switch state {
	case "unauthorized":
		return L.StateAllowDebugging()
	case "authorizing", "connecting":
		return L.NetSummaryConnecting()
	case "offline":
		return L.StateNotResponding()
	}
	return L.StateUnavailable()
}

// hasCompanion reports whether hash is paired with its Companion (Enhanced mode).
func (a *App) hasCompanion(hash string) bool {
	r, ok := a.RememberedFor(hash)
	return ok && r.Companion != nil
}

// hasWirelessMemory reports whether hash has a remembered Wireless debugging address.
func (a *App) hasWirelessMemory(hash string) bool {
	r, ok := a.RememberedFor(hash)
	return ok && r.Endpoint != ""
}

// phoneCard is one online phone: header, route, live figures from the Companion, and its actions —
// the most likely kind as the primary split button, the other kinds and Send file as icons, the
// rest in ⋯.
func (a *App) phoneCard(k tokens, d DiscoveredDevice) {
	hash := d.HardwareHash
	if hash == "" {
		hash = d.Target.DeviceHash
	}
	key := "phone-" + hash
	name := a.phoneName(d)
	online := d.Target.State == "device"
	phoneShell(key, false).Children(func() {
		phoneHeader(k, key+"-h", func() {
			glyph := (*ui.SVG)(nil)
			if isEmulator(d) {
				glyph = iconVM
			}
			phoneAvatar(avatarSize, deviceLogo(d), glyph, name)
		}, name, phoneDetail(name, deviceModel(d), d.Profile.AndroidRelease), func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if a.isSelectedPhone(hash) {
					pill(key+"-selected", L.NavSelectedBadge(), k.brandSoft, k.brandSoftText)
				}
				switch {
				case online:
					pill(key+"-state", L.StateConnected(), k.good.Alpha(0.14), k.goodText)
				case isEmulator(d):
					pill(key+"-state", L.StateStarting(), k.warn.Alpha(0.16), k.warnText)
				default:
					pill(key+"-state", L.StateUnavailable(), k.warn.Alpha(0.16), k.warnText)
				}
			})
		}, func() { a.phoneMenu(key+"-more", d) })

		route, warn := a.routeLine(d)
		ui.Row().Key(key+"-route").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			if isEmulator(d) && !online {
				// Booting: adb lists it, Android is not up yet.
				ui.Spinner().Style(style.Width(12), style.Height(12))

				ui.Text(L.VMBootingAndroid()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.MinWidth(0))
				return
			}
			col := k.good
			if warn {
				col = k.warn
			}
			statusDot(col)

			ui.Text(route).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.MinWidth(0))
		})
		busy := a.cardWorkLine(k, key, hash)
		if !online {
			return
		}
		a.phoneFigures(k, key, hash)
		if r, ok := a.RememberedFor(hash); ok && !isEmulator(d) {
			if r.Companion == nil && !a.firstConnectShowingFor(hash) {
				pairAssistBanner(k, key+"-pair-enh", iconSpark, L.CardSuggestCompanion(), L.ActionPairEnhancedShort(), busy, func() {
					a.PairCompanionOverADB(d.Target.Serial, a.phoneName(d), a.pairNetworkName() != "")
				})
			}
		}
		ui.Box().Style(style.Grow(1))
		a.phoneActions(k, key, d)
	})
}

func (a *App) firstConnectShowingFor(hash string) bool {
	if hash == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.firstConnect != nil && a.firstConnect.Hash == hash
}

// hasWirelessADBPaired reports whether hash currently has an active wireless ADB transport or a
// saved non-stale wireless endpoint.
func (a *App) hasWirelessADBPaired(hash string, d *DiscoveredDevice) bool {
	if hash == "" || a.isADBAuthNeeded(hash) {
		return false
	}
	if r, ok := a.RememberedFor(hash); ok && r.Endpoint != "" {
		return true
	}
	if d != nil {
		for _, tr := range d.Transports {
			if tr.State == "device" && (tr.Transport == adb.TransportTLSWiFi || tr.Transport == adb.TransportTCP) {
				return true
			}
		}
	}
	return false
}

// pairAssistBanner renders a subtle inline reminder inside a phone card when only one of Enhanced
// mode or Wireless debugging (ADB) is paired yet.
func pairAssistBanner(k tokens, key string, icon *ui.SVG, text, btnLabel string, disabled bool, onClick func()) {
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(8), style.Radius(radiusMD), style.Background(k.brandSoft), style.Align(style.Center)).Children(func() {
		ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(k.brandSoftText), style.NoShrink(true))

		ui.Text(text).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.Grow(1), style.MinWidth(0))
		ui.Button(btnLabel).Key(key + "-btn").Disabled(disabled).OnClick(func() {
			onClick()
		})
	})
}

// phoneFigures keeps measured phone telemetry together without invented bar scales.
func (a *App) phoneFigures(k tokens, key, hash string) {
	st, ok := a.peerStatusFor(hash)
	if !ok {
		return
	}
	battery, temp := "—", "—"
	if st.BatteryPct >= 0 {
		battery = fmt.Sprintf("%d%%", st.BatteryPct)
		if st.Charging {
			battery += " · " + L.FigCharging()
		}
	}
	if st.TempC > 0 {
		temp = fmt.Sprintf("%.0f°C", st.TempC)
	}
	ui.Row().Key(key+"-figs").Style(style.Width(style.Fill), style.Gap(gap), style.Wrap(true)).Children(func() {
		figure := func(label, value string, warn bool) {
			ink := k.text2
			if warn {
				ink = k.warnText
			}
			ui.Text(label+" "+value).Style(style.FontSize(sizeSmall), style.TextColor(ink), style.FontFeatures("tnum"))
		}
		figure(L.FigBattery(), battery, st.BatteryPct >= 0 && st.BatteryPct <= 15 && !st.Charging)
		figure(L.FigTemperature(), temp, st.ThermalWarning)
		if st.NetworkType != "" {
			figure(L.FigNetwork(), networkWord(st.NetworkType), false)
		}
	})
}

// networkWord names a Companion network type.
func networkWord(t string) string {
	switch t {
	case "wifi":
		return "Wi-Fi"
	case "cellular":
		return L.NetCellular()
	case "ethernet":
		return L.NetEthernet()
	case "vpn":
		return "VPN"
	case "", "none":
		return L.NetOffline()
	}
	return t
}

// phoneActions are a card's action buttons.
func (a *App) phoneActions(k tokens, key string, d DiscoveredDevice) {
	dexOK := genuineDeX(d)
	ui.Row().Key(key+"-acts").Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center), style.Wrap(true)).Children(func() {
		main, launch := L.KindScreen(), func(open OpenIn) { a.LaunchMirror(d, open) }
		if dexOK {
			main, launch = L.KindDeX(), func(open OpenIn) { a.LaunchDeX(d, false, open) }
		}
		sb := ui.PrimarySplitButton(main)
		sb.Group.Key(key + "-main")
		sb.Arrow.PopoverMenuButton(func(m *ui.Menu) {
			m.Item(L.OpenInPane()).OnClick(func() {
				launch(OpenPane)
			})
			m.Item(L.OpenBeside()).OnClick(func() {
				launch(OpenSplit)
			})
			m.Item(L.OpenInWindow()).OnClick(func() {
				launch(OpenWindow)
			})
		})
		sb.Button.OnClick(func() {
			launch(OpenDefault)
		})

		if dexOK {
			iconBtn(key+"-screen", iconMirror, L.KindScreen(), false).OnClick(func() {
				a.LaunchMirror(d, OpenDefault)
			})
		}

		if len(d.Apps) > 0 {
			iconBtn(key+"-apps", iconApps, L.KindApp(), false).OnClick(func() {
				a.openPicker(openAsApp, d.HardwareHash)
			})
		}

		if !isEmulator(d) {
			iconBtn(key+"-cam", iconCamera, L.KindCamera(), false).OnClick(func() {
				a.LaunchPhoneCamera(d, a.cameraFacing(), OpenDefault)
			})
		}

		if a.compHashConnected(d.HardwareHash) {
			iconBtn(key+"-send", iconSend, L.ActionSendFile(), false).OnClick(func() {
				a.chooseFiles(d.HardwareHash)
			})
		}
		ui.Box().Style(style.Grow(1))
		ui.Button(L.ActionOpenWorkspace()).Key(key + "-workspace").OnClick(func() {
			a.selectPhone(d.HardwareHash)
			a.choosePage(pageHome)
		})
	})
}

// phoneMenu is a card's ⋯ menu.
func (a *App) phoneMenu(key string, d DiscoveredDevice) {
	c := ui.Current()
	hash := d.HardwareHash
	_, remembered := a.RememberedFor(hash)
	moreBtn := iconBtn(key, iconMore, L.PaneMore(), false)
	moreBtn.PopoverMenuButton(func(m *ui.Menu) {
		if (d.Target.Transport == adb.TransportUSB || d.Target.Transport == adb.TransportTLSWiFi) && d.Profile.SDKInt >= 34 && a.hasCompanion(hash) {
			m.Item(L.RevokeDisplay()).OnClick(func() { go a.revokeDisplay(d) })
		}
		m.Item(L.KindDeXFallback()).OnClick(func() {
			a.LaunchDeX(d, true, OpenDefault)
		})

		if len(d.Apps) > 0 {
			m.Item(L.KindAppMenu()).OnClick(func() {
				a.openPicker(openAsApp, hash)
			})
		}
		m.Separator()
		if a.compHashConnected(hash) {
			m.Item(L.ActionSendClipboard()).OnClick(func() {
				a.sendTextTo(hash, c.Clipboard().Text())
			})
			m.Item(L.ActionSendFileMenu()).OnClick(func() {
				a.chooseFiles(d.HardwareHash)
			})
		}
		if !isEmulator(d) {
			a.mu.Lock()
			inst := a.compInstalled[hash]
			a.mu.Unlock()
			r, _ := a.RememberedFor(hash)

			if inst.Installed && !inst.Current {
				m.Item(L.ActionUpdateCompanion()).OnClick(func() {
					a.UpdateCompanion(d)
				})
			}
			enhLabel := L.ActionMenuPairEnhanced()
			if r.Companion != nil {
				enhLabel = L.ActionMenuRepairEnhanced()
			}
			m.Item(enhLabel).OnClick(func() {
				a.PairCompanionOverADB(d.Target.Serial, a.phoneName(d), a.pairNetworkName() != "")
			})
			if a.mayUseWirelessADB(hash) {
				adbLabel := L.ActionMenuPairADB()
				if a.hasWirelessADBPaired(hash, &d) {
					adbLabel = L.ActionMenuRepairADB()
				}
				m.Item(adbLabel).OnClick(func() {
					a.OpenAddWizard(1)
				})
			}
		}
		m.Separator()

		if remembered {
			m.Item(L.ActionRename()).OnClick(func() {
				a.startRename(hash)
			})
		}
		if r, ok := a.RememberedFor(hash); ok {
			m.Item(L.RememberedAuto()).Checked(r.AutoReconnect).OnClick(func() {
				a.SetAutoReconnect(hash, !r.AutoReconnect)
			})
		}
		if route := d.Route; route.CanUseNativeDeX && !isEmulator(d) {
			pref := a.dexRoutePref(hash)
			m.Submenu(L.DeXRouteLabel(), func(m *ui.Menu) {
				for _, r := range []struct {
					p     dex.RoutePreference
					label string
				}{{dex.RouteAuto, L.DeXRouteAuto()}, {dex.RouteNativeDeX, L.DeXRouteNative()}, {dex.RouteVirtualFallback, L.DeXRouteFallback()}} {
					m.Item(r.label).Radio(pref == r.p).OnClick(func() {
						a.setDexRoutePref(hash, r.p)
					})
				}
			})
		}
		for _, tr := range d.Transports {
			if tr.State == "device" && (tr.Transport == adb.TransportTLSWiFi || tr.Transport == adb.TransportTCP) {
				m.Item(L.ActionDisconnectWireless()).OnClick(func() {
					a.DisconnectWireless(tr.Serial)
				})
				break
			}
		}
		if remembered {
			m.Separator()
			m.Item(L.RememberedForgetPhone()).OnClick(func() {
				if gone, ok := a.ForgetDevice(hash); ok {
					c.ToastAction(L.RememberedForgotten(gone.displayName()), L.ActionUndo(), func() { a.RestoreDevice(gone) })
				}
			})
		}
	})
}

// isSamsungRemembered reports whether a remembered phone is a Samsung / Galaxy device.
func isSamsungRemembered(r RememberedDevice) bool {
	for _, s := range []string{r.Maker, r.Brand, r.Model, r.Name} {
		low := strings.ToLower(s)
		if strings.Contains(low, "samsung") || strings.Contains(low, "galaxy") {
			return true
		}
	}
	return false
}

// offlineCard renders a remembered phone without ADB, including an active LAN or mesh Companion.
func (a *App) offlineCard(k tokens, r RememberedDevice) {
	c := ui.Current()
	key := "off-" + r.HardwareHash
	name := r.displayName()
	way, inNet := a.networkWay(r)
	connected := r.Companion != nil && a.compHashConnected(r.HardwareHash)
	if connected && !inNet {
		way = L.RouteCompanion()
	}
	reachable := connected || inNet
	isSamsung := isSamsungRemembered(r)
	cachedApps := a.appsForDevice(r.HardwareHash)
	st, hasSt := a.peerStatusFor(r.HardwareHash)
	daemonAppsOK := hasSt && st.DaemonReady && st.DaemonTrustedDisplay && st.ScreenShareAllowed
	daemonOutdated := daemonAppsOK && st.DaemonProto < companion.DaemonProtoAppAudio
	hasApps := r.Companion != nil && (len(cachedApps) > 0 || daemonAppsOK)
	phoneShell(key, false).Children(func() {
		phoneHeader(k, key+"-h", func() {
			phoneAvatar(avatarSize, phoneLogo(r.Maker, r.Brand, r.Model, r.Name), nil, name)
		}, name, phoneDetail(name, r.Name, r.Android), func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if a.isSelectedPhone(r.HardwareHash) {
					pill(key+"-selected", L.NavSelectedBadge(), k.brandSoft, k.brandSoftText)
				}
				if connected {
					pill(key+"-state", L.StateConnected(), k.good.Alpha(0.14), k.goodText)
				} else if inNet {
					pill(key+"-state", L.StateInNetwork(), k.good.Alpha(0.14), k.goodText)
				} else {
					pill(key+"-state", L.StateOffline(), k.sunk, k.text2)
				}
			})
		}, func() {
			iconBtn(key+"-more", iconMore, L.PaneMore(), false).PopoverMenuButton(func(m *ui.Menu) {
				if r.Companion != nil {
					if connected {
						m.Item(L.ActionSendClipboard()).OnClick(func() { a.sendTextTo(r.HardwareHash, c.Clipboard().Text()) })
						m.Item(L.ActionSendFileMenu()).OnClick(func() { a.chooseFiles(r.HardwareHash) })
						m.Separator()
					}
					dexLabel := L.KindDeXFallback()
					if isSamsung {
						dexLabel = L.KindDeX()
					}
					m.Item(dexLabel).OnClick(func() {
						if daemonAppsOK {
							a.LaunchDaemonDesktop(r.HardwareHash, OpenDefault)
						} else {
							a.EnsureEnhancedAndRun(r.HardwareHash, openAsDeX)
						}
					})
					m.Item(L.ActionViewScreen()).OnClick(func() {
						a.LaunchCompanionMirror(r.HardwareHash, OpenDefault)
					})

					if daemonAppsOK && st.DaemonProto >= companion.DaemonProtoAV {
						m.Item(L.KindCamera()).OnClick(func() {
							a.LaunchDaemonCamera(r.HardwareHash, a.cameraFacing(), OpenDefault)
						})
					}
					m.Item(L.KindAppMenu()).OnClick(func() {
						if daemonAppsOK {
							if len(cachedApps) == 0 {
								go a.fetchApps(r.HardwareHash, false)
							}
							a.openPicker(openAsApp, r.HardwareHash)
						} else {
							a.EnsureEnhancedAndRun(r.HardwareHash, openAsApp)
						}
					})
					m.Separator()
				}
				if r.Companion == nil {
					m.Item(L.ActionMenuPairEnhanced()).OnClick(func() {
						if p, ok := a.unpairedMeshPhoneByQuery(r.Name); ok {
							a.PairMeshPhone(p)
						} else if len(a.networks()) > 0 {
							a.OpenAddWizard(2)
						} else {
							a.OpenAddWizard(0)
						}
					})
				} else {
					if !daemonAppsOK {
						m.Item(L.ActionActivateEnhanced()).OnClick(func() {
							a.OpenActivateModal(r.HardwareHash, 0)
						})
					} else if daemonOutdated {
						m.Item(L.ActionUpdateEnhanced()).OnClick(func() {
							a.OpenActivateModal(r.HardwareHash, 0)
						})
					}
					m.Item(L.ActionMenuRepairEnhanced()).OnClick(func() {
						a.RepairMeshCompanion(r)
					})
				}
				if r.Companion == nil {
					adbLabel := L.ActionMenuPairADB()
					if a.hasWirelessADBPaired(r.HardwareHash, nil) {
						adbLabel = L.ActionMenuRepairADB()
					}
					m.Item(adbLabel).OnClick(func() {
						a.OpenAddWizard(1)
					})
				}
				m.Separator()
				m.Item(L.ActionRename()).OnClick(func() {
					a.startRename(r.HardwareHash)
				})
				m.Item(L.RememberedAuto()).Checked(r.AutoReconnect).OnClick(func() {
					a.SetAutoReconnect(r.HardwareHash, !r.AutoReconnect)
				})
				m.Separator()
				m.Item(L.RememberedForgetPhone()).OnClick(func() {
					if gone, ok := a.ForgetDevice(r.HardwareHash); ok {
						c.ToastAction(L.RememberedForgotten(gone.displayName()), L.ActionUndo(), func() { a.RestoreDevice(gone) })
					}
				})
			})
		})
		ui.Row().Key(key+"-route").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			if reachable {
				statusDot(k.good)

				ui.Text(way).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.MinWidth(0))
				return
			}

			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.BorderWidth(1.5), style.BorderColor(k.text3), style.NoShrink(true))

			ui.Text(L.LastConnected(lastSeenWords(r.LastSeen))).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.MinWidth(0))
		})

		if reachable {
			a.phoneFigures(k, key, r.HardwareHash)
			if r.Companion != nil {
				switch {
				case daemonAppsOK && !daemonOutdated:

					ui.Text(L.CardEnhancedReady()).Style(style.FontSize(sizeSmall), style.TextColor(k.goodText))
				case daemonAppsOK && daemonOutdated:

					ui.Text(L.CardEnhancedUpdateHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
				case hasSt && st.NetworkType == "wifi" && (st.WirelessDebugOn || st.WirelessADBPort > 0):

					ui.Text(L.CardEnhancedWifiHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
				default:

					ui.Text(L.CardEnhancedNeedsSetup()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
				}
			}
		} else if r.AutoReconnect {
			ui.Text(L.OfflineAutoHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		}
		busy := a.cardWorkLine(k, key, r.HardwareHash)
		if r.Companion == nil {
			pairAssistBanner(k, key+"-pair-enh", iconSpark, L.CardOfflineSuggestCompanion(), L.ActionPairEnhancedShort(), busy, func() {
				if p, ok := a.unpairedMeshPhoneByQuery(r.Name); ok {
					a.PairMeshPhone(p)
				} else {
					a.OpenAddWizard(0)
				}
			})
		}
		ui.Box().Style(style.Grow(1))
		ui.Row().Key(key+"-acts").Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			// In a network without adb, expose actions tailored to Enhanced mode readiness:
			// active daemon gives DeX/Desktop + Apps + View screen; before activation, View screen
			// is primary and DeX / Apps trigger guided one-time ADB bootstrap (`EnsureEnhancedAndRun`).

			if reachable && r.Companion != nil {
				dexLabel := L.KindDeXFallback()
				if isSamsung {
					dexLabel = L.KindDeX()
				}
				if daemonAppsOK {
					if isSamsung {
						sb := ui.PrimarySplitButton(L.KindDeX())
						sb.Group.Key(key + "-ddex-main")
						sb.Arrow.PopoverMenuButton(func(m *ui.Menu) {
							m.Item(L.OpenInPane()).OnClick(func() {
								a.LaunchDaemonDesktop(r.HardwareHash, OpenPane)
							})
							m.Item(L.OpenBeside()).OnClick(func() {
								a.LaunchDaemonDesktop(r.HardwareHash, OpenSplit)
							})
							m.Item(L.OpenInWindow()).OnClick(func() {
								a.LaunchDaemonDesktop(r.HardwareHash, OpenWindow)
							})
						})
						sb.Button.Disabled(busy).OnClick(func() {
							a.LaunchDaemonDesktop(r.HardwareHash, OpenDefault)
						})
						iconBtn(key+"-share-icon", iconMirror, L.ActionViewScreen(), false).Disabled(busy).OnClick(func() {
							a.LaunchCompanionMirror(r.HardwareHash, OpenDefault)
						})
					} else {
						ui.PrimaryButton(L.ActionViewScreen()).Key(key + "-share-main").Disabled(busy).OnClick(func() {
							a.LaunchCompanionMirror(r.HardwareHash, OpenDefault)
						})
						iconBtn(key+"-ddex", iconDex, L.KindDeXFallback(), false).Disabled(busy).OnClick(func() {
							a.LaunchDaemonDesktop(r.HardwareHash, OpenDefault)
						})
					}

					if hasApps {
						iconBtn(key+"-apps", iconApps, L.KindApp(), false).Disabled(busy).OnClick(func() {
							if len(cachedApps) == 0 {
								go a.fetchApps(r.HardwareHash, false)
							}
							a.openPicker(openAsApp, r.HardwareHash)
						})
					}

					if st.DaemonProto >= companion.DaemonProtoAV {
						iconBtn(key+"-cam", iconCamera, L.KindCamera(), false).Disabled(busy).OnClick(func() {
							a.LaunchDaemonCamera(r.HardwareHash, a.cameraFacing(), OpenDefault)
						})
					}

					if connected {
						iconBtn(key+"-send", iconSend, L.ActionSendFile(), false).Disabled(busy).OnClick(func() {
							a.chooseFiles(r.HardwareHash)
						})
					}
				} else {
					ui.PrimaryButton(L.ActionViewScreen()).Key(key + "-share-main").Disabled(busy).OnClick(func() {
						a.LaunchCompanionMirror(r.HardwareHash, OpenDefault)
					})
					ui.Button(dexLabel).Key(key + "-ddex").Disabled(busy).OnClick(func() {
						a.EnsureEnhancedAndRun(r.HardwareHash, openAsDeX)
					})
					iconBtn(key+"-apps", iconApps, L.KindApp(), false).Disabled(busy).OnClick(func() {
						a.EnsureEnhancedAndRun(r.HardwareHash, openAsApp)
					})
				}
			}

			if !reachable {
				ui.PrimaryButton(L.ConnectGo()).Key(key + "-connect").Disabled(busy).OnClick(func() {
					a.mu.Lock()
					openAs := a.connect.OpenAs
					a.mu.Unlock()
					a.connectRemembered(r, openAs)
				})

				if r.Companion != nil {
					ui.Button(L.ActionViewScreen()).Key(key + "-share").Disabled(busy).OnClick(func() {
						a.LaunchCompanionMirror(r.HardwareHash, OpenDefault)
					})
				}
			}
			ui.Box().Style(style.Grow(1))
			ui.Button(L.ActionOpenWorkspace()).Key(key + "-workspace").OnClick(func() {
				a.selectPhone(r.HardwareHash)
				a.choosePage(pageHome)
			})
		})
	})
}

// lastSeenWords is a last-seen time as the interface writes it.
func lastSeenWords(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("01-02 15:04")
}

// networkPhone is an unpaired phone discovered via EasyTier MyGo (EasyTier / Tailscale),
// a joined built-in EasyTier network, or direct LAN mDNS discovery (`peerdisc.Engine`).
type networkPhone struct {
	pairRoutes   []companionRoute // all discovery channels for this pairing target, before dialing
	ViaAssistant bool             // true when discovered through EasyTier MyGo App Network Assistant
	DirectLAN    bool             // true when discovered directly on local LAN (mDNS)
	NodeID       string           // canonical 16-hex NodeID (or legacy 8-hex id for built-in peers)
	Port         uint16           // dynamic Companion TCP port (from Channel 1 Service.Port, Channel 2 hostname, or LAN SRV)
	NetworkID    string           // local network ID (`MeshNetwork.ID`) or hub network ID
	Network      string           // the network's shown name
	NetworkKind  string           // "easytier" | "tailscale" | "lan"
	Peer         string           // EasyTier hostname, the name it joined under (mesh.PhoneMeshHostname / mesh.Hostname)
	Name         string           // the name the phone gives itself
	IPv4         string
	ScopedDomain string   // optional overlay FQDN (e.g. phone.home.mygo.internal or *.ts.net)
	Targets      []string // candidate host:port targets
	Direct       bool
	Latency      float64
}

// networkPhoneFromDiscovered converts one peerdisc.DiscoveredPeer (optionally scoped to a
// specific networkID/networkName/networkKind) into a pairable networkPhone.
func networkPhoneFromDiscovered(dp peerdisc.DiscoveredPeer, scopeNetID, scopeNetName, scopeNetKind string) networkPhone {
	devID := dp.NodeID.Hex()
	if devID == "" {
		devID = strings.TrimSpace(dp.LegacyID)
	}
	name := strings.TrimSpace(dp.DisplayName)
	if name == "" {
		if dp.NodeIDFormatted != "" {
			name = dp.NodeIDFormatted
		} else {
			name = devID
		}
	}
	var primaryEp *peerdisc.DiscoveredEndpoint
	for i := range dp.Endpoints {
		ep := &dp.Endpoints[i]
		if scopeNetID != "" && ep.NetworkID != scopeNetID {
			continue
		}
		if primaryEp == nil {
			primaryEp = ep
		}
		if ep.Port > 0 {
			primaryEp = ep
			break
		}
	}
	if primaryEp == nil && len(dp.Endpoints) > 0 {
		primaryEp = &dp.Endpoints[0]
	}

	viaAssistant := false
	directLAN := false
	var primaryChannel peerdisc.Channel
	netID := scopeNetID
	netName := scopeNetName
	netKind := scopeNetKind
	var port uint16
	var ipv4, scoped string
	var targets []string
	direct := true
	latency := float64(dp.RTTMs)

	if primaryEp != nil {
		primaryChannel = primaryEp.Channel
		viaAssistant = primaryEp.Channel == peerdisc.ChannelBridge
		directLAN = primaryEp.Channel == peerdisc.ChannelLAN
		if netID == "" {
			netID = primaryEp.NetworkID
		}
		if netName == "" {
			netName = primaryEp.NetworkName
		}
		if netKind == "" {
			netKind = primaryEp.NetworkKind
		}
		port = primaryEp.Port
		scoped = primaryEp.ScopedDomain
		if primaryEp.Channel == peerdisc.ChannelStandalone {
			direct = primaryEp.Direct
		}
		if primaryEp.RTTMs > 0 {
			latency = float64(primaryEp.RTTMs)
		}
	}
	var pairRoutes []companionRoute
	for _, ep := range dp.Endpoints {
		if scopeNetID != "" && ep.NetworkID != scopeNetID {
			continue
		}
		pairRoutes = appendPairEndpoint(pairRoutes, ep.Channel, ep.NetworkID, ep.Host, ep.Addr, int(ep.Port), devID)
		if primaryChannel != "" && ep.Channel != primaryChannel {
			continue
		}
		if ep.Port > 0 && port == 0 {
			port = ep.Port
		}
		if ep.Host != "" && ipv4 == "" {
			if !strings.Contains(ep.Host, ":") && strings.Count(ep.Host, ".") == 3 {
				ipv4 = ep.Host
			}
		}
		if ep.ScopedDomain != "" && scoped == "" {
			scoped = ep.ScopedDomain
		}
		if ep.Addr != "" && ep.Port > 0 && !slices.Contains(targets, ep.Addr) {
			targets = append(targets, ep.Addr)
		}
	}
	if directLAN {
		netName = L.NetChannelLAN()
		if netKind == "" {
			netKind = peerdisc.LANNetworkID
		}
	} else if netName == "" {
		if viaAssistant {
			netName = "EasyTier MyGo"
		} else {
			netName = netID
		}
	}
	if strings.EqualFold(netKind, "tailscale") && !strings.Contains(strings.ToLower(netName), "tailscale") {
		netName = "Tailscale · " + netName
	}
	peerHost := strings.TrimSpace(dp.Hostname)
	if peerHost == "" && devID != "" {
		if mesh.IsUnifiedNodeID(devID) {
			peerHost = mesh.PhoneMeshHostname(devID, port)
		} else {
			peerHost = mesh.Hostname(mesh.KindPhone, devID, name)
		}
	}
	return networkPhone{
		pairRoutes:   pairRoutes,
		ViaAssistant: viaAssistant,
		DirectLAN:    directLAN,
		NodeID:       devID,
		Port:         port,
		NetworkID:    netID,
		Network:      netName,
		NetworkKind:  netKind,
		Peer:         peerHost,
		Name:         name,
		IPv4:         ipv4,
		ScopedDomain: scoped,
		Targets:      targets,
		Direct:       direct,
		Latency:      latency,
	}
}

// othersInNetworks lists unpaired AndroFuse phones discovered across Channel 1 (EasyTier MyGo
// EasyTier & Tailscale) and Channel 2 (running built-in EasyTier networks) via peerdisc.Engine,
// each once by canonical device ID.
func (a *App) othersInNetworks() []networkPhone {
	var rememberedHosts []string
	rememberedIDs := map[string]bool{}
	for _, r := range a.rememberedList() {
		if r.NodeID != "" {
			rememberedIDs[strings.ToLower(r.NodeID)] = true
		}
		if r.Companion != nil {
			if r.Companion.NodeID != "" {
				rememberedIDs[strings.ToLower(r.Companion.NodeID)] = true
			}
			if r.Companion.MeshHost != "" {
				rememberedHosts = append(rememberedHosts, r.Companion.MeshHost)
				if _, id, _, ok := mesh.ParseHostname(r.Companion.MeshHost); ok && id != "" {
					rememberedIDs[strings.ToLower(id)] = true
				}
			}
		}
	}

	snap := a.peerDiscSnapshot()
	known := map[string]bool{}
	var out []networkPhone
	for _, dp := range snap.Peers {
		np := networkPhoneFromDiscovered(dp, "", "", "")
		lid := strings.ToLower(strings.TrimSpace(np.NodeID))
		if lid == "" || known[lid] || rememberedIDs[lid] {
			continue
		}
		if np.Peer != "" && slices.ContainsFunc(rememberedHosts, func(h string) bool { return mesh.SameDevice(h, np.Peer) }) {
			continue
		}
		known[lid] = true
		out = append(out, np)
	}
	return out
}

// routeWords is a peer's mesh address and route in words, "10.126.126.12 · Direct · 3 ms"; the address
// is left out while it has none.
func routeWords(ip string, direct bool, ms float64) string {
	if ip == "" {
		return wayWords(direct, ms)
	}
	return ip + " · " + wayWords(direct, ms)
}

// wayWords is a network route in words: "Direct · 12 ms" or "Relayed · 48 ms".
func wayWords(direct bool, ms float64) string {
	w := L.WayRelayed()
	if direct {
		w = L.WayDirect()
	}
	if ms > 0 {
		return fmt.Sprintf("%s · %.0f ms", w, ms)
	}
	return w
}

// mdnsWifiCard shows an unpaired phone broadcasting Wireless debugging pairing on the same Wi-Fi.
func (a *App) mdnsWifiCard(k tokens, idx int, svc adb.MDNSService) {
	key := fmt.Sprintf("mdns-wifi-%d", idx)
	phoneShell(key, true).Children(func() {
		phoneHeader(k, key+"-h", func() {
			ui.Box().Style(style.Width(avatarSize), style.Height(avatarSize), style.Radius(radiusMD), style.Background(k.brandSoft), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(iconWifi).Style(style.Width(18), style.Height(18), style.TextColor(k.brandSoftText))
			})
		}, L.HomeDiscoveredSameWifi(), L.HomeDiscoveredWifiHint(), func() {
			pill(key+"-st", L.ActionPairNow(), k.brandSoft, k.brandSoftText)
		}, nil)
		ui.Box().Style(style.Grow(1))
		ui.Row().Key(key + "-acts").Children(func() {
			ui.PrimaryButton(L.ActionPairNow()).Key(key + "-pair").OnClick(func() {
				a.OpenAddWizard(1)
			})
		})
	})
}

// networkPhoneCard is a dashed card for an unpaired phone discovered in EasyTier MyGo,
// a joined built-in EasyTier network, or local LAN mDNS.
// Clicking Pair & connect opens cross-network Companion pairing without exposing raw mesh IPs (`INV-08`).
func (a *App) networkPhoneCard(k tokens, p networkPhone) {
	c := ui.Current()
	devID := p.NodeID
	if devID == "" {
		_, devID, _, _ = mesh.ParseHostname(p.Peer)
	}
	formattedID := mesh.FormatNodeID(devID)
	key := "netp-" + p.Peer
	if devID != "" {
		key = "netp-" + devID
	}
	detail := L.InNetworkNever(p.Network)
	if formattedID != "" {
		detail = formattedID
	}
	phoneShell(key, true).Children(func() {
		phoneHeader(k, key+"-h", func() {
			phoneAvatar(avatarSize, phoneLogo(p.Name), nil, p.Name)
		}, p.Name, detail, func() {
			if p.Network != "" {
				pill(key+"-net", p.Network, k.brandSoft, k.brandSoftText)
			}
		}, nil)
		ui.Row().Key(key+"-route").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			col := k.warn
			if p.Direct {
				col = k.good
			}
			statusDot(col)

			ui.Text(wayWords(p.Direct, p.Latency)).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true))
		})

		ui.Text(L.NetworkPairCardHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		busy := false
		if devID != "" {
			busy = a.cardWorkLine(k, key, "net:"+devID)
		}
		ui.Box().Style(style.Grow(1))
		ui.Row().Key(key+"-acts").Style(style.Gap(6), style.Wrap(true)).Children(func() {
			ui.PrimaryButton(L.NetworkPairConnect()).Key(key + "-pair").Disabled(busy).OnClick(func() {
				a.PairMeshPhone(p)
			})
			if formattedID != "" {
				ui.Button(L.ActionCopyID()).Key(key + "-copy").OnClick(func() {
					c.WriteClipboard(formattedID)
					c.Toast(L.Copied())
				})
			}

		})
	})
}

// startRename opens the Rename editor for the remembered phone hash.
func (a *App) startRename(hash string) {
	r, ok := a.RememberedFor(hash)
	if !ok {
		return
	}
	a.update(func() {
		a.renaming = hash
		a.renameText = r.displayName()
	})
}

// renameSlot keeps the active editor alive across discovery, telemetry and progress changes.
func (a *App) renameSlot(rev *ui.Signal[uint64], phone string) {
	ui.DynamicOn(func() string { rev.Get(); a.mu.Lock(); defer a.mu.Unlock(); return a.renaming }, func(hash string) {
		if hash != "" && (phone == "" || hash == phone) {
			a.renameEditor(tok(), hash)
		}
	})
}

// renameEditor is the Rename card above the phones: the avatar, the field (Enter saves,
// Escape leaves it; empty goes back to the phone's own name), Cancel and Save.
func (a *App) renameEditor(k tokens, hash string) {
	r, ok := a.RememberedFor(hash)
	if !ok {
		return
	}

	done := func(save bool) {
		a.mu.Lock()
		text := a.renameText
		a.renaming = ""
		a.mu.Unlock()
		defer a.refreshViews()
		if save {
			a.SetAlias(hash, text)
			a.refreshTray()
		}
	}

	ui.Row().Key("rename-card").Style(style.Width(style.Fill), style.Padding(14), style.Gap(12), style.Radius(cardRadius), style.Align(style.Center), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(k.brand)).OnShortcut(0, ui.KeyEscape, func() { done(false) }).Children(func() {
		phoneAvatar(avatarLarge, phoneLogo(r.Maker, r.Brand, r.Model, r.Name), nil, r.displayName())
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(L.RenameLabel()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))

			in := ui.TextInput(a.draft(&a.renameText))
			in.Key("rename-input").Label(L.ActionRename()).Style(style.Width(style.Fill)).AutoFocus()
			in.OnSubmit(func() {
				done(true)
			})

			ui.Text(L.RenameHint(r.Name)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		})
		ui.Button(L.ActionCancel()).Key("rename-cancel").OnClick(func() {
			done(false)
		})
		ui.PrimaryButton(L.ActionSave()).Key("rename-save").OnClick(func() {
			done(true)
		})
	})
}

// phoneMark returns the avatar parts of the device hash: its maker's mark, the VM glyph for an
// emulator, and its name.
func (a *App) phoneMark(hash string) (*ui.SVG, *ui.SVG, string) {
	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	a.mu.Unlock()
	for _, d := range devs {
		if d.HardwareHash == hash || d.Target.DeviceHash == hash {
			if isEmulator(d) {
				return nil, iconVM, a.phoneName(d)
			}
			return deviceLogo(d), nil, a.phoneName(d)
		}
	}
	if r, ok := a.RememberedFor(hash); ok {
		return phoneLogo(r.Maker, r.Brand, r.Model, r.Name), nil, r.displayName()
	}
	return nil, iconDevices, "Android"
}

// sessionPhone is the name of the phone a session shows.
func (a *App) sessionPhone(s *SessionWindow) string {
	_, _, name := a.phoneMark(s.spec.DeviceKey)
	return name
}

// compHashConnected reports whether this phone's Companion is currently reachable.
func (a *App) compHashConnected(hash string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.companionLiveLocked(hash)
}

// revokeDisplay removes only the phone's recorded AndroFuse streaming association.
func (a *App) revokeDisplay(d DiscoveredDevice) {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.mainWindow(), Title: L.RevokeDisplay(), Message: L.ScreenGrantConfirm(), Buttons: []string{L.RevokeDisplay(), L.ActionCancel()}, DefaultButton: 1, CancelButton: 1, DestructiveButtons: []int{0}})
	if err != nil || res.Button != 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, _, err := a.ensureADBAndLeases()
	if err == nil {
		err = scrcpy.ManageGrant(ctx, client, d.Target.Serial, true)
	}
	if err != nil {
		a.setCardWork(d.HardwareHash, cardWork{Note: L.ShareUnavailable()})
		return
	}
	a.setCardWork(d.HardwareHash, cardWork{})
	a.toast(L.ShareDone())
}

// cameraFacing is the default phone camera (Settings › Camera and microphone).
func (a *App) cameraFacing() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.prefs.FrontCamera {
		return "front"
	}
	return "back"
}

var _ = companion.LocalSocket

// cardWork is what a phone card shows about the last thing started from it: Busy while it runs
// (the card's buttons wait), then Note when it failed, in plain words.
type cardWork struct {
	Busy, Note string
}

// setCardWork sets what hash's card shows; an empty cardWork clears it.
func (a *App) setCardWork(hash string, w cardWork) {
	a.update(func() {
		if a.cardWork == nil {
			a.cardWork = map[string]cardWork{}
		}
		if w == (cardWork{}) {
			delete(a.cardWork, hash)
			return
		}
		a.cardWork[hash] = w
	})
}

// cardWorkLine draws hash's card progress (a spinner and what it is doing) or its last failure.
// Returns: true while something runs, so the card's buttons wait.
func (a *App) cardWorkLine(k tokens, key, hash string) bool {
	a.mu.Lock()
	w := a.cardWork[hash]
	a.mu.Unlock()

	switch {
	case w.Busy != "":
		ui.Row().Key(key+"-work").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Spinner().Style(style.Width(14), style.Height(14))

			ui.Text(w.Busy).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.MinWidth(0))
		})
		return true
	case w.Note != "":

		ui.Text(w.Note).Key(key+"-note").Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
	}
	return false
}

// networkWay reports whether remembered phone r is reachable via EasyTier MyGo (EasyTier or
// Tailscale) or a running built-in EasyTier network, and how it is reached in words.
func (a *App) networkWay(r RememberedDevice) (string, bool) {
	if r.Companion == nil {
		return "", false
	}
	if ap, ok := a.assistantPhoneFor(*r.Companion); ok {
		netLabel := ap.NetworkName
		if netLabel == "" {
			netLabel = ap.NetworkKind
		}
		if strings.EqualFold(ap.NetworkKind, "tailscale") && !strings.Contains(strings.ToLower(netLabel), "tailscale") {
			netLabel = "Tailscale · " + netLabel
		}
		if netLabel == "" {
			netLabel = "EasyTier"
		}
		base := L.RouteViaAssistant(netLabel)
		if ap.RTTMs > 0 {
			return fmt.Sprintf("%s · %d ms", base, ap.RTTMs), true
		}
		return base, true
	}
	wantNodeID := strings.ToLower(strings.TrimSpace(r.Companion.NodeID))
	if wantNodeID == "" {
		wantNodeID = strings.ToLower(strings.TrimSpace(r.NodeID))
	}
	if r.Companion.MeshHost == "" && wantNodeID == "" {
		return "", false
	}
	names := map[string]string{}
	for _, n := range a.networks() {
		names[n.ID] = n.shownName()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, v := range a.netViews {
		if !v.Status.Running {
			continue
		}
		for _, p := range v.Info.Peers {
			matched := r.Companion.MeshHost != "" && mesh.SameDevice(p.Hostname, r.Companion.MeshHost)
			if !matched && wantNodeID != "" {
				if kind, pid, _, ok := mesh.ParseHostname(p.Hostname); ok && kind == mesh.KindPhone && strings.EqualFold(pid, wantNodeID) {
					matched = true
				}
			}
			if matched {
				return L.RouteInNetwork(names[id]) + " · " + wayWords(p.Direct, p.Latency), true
			}
		}
	}
	return "", false
}
