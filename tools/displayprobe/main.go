// Command displayprobe takes one read-only ADB power and display snapshot.
// Only selected numeric fields, booleans and known system enums leave the parser.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
)

// snapshot records independent service observations over a bounded time interval.
// Missing fields are unknown. List order does not correlate different services.
type snapshot struct {
	Start            time.Time         `json:"start"`
	End              time.Time         `json:"end"`
	Displays         []display         `json:"displays"`
	AdapterFlags     []string          `json:"adapter_flags,omitempty"`
	SeparateTimeouts string            `json:"separate_timeouts,omitempty"`
	PhysicalModes    []string          `json:"sf_physical,omitempty"`
	VirtualModes     []string          `json:"sf_virtual,omitempty"`
	Wakefulness      string            `json:"global_wakefulness,omitempty"`
	Groups           map[string]string `json:"group_wakefulness,omitempty"`
	Locks            []lock            `json:"locks,omitempty"`
	Keyguard         string            `json:"keyguard_showing,omitempty"`
	InputFocus       string            `json:"input_focus_display,omitempty"`
	WindowFocus      map[string]bool   `json:"has_window_focus,omitempty"`
	ResumedTask      map[string]string `json:"top_resumed_task,omitempty"`
	VirtualDevices   string            `json:"active_virtual_devices,omitempty"`
	Membership       [][]string        `json:"virtual_device_displays,omitempty"`
	Unavailable      []string          `json:"unavailable,omitempty"`
}

// display keeps the actual logical group distinct from the display's advertised flags.
type display struct {
	ID        string   `json:"id"`
	Group     string   `json:"group,omitempty"`
	Type      string   `json:"type,omitempty"`
	State     string   `json:"state,omitempty"`
	Committed string   `json:"committed,omitempty"`
	Flags     []string `json:"flags,omitempty"`
}

// lock omits tags, work sources and process identifiers.
type lock struct {
	Level        string `json:"level"`
	Display      string `json:"display,omitempty"`
	Group        string `json:"group,omitempty"`
	Shell        bool   `json:"shell"`
	CausesWakeup bool   `json:"causes_wakeup"`
}

const state = `(ON_SUSPEND|DOZE_SUSPEND|DOZE|ON|OFF|VR|UNKNOWN)\b`

var (
	logical    = regexp.MustCompile(`(?m)^\s*mBaseDisplayInfo=DisplayInfo\{".*?", displayId (\d+), ([^\r\n]*)`)
	flags      = regexp.MustCompile(`\bFLAG_(?:TRUSTED|ALWAYS_UNLOCKED|OWN_DISPLAY_GROUP|DEVICE_DISPLAY_GROUP|OWN_FOCUS|PRIVATE|PRESENTATION|SECURE|SHOULD_SHOW_SYSTEM_DECORATIONS|TOUCH_FEEDBACK_DISABLED|STEAL_TOP_FOCUS_DISABLED)\b`)
	adapter    = regexp.MustCompile(`(?m)^\s*mFlags=(\d+)\s+mDisplayState=`)
	mode       = regexp.MustCompile(`(?m)^(Virtual )?Display \d+\s*$|^\s*powerMode=` + state)
	powerGroup = regexp.MustCompile(`(?m)^\s*(?:groupId: |Wakefulness Session Power Group powerGroupId: )(\d+)\s*$`)
	groupState = regexp.MustCompile(`^\s*(?:mWakefulness=|current wakefulness: )([0-3])\s*$`)
	wakeLock   = regexp.MustCompile(`(?m)^\s*(PARTIAL|SCREEN_BRIGHT|SCREEN_DIM|FULL)_WAKE_LOCK\s+'.*?' (.*?\(uid=\d+[^\r\n]*)`)
	member     = regexp.MustCompile(`(?m)^\s*mVirtualDisplayIds:[ \t]*([0-9, \[\]]+)`)
	number     = regexp.MustCompile(`\d+`)
	window     = regexp.MustCompile(`(?m)^\s*Display: mDisplayId=(\d+)|^\s*mCurrentFocus=(null|Window\{)`)
	activity   = regexp.MustCompile(`(?m)^Display #(\d+)|^\s*topResumedActivity=ActivityRecord\{[^\r\n]*? t(\d+)\b`)
)

// field returns the first allowlisted capture or an empty string on a missing field.
func field(text, pattern string) string {
	if m := regexp.MustCompile(pattern).FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

// parse extracts a privacy-limited report from dumpsys output. Never infer a group from IDs or flags.
func parse(raw map[string]string) snapshot {
	var s snapshot
	for _, m := range logical.FindAllStringSubmatch(raw["display"], -1) {
		line, _, _ := strings.Cut(m[2], ", uniqueId ")
		s.Displays = append(s.Displays, display{
			ID:        m[1],
			Group:     field(line, `^displayGroupId (\d+)\b`),
			Type:      field(line, `\btype (INTERNAL|EXTERNAL|VIRTUAL|WIFI|OVERLAY|UNKNOWN)\b`),
			State:     field(line, `\bstate `+state),
			Committed: field(line, `\bcommittedState `+state),
			Flags:     flags.FindAllString(line, -1),
		})
	}
	for _, m := range adapter.FindAllStringSubmatch(raw["display"], -1) {
		if n, err := strconv.ParseUint(m[1], 10, 32); err == nil {
			s.AdapterFlags = append(s.AdapterFlags, fmt.Sprintf("0x%x", n))
		}
	}
	s.SeparateTimeouts = field(raw["display"], `(?m)^\s*separate_timeouts:\s+(true|false)\b`)
	var modes *[]string
	for _, m := range mode.FindAllStringSubmatch(raw["SurfaceFlinger"], -1) {
		switch {
		case m[1] != "":
			modes = &s.VirtualModes
		case m[2] == "":
			modes = &s.PhysicalModes
		case modes != nil:
			*modes = append(*modes, m[2])
			modes = nil
		}
	}
	s.Wakefulness = field(raw["power"], `(?m)^\s*mWakefulness=(Awake|Asleep|Dreaming|Dozing)\b`)
	s.Groups = make(map[string]string)
	group := ""
	for line := range strings.Lines(raw["power"]) {
		if m := powerGroup.FindStringSubmatch(line); m != nil {
			group = m[1]
		}
		if m := groupState.FindStringSubmatch(line); m != nil && group != "" {
			s.Groups[group] = []string{"Asleep", "Awake", "Dreaming", "Dozing"}[m[1][0]-'0']
			group = ""
		}
	}
	for _, m := range wakeLock.FindAllStringSubmatch(raw["power"], -1) {
		s.Locks = append(s.Locks, lock{
			Level:        m[1],
			Display:      field(m[2], `\bdisplayId=(-?\d+)`),
			Group:        field(m[2], `\bpowerGroupId=(-?\d+)`),
			Shell:        strings.Contains(m[2], "(uid=2000 "),
			CausesWakeup: strings.Contains(m[2], "ACQUIRE_CAUSES_WAKEUP"),
		})
	}
	s.VirtualDevices = field(raw["virtualdevice"], `Number of active virtual devices: (\d+)`)
	for _, m := range member.FindAllStringSubmatch(raw["virtualdevice"], -1) {
		s.Membership = append(s.Membership, number.FindAllString(m[1], -1))
	}
	s.Keyguard = field(raw["window policy"], `(?m)^\s*showing=(true|false)\b`)
	s.InputFocus = field(raw["input"], `(?m)^\s*FocusedDisplayId: (-?\d+)`)
	s.WindowFocus = make(map[string]bool)
	s.ResumedTask = make(map[string]string)
	id := ""
	for _, m := range window.FindAllStringSubmatch(raw["window displays"], -1) {
		if m[1] != "" {
			id = m[1]
		} else if id != "" {
			s.WindowFocus[id] = m[2] != "null"
		}
	}
	id = ""
	for _, m := range activity.FindAllStringSubmatch(raw["activity activities"], -1) {
		if m[1] != "" {
			id = m[1]
		} else if id != "" {
			s.ResumedTask[id] = m[2]
		}
	}
	return s
}

// collect reads each service once, discarding raw ADB errors which may contain device identifiers.
func collect(ctx context.Context, client *adb.Client, transport int) snapshot {
	start := time.Now().UTC()
	raw := make(map[string]string)
	var missing []string
	for _, service := range []string{"display", "power", "window policy", "window displays", "activity activities", "virtualdevice", "input", "SurfaceFlinger"} {
		args := []string{}
		if transport > 0 {
			args = append(args, "-t", strconv.Itoa(transport))
		}
		text, err := client.Run(ctx, append(args, "shell", "dumpsys "+service)...)
		if err != nil || text == "" || strings.HasPrefix(text, "Permission Denial") || strings.HasPrefix(text, "Can't find service") || strings.HasPrefix(text, "Unknown command") {
			missing = append(missing, service)
			continue
		}
		raw[service] = text
	}
	s := parse(raw)
	s.Start = start
	s.End = time.Now().UTC()
	s.Unavailable = missing
	return s
}

// main prints a single JSON snapshot and fails if no logical displays could be identified.
func main() {
	path := flag.String("adb", "adb", "ADB executable")
	target := flag.Int("t", 0, "ADB transport ID (default uses Android's target selection)")
	flag.Parse()
	if *target < 0 || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	s := collect(ctx, &adb.Client{Path: *path}, *target)
	cancel()
	if json.NewEncoder(os.Stdout).Encode(s) != nil || len(s.Displays) == 0 {
		os.Exit(1)
	}
}
