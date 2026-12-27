package gui

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/YuanZhe-99/MyGo-UI/forms"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

const (
	pageApps   = "apps"
	pagePhones = "phones"
	pageFiles  = "files"
	pageAlerts = "alerts"
	pageClips  = "clips"
)

// isAppsPage reports whether page selects the Apps Library workspace (supporting both "home" and "apps").
func isAppsPage(page string) bool {
	return page == pageHome || page == pageApps
}

// appLibrary keeps package identities for one phone. Labels and icons come from its current inventory.
type appLibrary struct {
	ByName    bool     `json:"by_name,omitempty"`
	Favorites []string `json:"favorites,omitempty"`
	Recent    []string `json:"recent,omitempty"`
	List      bool     `json:"list,omitempty"`
}

// navEntry names one persistent destination in the launcher and tray.
type navEntry struct {
	id, name string
	icon     *ui.SVG
}

// navigation resolves the current locale each time a window mounts.
func navigation() []navEntry {
	return []navEntry{{pageHome, L.Launcher(), iconApps}, {pageFiles, L.FileCenter(), iconFolder}, {pageAlerts, L.Alerts(), iconBell}, {pageClips, L.Clips(), iconClipboard}, {pagePhones, L.HomeMyPhones(), iconDevices}}
}

// launcherPhone represents a deduplicated phone with its actual transport, reachability, and features.
type launcherPhone struct {
	hash, name, route   string
	routeDetail         string
	nodeID              string
	maker, brand, model string
	androidRel          string
	lastSeen            time.Time
	device              DiscoveredDevice
	online              bool
	inNetwork           bool
	paired              bool
	remote              bool
	desktop, camera     bool
	enhancedReady       bool
	batteryPct          int
	tempC               float64
	charging            bool
}

// isSamsungPhone reports whether p identifies a Samsung / Galaxy device across ADB or remembered fields.
func isSamsungPhone(p launcherPhone) bool {
	for _, s := range []string{p.maker, p.brand, p.model, p.name, p.device.Profile.Manufacturer, p.device.Profile.Model} {
		low := strings.ToLower(s)
		if strings.Contains(low, "samsung") || strings.Contains(low, "galaxy") {
			return true
		}
	}
	return false
}

// companionLiveLocked includes other paired phones with a recent authenticated status response.
func (a *App) companionLiveLocked(hash string) bool {
	seen := a.companionSeen[hash]
	return hash != "" && (seen.IsZero() && a.compConnected && hash == a.compHash || time.Since(seen) < visibleHealth)
}

func rememberedNodeIDFormatted(r RememberedDevice) string {
	if r.Companion != nil && strings.TrimSpace(r.Companion.NodeID) != "" {
		if f := mesh.FormatNodeID(r.Companion.NodeID); f != "" {
			return f
		}
	}
	if strings.TrimSpace(r.NodeID) != "" {
		if f := mesh.FormatNodeID(r.NodeID); f != "" {
			return f
		}
	}
	return ""
}

// launcherPhones returns all online/reachable phones across ADB, live Companion, and active
// EasyTier MyGo / built-in overlay networks without synthesizing an ADB serial.
func (a *App) launcherPhones() []launcherPhone {
	a.mu.Lock()
	devs := slices.Clone(a.devices)
	rem := slices.Clone(a.remembered)
	a.mu.Unlock()

	remByHash := make(map[string]RememberedDevice, len(rem))
	for _, r := range rem {
		remByHash[r.HardwareHash] = r
	}

	seen := map[string]bool{}
	var phones []launcherPhone
	for _, d := range devs {
		id := d.HardwareHash
		if id == "" {
			id = d.Target.DeviceHash
		}
		if id == "" || seen[id] || d.Target.State != "device" {
			continue
		}
		seen[id] = true
		routeDetail, _ := a.routeLine(d)
		route := routeDetail
		if d.Target.Transport == adb.TransportUSB {
			route = L.RouteUSB()
		} else if a.preferCompanion(d, id) {
			route = L.RouteCompanion()
		} else if d.Target.Transport == adb.TransportTLSWiFi {
			route = L.RouteWiFi()
		}
		r, hasR := remByHash[id]
		st, hasSt := a.peerStatusFor(id)
		_, inNet := a.networkWay(r)
		batt := -1
		if hasSt && st.BatteryPct >= 0 {
			batt = st.BatteryPct
		}
		maker, brand, model, androidRel := d.Profile.Manufacturer, "", d.Profile.Model, d.Profile.AndroidRelease
		if hasR {
			if maker == "" {
				maker = r.Maker
			}
			brand = r.Brand
			if model == "" {
				model = r.Model
			}
			if androidRel == "" {
				androidRel = r.Android
			}
		}
		phones = append(phones, launcherPhone{
			hash:          id,
			name:          a.phoneName(d),
			route:         route,
			routeDetail:   routeDetail,
			nodeID:        rememberedNodeIDFormatted(r),
			maker:         maker,
			brand:         brand,
			model:         model,
			androidRel:    androidRel,
			lastSeen:      r.LastSeen,
			device:        d,
			online:        true,
			inNetwork:     inNet,
			paired:        hasR && r.Companion != nil,
			remote:        a.preferCompanion(d, id),
			desktop:       genuineDeX(d),
			camera:        !isEmulator(d),
			enhancedReady: hasSt && st.DaemonReady && st.DaemonTrustedDisplay && st.ScreenShareAllowed,
			batteryPct:    batt,
			tempC:         st.TempC,
			charging:      st.Charging,
		})
	}
	for _, r := range rem {
		id := r.HardwareHash
		if id == "" || seen[id] || r.Companion == nil {
			continue
		}
		live := a.compHashConnected(id)
		way, inNet := a.networkWay(r)
		// A directory entry may survive a failed listener. Keep the discovered
		// route for retry, without presenting a known failed service as online.
		if !live && (!inNet || r.schedule.failures > 0) {
			continue
		}
		seen[id] = true
		st, hasSt := a.peerStatusFor(id)
		allowed := hasSt && st.DaemonReady && st.ScreenShareAllowed
		route := L.RouteCompanion()
		routeDetail := L.RouteCompanion()
		if inNet && way != "" {
			routeDetail = way
		}
		if !live && inNet {
			route = L.StateInNetwork()
		}
		batt := -1
		if hasSt && st.BatteryPct >= 0 {
			batt = st.BatteryPct
		}
		phones = append(phones, launcherPhone{
			hash:          id,
			name:          r.displayName(),
			route:         route,
			routeDetail:   routeDetail,
			nodeID:        rememberedNodeIDFormatted(r),
			maker:         r.Maker,
			brand:         r.Brand,
			model:         r.Model,
			androidRel:    r.Android,
			lastSeen:      r.LastSeen,
			online:        true,
			inNetwork:     inNet,
			paired:        true,
			remote:        true,
			desktop:       allowed && isSamsungRemembered(r) && st.DaemonTrustedDisplay,
			camera:        allowed && st.DaemonProto >= companion.DaemonProtoAV,
			enhancedReady: allowed && st.DaemonTrustedDisplay,
			batteryPct:    batt,
			tempC:         st.TempC,
			charging:      st.Charging,
		})
	}
	return phones
}

// selectablePhones returns every online/reachable phone followed by all offline remembered phones
// so SelectedPhone never disappears when a phone sleeps or disconnects.
func (a *App) selectablePhones() []launcherPhone {
	phones := a.launcherPhones()
	seen := make(map[string]bool, len(phones))
	for _, p := range phones {
		seen[p.hash] = true
	}
	for _, r := range a.rememberedList() {
		id := r.HardwareHash
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		phones = append(phones, launcherPhone{
			hash:        id,
			name:        r.displayName(),
			route:       L.StateOffline(),
			routeDetail: L.LastConnected(lastSeenWords(r.LastSeen)),
			nodeID:      rememberedNodeIDFormatted(r),
			maker:       r.Maker,
			brand:       r.Brand,
			model:       r.Model,
			androidRel:  r.Android,
			lastSeen:    r.LastSeen,
			online:      false,
			paired:      r.Companion != nil,
			remote:      r.Companion != nil,
			desktop:     isSamsungRemembered(r),
			batteryPct:  -1,
		})
	}
	return phones
}

// phoneCounts returns the number of online/reachable phones and total known phones.
func (a *App) phoneCounts() (online, total int) {
	all := a.selectablePhones()
	for _, p := range all {
		if p.online {
			online++
		}
	}
	return online, len(all)
}

// phoneByHash resolves hash across online and remembered phones.
func (a *App) phoneByHash(hash string) (launcherPhone, bool) {
	if hash == "" {
		return launcherPhone{}, false
	}
	for _, p := range a.selectablePhones() {
		if p.hash == hash {
			return p, true
		}
	}
	return launcherPhone{}, false
}

// currentPhone falls back to a live/reachable device without overwriting the saved preference.
func (a *App) currentPhone() (launcherPhone, bool) {
	phones := a.launcherPhones()
	if len(phones) == 0 {
		return launcherPhone{}, false
	}
	a.mu.Lock()
	selected := a.prefs.SelectedPhone
	a.mu.Unlock()
	for _, d := range phones {
		if d.hash == selected {
			return d, true
		}
	}
	return phones[0], true
}

// currentSelectedPhone resolves the user's selected phone across online and offline remembered
// phones, preferring the saved selection, then the first online phone, then the first remembered one.
func (a *App) currentSelectedPhone() (launcherPhone, bool) {
	phones := a.selectablePhones()
	if len(phones) == 0 {
		return launcherPhone{}, false
	}
	a.mu.Lock()
	selected := a.prefs.SelectedPhone
	a.mu.Unlock()
	for _, d := range phones {
		if d.hash == selected {
			return d, true
		}
	}
	return phones[0], true
}

// isSelectedPhone reports whether hash is the currently active target phone in the workspace.
func (a *App) isSelectedPhone(hash string) bool {
	if hash == "" {
		return false
	}
	p, ok := a.currentSelectedPhone()
	return ok && p.hash == hash
}

// probeSelectedPhoneOnce triggers a single non-blocking Companion status check when a network-online
// paired phone is selected before its session status has been fetched (zero background polling).
func (a *App) probeSelectedPhoneOnce(p launcherPhone) {
	if !p.online || !p.inNetwork || !p.paired {
		return
	}
	if _, hasSt := a.peerStatusFor(p.hash); hasSt {
		return
	}
	r, ok := a.RememberedFor(p.hash)
	if !ok || r.Companion == nil || len(r.Companion.SealedToken) == 0 {
		return
	}
	a.mu.Lock()
	quitting := a.quitting
	a.mu.Unlock()
	if quitting || !a.maintDue(p.hash+"/select-probe", 15*time.Second) {
		return
	}
	go a.checkCompanionHealthOnce(context.Background(), r)
}

// selectPhone updates all surfaces, drops any search scoped to the previous phone, and runs a
// one-shot status check if selecting a network-online phone with no cached session telemetry yet.
func (a *App) selectPhone(hash string) {
	a.update(func() { a.prefs.SelectedPhone = hash; a.launcherQuery = ""; a.savePrefs() })
	if p, ok := a.phoneByHash(hash); ok {
		a.probeSelectedPhoneOnce(p)
	}
}

// library returns an immutable snapshot for rendering, including an empty initial library.
func (a *App) library(hash string) appLibrary {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.Libraries[hash]
}

// storeLibraryLocked persists a new immutable list while the caller holds a.mu.
func (a *App) storeLibraryLocked(hash string, lib appLibrary) {
	if a.prefs.Libraries == nil {
		a.prefs.Libraries = make(map[string]appLibrary)
	}
	a.prefs.Libraries[hash] = lib
	a.savePrefs()
}

// rememberLaunchLocked adds an attached application to its phone's bounded recents.
func (a *App) rememberLaunchLocked(hash, pkg string) {
	lib := a.prefs.Libraries[hash]
	lib.Recent = append([]string{pkg}, slices.DeleteFunc(slices.Clone(lib.Recent), func(id string) bool { return id == pkg })...)
	lib.Recent = lib.Recent[:min(16, len(lib.Recent))]
	a.storeLibraryLocked(hash, lib)
}

// toggleFavorite updates the launcher, the quick panel and the native submenu together.
func (a *App) toggleFavorite(hash, pkg string) {
	a.update(func() {
		lib := a.prefs.Libraries[hash]
		ids := slices.Clone(lib.Favorites)
		if i := slices.Index(ids, pkg); i >= 0 {
			ids = slices.Delete(ids, i, i+1)
		} else {
			ids = append(ids, pkg)
		}
		lib.Favorites = ids
		a.storeLibraryLocked(hash, lib)
	})
	a.refreshTray()
}

// orderedApps keeps the user's order and drops apps unavailable on this device.
func orderedApps(all []adb.AppEntry, ids []string) []adb.AppEntry {
	index := make(map[string]adb.AppEntry, len(all))
	for _, ap := range all {
		index[ap.Package] = ap
	}
	var out []adb.AppEntry
	for _, id := range ids {
		if ap, ok := index[id]; ok {
			out = append(out, ap)
			delete(index, id)
		}
	}
	return out
}

// appLaunch identifies an in-progress launch across the tray, shortcuts and the main window.
type appLaunch struct{ phone, pkg string }

// beginAppLaunch reserves one app on one phone until the session attaches or startup fails.
// A route change can release early and later execute its deferred cleanup safely.
func (a *App) beginAppLaunch(hash, pkg string) func() {
	key := appLaunch{hash, pkg}
	a.mu.Lock()
	if a.openingApps[key] || a.quitting {
		a.mu.Unlock()
		return nil
	}
	for _, sw := range a.sessions {
		if sw.spec.Mode == SessionModeApp && sw.spec.DeviceKey == hash && sw.spec.AppPackage == pkg {
			a.mu.Unlock()
			a.runOnMain(sw.FocusWindow)
			return nil
		}
	}
	if a.openingApps == nil {
		a.openingApps = make(map[appLaunch]bool)
	}
	a.openingApps[key] = true
	a.mu.Unlock()
	return sync.OnceFunc(func() { a.mu.Lock(); delete(a.openingApps, key); a.mu.Unlock() })
}

// launchSelected brings back an existing window on the same phone or opens a new one.
func (a *App) launchSelected(p launcherPhone, ap adb.AppEntry, where OpenIn) {
	var beside string
	if where == OpenSplit {
		for _, other := range a.sessionsSorted() {
			if other.Docked() && !(other.spec.DeviceKey == p.hash && other.spec.AppPackage == ap.Package) {
				beside = other.spec.ID
				break
			}
		}
	}
	for _, sw := range a.sessionsSorted() {
		if sw.spec.DeviceKey == p.hash && sw.spec.Mode == SessionModeApp && sw.spec.AppPackage == ap.Package {
			if where == OpenWindow && sw.Docked() {
				sw.PopOut()
			} else if (where == OpenPane || where == OpenSplit) && !sw.Docked() {
				sw.Dock()
			}
			if where == OpenSplit && beside != "" {
				a.splitWith(beside, sw.spec.ID, false)
			} else {
				sw.FocusWindow()
			}
			return
		}
	}
	if beside != "" {
		a.choosePage(panePrefix + beside)
	}
	if p.remote {
		a.LaunchDaemonAppWindow(p.hash, ap, where)
	} else if !p.online {
		if r, ok := a.RememberedFor(p.hash); ok {
			a.connectRemembered(r, openAsApp)
		}
	} else {
		a.LaunchAppWindow(p.device, ap, where)
	}
}

// workspace renders the selected phone's workspace (Apps Library, Files, Notifications, Clipboard)
// without ever hijacking navigation back to My phones when the phone is network-online, offline,
// or unadded.
func (a *App) workspace(page string, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	if page == pagePhones {
		a.homePane(rev, scrolls)
		return
	}
	appsView := isAppsPage(page)
	phone := func() string {
		rev.Get()
		if p, ok := a.currentSelectedPhone(); ok {
			return p.hash
		}
		return ""
	}
	ui.DynamicOn(phone, func(hash string) {
		search := a.draft(&a.launcherQuery)
		ui.Column().Key("work-"+page).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(s.Palette.Surface), s.Radius(paneRadius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
			ui.Dynamic(func() {
				rev.Get()
				if a.isTopTabs() {
					return
				}
				winW := ui.Current().Size().Get().Width

				a.mu.Lock()
				rail := a.prefs.SidebarRail
				a.mu.Unlock()
				ui.Row().Key("work-head").Style(s.Height(paneHeaderH), s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 4, 0, cardPad)).DragWindow().Children(func() {
					if rail || winW < railBreak {
						if p, ok := a.phoneByHash(hash); ok {
							a.phoneSelector(p, nil)
						}
					}
					if rail || winW < railBreak {
						iconBtn("commands", iconSearch, L.SearchOpen(), false).OnClick(a.toggleSearch)
					}
					ui.Box().Style(s.Grow(1), s.Height(s.Fill)).DragWindow()
					a.windowButtons()
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(gap), s.Padding(cardPad)).Children(func() {
				if hash == "" {
					ui.Dynamic(func() {
						rev.Get()
						a.workspaceEmptyState(tok(), page)
					})
					return
				}
				a.renameSlot(rev, hash)
				ui.Dynamic(func() {
					rev.Get()
					a.mu.Lock()
					notice := a.deviceNotice
					work := a.cardWork[hash]
					a.mu.Unlock()
					if notice == "" && (work.Note == L.AppNeedsUnlock() || work.Note == L.IsolationUnavailable()) {
						notice = work.Note
					}
					if notice == "" {
						a.cardWorkLine(tok(), "launcher", hash)
					}
					if notice != "" {
						ui.Text(notice).Style(s.TextColor(tok().warnText), s.FontSize(sizeSmall))
						if notice == L.IsolationUnavailable() || notice == L.AppNeedsUnlock() {
							ui.Row().Style(s.Gap(gap), s.Wrap(true)).Children(func() {
								if p, ok := a.phoneByHash(hash); ok && p.online {
									if notice == L.AppNeedsUnlock() && !p.remote && (p.device.Target.Transport == adb.TransportUSB || p.device.Target.Transport == adb.TransportTLSWiFi) && p.device.Profile.SDKInt >= 34 {
										ui.Button(L.ActionPairOnlyCompanion()).Key("pair-apps").OnClick(func() { a.setCardWork(hash, cardWork{}); a.PairCompanionOverADB(p.device.Target.Serial, p.name, false) })
									}
									if notice == L.IsolationUnavailable() {
										ui.Button(L.AppMirror()).Key("fallback-mirror").OnClick(func() { a.mirrorPhone(p) })
									}
								}
								ui.Button(L.HomeMyPhones()).OnClick(func() { a.choosePage(pagePhones) })
							})
						}
					}
				})
				ui.Dynamic(func() {
					rev.Get()
					ui.Current().Size().Get()
					p, ok := a.phoneByHash(hash)
					if !ok {
						return
					}
					a.probeSelectedPhoneOnce(p)
					if p.online {
						a.phoneContextHero(tok(), p, appsView)
					} else {
						a.offlinePhoneBanner(tok(), p)
					}
				})
				if !appsView {
					a.sharingPane(page, hash, rev, scrolls)
					return
				}
				ui.Row().Key("launcher-header").Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Text(L.Launcher()).Style(s.FontSize(sizeTitle), s.FontWeight(s.Bold), s.NoShrink(true))
					ui.Box().Style(s.Grow(1))
					input := ui.SearchField(search).Placeholder(L.LauncherFind())
					input.OnSubmit(func() {
						p, ok := a.phoneByHash(hash)
						if !ok {
							return
						}
						matches := libraryApps(a.appsForDevice(hash), search.Peek(), a.library(hash).ByName)
						if len(matches) > 0 {
							a.launchSelected(p, matches[0], OpenDefault)
						}
					})
					input.Key("library-query").Label(L.LauncherFind()).Style(s.Width(310), s.Shrink(1), s.MinWidth(0))
					ui.Dynamic(func() {
						rev.Get()
						list := a.library(hash).List
						glyph, tip := iconLog, L.ListMode()
						if list {
							glyph, tip = iconApps, L.GridMode()
						}
						iconBtn("list", glyph, tip, false).OnClick(func() {
							a.update(func() { lib := a.prefs.Libraries[hash]; lib.List = !lib.List; a.storeLibraryLocked(hash, lib) })
						})
						if a.appsFetchFor(hash).Busy {
							ui.Spinner().Style(s.Width(navIconSize), s.Height(navIconSize))
						} else {
							iconBtn("reload", iconRefresh, L.ActionReloadApps(), false).OnClick(func() { go a.fetchApps(hash, true) })
						}
					})
				})
				if p, ok := a.phoneByHash(hash); ok && p.online && p.remote && len(a.appsForDevice(p.hash)) == 0 {
					go a.fetchApps(hash, false)
				}
				ui.Dynamic(func() {
					rev.Get()
					p, ok := a.phoneByHash(hash)
					if !ok {
						return
					}
					if !p.online && len(a.appsForDevice(hash)) > 0 {
						ui.Text(L.OfflineAppsHint(p.name)).Key("offline-apps-hint").Style(s.FontSize(sizeSmall), s.TextColor(tok().text2))
					}
					a.libraryBody(p, search.Get(), scrolls)
				})
			})
		})
	})
}

// workspaceEmptyState renders a clean in-page empty state when zero phones exist at all, keeping
// the user on their chosen capability page rather than silently hijacking to My phones.
func (a *App) workspaceEmptyState(k tokens, page string) {
	title := L.Launcher()
	for _, item := range navigation() {
		if item.id == page {
			title = item.name
			break
		}
	}
	ui.Text(title).Style(s.FontSize(sizeTitle), s.FontWeight(s.Bold))
	ui.Column().Key("work-empty").Style(s.Width(s.Fill), s.Padding(32, 20), s.Gap(10), s.Radius(cardRadius), s.Background(k.sunk), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center)).Children(func() {
		ui.Icon(iconDevices).Style(s.Width(32), s.Height(32), s.TextColor(k.text3))
		ui.Text(L.HomeEmptyTitle()).Style(s.FontWeight(s.Bold), s.FontSize(sizeHeading))
		ui.Text(L.HomeEmptySub()).Style(s.FontSize(sizeSmall), s.TextColor(k.text2))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
			ui.PrimaryButton("+ " + L.NavAddPhone()).Key("work-empty-add").OnClick(func() { a.OpenAddWizard(0) })
			ui.Button(L.HomeMyPhones()).Key("work-empty-phones").OnClick(func() { a.choosePage(pagePhones) })
		})
	})
}

// phoneContextHero renders the compact phone identity, telemetry, and stream-launch strip at the
// top of Apps Library, Files, Notifications, and Clipboard for an online/reachable phone.
func (a *App) phoneContextHero(k tokens, p launcherPhone, apps bool) {
	c := ui.Current()
	compact := apps && c.Size().Peek().Width < topBarCompactW
	dir := ui.Row
	align := s.Center
	if compact {
		dir = ui.Column
		align = s.Start
	}
	glyph := (*ui.SVG)(nil)
	if !p.remote && isEmulator(p.device) {
		glyph = iconVM
	}
	var metaParts []string
	if p.routeDetail != "" {
		metaParts = append(metaParts, p.routeDetail)
	}
	if p.batteryPct >= 0 {
		b := fmt.Sprintf("%d%%", p.batteryPct)
		if p.charging {
			b += " · " + L.FigCharging()
		}
		metaParts = append(metaParts, b)
	}
	if p.tempC > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%.0f°C", p.tempC))
	}
	if p.enhancedReady {
		metaParts = append(metaParts, L.CardEnhancedReady())
	}

	dir().Key("phone-hero-"+p.hash).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 14), s.Gap(10), s.Radius(cardRadius), s.Background(k.sunk), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(align)).Children(func() {
		info := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinWidth(0))
		if compact {
			info.Style(s.Width(s.Fill))
		} else {
			info.Style(s.Grow(1))
		}
		info.Children(func() {
			phoneAvatar(avatarSize, phoneLogo(p.maker, p.brand, p.model, p.name), glyph, p.name)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(p.name).Tooltip(p.name).Style(s.FontWeight(s.Bold), s.FontSize(sizeBody), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…"))
					pill("hero-route", p.route, k.good.Alpha(0.14), k.goodText)
					if p.nodeID != "" {
						idBtn := ui.ButtonBase().Key("hero-nodeid").Label(L.ActionCopyID()).Tooltip(L.ActionCopyID()).Style(s.Height(22), s.Padding(0, 7), s.Radius(pillRadius), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(k.brandSoft)))
						idBtn.Children(func() {
							ui.Text(p.nodeID).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(k.text3), s.SingleLine(true))
						})
						idBtn.OnClick(func() {
							c.Clipboard().SetText(p.nodeID)
							a.toast(L.Copied())
						})
					}
				})
				if len(metaParts) > 0 {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						statusDot(k.good)
						ui.Text(strings.Join(metaParts, " · ")).Style(s.FontSize(sizeSmall), s.TextColor(k.text2), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					})
				}
			})
		})

		actions := ui.Row().Key("hero-acts").Style(s.Gap(6), s.Align(s.Center), s.Wrap(true))
		if compact {
			actions.Style(s.Width(s.Fill))
		} else {
			actions.Style(s.NoShrink(true))
		}
		actions.Children(func() {
			showDeX := p.desktop || (p.paired && isSamsungPhone(p))
			desktop := func(native bool) {
				if p.remote && !p.enhancedReady {
					a.EnsureEnhancedAndRun(p.hash, openAsDeX)
					return
				}
				a.desktopPhone(p, native)
			}
			if apps {
				if showDeX {
					ui.PrimaryButton(L.HeroStartDeX()).Key("hero-dex").Tooltip(L.KindDeX()).OnClick(func() { desktop(true) })
				}
				ui.Button(L.HeroLargeScreen()).Key("hero-desktop").Tooltip(L.VirtualDesktop()).OnClick(func() { desktop(false) })
				ui.Button(L.HeroPhoneScreen()).Key("hero-screen").Tooltip(L.KindScreen()).OnClick(func() { a.mirrorPhone(p) })
				if p.camera {
					ui.Button(L.HeroCamera()).Key("hero-camera").OnClick(func() { a.cameraPhone(p) })
				}
				return
			}
			ui.PopoverMenuButton(L.PaneMore(), func(m *ui.Menu) {
				if showDeX {
					m.Item(L.HeroStartDeX()).OnClick(func() { desktop(true) })
				}
				m.Item(L.HeroLargeScreen()).OnClick(func() { desktop(false) })
				m.Item(L.HeroPhoneScreen()).OnClick(func() { a.mirrorPhone(p) })
				if p.camera {
					m.Item(L.HeroCamera()).OnClick(func() { a.cameraPhone(p) })
				}
			}).Key("hero-more").Label(L.PaneMore())
		})
	})
}

// offlinePhoneBanner renders a clear, non-hijacking banner at the top of a workspace page when
// the selected phone is offline, letting the user reconnect or switch to an online phone.
func (a *App) offlinePhoneBanner(k tokens, p launcherPhone) {
	c := ui.Current()
	compact := c.Size().Peek().Width < railBreak
	dir := ui.Row
	align := s.Center
	if compact {
		dir = ui.Column
		align = s.Start
	}
	var otherOnline *launcherPhone
	for _, cand := range a.launcherPhones() {
		if cand.hash != p.hash {
			cp := cand
			otherOnline = &cp
			break
		}
	}
	dir().Key("phone-offline-"+p.hash).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 14), s.Gap(10), s.Radius(cardRadius), s.Background(k.warn.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(k.warn.Alpha(0.35)), s.Align(align)).Children(func() {
		info := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinWidth(0))
		if compact {
			info.Style(s.Width(s.Fill))
		} else {
			info.Style(s.Grow(1))
		}
		info.Children(func() {
			phoneAvatar(avatarSize, phoneLogo(p.maker, p.brand, p.model, p.name), nil, p.name)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(L.OfflineBannerTitle(p.name)).Style(s.FontWeight(s.Bold), s.FontSize(sizeBody), s.TextColor(k.warnText))
					if p.nodeID != "" {
						pill("off-nodeid", p.nodeID, s.Palette.Surface, k.text3)
					}
				})
				ui.Text(L.OfflineBannerSub(lastSeenWords(p.lastSeen))).Style(s.FontSize(sizeSmall), s.TextColor(k.text2))
			})
		})
		acts := ui.Row().Key("off-acts").Style(s.Gap(6), s.Align(s.Center), s.Wrap(true))
		if compact {
			acts.Style(s.Width(s.Fill))
		} else {
			acts.Style(s.NoShrink(true))
		}
		acts.Children(func() {
			ui.PrimaryButton(L.ActionReconnectNow()).Key("off-reconnect").OnClick(func() {
				if p.paired {
					a.ReconnectCompanion(p.hash)
				} else if r, ok := a.RememberedFor(p.hash); ok {
					a.connectRemembered(r, openAsScreen)
				}
			})
			if otherOnline != nil {
				target := *otherOnline
				ui.Button(L.OfflineSwitchTo(target.name)).Key("off-switch").OnClick(func() {
					a.selectPhone(target.hash)
				})
			}
		})
	})
}

// matchingApps uses the shared title-first filter and also matches hidden package identifiers.
func matchingApps(apps []adb.AppEntry, q string) []adb.AppEntry {
	if strings.TrimSpace(q) == "" {
		return apps
	}
	return forms.Search(apps, q, func(ap adb.AppEntry) (string, string) { return ap.Label, ap.Package })
}

// libraryApps sorts a private copy, preserving the phone's inventory order for other views.
func libraryApps(apps []adb.AppEntry, q string, byName bool) []adb.AppEntry {
	result := matchingApps(apps, q)
	if !byName {
		return result
	}
	result = slices.Clone(result)
	slices.SortStableFunc(result, func(a, b adb.AppEntry) int { return cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)) })
	return result
}

// populatePhoneMenu fills m with all online phones, offline remembered phones, My phones, and Add a phone.
func (a *App) populatePhoneMenu(m *ui.Menu, currentHash string, closePanel func()) {
	all := a.selectablePhones()
	var online, offline []launcherPhone
	for _, d := range all {
		if d.online {
			online = append(online, d)
		} else {
			offline = append(offline, d)
		}
	}
	for _, d := range online {
		d := d
		itemLabel := d.name + "  ·  " + d.route
		if d.batteryPct >= 0 {
			itemLabel += fmt.Sprintf("  (%d%%)", d.batteryPct)
		}
		m.Item(itemLabel).Checked(currentHash == d.hash).OnClick(func() { a.selectPhone(d.hash) })
	}
	if len(offline) > 0 && closePanel == nil {
		if len(online) > 0 {
			m.Separator()
		}
		for _, d := range offline {
			d := d
			m.Item(d.name + "  ·  " + L.StateOffline()).Checked(currentHash == d.hash).OnClick(func() { a.selectPhone(d.hash) })
		}
	}
	m.Separator()
	m.Item(L.HomeMyPhones()).OnClick(func() {
		if closePanel != nil {
			closePanel()
		}
		a.choosePage(pagePhones)
		a.Focus()
	})
	m.Item(L.NavAddPhone()).OnClick(func() {
		if closePanel != nil {
			closePanel()
		}
		a.OpenAddWizard(0)
	})
}

// phoneSelector shows the compact selected-phone pill (used in Rail mode header and Tray panel).
func (a *App) phoneSelector(p launcherPhone, closePanel func()) {
	k := tok()
	label := p.name
	if p.online && p.batteryPct >= 0 {
		label += fmt.Sprintf("  %d%%", p.batteryPct)
	}
	dotCol := k.good
	if !p.online {
		dotCol = k.text3
	}
	btn := ui.ButtonBase().Key("phone-choice").Label(L.PickDevice()).Tooltip(label).Style(s.Height(28), s.MaxWidth(190), s.Padding(0, 8), s.Shrink(1), s.MinWidth(0), s.Radius(radiusSM), s.Hover(s.Background(k.brandSoft)))
	btn.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Height(s.Fill)).Children(func() {
			statusDot(dotCol)
			ui.Text(label).Style(s.FontWeight(s.Bold), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Icon(iconChevDown).Style(s.Width(14), s.Height(14))
		})
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		a.populatePhoneMenu(m, p.hash, closePanel)
	})
}

// mirrorPhone handles a user-selected mirror action on either transport.
func (a *App) mirrorPhone(p launcherPhone) {
	a.setCardWork(p.hash, cardWork{})
	if p.remote {
		a.LaunchCompanionMirror(p.hash, OpenDefault)
	} else {
		a.LaunchMirror(p.device, OpenDefault)
	}
}

// desktopPhone opens the selected desktop through the same route as the phone's app library.
func (a *App) desktopPhone(p launcherPhone, native bool) {
	if p.remote {
		a.launchRemoteDesktop(p.hash, OpenDefault, native)
	} else {
		a.LaunchDeX(p.device, !native, OpenDefault)
	}
}

// cameraPhone opens the selected phone camera over its current route.
func (a *App) cameraPhone(p launcherPhone) {
	if p.remote {
		a.LaunchDaemonCamera(p.hash, a.cameraFacing(), OpenDefault)
	} else {
		a.LaunchPhoneCamera(p.device, a.cameraFacing(), OpenDefault)
	}
}

// quickModes keeps explicit desktop choices separate from the automatic route preference.
func (a *App) quickModes(p launcherPhone, closePanel func()) {
	k := tok()
	compact := closePanel != nil || ui.Current().Size().Get().Width < railBreak
	ui.Row().Key("modes").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)).Children(func() {
		mode := func(id, title string, run func()) {
			shade := modeShade[id]
			icon := modeArt[id]
			caption := title
			if compact {
				switch id {
				case "dex":
					caption = L.KindDeX()
				case "virtual":
					caption = L.AppDesktop()
				case "mirror":
					caption = L.AppMirror()
				}
			}
			ui.ButtonBase().Key("mode-"+id).Label(title).Tooltip(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(quickHeight), s.Radius(radiusLG), s.Background(shade), s.Hover(s.Background(k.brand.Alpha(.22))), s.Align(s.Center), s.Justify(s.Center)).OnClick(func() {
				if closePanel != nil {
					closePanel()
				}
				run()
			}).Children(func() {
				dir := ui.Row
				if compact {
					dir = ui.Column
				}
				dir().Style(s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Image(icon).Style(s.Width(34), s.Height(28))
					ui.Text(caption).Style(s.FontWeight(s.Bold), s.FontSize(sizeSmall), s.TextAlign(s.Center), s.MinWidth(0))
				})
			})
		}
		mode("mirror", L.KindScreen(), func() { a.mirrorPhone(p) })
		if p.desktop {
			mode("dex", L.KindDeX(), func() { a.desktopPhone(p, true) })
		}
		mode("virtual", L.VirtualDesktop(), func() { a.desktopPhone(p, false) })
		if p.camera {
			mode("camera", L.KindCamera(), func() { a.cameraPhone(p) })
		}
	})
}

// libraryBody renders a reorderable shelf and a virtualized grid, sharing icons with open windows.
func (a *App) libraryBody(p launcherPhone, q string, positions reactive.ScrollRegistry) {
	all, lib := a.appsForDevice(p.hash), a.library(p.hash)
	k := tok()
	if err := a.appsFetchFor(p.hash).Err; err != "" {
		ui.Text(err).Style(s.TextColor(k.warnText))
		if len(all) == 0 {
			return
		}
	}
	if len(all) == 0 {
		ui.Text(L.PickerLoadingApps()).Style(s.TextColor(k.text2))
		return
	}
	a.mu.Lock()
	recent := a.showRecent
	a.mu.Unlock()
	if q == "" && (len(lib.Favorites)+len(lib.Recent) > 0) {
		ids := lib.Favorites
		if recent || len(ids) == 0 {
			recent = true
			ids = lib.Recent
		}
		initial := 0
		if recent {
			initial = 1
		}
		ui.Row().Key("shelf-tabs").Style(s.Width(s.Fill), s.Gap(homeGap), s.Align(s.Center)).Children(func() {
			for i, title := range []string{L.Starred(), L.RecentApps()} {
				fg, bar := k.text3, s.Transparent
				if i == initial {
					fg, bar = s.Palette.Text, k.brand
				}
				ui.ButtonBase().Label(title).Disabled(i == 0 && len(lib.Favorites) == 0).Style(s.Direction(s.Vertical), s.Align(s.Start), s.Gap(6), s.Padding(4, 0), s.Hover(s.Background(k.brandSoft))).OnClick(func() { a.update(func() { a.showRecent = i == 1 }) }).Children(func() {
					ui.Text(title).Style(s.FontSize(sizeBody), s.FontWeight(s.Bold), s.TextColor(fg))
					ui.Box().Style(s.Height(3), s.Width(28), s.Radius(2), s.Background(bar))
				})
			}
			ui.Box().Style(s.Grow(1))
			if recent {
				iconBtn("clear-recent", iconTrash, L.ShareClear(), false).OnClick(func() {
					a.update(func() {
						lib := a.prefs.Libraries[p.hash]
						lib.Recent = nil
						a.showRecent = false
						a.storeLibraryLocked(p.hash, lib)
					})
				})
			}
		})
		items := orderedApps(all, ids)
		if len(items) > 0 {
			a.appGrid(p, items, false, true, !recent, nil).Style(s.Height(appCellHeight), s.NoShrink(true), s.Width(s.Fill))
		}
	}
	matches := libraryApps(all, q, lib.ByName)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(L.LauncherAll()).Style(s.FontSize(sizeHeading), s.FontWeight(s.Bold))
		ui.Text(fmt.Sprint(len(matches))).Style(s.FontSize(sizeSmall), s.TextColor(k.text3))
		ui.Box().Style(s.Grow(1))
		label := L.AppOrder()
		if lib.ByName {
			label = L.AppOrderName()
		}
		ui.PopoverMenuButton(label, func(m *ui.Menu) {
			for i, word := range []string{L.AppOrder(), L.AppOrderName()} {
				m.Item(word).Checked(lib.ByName == (i == 1)).OnClick(func() {
					a.update(func() {
						current := a.prefs.Libraries[p.hash]
						current.ByName = i == 1
						a.storeLibraryLocked(p.hash, current)
					})
				})
			}
		}).Key("app-order")
	})
	if len(matches) == 0 {
		ui.Text(L.LauncherEmpty()).Style(s.TextColor(k.text3))
		return
	}
	grid := a.appGrid(p, matches, lib.List, false, false, nil).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	if q == "" {
		positions.Track(grid, "apps-"+p.hash)
	}
}

// appGrid keys rows by package and restricts reordering to the user's favorites.
func (a *App) appGrid(p launcherPhone, apps []adb.AppEntry, list, shelf, reorder bool, closePanel func()) ui.Element {
	k := tok()
	stars := a.library(p.hash).Favorites
	running := map[string]bool{}
	for _, sw := range a.sessionsSorted() {
		if sw.spec.DeviceKey == p.hash {
			running[sw.spec.AppPackage] = true
		}
	}
	launch := func(ap adb.AppEntry, where OpenIn) {
		if closePanel != nil {
			closePanel()
		}
		a.launchSelected(p, ap, where)
	}
	width, height, iconSize := appTileW, appCellHeight, appTileIconSz
	if list {
		width, height, iconSize = homeMaxW, appListHeight, tileSize
	}
	if closePanel != nil {
		width, height, iconSize = 74, panelShelfRowH, tileSize
	}
	grid := ui.GridView(apps, func(ap adb.AppEntry) string { return ap.Package }, func(ap adb.AppEntry, row ui.ListRow) {
		favorite := slices.Contains(stars, ap.Package)
		label := ap.Label
		if label == "" {
			label = appInitial(ap.Package)
		}
		button := row.Element().Label(label).Tooltip(label).OnClick(func() { launch(ap, OpenDefault) })
		button.ContextMenu(func(m *ui.Menu) {
			word := L.StarAdd()
			if favorite {
				word = L.StarRemove()
			}
			m.Item(word).OnClick(func() { a.toggleFavorite(p.hash, ap.Package) })
			m.Separator()
			m.Item(L.OpenInWindow()).OnClick(func() { launch(ap, OpenWindow) })
			m.Item(L.OpenInPane()).OnClick(func() { launch(ap, OpenPane) })
			m.Item(L.OpenBeside()).OnClick(func() { launch(ap, OpenSplit) })
			if runtime.GOOS == "windows" {
				m.Separator()
				m.Item(L.CreateShortcut()).OnClick(func() { go a.createShortcut(p, ap) })
			}
		})
		dir := ui.Column
		if list {
			dir = ui.Row
		}
		dir().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			if bmp := a.appIconFor(ap.IconPath); bmp != nil {
				ui.Image(bmp).Style(s.Width(iconSize), s.Height(iconSize), s.Radius(radiusMD))
			} else {
				ui.Box().Style(s.Width(iconSize), s.Height(iconSize), s.Background(k.brandSoft), s.Radius(radiusLG), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
					ui.Text(appInitial(label)).Style(s.FontWeight(s.Bold), s.FontSize(sizeHeading), s.TextColor(k.brandSoftText))
				})
			}
			ui.Text(label).Style(s.SingleLine(true), s.FontSize(sizeSmall), s.MinWidth(0), s.Shrink(1))
		})
		if favorite && !shelf {
			ui.Text("★").Style(s.Position(s.Absolute), s.Top(2), s.Right(4), s.TextColor(k.brandSoftText))
		}
		if running[ap.Package] {
			ui.Box().Style(s.Position(s.Absolute), s.Bottom(1), s.Width(16), s.Height(3), s.Radius(2), s.Background(k.brand))
		}
	}).CellSize(width, height).ItemLabel(func(ap adb.AppEntry) string { return ap.Label }).OnActivate(func(ap adb.AppEntry) { launch(ap, OpenDefault) })
	if reorder {
		grid.Reorder(func(rows []int, to int) {
			items := ui.MoveItems(slices.Clone(apps), rows, to)
			a.update(func() {
				lib := a.prefs.Libraries[p.hash]
				lib.Favorites = nil
				for _, ap := range items {
					lib.Favorites = append(lib.Favorites, ap.Package)
				}
				a.storeLibraryLocked(p.hash, lib)
			})
			a.refreshTray()
		})
	}
	return grid.Style(s.Padding(0), s.Gap(4)).Element
}

// shortcutID addresses one local phone and package without including either identifier in a link.
func shortcutID(hash, pkg string) string {
	sum := sha256.Sum256([]byte(hash + "\x00" + pkg))
	return fmt.Sprintf("%x", sum[:16])
}

// OpenShortcut resolves a requested app only against live launcher entries. Stale links never pick a different phone.
func (a *App) OpenShortcut(args []string) {
	for _, arg := range args {
		if key, ok := strings.CutPrefix(arg, "--open-app="); ok && len(key) == 32 {
			if _, err := hex.DecodeString(key); err != nil {
				continue
			}
			key = strings.ToLower(key)
			a.mu.Lock()
			if a.shortcutExpiry != nil {
				a.shortcutExpiry.Stop()
			}
			a.shortcut = key
			a.shortcutExpiry = time.AfterFunc(30*time.Second, func() {
				a.update(func() {
					if a.shortcut == key {
						a.shortcut = ""
						a.deviceNotice = L.ShortcutOffline()
						a.shortcutExpiry = nil
					}
				})
			})
			a.mu.Unlock()
			a.followShortcut()
			return
		}
	}
}

// followShortcut consumes a pending launch once its device inventory has arrived.
func (a *App) followShortcut() {
	a.mu.Lock()
	id := a.shortcut
	a.mu.Unlock()
	if id == "" {
		return
	}
	for _, p := range a.launcherPhones() {
		for _, ap := range a.appsForDevice(p.hash) {
			if shortcutID(p.hash, ap.Package) != id {
				continue
			}
			a.mu.Lock()
			if a.shortcut != id {
				a.mu.Unlock()
				return
			}
			a.shortcut = ""
			if a.shortcutExpiry != nil {
				a.shortcutExpiry.Stop()
				a.shortcutExpiry = nil
			}
			a.mu.Unlock()
			a.runOnMain(func() { a.selectPhone(p.hash); a.launchSelected(p, ap, OpenWindow) })
			return
		}
	}
}
