// androfuse is the unified MyGo native UI client for Windows desktop (x64/ARM64)
// and Android Companion (M3).
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"github.com/YuanZhe-99/AndroFuse/internal/gui"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
)

func main() {
	profile := os.Getenv("ANDROFUSE_PROFILE")
	name := "AndroFuse"
	if profile != "" {
		name += "-" + profile
	}
	mygo.App.SetName(name)
	mygo.App.SetVersion(version.Version)
	if runtime.GOOS != "android" && !mygo.App.RequestSingleInstanceLock() {
		return
	}

	stateDir, err := gui.DefaultStateDir(profile)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stateDir, "logs"), 0o755); err != nil {
		log.Fatal(err)
	}

	app := gui.New(profile, stateDir)
	gui.ApplyTheme(app.ThemePref())
	if tag := app.LanguagePref(); tag != mygo.App.ChosenLocale() {
		mygo.App.SetLocale(tag)
	}

	mygo.App.OnSecondInstance(func(args []string, _ string) { app.Focus(); app.OpenShortcut(args) })
	mygo.App.OnOpenURL(app.HandleURL)
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if runtime.GOOS != "android" && !hasVisibleWindows {
			app.Focus()
		}
	})

	mygo.App.WhenReady(func() {
		if runtime.GOOS == "android" {
			mygo.App.OnLocaleChanged(func(string) { app.RefreshChrome() })
			app.StartCompanion()
			return
		}
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Role: mygo.RoleEditMenu},
			{Role: mygo.RoleWindowMenu},
		}))
		tray := app.NewTray()
		app.SetTray(tray)
		if tray == nil || !app.StartInTray() {
			app.Focus()
		} else {
			app.PrepareHiddenWindow()
		}
		mygo.App.OnWindowAllClosed(func() {})
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
			app.CloseAllSessions()
		})
		mygo.App.OnLocaleChanged(func(string) {
			app.RefreshChrome()
		})
		if runtime.GOOS == "windows" {
			app.OpenShortcut(os.Args[1:])
		}
		app.Start()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
