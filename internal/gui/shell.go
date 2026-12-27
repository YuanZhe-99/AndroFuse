package gui

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/YuanZhe-99/MyGo-UI/forms"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo/i18n"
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
	desktopThemes(c)
	a.mu.Lock()
	a.toastContext = c
	a.mu.Unlock()
	ui.OnCleanup(func() {
		a.mu.Lock()
		if a.toastContext == c {
			a.toastContext = nil
		}
		a.mu.Unlock()
	})
	rev := a.views.mount()
	scrolls := reactive.ScrollRegistry{}
	ui.Shortcut(ui.Cmd, ui.KeyK, a.toggleSearch)
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.openSettings("") })
	ui.Shortcut(0, ui.KeyF2, func() {
		if p, ok := a.currentSelectedPhone(); ok {
			a.startRename(p.hash)
		}
	})
	c.Root().Style(style.Background(func() style.Color { rev.Get(); return tok().canvas }))
	ui.DynamicOn(func() string { rev.Get(); return i18n.Locale() }, func(string) {
		sidebar := func(rail bool) { a.sidebar(rail, rev, scrolls) }
		chrome.DesktopShell(chrome.Shell{
			Margin: paneMargin,
			Layout: func() chrome.Layout {
				rev.Get()
				return a.effectiveNavLayout(c.Size().Get().Width)
			},
			Sidebar: func() { sidebar(false) },
			Rail:    func() { sidebar(true) },
			TopTabs: func() { a.topTabs(rev, scrolls) },
			Page: func() {
				ui.Dynamic(func() {
					rev.Get()
					if !a.isTopTabs() && chrome.OwnWindowButtons {
						ui.Column().Style(style.Width(style.Fill), style.PaddingRight(captionWidth+gap)).Children(func() { a.noticeCards(tok()) })
					} else {
						a.noticeCards(tok())
					}
				})
				type destination struct {
					page    string
					split   *paneSplit
					topTabs bool
				}
				ui.DynamicOn(func() destination {
					rev.Get()
					a.mu.Lock()
					defer a.mu.Unlock()
					return destination{a.page, a.split, a.prefs.NavLayout == "top"}
				}, func(dst destination) {
					if !a.paneArea() {
						a.workspace(dst.page, rev, scrolls)
					}
				})
			},
		})
		if chrome.OwnWindowButtons {
			covered := func() bool {
				rev.Get()
				a.mu.Lock()
				defer a.mu.Unlock()
				return a.settingsOpen
			}
			ui.Row().Key("main-caption").AccessHidden(covered).IgnoreInput(covered).Style(style.Position(style.Absolute), style.Align(style.Center),
				style.Top(func() float32 { rev.Get(); y, _ := a.captionPosition(); return y }),
				style.Right(func() float32 { rev.Get(); _, x := a.captionPosition(); return x }),
				style.When(covered, style.Opacity(0)),
			).Children(func() { captionButtons("caption", a.mainWindow(), false) })
		}
	})
	ui.DynamicOn(func() overlayState { return a.overlayKey(rev) }, func(_ overlayState) {
		k := tok()
		a.settingsSheet(rev, scrolls)
		a.searchPalette(k, scrolls)
		a.addWizardModal(rev, scrolls)
		a.activateModal(rev, scrolls)
	})
}

// sidebar renders the approved 4-tier A+B hierarchy in Expanded Sidebar mode (My phones + Target
// Phone Switcher -> subordinated Current Phone Capabilities -> Active Streams -> Footer) and its
// compact Icon Rail counterpart, keeping the + picker anchor and scroll view mounted across updates.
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
		// Top bar: brand mark & title, fold/expand toggle, TopTabs toggle, and + quick picker.
		ui.Row().Key("side-top").Style(style.Height(paneHeaderH), style.NoShrink(true), style.Align(style.Center), style.Gap(2)).DragWindow().Children(func() {
			if !rail {
				appMark(22)
				ui.Text(func() string { rev.Get(); return L.AppName() }).Style(style.FontSize(sizeBody), style.FontWeight(style.Bold), style.Grow(1), style.Padding(0, 0, 0, 4))
			}
			iconBtn("side-toggle", iconSidebar, L.SidebarToggle(), false).OnClick(func() {
				a.mu.Lock()
				defer a.refreshViews()
				a.prefs.SidebarRail = !a.prefs.SidebarRail
				a.savePrefs()
				a.mu.Unlock()
			})
			if !rail {
				iconBtn("side-layout-top", iconTopBar, L.NavSwitchTopBar(), false).OnClick(func() {
					a.setNavLayout("top")
				})
				a.plusButton("side-plus", rev, scrolls)
			}
		})
		if rail {
			iconBtn("side-layout-top", iconTopBar, L.NavSwitchTopBar(), false).OnClick(func() {
				a.setNavLayout("top")
			})
			a.plusButton("side-plus", rev, scrolls)
			ui.Box().Style(style.Width(28), style.Height(1), style.Background(style.Palette.Border), style.Margin(4, 0))
		}

		// Tier 1 (My phones + Current Target Phone Card) & Tier 2 (Current Phone Capabilities).
		ui.Dynamic(func() {
			rev.Get()
			k := tok()
			a.mu.Lock()
			page := a.page
			a.mu.Unlock()
			onlineCnt, totalCnt := a.phoneCounts()
			phonesBadge := ""
			if totalCnt > 0 {
				phonesBadge = strconv.Itoa(onlineCnt) + "/" + strconv.Itoa(totalCnt)
			}
			a.navRow(k, "nav-phones", rail, page == pagePhones, func() {
				fg := k.text2
				if page == pagePhones {
					fg = k.brandSoftText
				}
				ui.Icon(iconDevices).Style(style.Width(18), style.Height(18), style.TextColor(fg))
			}, L.HomeMyPhones(), phonesBadge, func() { a.choosePage(pagePhones) })

			if p, ok := a.currentSelectedPhone(); ok {
				if rail {
					a.railPhoneBadge(k, p)
				} else {
					a.sidebarPhoneCard(k, p)
				}
			}

			caps := navigation()[:4]
			renderCaps := func() {
				for _, item := range caps {
					item := item
					selected := page == item.id || (item.id == pageHome && isAppsPage(page))
					badge := ""
					switch item.id {
					case pageFiles:
						badge = a.filesTransferBadge()
					case pageAlerts:
						badge = a.unreadBadge()
					}
					a.navRow(k, "nav-"+item.id, rail, selected, func() {
						fg := k.text2
						if selected {
							fg = k.brandSoftText
						}
						ui.Icon(item.icon).Style(style.Width(17), style.Height(17), style.TextColor(fg))
					}, item.name, badge, func() { a.choosePage(item.id) })
				}
			}
			if rail {
				renderCaps()
				ui.Box().Style(style.Width(28), style.Height(1), style.Background(style.Palette.Border), style.Margin(4, 0))
			} else {
				ui.Text(L.NavPhoneWorkspace()).Key("side-cap-label").Style(style.FontSize(11), style.TextColor(k.text3), style.Padding(8, 10, 2, 10))
				ui.Row().Key("side-caps").Style(style.Width(style.Fill), style.Padding(0, 0, 2, 8), style.Gap(6), style.Align(style.Stretch)).Children(func() {
					ui.Box().Style(style.Width(subRailW), style.Radius(1), style.Background(k.brand.Alpha(0.35)), style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(renderCaps)
				})
			}
		})

		// Tier 3: Active Streams scrollable section (docked split groups, docked panes, independent windows).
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

		// Tier 4: Fixed footer (Network status pill, Settings, Quick Search, optional MCP stop).
		ui.Dynamic(func() {
			rev.Get()
			a.sidebarFoot(tok(), rail, rev)
		})
	})
}

// sidebarPhoneCard renders the Current Target Phone Switcher Card in Expanded Sidebar Tier 1.
func (a *App) sidebarPhoneCard(k tokens, p launcherPhone) {
	dotCol := k.good
	if !p.online {
		dotCol = k.text3
	}
	glyph := (*ui.SVG)(nil)
	if !p.remote && isEmulator(p.device) {
		glyph = iconVM
	}
	btn := ui.ButtonBase().Key("side-phone-card").Label(L.NavSwitchPhone()).Tooltip(L.NavSwitchPhone()).Style(
		style.Width(style.Fill),
		style.Padding(8, 10),
		style.Margin(4, 0, 2, 0),
		style.Radius(radiusLG),
		style.Background(style.Palette.Surface),
		style.BorderWidth(1),
		style.BorderColor(style.Palette.Border),
		style.Hover(style.Background(k.brandSoft)),
	)
	btn.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			phoneAvatar(32, phoneLogo(p.maker, p.brand, p.model, p.name), glyph, p.name)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Text(p.name).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					if p.online && p.batteryPct >= 0 {
						ui.Text(strconv.Itoa(p.batteryPct)+"%").Style(style.FontSize(11), style.TextColor(k.text3), style.FontFeatures("tnum"), style.NoShrink(true))
					}
				})
				ui.Row().Style(style.Width(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
					statusDot(dotCol)
					ui.Text(p.route).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
				})
			})
			ui.Icon(iconChevDown).Style(style.Width(14), style.Height(14), style.TextColor(k.text3), style.NoShrink(true))
		})
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		a.populatePhoneMenu(m, p.hash, nil)
	})
}

// railPhoneBadge renders the current phone avatar with a live status dot & switcher popover in Rail mode.
func (a *App) railPhoneBadge(k tokens, p launcherPhone) {
	dotCol := k.good
	if !p.online {
		dotCol = k.text3
	}
	glyph := (*ui.SVG)(nil)
	if !p.remote && isEmulator(p.device) {
		glyph = iconVM
	}
	btn := ui.ButtonBase().Key("rail-phone").Label(L.NavSwitchPhone()).Tooltip(p.name+" · "+p.route).Style(
		style.Width(touchTargetMin),
		style.Height(touchTargetMin),
		style.Radius(radiusMD),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Hover(style.Background(k.brandSoft)),
	)
	btn.Children(func() {
		ui.Box().Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			phoneAvatar(24, phoneLogo(p.maker, p.brand, p.model, p.name), glyph, p.name)
			ui.Box().Style(style.Position(style.Absolute), style.Bottom(0), style.Right(0), style.Width(8), style.Height(8), style.Radius(4), style.Background(dotCol), style.BorderWidth(1.5), style.BorderColor(k.canvas))
		})
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		a.populatePhoneMenu(m, p.hash, nil)
	})
}

// topTabs renders Layout 3 (Top Bar mode, chrome.TopTabs): a 40-DIP frameless draggable bar with
// My phones, grouped Current Phone Switcher + capabilities (collapsing text labels on narrow widths),
// Active Stream Tabs strip with close/unsplit & overflow, + picker, network pill, search, theme,
// layout toggle, Settings, and the window's single set of caption buttons.
func (a *App) topTabs(rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	ui.Row().Key("top-bar").Style(style.Height(topBarH), style.NoShrink(true), style.Width(style.Fill), style.Padding(0, 4, 0, 10), style.Gap(6), style.Align(style.Center)).DragWindow().Children(func() {
		appMark(20)
		ui.Dynamic(func() {
			rev.Get()
			winW := ui.Current().Size().Get().Width
			k := tok()
			if winW < topBarTinyW {
				a.compactDestinations(k)
			} else {
				a.topBarLeft(k, winW < topBarCompactW)
			}
			a.topBarStreams(k, winW)
		})
		a.plusButton("top-plus", rev, scrolls)
		ui.Box().Key("top-drag").Style(style.Grow(1), style.MinWidth(10), style.Height(style.Fill)).DragWindow()
		ui.Dynamic(func() {
			rev.Get()
			winW := ui.Current().Size().Get().Width
			a.topBarRight(tok(), winW < topBarCompactW, winW < topBarTinyW, rev)
		})
		a.windowButtons()
	})
}

// compactDestinations preserves all capability tabs and the phone switcher on short title bars.
func (a *App) compactDestinations(k tokens) {
	a.mu.Lock()
	page := a.page
	a.mu.Unlock()
	if p, ok := a.currentSelectedPhone(); ok {
		a.railPhoneBadge(k, p)
	}
	for _, item := range navigation() {
		on := page == item.id || item.id == pageHome && isAppsPage(page)
		if !on && page != pageSplit && !strings.HasPrefix(page, panePrefix) {
			continue
		}
		iconBtn("top-destinations", item.icon, item.name, true).PopoverMenuButton(func(m *ui.Menu) {
			for _, d := range navigation() {
				m.Item(d.name).Checked(page == d.id || d.id == pageHome && isAppsPage(page)).OnClick(func() { a.choosePage(d.id) })
			}
		})
		break
	}
}

// topBarLeft keeps phone identity next to its capabilities.
func (a *App) topBarLeft(k tokens, compact bool) {
	a.mu.Lock()
	page := a.page
	a.mu.Unlock()

	// My phones pill.
	phonesOn := page == pagePhones
	pb := ui.ButtonBase().Key("top-nav-phones").Label(L.HomeMyPhones()).Tooltip(L.HomeMyPhones()).Style(
		style.Height(32),
		style.Padding(0, 9),
		style.Radius(radiusMD),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
	)
	pfg := k.text2
	if phonesOn {
		pb.Style(style.Background(k.brandSoft))
		pfg = k.brandSoftText
	} else {
		pb.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	pb.Children(func() {
		ui.Row().Style(style.Height(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(iconDevices).Style(style.Width(16), style.Height(16), style.TextColor(pfg))
			if !compact {
				ui.Text(L.HomeMyPhones()).Style(style.FontSize(sizeSmall), style.FontWeight(style.Bold), style.TextColor(pfg), style.SingleLine(true))
			}
		})
	})
	pb.OnClick(func() { a.choosePage(pagePhones) })

	ui.Box().Style(style.Width(1), style.Height(20), style.Background(style.Palette.Border), style.NoShrink(true))

	// Grouped Current Phone Switcher | Capabilities capsule.
	ui.Row().Key("top-phone-group").Style(
		style.Height(34),
		style.Padding(0, 4),
		style.Gap(2),
		style.Radius(radiusMD),
		style.Background(style.Palette.Surface),
		style.BorderWidth(1),
		style.BorderColor(style.Palette.Border),
		style.Align(style.Center),
		style.NoShrink(true),
	).Children(func() {
		if p, ok := a.currentSelectedPhone(); ok {
			dotCol := k.good
			if !p.online {
				dotCol = k.text3
			}
			label := p.name
			if !compact && p.online && p.batteryPct >= 0 {
				label += " " + strconv.Itoa(p.batteryPct) + "%"
			}
			phoneWidth := float32(196)
			if compact {
				phoneWidth = topPhoneCompactW
			}
			swBtn := ui.ButtonBase().Key("top-phone-choice").Label(L.NavSwitchPhone()).Tooltip(p.name+" · "+p.route).Style(
				style.Height(28),
				style.Padding(0, 8),
				style.MaxWidth(phoneWidth),
				style.Radius(radiusSM),
				style.Hover(style.Background(k.brandSoft)),
			)
			swBtn.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
					statusDot(dotCol)
					ui.Text(label).Style(style.FontWeight(style.Bold), style.FontSize(sizeSmall), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					ui.Icon(iconChevDown).Style(style.Width(13), style.Height(13), style.TextColor(k.text3), style.NoShrink(true))
				})
			})
			swBtn.PopoverMenuButton(func(m *ui.Menu) {
				a.populatePhoneMenu(m, p.hash, nil)
			})
			ui.Box().Style(style.Width(1), style.Height(18), style.Background(style.Palette.Border), style.Margin(0, 2), style.NoShrink(true))
		}

		shortNames := map[string]string{
			pageHome:   L.NavAppsShort(),
			pageFiles:  L.NavFilesShort(),
			pageAlerts: L.NavAlertsShort(),
			pageClips:  L.NavClipsShort(),
		}
		for _, item := range navigation()[:4] {
			item := item
			selected := page == item.id || (item.id == pageHome && isAppsPage(page))
			badge := ""
			switch item.id {
			case pageFiles:
				badge = a.filesTransferBadge()
			case pageAlerts:
				badge = a.unreadBadge()
			}
			fg := k.text2
			cb := ui.ButtonBase().Key("top-nav-"+item.id).Label(item.name).Tooltip(item.name).Style(
				style.Height(28),
				style.Padding(0, 7),
				style.Radius(radiusSM),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
			)
			if selected {
				cb.Style(style.Background(k.brandSoft))
				fg = k.brandSoftText
			} else {
				cb.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			cb.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
					ui.Icon(item.icon).Style(style.Width(15), style.Height(15), style.TextColor(fg))
					if !compact {
						ui.Text(shortNames[item.id]).Style(style.FontSize(sizeSmall), style.TextColor(fg), style.SingleLine(true))
					}
					if badge != "" {
						ui.Text(badge).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(k.brandSoftText), style.SingleLine(true))
					}
				})
			})
			cb.OnClick(func() { a.choosePage(item.id) })
		}
	})
}

func (a *App) topBarStreams(k tokens, winW float32) {
	a.mu.Lock()
	page, split := a.page, a.split
	a.mu.Unlock()

	type streamTab struct {
		key      string
		title    string
		target   string
		selected bool
		icon     func()
		onClose  func()
		closeTip string
	}
	var tabs []streamTab
	inSplit := map[string]bool{}
	if split != nil {
		sa, sb := a.session(split.A), a.session(split.B)
		if sa != nil && sb != nil {
			inSplit[sa.spec.ID], inSplit[sb.spec.ID] = true, true
			tabs = append(tabs, streamTab{
				key:      "top-tab-split",
				title:    a.groupTitle(sa, sb),
				target:   pageSplit,
				selected: page == pageSplit,
				icon: func() {
					ui.Icon(iconSplitRight).Style(style.Width(14), style.Height(14), style.TextColor(k.brandSoftText))
				},
				onClose:  func() { a.unsplit(sa.spec.ID) },
				closeTip: L.PaneUnsplit(),
			})
		}
	}
	var popped []*SessionWindow
	for _, sw := range a.sessionsSorted() {
		sw := sw
		if !sw.Docked() {
			popped = append(popped, sw)
			continue
		}
		if inSplit[sw.spec.ID] {
			continue
		}
		title := a.paneLabel(sw)
		if sw.spec.Mode == SessionModeApp && sw.spec.Title != "" {
			title = sw.spec.Title
		}
		tabs = append(tabs, streamTab{
			key:      "top-tab-" + sw.spec.ID,
			title:    title,
			target:   panePrefix + sw.spec.ID,
			selected: page == panePrefix+sw.spec.ID,
			icon:     func() { a.sessionIcon(sw, 16) },
			onClose:  sw.Close,
			closeTip: L.CloseSession(),
		})
	}
	if len(tabs) == 0 && len(popped) == 0 {
		return
	}

	maxVisible := 3
	switch {
	case winW < 920:
		maxVisible = 0
	case winW < 1350:
		maxVisible = 1
	case winW < 1540:
		maxVisible = 2
	}
	visible := tabs
	var overflow []streamTab
	if len(tabs) > maxVisible && maxVisible > 0 {
		for i, tab := range tabs {
			if tab.selected && i >= maxVisible {
				tabs[i], tabs[maxVisible-1] = tabs[maxVisible-1], tabs[i]
				break
			}
		}
	}
	if len(tabs) > maxVisible {
		visible = tabs[:maxVisible]
		overflow = tabs[maxVisible:]
	}

	ui.Row().Key("top-streams").Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		for _, tab := range visible {
			tab := tab
			bg := style.Transparent
			borderCol := style.Transparent
			if tab.selected {
				bg = style.Palette.Surface
				borderCol = style.Palette.Border
			}
			ui.Row().Key(tab.key).Style(
				style.Height(30),
				style.MaxWidth(topTabMaxW),
				style.Padding(0, 4, 0, 8),
				style.Gap(4),
				style.Radius(radiusSM),
				style.Background(bg),
				style.BorderWidth(1),
				style.BorderColor(borderCol),
				style.Align(style.Center),
				style.NoShrink(true),
			).Children(func() {
				b := ui.ButtonBase().Key(tab.key+"-sel").Label(tab.title).Tooltip(tab.title).Style(style.Height(style.Fill), style.Grow(1), style.MinWidth(0), style.Align(style.Center))
				b.Children(func() {
					ui.Row().Style(style.Height(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
						tab.icon()
						ui.Text(tab.title).Style(style.FontSize(sizeSmall), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					})
				})
				b.OnClick(func() { a.choosePage(tab.target) })

				cb := ui.ButtonBase().Key(tab.key+"-x").Label(tab.closeTip).Tooltip(tab.closeTip).Style(
					style.Width(20), style.Height(20), style.Radius(radiusXS),
					style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Hover(style.Background(style.Palette.SurfaceHover)),
				)
				cb.Children(func() { ui.Icon(winClose).Style(style.Width(11), style.Height(11), style.TextColor(k.text3)) })
				cb.OnClick(tab.onClose)
			})
		}

		if extra := len(overflow) + len(popped); extra > 0 {
			ob := ui.ButtonBase().Key("top-tabs-overflow").Label(L.TopTabsOverflow()).Tooltip(L.TopTabsOverflow()).Style(
				style.Height(28), style.Padding(0, 7), style.Radius(radiusSM),
				style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
				style.Hover(style.Background(k.brandSoft)), style.NoShrink(true),
			)
			ob.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Gap(3), style.Align(style.Center)).Children(func() {
					ui.Text("+"+strconv.Itoa(extra)).Style(style.FontSize(sizeSmall), style.FontWeight(style.Bold), style.TextColor(k.text2))
					ui.Icon(iconChevDown).Style(style.Width(12), style.Height(12), style.TextColor(k.text3))
				})
			})
			ob.PopoverMenuButton(func(m *ui.Menu) {
				for _, tab := range overflow {
					tab := tab
					m.Item(tab.title).Checked(tab.selected).OnClick(func() { a.choosePage(tab.target) })
				}
				if len(overflow) > 0 && len(popped) > 0 {
					m.Separator()
				}
				for _, sw := range popped {
					sw := sw
					m.Item(a.paneLabel(sw)).OnClick(sw.FocusWindow)
				}
			})
		}
	})
}

func (a *App) topBarRight(k tokens, compact, tiny bool, rev *ui.Signal[uint64]) {
	dot, words := a.networkSummary(k)
	ui.Row().Key("top-right").Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if !tiny {
			nb := ui.ButtonBase().Key("top-net").Label(L.NetSidebar(words)).Tooltip(L.SettingsNetwork()).Style(
				style.Height(28), style.Padding(0, 8), style.Radius(pillRadius),
				style.Hover(style.Background(style.Palette.SurfaceHover)), style.NoShrink(true),
			)
			nb.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					statusDot(dot)
					if !compact {
						ui.Text(words).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true))
					}
				})
			})
			nb.OnClick(func() { a.openSettings(setNetwork) })
		}

		iconBtn("top-search", iconSearch, L.SearchOpen(), false).OnClick(a.toggleSearch)
		if tiny {
			iconBtn("top-more", iconSidebar, L.PaneMore(), false).PopoverMenuButton(func(m *ui.Menu) {
				m.Item(L.NavSwitchSidebar()).OnClick(func() { a.setNavLayout("sidebar") })
				m.Item(L.NetSidebar(words)).OnClick(func() { a.openSettings(setNetwork) })
			})
		} else {
			iconBtn("top-layout-side", iconSidebar, L.NavSwitchSidebar(), false).OnClick(func() { a.setNavLayout("sidebar") })
		}
		preferenceAppearance("top-theme", func() string { rev.Get(); return a.ThemePref() }, a.setTheme)
		iconBtn("top-settings", iconSettings, L.NavSettings(), false).OnClick(func() { a.openSettings("") })
		a.mu.Lock()
		mcpOn := a.mcpStatus.Enabled
		a.mu.Unlock()
		if mcpOn {
			iconBtn("top-stop", iconStop, L.TrayStopAssistant(), false).OnClick(a.EmergencyStopMCP)
		}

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
	b := ui.ButtonBase().Key(key).Selected(selected).Style(style.Radius(radiusMD)).Label(title).Tooltip(title)
	if rail {

		b.Style(style.Width(touchTargetMin), style.Height(touchTargetMin), style.Align(style.Center), style.Justify(style.Center))
	} else {

		b.Style(style.Width(style.Fill), style.Height(touchTargetMin), style.Padding(0, 12))
	}

	switch {
	case selected:

		b.Style(style.Background(k.brandSoft), style.Checked(style.Background(k.brandSoft), style.TextColor(style.Palette.Text)))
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

					ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true), style.MaxWidth(topPhoneCompactW), style.Ellipsis("…"), style.NoShrink(true))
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
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(2, 4, 2, 8)).Children(func() {
						ui.Text(a.groupTitle(sa, sb)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						ub := ui.ButtonBase().Key("side-unsplit").Label(L.PaneUnsplit()).Tooltip(L.PaneUnsplit()).Style(style.Width(22), style.Height(22), style.Radius(radiusXS), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(style.Palette.SurfaceHover)))
						ub.Children(func() { ui.Icon(iconMaximize).Style(style.Width(12), style.Height(12), style.TextColor(k.text3)) })
						ub.OnClick(func() { a.unsplit(sa.spec.ID) })
					})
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

// sidebarFoot holds the networks' state (opens Settings › Network), Settings, quick search
// (Ctrl+K), and the optional local assistant emergency stop.
func (a *App) sidebarFoot(k tokens, rail bool, rev *ui.Signal[uint64]) {
	dot, words := a.networkSummary(k)
	footAlign := style.Stretch
	if rail {
		footAlign = style.Center
	}
	ui.Column().Key("side-foot").Style(style.Width(style.Fill), style.Gap(2), style.Align(footAlign)).Children(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border), style.Margin(4, 0))
		if rail {
			nb := ui.ButtonBase().Key("side-net").Label(L.NetSidebar(words)).Tooltip(L.NetSidebar(words)).Style(
				style.Width(touchTargetMin), style.Height(32), style.Radius(radiusMD),
				style.Align(style.Center), style.Justify(style.Center),
				style.Hover(style.Background(style.Palette.SurfaceHover)),
			)
			nb.Children(func() { statusDot(dot) })
			nb.OnClick(func() { a.openSettings(setNetwork) })
			preferenceAppearance("rail-theme", func() string { rev.Get(); return a.ThemePref() }, a.setTheme)
			a.navRow(k, "side-settings", true, false, func() { ui.Icon(iconSettings).Style(style.Width(18), style.Height(18)) }, L.NavSettings(), "", func() { a.openSettings("") })
		} else {
			b := ui.ButtonBase().Key("side-net").Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10), style.Radius(radiusMD)).Label(L.NetSidebar(words)).Tooltip(L.SettingsNetwork())
			b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			b.Children(func() {
				ui.Row().Style(style.Height(style.Fill), style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					statusDot(dot)
					ui.Text(L.NetSidebar(words)).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.MinWidth(0))
				})
			})
			b.OnClick(func() {
				a.openSettings(setNetwork)
			})
			ui.Row().Key("side-foot-row").Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					a.navRow(k, "side-settings", false, false, func() { ui.Icon(iconSettings).Style(style.Width(18), style.Height(18)) }, L.NavSettings(), "", func() { a.openSettings("") })
				})
				preferenceAppearance("side-theme", func() string { rev.Get(); return a.ThemePref() }, a.setTheme)
				iconBtn("side-search", iconSearch, L.SearchOpen(), false).OnClick(a.toggleSearch)
			})
		}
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

	a.mu.Unlock()
	ApplyTheme(theme)
	a.refreshViews()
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

// iconBtn supplies the shared tool button with a localized name and optional current state.
func iconBtn(key string, icon *ui.SVG, tip string, on bool) ui.Element {
	if on {
		return forms.IconButton(key, tip, icon, nil, nil).Style(style.Background(style.Palette.SurfaceHover)).Selected(true)
	}
	return forms.IconButton(key, tip, icon, nil, nil)
}

// captionPosition anchors both caption layers independently of notices and split-pane contents.
func (a *App) captionPosition() (top, right float32) {
	if a.isTopTabs() {
		return (topBarH - winButtonH) / 2, captionInset
	}
	return paneMargin + (paneHeaderH-winButtonH)/2, paneMargin + captionInset
}

// windowButtons reserves header space for the one main-window caption above the shell.
func (a *App) windowButtons() {
	if chrome.OwnWindowButtons {
		ui.Box().Style(style.Width(captionWidth), style.NoShrink(true))
	}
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
