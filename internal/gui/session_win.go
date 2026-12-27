package gui

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/avbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// SessionMode identifies what work mode an interactive SessionWindow drives.
type SessionMode string

const (
	SessionModeDeX         SessionMode = "dex"
	SessionModeMirror      SessionMode = "mirror"
	SessionModeApp         SessionMode = "app"
	SessionModeCamera      SessionMode = "camera"
	SessionModeMiracastDeX SessionMode = "miracast_dex"
	SessionModeDeXFallback SessionMode = "dex_fallback"
)

// SessionSpec configures a live interactive desktop stream window.
type SessionSpec struct {
	ID           string
	DeviceKey    string // Unified HardwareHash for stream accounting & handoff (INV-02)
	Serial       string
	Title        string
	Mode         SessionMode
	Transport    string
	BackendLabel string
	TargetSpec   string // e.g. "1920x1080 @ 60 fps" (INV-05)
	IsDeX        bool
	IsMiracast   bool
	AllowResize  bool
	// MaxSize caps the longer side, in pixels, that resizing asks a flex display for (0 = no cap):
	// slow Companion links get the size the link can carry, not the window's pixel size.
	MaxSize      int
	ScreenOffCap bool
	AppIcon      *ui.Bitmap
	AppPackage   string
	// CameraFacing is "front" or "back" for a camera session.
	CameraFacing string
	OnClose      func()
	// Open says where the session first shows (OpenDefault follows Settings › Windows).
	Open OpenIn
}

// OpenIn says where a new session shows.
type OpenIn int

const (
	OpenDefault OpenIn = iota // Settings › Windows: a main-window pane unless set otherwise
	OpenPane                  // a pane of the main window
	OpenSplit                 // a pane beside the one showing now
	OpenWindow                // its own window
)

type nv12Slot struct {
	buf      []byte
	yLen     int
	totalLen int
	w, h     int
	yStride  int
	uvStride int
	hw       bool
	decodeUs uint32
}

// SessionWindow is an independent native MyGo window displaying a live NV12
// stream via ui.Bitmap.UpdateYUV (`INV-04`) with honest telemetry HUD (`INV-05`),
// dynamic resize, and per-window input forwarding (`INV-12`).
type SessionWindow struct {
	app  *App
	spec SessionSpec
	win  *mygo.Window

	stageViews viewSet
	focusVideo func()
	paintVideo func()
	bmp        *ui.Bitmap
	input      InputTracker

	frameMu      sync.Mutex
	slots        [3]nv12Slot
	writing      int
	ready        int
	shown        int
	updateQueued atomic.Bool
	deliverFrame func()

	mu            sync.Mutex
	services      *ui.Context
	scrcpySess    *scrcpy.Session
	dexSess       *dex.LoopbackSession
	appGuard      *dex.AppGuardSession
	miracastSess  *dex.MiracastSession
	audioPlayer   *core.AudioPlayer
	audioMuted    bool
	recording     bool
	recordPath    string
	lastClipText  string
	clipSeq       uint64
	noteTimer     *time.Timer
	touchMode     bool
	screenOff     bool
	lastTelemetry time.Time
	closed        chan struct{}         // closed once Close released the stream, its leases and audio
	camBridge     *avbridge.MJPEGServer // a camera session's loopback MJPEG bridge (set before streaming)
	// daemonDexToken names the Native DeX desktop an Enhanced mode session shows; closing the
	// window ends it at once instead of after the daemon's grace period.
	daemonDexToken    string
	switching         bool // Switch camera or auto-upgrade is replacing the stream
	reconnecting      bool
	reconnectMsg      string
	canReconnect      bool
	statusNote        string
	negotiatedW       int
	negotiatedH       int
	hasVideoSize      bool
	hasSessionSize    bool
	sessionW          int
	sessionH          int
	lastClientResized bool
	measuredFPS       float64
	avgDecodeUs       int64
	hwAccelerated     bool
	codecLabel        string
	surfaceBox        ui.Rect
	lastResizeBox     ui.Rect
	autoResizeStage   ui.Rect
	autoResizeUntil   time.Time
	autoResizePending bool
	pendingWindowFit  bool
	pendingFitOldW    int
	pendingFitOldH    int
	resizeTimer       *time.Timer
	closing           bool
	// docked sessions draw in a main-window pane; docking is set while their own window
	// closes to dock, so closing it does not end the session.
	docked  bool
	docking bool
}

func newSessionWindow(app *App, spec SessionSpec) *SessionWindow {
	sw := &SessionWindow{
		app:     app,
		spec:    spec,
		bmp:     ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))),
		writing: 0,
		ready:   -1,
		shown:   -1,
		closed:  make(chan struct{}),
	}
	sw.deliverFrame = func() {
		sw.updateQueued.Store(false)
		sw.present()
		if sw.paintVideo != nil {
			sw.paintVideo()
		}
	}
	return sw
}

// show puts a newly attached session where spec.Open (or Settings › Windows) says: a pane of
// the main window, beside the pane showing now, or its own window of size w×h.
func (sw *SessionWindow) show(w, h int) {
	open := sw.spec.Open
	if open == OpenDefault {
		open = OpenPane
		if sw.app.opensInWindow(sw.spec.Mode) {
			open = OpenWindow
		}
	}
	if open == OpenWindow {
		sw.openWindow(w, h)
		return
	}
	sw.mu.Lock()
	sw.docked = true
	sw.mu.Unlock()
	sw.app.dockSession(sw.spec.ID, open == OpenSplit)
}

// PopOut moves a docked session into its own window without interrupting the stream.
func (sw *SessionWindow) PopOut() {
	sw.mu.Lock()
	if !sw.docked || sw.closing {
		sw.mu.Unlock()
		return
	}
	sw.docked = false
	w, h := popOutSize(sw.spec.Mode, sw.negotiatedW, sw.negotiatedH)
	sw.mu.Unlock()
	sw.app.undockSession(sw.spec.ID)
	sw.openWindow(w, h)
}

// Dock moves a popped-out session back into a main-window pane without interrupting the stream.
func (sw *SessionWindow) Dock() {
	sw.mu.Lock()
	win := sw.win
	if sw.docked || win == nil || sw.closing {
		sw.mu.Unlock()
		return
	}
	sw.win = nil
	sw.docking = true
	sw.docked = true
	sw.mu.Unlock()
	sw.app.dockSession(sw.spec.ID, false)
	win.Close()
}

// Docked reports whether the session draws in a main-window pane.
func (sw *SessionWindow) Docked() bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return sw.docked
}

// hostWindow is the window that draws sw: its own when popped out, else the main window.
func (sw *SessionWindow) hostWindow() *mygo.Window {
	sw.mu.Lock()
	win, docked := sw.win, sw.docked
	sw.mu.Unlock()
	if docked {
		return sw.app.mainWindow()
	}
	return win
}

// openWindow opens sw's own window of size w×h.
func (sw *SessionWindow) openWindow(w, h int) {
	opts := mygo.WindowOptions{
		Title:     sw.spec.Title,
		Width:     w,
		Height:    h,
		MinWidth:  sessionMinW,
		MinHeight: sessionMinH,
		Content:   ui.View(sw.view),
	}
	if runtime.GOOS == "windows" {
		opts.TitleBarStyle = mygo.TitleBarHidden
		opts.TitleBarHeight = int(paneHeaderH)
		opts.HideWindowButtons = true
	}
	if sw.spec.Mode == SessionModeApp {
		if sw.spec.DeviceKey != "" && sw.spec.AppPackage != "" {
			opts.StateKey = "app-" + adb.DeviceHash(sw.spec.DeviceKey+"/"+sw.spec.AppPackage)
		}
		opts.MinWidth = appMinResizePx
		opts.MinHeight = appMinResizePx
	}
	win := mygo.NewWindow(opts)
	sw.mu.Lock()
	sw.win = win
	sw.mu.Unlock()
	sw.redraw()

	win.OnClosed(func() {
		sw.mu.Lock()
		docking := sw.docking
		sw.docking = false
		sw.mu.Unlock()
		if !docking {
			sw.Close()
		}
	})
	win.OnUnmaximize(func() { sw.applyPendingWindowFit(win) })
	win.OnLeaveFullScreen(func() { sw.applyPendingWindowFit(win) })
	win.Show()
	win.Focus()

	// Fit immediately if a non-client orientation/dimension update arrived while the native
	// window was still being created (before sw.win was assigned).
	sw.mu.Lock()
	fitNow := !sw.closing && !sw.docked && sw.win == win && sw.hasVideoSize &&
		shouldAutoFitWindow(sw.spec.Mode, false, 0, 0, sw.negotiatedW, sw.negotiatedH, sw.lastClientResized)
	nw, nh := sw.negotiatedW, sw.negotiatedH
	sw.mu.Unlock()
	if fitNow {
		sw.applyWindowFit(win, 0, 0, nw, nh)
	}
}

// attachScrcpy binds a live scrcpy session (plus optional Samsung DeX loopback) to sw.
func (sw *SessionWindow) attachScrcpy(s *scrcpy.Session, d *dex.LoopbackSession, w, h int) {
	sw.mu.Lock()
	if sw.closing {
		sw.mu.Unlock()
		go func() {
			if s != nil {
				s.Close()
			}
			if d != nil {
				d.Stop()
			}
		}()
		return
	}
	sw.scrcpySess = s
	sw.dexSess = d
	if s != nil {
		st := s.Stats()
		sw.codecLabel = codecName(st.CodecID)
		sw.lastClientResized = st.LastClientResized
		if st.NegotiatedWidth > 0 && st.NegotiatedHeight > 0 {
			sw.negotiatedW = int(st.NegotiatedWidth)
			sw.negotiatedH = int(st.NegotiatedHeight)
			sw.hasVideoSize = true
			if shouldAutoFitWindow(sw.spec.Mode, false, 0, 0, sw.negotiatedW, sw.negotiatedH, st.LastClientResized) {
				w, h = popOutSize(sw.spec.Mode, sw.negotiatedW, sw.negotiatedH)
			}
		}
	}
	sw.mu.Unlock()
	if w <= 0 || h <= 0 {
		w, h = sessionDefW, sessionDefH
	}
	sw.show(w, h)
	if s != nil {
		go sw.watchScrcpyEnd(s)
		if sw.spec.Transport == "Companion" && sw.canAutoReconnectMode() {
			go sw.watchAutoUpgrade(s)
		}
	}
}

// attachMiracast binds a live Wireless Miracast DeX receiver session to sw.
func (sw *SessionWindow) attachMiracast(m *dex.MiracastSession) {
	sw.mu.Lock()
	sw.miracastSess = m
	sw.codecLabel = "H.264"
	sw.statusNote = L.MiracastWaitingNote()
	sw.mu.Unlock()
	sw.show(sessionDefW, sessionDefH)
	if m != nil {
		go func() {
			<-m.Done()
			sw.setStatusNote(L.SessionEnded())
		}()
	}
}

// swapScrcpy invalidates the old frame queue at the same instant that it replaces the session.
func (sw *SessionWindow) swapScrcpy(newSess *scrcpy.Session, newTransport, newSerial string) {
	sw.frameMu.Lock()
	sw.mu.Lock()
	if sw.closing {
		sw.mu.Unlock()
		sw.frameMu.Unlock()
		if newSess != nil {
			newSess.Close()
		}
		return
	}
	sw.scrcpySess = newSess
	sw.ready = -1
	sw.frameMu.Unlock()
	if sw.resizeTimer != nil {
		sw.resizeTimer.Stop()
		sw.resizeTimer = nil
	}
	sw.lastResizeBox = ui.Rect{}
	sw.hasSessionSize = false
	sw.sessionW, sw.sessionH = 0, 0
	box := sw.surfaceBox
	sw.spec.Transport = newTransport
	sw.spec.Serial = newSerial
	if newSess != nil {
		st := newSess.Stats()
		sw.codecLabel = codecName(st.CodecID)
		sw.lastClientResized = st.LastClientResized
		if st.NegotiatedWidth > 0 && st.NegotiatedHeight > 0 {
			sw.negotiatedW = int(st.NegotiatedWidth)
			sw.negotiatedH = int(st.NegotiatedHeight)
			sw.hasVideoSize = true
		}
	}
	sw.mu.Unlock()
	sw.onStageBounds(box)
	sw.redraw()
	if newSess != nil {
		go sw.watchScrcpyEnd(newSess)
		if newTransport == "Companion" && sw.canAutoReconnectMode() {
			go sw.watchAutoUpgrade(newSess)
		}
	}
}

func (sw *SessionWindow) canAutoReconnectMode() bool {
	return sw.spec.Mode == SessionModeDeX ||
		sw.spec.Mode == SessionModeDeXFallback ||
		sw.spec.Mode == SessionModeMirror ||
		sw.spec.Mode == SessionModeApp
}

func (sw *SessionWindow) reconnectingNow() bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return sw.reconnecting
}

func (sw *SessionWindow) watchScrcpyEnd(s *scrcpy.Session) {
	<-s.Done()
	sw.mu.Lock()
	closing := sw.closing
	isCurrent := sw.scrcpySess == s
	canHandoff := sw.spec.Mode == SessionModeDeX &&
		sw.dexSess != nil &&
		sw.dexSess.Ready().CtrlPort > 0 &&
		sw.app != nil
	canReconn := sw.app != nil && sw.spec.DeviceKey != "" && sw.canAutoReconnectMode()
	sw.mu.Unlock()
	if closing || !isCurrent || sw.switchingNow() {
		return
	}
	if sw.spec.Mode == SessionModeApp {
		// The old display is gone. Release its forward and guard before negotiating another generation.
		sw.mu.Lock()
		if sw.closing || sw.scrcpySess != s {
			sw.mu.Unlock()
			return
		}
		guard := sw.appGuard
		sw.appGuard = nil
		sw.mu.Unlock()
		if guard != nil {
			guard.Stop()
		}
		s.Close()
		if s.BasicGeneration() != "" {
			sw.mu.Lock()
			if sw.closing || sw.scrcpySess != s {
				sw.mu.Unlock()
				return
			}
			sw.canReconnect = true
			sw.mu.Unlock()
			sw.setStatusNote(L.AppResumeUnlocked())
			return
		}
		if s.Stats().FramesDecoded == 0 {
			sw.mu.Lock()
			sw.canReconnect = true
			sw.mu.Unlock()
			sw.setStatusNote(L.SessionEnded())
			return
		}
	}
	if canHandoff && sw.app.handoffOn() {
		sw.attemptDeXGraceHandoff(s)
		return
	}
	if canReconn {
		sw.attemptFastReconnect(s)
		return
	}
	if err := s.Err(); err != nil {
		if sw.app != nil {
			sw.setStatusNote(sw.app.failed(L.SessionEnded(), err))
		} else {
			sw.setStatusNote(L.SessionEnded())
		}
		return
	}
	sw.setStatusNote(L.SessionEnded())
}

// ReconnectNow manually re-establishes an interrupted DeX, mirror, or app session: over adb when
// the phone may use it, else through Enhanced mode.
func (sw *SessionWindow) ReconnectNow() {
	sw.mu.Lock()
	cur := sw.scrcpySess
	already := sw.reconnecting || sw.closing
	sw.mu.Unlock()
	if already {
		return
	}
	sw.attemptFastReconnect(cur)
}

func (sw *SessionWindow) attemptFastReconnect(failedSess *scrcpy.Session) {
	app := sw.app
	if app == nil || sw.spec.DeviceKey == "" || !sw.canAutoReconnectMode() {
		sw.setStatusNote(L.SessionEnded())
		return
	}
	sw.mu.Lock()
	if sw.closing || sw.scrcpySess != failedSess {
		sw.mu.Unlock()
		return
	}
	sw.reconnecting = true
	sw.canReconnect = false
	sw.reconnectMsg = L.SessionReconnecting()
	sw.mu.Unlock()
	sw.redraw()

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		sw.mu.Lock()
		stillSame := !sw.closing && sw.scrcpySess == failedSess
		sw.mu.Unlock()
		if !stillSame {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		// Reuse a healthy USB or permitted Wi-Fi link before trying the phone service.
		if newSess, newDex, tLbl, ser, err := sw.openADBReplacement(ctx, true); err == nil {
			cancel()
			sw.replaceSession(failedSess, newSess, newDex, tLbl, ser, L.SessionSwitchedADB(tLbl))
			app.RefreshDevices()
			return
		}
		cancel()
		// A slow ADB failure must not consume the Companion's dial and handshake budget.
		peer, done := context.WithTimeout(context.Background(), min(time.Until(deadline), 8*time.Second))
		if newSess, err := sw.openCompanionReplacement(peer); err == nil {
			done()
			sw.replaceSession(failedSess, newSess, nil, "Companion", "", L.SessionReconnectedCompanion())
			return
		}
		done()
		time.Sleep(1500 * time.Millisecond)
	}

	sw.mu.Lock()
	if sw.scrcpySess == failedSess {
		sw.reconnecting = false
		sw.reconnectMsg = ""
		sw.canReconnect = true
	}
	sw.mu.Unlock()
	sw.setStatusNote(L.SessionEnded())
}

// watchAutoUpgrade moves a Companion stream to an available faster local route.
func (sw *SessionWindow) watchAutoUpgrade(compSess *scrcpy.Session) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-compSess.Done():
			return
		case <-tick.C:
		}
		sw.mu.Lock()
		closing := sw.closing
		current := sw.scrcpySess == compSess
		reconn := sw.reconnecting
		sw.mu.Unlock()
		if closing || !current {
			return
		}
		app := sw.app
		if app == nil || reconn {
			continue
		}
		pCtx, pCancel := context.WithTimeout(context.Background(), 15*time.Second)
		ok := sw.adbHealthyForUpgrade(pCtx)
		pCancel()
		if !ok {
			continue
		}

		sw.mu.Lock()
		if sw.closing || sw.scrcpySess != compSess || sw.reconnecting {
			sw.mu.Unlock()
			return
		}
		sw.reconnecting = true
		sw.reconnectMsg = L.SessionUpgradingADB()
		sw.mu.Unlock()
		sw.redraw()

		uCtx, uCancel := context.WithTimeout(context.Background(), 15*time.Second)
		newSess, newDex, tLbl, ser, err := sw.openADBReplacement(uCtx, false)
		uCancel()
		if err == nil {
			sw.replaceSession(compSess, newSess, newDex, tLbl, ser, L.SessionUpgradedADB(tLbl))
			app.RefreshDevices()
			return
		}

		sw.mu.Lock()
		if sw.scrcpySess == compSess {
			sw.reconnecting = false
			sw.reconnectMsg = ""
		}
		sw.mu.Unlock()
		sw.redraw()
	}
}

func (sw *SessionWindow) adbHealthyForUpgrade(ctx context.Context) bool {
	app := sw.app
	if app == nil || sw.spec.DeviceKey == "" {
		return false
	}
	client, _, err := app.ensureADBAndLeases()
	if err != nil {
		return false
	}
	cand, ok := app.findLiveTransportFor(ctx, client, sw.spec.DeviceKey, "")
	return ok && (cand.Transport == adb.TransportUSB || cand.Transport == adb.TransportTLSWiFi && !strings.HasPrefix(cand.Serial, "127.") && app.mayUseWirelessADB(sw.spec.DeviceKey))
}

func (sw *SessionWindow) replaceSession(oldSess, newSess *scrcpy.Session, newDex *dex.LoopbackSession, transport, serial, banner string) {
	sw.mu.Lock()
	if sw.closing || (oldSess != nil && sw.scrcpySess != oldSess) {
		sw.mu.Unlock()
		if newSess != nil {
			newSess.Close()
		}
		if newDex != nil {
			newDex.Stop()
		}
		return
	}
	prevDex := sw.dexSess
	prevGuard := sw.appGuard
	sw.switching = true
	sw.dexSess = newDex
	sw.appGuard = nil
	sw.reconnecting = false
	sw.reconnectMsg = ""
	sw.canReconnect = false
	sw.mu.Unlock()

	sw.swapScrcpy(newSess, transport, serial)

	sw.mu.Lock()
	sw.switching = false
	sw.mu.Unlock()

	go func() {
		if prevGuard != nil {
			prevGuard.Stop()
		}
		if oldSess != nil && oldSess != newSess {
			oldSess.Close()
		}
		if prevDex != nil && prevDex != newDex {
			prevDex.Stop()
		}
	}()
	if sw.spec.Mode == SessionModeApp && serial != "" {
		sw.startADBAppGuardAsync(serial, newSess, sw.spec.AppPackage)
	}
	if banner != "" {
		sw.flashNote(banner)
	}
}

func (sw *SessionWindow) attachAppGuard(g *dex.AppGuardSession) {
	sw.mu.Lock()
	if sw.closing {
		sw.mu.Unlock()
		if g != nil {
			g.Stop()
		}
		return
	}
	prev := sw.appGuard
	sw.appGuard = g
	sw.mu.Unlock()
	if prev != nil && prev != g {
		go prev.Stop()
	}
}

// appIcon returns the app icon bitmap for a SessionModeApp session, dynamically resolving it from
// the desktop icon cache if icons arrived asynchronously after the session launched.
func (sw *SessionWindow) appIcon() *ui.Bitmap {
	sw.mu.Lock()
	icon := sw.spec.AppIcon
	pkg := sw.spec.AppPackage
	devKey := sw.spec.DeviceKey
	sw.mu.Unlock()
	if icon != nil {
		return icon
	}
	if sw.app == nil || pkg == "" {
		return nil
	}
	if bmp := sw.app.appIconByPackage(devKey, pkg); bmp != nil {
		sw.mu.Lock()
		if sw.spec.AppIcon == nil {
			sw.spec.AppIcon = bmp
		}
		sw.mu.Unlock()
		return bmp
	}
	return nil
}

func (sw *SessionWindow) startADBAppGuardAsync(serial string, vSess *scrcpy.Session, pkg string) {
	go func() {
		if vSess == nil || serial == "" || sw.app == nil {
			return
		}
		vdID, ok := vSess.WaitVirtualDisplayID(4 * time.Second)
		if !ok || vdID <= 0 {
			return
		}
		adbClient, _, err := sw.app.ensureADBAndLeases()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		guard, err := dex.StartWindowGuard(ctx, adbClient, serial, vdID, pkg, vSess.BasicGeneration(), func() {
			sw.flashNote(L.AppAtMainScreen())
		})
		if err != nil {
			return
		}
		sw.mu.Lock()
		stillSame := !sw.closing && sw.scrcpySess == vSess
		select {
		case <-vSess.Done():
			stillSame = false
		default:
		}
		sw.mu.Unlock()
		if !stillSame {
			guard.Stop()
			return
		}
		sw.attachAppGuard(guard)
	}()
}

func (sw *SessionWindow) openADBReplacement(ctx context.Context, allowPortScan bool) (*scrcpy.Session, *dex.LoopbackSession, string, string, error) {
	app := sw.app
	client, store, err := app.ensureADBAndLeases()
	if err != nil {
		return nil, nil, "", "", err
	}
	app.rt.coreMu.Lock()
	lib, err := app.ensureCoreLocked()
	app.rt.coreMu.Unlock()
	if err != nil {
		return nil, nil, "", "", err
	}
	cand, ok := app.discoverAndConnectADB(ctx, sw.spec.DeviceKey, allowPortScan)
	if !ok {
		return nil, nil, "", "", fmt.Errorf("no healthy ADB transport")
	}

	sw.mu.Lock()
	hasAudio := sw.audioPlayer != nil
	sw.mu.Unlock()
	if !hasAudio {
		if ap, aErr := lib.OpenAudioPlayer(48000, 2); aErr == nil && ap != nil {
			sw.attachAudio(ap)
		}
	}

	sp := app.streamPrefs()
	tLabel := transportLabel(cand.Transport)
	switch sw.spec.Mode {
	case SessionModeDeX:
		var vSess *scrcpy.Session
		dSess, dErr := dex.StartNativeLoopback(ctx, client, store, cand.Serial, 1920, 1080, 160, 30)
		if dErr == nil {
			ready := dSess.Ready()
			vSess, err = scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
				SessionID:     sw.spec.ID + "-vid",
				Serial:        cand.Serial,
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
			if err == nil {
				return vSess, dSess, tLabel, cand.Serial, nil
			}
			dSess.Stop()
		}
		return nil, nil, "", "", dErr
	case SessionModeDeXFallback:
		var vSess *scrcpy.Session
		vSess, err = scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
			SessionID:     sw.spec.ID,
			Serial:        cand.Serial,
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
		return vSess, nil, tLabel, cand.Serial, err
	case SessionModeApp:
		startArg := strings.TrimSpace(sw.spec.AppPackage)
		w, h, disp := appSize(sp.size)
		var vSess *scrcpy.Session
		vSess, err = scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
			SessionID:  newSessionID("app"),
			Serial:     cand.Serial,
			NewDisplay: disp, MaxSize: sp.size,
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
		return vSess, nil, tLabel, cand.Serial, err
	default:
		var vSess *scrcpy.Session
		vSess, err = scrcpy.StartADB(ctx, client, lib, store, scrcpy.LaunchConfig{
			SessionID:     sw.spec.ID,
			Serial:        cand.Serial,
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
		return vSess, nil, tLabel, cand.Serial, err
	}
}

// openCompanionReplacement opens sw's kind of session again through Enhanced mode (the
// Companion and its UID 2000 daemon); a Native DeX desktop kept by the daemon after the stream
// broke comes back as it was.
func (sw *SessionWindow) openCompanionReplacement(ctx context.Context) (*scrcpy.Session, error) {
	app := sw.app
	d, err := app.reachDaemon(ctx, sw.spec.DeviceKey)
	if err != nil {
		return nil, err
	}
	defer d.close()
	if !d.st.DaemonReady {
		return nil, fmt.Errorf("daemon not ready")
	}
	app.rt.coreMu.Lock()
	lib, err := app.ensureCoreLocked()
	app.rt.coreMu.Unlock()
	if err != nil {
		return nil, err
	}
	var (
		ds  companion.DaemonStreams
		cfg scrcpy.LaunchConfig
	)
	switch sw.spec.Mode {
	case SessionModeDeX, SessionModeDeXFallback:
		ds, cfg, _, _, err = app.daemonDesktopOpen(ctx, d, sw.spec.Mode == SessionModeDeX, "")
	case SessionModeApp:
		startArg := strings.TrimSpace(sw.spec.AppPackage)
		ds, cfg, _, _, err = app.daemonAppOpen(ctx, d, startArg)
	default:
		ds, cfg, _, err = app.daemonMirrorOpen(ctx, d)
	}
	if err != nil {
		return nil, err
	}
	cfg.SessionID = sw.spec.ID
	return app.startDaemonScrcpy(lib, sw, ds, cfg, nil)
}

// handoffDeXToDaemon moves sw's adb Native DeX desktop to Enhanced mode after the cable came
// out: the phone's daemon attaches to the DeX helper's loopback control port within its grace
// window, so the same desktop keeps going without Wireless debugging.
// Returns: whether the desktop now shows through Enhanced mode.
func (sw *SessionWindow) handoffDeXToDaemon(failedSess *scrcpy.Session, dSess *dex.LoopbackSession) bool {
	app := sw.app
	if r, ok := app.RememberedFor(sw.spec.DeviceKey); !ok || r.Companion == nil {
		return false
	}
	spec := dSess.HandoffSpec()
	if spec == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	d, err := app.reachDaemon(ctx, sw.spec.DeviceKey)
	if err != nil {
		return false
	}
	defer d.close()
	if !d.st.DaemonReady || d.st.DaemonProto < companion.DaemonProtoAV {
		return false
	}
	app.rt.coreMu.Lock()
	lib, err := app.ensureCoreLocked()
	app.rt.coreMu.Unlock()
	if err != nil {
		return false
	}
	// The adb pipe must end before the helper accepts another controller.
	dSess.Release()
	ds, cfg, _, _, err := app.daemonDesktopOpen(ctx, d, true, spec)
	if err != nil {
		return false
	}
	cfg.SessionID = sw.spec.ID + "-vid"
	newSess, err := app.startDaemonScrcpy(lib, sw, ds, cfg, nil)
	if err != nil {
		return false
	}
	sw.replaceSession(failedSess, newSess, nil, "Companion", "", L.DeXReattached(L.EnhancedModeLabel()))
	return true
}

func (sw *SessionWindow) attemptDeXGraceHandoff(failedSess *scrcpy.Session) {
	app := sw.app
	client, store, err := app.ensureADBAndLeases()
	if err != nil {
		sw.setStatusNote(L.SessionEnded())
		return
	}
	app.rt.coreMu.Lock()
	lib, lErr := app.ensureCoreLocked()
	app.rt.coreMu.Unlock()
	if lErr != nil {
		sw.setStatusNote(L.SessionEnded())
		return
	}

	sw.mu.Lock()
	dSess := sw.dexSess
	devKey := sw.spec.DeviceKey
	prevSerial := sw.spec.Serial
	sw.mu.Unlock()
	if dSess == nil {
		sw.setStatusNote(L.SessionEnded())
		return
	}

	graceSec := dSess.GraceSec()
	if graceSec <= 0 {
		graceSec = 30
	}
	deadline := time.Now().Add(time.Duration(graceSec) * time.Second)
	triedDaemon := false
	for time.Now().Before(deadline) {
		sw.mu.Lock()
		stillSame := !sw.closing && sw.scrcpySess == failedSess
		sw.mu.Unlock()
		if !stillSame {
			return
		}
		rem := max(int(time.Until(deadline).Seconds())+1, 1)
		sw.setStatusNote(L.DeXReconnecting(rem))

		qCtx, qCancel := context.WithTimeout(context.Background(), 8*time.Second)
		cand, ok := app.findLiveTransportFor(qCtx, client, devKey, prevSerial)
		if ok && cand.Transport != adb.TransportUSB && !app.mayUseWirelessADB(devKey) {
			ok = false
		}
		if !ok && app.connectWirelessFor(qCtx, client, devKey) {
			cand, ok = app.findLiveTransportFor(qCtx, client, devKey, prevSerial)
		}
		qCancel()
		if !ok && !triedDaemon {
			// A parked desktop can also continue through its Companion.
			triedDaemon = true
			if sw.handoffDeXToDaemon(failedSess, dSess) {
				return
			}
		}
		if ok {
			rCtx, rCancel := context.WithTimeout(context.Background(), 12*time.Second)
			ready, rErr := dSess.Reattach(rCtx, cand.Serial)
			if rErr == nil {
				var newSess *scrcpy.Session
				newSess, vErr := scrcpy.StartADB(rCtx, client, lib, store, scrcpy.LaunchConfig{
					SessionID:     sw.spec.ID + "-vid",
					Serial:        cand.Serial,
					DisplayID:     ready.DisplayID,
					MaxFPS:        60,
					VideoBitRate:  12_000_000,
					EnableControl: true,
					Audio:         true,
					InitialWidth:  uint32(ready.Width),
					InitialHeight: uint32(ready.Height),
					OnSession:     sw.onRemoteSession,
					OnDecoded:     sw.decoded,
					OnClipboard:   sw.OnDeviceClipboard,
					OnAudioPCM:    sw.PushAudioPCM,
				})
				rCancel()
				if vErr == nil {
					tLbl := transportLabel(cand.Transport)
					sw.swapScrcpy(newSess, tLbl, cand.Serial)
					sw.flashNote(L.DeXReattached(tLbl))
					app.RefreshDevices()
					return
				}
			} else {
				rCancel()
			}
		}
		time.Sleep(1500 * time.Millisecond)
	}
	if err := failedSess.Err(); err != nil {
		sw.setStatusNote(sw.app.failed(L.SessionEnded(), err))
		return
	}
	sw.setStatusNote(L.SessionEnded())
}

func (sw *SessionWindow) setStatusNote(note string) {
	sw.mu.Lock()
	if sw.noteTimer != nil {
		sw.noteTimer.Stop()
		sw.noteTimer = nil
	}
	sw.statusNote = note
	sw.mu.Unlock()
	sw.redraw()
}

func (sw *SessionWindow) flashNote(note string) {
	sw.mu.Lock()
	if sw.noteTimer != nil {
		sw.noteTimer.Stop()
	}
	sw.statusNote = note
	sw.noteTimer = time.AfterFunc(2500*time.Millisecond, func() {
		sw.mu.Lock()
		if sw.statusNote == note {
			sw.statusNote = ""
		}
		sw.mu.Unlock()
		sw.redraw()
	})
	sw.mu.Unlock()
	sw.redraw()
}

func (sw *SessionWindow) attachAudio(ap *core.AudioPlayer) {
	sw.mu.Lock()
	sw.audioPlayer = ap
	sw.mu.Unlock()
}

// PushAudioPCM plays incoming s16le PCM frames through the WASAPI player unless muted.
func (sw *SessionWindow) PushAudioPCM(pcm []byte) {
	if len(pcm) == 0 {
		return
	}
	sw.mu.Lock()
	muted := sw.audioMuted || sw.closing
	ap := sw.audioPlayer
	sw.mu.Unlock()
	if !muted && ap != nil {
		_ = ap.PushPCM(pcm)
	}
}

// OnDeviceClipboard syncs clipboard text received from Android into the Windows clipboard.
func (sw *SessionWindow) OnDeviceClipboard(text string) {
	if text == "" {
		return
	}
	sw.mu.Lock()
	if text == sw.lastClipText {
		sw.mu.Unlock()
		return
	}
	sw.lastClipText = text
	svc := sw.services
	sw.mu.Unlock()

	if svc != nil {
		svc.Post(func() {
			sw.mu.Lock()
			live := !sw.closing && sw.services == svc
			sw.mu.Unlock()
			if live {
				svc.Clipboard().SetText(text)
			}
		})
	}
	sw.flashNote(L.ClipboardSyncedFromDevice())
}

// SyncClipboardToDevice pushes text from the Windows clipboard to the Android device.
func (sw *SessionWindow) SyncClipboardToDevice(text string) {
	if text == "" {
		return
	}
	sw.mu.Lock()
	s := sw.scrcpySess
	sw.lastClipText = text
	sw.clipSeq++
	seq := sw.clipSeq
	sw.mu.Unlock()
	if s == nil {
		return
	}
	go func() {
		if err := s.SetClipboard(seq, false, text); err == nil {
			sw.flashNote(L.ClipboardSyncedToDevice())
		}
	}()
}

// Screenshot saves the currently rendered NV12 frame as a PNG under Pictures/AndroFuse.
func (sw *SessionWindow) Screenshot() {
	sw.frameMu.Lock()
	idx := sw.shown
	if idx < 0 || idx >= len(sw.slots) {
		sw.frameMu.Unlock()
		return
	}
	sl := sw.slots[idx]
	if sl.w <= 0 || sl.h <= 0 || sl.totalLen == 0 {
		sw.frameMu.Unlock()
		return
	}
	cp := make([]byte, sl.totalLen)
	copy(cp, sl.buf[:sl.totalLen])
	sw.frameMu.Unlock()

	go func() {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.TempDir()
		}
		outPath := filepath.Join(home, "Pictures", "AndroFuse",
			fmt.Sprintf("AndroFuse-%s.png", time.Now().Format("20060102-150405")))
		if err := SaveNV12AsPNG(outPath, sl.w, sl.h, sl.yStride, sl.uvStride, cp[:sl.yLen], cp[sl.yLen:]); err != nil {
			sw.flashNote(sw.app.failed(L.ScreenshotFailed(), err))
			return
		}
		sw.flashNote(L.ScreenshotSaved(filepath.Base(outPath)))
	}()
}

// ToggleRecording starts or stops direct fragmented-MP4 recording without re-encoding.
func (sw *SessionWindow) ToggleRecording() {
	sw.mu.Lock()
	s := sw.scrcpySess
	rec := sw.recording
	recPath := sw.recordPath
	sw.mu.Unlock()
	if s == nil {
		return
	}
	if rec {
		sw.mu.Lock()
		sw.recording = false
		sw.recordPath = ""
		sw.mu.Unlock()
		go func() {
			if err := s.StopRecording(); err != nil {
				sw.flashNote(sw.app.failed(L.RecordingFailed(), err))
				return
			}
			sw.flashNote(L.RecordingSaved(filepath.Base(recPath)))
		}()
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.TempDir()
	}
	outPath := filepath.Join(home, "Videos", "AndroFuse",
		fmt.Sprintf("AndroFuse-%s.mp4", time.Now().Format("20060102-150405")))
	sw.mu.Lock()
	sw.recording = true
	sw.recordPath = outPath
	sw.mu.Unlock()
	go func() {
		if err := s.StartRecording(outPath); err != nil {
			sw.mu.Lock()
			sw.recording = false
			sw.recordPath = ""
			sw.mu.Unlock()
			sw.flashNote(sw.app.failed(L.RecordingFailed(), err))
			return
		}
		sw.flashNote(L.RecordingStarted())
	}()
}

// PushNV12 copies frame planes into a triple-buffered preallocated slot and schedules
// UI-thread D3D11 UpdateYUV without per-frame steady-state heap allocations (INV-04).
func (sw *SessionWindow) PushNV12(f core.NV12Frame, fps float64, avgUs int64) {
	sw.pushFrame(nil, f, fps, avgUs)
}

// pushFrame checks the source while publishing under the same lock order as swapScrcpy.
func (sw *SessionWindow) pushFrame(source *scrcpy.Session, f core.NV12Frame, fps float64, avgUs int64) {
	total := len(f.Y) + len(f.UV)
	if f.Width <= 0 || f.Height <= 0 || total == 0 {
		return
	}
	sw.frameMu.Lock()
	idx := sw.writing
	if idx == sw.shown || idx == sw.ready {
		idx = pickFreeSlot(sw.shown, sw.ready)
		sw.writing = idx
	}
	slot := &sw.slots[idx]
	if cap(slot.buf) < total {
		slot.buf = make([]byte, total)
	} else {
		slot.buf = slot.buf[:total]
	}
	copy(slot.buf[:len(f.Y)], f.Y)
	copy(slot.buf[len(f.Y):total], f.UV)
	slot.yLen = len(f.Y)
	slot.totalLen = total
	slot.w = f.Width
	slot.h = f.Height
	slot.yStride = f.YStride
	slot.uvStride = f.UVStride
	slot.hw = f.Hardware
	slot.decodeUs = f.DecodeUs
	sw.mu.Lock()
	if sw.closing || source != nil && sw.scrcpySess != nil && sw.scrcpySess != source {
		sw.mu.Unlock()
		sw.frameMu.Unlock()
		return
	}
	sw.ready = idx
	sw.writing = pickFreeSlot(sw.shown, sw.ready)
	sw.frameMu.Unlock()

	prevW, prevH, hadSize := sw.negotiatedW, sw.negotiatedH, sw.hasVideoSize
	staleOrientation := source != nil && sw.hasSessionSize &&
		(f.Width > f.Height) != (sw.sessionW > sw.sessionH)
	changed := sw.statusNote != ""
	autoFit := false
	if !staleOrientation {
		changed = changed || prevW != f.Width || prevH != f.Height
		if source == nil || !sw.hasSessionSize {
			autoFit = shouldAutoFitWindow(sw.spec.Mode, hadSize, prevW, prevH, f.Width, f.Height, sw.lastClientResized)
			if autoFit && sw.resizeTimer != nil {
				sw.resizeTimer.Stop()
				sw.resizeTimer = nil
			}
		}
		sw.negotiatedW = f.Width
		sw.negotiatedH = f.Height
		sw.hasVideoSize = true
	}
	sw.lastTelemetry = time.Now()
	sw.measuredFPS = fps
	sw.avgDecodeUs = avgUs
	sw.hwAccelerated = f.Hardware
	sw.statusNote = ""
	sw.mu.Unlock()
	if autoFit {
		sw.scheduleWindowFit(prevW, prevH, f.Width, f.Height)
	}
	if changed {
		sw.stageViews.refresh()
	}

	if win := sw.hostWindow(); win != nil && !sw.updateQueued.Swap(true) {
		win.Update(sw.deliverFrame)
	}
}

// decoded receives the stats of the decoder that produced the frame, including during startup.
func (sw *SessionWindow) decoded(source *scrcpy.Session, f core.NV12Frame, st scrcpy.SessionStats) {
	sw.mu.Lock()
	if !sw.closing && (source == nil || sw.scrcpySess == nil || sw.scrcpySess == source) {
		sw.lastClientResized = st.LastClientResized
	}
	sw.mu.Unlock()
	sw.pushFrame(source, f, st.MeasuredFPS, st.AvgDecodeUs)
}

// onRemoteSession reacts immediately to scrcpy session dimension updates before any queued
// portrait flex-display resize can overwrite a device- or app-initiated rotation.
// Inputs: source is the reporting scrcpy session; w×h is the negotiated stream size; clientResized
// distinguishes our own Resize requests from device/app orientation changes.
// Side effects: cancels pending remote resizes on non-client changes and fits standalone windows.
func (sw *SessionWindow) onRemoteSession(source *scrcpy.Session, w, h uint32, clientResized bool) {
	nw, nh := int(w), int(h)
	if nw <= 0 || nh <= 0 {
		return
	}
	sw.mu.Lock()
	if sw.closing || (source != nil && sw.scrcpySess != nil && sw.scrcpySess != source) {
		sw.mu.Unlock()
		return
	}
	prevW, prevH, hadSize := sw.negotiatedW, sw.negotiatedH, sw.hasVideoSize
	sw.lastClientResized = clientResized
	sw.hasSessionSize = true
	sw.sessionW = nw
	sw.sessionH = nh
	sw.negotiatedW = nw
	sw.negotiatedH = nh
	sw.hasVideoSize = true
	if !clientResized && sw.resizeTimer != nil {
		sw.resizeTimer.Stop()
		sw.resizeTimer = nil
	}
	autoFit := shouldAutoFitWindow(sw.spec.Mode, hadSize, prevW, prevH, nw, nh, clientResized)
	changed := nw != prevW || nh != prevH
	sw.mu.Unlock()
	if autoFit {
		sw.scheduleWindowFit(prevW, prevH, nw, nh)
	}
	if changed {
		sw.stageViews.refresh()
	}
}

// shouldAutoFitWindow reports whether a standalone session window should resize itself to match
// the stream's new dimensions (for example, when a video player enters or exits landscape).
// Notes: Client-initiated flex resizes never fight the user's drag; desktop modes stay user-sized.
func shouldAutoFitWindow(mode SessionMode, hasPrev bool, prevW, prevH, newW, newH int, clientResized bool) bool {
	if clientResized || newW <= 0 || newH <= 0 {
		return false
	}
	switch mode {
	case SessionModeMirror, SessionModeCamera:
		return !hasPrev || newW != prevW || newH != prevH
	case SessionModeApp:
		if !hasPrev {
			// App displays start portrait; only override initial window size if the app opened in landscape.
			return newW > newH
		}
		return newW != prevW || newH != prevH
	default:
		return false
	}
}

// popOutSize chooses an aspect-matched standalone window size for mode and video dimensions.
func popOutSize(mode SessionMode, videoW, videoH int) (int, int) {
	chromeH := int(paneHeaderH) + 1
	switch mode {
	case SessionModeDeX, SessionModeDeXFallback, SessionModeMiracastDeX:
		return sessionDefW, sessionDefH
	case SessionModeApp:
		if videoW <= 0 || videoH <= 0 {
			return appWinPortraitW, appWinPortraitH
		}
		longStage := float64(appWinPortraitH - chromeH)
		scale := longStage / float64(max(videoW, videoH))
		sw := max(int(math.Round(float64(videoW)*scale)), appMinResizePx)
		sh := max(int(math.Round(float64(videoH)*scale)), appMinResizePx-chromeH)
		return sw, sh + chromeH
	case SessionModeMirror, SessionModeCamera:
		if videoW <= 0 || videoH <= 0 {
			if mode == SessionModeCamera {
				return sessionDefW, sessionDefH
			}
			return mirrorDefW, mirrorDefH
		}
		longStage := float64(mirrorDefH - chromeH)
		scale := longStage / float64(max(videoW, videoH))
		sw := max(int(math.Round(float64(videoW)*scale)), sessionMinW)
		sh := max(int(math.Round(float64(videoH)*scale)), sessionMinH-chromeH)
		return sw, sh + chromeH
	default:
		return sessionDefW, sessionDefH
	}
}

// fitWindowContentBounds computes centered ContentBounds and stage size so a standalone window
// matches newW×newH without top/bottom or side letterboxing, clamped inside work.
// Inputs: outer/content are the window's current bounds; stage is the video stage rect; work is
// the hosting monitor's work area; oldW/oldH are the previous stream dimensions (0 if unknown).
// Returns: the new content rectangle and expected video stage dimensions.
func fitWindowContentBounds(outer, content mygo.Rectangle, stage ui.Rect, work mygo.Rectangle, oldW, oldH, newW, newH, minW, minH int) (mygo.Rectangle, ui.Rect) {
	if newW <= 0 || newH <= 0 {
		return content, stage
	}
	chromeH := int(paneHeaderH) + 1
	if stage.H > 0 && content.Height >= int(math.Round(float64(stage.H))) {
		chromeH = content.Height - int(math.Round(float64(stage.H)))
	}
	curStageW := float64(content.Width)
	curStageH := float64(max(content.Height-chromeH, 1))
	if stage.W > 0 && stage.H > 0 {
		curStageW, curStageH = float64(stage.W), float64(stage.H)
	}

	var scale float64
	if oldW > 0 && oldH > 0 {
		scale = min(curStageW/float64(oldW), curStageH/float64(oldH))
	} else {
		scale = max(curStageW, curStageH) / float64(max(newW, newH))
	}
	if scale <= 0 {
		scale = 1
	}

	stageW := float64(newW) * scale
	stageH := float64(newH) * scale

	frameW := max(outer.Width-content.Width, 0)
	frameH := max(outer.Height-content.Height, 0)
	maxStageW := float64(work.Width - frameW)
	maxStageH := float64(work.Height - frameH - chromeH)
	if work.Width > 0 && work.Height > 0 && maxStageW > 0 && maxStageH > 0 {
		if stageW > maxStageW || stageH > maxStageH {
			fit := min(maxStageW/stageW, maxStageH/stageH)
			stageW *= fit
			stageH *= fit
		}
	}

	minStageW := float64(max(minW, 1))
	minStageH := float64(max(minH-chromeH, 1))
	if stageW < minStageW || stageH < minStageH {
		grow := max(minStageW/max(stageW, 1), minStageH/max(stageH, 1))
		if work.Width > 0 && work.Height > 0 && maxStageW > 0 && maxStageH > 0 {
			grow = min(grow, min(maxStageW/max(stageW, 1), maxStageH/max(stageH, 1)))
		}
		if grow > 1 {
			stageW *= grow
			stageH *= grow
		}
	}

	targetStageW := max(int(math.Round(stageW)), minW)
	targetStageH := max(int(math.Round(stageH)), max(minH-chromeH, 1))
	targetW := targetStageW
	targetH := targetStageH + chromeH
	if work.Width > 0 && work.Height > 0 {
		targetW = min(targetW, max(work.Width-frameW, minW))
		targetH = min(targetH, max(work.Height-frameH, minH))
		targetStageW = targetW
		targetStageH = max(targetH-chromeH, 1)
	}

	cx := content.X + content.Width/2
	cy := content.Y + content.Height/2
	x := cx - targetW/2
	y := cy - targetH/2
	if work.Width > 0 && work.Height > 0 {
		leftPad := max(content.X-outer.X, 0)
		topPad := max(content.Y-outer.Y, 0)
		rightPad := max(frameW-leftPad, 0)
		bottomPad := max(frameH-topPad, 0)
		minX := work.X + leftPad
		maxX := work.X + work.Width - rightPad - targetW
		minY := work.Y + topPad
		maxY := work.Y + work.Height - bottomPad - targetH
		if maxX < minX {
			x = minX
		} else {
			x = max(minX, min(x, maxX))
		}
		if maxY < minY {
			y = minY
		} else {
			y = max(minY, min(y, maxY))
		}
	}
	return mygo.Rectangle{X: x, Y: y, Width: targetW, Height: targetH}, ui.Rect{W: float32(targetStageW), H: float32(targetStageH)}
}

// scheduleWindowFit updates a standalone window's aspect ratio on the UI thread after a remote
// rotation or size change.
func (sw *SessionWindow) scheduleWindowFit(oldW, oldH, newW, newH int) {
	sw.mu.Lock()
	win := sw.win
	docked := sw.docked
	closing := sw.closing
	sw.mu.Unlock()
	if closing || docked || win == nil {
		return
	}
	win.Update(func() {
		sw.applyWindowFit(win, oldW, oldH, newW, newH)
	})
}

// applyWindowFit resizes win on the UI thread to match newW×newH, deferring while maximized or
// fullscreen until the window returns to normal windowed state.
// Returns: the fitted stage dimensions and whether win was updated.
func (sw *SessionWindow) applyWindowFit(win *mygo.Window, oldW, oldH, newW, newH int) (ui.Rect, bool) {
	if win == nil || win.IsDestroyed() {
		return ui.Rect{}, false
	}
	sw.mu.Lock()
	if sw.closing || sw.docked || sw.win != win {
		sw.mu.Unlock()
		return ui.Rect{}, false
	}
	if win.IsFullScreen() || win.IsMaximized() {
		if !sw.pendingWindowFit {
			sw.pendingWindowFit = true
			sw.pendingFitOldW, sw.pendingFitOldH = oldW, oldH
		}
		sw.mu.Unlock()
		return ui.Rect{}, false
	}
	sw.pendingWindowFit = false
	stage := sw.surfaceBox
	minW, minH := sessionMinW, sessionMinH
	if sw.spec.Mode == SessionModeApp {
		minW, minH = appMinResizePx, appMinResizePx
	}
	sw.mu.Unlock()

	outer := win.Bounds()
	content := win.ContentBounds()
	work := mygo.Screen.DisplayMatching(outer).WorkArea
	nextCB, nextStage := fitWindowContentBounds(outer, content, stage, work, oldW, oldH, newW, newH, minW, minH)
	if absDiff(nextCB.Width, content.Width) < 4 && absDiff(nextCB.Height, content.Height) < 4 {
		return nextStage, false
	}

	sw.mu.Lock()
	if sw.closing || sw.docked || sw.win != win {
		sw.mu.Unlock()
		return ui.Rect{}, false
	}
	if sw.resizeTimer != nil {
		sw.resizeTimer.Stop()
		sw.resizeTimer = nil
	}
	sw.autoResizeStage = nextStage
	sw.autoResizeUntil = time.Now().Add(900 * time.Millisecond)
	sw.autoResizePending = true
	sw.lastResizeBox = nextStage
	sw.mu.Unlock()

	win.SetContentBounds(nextCB)
	return nextStage, true
}

// applyPendingWindowFit finishes an orientation fit that arrived while win was maximized or fullscreen.
func (sw *SessionWindow) applyPendingWindowFit(win *mygo.Window) {
	if win == nil || win.IsDestroyed() || win.IsFullScreen() || win.IsMaximized() {
		return
	}
	sw.mu.Lock()
	if sw.closing || sw.docked || sw.win != win || !sw.pendingWindowFit || sw.negotiatedW <= 0 || sw.negotiatedH <= 0 {
		sw.mu.Unlock()
		return
	}
	oldW, oldH := sw.pendingFitOldW, sw.pendingFitOldH
	newW, newH := sw.negotiatedW, sw.negotiatedH
	sw.pendingWindowFit = false
	sw.mu.Unlock()
	sw.applyWindowFit(win, oldW, oldH, newW, newH)
}

// rotateAppWindow rotates an Independent App Window between portrait and landscape by swapping its
// stage dimensions (for standalone windows) and requesting a matching flex-display resize.
func (sw *SessionWindow) rotateAppWindow() {
	sw.mu.Lock()
	if sw.closing || sw.spec.Mode != SessionModeApp {
		sw.mu.Unlock()
		return
	}
	s := sw.scrcpySess
	win := sw.win
	docked := sw.docked
	negW, negH := sw.negotiatedW, sw.negotiatedH
	box := sw.surfaceBox
	limit := sw.spec.MaxSize
	if s != nil {
		limit = s.SizeLimit()
	}
	sw.mu.Unlock()
	if s == nil {
		return
	}
	if negW <= 0 || negH <= 0 {
		negW, negH = appWinInitW, appWinInitH
	}
	if !docked && win != nil {
		win.Update(func() {
			if win.IsDestroyed() || win.IsFullScreen() || win.IsMaximized() {
				tw, th := fitRemoteSize(float32(negH), float32(negW), 1, appMinResizePx, appMinResizePx, limit)
				go func() { _ = s.Resize(uint16(tw), uint16(th)) }()
				return
			}
			targetStage, _ := sw.applyWindowFit(win, negW, negH, negH, negW)
			var tw, th int
			if targetStage.W > 0 && targetStage.H > 0 {
				tw, th = fitRemoteSize(targetStage.W, targetStage.H, appWinPixelScale, appMinResizePx, appMinResizePx, limit)
			} else {
				tw, th = fitRemoteSize(float32(negH), float32(negW), 1, appMinResizePx, appMinResizePx, limit)
			}
			go func() { _ = s.Resize(uint16(tw), uint16(th)) }()
		})
		return
	}
	if box.W > 0 && box.H > 0 {
		tw, th := fitRemoteSize(float32(negH), float32(negW), 1, appMinResizePx, appMinResizePx, limit)
		go func() { _ = s.Resize(uint16(tw), uint16(th)) }()
	}
}

// appSize applies the route limit before allocating the display, including on reconnect.
func appSize(limit int) (int, int, string) {
	w, h := appWinInitW, appWinInitH
	if limit > 0 && limit < h {
		w, h = (w*limit/h)&^1, limit&^1
	}
	return w, h, fmt.Sprintf("%dx%d/%d", w, h, appWinInitDPI)
}

func pickFreeSlot(a, b int) int {
	for i := range 3 {
		if i != a && i != b {
			return i
		}
	}
	return 0
}

func (sw *SessionWindow) present() {
	sw.frameMu.Lock()
	if sw.ready < 0 {
		sw.frameMu.Unlock()
		return
	}
	idx := sw.ready
	sw.ready = -1
	sw.shown = idx
	slot := sw.slots[idx]
	sw.frameMu.Unlock()

	if slot.w <= 0 || slot.h <= 0 || slot.totalLen == 0 {
		return
	}
	sw.bmp.UpdateYUV(&ui.YUVImage{
		Format:    ui.NV12,
		Width:     slot.w,
		Height:    slot.h,
		Planes:    [3][]byte{slot.buf[:slot.yLen], slot.buf[slot.yLen:slot.totalLen]},
		Strides:   [3]int{slot.yStride, slot.uvStride},
		Matrix:    ui.BT709,
		FullRange: false,
	})
}

// Close tears down all owned session handles asynchronously off the UI loop and releases leases (INV-03).
func (sw *SessionWindow) Close() {
	sw.mu.Lock()
	if sw.closing {
		sw.mu.Unlock()
		return
	}
	sw.closing = true
	if sw.resizeTimer != nil {
		sw.resizeTimer.Stop()
		sw.resizeTimer = nil
	}
	if sw.noteTimer != nil {
		sw.noteTimer.Stop()
		sw.noteTimer = nil
	}
	s := sw.scrcpySess
	d := sw.dexSess
	guard := sw.appGuard
	m := sw.miracastSess
	ap := sw.audioPlayer
	dexToken := sw.daemonDexToken
	sw.appGuard = nil
	sw.audioPlayer = nil
	win := sw.win
	sw.mu.Unlock()

	if dexToken != "" && sw.app != nil {
		sw.app.dropDaemonDeX(sw.spec.DeviceKey, dexToken)
	}

	if sw.app != nil {
		sw.app.removeSession(sw.spec.ID)
	}
	if win != nil {
		win.Update(func() { win.Close() })
	}

	go func() {
		if guard != nil {
			guard.Stop()
		}
		if s != nil {
			if sw.spec.Mode != SessionModeApp && sw.spec.ScreenOffCap && sw.screenOff {
				_ = s.SetDisplayPower(true)
			}
			s.Close()
		}
		if d != nil {
			d.Stop()
		}
		if m != nil {
			m.Close()
		}
		if ap != nil {
			ap.Close()
		}
		if sw.spec.OnClose != nil {
			sw.spec.OnClose()
		}
		close(sw.closed)
	}()
}

// redraw asks the window hosting sw to draw again.
func (sw *SessionWindow) redraw() {
	if w := sw.hostWindow(); w != nil {
		sw.stageViews.refresh()
	}
}

// FocusWindow shows the session: its pane in the main window when docked, else its own window.
func (sw *SessionWindow) FocusWindow() {
	if sw.Docked() {
		sw.app.dockSession(sw.spec.ID, false)
		return
	}
	sw.mu.Lock()
	w := sw.win
	sw.mu.Unlock()
	if w != nil {
		w.Show()
		w.Focus()
	}
}

// view is the root of sw's own window: the same header as its pane (with dock back and the
// window's buttons), then the picture.
func (sw *SessionWindow) view() {
	c := ui.Current()
	desktopThemes(c)
	c.Root().Style(style.Background(style.Hex(stageBgHex)))

	ui.Column().Key("sess-own").Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		sw.sessionChrome(nil, false, runtime.GOOS == "windows", c.Size())
		ui.Column().Key("sess-own-body").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Background(style.Hex(stageBgHex))).Children(func() {
			sw.content(false)
		})
	})
}

func (sw *SessionWindow) statusStrip() {
	sw.mu.Lock()
	reconn := sw.reconnecting
	msg := sw.reconnectMsg
	canRec := sw.canReconnect
	note := sw.statusNote
	closing := sw.closing
	sw.mu.Unlock()
	if closing || (!reconn && !canRec) {
		return
	}
	k := tok()

	ui.Row().Key("sess-status-strip").Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 12), style.Gap(8), style.Align(style.Center), style.Background(k.sunk)).Children(func() {

		if reconn {
			ui.Spinner().Style(style.Width(14), style.Height(14))
			txt := msg
			if txt == "" {
				txt = L.SessionReconnecting()
			}

			ui.Text(txt).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			return
		}

		ui.Icon(iconWarn).Style(style.Width(14), style.Height(14), style.TextColor(k.warnText))
		txt := note
		if txt == "" {
			txt = L.SessionEnded()
		}

		ui.Text(txt).Style(style.FontSize(sizeSmall), style.TextColor(k.text2), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		ui.Button(L.ActionReconnectNow()).Key("sess-reconn-btn").OnClick(func() {
			go sw.ReconnectNow()
		})
	})
}

// content renders the interactive NV12 D3D11 surface; the telemetry and tools live in the header
// (sessionHeader), so nothing covers the picture.
func (sw *SessionWindow) content(embedded bool) {
	c := ui.Current()
	sw.updateQueued.Store(false)
	sw.present()
	rev := sw.stageViews.mount()
	stage := ui.Box().Key("video-stage").Label(sw.kindWord()).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Background(style.Hex(stageBgHex))).Focusable().AutoFocus()
	stage.TextClient(sw).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			stage.Focus()
			sw.handleInput(ui.InputEvent{Kind: ui.InputPointerDown, Button: e.Button, X: e.X, Y: e.Y})
		case ui.PointerCancel, ui.PointerRelease:
			sw.handleInput(ui.InputEvent{Kind: ui.InputPointerUp, Button: e.Button, X: e.X, Y: e.Y})
		case ui.PointerMove:
			sw.handleMotion(e.X, e.Y, 0, 0, false)
		}
	}).OnPointerMove(func(x, y float32) {
		if sw.input.buttonsHeld == 0 {
			sw.handleMotion(x, y, 0, 0, false)
		}
	}).OnScroll(func(e ui.ScrollEvent) bool { return sw.handleMotion(e.X, e.Y, e.DX, e.DY, true) }).OnKey(func(e ui.KeyEvent) bool {
		if e.Key == ui.KeyEscape && e.Mods&(ui.Ctrl|ui.Alt) == ui.Ctrl|ui.Alt {
			c.Blur()
			c.Toast(L.FocusReleasedHint())
			return true
		}
		return sw.handleInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: e.Key, Mods: e.Mods})
	}).OnKeyUp(func(e ui.KeyEvent) bool {
		return sw.handleInput(ui.InputEvent{Kind: ui.InputKeyUp, Key: e.Key, Mods: e.Mods})
	}).OnFocus(func(on bool) {
		if !on {
			sw.releaseKeys()
		}
	})
	ui.Effect(func() { size := stage.Size().Get(); sw.onStageBounds(ui.Rect{W: size.Width, H: size.Height}) })
	stage.Children(func() {
		picture := ui.Image(sw.bmp).Fit(ui.Contain).Key("video-bmp").Style(style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true)
		sw.mu.Lock()
		sw.services = c
		sw.mu.Unlock()
		if embedded {
			ui.Box().Key("input-target").PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Right(0), style.When(stage.Focused, style.BorderWidth(focusFrameWidth), style.BorderColor(style.Palette.Accent)))
		}
		sw.paintVideo = picture.Repaint
		sw.focusVideo = func() { stage.Focus() }
		ui.OnCleanup(func() {
			sw.mu.Lock()
			defer sw.mu.Unlock()
			if sw.services == c {
				sw.services = nil
				sw.paintVideo = nil
				sw.focusVideo = nil
			}
		})
		ui.Dynamic(func() {
			rev.Get()
			sw.mu.Lock()
			note := sw.statusNote
			sw.mu.Unlock()
			if note != "" {
				ui.Text(note).Key("stage-note").Style(style.Position(style.Absolute), style.Top(gap), style.Left(gap), style.Right(gap), style.Padding(10), style.Radius(radiusMD), style.Background(style.Hex(hudBgDark)), style.TextColor(style.Hex("#FFFFFF"))).PassThrough(true)
			}
		})
	})
}

// sessionChrome refreshes the tools independently of the video element.
func (sw *SessionWindow) sessionChrome(partner *SessionWindow, docked, buttons bool, size ui.Reader[ui.Size]) {
	rev := sw.stageViews.mount()
	ui.Dynamic(func() { rev.Get(); sw.app.sessionHeader(sw, partner, docked, buttons, size.Get()); sw.statusStrip() })
}

// focusStage sends subsequent keys back to the mounted surface.
func (sw *SessionWindow) focusStage() {
	if sw.focusVideo != nil {
		sw.focusVideo()
	}
}

// InsertText forwards committed IME text only.
func (sw *SessionWindow) InsertText(text string, _ bool, _, _ int) {
	sw.handleInput(ui.InputEvent{Kind: ui.InputText, Text: text})
}

// Compose leaves preedit with the local IME.
func (sw *SessionWindow) Compose(string, int, bool, int, int) {}

// EndComposition leaves no pending device edit.
func (sw *SessionWindow) EndComposition() {}

// TextInputState positions the local input method inside the video.
func (sw *SessionWindow) TextInputState() ui.TextInputState {
	return ui.TextInputState{Caret: ui.Rect{X: 20, Y: paneHeaderH + 20, W: 1, H: sizeBody}}
}

// releaseKeys releases held shortcuts when focus moves to another window.
func (sw *SessionWindow) releaseKeys() {
	for k := range sw.input.heldKeys {
		sw.handleInput(ui.InputEvent{Kind: ui.InputKeyUp, Key: k})
	}
	sw.input.buttonsHeld = 0
	sw.input.suppressSpace = false
}

func (sw *SessionWindow) onStageBounds(box ui.Rect) {
	sw.mu.Lock()
	sw.surfaceBox = box
	allowResize := sw.spec.AllowResize && (sw.scrcpySess != nil || sw.dexSess != nil)
	lastBox := sw.lastResizeBox
	current := sw.scrcpySess
	limit := sw.spec.MaxSize
	if current != nil && sw.spec.Mode == SessionModeApp {
		limit = current.SizeLimit()
	}
	if sw.autoResizePending || time.Now().Before(sw.autoResizeUntil) {
		adw := box.W - sw.autoResizeStage.W
		if adw < 0 {
			adw = -adw
		}
		adh := box.H - sw.autoResizeStage.H
		if adh < 0 {
			adh = -adh
		}
		if adw < 40 && adh < 40 {
			sw.autoResizePending = false
			sw.lastResizeBox = box
			sw.mu.Unlock()
			return
		}
		if sw.autoResizePending && time.Now().Before(sw.autoResizeUntil) {
			// Window bounds are still transitioning to the auto-fitted orientation.
			sw.mu.Unlock()
			return
		}
		sw.autoResizePending = false
		sw.autoResizeUntil = time.Time{}
	}
	sw.mu.Unlock()

	if !allowResize || box.W < 240 || box.H < 200 {
		return
	}
	dw := box.W - lastBox.W
	if dw < 0 {
		dw = -dw
	}
	dh := box.H - lastBox.H
	if dh < 0 {
		dh = -dh
	}
	if dw < resizeMinDiff && dh < resizeMinDiff {
		return
	}
	minW, minH := 480, 360
	scale := float32(1)
	if sw.spec.Mode == SessionModeApp {
		minW, minH = appMinResizePx, appMinResizePx
		scale = appWinPixelScale
	}
	targetW, targetH := fitRemoteSize(box.W, box.H, scale, minW, minH, limit)

	sw.mu.Lock()
	if sw.closing || current != sw.scrcpySess {
		sw.mu.Unlock()
		return
	}
	sw.lastResizeBox = box
	if sw.resizeTimer != nil {
		sw.resizeTimer.Stop()
	}
	sw.resizeTimer = time.AfterFunc(280*time.Millisecond, func() {
		sw.applyRemoteResize(current, targetW, targetH)
	})
	sw.mu.Unlock()
}

// fitRemoteSize computes 16px-aligned virtual display dimensions for boxW×boxH while preserving
// aspect ratio under orientation-aware caps (2560×1600 landscape, 1600×2560 portrait) and limit.
func fitRemoteSize(boxW, boxH, scale float32, minW, minH, limit int) (int, int) {
	if boxW <= 0 || boxH <= 0 {
		return clampEven(minW, minW, 2560), clampEven(minH, minH, 2560)
	}
	w := float64(boxW * scale)
	h := float64(boxH * scale)
	maxW, maxH := 2560.0, 1600.0
	if boxH > boxW {
		maxW, maxH = 1600.0, 2560.0
	}
	if w > maxW || h > maxH {
		k := min(maxW/w, maxH/h)
		w *= k
		h *= k
	}
	if limit > 0 && max(w, h) > float64(limit) {
		k := float64(limit) / max(w, h)
		w *= k
		h *= k
	}
	loW, loH := minW, minH
	if limit > 0 {
		loW = min(loW, limit)
		loH = min(loH, limit)
	}
	hiW, hiH := int(maxW), int(maxH)
	if limit > 0 {
		hiW = min(hiW, limit)
		hiH = min(hiH, limit)
	}
	return clampEven(int(math.Round(w)), loW, hiW), clampEven(int(math.Round(h)), loH, hiH)
}

// applyRemoteResize ignores resize work queued before a handoff or reconnect.
func (sw *SessionWindow) applyRemoteResize(current *scrcpy.Session, w, h int) {
	sw.mu.Lock()
	if sw.closing || current != sw.scrcpySess {
		sw.mu.Unlock()
		return
	}
	s := sw.scrcpySess
	d := sw.dexSess
	dexToken := sw.daemonDexToken
	devKey := sw.spec.DeviceKey
	negW, negH := sw.negotiatedW, sw.negotiatedH
	sw.mu.Unlock()

	if absDiff(w, negW) < 16 && absDiff(h, negH) < 16 {
		return
	}
	if d != nil {
		_, _ = d.Resize(w, h, 160, 4*time.Second)
		return
	}
	if sw.spec.Mode == SessionModeDeX && dexToken != "" && sw.app != nil {
		sw.app.resizeDaemonDeX(devKey, dexToken, w, h, 160)
		return
	}
	if s != nil && (sw.spec.Mode == SessionModeApp || sw.spec.Mode == SessionModeDeXFallback) {
		_ = s.Resize(uint16(w), uint16(h))
	}
}

func (sw *SessionWindow) handleInput(ev ui.InputEvent) bool {
	sw.mu.Lock()
	box := sw.surfaceBox
	vw, vh := sw.negotiatedW, sw.negotiatedH
	touchMode := sw.touchMode
	s := sw.scrcpySess
	m := sw.miracastSess
	win := sw.win
	sw.mu.Unlock()

	if box.W <= 0 || box.H <= 0 || vw <= 0 || vh <= 0 {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyF11 && win != nil {
			win.SetFullScreen(!win.IsFullScreen())
			return true
		}
		return false
	}

	act := sw.input.Translate(ev, box, vw, vh)
	return sw.dispatchInput(ev, act, s, m, touchMode, vw, vh)
}

// handleMotion maps pointer moves and wheel deltas to the letterboxed image.
func (sw *SessionWindow) handleMotion(x, y, dx, dy float32, scroll bool) bool {
	sw.mu.Lock()
	box, vw, vh, s, m, touch := sw.surfaceBox, sw.negotiatedW, sw.negotiatedH, sw.scrcpySess, sw.miracastSess, sw.touchMode
	sw.mu.Unlock()
	if vw <= 0 || vh <= 0 {
		return false
	}
	act := sw.input.motion(x, y, dx, dy, scroll, box, vw, vh)
	return sw.dispatchInput(ui.InputEvent{}, act, s, m, touch, vw, vh)
}

// dispatchInput forwards an action to the session that owned its surface.
func (sw *SessionWindow) dispatchInput(ev ui.InputEvent, act TranslatedInput, s *scrcpy.Session, m *dex.MiracastSession, touchMode bool, vw, vh int) bool {
	switch act.Kind {
	case ActionNone:
		return false
	case ActionToggleFullscreen:
		sw.toggleFullScreen()
		return true
	case ActionReleaseFocus:
		sw.mu.Lock()
		sw.statusNote = L.FocusReleasedHint()
		sw.mu.Unlock()
		sw.redraw()
		return true
	case ActionTouch:
		if m != nil {
			px := uint16(min(max(int(act.VideoX), 0), max(vw-1, 0)))
			py := uint16(min(max(int(act.VideoY), 0), max(vh-1, 0)))
			if act.TouchAction == scrcpy.ActionHoverMove {
				// UIBC GENERIC move is touch-drag; ignore passive hover when no button is down.
				return true
			}
			if act.Button == scrcpy.ButtonSecondary {
				if act.TouchAction == scrcpy.ActionDown {
					// Miracast DeX opens right-click context menu via ~720ms stationary press.
					go func() {
						_ = m.SendPointer(0, px, py)
						for range 12 {
							time.Sleep(60 * time.Millisecond)
							_ = m.SendPointer(2, px, py)
						}
						_ = m.SendPointer(1, px, py)
					}()
				}
				return true
			}
			var mAct uint8
			switch act.TouchAction {
			case scrcpy.ActionDown:
				mAct = 0
			case scrcpy.ActionUp:
				mAct = 1
			case scrcpy.ActionMove:
				mAct = 2
			}
			go func() { _ = m.SendPointer(mAct, px, py) }()
			return true
		}
		if s == nil {
			return false
		}
		if sw.spec.Mode == SessionModeApp && act.Button == scrcpy.ButtonSecondary {
			if act.TouchAction == scrcpy.ActionDown {
				go sw.pressKey("back")
			}
			return true
		}
		pointerID := scrcpy.PointerIDMouse
		if touchMode {
			if act.TouchAction == scrcpy.ActionHoverMove {
				return true
			}
			pointerID = scrcpy.PointerIDGenericFinger
		}
		var pressure uint16
		if act.TouchAction == scrcpy.ActionDown || act.TouchAction == scrcpy.ActionMove {
			pressure = 0xFFFF
		}
		go func() {
			_ = s.InjectTouch(
				act.TouchAction, pointerID,
				act.VideoX, act.VideoY,
				uint16(vw), uint16(vh),
				pressure, act.Button, act.ButtonsHeld,
			)
		}()
		return true
	case ActionScroll:
		if m != nil {
			px := uint16(min(max(int(act.VideoX), 0), max(vw-1, 0)))
			startY := min(max(int(act.VideoY), 64), max(vh-64, 64))
			step := int(act.VScroll * 72)
			if step != 0 {
				go func() {
					_ = m.SendPointer(0, px, uint16(startY))
					cur := startY
					for range 4 {
						time.Sleep(14 * time.Millisecond)
						cur = min(max(cur+step/4, 0), max(vh-1, 0))
						_ = m.SendPointer(2, px, uint16(cur))
					}
					_ = m.SendPointer(1, px, uint16(cur))
				}()
			}
			return true
		}
		if s == nil {
			return false
		}
		go func() {
			_ = s.InjectScroll(
				act.VideoX, act.VideoY,
				uint16(vw), uint16(vh),
				act.HScroll, act.VScroll, act.ButtonsHeld,
			)
		}()
		return true
	case ActionKey:
		if s == nil {
			return false
		}
		if sw.spec.Mode == SessionModeApp {
			switch act.Keycode {
			case scrcpy.KeycodeHome, scrcpy.KeycodeAppSwitch:
				return true
			case scrcpy.KeycodeBack:
				if act.KeyAction == scrcpy.KeyActionDown {
					go sw.pressKey("back")
				}
				return true
			}
		}
		if act.KeyAction == scrcpy.KeyActionDown &&
			ev.Key == ui.KeyV &&
			(ev.Mods&ui.Ctrl) != 0 {
			sw.mu.Lock()
			svc := sw.services
			sw.mu.Unlock()

			if svc != nil {
				if clip := svc.Clipboard().Text(); clip != "" {
					sw.SyncClipboardToDevice(clip)
				}
			}
		}
		go func() {
			_ = s.InjectKeycode(act.KeyAction, act.Keycode, 0, act.MetaState)
		}()
		return true
	case ActionText:
		if s == nil {
			return false
		}
		go func() {
			_ = s.InjectText(act.Text)
		}()
		return true
	}
	return false
}

func clampEven(v, lo, hi int) int {
	if v < lo {
		v = lo
	} else if v > hi {
		v = hi
	}
	return (v / resizeSnapPx) * resizeSnapPx
}

func absDiff(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

func codecName(id uint32) string {
	switch id {
	case core.CodecH265:
		return "H.265"
	case core.CodecH264:
		return "H.264"
	default:
		return "Video"
	}
}
