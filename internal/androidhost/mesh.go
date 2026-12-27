package androidhost

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/orchestrator"
)

// MeshSettings is the EasyTier network a paired desktop handed over (PLAN §9.1-1).
// The secret is stored only sealed with the Android Keystore vault key (`INV-08`).
type MeshSettings struct {
	NetworkName string `json:"network_name"`
	// Label is the name shown for the network on this phone (from the computer that handed it over,
	// or typed here); empty shows NetworkName.
	Label        string   `json:"label,omitempty"`
	Peers        []string `json:"peers,omitempty"`
	SealedSecret []byte   `json:"sealed_secret"`
	// FullSpeed turns the low-power mesh off (it is on by default on the phone).
	FullSpeed bool `json:"full_speed,omitempty"`
}

// pairPrompt is a pairing confirmation request waiting for the phone's user.
type pairPrompt struct {
	req     companion.PairRequest
	choices [3]string
	answer  chan bool
}

// meshRuntime is the phone's embedded core and mesh, opened on first use.
type meshRuntime struct {
	lib                    *core.Lib
	mgr                    *mesh.Manager
	err                    string
	owner                  *orchestrator.Manager
	eval                   arbitrator.Evaluation
	revision, config, path uint64
	networkRevision        uint64
	active                 int
	pending                bool
	policyPaused           bool          // a matching assistant profile is held on Trusted Wi-Fi
	firstStatus            chan struct{} // first assistant decision for a saved mesh
	changed                chan struct{}
}

const phoneMeshID = "companion-mesh"

// JoinMesh starts the embedded mesh in the desktop's network and remembers it, so it rejoins
// whenever the Companion starts again.
// Side effects: seals and persists the secret; opens outbound EasyTier connections; refuses
// switching an already-joined phone to a different network without local leave first (`INV-07`).
func (h *Host) JoinMesh(req companion.MeshJoinRequest) (companion.MeshJoinResponse, error) {
	target := strings.TrimSpace(req.NetworkName)
	h.mu.Lock()
	cur := ""
	if h.cfg.Mesh != nil {
		cur = strings.TrimSpace(h.cfg.Mesh.NetworkName)
	}
	if cur != "" && target != "" && !strings.EqualFold(cur, target) {
		h.appendAuditLocked(L.NetRouteFailed, "refused mesh switch by paired computer")
		h.mu.Unlock()
		h.notify()
		return companion.MeshJoinResponse{Running: false, Message: L.MeshPhoneAlreadyJoined(cur)}, nil
	}
	if req.Label == "" && h.cfg.Mesh != nil && strings.EqualFold(strings.TrimSpace(h.cfg.Mesh.NetworkName), target) {
		req.Label = h.cfg.Mesh.Label // a computer from before labels: keep the one shown here
	}
	h.mu.Unlock()
	return h.joinMesh(req, "from paired computer")
}

// joinMesh is JoinMesh; from says who chose the network, for the audit log.
func (h *Host) joinMesh(req companion.MeshJoinRequest, from string) (companion.MeshJoinResponse, error) {
	name := strings.TrimSpace(req.NetworkName)
	if name == "" {
		return companion.MeshJoinResponse{}, errors.New("network name is required")
	}
	sealed, err := seal([]byte(req.NetworkSecret))
	if err != nil {
		return companion.MeshJoinResponse{}, err
	}
	h.mu.Lock()
	if from == "from paired computer" && h.cfg.Mesh != nil && !strings.EqualFold(strings.TrimSpace(h.cfg.Mesh.NetworkName), name) {
		cur := h.cfg.Mesh.NetworkName
		h.mu.Unlock()
		return companion.MeshJoinResponse{Message: L.MeshPhoneAlreadyJoined(cur)}, nil
	}
	full := h.cfg.Mesh != nil && h.cfg.Mesh.FullSpeed
	h.cfg.Mesh = &MeshSettings{NetworkName: name, Label: strings.TrimSpace(req.Label), Peers: req.Peers, SealedSecret: sealed, FullSpeed: full}
	s := h.cfg.Mesh
	h.appendAuditLocked(L.ActivityNetwork, "joined mesh "+from)
	h.saveConfigLocked()
	h.installMeshLocked(mesh.PublicNetID(name, req.NetworkSecret))
	for h.cfg.Mesh == s && h.running && h.mesh.changed != nil {
		phase := h.mesh.owner.Status(phoneMeshID).Phase
		if phase != orchestrator.Starting && phase != orchestrator.Stopping {
			break
		}
		changed := h.mesh.changed
		h.mu.Unlock()
		<-changed
		h.mu.Lock()
	}
	var res companion.MeshJoinResponse
	if h.cfg.Mesh == s && h.running {
		st := h.mesh.owner.Status(phoneMeshID)
		res.Running = h.meshDelegated || st.Mode == orchestrator.Standalone && st.Phase == orchestrator.Running && st.Instance.Config == h.mesh.config
		if st.Err != nil {
			res.Message = st.Err.Error()
		}
	}
	h.mu.Unlock()
	h.notify()
	return res, nil
}

// prepareMesh resolves only the public arbitration key for this server lifetime.
// Give a cold-started assistant one bounded chance to report a managed pause
// before starting a duplicate network. Explicit joins never wait here.
func (h *Host) prepareMesh(ctx context.Context) {
	h.mu.Lock()
	s := h.cfg.Mesh
	first := h.mesh.firstStatus
	h.mu.Unlock()
	if s == nil || ctx.Err() != nil {
		return
	}
	if first != nil {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-time.After(arbitrator.DefaultDisconnectDebounce):
		}
	}
	var secret []byte
	var err error
	if len(s.SealedSecret) > 0 {
		secret, err = unseal(s.SealedSecret)
	}
	h.mu.Lock()
	if h.srvCtx != ctx || h.cfg.Mesh != s || !h.running || h.mesh.eval.PublicNetID != "" {
		h.mu.Unlock()
		return
	}
	if err != nil {
		h.mesh.err = err.Error()
	} else {
		h.installMeshLocked(mesh.PublicNetID(s.NetworkName, string(secret)))
	}
	h.mu.Unlock()
	h.notify()
}

// installMeshLocked invalidates decisions made for an earlier network or listener.
func (h *Host) installMeshLocked(public string) {
	if h.mesh.active > 0 && h.mesh.eval.PublicNetID == public {
		h.mesh.pending = true
	} else {
		h.mesh.config++
		h.mesh.pending = false
	}
	h.mesh.err = ""
	h.mesh.eval = arbitrator.Evaluation{NetworkID: phoneMeshID, PublicNetID: public, Decision: arbitrator.RunStandalone}
	h.reconsiderMeshLocked()
}

// meshAwakeLocked includes the grace period following foreground or stream activity.
func (h *Host) meshAwakeLocked() bool {
	return h.running && !h.cfg.Stopped && !h.mesh.policyPaused && h.network != "none" && (h.foreground || h.cfg.Standby || h.mesh.active > 0 || h.standaloneSuspend != nil)
}

// applyMeshLocked publishes a complete revision without waiting for core I/O.
func (h *Host) applyMeshLocked() {
	m := &h.mesh
	m.revision++
	h.meshDelegated = false
	if !h.running || h.cfg.Mesh == nil || m.eval.PublicNetID == "" {
		if m.owner != nil {
			m.owner.Apply(m.revision, nil)
		}
		return
	}
	if m.owner == nil {
		m.owner = orchestrator.New(h.runMesh)
	}
	awake := h.meshAwakeLocked()
	if !awake && h.meshRebindTimer != nil {
		h.meshRebindTimer.Stop()
		h.meshRebindTimer = nil
		m.path++
	}
	if m.pending && m.active == 0 {
		m.config++
		m.pending = false
	}
	// Let a transfer pinned to this exact instance finish. A new LAN stream
	// or a different mesh must never start a runner through the policy hold.
	if m.policyPaused && m.active > 0 && !h.cfg.Stopped && h.network != "none" {
		st := m.owner.Status(phoneMeshID)
		if st.Phase == orchestrator.Running && st.Active > 0 && st.Instance.Config == m.config && st.Instance.PublicNetID == m.eval.PublicNetID {
			return
		}
	}
	h.meshDelegated = awake && m.eval.Decision == arbitrator.DelegatedToHub && !m.eval.DebouncePending
	m.owner.Apply(m.revision, []orchestrator.Intent{{Evaluation: m.eval, Enabled: true, Suspended: !awake, Config: m.config}})
}

// watchMesh is the sole consumer of lifecycle notifications. Waiters reread status on each change.
func (h *Host) watchMesh(ctx context.Context, owner *orchestrator.Manager, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-owner.Changes():
		}
		h.mu.Lock()
		if h.srvCtx != ctx {
			h.mu.Unlock()
			return
		}
		close(h.mesh.changed)
		h.mesh.changed = make(chan struct{})
		h.mu.Unlock()
		h.notify()
	}
}

// drainMesh takes over Changes after the listener watcher exits and retries one failed close.
func drainMesh(owner *orchestrator.Manager) error {
	retried := false
	for {
		st := owner.Status(phoneMeshID)
		switch st.Phase {
		case orchestrator.Idle, orchestrator.Failed:
			return st.Err
		case orchestrator.StopFailed:
			if retried || !owner.Retry(st.Instance) {
				return st.Err
			}
			retried = true
		default:
			<-owner.Changes()
		}
	}
}

// onNetworkChanged records a ConnectivityManager network transition and schedules a debounced
// EasyTier mesh rebind when switching between live transports (e.g., cellular <-> wifi).
func (h *Host) onNetworkChanged(kind string) {
	h.networkChanged(nil, kind)
}

// networkChanged accepts legacy transport names and ordered default-network observations.
// A replacement Wi-Fi network advances the path even when its transport is unchanged.
func (h *Host) networkChanged(ctx context.Context, kind string) {
	kind, raw, ordered := strings.Cut(kind, ":")
	var revision uint64
	if ordered {
		var err error
		revision, err = strconv.ParseUint(raw, 10, 64)
		if err != nil || revision == 0 {
			return
		}
	}
	h.mu.Lock()
	if ctx != nil && h.srvCtx != ctx {
		h.mu.Unlock()
		return
	}
	if kind == "" {
		kind = "none"
	}
	prev := h.network
	// StartServer clears the transport so a new listener can accept the same initial revision.
	stale := revision <= h.mesh.networkRevision
	if !ordered {
		stale = h.mesh.networkRevision != 0 || prev == kind
	}
	if prev != "" && stale {
		h.mu.Unlock()
		return
	}
	h.mesh.networkRevision = revision
	h.network = kind
	if prev != "" {
		for hash, c := range h.connections {
			c.lastStatus = time.Time{}
			if c.sockets == 0 {
				h.dropConnectionLocked(hash)
			}
		}
	}
	h.mesh.path++
	path := h.mesh.path
	if h.mesh.owner != nil {
		h.mesh.owner.UpdatePaths(path, path)
	}
	if h.meshRebindTimer != nil {
		h.meshRebindTimer.Stop()
		h.meshRebindTimer = nil
	}
	shouldRebind := prev != "" && h.meshAwakeLocked() && h.cfg.Mesh != nil
	if shouldRebind {
		delay := h.meshRebindDelay
		if delay <= 0 {
			delay = 700 * time.Millisecond
		}
		s := h.cfg.Mesh
		h.meshRebindTimer = time.AfterFunc(delay, func() {
			h.mu.Lock()
			if h.mesh.path != path {
				h.mu.Unlock()
				return
			}
			h.meshRebindTimer = nil
			if h.cfg.Mesh != s || !h.meshAwakeLocked() {
				h.mu.Unlock()
				return
			}
			h.mesh.pending = true
			h.applyMeshLocked()
			fn := h.onMeshRebind
			h.mu.Unlock()
			if fn != nil {
				fn()
			}
		})
		h.appendAuditLocked(L.ActivityNetwork, fmt.Sprintf("network switched (%s -> %s), refreshing mesh", prev, kind))
	} else {
		h.applyMeshLocked()
	}
	refreshLAN := h.running && h.foreground && h.srv != nil
	refreshBridge := h.running && h.bridgeMgr != nil
	mgr := h.bridgeMgr
	// A passive registration has no topology watch. A new default network can
	// both establish and end a Trusted Wi-Fi hold, even while the screen is off.
	refreshPolicy := refreshBridge && prev != "" && kind != "none" && !h.foreground && h.cfg.Standby && h.cfg.Mesh != nil
	h.mu.Unlock()
	if refreshBridge {
		h.syncBridgeManagerPolicy()
	}
	if refreshPolicy {
		// New assistants keep a passive capability stream. Only a legacy or
		// disconnected bridge needs an explicit refresh on a network change.
		ms := mgr.Snapshot()
		refreshPolicy = ms.Enabled && (!ms.Connected || ms.Status == nil || !slices.Contains(ms.Status.Capabilities, bridge.CapabilityWatchCapabilities))
	}
	if refreshPolicy {
		go func() {
			probe, cancel := context.WithTimeout(context.Background(), arbitrator.DefaultDisconnectDebounce)
			defer cancel()
			_, _ = mgr.EnsureAwake(probe)
		}()
	}
	if refreshLAN {
		h.syncLANAdvertising()
		h.refreshAddresses()
	}
	h.notify()
}

// LeaveMesh stops the embedded mesh and forgets the network.
func (h *Host) LeaveMesh() {
	h.mu.Lock()
	h.cfg.Mesh = nil
	h.mesh.eval = arbitrator.Evaluation{}
	h.lastDelegated = nil
	h.arb.Reset()
	h.applyMeshLocked()
	h.meshDelegated = false
	h.mesh.err = ""
	h.appendAuditLocked(L.ActivityNetwork, "left mesh")
	h.saveConfigLocked()
	h.mu.Unlock()
	h.notify()
}

// MeshState reports the remembered network and whether its mesh is running, for the view.
func (h *Host) MeshState() (name string, running bool, errMsg string) {
	h.mu.Lock()
	owner := h.mesh.owner
	if h.cfg.Mesh != nil {
		name = h.cfg.Mesh.NetworkName
	}
	errMsg = h.mesh.err
	h.mu.Unlock()
	if owner != nil && name != "" {
		st := owner.Status(phoneMeshID)
		running = st.Phase == orchestrator.Running
		if st.Err != nil {
			errMsg = st.Err.Error()
		}
	}
	return name, running, errMsg
}

// meshHandle retires the phone's single reserved native instance.
type meshHandle struct{ mgr *mesh.Manager }

// Close retains ownership on failure so a replacement cannot race the old instance.
func (m meshHandle) Close() error { return m.mgr.Stop("") }

// runMesh uses credentials only inside the local adapter. A late start transfers its handle for cleanup.
func (h *Host) runMesh(ctx context.Context, i orchestrator.Instance) (io.Closer, error) {
	h.mu.Lock()
	if ctx.Err() != nil || !h.meshAwakeLocked() || h.cfg.Mesh == nil || h.mesh.config != i.Config {
		h.mu.Unlock()
		return nil, context.Canceled
	}
	s := *h.cfg.Mesh
	mgr := h.mesh.mgr
	h.mu.Unlock()
	secret, err := unseal(s.SealedSecret)
	if err != nil {
		return nil, err
	}
	if mgr == nil {
		lib, err := openCore(h.stateDir)
		if err != nil {
			return nil, err
		}
		h.mu.Lock()
		h.mesh.lib = lib
		h.mesh.mgr = mesh.NewManager(lib)
		mgr = h.mesh.mgr
		h.mu.Unlock()
	}
	name := h.meshHost()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	err = mgr.Start(mesh.Config{Enabled: true, NetworkName: s.NetworkName, NetworkSecret: string(secret), DeviceName: name, Peers: s.Peers, LowPower: !s.FullSpeed})
	if err == nil && !mgr.Status("").Running {
		err = errors.New("mesh did not start")
	}
	return meshHandle{mgr}, err
}

func makePairChoices(code string) [3]string {
	out := [3]string{code}
	for i := 1; i < len(out); i++ {
		for {
			n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
			var cand string
			if err == nil {
				cand = fmt.Sprintf("%06d", n.Int64())
			} else {
				cand = fmt.Sprintf("%06d", (time.Now().UnixNano()+int64(i)*137)%1_000_000)
			}
			dup := false
			for j := 0; j < i; j++ {
				if out[j] == cand {
					dup = true
					break
				}
			}
			if !dup {
				out[i] = cand
				break
			}
		}
	}
	for i := len(out) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			continue
		}
		j := int(n.Int64())
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// askPair shows a 3-choice pairing confirmation prompt to the phone's user and waits for the answer.
// Returns: true only when the user taps the matching 6-digit SAS code within companion.PairWait; a second
// request while one is showing is declined.
func (h *Host) askPair(req companion.PairRequest) bool {
	p := &pairPrompt{
		req:     req,
		choices: makePairChoices(req.Code),
		answer:  make(chan bool, 1),
	}
	h.mu.Lock()
	if h.pair != nil {
		h.mu.Unlock()
		return false
	}
	h.pair = p
	h.mu.Unlock()
	h.notify()
	androidbridge.ShowPairNotification(L.PairNotifTitle(), L.PairNotifPrompt(req.ClientName))
	defer androidbridge.CancelPairNotification()

	var ok bool
	select {
	case ok = <-p.answer:
	case <-req.Disconnected:
	case <-time.After(companion.PairWait):
	}
	h.mu.Lock()
	if h.pair == p {
		h.pair = nil
	}
	client := req.ClientName
	summary := func() string { return client + " · " + L.ActivityPairDecline() }
	if ok {
		summary = func() string { return L.AuditAllowed(client) }
	}
	h.appendAuditLocked(summary, fmt.Sprintf("pairing with %q: allowed=%v", req.ClientName, ok))
	h.mu.Unlock()
	h.notify()
	return ok
}

// AnswerPairChoice delivers the user's tapped 6-digit confirmation code choice, allowing pairing
// only if chosen matches the active request's TLS-bound code in constant time (`INV-09`).
func (h *Host) AnswerPairChoice(chosen string) {
	if req, ok := h.PendingPair(); ok {
		h.answerPrompt(req, chosen)
	}
}

// answerPrompt binds a code or decline to the exact request displayed by the tapped card.
func (h *Host) answerPrompt(req companion.PairRequest, chosen string) {
	h.mu.Lock()
	p := h.pair
	if p == nil || p.req != req {
		h.mu.Unlock()
		return
	}
	h.pair = nil
	h.mu.Unlock()
	matched := chosen != "" && subtle.ConstantTimeCompare([]byte(strings.TrimSpace(chosen)), []byte(strings.TrimSpace(p.req.Code))) == 1
	p.answer <- matched
	h.notify()
}

// PendingPair returns the pairing request waiting for the user, if any.
func (h *Host) PendingPair() (companion.PairRequest, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pair == nil {
		return companion.PairRequest{}, false
	}
	return h.pair.req, true
}

// PendingPairChoices returns the pairing request waiting for the user along with three shuffled
// 6-digit options (one real SAS code and two decoys), if any.
func (h *Host) PendingPairChoices() (companion.PairRequest, [3]string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pair == nil {
		return companion.PairRequest{}, [3]string{}, false
	}
	return h.pair.req, h.pair.choices, true
}

// SetMeshFullSpeed switches the joined mesh between low-power (the default) and full speed.
// Side effects: saves the choice and restarts the running mesh with it.
func (h *Host) SetMeshFullSpeed(full bool) {
	h.mu.Lock()
	if h.cfg.Mesh == nil || h.cfg.Mesh.FullSpeed == full {
		h.mu.Unlock()
		return
	}
	h.cfg.Mesh.FullSpeed = full
	h.mesh.pending = true
	h.applyMeshLocked()
	h.saveConfigLocked()
	h.mu.Unlock()
	h.notify()
}

// MeshFullSpeed reports whether the joined mesh runs at full speed instead of low-power.
func (h *Host) MeshFullSpeed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg.Mesh != nil && h.cfg.Mesh.FullSpeed
}

// meshHost is the EasyTier hostname the phone joins networks under: its canonical 16-hex
// unified NodeID and actual OS-allocated dynamic TCP port encoded via peerdisc.FormatMeshHostname
// ("af-<16hex>-<4hexport>", fitting within EasyTier's 32-byte limit).
func (h *Host) meshHost() string {
	h.mu.Lock()
	port := h.servicePortLocked()
	h.mu.Unlock()
	if port < 0 || port > 65535 {
		port = 0
	}
	return mesh.PhoneMeshHostname(h.meshID(), uint16(port))
}

// nodeIDHex returns this phone's canonical 16-hex unified NodeID from MyGo-Network/nodeid,
// migrating any legacy 8-hex MeshID in-place and preserving it in LegacyMeshID.
func (h *Host) nodeIDHex() string {
	return h.meshID()
}

// meshID is the phone's deterministic unified 16-hex NodeID used in its EasyTier hostname,
// App Network Assistant service metadata, and deterministic Companion port derivation.
// Side effects: upgrades and saves MeshID in companion.json when LocalNodeID resolves.
func (h *Host) meshID() string {
	h.mu.Lock()
	if conv := h.convergedNodeID; conv != "" {
		h.mu.Unlock()
		return conv
	}
	h.mu.Unlock()
	if id, err := mesh.LocalNodeID(); err == nil && !id.IsZero() {
		hexID := id.Hex()
		h.mu.Lock()
		if !strings.EqualFold(h.cfg.MeshID, hexID) {
			if h.cfg.MeshID != "" && !mesh.IsUnifiedNodeID(h.cfg.MeshID) && h.cfg.LegacyMeshID == "" {
				h.cfg.LegacyMeshID = h.cfg.MeshID
			}
			h.cfg.MeshID = hexID
			h.saveConfigLocked()
		}
		h.mu.Unlock()
		return hexID
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg.MeshID == "" {
		seed := h.stateDir
		if seed == "" {
			seed = "androfuse-companion-fallback"
		}
		h.cfg.MeshID = nodeid.Derive("android", seed).Hex()
		h.saveConfigLocked()
	}
	return h.cfg.MeshID
}

// meshForm is what the phone's own network editor holds: the network name, the name shown for
// it, its servers (one per line) and secret, and why the last save failed.
type meshForm struct {
	Name, Label, Servers, Secret, Err string
	Saving                            bool
}

// editMesh opens the network editor with the remembered network's name and servers (the secret
// is never shown again, so it must be typed).
func (h *Host) editMesh() {
	f := &meshForm{}
	h.mu.Lock()
	if s := h.cfg.Mesh; s != nil {
		f.Name, f.Label, f.Servers = s.NetworkName, s.Label, strings.Join(s.Peers, "\n")
	}
	h.meshForm = f
	h.mu.Unlock()
	h.notify()
}

// saveMeshForm joins the network the phone's person typed, in place of the one a computer handed
// over, and closes the editor; a failure stays in the editor.
// Side effects: see JoinMesh; runs off the UI thread and redraws when done.
func (h *Host) saveMeshForm(f meshForm) {
	var servers []string
	for _, s := range strings.Split(f.Servers, "\n") {
		if s = strings.TrimSpace(s); s != "" {
			servers = append(servers, s)
		}
	}
	res, err := h.joinMesh(companion.MeshJoinRequest{NetworkName: f.Name, NetworkSecret: f.Secret, Peers: servers, Label: f.Label}, "on this phone")
	if err == nil && res.Message != "" {
		err = errors.New(res.Message)
	}
	h.mu.Lock()
	if err != nil {
		f.Err = err.Error()
		f.Saving = false
		h.meshForm = &f
	} else {
		h.meshForm = nil
	}
	h.mu.Unlock()
	h.notify()
}
