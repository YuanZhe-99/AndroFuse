package androidhost

import (
	"fmt"
	"github.com/YuanZhe-99/MyGo-UI/forms"
	"github.com/YuanZhe-99/MyGo-UI/mobile"
	"github.com/YuanZhe-99/MyGo-UI/theme"
	"github.com/egoist/mygo/i18n"
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// Companion tabs (V2.1 design: Home / Permissions / Security).
const (
	tabHome        = "home"
	tabPermissions = "permissions"
	tabSecurity    = "security"
)

// Layout of the Companion view, in dp.
const (
	phoneTwoColumnMin = 680 // Fold 8 unfolded and tablets use two columns
	phoneCardRadius   = 12
	phoneCardPad      = 14
	phoneGap          = 12
	phoneTileSize     = 38 // icon tile of a permission row
	phoneTouch        = 48
	phonePad          = 16
)

// RenderCompanionView renders the Android Companion: a pairing prompt above three tabs, Home,
// Permissions and Security, in one column on phones and two on unfolded foldables (`INV-09`).
// Notes: Keeps the ScrollView mounted and tracked in a window-owned ScrollRegistry so periodic
// background updates never reset scroll position back to the top.
func RenderCompanionView(h *Host) {
	if h == nil {
		return
	}
	rev := h.views.mount()
	scrolls := reactive.ScrollRegistry{}
	c := ui.Current()
	posture := ui.NewSignal(mobile.Posture{})
	colors := mobile.ObserveDisplay(posture)
	c.SetThemes(phoneTheme(colors, false), phoneTheme(colors, true))
	size, safe := c.Size(), c.SafeArea()
	wide := func() bool {
		frame, insets, p := size.Get(), safe.Get(), posture.Get()
		w, h := frame.Width-insets.Left-insets.Right, frame.Height-insets.Top
		if !mobile.KeyboardVisible(insets.Bottom) {
			h -= insets.Bottom
		}
		return (w >= phoneTwoColumnMin || p.HalfOpened && p.Vertical) && mobile.CanSplit(w, h, p)
	}
	current := func() string {
		rev.Get()
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.tab == "" {
			return tabHome
		}
		return h.tab
	}
	render := func(tab string) {
		type appearance struct {
			wide bool
			lang string
		}
		ui.DynamicOn(func() appearance { rev.Get(); return appearance{wide(), i18n.Locale()} }, func(l appearance) { renderPhone(h, l.wide, tab, rev, scrolls) })
	}
	if runtime.GOOS == "android" {
		mobile.BackRouter{func() bool {
			if ui.Untrack(current) == tabHome {
				return false
			}
			h.selectTab(tabHome)
			return true
		}}.FollowStack(func() []string {
			if tab := current(); tab != tabHome {
				return []string{"/", "/" + tab}
			}
			return nil
		}, nil, func(route *ui.Route) {
			tab := strings.TrimPrefix(route.Path(), "/")
			if tab == "" {
				tab = tabHome
			}
			render(tab)
		})
	} else {
		ui.DynamicOn(current, render)
	}
}

// phoneTheme uses Android color roles only when the resolved text and surfaces remain readable.
func phoneTheme(colors theme.MaterialPalette, dark bool) *ui.Theme {
	m := colors.Resolve(theme.StaticMaterial(dark))
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	t := *base
	t.Background, t.Surface, t.Border = m.Surface, m.SurfaceContainer, m.OutlineVariant
	t.Text, t.TextMuted = m.OnSurface, m.OnSurfaceVariant
	t.Accent, t.AccentText = m.Primary, m.OnPrimary
	t.AccentHover, t.AccentPressed = m.Primary.Mix(m.OnPrimary, .08), m.Primary.Mix(m.OnPrimary, .16)
	t.Success, t.Warning, t.Danger = m.Success, m.Warning, m.Error
	return &t
}

// selectTab retains the chosen section when the phone folds or the keyboard appears.
func (h *Host) selectTab(tab string) { h.mu.Lock(); h.tab = tab; h.mu.Unlock(); h.notify() }

// RefreshLanguage updates visible text and existing notifications without restarting the listener.
func (h *Host) RefreshLanguage() {
	h.views.refresh()
	if runtime.GOOS != "android" {
		return
	}
	go func() {
		h.languageMu.Lock()
		defer h.languageMu.Unlock()
		pairText := ""
		if req, ok := h.PendingPair(); ok {
			pairText = L.PairNotifPrompt(req.ClientName)
		}
		_ = androidbridge.SharedContent("notificationLanguage", map[string]string{"pairChannel": L.PairChannel(), "standbyChannel": L.StandbyChannel(), "pairTitle": L.PairNotifTitle(), "pairText": pairText, "standbyTitle": L.StandbyNotifTitle(), "standbyText": L.StandbyNotifText()}, nil)
	}()
}

// phoneBodyState keeps active mobile text editors mounted across background status updates.
type phoneBodyState struct {
	editing bool
	saving  bool
	form    *meshForm
	formErr string
	rename  string
	refresh uint64
}

// renderPhone lays out the Companion for the current fold state and active tab without
// unmounting its ScrollView when background updates arrive.
func renderPhone(h *Host, wide bool, tab string, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	if h == nil {
		return
	}
	scrollKey := "tab-" + tab
	if wide {
		scrollKey = "wide-" + tab
	}
	bodyKey := func() phoneBodyState {
		current := rev.Get()
		h.mu.Lock()
		form := h.meshForm
		if tab != tabHome {
			form = nil
		}
		formErr := ""
		saving := false
		if form != nil {
			formErr = form.Err
			saving = form.Saving
		}
		renaming := h.renaming
		if !wide && tab != tabHome {
			renaming = ""
		}
		h.mu.Unlock()
		st := phoneBodyState{editing: form != nil || renaming != "", form: form, formErr: formErr, rename: renaming, saving: saving}
		if !st.editing {
			st.refresh = current
		}
		return st
	}

	safe := ui.Current().SafeArea()
	keyboard := func() bool { return mobile.KeyboardVisible(safe.Get().Bottom) }
	column := func(key string, body func()) {
		scrolls.Track(ui.ScrollView().Key(key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(style.Fill), style.Padding(phonePad), style.PaddingBottom(func() float32 { return mobile.NavInset(false, safe.Get().Bottom) })), scrollKey+"-"+key).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(phoneGap)).Children(body)
		})
	}
	ui.Column().Key("companion-shell").Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		ui.Row().Key("companion-cols").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
			column("companion-scroll", func() {
				ui.DynamicOn(func() *pairPrompt { rev.Get(); h.mu.Lock(); defer h.mu.Unlock(); return h.pair }, func(_ *pairPrompt) { h.pairPrompt() })
				ui.DynamicOn(bodyKey, func(_ phoneBodyState) {
					if wide || tab == tabHome {
						h.homeTab(wide)
					} else if tab == tabPermissions {
						h.permissionsTab()
					} else {
						h.securityTab()
					}
				})
			})
			if wide {
				column("companion-detail", func() {
					if tab != tabHome {
						ui.Dynamic(func() {
							rev.Get()
							if tab == tabPermissions {
								h.permissionsTab()
							} else {
								h.securityTab()
							}
						})
						return
					}
					ui.DynamicOn(bodyKey, func(_ phoneBodyState) {
						h.connectionDetails()
					})
				})
			}
		})
		ui.Show(func() bool { return !keyboard() }, func() { h.tabBar(tab) })
	})
}

// card is the surface every Companion section sits on.
func card() ui.Element {
	return ui.Column().Style(style.Width(style.Fill), style.Padding(phoneCardPad), style.Gap(10), style.Radius(phoneCardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
}

// sectionTitle is a muted label above a group of rows.
func sectionTitle(s string) {
	ui.Text(s).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
}

// pairPrompt asks the phone's user to confirm a computer's pairing request by tapping the
// 6-digit SAS code matching what the computer shows (`INV-09`).
func (h *Host) pairPrompt() {
	req, choices, ok := h.PendingPairChoices()
	if !ok {
		return
	}

	card().Style(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)).Children(func() {
		ui.Text(L.PairPromptTitle()).Style(style.FontWeight(style.Bold), style.FontSize(16))
		if req.ScreenOff {
			ui.Text(L.PairScreenOff()).Style(style.FontSize(13))
		}
		ui.Text(L.PairPromptChoose(req.ClientName)).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
		ui.Row().Key("comp-pair-choices").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {

			for i, ch := range choices {
				ch := ch
				b := ui.ButtonBase().Key(fmt.Sprintf("comp-pair-choice-%d", i)).Style(style.Grow(1), style.Basis(84), style.MinHeight(phoneTouch), style.Radius(10), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.Justify(style.Center)).Label(spaced(ch))
				b.Children(func() {
					ui.Text(spaced(ch)).Style(style.FontWeight(style.Bold), style.FontSize(16), style.FontFeatures("tnum"))
				})
				b.OnClick(func() {
					go h.answerPrompt(req, ch)
				})
			}
		})
		ui.Row().Key("comp-pair-actions").Style(style.Gap(8)).Children(func() {
			ui.Button(L.PairDecline()).Key("comp-pair-decline").Style(style.MinHeight(phoneTouch)).OnClick(func() {
				go h.answerPrompt(req, "")
			})
		})
	})
}

// homeTab puts the service and paired computers before setup and network details.
func (h *Host) homeTab(wide bool) {
	h.mu.Lock()
	running, cfg, lastErr, active := h.running, h.cfg, h.lastErr, h.mesh.active > 0
	h.mu.Unlock()

	ui.Column().Key("comp-head").Style(style.Width(style.Fill), style.Gap(4), style.Padding(8, 4, 4, 4)).Children(func() {
		ui.Text(L.AppName()).Style(style.FontWeight(style.Bold), style.FontSize(28))
		ui.Text(L.PhoneTagline()).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
	})

	sectionTitle(L.PhoneSectionConnection())

	card().Children(func() {
		ui.Row().Key("comp-service-row").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
			dot := style.Palette.TextMuted
			title, sub := L.PhoneServiceOff(), L.PhoneServiceOffSub()
			if running {
				dot, title, sub = style.Palette.Accent, L.PhoneServiceOn(), L.PhoneServiceOnSub()
				if active {
					sub = L.PhoneActive()
				} else if len(cfg.Computers) == 0 {
					sub = L.PhoneWaiting()
				}
			}
			ui.Box().Key("comp-service-dot").Style(style.Width(10), style.Height(10), style.Radius(5), style.Background(dot))
			ui.Column().Key("comp-service-text").Style(style.Basis(140), style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(15))
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})

			if running {
				ui.Button(L.CompanionActionStop()).Key("comp-btn-stop").OnClick(func() {
					go h.StopByUser()
				})
			} else {
				ui.PrimaryButton(L.CompanionActionStart()).Key("comp-btn-start").OnClick(func() {
					go func() { _ = h.StartServer() }()
				})
			}
		})

		if lastErr != "" {
			ui.Text(L.PhoneServiceIssue()).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
	})
	sectionTitle(L.PhoneComputersTitle())
	h.computersCard()
	h.batteryReminder()
	h.daemonCard()
	h.adbCard()
	if !wide {
		on := 0
		for _, v := range []bool{cfg.Permissions.Telemetry, cfg.Permissions.Clipboard, cfg.Permissions.Notifications, cfg.Permissions.FileTransfer,
			cfg.Permissions.AppContinuity, cfg.Permissions.DisplayGuard, cfg.Permissions.ScreenShare, cfg.Permissions.ADBBeacon, cfg.Permissions.MediaBridge} {
			if v {
				on++
			}
		}
		h.linkRow("home-perms", iconShield, L.PhonePermsSummary(), L.PhonePermsOn(on), tabPermissions)
		h.linkRow("home-security", iconLock, L.PhoneSecuritySummary(), L.PhoneSecuritySub(), tabSecurity)
	}

	if !wide {
		h.connectionDetails()
	}
}

// connectionDetails keeps network controls together and places diagnostic addresses last.
func (h *Host) connectionDetails() {
	sectionTitle(L.MeshPhoneTitle())
	h.assistantCard()
	h.meshCard()
	sectionTitle(L.PhoneConnections())
	h.nodeIDCard()
	h.directLANCard()
	sectionTitle(L.PhoneSectionMore())
	h.aboutCard()
}

// linkRow is a Home card that opens another tab (on unfolded foldables every tab already shows).
func (h *Host) linkRow(key string, icon *ui.SVG, title, sub, tab string) {
	b := ui.ButtonBase().Key(key).Style(style.Width(style.Fill), style.Padding(phoneCardPad), style.Radius(phoneCardRadius), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Label(title)
	b.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(icon)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(14))
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			ui.Icon(iconChevron).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
		})
	})

	b.OnClick(func() {
		h.mu.Lock()
		h.tab = tab
		defer h.notify()
		h.mu.Unlock()
	})
}

// nodeIDCard displays this phone's live unified 4x4 NodeID with a one-tap Copy button.
func (h *Host) nodeIDCard() {
	c := ui.Current()
	formatted := h.NodeIDFormatted()
	display := formatted
	if display == "" {
		display = L.NetNodeIDPending()
	}
	card().Key("comp-nodeid-card").Children(func() {
		ui.Row().Key("comp-nodeid-row").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(iconShield)
			ui.Column().Key("comp-nodeid-text").Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(L.NetNodeIDLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Text(display).Style(style.FontWeight(style.Bold), style.FontSize(16), style.Font("monospace"), style.FontFeatures("tnum"))
				ui.Text(L.NetNodeIDSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			if formatted != "" {
				ui.Button(L.ActionCopy()).Key("comp-nodeid-copy").OnClick(func() {
					c.WriteClipboard(formatted)
					c.Toast(L.Copied())
				})
			}
		})
	})
}

// assistantCard renders the EasyTier MyGo App Network Assistant toggle, live connection pill,
// Android non-VPN coexistence indicator, and shared EasyTier & Tailscale networks list.
func (h *Host) assistantCard() {
	snap := h.AssistantSnapshot()
	useAssistant := h.UseAppAssistant()

	card().Key("comp-assistant-card").Children(func() {
		switchRow("comp-assistant", L.NetAssistantToggle(), L.NetAssistantToggleSub(), &useAssistant, func() {
			h.SetUseAppAssistant(useAssistant)
		})

		ui.Row().Key("comp-assistant-status").Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
			switch {
			case !useAssistant:
				phonePill("comp-ast-pill", L.NetAssistantOff(), style.Palette.Background, style.Palette.TextMuted)
			case snap.Available && len(snap.SharedNetworks) > 0:
				phonePill("comp-ast-pill", L.NetAssistantConnected(len(snap.SharedNetworks)), style.Palette.Accent.Alpha(0.16), style.Palette.Accent)
			case snap.Available:
				phonePill("comp-ast-pill", L.NetAssistantConnectedIdle(), style.Palette.Accent.Alpha(0.16), style.Palette.Accent)
			default:
				phonePill("comp-ast-pill", L.NetAssistantStandalone(), style.Palette.Background, style.Palette.TextMuted)
			}
			if useAssistant && snap.Available && snap.AndroidNonVPN {
				phonePill("comp-ast-nonvpn", L.NetAssistantNonVPN(), style.Palette.Accent.Alpha(0.16), style.Palette.Accent)
			}
		})

		switch {
		case useAssistant && snap.Available && snap.AndroidNonVPN:
			ui.Text(L.NetAssistantNonVPNSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		case useAssistant && !snap.Available:
			ui.Text(L.NetAssistantStandaloneSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}

		if useAssistant && snap.Available {
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
			ui.Text(L.NetAssistantSharedTitle()).Style(style.FontWeight(style.Bold), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			if len(snap.SharedNetworks) == 0 {
				ui.Text(L.NetAssistantSharedNone()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			} else {
				for _, n := range snap.SharedNetworks {
					addr := strings.TrimSpace(n.SelfIPv4)
					if addr == "" {
						addr = strings.TrimSpace(n.ScopedDomain)
					}
					kind := sharedNetworkKindLabel(n.Kind)
					meta := L.NetAssistantSharedMetaNoAddr(kind, n.PeerCount)
					if addr != "" {
						meta = L.NetAssistantSharedMeta(kind, addr, n.PeerCount)
					}
					title := strings.TrimSpace(n.Name)
					if title == "" {
						title = n.ID
					}
					ui.Row().Key("comp-shared-"+n.ID).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(style.Palette.Accent), style.NoShrink(true))
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
							ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(13), style.SingleLine(true))
							ui.Text(meta).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"))
						})
						phonePill("comp-shared-kind-"+n.ID, kind, style.Palette.Background, style.Palette.TextMuted)
					})
				}
			}
		}
	})
}

// directLANCard displays read-only proxy-clean detected local addresses (LAN IPv4, .local,
// *.ts.net, *.et.net, *.mygo.internal) filtered by MyGo-Network/netaddr.
func (h *Host) directLANCard() {
	c := ui.Current()
	addrs := uniqueStrings(h.DetectedLocalAddresses())
	card().Key("comp-lan-card").Children(func() {
		ui.Text(L.NetDirectLANTitle()).Style(style.FontWeight(style.Bold), style.FontSize(14))
		ui.Text(L.NetDirectLANSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		if len(addrs) == 0 {
			ui.Text(L.NetDirectLANNone()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			return
		}
		ui.Row().Key("comp-lan-chips").Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true)).Children(func() {
			for i, addr := range addrs {
				addr := addr
				b := ui.ButtonBase().Key(fmt.Sprintf("comp-lan-%d", i)).Label(addr).Style(
					style.Height(24), style.Padding(0, 9), style.Radius(12),
					style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
					style.Align(style.Center), style.NoShrink(true),
				)
				b.Children(func() {
					ui.Text(addr).Style(style.FontSize(11), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Font("monospace"), style.FontFeatures("tnum"))
				})
				b.OnClick(func() {
					c.WriteClipboard(addr)
					c.Toast(L.Copied())
				})
			}
		})
	})
}

// phonePill renders a compact rounded badge pill on mobile views.
func phonePill(key, text string, bg, fg style.Color) {
	ui.Row().Key(key).Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.FontSize(11), style.TextColor(fg), style.SingleLine(true), style.FontFeatures("tnum"))
	})
}

// meshCard shows the phone's EasyTier network (handed over by a paired computer or typed here),
// Edit, its low-power switch, EasyTier MyGo delegation badge, and Leave.
func (h *Host) meshCard() {
	name, running, errMsg := h.MeshState()
	delegated := h.MeshDelegated()
	shown := name
	h.mu.Lock()
	if h.cfg.Mesh != nil && h.cfg.Mesh.Label != "" {
		shown = h.cfg.Mesh.Label
	}
	h.mu.Unlock()

	card().Children(func() {
		ui.Row().Key("comp-mesh-head").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(iconGlobe)
			ui.Column().Key("comp-mesh-text").Style(style.Basis(152), style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				title := L.MeshPhoneNotJoined()
				if name != "" {
					title = shown
				}
				ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(14), style.SingleLine(true))

				switch {
				case name == "":
					ui.Text(L.MeshPhoneNone()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				case delegated:
					ui.Text(L.NetDelegatedSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				case running:
					ui.Text(L.MeshPhoneJoined(shown)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				default:
					ui.Text(L.MeshPhoneConnecting()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
			})
			if name != "" && delegated {
				phonePill("comp-mesh-delegated", L.NetDelegatedBadge(), style.Palette.Accent.Alpha(0.16), style.Palette.Accent)
			}
			h.mu.Lock()
			editing := h.meshForm != nil
			h.mu.Unlock()

			if !editing {
				label := L.MeshPhoneJoinOwn()
				if name != "" {
					label = L.ActionEdit()
				}
				ui.Button(label).Key("comp-mesh-edit").OnClick(func() {
					h.editMesh()
				})
			}

			if name != "" && !editing {
				ui.Button(L.MeshPhoneLeave()).Key("comp-mesh-leave").OnClick(func() {
					go h.LeaveMesh()
				})
			}
		})
		h.meshEditor()
		if name != "" {
			saver := !h.MeshFullSpeed()
			switchRow("mesh-saver", L.MeshSaverTitle(), L.MeshSaverDesc(), &saver, func() { h.SetMeshFullSpeed(!saver) })
		}

		if errMsg != "" {
			ui.Text(L.NetRouteFailed()).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
	})
}

// settingsCard holds background standby (PLAN §9.1-3), the app's language, and ways to Android's
// notification and battery settings for AndroFuse.
func (h *Host) settingsCard() {
	h.mu.Lock()
	standby := h.cfg.Standby
	h.mu.Unlock()

	card().Children(func() {
		ui.Column().Key("comp-lang").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Text(L.SettingsLanguage()).Style(style.FontWeight(style.Bold), style.FontSize(14))
			choice := ui.NewSignal(h.language())
			forms.LanguageSelect("comp-language", L.SettingsLanguage(), L.PrefSystemLanguage(), L.Languages(), choice.Get, func(tag string) { choice.Set(tag); h.setLanguage(tag); h.notify() }).Style(style.MinHeight(phoneTouch))
		})
		ui.Divider()
		switchRow("standby", L.StandbyTitle(), L.StandbyDesc(), &standby, func() { go h.SetStandby(standby) })
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		b := ui.ButtonBase().Key("comp-notif").Style(style.Width(style.Fill), style.MinHeight(phoneTouch)).Label(L.PhoneNotifTitle())
		b.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(L.PhoneNotifTitle()).Style(style.FontWeight(style.Bold), style.FontSize(14))
					ui.Text(L.PhoneNotifSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				ui.Icon(iconChevron).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			})
		})
		b.OnClick(func() {
			go androidbridge.OpenNotificationSettings()
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		batterySub := L.PhoneBatteryOn()
		if h.batteryRestricted() {
			batterySub = L.PhoneBatteryOff()
		}
		bb := ui.ButtonBase().Key("comp-battery").Style(style.Width(style.Fill), style.MinHeight(phoneTouch)).Label(L.PhoneBatteryTitle())
		bb.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(L.PhoneBatteryTitle()).Style(style.FontWeight(style.Bold), style.FontSize(14))
					ui.Text(batterySub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				ui.Icon(iconChevron).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			})
		})
		bb.OnClick(func() {
			go h.openBatterySettings()
		})
	})
}

// language and setLanguage reach the app's saved language (SetLanguageHooks); without hooks the
// choice is not kept.
func (h *Host) language() string {
	if h.getLang == nil {
		return ""
	}
	return h.getLang()
}

// setLanguage asks the app to persist the tag chosen in the Companion.
func (h *Host) setLanguage(lang string) {
	if h.setLang != nil {
		h.setLang(lang)
	}
}

// SetLanguageHooks connects the phone's language choice to the app's preferences: get returns the
// saved one ("" for the system's) and set saves and applies a new one.
func (h *Host) SetLanguageHooks(get func() string, set func(string)) {
	h.getLang, h.setLang = get, set
}

// permissionsTab groups the graded opt-in permissions: everyday collaboration, then screen and
// safety (`INV-09`).
func (h *Host) permissionsTab() {
	h.mu.Lock()
	p := h.cfg.Permissions
	h.mu.Unlock()
	type perm struct {
		key, title, sub string
		icon            *ui.SVG
		on              bool
	}
	groups := []struct {
		title string
		perms []perm
	}{
		{L.PhonePermsEveryday(), []perm{
			{"telemetry", L.PermTelemetry(), L.PermTelemetrySub(), iconBattery, p.Telemetry},
			{"clipboard", L.PermClipboard(), L.PermClipboardSub(), iconClipboard, p.Clipboard},
			{"notifications", L.PermNotifications(), L.PermNotificationsSub(), iconBell, p.Notifications},
			{"file_transfer", L.PermFileTransfer(), L.PermFileTransferSub(), iconFolder, p.FileTransfer},
			{"app_continuity", L.PermAppContinuity(), L.PermAppContinuitySub(), iconHandoff, p.AppContinuity},
		}},
		{L.PhonePermsScreen(), []perm{
			{"screen_share", L.PermScreenShare(), L.PermScreenShareSub(), iconScreen, p.ScreenShare},
			{"media_bridge", L.PermMediaBridge(), L.PermMediaBridgeSub(), iconMic, p.MediaBridge},
			{"display_guard", L.PermDisplayGuard(), L.PermDisplayGuardSub(), iconScreen, p.DisplayGuard},
			{"adb_beacon", L.PermADBBeacon(), L.PermADBBeaconSub(), iconGlobe, p.ADBBeacon},
		}},
	}

	for gi, g := range groups {
		sectionTitle(g.title)
		card().Key(fmt.Sprintf("perm-group-%d", gi)).Children(func() {
			for _, pm := range g.perms {
				on := pm.on
				ui.Row().Key("perm-row-"+pm.key).Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					tile(pm.icon)
					switchRow("perm-"+pm.key, pm.title, pm.sub, &on, func() {
						h.SetPermission(pm.key, on)
						if on && pm.key == "notifications" {
							go androidbridge.SharedContent("noticeSettings", nil, nil)
						}
					})
				})
				if pm.key == "file_transfer" && on {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true)).Children(func() {
						ui.Button(L.ChooseFolder()).OnClick(func() { go androidbridge.SharedContent("chooseFolder", nil, nil) })
						ui.Button(L.StopFolder()).OnClick(func() { go androidbridge.SharedContent("clearFolder", nil, nil) })
					})
				}
			}
		})
	}
}

// securityTab holds the certificate fingerprint and the recent activity.
func (h *Host) securityTab() {
	c := ui.Current()
	h.mu.Lock()
	fp := h.FingerprintLocked()
	audit := append([]auditEntry(nil), h.audit...)
	h.mu.Unlock()

	sectionTitle(L.PhoneSectionSettings())
	h.settingsCard()
	sectionTitle(L.CompanionFingerprintLabel())

	card().Children(func() {
		ui.Text(fp).Style(style.FontSize(12), style.FontFeatures("tnum"))
		ui.Text(L.PhoneFingerprintSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Row().Key("comp-fp-actions").Children(func() {
			ui.Button(L.ActionCopy()).Key("comp-fp-copy").Disabled(fp == "").OnClick(func() {
				c.WriteClipboard(fp)
				c.Toast(L.Copied())
			})
		})
	})

	if len(audit) > 0 {
		sectionTitle(L.CompanionAuditTitle())

		card().Children(func() {
			for i := len(audit) - 1; i >= 0; i-- {
				ui.Text(audit[i].stamp+" · "+audit[i].summary()).Key(fmt.Sprintf("audit-%d", i)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"))
			}
		})
	}
}

// tabBar keeps three named destinations available on both phone and unfolded layouts.
func (h *Host) tabBar(tab string) {
	tabs := []string{tabHome, tabPermissions, tabSecurity}
	items := []mobile.Destination{{Label: L.PhoneTabHome(), Icon: iconHomeTab}, {Label: L.PhoneTabPermissions(), Icon: iconShield}, {Label: L.PhoneTabSecurity(), Icon: iconLock}}
	selected := ui.NewSignal(map[string]int{tabHome: 0, tabPermissions: 1, tabSecurity: 2}[tab])
	colors := mobile.IslandColors{SurfaceContainer: style.Palette.Surface, SecondaryContainer: style.Palette.Accent, OnSecondaryContainer: style.Palette.AccentText, OnSurfaceVariant: style.Palette.TextMuted, Outline: style.Palette.Border}
	mobile.FloatingIsland("companion", colors, phoneGap, items, selected.Get, func(i int) { selected.Set(i); h.selectTab(tabs[i]) }, func() float32 { return 0 })
}

// switchRow is a title, a muted line and a switch that runs onChange after the user flips it.
func switchRow(key, title, sub string, v *bool, onChange func()) {
	ui.Row().Key(key+"-row").Style(style.Grow(1), style.MinHeight(phoneTouch), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
		ui.Column().Key(key+"-text").Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontSize(14))
			if sub != "" {
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
		})

		{
			choice := ui.NewSignal(*v)
			ui.Switch(choice, "").Key(key + "-sw").Label(title).OnChange(func() {
				*v = choice.Peek()

				onChange()
			})
		}
	})
}

// tile is the fixed-size icon container of a row.
func tile(icon *ui.SVG) {
	ui.Box().Style(style.Width(phoneTileSize), style.Height(phoneTileSize), style.NoShrink(true), style.Radius(10), style.Background(style.Palette.SurfaceHover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Icon(icon).Style(style.Width(18), style.Height(18), style.TextColor(style.Palette.Accent))
	})
}

// spaced groups a 6-digit code as "123 456".
func spaced(code string) string {
	if len(code) == 6 {
		return code[:3] + " " + code[3:]
	}
	return code
}

// lanIPv4 returns the phone's outbound IPv4 address, found without sending anything (a UDP
// "connection" only picks a route), or "" offline.
func lanIPv4() string {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if a, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.String()
	}
	return ""
}

// daemonCard shows whether the persistent direct wireless control daemon is active (`PLAN` §9.2).
func (h *Host) daemonCard() {
	h.mu.Lock()
	ready := h.daemonReady
	h.mu.Unlock()
	dot := style.Palette.TextMuted
	title, sub := L.PhoneDaemonOff(), L.PhoneDaemonOffSub()
	if ready {
		dot, title, sub = style.Palette.Accent, L.PhoneDaemonReady(), L.PhoneDaemonReadySub()
	}

	card().Children(func() {
		ui.Row().Key("comp-daemon-row").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(iconScreen)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Box().Key("comp-daemon-dot").Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(dot))
					ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(14))
				})
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})
	})
}

// adbCard shows this phone's Wireless debugging port, which the Companion finds on its own
// (NsdManager) and gives the paired computer, or why there is none.
func (h *Host) adbCard() {
	h.mu.Lock()
	port, network, check := h.cfg.WirelessADBPort, h.network, h.beaconCheck
	ready := h.daemonReady && h.daemonFDVerified && h.cfg.Permissions.ScreenShare
	h.mu.Unlock()
	title, sub := L.PhoneADBOff(), L.PhoneADBOffSub()
	switch {
	case port > 0:
		title, sub = L.PhoneADBPort(port), L.PhoneADBPortSub()
	case ready:
		sub = L.PhoneADBNotNeeded()
	case network != "" && network != "wifi" && network != "ethernet":
		title, sub = L.PhoneADBNoWifi(), L.PhoneADBNoWifiSub()
	}

	card().Children(func() {
		sectionTitle(L.PhoneADBTitle())
		ui.Row().Key("comp-adb-row").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(iconGlobe)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(14), style.FontFeatures("tnum"))
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})

		if check != "" && port > 0 {
			ui.Text(check).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
	})
}

// meshEditor is the network form under the network card while it is open: name, servers and
// secret, as on the computer's Settings › Network.
func (h *Host) meshEditor() {
	h.mu.Lock()
	f := h.meshForm
	h.mu.Unlock()
	if f == nil {
		return
	}

	ui.Column().Key("comp-mesh-form").Style(style.Width(style.Fill), style.Gap(10), style.Padding(8, 0, 0, 0)).Children(func() {
		ui.Text(L.NetFormName()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

		name := phoneDraft(&f.Name)
		ui.TextInput(name).Label(L.NetFormName()).Key("comp-mesh-name").Disabled(f.Saving).Style(style.Width(style.Fill))
		ui.Text(L.NetFormLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

		ui.TextInput(phoneDraft(&f.Label)).Label(L.NetFormLabel()).Key("comp-mesh-label").Disabled(f.Saving).Style(style.Width(style.Fill))
		ui.Text(L.NetFormServers()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

		ui.TextArea(phoneDraft(&f.Servers)).Lines(2, 5).Label(L.NetFormServers()).Key("comp-mesh-servers").Disabled(f.Saving).Style(style.Width(style.Fill), style.Font("monospace"))
		ui.Text(L.NetFormServersHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Text(L.NetFormSecret()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

		secret := phoneDraft(&f.Secret)
		ui.TextInput(secret).Password(true).Label(L.NetFormSecret()).Key("comp-mesh-secret").Disabled(f.Saving).Style(style.Width(style.Fill))

		if f.Err != "" {
			ui.Text(L.NetRouteFailed()).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
		ui.Row().Key("comp-mesh-btns").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Justify(style.End)).Children(func() {

			ui.Button(L.ActionCancel()).Key("comp-mesh-cancel").Disabled(f.Saving).OnClick(func() {
				h.mu.Lock()
				if h.meshForm == f && !f.Saving {
					h.meshForm = nil
				}
				h.mu.Unlock()
				h.notify()
			})
			invalid := func() bool { return strings.TrimSpace(name.Get()) == "" || secret.Get() == "" || f.Saving }
			ui.PrimaryButton(L.ActionSave()).Key("comp-mesh-save").Disabled(invalid).OnClick(func() {
				h.mu.Lock()
				if f.Saving || h.meshForm != f {
					h.mu.Unlock()
					return
				}
				f.Saving = true
				snapshot := *f
				h.mu.Unlock()
				h.notify()
				go h.saveMeshForm(snapshot)
			})
		})
	})
}

// computersCard lists the computers paired with this phone, most recently connected first, each
// with when it last connected, Rename (a name kept on this phone) and Forget.
func (h *Host) computersCard() {
	list := h.Computers()

	card().Children(func() {

		if len(list) == 0 {
			ui.Text(L.PhoneComputersNone()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			return
		}

		for _, pc := range list {
			key := "comp-pc-" + pc.ID
			h.mu.Lock()
			renaming := h.renaming
			h.mu.Unlock()
			if renaming == pc.ID {
				ui.Row().Key(key+"-edit").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {

					ui.TextInput(phoneDraft(&h.renameText)).Label(L.ActionRename()).Key(key+"-name").Style(style.Grow(1), style.MinWidth(0))

					ui.Button(L.ActionCancel()).Key(key + "-cancel").OnClick(func() {
						h.mu.Lock()
						h.renaming = ""
						h.mu.Unlock()
						h.notify()
					})
					ui.PrimaryButton(L.ActionSave()).Key(key + "-save").OnClick(func() {
						h.mu.Lock()
						id, text := pc.ID, h.renameText
						h.renaming = ""
						h.mu.Unlock()
						h.notify()
						go h.RenameComputer(id, text)
					})
				})
				continue
			}
			ui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				tile(iconLaptop)
				ui.Column().Key(key+"-text").Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(pc.shownName()).Style(style.FontWeight(style.Bold), style.FontSize(14), style.SingleLine(true))
					when := "—"
					if !pc.LastSeen.IsZero() {
						when = pc.LastSeen.Local().Format("2006-01-02 15:04")
					}
					ui.Text(L.PhoneComputerLastSeen(when)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
				more := ui.ButtonBase().Key(key+"-more").Style(style.Width(phoneTouch), style.Height(phoneTouch), style.NoShrink(true), style.Radius(20), style.Align(style.Center), style.Justify(style.Center)).Label(L.PhoneComputerMore())
				more.Children(func() {
					ui.Icon(iconMore).Style(style.Width(20), style.Height(20), style.TextColor(style.Palette.TextMuted))
				})
				forget := ui.NewSignal(false)
				ui.AlertDialog(forget, L.PhoneForgetTitle(pc.shownName()), L.PhoneForgetBody(), ui.AlertButton{Label: L.ActionCancel()}, ui.AlertButton{Label: L.PhoneComputerForget(), Destructive: true, OnClick: func() { go h.ForgetComputer(pc.ID) }})
				more.PopoverMenuButton(func(m *ui.Menu) {

					m.Item(L.ActionRename()).OnClick(func() {
						h.mu.Lock()
						h.renaming, h.renameText = pc.ID, pc.shownName()
						h.mu.Unlock()
						h.notify()
					})
					m.Item(L.PhoneComputerForget()).Danger().OnClick(func() {
						forget.Set(true)
					})
				})
			})
		}
	})
}

// aboutCard shows the Companion's version and its certificate fingerprint, which a paired
// computer pins.
func (h *Host) aboutCard() {

	card().Children(func() {
		ui.Row().Key("comp-about-row").Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(iconInfo)
			ui.Column().Key("comp-about-text").Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(L.PhoneAboutTitle()).Style(style.FontWeight(style.Bold), style.FontSize(14))
				ui.Text(L.PhoneVersion(version.Version)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})
	})
}

// batteryRestricted reports whether Android may restrict AndroFuse in the background, read again
// in the background at most every 3 s while a view asks, so the reminder goes away soon after the
// phone's user allows background use.
func (h *Host) batteryRestricted() bool {
	h.mu.Lock()
	limited, stale := h.batteryLimited, time.Since(h.batteryChecked) > 3*time.Second
	if stale {
		h.batteryChecked = time.Now()
	}
	h.mu.Unlock()
	if stale {
		go func() {
			now := androidbridge.BatteryRestricted()
			h.mu.Lock()
			changed := now != h.batteryLimited
			h.batteryLimited = now
			h.mu.Unlock()
			if changed {
				h.notify()
			}
		}()
	}
	return limited
}

// batteryReminder asks, at the top of Home, to let AndroFuse run in the background while Android
// may freeze it (Samsung and others pause backgrounded apps, which then stop answering the PC).
func (h *Host) batteryReminder() {
	if !h.batteryRestricted() {
		return
	}

	card().Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			tile(iconBattery)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(L.BatteryRemindTitle()).Style(style.FontWeight(style.Bold), style.FontSize(14))
				ui.Text(L.BatteryRemindSub()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})
		ui.PrimaryButton(L.BatteryRemindAction()).Key("comp-battery-open").OnClick(func() {
			go h.openBatterySettings()
		})
	})
}

// Resumed rereads what the phone's user may have changed in Android's settings while AndroFuse
// was in the background (battery usage), transitions foreground state back on, triggers sibling
// NodeID consensus refresh, and wakes bridge.Manager immediately; the app calls it on App.OnActivate.
func (h *Host) Resumed() {
	h.mu.Lock()
	h.batteryChecked = time.Time{}
	h.mu.Unlock()
	h.SetForeground(true)
	androidbridge.RefreshNodeID()
	go h.reconcileAssistantNow()
	h.notify()
}

// openBatterySettings opens Android's battery setting for AndroFuse, then rereads it every second
// for up to a minute and redraws once it changes: Android's "allow background use" dialog only
// pauses the app, so no resume tells the view the phone's user answered.
func (h *Host) openBatterySettings() {
	androidbridge.OpenBatterySettings()
	h.mu.Lock()
	was := h.batteryLimited
	h.mu.Unlock()
	for range 60 {
		time.Sleep(time.Second)
		now := androidbridge.BatteryRestricted()
		if now != was {
			h.mu.Lock()
			h.batteryLimited, h.batteryChecked = now, time.Now()
			h.mu.Unlock()
			h.notify()
			return
		}
	}
}

// phoneDraft binds one mounted text editor to its local form.
func phoneDraft(value *string) *ui.Signal[string] {
	text := ui.NewSignal(*value)
	ui.Watch(text.Get, func(now, _ string) { *value = now })
	return text
}
