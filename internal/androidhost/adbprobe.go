package androidhost

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// probeLocalADB asks 127.0.0.1:port, from the Companion's own app process, whether adbd listens
// there (adb.ProbeADB), so the cross-network beacon never advertises a wrong port.
func probeLocalADB(port int) (adb.Answer, error) {
	return adb.ProbeADB(context.Background(), net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// SaveWirelessADBPort checks port with probeLocalADB before the beacon advertises it: a
// Wireless debugging port is saved; plain adb tcpip is refused (`INV-07`); a port nothing answers
// on from the app is saved with a warning, since the system may only start adbd later.
// Side effects: runs off the UI thread; the outcome shows on the Security tab.
func (h *Host) SaveWirelessADBPort(port int) {
	h.observeWirelessPort(nil, port)
}

// observeWirelessPort reserves the probe before dispatch so a late result cannot undo a clear.
// A nil observer is an explicit user edit. Discovered ports require a TLS response.
func (h *Host) observeWirelessPort(ctx context.Context, port int) {
	if port < 0 || port > 65535 {
		return
	}
	h.mu.Lock()
	if ctx != nil && (h.srvCtx != ctx || h.cfg.ManualADBPort || h.manualProbe) {
		h.mu.Unlock()
		return
	}
	h.probeSeq++
	h.manualProbe = ctx == nil && port > 0
	seq := h.probeSeq
	if port == 0 {
		h.commitPortLocked(0, false)
		return
	}
	h.mu.Unlock()
	go func() {
		ans, err := probeLocalADB(port)
		msg := L.BeaconVerified()
		switch {
		case ans == adb.AnswerOpen:
			msg = L.BeaconPlain()
		case err != nil:
			msg = L.BeaconUnverified()
		}
		h.mu.Lock()
		if seq != h.probeSeq || ctx != nil && ctx != h.srvCtx {
			h.mu.Unlock()
			return
		}
		h.manualProbe = false
		h.beaconCheck = msg
		h.appendAuditLocked(L.PhoneSectionConnection, fmt.Sprintf("wireless debugging port %d checked: %s", port, [...]string{"no adb", "Wireless debugging (TLS)", "plain adb tcpip, refused"}[ans]))
		if ctx != nil && (ans != adb.AnswerTLS || err != nil) {
			h.commitPortLocked(0, false)
			return
		}
		if ans != adb.AnswerOpen {
			h.commitPortLocked(port, ctx == nil)
			return
		}
		h.mu.Unlock()
		h.notify()
	}()
}
