package androidhost

import (
	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"testing"
)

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
