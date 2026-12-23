package companion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// InboxEntry names a private inbox file or a child of the phone's explicitly granted tree.
type InboxEntry struct {
	Handle   string `json:"handle,omitempty"`
	Folder   bool   `json:"folder,omitempty"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}

// inboxContent carries a bounded download and its digest in the authenticated response.
type inboxContent struct {
	Data   []byte `json:"data"`
	Digest string `json:"sha256"`
}

// readShared checks live permissions independently of telemetry and hides local paths on failure.
func (s *Server) readShared(env Envelope, p Permissions) Envelope {
	fail := Envelope{ID: env.ID, Type: env.Type + ".res", Error: "permission disabled or resource unavailable"}
	h := s.handler
	switch env.Type {
	case "folder.list", "folder.read":
		var req InboxEntry
		if !p.FileTransfer || json.Unmarshal(env.Payload, &req) != nil || len(req.Handle) > 64 {
			return fail
		}
		if env.Type == "folder.list" && h.ListFolder != nil {
			items, err := h.ListFolder(req.Handle)
			if err == nil && len(items) <= 512 && s.permissions().FileTransfer {
				return mustEnvelope(env.ID, fail.Type, items)
			}
		}
		if env.Type == "folder.read" && req.Handle != "" && h.ReadDocument != nil {
			data, err := h.ReadDocument(req.Handle)
			if err == nil && len(data) <= MaxFilePushBytes && s.permissions().FileTransfer {
				sum := sha256.Sum256(data)
				return mustEnvelope(env.ID, fail.Type, inboxContent{data, hex.EncodeToString(sum[:])})
			}
		}
	case "file.list":
		if p.FileTransfer && h.ListFiles != nil {
			items, err := h.ListFiles()
			if err == nil && len(items) <= 512 && s.permissions().FileTransfer {
				return mustEnvelope(env.ID, fail.Type, items)
			}
		}
	case "file.read":
		var req InboxEntry
		if !p.FileTransfer || h.ReadFile == nil || json.Unmarshal(env.Payload, &req) != nil {
			return fail
		}
		name, err := SanitizeFileName(req.Name)
		if err != nil || name != req.Name {
			return fail
		}
		data, err := h.ReadFile(name)
		if err == nil && len(data) <= MaxFilePushBytes && s.permissions().FileTransfer {
			sum := sha256.Sum256(data)
			return mustEnvelope(env.ID, fail.Type, inboxContent{data, hex.EncodeToString(sum[:])})
		}
	case "notification.list":
		if p.Notifications && h.ListNotifications != nil {
			items, err := h.ListNotifications()
			if err == nil && len(items) <= 100 && s.permissions().Notifications {
				return mustEnvelope(env.ID, fail.Type, items)
			}
		}
	case "clipboard.get":
		if p.Clipboard && h.ReadClipboard != nil {
			text, err := h.ReadClipboard()
			if err == nil && len(text) <= 64<<10 && s.permissions().Clipboard {
				return mustEnvelope(env.ID, fail.Type, ClipboardMessage{Text: text, Source: "phone"})
			}
		}
	}
	return fail
}

// Inbox retrieves the files the phone explicitly makes available.
func (c *Client) Inbox(ctx context.Context) (out []InboxEntry, err error) {
	err = c.call(ctx, "file.list", nil, &out)
	return
}

// ReadInbox verifies the selected file before the desktop saves it.
func (c *Client) ReadInbox(ctx context.Context, name string) ([]byte, error) {
	return c.Download(ctx, InboxEntry{Name: name})
}

// SharedFolder lists the selected tree root or an opaque child folder, with no arbitrary path input.
func (c *Client) SharedFolder(ctx context.Context, handle string) (out []InboxEntry, err error) {
	err = c.call(ctx, "folder.list", InboxEntry{Handle: handle}, &out)
	return
}

// Download verifies an inbox file or a document handed out by the Android picker.
func (c *Client) Download(ctx context.Context, item InboxEntry) ([]byte, error) {
	name := item.Name
	clean, err := SanitizeFileName(name)
	if err != nil {
		return nil, err
	}
	var res inboxContent
	method := "file.read"
	if item.Handle != "" {
		method = "folder.read"
	}
	if err = c.call(ctx, method, InboxEntry{Name: clean, Handle: item.Handle}, &res); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(res.Data)
	if len(res.Data) > MaxFilePushBytes || res.Digest != hex.EncodeToString(sum[:]) {
		return nil, errors.New("file integrity check failed")
	}
	return res.Data, nil
}

// Notifications reads the current authorized notification snapshot.
func (c *Client) Notifications(ctx context.Context) (out []NotificationEvent, err error) {
	err = c.call(ctx, "notification.list", nil, &out)
	return
}

// PhoneClipboard reads text on explicit request subject to Android foreground restrictions.
func (c *Client) PhoneClipboard(ctx context.Context) (string, error) {
	var out ClipboardMessage
	err := c.call(ctx, "clipboard.get", nil, &out)
	return out.Text, err
}
