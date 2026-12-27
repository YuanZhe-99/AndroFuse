// Package androidhost implements the optional Android Companion host state,
// graded permission controls (`INV-09`), and scrubbed telemetry/audit log (`INV-08`).
package androidhost

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/atomicfile"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/YuanZhe-99/MyGo-Helper/fsutil"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"
	"github.com/YuanZhe-99/MyGo-Network/orchestrator"
	"github.com/YuanZhe-99/MyGo-UI/tray"
	"github.com/egoist/mygo/ui"
)

// hostViews delivers Companion state changes to mounted mobile views without rebuilding their scroll containers.
type hostViews struct{ mounts tray.FlyoutHost[hostMount] }

type hostMount struct {
	context        *ui.Context
	revision       *ui.Signal[uint64]
	queued, closed atomic.Bool
}

// mount subscribes the current window to Host notifications and theme changes until unmount.
func (v *hostViews) mount() *ui.Signal[uint64] {
	m := v.mounts.Mount(func() *hostMount { return &hostMount{context: ui.Current(), revision: ui.NewSignal(uint64(0))} })
	ui.Watch(func() bool { return m.context.Theme().Dark }, func(dark, old bool) {
		if old != dark {
			m.revision.Set(m.revision.Peek() + 1)
		}
	})
	ui.OnCleanup(func() { m.closed.Store(true) })
	return m.revision
}

// refresh coalesces background Host updates onto each live window's UI thread.
func (v *hostViews) refresh() {
	for _, m := range v.mounts.Snapshot() {
		if !m.closed.Load() && !m.queued.Swap(true) {
			m.context.Post(func() {
				m.queued.Store(false)
				if !m.closed.Load() {
					m.revision.Set(m.revision.Peek() + 1)
				}
			})
		}
	}
}

// legacyListenPort is the fixed TCP port builds before random ports used and saved.
const legacyListenPort = 27189

// wirelessADBPairTTL bounds how long a phone keeps a discovered pairing port open in OnTunnel
// if Android omits a service-lost callback (`INV-07`).
const wirelessADBPairTTL = 3 * time.Minute

// Config persists per-user Android Companion settings under `<stateDir>/companion.json`.
type Config struct {
	// ListenPort is the OS-allocated dynamic TCP port the Companion last listened on
	// (endpoints.ListenDynamicTCP), persisted across restarts when free and replaced via :0
	// automatically if occupied by another app; 0 until first launch.
	ListenPort      int                   `json:"listen_port"`
	Token           string                `json:"token"`
	Permissions     companion.Permissions `json:"permissions"`
	WirelessADBPort int                   `json:"wireless_adb_port,omitempty"`
	ManualADBPort   bool                  `json:"manual_adb_port,omitempty"`
	// Standby keeps the Companion reachable in the background through a quiet
	// foreground service; on by default (StandbyDefault), because Samsung and other OEMs freeze a
	// backgrounded Companion, which then stops answering and leaves its streams open.
	Standby bool `json:"standby,omitempty"`
	// Mesh is the EasyTier network handed over by a paired desktop; nil when not joined.
	Mesh *MeshSettings `json:"mesh,omitempty"`
	// Stopped is set when the phone's user stopped the service, which then stays off until they
	// start it again (AutoStart).
	Stopped bool `json:"stopped,omitempty"`
	// Computers are the computers paired with this phone, each with a token of its own.
	Computers []PairedComputer `json:"computers,omitempty"`
	// RevokeWindows survives a service outage so an offline revocation can finish on the next verified attachment.
	RevokeWindows bool `json:"revoke_windows,omitempty"`
	// MeshID is the phone's canonical 16-hex unified NodeID (or legacy 8-hex id before upgrade).
	MeshID string `json:"mesh_id,omitempty"`
	// LegacyMeshID retains an upgraded phone's pre-v0.4.0 8-hex MeshID for diagnostics and migration.
	LegacyMeshID string `json:"legacy_mesh_id,omitempty"`
	// UseAppAssistant enables reusing EasyTier MyGo's App Network Assistant (default true when nil).
	UseAppAssistant *bool `json:"use_app_assistant,omitempty"`
	// PermDefaultsV2 records whether the phone has initialized v0.2+ consumer-friendly default
	// permissions (ADBBeacon & ScreenShare enabled prior to any pairing).
	PermDefaultsV2 bool `json:"perm_defaults_v2,omitempty"`
	// StandbyDefault records that Standby was turned on once by default (new installs and phones
	// upgraded from builds where it was off); a later choice to turn it off is kept.
	StandbyDefault bool `json:"standby_default,omitempty"`
}

// Host owns the Android-side TLS 1.3 Companion server, persisted permissions, and audit log.
type Host struct {
	stateDir string
	onChange func()
	views    hostViews

	srvOpMu                               sync.Mutex
	lanMu, powerMu, widgetMu, discoveryMu sync.Mutex
	endpointSeq, probeSeq, assistantSeq   uint64
	manualProbe                           bool
	bridgePolicyMu                        sync.Mutex
	streamCtx                             context.Context
	stopRenewal                           context.CancelFunc
	serveDone                             chan struct{}

	mu                   sync.Mutex
	cfg                  Config
	srv                  *companion.Server
	srvCtx               context.Context
	connections          map[string]*computerConnection
	noticeQueued         bool
	cancelSrv            context.CancelFunc
	running              bool
	lastErr              string
	audit                []auditEntry
	beaconInput          string
	receiveBytes         int64
	network              string // default network kind from the Android NetworkCallback
	stopNetWatch         func()
	wirelessADBPairPort  int       // temporary _adb-tls-pairing._tcp port discovered by NsdManager
	wirelessADBPairAt    time.Time // timestamp of the latest NsdManager advertisement
	pair                 *pairPrompt
	windowConsent        string // Token digest for a freshly confirmed pairing awaiting the phone service.
	windowConsentUntil   time.Time
	windowMu             sync.Mutex
	tab                  int    // Top-level Companion destination, retained across Activity recreation.
	beaconCheck          string // outcome of the last wireless debugging port check
	daemonReady          bool
	daemonPID            int
	daemonTrustedDisplay bool
	daemonFDVerified     bool
	daemonProto          int
	apkHash              string
	apkHashOnce          sync.Once
	endpointCache        endpointSnapshot
	// meshForm is the network editor on the phone's network card while it is open; the pointer is
	// swapped under mu, its fields are edited by the view.
	meshForm *meshForm
	// renaming is the paired computer whose Rename editor is open, and renameText its text (UI
	// thread only).
	renaming, renameText string
	getLang              func() string
	setLang              func(string)
	mesh                 meshRuntime
	meshWatchDone        chan struct{}
	// Debounce timer for rebinding EasyTier mesh when the active Android network switches (e.g. 5G <-> Wi-Fi).
	meshRebindTimer *time.Timer
	meshRebindDelay time.Duration
	onMeshRebind    func()
	// App Network Assistant (EasyTier MyGo) zero-polling bridge.Manager, arbitrator delegation,
	// foreground-only Channel 3 LAN mDNS responder, and power lifecycle state.
	assistantClient              *bridge.Client
	assistantAbsent              bool
	arb                          *arbitrator.Arbitrator
	bridgeMgr                    *bridge.Manager
	lanSvc                       *landisc.Service
	lanCfg                       *landisc.Config
	lastAssistantSnap            mesh.AssistantSnapshot
	lastDelegated                map[string]arbitrator.Evaluation
	meshDelegated                bool
	foreground                   bool
	idleGrace                    time.Duration
	onIdleSuspend                func()
	onWake                       func()
	standaloneSuspend            *time.Timer
	stopNetInit                  func()
	initNetwork                  sync.Once
	stopFgWatch                  func()
	convergedNodeID              string // live runtime NodeID pushed by MyGoIdentityConsensus.onConverged
	batteryLimited               bool   // Android may restrict AndroFuse in the background (androidbridge.BatteryRestricted)
	batteryReading               bool
	addresses                    []string
	addressReading, addressDirty bool
}

// New constructs an Android Companion Host rooted at stateDir and loads saved config.
func New(stateDir string, onChange func()) *Host {
	tok, _ := companion.GeneratePairingToken()
	h := &Host{
		stateDir: stateDir,
		onChange: onChange,

		arb:           arbitrator.New(arbitrator.Options{}),
		lastDelegated: map[string]arbitrator.Evaluation{},
		foreground:    runtime.GOOS != "android",
		onIdleSuspend: androidbridge.CloseBridge,
		onWake:        androidbridge.WakeBridge,
		cfg: Config{
			Token:          tok,
			Permissions:    companion.DefaultPermissions(),
			PermDefaultsV2: true,
			Standby:        true,
			StandbyDefault: true,
		},
	}
	h.loadConfig()
	if !h.cfg.PermDefaultsV2 {
		if len(h.cfg.Computers) == 0 {
			h.cfg.Permissions.ADBBeacon = true
			h.cfg.Permissions.ScreenShare = true
		}
		h.cfg.PermDefaultsV2 = true
	}
	if !h.cfg.StandbyDefault {
		h.cfg.Standby, h.cfg.StandbyDefault = true, true
		h.saveConfigLocked() // nothing else runs yet
	}
	if h.cfg.ListenPort == legacyListenPort {
		// Builds before random ports saved the old fixed port; draw a random one instead.
		h.cfg.ListenPort = 0
	}
	if trimmed := strings.TrimSpace(h.cfg.Token); trimmed == "" || trimmed == "ANDROFUS" || (len(trimmed) < 16 && len(h.cfg.Computers) == 0) {
		h.cfg.Token = tok
	}
	if h.cfg.WirelessADBPort > 0 {
		h.beaconInput = strconv.Itoa(h.cfg.WirelessADBPort)
	}
	return h
}

// initPlatform registers process-wide providers before the first pairing or automatic bind.
// Only workers may enter it. NativePlugin.Call needs the MyGo event loop to deliver replies.
func (h *Host) initPlatform() {
	h.initNetwork.Do(func() {
		stopNetwork := androidbridge.InitMyGoNetwork(h.OnNodeIDConverged)
		stopPackage := androidbridge.WatchAssistantPackage(h.assistantPackageChanged)
		h.stopNetInit = func() { stopPackage(); stopNetwork() }
	})
}

// StartAndroid reconciles the initial Activity state and subsequent transitions on a worker.
// Headless recovery does not mount a window or advertise on the LAN.
func (h *Host) StartAndroid(show func()) {
	h.stopFgWatch = androidbridge.WatchForeground(func(fg bool) {
		if fg {
			show()
			h.initPlatform()
			h.Resumed()
		} else {
			h.SetForeground(false)
		}
		if fg && !h.Running() {
			_ = h.startServer(startAutomatic)
		}
	})
	h.AutoStart()
	h.RefreshLanguage()
}

func (h *Host) loadConfig() {
	if h.stateDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(h.stateDir, "companion.json"))
	if err != nil {
		return
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err == nil {
		for i := range c.Computers {
			c.Computers[i].AdvertisedEndpoints = mesh.SanitizeCachedEndpoints(c.Computers[i].AdvertisedEndpoints)
			c.Computers[i].expireEndpoints(time.Now())
		}
		h.cfg = c
	}
}

func (h *Host) saveConfigLocked() {
	if h.stateDir == "" {
		return
	}
	_ = os.MkdirAll(h.stateDir, 0o755)
	raw, err := json.MarshalIndent(h.cfg, "", "  ")
	if err != nil {
		return
	}
	_ = atomicfile.WriteFile(filepath.Join(h.stateDir, "companion.json"), raw)
}

// auditEntry keeps diagnostic records intact and translates the summary at display time.
type auditEntry struct {
	stamp, detail string
	summary       func() string
}

// appendAuditLocked appends a bounded event to the phone’s local activity history.
func (h *Host) appendAuditLocked(summary func() string, line string) {
	stamp := time.Now().Format("15:04:05")
	h.audit = append(h.audit, auditEntry{stamp, line, summary})
	if len(h.audit) > 20 {
		h.audit = append([]auditEntry(nil), h.audit[len(h.audit)-20:]...)
	}
}

func (h *Host) notify() {
	h.views.refresh()
	if h.onChange != nil {
		h.onChange()
	}
}

// StartServer binds the TLS 1.3 Companion listeners: a pure OS-allocated dynamic TCP port via
// endpoints.ListenDynamicTCP (reusing cfg.ListenPort when free and falling back to :0 if
// occupied by another app) and, on Android, the abstract local socket companion.LocalSocket
// that `adb forward` reaches.
// Side effects: persists a newly allocated ListenPort and registers it via bridge.Manager.
func (h *Host) StartServer() error {
	return h.startServer(startManual)
}

// startIntent distinguishes an explicit on-device decision from an external pairing link.
type startIntent uint8

const (
	startManual startIntent = iota
	startPairing
	startAutomatic
)

// StartPairing listens for a new desktop without overriding an explicit on-device stop.
func (h *Host) StartPairing() error { return h.startServer(startPairing) }

// startServer rechecks automatic startup intent after any queued stop has completed.
func (h *Host) startServer(intent startIntent) error {
	h.initPlatform()
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	h.mu.Lock()
	if h.listenerLiveLocked() {
		h.mu.Unlock()
		return nil
	}
	if intent != startManual && h.cfg.Stopped || intent == startAutomatic && (!h.foreground && !h.cfg.Standby || len(h.cfg.Computers) == 0 && h.cfg.Mesh == nil) {
		h.mu.Unlock()
		h.applyStandby(false)
		return nil
	}
	if h.srv != nil {
		// A close can finish before its deferred callback acquires srvOpMu.
		// Drain the old generation now so the new start cannot be lost.
		old := h.srv
		h.mu.Unlock()
		if err := h.retireServer(old, nil); err != nil {
			return err
		}
		h.mu.Lock()
	}
	port := h.cfg.ListenPort
	tok := h.cfg.Token
	h.mu.Unlock()

	// A transient Keystore failure must never replace an existing pinned identity.
	identity := h.identity()
	if runtime.GOOS == "android" && identity == nil {
		return h.startFailed(errors.New("Companion identity unavailable"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, model, rel, sdk := deviceIdentity()
	srv, err := companion.NewServer(tok, model, rel, sdk, companion.Handler{
		Identity:            identity,
		NodeID:              h.nodeIDHex,
		MeshHost:            h.meshHost,
		IsTrustedPairPeer:   h.isAssistantPeerAddr,
		AdvertisedEndpoints: h.AdvertisedEndpoints,
		GetIdentity: func() (string, string, string) {
			name, maker, brand, _, _, _ := deviceDetails()
			return name, maker, brand
		},
		GetPermissions: func() companion.Permissions {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.cfg.Permissions
		},
		GetStatus: func() companion.DeviceStatus {
			return h.Status()
		},
		CaptureScreen: androidbridge.CaptureScreen,
		SleepScreen:   androidbridge.SleepScreen,
		OnListApps: func(req companion.AppListRequest) ([]companion.DaemonAppEntry, error) {
			raw, err := androidbridge.ListDaemonApps(strings.Join(req.KnownIcons, ","))
			if err != nil {
				return nil, err
			}
			var apps []companion.DaemonAppEntry
			if err := json.Unmarshal([]byte(raw), &apps); err != nil {
				return nil, err
			}
			return apps, nil
		},
		OnDaemonStream: func(req companion.DaemonStreamRequest) (companion.DaemonStream, error) {
			releaseActivity := h.streamActivity(ctx)
			h.mu.Lock()
			proto := h.daemonProto
			h.mu.Unlock()
			if req.StartApp != "" && (proto < companion.DaemonProtoApp || req.AppDisplayPolicy != "isolated" && (proto < companion.DaemonProtoWindows || req.AppDisplayPolicy != "auto") || req.Generation == "") {
				releaseActivity()
				return companion.DaemonStream{}, errors.New("app_display_v2 unavailable")
			}
			if proto < companion.DaemonProtoAV {
				// An older daemon knows neither audio nor the camera; it would show the screen instead.
				if req.VideoSource == "camera" {
					releaseActivity()
					return companion.DaemonStream{}, errors.New("this phone's Enhanced mode is too old for the camera; connect it over USB once")
				}
				req.Audio = false
			}
			ds, err := androidbridge.OpenDaemonSession(androidbridge.DaemonSessionConfig{
				Generation: req.Generation, AppDisplayPolicy: req.AppDisplayPolicy,
				MaxSize:               req.MaxSize,
				BitRate:               req.BitRate,
				MaxFPS:                req.MaxFPS,
				Codec:                 req.Codec,
				NewDisplay:            req.NewDisplay,
				HideSystemDecorations: req.HideSystemDecorations,
				FlexDisplay:           req.FlexDisplay,
				DisplayID:             req.DisplayID,
				StartApp:              req.StartApp,
				Control:               req.Control,
				Audio:                 req.Audio,
				AudioSource:           req.AudioSource,
				VideoSource:           req.VideoSource,
				CameraFacing:          req.CameraFacing,
				CameraSize:            req.CameraSize,
				CameraFPS:             req.CameraFPS,
			})
			if err != nil {
				releaseActivity()
				return companion.DaemonStream{}, err
			}
			var closeOnce sync.Once
			h.mu.Lock()
			h.appendAuditLocked(L.ActivitySession, "uid=2000 daemon opened session "+ds.SessionID)
			h.mu.Unlock()
			h.notify()
			return companion.DaemonStream{
				AppReceipt: ds.AppReceipt,
				SessionID:  ds.SessionID,
				Video:      ds.Video,
				Ctrl:       ds.Ctrl,
				Audio:      ds.Audio,
				DisplayID:  ds.DisplayID,
				DexResumed: ds.DexResumed,
				DexToken:   ds.DexToken,
				Close: func() {
					closeOnce.Do(func() {
						releaseActivity()
						androidbridge.CloseDaemonSession(ds.SessionID)
					})
				},
			}, nil
		},
		OnDaemonDropDeX: func(token string) {
			androidbridge.DropDaemonDeX(token)
		},
		OnDaemonResizeDeX: func(token string, width, height, dpi int) bool {
			return androidbridge.ResizeDaemonDeX(token, width, height, dpi)
		},
		OnWirelessDebugOff: func() bool {
			h.mu.Lock()
			ready := h.daemonReady && h.daemonFDVerified && h.cfg.Permissions.ScreenShare && h.activeWirelessADBPairPortLocked() == 0
			h.mu.Unlock()
			if !ready {
				return false
			}
			off := androidbridge.DaemonWirelessDebugOff()
			if off {
				h.mu.Lock()
				h.appendAuditLocked(L.ActivityDebugOff, "uid=2000 daemon turned Wireless debugging off")
				h.mu.Unlock()
				h.notify()
			}
			return off
		},
		OnDaemonFile: func(req companion.DaemonFileRequest, r io.Reader) error {
			releaseActivity := h.streamActivity(ctx)
			defer releaseActivity()
			return h.sendDaemonFile(req, r)
		},
		OnTunnel: func(port int) (net.Conn, error) {
			h.mu.Lock()
			allowed := h.cfg.WirelessADBPort
			pairAllowed := h.activeWirelessADBPairPortLocked()
			h.mu.Unlock()
			if port > 0 && pairAllowed > 0 && port == pairAllowed {
				// `_adb-tls-pairing._tcp` uses direct TLS+SPAKE2+ without ADB CNXN, so check that
				// this port matches the live non-expired NsdManager advertisement and responds on loopback (`INV-07`).
				releaseActivity := h.streamActivity(ctx)
				c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 3*time.Second)
				if err != nil {
					releaseActivity()
					h.mu.Lock()
					if h.wirelessADBPairPort == port {
						h.wirelessADBPairPort = 0
						h.wirelessADBPairAt = time.Time{}
					}
					h.mu.Unlock()
					return nil, err
				}
				h.mu.Lock()
				h.appendAuditLocked(L.PairCodeLabel, "computer opened Wireless debugging pairing through the Companion")
				h.mu.Unlock()
				h.notify()
				return h.tunnelActivity(ctx, c, releaseActivity), nil
			}
			if allowed <= 0 || port != allowed {
				return nil, fmt.Errorf("port %d is not this phone's Wireless debugging port", port)
			}
			// Only a port that answers as Wireless debugging (STLS) is joined (`INV-07`).
			if ans, err := probeLocalADB(port); ans != adb.AnswerTLS {
				return nil, fmt.Errorf("Wireless debugging does not answer on port %d: %v", port, err)
			}
			releaseActivity := h.streamActivity(ctx)
			c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 3*time.Second)
			if err != nil {
				releaseActivity()
				return nil, err
			}
			h.mu.Lock()
			h.appendAuditLocked(L.PhoneSectionConnection, "computer opened Wireless debugging through the Companion")
			h.mu.Unlock()
			h.notify()
			return h.tunnelActivity(ctx, c, releaseActivity), nil
		},
		ListFiles: h.listInbox,
		ReadFile:  h.readInbox,
		ListFolder: func(handle string) ([]companion.InboxEntry, error) {
			var entries []companion.InboxEntry
			err := androidbridge.SharedContent("folderList", map[string]string{"handle": handle}, &entries)
			return entries, err
		},
		ReadDocument: func(handle string) ([]byte, error) {
			var data []byte
			err := androidbridge.SharedContent("folderRead", map[string]string{"handle": handle}, &data)
			return data, err
		},
		ReadClipboard: func() (string, error) {
			var text string
			err := androidbridge.SharedContent("readClipboard", nil, &text)
			return text, err
		},
		WatchNotifications: androidbridge.WatchNotifications,
		ListNotifications: func() ([]companion.NotificationEvent, error) {
			var items []companion.NotificationEvent
			err := androidbridge.SharedContent("activeNotices", nil, &items)
			return items, err
		},
		OnClipboard: func(msg companion.ClipboardMessage) error {
			if err := androidbridge.SharedContent("writeClipboard", msg, nil); err != nil {
				return err
			}
			h.mu.Lock()
			h.appendAuditLocked(L.ActivityClipboard, fmt.Sprintf("clipboard synced (%d chars)", len(msg.Text)))
			h.mu.Unlock()
			h.notify()
			return nil
		},
		OnNotificationReply: func(rep companion.NotificationReply) error {
			if err := androidbridge.SharedContent("replyNotice", rep, nil); err != nil {
				return err
			}
			h.mu.Lock()
			h.appendAuditLocked(L.ActivityNotification, "notification reply submitted")
			h.mu.Unlock()
			h.notify()
			return nil
		},
		OnAppContinuity: func(req companion.AppContinuityRequest) (companion.AppContinuityResponse, error) {
			pkg := strings.TrimSpace(req.Package)
			if pkg == "" {
				st := h.Status()
				pkg = st.ForegroundPackage
			}
			h.mu.Lock()
			h.appendAuditLocked(L.PermAppContinuity, fmt.Sprintf("app continuity %s (%s)", req.Action, pkg))
			h.mu.Unlock()
			h.notify()
			return companion.AppContinuityResponse{OK: true, Package: pkg, Message: "ok"}, nil
		},
		OnFilePush: func(name string, data []byte, shaHex string) (companion.FilePushResponse, error) {
			releaseActivity := h.streamActivity(ctx)
			defer releaseActivity()
			inbox := filepath.Join(h.stateDir, "inbox")
			if err := os.MkdirAll(inbox, 0o700); err != nil {
				return companion.FilePushResponse{}, err
			}
			root, err := os.OpenRoot(inbox)
			if err != nil {
				return companion.FilePushResponse{}, err
			}
			defer root.Close()
			h.mu.Lock()
			if !h.cfg.Permissions.FileTransfer {
				h.mu.Unlock()
				return companion.FilePushResponse{}, errors.New("file transfer disabled")
			}
			if err := fsutil.WriteFileAtomicInRoot(root, name, data, 0o600); err != nil {
				h.mu.Unlock()
				return companion.FilePushResponse{}, err
			}
			h.receiveBytes += int64(len(data))
			h.appendAuditLocked(L.ActivityFile, fmt.Sprintf("received file (%d bytes)", len(data)))
			h.mu.Unlock()
			h.notify()
			return companion.FilePushResponse{
				SavedPath:    name,
				SHA256:       shaHex,
				BytesWritten: int64(len(data)),
			}, nil
		},
		OnDisplayGuard: func(_ companion.DisplayGuardRequest) (companion.DisplayGuardResponse, error) {
			h.mu.Lock()
			h.appendAuditLocked(L.ActivityGuard, "display guard sweep executed")
			h.mu.Unlock()
			h.notify()
			return companion.DisplayGuardResponse{CleanedCount: 0, Message: "virtual display check complete"}, nil
		},
		OnPairRequest: h.askPair,
		IssueToken:    h.issueToken,
		CheckToken:    h.checkToken,
		OnAuthenticated: func(hash string) func(time.Time) {
			return h.computerConnected(ctx, hash)
		},
		OnMeshJoin: h.JoinMesh,
		OnMediaFrame: func(req companion.MediaFrameRequest) (companion.MediaFrameResponse, error) {
			h.touchActive(ctx)
			rawLen := len(req.DataBase64) * 3 / 4
			h.mu.Lock()
			h.receiveBytes += int64(rawLen)
			h.appendAuditLocked(L.ActivityMedia, fmt.Sprintf("media bridge %s frame accepted", req.Kind))
			h.mu.Unlock()
			h.notify()
			return companion.MediaFrameResponse{OK: true, ReceivedBytes: rawLen, Message: "accepted"}, nil
		},
	})
	if err != nil {
		cancel()
		return h.startFailed(err)
	}

	// Allocate a pure OS dynamic TCP port via endpoints.ListenDynamicTCP: reuses cfg.ListenPort
	// when still free so cached peers reconnect immediately, and automatically falls back to :0
	// if occupied by another sibling app (such as a port collision), persisting the new port.
	port, err = srv.ListenDynamic("", port)
	if err == nil && localSocketAddr != "" {
		err = srv.Listen(localSocketAddr)
	}
	if err != nil {
		cancel()
		_ = srv.Close()
		return h.startFailed(err)
	}

	h.mu.Lock()
	h.srv = srv
	h.srvCtx = ctx
	h.cancelSrv = cancel
	serveDone := make(chan struct{})
	h.serveDone = serveDone
	h.running = true
	h.network = ""
	h.mesh.eval = arbitrator.Evaluation{}
	if h.mesh.owner == nil {
		h.mesh.owner = orchestrator.New(h.runMesh)
	}
	h.mesh.changed = make(chan struct{})
	h.meshWatchDone = make(chan struct{})
	go h.watchMesh(ctx, h.mesh.owner, h.meshWatchDone)
	h.lastErr = ""
	if h.cfg.Stopped || h.cfg.ListenPort != port {
		h.cfg.Stopped = false
		h.cfg.ListenPort = port
		h.saveConfigLocked()
	}
	standby := h.cfg.Standby
	h.appendAuditLocked(L.PhoneServiceOn, "TLS 1.3 companion listening")
	h.mu.Unlock()
	// Accept immediately. Daemon discovery, hashing and mesh setup can be slow.
	go func() {
		err := srv.Serve(ctx)
		close(serveDone)
		h.finishServer(srv, err)
	}()
	h.applyStandby(standby)
	stopNet := androidbridge.WatchNetwork(func(kind string) { h.networkChanged(ctx, kind) })
	// Discovery cannot override an explicit choice and requires a local TLS response.
	stopADB := androidbridge.WatchWirelessDebugging(func(port int) {
		h.observeWirelessPort(ctx, port)
	})
	stopADBPair := androidbridge.WatchWirelessPairing(func(port int) {
		h.setPairPort(ctx, port)
	})
	h.syncDiscovery()
	stopDaemon := androidbridge.WatchDaemon(func(st androidbridge.DaemonStatus) {
		h.observeDaemon(ctx, st)
	})
	stopAll := func() { stopNet(); stopADB(); stopADBPair(); stopDaemon() }
	h.mu.Lock()
	h.stopNetWatch = stopAll
	h.mu.Unlock()
	h.startAssistantManager()
	h.syncLANAdvertising()
	go h.prepareMesh(ctx)
	h.syncWidget()
	h.notify()

	return nil
}

// startFailed withdraws a pending service even when the listener never became ready.
func (h *Host) startFailed(err error) error {
	h.applyStandby(false)
	h.mu.Lock()
	h.lastErr = err.Error()
	h.mu.Unlock()
	h.notify()
	return err
}

// syncDiscovery applies the current permission, including after a queued revocation.
func (h *Host) syncDiscovery() {
	h.discoveryMu.Lock()
	defer h.discoveryMu.Unlock()
	h.mu.Lock()
	on := h.running && h.cfg.Permissions.ADBBeacon
	h.mu.Unlock()
	androidbridge.SetDiscovery(on)
}

// StopServer shuts down the active TLS 1.3 Companion listener cleanly.
func (h *Host) StopServer() error {
	return h.finishServer(nil, nil)
}

// finishServer retires only the owning listener and serializes cleanup with the next start.
func (h *Host) finishServer(expected *companion.Server, cause error) error {
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	return h.retireServer(expected, cause)
}

// retireServer runs with srvOpMu held so user intent and physical shutdown stay ordered.
func (h *Host) retireServer(expected *companion.Server, cause error) error {
	h.mu.Lock()
	srv := h.srv
	if expected != nil && srv != expected || !h.running && srv == nil {
		h.mu.Unlock()
		return nil
	}
	if cause != nil {
		h.lastErr = cause.Error()
	}
	cancel := h.cancelSrv
	if cancel != nil {
		cancel()
	}
	h.srv = nil
	h.endpointCache = endpointSnapshot{}
	serveDone := h.serveDone
	h.serveDone = nil
	h.srvCtx = nil
	h.cancelSrv = nil
	h.running = false
	for _, c := range h.connections {
		if c.expiry != nil {
			c.expiry.Stop()
		}
	}
	h.connections = nil
	h.daemonReady, h.daemonTrustedDisplay, h.daemonFDVerified = false, false, false
	h.daemonPID, h.daemonProto = 0, 0
	h.windowConsent = ""
	if h.pair != nil {
		h.pair.answer <- false
		h.pair = nil
	}
	if srv != nil {
		h.appendAuditLocked(L.PhoneServiceOff, "companion server stopped")
	}
	stopNet := h.stopNetWatch
	h.stopNetWatch = nil
	h.wirelessADBPairPort = 0
	h.wirelessADBPairAt = time.Time{}
	if h.meshRebindTimer != nil {
		h.meshRebindTimer.Stop()
		h.meshRebindTimer = nil
	}
	if h.standaloneSuspend != nil {
		h.standaloneSuspend.Stop()
		h.standaloneSuspend = nil
	}
	h.probeSeq++
	h.manualProbe = false
	h.mesh.path++
	h.mesh.active = 0
	h.endRenewalLocked()
	h.mesh.pending = false
	h.mesh.eval = arbitrator.Evaluation{}
	h.applyMeshLocked()
	owner, done := h.mesh.owner, h.meshWatchDone
	h.meshWatchDone = nil
	if h.mesh.changed != nil {
		close(h.mesh.changed)
		h.mesh.changed = nil
	}
	h.mu.Unlock()
	h.applyStandby(false)
	h.syncDiscovery()
	h.stopAssistantManager()
	h.closeLANAdvertising()
	if stopNet != nil {
		stopNet()
	}
	h.powerMu.Lock()
	androidbridge.ReleaseActive()
	h.powerMu.Unlock()
	var err error
	if srv != nil {
		err = srv.Close()
	}
	if serveDone != nil {
		<-serveDone
	}
	if done != nil {
		<-done
	}
	if owner != nil {
		err = errors.Join(err, drainMesh(owner))
	}
	_ = androidbridge.SharedContent("clearFolder", nil, nil)
	h.syncWidget()
	if err != nil {
		h.mu.Lock()
		h.lastErr = errors.Join(cause, err).Error()
		h.mu.Unlock()
	}
	h.notify()
	return err
}

// touchActive serializes renewal with final release, outside the host state lock.
func (h *Host) touchActive(ctx context.Context) {
	h.powerMu.Lock()
	defer h.powerMu.Unlock()
	if ctx.Err() == nil {
		androidbridge.TouchActive()
	}
}

// renewStreams shares one renewal clock across overlapping media, file and tunnel sessions.
func (h *Host) renewStreams(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.touchActive(ctx)
		}
	}
}

// endRenewalLocked cancels queued ticks before the final platform release.
func (h *Host) endRenewalLocked() {
	if h.stopRenewal != nil {
		h.stopRenewal()
		h.stopRenewal = nil
		h.streamCtx = nil
	}
}

// syncWidget serializes platform writes and reads the current listener state at dispatch.
func (h *Host) syncWidget() {
	h.widgetMu.Lock()
	defer h.widgetMu.Unlock()
	h.mu.Lock()
	running, port := h.listenerLiveLocked(), h.cfg.WirelessADBPort
	h.mu.Unlock()
	androidbridge.SyncCompanionWidget(running, port, readDeviceTelemetry().BatteryPct)
}

// Running reports whether the TLS Companion listener is currently active.
func (h *Host) Running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listenerLiveLocked()
}

// listenerLiveLocked excludes a closed listener even while its cleanup is draining.
func (h *Host) listenerLiveLocked() bool {
	return h.running && h.srv != nil && h.srv.Addr() != ""
}

// ListenAddr returns the active bound address or "" if stopped.
func (h *Host) ListenAddr() string {
	h.mu.Lock()
	srv := h.srv
	h.mu.Unlock()
	if srv == nil {
		return ""
	}
	return srv.Addr()
}

// ListenPort returns the active bound TCP port, or configured ListenPort.
func (h *Host) ListenPort() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.ListenPortLocked()
}

// ListenPortLocked returns the bound port while h.mu is held.
func (h *Host) ListenPortLocked() int {
	if h.srv != nil && h.srv.Addr() != "" {
		if _, pStr, err := net.SplitHostPort(h.srv.Addr()); err == nil {
			if p, err := strconv.Atoi(pStr); err == nil {
				return p
			}
		}
	}
	return h.cfg.ListenPort
}

// servicePortLocked excludes saved preferences and closed listeners from service advertisements.
func (h *Host) servicePortLocked() int {
	if !h.running || h.srv == nil || h.network == "none" {
		return 0
	}
	_, raw, err := net.SplitHostPort(h.srv.Addr())
	if err != nil {
		return 0
	}
	p, _ := strconv.ParseUint(raw, 10, 16)
	return int(p)
}

// Fingerprint returns the server's short display SHA-256 certificate fingerprint.
func (h *Host) Fingerprint() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.FingerprintLocked()
}

// FingerprintLocked returns the short display SHA-256 fingerprint while h.mu is held.
func (h *Host) FingerprintLocked() string {
	if h.srv == nil {
		return "--"
	}
	fp := h.srv.Fingerprint()
	if len(fp) > 23 {
		return fp[:23] + "..."
	}
	return fp
}

// Config returns a snapshot of the persisted Companion configuration.
func (h *Host) Config() Config {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg
}

// LastError returns the most recent startup/runtime error, or "".
func (h *Host) LastError() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastErr
}

// Status reads current device battery/thermal telemetry and attaches any live ADB and Enhanced mode state.
func (h *Host) Status() companion.DeviceStatus {
	h.mu.Lock()
	telemetry := h.cfg.Permissions.Telemetry
	if h.running && h.apkHash == "" {
		// Package replacement kills this process. A single on-demand hash is
		// sufficient for all subsequent requests and listener restarts.
		h.apkHashOnce.Do(func() {
			go func() {
				sum := androidbridge.APKHash()
				h.mu.Lock()
				h.apkHash = sum
				h.mu.Unlock()
			}()
		})
	}
	h.mu.Unlock()
	st := companion.DeviceStatus{BatteryPct: -1}
	if telemetry {
		st = readDeviceTelemetry()
		st.Timestamp = time.Now().Unix()
		st.USBDebugOn, st.WirelessDebugOn, st.WifiIPv4 = androidbridge.ADBSettings()
		if !mesh.IsSafeDirectLANIP(st.WifiIPv4) {
			st.WifiIPv4 = ""
			if lan := h.DirectLANAddrs(); len(lan) > 0 {
				st.WifiIPv4 = lan[0]
			}
		}
	}
	h.mu.Lock()
	if h.cfg.WirelessADBPort > 0 {
		st.WirelessADBPort = h.cfg.WirelessADBPort
	}
	if pairPort := h.activeWirelessADBPairPortLocked(); pairPort > 0 {
		st.WirelessADBPairPort = pairPort
	}
	st.ADBTunnelAllowed = h.cfg.Permissions.ADBBeacon
	st.ScreenShareAllowed = h.cfg.Permissions.ScreenShare
	if h.network != "" {
		st.NetworkType = h.network
	}
	st.DaemonReady = h.daemonReady
	st.DaemonPID = h.daemonPID
	st.DaemonTrustedDisplay = h.daemonTrustedDisplay
	st.DaemonFDVerified = h.daemonFDVerified
	st.DaemonProto = h.daemonProto
	st.AppVersion = version.Version
	st.AppBuildHash = h.apkHash
	st.CompanionPort = h.servicePortLocked()
	standby := h.cfg.Standby && h.listenerLiveLocked()
	delegated := h.meshDelegated
	h.mu.Unlock()
	st.StandbyRunning = standby && androidbridge.StandbyRunning()
	st.NodeID = h.nodeIDHex()
	st.AdvertisedEndpoints = h.AdvertisedEndpoints()
	st.MeshNetwork, st.MeshRunning, _ = h.MeshState()
	if delegated && st.MeshNetwork != "" {
		st.MeshRunning = true
	}
	return st
}

// sendDaemonFile spools a `daemon.file` transfer into the Companion's own storage and streams it
// to the UID 2000 daemon, which restores its copy or installs the Companion update.
// Side effects: writes and removes `<stateDir>/daemon-upload.tmp`; an "apk" install stops and
// restarts this app.
func (h *Host) sendDaemonFile(req companion.DaemonFileRequest, r io.Reader) error {
	h.mu.Lock()
	ready, proto := h.daemonReady, h.daemonProto
	h.mu.Unlock()
	if !ready || proto < companion.DaemonProtoAV {
		return errors.New("this phone's Enhanced mode cannot take files; connect it over USB once")
	}
	if h.stateDir == "" {
		return errors.New("no Companion storage")
	}
	path := filepath.Join(h.stateDir, "daemon-upload.tmp")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	_, err = io.Copy(f, r)
	if cErr := f.Close(); err == nil {
		err = cErr
	}
	if err != nil {
		return err
	}
	sum, err := androidbridge.DaemonSendFile(req.Kind, path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, req.SHA256) {
		return errors.New("the daemon received a different file")
	}
	h.mu.Lock()
	h.appendAuditLocked(L.ActivityLink, "uid=2000 daemon received "+req.Kind)
	h.mu.Unlock()
	h.notify()
	return nil
}

// updateDaemonStatus verifies descriptor transport again when the local service process changes.
func (h *Host) updateDaemonStatus(st androidbridge.DaemonStatus) {
	h.observeDaemon(nil, st)
}

// observeDaemon discards events queued by a retired daemon subscription.
func (h *Host) observeDaemon(ctx context.Context, st androidbridge.DaemonStatus) {
	h.mu.Lock()
	if ctx != nil && ctx != h.srvCtx {
		h.mu.Unlock()
		return
	}
	wasReady := h.daemonReady
	sameDaemon := wasReady && h.daemonPID == st.PID
	nextProto := 0
	if st.Ready {
		nextProto = max(st.Proto, 1)
	}
	nextFD := h.daemonFDVerified
	if !st.Ready || !sameDaemon {
		nextFD = false
	}
	if st.Ready && st.FDVerified {
		nextFD = true
	}
	changed := h.daemonReady != st.Ready ||
		h.daemonPID != st.PID ||
		h.daemonTrustedDisplay != st.HasTrustedDisplay ||
		h.daemonProto != nextProto ||
		h.daemonFDVerified != nextFD
	h.daemonReady = st.Ready
	h.daemonPID = st.PID
	h.daemonTrustedDisplay = st.HasTrustedDisplay
	h.daemonProto = nextProto
	h.daemonFDVerified = nextFD
	verifyNow := !sameDaemon && st.Ready
	if verifyNow {
		h.appendAuditLocked(L.ActivityLink, fmt.Sprintf("uid=2000 daemon attached (pid=%d, trusted_display=%v)", st.PID, st.HasTrustedDisplay))
	} else if wasReady && !st.Ready {
		h.appendAuditLocked(L.ActivityLink, "uid=2000 daemon detached")
	}
	h.mu.Unlock()
	if changed {
		h.notify()
	}

	if verifyNow {
		go func() {
			ok, err := androidbridge.TestDaemonFD()
			h.mu.Lock()
			if ctx != nil && h.srvCtx != ctx {
				h.mu.Unlock()
				return
			}
			if h.daemonReady && h.daemonPID == st.PID {
				h.daemonFDVerified = ok
				if ok {
					h.appendAuditLocked(L.ActivityLink, "uid=2000 daemon socketpair FD verified")
				} else if err != nil {
					h.appendAuditLocked(L.ActivityLink, "uid=2000 daemon socketpair FD failed: "+err.Error())
				} else {
					h.appendAuditLocked(L.ActivityLink, "uid=2000 daemon socketpair FD rejected")
				}
			}
			h.mu.Unlock()
			if ok {
				h.revokeWindowConsent()
				h.applyWindowConsent()
			}
			h.notify()
		}()
	}
}

// permissionActivity translates a past permission decision without storing any shared content.
func permissionActivity(name string, enabled bool) func() string {
	title := map[string]func() string{
		"telemetry": L.PermTelemetry, "clipboard": L.PermClipboard, "notifications": L.PermNotifications,
		"file_transfer": L.PermFileTransfer, "app_continuity": L.PermAppContinuity, "display_guard": L.PermDisplayGuard,
		"adb_beacon": L.PermADBBeacon, "media_bridge": L.PermMediaBridge, "screen_share": L.PermScreenShare,
	}[name]
	if title == nil {
		return L.ActivityPermission
	}
	return func() string {
		if enabled {
			return L.AuditAllowed(title())
		}
		return L.AuditDenied(title())
	}
}

// SetPermission toggles one named graded permission (`INV-09`) and persists the update.
func (h *Host) SetPermission(name string, enabled bool) {
	h.mu.Lock()
	switch name {
	case "telemetry":
		h.cfg.Permissions.Telemetry = enabled
	case "clipboard":
		h.cfg.Permissions.Clipboard = enabled
	case "notifications":
		h.cfg.Permissions.Notifications = enabled
	case "file_transfer":
		h.cfg.Permissions.FileTransfer = enabled
	case "app_continuity":
		h.cfg.Permissions.AppContinuity = enabled
	case "display_guard":
		h.cfg.Permissions.DisplayGuard = enabled
	case "adb_beacon":
		h.cfg.Permissions.ADBBeacon = enabled
	case "media_bridge":
		h.cfg.Permissions.MediaBridge = enabled
	case "screen_share":
		h.cfg.Permissions.ScreenShare = enabled
		if !enabled {
			h.windowConsent = ""
			h.cfg.RevokeWindows = true
		}
	}
	h.appendAuditLocked(permissionActivity(name, enabled), fmt.Sprintf("permission %s=%v", name, enabled))
	srv := h.srv
	h.saveConfigLocked()
	h.mu.Unlock()
	if name == "adb_beacon" && srv != nil {
		go h.syncDiscovery()
	}
	if name == "notifications" && srv != nil {
		srv.NotificationsChanged()
	}
	if srv != nil && name == "screen_share" && !enabled {
		srv.StopStreams()
	}
	if name == "screen_share" && !enabled {
		go h.revokeWindowConsent()
	}
	if srv != nil && name == "file_transfer" && !enabled {
		srv.DiscardUploads()
	}
	if name == "file_transfer" && !enabled {
		go androidbridge.SharedContent("clearFolder", nil, nil)
	}
	h.notify()
}

// SetStandby turns background standby on or off and persists it; it takes effect at once when
// the Companion server is running (switching bridge.Manager between BackgroundPassiveInbound
// and BackgroundSuspend).
func (h *Host) SetStandby(on bool) {
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	h.mu.Lock()
	if h.cfg.Standby == on {
		h.mu.Unlock()
		return
	}
	h.cfg.Standby = on
	h.updateGraceLocked()
	running := h.running
	h.appendAuditLocked(L.StandbyTitle, fmt.Sprintf("background standby=%v", on))
	h.saveConfigLocked()
	h.mu.Unlock()
	if running {
		h.applyStandby(on)
	}
	h.syncBridgeManagerPolicy()
	h.notify()
}

// standbyNotice selects localized copy without exposing a computer name on the lock screen.
func (h *Host) standbyNotice() (title, text string) {
	h.mu.Lock()
	connected := len(h.connections) != 0
	h.mu.Unlock()
	if connected {
		return L.ComputerConnected(), L.StandbyConnectedText()
	}
	return L.StandbyNotifTitle(), L.StandbyNotifText()
}

// applyStandby starts or stops the foreground standby service under srvOpMu, recording failures.
func (h *Host) applyStandby(on bool) {
	title, text := h.standbyNotice()
	if err := androidbridge.SetStandby(on, title, text); err != nil {
		h.mu.Lock()
		h.lastErr = err.Error()
		h.mu.Unlock()
	}
}

// RotateToken generates a new cryptographic pairing token and updates the running server (`INV-07`).
func (h *Host) RotateToken() (string, error) {
	h.mu.Lock()
	srv := h.srv
	h.mu.Unlock()

	var tok string
	var err error
	if srv != nil {
		tok, err = srv.RotateToken()
	} else {
		tok, err = companion.GeneratePairingToken()
	}
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	h.cfg.Token = tok
	h.appendAuditLocked(L.ActivityKey, "pairing token rotated")
	h.saveConfigLocked()
	h.mu.Unlock()
	h.notify()
	return tok, nil
}

// SetWirelessADBPort updates and persists the advertised cross-network `_adb-tls-connect._tcp` port.
func (h *Host) SetWirelessADBPort(port int) {
	if port < 0 || port > 65535 {
		return
	}
	h.mu.Lock()
	h.probeSeq++
	h.manualProbe = false
	h.commitPortLocked(port, port > 0)
}

// commitPortLocked consumes h.mu and updates the widget only for a changed preference.
func (h *Host) commitPortLocked(port int, manual bool) {
	if h.cfg.WirelessADBPort == port && h.cfg.ManualADBPort == manual {
		h.mu.Unlock()
		return
	}
	h.cfg.WirelessADBPort = port
	h.cfg.ManualADBPort = manual
	if port > 0 {
		h.beaconInput = strconv.Itoa(port)
		h.appendAuditLocked(L.PhoneSectionConnection, fmt.Sprintf("wireless ADB beacon port updated (%d)", port))
	} else {
		h.beaconInput = ""
		h.appendAuditLocked(L.PhoneSectionConnection, "wireless ADB beacon cleared")
	}
	h.saveConfigLocked()
	h.mu.Unlock()
	h.syncWidget()
	h.notify()
}

// SetWirelessADBPairPort records the active `_adb-tls-pairing._tcp` port while the phone's pairing
// dialog is open (0 when closed) so paired desktops can tunnel 6-digit pairing without typing IP/port.
func (h *Host) SetWirelessADBPairPort(port int) {
	h.setPairPort(nil, port)
}

// setPairPort ignores callbacks from a previous pairing observer.
func (h *Host) setPairPort(ctx context.Context, port int) {
	if port < 0 || port > 65535 {
		return
	}
	h.mu.Lock()
	if ctx != nil && ctx != h.srvCtx {
		h.mu.Unlock()
		return
	}
	if h.wirelessADBPairPort == port {
		if port > 0 {
			h.wirelessADBPairAt = time.Now()
		}
		h.mu.Unlock()
		return
	}
	h.wirelessADBPairPort = port
	if port > 0 {
		h.wirelessADBPairAt = time.Now()
	} else {
		h.wirelessADBPairAt = time.Time{}
	}
	h.mu.Unlock()
	h.notify()
}

func (h *Host) activeWirelessADBPairPortLocked() int {
	if h.wirelessADBPairPort <= 0 {
		return 0
	}
	if !h.wirelessADBPairAt.IsZero() && time.Since(h.wirelessADBPairAt) > wirelessADBPairTTL {
		return 0
	}
	return h.wirelessADBPairPort
}

// AuditLog returns a copy of recent scrubbed Companion activity lines (`INV-08`).
func (h *Host) AuditLog() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var lines []string
	for _, e := range h.audit {
		lines = append(lines, e.stamp+" · "+e.detail)
	}
	return lines
}

// identityFile keeps the Companion's TLS certificate and key, sealed with the Android Keystore.
const identityFile = "identity.sealed"

// identity returns the Companion's kept TLS certificate, drawing and keeping one the first time,
// so a paired desktop's pinned fingerprint survives restarts, updates and reboots.
// Returns: nil on failure. Android refuses to bind, desktop tests can use an ephemeral identity.
// Side effects: writes identity.sealed in the state directory the first time.
func (h *Host) identity() *tls.Certificate {
	if h.stateDir == "" {
		return nil
	}
	path := filepath.Join(h.stateDir, identityFile)
	if sealed, err := os.ReadFile(path); err == nil {
		if raw, err := unseal(sealed); err == nil {
			if cert, err := companion.ParseIdentity(raw); err == nil {
				return &cert
			}
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	cert, _, err := companion.GenerateSelfSignedCert("AndroFuse Companion")
	if err != nil {
		return nil
	}
	raw, err := companion.MarshalIdentity(cert)
	if err != nil {
		return nil
	}
	sealed, err := seal(raw)
	if err != nil {
		return nil
	}
	if err := atomicfile.WriteFile(path, sealed); err != nil {
		return nil
	}
	return &cert
}

// AutoStart starts the Companion service when the app starts, once the phone is paired with a
// computer or in a network, unless its user stopped it: the network, the Wi-Fi watch and the
// Wireless debugging port all run with the service, so without it a phone that restarted (an
// update, a reboot) could not be reached until someone opened the app and tapped Start.
func (h *Host) AutoStart() {
	_ = androidbridge.SharedContent("resetFolder", nil, nil)
	_ = h.startServer(startAutomatic)
}

// StopByUser stops the service because the phone's user asked, and keeps it off across restarts.
func (h *Host) StopByUser() {
	h.srvOpMu.Lock()
	defer h.srvOpMu.Unlock()
	h.mu.Lock()
	h.cfg.Stopped = true
	h.saveConfigLocked()
	h.mu.Unlock()
	_ = h.retireServer(nil, nil)
}
