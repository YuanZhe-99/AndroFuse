package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"
)

// TrackDevices subscribes to the existing local ADB server without creating a process
// or probing any phone. Custom server addresses use the caller's CLI fallback.
func TrackDevices(ctx context.Context, notify func([]Device)) error {
	for _, key := range []string{"ADB_SERVER_SOCKET", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT"} {
		if os.Getenv(key) != "" {
			return errors.New("custom adb server")
		}
	}
	d := net.Dialer{Timeout: time.Second, KeepAlive: -1}
	conn, err := d.DialContext(ctx, "tcp4", "127.0.0.1:5037")
	if err != nil {
		return err
	}
	defer conn.Close()
	return trackDevices(ctx, conn, notify)
}

// trackDevices reads the bounded smart socket frames. Only a complete snapshot can
// invalidate the desktop inventory. Silence after the first snapshot is normal.
func trackDevices(ctx context.Context, conn net.Conn, notify func([]Device)) error {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	const request = "host:track-devices"
	if _, err := fmt.Fprintf(conn, "%04x%s", len(request), request); err != nil {
		return err
	}
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil || string(header[:]) != "OKAY" {
		return errors.New("adb tracking unavailable")
	}
	for ctx.Err() == nil {
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return err
		}
		n, err := strconv.ParseUint(string(header[:]), 16, 16)
		if err != nil {
			return errors.New("invalid adb tracking length")
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(conn, buf); err != nil {
			return err
		}
		_ = conn.SetDeadline(time.Time{})
		notify(ParseDevicesOutput(string(buf)))
	}
	return ctx.Err()
}
