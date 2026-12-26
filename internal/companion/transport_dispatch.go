package companion

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

func (s *Server) dispatch(env Envelope) Envelope {
	perms := s.permissions()
	switch env.Type {
	case "file.list", "file.read", "folder.list", "folder.read", "clipboard.get", "notification.list":
		return s.readShared(env, perms)
	case "status.get":
		var st DeviceStatus
		if (perms.Telemetry || perms.ScreenShare) && s.handler.GetStatus != nil {
			st = s.handler.GetStatus()
		}
		if !perms.Telemetry {
			// Preserve only screen capabilities. A battery permission must not decide whether a window opens.
			st = DeviceStatus{BatteryPct: -1, ScreenShareAllowed: perms.ScreenShare && st.ScreenShareAllowed,
				DaemonReady: st.DaemonReady, DaemonProto: st.DaemonProto, DaemonTrustedDisplay: st.DaemonTrustedDisplay, DaemonFDVerified: st.DaemonFDVerified}
		}
		st.Permissions = &perms
		if !perms.ADBBeacon {
			st.WirelessADBPort = 0
			st.WirelessADBPairPort = 0
			st.WifiIPv4 = ""
		}
		if st.AdvertisedEndpoints == nil {
			st.AdvertisedEndpoints = s.advertisedEndpoints()
		}
		st.EndpointVersion = EndpointSnapshotVersion
		return mustEnvelope(env.ID, "status.res", st)

	case "screen.capture":
		failure := Envelope{ID: env.ID, Type: "screen.capture.res", Error: "screen capture unavailable"}
		if !perms.ScreenShare || s.handler.CaptureScreen == nil {
			return failure
		}
		png, err := s.handler.CaptureScreen()
		if err != nil || !validScreenPNG(png) || !s.permissions().ScreenShare {
			return failure
		}
		return mustEnvelope(env.ID, "screen.capture.res", png)
	case "screen.sleep":
		if !perms.ScreenShare || s.handler.SleepScreen == nil || !s.handler.SleepScreen() {
			return Envelope{ID: env.ID, Type: "screen.sleep.res", Error: "screen control unavailable"}
		}
		return mustEnvelope(env.ID, "screen.sleep.res", true)
	case "apps.list":
		if !perms.ScreenShare {
			return Envelope{ID: env.ID, Type: "apps.list.res", Error: "screen sharing permission disabled"}
		}
		if s.handler.OnListApps == nil {
			return Envelope{ID: env.ID, Type: "apps.list.res", Error: "app list unavailable"}
		}
		var req AppListRequest
		if len(env.Payload) > 0 {
			_ = json.Unmarshal(env.Payload, &req)
		}
		apps, err := s.handler.OnListApps(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "apps.list.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "apps.list.res", AppListResponse{Apps: apps})

	case "clipboard.set":
		if !perms.Clipboard {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: "clipboard permission disabled"}
		}
		var msg ClipboardMessage
		if err := json.Unmarshal(env.Payload, &msg); err != nil {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: err.Error()}
		}
		if s.handler.OnClipboard == nil || len(msg.Text) > 64<<10 || msg.Text == "" {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: "clipboard unavailable"}
		}
		if err := s.handler.OnClipboard(msg); err != nil {
			return Envelope{ID: env.ID, Type: "clipboard.res", Error: "phone clipboard unavailable"}
		}
		return mustEnvelope(env.ID, "clipboard.res", map[string]any{"ok": true})

	case "notification.reply":
		if !perms.Notifications {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: "notification permission disabled"}
		}
		var rep NotificationReply
		if err := json.Unmarshal(env.Payload, &rep); err != nil {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: err.Error()}
		}
		if s.handler.OnNotificationReply == nil || len(rep.ID) > 1024 || rep.ID == "" || rep.ReplyText == "" || len(rep.ReplyText) > 4096 {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: "reply unavailable"}
		}
		if err := s.handler.OnNotificationReply(rep); err != nil {
			return Envelope{ID: env.ID, Type: "notification.reply.res", Error: "phone reply unavailable"}
		}
		return mustEnvelope(env.ID, "notification.reply.res", map[string]any{"ok": true})

	case "app.continuity":
		if !perms.AppContinuity {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: "app continuity permission disabled"}
		}
		var req AppContinuityRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: err.Error()}
		}
		if s.handler.OnAppContinuity == nil {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: "app continuity unavailable"}
		}
		res, err := s.handler.OnAppContinuity(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "app.continuity.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "app.continuity.res", res)

	case "file.push":
		if !perms.FileTransfer {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file transfer permission disabled"}
		}
		var req FilePushRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: err.Error()}
		}
		cleanName, err := SanitizeFileName(req.Name)
		if err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: err.Error()}
		}
		if req.Size < 0 || req.Size > MaxFilePushBytes {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file size out of bounds"}
		}
		raw, err := base64.StdEncoding.DecodeString(req.DataBase64)
		if err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: fmt.Sprintf("decode file payload: %v", err)}
		}
		if len(raw) > MaxFilePushBytes || int64(len(raw)) != req.Size {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "decoded file exceeds size cap"}
		}
		sum := sha256.Sum256(raw)
		sumHex := hex.EncodeToString(sum[:])
		if req.SHA256 != "" && !strings.EqualFold(req.SHA256, sumHex) {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file SHA-256 mismatch"}
		}
		if s.handler.OnFilePush == nil || !s.permissions().FileTransfer {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file transfer unavailable"}
		}
		res, err := s.handler.OnFilePush(cleanName, raw, sumHex)
		if err != nil {
			return Envelope{ID: env.ID, Type: "file.push.res", Error: "file save failed"}
		}
		return mustEnvelope(env.ID, "file.push.res", res)

	case "mesh.join":
		var req MeshJoinRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "mesh.join.res", Error: err.Error()}
		}
		if s.handler.OnMeshJoin == nil {
			return Envelope{ID: env.ID, Type: "mesh.join.res", Error: "this companion cannot join a mesh"}
		}
		res, err := s.handler.OnMeshJoin(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "mesh.join.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "mesh.join.res", res)

	case "display.guard":
		if !perms.DisplayGuard {
			return Envelope{ID: env.ID, Type: "display.guard.res", Error: "display guard permission disabled"}
		}
		var req DisplayGuardRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "display.guard.res", Error: err.Error()}
		}
		if s.handler.OnDisplayGuard == nil {
			return mustEnvelope(env.ID, "display.guard.res", DisplayGuardResponse{CleanedCount: 0, Message: "no orphan displays found"})
		}
		res, err := s.handler.OnDisplayGuard(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "display.guard.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "display.guard.res", res)

	case "av.push":
		if !perms.MediaBridge {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: "media bridge permission disabled"}
		}
		var req MediaFrameRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: err.Error()}
		}
		if req.Kind != "mic_pcm" && req.Kind != "camera_jpeg" {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: "unsupported media frame kind"}
		}
		raw, err := base64.StdEncoding.DecodeString(req.DataBase64)
		if err != nil || len(raw) == 0 || len(raw) > MaxMediaFrameBytes {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: "invalid or oversized media frame payload"}
		}
		if s.handler.OnMediaFrame == nil {
			return mustEnvelope(env.ID, "av.push.res", MediaFrameResponse{
				OK:            true,
				ReceivedBytes: len(raw),
				Message:       "accepted",
			})
		}
		res, err := s.handler.OnMediaFrame(req)
		if err != nil {
			return Envelope{ID: env.ID, Type: "av.push.res", Error: err.Error()}
		}
		return mustEnvelope(env.ID, "av.push.res", res)

	case "daemon.dex.drop":
		var req struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(env.Payload, &req)
		if perms.ScreenShare && s.handler.OnDaemonDropDeX != nil && req.Token != "" {
			s.handler.OnDaemonDropDeX(req.Token)
		}
		return mustEnvelope(env.ID, "daemon.dex.drop.res", map[string]any{"ok": true})

	case "daemon.dex.resize":
		var req DaemonResizeDeXRequest
		_ = json.Unmarshal(env.Payload, &req)
		ok := false
		if perms.ScreenShare && s.handler.OnDaemonResizeDeX != nil && req.Token != "" &&
			req.Width >= 320 && req.Width <= 7680 && req.Height >= 320 && req.Height <= 4320 && req.DPI >= 72 && req.DPI <= 640 {
			ok = s.handler.OnDaemonResizeDeX(req.Token, req.Width, req.Height, req.DPI)
		}
		return mustEnvelope(env.ID, "daemon.dex.resize.res", map[string]bool{"ok": ok})

	case "adb.wireless_off":
		// Recheck screen access on the phone in case it changed since the desktop's probe.
		if !perms.ScreenShare || s.handler.OnWirelessDebugOff == nil {
			return Envelope{ID: env.ID, Type: "adb.wireless_off.res", Error: "uid=2000 daemon is unavailable"}
		}
		return mustEnvelope(env.ID, "adb.wireless_off.res", map[string]bool{"off": s.handler.OnWirelessDebugOff()})

	default:
		return Envelope{ID: env.ID, Type: "error", Error: fmt.Sprintf("unknown request %q", env.Type)}
	}
}

func mustEnvelope(id, typ string, payload any) Envelope {
	b, _ := json.Marshal(payload)
	return Envelope{ID: id, Type: typ, Payload: b}
}

func writeEnvelope(enc *json.Encoder, id, typ string, payload any, errMsg string) error {
	b, _ := json.Marshal(payload)
	return enc.Encode(Envelope{ID: id, Type: typ, Payload: b, Error: errMsg})
}
