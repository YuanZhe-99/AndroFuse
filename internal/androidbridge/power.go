package androidbridge

import (
	"net"
	"sync"
	"time"
)

// DaemonStatus summarizes the attached persistent UID 2000 daemon (`PLAN` §9.2).
type DaemonStatus struct {
	Ready             bool `json:"ready"`
	PID               int  `json:"pid"`
	HasTrustedDisplay bool `json:"has_trusted_display"`
	FDVerified        bool `json:"fd_verified"`
	// Proto is the daemon's feature level (Daemon.java PROTO): 2 adds session audio, camera
	// sources, DeX grace and attach, Wireless debugging off, copy restore and Companion updates.
	Proto int `json:"proto"`
}

// DaemonSessionConfig configures a UID 2000 daemon scrcpy-server stream (`PLAN` §9.2 Phase 2).
type DaemonSessionConfig struct {
	Generation            string `json:"generation,omitempty"`
	AppDisplayPolicy      string `json:"appDisplayPolicy,omitempty"`
	MaxSize               int    `json:"maxSize"`
	BitRate               int    `json:"bitRate"`
	MaxFPS                int    `json:"maxFps"`
	Codec                 string `json:"codec"`
	NewDisplay            string `json:"newDisplay"`
	HideSystemDecorations bool   `json:"hideDecorations"`
	FlexDisplay           bool   `json:"flexDisplay"`
	DisplayID             int    `json:"displayId"`
	StartApp              string `json:"startApp"`
	Control               bool   `json:"control"`
	Audio                 bool   `json:"audio"`
	VideoSource           string `json:"videoSource"`
	CameraFacing          string `json:"cameraFacing"`
	CameraSize            string `json:"cameraSize"`
	CameraFPS             int    `json:"cameraFps"`
	AudioSource           string `json:"audioSource"`
}

// daemonSessionHandles is the plugin's answer to daemonOpenSession: the session id and the
// detached local socketpair descriptors (-1 when absent), which the caller owns.
type daemonSessionHandles struct {
	AppReceipt string `json:"app_receipt"`
	OK         bool   `json:"ok"`
	SessionID  string `json:"session_id"`
	VideoFD    int    `json:"video_fd"`
	CtrlFD     int    `json:"ctrl_fd"`
	AudioFD    int    `json:"audio_fd"`
	DisplayID  int    `json:"display_id"`
	DexResumed bool   `json:"dex_resumed"`
	DexToken   string `json:"dex_token"`
	Error      string `json:"error"`
}

// DaemonSession is an open UID 2000 daemon scrcpy-server session: its streams (Ctrl and Audio nil
// when not asked for), the display it shows and, for Native DeX, whether it resumed a desktop
// kept after an earlier stream ended and the token that ends it (DropDaemonDeX).
type DaemonSession struct {
	AppReceipt         string
	SessionID          string
	Video, Ctrl, Audio net.Conn
	DisplayID          int
	DexResumed         bool
	DexToken           string
}

// Power policy (PLAN §9.1-3).
// activeIdle releases the wake/Wi-Fi lock this long after the last transfer activity
// (a variable so tests can shorten it).
var activeIdle = 30 * time.Second

const (
	// activeHardTimeout is the native lock timeout; it is renewed while activity continues, so a
	// lost release can hold the CPU for at most this long.
	activeHardTimeout = 2 * time.Minute
	// activeRenewAfter is how old an acquire may get before activity renews it.
	activeRenewAfter = time.Minute
	activeRetry      = 5 * time.Second
)

// activeReceipt records both lock observations after one platform operation.
type activeReceipt struct {
	Generation int64 `json:"generation"`
	Wake       bool  `json:"wakeHeld"`
	WiFi       bool  `json:"wifiHeld"`
}

// activeLease serializes native operations in one worker while callers update demand.
type activeLease struct {
	mu                  sync.Mutex
	apply               func(int64, bool) (activeReceipt, error)
	wake                chan struct{}
	generation          int64
	deadline, confirmed time.Time
}

var lease = activeLease{apply: applyActive}

// TouchActive extends shared transfer demand without waiting for the Android UI thread.
func TouchActive() { lease.touch() }

// ReleaseActive invalidates pending renewals and requests immediate platform cleanup.
func ReleaseActive() { lease.release() }

// ActiveHeld reports a current confirmation of both locks (a logical lease off Android).
func ActiveHeld() bool { return lease.held() }

// held excludes expired demand even when the worker is still waiting for a reply.
func (l *activeLease) held() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	return now.Before(l.deadline) && !l.confirmed.IsZero() && now.Before(l.confirmed.Add(activeHardTimeout))
}

// touch starts a new generation only when demand was interrupted.
func (l *activeLease) touch() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	newDemand := !now.Before(l.deadline)
	if newDemand {
		l.generation++
		l.confirmed = time.Time{}
	}
	l.deadline = now.Add(activeIdle)
	if l.wake == nil {
		l.wake = make(chan struct{}, 1)
		go l.run()
	} else if newDemand {
		l.signal()
	}
}

// release clears demand atomically with invalidating any outstanding receipt.
func (l *activeLease) release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.deadline.IsZero() {
		l.generation++
		l.deadline, l.confirmed = time.Time{}, time.Time{}
		l.signal()
	}
}

// signal coalesces changes while the worker is busy. The caller holds mu.
func (l *activeLease) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// run rechecks the latest deadline after every wake. Only this worker submits
// operations, and Android rejects older generations even after a call timed out.
func (l *activeLease) run() {
	timer := time.NewTimer(0)
	defer timer.Stop()
	var retry time.Time
	var retryGen int64
	var releaseAttempts int
	l.mu.Lock()
	defer l.mu.Unlock()
	for {
		now := time.Now()
		on := now.Before(l.deadline)
		if !on && !l.deadline.IsZero() {
			l.generation++
			l.deadline, l.confirmed = time.Time{}, time.Time{}
		} else if on {
			releaseAttempts = 0
		}
		var next time.Time
		if on && !l.confirmed.IsZero() {
			next = l.confirmed.Add(activeRenewAfter)
		} else if retryGen == l.generation {
			next = retry
		}
		if on && l.deadline.Before(next) {
			next = l.deadline
		}
		if now.Before(next) {
			timer.Reset(next.Sub(now))
			wake := l.wake
			l.mu.Unlock()
			select {
			case <-timer.C:
			case <-wake:
			}
			l.mu.Lock()
			continue
		}
		l.generation++
		gen := l.generation
		l.mu.Unlock()
		r, err := l.apply(gen, on)
		l.mu.Lock()
		if gen != l.generation || on != time.Now().Before(l.deadline) {
			continue
		}
		ok := err == nil && r.Generation == gen && r.Wake == on && r.WiFi == on
		if !on {
			releaseAttempts++
			if ok || releaseAttempts >= 3 {
				l.wake = nil
				return
			}
		} else if ok {
			l.confirmed = now
			continue
		} else {
			l.confirmed = time.Time{}
		}
		retryGen, retry = gen, time.Now().Add(activeRetry)
	}
}
