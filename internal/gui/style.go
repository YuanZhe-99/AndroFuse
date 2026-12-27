package gui

import (
	"runtime"

	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/YuanZhe-99/MyGo-UI/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// paneRadius follows the platform's window edge. Floating cards have their own radii.
var paneRadius = chrome.PaneCorner(runtime.GOOS, false)

// Layout and typography tokens (no scattered magic numbers in views).
const (
	sizeSmall   float32 = 12
	sizeBody    float32 = 14
	sizeHeading float32 = 16
	sizeTitle   float32 = 20

	sidebarW         float32 = 248
	railW            float32 = 56  // icon rail the sidebar folds into below railBreak
	railBreak        float32 = 960 // window width below which the sidebar is an icon rail
	topBarH          float32 = 40  // height of TopTabs frameless bar
	topBarCompactW   float32 = 1080
	topBarTinyW      float32 = 740
	topPhoneCompactW float32 = 112
	focusFrameWidth  float32 = 2
	topTabMaxW       float32 = 188
	subRailW         float32 = 2
	mainDefW         int     = 1180
	mainDefH         int     = 760
	mainMinW         int     = 520
	mainMinH         int     = 560
	paneFoldW        float32 = 560 // narrower panes fold their header tools into ⋯
	splitMinW        float32 = 360 // each half of a split stays at least 360×280
	splitMinH        float32 = 280
	tileSize         float32 = 32 // icon container of a list row
	navBadgeMax              = 99 // badge counters cap at "99+"
	paneMargin       float32 = 8
	paneHeaderH      float32 = 44
	cardRadius       float32 = 12
	cardPad          float32 = 16
	gap              float32 = 12
	navIconSize      float32 = 16
	fieldBasis       float32 = 180
	captionInset     float32 = 4
	captionWidth     float32 = 3*winButtonW + 2*4 + 13
	winButtonW       float32 = 40
	winButtonH       float32 = 30
	mobileBreak      float32 = 640

	hudHeight         float32 = 42
	stageBgHex        string  = "#0B0F12"
	hudBgDark         string  = "#161E24"
	pillRadius        float32 = 999
	badgePadV         float32 = 3
	badgePadH         float32 = 8
	sessionDefW       int     = 1180
	sessionDefH       int     = 720
	mirrorDefW        int     = 460
	mirrorDefH        int     = 840
	appWinDefW        int     = 960
	appWinDefH        int     = 680
	appWinPortraitW   int     = 420
	appWinPortraitH   int     = 780
	appWinInitW       int     = 640
	appWinInitH       int     = 1120
	appWinInitDPI     int     = 220
	appWinPixelScale  float32 = 1.5
	appTileW          float32 = 96
	appTileIconSz     float32 = 44
	appCellHeight     float32 = 92
	appListHeight     float32 = 56
	panelWidth                = 376
	panelHeight               = 532
	panelBaseH                = 166
	panelModesH               = 76
	panelShelfHeaderH         = 34
	panelTransferH            = 60
	panelRowH                 = 44
	panelShelfRowH    float32 = 76
	panelInset                = 10
	quickHeight       float32 = 64
	appTilePadV       float32 = 10
	appTilePadH       float32 = 6
	appTileRadius     float32 = 10
	appTitleBarH      float32 = 38
	appTitleIconSz    float32 = 18
	appMinResizePx    int     = 320
	sessionMinW       int     = 360
	sessionMinH       int     = 320
	resizeSnapPx      int     = 16
	resizeMinDiff     float32 = 24
)

// V2.1 design tokens (design/README.md § Token hand-off, topinspo vocabulary audit).
const (
	// Radius scale; nested radii are outer − padding (concentric radius).
	radiusXS float32 = 4  // keycaps, skeleton bars
	radiusSM float32 = 6  // icon buttons, menu rows
	radiusMD float32 = 8  // buttons, inputs, nav rows
	radiusLG float32 = 12 // panes, cards, lists, menus
	radiusXL float32 = 14 // dialogs, standalone windows

	// Motion (milliseconds); curve is ease-out cubic-bezier(0.32, 0.72, 0, 1).
	motionPressMs = 120
	motionFastMs  = 160
	motionPanelMs = 240
	motionMenuMs  = 280

	pressScale     float32 = 0.97 // press state
	touchTargetMin float32 = 40   // minimum hit area for icon buttons
)

var (
	paneShadow     = s.RGBA(16, 24, 40, 0.08)
	closeHover     = s.RGB(196, 43, 28)
	closeHoverText = s.RGB(255, 255, 255)
)

// tokens holds semantic colors for the active theme (design/common.css, V3). brand is the system
// accent (Kyokai: one accent per area); text2/text3 are the secondary and tertiary text tiers
// (≥ 7:1 and ≥ 4.5:1 on the pane); status colors as words are a shade deeper than as dots.
type tokens struct {
	setting         *ui.Signal[string] // current settings search hit, owned by the panel
	brand, onBrand  s.Color
	brandSoft       s.Color // accent tint surface
	brandSoftText   s.Color // accent as words
	good, warn, bad s.Color // dots, edges, tints
	goodText        s.Color // status colors as words
	warnText        s.Color
	badText         s.Color
	onBad           s.Color
	muted, hairline s.Color
	text2, text3    s.Color
	disabledBg      s.Color
	disabledText    s.Color
	surface, canvas s.Color
	sunk            s.Color // fields, row hover, sub-rows
}

// tok resolves concrete colors for the current mount. Its revision follows theme changes.
func tok() tokens {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	palette := theme.Desktop(runtime.GOOS, t.Dark, theme.AccentSpec{Light: s.Hex("#087762"), Dark: s.Hex("#64DFC2")})
	acc := palette.Accent
	if t.Dark {
		return tokens{
			brand:         acc,
			onBrand:       palette.OnAccent,
			brandSoft:     acc.Alpha(0.16),
			brandSoftText: acc.Mix(s.Hex("#ffffff"), 0.35),
			text2:         s.Hex("#C9CDD4"),
			text3:         s.Hex("#A0A6B0"),
			disabledBg:    s.Hex("#2F3238"),
			disabledText:  s.Hex("#7A808A"),
			good:          s.Hex("#4CBB4C"),
			warn:          s.Hex("#F0B429"),
			bad:           s.Hex("#F2554A"),
			goodText:      s.Hex("#7FD67F"),
			warnText:      s.Hex("#FFC95C"),
			badText:       s.Hex("#FF9A90"),
			onBad:         s.Hex("#ffffff"),
			muted:         s.Palette.TextMuted,
			hairline:      s.Palette.Border,
			surface:       s.Palette.Surface,
			canvas:        s.Hex("#131E26"),
			sunk:          s.Hex("#28373F"),
		}
	}
	return tokens{
		brand:         acc,
		onBrand:       palette.OnAccent,
		brandSoft:     acc.Alpha(0.12),
		brandSoftText: acc.Mix(s.Hex("#000000"), 0.3),
		text2:         s.Hex("#4A505C"),
		text3:         s.Hex("#646B78"),
		disabledBg:    s.Hex("#EEF1F4"),
		disabledText:  s.Hex("#8A919C"),
		good:          s.Hex("#2AA52A"),
		warn:          s.Hex("#E8A200"),
		bad:           s.Hex("#D93A2F"),
		goodText:      s.Hex("#0F7B0F"),
		warnText:      s.Hex("#8A5100"),
		badText:       s.Hex("#B3261E"),
		onBad:         s.Hex("#ffffff"),
		muted:         s.Palette.TextMuted,
		hairline:      s.Palette.Border,
		surface:       s.Palette.Surface,
		canvas:        s.Hex("#EDF3F5"),
		sunk:          s.Hex("#F5F6F8"),
	}
}

func card() ui.Element {
	return ui.Column().
		Style(s.Background(s.Palette.Surface), s.Radius(cardRadius), s.Padding(cardPad), s.Gap(gap), s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.
			Border))
}

// V3 shell tokens (design/README.md: Kyokai's structure).
const (
	homeMaxW       float32 = 1120 // Home's content never grows wider
	homeHeroStackW float32 = 720  // Home hero stacks vertically below this inner width
	homeHeroMinW   float32 = 220  // minimum left-column width when hero is horizontal
	pageMaxW       float32 = 720  // a Settings page's content
	devCardMinW    float32 = 300  // a phone card on Home
	homeGap        float32 = 16   // between Home's cards, the top two and the phone grid alike
	avatarSize     float32 = 36
	avatarSmall    float32 = 22
	avatarLarge    float32 = 44
	paletteW       float32 = 620
	paletteTop     float32 = 72
	pickerW        float32 = 420
	subRowIndent   float32 = 58
	iconButton     float32 = 28
	telemetryPopW  float32 = 340
	noticeEdge     float32 = 3
)

// modeShade gives each launch target an independent light and dark surface.
var modeShade = map[string]s.Color{
	"mirror":  s.LightDark(s.Hex("#E1F6EE"), s.Hex("#173D39")),
	"dex":     s.LightDark(s.Hex("#E8F1FF"), s.Hex("#1E3550")),
	"virtual": s.LightDark(s.Hex("#F0ECFF"), s.Hex("#393052")),
	"camera":  s.LightDark(s.Hex("#FFF2DE"), s.Hex("#483726")),
}

// dialogSize constrains sheets to the host window, including narrow desktop layouts.
func dialogSize(width float32) s.Attr {
	size := ui.Current().Size()
	return s.Of(s.Width(func() float32 { return min(width, size.Get().Width-2*gap) }), s.MaxHeight(func() float32 { return min(680, size.Get().Height-2*gap) }))
}

// desktopThemes applies the same neutral surfaces and brand accent to native controls and host views.
func desktopThemes(c *ui.Context) {
	colors := func(dark bool) *ui.Theme {
		return theme.Desktop(runtime.GOOS, dark, theme.AccentSpec{Light: s.Hex("#087762"), Dark: s.Hex("#64DFC2")}).Theme(dark)
	}
	c.SetThemes(colors(false), colors(true))
}
