package androidhost

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// PairedComputer is one computer paired with this phone: its own id (canonical 16-hex NodeID,
// or legacy 8-hex id upgraded in-place on next auth), its name, a local alias, the SHA-256 of
// its token (the token itself is kept only by that computer), synced endpoints, and timestamps.
type PairedComputer struct {
	ID                  string    `json:"id"`
	NodeID              string    `json:"node_id,omitempty"`
	Name                string    `json:"name"`
	Alias               string    `json:"alias,omitempty"`
	TokenHash           string    `json:"token_hash"`
	AdvertisedEndpoints []string  `json:"advertised_endpoints,omitempty"`
	PairedAt            time.Time `json:"paired_at"`
	LastSeen            time.Time `json:"last_seen,omitempty"`
}

// shownName is what the phone calls c: the name given here, else the computer's own.
func (c PairedComputer) shownName() string {
	if c.Alias != "" {
		return c.Alias
	}
	return c.Name
}

// tokenHash is how a computer's token is kept on the phone.
func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// issueToken gives the computer req names a token of its own once its pairing was allowed,
// replacing its earlier one (Handler.IssueToken).
// Side effects: saves companion.json; audit log.
func (h *Host) issueToken(req companion.PairRequest) (string, error) {
	tok, err := companion.GeneratePairingToken()
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(req.ComputerID)
	nid := ""
	if parsed, pErr := nodeid.Parse(req.NodeID); pErr == nil {
		nid = parsed.Hex()
	} else if parsed, pErr := nodeid.Parse(id); pErr == nil {
		nid = parsed.Hex()
	}
	if nid != "" {
		id = nid
	}
	if id == "" {
		id = "name:" + strings.TrimSpace(req.ClientName) // a computer from before computer ids
	}
	now := time.Now()
	h.mu.Lock()
	alias := ""
	var retired string
	h.cfg.Computers = slices.DeleteFunc(h.cfg.Computers, func(c PairedComputer) bool {
		match := c.ID == id || (nid != "" && (c.NodeID == nid || c.ID == nid))
		if match {
			if alias == "" {
				alias = c.Alias // pairing again keeps the name given here
			}
			retired = c.TokenHash
			return true
		}
		return false
	})
	h.cfg.Computers = append(h.cfg.Computers, PairedComputer{ID: id, NodeID: nid, Name: strings.TrimSpace(req.ClientName), Alias: alias, TokenHash: tokenHash(tok), PairedAt: now, LastSeen: now})
	if req.ScreenOff && req.UseSAS && h.cfg.Permissions.ScreenShare {
		h.cfg.RevokeWindows = false
		h.windowConsent = tokenHash(tok)
		h.windowConsentUntil = now.Add(2 * time.Minute)
	}
	srv := h.srv
	shared := retired != "" && retired == tokenHash(h.cfg.Token)
	if shared {
		h.cfg.Token = ""
	}
	h.appendAuditLocked(fmt.Sprintf("paired with %q", req.ClientName))
	h.saveConfigLocked()
	h.mu.Unlock()
	if shared {
		_, _ = h.RotateToken()
	}
	if srv != nil && retired != "" {
		srv.DisconnectComputer(retired)
	}
	if req.ScreenOff && req.UseSAS {
		go h.applyWindowConsent()
	}
	h.notify()
	return tok, nil
}

// takeWindowConsentLocked consumes one recent, still-paired phone approval after verified Binder attachment.
func (h *Host) takeWindowConsentLocked(now time.Time) bool {
	if h.windowConsent == "" {
		return false
	}
	if !h.cfg.Permissions.ScreenShare || !now.Before(h.windowConsentUntil) || !slices.ContainsFunc(h.cfg.Computers, func(c PairedComputer) bool { return c.TokenHash == h.windowConsent }) {
		h.windowConsent = ""
		return false
	}
	if !h.running || !h.daemonReady || !h.daemonFDVerified || h.daemonProto < companion.DaemonProtoWindows {
		return false
	}
	h.windowConsent = ""
	return true
}

// applyWindowConsent handles both orders of pairing and local daemon startup, without a remote grant RPC.
func (h *Host) applyWindowConsent() {
	h.windowMu.Lock()
	defer h.windowMu.Unlock()
	h.mu.Lock()
	approved := h.takeWindowConsentLocked(time.Now())
	h.mu.Unlock()
	if !approved {
		return
	}
	ok := androidbridge.ManageWindowAccess(true)
	h.mu.Lock()
	h.appendAuditLocked(fmt.Sprintf("screen-off setup completed=%v", ok))
	h.mu.Unlock()
	h.notify()
}

// revokeWindowConsent retires only this app's receipt when sharing ends or its last computer is forgotten.
func (h *Host) revokeWindowConsent() {
	h.windowMu.Lock()
	defer h.windowMu.Unlock()
	h.mu.Lock()
	revoke := h.cfg.RevokeWindows && h.daemonReady && h.daemonFDVerified && h.daemonProto >= companion.DaemonProtoWindows
	h.mu.Unlock()
	if revoke && androidbridge.ManageWindowAccess(false) {
		h.mu.Lock()
		h.cfg.RevokeWindows = false
		h.saveConfigLocked()
		h.mu.Unlock()
	}
}

// checkToken reports whether an auth request's token is a paired computer's, and records that it
// connected (Handler.CheckToken). The phone's one shared token from before per-computer pairings
// is still accepted, and that computer then joins the list under the token it holds.
// Side effects: saves companion.json when the list changed or at most once a minute.
func (h *Host) checkToken(req companion.AuthRequest) bool {
	hash := tokenHash(req.Token)
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.cfg.Computers {
		c := &h.cfg.Computers[i]
		if subtle.ConstantTimeCompare([]byte(c.TokenHash), []byte(hash)) != 1 {
			continue
		}
		save := now.Sub(c.LastSeen) > time.Minute
		if name := strings.TrimSpace(req.ClientName); name != "" && name != c.Name {
			c.Name, save = name, true
		}
		// Smoothly upgrade an already-paired PC's legacy 8-hex/name ID to its canonical 16-hex NodeID
		// in place upon verified token authentication, without requiring re-pairing.
		nid := ""
		if parsed, pErr := nodeid.Parse(req.NodeID); pErr == nil {
			nid = parsed.Hex()
		} else if parsed, pErr := nodeid.Parse(req.ComputerID); pErr == nil {
			nid = parsed.Hex()
		}
		if nid != "" && (c.NodeID != nid || c.ID != nid) {
			c.NodeID = nid
			c.ID = nid
			save = true
		}
		c.LastSeen = now
		if save {
			h.saveConfigLocked()
			go h.notify()
		}
		return true
	}
	if h.cfg.Token == "" || subtle.ConstantTimeCompare([]byte(req.Token), []byte(h.cfg.Token)) != 1 {
		return false
	}
	id := strings.TrimSpace(req.ComputerID)
	nid := ""
	if parsed, pErr := nodeid.Parse(req.NodeID); pErr == nil {
		nid = parsed.Hex()
	} else if parsed, pErr := nodeid.Parse(id); pErr == nil {
		nid = parsed.Hex()
	}
	if nid != "" {
		id = nid
	}
	if id == "" {
		id = "name:" + strings.TrimSpace(req.ClientName)
	}
	h.cfg.Computers = append(h.cfg.Computers, PairedComputer{ID: id, NodeID: nid, Name: strings.TrimSpace(req.ClientName), TokenHash: hash, PairedAt: now, LastSeen: now})
	h.saveConfigLocked()
	go h.notify()
	return true
}

// noteComputerEndpoints stores proxy-clean endpoints shared by an authenticated PC, filtering
// out invalid/Fake-IP/sentinel/bare-zone entries and this phone's own addresses.
func (h *Host) noteComputerEndpoints(computerID string, raw []string) {
	id := strings.TrimSpace(computerID)
	if id == "" || len(raw) == 0 {
		return
	}
	clean := mesh.FilterPeerEndpoints(raw, h.DetectedLocalAddresses())
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.cfg.Computers {
		c := &h.cfg.Computers[i]
		if c.ID != id && (c.NodeID == "" || !strings.EqualFold(c.NodeID, id)) {
			continue
		}
		if !mesh.EqualEndpointLists(c.AdvertisedEndpoints, clean) {
			c.AdvertisedEndpoints = clean
			h.saveConfigLocked()
		}
		return
	}
}

// Computers returns the paired computers, most recently connected first.
func (h *Host) Computers() []PairedComputer {
	h.mu.Lock()
	out := slices.Clone(h.cfg.Computers)
	h.mu.Unlock()
	slices.SortFunc(out, func(a, b PairedComputer) int { return b.LastSeen.Compare(a.LastSeen) })
	return out
}

// RenameComputer names the paired computer id on this phone; "" goes back to its own name.
// Side effects: saves companion.json.
func (h *Host) RenameComputer(id, alias string) {
	h.mu.Lock()
	for i := range h.cfg.Computers {
		if h.cfg.Computers[i].ID == id {
			h.cfg.Computers[i].Alias = strings.TrimSpace(alias)
		}
	}
	h.saveConfigLocked()
	h.mu.Unlock()
	h.notify()
}

// ForgetComputer unpairs the computer id: its token stops working at once, and when it held the
// old shared token, that token is replaced too, so no computer can use it any more.
// Side effects: saves companion.json; may rotate the shared token; audit log.
func (h *Host) ForgetComputer(id string) {
	h.mu.Lock()
	var gone PairedComputer
	h.cfg.Computers = slices.DeleteFunc(h.cfg.Computers, func(c PairedComputer) bool {
		if c.ID == id {
			gone = c
			return true
		}
		return false
	})
	shared := h.cfg.Token != "" && gone.TokenHash == tokenHash(h.cfg.Token)
	if gone.TokenHash == h.windowConsent {
		h.windowConsent = ""
	}
	last := gone.TokenHash != "" && len(h.cfg.Computers) == 0
	if last {
		h.cfg.RevokeWindows = true
	}
	if shared {
		h.cfg.Token = ""
	}
	srv := h.srv
	h.appendAuditLocked(fmt.Sprintf("forgot computer %q", gone.shownName()))
	h.saveConfigLocked()
	h.mu.Unlock()
	if shared {
		_, _ = h.RotateToken()
	}
	if srv != nil {
		srv.DisconnectComputer(gone.TokenHash)
	}
	if last {
		go h.revokeWindowConsent()
	}
	h.notify()
}
