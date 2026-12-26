package mesh

import (
	"errors"
	"testing"
)

// TestAddForwardInvalidTarget keeps unsupported targets away from the native library.
func TestAddForwardInvalidTarget(t *testing.T) {
	call := func(string, any, any) error {
		t.Fatal("unexpected native request")
		return nil
	}
	for _, req := range []forwardParams{
		{"", "192.0.2.1", 12345}, {"fixture", "::1", 12345},
		{"fixture", "localhost", 12345}, {"fixture", "127.0.0.1", 12345},
		{"fixture", "192.0.2.1", 0}, {"fixture", "192.0.2.1", 65536},
	} {
		if _, err := addForward(call, req.Instance, req.RemoteHost, req.RemotePort); err == nil {
			t.Fatal("accepted invalid forward")
		}
	}
}

// TestAddForwardRequiresConfirmation fails closed on legacy and malformed responses.
func TestAddForwardRequiresConfirmation(t *testing.T) {
	for _, mode := range []string{"legacy", "empty", "mismatch", "success"} {
		calls := 0
		call := func(method string, params, out any) error {
			calls++
			if method != "mesh.add_forward" || params != (forwardParams{Instance: "fixture", RemoteHost: "192.0.2.1", RemotePort: 12345}) {
				t.Fatal("unexpected native request")
			}
			switch mode {
			case "legacy":
				return errors.New("unknown method")
			case "success", "mismatch":
				pf := out.(*PortForward)
				*pf = PortForward{LocalPort: 23456, RemoteHost: "192.0.2.1", RemotePort: 12345}
				if mode == "mismatch" {
					pf.RemotePort++
				}
			}
			return nil
		}
		port, err := addForward(call, "fixture", "192.0.2.1", 12345)
		if calls != 1 || (err == nil) != (mode == "success") || (err == nil && port != 23456) || (err != nil && port != 0) {
			t.Fatalf("unexpected patch result for %s", mode)
		}
	}
}
