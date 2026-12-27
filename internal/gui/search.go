package gui

import (
	"strings"

	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// pickerState is the + picker (Kyokai's): what to open, a search by name or address, the phones,
// and where it opens.
type pickerState struct {
	Open   bool
	Kind   int // openAs*
	Query  string
	Beside bool
	Device string // the phone whose apps show, for the app kind
}

// openPicker opens the + picker on kind; device, when set, goes straight to that phone's apps.
func (a *App) openPicker(kind int, device string) {
	a.update(func() {
		a.picker = pickerState{Open: true, Kind: kind, Device: device, Beside: a.picker.Beside}
		a.searchOpen = false
	})
	a.Focus()
}

// openPickerBeside opens the + picker to open something beside the pane in focus.
func (a *App) openPickerBeside() {
	a.update(func() {
		a.picker = pickerState{Open: true, Kind: a.picker.Kind, Beside: true}
	})
}

// pickerOpen returns where a choice of the picker opens.
func (a *App) pickerOpenIn() OpenIn {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.picker.Beside {
		return OpenSplit
	}
	return OpenDefault
}

// closePicker closes the + picker.
func (a *App) closePicker() {
	a.update(func() { a.picker.Open = false })
}

// kindOffered reports whether d can open as kind, and why not.
func kindOffered(d DiscoveredDevice, kind int) (bool, string) {
	switch kind {
	case openAsDeX:
		if !genuineDeX(d) {
			return false, L.PickerNoDeX()
		}
	case openAsApp:
		if len(d.Apps) == 0 {
			return false, L.PickerNoApps()
		}
	case openAsCamera:
		if isEmulator(d) {
			return false, L.PickerNoCamera()
		}
	}
	return true, ""
}

// pickerPopover draws the + picker under anchor while it is open, keeping its search input and
// scroll views mounted across background refreshes.
func (a *App) pickerPopover(anchor ui.Element, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	open := a.syncedOverlay(&a.picker.Open, rev)
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(dialogSize(pickerW), style.Padding(8), style.Gap(6), style.Radius(radiusLG), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 12, Blur: 32, Color: paneShadow}))

		kindSig := reactive.SyncedSignal(func() int {
			rev.Get()
			a.mu.Lock()
			defer a.mu.Unlock()
			return a.picker.Kind
		})
		firstKind := true
		ui.Watch(kindSig.Get, func(v, _ int) {
			if firstKind {
				firstKind = false
				return
			}
			a.mu.Lock()
			changed := a.picker.Kind != v
			a.picker.Kind = v
			a.mu.Unlock()
			if changed {
				a.refreshViews()
			}
		})
		ui.Segmented(kindSig, L.KindDeX(), L.KindScreen(), L.KindApp(), L.KindCamera()).Key("picker-kind").Style(style.Width(style.Fill))

		type pickerBodyKey struct {
			kind   int
			device string
			dark   bool
			lang   string
		}
		ui.DynamicOn(func() pickerBodyKey {
			rev.Get()
			dark := ui.Current().Theme().Dark
			a.mu.Lock()
			defer a.mu.Unlock()
			return pickerBodyKey{kind: a.picker.Kind, device: a.picker.Device, dark: dark, lang: a.prefs.Language}
		}, func(pk pickerBodyKey) {
			k := tok()
			if pk.kind == openAsApp && pk.device != "" {
				a.pickerAppsPane(k, pk.device, rev, scrolls)
				return
			}
			a.pickerDevicesPane(k, pk.kind, rev, scrolls)
		})
	})
}

// pickerDevicesPane renders the + picker's device list with a mounted search field and scroll view.
func (a *App) pickerDevicesPane(k tokens, kind int, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	filter := a.draft(&a.picker.Query)
	q := ui.TextInput(filter)
	q.Placeholder(L.PickerSearch()).Key("picker-q").Style(style.Width(style.Fill)).AutoFocus()
	var first func()
	scrolls.Track(ui.ScrollView().Key("picker-list").Style(style.Width(style.Fill), style.MaxHeight(380)), "picker-list").Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
			ui.Dynamic(func() {
				rev.Get()
				query := strings.TrimSpace(filter.Get())
				a.mu.Lock()
				devs := append([]DiscoveredDevice(nil), a.devices...)
				a.mu.Unlock()
				first = nil
				row := func(key string, icon func(), title, sub string, enabled bool, onPick func()) {
					if enabled && first == nil {
						first = onPick
					}
					b := ui.ButtonBase().Key(key).Style(style.Width(style.Fill), style.Padding(8), style.Radius(radiusMD)).Label(title).Disabled(!enabled)
					b.Style(style.Hover(style.Background(k.brandSoft)))
					b.Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center), style.Opacity(map[bool]float32{true: 1, false: 0.55}[enabled])).Children(func() {
							icon()
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
								ui.Text(title).Style(style.FontSize(sizeBody), style.SingleLine(true))
								if sub != "" {
									ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true))
								}
							})
						})
					})
					if enabled {
						b.OnClick(func() {
							onPick()
						})
					}
				}
				label := func(key, s string) {
					ui.Text(s).Key(key).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Padding(6, 8, 2, 8))
				}
				match := func(s ...string) bool {
					if query == "" {
						return true
					}
					for _, x := range s {
						if strings.Contains(strings.ToLower(x), strings.ToLower(query)) {
							return true
						}
					}
					return false
				}

				label("picker-phones", L.HomePhones())
				offline := a.offlineRemembered(devs)
				if len(devs) == 0 && len(offline) == 0 && query == "" {
					row("pk-add-empty", func() { iconTile(k, iconPlus) }, L.NavAddPhone(), L.HomeMyPhonesSub(), true, func() {
						a.closePicker()
						a.OpenAddWizard(0)
					})
				}
				for _, d := range devs {
					d := d
					name := a.phoneName(d)
					if d.Target.State != "device" || !match(name, deviceModel(d), d.Target.Serial) {
						continue
					}
					ok, why := kindOffered(d, kind)
					route, _ := a.routeLine(d)
					sub := route
					if !ok {
						sub = why
					}
					row("pk-"+d.HardwareHash, func() {
						glyph := (*ui.SVG)(nil)
						if isEmulator(d) {
							glyph = iconVM
						}
						phoneAvatar(32, deviceLogo(d), glyph, name)
					}, name, sub, ok, func() {
						if kind == openAsApp {
							a.update(func() { a.picker.Device = d.HardwareHash; a.picker.Query = "" })
							return
						}
						a.closePicker()
						a.openKind(d, kind, a.pickerOpenIn())
					})
				}
				for _, r := range offline {
					if !match(r.displayName(), r.Name) {
						continue
					}
					r := r
					if kind == openAsApp && r.Companion != nil {
						apps := a.appsForDevice(r.HardwareHash)
						st, hasSt := a.peerStatusFor(r.HardwareHash)
						if len(apps) > 0 || (hasSt && st.DaemonReady && st.DaemonTrustedDisplay) {
							row("pk-off-"+r.HardwareHash, func() {
								phoneAvatar(32, phoneLogo(r.Maker, r.Brand, r.Model, r.Name), nil, r.displayName())
							}, r.displayName(), L.KindApp(), true, func() {
								if len(apps) == 0 || a.needsCompanionAppFetch(r.HardwareHash) {
									go a.fetchApps(r.HardwareHash, false)
								}
								a.update(func() { a.picker.Device = r.HardwareHash; a.picker.Query = "" })
							})
							continue
						}
					}
					row("pk-off-"+r.HardwareHash, func() {
						phoneAvatar(32, phoneLogo(r.Maker, r.Brand, r.Model, r.Name), nil, r.displayName())
					}, r.displayName(), L.LastConnected(lastSeenWords(r.LastSeen)), true, func() {
						a.closePicker()
						a.connectRemembered(r, kind)
					})
				}
				if query != "" && looksLikeAddress(query) {
					row("pk-addr", func() { iconTile(k, iconGlobe) }, L.PickerConnectAddress(query), L.PickerAddressHint(), true, func() {
						a.closePicker()
						a.update(func() { a.connect.Input, a.connect.OpenAs = query, kind })
						a.ConnectByAddress()
					})
				}
				others := a.othersInNetworks()
				if len(others) > 0 && kind != openAsApp {
					label("picker-net", L.PickerInNetworks())
					for _, o := range others {
						if !match(o.Name, o.IPv4) {
							continue
						}
						o := o
						row("pk-net-"+o.Peer, func() { phoneAvatar(32, phoneLogo(o.Name), nil, o.Name) },
							o.Name, o.Network+" · "+routeWords(o.IPv4, o.Direct, o.Latency), true, func() {
								a.closePicker()
								a.update(func() { a.connect.Input, a.connect.OpenAs = o.IPv4, kind })
								a.ConnectByAddress()
							})
					}
				}
			})
		})
	})
	q.OnSubmit(func() {
		if first != nil {
			first()
		}
	})
	a.pickerFoot(k, rev)
}

// pickerAppsPane resolves the chosen phone's app inventory and renders its searchable grid with a
// persistent scroll view.
func (a *App) pickerAppsPane(k tokens, device string, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	resolve := func() (title string, apps []adb.AppEntry, launch func(adb.AppEntry), companionOnly bool) {
		a.mu.Lock()
		devs := append([]DiscoveredDevice(nil), a.devices...)
		a.mu.Unlock()
		for _, d := range devs {
			if d.HardwareHash == device {
				dev := d
				return a.phoneName(dev), dev.Apps, func(ap adb.AppEntry) {
					a.LaunchAppWindow(dev, ap, a.pickerOpenIn())
				}, false
			}
		}
		if r, ok := a.RememberedFor(device); ok && r.Companion != nil {
			return r.displayName(), a.appsForDevice(r.HardwareHash), func(ap adb.AppEntry) {
				a.LaunchDaemonAppWindow(r.HardwareHash, ap, a.pickerOpenIn())
			}, true
		}
		return "", nil, nil, false
	}

	title, initApps, _, companionOnly := resolve()
	if title == "" {
		a.pickerDevicesPane(k, openAsApp, rev, scrolls)
		return
	}
	if companionOnly && (len(initApps) == 0 || a.needsCompanionAppFetch(device)) {
		go a.fetchApps(device, false)
	}

	ui.Dynamic(func() {
		rev.Get()
		t, _, _, _ := resolve()
		if t == "" {
			t = title
		}
		a.appPickerHead(k, device, t)
	})

	filter := a.draft(&a.picker.Query)
	input := ui.TextInput(filter).Placeholder(L.AppFilterHint())
	input.Key("apps-q").Style(style.Width(style.Fill)).AutoFocus()
	input.OnSubmit(func() {
		_, apps, launch, _ := resolve()
		if launch != nil {
			if matches := matchingApps(apps, filter.Peek()); len(matches) > 0 {
				a.closePicker()
				launch(matches[0])
			}
		}
	})

	scrolls.Track(ui.ScrollView().Key("apps-grid").Style(style.Width(style.Fill), style.MaxHeight(360)), "apps-grid-"+device).Children(func() {
		ui.Dynamic(func() {
			rev.Get()
			query := strings.ToLower(strings.TrimSpace(filter.Get()))
			_, apps, launch, _ := resolve()
			if len(apps) == 0 {
				if st := a.appsFetchFor(device); !st.Busy && st.Err != "" {
					return
				}
				ui.Row().Key("apps-loading").Style(style.Width(style.Fill), style.Padding(24, 12), style.Gap(10), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(16), style.Height(16))
					ui.Text(L.PickerLoadingApps()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
				})
				return
			}
			var shown []adb.AppEntry
			for _, ap := range apps {
				if query == "" && ap.System {
					continue
				}
				if query != "" && !strings.Contains(strings.ToLower(ap.Label), query) && !strings.Contains(strings.ToLower(ap.Package), query) {
					continue
				}
				shown = append(shown, ap)
			}
			if len(shown) == 0 && query == "" {
				shown = apps
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Wrap(true)).Children(func() {
				for _, ap := range shown {
					ap := ap
					tile := ui.ButtonBase().Key("app-"+ap.Package).Style(style.Width(appTileW), style.Padding(appTilePadV, appTilePadH), style.Radius(radiusMD), style.Align(style.Center), style.Justify(style.Center)).Label(ap.Label).Tooltip(ap.Label)
					tile.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
					tile.Children(func() {
						ui.Column().Style(style.Gap(6), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
							if bmp := a.appIconFor(ap.IconPath); bmp != nil {
								ui.Image(bmp).Style(style.Width(appTileIconSz), style.Height(appTileIconSz), style.Radius(10))
							} else {
								ui.Box().Style(style.Width(appTileIconSz), style.Height(appTileIconSz), style.Radius(10), style.Background(k.brandSoft), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
									ui.Text(appInitial(ap.Label)).Style(style.FontWeight(style.Bold), style.FontSize(sizeHeading), style.TextColor(k.brandSoftText))
								})
							}
							ui.Text(ap.Label).Style(style.FontSize(sizeSmall), style.SingleLine(true))
						})
					})
					tile.OnClick(func() {
						a.closePicker()
						if launch != nil {
							launch(ap)
						}
					})
				}
			})
		})
	})
	a.pickerFoot(k, rev)
}

// pickerFoot chooses where the choice opens: on its own, or beside the pane in focus, and offers
// a 1-click "+ Add a phone" button.
func (a *App) pickerFoot(k tokens, rev *ui.Signal[uint64]) {
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	ui.Row().Key("picker-foot").Style(style.Width(style.Fill), style.Gap(8), style.Padding(6, 4, 2, 4), style.Align(style.Center)).Children(func() {
		ui.Text(L.PickerOpensIn()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		choice := reactive.SyncedSignal(func() int {
			rev.Get()
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.picker.Beside {
				return 1
			}
			return 0
		})
		ui.Segmented(choice, L.PickerOwn(), L.PickerBeside()).Key("picker-where").OnChange(func() {
			beside := choice.Peek() == 1
			a.mu.Lock()
			changed := a.picker.Beside != beside
			a.picker.Beside = beside
			a.mu.Unlock()
			if changed {
				a.refreshViews()
			}
		})
		ui.Box().Style(style.Grow(1))
		ui.Button("+ " + L.NavAddPhone()).Key("picker-add-phone").OnClick(func() {
			a.closePicker()
			a.OpenAddWizard(0)
		})
	})
}

// openKind opens d as kind (an openAs* constant) at open.
func (a *App) openKind(d DiscoveredDevice, kind int, open OpenIn) {
	switch kind {
	case openAsDeX:
		a.LaunchDeX(d, false, open)
	case openAsApp:
		a.openPicker(openAsApp, d.HardwareHash)
	case openAsCamera:
		a.LaunchPhoneCamera(d, a.cameraFacing(), open)
	default:
		a.LaunchMirror(d, open)
	}
}

// appPickerHead is the top of the picker's app grid: Back, the phone's name, and Reload apps,
// which fetches the list, names and icons again (fetchApps); under it, why the last fetch failed.
func (a *App) appPickerHead(k tokens, hash, phoneTitle string) {
	st := a.appsFetchFor(hash)
	ui.Row().Key("apps-head").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
		iconBtn("apps-back", iconBack, L.ActionBack(), false).OnClick(func() {
			a.update(func() { a.picker.Device = "" })
		})
		ui.Text(phoneTitle).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.Grow(1), style.SingleLine(true))

		if st.Busy {
			ui.Box().Key("apps-reloading").Style(style.Width(iconButton), style.Height(iconButton), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Spinner().Style(style.Width(16), style.Height(16))
			})
		} else {
			iconBtn("apps-reload", iconRefresh, L.ActionReloadApps(), false).OnClick(func() {
				go a.fetchApps(hash, true)
			})
		}
	})

	if !st.Busy && st.Err != "" {
		ui.Text(st.Err).Key("apps-err").Style(style.FontSize(sizeSmall), style.TextColor(k.badText), style.Width(style.Fill))
	}
}

// toggleSearch opens or closes search (Ctrl K, or the magnifier).
func (a *App) toggleSearch() {
	a.update(func() {
		a.searchOpen = !a.searchOpen
		a.searchQuery = ""
		a.picker.Open = false
	})
}

// searchResult is one row of search.
type searchResult struct {
	key, group, title, sub string
	icon                   func()
	run                    func()
}

// searchResults gathers what matches query, by group, at most six each: open pictures, phones,
// apps (only once something is typed), actions and settings (only once something is typed).
func (a *App) searchResults(query string) []searchResult {
	c := ui.Current()
	words := strings.Fields(strings.ToLower(query))
	matches := func(s ...string) bool {
		all := strings.ToLower(strings.Join(s, " "))
		for _, w := range words {
			if !strings.Contains(all, w) {
				return false
			}
		}
		return true
	}
	var out []searchResult
	add := func(r searchResult, group map[string]int) {
		if group[r.group] < 6 {
			group[r.group]++
			out = append(out, r)
		}
	}
	n := map[string]int{}
	for _, s := range a.sessionsSorted() {
		s := s
		title := a.paneLabel(s)
		if matches(title) {
			add(searchResult{key: "s-" + s.spec.ID, group: L.NavOpen(), title: title, icon: func() { a.sessionIcon(s, 18) }, run: s.FocusWindow}, n)
		}
	}
	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	a.mu.Unlock()
	for _, d := range devs {
		d := d
		name := a.phoneName(d)
		if d.Target.State != "device" || !matches(name, deviceModel(d)) {
			continue
		}
		kind, label := openAsScreen, L.KindScreen()
		if genuineDeX(d) {
			kind, label = openAsDeX, L.KindDeX()
		}
		add(searchResult{key: "d-" + d.HardwareHash, group: L.HomePhones(), title: name, sub: label,
			icon: func() { phoneAvatar(18, deviceLogo(d), nil, name) },
			run:  func() { a.openKind(d, kind, OpenDefault) }}, n)
	}
	if len(words) > 0 {

		for _, d := range devs {
			d := d
			for _, ap := range d.Apps {
				ap := ap
				if !matches(ap.Label, ap.Package) {
					continue
				}
				add(searchResult{key: "a-" + d.HardwareHash + ap.Package, group: L.SearchApps(), title: ap.Label, sub: L.SearchOpenOn(a.phoneName(d)),
					icon: func() {

						if bmp := a.appIconFor(ap.IconPath); bmp != nil {
							ui.Image(bmp).Style(style.Width(18), style.Height(18), style.Radius(4))
						} else {
							ui.Icon(iconAppWin).Style(style.Width(18), style.Height(18))
						}
					},
					run: func() { a.LaunchAppWindow(d, ap, OpenDefault) }}, n)
			}
		}

		for _, r := range a.offlineRemembered(devs) {
			r := r
			if r.Companion == nil {
				continue
			}
			for _, ap := range a.appsForDevice(r.HardwareHash) {
				ap := ap
				if !matches(ap.Label, ap.Package) {
					continue
				}
				add(searchResult{key: "a-off-" + r.HardwareHash + ap.Package, group: L.SearchApps(), title: ap.Label, sub: L.SearchOpenOn(r.displayName()),
					icon: func() {

						if bmp := a.appIconFor(ap.IconPath); bmp != nil {
							ui.Image(bmp).Style(style.Width(18), style.Height(18), style.Radius(4))
						} else {
							ui.Icon(iconAppWin).Style(style.Width(18), style.Height(18))
						}
					},
					run: func() { a.LaunchDaemonAppWindow(r.HardwareHash, ap, OpenDefault) }}, n)
			}
		}
	}
	layoutTitle, nextLayout, layoutIcon := L.NavSwitchTopBar(), "top", iconTopBar
	if a.isTopTabs() {
		layoutTitle, nextLayout, layoutIcon = L.NavSwitchSidebar(), "sidebar", iconSidebar
	}
	actions := []searchResult{
		{key: "x-add", title: L.NavAddPhone(), icon: func() { ui.Icon(iconPlus).Style(style.Width(18), style.Height(18)) }, run: func() { a.OpenAddWizard(0) }},
		{key: "x-connect", title: L.ConnectPhone(), icon: func() { ui.Icon(iconLink).Style(style.Width(18), style.Height(18)) }, run: func() { a.openPicker(openAsScreen, "") }},
		{key: "x-settings", title: L.NavSettings(), icon: func() { ui.Icon(iconSettings).Style(style.Width(18), style.Height(18)) }, run: func() { a.openSettings("") }},
		{key: "x-layout", title: layoutTitle, icon: func() { ui.Icon(layoutIcon).Style(style.Width(18), style.Height(18)) }, run: func() { a.setNavLayout(nextLayout) }},
		{key: "x-sidebar", title: L.SidebarToggle(), icon: func() { ui.Icon(iconSidebar).Style(style.Width(18), style.Height(18)) }, run: func() {
			a.mu.Lock()
			if a.prefs.NavLayout == "top" {
				a.prefs.NavLayout = "sidebar"
				a.prefs.SidebarRail = false
			} else {
				a.prefs.SidebarRail = !a.prefs.SidebarRail
			}
			a.savePrefs()
			a.mu.Unlock()
			a.refreshViews()
		}},
		{key: "x-light", title: L.ThemeLight(), icon: func() { ui.Icon(iconSun).Style(style.Width(18), style.Height(18)) }, run: func() { a.setTheme("light") }},
		{key: "x-dark", title: L.ThemeDark(), icon: func() { ui.Icon(iconMoon).Style(style.Width(18), style.Height(18)) }, run: func() { a.setTheme("dark") }},
		{key: "x-system", title: L.ThemeSystem(), icon: func() { ui.Icon(iconAuto).Style(style.Width(18), style.Height(18)) }, run: func() { a.setTheme("system") }},
	}

	if phone, ok := a.currentSelectedPhone(); ok && phone.online && a.compHashConnected(phone.hash) {
		actions = append(actions, searchResult{key: "x-clip", title: L.ActionSendClipboard(), sub: phone.name, icon: func() { ui.Icon(iconClipboard).Style(style.Width(18), style.Height(18)) },
			run: func() {

				a.sendTextTo(phone.hash, c.Clipboard().Text())
			}})
	}
	for _, r := range actions {
		r.group = L.SearchActions()
		if matches(r.title) {
			add(r, n)
		}
	}
	if len(words) > 0 {

		for _, e := range matchingSettings(query) {
			add(searchResult{key: "set-" + e.key, group: L.NavSettings(), title: e.title, sub: settingsPageName(e.page), icon: func() { ui.Icon(iconSettings).Style(style.Size(navIconSize)) }, run: func() { a.openSetting(e.page, e.key) }}, n)
		}
	}
	return out
}

// searchPalette keeps the search editor mounted while arrow keys move the highlighted result.
func (a *App) searchPalette(k tokens, scrolls reactive.ScrollRegistry) {
	a.mu.Lock()
	open := a.searchOpen
	a.mu.Unlock()
	if !open {
		return
	}

	ui.DialogBase(a.overlay(&a.searchOpen), func(backdrop, panel ui.Element) {

		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.4)), style.Align(style.Center), style.Justify(style.Start), style.Padding(paletteTop, 0, 0, 0))

		panel.Style(dialogSize(paletteW), style.Radius(cardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: paneShadow}), style.Overflow(style.Clip))
		query := a.draft(&a.searchQuery)
		selected := ui.NewSignal(0)
		results := ui.NewMemoFunc(func() []searchResult { return a.searchResults(query.Get()) }, func(_, _ []searchResult) bool { return false })
		ui.Watch(query.Get, func(_, _ string) { selected.Set(0) })
		move := func(by int) {
			if n := len(results.Peek()); n > 0 {
				selected.Set((selected.Peek() + n + by) % n)
			}
		}
		backdrop.OverlayShortcut(0, ui.KeyDown, func() { move(1) }).OverlayShortcut(0, ui.KeyUp, func() { move(-1) })
		ui.Column().Key("search-head").Style(style.Width(style.Fill), style.Padding(gap), style.Gap(4)).Children(func() {
			in := ui.TextInput(query)
			in.Placeholder(L.SearchPlaceholder()).Label(L.SearchOpen()).Key("search-q").Style(style.Width(style.Fill)).AutoFocus()
			in.OnSubmit(func() {
				rows := results.Peek()
				if i := selected.Peek(); i < len(rows) {
					a.toggleSearch()
					rows[i].run()
				}
			})
			ui.Text(L.SearchKeys()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		scrolls.Track(ui.ScrollView().Key("search-list").Style(style.Width(style.Fill), style.MaxHeight(480), style.Padding(6)), "search-list").Children(func() {
			ui.Dynamic(func() {
				results := results.Get()
				ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
					group := ""

					for i, r := range results {
						if r.group != group {
							group = r.group

							ui.Text(group).Key("sg-"+group).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Padding(8, 10, 2, 10))
						}
						r := r
						b := ui.ButtonBase().Key(r.key).Style(style.Width(style.Fill), style.Height(40), style.Padding(0, 10), style.Radius(radiusSM)).Label(r.title)

						active := func() bool { return selected.Get() == i }
						b.Selected(active).Style(style.When(active, style.Background(k.brandSoft)), style.Hover(style.Background(style.Palette.SurfaceHover)))
						ui.Watch(active, func(on, _ bool) {
							if on {
								b.ScrollIntoView(ui.ScrollIntoViewOptions{})
							}
						})
						b.Children(func() {
							ui.Row().Style(style.Height(style.Fill), style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
								r.icon()
								ui.Text(r.title).Style(style.FontSize(sizeBody), style.SingleLine(true), style.MinWidth(0))
								if r.sub != "" {

									ui.Text(r.sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true), style.MinWidth(0))
								}
							})
						})
						b.OnClick(func() {
							a.toggleSearch()
							r.run()
						})
					}

					if len(results) == 0 {

						ui.Text(L.SearchNothing()).Key("search-none").Style(style.FontSize(sizeBody), style.TextColor(k.text3), style.Padding(16))
					}
				})
			})
		})
	})

}

// iconTile is a row's fixed-size icon container.
func iconTile(k tokens, icon *ui.SVG) {

	ui.Box().Style(style.Width(tileSize), style.Height(tileSize), style.NoShrink(true), style.Radius(radiusMD), style.Background(k.brandSoft), style.Align(style.Center), style.Justify(style.Center)).Children(func() {

		ui.Icon(icon).Style(style.Width(navIconSize), style.Height(navIconSize), style.TextColor(k.brandSoftText))
	})
}
