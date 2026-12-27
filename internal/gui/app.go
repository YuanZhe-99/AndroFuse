// Package gui implements the MyGo native UI shell for AndroFuse across Windows desktop (x64/ARM64)
// and the Android Companion.
//
// Model changes are serialized by App.mu. Mounted windows consume them on their own event
// queue. Video presentation uses Window.Update independently of the main navigation tree.
package gui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/YuanZhe-99/MyGo-Helper/fsutil"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
	"github.com/YuanZhe-99/MyGo-UI/chrome"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/avbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/mcp"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/vm"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// Prefs stores persistent GUI preferences in stateDir/gui.json.
type Prefs struct {
	Libraries     map[string]appLibrary `json:"libraries,omitempty"`
	SelectedPhone string                `json:"selected_phone,omitempty"`
	Theme         string                `json:"theme,omitempty"`
	Language      string                `json:"language,omitempty"`
	Mesh          *MeshPrefs            `json:"mesh,omitempty"`
	// StreamsInWindow and AppsInWindow open DeX, phone screens and cameras, and app windows, in
	// their own windows instead of main-window panes (Settings › General).
	StreamsInWindow bool `json:"streams_in_window,omitempty"`
	AppsInWindow    bool `json:"apps_in_window,omitempty"`
	// SidebarRail folds the sidebar to a rail of icons.
	SidebarRail bool `json:"sidebar_rail,omitempty"`
	// NavLayout selects "sidebar" (default) or "top" (TopTabs bar) for the desktop shell.
	NavLayout string `json:"nav_layout,omitempty"`
	// HideOthersInNetworks hides discovered unpaired network/Wi-Fi phones on Home when true;
	// false (the default) surfaces newly discovered phones right away.
	HideOthersInNetworks bool `json:"hide_others_in_networks,omitempty"`
	// OthersInNetworks is kept for backward JSON compatibility.
	OthersInNetworks bool `json:"others_in_networks,omitempty"`
	HomeOnlineOnly   bool `json:"home_online_only,omitempty"`
	// TrayOnLogin starts in the tray when Windows opens AndroFuse at sign-in; CloseQuits quits
	// instead of staying in the tray when the main window closes.
	TrayOnLogin  *bool `json:"tray_on_login,omitempty"`
	CloseQuits   bool  `json:"close_quits,omitempty"`
	TrayToldOnce bool  `json:"tray_told_once,omitempty"`
	// Picture: MaxSize 0 follows the phone, else the longest side; MaxFPS 0 is 60; Codec "" is auto.
	MaxSize   int    `json:"max_size,omitempty"`
	MaxFPS    int    `json:"max_fps,omitempty"`
	Codec     string `json:"codec,omitempty"`
	MuteSound bool   `json:"mute_sound,omitempty"`
	// NoUSBHandoff turns off continuing a session over Enhanced mode (or, for a phone without it,
	// Wireless debugging) when USB is unplugged; NoCompanionOffer stops asking
	// to install the Companion on a first USB connection.
	NoUSBHandoff     bool `json:"no_usb_handoff,omitempty"`
	SecureWiFi       bool `json:"secure_wifi,omitempty"`
	NoCompanionOffer bool `json:"no_companion_offer,omitempty"`
	FrontCamera      bool `json:"front_camera,omitempty"`
	// Updates: NoDailyCheck stops the daily check; AutoInstall is "", "idle" or "night".
	NoDailyCheck bool   `json:"no_daily_check,omitempty"`
	AutoInstall  string `json:"auto_install,omitempty"`
	// AssistantAllow lists the local assistant's tools that run without asking each time.
	AssistantAllow []string `json:"assistant_allow,omitempty"`
}

// firstConnect is the card for a phone connected over USB for the first time.
type firstConnect struct {
	Hash, Serial, Name string
	Install, Join      bool
}

// approval is a local assistant's request waiting for the user (a card above the panes).
type approval struct {
	ID, Title, Detail string
	answer            chan bool
}

// App holds the state of the AndroFuse UI shell.
type App struct {
	sharing       map[string]sharingState
	shareSequence uint64
	views         viewSet
	mu            sync.Mutex
	profile       string
	stateDir      string
	prefs         Prefs
	window        *mygo.Window
	tray          *Tray

	page           string
	launcherQuery  string
	shortcut       string
	shortcutExpiry *time.Timer
	toastContext   *ui.Context // mounted main window only
	showRecent     bool
	probing        bool
	diag           HostDiagnostics
	diagReady      bool
	settingsTarget string
	quitting       bool
	networkCancel  context.CancelFunc
	networkWorkers sync.WaitGroup
	networkLife    sync.Mutex
	desktop        desktopLifetime
	routeChanges   sync.Mutex
	discoverySeq   uint64
	meshEpoch      map[string]uint64
	cardWork       map[string]cardWork // per phone card: what runs, or why it failed (setCardWork)
	// compInstalled is what the last check found of each phone's Companion (syncCompanion).
	compInstalled map[string]compInstall

	rt              guiRuntime
	scanningDevices bool
	devices         []DiscoveredDevice
	mdnsServices    []adb.MDNSService
	deviceNotice    string
	appIcons        map[string]*ui.Bitmap
	cachedApps      map[string][]adb.AppEntry
	appsFetch       map[string]appsFetchState // how fetching each phone's app list is going, by HardwareHash
	dexRoutes       map[string]dex.RoutePreference
	vmStatus        vm.Status

	compConnected   bool
	compHash        string // HardwareHash of the phone whose Companion is connected
	compStatus      companion.DeviceStatus
	peerStatus      map[string]companion.DeviceStatus
	compNotice      string
	pairingCode     string // the code to check on the phone while a pairing waits
	pairingModel    string
	pairingCancel   context.CancelFunc
	firstConnect    *firstConnect
	mcpStatus       mcp.Status
	mcpAllowLaunch  bool
	mcpNotice       string
	approvals       []approval
	cameraBridgeURL string
	vcamCap         avbridge.VirtualCameraCapability
	micUplinkActive bool
	micUplinkNotice string
	customAPK       string // a Companion installer the user chose (ChooseCompanionAPK)
	errs            errLog // recent failures in full, for Save logs

	adbMissing    bool            // no local adb executable was found
	adbInstalling bool            // downloading/extracting official platform-tools
	adbInstallPct int             // download percentage 0..100
	adbInstallErr string          // user-facing error if download failed
	adbAuthNeeded map[string]bool // paired phones needing Wireless debugging pairing before silent bootstrap

	sessions      map[string]*SessionWindow
	openingApps   map[appLaunch]bool
	companionSeen map[string]time.Time // Last authenticated health response, including LAN-only phones.
	independent   map[string]time.Time // Last verified screen service reached without ADB.
	remembered    []RememberedDevice   // devices.json
	split         *paneSplit           // two docked sessions shown together (pageSplit)
	connect       connectFlow          // manual / advanced wireless address flow
	addWizard     addWizardState       // "+ Add a phone" guided modal state
	activate      activateState        // "Activate Enhanced mode" guided modal state
	pendingOpen   *pendingOpen
	netViews      map[string]netView     // joined networks' state, by network ID
	assistantSnap mesh.AssistantSnapshot // latest EasyTier MyGo App Network Assistant snapshot
	peerDiscSnap  peerdisc.Snapshot      // latest unified Channel 1/2/3 peer discovery snapshot
	localLANAddrs []string               // proxy-clean local LAN IPv4 addresses from netaddr
	netForm       *netForm               // Settings › Network's Add / Edit form while open
	netFormErr    string
	netSaving     bool
	renaming      string // HardwareHash whose Rename editor is open
	renameText    string

	settingsOpen  bool
	settingsPage  string
	settingsQuery string
	searchOpen    bool
	searchQuery   string
	picker        pickerState
	update_       updateState
	techOpen      bool // Diagnostics › Technical details
	openAtLogin   bool // Windows starts AndroFuse at sign-in (read once at Start; the call waits on the main thread)
}

// DefaultStateDir returns the per-user state directory for AndroFuse.
func DefaultStateDir(profile string) (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := "AndroFuse"
	if profile != "" {
		dir += "-" + profile
	}
	return filepath.Join(base, dir), nil
}

// ApplyTheme applies "system", "light", or "dark" to the MyGo application theme.
func ApplyTheme(theme string) {
	switch theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// New constructs an App state container and loads saved preferences.
func New(profile, stateDir string) *App {
	a := &App{
		profile:       profile,
		stateDir:      stateDir,
		prefs:         Prefs{Theme: "system", AppsInWindow: true},
		page:          pageHome,
		appIcons:      make(map[string]*ui.Bitmap),
		cachedApps:    make(map[string][]adb.AppEntry),
		appsFetch:     make(map[string]appsFetchState),
		peerStatus:    make(map[string]companion.DeviceStatus),
		dexRoutes:     make(map[string]dex.RoutePreference),
		adbAuthNeeded: make(map[string]bool),
		vcamCap:       avbridge.ProbeVirtualCamera(),
		sessions:      make(map[string]*SessionWindow),
		netViews:      make(map[string]netView),
	}
	a.loadPrefs()
	if runtime.GOOS == "android" {
		a.ensureAndroidHost()
		return a
	}
	a.loadDevices()
	a.migrateMeshLocked()

	return a
}

// ThemePref returns the saved appearance preference.
func (a *App) ThemePref() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.Theme
}

// LanguagePref returns the saved BCP 47 language preference, or "" for system.
func (a *App) LanguagePref() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.Language
}

// isTopTabs reports whether the desktop shell is configured to use the TopTabs bar layout.
func (a *App) isTopTabs() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.NavLayout == "top"
}

// setNavLayout persists the desktop navigation layout ("sidebar" or "top") and refreshes views.
func (a *App) setNavLayout(layout string) {
	if layout != "top" {
		layout = "sidebar"
	}
	a.update(func() {
		a.prefs.NavLayout = layout
		a.savePrefs()
	})
}

// effectiveNavLayout resolves the active chrome.DesktopShell layout for window width winW.
func (a *App) effectiveNavLayout(winW float32) chrome.Layout {
	a.mu.Lock()
	navLayout := a.prefs.NavLayout
	rail := a.prefs.SidebarRail
	a.mu.Unlock()
	if navLayout == "top" {
		return chrome.TopTabs
	}
	if rail || winW < railBreak {
		return chrome.Rail
	}
	return chrome.Sidebar
}

// StartInTray reports whether AndroFuse was opened at Windows sign-in and should show only its
// tray icon (Settings › General › Start and close).
func (a *App) StartInTray() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return mygo.App.WasOpenedAtLogin() && (a.prefs.TrayOnLogin == nil || *a.prefs.TrayOnLogin)
}

// SetTray stores the active desktop tray handle.
func (a *App) SetTray(t *Tray) {
	a.mu.Lock()
	a.tray = t
	a.mu.Unlock()
}

// Start kicks off the host check, the device scan, the joined networks and the update check.
// Notes: Strictly desktop-only; on Android all Companion networking, EasyTier MyGo service
// registration, and power lifecycle belong exclusively to internal/androidhost.Host.
func (a *App) Start() {
	a.startForOS(runtime.GOOS)
}

func (a *App) startForOS(goos string) {
	if goos == "android" {
		return
	}
	a.mu.Lock()
	if len(a.remembered) == 0 && len(a.devices) == 0 && isAppsPage(a.page) {
		a.page = pagePhones
	}
	a.mu.Unlock()
	go func() {
		on := mygo.App.OpenAtLogin()
		a.update(func() { a.openAtLogin = on })
	}()
	host, _ := os.Hostname()
	companion.SetClient(a.deviceID(), host)
	companion.SetLocalEndpointsProvider(a.advertisedLocalEndpoints)
	a.observeDesktopPower()
	a.startNetworkWorkers()
}

// Focus creates (when closed to tray) or raises the main application window.
func (a *App) Focus() {
	a.mu.Lock()
	w := a.window
	a.mu.Unlock()
	if w == nil {
		w = a.openMainWindow()
	}
	w.Show()
	if w.IsMinimized() {
		w.Restore()
	}
	w.Focus()
}

// RefreshChrome updates window metadata and the tray when the active locale changes.
func (a *App) RefreshChrome() {
	if runtime.GOOS == "android" {
		a.rt.coreMu.Lock()
		h := a.rt.androidHost
		a.rt.coreMu.Unlock()
		if h != nil {
			h.RefreshLanguage()
		}
		return
	}
	a.mu.Lock()
	w := a.window
	a.mu.Unlock()
	if w != nil {
		w.SetTitle(L.AppName())
	}
	a.refreshTray()
	a.refreshViews()
	for _, sw := range a.sessionsSorted() {
		sw.stageViews.refresh()
		sw.mu.Lock()
		win, mode := sw.win, sw.spec.Mode
		sw.mu.Unlock()
		if win != nil && mode != SessionModeApp {
			win.SetTitle(a.sessionPhone(sw) + " · " + sw.kindWord() + " · " + sw.transportWord())
		}
	}
}

// Quit tears down active streaming sessions and tunnels and exits cleanly (INV-03).
func (a *App) Quit() {
	a.mu.Lock()
	if a.quitting {
		a.mu.Unlock()
		return
	}
	a.quitting = true
	for _, st := range a.sharing {
		st.stopRequest()
		st.stopNotifications()
	}
	clear(a.sharing)
	if a.shortcutExpiry != nil {
		a.shortcutExpiry.Stop()
	}
	a.mu.Unlock()
	a.shutdownRuntime()
	mygo.App.Quit()
}

// RefreshDiagnostics probes host hardware/driver capabilities off the UI thread.
func (a *App) RefreshDiagnostics() {
	a.mu.Lock()
	if a.probing {
		a.mu.Unlock()
		return
	}
	a.probing = true
	a.mu.Unlock()

	go func() {
		res := a.hostDiagnostics()
		a.update(func() {
			a.diag = res
			a.diagReady = true
			a.probing = false
		})
	}()
}

// PrepareHiddenWindow mounts the desktop event queue without flashing a login window.
func (a *App) PrepareHiddenWindow() {
	if a.mainWindow() != nil {
		return
	}
	a.openMainWindow()
}

// mainWindowOptions defers the first desktop frame until Focus shows the
// configured window. Reading visibility can otherwise force an early frame.
func (a *App) mainWindowOptions() mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Hidden:    runtime.GOOS != "android",
		Title:     L.AppName(),
		Width:     mainDefW,
		Height:    mainDefH,
		MinWidth:  mainMinW,
		MinHeight: mainMinH,
		StateKey:  "main",
		Content:   ui.View(a.view),
	}
	if runtime.GOOS == "windows" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
		opts.TitleBarHeight = int(paneMargin + paneHeaderH)
		opts.HideWindowButtons = true
		opts.Vibrancy = mygo.VibrancyMica
	}
	return opts
}

// openMainWindow publishes the window before any lifecycle observer queries
// its visibility. Normal launch and start-in-tray use the same ordering.
func (a *App) openMainWindow() *mygo.Window {
	w := mygo.NewWindow(a.mainWindowOptions())
	a.update(func() { a.window = w })
	if runtime.GOOS != "android" {
		a.observeDesktopWindow(w)
	}
	if runtime.GOOS == "windows" {
		w.OnFileDrop(func(e *mygo.FileDropEvent) { a.stageFiles(e.Paths) })
	}
	w.OnClose(func(ev *mygo.CloseEvent) {
		a.mu.Lock()
		quitting := a.quitting
		hasTray := a.tray != nil
		closeQuits := a.prefs.CloseQuits
		told := a.prefs.TrayToldOnce
		a.mu.Unlock()
		if !quitting && closeQuits {
			go a.Quit()
			ev.PreventDefault()
			return
		}
		if !quitting && hasTray && runtime.GOOS != "android" {
			ev.PreventDefault()
			w.Hide()
			if !told {
				a.mu.Lock()
				a.prefs.TrayToldOnce = true
				a.savePrefs()
				a.mu.Unlock()
				_ = mygo.NewNotification(mygo.NotificationOptions{Title: L.AppName(), Body: L.TrayStillRunning()}).Show()
			}
			return
		}
		a.mu.Lock()
		if a.window == w {
			a.window = nil
		}
		a.mu.Unlock()
	})
	return w
}

func (a *App) update(fn func()) {
	a.mu.Lock()
	fn()
	a.desktopChangedLocked()
	a.mu.Unlock()
	a.refreshViews()
}

func (a *App) loadPrefs() {
	if a.stateDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(a.stateDir, "gui.json"))
	if err != nil {
		return
	}
	var p Prefs
	if err := json.Unmarshal(raw, &p); err == nil {
		a.prefs = p
	}
}

func (a *App) savePrefs() {
	if a.stateDir == "" {
		return
	}
	_ = os.MkdirAll(a.stateDir, 0o755)
	raw, err := json.MarshalIndent(a.prefs, "", "  ")
	if err != nil {
		return
	}
	_ = fsutil.WriteFileAtomic(filepath.Join(a.stateDir, "gui.json"), raw, 0600)
}

func (a *App) appIconFor(iconPath string) *ui.Bitmap {
	if iconPath == "" {
		return nil
	}
	a.mu.Lock()
	bmp := a.appIcons[iconPath]
	a.mu.Unlock()
	return bmp
}

func appInitial(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(label)
	if r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}
