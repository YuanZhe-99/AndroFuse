package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestSharedAndUnknown replays a nonzero display in group zero and a failed group lookup.
func TestSharedAndUnknown(t *testing.T) {
	s := parse(map[string]string{
		"display": `mBaseDisplayInfo=DisplayInfo{"fixture", displayId 1, displayGroupId 0, state OFF, committedState OFF, type INTERNAL}
    mBaseDisplayInfo=DisplayInfo{"fixture", displayId 20, displayGroupId 0, FLAG_OWN_DISPLAY_GROUP, state ON, committedState UNKNOWN, type VIRTUAL}
    mBaseDisplayInfo=DisplayInfo{"fixture", displayId 22, FLAG_OWN_DISPLAY_GROUP, state OFF, type VIRTUAL}
    mFlags=64971
    mDisplayState=ON
 separate_timeouts: true (def:true)`,
		"power": `mWakefulness=Awake
    SCREEN_BRIGHT_WAKE_LOCK 'fixture' ACQUIRE_CAUSES_WAKEUP ACQ=-1s (uid=2000 pid=31 powerGroupId=0 displayId=20)
groupId: 0
mWakefulness=1`,
	})
	if len(s.Displays) != 3 || s.Displays[0].Type != "INTERNAL" || s.Displays[1].Group != "0" || s.Displays[2].Group != "" || s.Displays[2].Committed != "" || s.Groups["0"] != "Awake" || !slices.Equal(s.AdapterFlags, []string{"0xfdcb"}) || s.SeparateTimeouts != "true" {
		t.Fatalf("bad group evidence: %+v", s)
	}
	if len(s.Locks) != 1 || s.Locks[0] != (lock{Level: "SCREEN_BRIGHT", Display: "20", Group: "0", Shell: true, CausesWakeup: true}) {
		t.Fatalf("bad lock: %+v", s.Locks)
	}
}

// TestIsolated replays two virtual groups alongside two physical panels with keyguard showing.
func TestIsolated(t *testing.T) {
	s := parse(map[string]string{
		"display":             `mBaseDisplayInfo=DisplayInfo{"fixture", displayId 32, displayGroupId 13, FLAG_TRUSTED, FLAG_OWN_FOCUS, state ON, committedState UNKNOWN, type VIRTUAL, uniqueId "fixture"}`,
		"power":               "mWakefulness=Awake\r\ngroupId: 0\r\nmWakefulness=3\r\n  Wakefulness Session Power Group powerGroupId: 13\r\n    current wakefulness: 1\r\n",
		"SurfaceFlinger":      "Display 123\n  port=9\n  name=fixture\n  powerMode=OFF\nDisplay 124\n  powerMode=DOZE\nVirtual Display 125\n  powerMode=ON",
		"window policy":       "  showing=true",
		"virtualdevice":       "Number of active virtual devices: 2\n  mDeviceId: 123\n    mVirtualDisplayIds: 32\n    mVirtualDisplayIds: [36, 37]",
		"input":               "  FocusedDisplayId: 32",
		"window displays":     "  Display: mDisplayId=0\n  mCurrentFocus=null\n  Display: mDisplayId=32\n  mCurrentFocus=Window{fixture}",
		"activity activities": "Display #32 (activities from top to bottom):\n    topResumedActivity=ActivityRecord{fixture t77}",
	})
	if s.Wakefulness != "Awake" || s.Groups["0"] != "Dozing" || s.Groups["13"] != "Awake" || s.Keyguard != "true" || !slices.Equal(s.PhysicalModes, []string{"OFF", "DOZE"}) || !slices.Equal(s.VirtualModes, []string{"ON"}) {
		t.Fatalf("bad power evidence: %+v", s)
	}
	if len(s.Displays) != 1 || s.Displays[0].Group != "13" || s.Displays[0].Committed != "UNKNOWN" || s.InputFocus != "32" || !s.WindowFocus["32"] || s.ResumedTask["32"] != "77" || s.VirtualDevices != "2" || len(s.Membership) != 2 || !slices.Equal(s.Membership[1], []string{"36", "37"}) {
		t.Fatalf("bad attribution: %+v", s)
	}
	b, err := json.Marshal(s)
	if err != nil || strings.Contains(string(b), "fixture") || strings.Contains(string(b), "123") {
		t.Fatal("raw identifiers in snapshot")
	}
}
