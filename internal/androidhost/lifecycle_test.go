package androidhost

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/orchestrator"
)

// TestManualPortAndListenerProof checks that automatic observations cannot replace an explicit port.
func TestManualPortAndListenerProof(t *testing.T) {
	h := New("", nil)
	h.running = true
	h.srvCtx = context.Background()
	h.cfg.ListenPort = 443
	if h.desiredServiceReg() != nil || len(h.AdvertisedEndpoints()) != 0 {
		t.Fatal("published preference without a listener")
	}
	h.SetWirelessADBPort(443)
	h.observeWirelessPort(h.srvCtx, 0)
	if h.Config().WirelessADBPort != 443 {
		t.Fatal("discovery cleared explicit port")
	}
	h.SetWirelessADBPort(0)
	if h.Config().WirelessADBPort != 0 {
		t.Fatal("explicit clear ignored")
	}
}

// TestStopDuringStart verifies that an obsolete native start is drained before returning.
func TestStopDuringStart(t *testing.T) {
	h := New("", nil)
	h.running = true
	h.cfg.Mesh = &MeshSettings{NetworkName: "fixture"}
	started := make(chan struct{})
	ended := make(fixtureHandle)
	h.mesh.owner = orchestrator.New(func(ctx context.Context, _ orchestrator.Instance) (io.Closer, error) {
		close(started)
		<-ctx.Done()
		return ended, nil
	})
	h.mesh.eval = arbitrator.Evaluation{NetworkID: phoneMeshID, PublicNetID: "fixture", Decision: arbitrator.RunStandalone}
	h.applyMeshLocked()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no start")
	}
	if err := h.StopServer(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	default:
		t.Fatal("late handle survived stop")
	}
}

// TestAuthenticatedWithdrawal exercises missing and explicit empty snapshots on the authenticated binding.
func TestAuthenticatedWithdrawal(t *testing.T) {
	h := New(t.TempDir(), nil)
	req := companion.AuthRequest{Token: h.Config().Token, ComputerID: "fixture"}
	if !h.checkToken(req) {
		t.Fatal("legacy auth failed")
	}
	h.mu.Lock()
	h.cfg.Computers[0].AdvertisedEndpoints = []string{"fixture.example:443"}
	h.mu.Unlock()
	if !h.checkToken(req) || len(h.Computers()[0].AdvertisedEndpoints) != 1 {
		t.Fatal("omission withdrew an endpoint")
	}
	req.AdvertisedEndpoints = []string{}
	bad := req
	bad.Token = "invalid-fixture"
	if h.checkToken(bad) || len(h.Computers()[0].AdvertisedEndpoints) != 1 {
		t.Fatal("unauthenticated withdrawal")
	}
	if !h.checkToken(req) || len(h.Computers()[0].AdvertisedEndpoints) != 0 {
		t.Fatal("explicit withdrawal ignored")
	}
	h.mu.Lock()
	h.cfg.Computers[0].AdvertisedEndpoints = []string{"fixture.example:443"}
	h.cfg.Computers[0].EndpointsAt = time.Now().Add(-2 * endpointLifetime)
	h.mu.Unlock()
	req.AdvertisedEndpoints = nil
	if !h.checkToken(req) || len(h.Computers()[0].AdvertisedEndpoints) != 0 {
		t.Fatal("omission renewed expired cache")
	}
}

// TestPhonePathOwnership prevents service ports from leaking across paths on one node.
func TestPhonePathOwnership(t *testing.T) {
	ms := bridge.ManagerSnapshot{Peers: []bridge.PeerRecord{{Paths: []bridge.PeerPath{{NetworkID: "first", Services: []bridge.ServiceRegistration{{Port: 443}}}, {NetworkID: "second"}}}}}
	before := phoneSnapshot(ms, nil)
	if len(before.Peers) != 2 || len(before.Peers[0].Services) != 1 || len(before.Peers[1].Services) != 0 {
		t.Fatal("service crossed paths")
	}
	ms.Peers[0].Paths[1].Hostname = "fixture.example"
	if assistantSnapVisibleEqual(before, phoneSnapshot(ms, nil)) {
		t.Fatal("same-size path change hidden")
	}
}

// TestRebindIntent checks that neither a stale timer nor a network callback wakes an idle phone.
func TestRebindIntent(t *testing.T) {
	h := New("", nil)
	h.meshRebindDelay = time.Hour
	h.running = true
	h.foreground = false
	h.cfg.Standby = false
	h.cfg.Mesh = &MeshSettings{NetworkName: "fixture"}
	h.onNetworkChanged("wifi")
	h.onNetworkChanged("cellular")
	if h.meshRebindTimer != nil {
		t.Fatal("idle rebind armed")
	}
	release := h.acquireStreamActivity()
	h.onNetworkChanged("wifi")
	if h.meshRebindTimer == nil {
		t.Fatal("active path ignored")
	}
	h.onNetworkChanged("none")
	if h.meshRebindTimer != nil {
		t.Fatal("offline timer survived")
	}
	release()
	release()
	h.StopServer()
	h.onNetworkChanged("wifi")
	if h.meshRebindTimer != nil || h.standaloneSuspend != nil {
		t.Fatal("stopped host scheduled work")
	}
}

// TestServerExitOwnership checks that only the exiting listener can detach observers and cancel its context.
func TestServerExitOwnership(t *testing.T) {
	h := New("", nil)
	old := &companion.Server{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.running, h.srv, h.srvCtx, h.cancelSrv = true, old, ctx, cancel
	calls := 0
	h.stopNetWatch = func() { calls++ }
	h.finishServer(old, errors.New("fixture accept error"))
	if ctx.Err() == nil || calls != 1 || h.Running() || h.lastErr == "" {
		t.Fatal("incomplete cleanup")
	}
	h.running, h.srv = true, &companion.Server{}
	h.finishServer(old, nil)
	if !h.Running() || calls != 1 {
		t.Fatal("late return retired replacement")
	}
}

// fixtureHandle records when the orchestrator retires a local attempt.
type fixtureHandle chan struct{}

// Close reports completion to the test.
func (f fixtureHandle) Close() error { close(f); return nil }

// TestMeshDrain checks overlapping activities and a capability change during a transfer.
func TestMeshDrain(t *testing.T) {
	h := New("", nil)
	h.running = true
	h.cfg.Mesh = &MeshSettings{NetworkName: "fixture"}
	ended := make(fixtureHandle)
	h.mesh.owner = orchestrator.New(func(context.Context, orchestrator.Instance) (io.Closer, error) { return ended, nil })
	h.mesh.eval = arbitrator.Evaluation{NetworkID: phoneMeshID, PublicNetID: "fixture", Decision: arbitrator.RunStandalone}
	h.applyMeshLocked()
	deadline := time.After(time.Second)
	for h.mesh.owner.Status(phoneMeshID).Phase != orchestrator.Running {
		select {
		case <-h.mesh.owner.Changes():
		case <-deadline:
			t.Fatal("no start")
		}
	}
	a, b := h.acquireStreamActivity(), h.acquireStreamActivity()
	lease := h.streamCtx
	if lease == nil {
		t.Fatal("missing shared renewal")
	}
	h.mu.Lock()
	h.mesh.eval.Decision = arbitrator.DelegatedToHub
	h.applyMeshLocked()
	h.mu.Unlock()
	a()
	a()
	if lease.Err() != nil {
		t.Fatal("first close canceled shared renewal")
	}
	if st := h.mesh.owner.Status(phoneMeshID); st.Phase != orchestrator.Running || st.Active != 1 {
		t.Fatal("early stop", st)
	}
	b()
	if lease.Err() == nil {
		t.Fatal("last close left renewal running")
	}
	select {
	case <-ended:
	case <-deadline:
		t.Fatal("no drain")
	}
}

// TestInboundProof requires a confirmed service and a usable route before handing off the phone.
func TestInboundProof(t *testing.T) {
	st := bridge.Status{Dataplane: bridge.DataplaneAndroidUserspace, Capabilities: []string{bridge.CapabilityListenTCP}}
	ms := bridge.ManagerSnapshot{Status: &st, Enabled: true, Connected: true, ServiceRegistered: true}
	if phoneInboundReady(ms) {
		t.Fatal("unconfirmed acceptor")
	}
	ms.InboundListening = true
	if !phoneInboundReady(ms) {
		t.Fatal("confirmed acceptor ignored")
	}
	ms.InboundError = errors.New("fixture")
	if phoneInboundReady(ms) {
		t.Fatal("failed acceptor")
	}
	ms.InboundError = nil
	st.Capabilities = nil
	if !phoneListenFilter(st) {
		t.Fatal("legacy accept path removed")
	}
	if phoneInboundReady(ms) {
		t.Fatal("revoked capability")
	}
	st.CallerRouted = true
	if !phoneInboundReady(ms) {
		t.Fatal("direct route ignored")
	}
}
