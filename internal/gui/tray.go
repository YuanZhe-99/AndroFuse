package gui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"time"

	"github.com/YuanZhe-99/MyGo-UI/reactive"
	shared "github.com/YuanZhe-99/MyGo-UI/tray"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/vm"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// Tray owns the system tray icon and menu on desktop platforms.
type Tray struct {
	panel  *mygo.Window
	router *shared.ClickRouter
	menu   *mygo.Menu
	app    *App
	tray   *mygo.Tray
	dark   bool
}

// NewTray creates the desktop status tray icon on the main thread.
// Returns nil on platforms without tray support (e.g., Android).
func (a *App) NewTray() *Tray {
	t, err := mygo.NewTray(mygo.TrayOptions{
		Icon:    trayPNG(false),
		ToolTip: "AndroFuse",
	})
	if err != nil {
		return nil
	}
	tr := &Tray{app: a, tray: t, dark: t.Dark()}
	_ = t.SetIcon(trayPNG(tr.dark), false)
	t.OnAppearanceChange(func() {
		tr.dark = t.Dark()
		_ = t.SetIcon(trayPNG(tr.dark), false)
	})
	tr.Refresh()
	if runtime.GOOS == "windows" {
		tr.router = shared.NewClickRouter(tr.showPanel, tr.hidePanel, a.Focus, func() bool { return tr.panel != nil })
		t.OnClick(tr.router.Click)
		t.OnRightClick(func() { tr.router.RightClick(); tr.Refresh(); t.SetMenu(tr.menu); defer t.SetMenu(nil); t.PopUpMenu() })
		t.OnFileDrop(a.stageFiles)
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tr.router.Cancel(); tr.hidePanel() })
	}
	return tr
}

// Refresh rebuilds the tray menu (design/README.md, "Tray"): the state in one line, the local
// assistant's stop while it runs, one submenu per phone with what it can do without the main
// window, Connect a phone…, the open pictures, the networks as switches, Android on this PC, and
// Show, Settings and Quit.
func (tr *Tray) Refresh() {
	if tr == nil || tr.tray == nil {
		return
	}
	tr.menu = mygo.NewMenu(tr.app.trayItems())
	if tr.panel != nil {
		tr.panel.SetTitle(L.QuickPanel())
	}
	if runtime.GOOS != "windows" {
		tr.tray.SetMenu(tr.menu)
	}
}

// panelBounds anchors the panel to the status icon in the monitor's available DIP rectangle.
func panelBounds(icon, work mygo.Rectangle) mygo.Rectangle {
	return sizedPanelBounds(icon, work, panelHeight)
}

// sizedPanelBounds keeps the appropriate edge attached to the icon as the content changes.
func sizedPanelBounds(icon, work mygo.Rectangle, height int) mygo.Rectangle {
	w, h := min(panelWidth, max(1, work.Width-2*panelInset)), min(height, max(1, work.Height-2*panelInset))
	x, y := icon.X+(icon.Width-w)/2, icon.Y-h-panelInset
	if y < work.Y {
		y = icon.Y + icon.Height + panelInset
	}
	return mygo.Rectangle{X: max(work.X+panelInset, min(x, work.X+work.Width-w-panelInset)), Y: max(work.Y+panelInset, min(y, work.Y+work.Height-h-panelInset)), Width: w, Height: h}
}

// contentHeight limits the session list to the work area while keeping idle flyouts short.
func (tr *Tray) contentHeight() int {
	a := tr.app
	p, ok := a.currentPhone()
	rows := len(a.sessionsSorted())
	height := panelBaseH
	if ok {
		height += panelModesH
		apps := orderedApps(a.appsForDevice(p.hash), a.library(p.hash).Favorites)
		if len(apps) > 0 {
			height += panelShelfHeaderH + int(panelShelfHeight(len(apps)))
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ok && len(a.sharing[p.hash].Paths) > 0 {
		height += panelTransferH
	}
	if !ok {
		for _, r := range a.remembered {
			if r.Companion != nil {
				rows++
			}
		}
	}
	if a.mcpStatus.Enabled {
		height += panelRowH
	}
	return min(panelHeight, height+rows*panelRowH)
}

// panelShelfHeight fits the two-row favorites grid to its actual item count.
func panelShelfHeight(count int) float32 {
	if count <= 4 {
		return panelShelfRowH
	}
	return panelShelfRowH*2 + 4
}

// showPanel mounts a fresh lightweight native window and leaves the launcher hidden.
func (tr *Tray) showPanel() {
	if tr.panel != nil {
		return
	}
	icon := tr.tray.Bounds()
	work := mygo.Screen.DisplayMatching(icon).WorkArea
	if icon.Width == 0 {
		icon.X = work.X + work.Width
		icon.Y = work.Y + work.Height
	}
	r := sizedPanelBounds(icon, work, tr.contentHeight())
	w := mygo.NewWindow(mygo.WindowOptions{Title: L.QuickPanel(), Hidden: true, Width: r.Width, Height: r.Height, Frameless: true, DisableResize: true, AlwaysOnTop: true, SkipTaskbar: true, Content: ui.View(tr.panelView)})
	tr.panel = w
	tr.app.observeDesktopWindow(w)
	w.SetSkipTaskbar(true)
	w.SetPosition(r.X, r.Y)
	w.OnBlur(func() {
		time.AfterFunc(100*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				if tr.panel == w && !w.IsFocused() {
					tr.hidePanel()
				}
			})
		})
	})
	w.OnClosed(func() {
		if tr.panel == w {
			tr.panel = nil
			tr.router.PanelClosed()
		}
	})
	w.Show()
	w.Focus()
}

// hidePanel releases the window and only its own subscriptions.
func (tr *Tray) hidePanel() {
	if w := tr.panel; w != nil {
		tr.panel = nil
		w.Close()
	}
}

// panelView exposes live devices, favorites, running sessions and immediate controls while keeping
// its session list scroll view mounted across background refreshes.
func (tr *Tray) panelView() {
	a := tr.app
	desktopThemes(ui.Current())
	rev := a.views.mount()
	if tr.tray != nil {
		ui.Watch(func() int { rev.Get(); return tr.contentHeight() }, func(height, previous int) {
			if height == previous || tr.panel == nil {
				return
			}
			icon := tr.tray.Bounds()
			if icon.Width == 0 {
				return
			}
			tr.panel.SetBounds(sizedPanelBounds(icon, mygo.Screen.DisplayMatching(icon).WorkArea, height))
		})
	}
	scrolls := reactive.ScrollRegistry{}
	ui.Shortcut(0, ui.KeyEscape, tr.hidePanel)
	ui.Column().Key("quick").Style(shared.TrayPanelSurface(false, runtime.GOOS, panelWidth, cardPad, radiusLG), s.Width(s.Fill), s.Height(s.Fill), s.Gap(gap)).Children(func() {
		scrolls.Track(ui.ScrollView().Key("tray-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)), "tray-scroll").Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
				ui.Dynamic(func() {
					rev.Get()
					p, ok := a.currentPhone()
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
						appMark(22)
						if ok {
							a.phoneSelector(p, tr.hidePanel)
						} else {
							ui.Text(L.AppName()).Style(s.FontWeight(s.Bold))
						}
						ui.Box().Style(s.Grow(1))
						iconBtn("full", iconPopOut, L.TrayShow(), false).OnClick(func() { tr.hidePanel(); a.Focus() })
					})
					if ok {
						a.quickModes(p, tr.hidePanel)
						a.mu.Lock()
						batch := a.sharing[p.hash]
						a.mu.Unlock()
						if len(batch.Paths) > 0 {
							ui.Button(fmt.Sprintf("%s  %d / %d", L.FileCenter(), batch.Completed, len(batch.Paths))).OnClick(func() { tr.hidePanel(); a.choosePage(pageFiles); a.Focus() })
							if batch.TotalBytes > 0 {
								ui.ProgressBar(float32(batch.Acknowledged) / float32(batch.TotalBytes)).Style(s.Width(s.Fill))
							}
						}
						apps := orderedApps(a.appsForDevice(p.hash), a.library(p.hash).Favorites)
						if len(apps) > 0 {
							ui.Text(L.Starred()).Style(s.FontWeight(s.Bold), s.FontSize(sizeSmall))
							a.appGrid(p, apps[:min(len(apps), 8)], false, true, false, tr.hidePanel).Style(s.Height(panelShelfHeight(len(apps))), s.Width(s.Fill), s.NoShrink(true))
						} else {
							ui.Button(L.LauncherAll()).OnClick(func() { tr.hidePanel(); a.choosePage(pageHome); a.Focus() })
						}
					} else {
						ui.PrimaryButton(L.NavAddPhone()).OnClick(func() { tr.hidePanel(); a.OpenAddWizard(0) })
					}
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						rev.Get()
						k := tok()
						_, ok := a.currentPhone()
						for _, sw := range a.sessionsSorted() {
							sw := sw
							a.navRow(k, "jump-"+sw.spec.ID, false, false, func() { a.sessionIcon(sw, avatarSmall) }, a.paneLabel(sw), a.sessionPhone(sw), func() { tr.hidePanel(); sw.FocusWindow() })
						}
						if !ok {
							a.mu.Lock()
							phones := append([]RememberedDevice(nil), a.remembered...)
							a.mu.Unlock()
							for _, r := range phones {
								r := r
								if r.Companion != nil {
									ui.Button(r.displayName() + " · " + L.ActionReconnectNow()).Style(s.Width(s.Fill)).Tooltip(r.displayName()).OnClick(func() { a.ReconnectCompanion(r.HardwareHash) })
								}
							}
						}
					})
				})
			})
		})
		ui.Dynamic(func() {
			rev.Get()
			p, ok := a.currentPhone()
			a.mu.Lock()
			on := a.mcpStatus.Enabled
			a.mu.Unlock()
			if on {
				ui.Button(L.TrayStopAssistant()).OnClick(a.EmergencyStopMCP)
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				if ok {
					iconBtn("quick-send", iconSend, L.ActionSendFile(), false).OnClick(func() { tr.hidePanel(); a.chooseFiles(p.hash) })
				}
				ui.PopoverMenuButton(L.PaneMore(), func(m *ui.Menu) {
					for _, item := range navigation() {
						m.Item(item.name).OnClick(func() { tr.hidePanel(); a.choosePage(item.id); a.Focus() })
					}
					m.Separator()
					m.Item(L.SettingsNetwork()).OnClick(func() { tr.hidePanel(); a.openSettings(setNetwork) })
				}).Key("quick-more")
				ui.Box().Style(s.Grow(1))
				iconBtn("quick-settings", iconSettings, L.NavSettings(), false).OnClick(func() { tr.hidePanel(); a.openSettings("") })
			})
		})
	})
}

// refreshTray rebuilds the tray menu after a change it shows.
func (a *App) refreshTray() {
	a.mu.Lock()
	t := a.tray
	a.mu.Unlock()
	if t != nil {
		mygo.RunOnMain(t.Refresh)
	}
}

// trayItems builds the tray menu's items.
func (a *App) trayItems() []*mygo.MenuItem {
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { go fn() }
	}
	sep := func() *mygo.MenuItem { return &mygo.MenuItem{Type: mygo.MenuItemSeparator} }
	a.mu.Lock()
	devs := append([]DiscoveredDevice(nil), a.devices...)
	mcpOn := a.mcpStatus.Enabled
	vmSt := a.vmStatus
	found := a.update_.Found
	a.mu.Unlock()

	phones := a.launcherPhones()
	online := len(phones)
	_, netWords := a.networkSummary(tokens{})
	items := []*mygo.MenuItem{{Label: L.AppName(), Subtitle: L.TrayState(L.NetSidebar(netWords), online), Disabled: true}}
	if mcpOn {
		items = append(items, &mygo.MenuItem{Label: L.TrayStopAssistant(), Click: click(a.EmergencyStopMCP)})
	}
	items = append(items, sep())

	onlineHashes := make(map[string]bool, len(phones))
	for _, p := range phones {
		onlineHashes[p.hash] = true
		items = append(items, &mygo.MenuItem{Label: p.name, Badge: p.route, Submenu: a.phoneTrayItems(p)})
	}
	for _, r := range a.offlineRemembered(devs) {
		if onlineHashes[r.HardwareHash] || a.compHashConnected(r.HardwareHash) {
			continue
		}
		sub := []*mygo.MenuItem{{Label: L.ConnectGo(), Click: click(func() { a.connectRemembered(r, openAsScreen) })}}
		if r.Companion != nil {
			sub = append(sub, &mygo.MenuItem{Label: L.ShareScreen(), Click: click(func() { a.LaunchCompanionMirror(r.HardwareHash, OpenDefault) })})
		}
		items = append(items, &mygo.MenuItem{Label: r.displayName(), Badge: L.StateOffline(), Submenu: sub})
	}
	items = append(items, &mygo.MenuItem{Label: L.TrayConnectPhone(), Click: func(*mygo.MenuItem, *mygo.Window) { a.openPicker(openAsScreen, "") }}, sep())

	sessions := a.sessionsSorted()
	var open []*mygo.MenuItem
	for _, s := range sessions {
		open = append(open, &mygo.MenuItem{Label: a.paneLabel(s), Click: func(*mygo.MenuItem, *mygo.Window) { s.FocusWindow() }})
	}
	if len(open) > 0 {
		open = append(open, sep(), &mygo.MenuItem{Label: L.TrayCloseAll(), Click: click(a.CloseAllSessions)})
		items = append(items, &mygo.MenuItem{Label: L.TrayOpen(), Badge: fmt.Sprint(len(sessions)), Submenu: open})
	}

	var nets []*mygo.MenuItem
	for _, n := range a.networks() {
		a.mu.Lock()
		v := a.netViews[n.ID]
		a.mu.Unlock()
		state := L.NetNotJoined()
		switch {
		case n.Join && v.Delegated:
			state = L.NetDelegatedBadge()
		case n.Join && v.Status.Running:
			state = L.StateConnected()
		case n.Join && (v.Err != "" || v.Status.LastError != ""):
			state = L.NetSummaryFailed()
		case n.Join:
			state = L.NetSummaryConnecting()
		}
		nets = append(nets, &mygo.MenuItem{Label: n.shownName(), Type: mygo.MenuItemCheckbox, Checked: n.Join, Badge: state,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				if it.Checked {
					go a.JoinNetwork(n.ID)
				} else {
					go a.LeaveNetwork(n.ID)
				}
			}})
	}
	if len(nets) > 0 {
		nets = append(nets, sep())
	}
	nets = append(nets, &mygo.MenuItem{Label: L.TrayNetworkSettings(), Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings(setNetwork) }})
	items = append(items, &mygo.MenuItem{Label: L.SettingsNetwork(), Submenu: nets})

	var vmItems []*mygo.MenuItem
	switch {
	case vmSt.State == vm.StateRunning:
		vmItems = append(vmItems, &mygo.MenuItem{Label: L.VMActionStop(), Click: click(a.StopVM)})
	case len(vmSt.AvailableAVDs) > 0:
		vmItems = append(vmItems, &mygo.MenuItem{Label: L.VMActionStart(), Click: click(func() { a.StartVM(vmSt.AVDName) })})
	default:
		vmItems = append(vmItems, &mygo.MenuItem{Label: L.VMActionDownload(), Click: click(a.ProvisionVM)})
	}
	items = append(items, &mygo.MenuItem{Label: L.VMTitle(), Badge: vmStateWords(vmSt), Submenu: vmItems}, sep())

	if found != nil {
		items = append(items, &mygo.MenuItem{Label: L.UpdateFound(found.Version), Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings(setAbout) }})
	}
	items = append(items,
		&mygo.MenuItem{Label: L.TrayShow(), Click: func(*mygo.MenuItem, *mygo.Window) { a.Focus() }},
		&mygo.MenuItem{Label: L.NavSettings(), Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings("") }},
		&mygo.MenuItem{Label: L.TrayQuit(), Click: func(*mygo.MenuItem, *mygo.Window) { go a.Quit() }},
	)
	return items
}

// phoneTrayItems is one phone's tray submenu: its kinds, a few of its apps, the clipboard and
// files, a screenshot, the phone's screen, and disconnecting.
func (a *App) phoneTrayItems(p launcherPhone) []*mygo.MenuItem {
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { fn() }
	}
	var out []*mygo.MenuItem
	if p.desktop {
		out = append(out, &mygo.MenuItem{Label: L.KindDeX(), Click: click(func() { a.desktopPhone(p, true) })})
	}
	out = append(out, &mygo.MenuItem{Label: L.VirtualDesktop(), Click: click(func() { a.desktopPhone(p, false) })}, &mygo.MenuItem{Label: L.KindScreen(), Click: click(func() { a.mirrorPhone(p) })})
	if inventory := a.appsForDevice(p.hash); len(inventory) > 0 {
		var apps []*mygo.MenuItem
		pinned := orderedApps(inventory, a.library(p.hash).Favorites)
		if len(pinned) == 0 {
			pinned = someApps(inventory, 6)
		}
		for _, ap := range pinned[:min(len(pinned), 8)] {
			apps = append(apps, &mygo.MenuItem{Label: ap.Label, Click: click(func() { a.launchSelected(p, ap, OpenDefault) })})
		}
		apps = append(apps, &mygo.MenuItem{Type: mygo.MenuItemSeparator}, &mygo.MenuItem{Label: L.TrayAllApps(), Click: click(func() { a.openPicker(openAsApp, p.hash) })})
		out = append(out, &mygo.MenuItem{Label: L.KindApp(), Submenu: apps})
	}
	if p.camera {
		out = append(out, &mygo.MenuItem{Label: L.KindCamera(), Click: click(func() { a.cameraPhone(p) })})
	}
	out = append(out, &mygo.MenuItem{Type: mygo.MenuItemSeparator})
	if a.compHashConnected(p.hash) {
		out = append(out,
			&mygo.MenuItem{Label: L.ActionSendClipboard(), Click: click(func() {
				if b, err := mygo.Clipboard.ReadFormat(transfer.Text); err == nil {
					a.sendTextTo(p.hash, string(b))
				}
			})},
			&mygo.MenuItem{Label: L.ActionSendFileMenu(), Click: click(func() { a.chooseFiles(p.hash) })})
	}
	st, _ := a.peerStatusFor(p.hash)
	if !p.remote || st.ScreenShareAllowed && st.DaemonReady && st.DaemonProto >= companion.DaemonProtoWindows {
		out = append(out,
			&mygo.MenuItem{Label: L.ActionScreenshot(), Badge: L.TraySavedToPictures(), Click: click(func() { go a.ScreenshotPhone(p) })},
			&mygo.MenuItem{Label: L.TrayScreenOff(), Click: click(func() { go a.PhoneScreenOff(p) })},
		)
	}
	for _, tr := range p.device.Transports {
		if tr.State == "device" && (tr.Transport == adb.TransportTLSWiFi || tr.Transport == adb.TransportTCP) {
			out = append(out, &mygo.MenuItem{Type: mygo.MenuItemSeparator}, &mygo.MenuItem{Label: L.ActionDisconnectWireless(), Click: click(func() { a.DisconnectWireless(tr.Serial) })})
			break
		}
	}
	return out
}

// someApps picks up to n of the phone's own apps for the tray (in the launcher's order; system
// apps only when it has nothing else).
func someApps(apps []adb.AppEntry, n int) []adb.AppEntry {
	var out []adb.AppEntry
	for _, ap := range apps {
		if !ap.System {
			out = append(out, ap)
		}
		if len(out) == n {
			return out
		}
	}
	if len(out) == 0 && len(apps) > 0 {
		return apps[:min(n, len(apps))]
	}
	return out
}

func trayPNG(darkBar bool) []byte {
	srcBytes := trayDarkPNG
	if darkBar {
		srcBytes = trayLightPNG
	}
	src, err := png.Decode(bytes.NewReader(srcBytes))
	if err != nil {
		return srcBytes
	}
	b := src.Bounds()
	dst := image.NewNRGBA(b)
	tint := color.NRGBA{0x1D, 0x2C, 0x33, 0xff}
	if darkBar {
		tint = color.NRGBA{0xB8, 0xF1, 0xD2, 0xff}
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := src.At(x, y).RGBA()
			dst.SetNRGBA(x, y, color.NRGBA{tint.R, tint.G, tint.B, uint8(a >> 8)})
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, dst)
	return out.Bytes()
}
