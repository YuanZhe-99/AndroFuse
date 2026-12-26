package gui

import (
	"context"
	"slices"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/bridge"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// localDetectedAddresses returns this PC's cached proxy-clean detected local addresses
// (LAN IPv4, .local, *.ts.net, *.et.net, *.mygo.internal) for self-filtering and UI chips.
func (a *App) localDetectedAddresses() []string {
	a.mu.Lock()
	cached := slices.Clone(a.localLANAddrs)
	a.mu.Unlock()
	if len(cached) > 0 {
		return cached
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	return a.detectLocalAddresses(ctx)
}

// detectLocalAddresses queries MyGo-Network/netaddr alongside active EasyTier MyGo and built-in
// EasyTier status to collect proxy-clean local addresses free of Fake-IPs, Hyper-V switches,
// Fusion sentinels, and bare DNS zone suffixes.
func (a *App) detectLocalAddresses(ctx context.Context) []string {
	snap := a.assistantSnapshot()
	var hubStatus *bridge.Status
	if snap.Enabled && snap.Available {
		cp := snap.Status
		hubStatus = &cp
	}
	var builtInIPs []string
	a.mu.Lock()
	for _, v := range a.netViews {
		if v.Status.Running && v.Info.IPv4 != "" {
			builtInIPs = append(builtInIPs, v.Info.IPv4)
		}
	}
	a.mu.Unlock()
	return mesh.DetectLocalAddresses(ctx, hubStatus, builtInIPs...)
}

// advertisedLocalEndpoints withdraws legacy addresses. A mesh transport port is not a peer listener.
func (a *App) advertisedLocalEndpoints() []string { return []string{} }

// pairNetworkConfig returns the running network a newly paired phone joins, with its secret.
func (a *App) pairNetworkConfig() (mesh.Config, bool) {
	a.mu.Lock()
	id := ""
	if a.prefs.Mesh != nil {
		id = a.prefs.Mesh.PairNetwork
	}
	a.mu.Unlock()
	a.rt.coreMu.Lock()
	defer a.rt.coreMu.Unlock()
	cfg, ok := a.rt.meshCfgs[id]
	return cfg, ok && cfg.NetworkName != ""
}

// pairNetworkName is the shown name of the network a newly paired phone would join, or "" when
// that network is not joined.
func (a *App) pairNetworkName() string {
	cfg, ok := a.pairNetworkConfig()
	if !ok {
		return ""
	}
	if n, found := a.network(cfg.Instance); found {
		return n.shownName()
	}
	return cfg.NetworkName
}
