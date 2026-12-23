package companion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const sliceBytes = 256 << 10

// fileSlice identifies a partial upload independently of the TCP connection carrying it.
type fileSlice struct {
	Name   string `json:"name"`
	Digest string `json:"sha256"`
	Size   int    `json:"size"`
	Offset int    `json:"offset"`
	Data   []byte `json:"data,omitempty"`
	Cancel bool   `json:"cancel,omitempty"`
}

// sliceAck reports an accepted prefix. A complete file also returns the digest persisted by the phone.
type sliceAck struct {
	Offset int    `json:"offset"`
	Digest string `json:"sha256,omitempty"`
}

// upload owns a single paired computer's temporary in-memory prefix under Server.mu.
type upload struct {
	name, digest string
	size         int
	data         []byte
	expires      *time.Timer
}

// discardLocked removes partial bytes and their expiry timer while holding Server.mu.
func (s *Server) discardLocked(owner string) {
	if u := s.uploads[owner]; u != nil {
		u.expires.Stop()
		delete(s.uploads, owner)
	}
}

// DiscardUploads clears every unfinished upload on permission revocation or server shutdown.
func (s *Server) DiscardUploads() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for owner := range s.uploads {
		s.discardLocked(owner)
	}
}

// acceptSlice appends only at the expected offset and commits only after end-to-end verification.
func (s *Server) acceptSlice(owner string, env Envelope) Envelope {
	fail := Envelope{ID: env.ID, Type: "file.slice.res", Error: "transfer unavailable"}
	if owner == "" || s.handler.OnFilePush == nil || !s.permissions().FileTransfer || len(env.Payload) > 2*sliceBytes {
		return fail
	}
	var req fileSlice
	if json.Unmarshal(env.Payload, &req) != nil || req.Size <= 0 || req.Size > MaxFilePushBytes || req.Offset < 0 || req.Offset > req.Size || len(req.Data) > sliceBytes || len(req.Data) > req.Size-req.Offset || len(req.Digest) != 64 {
		return fail
	}
	name, err := SanitizeFileName(req.Name)
	if err != nil || name != req.Name || len(name) > 255 {
		return fail
	}
	if _, err = hex.DecodeString(req.Digest); err != nil {
		return fail
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return fail
	}
	if s.uploads == nil {
		s.uploads = map[string]*upload{}
	}
	u := s.uploads[owner]
	same := u != nil && u.name == name && u.digest == req.Digest && u.size == req.Size
	if req.Cancel {
		if same {
			s.discardLocked(owner)
		}
		s.mu.Unlock()
		return mustEnvelope(env.ID, fail.Type, sliceAck{})
	}
	if !same {
		if req.Offset != 0 || len(req.Data) != 0 || u == nil && len(s.uploads) >= 2 {
			s.mu.Unlock()
			return fail
		}
		s.discardLocked(owner)
		u = &upload{name: name, digest: req.Digest, size: req.Size}
		s.uploads[owner] = u
		u.expires = time.AfterFunc(5*time.Minute, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.uploads[owner] == u {
				delete(s.uploads, owner)
			}
		})
		// DiscardUploads may have raced with parsing the first request. Check the
		// handler outside the server lock, then confirm this prefix is still ours.
		s.mu.Unlock()
		allowed := s.permissions().FileTransfer
		s.mu.Lock()
		if s.uploads[owner] != u || !allowed {
			if s.uploads[owner] == u {
				s.discardLocked(owner)
			}
			s.mu.Unlock()
			return fail
		}
	}
	if len(req.Data) > 0 {
		if req.Offset != len(u.data) {
			s.mu.Unlock()
			return fail
		}
		u.data = append(u.data, req.Data...)
		u.expires.Reset(5 * time.Minute)
	}
	ack := sliceAck{Offset: len(u.data)}
	if ack.Offset != req.Size {
		s.mu.Unlock()
		return mustEnvelope(env.ID, fail.Type, ack)
	}
	s.discardLocked(owner)
	s.mu.Unlock()
	sum := sha256.Sum256(u.data)
	if hex.EncodeToString(sum[:]) != req.Digest || !s.permissions().FileTransfer {
		return fail
	}
	saved, err := s.handler.OnFilePush(name, u.data, req.Digest)
	if err != nil || saved.BytesWritten != int64(req.Size) || saved.SHA256 != req.Digest {
		return fail
	}
	ack.Digest = saved.SHA256
	return mustEnvelope(env.ID, fail.Type, ack)
}

// Upload sends a bounded file from the phone's last acknowledged offset. The callback may pause or cancel before the next chunk.
func (c *Client) Upload(ctx context.Context, name string, data []byte, progress func(int) (pause, cancel bool)) (bool, error) {
	clean, err := SanitizeFileName(name)
	if err != nil {
		return false, err
	}
	if !c.peer.FileChunks || len(data) == 0 {
		if progress != nil {
			if pause, cancel := progress(0); pause || cancel {
				return false, nil
			}
		}
		_, err = c.PushFile(ctx, clean, data)
		return err == nil, err
	}
	if len(data) > MaxFilePushBytes {
		return false, errors.New("file too large")
	}
	sum := sha256.Sum256(data)
	req := fileSlice{Name: clean, Digest: hex.EncodeToString(sum[:]), Size: len(data)}
	for {
		var ack sliceAck
		if err = c.call(ctx, "file.slice", req, &ack); err != nil {
			return false, err
		}
		if ack.Offset < 0 || ack.Offset > len(data) || len(req.Data) > 0 && ack.Offset != req.Offset+len(req.Data) {
			return false, errors.New("unexpected transfer offset")
		}
		if ack.Offset == len(data) {
			if ack.Digest != req.Digest {
				return false, errors.New("transfer digest mismatch")
			}
			return true, nil
		}
		if progress != nil {
			pause, cancel := progress(ack.Offset)
			if cancel {
				req.Cancel = true
				req.Data = nil
				return false, c.call(ctx, "file.slice", req, nil)
			}
			if pause {
				return false, nil
			}
		}
		req.Offset = ack.Offset
		req.Data = data[req.Offset:min(req.Offset+sliceBytes, len(data))]
	}
}
