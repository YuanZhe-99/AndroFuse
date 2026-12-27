package gui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/androidhost"
	"github.com/YuanZhe-99/AndroFuse/internal/avbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/lease"
	"github.com/YuanZhe-99/AndroFuse/internal/mcp"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
	"github.com/YuanZhe-99/AndroFuse/internal/vm"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// DiscoveredDevice holds inspected metadata, collapsed transports (INV-02),
// DeX routing capabilities (INV-06), and user-0 launchable apps for one physical device.
type DiscoveredDevice struct {
	HardwareHash string
	Target       adb.Device
	Transports   []adb.Device
	Profile      adb.DeviceProfile
	DexProbe     dex.ProbeReport
	TruthDeX     dex.TruthVerdict
	Route        dex.RoutePlan
	Apps         []adb.AppEntry
	Probed       bool
	ProbeErr     string
	// RememberedName is the remembered phone's own name when it could not be probed this time.
	RememberedName string
}

// EncoderHeadroom computes hardware encoder stream usage vs probed limit (`INV-01`).
//
// Notes: Defaults to 4 concurrent streams when a device XML omits `concurrent-instances`.
func EncoderHeadroom(prof adb.DeviceProfile, activeStreams int) (used, limit int, atLimit, nearLimit bool) {
	limit = prof.AVCEncoderMax
	if limit <= 0 {
		limit = 4
	}
	if activeStreams < 0 {
		activeStreams = 0
	}
	used = activeStreams
	atLimit = used >= limit
	nearLimit = !atLimit && used >= limit-1
	return used, limit, atLimit, nearLimit
}

// ActiveSessionSummary describes an open SessionWindow for the dashboard strip.
type ActiveSessionSummary struct {
	ID           string
	Title        string
	Transport    string
	BackendLabel string
	Resolution   string
	MeasuredFPS  float64
}

type guiRuntime struct {
	coreMu                 sync.Mutex
	coreLib                *core.Lib
	adbClient              *adb.Client
	leaseStore             *lease.Store
	vmMgr                  *vm.Manager
	androidHost            *androidhost.Host
	mcpServer              *mcp.Server
	meshMgr                *mesh.Manager
	meshChanges            map[string]chan struct{}         // serialized instance changes, guarded by coreMu
	meshCfgs               map[string]mesh.Config           // the running networks by instance, with secrets and forwards, for handing one to a paired phone
	assistantClient        *bridge.Client                   // optional custom/test bridge client
	assistantArb           *arbitrator.Arbitrator           // duplicate-network arbitrator (3s disconnect debounce)
	bridgeMgr              *bridge.Manager                  // zero-polling event-driven OpWatch hub lifecycle manager
	assistantFwd           *mesh.BridgeForwarder            // reusable loopback TCP forwarders for userspace / Tailscale / EasyTier MyGo overlay targets
	peerDisc               *peerdisc.Engine                 // unified Channel 1/2/3 NodeID discovery & on-demand resolver
	lanConfig              *landisc.Config                  // optional Channel 3 landisc override (tests)
	lanRefreshing          atomic.Bool                      // coalesces concurrent on-demand Channel 3 LAN queries
	sessionActivityRelease func()                           // holds AcquireActivity("androfuse-session") strictly while len(a.sessions) > 0
	lastDelegated          map[string]arbitrator.Evaluation // latest duplicate-network arbitration evaluations
	presentNet             map[string]bool                  // paired phones seen in overlay networks at last event
	lastNetRoutes          map[string]string                // per-phone overlay route signature to detect shifts promptly
	tunnels                map[string]context.CancelFunc    // Wireless debugging tunnels through each phone's Companion, by HardwareHash
	tunnelTried            map[string]time.Time             // last automatic tunnel attempt per phone
	tunnelAddrs            map[string]string                // each tunnel's loopback adb address, by HardwareHash
	portScanTried          map[string]time.Time             // last Wireless debugging port-range scan per phone
	maintTried             map[string]time.Time             // last automatic APK/daemon self-heal attempt per phone
	localAPKPath           string
	localAPKHash           string
	synced                 map[string]bool // phones whose Companion was checked since they came online (syncCompanions)
	micUplink              *avbridge.UplinkBridge
	micUplinkCancel        context.CancelFunc
	recoverRan             bool
	adbWork                context.Context    // parent of background adb work, cancelled before an update installs
	adbWorkCancel          context.CancelFunc // cancels adbWork
	updating               atomic.Bool        // an update is installing: no new adb work may start
}

// errUpdateInProgress is ensureADBAndLeases' answer while an update installs, so no adb server
// restarts from the install directory the updater is replacing.
var errUpdateInProgress = errors.New("an AndroFuse update is being installed")

// adbWorkContext returns a context for background adb work that InstallUpdate can cancel
// (cancelADBWork), bounded by timeout.
func (a *App) adbWorkContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	a.rt.coreMu.Lock()
	if a.rt.adbWork == nil {
		a.rt.adbWork, a.rt.adbWorkCancel = context.WithCancel(context.Background())
	}
	parent := a.rt.adbWork
	a.rt.coreMu.Unlock()
	return context.WithTimeout(parent, timeout)
}

// cancelADBWork cancels every context adbWorkContext handed out so far.
func (a *App) cancelADBWork() {
	a.rt.coreMu.Lock()
	if a.rt.adbWorkCancel != nil {
		a.rt.adbWorkCancel()
	}
	a.rt.adbWork, a.rt.adbWorkCancel = context.WithCancel(context.Background())
	a.rt.coreMu.Unlock()
}

// ensureAndroidHost constructs the process host before any window or native event can use it.
func (a *App) ensureAndroidHost() *androidhost.Host {
	a.rt.coreMu.Lock()
	if a.rt.androidHost == nil {
		a.rt.androidHost = androidhost.New(a.stateDir, nil)
		a.rt.androidHost.SetLanguageHooks(a.LanguagePref, a.setLanguage)
	}
	h := a.rt.androidHost
	a.rt.coreMu.Unlock()
	return h
}

// StartCompanion runs once on MyGo readiness, including service-only process creation.
// The first visible Activity mounts the window even if Go started in the background.
func (a *App) StartCompanion() {
	h := a.ensureAndroidHost()
	mygo.App.OnDidBecomeActive(func() { go h.RefreshBattery() })
	go h.StartAndroid(func() { mygo.RunOnMain(a.Focus) })
}

// HandleURL handles `androfuse://` deep links. On Android, `androfuse://pair` (opened over adb by
// a desktop installing the Companion) starts the Companion service so that desktop can request
// pairing; the link carries no secret, and pairing still needs the phone user's consent.
func (a *App) HandleURL(u string) {
	if runtime.GOOS != "android" || !strings.HasPrefix(u, "androfuse://pair") {
		return
	}
	go func() { _ = a.ensureAndroidHost().StartPairing() }()
}

// ContinueCompanionApp asks Companion for the active foreground app and launches it in an Independent App Window.
func (a *App) ContinueCompanionApp() {
	phone, ok := a.currentPhone()
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		d, err := a.reachDaemon(ctx, phone.hash)
		if err != nil {
			a.update(func() { a.compNotice = a.failed(L.FailCompanion(), err) })
			return
		}
		defer d.close()
		res, err := d.c.RequestContinuity(ctx, "handoff_to_pc", "")
		if err != nil {
			a.update(func() { a.compNotice = a.failed(L.FailCompanion(), err) })
			return
		}
		if res.Package == "" {
			return
		}
		ap := adb.AppEntry{Package: res.Package, Label: res.Package, Resizeable: true}
		if cached, ok := a.findCachedApp(phone.hash, res.Package); ok {
			ap = cached
		}
		a.runOnMain(func() { a.launchSelected(phone, ap, OpenDefault) })
	}()
}

// RunCompanionDisplayGuard invokes orphan display cleanup on the connected Companion APK (`INV-03`).
func (a *App) RunCompanionDisplayGuard() {
	phone, ok := a.currentPhone()
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		d, err := a.reachDaemon(ctx, phone.hash)
		if err != nil {
			a.update(func() { a.compNotice = a.failed(L.FailCompanion(), err) })
			return
		}
		defer d.close()
		res, err := d.c.RunDisplayGuard(ctx)
		if err != nil {
			a.update(func() { a.compNotice = a.failed(L.FailCompanion(), err) })
			return
		}
		a.update(func() { a.compNotice = res.Message })
	}()
}

// vmStatusEqual reports whether two built-in Android VM status snapshots are identical so periodic
// refreshes skip redrawing when nothing changed.
func vmStatusEqual(x, y vm.Status) bool {
	return x.State == y.State &&
		x.NativeABI == y.NativeABI &&
		x.SystemImagePkg == y.SystemImagePkg &&
		x.VMRoot == y.VMRoot &&
		x.AVDName == y.AVDName &&
		slices.Equal(x.AvailableAVDs, y.AvailableAVDs) &&
		x.RunningSerial == y.RunningSerial &&
		x.UsingHostSDK == y.UsingHostSDK &&
		x.StorageBytes == y.StorageBytes &&
		x.ProgressPct == y.ProgressPct &&
		x.ProgressMsg == y.ProgressMsg &&
		x.LastError == y.LastError
}

func (a *App) setVMStatus(st vm.Status) {
	a.mu.Lock()
	changed := !vmStatusEqual(a.vmStatus, st)
	a.vmStatus = st
	a.mu.Unlock()
	if changed {
		a.refreshViews()
	}
}

func (a *App) ensureVMManager() *vm.Manager {
	a.rt.coreMu.Lock()
	if a.rt.vmMgr != nil {
		m := a.rt.vmMgr
		a.rt.coreMu.Unlock()
		return m
	}
	client := a.rt.adbClient
	if client == nil {
		if c, err := adb.FindClient(); err == nil {
			a.rt.adbClient = c
			client = c
		}
	}
	m := vm.NewManager(vm.DefaultVMRoot(), client, a.setVMStatus)
	a.rt.vmMgr = m
	a.rt.coreMu.Unlock()
	return m
}

// RefreshVMStatus inspects installed and running built-in Android VMs off the UI thread.
func (a *App) RefreshVMStatus() {
	go func() {
		mgr := a.ensureVMManager()
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		st := mgr.Status(ctx)
		cancel()
		a.setVMStatus(st)
	}()
}

// ProvisionVM downloads and provisions a native-ABI Android VM into `%LOCALAPPDATA%\AndroFuse\vm`.
func (a *App) ProvisionVM() {
	go func() {
		mgr := a.ensureVMManager()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if err := mgr.Provision(ctx, vm.DefaultAVDName); err != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailVM(), err) })
			return
		}
		a.RefreshVMStatus()
	}()
}

// StartVM boots the built-in Android VM headlessly (`-no-window`) and refreshes Devices when online.
func (a *App) StartVM(avdName string) {
	a.update(func() { a.deviceNotice = "" })
	go func() {
		mgr := a.ensureVMManager()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := mgr.Start(ctx, avdName); err != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailVM(), err) })
			return
		}
		a.RefreshDevices()
	}()
}

// StopVM gracefully shuts down the running built-in Android VM (`adb emu kill`).
func (a *App) StopVM() {
	go func() {
		mgr := a.ensureVMManager()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := mgr.Stop(ctx); err != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailVM(), err) })
			return
		}
		a.RefreshDevices()
	}()
}

// DeleteManagedVM removes the managed built-in VM directory after stopping any active instance.
func (a *App) DeleteManagedVM() {
	go func() {
		mgr := a.ensureVMManager()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := mgr.DeleteManaged(ctx); err != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailVM(), err) })
			return
		}
		a.RefreshDevices()
	}()
}

func (a *App) ensureCoreLocked() (*core.Lib, error) {
	if a.rt.coreLib != nil {
		return a.rt.coreLib, nil
	}
	libPath := locateCoreLibrary()
	if libPath == "" {
		return nil, fmt.Errorf("%s", L.DiagCoreMissing())
	}
	lib, err := core.Open(libPath)
	if err != nil {
		return nil, err
	}
	if _, err := lib.Start(core.Config{
		Version:  version.Version,
		StateDir: a.stateDir,
		Profile:  a.profile,
	}); err != nil {
		return nil, err
	}
	a.rt.coreLib = lib
	return lib, nil
}

func (a *App) ensureADBAndLeases() (*adb.Client, *lease.Store, error) {
	if a.rt.updating.Load() {
		return nil, nil, errUpdateInProgress
	}
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()

	if a.rt.adbClient == nil {
		c, err := adb.FindClient()
		if err != nil {
			return nil, nil, err
		}
		a.rt.adbClient = c
	}
	if a.rt.leaseStore == nil && a.stateDir != "" {
		st, err := lease.Open(filepath.Join(a.stateDir, "leases.json"))
		if err == nil {
			a.rt.leaseStore = st
		}
	}
	return a.rt.adbClient, a.rt.leaseStore, nil
}

// InstallADB downloads official Google platform-tools into adb.DefaultPlatformToolsDir() when adb
// is missing on the machine, reporting progress to Home and Settings › About and updates.
// Side effects: HTTPS GET to dl.google.com, refreshes diagnostics and devices on completion.
func (a *App) InstallADB() {
	a.mu.Lock()
	if a.adbInstalling {
		a.mu.Unlock()
		return
	}
	a.adbInstalling = true
	a.adbInstallPct = 0
	a.adbInstallErr = ""
	a.mu.Unlock()
	a.update(func() {})

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		cl, err := adb.InstallPlatformTools(ctx, adb.DefaultPlatformToolsDir(), func(pct int) {
			a.update(func() { a.adbInstallPct = pct })
		})
		if err != nil {
			a.update(func() {
				a.adbInstalling = false
				a.adbMissing = true
				a.adbInstallErr = a.failed(L.ADBDownloadFailedTitle(), err)
			})
			return
		}
		a.rt.coreMu.Lock()
		a.rt.adbClient = cl
		a.rt.coreMu.Unlock()
		a.update(func() {
			a.adbInstalling = false
			a.adbInstallPct = 100
			a.adbMissing = false
			a.adbInstallErr = ""
			a.deviceNotice = ""
		})
		a.RefreshDiagnostics()
		a.RefreshDevices()
	}()
}

func (a *App) recoverStaleLeases(ctx context.Context, client *adb.Client, store *lease.Store, devs []adb.Device) {
	if client == nil || store == nil {
		return
	}
	stale := store.List()
	if len(stale) == 0 {
		return
	}
	byHash := make(map[string]adb.Device, len(devs))
	for _, d := range devs {
		if d.State == "device" {
			byHash[d.DeviceHash] = d
		}
	}
	// Once cleanup begins, hiding the launcher must not drop an unprocessed lease.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	for _, l := range stale {
		if cleanup.Err() != nil {
			return
		}
		dev, ok := byHash[l.DeviceHash]
		if ok {
			if l.ForwardPort > 0 {
				_ = client.RemoveForward(cleanup, dev.Serial, l.ForwardPort)
			}
			if l.Kind == lease.KindNativeDeX {
				_ = dex.Recover(cleanup, client, dev.Serial)
			}
		}
		if cleanup.Err() != nil {
			return
		}
		_ = store.Release(l.SessionID)
	}
}

func (a *App) dexRoutePref(hwHash string) dex.RoutePreference {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dexRoutes != nil {
		if pref, ok := a.dexRoutes[hwHash]; ok && pref != "" {
			return pref
		}
	}
	return dex.RouteAuto
}

func (a *App) setDexRoutePref(hwHash string, pref dex.RoutePreference) {
	if hwHash == "" {
		return
	}
	a.mu.Lock()
	if a.dexRoutes == nil {
		a.dexRoutes = make(map[string]dex.RoutePreference)
	}
	a.dexRoutes[hwHash] = pref
	for i := range a.devices {
		if a.devices[i].HardwareHash == hwHash {
			d := &a.devices[i]
			d.Route = dex.SelectRoute(d.Profile, d.DexProbe, d.Target.Transport, pref)
		}
	}
	a.mu.Unlock()
	a.refreshViews()
}

func (a *App) activeStreamCountFor(hwHash string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if hwHash == "" {
		return len(a.sessions)
	}
	n := 0
	for _, sw := range a.sessions {
		sw.mu.Lock()
		match := sw.spec.DeviceKey == hwHash
		sw.mu.Unlock()
		if match {
			n++
		}
	}
	return n
}

// findLiveTransportFor finds an online ADB transport matching hardwareHash,
// preferring an alternate transport whose Serial differs from excludeSerial (`INV-02`).
func (a *App) findLiveTransportFor(ctx context.Context, client *adb.Client, hardwareHash, excludeSerial string) (adb.Device, bool) {
	if client == nil || hardwareHash == "" {
		return adb.Device{}, false
	}
	devs, err := client.Devices(ctx)
	if err != nil {
		return adb.Device{}, false
	}

	known := make(map[string]string)
	a.mu.Lock()
	for _, dev := range a.devices {
		for _, tr := range dev.Transports {
			known[tr.Serial] = dev.HardwareHash
		}
		if dev.Target.Serial != "" {
			known[dev.Target.Serial] = dev.HardwareHash
		}
	}
	a.mu.Unlock()

	var altCands []adb.Device
	var sameCands []adb.Device
	for _, d := range devs {
		if d.State != "device" {
			continue
		}
		match := d.DeviceHash == hardwareHash
		if !match {
			if hw, ok := known[d.Serial]; ok {
				match = hw == hardwareHash
			} else {
				pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
				prof, pErr := client.ProbeDevice(pCtx, d.Serial)
				cancel()
				if pErr == nil && (prof.HardwareHash == hardwareHash || prof.DeviceHash == hardwareHash) {
					match = true
				}
			}
		}
		if !match {
			continue
		}
		if d.Serial != excludeSerial {
			altCands = append(altCands, d)
		} else {
			sameCands = append(sameCands, d)
		}
	}
	if len(altCands) > 0 {
		best := altCands[0]
		for _, c := range altCands[1:] {
			if adb.TransportPriority(c.Transport) < adb.TransportPriority(best.Transport) {
				best = c
			}
		}
		return best, true
	}
	if len(sameCands) > 0 {
		return sameCands[0], true
	}
	return adb.Device{}, false
}

// connectWirelessFor connects the TLS Wireless Debugging endpoint that mDNS advertises for
// hardwareHash, so a session started over USB can hand off even when Wi-Fi ADB was never
// connected (`INV-02`).
// Returns: true when an endpoint for this phone accepted the connection.
// Notes: only the `adb-<ro.serialno>-…` instance of this phone is used, never other devices on
// the LAN, and only TLS endpoints (`INV-07`).
func (a *App) connectWirelessFor(ctx context.Context, client *adb.Client, hardwareHash string) bool {
	if client == nil || hardwareHash == "" || !a.mayUseWirelessADB(hardwareHash) {
		return false
	}
	svcs, err := client.MDNSServices(ctx)
	if err != nil {
		return false
	}
	for _, s := range svcs {
		if s.CanConnect && s.HardwareHash == hardwareHash {
			if _, err := client.ConnectTLS(ctx, s.Addr, false); err == nil {
				return true
			}
		}
	}
	return false
}

// RefreshDevices scans wired USB, TLS Wi-Fi ADB, Emulator, mDNS Wireless Debugging, and
// on-demand Channel 3 LAN mDNS (_mygo._tcp.local.) services, deduplicating multi-transport
// entries for the same physical device (`INV-02`).
func (a *App) RefreshDevices() {
	a.scanDevices(context.Background(), true)
}

// scanDevices keeps automatic scans inside their observation lifetime.
func (a *App) scanDevices(parent context.Context, async bool) {
	a.mu.Lock()
	if a.scanningDevices || a.desktop.sleeping || a.quitting || a.update_.Installing || parent.Err() != nil {
		a.mu.Unlock()
		return
	}
	a.scanningDevices = true
	parent, cancelScan := context.WithCancel(parent)
	done := make(chan struct{})
	a.desktop.scanCancel, a.desktop.scanDone = cancelScan, done
	a.mu.Unlock()
	a.refreshPeerDiscovery()
	a.RefreshVMStatus()
	a.update(func() {})

	scan := func() {
		defer close(done)
		defer cancelScan()
		defer a.update(func() {
			a.scanningDevices = false
			a.desktop.scanCancel, a.desktop.scanDone = nil, nil
		})
		client, store, err := a.ensureADBAndLeases()
		if parent.Err() != nil {
			return
		}
		if err != nil {
			if errors.Is(err, adb.ErrNotFound) {
				shouldInstall := false
				a.update(func() {
					a.adbMissing = true
					a.deviceNotice = ""
					if !a.adbInstalling && a.adbInstallErr == "" {
						shouldInstall = true
					}
				})
				if shouldInstall {
					a.InstallADB()
				}
				return
			}
			a.update(func() {
				a.deviceNotice = a.failed(L.FailDevices(), err)
			})
			return
		}
		a.update(func() {
			a.adbMissing = false
			a.adbInstallErr = ""
		})
		ctx, cancel := context.WithTimeout(parent, 25*time.Second)
		defer cancel()

		devs, dErr := client.Devices(ctx)
		svcs, _ := client.MDNSServices(ctx)
		if dErr == nil {
			rctx, rcancel := context.WithTimeout(ctx, 6*time.Second)
			reconn := a.reconnectRemembered(rctx, client, a.onlineHashes(devs), svcs)
			rcancel()
			if reconn {
				devs, dErr = client.Devices(ctx)
			}
		}
		if parent.Err() != nil {
			return
		}
		devs = dropDeadWireless(ctx, client, devs)

		a.rt.coreMu.Lock()
		if !a.rt.recoverRan && dErr == nil && ctx.Err() == nil {
			a.rt.recoverRan = true
			a.recoverStaleLeases(ctx, client, store, devs)
		}
		a.rt.coreMu.Unlock()

		profiles := make(map[string]adb.DeviceProfile, len(devs))
		probeErrs := make(map[string]string, len(devs))
		dead := map[string]bool{}
		for _, d := range devs {
			if parent.Err() != nil {
				return
			}
			if d.State != "device" {
				continue
			}
			prof, pErr := client.ProbeDevice(ctx, d.Serial)
			if pErr != nil && ctx.Err() == nil {
				prof, pErr = client.ProbeDevice(ctx, d.Serial) // a slow link across networks: once more
			}
			if pErr != nil && strings.Contains(d.Serial, ":") && d.Transport != adb.TransportEmulator {
				// A wireless connection that does not answer twice is one adb has not noticed is
				// gone (the phone left Wi-Fi): close it rather than list it as a phone.
				_ = client.Disconnect(ctx, d.Serial)
				dead[d.Serial] = true
				continue
			}
			if pErr != nil {
				probeErrs[d.Serial] = pErr.Error()
			} else {
				profiles[d.Serial] = prof
			}
		}

		devs = slices.DeleteFunc(devs, func(d adb.Device) bool { return dead[d.Serial] })
		unified := adb.MergeDevices(devs, profiles)
		inspected := make([]DiscoveredDevice, 0, len(unified))
		decodedIcons := make(map[string]*ui.Bitmap)
		for _, u := range unified {
			if parent.Err() != nil {
				return
			}
			d := u.Primary
			item := DiscoveredDevice{
				HardwareHash: u.HardwareHash,
				Target:       d,
				Transports:   u.Transports,
				Profile:      u.Profile,
				Probed:       u.Probed,
				ProbeErr:     probeErrs[d.Serial],
			}
			if !item.Probed {
				if hash, name := a.rememberedAt(d.Serial); hash != "" {
					item.HardwareHash, item.RememberedName = hash, name
				}
			}
			if d.State == "device" && item.Probed {
				if strings.EqualFold(item.Profile.Manufacturer, "samsung") && d.Transport != adb.TransportEmulator {
					pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
					rep, rErr := dex.PushAndProbe(pctx, client, d.Serial)
					pcancel()
					if rErr == nil {
						item.DexProbe = rep
						item.TruthDeX = dex.EvaluateTruth(item.Profile, rep, "AndroFuseDeX", dex.BackendADBLoopback)
					} else {
						item.TruthDeX = dex.EvaluateTruth(item.Profile, dex.ProbeReport{}, "", dex.BackendVirtualFallback)
					}
				} else {
					item.TruthDeX = dex.EvaluateTruth(item.Profile, dex.ProbeReport{}, "", dex.BackendVirtualFallback)
				}
				item.Route = dex.SelectRoute(item.Profile, item.DexProbe, d.Transport, a.dexRoutePref(u.HardwareHash))

				iconKey := u.HardwareHash
				if iconKey == "" {
					iconKey = d.DeviceHash
				}
				apps, icons, aErr := a.adbApps(ctx, client, d.Serial, iconKey)
				item.Apps = apps
				maps.Copy(decodedIcons, icons)
				a.noteAppsResult(iconKey, aErr, false)
			}
			inspected = append(inspected, item)
		}

		if parent.Err() != nil {
			return
		}
		a.rememberDevices(inspected, time.Now())
		notice := ""
		if dErr != nil {
			notice = a.failed(L.FailDevices(), dErr)
		}
		a.update(func() {
			a.devices = inspected
			// A phone that is online again drops the last failure its card showed.
			for _, d := range inspected {
				if w, ok := a.cardWork[d.HardwareHash]; ok && d.Target.State == "device" && w.Busy == "" && w.Note != L.AppNeedsUnlock() && w.Note != L.IsolationUnavailable() {
					delete(a.cardWork, d.HardwareHash)
				}
			}
			a.mdnsServices = svcs
			a.deviceNotice = notice
			if a.appIcons == nil {
				a.appIcons = make(map[string]*ui.Bitmap)
			}
			for path, bmp := range decodedIcons {
				a.appIcons[path] = bmp
			}
		})
		a.openPending(inspected)
		a.followShortcut()
		a.syncCompanions(inspected)
		a.refreshTray()
	}
	if async {
		go scan()
	} else {
		scan()
	}
}

// DisconnectWireless detaches an active wireless ADB target.
func (a *App) DisconnectWireless(serial string) {
	go func() {
		client, _, err := a.ensureADBAndLeases()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = client.Disconnect(ctx, serial)
		a.RefreshDevices()
	}()
}

// LaunchDeX opens an interactive native Samsung DeX window (or virtual desktop fallback if requested/non-Samsung).
func (a *App) LaunchDeX(d DiscoveredDevice, forceFallback bool, open OpenIn) {
	sp := a.streamPrefs()
	devKey := d.HardwareHash
	if devKey == "" {
		devKey = d.Target.DeviceHash
	}
	if used, limit, atLimit, _ := EncoderHeadroom(d.Profile, a.activeStreamCountFor(devKey)); atLimit {
		a.update(func() { a.deviceNotice = L.EncoderLimitReached(used, limit) })
		return
	}
	pref := a.dexRoutePref(devKey)
	route := dex.SelectRoute(d.Profile, d.DexProbe, d.Target.Transport, pref)
	useNative := !forceFallback && route.Backend == dex.BackendADBLoopback && route.IsGenuineDeX
	if a.preferCompanion(d, devKey) {
		a.launchRemoteDesktop(devKey, open, useNative)
		return
	}

	a.update(func() { a.deviceNotice = "" })
	go func() {
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), lErr) })
			return
		}
		client, store, aErr := a.ensureADBAndLeases()
		if aErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), aErr) })
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		tLabel := transportLabel(d.Target.Transport)
		wirelessADB := d.Target.Transport != adb.TransportUSB && d.Target.Transport != adb.TransportEmulator
		if useNative {
			dexSess, err := dex.StartNativeLoopback(ctx, client, store, d.Target.Serial, 1920, 1080, 160, 30)
			if err != nil {
				if wirelessADB && a.fallbackToCompanion(devKey, d.Target.Serial, SessionModeDeX, open) {
					return
				}
				a.update(func() { a.deviceNotice = a.failed(L.FailDeX(), err) })
				return
			}
			ready := dexSess.Ready()
			sid := newSessionID("dex")
			sw := newSessionWindow(a, SessionSpec{
				ID:           sid,
				DeviceKey:    devKey,
				Serial:       d.Target.Serial,
				Title:        fmt.Sprintf("%s · Samsung DeX (%s)", d.Profile.Model, tLabel),
				Mode:         SessionModeDeX,
				Open:         open,
				Transport:    tLabel,
				BackendLabel: route.Label,
				TargetSpec:   "1920×1080 @ 60 fps",
				IsDeX:        true,
				AllowResize:  true,
			})
			ap, _ := lib.OpenAudioPlayer(48000, 2)
			sw.attachAudio(ap)
			var vSess *scrcpy.Session
			vSess, err = scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
				SessionID:     sid + "-vid",
				Serial:        d.Target.Serial,
				DisplayID:     ready.DisplayID,
				MaxFPS:        sp.fps,
				CodecID:       sp.codec,
				VideoBitRate:  12_000_000,
				EnableControl: true,
				Audio:         sp.audio,
				InitialWidth:  uint32(ready.Width),
				InitialHeight: uint32(ready.Height),
				OnSession:     sw.onRemoteSession,
				OnDecoded:     sw.decoded,
				OnClipboard:   sw.OnDeviceClipboard,
				OnAudioPCM:    sw.PushAudioPCM,
			})
			if err != nil {
				if ap != nil {
					ap.Close()
				}
				dexSess.Stop()
				if wirelessADB && a.fallbackToCompanion(devKey, d.Target.Serial, SessionModeDeX, open) {
					return
				}
				a.update(func() { a.deviceNotice = a.failed(L.FailDeX(), err) })
				return
			}
			a.addSession(sw)
			a.runOnMain(func() { sw.attachScrcpy(vSess, dexSess, sessionDefW, sessionDefH) })
			return
		}

		// Honest Virtual Desktop Compatibility Mode (non-Samsung, Emulator, or explicit fallback, INV-06).
		sid := newSessionID("vdesk")
		fallbackVerdict := dex.EvaluateTruth(d.Profile, d.DexProbe, "", dex.BackendVirtualFallback)
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    devKey,
			Serial:       d.Target.Serial,
			Title:        fmt.Sprintf("%s · %s (%s)", d.Profile.Model, fallbackVerdict.Label, tLabel),
			Mode:         SessionModeDeXFallback,
			Open:         open,
			Transport:    tLabel,
			BackendLabel: fallbackVerdict.Label,
			TargetSpec:   "1600×900 @ 60 fps",
			IsDeX:        true,
			AllowResize:  true,
		})
		ap, _ := lib.OpenAudioPlayer(48000, 2)
		sw.attachAudio(ap)
		var vSess *scrcpy.Session
		vSess, err := scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
			SessionID:     sid,
			Serial:        d.Target.Serial,
			NewDisplay:    "1600x900/160",
			FlexDisplay:   true,
			MaxFPS:        sp.fps,
			CodecID:       sp.codec,
			VideoBitRate:  8_000_000,
			EnableControl: true,
			Audio:         sp.audio,
			InitialWidth:  1600,
			InitialHeight: 900,
			OnSession:     sw.onRemoteSession,
			OnDecoded:     sw.decoded,
			OnClipboard:   sw.OnDeviceClipboard,
			OnAudioPCM:    sw.PushAudioPCM,
		})
		if err != nil {
			if ap != nil {
				ap.Close()
			}
			if wirelessADB && a.fallbackToCompanion(devKey, d.Target.Serial, SessionModeDeXFallback, open) {
				return
			}
			a.update(func() { a.deviceNotice = a.failed(L.FailDeX(), err) })
			return
		}
		a.addSession(sw)
		a.runOnMain(func() { sw.attachScrcpy(vSess, nil, sessionDefW, sessionDefH) })
	}()
}

// LaunchMirror opens an interactive Phone Mirror window for Display 0.
func (a *App) LaunchMirror(d DiscoveredDevice, open OpenIn) {
	sp := a.streamPrefs()
	devKey := d.HardwareHash
	if devKey == "" {
		devKey = d.Target.DeviceHash
	}
	if used, limit, atLimit, _ := EncoderHeadroom(d.Profile, a.activeStreamCountFor(devKey)); atLimit {
		a.update(func() { a.deviceNotice = L.EncoderLimitReached(used, limit) })
		return
	}
	if a.preferCompanion(d, devKey) {
		a.LaunchCompanionMirror(devKey, open)
		return
	}
	a.update(func() { a.deviceNotice = "" })
	go func() {
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), lErr) })
			return
		}
		client, store, aErr := a.ensureADBAndLeases()
		if aErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), aErr) })
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		tLabel := transportLabel(d.Target.Transport)
		wirelessADB := d.Target.Transport != adb.TransportUSB && d.Target.Transport != adb.TransportEmulator
		sid := newSessionID("mirror")
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    devKey,
			Serial:       d.Target.Serial,
			Title:        fmt.Sprintf("%s · %s (%s)", d.Profile.Model, L.ModeMirrorTitle(), tLabel),
			Mode:         SessionModeMirror,
			Open:         open,
			Transport:    tLabel,
			BackendLabel: L.ModeMirrorTitle(),
			TargetSpec:   "Display 0 · 60 fps",
			ScreenOffCap: true,
		})
		ap, _ := lib.OpenAudioPlayer(48000, 2)
		sw.attachAudio(ap)
		var vSess *scrcpy.Session
		vSess, err := scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
			SessionID:     sid,
			Serial:        d.Target.Serial,
			DisplayID:     0,
			MaxSize:       sp.size,
			MaxFPS:        sp.fps,
			CodecID:       sp.codec,
			VideoBitRate:  8_000_000,
			EnableControl: true,
			Audio:         sp.audio,
			InitialWidth:  1080,
			InitialHeight: 1920,
			OnSession:     sw.onRemoteSession,
			OnDecoded:     sw.decoded,
			OnClipboard:   sw.OnDeviceClipboard,
			OnAudioPCM:    sw.PushAudioPCM,
		})
		if err != nil {
			if ap != nil {
				ap.Close()
			}
			if wirelessADB && a.fallbackToCompanion(devKey, d.Target.Serial, SessionModeMirror, open) {
				return
			}
			a.update(func() { a.deviceNotice = a.failed(L.FailScreen(), err) })
			return
		}
		a.addSession(sw)
		a.runOnMain(func() { sw.attachScrcpy(vSess, nil, mirrorDefW, mirrorDefH) })
	}()
}

// LaunchAppWindow opens a verified, resizable app display using the phone's current access level.
func (a *App) LaunchAppWindow(d DiscoveredDevice, app adb.AppEntry, open OpenIn) {
	sp := a.streamPrefs()
	pkg := strings.TrimSpace(app.Package)
	if pkg == "" {
		return
	}
	devKey := d.HardwareHash
	if devKey == "" {
		devKey = d.Target.DeviceHash
	}
	if used, limit, atLimit, _ := EncoderHeadroom(d.Profile, a.activeStreamCountFor(devKey)); atLimit {
		a.update(func() { a.deviceNotice = L.EncoderLimitReached(used, limit) })
		return
	}
	if a.preferCompanion(d, devKey) {
		a.LaunchDaemonAppWindow(devKey, app, open)
		return
	}
	finish := a.beginAppLaunch(devKey, pkg)
	if finish == nil {
		return
	}
	if app.Label == "" || app.Label == pkg || app.IconPath == "" {
		if cached, ok := a.findCachedApp(devKey, pkg); ok {
			if app.Label == "" || app.Label == pkg {
				app.Label = cached.Label
			}
			if app.IconPath == "" {
				app.IconPath = cached.IconPath
			}
		}
	}
	label := strings.TrimSpace(app.Label)
	if label == "" {
		label = pkg
	}
	icon := a.appIconFor(app.IconPath)
	if icon == nil {
		icon = a.appIconByPackage(devKey, pkg)
	}
	startArg := pkg
	w, h, disp := appSize(sp.size)
	a.update(func() { a.deviceNotice = "" })
	go func() {
		defer finish()
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), lErr) })
			return
		}
		client, store, aErr := a.ensureADBAndLeases()
		if aErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), aErr) })
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		tLabel := transportLabel(d.Target.Transport)
		wirelessADB := d.Target.Transport != adb.TransportUSB && d.Target.Transport != adb.TransportEmulator
		sid := newSessionID("app")
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    devKey,
			Serial:       d.Target.Serial,
			Title:        label,
			Mode:         SessionModeApp,
			Open:         open,
			Transport:    tLabel,
			BackendLabel: label,
			TargetSpec:   fmt.Sprintf("%d×%d flex · %g fps", w, h, sp.fps),
			MaxSize:      sp.size,
			AllowResize:  true,
			AppIcon:      icon,
			AppPackage:   pkg,
		})
		ap, _ := lib.OpenAudioPlayer(48000, 2)
		sw.attachAudio(ap)
		var vSess *scrcpy.Session
		vSess, err := scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
			SessionID:             sid,
			Serial:                d.Target.Serial,
			NewDisplay:            disp,
			MaxSize:               sp.size,
			FlexDisplay:           true,
			HideSystemDecorations: true,
			StartAppPackage:       startArg,
			AllowInteractive:      true,
			MaxFPS:                sp.fps,
			CodecID:               sp.codec,
			VideoBitRate:          8_000_000,
			EnableControl:         true,
			Audio:                 sp.audio,
			InitialWidth:          uint32(w),
			InitialHeight:         uint32(h),
			OnSession:             sw.onRemoteSession,
			OnDecoded:             sw.decoded,
			OnClipboard:           sw.OnDeviceClipboard,
			OnAudioPCM:            sw.PushAudioPCM,
		})
		if err != nil {
			if ap != nil {
				ap.Close()
			}
			finish()
			if errors.Is(err, scrcpy.ErrGrantLocked) {
				a.setCardWork(devKey, cardWork{Note: L.AppNeedsUnlock()})
				return
			}
			if wirelessADB && !errors.Is(err, scrcpy.ErrIsolation) && a.fallbackAppToCompanion(devKey, d.Target.Serial, app, open) {
				return
			}
			if errors.Is(err, scrcpy.ErrIsolation) {
				a.setCardWork(devKey, cardWork{Note: L.IsolationUnavailable()})
			} else {
				a.update(func() { a.deviceNotice = a.failed(L.FailApp(), err) })
			}
			return
		}
		a.setCardWork(devKey, cardWork{})
		a.addSession(sw)
		a.runOnMain(func() { sw.attachScrcpy(vSess, nil, appWinPortraitW, appWinPortraitH) })
		sw.startADBAppGuardAsync(d.Target.Serial, vSess, pkg)
	}()
}

// LaunchMiracastDeX starts the Windows Wi-Fi Direct / Miracast DeX receiver on port 7236.
func (a *App) LaunchMiracastDeX() {
	a.update(func() { a.deviceNotice = "" })
	go func() {
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), lErr) })
			return
		}
		sid := newSessionID("miracast")
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			Title:        L.MiracastWindowTitle(),
			Mode:         SessionModeMiracastDeX,
			Transport:    "Miracast WFD",
			BackendLabel: "Samsung Wireless DeX (Miracast WFD)",
			TargetSpec:   "1920×1080 @ 30/60 fps",
			IsDeX:        true,
			IsMiracast:   true,
		})
		var mSess *dex.MiracastSession
		var err error
		mSess, err = dex.StartMiracast(lib, 7236, func(f core.NV12Frame) {
			if mSess != nil {
				st := mSess.Stats()
				sw.PushNV12(f, st.MeasuredFPS, st.AvgDecodeUs)
			} else {
				sw.PushNV12(f, 0, int64(f.DecodeUs))
			}
		}, func(state uint32) {
			switch state {
			case core.MiracastNegotiating:
				sw.setStatusNote(L.MiracastNegotiatingNote())
			case core.MiracastListening:
				sw.setStatusNote(L.MiracastWaitingNote())
			}
		})
		if err != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailDeX(), err) })
			return
		}
		a.addSession(sw)
		a.runOnMain(func() { sw.attachMiracast(mSess) })
	}()
}

func (a *App) addSession(sw *SessionWindow) {
	a.mu.Lock()
	a.sessions[sw.spec.ID] = sw
	a.desktopChangedLocked()
	if sw.spec.Mode == SessionModeApp && sw.spec.DeviceKey != "" && sw.spec.AppPackage != "" {
		a.rememberLaunchLocked(sw.spec.DeviceKey, sw.spec.AppPackage)
	}
	a.mu.Unlock()
	go a.syncAssistantLease()
	a.refreshViews()
}

func (a *App) removeSession(id string) {
	a.mu.Lock()
	delete(a.sessions, id)
	a.desktopChangedLocked()
	a.undockLocked(id)
	a.mu.Unlock()
	go a.syncAssistantLease()
	a.refreshViews()
}

func (a *App) runOnMain(fn func()) {
	a.mu.Lock()
	w := a.window
	a.mu.Unlock()
	if w != nil {
		w.Update(fn)
	}
}

// CloseAllSessions releases session windows and their activity leases while preserving network ownership.
func (a *App) CloseAllSessions() { a.CloseSessions() }

// shutdownRuntime retires process-wide resources during quit or a binary update.
func (a *App) shutdownRuntime() {
	a.mu.Lock()
	a.closeNoticeWatchesLocked()
	done := a.desktop.scanDone
	if a.desktop.scanCancel != nil {
		a.desktop.scanCancel()
	}
	for i := range a.remembered {
		a.remembered[i].cancelHealthLocked()
	}
	a.mu.Unlock()
	a.stopNetworkWorkers()
	if done != nil {
		<-done
	}
	a.CloseSessions()
	a.stopTunnels()
	a.stopAssistant()
	a.rt.coreMu.Lock()
	lib := a.rt.coreLib
	a.rt.coreLib = nil
	a.rt.meshMgr = nil
	clear(a.rt.meshCfgs)
	clear(a.rt.lastDelegated)
	vmMgr := a.rt.vmMgr
	aHost := a.rt.androidHost
	mcpSrv := a.rt.mcpServer
	micCancel := a.rt.micUplinkCancel
	a.rt.micUplinkCancel = nil
	if a.rt.micUplink != nil {
		a.rt.micUplink.Stop()
		a.rt.micUplink = nil
	}
	a.rt.coreMu.Unlock()
	if lib != nil {
		lib.Stop()
	}
	if micCancel != nil {
		micCancel()
	}
	if mcpSrv != nil {
		_ = mcpSrv.EmergencyStop()
		a.mu.Lock()
		a.mcpStatus = mcpSrv.Status()
		a.mu.Unlock()
	}
	if aHost != nil {
		_ = aHost.StopServer()
	}
	if vmMgr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		_ = vmMgr.Stop(ctx)
		cancel()
	}
}

func (a *App) ensureMCPServerLocked() *mcp.Server {
	if a.rt.mcpServer != nil {
		return a.rt.mcpServer
	}
	a.rt.mcpServer = mcp.NewServer(mcp.Handlers{
		ListDevices: func(context.Context) (any, error) {
			a.mu.Lock()
			devs := make([]map[string]any, 0, len(a.devices))
			for _, d := range a.devices {
				devs = append(devs, map[string]any{
					"hardwareHash": d.HardwareHash,
					"maskedId":     d.Target.MaskedID,
					"model":        d.Target.Model,
					"transport":    d.Target.Transport,
					"genuineDeX":   d.TruthDeX.IsGenuineDeX,
				})
			}
			a.mu.Unlock()
			return devs, nil
		},
		RunDiagnostics: func(context.Context) (any, error) {
			return a.hostDiagnostics(), nil
		},
		LaunchApp: func(_ context.Context, deviceID, packageName string) (any, error) {
			target, ok := a.findDeviceForMCP(deviceID)
			if !ok {
				return nil, fmt.Errorf("device not found")
			}
			a.LaunchAppWindow(target, adb.AppEntry{Package: packageName, Label: packageName}, OpenDefault)
			return map[string]any{"requested": packageName}, nil
		},
		Approve: a.requestApproval,
	}, 30*time.Minute)
	return a.rt.mcpServer
}

func (a *App) findDeviceForMCP(id string) (DiscoveredDevice, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range a.devices {
		if d.HardwareHash == id || d.Target.MaskedID == id || d.Target.Serial == id {
			return d, true
		}
	}
	return DiscoveredDevice{}, false
}

// EnableMCP starts (or restarts with the current choices) the opt-in loopback server that lets
// the local assistant act: the tools in Settings › Security and privacy run without asking, the
// others ask with a card above the panes each time.
// Side effects: Opens a 127.0.0.1 HTTP listener with a bounded 30-minute token.
func (a *App) EnableMCP() {
	a.rt.coreMu.Lock()
	srv := a.ensureMCPServerLocked()
	a.rt.coreMu.Unlock()

	a.mu.Lock()
	allow := assistantAllowlist(a.prefs.AssistantAllow)
	a.mu.Unlock()
	st, err := srv.Enable(allow)
	a.mu.Lock()
	if err != nil {
		a.mcpNotice = a.failed(L.FailAssistant(), err)
		a.mcpStatus = srv.Status()
	} else {
		a.mcpNotice = ""
		a.mcpStatus = st
	}
	a.desktopChangedLocked()
	a.mu.Unlock()
	a.runOnMain(func() {})
}

// EmergencyStopMCP revokes the active local MCP token and closes the loopback port immediately.
// Side effects: Stops local MCP serving and refreshes the Settings UI.
func (a *App) EmergencyStopMCP() {
	a.rt.coreMu.Lock()
	srv := a.rt.mcpServer
	a.rt.coreMu.Unlock()
	if srv == nil {
		return
	}
	err := srv.EmergencyStop()
	a.mu.Lock()
	if err != nil {
		a.mcpNotice = a.failed(L.FailAssistant(), err)
	} else {
		a.mcpNotice = ""
	}
	a.mcpStatus = srv.Status()
	a.desktopChangedLocked()
	a.mu.Unlock()
	a.runOnMain(func() {})
}

// LaunchPhoneCamera opens a scrcpy camera+mic stream paired with a loopback MJPEG bridge (`M5`).
// Side effects: Starts avbridge.MJPEGServer, opens a SessionWindow, and clears state on close.
func (a *App) LaunchPhoneCamera(d DiscoveredDevice, facing string, open OpenIn) {
	a.launchCamera(d, facing, open, true)
}

// launchCamera starts the camera session; muted says whether its sound starts off on this computer.
func (a *App) launchCamera(d DiscoveredDevice, facing string, open OpenIn, muted bool) {
	devKey := d.HardwareHash
	if devKey == "" {
		devKey = d.Target.DeviceHash
	}
	if a.preferCompanion(d, devKey) {
		a.LaunchDaemonCamera(devKey, facing, open)
		return
	}
	if used, limit, atLimit, _ := EncoderHeadroom(d.Profile, a.activeStreamCountFor(devKey)); atLimit {
		a.update(func() { a.deviceNotice = L.EncoderLimitReached(used, limit) })
		return
	}
	if facing != "front" && facing != "back" {
		facing = "back"
	}
	a.update(func() { a.deviceNotice = "" })
	go func() {
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), lErr) })
			return
		}
		_, _, aErr := a.ensureADBAndLeases()
		if aErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), aErr) })
			return
		}

		mjpegSrv := avbridge.NewMJPEGServer()
		mjpegURL, mErr := mjpegSrv.Start()
		if mErr != nil {
			a.update(func() { a.deviceNotice = a.failed(L.FailEngine(), mErr) })
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()

		tLabel := transportLabel(d.Target.Transport)
		sid := newSessionID("cam")
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    devKey,
			Serial:       d.Target.Serial,
			Title:        a.phoneName(d) + " · " + cameraWord(facing),
			Mode:         SessionModeCamera,
			CameraFacing: facing,
			Open:         open,
			Transport:    tLabel,
			BackendLabel: "scrcpy camera + loopback MJPEG",
			TargetSpec:   "1280×720 @ 30 fps",
			OnClose: func() {
				_ = mjpegSrv.Close()
				a.update(func() {
					if a.cameraBridgeURL == mjpegURL {
						a.cameraBridgeURL = ""
					}
				})
			},
		})
		// The phone's microphone is loud on the computer's speakers, so camera sound starts off.
		sw.audioMuted = muted
		ap, _ := lib.OpenAudioPlayer(48000, 2)
		sw.attachAudio(ap)
		sw.camBridge = mjpegSrv

		vSess, err := a.startCameraStream(ctx, sw, facing)
		if err != nil {
			_ = mjpegSrv.Close()
			if ap != nil {
				ap.Close()
			}
			if d.Target.Transport == adb.TransportTLSWiFi && a.hasCompanion(devKey) {
				a.LaunchDaemonCamera(devKey, facing, open)
				return
			}
			a.update(func() { a.deviceNotice = a.failed(L.FailCamera(), err) })
			return
		}
		a.update(func() { a.cameraBridgeURL = mjpegURL })
		a.addSession(sw)
		a.runOnMain(func() { sw.attachScrcpy(vSess, nil, sessionDefW, sessionDefH) })
	}()
}

// startCameraStream starts the phone camera facing for camera session sw: frames go to sw and
// its MJPEG bridge, sound to sw.
// Notes: right after another camera stream (Switch camera) the phone may still hold the camera,
// and its scrcpy-server then stops at once, so a start that fails is tried twice more.
func (a *App) startCameraStream(ctx context.Context, sw *SessionWindow, facing string) (*scrcpy.Session, error) {
	a.rt.coreMu.Lock()
	lib, err := a.ensureCoreLocked()
	a.rt.coreMu.Unlock()
	if err != nil {
		return nil, err
	}
	pushBridge := func(f core.NV12Frame) {
		if sw.camBridge != nil {
			sw.camBridge.PushNV12(f.Width, f.Height, f.YStride, f.UVStride, f.Y, f.UV)
		}
	}
	if sw.spec.Serial == "" {
		// An Enhanced mode camera session (LaunchDaemonCamera).
		for attempt := 1; ; attempt++ {
			d, dErr := a.reachDaemon(ctx, sw.spec.DeviceKey)
			var vSess *scrcpy.Session
			if dErr == nil {
				var ds companion.DaemonStreams
				var cfg scrcpy.LaunchConfig
				ds, cfg, dErr = a.daemonCameraOpen(ctx, d, facing)
				d.close()
				if dErr == nil {
					cfg.SessionID = sw.spec.ID
					vSess, dErr = a.startDaemonScrcpy(lib, sw, ds, cfg, pushBridge)
				}
			}
			if dErr == nil || attempt == 3 || ctx.Err() != nil {
				return vSess, dErr
			}
			time.Sleep(1500 * time.Millisecond)
		}
	}
	client, store, err := a.ensureADBAndLeases()
	if err != nil {
		return nil, err
	}
	var vSess *scrcpy.Session
	cfg := scrcpy.LaunchConfig{
		SessionID:     sw.spec.ID,
		Serial:        sw.spec.Serial,
		VideoSource:   "camera",
		CameraFacing:  facing,
		CameraSize:    "1280x720",
		CameraFPS:     30,
		VideoBitRate:  6_000_000,
		Audio:         true,
		AudioSource:   "mic",
		InitialWidth:  1280,
		InitialHeight: 720,
		OnFrame:       pushBridge,
		OnSession:     sw.onRemoteSession,
		OnDecoded:     sw.decoded,
		OnAudioPCM:    sw.PushAudioPCM,
	}
	for attempt := 1; ; attempt++ {
		vSess, err = scrcpy.StartADB(ctx, client, lib, store, cfg)
		if err == nil || attempt == 3 || ctx.Err() != nil {
			return vSess, err
		}
		time.Sleep(1500 * time.Millisecond)
	}
}

// StartCompanionMicUplink opens Windows WASAPI mic capture and streams 20ms s16le PCM to Android Companion (`INV-09`).
func (a *App) StartCompanionMicUplink() {
	a.StopCompanionMicUplink()
	phone, ok := a.currentPhone()
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.rt.coreMu.Lock()
	a.rt.micUplinkCancel = cancel
	a.rt.coreMu.Unlock()
	go func() {
		defer cancel()
		connect, done := context.WithTimeout(ctx, 8*time.Second)
		d, err := a.reachDaemon(connect, phone.hash)
		done()
		if err != nil {
			a.update(func() { a.micUplinkNotice = a.failed(L.FailMic(), err) })
			return
		}
		defer d.close()
		if !d.c.PeerInfo().Permissions.MediaBridge || ctx.Err() != nil {
			a.update(func() { a.micUplinkNotice = L.ShareUnavailable() })
			return
		}
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.update(func() { a.micUplinkNotice = a.failed(L.FailMic(), lErr) })
			return
		}
		cap, err := lib.OpenMicCapture(48000, 1)
		if err != nil {
			a.update(func() { a.micUplinkNotice = a.failed(L.FailMic(), err) })
			return
		}
		bridge := avbridge.NewUplinkBridge(d.c)
		a.rt.coreMu.Lock()
		if ctx.Err() != nil {
			a.rt.coreMu.Unlock()
			cap.Close()
			return
		}
		bridge.Start()
		a.rt.micUplink = bridge
		a.rt.coreMu.Unlock()

		a.update(func() {
			a.micUplinkActive = true
			a.micUplinkNotice = ""
		})
		streamErr := bridge.StreamMic(ctx, 48000, 1, cap)
		cap.Close()
		bridge.Stop()

		a.rt.coreMu.Lock()
		if a.rt.micUplink != bridge {
			a.rt.coreMu.Unlock()
			return
		}
		a.rt.micUplink = nil
		a.rt.micUplinkCancel = nil
		a.rt.coreMu.Unlock()

		a.update(func() {
			a.micUplinkActive = false
			if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
				a.micUplinkNotice = a.failed(L.FailMic(), streamErr)
			}
		})
	}()
}

// StopCompanionMicUplink stops the active PC microphone -> Android Companion uplink stream.
func (a *App) StopCompanionMicUplink() {
	a.rt.coreMu.Lock()
	cancel := a.rt.micUplinkCancel
	bridge := a.rt.micUplink
	a.rt.micUplinkCancel = nil
	a.rt.micUplink = nil
	a.rt.coreMu.Unlock()
	if bridge != nil {
		bridge.Stop()
	}
	if cancel != nil {
		cancel()
	}
	a.update(func() { a.micUplinkActive = false })
}

func transportLabel(t adb.Transport) string {
	switch t {
	case adb.TransportUSB:
		return "USB ADB"
	case adb.TransportTLSWiFi:
		return "TLS Wi-Fi"
	case adb.TransportEmulator:
		return "Emulator"
	case adb.TransportTCP:
		return "TCP"
	default:
		return string(t)
	}
}

func newSessionID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

// sendTextTo sends only to the phone selected at the time of the user's action.
func (a *App) sendTextTo(hash, text string) {
	if text == "" || hash == "" {
		return
	}
	a.shareCall(hash, pageClips, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
		return rememberClip(text), c.SendClipboard(ctx, uint64(time.Now().UnixNano()), text)
	})
}

// chooseFiles uses the same device-specific confirmation queue as a desktop drop.
func (a *App) chooseFiles(hash string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.mainWindow(), Title: L.ActionSendFile(), Multiple: true})
		if err == nil {
			a.stageFor(hash, paths)
		}
	}()
}

// toast posts transient feedback to the main window without displacing focused form rows.
func (a *App) toast(msg string) {
	a.mu.Lock()
	c := a.toastContext
	a.mu.Unlock()
	if c != nil {
		c.Post(func() { c.Toast(msg) })
	}
}

// Local assistant tools, as Settings › Security and privacy names them.
const (
	toolStatus = "list_devices"
	toolChecks = "run_diagnostics"
	toolLaunch = "launch_app"
)

// assistantAllowlist turns the tools chosen to run without asking into the server's allowlist.
func assistantAllowlist(tools []string) mcp.Allowlist {
	return mcp.Allowlist{
		ListDevices:    slices.Contains(tools, toolStatus),
		RunDiagnostics: slices.Contains(tools, toolChecks),
		LaunchApp:      slices.Contains(tools, toolLaunch),
	}
}

// requestApproval shows a card above the panes asking about one call of the local assistant's
// tool and waits for the answer (Deny when ctx ends first), INV-07.
func (a *App) requestApproval(ctx context.Context, tool, detail string) bool {
	id := newSessionID("ap")
	ch := make(chan bool, 1)
	title := L.ApprovalTitle(assistantToolWords(tool))
	a.update(func() { a.approvals = append(a.approvals, approval{ID: id, Title: title, Detail: detail, answer: ch}) })
	if n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: L.ApprovalNotify()}); n != nil {
		_ = n.Show()
	}
	defer a.update(func() {
		a.approvals = slices.DeleteFunc(a.approvals, func(x approval) bool { return x.ID == id })
	})
	wait, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case ok := <-ch:
		return ok
	case <-wait.Done():
		return false
	}
}

// answerApproval answers the card id.
func (a *App) answerApproval(id string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, ap := range a.approvals {
		if ap.ID == id {
			select {
			case ap.answer <- ok:
			default:
			}
		}
	}
}

// assistantToolWords names a local assistant tool for people.
func assistantToolWords(tool string) string {
	switch tool {
	case toolStatus:
		return L.ToolStatus()
	case toolChecks:
		return L.ToolChecks()
	case toolLaunch:
		return L.ToolLaunch()
	}
	return tool
}

// CloseSessions closes every open picture (DeX, phone screens, app windows, cameras), releasing
// their leases (INV-03), and leaves the rest running.
func (a *App) CloseSessions() {
	a.mu.Lock()
	list := make([]*SessionWindow, 0, len(a.sessions))
	for _, s := range a.sessions {
		list = append(list, s)
	}
	a.mu.Unlock()
	for _, s := range list {
		s.Close()
	}
}

// ScreenshotPhone saves the phone's screen to Pictures\AndroFuse without opening a picture
// (the tray's Screenshot).
func (a *App) ScreenshotPhone(p launcherPhone) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var png []byte
	var err error
	if p.remote {
		var d *daemonReach
		if d, err = a.reachDaemon(ctx, p.hash); err == nil {
			defer d.close()
			png, err = d.c.CaptureScreen(ctx)
		}
	} else {
		var client *adb.Client
		if client, _, err = a.ensureADBAndLeases(); err == nil {
			png, err = client.ExecOut(ctx, p.device.Target.Serial, "screencap", "-p")
		}
	}
	if err != nil || len(png) == 0 {
		a.notify(L.CaptureFailed())
		return
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Pictures", "AndroFuse")
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "AndroFuse-"+time.Now().Format("20060102-150405.000")+".png")
	if err := os.WriteFile(path, png, 0o600); err != nil {
		a.notify(L.ScreenshotFailed())
		return
	}
	a.notify(L.ScreenshotSaved(filepath.Base(path)))
}

// PhoneScreenOff puts the phone's screen to sleep (the tray's Turn phone screen off).
func (a *App) PhoneScreenOff(p launcherPhone) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var err error
	if p.remote {
		var d *daemonReach
		if d, err = a.reachDaemon(ctx, p.hash); err == nil {
			defer d.close()
			err = d.c.SleepScreen(ctx)
		}
	} else {
		var client *adb.Client
		if client, _, err = a.ensureADBAndLeases(); err == nil {
			_, err = client.Shell(ctx, p.device.Target.Serial, "input keyevent KEYCODE_SLEEP")
		}
	}
	if err != nil {
		a.notify(L.ShareUnavailable())
	}
}

// notify shows a Windows notification from AndroFuse (for actions taken from the tray, when the
// main window may be closed).
func (a *App) notify(msg string) {
	_ = mygo.NewNotification(mygo.NotificationOptions{Title: L.AppName(), Body: msg}).Show()
}

// streamPrefs is the picture the user asked for (Settings › Phones and picture): a size limit (0
// follows the phone), a frame-rate limit, the video format and whether the phone's sound plays.
// They are targets; the header shows what is measured (`INV-05`).
type streamPrefs struct {
	size  int
	fps   float64
	codec uint32
	audio bool
}

func (a *App) streamPrefs() streamPrefs {
	a.mu.Lock()
	defer a.mu.Unlock()
	sp := streamPrefs{size: a.prefs.MaxSize, fps: 60, codec: scrcpy.CodecH264, audio: !a.prefs.MuteSound}
	if a.prefs.MaxFPS > 0 {
		sp.fps = float64(a.prefs.MaxFPS)
	}
	if a.prefs.Codec == "h265" {
		sp.codec = scrcpy.CodecH265
	}
	return sp
}

// handoffOn reports whether a DeX session moves to Wi-Fi when USB is unplugged (Settings ›
// Phones and picture).
func (a *App) handoffOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.prefs.NoUSBHandoff
}

// watchDevices reacts to local ADB inventory events. Only active wireless sessions need
// frequent liveness checks. A broken or custom ADB server uses bounded CLI fallback.
func (a *App) watchDevices(ctx context.Context) {
	a.scanDevices(ctx, false)
	a.mu.Lock()
	var known []adb.Device
	for _, d := range a.devices {
		known = append(known, d.Transports...)
	}
	a.mu.Unlock()
	last := deviceListSignature(known)
	ctx, cancelTrack := context.WithCancel(ctx)
	var tracks sync.WaitGroup
	defer tracks.Wait()
	defer cancelTrack()
	var events <-chan []adb.Device
	startTracker := func() {
		ch := make(chan []adb.Device, 1)
		events = ch
		tracks.Go(func() {
			defer close(ch)
			_ = adb.TrackDevices(ctx, func(devs []adb.Device) {
				select {
				case ch <- devs:
				case <-ctx.Done():
				}
			})
		})
	}
	startTracker()
	tick := time.NewTimer(time.Minute)
	defer tick.Stop()
	var failures, reconnectFailures int
	nextReconnect := time.Now().Add(time.Minute)
	var retryTrack time.Time
	for {
		a.mu.Lock()
		active, wake := a.fastADBLocked(), a.desktop.adbWake
		a.mu.Unlock()
		delay := time.Minute
		if active {
			delay = 2 * time.Second
		}
		if events == nil {
			delay = min(delay, time.Until(retryTrack))
		}
		tick.Reset(delay)
		var devs []adb.Device
		var fromTracker bool
		select {
		case <-ctx.Done():
			return
		case <-wake:
			continue
		case devs, fromTracker = <-events:
			if !fromTracker {
				events = nil
				failures++
				retryTrack = time.Now().Add(min(time.Minute, retryDelay(2*time.Second, failures)))
				continue
			}
			failures = 0
			if deviceListSignature(devs) == last {
				continue
			}
		case <-tick.C:
		}
		if ctx.Err() != nil || a.isInstallingUpdate() {
			return
		}
		client, _, err := a.ensureADBAndLeases()
		if err == nil && events == nil {
			lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			devs, err = client.Devices(lctx)
			cancel()
			if !time.Now().Before(retryTrack) {
				if err == nil {
					startTracker()
				} else {
					failures++
					retryTrack = time.Now().Add(min(time.Minute, retryDelay(2*time.Second, failures)))
				}
			}
		} else if !fromTracker {
			devs = known
		}
		if err != nil {
			retryTrack = time.Now().Add(time.Minute)
			continue
		}
		known = devs
		if now := deviceListSignature(devs); now != last {
			last = now
			reconnectFailures = 0
			a.scanDevices(ctx, false)
			nextReconnect = time.Now().Add(time.Minute)
			continue
		}
		// adb keeps listing a wireless connection as "device" for minutes after the phone left
		// Wi-Fi (for mobile data): probe each wireless one and close immediately on two quick misses.
		dropped := false
		for _, d := range devs {
			if d.State != "device" || !strings.Contains(d.Serial, ":") || d.Transport == adb.TransportEmulator {
				continue
			}
			ok := false
			for range 2 {
				pctx, pcancel := context.WithTimeout(ctx, 1500*time.Millisecond)
				_, pErr := client.Shell(pctx, d.Serial, "echo")
				pcancel()
				if pErr == nil {
					ok = true
					break
				}
			}
			if !ok && ctx.Err() == nil {
				dctx, dcancel := context.WithTimeout(ctx, 2*time.Second)
				_ = client.Disconnect(dctx, d.Serial)
				dcancel()
				dropped = true
			}
		}
		if dropped {
			a.scanDevices(ctx, false)
		} else if !time.Now().Before(nextReconnect) && a.wantsReconnect(devs) {
			probe, cancel := context.WithTimeout(ctx, 6*time.Second)
			svcs, _ := client.MDNSServices(probe)
			connected := a.reconnectRemembered(probe, client, a.onlineHashes(devs), svcs)
			cancel()
			if connected {
				reconnectFailures = 0
				if events == nil {
					a.scanDevices(ctx, false)
				}
			} else {
				reconnectFailures++
			}
			nextReconnect = time.Now().Add(retryDelay(time.Minute, reconnectFailures))
		}
	}
}

// deviceListSignature ignores the order in which ADB reports transports.
func deviceListSignature(devs []adb.Device) string {
	parts := make([]string, 0, len(devs))
	for _, d := range devs {
		parts = append(parts, d.Serial+"="+d.State)
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}

// fallbackToCompanion drops a dead wireless ADB target and immediately hands off to the paired
// Companion (daemon desktop/DeX or mirror) instead of failing the launch.
func (a *App) fallbackToCompanion(devKey, serial string, mode SessionMode, open OpenIn) bool {
	if devKey == "" {
		return false
	}
	r, ok := a.RememberedFor(devKey)
	if !ok || r.Companion == nil {
		return false
	}
	a.setCardWork(devKey, cardWork{Busy: L.CardSwitchingCompanion(r.displayName())})
	a.disconnectDeadWirelessAsync(serial)
	if mode == SessionModeDeX || mode == SessionModeDeXFallback {
		a.launchRemoteDesktop(devKey, open, mode == SessionModeDeX)
	} else {
		a.LaunchCompanionMirror(devKey, open)
	}
	return true
}

// fallbackAppToCompanion drops a dead wireless ADB target and opens the Independent App Window
// through the paired Companion daemon instead of failing the launch.
func (a *App) fallbackAppToCompanion(devKey, serial string, app adb.AppEntry, open OpenIn) bool {
	if devKey == "" {
		return false
	}
	r, ok := a.RememberedFor(devKey)
	if !ok || r.Companion == nil {
		return false
	}
	a.setCardWork(devKey, cardWork{Busy: L.CardSwitchingCompanion(r.displayName())})
	a.disconnectDeadWirelessAsync(serial)
	a.LaunchDaemonAppWindow(devKey, app, open)
	return true
}

func (a *App) disconnectDeadWirelessAsync(serial string) {
	if serial == "" || !strings.Contains(serial, ":") {
		return
	}
	go func() {
		if client, _, err := a.ensureADBAndLeases(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = client.Disconnect(ctx, serial)
			cancel()
			a.RefreshDevices()
		}
	}()
}

// companionStreamProfile picks bitrate, FPS cap, size cap, and video codec adapted to the active
// route (ADB / direct Wi-Fi LAN vs P2P mesh/Assistant vs relayed WAN / 5G) and decoder capabilities (`INV-05`).
func (a *App) companionStreamProfile(b CompanionBinding, addr string, desktop bool) (bitRate, maxFPS, maxSize int, codecStr string, codecID uint32, relayed bool) {
	sp := a.streamPrefs()
	a.mu.Lock()
	hevcHW := a.diag.SelfCheck.HEVCHWDecoder
	a.mu.Unlock()
	overMesh := a.isMeshRoute(addr)
	direct, latencyMs, inMesh := a.peerRouteInfo(&b)

	maxFPS = int(sp.fps)
	if maxFPS <= 0 {
		maxFPS = 60
	}
	maxSize = sp.size
	switch {
	case !overMesh:
		if desktop {
			bitRate = 8_000_000
		} else {
			bitRate = 6_000_000
		}
	case inMesh && direct && latencyMs < 35:
		if desktop {
			bitRate = 6_000_000
		} else {
			bitRate = 5_000_000
		}
	case inMesh && direct:
		if desktop {
			bitRate = 2_500_000
		} else {
			bitRate = 2_000_000
		}
		if maxFPS > 30 {
			maxFPS = 30
		}
		if !desktop && maxSize == 0 {
			maxSize = 1080
		}
	default:
		relayed = true
		if desktop {
			bitRate = 1_500_000
		} else {
			bitRate = 1_000_000
		}
		if maxFPS > 30 {
			maxFPS = 30
		}
		if !desktop && maxSize == 0 {
			maxSize = 960
		}
	}
	codecStr, codecID = "h264", scrcpy.CodecH264
	if sp.codec == scrcpy.CodecH265 || (overMesh && hevcHW && (relayed || latencyMs >= 35)) {
		codecStr, codecID = "h265", scrcpy.CodecH265
	}
	return bitRate, maxFPS, maxSize, codecStr, codecID, relayed
}

// wantsReconnect reports whether a remembered phone with automatic reconnect is not among devs.
func (a *App) wantsReconnect(devs []adb.Device) bool {
	online := a.onlineHashes(devs)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.remembered {
		if r.AutoReconnect && !online[r.HardwareHash] && !a.secureRouteLocked(r.HardwareHash) {
			return true
		}
	}
	return false
}

// LaunchCompanionMirror shows a remembered phone's whole screen, with touch, keys and sound,
// through its Companion and the attached UID 2000 daemon (`daemon.open`), without Wireless
// debugging. When Enhanced mode is not running it opens the activation dialog, which shows the
// screen afterwards; there is no view-only fallback.
// Side effects: may add a mesh forward to reach the Companion; opens a session.
func (a *App) LaunchCompanionMirror(hash string, open OpenIn) {
	a.launchDaemonSession(hash, "", L.FailScreen(), openAsScreen, func(ctx context.Context, d *daemonReach, lib *core.Lib) (*SessionWindow, *scrcpy.Session, int, int, error) {
		ds, cfg, maxFPS, err := a.daemonMirrorOpen(ctx, d)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		sid := newSessionID("mirror")
		cfg.SessionID = sid
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    hash,
			Title:        fmt.Sprintf("%s · %s (Companion)", d.r.displayName(), L.ModeMirrorTitle()),
			Mode:         SessionModeMirror,
			Open:         open,
			Transport:    "Companion",
			BackendLabel: L.ModeMirrorTitle(),
			TargetSpec:   fmt.Sprintf("Display 0 · %d fps", maxFPS),
			ScreenOffCap: true,
		})
		vSess, err := a.startDaemonScrcpy(lib, sw, ds, cfg, nil)
		return sw, vSess, mirrorDefW, mirrorDefH, err
	})
}

// LaunchDaemonDesktop opens Samsung Native DeX (Samsung phones) or a labelled 1920x1080 virtual
// desktop through the attached UID 2000 daemon over Companion TLS 1.3, without Wireless
// debugging (`PLAN` §9.2, `INV-06`).
// Side effects: connects over Companion, opens a resizable SessionWindow backed by scrcpy-server.
func (a *App) LaunchDaemonDesktop(hash string, open OpenIn) {
	a.launchRemoteDesktop(hash, open, true)
}

// launchRemoteDesktop respects an explicit virtual desktop choice even on Samsung devices.
func (a *App) launchRemoteDesktop(hash string, open OpenIn, native bool) {
	a.launchDaemonSession(hash, "", L.FailDeX(), openAsDeX, func(ctx context.Context, d *daemonReach, lib *core.Lib) (*SessionWindow, *scrcpy.Session, int, int, error) {
		ds, cfg, mode, maxFPS, err := a.daemonDesktopOpen(ctx, d, native, "")
		if err != nil {
			return nil, nil, 0, 0, err
		}
		label := L.KindDeXFallback()
		if mode == SessionModeDeX {
			label = L.KindDeX()
		}
		sid := newSessionID("ddex")
		cfg.SessionID = sid
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    hash,
			Title:        fmt.Sprintf("%s · %s (Companion)", d.r.displayName(), label),
			Mode:         mode,
			Open:         open,
			Transport:    "Companion",
			BackendLabel: label,
			TargetSpec:   fmt.Sprintf("%d×%d · %d fps", cfg.InitialWidth, cfg.InitialHeight, maxFPS),
			IsDeX:        true,
			AllowResize:  true,
		})
		vSess, err := a.startDaemonScrcpy(lib, sw, ds, cfg, nil)
		return sw, vSess, sessionDefW, sessionDefH, err
	})
}

// LaunchDaemonAppWindow opens an isolated chromeless flex-display Independent App Window through
// the paired UID 2000 daemon over Companion TLS 1.3 (`INV-01`, `PLAN` §9.2).
// Side effects: connects over Companion, opens a resizable SessionWindow running `app`.
func (a *App) LaunchDaemonAppWindow(hash string, app adb.AppEntry, open OpenIn) {
	pkg := strings.TrimSpace(app.Package)
	if pkg == "" {
		return
	}
	if app.Label == "" || app.Label == pkg || app.IconPath == "" {
		if cached, ok := a.findCachedApp(hash, pkg); ok {
			if app.Label == "" || app.Label == pkg {
				app.Label = cached.Label
			}
			if app.IconPath == "" {
				app.IconPath = cached.IconPath
			}
		}
	}
	label := strings.TrimSpace(app.Label)
	if label == "" {
		label = pkg
	}
	icon := a.appIconFor(app.IconPath)
	if icon == nil {
		icon = a.appIconByPackage(hash, pkg)
	}
	startArg := pkg
	a.launchDaemonSession(hash, pkg, L.FailApp(), openAsApp, func(ctx context.Context, d *daemonReach, lib *core.Lib) (*SessionWindow, *scrcpy.Session, int, int, error) {
		ds, cfg, maxFPS, maxSize, err := a.daemonAppOpen(ctx, d, startArg)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		sid := newSessionID("dapp")
		cfg.SessionID = sid
		sw := newSessionWindow(a, SessionSpec{
			ID:           sid,
			DeviceKey:    hash,
			Title:        label,
			Mode:         SessionModeApp,
			Open:         open,
			Transport:    "Companion",
			BackendLabel: label,
			TargetSpec:   fmt.Sprintf("%d×%d flex · %d fps", cfg.InitialWidth, cfg.InitialHeight, maxFPS),
			AllowResize:  true,
			MaxSize:      maxSize,

			AppIcon:    icon,
			AppPackage: pkg,
		})
		vSess, err := a.startDaemonScrcpy(lib, sw, ds, cfg, nil)
		return sw, vSess, appWinPortraitW, appWinPortraitH, err
	})
}

// LaunchDaemonCamera opens a remembered phone's camera facing ("front" or "back") with its
// microphone through Enhanced mode, with the same loopback MJPEG bridge as LaunchPhoneCamera.
// Notes: the phone's daemon needs companion.DaemonProtoAV.
func (a *App) LaunchDaemonCamera(hash, facing string, open OpenIn) {
	if facing != "front" && facing != "back" {
		facing = "back"
	}
	a.launchDaemonSession(hash, "", L.FailCamera(), openAsScreen, func(ctx context.Context, d *daemonReach, lib *core.Lib) (*SessionWindow, *scrcpy.Session, int, int, error) {
		mjpegSrv := avbridge.NewMJPEGServer()
		mjpegURL, err := mjpegSrv.Start()
		if err != nil {
			return nil, nil, 0, 0, err
		}
		sw := newSessionWindow(a, SessionSpec{
			ID:           newSessionID("cam"),
			DeviceKey:    hash,
			Title:        d.r.displayName() + " · " + cameraWord(facing),
			Mode:         SessionModeCamera,
			CameraFacing: facing,
			Open:         open,
			Transport:    "Companion",
			BackendLabel: "scrcpy camera + loopback MJPEG",
			TargetSpec:   "1280×720 @ 30 fps",
			OnClose: func() {
				_ = mjpegSrv.Close()
				a.update(func() {
					if a.cameraBridgeURL == mjpegURL {
						a.cameraBridgeURL = ""
					}
				})
			},
		})
		// The phone's microphone is loud on the computer's speakers, so camera sound starts off.
		sw.audioMuted = true
		sw.camBridge = mjpegSrv
		vSess, err := a.startCameraStream(ctx, sw, facing)
		if err != nil {
			_ = mjpegSrv.Close()
			return nil, nil, 0, 0, err
		}
		a.update(func() { a.cameraBridgeURL = mjpegURL })
		return sw, vSess, sessionDefW, sessionDefH, nil
	})
}
