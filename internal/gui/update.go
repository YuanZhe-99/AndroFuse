package gui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
)

// updateState is Settings › About and updates' Updates section.
type updateState struct {
	Checking   bool
	Found      *mygo.Update // a newer version, nil when up to date or not checked
	Installing bool
	Progress   float64
	Err        string
	LastCheck  time.Time
	failed     string // the version whose install failed in this run, not retried automatically
}

// Prefs.AutoInstall's modes.
const (
	autoIdle  = "idle"  // when no picture is open
	autoNight = "night" // between 3:00 and 4:00
)

// updatesEnabled reports whether this build can update itself (MyGo's signed updater, configured
// in mygo.json; a development build or an unwritable install location cannot).
var updatesEnabled = sync.OnceValue(mygo.Updater.Enabled)

// updatePlan groups the inputs that can change the next update deadline.
type updatePlan struct {
	daily, busy, pending, checking bool
	last                           time.Time
	mode                           string
}

// updatePlanLocked tracks changes to update preferences and the last open session.
func (a *App) updatePlanLocked() updatePlan {
	u := a.update_
	return updatePlan{daily: !a.prefs.NoDailyCheck, busy: len(a.sessions) != 0,
		pending:  u.Found != nil && u.Found.Version != u.failed && !u.Installing,
		checking: u.Checking, last: u.LastCheck, mode: a.prefs.AutoInstall}
}

// next returns the next daily check or installation window. Disabled updates need no timer.
func (p updatePlan) next(now time.Time) time.Time {
	var next time.Time
	if (p.daily || p.mode != "") && !p.checking {
		next = p.last.Add(24 * time.Hour)
	}
	if p.pending && !p.busy && p.mode == autoNight && now.Hour() != 3 {
		night := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
		if !night.After(now) {
			night = night.AddDate(0, 0, 1)
		}
		if next.IsZero() || night.Before(next) {
			next = night
		}
	}
	return next
}

// updateLoop waits for a real deadline, a completed check or changed preferences.
func (a *App) updateLoop(ctx context.Context) {
	if !updatesEnabled() {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(15 * time.Second):
	}
	for {
		a.mu.Lock()
		plan, wake := a.updatePlanLocked(), a.desktop.updateWake
		a.mu.Unlock()
		if !plan.checking && (plan.daily || plan.mode != "") && time.Since(plan.last) >= 24*time.Hour {
			a.CheckForUpdates()
			plan.checking = true
		}
		a.autoInstall(plan.mode)
		var timer <-chan time.Time
		if at := plan.next(time.Now()); !at.IsZero() {
			timer = time.After(time.Until(at))
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-timer:
		}
	}
}

// CheckForUpdates asks the update feed for a newer version.
func (a *App) CheckForUpdates() {
	a.mu.Lock()
	if a.update_.Checking || a.update_.Installing {
		a.mu.Unlock()
		return
	}
	a.update_.Checking = true
	a.update_.Err = ""
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		up, err := mygo.Updater.Check(ctx)
		a.update(func() {
			a.update_.Checking = false
			a.update_.LastCheck = time.Now()
			a.update_.Found = up
			if err != nil && !errors.Is(err, mygo.ErrUpdatesDisabled) {
				a.update_.Err = err.Error()
			}
		})
		a.refreshTray()
	}()
}

func (a *App) isInstallingUpdate() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.update_.Installing
}

// stopBundledADBForUpdate keeps adb from locking the install directory the updater replaces: it
// blocks and cancels background adb work, stops the adb server (through the active client and the
// bundled `platform-tools/adb.exe`, which an older version may have started), then ends any process
// still running from the install directory.
// Side effects: adb kill-server; TerminateProcess on Windows (update_windows.go).
func (a *App) stopBundledADBForUpdate() {
	a.rt.updating.Store(true)
	a.cancelADBWork()
	a.rt.coreMu.Lock()
	client := a.rt.adbClient
	a.rt.coreMu.Unlock()
	kill := func(c *adb.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = c.Run(ctx, "kill-server")
		cancel()
	}
	if client != nil {
		kill(client)
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	bundled := filepath.Join(dir, "platform-tools", "adb.exe")
	if _, err := os.Stat(bundled); err == nil && (client == nil || !strings.EqualFold(client.Path, bundled)) {
		kill(&adb.Client{Path: bundled})
	}
	terminateInstallDirProcesses(dir)
}

// InstallUpdate downloads and installs the version found, then cleanly exits and relaunches AndroFuse.
// Side effects: closes active sessions and tunnels, stops adb and install-dir processes before and
// after installing (stopBundledADBForUpdate), marks quitting so the tray hook allows shutdown, and
// triggers mygo.App.Relaunch.
func (a *App) InstallUpdate() {
	a.mu.Lock()
	up := a.update_.Found
	if up == nil || a.update_.Installing {
		a.mu.Unlock()
		return
	}
	a.update_.Installing, a.update_.Progress, a.update_.Err = true, 0, ""
	a.mu.Unlock()
	go func() {
		a.shutdownRuntime()
		a.stopBundledADBForUpdate()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		err := up.Install(ctx, func(done, total int64) {
			if total > 0 {
				a.update(func() { a.update_.Progress = float64(done) / float64(total) })
			}
		})
		if err != nil {
			a.rt.updating.Store(false)
			a.update(func() {
				a.update_.Installing = false
				a.update_.Err = err.Error()
				a.update_.failed = up.Version
			})
			a.startNetworkWorkers()
			return
		}
		a.mu.Lock()
		a.quitting = true
		a.mu.Unlock()
		a.shutdownRuntime()
		a.stopBundledADBForUpdate()
		mygo.App.Relaunch()
	}()
}

// autoInstall installs a found update when the chosen mode allows it now: never while a picture is
// open, "idle" whenever none is, "night" between 3:00 and 4:00.
func (a *App) autoInstall(mode string) {
	if mode == "" {
		return
	}
	a.mu.Lock()
	up, failed, busy := a.update_.Found, a.update_.failed, len(a.sessions) > 0
	a.mu.Unlock()
	if up == nil || up.Version == failed || busy {
		return
	}
	if mode == autoNight && time.Now().Hour() != 3 {
		return
	}
	a.InstallUpdate()
}
