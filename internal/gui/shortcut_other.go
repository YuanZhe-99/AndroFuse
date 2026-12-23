//go:build !windows

package gui

import (
	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// createShortcut reports the missing Windows shell if invoked on another platform.
func (a *App) createShortcut(launcherPhone, adb.AppEntry) { a.toast(L.ShortcutFailed()) }
