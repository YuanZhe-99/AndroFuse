package gui

import (
	"fmt"
	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/YuanZhe-99/MyGo-UI/forms"
	"runtime"
	"slices"
	"strings"
	"time"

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
	setGeneral     = "general"
	setPhones      = "phones"
	setCamera      = "camera"
	setNetwork     = "network"
	setVM          = "vm"
	setSecurity    = "security"
	setAbout       = "about"
	setDiagnostics = "diagnostics"
)

// openSettings opens a category or starts at General for an ordinary settings request.
func (a *App) openSettings(page string) { a.openSetting(page, "") }

// openSetting records a one-shot search destination for a newly opened panel.
func (a *App) openSetting(page, target string) {
	if page == "" {
		page = setGeneral
	}
	a.update(func() {
		if a.settingsOpen && target == "" && page == setGeneral {
			return
		}
		a.settingsPage, a.settingsTarget, a.settingsQuery = page, target, ""
		a.settingsOpen = true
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
	case setDiagnostics:
		return L.SettingsDiagnostics()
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
	entries := []settingEntry{
		{"gen-lang", setGeneral, L.SettingsLanguage(), "language English 简体中文 繁體中文 日本語 " + L.PrefSystemLanguage()},
		{"gen-theme", setGeneral, L.SettingsAppearance(), strings.Join([]string{"theme dark light 深色 浅色", L.ThemeLight(), L.ThemeDark(), L.ThemeSystem()}, " ")},
		{"gen-nav-layout", setGeneral, L.NavLayoutLabel(), "layout sidebar top bar navigation tabs 顶栏 " + L.NavLayoutSidebar() + " " + L.NavLayoutTop()},
		{"gen-login", setGeneral, L.SetStartAtLogin(), "startup login Windows"},
		{"gen-tray", setGeneral, L.SetTrayOnLogin(), "login tray"},
		{"gen-close", setGeneral, L.SetOnClose(), "tray quit " + L.SetCloseTray() + " " + L.SetCloseQuit()},
		{"ph-rem", setPhones, L.SetRemembered(), "forget rename " + L.RememberedAuto() + " " + L.ActionRename()},
		{"gen-streams", setPhones, L.SetStreamsOpen(), "pane window General 通用 " + L.SetOpenTitle() + " " + L.OpenPaneShort() + " " + L.OpenWindowShort()},
		{"gen-apps", setPhones, L.SettingsAppsOpen(), "window General 通用 " + L.SetOpenTitle() + " " + L.OpenPaneShort() + " " + L.OpenWindowShort()},
		{"ph-preset", setPhones, L.PicturePreset(), L.PictureSmooth() + " " + L.PictureSharp() + " " + L.SetAuto()},
		{"ph-size", setPhones, L.SetMaxSize(), "resolution 1080p 720p " + L.SetFollowPhone()},
		{"ph-fps", setPhones, L.SetMaxFPS(), "frame rate fps 30 60"},
		{"ph-codec", setPhones, L.SetCodec(), "h.264 h.265 hevc"},
		{"ph-sound", setPhones, L.SetPlaySound(), "audio"},
		{"ph-handoff", setPhones, L.SetHandoff(), "usb wi-fi"},
		{"ph-offer", setPhones, L.SetOfferCompanion(), "companion"},
		{"cam-facing", setCamera, L.SetDefaultCamera(), "front back " + L.AVCameraFront() + " " + L.AVCameraBack()},
		{"cam-apps", setCamera, L.SetCameraForApps(), "webcam virtual"},
		{"cam-mic-row", setCamera, L.SetMicToPhone(), "microphone"},
		{"net-nodeid-row", setNetwork, L.NetNodeIDLabel(), "nodeid device id 4x4 统一"},
		{"net-ast-toggle", setNetwork, L.NetAssistantToggle(), "easytier mygo tailscale assistant 组网助手 " + L.NetAssistantSection()},
		{"net-lan-row", setNetwork, L.NetDirectLANTitle(), "lan ip"},
		{"net-list", setNetwork, L.SetNetworks(), "easytier mesh " + L.NetAdd() + " " + L.NetFormSecret() + " " + L.NetFormServers()},
		{"net-pair", setNetwork, L.NetPairJoins(), L.NetNewPhones()},
		{"net-accept", setNetwork, L.SetAcceptDirect(), "listen port"},
		{"net-p2p", setNetwork, L.SetTryDirect(), "p2p"},
		{"net-lat", setNetwork, L.SetLatencyFirst(), "latency"},
		{"net-engine", setNetwork, L.NetEngine(), "EasyTier"},
		{"vm-state", setVM, L.VMTitle(), "emulator virtual machine vm " + L.VMDelete()},
		{"sec-ai-on", setSecurity, L.SetAssistantOn(), "mcp ai local assistant 本机助手 " + L.SetAssistant()},
		{"sec-ai-log", setSecurity, L.SetAssistantRecent(), "mcp history"},
		{"sec-wifi", setSecurity, L.SecureWiFi(), "wi-fi adb"},
		{"sec-scrub", setSecurity, L.SetScrub(), L.SetLogs()},
		{"ab-ver", setAbout, L.SetAbout(), "version GPL " + L.SetSourceCode()},
		{"ab-up", setAbout, L.SetUpdates(), "update " + L.UpdateCheck()},
		{"ab-pc", setDiagnostics, L.SettingsDiagnostics(), "self-check diagnostics 自检 " + L.SetAbout() + " " + L.DiagRefresh()},
		{"ab-cpu", setDiagnostics, L.CheckProcessor(), "cpu architecture"},
		{"ab-dec", setDiagnostics, L.HomePicture(), "video h.264 h.265 hevc " + L.HomeDecodeSoftware()},
		{"ab-tools", setDiagnostics, L.CheckTools(), "usb tools adb download"},
		{"ab-miracast", setDiagnostics, L.CheckMiracast(), "miracast"},
		{"ab-logs", setDiagnostics, L.SetSaveLogs(), "logs diagnostics " + L.SetAbout()},
		{"ab-folder", setDiagnostics, L.SetOpenDataFolder(), "data"},
		{"ab-tech", setDiagnostics, L.SetTechDetails(), "details"},
	}
	if updatesEnabled() {
		entries = append(entries, settingEntry{"ab-daily", setAbout, L.UpdateDaily(), "daily"}, settingEntry{"ab-auto", setAbout, L.UpdateAuto(), L.UpdateNever() + " " + L.UpdateIdle() + " " + L.UpdateNight()})
	}
	return entries
}

// matchingSettings uses the same localized terms and title ranking in both search fields.
func matchingSettings(query string) []settingEntry {
	return forms.Search(settingsIndex(), query, func(e settingEntry) (string, string) { return e.title, e.words + " " + settingsPageName(e.page) })
}

// settingsSheet retains its query and scroll registry while the directory and content change.
func (a *App) settingsSheet(rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	a.mu.Lock()
	if !a.settingsOpen {
		a.mu.Unlock()
		return
	}
	target := a.settingsTarget
	a.settingsTarget = ""
	a.mu.Unlock()
	c := ui.Current()
	k := tok()
	k.setting = ui.NewSignal(target)
	search := a.draft(&a.settingsQuery)
	currentPage := func() string {
		rev.Get()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.settingsPage == "" {
			return setGeneral
		}
		return a.settingsPage
	}
	var cancel func()
	ui.Watch(k.setting.Get, func(id, _ string) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if id != "" {
			cancel = c.After(2*time.Second, func() { k.setting.Set("") })
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	forms.Preferences(forms.Panel{
		Title: L.NavSettings(), CloseLabel: L.CloseSettings(), CloseIcon: prefClose, MenuIcon: iconSidebar,
		Dismiss: func() { a.update(func() { a.settingsOpen = false }) },
		Caption: func() {
			chrome.PanelButtons("settings-caption", func() (float32, float32) { rev.Get(); return a.captionPosition() }, func(key string, scrim bool) { captionButtons(key, a.mainWindow(), scrim) })
		},
		Search: func() {
			ui.SearchField(search).Key("set-search").Label(L.SetSearch()).Placeholder(L.SetSearch()).Style(style.Width(style.Fill), style.Height(34), style.NoShrink(true))
		},
		Navigation: func(done func()) {
			choose := func(page, id string) {
				search.Set("")
				k.setting.Set("")
				a.update(func() { a.settingsPage = page })
				done()
				if id != "" {
					c.Post(func() { k.setting.Set(id) })
				}
				if page == setNetwork {
					a.refreshPeerDiscovery()
				}
			}
			ui.DynamicOn(func() string { return strings.TrimSpace(search.Get()) }, func(q string) {
				if q != "" {
					hits := matchingSettings(q)
					if len(hits) == 0 {
						ui.Text(L.SetNoMatches()).Key("set-empty").Style(style.TextColor(style.Palette.TextMuted), style.Padding(gap))
						return
					}
					for _, e := range hits {
						label := e.title + " · " + settingsPageName(e.page)
						b := ui.ButtonBase().Key("hit-"+e.key).Label(label).Tooltip(label).Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(radiusMD), style.Hover(style.Background(style.Palette.SurfaceHover))).OnClick(func() { choose(e.page, e.key) })
						b.Children(func() {
							ui.Column().Style(style.Width(style.Fill)).Children(func() {
								ui.Text(e.title)
								ui.Text(settingsPageName(e.page)).Style(style.FontSize(sizeSmall), style.TextColor(style.Palette.TextMuted))
							})
						})
					}
					return
				}
				item := func(id string, icon *ui.SVG) {
					forms.NavItem("set-nav-"+id, settingsPageName(id), icon, func() bool { return currentPage() == id }, func() { choose(id, "") })
				}
				forms.NavGroup(L.SetGroupPrefs())
				item(setGeneral, prefGeneral)
				forms.NavGroup(L.HomePhones())
				item(setPhones, iconDevices)
				item(setCamera, iconCamera)
				forms.NavGroup(L.HomeThisComputer())
				item(setNetwork, iconMesh)
				item(setVM, iconVM)
				item(setSecurity, iconShield)
				forms.NavGroup(L.AppName())
				item(setAbout, iconInfo)
				item(setDiagnostics, iconPulse)
			})
		},
		Page: func() {
			ui.DynamicOn(currentPage, func(page string) {
				scrolls.Track(ui.ScrollView().Key("set-page").Style(style.Grow(1), style.Width(style.Fill), style.Padding(4, 24, 24, 24)), "set-page-"+page).Children(func() {
					forms.CenteredColumn("set-page-"+page, pageMaxW).Children(func() {
						if page == setNetwork {
							a.networkSettings(k, rev)
							return
						}
						if page == setGeneral {
							a.generalSettings(k, rev)
							return
						}
						ui.Dynamic(func() {
							rev.Get()
							switch page {
							case setPhones:
								a.phonesSettings(k)
							case setCamera:
								a.cameraSettings(k)
							case setVM:
								a.vmSettings(k)
							case setSecurity:
								a.securitySettings(k)
							case setAbout:
								a.aboutSettings(k)
							case setDiagnostics:
								a.diagnosticsSettings(k)
							}
						})
					})
				})
			})
		},
	})
}

// settingRows binds search to stable row IDs, including translated and repeated labels.
func settingRows(k tokens, key string) *forms.Rows {
	return &forms.Rows{Dividers: true, Focus: func(el ui.Element, _ string, tint bool) {
		if k.setting != nil {
			forms.BindFocus(el, k.setting, func(id string) bool { return id == key }, true)
		}
	}}
}

// pageHead labels the current category and explains its scope.
func pageHead(k tokens, title, lead string) { forms.PageHeading(title, lead) }

// section keeps dividers in sync when controls appear or disappear.
func section(k tokens, key, title string, extra, rows func()) {
	settingRows(k, key).Section(key, title, extra, func(*forms.Rows) { rows() })
}

// subRow is a full-width block under the row it belongs to (a form, a list).
func subRow(k tokens, key string, fn func()) {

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

// prefChoice saves one directly selectable preference or its compact dropdown equivalent.
func (a *App) prefChoice(key, title string, idx int, set func(p *Prefs, i int), labels ...string) {
	forms.Choices(key, title, ui.NewSignal(idx), labels, func(i int) {
		a.update(func() { set(&a.prefs, i); a.savePrefs() })
	})
}

// setLanguage saves a BCP 47 tag independently of the resolved system locale.
func (a *App) setLanguage(tag string) {
	a.mu.Lock()
	if a.prefs.Language == tag {
		a.mu.Unlock()
		return
	}
	a.prefs.Language = tag
	a.savePrefs()
	a.mu.Unlock()
	mygo.App.SetLocale(tag)
	a.refreshViews()
}

// generalSettings keeps the three common choices aligned above startup and close behavior.
func (a *App) generalSettings(k tokens, rev *ui.Signal[uint64]) {
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	pageHead(k, L.SettingsGeneral(), L.SetGeneralLead())
	section(k, "gen-look", L.SetLookTitle(), nil, func() {
		settingRows(k, "gen-lang").Field("gen-lang", prefLanguage, L.SettingsLanguage(), L.SettingsLanguageSub(), func() {
			forms.LanguageSelect("lang-select", L.SettingsLanguage(), L.PrefSystemLanguage(), preferenceLanguages(), func() string { rev.Get(); return a.LanguagePref() }, a.setLanguage)
		})
		settingRows(k, "gen-theme").Field("gen-theme", prefSystem, L.SettingsAppearance(), "", func() {
			i := map[string]int{"light": 1, "dark": 2}[p.Theme]
			forms.Choices("theme-seg", L.SettingsAppearance(), ui.NewSignal(i), []string{L.ThemeSystem(), L.ThemeLight(), L.ThemeDark()}, func(i int) { a.setTheme([]string{"system", "light", "dark"}[i]) })
		})
		navIdx := 0
		if p.NavLayout == "top" {
			navIdx = 1
		}
		settingRows(k, "gen-nav-layout").Field("gen-nav-layout", prefLayout, L.NavLayoutLabel(), "", func() {
			a.prefChoice("nav-layout-seg", L.NavLayoutLabel(), navIdx, func(p *Prefs, i int) {
				if i == 1 {
					p.NavLayout = "top"
				} else {
					p.NavLayout = "sidebar"
				}
			}, L.NavLayoutSidebar(), L.NavLayoutTop())
		})
	})
	section(k, "gen-start", L.SetStartTitle(), nil, func() {
		settingRows(k, "gen-login").Row("gen-login", iconPower, L.SetStartAtLogin(), L.SetStartAtLoginSub(), func() {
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
		settingRows(k, "gen-tray").Row("gen-tray", iconTray, L.SetTrayOnLogin(), L.SetTrayOnLoginSub(), func() {
			a.prefSwitch("tray-sw", tray, L.SetTrayOnLogin(), func(p *Prefs, on bool) { p.TrayOnLogin = &on })
		})
		close := 0
		if p.CloseQuits {
			close = 1
		}
		settingRows(k, "gen-close").Field("gen-close", prefClose, L.SetOnClose(), L.SetOnCloseSub(), func() {
			a.prefChoice("close-seg", L.SetOnClose(), close, func(p *Prefs, i int) { p.CloseQuits = i == 1 }, L.SetCloseTray(), L.SetCloseQuit())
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
			settingRows(k, "ph-none").Row("ph-none", iconDevices, L.SetRememberedNone(), "", nil)
		}

		for _, r := range list {
			r := r
			settingRows(k, "ph-"+r.HardwareHash).Row("ph-"+r.HardwareHash, iconDevices, r.displayName(), phoneDetail(r.displayName(), r.Name, r.Android), func() {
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
	section(k, "gen-open", L.SetOpenTitle(), nil, func() {
		s, ap := 0, 1
		if p.StreamsInWindow {
			s = 1
		}
		if !p.AppsInWindow {
			ap = 0
		}
		settingRows(k, "gen-streams").Field("gen-streams", iconDex, L.SetStreamsOpen(), L.SetStreamsOpenSub(), func() {
			a.prefChoice("streams-seg", L.SetStreamsOpen(), s, func(p *Prefs, i int) { p.StreamsInWindow = i == 1 }, L.OpenPaneShort(), L.OpenWindowShort())
		})
		settingRows(k, "gen-apps").Field("gen-apps", iconAppWin, L.SettingsAppsOpen(), L.SettingsAppsOpenSub(), func() {
			a.prefChoice("apps-seg", L.SettingsAppsOpen(), ap, func(p *Prefs, i int) { p.AppsInWindow = i == 1 }, L.OpenPaneShort(), L.OpenWindowShort())
		})
	})
	section(k, "ph-pic", L.SetPicture(), nil, func() {
		settingRows(k, "ph-preset").Field("ph-preset", iconModes, L.PicturePreset(), "", func() {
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
			}).Key("quality-preset").Label(L.PicturePreset()).Style(style.Width(style.Fill))
		})
		settingRows(k, "ph-size").Field("ph-size", iconDex, L.SetMaxSize(), L.SetMaxSizeSub(), func() {
			a.prefChoice("size-seg", L.SetMaxSize(), size, func(p *Prefs, i int) { p.MaxSize = []int{0, 1920, 1280}[i] }, L.SetFollowPhone(), "1080p", "720p")
		})
		settingRows(k, "ph-fps").Field("ph-fps", iconPulse, L.SetMaxFPS(), L.SetMaxFPSSub(), func() {
			a.prefChoice("fps-seg", L.SetMaxFPS(), fps, func(p *Prefs, i int) { p.MaxFPS = []int{0, 30}[i] }, "60", "30")
		})
		settingRows(k, "ph-codec").Field("ph-codec", iconCPU, L.SetCodec(), L.SetCodecSub(), func() {
			a.prefChoice("codec-seg", L.SetCodec(), codec, func(p *Prefs, i int) { p.Codec = []string{"", "h264", "h265"}[i] }, L.SetAuto(), "H.264", "H.265")
		})
		settingRows(k, "ph-sound").Row("ph-sound", iconVolumeOn, L.SetPlaySound(), L.SetPlaySoundSub(), func() {
			a.prefSwitch("sound-sw", !p.MuteSound, L.SetPlaySound(), func(p *Prefs, on bool) { p.MuteSound = !on })
		})
	})
	section(k, "ph-conn", L.SetConnection(), nil, func() {
		settingRows(k, "ph-handoff").Row("ph-handoff", iconUsb, L.SetHandoff(), L.SetHandoffSub(), func() {
			a.prefSwitch("handoff-sw", !p.NoUSBHandoff, L.SetHandoff(), func(p *Prefs, on bool) { p.NoUSBHandoff = !on })
		})
		settingRows(k, "ph-offer").Row("ph-offer", iconDevices, L.SetOfferCompanion(), L.SetOfferCompanionSub(), func() {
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
		settingRows(k, "cam-facing").Field("cam-facing", iconCamera, L.SetDefaultCamera(), L.SetDefaultCameraSub(), func() {
			a.prefChoice("facing-seg", L.SetDefaultCamera(), facing, func(p *Prefs, i int) { p.FrontCamera = i == 1 }, L.AVCameraBack(), L.AVCameraFront())
		})
		sub := L.SetCameraForAppsSub()
		if !vcam.MFVirtualCameraAPI {
			sub = L.SetCameraForAppsNoWin11()
		}
		settingRows(k, "cam-apps").Row("cam-apps", iconDownload, L.SetCameraForApps(), sub, func() {
			pill("cam-apps-state", L.SetNotInstalled(), k.sunk, k.text2)
		})
	})
	section(k, "cam-mic", L.SetComputerMic(), nil, func() {
		settingRows(k, "cam-mic-row").Row("cam-mic-row", iconMic, L.SetMicToPhone(), L.SetMicToPhoneSub(), func() {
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
		settingRows(k, "vm-state").Row("vm-state", iconVM, L.VMAndroid(), sub+" · "+L.VMNative(), func() { a.vmAction("vm-act", st) })

		if st.State == vm.StateDownloading {
			subRow(k, "vm-progress", func() {
				ui.ProgressBar(float64(st.ProgressPct) / 100).Key("vm-prog").Style(style.Width(style.Fill))
			})
		}

		if st.LastError != "" {
			subRow(k, "vm-err", func() {

				ui.Text(L.FailVM()).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			})
		}

		if st.StorageBytes > 0 && st.State != vm.StateDownloading && st.State != vm.StateStarting {
			settingRows(k, "vm-del").Row("vm-del", iconTrash, L.VMDelete(), L.VMDeleteSub(), func() {
				ui.Button(L.VMDeleteBtn()).Key("vm-del-btn").OnClick(func() {
					go func() {
						res, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.mainWindow(), Title: L.VMDeleteTitle(), Message: L.VMDeleteTitle(), Detail: L.VMDeleteBody(), Buttons: []string{L.VMDelete(), L.ActionCancel()}, DefaultButton: 1, CancelButton: 1, DestructiveButtons: []int{0}})
						if err == nil && res.Button == 0 {
							a.DeleteManagedVM()
						}
					}()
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
		settingRows(k, "sec-wifi").Row("sec-wifi", iconShield, L.SecureWiFi(), L.SecureWiFiSub(), func() {
			a.prefSwitch("secure-wifi", secureWiFi, L.SecureWiFi(), func(p *Prefs, on bool) { p.SecureWiFi = on })
		})
	})
	section(k, "sec-ai", L.SetAssistant(), nil, func() {
		settingRows(k, "sec-ai-on").Row("sec-ai-on", iconSpark, L.SetAssistantOn(), L.SetAssistantOnSub(), func() {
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
		settingRows(k, "sec-ai-log").Row("sec-ai-log", iconLog, L.SetAssistantRecent(), "", func() {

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
		settingRows(k, "sec-scrub").Row("sec-scrub", iconShield, L.SetScrub(), L.SetAlwaysOn(), nil)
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
	up := a.update_
	p := a.prefs

	a.mu.Unlock()
	pageHead(k, L.SetAbout(), L.SetAboutLead())
	section(k, "ab-app", L.AppName(), nil, func() {
		settingRows(k, "ab-ver").Row("ab-ver", iconInfo, "AndroFuse "+version.Version, L.SetLicense(), func() {
			ui.Button(L.SetSourceCode()).Key("ab-src").OnClick(func() {
				_ = mygo.Shell.OpenExternal("https://github.com/YuanZhe-99/AndroFuse")
			})
		})
	})
	section(k, "ab-up", L.SetUpdates(), nil, func() {
		title, sub := L.UpdateUnknown(), ""
		if !up.LastCheck.IsZero() {
			title = L.UpdateUpToDate()
			sub = L.UpdateLastCheck(up.LastCheck.Local().Format("01-02 15:04"))
		}
		switch {
		case !updatesEnabled():
			title, sub = L.UpdateUnavailable(), L.UpdateUnavailableSub()
		case up.Installing:
			title = L.UpdateInstalling(up.Found.Version)
		case up.Checking:
			title = L.UpdateChecking()
		case up.Found != nil:
			title = L.UpdateFound(up.Found.Version)
		case up.Err != "":
			title = L.UpdateFailed()
		}
		settingRows(k, "ab-up-state").Row("ab-up-state", iconUpdate, title, sub, func() {

			switch {
			case !updatesEnabled():
			case up.Found != nil && !up.Installing && !up.Checking:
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

		if up.Err != "" && up.Found != nil {
			subRow(k, "ab-up-err", func() {

				ui.Text(L.InstallFailed()).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			})
		}
		if updatesEnabled() {
			settingRows(k, "ab-daily").Row("ab-daily", iconRefresh, L.UpdateDaily(), "", func() {
				a.prefSwitch("daily-sw", !p.NoDailyCheck, L.UpdateDaily(), func(p *Prefs, on bool) { p.NoDailyCheck = !on })
			})
			mode := map[string]int{"": 0, autoIdle: 1, autoNight: 2}[p.AutoInstall]
			settingRows(k, "ab-auto").Field("ab-auto", iconDownload, L.UpdateAuto(), L.UpdateAutoSub(), func() {
				a.prefChoice("auto-seg", L.UpdateAuto(), mode, func(p *Prefs, i int) { p.AutoInstall = []string{"", autoIdle, autoNight}[i] }, L.UpdateNever(), L.UpdateIdle(), L.UpdateNight())
			})
		}
	})
}

// diagnosticsSettings groups computer checks, repair actions and log export.
func (a *App) diagnosticsSettings(k tokens) {
	a.mu.Lock()
	d, ready, probing := a.diag, a.diagReady, a.probing
	a.mu.Unlock()
	pageHead(k, L.SettingsDiagnostics(), L.DiagnosticsIntro())
	section(k, "ab-pc", L.HomeThisComputer(), func() {
		ui.Button(L.DiagRefresh()).Key("ab-recheck").Disabled(probing).OnClick(func() {
			a.RefreshDiagnostics()
		})
	}, func() {
		check := func(key string, icon *ui.SVG, title, sub string, ok bool) {
			settingRows(k, key).Row(key, icon, title, sub, func() {
				if !ready || probing {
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
		if !ready {
			arch = ""
		}
		check("ab-cpu", iconCPU, L.CheckProcessor(), arch, !d.SelfCheck.IsEmulated)
		dec := L.HomeDecodeSoftware()
		if d.SelfCheck.H264HWDecoder && d.SelfCheck.HEVCHWDecoder {
			dec = L.HomeDecodeHardwareBoth()
		} else if d.SelfCheck.H264HWDecoder {
			dec = L.HomeDecodeHardwareH264()
		}
		if !ready {
			dec = ""
		}
		check("ab-dec", iconDex, L.HomePicture(), dec, d.SelfCheck.H264HWDecoder)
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
		settingRows(k, "ab-tools").Row("ab-tools", iconUsb, L.CheckTools(), tools, func() {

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
		settingRows(k, "ab-miracast").Row("ab-miracast", iconWifi, L.CheckMiracast(), L.CheckMiracastSub(), func() {
			pill("ab-miracast-p", L.CheckOff(), k.sunk, k.text2)
		})
	})
	section(k, "ab-data", L.SetLogs(), nil, func() {
		settingRows(k, "ab-folder").Row("ab-folder", iconFolder, L.SetOpenDataFolder(), "", func() {
			iconBtn("ab-folder-open", iconPopOut, L.SetOpenDataFolder(), false).OnClick(func() { _ = mygo.Shell.OpenPath(a.stateDir) })
		})
		settingRows(k, "ab-logs").Row("ab-logs", iconLog, L.SetLogs(), L.SetScrub(), func() { ui.Button(L.SetSaveLogs()).Key("ab-logs-save").OnClick(a.SaveLogs) })
	})
	details := ui.Collapsible(L.SetTechDetails(), a.toggleValue(&a.techOpen), func() {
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
	settingRows(k, "ab-tech").Focus(details, "", true)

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
			settingRows(k, "net-nodeid-row").Row("net-nodeid-row", iconShield, L.NetNodeIDLabel(), L.NetNodeIDSub(), func() {
				ui.Text(nodeFmt).Key("net-nodeid-val").Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.Font("monospace"), style.FontFeatures("tnum"))
				if nodeFmt != L.NetNodeIDPending() {
					ui.Button(L.ActionCopy()).Key("net-nodeid-copy").OnClick(func() {
						c.WriteClipboard(nodeFmt)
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
			settingRows(k, "net-ast-toggle").Row("net-ast-toggle", iconMesh, L.NetAssistantToggle(), sub, func() {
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
		total, up := networkCounts(nets, views, ast)
		section(k, "net-lan", L.NetDirectLANTitle(), nil, func() {
			settingRows(k, "net-sum-row").Row("net-sum-row", iconMesh, words, L.NetSummaryCount(total, up), func() { statusDot(dot) })
			settingRows(k, "net-lan-row").Row("net-lan-row", iconWifi, L.NetDirectLANTitle(), L.NetDirectLANSub(), func() {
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
		saving  bool
		rev     uint64
	}
	ui.DynamicOn(func() netListKey {
		r := rev.Get()
		a.mu.Lock()
		f, fe, saving := a.netForm, a.netFormErr, a.netSaving
		a.mu.Unlock()
		if f != nil {
			r = 0
		}
		return netListKey{form: f, formErr: fe, saving: saving, rev: r}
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
			ui.Button(L.NetAdd()).Key("net-add").Disabled(form != nil || len(nets) >= maxNetworks).OnClick(func() {
				a.update(func() { a.netForm, a.netFormErr = &netForm{}, "" })
			})
		}, func() {
			if form != nil && form.ID == "" {
				a.networkForm(k, formErr, true)
			}
			if len(nets) == 0 && form == nil {
				settingRows(k, "net-none").Row("net-none", iconGlobe, L.NetNone(), L.NetNoneSub(), nil)
			}
			for _, n := range nets {
				a.networkRow(k, n, views[n.ID], peerSnap.ByNetwork[n.ID], form != nil)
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
			settingRows(k, "net-pair").Field("net-pair", iconLink, L.NetPairJoins(), L.NetPairJoinsSub(), func() {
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
				}).Key("net-pair-menu").Label(L.NetPairJoins()).Style(style.Width(style.Fill))
			})
		})
		section(k, "net-in", L.NetOtherWays(), nil, func() {
			settingRows(k, "net-accept").Row("net-accept", iconDex, L.SetAcceptDirect(), L.SetAcceptDirectSub(), func() {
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
			settingRows(k, "net-p2p").Row("net-p2p", iconPulse, L.SetTryDirect(), L.SetTryDirectSub(), func() {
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
			settingRows(k, "net-lat").Row("net-lat", iconGlobe, L.SetLatencyFirst(), L.SetLatencyFirstSub(), func() {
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
			settingRows(k, "net-engine").Row("net-engine", iconCPU, L.NetEngine(), L.NetEngineSub(), func() {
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
	ui.Row().Key(rowKey).Style(style.Width(style.Fill), style.Wrap(true), style.Padding(4, 0, 4, 18), style.Gap(10), style.Align(style.Center)).Children(func() {
		phoneAvatar(avatarSmall, phoneLogo(name, np.Peer), nil, name)
		ui.Column().Style(style.Grow(1), style.Basis(fieldBasis), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(name).Tooltip(name).Style(style.FontSize(sizeBody), style.SingleLine(true), style.Ellipsis("…"))
			if meta != "" {
				ui.Text(meta).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Font("monospace"), style.FontFeatures("tnum"))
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
func (a *App) networkRow(k tokens, n MeshNetwork, v netView, discovered []peerdisc.DiscoveredPeer, editing bool) {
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
		sub = L.NetRouteFailed()
	case n.Join:
		sub += " · " + L.NetSummaryConnecting()
	default:
		sub += " · " + L.NetNotJoined()
	}
	settingRows(k, key).Row(key, iconGlobe, n.shownName(), sub, func() {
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
		iconBtn(key+"-more", iconMore, L.PaneMore(), false).Disabled(editing).PopoverMenuButton(func(m *ui.Menu) {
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
	a.mu.Lock()
	form, busy := a.netForm, a.netSaving
	a.mu.Unlock()
	if form == nil {
		return
	}
	subRow(k, "net-form", func() {
		context := L.ActionEdit()
		if adding {
			context = L.NetAdd()
		}
		name, secret := a.draft(&form.NetworkName), a.draft(&form.Secret)
		field := func(key, label string, value *string, hint string, password bool) {
			ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {

				ui.Text(label).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))
				var sig *ui.Signal[string]
				switch value {
				case &form.NetworkName:
					sig = name
				case &form.Secret:
					sig = secret
				default:
					sig = a.draft(value)
				}
				in := ui.TextInput(sig)
				in.Label(context + " · " + label).Key(key + "-in").Disabled(busy).Style(style.Width(style.Fill))
				if password {
					in.Password(true)
				}
				if hint != "" {

					ui.Text(hint).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
				}
			})
		}
		ui.Row().Key("nf-top").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(gap)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(fieldBasis), style.MinWidth(0)).Children(func() {
				field("nf-label", L.NetFormLabel(), &form.Label, "", false)
			})
			ui.Column().Style(style.Grow(1), style.Basis(fieldBasis), style.MinWidth(0)).Children(func() {
				field("nf-name", L.NetFormName(), &form.NetworkName, "", false)
			})
		})
		ui.Column().Key("nf-servers").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {

			ui.Text(L.NetFormServers()).Style(style.FontSize(sizeSmall), style.TextColor(k.text2))

			ui.TextArea(a.draft(&form.Servers)).Lines(2, 6).Key("nf-servers-in").Label(context+" · "+L.NetFormServers()).Disabled(busy).Style(style.Width(style.Fill), style.Font("monospace"))

			ui.Text(L.NetFormServersHint()).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
		})
		hint := L.NetFormSecretHint()
		if adding {
			hint = ""
		}
		field("nf-secret", L.NetFormSecret(), &form.Secret, hint, true)

		ui.Dynamic(func() {
			if weakSecret(secret.Get()) {

				ui.Text(L.NetFormWeak()).Style(style.FontSize(sizeSmall), style.TextColor(k.warnText))
			}
		})
		if errText != "" {

			ui.Text(errText).Style(style.FontSize(sizeSmall), style.TextColor(k.badText))
		}
		ui.Row().Key("nf-btns").Style(style.Width(style.Fill), style.Gap(8), style.Justify(style.End)).Children(func() {
			ui.Button(L.ActionCancel()).Key("nf-cancel").Disabled(busy).OnClick(func() {
				a.update(func() { a.netForm, a.netFormErr = nil, "" })
			})
			invalid := func() bool {
				return strings.TrimSpace(name.Get()) == "" || adding && secret.Get() == "" || busy
			}
			ui.PrimaryButton(L.ActionSave()).Key("nf-save").Disabled(invalid).OnClick(func() {
				a.mu.Lock()
				if a.netSaving || form != a.netForm {
					a.mu.Unlock()
					return
				}
				a.netSaving = true
				a.netFormErr = ""
				f := *form
				a.mu.Unlock()
				a.refreshViews()
				go func() {
					err := a.SaveNetwork(f)
					a.update(func() {
						a.netSaving = false
						if form != a.netForm {
							return
						}
						if err != nil {
							a.netFormErr = err.Error()
							return
						}
						a.netForm, a.netFormErr = nil, ""
					})
				}()
			})
		})
	})
}

// confirmRemoveNetwork asks before forgetting a network's servers, name and secret.
func (a *App) confirmRemoveNetwork(n MeshNetwork) {
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        a.mainWindow(),
			Title:         L.NetRemoveTitle(n.shownName()),
			Message:       L.NetRemoveTitle(n.shownName()),
			Detail:        L.NetRemoveBody(),
			Buttons:       []string{L.NetRemove(), L.ActionCancel()},
			DefaultButton: 1, CancelButton: 1,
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
			a.toast(L.LogSaveFailed())
			return
		}
		a.toast(L.SetLogsSaved())
	}()
}
