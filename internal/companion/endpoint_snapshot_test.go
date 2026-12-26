package companion

import (
	"encoding/json"
	"testing"
)

// TestEndpointSnapshotWire distinguishes missing legacy data from an authenticated withdrawal.
func TestEndpointSnapshotWire(t *testing.T) {
	for _, eps := range [][]string{nil, {}, {"10.3.4.5:46780"}} {
		SetLocalEndpointsProvider(func() []string { return eps })
		defer SetLocalEndpointsProvider(nil)
		for _, msg := range []any{AuthRequest{AdvertisedEndpoints: localEndpoints()}, AuthResponse{AdvertisedEndpoints: eps}, DeviceStatus{AdvertisedEndpoints: eps}, PairResponse{AdvertisedEndpoints: eps}} {
			b, err := json.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			var raw map[string]json.RawMessage
			if err = json.Unmarshal(b, &raw); err != nil {
				t.Fatal(err)
			}
			field, present := raw["advertised_endpoints"]
			if present != (eps != nil) || eps != nil && len(eps) == 0 && string(field) != "[]" {
				t.Fatalf("%T lost presence", msg)
			}
		}
	}
}
