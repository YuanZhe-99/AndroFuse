package gui

import (
	"context"
	"math/rand/v2"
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
	healthScheduled
	healthTopology
	healthManual
)

// healthSchedule belongs to one pairing and survives surface and worker changes.
type healthSchedule struct {
	checked, retry time.Time
	failures       int
	watchRetry     bool
}

// retryDelay spreads failed attempts across the upper quarter of a capped exponential delay.
func retryDelay(base time.Duration, failures int) time.Duration {
	if failures == 0 {
		return base
	}
	limit := min(15*time.Minute, base<<min(failures, 6))
	return limit - rand.N(limit/4)
}

// due defers hidden startup, immediately rechecks restored routes and coalesces rapid reopens.
func (s healthSchedule) due(started time.Time, period time.Duration, restored bool) time.Time {
	if s.watchRetry && period == activeHealth && !restored {
		return s.retry
	}
	if s.checked.Before(started) {
		if restored {
			return started
		}
		if period == trayHealth {
			return later(started.Add(period), s.retry)
		}
		if started.Sub(s.checked) > 2*time.Second {
			return started
		}
	}
	return later(s.checked.Add(period), s.retry)
}

// later selects the stricter of a cadence and an outstanding failure deadline.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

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
	if source == healthScheduled && (a.healthIntervalLocked(*current) == 0 || a.sharing[hash].Busy) {
		return nil
	}
	if current.health != nil && current.health.ctx.Err() == nil && (source <= healthScheduled || current.health.source == healthManual) {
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

// failHealthLocked withdraws verified presence and prevents a stale directory entry
// from overriding a failed manual or scheduled request. Call only for the current owner.
func (a *App) failHealthLocked(hash string) bool {
	r := &a.remembered[a.rememberedIndexLocked(hash)]
	s := &r.schedule
	s.checked = time.Now()
	s.watchRetry = false
	s.failures++
	s.retry = s.checked.Add(retryDelay(max(activeHealth, a.healthIntervalLocked(*r)), s.failures))
	changed := s.failures == 1 || !a.independent[hash].IsZero() || !a.companionSeen[hash].IsZero()
	delete(a.independent, hash)
	delete(a.companionSeen, hash)
	if a.compHash == hash && a.compConnected {
		a.compConnected = false
		changed = true
	}
	return changed
}

// recentCompanionReady lets USB arrival reuse a fresh authenticated observation if no
// daemon or network work remains. An obsolete pairing never supplies that evidence.
func (a *App) recentCompanionReady(r RememberedDevice, network string, joined bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.samePairingLocked(r.HardwareHash, *r.Companion) || time.Since(a.companionSeen[r.HardwareHash]) >= activeHealth {
		return false
	}
	st := a.peerStatus[r.HardwareHash]
	return st.DaemonReady && st.DaemonProto >= companion.DaemonProtoAppAudio && (!joined || st.MeshRunning && st.MeshNetwork == network)
}

// finishHealth releases only the caller's reservation, including on early returns.
func (a *App) finishHealth(r RememberedDevice, h *companionHealthCheck) {
	h.cancel()
	a.mu.Lock()
	if i := a.rememberedIndexLocked(r.HardwareHash); i >= 0 && a.remembered[i].health == h {
		a.remembered[i].health = nil
		a.wakeHealthLocked()
	}
	a.mu.Unlock()
}

// shouldPollCompanion uses passive discovery and the same sanitized cache as dialing.
// Neither an advertisement nor a cached address counts as authenticated presence.
func (a *App) shouldPollCompanion(r RememberedDevice) bool {
	if r.Companion == nil {
		return false
	}
	a.mu.Lock()
	syncing := a.sharing[r.HardwareHash].SyncNotices
	a.mu.Unlock()
	if syncing || a.hasOnlineADB(r.HardwareHash) || a.compHashConnected(r.HardwareHash) {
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
