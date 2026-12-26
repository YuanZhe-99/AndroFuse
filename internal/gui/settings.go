package gui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
	"github.com/YuanZhe-99/AndroFuse/internal/vm"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// Settings pages.
const (
	setGeneral  = "general"
	setPhones   = "phones"
	setCamera   = "camera"
	setNetwork  = "network"
	setVM       = "vm"
	setSecurity = "security"
	setAbout    = "about"
)

// openSettings opens the Settings sheet at page ("" keeps the last one).
func (a *App) openSettings(page string) {
	a.update(func() {
		a.settingsOpen = true
		if page != "" {
			a.settingsPage = page
		}
		if a.settingsPage == "" {
			a.settingsPage = setGeneral
		}
		a.searchOpen, a.picker.Open = false, false
	})
	if a.mainWindow() != nil {
		a.Focus()
	}
	if page == setNetwork {
		a.refreshPeerDiscovery()
	}
}

// settingsPageName names a Settings page.
func settingsPageName(p string) string {
	switch p {
	case setPhones:
		return L.SetPhones()
	case setCamera:
		return L.SetCamera()
	case setNetwork:
		return L.SettingsNetwork()
	case setVM:
		return L.VMTitle()
	case setSecurity:
		return L.SetSecurity()
	case setAbout:
		return L.SetAbout()
	default:
		return L.SettingsGeneral()
	}
}

// settingEntry is one setting search finds.
type settingEntry struct{ key, page, title, words string }

// settingsIndex lists every setting by page, for Settings' and the palette's search.
func settingsIndex() []settingEntry {
	return []settingEntry{
		{"lang", setGeneral, L.SettingsLanguage(), "language"},
		{"look", setGeneral, L.SettingsAppearance(), "theme dark light"},
		{"nav-layout", setGeneral, L.NavLayoutLabel(), "layout sidebar top bar navigation tabs"},
		{"login", setGeneral, L.SetStartAtLogin(), "startup login"},
		{"close", setGeneral, L.SetOnClose(), "tray quit"},
		{"open", setGeneral, L.SetStreamsOpen(), "pane window"},
		{"remembered", setPhones, L.SetRemembered(), "forget rename"},
		{"size", setPhones, L.SetMaxSize(), "resolution 1080p 720p"},
		{"fps", setPhones, L.SetMaxFPS(), "frame rate"},
		{"codec", setPhones, L.SetCodec(), "h.264 h.265 hevc"},
		{"sound", setPhones, L.SetPlaySound(), "audio"},
		{"handoff", setPhones, L.SetHandoff(), "usb wi-fi"},
		{"offer", setPhones, L.SetOfferCompanion(), "companion"},
		{"cam", setCamera, L.SetDefaultCamera(), "front back"},
		{"vcam", setCamera, L.SetCameraForApps(), "webcam virtual"},
		{"mic", setCamera, L.SetMicToPhone(), "microphone"},
		{"nodeid", setNetwork, L.NetNodeIDLabel(), "nodeid device id 4x4"},
		{"assistant-net", setNetwork, L.NetAssistantToggle(), "easytier mygo tailscale assistant"},
		{"nets", setNetwork, L.SetNetworks(), "easytier mesh"},
		{"accept", setNetwork, L.SetAcceptDirect(), "listen port"},
		{"p2p", setNetwork, L.SetTryDirect(), "p2p"},
		{"vmrow", setVM, L.VMTitle(), "emulator virtual machine"},
		{"assistant", setSecurity, L.SetAssistant(), "mcp ai"},
		{"secure-wifi", setSecurity, L.SecureWiFi(), "wi-fi adb"},
		{"updates", setAbout, L.SetUpdates(), "update"},
		{"logs", setAbout, L.SetSaveLogs(), "logs diagnostics"},
	}
}

// settingsSheet is Settings: a sheet over the whole window (Kyokai's), its sections on the left
// under a search, the page on the right; Escape, × or a click outside closes it.
// Navigation and per-page ScrollViews stay mounted across background refreshes so scrolling never
// jumps back to the top.
func (a *App) settingsSheet(rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	c := ui.Current()
	a.mu.Lock()
	open := a.settingsOpen
	a.mu.Unlock()
	if !open {
		return
	}

	k := tok()
	bounds := c.Size().Peek()
	w, h := bounds.Width, bounds.Height
	mx := min(sheetMarginX, max(16, (w-760)/2))
	compact := w < railBreak
	pad := float32(28)
	if compact {
		pad = gap
	}

	currentPage := func() string {
		rev.Get()
		a.mu.Lock()
		p := a.settingsPage
		a.mu.Unlock()
		if p == "" {
			return setGeneral
		}
		return p
	}

	ui.DialogBase(a.overlay(&a.settingsOpen), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.28)))
		panel.Style(style.Width(w-2*mx), style.Height(h-sheetMarginT-sheetMarginB), style.Radius(cardRadius), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: paneShadow}), style.Overflow(style.Clip))
		ui.Row().Key("set-head").Style(style.Width(style.Fill), style.Height(52), style.NoShrink(true), style.Padding(0, 8, 0, 20), style.Align(style.Center)).Children(func() {
			if compact {
				ui.DynamicOn(currentPage, func(page string) {
					ui.PopoverMenuButton(settingsPageName(page), func(m *ui.Menu) {
						for _, id := range []string{setGeneral, setPhones, setCamera, setNetwork, setVM, setSecurity, setAbout} {
							id := id
							m.Item(settingsPageName(id)).Checked(id == page).OnClick(func() {
								a.update(func() { a.settingsPage = id })
								if id == setNetwork {
									a.refreshPeerDiscovery()
								}
							})
						}
					}).Key("category")
				})
				ui.Box().Style(style.Grow(1))
			} else {
				ui.Text(L.NavSettings()).Style(style.FontWeight(style.Bold), style.FontSize(sizeHeading), style.Grow(1))
			}
			iconBtn("set-close", winClose, L.PaneClose(), false).OnClick(func() {
				a.update(func() { a.settingsOpen = false })
			})
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		ui.Row().Key("set-body").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
			if !compact {
				scrolls.Track(ui.ScrollView().Key("set-nav").Style(style.Width(sheetNavW), style.NoShrink(true), style.Height(style.Fill), style.Padding(12, 10)), "set-nav").Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
						search := a.draft(&a.settingsQuery)
						ui.TextInput(search).Placeholder(L.SetSearch()).Key("set-search").Style(style.Width(style.Fill))
						type navKey struct {
							query string
							page  string
						}
						ui.DynamicOn(func() navKey {
							return navKey{query: strings.TrimSpace(search.Get()), page: currentPage()}
						}, func(nk navKey) {
							if nk.query != "" {
								a.settingsHits(k, nk.query, func() { search.Set("") })
								return
							}
							group := func(key, label string) {
								ui.Text(label).Key(key).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Padding(12, 10, 4, 10))
							}
							item := func(id string, icon *ui.SVG) {
								on := nk.page == id
								b := ui.ButtonBase().Key("set-nav-"+id).Style(style.Width(style.Fill), style.Height(36), style.Padding(0, 10), style.Radius(radiusMD)).Label(settingsPageName(id))
								fg := style.Palette.Text
								switch {
								case on:
									b.Style(style.Background(k.brandSoft))
									fg = k.brandSoftText
								default:
									b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
								}
								b.Children(func() {
									ui.Row().Style(style.Height(style.Fill), style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
										ui.Icon(icon).Style(style.Width(18), style.Height(18), style.TextColor(fg))
										ui.Text(settingsPageName(id)).Style(style.FontSize(sizeBody), style.TextColor(fg), style.SingleLine(true))
									})
								})
								b.OnClick(func() {
									a.update(func() { a.settingsPage = id })
									if id == setNetwork {
										a.refreshPeerDiscovery()
									}
								})
							}
							group("sg-pref", L.SetGroupPrefs())
							item(setGeneral, iconSettings)
							group("sg-phones", L.HomePhones())
							item(setPhones, iconDevices)
							item(setCamera, iconCamera)
							group("sg-pc", L.HomeThisComputer())
							item(setNetwork, iconMesh)
							item(setVM, iconVM)
							item(setSecurity, iconShield)
							group("sg-app", L.AppName())
							item(setAbout, iconInfo)
						})
					})
				})
				ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.Border))
			}
			ui.DynamicOn(currentPage, func(page string) {
				scrolls.Track(ui.ScrollView().Key("set-page").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(pad, pad, 40, pad)), "set-page-"+page).Children(func() {
					ui.Column().Key("set-page-"+page).Style(style.Width(style.Fill), style.MaxWidth(pageMaxW), style.Gap(0)).Children(func() {
						switch page {
						case setPhones:
							ui.Dynamic(func() { rev.Get(); a.phonesSettings(k) })
						case setCamera:
							ui.Dynamic(func() { rev.Get(); a.cameraSettings(k) })
						case setNetwork:
							a.networkSettings(k, rev)
						case setVM:
							ui.Dynamic(func() { rev.Get(); a.vmSettings(k) })
						case setSecurity:
							ui.Dynamic(func() { rev.Get(); a.securitySettings(k) })
						case setAbout:
							ui.Dynamic(func() { rev.Get(); a.aboutSettings(k) })
						default:
							ui.Dynamic(func() { rev.Get(); a.generalSettings(k) })
						}
					})
				})
			})
		})
	})
}

// settingsHits replaces the sections while the search holds words: each matching setting with its
// page; choosing one opens that page.
func (a *App) settingsHits(k tokens, query string, clearSearch func()) {
	words := strings.Fields(strings.ToLower(query))

	for _, e := range settingsIndex() {
		all := strings.ToLower(e.title + " " + e.words)
		ok := true
		for _, w := range words {
			ok = ok && strings.Contains(all, w)
		}
		if !ok {
			continue
		}
		e := e
		b := ui.ButtonBase().Key("hit-"+e.key).Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(radiusMD)).Label(e.title)

		b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
		b.Children(func() {
			ui.Column().Style(style.Gap(1)).Children(func() {
				ui.Text(e.title).Style(style.FontSize(sizeBody), style.SingleLine(true))

				ui.Text(settingsPageName(e.page)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true))
			})
		})
		b.OnClick(func() {
			if clearSearch != nil {
				clearSearch()
			}
			a.update(func() { a.settingsPage, a.settingsQuery = e.page, "" })
		})
	}
}

// pageHead is a Settings page's title and one sentence on what it is for.
func pageHead(k tokens, title, lead string) {
	ui.Text(title).Key("page-title").Style(style.FontWeight(style.Bold), style.FontSize(sizeTitle))

	ui.Text(lead).Key("page-lead").Style(style.FontSize(sizeBody), style.TextColor(k.text2), style.Padding(4, 0, 12, 0))
}

// section is a muted title (extra on its right) over a rounded list of rows.
func section(k tokens, key, title string, extra func(), rows func()) {
	ui.Row().Key(key+"-t").Style(style.Width(style.Fill), style.MinHeight(28), style.Padding(20, 0, 8, 0), style.Gap(8), style.Align(style.Center)).Children(func() {

		ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeSmall), style.TextColor(k.text2), style.Grow(1))
		if extra != nil {
			extra()
		}
	})
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Radius(radiusLG), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Overflow(style.Clip)).Children(rows)
}

// srow is a settings row: an icon tile, a title and one sentence, the control at its end; a line
// above every row but the first of its list.
func srow(k tokens, key string, first bool, icon *ui.SVG, title, sub string, control func()) {
	if !first {
		ui.Box().Key(key+"-line").Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
	}
	stack := ui.Current().Size().Peek().Width < 1100
	dir := ui.Row
	alignment := style.Center
	if stack {
		dir = ui.Column
		alignment = style.Start
	}
	dir().Key(key).Style(style.Width(style.Fill), style.MinHeight(rowMinH), style.Padding(12, 14), style.Gap(12), style.Align(alignment)).Children(func() {
		text := ui.Row().Style(style.MinWidth(0), style.Gap(gap), style.Align(style.Center))
		if stack {
			text.Style(style.Width(style.Fill))
		} else {
			text.Style(style.Grow(1))
		}
		text.Children(func() {

			ui.Box().Style(style.Width(tileSize), style.Height(tileSize), style.Radius(radiusMD), style.Background(k.sunk), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {

				ui.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(k.text2))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody))
				if sub != "" {

					ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
				}
			})

		})
		if control != nil {
			ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Wrap(true), style.MaxWidth(style.Fill), style.Align(style.Center)).Children(control)
		}
	})
}

// subRow is a full-width block under the row it belongs to (a form, a list).
func subRow(k tokens, key string, fn func()) {
	ui.Box().Key(key+"-line").Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))

	ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(14, 14, 16, subRowIndent), style.Gap(10), style.Background(k.sunk)).Children(fn)
}

// prefSwitch is a switch bound to a preference; set saves it.
func (a *App) prefSwitch(key string, on bool, label string, set func(p *Prefs, on bool)) {
	v := on

	{
		choice := ui.NewSignal(v)
		ui.Switch(choice, "").Key(key).Label(label).OnChange(func() {
			v = choice.Peek()

			a.mu.Lock()
			set(&a.prefs, v)
			a.savePrefs()
			a.mu.Unlock()

			a.refreshViews()
		})
	}
}

// prefChoice is a segmented choice bound to a preference.
func (a *App) prefChoice(key string, idx int, set func(p *Prefs, i int), labels ...string) {
	v := idx

	{
		choice := ui.NewSignal(v)
		ui.Segmented(choice, labels...).Key(key).OnChange(func() {
			v = choice.Peek()

			a.mu.Lock()
			set(&a.prefs, v)
			a.savePrefs()
			a.mu.Unlock()

			a.refreshViews()
		})
	}
}

func (a *App) generalSettings(k tokens) {
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	pageHead(k, L.SettingsGeneral(), L.SetGeneralLead())
	section(k, "gen-look", L.SetLookTitle(), nil, func() {
		srow(k, "gen-lang", true, iconGlobe, L.SettingsLanguage(), L.SettingsLanguageSub(), func() {

			{
				choice := ui.NewSignal(a.langIndex)
				ui.Segmented(choice, L.LangSystem(), L.LangZhHans(), L.LangEnglish()).Key("lang-seg").OnChange(func() {
					a.langIndex = choice.Peek()

					langs := []string{"", "zh-Hans", "en"}
					a.mu.Lock()
					a.prefs.Language = langs[a.langIndex]
					a.savePrefs()
					a.mu.Unlock()
					mygo.App.SetLocale(a.prefs.Language)

					a.refreshViews()
				})
			}
		})
		srow(k, "gen-theme", false, iconAuto, L.SettingsAppearance(), L.SettingsAppearanceSub(), func() {

			{
				choice := ui.NewSignal(a.themeIndex)
				ui.Segmented(choice, L.ThemeSystem(), L.ThemeLight(), L.ThemeDark()).Key("theme-seg").OnChange(func() {
					a.themeIndex = choice.Peek()

					a.setTheme([]string{"system", "light", "dark"}[a.themeIndex])

					a.refreshViews()
				})
			}
		})
		navIdx := 0
		if p.NavLayout == "top" {
			navIdx = 1
		}
		srow(k, "gen-nav-layout", false, iconTopBar, L.NavLayoutLabel(), L.NavLayoutSub(), func() {
			a.prefChoice("nav-layout-seg", navIdx, func(p *Prefs, i int) {
				if i == 1 {
					p.NavLayout = "top"
				} else {
					p.NavLayout = "sidebar"
				}
			}, L.NavLayoutSidebar(), L.NavLayoutTop())
		})
	})
	section(k, "gen-start", L.SetStartTitle(), nil, func() {
		srow(k, "gen-login", true, iconPower, L.SetStartAtLogin(), L.SetStartAtLoginSub(), func() {
			on := a.openAtLogin

			{
				choice := ui.NewSignal(on)
				ui.Switch(choice, "").Key("login-sw").Label(L.SetStartAtLogin()).OnChange(func() {
					on = choice.Peek()

					a.mu.Lock()
					a.openAtLogin = on
					a.mu.Unlock()
					go func() { _ = mygo.App.SetOpenAtLogin(on) }()

					a.refreshViews()
				})
			}
		})
		tray := p.TrayOnLogin == nil || *p.TrayOnLogin
		srow(k, "gen-tray", false, iconTray, L.SetTrayOnLogin(), L.SetTrayOnLoginSub(), func() {
			a.prefSwitch("tray-sw", tray, L.SetTrayOnLogin(), func(p *Prefs, on bool) { p.TrayOnLogin = &on })
		})
		close := 0
		if p.CloseQuits {
			close = 1
		}
		srow(k, "gen-close", false, winClose, L.SetOnClose(), L.SetOnCloseSub(), func() {
			a.prefChoice("close-seg", close, func(p *Prefs, i int) { p.CloseQuits = i == 1 }, L.SetCloseTray(), L.SetCloseQuit())
		})
	})
	section(k, "gen-open", L.SetOpenTitle(), nil, func() {
		s, ap := 0, 1
		if p.StreamsInWindow {
			s = 1
		}
		if !p.AppsInWindow {
			ap = 0
		}
		srow(k, "gen-streams", true, iconDex, L.SetStreamsOpen(), L.SetStreamsOpenSub(), func() {
			a.prefChoice("streams-seg", s, func(p *Prefs, i int) { p.StreamsInWindow = i == 1 }, L.OpenPaneShort(), L.OpenWindowShort())
		})
		srow(k, "gen-apps", false, iconAppWin, L.SettingsAppsOpen(), L.SettingsAppsOpenSub(), func() {
			a.prefChoice("apps-seg", ap, func(p *Prefs, i int) { p.AppsInWindow = i == 1 }, L.OpenPaneShort(), L.OpenWindowShort())
		})
	})
}

func (a *App) phonesSettings(k tokens) {
	c := ui.Current()
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	pageHead(k, L.SetPhones(), L.SetPhonesLead())
	list := a.rememberedList()
	section(k, "ph-rem", L.SetRemembered(), func() {

		ui.Text(fmt.Sprint(len(list))).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
	}, func() {
		if len(list) == 0 {
			srow(k, "ph-none", true, iconDevices, L.SetRememberedNone(), "", nil)
		}

		for i, r := range list {
			r := r
			srow(k, "ph-"+r.HardwareHash, i == 0, iconDevices, r.displayName(), phoneDetail(r.displayName(), r.Name, r.Android), func() {
				auto := r.AutoReconnect

				ui.Text(L.RememberedAuto()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))

				{
					choice := ui.NewSignal(auto)
					ui.Switch(choice, "").Key("ph-auto-" + r.HardwareHash).Label(L.RememberedAuto()).OnChange(func() {
						auto = choice.Peek()

						a.SetAutoReconnect(r.HardwareHash, auto)

						a.refreshViews()
					})
				}
				iconBtn("ph-more-"+r.HardwareHash, iconMore, L.PaneMore(), false).PopoverMenuButton(func(m *ui.Menu) {
					m.Item(L.ActionRename()).OnClick(func() {
						a.update(func() { a.settingsOpen, a.page = false, pagePhones })
						a.startRename(r.HardwareHash)
					})
					m.Item(L.RememberedForgetPhone()).Danger().OnClick(func() {
						if gone, ok := a.ForgetDevice(r.HardwareHash); ok {
							c.ToastAction(L.RememberedForgotten(gone.displayName()), L.ActionUndo(), func() { a.RestoreDevice(gone) })
						}
					})
				})
			})
		}
	})
	size := map[int]int{0: 0, 1920: 1, 1280: 2}[p.MaxSize]
	fps := 0
	if p.MaxFPS == 30 {
		fps = 1
	}
	codec := map[string]int{"": 0, "h264": 1, "h265": 2}[p.Codec]
	section(k, "ph-pic", L.SetPicture(), nil, func() {
		srow(k, "ph-preset", true, iconModes, L.PicturePreset(), "", func() {
			choice := L.PictureCustom()
			switch {
			case p.MaxSize == 0 && p.MaxFPS == 0 && p.Codec == "":
				choice = L.SetAuto()
			case p.MaxSize == 1280 && p.MaxFPS == 30 && p.Codec == "":
				choice = L.PictureSmooth()
			case p.MaxSize == 1920 && p.MaxFPS == 0 && p.Codec == "":
				choice = L.PictureSharp()
			}
			ui.PopoverMenuButton(choice, func(m *ui.Menu) {
				for i, label := range []string{L.SetAuto(), L.PictureSmooth(), L.PictureSharp()} {
					m.Item(label).Checked(label == choice).OnClick(func() {
						a.update(func() {
							a.prefs.MaxSize = []int{0, 1280, 1920}[i]
							a.prefs.MaxFPS = []int{0, 30, 0}[i]
							a.prefs.Codec = ""
							a.savePrefs()
						})
					})
				}
			}).Key("quality-preset")
		})
		srow(k, "ph-size", false, iconDex, L.SetMaxSize(), L.SetMaxSizeSub(), func() {
			a.prefChoice("size-seg", size, func(p *Prefs, i int) { p.MaxSize = []int{0, 1920, 1280}[i] }, L.SetFollowPhone(), "1080p", "720p")
		})
		srow(k, "ph-fps", false, iconPulse, L.SetMaxFPS(), L.SetMaxFPSSub(), func() {
			a.prefChoice("fps-seg", fps, func(p *Prefs, i int) { p.MaxFPS = []int{0, 30}[i] }, "60", "30")
		})
		srow(k, "ph-codec", false, iconCPU, L.SetCodec(), L.SetCodecSub(), func() {
			a.prefChoice("codec-seg", codec, func(p *Prefs, i int) { p.Codec = []string{"", "h264", "h265"}[i] }, L.SetAuto(), "H.264", "H.265")
		})
		srow(k, "ph-sound", false, iconVolumeOn, L.SetPlaySound(), L.SetPlaySoundSub(), func() {
			a.prefSwitch("sound-sw", !p.MuteSound, L.SetPlaySound(), func(p *Prefs, on bool) { p.MuteSound = !on })
		})
	})
	section(k, "ph-conn", L.SetConnection(), nil, func() {
		srow(k, "ph-handoff", false, iconUsb, L.SetHandoff(), L.SetHandoffSub(), func() {
			a.prefSwitch("handoff-sw", !p.NoUSBHandoff, L.SetHandoff(), func(p *Prefs, on bool) { p.NoUSBHandoff = !on })
		})
		srow(k, "ph-offer", false, iconDevices, L.SetOfferCompanion(), L.SetOfferCompanionSub(), func() {
			a.prefSwitch("offer-sw", !p.NoCompanionOffer, L.SetOfferCompanion(), func(p *Prefs, on bool) { p.NoCompanionOffer = !on })
		})
	})
}

func (a *App) cameraSettings(k tokens) {
	a.mu.Lock()
	p, vcam, mic := a.prefs, a.vcamCap, a.micUplinkActive
	a.mu.Unlock()
	phone, ok := a.currentPhone()
	connected := mic || ok && a.compHashConnected(phone.hash)
	pageHead(k, L.SetCamera(), L.SetCameraLead())
	section(k, "cam-phone", L.SetPhoneCamera(), nil, func() {
		facing := 0
		if p.FrontCamera {
			facing = 1
		}
		srow(k, "cam-facing", true, iconCamera, L.SetDefaultCamera(), L.SetDefaultCameraSub(), func() {
			a.prefChoice("facing-seg", facing, func(p *Prefs, i int) { p.FrontCamera = i == 1 }, L.AVCameraBack(), L.AVCameraFront())
		})
		sub := L.SetCameraForAppsSub()
		if !vcam.MFVirtualCameraAPI {
			sub = L.SetCameraForAppsNoWin11()
		}
		srow(k, "cam-apps", false, iconDownload, L.SetCameraForApps(), sub, func() {
			pill("cam-apps-state", L.SetNotInstalled(), k.sunk, k.text2)
		})
	})
	section(k, "cam-mic", L.SetComputerMic(), nil, func() {
		srow(k, "cam-mic-row", true, iconMic, L.SetMicToPhone(), L.SetMicToPhoneSub(), func() {
			on := mic

			{
				choice := ui.NewSignal(on)
				ui.Switch(choice, "").Key("mic-sw").Label(L.SetMicToPhone()).Disabled(!connected).OnChange(func() {
					on = choice.Peek()

					if on {
						a.StartCompanionMicUplink()
					} else {
						a.StopCompanionMicUplink()
					}

					a.refreshViews()
				})
			}
		})
	})
}

func (a *App) vmSettings(k tokens) {
	a.mu.Lock()
	st := a.vmStatus
	a.mu.Unlock()
	if st.NativeABI == "" {
		st.NativeABI, st.SystemImagePkg, _ = vm.NativeABIForArch(runtime.GOARCH)
	}
	pageHead(k, L.VMTitle(), L.VMLead())
	section(k, "vm-main", L.VMSection(), nil, func() {
		sub := vmStateWords(st)
		if st.StorageBytes > 0 {
			sub += " · " + L.VMSize(fmt.Sprintf("%.1f", float64(st.StorageBytes)/(1<<30)))
		}
		srow(k, "vm-state", true, iconVM, L.VMAndroid(), sub+" · "+L.VMNative(), func() { a.vmAction("vm-act", st) })

		if st.State == vm.StateDownloading {
			subRow(k, "vm-progress", func() {
				ui.ProgressBar(float64(st.ProgressPct) / 100).Key("vm-prog").Style(style.Width(style.Fill))
			})
		}

		if st.LastError != "" {
			subRow(k, "vm-err", func() {

				ui.Text(st.LastError).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			})
		}

		if st.StorageBytes > 0 && st.State != vm.StateDownloading && st.State != vm.StateStarting {
			srow(k, "vm-del", false, iconTrash, L.VMDelete(), L.VMDeleteSub(), func() {
				ui.Button(L.VMDeleteBtn()).Key("vm-del-btn").OnClick(func() {
					a.DeleteManagedVM()
				})
			})
		}
	})
}

func (a *App) securitySettings(k tokens) {
	a.mu.Lock()
	st, notice, allow := a.mcpStatus, a.mcpNotice, slices.Clone(a.prefs.AssistantAllow)
	secureWiFi := a.prefs.SecureWiFi
	a.mu.Unlock()
	pageHead(k, L.SetSecurity(), L.SetSecurityLead())
	section(k, "sec-connection", L.PhoneSectionConnection(), nil, func() {
		srow(k, "sec-wifi", true, iconShield, L.SecureWiFi(), L.SecureWiFiSub(), func() {
			a.prefSwitch("secure-wifi", secureWiFi, L.SecureWiFi(), func(p *Prefs, on bool) { p.SecureWiFi = on })
		})
	})
	section(k, "sec-ai", L.SetAssistant(), nil, func() {
		srow(k, "sec-ai-on", true, iconSpark, L.SetAssistantOn(), L.SetAssistantOnSub(), func() {
			on := st.Enabled

			{
				choice := ui.NewSignal(on)
				ui.Switch(choice, "").Key("ai-sw").Label(L.SetAssistantOn()).OnChange(func() {
					on = choice.Peek()

					if on {
						go a.EnableMCP()
					} else {
						go a.EmergencyStopMCP()
					}

					a.refreshViews()
				})
			}
		})
		subRow(k, "sec-ai-tools", func() {

			ui.Text(L.SetAssistantTools()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
			ui.Row().Key("ai-tiles").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(gap)).Children(func() {

				for _, tool := range []string{toolStatus, toolChecks, toolLaunch} {
					tool := tool
					on := slices.Contains(allow, tool)

					{
						choice := ui.NewSignal(on)
						ui.Checkbox(choice, assistantToolWords(tool)).Key("ai-" + tool).OnChange(func() {
							on = choice.Peek()

							a.mu.Lock()
							if on {
								a.prefs.AssistantAllow = append(a.prefs.AssistantAllow, tool)
							} else {
								a.prefs.AssistantAllow = slices.DeleteFunc(a.prefs.AssistantAllow, func(s string) bool { return s == tool })
							}
							a.savePrefs()
							running := a.mcpStatus.Enabled
							a.mu.Unlock()
							if running {
								go a.EnableMCP()
							}

							a.refreshViews()
						})
					}
				}
			})

			ui.Text(L.SetAssistantAskHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))

			if st.Enabled && st.Addr != "" {

				ui.Text(L.SetAssistantAddress(st.Addr)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.FontFeatures("tnum"))
			}

			if notice != "" {

				ui.Text(notice).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			}
		})
		srow(k, "sec-ai-log", false, iconLog, L.SetAssistantRecent(), "", func() {

			if st.Enabled {
				ui.Button(L.SetStopNow()).Key("ai-stop").OnClick(func() {
					go a.EmergencyStopMCP()
				})
			}
		})

		if len(st.Audit) > 0 {
			subRow(k, "sec-ai-audit", func() {
				start := max(0, len(st.Audit)-5)
				for i, e := range st.Audit[start:] {
					ui.Row().Key(fmt.Sprintf("audit-%d", i)).Style(style.Gap(10)).Children(func() {

						ui.Text(e.Timestamp.Local().Format("15:04")).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.FontFeatures("tnum"))
						ui.Text(auditWords(e.Tool, e.Outcome)).Style(style.FontSize(sizeSmall))
					})
				}
			})
		}
	})
	section(k, "sec-logs", L.SetLogs(), nil, func() {
		srow(k, "sec-scrub", true, iconShield, L.SetScrub(), L.SetAlwaysOn(), nil)
	})
}

// auditWords is one local assistant audit entry in words.
func auditWords(tool, outcome string) string {
	what := assistantToolWords(tool)
	if tool != toolStatus && tool != toolChecks && tool != toolLaunch {
		what = L.ToolSession()
	}
	switch outcome {
	case "ok", "user_allowed_once":
		return L.AuditAllowed(what)
	case "enabled":
		return L.AuditEnabled()
	case "revoked", "stopped", "expired", "disabled":
		return L.AuditStopped()
	case "handler_error":
		return L.AuditFailed(what)
	}
	return L.AuditDenied(what)
}

func (a *App) aboutSettings(k tokens) {
	a.mu.Lock()
	up, d, ready := a.update_, a.diag, a.diagReady
	p := a.prefs
	probing := a.probing
	a.mu.Unlock()
	pageHead(k, L.SetAbout(), L.SetAboutLead())
	section(k, "ab-app", L.AppName(), nil, func() {
		srow(k, "ab-ver", true, iconInfo, "AndroFuse "+version.Version, L.SetLicense(), func() {
			ui.Button(L.SetSourceCode()).Key("ab-src").OnClick(func() {
				_ = mygo.Shell.OpenExternal("https://github.com/YuanZhe-99/AndroFuse")
			})
		})
	})
	section(k, "ab-up", L.SetUpdates(), nil, func() {
		title, sub := L.UpdateUpToDate(), ""
		if !up.LastCheck.IsZero() {
			sub = L.UpdateLastCheck(up.LastCheck.Local().Format("01-02 15:04"))
		}
		switch {
		case !updatesEnabled():
			title, sub = L.UpdateUnavailable(), L.UpdateUnavailableSub()
		case up.Installing:
			title = L.UpdateInstalling(up.Found.Version)
		case up.Found != nil:
			title = L.UpdateFound(up.Found.Version)
		case up.Checking:
			title = L.UpdateChecking()
		}
		srow(k, "ab-up-state", true, iconUpdate, title, sub, func() {

			switch {
			case !updatesEnabled():
			case up.Found != nil && !up.Installing:
				ui.PrimaryButton(L.UpdateInstall()).Key("up-install").OnClick(func() {
					a.InstallUpdate()
				})
			default:
				ui.Button(L.UpdateCheck()).Key("up-check").Disabled(up.Checking || up.Installing).OnClick(func() {
					a.CheckForUpdates()
				})
			}
		})

		if up.Installing {
			subRow(k, "ab-up-prog", func() { ui.ProgressBar(up.Progress).Key("up-prog").Style(style.Width(style.Fill)) })
		}

		if up.Err != "" {
			subRow(k, "ab-up-err", func() {

				ui.Text(up.Err).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			})
		}
		if updatesEnabled() {
			srow(k, "ab-daily", false, iconRefresh, L.UpdateDaily(), "", func() {
				a.prefSwitch("daily-sw", !p.NoDailyCheck, L.UpdateDaily(), func(p *Prefs, on bool) { p.NoDailyCheck = !on })
			})
			mode := map[string]int{"": 0, autoIdle: 1, autoNight: 2}[p.AutoInstall]
			srow(k, "ab-auto", false, iconDownload, L.UpdateAuto(), L.UpdateAutoSub(), func() {
				a.prefChoice("auto-seg", mode, func(p *Prefs, i int) { p.AutoInstall = []string{"", autoIdle, autoNight}[i] }, L.UpdateNever(), L.UpdateIdle(), L.UpdateNight())
			})
		}
	})
	section(k, "ab-pc", L.HomeThisComputer(), func() {
		ui.Button(L.DiagRefresh()).Key("ab-recheck").Disabled(probing).OnClick(func() {
			a.RefreshDiagnostics()
		})
	}, func() {
		check := func(key string, first bool, icon *ui.SVG, title, sub string, ok bool) {
			srow(k, key, first, icon, title, sub, func() {
				if !ready {
					pill(key+"-p", L.ReadyChecking(), k.sunk, k.text2)
				} else if ok {
					pill(key+"-p", L.CheckOK(), k.good.Alpha(0.14), k.goodText)
				} else {
					pill(key+"-p", L.CheckAttention(), k.warn.Alpha(0.16), k.warnText)
				}
			})
		}
		arch := L.CheckNative(d.SelfCheck.NativeArch)
		if d.SelfCheck.IsEmulated {
			arch = L.CheckEmulated(d.SelfCheck.NativeArch)
		}
		check("ab-cpu", true, iconCPU, L.CheckProcessor(), arch, !d.SelfCheck.IsEmulated)
		dec := L.HomeDecodeSoftware()
		if d.SelfCheck.H264HWDecoder && d.SelfCheck.HEVCHWDecoder {
			dec = L.HomeDecodeHardwareBoth()
		} else if d.SelfCheck.H264HWDecoder {
			dec = L.HomeDecodeHardwareH264()
		}
		check("ab-dec", false, iconDex, L.HomePicture(), dec, d.SelfCheck.H264HWDecoder)
		a.mu.Lock()
		adbMissing, adbInstalling, adbPct, adbErr := a.adbMissing, a.adbInstalling, a.adbInstallPct, a.adbInstallErr
		a.mu.Unlock()
		tools := L.CheckToolsMissing()
		switch {
		case adbInstalling:
			tools = L.ADBDownloadingTitle(adbPct)
		case d.ADBFound && d.CoreLoaded:
			tools = L.CheckToolsOK()
		case adbErr != "":
			tools = adbErr
		}
		srow(k, "ab-tools", false, iconUsb, L.CheckTools(), tools, func() {

			switch {
			case adbInstalling:
				ui.Spinner().Style(style.Width(16), style.Height(16))
			case d.ADBFound && d.CoreLoaded && !adbMissing:
				pill("ab-tools-p", L.CheckOK(), k.good.Alpha(0.14), k.goodText)
			case adbErr != "":
				ui.Button(L.ADBActionRetry()).Key("ab-tools-retry").OnClick(func() {
					a.InstallADB()
				})
			default:
				ui.Button(L.ADBActionDownload()).Key("ab-tools-dl").OnClick(func() {
					a.InstallADB()
				})
			}
		})
		srow(k, "ab-miracast", false, iconWifi, L.CheckMiracast(), L.CheckMiracastSub(), func() {
			pill("ab-miracast-p", L.CheckOff(), k.sunk, k.text2)
		})
	})
	ui.Row().Key("ab-buttons").Style(style.Gap(8), style.Padding(12, 0, 0, 0)).Children(func() {
		ui.Button(L.SetOpenDataFolder()).Key("ab-folder").OnClick(func() {
			_ = mygo.Shell.OpenPath(a.stateDir)
		})
		ui.Button(L.SetSaveLogs()).Key("ab-logs").OnClick(func() {
			a.SaveLogs()
		})
	})

	ui.Collapsible(L.SetTechDetails(), a.toggleValue(&a.techOpen), func() {
		lines := []string{
			fmt.Sprintf("core ABI v%d", d.CoreABI),
			"adb " + d.ADBVersion,
			fmt.Sprintf("Media Foundation: H.264 HW %v, HEVC HW %v", d.SelfCheck.H264HWDecoder, d.SelfCheck.HEVCHWDecoder),
			"EasyTier 2.7.2 (embedded, no TUN)",
			fmt.Sprintf("%s %s build %d", d.SelfCheck.OS, d.SelfCheck.NativeArch, d.SelfCheck.OSBuild),
		}

		for i, l := range lines {

			ui.Text(l).Key(fmt.Sprintf("tech-%d", i)).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.Font("monospace"))
		}

		for i, n := range d.SelfCheck.Notes {

			ui.Text("• "+n).Key(fmt.Sprintf("note-%d", i)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		}
	}).Key("ab-tech")

}

// networkSettings renders This Device (unified 4x4 NodeID), the EasyTier MyGo App Network
// Assistant (toggle, live status, shared EasyTier & Tailscale networks), built-in EasyTier
// networks (with Managed by EasyTier MyGo badges when delegated), proxy-clean direct LAN
// addresses, and advanced mesh options.
func (a *App) networkSettings(k tokens, rev *ui.Signal[uint64]) {
	c := ui.Current()
	pageHead(k, L.SettingsNetwork(), L.NetLead())
	ui.Dynamic(func() {
		rev.Get()
		nets := a.networks()
		a.mu.Lock()
		views := make(map[string]netView, len(a.netViews))
		for id, v := range a.netViews {
			views[id] = v
		}
		ast := a.assistantSnap
		lanAddrs := slices.Clone(a.localLANAddrs)
		a.mu.Unlock()
		peerSnap := a.peerDiscSnapshot()
		useAst := a.useAppAssistant()
		nodeFmt := a.nodeIDFormatted()
		if nodeFmt == "" {
			nodeFmt = L.NetNodeIDPending()
		}

		// 1. This device (unified 4x4 NodeID + Copy)
		section(k, "net-self", L.NetThisDevice(), nil, func() {
			srow(k, "net-nodeid-row", true, iconShield, L.NetNodeIDLabel(), L.NetNodeIDSub(), func() {
				ui.Text(nodeFmt).Key("net-nodeid-val").Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.Font("monospace"), style.FontFeatures("tnum"))
				if raw := a.nodeIDFormatted(); raw != "" {
					ui.Button(L.ActionCopy()).Key("net-nodeid-copy").OnClick(func() {
						c.WriteClipboard(raw)
						c.Toast(L.Copied())
					})
				}
			})
		})

		// 2. EasyTier MyGo App Network Assistant (toggle, live status pill, shared EasyTier & Tailscale networks)
		section(k, "net-assistant", L.NetAssistantSection(), func() {
			switch {
			case !useAst:
				pill("net-ast-pill", L.NetAssistantOff(), k.sunk, k.text2)
			case ast.Available && len(ast.SharedNetworks) > 0:
				pill("net-ast-pill", L.NetAssistantConnected(len(ast.SharedNetworks)), k.good.Alpha(0.14), k.goodText)
			case ast.Available:
				pill("net-ast-pill", L.NetAssistantConnectedIdle(), k.good.Alpha(0.14), k.goodText)
			default:
				pill("net-ast-pill", L.NetAssistantStandalone(), k.sunk, k.text2)
			}
		}, func() {
			sub := L.NetAssistantToggleSub()
			if useAst && !ast.Available {
				sub = L.NetAssistantStandaloneSub()
			} else if useAst && ast.Available && ast.UserspaceMode {
				sub = L.NetAssistantUserspaceSub()
			}
			srow(k, "net-ast-toggle", true, iconMesh, L.NetAssistantToggle(), sub, func() {
				on := useAst
				choice := ui.NewSignal(on)
				ui.Switch(choice, "").Key("net-ast-sw").Label(L.NetAssistantToggle()).OnChange(func() {
					a.SetUseAppAssistant(choice.Peek())
				})
			})
			if useAst && ast.Available {
				subRow(k, "net-ast-shared", func() {
					ui.Text(L.NetAssistantSharedTitle()).Style(style.FontWeight(style.Bold), style.FontSize(sizeSmall), style.TextColor(k.text2))
					if len(ast.SharedNetworks) == 0 {
						ui.Text(L.NetAssistantSharedNone()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
					} else {
						for _, sn := range ast.SharedNetworks {
							sn := sn
							kind := "EasyTier"
							if strings.EqualFold(sn.Kind, "tailscale") {
								kind = "Tailscale"
							}
							addr := strings.TrimSpace(sn.SelfIPv4)
							if addr == "" {
								addr = strings.TrimSpace(sn.ScopedDomain)
							}
							meta := L.NetAssistantSharedMetaNoAddr(kind, sn.PeerCount)
							if addr != "" {
								meta = L.NetAssistantSharedMeta(kind, addr, sn.PeerCount)
							}
							title := strings.TrimSpace(sn.Name)
							if title == "" {
								title = sn.ID
							}
							ui.Row().Key("net-ast-sn-"+sn.ID).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
								statusDot(k.good)
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
									ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.SingleLine(true))
									ui.Text(meta).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.FontFeatures("tnum"), style.SingleLine(true))
								})
								pill("net-ast-sn-kind-"+sn.ID, kind, k.brandSoft, k.brandSoftText)
							})
							// Directly underneath this connected EasyTier MyGo shared network, list
							// discovered phones with [Copy ID] and [Pair / Connect] actions.
							for _, dp := range peerSnap.ByNetwork[sn.ID] {
								a.settingsDiscoveredPhoneRow(k, "net-ast-sn-"+sn.ID+"-ph", dp, sn.ID, title, sn.Kind)
							}
						}
					}
				})
			}
		})

		// 3. Summary & proxy-clean direct LAN addresses
		dot, words := a.networkSummary(k)
		up := 0
		for _, n := range nets {
			if views[n.ID].Status.Running || views[n.ID].Delegated {
				up++
			}
		}
		if ast.Enabled && ast.Available {
			up += len(ast.SharedNetworks)
		}
		total := len(nets)
		if ast.Enabled && ast.Available {
			total += len(ast.SharedNetworks)
		}
		section(k, "net-lan", L.NetDirectLANTitle(), nil, func() {
			srow(k, "net-sum-row", true, iconMesh, words, L.NetSummaryCount(total, up), func() { statusDot(dot) })
			srow(k, "net-lan-row", false, iconWifi, L.NetDirectLANTitle(), L.NetDirectLANSub(), func() {
				if len(lanAddrs) == 0 {
					ui.Text(L.NetDirectLANNone()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
				}
			})
			if len(lanAddrs) > 0 {
				subRow(k, "net-lan-chips", func() {
					ui.Row().Key("net-lan-chip-row").Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true)).Children(func() {
						for i, addr := range lanAddrs {
							addr := addr
							b := ui.ButtonBase().Key(fmt.Sprintf("net-lan-ip-%d", i)).Label(addr).Style(
								style.Height(24), style.Padding(0, 9), style.Radius(12),
								style.Background(k.sunk), style.BorderWidth(1), style.BorderColor(k.hairline),
								style.Align(style.Center), style.NoShrink(true),
							)
							b.Children(func() {
								ui.Text(addr).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.Font("monospace"), style.FontFeatures("tnum"))
							})
							b.OnClick(func() {
								c.WriteClipboard(addr)
								c.Toast(L.Copied())
							})
						}
					})
				})
			}
			if lanPeers := peerSnap.ByNetwork[peerdisc.LANNetworkID]; len(lanPeers) > 0 {
				subRow(k, "net-lan-peers", func() {
					ui.Text(L.NetChannelLAN()).Style(style.FontWeight(style.Bold), style.FontSize(sizeSmall), style.TextColor(k.text2))
					for _, dp := range lanPeers {
						a.settingsDiscoveredPhoneRow(k, "net-lan-ph", dp, peerdisc.LANNetworkID, L.NetChannelLAN(), peerdisc.LANNetworkID)
					}
				})
			}
		})
	})

	type netListKey struct {
		form    *netForm
		formErr string
		rev     uint64
	}
	ui.DynamicOn(func() netListKey {
		r := rev.Get()
		a.mu.Lock()
		f, fe := a.netForm, a.netFormErr
		a.mu.Unlock()
		if f != nil {
			r = 0
		}
		return netListKey{form: f, formErr: fe, rev: r}
	}, func(_ netListKey) {
		nets := a.networks()
		a.mu.Lock()
		views := make(map[string]netView, len(a.netViews))
		for id, v := range a.netViews {
			views[id] = v
		}
		form, formErr := a.netForm, a.netFormErr
		a.mu.Unlock()
		peerSnap := a.peerDiscSnapshot()
		section(k, "net-list", L.SetNetworks(), func() {
			ui.Button(L.NetAdd()).Key("net-add").Disabled(len(nets) >= maxNetworks).OnClick(func() {
				a.update(func() { a.netForm, a.netFormErr = &netForm{}, "" })
			})
		}, func() {
			if form != nil && form.ID == "" {
				a.networkForm(k, formErr, true)
			}
			if len(nets) == 0 && form == nil {
				srow(k, "net-none", true, iconGlobe, L.NetNone(), L.NetNoneSub(), nil)
			}
			for i, n := range nets {
				a.networkRow(k, n, views[n.ID], peerSnap.ByNetwork[n.ID], i == 0 && (form == nil || form.ID != ""))
				if form != nil && form.ID == n.ID {
					a.networkForm(k, formErr, false)
				}
			}
		})
	})

	ui.Dynamic(func() {
		rev.Get()
		nets := a.networks()
		a.mu.Lock()
		mp := MeshPrefs{}
		if a.prefs.Mesh != nil {
			mp = *a.prefs.Mesh
		}
		a.mu.Unlock()
		section(k, "net-new", L.NetNewPhones(), nil, func() {
			pairName := L.NetNoNetwork()
			for _, n := range nets {
				if n.ID == mp.PairNetwork {
					pairName = n.shownName()
				}
			}
			srow(k, "net-pair", true, iconLink, L.NetPairJoins(), L.NetPairJoinsSub(), func() {
				ui.PopoverMenuButton(pairName, func(m *ui.Menu) {
					m.Item(L.NetNoNetwork()).Radio(mp.PairNetwork == "").OnClick(func() {
						a.SetNetworkOptions(func(p *MeshPrefs) { p.PairNetwork = "" })
					})
					for _, n := range nets {
						n := n
						m.Item(n.shownName()).Radio(mp.PairNetwork == n.ID).OnClick(func() {
							a.SetNetworkOptions(func(p *MeshPrefs) { p.PairNetwork = n.ID })
						})
					}
				}).Key("net-pair-menu")
			})
		})
		section(k, "net-in", L.NetOtherWays(), nil, func() {
			srow(k, "net-accept", true, iconDex, L.SetAcceptDirect(), L.SetAcceptDirectSub(), func() {
				on := mp.Accept
				{
					choice := ui.NewSignal(on)
					ui.Switch(choice, "").Key("accept-sw").Label(L.SetAcceptDirect()).OnChange(func() {
						on = choice.Peek()
						a.SetNetworkOptions(func(p *MeshPrefs) { p.Accept = on })
						a.refreshViews()
					})
				}
			})
		})
		section(k, "net-adv", L.NetAdvanced(), nil, func() {
			srow(k, "net-p2p", true, iconPulse, L.SetTryDirect(), L.SetTryDirectSub(), func() {
				on := !mp.NoDirect
				{
					choice := ui.NewSignal(on)
					ui.Switch(choice, "").Key("p2p-sw").Label(L.SetTryDirect()).OnChange(func() {
						on = choice.Peek()
						a.SetNetworkOptions(func(p *MeshPrefs) { p.NoDirect = !on })
						a.refreshViews()
					})
				}
			})
			srow(k, "net-lat", false, iconGlobe, L.SetLatencyFirst(), L.SetLatencyFirstSub(), func() {
				on := mp.LatencyFirst
				{
					choice := ui.NewSignal(on)
					ui.Switch(choice, "").Key("lat-sw").Label(L.SetLatencyFirst()).OnChange(func() {
						on = choice.Peek()
						a.SetNetworkOptions(func(p *MeshPrefs) { p.LatencyFirst = on })
						a.refreshViews()
					})
				}
			})
			srow(k, "net-engine", false, iconCPU, L.NetEngine(), L.NetEngineSub(), func() {
				pill("net-engine-p", L.NetBuiltIn(), k.sunk, k.text2)
			})
		})
	})
}

// settingsDiscoveredPhoneRow renders one discovered phone row directly underneath a connected
// EasyTier MyGo shared network or built-in EasyTier network with [Copy ID] and [Pair / Connect].
func (a *App) settingsDiscoveredPhoneRow(k tokens, keyPrefix string, dp peerdisc.DiscoveredPeer, netID, netName, netKind string) {
	c := ui.Current()
	np := networkPhoneFromDiscovered(dp, netID, netName, netKind)
	devID := np.NodeID
	formattedID := dp.NodeIDFormatted
	if formattedID == "" {
		formattedID = mesh.FormatNodeID(devID)
	}
	pairedDev, isPaired := a.rememberedByNodeID(devID)
	name := np.Name
	if isPaired && pairedDev.displayName() != "" {
		name = pairedDev.displayName()
	}
	metaParts := []string{}
	if formattedID != "" {
		metaParts = append(metaParts, formattedID)
	}
	if np.IPv4 != "" || np.Latency > 0 {
		metaParts = append(metaParts, routeWords(np.IPv4, np.Direct, np.Latency))
	}
	meta := strings.Join(metaParts, " · ")

	rowKey := keyPrefix + "-" + devID
	if devID == "" {
		rowKey = keyPrefix + "-" + np.Peer
	}
	ui.Row().Key(rowKey).Style(style.Width(style.Fill), style.Padding(4, 0, 4, 18), style.Gap(10), style.Align(style.Center)).Children(func() {
		phoneAvatar(avatarSmall, phoneLogo(name, np.Peer), nil, name)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(name).Style(style.FontSize(sizeBody), style.SingleLine(true))
			if meta != "" {
				ui.Text(meta).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Font("monospace"), style.FontFeatures("tnum"), style.SingleLine(true))
			}
		})
		if formattedID != "" {
			ui.Button(L.ActionCopyID()).Key(rowKey + "-copy").OnClick(func() {
				c.WriteClipboard(formattedID)
				c.Toast(L.Copied())
			})
		}
		if isPaired {
			ui.Button(L.ConnectGo()).Key(rowKey + "-conn").OnClick(func() {
				a.update(func() { a.settingsOpen, a.page = false, pageHome })
				a.connectRemembered(pairedDev, openAsDeX)
			})
		} else {
			ui.PrimaryButton(L.NetworkPairConnect()).Key(rowKey + "-pair").OnClick(func() {
				a.update(func() { a.settingsOpen, a.page = false, pageHome })
				a.PairMeshPhone(np)
			})
		}
	})
}

// networkRow is one network: its name, network name and live state, a state pill, the Join switch
// and ⋯ (Edit, Remove); under a connected one, the phones it reaches with [Copy ID] and [Pair / Connect].
func (a *App) networkRow(k tokens, n MeshNetwork, v netView, discovered []peerdisc.DiscoveredPeer, first bool) {
	key := "net-" + n.ID
	sub := L.NetName(n.NetworkName)
	errText := v.Err
	if errText == "" && n.Join {
		errText = v.Status.LastError
	}
	switch {
	case n.Join && v.Delegated:
		sub = sub + " · " + L.NetDelegatedSub()
	case n.Join && v.Status.Running:
		parts := []string{sub}
		if v.Info.IPv4 != "" {
			parts = append(parts, L.NetThisComputer(v.Info.IPv4))
		}
		if v.Info.NAT != "" {
			parts = append(parts, natWords(v.Info.NAT))
		}
		if n.ListenPort > 0 {
			a.mu.Lock()
			accept := a.prefs.Mesh != nil && a.prefs.Mesh.Accept
			a.mu.Unlock()
			if accept {
				parts = append(parts, L.NetListening(n.ListenPort))
			}
		}
		sub = strings.Join(parts, " · ")
	case n.Join && errText != "":
		sub = L.NetCouldNot(errText)
	case n.Join:
		sub += " · " + L.NetSummaryConnecting()
	default:
		sub += " · " + L.NetNotJoined()
	}
	srow(k, key, first, iconGlobe, n.shownName(), sub, func() {
		switch {
		case n.Join && v.Delegated:
			pill(key+"-p", L.NetDelegatedBadge(), k.brandSoft, k.brandSoftText)
		case n.Join && v.Status.Running:
			pill(key+"-p", L.StateConnected(), k.good.Alpha(0.14), k.goodText)
		case n.Join && errText != "":
			pill(key+"-p", L.NetSummaryFailed(), k.bad.Alpha(0.14), k.badText)
		}
		join := n.Join

		{
			choice := ui.NewSignal(join)
			ui.Switch(choice, "").Key(key + "-join").Label(L.NetJoin()).OnChange(func() {
				join = choice.Peek()

				if join {
					go a.JoinNetwork(n.ID)
				} else {
					go a.LeaveNetwork(n.ID)
				}

				a.refreshViews()
			})
		}
		iconBtn(key+"-more", iconMore, L.PaneMore(), false).PopoverMenuButton(func(m *ui.Menu) {
			m.Item(L.ActionEdit()).OnClick(func() {
				a.update(func() {
					a.netForm = &netForm{ID: n.ID, Label: n.Label, NetworkName: n.NetworkName, Servers: strings.Join(n.Servers, "\n")}
					a.netFormErr = ""
				})
			})
			m.Item(L.NetRemove()).Danger().OnClick(func() {
				a.confirmRemoveNetwork(n)
			})
		})
	})
	if n.Join && v.Status.Running && len(discovered) > 0 {
		subRow(k, key+"-peers", func() {
			for _, dp := range discovered {
				a.settingsDiscoveredPhoneRow(k, key+"-peer", dp, n.ID, n.shownName(), "easytier")
			}
		})
	}
}

// meshPeerName is what the interface calls an AndroFuse device in a network: a remembered phone's
// name when it is one, else the name it gives itself in its hostname.
func (a *App) meshPeerName(host string) string {
	for _, r := range a.rememberedList() {
		if r.Companion != nil && mesh.SameDevice(r.Companion.MeshHost, host) {
			return r.displayName()
		}
	}
	if _, id, name, ok := mesh.ParseHostname(host); ok {
		if name == "" {
			return id
		}
		return name
	}
	return host
}

// natWords is EasyTier's NAT type in plain words.
func natWords(nat string) string {
	switch strings.ToLower(nat) {
	case "openinternet", "nopat", "fullcone":
		return L.NatEasy()
	case "restricted", "portrestricted":
		return L.NatMedium()
	case "symmetric", "symudpfirewall", "symmetriceasyinc", "symmetriceasydec":
		return L.NatHard()
	}
	return L.NatUnknown()
}

// networkForm is the Add network / Edit form: the name shown here, the network name, servers one
// per line, and a write-only secret (empty keeps the stored one; a weak one is flagged).
func (a *App) networkForm(k tokens, errText string, adding bool) {
	if a.netForm == nil {
		return
	}
	subRow(k, "net-form", func() {
		name, secret := a.draft(&a.netForm.NetworkName), a.draft(&a.netForm.Secret)
		field := func(key, label string, value *string, hint string, password bool) {
			ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {

				ui.Text(label).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
				var sig *ui.Signal[string]
				switch value {
				case &a.netForm.NetworkName:
					sig = name
				case &a.netForm.Secret:
					sig = secret
				default:
					sig = a.draft(value)
				}
				in := ui.TextInput(sig)
				in.Key(key + "-in").Style(style.Width(style.Fill))
				if password {
					in.Password(true)
				}
				if hint != "" {

					ui.Text(hint).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
				}
			})
		}
		ui.Row().Key("nf-top").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				field("nf-label", L.NetFormLabel(), &a.netForm.Label, "", false)
			})
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				field("nf-name", L.NetFormName(), &a.netForm.NetworkName, "", false)
			})
		})
		ui.Column().Key("nf-servers").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {

			ui.Text(L.NetFormServers()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))

			ui.TextArea(a.draft(&a.netForm.Servers)).Lines(2, 6).Key("nf-servers-in").Style(style.Width(style.Fill), style.Font("monospace"))

			ui.Text(L.NetFormServersHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		})
		hint := L.NetFormSecretHint()
		if adding {
			hint = ""
		}
		field("nf-secret", L.NetFormSecret(), &a.netForm.Secret, hint, true)

		ui.Dynamic(func() {
			if weakSecret(secret.Get()) {

				ui.Text(L.NetFormWeak()).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			}
		})
		if errText != "" {

			ui.Text(errText).Style(style.FontSize(sizeSmall), style.TextColor(k.badText))
		}
		ui.Row().Key("nf-btns").Style(style.Width(style.Fill), style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(L.ActionCancel()).Key("nf-cancel").OnClick(func() {
				a.update(func() { a.netForm, a.netFormErr = nil, "" })
			})
			invalid := func() bool { return strings.TrimSpace(name.Get()) == "" || adding && secret.Get() == "" }
			ui.PrimaryButton(L.ActionSave()).Key("nf-save").Disabled(invalid).OnClick(func() {
				f := *a.netForm
				go func() {
					if err := a.SaveNetwork(f); err != nil {
						a.update(func() { a.netFormErr = err.Error() })
						return
					}
					a.update(func() { a.netForm, a.netFormErr = nil, "" })
				}()
			})
		})
	})
}

// confirmRemoveNetwork asks before forgetting a network's servers, name and secret.
func (a *App) confirmRemoveNetwork(n MeshNetwork) {
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:             a.mainWindow(),
			Title:              L.NetRemoveTitle(n.shownName()),
			Message:            L.NetRemoveTitle(n.shownName()),
			Detail:             L.NetRemoveBody(),
			Buttons:            []string{L.NetRemove(), L.ActionCancel()},
			CancelButton:       1,
			DestructiveButtons: []int{0},
		})
		if err == nil && res.Button == 0 {
			a.RemoveNetwork(n.ID)
		}
	}()
}

// SaveLogs writes AndroFuse's recent diagnostics into one text file the user chooses.
func (a *App) SaveLogs() {
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.mainWindow(), Title: L.SetSaveLogs(), DefaultPath: "androfuse-logs.txt"})
		if err != nil || path == "" {
			return
		}
		if err := writeLogs(path, a); err != nil {
			a.toast(err.Error())
			return
		}
		a.toast(L.SetLogsSaved())
	}()
}
