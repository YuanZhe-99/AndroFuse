package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// Pages that show sessions: "pane:<id>" is one docked session, pageSplit two side by side.
const (
	panePrefix = "pane:"
	pageSplit  = "split"
)

// windowPrefix marks a sidebar entry that raises a session in its own window.
const windowPrefix = "win:"

// paneSplit is the two docked sessions shown together and how the room is shared between them.
type paneSplit struct {
	A, B     string  // session IDs: left (or top) and right (or bottom)
	Vertical bool    // B below A instead of beside it
	Percent  float32 // room A takes, 0–100
}

// mainWindow returns the main window, or nil while it is closed to the tray.
func (a *App) mainWindow() *mygo.Window {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.window
}

// opensInWindow reports whether sessions of mode open in their own window by default
// (Settings › General › Where things open).
func (a *App) opensInWindow(mode SessionMode) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if mode == SessionModeApp {
		return a.prefs.AppsInWindow
	}
	return a.prefs.StreamsInWindow
}

// dockSession shows the docked session id in the main window: alone, or beside the pane showing
// now when beside is set and one is.
// Side effects: switches the main window's page and raises it.
func (a *App) dockSession(id string, beside bool) {
	a.update(func() { a.dockLocked(id, beside) })
	a.Focus()
}

// dockLocked switches the page to the docked session id; the caller holds a.mu.
func (a *App) dockLocked(id string, beside bool) {
	cur, isPane := strings.CutPrefix(a.page, panePrefix)
	switch {
	case beside && isPane && cur != id:
		a.split = &paneSplit{A: cur, B: id, Percent: 50}
		a.page = pageSplit
	case a.split != nil && (a.split.A == id || a.split.B == id):
		a.page = pageSplit
	default:
		a.page = panePrefix + id
	}
}

// undockSession takes id out of the main window's panes, as it pops out or ends: a split falls
// back to the other pane, a page showing only id falls back to Home.
func (a *App) undockSession(id string) {
	a.update(func() { a.undockLocked(id) })
}

func (a *App) undockLocked(id string) {
	if s := a.split; s != nil && (s.A == id || s.B == id) {
		other := s.A
		if other == id {
			other = s.B
		}
		a.split = nil
		if a.page == pageSplit {
			a.page = panePrefix + other
		}
	}
	if a.page == panePrefix+id {
		a.page = pageHome
	}
}

// splitWith shows the docked sessions first and second side by side, or second below first.
func (a *App) splitWith(first, second string, vertical bool) {
	a.update(func() {
		a.split = &paneSplit{A: first, B: second, Vertical: vertical, Percent: 50}
		a.page = pageSplit
	})
}

// unsplit leaves only keep showing from a split.
func (a *App) unsplit(keep string) {
	a.update(func() {
		a.split = nil
		a.page = panePrefix + keep
	})
}

// sessionsSorted returns the open sessions in a stable order (their IDs carry their start time).
func (a *App) sessionsSorted() []*SessionWindow {
	a.mu.Lock()
	list := make([]*SessionWindow, 0, len(a.sessions))
	for _, s := range a.sessions {
		list = append(list, s)
	}
	a.mu.Unlock()
	slices.SortFunc(list, func(x, y *SessionWindow) int { return strings.Compare(x.spec.ID, y.spec.ID) })
	return list
}

// session returns the open session id.
func (a *App) session(id string) *SessionWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[id]
}

// kindWord names what a session shows: Samsung DeX, the large-screen desktop (not DeX), the phone
// screen, an app window, or the camera (`INV-06`).
func (sw *SessionWindow) kindWord() string {
	switch sw.spec.Mode {
	case SessionModeDeX, SessionModeMiracastDeX:
		return L.KindDeX()
	case SessionModeDeXFallback:
		return L.KindDeXFallbackShort()
	case SessionModeApp:
		return L.KindApp()
	case SessionModeCamera:
		return L.KindCamera()
	default:
		return L.KindScreen()
	}
}

// paneArea fills the main window with the session page: one docked session, or a split of two.
// Returns: false when the page names no open session, so the caller shows Home instead.
func (a *App) paneArea() bool {
	a.mu.Lock()
	page, split := a.page, a.split
	a.mu.Unlock()
	if page == pageSplit && split != nil {
		sa, sb := a.session(split.A), a.session(split.B)
		if sa == nil || sb == nil {
			return false
		}
		build := ui.SplitPercent
		if split.Vertical {
			build = ui.SplitVerticalPercent
		}
		// The window's buttons go on the top-right pane: B beside A, A above B.

		ratio := ui.NewSignal(split.Percent)
		ui.Watch(ratio.Get, func(v, _ float32) { a.mu.Lock(); split.Percent = v; a.mu.Unlock() })
		build(ratio,
			func() { a.pane(sa, sb, split.Vertical) },
			func() { a.pane(sb, sa, !split.Vertical) }).Reset(50).Gap(paneMargin).Key("pane-split").Style(style.Width(style.Fill), style.Height(style.Fill))
		return true
	}
	id, ok := strings.CutPrefix(page, panePrefix)
	if !ok {
		return false
	}
	sw := a.session(id)
	if sw == nil {
		return false
	}
	a.pane(sw, nil, true)
	return true
}

// pane draws one docked session under its single header; partner is the other half of a split,
// topRight whether the window's buttons go at the end of its header.
func (a *App) pane(sw *SessionWindow, partner *SessionWindow, topRight bool) {
	winButtons := topRight && !a.isTopTabs()
	pane := ui.Column().Key("pane-"+sw.spec.ID).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Radius(paneRadius), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	pane.Children(func() {
		sw.sessionChrome(partner, true, winButtons, pane.Size())
		ui.Column().Key("pane-body").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Background(style.Hex(stageBgHex))).Children(func() {
			sw.content(true)
		})
	})
}

// sessionHeader is a session's one 44-DIP header, in a pane or its own window: the phone's avatar
// or the app, its name and what it shows over the connection; in the middle the phone's keys and
// tools; the measured frame rate (details in a popover, `INV-05`); then pop out or dock back,
// split right and down, close; and the window's buttons when they belong here. Narrow headers fold
// the tools and pane buttons into ⋯.
func (a *App) sessionHeader(sw *SessionWindow, partner *SessionWindow, docked, winButtons bool, box ui.Size) {
	k := tok()
	width := box.Width
	narrow := sw.spec.Mode == SessionModeApp || width > 0 && width < paneFoldW
	roomForTools := width == 0 || width >= 760

	var others []*SessionWindow
	for _, o := range a.sessionsSorted() {
		if o != sw && o.Docked() {
			others = append(others, o)
		}
	}

	canRight := docked && partner == nil && (box.Width == 0 || box.Width >= 2*splitMinW)
	canDown := docked && partner == nil && (box.Height == 0 || box.Height >= 2*splitMinH)

	title, sub := a.sessionPhone(sw), sw.kindWord()+" · "+sw.transportWord()
	if sw.spec.Mode == SessionModeCamera {
		sub = cameraWord(sw.spec.CameraFacing) + " · " + sw.transportWord()
	}
	if sw.spec.Mode == SessionModeApp && sw.spec.Title != "" {
		title, sub = sw.spec.Title, a.sessionPhone(sw)+" · "+L.KindApp()
	}

	if partner != nil && sw.spec.Mode != SessionModeApp {
		title, sub = sw.kindWord(), a.sessionPhone(sw)+" · "+sw.transportWord()
	}
	ui.Row().Key("sess-head").Style(style.Height(paneHeaderH), style.NoShrink(true), style.Width(style.Fill), style.Padding(0, 4, 0, 12), style.Gap(6), style.Align(style.Center), style.Background(style.Palette.Background)).Children(func() {
		a.sessionIcon(sw, avatarSmall)
		ui.Column().Key("sess-title").Style(style.Shrink(1), style.MinWidth(96), style.MaxWidth(260), style.Gap(1)).DragWindow().Children(func() {
			ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(sizeBody), style.SingleLine(true))

			ui.Text(sub).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.SingleLine(true))
		})
		ui.Box().Key("sess-drag").Style(style.Grow(1), style.MinWidth(8), style.Height(style.Fill)).DragWindow()

		if !narrow {
			sw.toolbar(k, roomForTools)
			ui.Box().Style(style.Width(1), style.Height(20), style.Background(style.Palette.Border), style.Margin(0, 4))
			sw.telemetryChip(k)
			ui.Box().Key("sess-drag2").Style(style.Grow(1), style.MinWidth(8), style.Height(style.Fill)).DragWindow()
		}

		if narrow {
			sw.mu.Lock()
			attached := sw.scrcpySess != nil
			sw.mu.Unlock()
			if sw.spec.Mode == SessionModeApp && attached {
				iconBtn("tool-back", iconBack, L.ActionBack(), false).OnClick(func() {
					go sw.pressKey("back")
					sw.focusStage()
				})
			}
			iconBtn("sess-more", iconMore, L.PaneMore(), false).PopoverMenuButton(func(m *ui.Menu) {
				sw.toolMenu(m, true)
				m.Separator()

				if docked {
					m.Item(L.PanePopOut()).OnClick(func() {
						sw.PopOut()
					})
					for _, o := range others {
						m.Item(L.PaneSplitWith(a.paneLabel(o))).Disabled(!canRight).OnClick(func() {
							a.splitWith(sw.spec.ID, o.spec.ID, false)
						})
					}

					if partner != nil {
						m.Item(L.PaneUnsplit()).OnClick(func() {
							a.unsplit(sw.spec.ID)
						})
					}
				} else {
					m.Item(L.PaneDock()).OnClick(sw.Dock)
				}
			})
		} else if docked {
			iconBtn("sess-pop", iconPopOut, L.PanePopOut(), false).OnClick(func() {
				sw.PopOut()
			})
			if partner != nil {
				iconBtn("sess-unsplit", iconMaximize, L.PaneUnsplit(), false).OnClick(func() {
					a.unsplit(sw.spec.ID)
				})
			} else {
				splitMenu := func(vertical bool) func(m *ui.Menu) {
					return func(m *ui.Menu) {
						for _, o := range others {
							m.Item(a.paneLabel(o)).OnClick(func() {
								a.splitWith(sw.spec.ID, o.spec.ID, vertical)
							})
						}
						m.Separator()
						m.Item(L.PickerOpenDevice()).OnClick(func() {
							a.openPickerBeside()
						})
					}
				}
				r := iconBtn("sess-split-r", iconSplitRight, L.PaneSplitRight(), false)
				if !canRight {
					r.Disabled(true).Tooltip(L.PaneNoRoom())
				}
				r.PopoverMenuButton(splitMenu(false))
				d := iconBtn("sess-split-d", iconSplitDown, L.PaneSplitDown(), false)
				if !canDown {
					d.Disabled(true).Tooltip(L.PaneNoRoom())
				}
				d.PopoverMenuButton(splitMenu(true))
			}
		} else {
			iconBtn("sess-dock", iconDock, L.PaneDock(), false).OnClick(func() {
				sw.Dock()
			})
		}
		if docked || !winButtons {
			iconBtn("sess-close", winClose, L.CloseSession(), false).OnClick(func() {
				sw.Close()
			})
		}
		if winButtons {
			if docked {
				a.windowButtons()
			} else {
				sw.mu.Lock()
				win := sw.win
				sw.mu.Unlock()
				captionButtons("caption", win, false)
			}
		}
	})
	ui.Box().Key("sess-head-line").Style(style.Height(1), style.Width(style.Fill), style.Background(style.Palette.Border))
}

// paneLabel names a session in menus: its phone and what it shows.
func (a *App) paneLabel(s *SessionWindow) string {
	if s.spec.Mode == SessionModeApp && s.spec.Title != "" {
		return a.sessionPhone(s) + " · " + s.spec.Title
	}
	return a.sessionPhone(s) + " · " + s.kindWord()
}

// transportWord is the session's connection in words.
func (sw *SessionWindow) transportWord() string {
	sw.mu.Lock()
	tr := sw.spec.Transport
	sw.mu.Unlock()
	switch {
	case strings.Contains(tr, "USB"):
		return "USB"
	case strings.Contains(tr, "Emulator"):
		return L.RouteThisComputer()
	case strings.Contains(tr, "127.0.0.1"), strings.Contains(tr, "Companion"):
		return L.RouteCompanion()
	default:
		return "Wi-Fi"
	}
}

// toolbar is the phone's keys and the session tools in its header: Back, Home and Recents, then
// screenshot, send clipboard and full screen, and ⋯ for the rest; without room only ⋯.
func (sw *SessionWindow) toolbar(k tokens, room bool) {
	c := ui.Current()
	sw.mu.Lock()
	s := sw.scrcpySess
	sw.mu.Unlock()

	focus := func() { sw.focusStage() }
	ui.Row().Key("sess-tools").Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {

		if room && s != nil && sw.spec.Mode == SessionModeCamera {
			sw.mu.Lock()
			muted := sw.audioMuted
			sw.mu.Unlock()
			iconBtn("tool-flip", iconCameraSwitch, L.ActionSwitchCamera(), false).OnClick(func() {
				sw.switchCamera()
			})
			sound, soundIcon := L.ActionPlaySound(), iconVolumeOff
			if !muted {
				sound, soundIcon = L.ActionMute(), iconVolumeOn
			}
			iconBtn("tool-sound", soundIcon, sound, false).OnClick(func() {
				sw.toggleSound()
			})
			ui.Box().Style(style.Width(1), style.Height(20), style.Background(style.Palette.Border), style.Margin(0, 4))
			iconBtn("tool-shot", iconScreenshot, L.ActionScreenshot(), false).OnClick(func() {
				sw.Screenshot()
			})
			iconBtn("tool-full", iconFullscreen, L.ActionFullscreen(), false).OnClick(func() {
				sw.toggleFullScreen()
			})
		} else if room && s != nil {
			iconBtn("tool-back", iconBack, L.ActionBack(), false).OnClick(func() {
				go sw.pressKey("back")
				focus()
			})
			if sw.spec.Mode != SessionModeApp {
				iconBtn("tool-home", iconRecord, L.ActionHome(), false).OnClick(func() {
					go sw.pressKey("home")
					focus()
				})
				iconBtn("tool-recents", iconMaximize, L.ActionRecents(), false).OnClick(func() {
					go sw.pressKey("recents")
					focus()
				})
			}
			ui.Box().Style(style.Width(1), style.Height(20), style.Background(style.Palette.Border), style.Margin(0, 4))
			iconBtn("tool-shot", iconScreenshot, L.ActionScreenshot(), false).OnClick(func() {
				sw.Screenshot()
				focus()
			})
			iconBtn("tool-clip", iconClipboard, L.ActionSendClipboard(), false).OnClick(func() {

				sw.SyncClipboardToDevice(c.Clipboard().Text())
				focus()
			})
			iconBtn("tool-full", iconFullscreen, L.ActionFullscreen(), false).OnClick(func() {
				sw.toggleFullScreen()
				focus()
			})
		} else if !room && s != nil && sw.spec.Mode == SessionModeApp {
			iconBtn("tool-back", iconBack, L.ActionBack(), false).OnClick(func() {
				go sw.pressKey("back")
				focus()
			})
		}
		iconBtn("tool-more", iconMore, L.PaneMore(), false).PopoverMenuButton(func(m *ui.Menu) {
			sw.toolMenu(m, !room)
		})
	})
}

// toolMenu adds the session tools to m; all adds the ones the header shows when it has room too.
func (sw *SessionWindow) toolMenu(m *ui.Menu, all bool) {
	c := ui.Current()
	sw.mu.Lock()
	s := sw.scrcpySess
	recording, muted, screenOff, touch := sw.recording, sw.audioMuted, sw.screenOff, sw.touchMode
	sw.mu.Unlock()
	if s == nil {
		return
	}
	isApp := sw.spec.Mode == SessionModeApp
	if win := sw.hostWindow(); win != nil && !sw.Docked() {
		m.Item(L.PinWindow()).Checked(win.IsAlwaysOnTop()).OnClick(func() { win.SetAlwaysOnTop(!win.IsAlwaysOnTop()) })
	}
	if all {
		sw.mu.Lock()
		w, h, fps, ms, hw, codec, backend, target := sw.negotiatedW, sw.negotiatedH, sw.measuredFPS, sw.avgDecodeUs, sw.hwAccelerated, sw.codecLabel, sw.spec.BackendLabel, sw.spec.TargetSpec
		if time.Since(sw.lastTelemetry) > time.Second {
			fps = 0
		}
		sw.mu.Unlock()
		m.Submenu(L.TelemetryDetails(), func(sub *ui.Menu) {
			decode := L.DecodeSoftware()
			if hw {
				decode = L.DecodeHardware()
			}
			sub.Item(fmt.Sprintf("%s  %d×%d · %.1f fps", L.TelemetryMeasured(), w, h, fps)).Disabled(true)
			sub.Item(fmt.Sprintf("%s · %s · %.1f ms", codec, decode, float64(ms)/1000)).Disabled(true)
			sub.Item(L.TelemetryTarget(target)).Disabled(true)
			sub.Item(backend + " · " + sw.transportWord()).Disabled(true)
		})
	}
	if sw.spec.Mode == SessionModeCamera {
		sw.cameraMenu(m, all, muted, recording)
		return
	}
	if all {
		m.Item(L.ActionBack()).OnClick(func() {
			go sw.pressKey("back")
		})
		if !isApp {
			m.Item(L.ActionHome()).OnClick(func() {
				go sw.pressKey("home")
			})
			m.Item(L.ActionRecents()).OnClick(func() {
				go sw.pressKey("recents")
			})
		}
		m.Item(L.ActionScreenshot()).OnClick(func() {
			sw.Screenshot()
		})
		m.Item(L.ActionSendClipboard()).OnClick(func() {

			sw.SyncClipboardToDevice(c.Clipboard().Text())
		})
		m.Item(L.ActionFullscreen()).OnClick(func() {
			sw.toggleFullScreen()
		})
		m.Separator()
	}
	recLabel := L.ActionRecordStart()
	if recording {
		recLabel = L.ActionRecordStop()
	}
	m.Item(recLabel).OnClick(func() {
		sw.ToggleRecording()
	})
	m.Item(L.ActionPlaySound()).Checked(!muted).OnClick(func() {
		sw.toggleSound()
	})
	if sw.spec.ScreenOffCap && !isApp {

		m.Item(L.ActionPhoneScreenOff()).Checked(screenOff).OnClick(func() {
			next := !screenOff
			sw.mu.Lock()
			sw.screenOff = next
			sw.mu.Unlock()
			go func() { _ = s.SetDisplayPower(!next) }()
		})
	}

	if !sw.spec.IsDeX {
		m.Item(L.ActionRotate()).OnClick(func() {
			if isApp {
				sw.rotateAppWindow()
				return
			}
			go func() { _ = s.RotateDevice() }()
		})
	}

	m.Item(L.InputModeTouch()).Checked(touch).OnClick(func() {
		sw.mu.Lock()
		sw.touchMode = !sw.touchMode
		sw.mu.Unlock()
	})
}

// cameraMenu is the tool menu of a camera session: no phone keys, clipboard or rotation, which a
// camera stream has none of. all adds the ones the header shows when it has room too.
func (sw *SessionWindow) cameraMenu(m *ui.Menu, all, muted, recording bool) {
	if all {
		m.Item(L.ActionSwitchCamera()).OnClick(func() {
			sw.switchCamera()
		})
		m.Item(L.ActionScreenshot()).OnClick(func() {
			sw.Screenshot()
		})
		m.Item(L.ActionFullscreen()).OnClick(func() {
			sw.toggleFullScreen()
		})
		m.Separator()
	}
	recLabel := L.ActionRecordStart()
	if recording {
		recLabel = L.ActionRecordStop()
	}
	m.Item(recLabel).OnClick(func() {
		sw.ToggleRecording()
	})
	m.Item(L.ActionPlaySound()).Checked(!muted).OnClick(func() {
		sw.toggleSound()
	})
}

// toggleSound mutes or unmutes the session's sound on this computer.
func (sw *SessionWindow) toggleSound() {
	sw.mu.Lock()
	sw.audioMuted = !sw.audioMuted
	sw.mu.Unlock()
	sw.redraw()
}

// switchCamera shows the phone's other camera in this same pane or window: the last picture
// stays, dimmed under "Switching to the front camera…", while the stream restarts (scrcpy picks
// the camera when it starts). Sound, recording state and placement are kept.
func (sw *SessionWindow) switchCamera() {
	sw.mu.Lock()
	if sw.switching || sw.closing || sw.scrcpySess == nil {
		sw.mu.Unlock()
		return
	}
	sw.switching = true
	old := sw.scrcpySess
	next := "front"
	if sw.spec.CameraFacing == "front" {
		next = "back"
	}
	sw.statusNote = L.CameraSwitching(cameraWord(next))
	sw.mu.Unlock()
	sw.redraw()
	go func() {
		old.Close() // lets go of the camera before the other one opens
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		s, err := sw.app.startCameraStream(ctx, sw, next)
		sw.mu.Lock()
		sw.switching = false
		switch {
		case sw.closing:
			if s != nil {
				go s.Close()
			}
		case err != nil:
			sw.statusNote = sw.app.failed(L.FailCamera(), err)
		default:
			sw.scrcpySess = s
			sw.spec.CameraFacing = next
			sw.spec.Title = sw.app.sessionPhone(sw) + " · " + cameraWord(next)
			sw.statusNote = ""
		}
		sw.mu.Unlock()
		if err == nil && s != nil {
			go sw.watchScrcpyEnd(s)
		}
		sw.redraw()
	}()
}

// switchingNow reports whether Switch camera is restarting sw's stream.
func (sw *SessionWindow) switchingNow() bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return sw.switching
}

// cameraWord names a phone camera: "Front Camera" or "Rear Camera".
func cameraWord(facing string) string {
	if facing == "front" {
		return L.AVCameraFront()
	}
	return L.AVCameraBack()
}

// toggleFullScreen shows the session alone on the whole screen: its own window full screen, or,
// docked, the main window full screen.
func (sw *SessionWindow) toggleFullScreen() {
	win := sw.hostWindow()
	if win != nil {
		win.SetFullScreen(!win.IsFullScreen())
	}
}

// telemetryChip is the measured frame rate with a status dot; it opens the details popover: the
// measured rate large with the target muted beside it, the size the phone actually sends, the
// decoder and its time per frame, the connection and the backend (`INV-05`, `INV-06`).
func (sw *SessionWindow) telemetryChip(k tokens) {
	c := ui.Current()
	clock := ui.NewSignal(0)
	var cancel func()
	var tick func()
	tick = func() { clock.Set(clock.Peek() + 1); cancel = c.After(time.Second, tick) }
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	measured := func() float64 {
		clock.Get()
		sw.mu.Lock()
		defer sw.mu.Unlock()
		if time.Since(sw.lastTelemetry) > time.Second {
			return 0
		}
		return sw.measuredFPS
	}
	dot := func() style.Color {
		fps := measured()
		if fps == 0 {
			return k.text3
		}
		if fps < 20 {
			return k.warn
		}
		return k.good
	}

	chip := ui.ButtonBase().Key("telem-chip").Style(style.Height(26), style.Padding(0, 9), style.Radius(pillRadius), style.Background(k.sunk)).Label(L.TelemetryDetails()).Tooltip(L.TelemetryDetails())
	chip.Children(func() {
		ui.Row().Style(style.Height(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {

			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot))

			ui.Text(func() string { return fmt.Sprintf("%.1f fps", measured()) }).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.FontFeatures("tnum"), style.SingleLine(true))
		})
	})

	open := ui.NewSignal(false)
	chip.OnClick(func() { open.Set(!open.Peek()) })
	ui.PopoverBase(chip, open, func(panel ui.Element) {
		sw.mu.Lock()
		w, h := sw.negotiatedW, sw.negotiatedH
		hw, codec, decUs := sw.hwAccelerated, sw.codecLabel, sw.avgDecodeUs
		target, backend := sw.spec.TargetSpec, sw.spec.BackendLabel
		sw.mu.Unlock()

		panel.Style(style.Width(telemetryPopW), style.Padding(14), style.Gap(10), style.Radius(radiusLG), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Color: paneShadow}))
		ui.Row().Style(style.Gap(8), style.Align(style.End)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%.1f", measured()) }).Style(style.FontWeight(style.Bold), style.FontSize(28), style.FontFeatures("tnum"))
			ui.Text(L.TelemetryMeasured()).Style(style.FontSize(sizeBody))

			if target != "" {

				ui.Text(L.TelemetryTarget(target)).Style(style.FontSize(sizeSmall), style.TextColor(k.text3))
			}
		})
		kv := func(key, label, value string) {
			ui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(14)).Children(func() {

				ui.Text(label).Style(style.FontSize(sizeSmall), style.TextColor(k.text3), style.Width(56), style.NoShrink(true))
				ui.Text(value).Style(style.FontSize(sizeSmall), style.Grow(1), style.MinWidth(0), style.FontFeatures("tnum"))
			})
		}
		size := "—"
		if w > 0 && h > 0 {
			size = L.TelemetrySize(fmt.Sprintf("%d×%d", w, h))
		}
		dec := L.DecodeSoftware()
		if hw {
			dec = L.DecodeHardware()
		}
		if codec == "" {
			codec = "H.264"
		}
		kv("telem-size", L.TelemetryPicture(), size)
		kv("telem-dec", L.TelemetryDecode(), fmt.Sprintf("%s · %s · %.1f ms", codec, dec, float64(decUs)/1000))
		kv("telem-conn", L.TelemetryConnection(), sw.transportWord())
		kv("telem-mode", L.TelemetryMode(), backend)
	})

}

// captionButtons uses the window's normal close event for both docked and independent views.
func captionButtons(key string, win *mygo.Window, scrim bool) {
	chrome.WindowButtons(key, win, scrim, chrome.Caption[string]{Minimize: L.WinMinimize(), Maximize: L.WinMaximize(), Restore: L.WinRestore(), Close: L.WindowClose()}, chrome.Caption[*ui.SVG]{Minimize: winMinimize, Maximize: winMaximize, Restore: winRestore, Close: captionClose})
}

// pressKey presses Back, Home or Recents ("back", "home", "recents") on the session's phone:
// through scrcpy's control socket, or Bounded Back AppGuard for Independent App Windows.
func (sw *SessionWindow) pressKey(action string) {
	sw.mu.Lock()
	s, guard, remote := sw.scrcpySess, sw.appGuard, sw.spec.Serial == "" && sw.spec.Transport == "Companion"
	sw.mu.Unlock()
	if sw.spec.Mode == SessionModeApp {
		if action != "back" {
			return
		}
		if guard != nil {
			acted, err := guard.Back(1500 * time.Millisecond)
			if err == nil {
				if !acted {
					sw.flashNote(L.AppAtMainScreen())
				}
				return
			}
		}
		if s != nil && remote {
			_ = s.TapKeycode(scrcpy.KeycodeBack)
		}
		return
	}
	if s == nil {
		return
	}
	code := map[string]uint32{"back": scrcpy.KeycodeBack, "home": scrcpy.KeycodeHome, "recents": scrcpy.KeycodeAppSwitch}[action]
	_ = s.TapKeycode(code)
}
