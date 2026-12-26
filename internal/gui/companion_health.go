package gui

import (
	"context"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
)

// authenticatedStatus validates a status reply before accepting its endpoint snapshot.
// An unbound first pairing may read status but cannot update a remembered endpoint list.
func (a *App) authenticatedStatus(ctx context.Context, r RememberedDevice, c *companion.Client) (companion.DeviceStatus, error) {
	started := time.Now()
	st, err := c.GetStatus(ctx)
	if err != nil {
		return companion.DeviceStatus{}, err
	}
	if !matchesPhoneStatus(r, c.PeerInfo(), st) {
		return companion.DeviceStatus{}, companion.ErrIdentity
	}
	if r.Companion != nil {
		a.syncActiveCompanionEndpoints(ctx, r.HardwareHash, *r.Companion, st.AdvertisedEndpoints, started)
		a.mu.Lock()
		current := a.samePairingLocked(r.HardwareHash, *r.Companion)
		a.mu.Unlock()
		if !current {
			return companion.DeviceStatus{}, companion.ErrIdentity
		}
	}
	if err := ctx.Err(); err != nil {
		return companion.DeviceStatus{}, err
	}
	return st, nil
}

// companionHealthCheck is a unique request generation. Its observation timestamps protect
// independent verification and reconnect successes that may complete outside this poll.
type companionHealthCheck struct {
	ctx               context.Context
	cancel            context.CancelFunc
	seen, independent time.Time
	source            healthSource
}

// healthSource distinguishes a duplicate poll from a topology change or explicit reconnect.
type healthSource int

const (
	healthPoll healthSource = iota
	healthTopology
	healthManual
)

// cancelHealthLocked invalidates callbacks before forgetting or replacing a pairing.
func (r *RememberedDevice) cancelHealthLocked() {
	if r.health != nil {
		r.health.cancel()
		r.health = nil
	}
}

// beginHealth coalesces selected, periodic and discovery requests for the same pairing.
func (a *App) beginHealth(ctx context.Context, r RememberedDevice) *companionHealthCheck {
	return a.reserveHealth(ctx, r, healthPoll)
}

// refreshCompanionHealth supersedes probes of a previous topology before scheduling a worker.
func (a *App) refreshCompanionHealth(ctx context.Context, r RememberedDevice) {
	if h := a.reserveHealth(ctx, r, healthTopology); h != nil {
		go a.runCompanionHealth(r, h)
	}
}

// reserveHealth serializes changes of ownership under the same lock as status publication.
func (a *App) reserveHealth(ctx context.Context, r RememberedDevice, source healthSource) *companionHealthCheck {
	a.mu.Lock()
	defer a.mu.Unlock()
	hash := r.HardwareHash
	if ctx.Err() != nil || r.Companion == nil || !a.samePairingLocked(hash, *r.Companion) {
		return nil
	}
	current := &a.remembered[a.rememberedIndexLocked(hash)]
	if source == healthTopology && !current.AutoReconnect && !a.companionLiveLocked(hash) {
		return nil
	}
	if current.health != nil && current.health.ctx.Err() == nil && (source == healthPoll || current.health.source == healthManual) {
		return nil
	}
	current.cancelHealthLocked()
	child, cancel := context.WithCancel(ctx)
	current.health = &companionHealthCheck{ctx: child, cancel: cancel, seen: a.companionSeen[hash], independent: a.independent[hash], source: source}
	return current.health
}

// healthCurrentLocked requires the same live request and unchanged observation generation.
func (a *App) healthCurrentLocked(r RememberedDevice, h *companionHealthCheck) bool {
	hash := r.HardwareHash
	return h != nil && h.ctx.Err() == nil && a.samePairingLocked(hash, *r.Companion) &&
		a.remembered[a.rememberedIndexLocked(hash)].health == h &&
		h.seen == a.companionSeen[hash] && h.independent == a.independent[hash]
}

// finishHealth releases only the caller's reservation, including on early returns.
func (a *App) finishHealth(r RememberedDevice, h *companionHealthCheck) {
	h.cancel()
	a.mu.Lock()
	if i := a.rememberedIndexLocked(r.HardwareHash); i >= 0 && a.remembered[i].health == h {
		a.remembered[i].health = nil
	}
	a.mu.Unlock()
}

// shouldPollCompanion uses passive discovery and the same sanitized cache as dialing.
// Neither an advertisement nor a cached address counts as authenticated presence.
func (a *App) shouldPollCompanion(r RememberedDevice) bool {
	if r.Companion == nil {
		return false
	}
	if a.hasOnlineADB(r.HardwareHash) || a.compHashConnected(r.HardwareHash) {
		return true
	}
	if !r.AutoReconnect {
		return false
	}
	b := *r.Companion
	if b.NodeID == "" {
		b.NodeID = r.NodeID
	}
	last, _ := a.peerStatusFor(r.HardwareHash)
	if r.Endpoint != "" || b.LANHost != "" || last.WifiIPv4 != "" || mesh.SanitizeCachedEndpoints(b.AdvertisedEndpoints) != nil {
		return true
	}
	if len(assistantPhoneRoutes(a.assistantSnapshot(), b)) > 0 || len(a.builtinPhoneRoutes(b)) > 0 {
		return true
	}
	if normalizePeerNodeID(b.NodeID, b.MeshHost) == "" {
		return false
	}
	return len(discoveredLANRoutes(a.peerDiscSnapshot(), b)) > 0
}
