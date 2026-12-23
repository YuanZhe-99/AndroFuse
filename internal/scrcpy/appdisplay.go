package scrcpy

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/lease"
)

// RemoteAppServer is the daemon's private, pinned copy of the isolated window extension.
const RemoteAppServer = "/data/local/tmp/androfuse-app-server.jar"

// AppServerDigest pins the SDK 36 / Build Tools 36.0.0 result checked by the device daemon.
const AppServerDigest = "9c49cbe2a293ed234af87673b20da219edda298f3e7e6215748c0a2123a9566b"

// ErrIsolation means the app was never authorized for this virtual display.
var ErrIsolation = errors.New("isolated app display unavailable")

// ErrGrantUnsupported distinguishes unavailable enrollment from a canceled system prompt.
var ErrGrantUnsupported = errors.New("system app streaming enrollment unavailable")

// ErrGrantLocked indicates that on-device approval must wait for an explicit unlock.
var ErrGrantLocked = errors.New("unlock required for approval")

// ErrGrantStale means the system removed the exact locally recorded association.
var ErrGrantStale = errors.New("Android streaming approval expired")

var packageName = regexp.MustCompile(`^[a-zA-Z0-9_]+(\.[a-zA-Z0-9_]+)+$`)
var receiptLine = regexp.MustCompile(`^AFAPP2\|([0-9a-f]{16})\|vdm\|([1-9][0-9]{0,8})\|([1-9][0-9]{0,8})\|isolated\|stream\|ok$`)
var interactiveLine = regexp.MustCompile(`^AFAPP2\|([0-9a-f]{16})\|basic\|([1-9][0-9]{0,8})\|(0|[1-9][0-9]{0,8})\|interactive\|stream\|ok$`)

// NewGeneration names exactly one child process and one receipt, including on reconnect.
func NewGeneration() string { var b [8]byte; rand.Read(b[:]); return fmt.Sprintf("%x", b) }

// FindAppServer verifies the app-only artifact before upload or repair.
func FindAppServer() (string, error) {
	exe, _ := os.Executable()
	dirs := []string{filepath.Join(filepath.Dir(exe), "bin"), filepath.Dir(exe)}
	root, _ := os.Getwd()
	for range 6 {
		dirs = append(dirs, filepath.Join(root, "build"))
		root = filepath.Dir(root)
	}
	for _, d := range dirs {
		p := filepath.Join(d, "androfuse-app-server.jar")
		if _, err := os.Stat(p); err == nil {
			return verifyServerFile(p, AppServerDigest)
		}
	}
	return "", errors.New("app server unavailable, run go run ./tools/builddex")
}

// ManageGrant checks or revokes the exact existing receipt. Only the phone's pairing callback can enroll.
func ManageGrant(ctx context.Context, client *adb.Client, serial string, revoke bool) error {
	jar, err := FindAppServer()
	if err != nil {
		return err
	}
	remote := "/data/local/tmp/androfuse-approval-" + NewGeneration() + ".jar"
	if err = client.PushFile(ctx, serial, jar, remote); err != nil {
		return err
	}
	defer removeAppJar(client, serial, remote)
	action, want := "check", "AFGRANT1|READY"
	if revoke {
		action, want = "revoke", "AFGRANT1|REVOKED"
	}
	result, err := client.Shell(ctx, serial, "chmod 600 "+remote+" && CLASSPATH="+remote+" app_process / com.genymobile.scrcpy.video.AppDisplay "+action)
	if err != nil {
		return ErrIsolation
	}
	return grantResult(result, want)
}

// grantResult accepts a single complete receipt and ignores unrelated runtime diagnostics.
func grantResult(result, want string) error {
	var receipt string
	for line := range strings.SplitSeq(result, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AFGRANT1|") {
			if receipt != "" {
				return ErrIsolation
			}
			receipt = line
		}
	}
	switch receipt {
	case want:
		return nil
	case "AFGRANT1|UNSUPPORTED":
		return ErrGrantUnsupported
	case "AFGRANT1|LOCKED":
		return ErrGrantLocked
	case "AFGRANT1|STALE":
		return ErrGrantStale
	default:
		return ErrIsolation
	}
}

// removeAppJar cleans up a uniquely named process copy, including after a failed handshake.
func removeAppJar(client *adb.Client, serial, remote string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = client.Shell(ctx, serial, "rm -f "+remote)
}

// verifiedDisplay accepts only the current generation's exact, positive, isolated VDM display and group.
func verifiedDisplay(line, generation string, expected int) (int, error) {
	return matchDisplay(receiptLine, line, generation, expected)
}

// matchDisplay ties a single typed receipt to this child and its expected display.
func matchDisplay(pattern *regexp.Regexp, line, generation string, expected int) (int, error) {
	m := pattern.FindStringSubmatch(line)
	if m == nil || m[1] != generation {
		return 0, ErrIsolation
	}
	id, _ := strconv.Atoi(m[2])
	if expected != 0 && expected != id {
		return 0, ErrIsolation
	}
	return id, nil
}

// BasicGeneration returns the identifier needed to guard an interactive-only display, empty for VDM.
func (s *Session) BasicGeneration() string { return s.basicGeneration }

// launchApp starts the requested package exactly once after video draining and display verification.
func (s *Session) launchApp() error {
	cfg := s.cfg
	if !packageName.MatchString(cfg.StartAppPackage) || len(cfg.StartAppPackage) > 128 || cfg.NewDisplay == "" || s.ctrlConn == nil || cfg.EnableUHID {
		return ErrIsolation
	}
	line := cfg.AppReceipt
	if cfg.receipt != nil {
		select {
		case line = <-cfg.receipt:
		case <-s.doneCh:
			return ErrIsolation
		case <-time.After(6 * time.Second):
			return ErrIsolation
		}
	} else if cfg.DisplayID <= 0 {
		return ErrIsolation
	}
	id, err := verifiedDisplay(line, cfg.Generation, cfg.DisplayID)
	if err != nil && cfg.AllowInteractive {
		if line == "AFAPP2|"+cfg.Generation+"|locked" {
			return ErrGrantLocked
		}
		id, err = matchDisplay(interactiveLine, line, cfg.Generation, cfg.DisplayID)
		if err == nil {
			s.basicGeneration = cfg.Generation
		}
	}
	if err != nil {
		return err
	}
	select {
	case <-s.doneCh:
		return ErrIsolation
	default:
	}
	if s.leases != nil {
		if err = s.leases.Acquire(lease.Lease{SessionID: cfg.SessionID, DeviceHash: adb.DeviceHash(cfg.Serial), Kind: lease.KindVirtualDisplay, DisplayID: id, ForwardPort: s.fwdPort, AppPackage: cfg.StartAppPackage}); err != nil {
			return err
		}
	}
	s.setVirtualDisplayID(id)
	return s.writeControl(EncodeStartApp(cfg.StartAppPackage))
}

// appInputAllowed excludes power, task switching and a second launch from an app channel.
func appInputAllowed(pkt []byte) bool {
	if len(pkt) == 0 {
		return false
	}
	switch pkt[0] {
	case MsgInjectKeycode:
		if len(pkt) != 14 {
			return false
		}
		switch binary.BigEndian.Uint32(pkt[2:6]) {
		case 3, 26, 187, 223, 224:
			return false
		}
		return true
	case MsgInjectTouch, MsgInjectText, MsgInjectScroll, MsgSetClipboard, MsgResetVideo, MsgResizeDisplay:
		return true
	}
	return false
}
