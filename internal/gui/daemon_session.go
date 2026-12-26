package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// daemonReach is a paired phone's Companion, reached and asked for its status, ready to open
// Enhanced mode sessions.
type daemonReach struct {
	route companionRoute
	hash  string
	r     RememberedDevice
	b     CompanionBinding
	tok   string
	addr  string
	st    companion.DeviceStatus
	// c is the connection the status came over; the first session reuses it, saving a TLS
	// handshake and authentication on every launch.
	c *companion.Client
}

// close releases the status connection when no session took it.
func (d *daemonReach) close() {
	if d != nil && d.c != nil {
		_ = d.c.Close()
		d.c = nil
	}
}

// reachDaemon connects to hash's Companion (findCompanion) and reads its status.
// Side effects: stores the status as the phone's latest (peerStatus).
func (a *App) reachDaemon(ctx context.Context, hash string) (*daemonReach, error) {
	r, ok := a.RememberedFor(hash)
	if !ok || r.Companion == nil {
		return nil, errors.New(L.CompanionNotPaired())
	}
	b := *r.Companion
	tok, err := openSecret(b.SealedToken)
	if err != nil {
		return nil, err
	}
	c, addr, route, err := a.findCompanionRoute(ctx, hash, b, string(tok))
	if err != nil {
		return nil, err
	}
	st, err := a.authenticatedStatus(ctx, r, c)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	a.update(func() {
		if a.peerStatus == nil {
			a.peerStatus = make(map[string]companion.DeviceStatus)
		}
		a.peerStatus[hash] = st
	})
	return &daemonReach{hash: hash, r: r, b: b, tok: string(tok), addr: addr, st: st, c: c, route: route}, nil
}

// openDaemon opens one Enhanced mode session on d. When the daemon fails because its
// scrcpy-server or helper copy is missing or replaced, it repairs the copies (repairDaemon) once
// and tries again.
func (a *App) openDaemon(ctx context.Context, d *daemonReach, req companion.DaemonStreamRequest) (companion.DaemonStreams, error) {
	ds, err := a.openDaemonOnce(ctx, d, req)
	if err == nil || !daemonCopiesBroken(err) {
		return ds, err
	}
	if rErr := a.repairDaemon(ctx, d); rErr != nil {
		return ds, fmt.Errorf("%w (repairing Enhanced mode: %v)", err, rErr)
	}
	return a.openDaemonOnce(ctx, d, req)
}

func (a *App) openDaemonOnce(ctx context.Context, d *daemonReach, req companion.DaemonStreamRequest) (companion.DaemonStreams, error) {
	c := d.c
	d.c = nil
	if c == nil {
		var err error
		if c, err = companion.Dial(ctx, d.addr, d.tok, d.b.Fingerprint); err != nil {
			return companion.DaemonStreams{}, err
		}
	}
	return companion.OpenDaemonStream(ctx, c, d.addr, d.tok, d.b.Fingerprint, req)
}

// daemonCopiesBroken reports whether a `daemon.open` error comes from the daemon's own
// scrcpy-server or helper copy (missing, deleted or replaced), which restoring or restarting it repairs.
func daemonCopiesBroken(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "scrcpy-server exited prematurely") ||
		strings.Contains(msg, "scrcpy-server verification failed") ||
		strings.Contains(msg, "JAR integrity mismatch") ||
		strings.Contains(msg, "NoSuchFileException") ||
		strings.Contains(msg, "FileNotFoundException") ||
		strings.Contains(msg, "ENOENT") ||
		strings.Contains(msg, "Untrusted owner")
}

// repairDaemon puts the phone daemon's scrcpy-server and helper copies back. A current daemon
// (DaemonProtoAV) takes them through the Companion (`daemon.file`) and checks each against the
// copy it pinned. An older service can be restarted over USB or encrypted Wi-Fi ADB.
// Side effects: may run dex.StartDaemon on the phone.
func (a *App) repairDaemon(ctx context.Context, d *daemonReach) error {
	if d.st.DaemonProto >= companion.DaemonProtoAV {
		repaired := 0
		var firstErr error
		recordErr := func(err error) {
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if srv, err := scrcpy.FindCachedServer(); err != nil {
			recordErr(err)
		} else if err := a.sendDaemonFile(ctx, d, "scrcpy", srv); err != nil {
			recordErr(err)
		} else {
			repaired++
		}
		if d.st.DaemonProto >= companion.DaemonProtoApp {
			if jar, err := scrcpy.FindAppServer(); err != nil {
				recordErr(err)
			} else if err := a.sendDaemonFile(ctx, d, "app-server", jar); err != nil {
				recordErr(err)
			} else {
				repaired++
			}
		}
		// The daemon refuses a helper other than the one it started from (another AndroFuse
		// version), which only a restart over USB replaces; restoring scrcpy/app-server still helps.
		if helper, hErr := dex.FindHelperJar(); hErr == nil {
			if err := a.sendDaemonFile(ctx, d, "helper", helper); err == nil {
				repaired++
			}
		}
		if repaired > 0 {
			return nil
		}
		if firstErr != nil {
			return firstErr
		}
		return errors.New("could not restore Enhanced mode files")
	}
	if !a.hasUSBADB(d.hash) && !a.hasOnlineWirelessADB(d.hash) {
		return errors.New(L.EnhancedNeedsUSB(d.r.displayName()))
	}
	cand, ok := a.discoverAndConnectADB(ctx, d.hash, false)
	if !ok {
		return errors.New(L.EnhancedNeedsUSB(d.r.displayName()))
	}
	client, _, err := a.ensureADBAndLeases()
	if err != nil {
		return err
	}
	if err := dex.StartDaemon(ctx, client, cand.Serial, companionPackage); err != nil {
		return err
	}
	// The new daemon hands its Binder to the Companion within a few seconds.
	for range 20 {
		if c, dErr := companion.Dial(ctx, d.addr, d.tok, d.b.Fingerprint); dErr == nil {
			st, sErr := a.authenticatedStatus(ctx, d.r, c)
			_ = c.Close()
			if sErr == nil && st.DaemonReady {
				d.st = st
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return errors.New("Enhanced mode did not restart")
}

// sendDaemonFile streams the file at path to d's daemon as kind (Client.SendDaemonFile).
func (a *App) sendDaemonFile(ctx context.Context, d *daemonReach, kind, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c, err := companion.Dial(ctx, d.addr, d.tok, d.b.Fingerprint)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.SendDaemonFile(ctx, kind, raw)
}

// daemonAudio reports whether an Enhanced mode session on a phone reporting st should carry
// its sound: when Settings plays sound, the daemon streams it (DaemonProtoAV), and the link is
// not a relay, which cannot carry raw PCM (1.5 Mbit/s) beside the picture.
func (a *App) daemonAudio(st companion.DeviceStatus, relayed bool) bool {
	return a.streamPrefs().audio && st.DaemonProto >= companion.DaemonProtoAV && !relayed
}

// startDaemonScrcpy starts the scrcpy session for sw on daemon streams ds, plays their sound
// through sw (opening its player when needed) and passes each frame to also as well (nil for none).
// Side effects: closes ds on failure.
func (a *App) startDaemonScrcpy(lib *core.Lib, sw *SessionWindow, ds companion.DaemonStreams, cfg scrcpy.LaunchConfig, also func(core.NV12Frame)) (*scrcpy.Session, error) {
	var vSess *scrcpy.Session
	cfg.OnSession = sw.onRemoteSession
	cfg.OnDecoded = sw.decoded
	cfg.OnFrame = also
	if cfg.VideoSource != "camera" {
		cfg.OnClipboard = sw.OnDeviceClipboard
	}
	cfg.OnAudioPCM = sw.PushAudioPCM
	var opened *core.AudioPlayer
	if ds.Audio != nil {
		sw.mu.Lock()
		hasPlayer := sw.audioPlayer != nil
		sw.mu.Unlock()
		if !hasPlayer {
			if ap, err := lib.OpenAudioPlayer(48000, 2); err == nil && ap != nil {
				opened = ap
				sw.attachAudio(ap)
			}
		}
	}
	var err error
	vSess, err = scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, ds.Video, ds.Ctrl, true, cfg)
	if err != nil {
		if opened != nil {
			sw.attachAudio(nil)
			opened.Close()
		}
		_ = ds.Video.Close()
		if ds.Ctrl != nil {
			_ = ds.Ctrl.Close()
		}
		if ds.Audio != nil {
			_ = ds.Audio.Close()
		}
		return nil, err
	}
	vSess.AttachAudio(ds.Audio)
	sw.mu.Lock()
	if ds.DexToken != "" {
		sw.daemonDexToken = ds.DexToken
	}
	sw.mu.Unlock()
	return vSess, nil
}

// daemonMirrorOpen opens the phone's own screen with touch, keys and (daemonAudio) sound on d.
// Returns: the streams, the session's config and the FPS cap it asked for.
func (a *App) daemonMirrorOpen(ctx context.Context, d *daemonReach) (companion.DaemonStreams, scrcpy.LaunchConfig, int, error) {
	bitRate, maxFPS, maxSize, codecStr, codecID, relayed := a.streamProfileForRoute(d.route, false)
	ds, err := a.openDaemon(ctx, d, companion.DaemonStreamRequest{
		MaxSize: maxSize,
		BitRate: bitRate,
		MaxFPS:  maxFPS,
		Codec:   codecStr,
		Control: true,
		Audio:   a.daemonAudio(d.st, relayed),
	})
	cfg := scrcpy.LaunchConfig{
		EnableControl: true,
		MaxSize:       maxSize,
		MaxFPS:        float64(maxFPS),
		CodecID:       codecID,
		InitialWidth:  1080,
		InitialHeight: 1920,
	}
	return ds, cfg, maxFPS, err
}

// daemonDesktopOpen opens a desktop on d: Samsung Native DeX when wantDeX and the phone is a
// Samsung, else (or when DeX fails) a clearly labelled virtual desktop (`INV-06`). attach, when
// set, is a LoopbackSession.HandoffSpec: the daemon takes over that DeX desktop instead, and no
// other desktop is opened when that fails.
// Returns: the streams, the config, the mode that opened and its FPS cap.
func (a *App) daemonDesktopOpen(ctx context.Context, d *daemonReach, wantDeX bool, attach string) (companion.DaemonStreams, scrcpy.LaunchConfig, SessionMode, int, error) {
	if !d.st.DaemonTrustedDisplay {
		return companion.DaemonStreams{}, scrcpy.LaunchConfig{}, "", 0, errors.New("daemon trusted display unavailable")
	}
	bitRate, maxFPS, _, codecStr, codecID, relayed := a.streamProfileForRoute(d.route, true)
	audio := a.daemonAudio(d.st, relayed)
	dexSpec, fallbackDisp := "dex:1920x1080/160", "1920x1080/200"
	initW, initH := uint32(1920), uint32(1080)
	if relayed {
		dexSpec, fallbackDisp = "dex:1280x720/140", "1280x720/160"
		initW, initH = 1280, 720
	}
	if attach != "" {
		dexSpec = attach
	}
	cfg := scrcpy.LaunchConfig{
		EnableControl: true,
		MaxFPS:        float64(maxFPS),
		CodecID:       codecID,
		VideoBitRate:  bitRate,
		InitialWidth:  initW,
		InitialHeight: initH,
	}
	if attach != "" || (wantDeX && isSamsungRemembered(d.r)) {
		ds, err := a.openDaemon(ctx, d, companion.DaemonStreamRequest{
			BitRate:    bitRate,
			MaxFPS:     maxFPS,
			Codec:      codecStr,
			NewDisplay: dexSpec,
			Control:    true,
			Audio:      audio,
		})
		if err == nil || attach != "" {
			return ds, cfg, SessionModeDeX, maxFPS, err
		}
		// Record the primary Native DeX failure before falling back so Save logs retains it.
		_ = a.failed(L.FailDeX(), err)
	}
	cfg.NewDisplay, cfg.FlexDisplay = fallbackDisp, true
	ds, err := a.openDaemon(ctx, d, companion.DaemonStreamRequest{
		BitRate:     bitRate,
		MaxFPS:      maxFPS,
		Codec:       codecStr,
		NewDisplay:  fallbackDisp,
		FlexDisplay: true,
		Control:     true,
		Audio:       audio,
	})
	return ds, cfg, SessionModeDeXFallback, maxFPS, err
}

// daemonAppOpen negotiates a verified display with the paired phone for this package.
// Returns: the streams, the config, the FPS and size caps it asked for.
func (a *App) daemonAppOpen(ctx context.Context, d *daemonReach, startArg string) (companion.DaemonStreams, scrcpy.LaunchConfig, int, int, error) {
	if !d.st.DaemonTrustedDisplay || d.st.DaemonProto < companion.DaemonProtoApp {
		return companion.DaemonStreams{}, scrcpy.LaunchConfig{}, 0, 0, scrcpy.ErrIsolation
	}
	bitRate, maxFPS, maxSize, codecStr, codecID, relayed := a.streamProfileForRoute(d.route, false)
	generation := scrcpy.NewGeneration()
	policy := "isolated"
	if d.st.DaemonProto >= companion.DaemonProtoWindows {
		policy = "auto"
	}
	w, h, newDisp := appSize(maxSize)
	ds, err := a.openDaemon(ctx, d, companion.DaemonStreamRequest{
		MaxSize:               maxSize,
		Generation:            generation,
		AppDisplayPolicy:      policy,
		BitRate:               bitRate,
		MaxFPS:                maxFPS,
		Codec:                 codecStr,
		NewDisplay:            newDisp,
		HideSystemDecorations: true,
		FlexDisplay:           true,
		StartApp:              startArg,
		Control:               true,
		// Only request app-window audio from daemons that isolate per-app UID audio (`DaemonProtoAppAudio`);
		// older daemons would open global REMOTE_SUBMIX and hijack unrelated phone/Bluetooth playback.
		Audio: a.daemonAudio(d.st, relayed) && d.st.DaemonProto >= companion.DaemonProtoAppAudio,
	})
	cfg := scrcpy.LaunchConfig{
		Generation:            generation,
		AppReceipt:            ds.AppReceipt,
		AllowInteractive:      policy == "auto",
		DisplayID:             ds.DisplayID,
		MaxSize:               maxSize,
		NewDisplay:            newDisp,
		FlexDisplay:           true,
		HideSystemDecorations: true,
		StartAppPackage:       startArg,
		EnableControl:         true,
		MaxFPS:                float64(maxFPS),
		CodecID:               codecID,
		VideoBitRate:          bitRate,
		InitialWidth:          uint32(w),
		InitialHeight:         uint32(h),
	}
	return ds, cfg, maxFPS, maxSize, err
}

// daemonCameraOpen opens the phone camera facing (1280×720, 30 fps) with its microphone on d.
// Notes: needs DaemonProtoAV; over a relay the microphone stays off and the bit rate is lower.
func (a *App) daemonCameraOpen(ctx context.Context, d *daemonReach, facing string) (companion.DaemonStreams, scrcpy.LaunchConfig, error) {
	if d.st.DaemonProto < companion.DaemonProtoAV {
		return companion.DaemonStreams{}, scrcpy.LaunchConfig{}, errors.New(L.EnhancedNeedsUSB(d.r.displayName()))
	}
	_, _, _, _, _, relayed := a.streamProfileForRoute(d.route, false)
	bitRate := 6_000_000
	if relayed {
		bitRate = 2_000_000
	}
	ds, err := a.openDaemon(ctx, d, companion.DaemonStreamRequest{
		BitRate:      bitRate,
		Codec:        "h264",
		VideoSource:  "camera",
		CameraFacing: facing,
		CameraSize:   "1280x720",
		CameraFPS:    30,
		Audio:        !relayed,
		AudioSource:  "mic",
	})
	cfg := scrcpy.LaunchConfig{
		VideoSource:   "camera",
		CameraFacing:  facing,
		CodecID:       scrcpy.CodecH264,
		InitialWidth:  1280,
		InitialHeight: 720,
	}
	return ds, cfg, err
}

// launchDaemonSession reaches hash's Companion and, when Enhanced mode runs, opens one session
// with open and shows it; when it does not run, it opens the activation dialog, which continues
// with thenOpen (`openAs*`).
// Side effects: progress and failures show on the phone's card (failText).
func (a *App) launchDaemonSession(hash, pkg, failText string, thenOpen int, open func(ctx context.Context, d *daemonReach, lib *core.Lib) (*SessionWindow, *scrcpy.Session, int, int, error)) {
	r, ok := a.RememberedFor(hash)
	if !ok || r.Companion == nil {
		a.notify(L.CompanionNotPaired())
		return
	}
	fail := func(err error) {
		note := a.failed(failText, err)
		if errors.Is(err, scrcpy.ErrGrantLocked) || strings.Contains(err.Error(), "app display locked") {
			note = L.AppNeedsUnlock()
		} else if errors.Is(err, scrcpy.ErrIsolation) || strings.Contains(err.Error(), "isolated display") {
			note = L.IsolationUnavailable()
		} else {
			a.update(func() { a.deviceNotice = note })
		}
		a.setCardWork(hash, cardWork{Note: note})
	}
	var finish func()
	if pkg != "" {
		finish = a.beginAppLaunch(hash, pkg)
		if finish == nil {
			return
		}
	}
	a.setCardWork(hash, cardWork{Busy: L.CardReaching(r.displayName())})
	go func() {
		if finish != nil {
			defer finish()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
		defer cancel()
		d, err := a.reachDaemon(ctx, hash)
		if err != nil {
			fail(err)
			return
		}
		defer d.close()
		if !d.c.PeerInfo().Permissions.ScreenShare || d.st.Permissions != nil && !d.st.Permissions.ScreenShare {
			a.setCardWork(hash, cardWork{Note: L.ShareUnavailable()})
			return
		}
		if !d.st.DaemonReady {
			a.setCardWork(hash, cardWork{})
			a.OpenActivateModal(hash, thenOpen)
			return
		}
		a.rt.coreMu.Lock()
		lib, lErr := a.ensureCoreLocked()
		a.rt.coreMu.Unlock()
		if lErr != nil {
			a.setCardWork(hash, cardWork{})
			a.notify(a.failed(L.FailEngine(), lErr))
			return
		}
		sw, vSess, w, h, err := open(ctx, d, lib)
		if err != nil {
			fail(err)
			return
		}
		a.setCardWork(hash, cardWork{})
		a.addSession(sw)
		a.runOnMain(func() { sw.attachScrcpy(vSess, nil, w, h) })
	}()
}

// dropDaemonDeX ends the Native DeX desktop hash's daemon keeps after the window showing it
// closed, instead of leaving it for its grace period (`INV-03`).
func (a *App) dropDaemonDeX(hash, token string) {
	if token == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		d, err := a.reachDaemon(ctx, hash)
		if err != nil {
			return
		}
		defer d.close()
		_ = d.c.DropDaemonDeX(ctx, token)
	}()
}

// resizeDaemonDeX resizes the active Native DeX loopback identified by token through hash's
// Companion daemon (`DaemonProtoAppAudio`+).
func (a *App) resizeDaemonDeX(hash, token string, width, height, dpi int) {
	if hash == "" || token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	d, err := a.reachDaemon(ctx, hash)
	if err != nil {
		return
	}
	defer d.close()
	if d.st.DaemonProto < companion.DaemonProtoAppAudio {
		return
	}
	_, _ = d.c.ResizeDaemonDeX(ctx, token, width, height, dpi)
}
