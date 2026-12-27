package adb

import (
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// TestTrackDevices exercises the local ADB handshake, fragmented frames and quiet cancellation.
func TestTrackDevices(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	frames := make(chan []Device, 2)
	done := make(chan error, 1)
	go func() { done <- trackDevices(ctx, client, func(d []Device) { frames <- d }) }()
	buf := make([]byte, len("0012host:track-devices"))
	if _, err := io.ReadFull(server, buf); err != nil || string(buf) != "0012host:track-devices" {
		t.Fatal("wrong tracking request", err)
	}
	for _, part := range []string{"OKAY00", "0f", "fixture\tdevice\n0000"} {
		if _, err := io.WriteString(server, part); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case devices := <-frames:
		if len(devices) != 1 || devices[0].State != "device" {
			t.Fatal("missing arrival")
		}
	case <-ctx.Done():
		t.Fatal("arrival timed out")
	}
	select {
	case devices := <-frames:
		if len(devices) != 0 {
			t.Fatal("missing removal")
		}
	case <-ctx.Done():
		t.Fatal("removal timed out")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("tracking reader leaked")
	}
}

// TestLiveTrackDevices reads just the initial snapshot of an existing local server.
// It never starts adb, opens a phone transport or prints serial numbers.
func TestLiveTrackDevices(t *testing.T) {
	if os.Getenv("ANDROFUSE_LIVE_DEVICE") != "1" {
		t.Skip("requires a running local adb server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	count := -1
	start := time.Now()
	_ = TrackDevices(ctx, func(devs []Device) {
		count = len(devs)
		cancel()
	})
	if count < 0 {
		t.Fatal("no snapshot received")
	}
	t.Logf("initial snapshot of %d transports and detach in %s", count, time.Since(start))
}
