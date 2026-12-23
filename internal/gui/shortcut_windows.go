package gui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/sysproc"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// createShortcut writes one Windows shell link only after the user chooses the desktop action.
func (a *App) createShortcut(p launcherPhone, ap adb.AppEntry) {
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err == nil {
		err = writeShortcut(desktop, ap.Label, shortcutID(p.hash, ap.Package))
	}
	if err != nil {
		a.toast(L.ShortcutFailed())
		return
	}
	a.toast(L.ShortcutCreated())
}

// writeShortcut invokes the system shell link writer with fixed code. Paths and labels are never interpolated into script text.
func writeShortcut(dir, label, id string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	name := strings.Map(func(c rune) rune {
		if c < 32 || strings.ContainsRune(`<>:"/\|?*`, c) {
			return '-'
		}
		return c
	}, label)
	name = strings.Trim(name, " .")
	if name == "" || len(id) != 32 {
		return errors.New("invalid shortcut")
	}
	path := filepath.Join(dir, name+" - AndroFuse.lnk")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	file.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	const script = `$ErrorActionPreference='Stop'
$shell=New-Object -ComObject WScript.Shell
$link=$shell.CreateShortcut($env:AF_LINK_PATH)
$link.TargetPath=$env:AF_LINK_TARGET
$link.Arguments=$env:AF_LINK_ARGS
$link.Save()`
	cmd := exec.CommandContext(ctx, filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "AF_LINK_TARGET="+exe, "AF_LINK_ARGS=--open-app="+id, "AF_LINK_PATH="+path)
	sysproc.HideConsole(cmd)
	if err = cmd.Run(); err != nil {
		_ = os.Remove(path)
	}
	return err
}
