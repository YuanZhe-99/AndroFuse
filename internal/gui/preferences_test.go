package gui

import (
	"runtime"
	"slices"
	"testing"

	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TestMainWindowStartup checks that the native surface stays hidden until its
// owner and listeners can be installed, including the first launch from the tray.
func TestMainWindowStartup(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows caption controls")
	}
	options := testApp(t).mainWindowOptions()
	if !options.Hidden || !options.HideWindowButtons || options.Content == nil {
		t.Fatal("the first frame can precede assignment of the native window")
	}
	if paneRadius != chrome.PaneCorner("windows", false) {
		t.Fatal("desktop panes do not follow the window corners")
	}
}

// TestSettingsCaptionOwnership checks hit regions at launch and after modal dismissal.
func TestSettingsCaptionOwnership(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows caption controls")
	}
	i18n.SetLocaleFunc(func() string { return "en" })
	for _, layout := range []string{"sidebar", "rail", "top"} {
		t.Run(layout, func(t *testing.T) {
			a := testApp(t)
			a.prefs.SidebarRail = layout == "rail"
			if layout == "top" {
				a.prefs.NavLayout = "top"
			}
			tt := ui.NewTester(a.view, 1200, 760)
			defer tt.Close()
			frame := func() { tt.Frame(); tt.Frame() }
			frame()
			rects := map[string]ui.Rect{}
			for _, label := range []string{L.WinMinimize(), L.WinMaximize(), L.WindowClose()} {
				r, ok := tt.Find(label)
				if !ok || r.Y < 0 || r.Y+r.H > 48 || r.X+r.W > 1200 {
					t.Fatalf("caption %s at %+v", label, r)
				}
				rects[label] = r
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if tt.MaximizeButton() != rects[L.WinMaximize()] {
				t.Fatal("missing initial native maximize target")
			}
			tt.Key(ui.Cmd, ui.KeyComma)
			frame()
			accessible := map[string]int{}
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleButton {
					accessible[node.Name]++
				}
			}
			for label, want := range rects {
				if accessible[label] != 1 {
					t.Fatalf("%d accessible buttons for %s", accessible[label], label)
				}
				if got, ok := tt.Find(label); !ok || got != want {
					t.Fatalf("caption %s moved from %+v to %+v", label, want, got)
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				frame()
				if !a.settingsOpen {
					t.Fatal("caption dismissed settings")
				}
			}
			if err := tt.Focus(L.SetSearch()); err != nil {
				t.Fatal(err)
			}
			tt.Type("zzqun")
			frame()
			a.refreshViews()
			frame()
			tt.Type("matched")
			frame()
			tt.Drag(ui.Point{X: 600, Y: 20}, ui.Point{X: 634, Y: 29})
			tt.ClickAt(ui.Point{X: 26, Y: 360})
			frame()
			if !a.settingsOpen || a.settingsQuery != "zzqunmatched" || !tt.HasText(L.SetNoMatches()) {
				t.Fatal("search lost text, focus, or modal ownership")
			}
			if err := tt.Click(L.CloseSettings()); err != nil {
				t.Fatal(err)
			}
			frame()
			if a.settingsOpen {
				t.Fatal("dedicated close did not dismiss settings")
			}
			if tt.MaximizeButton() != rects[L.WinMaximize()] {
				t.Fatal("native maximize target was lost after closing settings")
			}
			for label, want := range rects {
				if got, ok := tt.Find(label); !ok || got != want || tt.DragRegionAt(got.Center()) {
					t.Fatalf("bad restored target for %s: %v", label, got)
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// TestCompactSettingsDirectory exercises compact search, the old theme alias and a deep link.
func TestCompactSettingsDirectory(t *testing.T) {
	for _, language := range preferenceLanguages() {
		i18n.SetLocaleFunc(func() string { return language })
		a := testApp(t)
		a.settingsOpen = true
		tt := ui.NewTester(a.view, float32(mainMinW), float32(mainMinH))
		frame := func() { tt.Frame(); tt.Frame() }
		frame()
		if err := tt.Click(L.NavSettings()); err != nil {
			t.Fatal(err)
		}
		frame()
		if err := tt.Focus(L.SetSearch()); err != nil {
			t.Fatal(err)
		}
		tt.Type("logs diagnostics")
		frame()
		if err := tt.Click(L.SetSaveLogs() + " · " + L.SettingsDiagnostics()); err != nil {
			t.Fatal(err)
		}
		frame()
		if a.settingsPage != setDiagnostics || !tt.HasText(L.CheckProcessor()) || a.settingsQuery != "" {
			t.Fatalf("%s did not navigate to diagnostics", language)
		}
		if got := matchingSettings("深色"); len(got) == 0 || got[0].key != "gen-theme" {
			t.Fatal("theme alias unavailable")
		}
		if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
			t.Fatal(tt.Untracked(), tt.StaticEffects())
		}
		tt.Close()
	}
}

// TestInputReleaseReturnsToDesktop makes sure the keyboard actually leaves the video stage.
func TestInputReleaseReturnsToDesktop(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	a := testApp(t)
	sw := newSessionWindow(a, SessionSpec{ID: "fixture-stage", Mode: SessionModeMirror, DeviceKey: a.compHash})
	tt := ui.NewTester(sw.view, 900, 640)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	tt.ClickAt(ui.Point{X: 410, Y: 300})
	tt.Frame()
	if !tt.Focused(sw.kindWord()) {
		t.Fatal("video did not receive focus")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEscape)
	tt.Frame()
	if tt.Focused(sw.kindWord()) {
		t.Fatal("Ctrl+Alt+Esc left keyboard focus on the phone")
	}
}

// TestTrayContentAndOfflineDrop verifies that dropping a file cannot silently target another phone.
func TestTrayContentAndOfflineDrop(t *testing.T) {
	a := testApp(t)
	tr := &Tray{app: a}
	if h := tr.contentHeight(); h >= panelHeight || h <= 0 {
		t.Fatalf("idle tray height = %d", h)
	}
	const offline = "fixture-offline"
	a.remembered = append(a.remembered, RememberedDevice{HardwareHash: offline, Name: "Offline", Companion: &CompanionBinding{}})
	a.prefs.SelectedPhone = offline
	a.stageFiles([]string{"fixture.txt"})
	if a.prefs.SelectedPhone != offline || len(a.sharing[offline].Paths) != 1 || len(a.sharing[a.compHash].Paths) > 0 {
		t.Fatal("drop target changed")
	}
}

// TestLanguageTagsSurviveReordering guards empty, legacy and newly supported preferences.
func TestLanguageTagsSurviveReordering(t *testing.T) {
	if !slices.Equal(preferenceLanguages(), []string{"en", "zh-Hans", "zh-Hant", "ja"}) {
		t.Fatal("incorrect chooser order")
	}
	for _, tag := range append([]string{""}, preferenceLanguages()...) {
		a := testApp(t)
		a.prefs.Language = tag
		a.savePrefs()
		if got := New("test", a.stateDir).LanguagePref(); got != tag {
			t.Fatalf("%q became %q", tag, got)
		}
	}
}

// TestSearchSelectsHighlightedRow uses a command with no device or network effects.
func TestSearchSelectsHighlightedRow(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	a := testApp(t)
	a.searchOpen = true
	tt := ui.NewTester(a.view, 1200, 760)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	tt.Type("adb")
	tt.Frame()
	tt.Frame()
	if !tt.HasText(L.SecureWiFi()) || !tt.HasText(L.CheckTools()) {
		t.Fatal("missing ADB destinations")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if a.searchOpen || !a.settingsOpen || a.settingsPage != setDiagnostics {
		t.Fatal("highlighted setting did not open")
	}
}
