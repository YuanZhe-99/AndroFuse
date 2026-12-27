package androidhost

import (
	"testing"
	"time"

	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TestCompanionDestinations presses the actual dock controls across layout changes.
// Exactly one tab is selected and both panes belong to it, even during quick switches.
func TestCompanionDestinations(t *testing.T) {
	for _, tag := range L.Languages() {
		i18n.SetLocaleFunc(func() string { return tag })
		for _, dark := range []bool{false, true} {
			h := New(t.TempDir(), nil)
			tt := ui.NewTester(func() { RenderCompanionView(h) }, 360, 780)
			tt.SetDark(dark)
			tt.SetInsets(24, 0, 24, 0)
			tt.Frame()
			tt.Frame()
			labels := []string{L.PhoneTabHome(), L.PhoneTabPermissions(), L.PhoneTabSecurity()}
			sections := [][2]string{
				{L.PhoneComputersTitle(), L.PhoneConnections()},
				{L.PhonePermsEveryday(), L.PhonePermsScreen()},
				{L.PhoneAboutTitle(), L.CompanionFingerprintLabel()},
			}
			bar, ok := tt.AccessByRole(ui.RoleTabList, "")
			if !ok {
				t.Fatal("missing bottom navigation")
			}
			for _, width := range []float32{360, 840, 320} {
				tt.Resize(width, 780)
				tt.Frame()
				for _, dest := range []int{tabPermissions, tabSecurity, tabSecurity, tabPermissions, tabHome, tabSecurity, tabHome} {
					item, ok := tt.AccessByRole(ui.RoleTab, labels[dest])
					if !ok || item.Offscreen || item.Bounds.Y+item.Bounds.H > 780-24 || item.Bounds.W < phoneTouch {
						t.Fatalf("%s width %v invalid hit target for %q: %+v", tag, width, labels[dest], item.Bounds)
					}
					tt.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
					tt.Frame()
					tt.Advance(40 * time.Millisecond)
					tt.Frame()
					bars, tabs := 0, 0
					for _, a := range tt.AccessAll() {
						switch a.Role {
						case ui.RoleTabList:
							bars++
							if a.ID != bar.ID {
								t.Fatal("switch remounted the bottom bar")
							}
						case ui.RoleTab:
							tabs++
							if (a.Checked || a.Selected) != (a.Name == labels[dest]) {
								t.Fatalf("%s width %v wanted %q, got %q checked=%t selected=%t", tag, width, labels[dest], a.Name, a.Checked, a.Selected)
							}
						case ui.RoleButton, ui.RoleSwitch:
							if !a.Offscreen && a.Bounds.Y+a.Bounds.H > bar.Bounds.Y {
								t.Fatalf("%s width %v control %q overlaps the dock", tag, width, a.Name)
							}
						}
					}
					if bars != 1 || tabs != len(labels) {
						t.Fatalf("got %d bars and %d destinations", bars, tabs)
					}
					for i, pair := range sections {
						for _, text := range pair {
							if tt.HasExactText(text) != (i == dest) {
								t.Fatalf("%s width %v incorrect content for %s: %s", tag, width, labels[dest], text)
							}
						}
					}
				}
			}
			if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
				t.Fatal(tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}
}

// TestCompanionTabScroll keeps the page position through a tab round trip and a fold.
func TestCompanionTabScroll(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	h := New(t.TempDir(), nil)
	tt := ui.NewTester(func() { RenderCompanionView(h) }, 360, 620)
	defer tt.Close()
	frame := func() { tt.Frame(); tt.Frame() }
	frame()
	position := func(text string) float32 {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatal("missing section", text)
		}
		return r.Y
	}
	before := position(L.PhoneComputersTitle())
	tt.Scroll(ui.Point{X: 180, Y: 300}, 0, 90)
	frame()
	scrolled := position(L.PhoneComputersTitle())
	if scrolled >= before {
		t.Fatal("home did not scroll")
	}
	if err := tt.Click(L.PhoneTabPermissions()); err != nil {
		t.Fatal(err)
	}
	frame()
	if position(L.PhonePermsSummary()) < 0 {
		t.Fatal("permissions inherited the home scroll position")
	}
	tt.Resize(840, 780)
	frame()
	left, _ := tt.Find(L.PhonePermsEveryday())
	right, _ := tt.Find(L.PhonePermsScreen())
	if left.X >= 420 || right.X < 420 || left.Y != right.Y {
		t.Fatal("unfolded permissions did not split the two groups", left, right)
	}
	tt.Resize(360, 620)
	frame()
	if err := tt.Click(L.PhoneTabHome()); err != nil {
		t.Fatal(err)
	}
	frame()
	if got := position(L.PhoneComputersTitle()); got != scrolled {
		t.Fatalf("home scroll changed from %v to %v", scrolled, got)
	}
}

// TestCompanionLanguageAndInsets verifies the language selector and keyboard threshold on both layouts.
func TestCompanionLanguageAndInsets(t *testing.T) {
	for _, tag := range L.Languages() {
		i18n.SetLocaleFunc(func() string { return tag })
		h := New(t.TempDir(), nil)
		h.tab = tabSecurity
		chosen := tag
		h.SetLanguageHooks(func() string { return chosen }, func(v string) { chosen = v })
		tt := ui.NewTester(func() { RenderCompanionView(h) }, 360, 760)
		frame := func() { tt.Frame(); tt.Frame() }
		frame()
		for _, width := range []float32{360, 840} {
			tt.Resize(width, 900)
			frame()
			if _, ok := tt.Find(L.SettingsLanguage()); !ok || h.language() != tag {
				t.Fatalf("language lost for %s at %v", tag, width)
			}
			for _, bottom := range []float32{119, 120, 121, 0} {
				tt.SetInsets(0, 0, bottom, 0)
				frame()
				if _, ok := tt.Find(L.PhoneTabSecurity()); ok != (bottom < 120) {
					t.Fatalf("%s bottom inset %v unexpectedly shows tabs=%v", tag, bottom, ok)
				}
			}
			if !tt.HasText(L.CompanionFingerprintLabel()) || tt.HasText(L.PermFileTransfer()) {
				t.Fatalf("unexpected security contents at %v", width)
			}
		}
		if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
			t.Fatal(tt.Untracked(), tt.StaticEffects())
		}
		tt.Close()
	}
}
