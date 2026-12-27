package gui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/MyGo-Helper/fsutil"
	"github.com/YuanZhe-99/MyGo-UI/reactive"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

const batchUpload = "upload"

// sharingState is device-scoped, volatile data. No notification, clipboard or file path enters preferences.
type sharingState struct {
	SyncNotices, alertsDenied bool
	watch                     *noticeWatch
	watchFailures             int
	Trail                     []companion.InboxEntry
	Files                     []companion.InboxEntry
	Notices                   []companion.NotificationEvent
	Read                      map[string]bool
	History, Paths            []string
	Completed                 int
	Acknowledged, TotalBytes  int
	Busy, Paused, Failed      bool
	Generation                uint64
	Revision                  uint64
	operation                 string
	cancel                    context.CancelFunc
	Message                   string
	Drafts                    map[string]string
	Preview                   *ui.Bitmap
	PreviewName               string
}

// stopRequest invalidates delayed results and interrupts the operation's dedicated TLS connection.
func (st *sharingState) stopRequest() {
	if st.cancel != nil {
		st.cancel()
	}
	st.cancel = nil
	st.Busy = false
	st.Generation = 0
	st.operation = ""
}

// stopNotifications also prevents a pending refresh from restarting synchronization.
func (st *sharingState) stopNotifications() {
	st.closeWatch()
	st.watchFailures = 0
	if st.operation == pageAlerts {
		st.stopRequest()
	}
	st.SyncNotices = false
	st.Notices, st.Read, st.Drafts = nil, nil, nil
}

// applySharingPermissions removes stale content as soon as a phone reports a revoked capability.
func (a *App) applySharingPermissions(hash string, perms companion.Permissions) {
	a.mu.Lock()
	changed := a.applySharingPermissionsLocked(hash, perms)
	a.mu.Unlock()
	if changed {
		a.refreshViews()
	}
}

// applyHealthPermissions checks probe ownership and the pre-dial sharing snapshot at publication.
// A newer share can supersede permissions without invalidating the phone's health observation.
func (a *App) applyHealthPermissions(r RememberedDevice, h *companionHealthCheck, before sharingState, perms companion.Permissions) bool {
	a.mu.Lock()
	current := a.healthCurrentLocked(r, h)
	st := a.sharing[r.HardwareHash]
	changed := current && st.Generation == before.Generation && st.Revision == before.Revision && a.applySharingPermissionsLocked(r.HardwareHash, perms)
	a.mu.Unlock()
	if changed {
		a.refreshViews()
	}
	return current
}

// applyRequestPermissions rejects a delayed handshake before it can cancel a replacement request.
func (a *App) applyRequestPermissions(ctx context.Context, r RememberedDevice, generation uint64, perms companion.Permissions) bool {
	a.mu.Lock()
	hash := r.HardwareHash
	live := ctx.Err() == nil && a.sharing[hash].Generation == generation && a.samePairingLocked(hash, *r.Companion)
	changed := live && a.applySharingPermissionsLocked(hash, perms)
	live = live && a.sharing[hash].Generation == generation && ctx.Err() == nil
	a.mu.Unlock()
	if changed {
		a.refreshViews()
	}
	return live
}

// applySharingPermissionsLocked mutates sharing state under the caller's ownership check.
func (a *App) applySharingPermissionsLocked(hash string, perms companion.Permissions) bool {
	st, ok := a.sharing[hash]
	changed := false
	if ok {
		if st.alertsDenied == perms.Notifications {
			st.alertsDenied = !perms.Notifications
			changed = true
		}
		if st.operation == pageAlerts && !perms.Notifications || st.operation == pageClips && !perms.Clipboard ||
			(st.operation == pageFiles || st.operation == batchUpload) && !perms.FileTransfer {
			st.stopRequest()
			st.Failed, st.Message = true, L.ShareUnavailable()
			changed = true
		}
		if !perms.Notifications && (st.SyncNotices || len(st.Notices) > 0 || len(st.Drafts) > 0 || len(st.Read) > 0) {
			st.stopNotifications()
			changed = true
		}
		if !perms.Clipboard && len(st.History) > 0 {
			st.History = nil
			changed = true
		}
		if !perms.FileTransfer && (len(st.Trail) > 0 || len(st.Files) > 0 || st.Preview != nil || st.PreviewName != "" || st.TotalBytes > 0) {
			st.Files = nil
			st.Trail = nil
			st.Preview = nil
			st.PreviewName = ""
			st.Acknowledged, st.TotalBytes = 0, 0
			changed = true
		}
		if changed {
			st.Revision++
			a.sharing[hash] = st
		}
	}
	return changed
}

// changeShare publishes an immutable copy to the target phone's views.
func (a *App) changeShare(hash string, change func(*sharingState)) {
	a.update(func() {
		if a.sharing == nil {
			a.sharing = make(map[string]sharingState)
		}
		st := a.sharing[hash]
		change(&st)
		st.Revision++
		a.sharing[hash] = st
	})
}

// stageFiles pins a dropped batch to the selected phone until explicitly confirmed.
func (a *App) stageFiles(paths []string) {
	if p, ok := a.currentSelectedPhone(); ok {
		a.stageFor(p.hash, paths)
	}
}

// stageFor displays file names for confirmation before opening any of the selected files.
func (a *App) stageFor(hash string, paths []string) {
	if len(paths) == 0 {
		return
	}
	a.changeShare(hash, func(st *sharingState) {
		if st.Busy || len(st.Paths) > 0 {
			return
		}
		st.Paths = slices.Clone(paths)
		st.Completed = 0
		st.Acknowledged, st.TotalBytes = 0, 0
		st.Failed = false
		st.Paused = false
		st.Message = ""
	})
	a.selectPhone(hash)
	a.choosePage(pageFiles)
	if a.mainWindow() != nil {
		a.Focus()
	}
}

// shareCall establishes an independently pinned connection for the named phone. A late response cannot change a newer request.
func (a *App) shareCall(hash, operation string, run func(context.Context, *companion.Client) (func(*sharingState), error)) {
	var generation uint64
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	a.changeShare(hash, func(st *sharingState) {
		if !st.Busy && !a.quitting {
			a.shareSequence++
			st.Generation = a.shareSequence
			generation = a.shareSequence
			st.Busy = true
			st.operation, st.cancel = operation, cancel
			st.Failed = false
			st.Message = ""
		}
	})
	if generation == 0 {
		cancel()
		return
	}
	go func() {
		defer cancel()
		var apply func(*sharingState)
		var c *companion.Client
		var stop func() bool
		var err error
		r, ok := a.RememberedFor(hash)
		if ok && r.Companion != nil {
			var token []byte
			token, err = openSecret(r.Companion.SealedToken)
			if err == nil {
				c, _, err = a.findCompanion(ctx, hash, *r.Companion, string(token))
				if err == nil {
					stop = context.AfterFunc(ctx, func() { _ = c.Close() })
					if a.applyRequestPermissions(ctx, r, generation, c.PeerInfo().Permissions) {
						apply, err = run(ctx, c)
					} else {
						err = context.Canceled
					}
				}
			}
		} else {
			err = errors.New("phone is no longer paired")
		}
		if stop != nil && !stop() {
			err = context.Canceled
		}
		adopted := false
		a.update(func() {
			st := a.sharing[hash]
			if st.Generation != generation {
				return
			}
			st.operation, st.cancel = "", nil
			st.Busy = false
			st.Failed = err != nil
			if err != nil {
				st.Message = L.ShareUnavailable()
			} else {
				st.Message = L.ShareDone()
				if apply != nil {
					apply(&st)
				}
				if operation == pageAlerts {
					adopted = a.adoptNoticeWatchLocked(&st, r, c)
				}
			}
			st.Revision++
			a.sharing[hash] = st
		})
		if !adopted {
			_ = c.Close()
		}
	}()
}

// sendBatch checks pause and cancellation before each file. Only acknowledged items advance the queue.
func (a *App) sendBatch(hash string) {
	a.changeShare(hash, func(st *sharingState) { st.Paused = false })
	a.shareCall(hash, batchUpload, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
		for {
			a.mu.Lock()
			st := a.sharing[hash]
			a.mu.Unlock()
			if ctx.Err() != nil || st.Paused || len(st.Paths) == 0 {
				return func(v *sharingState) { v.Message = "" }, nil
			}
			if st.Completed >= len(st.Paths) {
				return func(v *sharingState) { v.Paths = nil; v.Message = L.FilesSent(st.Completed) }, nil
			}
			path := st.Paths[st.Completed]
			data, err := fsutil.ReadRegularFileLimited(path, companion.MaxFilePushBytes)
			if err != nil {
				return nil, err
			}
			done, err := c.Upload(ctx, filepath.Base(path), data, func(offset int) (bool, bool) {
				var paused, canceled bool
				a.changeShare(hash, func(v *sharingState) {
					if st.Generation != v.Generation || len(v.Paths) == 0 {
						canceled = true
						return
					}
					v.Acknowledged, v.TotalBytes = offset, len(data)
					paused = v.Paused
				})
				return paused, canceled
			})
			if err != nil {
				return nil, err
			}
			if !done {
				return func(v *sharingState) { v.Message = "" }, nil
			}
			a.changeShare(hash, func(v *sharingState) {
				if st.Generation == v.Generation {
					v.Completed++
					v.Acknowledged, v.TotalBytes = 0, 0
				}
			})
		}
	})
}

// sharingViewKey keeps an active reply editor mounted across background discovery updates.
type sharingViewKey struct {
	revision             uint64
	paired, online, dark bool
	name                 string
	apps                 int
}

// sharingKey watches only values that affect this phone's sharing page.
func (a *App) sharingKey(hash string, rev *ui.Signal[uint64]) sharingViewKey {
	rev.Get()
	r, ok := a.RememberedFor(hash)
	p, _ := a.phoneByHash(hash)
	a.mu.Lock()
	version := a.sharing[hash].Revision
	a.mu.Unlock()
	return sharingViewKey{revision: version, paired: ok && r.Companion != nil, online: p.online, dark: ui.Current().Theme().Dark, name: p.name, apps: len(a.appsForDevice(hash))}
}

// sharingPane keeps the sharing ScrollView mounted across periodic notification syncs and file
// transfer progress updates so scroll position never resets.
func (a *App) sharingPane(page, hash string, rev *ui.Signal[uint64], scrolls reactive.ScrollRegistry) {
	ui.Column().Key("share-pane-"+page).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(gap)).Children(func() {
		ui.DynamicOn(func() sharingViewKey { return a.sharingKey(hash, rev) }, func(_ sharingViewKey) {
			if p, ok := a.phoneByHash(hash); ok {
				a.sharingHeader(page, p)
			}
		})
		scrolls.Track(ui.ScrollView().Key("share-scroll-"+page).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)), "share-"+hash+"-"+page).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
				ui.DynamicOn(func() sharingViewKey { return a.sharingKey(hash, rev) }, func(_ sharingViewKey) {
					if p, ok := a.phoneByHash(hash); ok {
						a.sharingPage(page, p)
					}
				})
			})
		})
	})
}

// sharingHeader renders the page title, pairing notice, and live transfer/sync status above the
// scrollable sharing body.
func (a *App) sharingHeader(page string, p launcherPhone) {
	hash := p.hash
	a.mu.Lock()
	st := a.sharing[hash]
	a.mu.Unlock()
	k := tok()
	for _, item := range navigation() {
		if item.id == page {
			ui.Text(item.name).Style(s.FontSize(sizeTitle), s.FontWeight(s.Bold))
		}
	}
	if r, ok := a.RememberedFor(hash); !ok || r.Companion == nil {
		ui.Text(L.LinkRequired())
		ui.Button(L.HomeMyPhones()).OnClick(func() { a.choosePage(pagePhones) })
		return
	}
	if !p.online && page == pageFiles && !st.Busy && len(st.Paths) == 0 {
		ui.Text(L.NoConnection()).Style(s.TextColor(k.warnText))
	} else if st.Busy {
		ui.Text(L.ShareUpdating())
	} else if page == pageAlerts && st.alertsDenied {
		ui.Text(L.AlertsPermission()).Style(s.TextColor(k.warnText))
	} else if st.Message != "" {
		color := k.goodText
		if st.Failed {
			color = k.warnText
		}
		ui.Text(st.Message).Style(s.TextColor(color))
	}
}

// sharingPage exposes real Companion actions and keeps permission failures visible inside the
// mounted sharing ScrollView.
func (a *App) sharingPage(page string, p launcherPhone) {
	hash := p.hash
	if r, ok := a.RememberedFor(hash); !ok || r.Companion == nil {
		return
	}
	a.mu.Lock()
	st := a.sharing[hash]
	a.mu.Unlock()
	k := tok()
	switch page {
	case pageFiles:
		ui.Text(L.ShareInbox()).Style(s.TextColor(k.text2))
		ui.Row().Style(s.Gap(gap), s.Wrap(true)).Children(func() {
			ui.PrimaryButton(L.ActionSendFile()).Disabled(st.Busy || len(st.Paths) > 0).OnClick(func() {
				a.chooseFiles(hash)
			})
			ui.Button(L.ShareRead()).Disabled(st.Busy).OnClick(func() {
				a.shareCall(hash, pageFiles, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
					files, err := c.Inbox(ctx)
					return func(v *sharingState) {
						v.Files = files
						v.Trail = nil
						v.Preview = nil
						if len(files) == 0 {
							v.Message = L.ShareEmpty()
						}
					}, err
				})
			})
			ui.Button(L.SharedFolder()).Disabled(st.Busy).OnClick(func() { a.browseFolder(hash, []companion.InboxEntry{{Name: L.SharedFolder(), Folder: true}}) })
		})
		if len(st.Trail) > 0 {
			ui.Row().Style(s.Gap(gap), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				if len(st.Trail) > 1 {
					iconBtn("parent", iconBack, L.ActionBack(), false).Disabled(st.Busy).OnClick(func() { a.browseFolder(hash, st.Trail[:len(st.Trail)-1]) })
				}
				ui.Text(st.Trail[len(st.Trail)-1].Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				iconBtn("folder-refresh", iconRefresh, L.ShareRefresh(), false).Disabled(st.Busy).OnClick(func() { a.browseFolder(hash, st.Trail) })
			})
		}
		if len(st.Paths) > 0 {
			ui.Textf("%s  ·  %d / %d", p.name, st.Completed, len(st.Paths)).Style(s.FontWeight(s.Bold))
			if st.TotalBytes > 0 {
				ui.ProgressBar(float32(st.Acknowledged) / float32(st.TotalBytes)).Style(s.Width(s.Fill))
			}
			ui.Row().Style(s.Gap(gap)).Children(func() {
				if st.operation == batchUpload {
					ui.Button(L.SharePause()).Disabled(st.Paused).OnClick(func() { a.changeShare(hash, func(v *sharingState) { v.Paused = true }) })
				} else {
					label := L.ShareSend()
					if st.Failed || st.Paused {
						label = L.ShareResume()
					}
					ui.PrimaryButton(label).Disabled(st.Busy).OnClick(func() { a.sendBatch(hash) })
				}
				ui.Button(L.ActionCancel()).OnClick(func() {
					a.changeShare(hash, func(v *sharingState) {
						v.Paths = nil
						v.Message = ""
						v.Paused = true
						v.Acknowledged, v.TotalBytes = 0, 0
					})
				})
			})
			for _, path := range st.Paths[st.Completed:] {
				ui.Text(filepath.Base(path)).Style(s.SingleLine(true))
			}
		}
		if st.Preview != nil {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
				ui.Text(st.PreviewName).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				iconBtn("dismiss-preview", winClose, L.PaneClose(), false).OnClick(func() { a.changeShare(hash, func(v *sharingState) { v.Preview = nil; v.PreviewName = "" }) })
			})
			ui.Image(st.Preview).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(260), s.Radius(radiusMD))
		}
		for _, file := range st.Files {
			if file.Folder {
				ui.Button(file.Name).Disabled(st.Busy || file.Handle == "").OnClick(func() { a.browseFolder(hash, append(slices.Clone(st.Trail), file)) })
				continue
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(gap), s.Width(s.Fill)).Children(func() {
				ui.Text(file.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Textf("%d KB", (file.Size+1023)/1024)
				switch strings.ToLower(filepath.Ext(file.Name)) {
				case ".jpg", ".jpeg", ".png":
					iconBtn("preview-"+file.Handle+file.Name, iconEye, L.SharePreview(), false).Disabled(st.Busy || file.Size > companion.MaxFilePushBytes).OnClick(func() { a.previewFile(hash, file) })
				}
				ui.Button(L.ActionSave()).Disabled(st.Busy || file.Size > companion.MaxFilePushBytes).OnClick(func() { go a.saveInbox(hash, file) })
			})
		}
	case pageClips:
		ui.Text(L.ShareClipsNote()).Style(s.TextColor(k.text2))
		ui.Row().Style(s.Gap(gap), s.Wrap(true)).Children(func() {
			ui.PrimaryButton(L.ClipSend()).Disabled(st.Busy).OnClick(func() {
				text := ui.Current().Clipboard().Text()
				if text != "" {
					a.sendTextTo(hash, text)
				} else {
					ui.Current().Toast(L.ClipBlank())
				}
			})
			ui.Button(L.ShareRead()).Disabled(st.Busy).OnClick(func() {
				a.shareCall(hash, pageClips, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
					text, err := c.PhoneClipboard(ctx)
					return rememberClip(text), err
				})
			})
		})
		if len(st.History) == 0 {
			ui.Text(L.ClipEmpty()).Style(s.TextColor(k.text2))
			return
		}
		ui.Divider()
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button(L.ShareClear()).OnClick(func() {
				a.changeShare(hash, func(v *sharingState) {
					if v.operation == pageClips {
						v.stopRequest()
					}
					v.History = nil
				})
			})
		})
		for i, text := range st.History {
			ui.Row().Key(fmt.Sprint("clip-", i)).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(gap)).Children(func() {
				ui.Text(text).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Button(L.ActionCopy()).OnClick(func() { ui.Current().Clipboard().SetText(text) })
			})
		}
	case pageAlerts:
		if !st.alertsDenied && !st.Busy && !st.Failed {
			if !st.SyncNotices {
				ui.Text(L.AlertsOff()).Style(s.TextColor(k.text2))
			} else if len(st.Notices) == 0 {
				ui.Text(L.AlertsEmpty()).Style(s.TextColor(k.text2))
			}
		}
		ui.Row().Key("notification-actions").Style(s.Gap(gap), s.Wrap(true), s.Width(s.Fill)).Children(func() {
			label := L.SyncAlerts()
			if st.SyncNotices {
				label = L.ShareRefresh()
			}
			ui.PrimaryButton(label).Key("sync-alerts").Disabled(st.Busy).OnClick(func() {
				a.shareCall(hash, pageAlerts, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
					if !st.SyncNotices && c.PeerInfo().NoticeWatch {
						return func(v *sharingState) { v.SyncNotices = true; v.Message = "" }, nil
					}
					items, err := c.Notifications(ctx)
					return func(v *sharingState) {
						v.SyncNotices = true
						v.setNotices(items)
						v.Message = ""
					}, err
				})
			})
			if !st.SyncNotices {
				return
			}
			ui.Button(L.ShareReadAll()).Key("mark-read").Disabled(len(st.Notices) == 0).OnClick(func() {
				a.changeShare(hash, func(v *sharingState) {
					v.Read = map[string]bool{}
					for _, n := range v.Notices {
						v.Read[n.ID] = true
					}
				})
			})
			ui.Button(L.StopAlerts()).Key("stop-alerts").OnClick(func() { a.changeShare(hash, (*sharingState).stopNotifications) })
		})
		for _, n := range st.Notices {
			card().Key("notice-" + n.ID).Children(func() {
				title := n.Title
				if title == "" {
					title = n.AppLabel
				} else if n.AppLabel != "" && title != n.AppLabel {
					title = n.AppLabel + " · " + title
				}
				if title == "" {
					title = L.Alerts()
				}
				if !st.Read[n.ID] {
					title = "●  " + title
				}
				ui.Text(title).Style(s.FontWeight(s.Bold))
				if n.Text != "" {
					ui.Text(n.Text)
				}
				if ap, ok := a.findCachedApp(hash, n.Package); ok {
					ui.Button(ap.Label).OnClick(func() { a.launchSelected(p, ap, OpenDefault) })
				}
				if n.CanReply {
					ui.Row().Style(s.Gap(gap), s.Width(s.Fill)).Children(func() {
						reply := ui.NewSignal(st.Drafts[n.ID])
						ui.Watch(reply.Get, func(text, _ string) {
							a.mu.Lock()
							defer a.mu.Unlock()
							v, ok := a.sharing[hash]
							if !ok || !v.SyncNotices || v.Drafts[n.ID] == text || !slices.ContainsFunc(v.Notices, func(item companion.NotificationEvent) bool { return item.ID == n.ID }) {
								return
							}
							v.Drafts = maps.Clone(v.Drafts)
							if v.Drafts == nil {
								v.Drafts = map[string]string{}
							}
							v.Drafts[n.ID] = text
							a.sharing[hash] = v
						})
						ui.TextInput(reply).Placeholder(L.ShareReplyHint()).Key("reply-"+n.ID).Label(L.ShareReplyHint()).Style(s.Grow(1), s.MinWidth(0))
						ui.Button(L.ShareReply()).Disabled(func() bool { return st.Busy || strings.TrimSpace(reply.Get()) == "" }).OnClick(func() {
							text := reply.Peek()
							a.shareCall(hash, pageAlerts, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
								return func(v *sharingState) {
									if v.Drafts[n.ID] == text {
										v.Drafts = maps.Clone(v.Drafts)
										delete(v.Drafts, n.ID)
									}
								}, c.ReplyNotification(ctx, n.ID, text)
							})
						})
					})
				}
			})
		}
	}
}

// setNotices retains read status and drafts only for notifications that still exist.
func (st *sharingState) setNotices(items []companion.NotificationEvent) {
	visible := make(map[string]string)
	read := make(map[string]bool)
	for _, item := range items {
		if text := st.Drafts[item.ID]; text != "" {
			visible[item.ID] = text
		}
		if st.Read[item.ID] {
			read[item.ID] = true
		}
	}
	st.Notices, st.Drafts, st.Read = items, visible, read
}

// browseFolder resolves a trail of opaque, phone-issued document handles.
func (a *App) browseFolder(hash string, trail []companion.InboxEntry) {
	a.shareCall(hash, pageFiles, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
		files, err := c.SharedFolder(ctx, trail[len(trail)-1].Handle)
		return func(v *sharingState) {
			v.Files = files
			v.Trail = trail
			v.Preview = nil
			if len(files) == 0 {
				v.Message = L.ShareEmpty()
			}
		}, err
	})
}

// previewFile bounds image dimensions before decoding an authenticated inbox image.
func (a *App) previewFile(hash string, file companion.InboxEntry) {
	a.shareCall(hash, pageFiles, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
		data, err := c.Download(ctx, file)
		if err != nil {
			return nil, err
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16_000_000 {
			return nil, errors.New("unsupported image dimensions")
		}
		bitmap, err := ui.DecodeBitmap(data)
		if err != nil {
			return nil, err
		}
		return func(st *sharingState) { st.Preview = bitmap; st.PreviewName = file.Name }, nil
	})
}

// rememberClip stores at most ten distinct user-requested texts, newest first.
func rememberClip(text string) func(*sharingState) {
	return func(v *sharingState) {
		if text == "" {
			v.Message = L.ShareEmpty()
			return
		}
		v.History = append([]string{text}, slices.DeleteFunc(slices.Clone(v.History), func(old string) bool { return old == text })...)
		v.History = v.History[:min(10, len(v.History))]
	}
}

// saveInbox lets the user select the destination independently of the remote file name.
func (a *App) saveInbox(hash string, file companion.InboxEntry) {
	name := file.Name
	if !fsutil.SafePathComponent(name) {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.mainWindow(), Title: L.ActionSave(), DefaultPath: name})
	if err != nil || path == "" {
		return
	}
	a.shareCall(hash, pageFiles, func(ctx context.Context, c *companion.Client) (func(*sharingState), error) {
		data, err := c.Download(ctx, file)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = fsutil.WriteFileAtomic(path, data, 0600)
		}
		return nil, err
	})
}

// unreadBadge counts this device's locally unread entries without changing phone state.
func (a *App) unreadBadge() string {
	p, ok := a.currentSelectedPhone()
	if !ok {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.sharing[p.hash]
	count := 0
	for _, n := range st.Notices {
		if !st.Read[n.ID] {
			count++
		}
	}
	if count == 0 {
		return ""
	}
	return badgeText(count)
}

// filesTransferBadge returns "completed/total" while the selected phone has a staged or active
// batch file transfer, or "" when idle.
func (a *App) filesTransferBadge() string {
	p, ok := a.currentSelectedPhone()
	if !ok {
		return ""
	}
	a.mu.Lock()
	st := a.sharing[p.hash]
	a.mu.Unlock()
	if len(st.Paths) == 0 {
		return ""
	}
	return fmt.Sprintf("%d/%d", st.Completed, len(st.Paths))
}
