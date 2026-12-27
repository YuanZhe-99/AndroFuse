package gui

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// noticeWatch owns the connection handed off by a successful explicit sync or health check.
type noticeWatch struct{ cancel context.CancelFunc }

// closeWatch invalidates pending events before cancellation closes the socket.
func (st *sharingState) closeWatch() {
	if st.watch != nil {
		st.watch.cancel()
		st.watch = nil
	}
}

// closeNoticeWatchesLocked releases connections on suspend or shutdown, retaining sync intent.
func (a *App) closeNoticeWatchesLocked() {
	for hash, st := range a.sharing {
		st.closeWatch()
		a.sharing[hash] = st
	}
}

// adoptNoticeWatchLocked consumes the client's existing authenticated socket only for an
// explicit subscription. Older servers continue to share the scheduled health request.
func (a *App) adoptNoticeWatchLocked(st *sharingState, r RememberedDevice, c *companion.Client) bool {
	if st.watch != nil || !st.SyncNotices || st.alertsDenied || !c.PeerInfo().NoticeWatch ||
		a.desktop.sleeping || a.quitting || a.update_.Installing || !a.samePairingLocked(r.HardwareHash, *r.Companion) {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &noticeWatch{cancel: cancel}
	st.watch = w
	go a.receiveNotices(ctx, w, r, c)
	return true
}

// receiveNotices rejects late snapshots after stop, re-pair, permission loss or replacement.
func (a *App) receiveNotices(ctx context.Context, w *noticeWatch, r RememberedDevice, c *companion.Client) {
	defer w.cancel()
	defer c.Close()
	hash := r.HardwareHash
	started := time.Now()
	err := c.WatchNotifications(ctx, func(items []companion.NotificationEvent) {
		a.mu.Lock()
		st := a.sharing[hash]
		changed := ctx.Err() == nil && st.watch == w && a.samePairingLocked(hash, *r.Companion) && !slices.Equal(st.Notices, items)
		if changed {
			st.setNotices(items)
			st.Revision++
			a.sharing[hash] = st
		}
		a.mu.Unlock()
		if changed {
			a.refreshViews()
		}
	})
	a.mu.Lock()
	st := a.sharing[hash]
	if st.watch != w {
		a.mu.Unlock()
		return
	}
	st.watch = nil
	if errors.Is(err, companion.ErrNoticesUnavailable) || !a.samePairingLocked(hash, *r.Companion) {
		st.stopNotifications()
		st.Failed, st.Message = true, L.ShareUnavailable()
		st.Revision++
	} else if i := a.rememberedIndexLocked(hash); i >= 0 {
		// A peer can accept authentication but close the stream immediately.
		// Keep its failure count independent of successful status replies.
		if time.Since(started) >= time.Minute {
			st.watchFailures = 0
		}
		s := &a.remembered[i].schedule
		s.checked = time.Now()
		s.retry = s.checked.Add(retryDelay(2*time.Second, st.watchFailures))
		s.watchRetry = true
		st.watchFailures++
	}
	a.sharing[hash] = st
	a.desktopChangedLocked()
	a.mu.Unlock()
	a.refreshViews()
}
