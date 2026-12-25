package gui

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/androidhost"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// pageHome is the main window's Home pane; sessions show as "pane:<id>" or pageSplit.
const pageHome = "home"

// view subscribes each native window for its lifetime. Video has a separate paint path.
func (a *App) view() {
	if runtime.GOOS == "android" {
		androidhost.RenderCompanionView(a.ensureAndroidHost())
		return
	}
	c := ui.Current()
	rev := a.views.mount()
	scrolls := reactive.ScrollRegistry{}
	ui.Shortcut(ui.Cmd, ui.KeyK, a.toggleSearch)
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.openSettings("") })
	ui.Shortcut(0, ui.KeyF2, func() {
		if p, ok := a.currentPhone(); ok {
			a.startRename(p.hash)
		}
	})
	c.Root().Style(style.Background(func() style.Color { rev.Get(); return tok().canvas }))
	sidebar := func(rail bool) { a.sidebar(rail, rev, scrolls) }
	chrome.DesktopShell(chrome.Shell{Margin: paneMargin, Layout: func() chrome.Layout {
		rev.Get()
		a.mu.Lock()
		rail := a.prefs.SidebarRail
		a.mu.Unlock()
		if rail || c.Size().Get().Width < railBreak {
			return chrome.Rail
		}
		return chrome.Sidebar
	}, Sidebar: func() { sidebar(false) }, Rail: func() { sidebar(true) }, Page: func() {
		ui.Dynamic(func() { rev.Get(); a.noticeCards(tok()) })
		type destination struct {
			page  string
			split *paneSplit
		}
		ui.DynamicOn(func() destination { rev.Get(); a.mu.Lock(); defer a.mu.Unlock(); return destination{a.page, a.split} }, func(dst destination) {
			if !a.paneArea() {
				a.workspace(dst.page, rev, scrolls)
			}
		})
	}})
	ui.DynamicOn(func() overlayState { return a.overlayKey(rev) }, func(_ overlayState) {
		k := tok()
		a.settingsSheet(rev, scrolls)
		a.searchPalette(k, scrolls)
		a.addWizardModal(rev, scrolls)
		a.activateModal(rev, scrolls)
	})
}

// sidebar keeps device selection, daily actions, grouped sessions and settings in the same order
// while keeping the + picker anchor and open-session scroll view mounted across background refreshes.
func (a *App) sidebar(rail bool, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	width := sidebarW
	if rail {
		width = railW
	}
	align := style.Stretch
	if rail {
		align = style.Center
	}
	ui.Column().Key("sidebar").Style(style.Width(width), style.NoShrink(true), style.Height(style.Fill), style.Padding(paneMargin), style.Gap(2), style.Align(align)).Children(func() {
		ui.Row().Key("side-top").Style(style.Height(paneHeaderH), style.NoShrink(true), style.Align(style.Center), style.Gap(4)).DragWindow().Children(func() {
			if !rail {
				appMark(24)
				ui.Text(func() string { rev.Get(); return L.AppName() }).Style(style.FontSize(sizeBody), style.FontWeight(style.Bold), style.Grow(1))
			}
			iconBtn("side-toggle", iconSidebar, L.SidebarToggle(), false).OnClick(func() {
				a.mu.Lock()
				defer a.refreshViews()
				a.prefs.SidebarRail = !a.prefs.SidebarRail
				a.savePrefs()
				a.mu.Unlock()
			})
			if !rail {
				a.plusButton("side-plus", rev, scrolls)
			}
		})
		if rail {
			a.plusButton("side-plus", rev, scrolls)
		}
		ui.Dynamic(func() {
			rev.Get()
			k := tok()
			a.mu.Lock()
			page := a.page
			a.mu.Unlock()
			if !rail {
				if p, ok := a.currentPhone(); ok {
					ui.Row().Key("side-phone").Style(style.Width(style.Fill), style.Padding(gap, 6, homeGap, 6), style.Gap(6), style.Align(style.Center)).Children(func() {
						phoneAvatar(avatarSize, phoneLogo(p.device.Profile.Manufacturer), nil, p.name)
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
							a.phoneSelector(p, nil)
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								statusDot(k.brand)
								ui.Text(p.route).Style(style.SingleLine(true), style.TextColor(k.text3), style.FontSize(sizeSmall), style.Shrink(1))
							})
						})
					})
				}
			}
			for _, item := range navigation()[:4] {
				badge := ""
				if item.id == pageAlerts {
					badge = a.unreadBadge()
				}
				a.navRow(k, "nav-"+item.id, rail, page == item.id, func() { ui.Icon(item.icon).Style(style.Width(18), style.Height(18), style.TextColor(k.brandSoftText)) }, item.name, badge, func() { a.choosePage(item.id) })
			}
		})

		scrolls.Track(ui.ScrollView().Key("side-scroll").Style(style.Grow(1), style.Width(style.Fill)), "side-scroll").Children(func() {
			ui.Column().Key("side-open").Style(style.Width(style.Fill), style.Gap(2), style.Align(align)).Children(func() {
				ui.Dynamic(func() {
					rev.Get()
					a.mu.Lock()
					page := a.page
					a.mu.Unlock()
					a.openEntries(tok(), rail, page)
				})
			})
		})
		ui.Dynamic(func() {
			rev.Get()
			k := tok()
			a.mu.Lock()
			page := a.page
			a.mu.Unlock()
			a.navRow(k, "nav-phones", rail, page == pagePhones, func() { ui.Icon(iconDevices).Style(style.Width(18), style.Height(18)) }, L.HomeMyPhones(), "", func() { a.choosePage(pagePhones) })
			a.sidebarFoot(k, rail)
		})
	})
}

// plusButton opens the + picker below it and stays mounted across background refreshes.
func (a *App) plusButton(key string, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	b := ui.ButtonBase().Key(key).Style(style.Width(iconButton), style.Height(iconButton), style.NoShrink(true), style.Radius(radiusSM), style.Align(style.Center), style.Justify(style.Center), style.Background(func() style.Color {
		rev.Get()
		a.mu.Lock()
		open := a.picker.Open
		a.mu.Unlock()
		if open {
			return tok().brandSoft
		}
		return style.Transparent
	}), style.Hover(style.Background(style.Palette.SurfaceHover))).Label(L.PickerOpen()).Tooltip(L.PickerOpen())
	b.Children(func() {
		ui.Icon(iconPlus).Style(style.Width(18), style.Height(18), style.TextColor(func() style.Color {
			rev.Get()
			k := tok()
			a.mu.Lock()
			open := a.picker.Open
			a.mu.Unlock()
			if open {
				return k.brandSoftText
			}
			return k.text2
		}))
	})
	b.OnClick(func() {
		a.openPicker(a.picker.Kind, "")
	})
	a.pickerPopover(b, rev, scrolls)
}

// navRow is one sidebar entry: an icon (or avatar), a title and a muted word after it.
func (a *App) navRow(k tokens, key string, rail, selected bool, icon func(), title, sub string, onClick func()) {
	b := ui.ButtonBase().Key(key).Style(style.Radius(radiusMD)).Label(title).Tooltip(title)
	if rail {

		b.Style(style.Width(touchTargetMin+4), style.Height(touchTargetMin), style.Align(style.Center), style.Justify(style.Center))
	} else {

		b.Style(style.Width(style.Fill), style.Height(touchTargetMin), style.Padding(0, 12))
	}

	switch {
	case selected:

		b.Style(style.Background(k.brandSoft))
	default:
		b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	b.Children(func() {
		row := ui.Row().Style(style.Height(style.Fill), style.Gap(10), style.Align(style.Center))
		if !rail {

			row.Style(style.Width(style.Fill))
		}
		row.Children(func() {
			icon()
			if !rail {
				ui.Text(title).Style(style.FontSize(sizeBody), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				if sub != "" {

					ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true), style.NoShrink(true))
				}
			}
		})
	})
	b.OnClick(func() {
		onClick()
	})
}

// appMark draws AndroFuse's mark at size.
func appMark(size float32) {

	if appIconBitmap != nil {
		ui.Image(appIconBitmap).Style(style.Width(size), style.Height(size), style.Radius(size/4))
	}
}

// openEntries lists the open sessions: a split as a card titled with its phones over its two rows,
// a pane alone as a row, then the sessions in windows of their own.
func (a *App) openEntries(k tokens, rail bool, page string) {
	a.mu.Lock()
	split := a.split
	a.mu.Unlock()
	var docked, popped []*SessionWindow
	for _, s := range a.sessionsSorted() {
		if s.Docked() {
			docked = append(docked, s)
		} else {
			popped = append(popped, s)
		}
	}
	if len(docked) > 0 && !rail {
		ui.Row().Key("side-open-label").Style(style.Width(style.Fill), style.Padding(12, 10, 4, 10)).Children(func() {

			ui.Text(L.NavOpen()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Grow(1))

			ui.Text(strconv.Itoa(len(docked))).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.FontFeatures("tnum"))
		})
	}
	inSplit := map[string]bool{}

	if split != nil {
		sa, sb := a.session(split.A), a.session(split.B)
		if sa != nil && sb != nil {
			inSplit[sa.spec.ID], inSplit[sb.spec.ID] = true, true
			group := func() {
				for _, s := range []*SessionWindow{sa, sb} {
					a.sessionRow(k, s, rail, page == pageSplit, pageSplit)
				}
			}
			if rail {
				group()
			} else {

				ui.Column().Key("side-group").Style(style.Width(style.Fill), style.Padding(4), style.Radius(radiusLG), style.Background(style.Palette.SurfaceHover.Alpha(0.6)), style.Gap(2)).Children(func() {

					ui.Text(a.groupTitle(sa, sb)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true), style.Padding(2, 8))
					group()
				})
			}
		}
	}
	for _, s := range docked {
		if !inSplit[s.spec.ID] {
			a.sessionRow(k, s, rail, page == panePrefix+s.spec.ID, panePrefix+s.spec.ID)
		}
	}
	if len(popped) > 0 {
		if !rail {

			ui.Text(L.NavWindows()).Key("side-win-label").Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Padding(12, 10, 4, 10))
		}
		for _, s := range popped {
			a.sessionRow(k, s, rail, false, windowPrefix+s.spec.ID)
		}
	}
}

// groupTitle names a split group by its phones ("My Fold + Pixel 8 Pro", or one name).
func (a *App) groupTitle(x, y *SessionWindow) string {
	nx, ny := a.sessionPhone(x), a.sessionPhone(y)
	if nx == ny {
		return nx
	}
	return nx + " + " + ny
}

// sessionRow is a session's sidebar entry: the phone's avatar or the app, its name, and the kind.
func (a *App) sessionRow(k tokens, s *SessionWindow, rail, selected bool, target string) {
	title, kind := a.sessionPhone(s), s.kindWord()
	if s.spec.Mode == SessionModeApp && s.spec.Title != "" {
		title, kind = s.spec.Title, a.sessionPhone(s)
	}
	a.navRow(k, "side-"+s.spec.ID, rail, selected, func() { a.sessionIcon(s, avatarSmall) }, title, kind, func() { a.choosePage(target) })
}

// sessionIcon is a session's small icon: for Independent App Windows, the app's icon or an app
// monogram/glyph (never the phone avatar); for all other sessions, the phone's avatar.
func (a *App) sessionIcon(s *SessionWindow, size float32) {

	if s.spec.Mode == SessionModeApp {
		if bmp := s.appIcon(); bmp != nil {
			ui.Image(bmp).Style(style.Width(size), style.Height(size), style.Radius(size/4))
			return
		}
		k := tok()

		ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(size/4), style.Background(k.brandSoft), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if strings.TrimSpace(s.spec.Title) != "" {

				ui.Text(appInitial(s.spec.Title)).Style(style.FontWeight(style.Bold), style.FontSize(size*0.44), style.TextColor(k.brandSoftText))
			} else {

				ui.Icon(iconAppWin).Style(style.Width(size*0.58), style.Height(size*0.58), style.TextColor(k.brandSoftText))
			}
		})
		return
	}
	logo, glyph, name := a.phoneMark(s.spec.DeviceKey)
	phoneAvatar(size, logo, glyph, name)
}

// sidebarFoot holds the networks' state (opens Settings › Network), search, appearance and Settings.
func (a *App) sidebarFoot(k tokens, rail bool) {
	dot, words := a.networkSummary(k)
	footAlign := style.Stretch
	if rail {
		footAlign = style.Center
	}
	ui.Column().Key("side-foot").Style(style.Width(style.Fill), style.Gap(2), style.Align(footAlign)).Children(func() {
		if !rail {
			b := ui.ButtonBase().Key("side-net").Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10), style.Radius(radiusMD)).Label(L.NetSidebar(words)).Tooltip(L.SettingsNetwork())

			b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			b.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {

					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(dot), style.NoShrink(true))

					ui.Text(L.NetSidebar(words)).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.MinWidth(0))
				})
			})
			b.OnClick(func() {
				a.openSettings(setNetwork)
			})
		}
		a.navRow(k, "side-settings", rail, false, func() { ui.Icon(iconSettings).Style(style.Width(18), style.Height(18)) }, L.NavSettings(), "", func() { a.openSettings("") })
		a.mu.Lock()
		on := a.mcpStatus.Enabled
		a.mu.Unlock()
		if on {
			a.navRow(k, "side-stop", rail, false, func() { ui.Icon(iconStop).Style(style.Width(18), style.Height(18), style.TextColor(k.badText)) }, L.TrayStopAssistant(), "", a.EmergencyStopMCP)
		}
	})
}

// networkSummary is the networks' state (combining EasyTier MyGo shared networks and built-in
// EasyTier networks, including delegated ones) as a dot color and a few words.
func (a *App) networkSummary(k tokens) (style.Color, string) {
	nets := a.networks()
	a.mu.Lock()
	views := make(map[string]netView, len(a.netViews))
	for id, v := range a.netViews {
		views[id] = v
	}
	ast := a.assistantSnap
	a.mu.Unlock()
	joined, up, failed := 0, 0, 0
	for _, n := range nets {
		if !n.Join {
			continue
		}
		joined++
		v := views[n.ID]
		switch {
		case v.Delegated || v.Status.Running:
			up++
		case v.Err != "" || v.Status.LastError != "":
			failed++
		}
	}
	shared := 0
	if ast.Enabled && ast.Available {
		shared = len(ast.SharedNetworks)
	}
	switch {
	case joined == 0 && shared == 0:
		return k.text3, L.NetSummaryOff()
	case up == joined && (joined > 0 || shared > 0):
		return k.good, L.NetSummaryConnected()
	case failed > 0 && up == 0 && shared == 0:
		return k.bad, L.NetSummaryFailed()
	default:
		return k.warn, L.NetSummaryConnecting()
	}
}

// setTheme saves and applies the appearance ("system", "light" or "dark").
func (a *App) setTheme(theme string) {
	a.mu.Lock()
	a.prefs.Theme = theme
	a.savePrefs()
	a.syncControlIndices()
	a.mu.Unlock()
	ApplyTheme(theme)
}

// choosePage follows a sidebar choice: a session in its own window comes forward, anything else
// becomes the main window's page.
func (a *App) choosePage(id string) {
	if wid, ok := strings.CutPrefix(id, windowPrefix); ok {
		if sw := a.session(wid); sw != nil {
			sw.FocusWindow()
		}
		return
	}
	a.mu.Lock()
	a.page = id
	a.mu.Unlock()
	a.refreshViews()
}

// iconBtn is a 32-DIP icon button with a tooltip; on draws it in the accent's tint.
func iconBtn(key string, icon *ui.SVG, tip string, on bool) ui.Element {
	k := tok()
	b := ui.ButtonBase().Key(key).Style(style.Width(iconButton), style.Height(iconButton), style.NoShrink(true), style.Radius(radiusSM), style.Align(style.Center), style.Justify(style.Center)).Label(tip).Tooltip(tip)
	fg := k.text2

	switch {
	case on:

		b.Style(style.Background(k.brandSoft))
		fg = k.brandSoftText
	default:
		b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	b.Children(func() {

		ui.Icon(icon).Style(style.Width(18), style.Height(18), style.TextColor(fg))
	})
	return b
}

// windowButtons draws minimize, maximize and close for the frameless main window, at the end of
// the top-right pane's header (Kyokai: the system's would sit half outside the pane).
func (a *App) windowButtons() {
	if runtime.GOOS != "windows" {
		return
	}
	drawWindowButtons(a.mainWindow())
}

// noticeCards are the cards above the panes for what waits on the user: a pairing to confirm on
// the phone, a local assistant's request.
func (a *App) noticeCards(k tokens) {
	a.mu.Lock()
	pairCode, pairModel := a.pairingCode, a.pairingModel
	approvals := append([]approval(nil), a.approvals...)
	a.mu.Unlock()
	a.firstConnectCard(k)

	if pairCode != "" {
		noticeCard(k, "notice-pair", iconShield, false, L.PairOnPhoneTitle(pairModel), L.PairOnPhoneSub(), func() {
			ui.Text(formatPairCode(pairCode)).Style(style.FontWeight(style.Bold), style.FontSize(sizeTitle), style.FontFeatures("tnum"))
			ui.Button(L.ActionCancel()).Key("notice-pair-cancel").OnClick(func() {
				a.CancelPairing()
			})
		})
	}

	for _, ap := range approvals {
		ap := ap
		noticeCard(k, "notice-ap-"+ap.ID, iconSpark, false, ap.Title, ap.Detail, func() {
			ui.Button(L.ApprovalDeny()).Key("ap-deny-" + ap.ID).OnClick(func() {
				a.answerApproval(ap.ID, false)
			})
			ui.PrimaryButton(L.ApprovalAllowOnce()).Key("ap-allow-" + ap.ID).OnClick(func() {
				a.answerApproval(ap.ID, true)
			})
		})
	}
}

// noticeCard is one card above the panes: an accent edge (or the warning color), an icon tile, a
// title and one sentence, and its controls.
func noticeCard(k tokens, key string, icon *ui.SVG, warn bool, title, sub string, controls func()) {
	edge := k.brand
	if warn {
		edge = k.warn
	}
	stack := ui.Current().Size().Get().Width < railBreak
	ui.Row().Key(key).Style(style.Width(style.Fill), style.NoShrink(true), style.Radius(paneRadius), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Overflow(style.Clip)).Children(func() {

		ui.Box().Style(style.Width(noticeEdge), style.Height(style.Fill), style.Background(edge))
		bodyDir := ui.Row
		bodyAlign := style.Center
		if stack {
			bodyDir = ui.Column
			bodyAlign = style.Start
		}
		bodyDir().Style(style.Grow(1), style.MinWidth(0), style.Padding(12, 14), style.Gap(12), style.Align(bodyAlign)).Children(func() {
			info := ui.Row().Style(style.MinWidth(0), style.Gap(12), style.Align(style.Center))
			if stack {
				info.Style(style.Width(style.Fill))
			} else {
				info.Style(style.Grow(1))
			}
			info.Children(func() {
				ui.Box().Style(style.Width(tileSize), style.Height(tileSize), style.Radius(radiusMD), style.Background(k.brandSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {

					ui.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(k.brandSoftText))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))
					if sub != "" {

						ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
					}
				})
			})
			ctrl := ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true))
			if stack {
				ctrl.Style(style.Width(style.Fill))
			} else {
				ctrl.Style(style.NoShrink(true))
			}
			ctrl.Children(controls)
		})
	})
}

// badgeText caps a counter at "99+"; zero hides it.
func badgeText(n int) string {
	if n > navBadgeMax {
		return strconv.Itoa(navBadgeMax) + "+"
	}
	return strconv.Itoa(n)
}

// validPairCode reports whether s is a 6-digit Wireless Debugging pairing code.
func validPairCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

// pill is a small rounded label: tinted fill and same-hue words.
func pill(key, text string, bg, fg style.Color) {
	ui.Row().Key(key).Style(style.Height(24), style.Padding(0, 9), style.Radius(pillRadius), style.Background(bg), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.FontSize(sizeSmall), style.TextColor(fg), style.SingleLine(true))
	})
}

// statusDot is an 8-DIP status dot.
func statusDot(color style.Color) {
	ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(color), style.NoShrink(true))
}

// firstConnectCard offers, for a phone connected over USB for the first time, to install the
// Companion and join the network new phones join; nothing happens without Continue (`INV-11`).
func (a *App) firstConnectCard(k tokens) {
	a.mu.Lock()
	fc := a.firstConnect
	a.mu.Unlock()
	if fc == nil {
		return
	}
	netName := a.pairNetworkName()
	noticeCard(k, "notice-first", iconUsb, false, L.FirstConnectTitle(fc.Name), L.FirstConnectSub(), func() {
		install, join := fc.Install, fc.Join

		{
			choice := ui.NewSignal(install)
			ui.Checkbox(choice, L.FirstConnectInstall()).Key("fc-install").OnChange(func() {
				install = choice.Peek()

				a.mu.Lock()
				if a.firstConnect != nil {
					a.firstConnect.Install = install
				}
				a.mu.Unlock()

				a.refreshViews()
			})
		}

		if netName != "" {
			choice := ui.NewSignal(join)
			ui.Checkbox(choice, L.FirstConnectJoin(netName)).Key("fc-join").OnChange(func() {
				join = choice.Peek()

				a.mu.Lock()
				if a.firstConnect != nil {
					a.firstConnect.Join = join
				}
				a.mu.Unlock()

				a.refreshViews()
			})
		}
		ui.Button(L.FirstConnectLater()).Key("fc-later").OnClick(func() {
			a.update(func() { a.firstConnect = nil })
		})
		ui.PrimaryButton(L.FirstConnectContinue()).Key("fc-go").OnClick(func() {
			a.update(func() { a.firstConnect = nil })
			if fc.Install {
				a.PairCompanionOverADB(fc.Serial, fc.Name, fc.Join && netName != "")
			}
		})
	})
}
