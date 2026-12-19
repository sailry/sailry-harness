package host

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
)

func TestFormats(t *testing.T) {
	if Protocol(3, 3) != "v3" || Protocol(1, 3) != "v1-v3" || Protocol(3, 1) != "" || Protocol(0, 3) != "" {
		t.Error("protocol ranges")
	}
	if got := UptimeParts(3*24*time.Hour + 5*time.Hour + 12*time.Minute); len(got) != 2 || got[0][0] != "host_uptime_days" || got[1][0] != "host_uptime_hours" {
		t.Errorf("uptime keeps two units: %v", got)
	}
	if got := UptimeParts(30 * time.Second); len(got) != 1 || got[0][0] != "host_uptime_minutes" || got[0][1] != int64(0) {
		t.Errorf("uptime under a minute: %v", got)
	}
	if UptimeParts(-1) != nil {
		t.Error("unknown uptime")
	}
	if Bytes(1024) != "1.0 KiB" || Bytes(512) != "512 B" || Bytes(-1) != "" {
		t.Error("bytes")
	}
	if Rate(2048, 2*time.Second) != "1.0 KiB" || Rate(1, 0) != "" {
		t.Error("rates")
	}
	if Percent(250) != "250.0%" || Percent(-1) != "" {
		t.Error("percent")
	}
	if _, ok := Usage(10, 0); ok {
		t.Error("usage of an unknown total")
	}
	if v, _ := Usage(20, 10); v != 100 {
		t.Error("usage clamps")
	}
	if number, unit := Scaled(8 << 30); number != "8.0" || unit != "GiB" {
		t.Errorf("a figure's number and unit: %q %q", number, unit)
	}
	if Load(1.254) != "1.25" || Clock(time.Date(2026, 11, 12, 9, 5, 7, 0, time.UTC)) != "09:05:07" {
		t.Error("load averages and the charts' times")
	}
	if used, percent := (Disk{Total: 200, Available: 50}).Used(); used != 150 || percent != 75 {
		t.Errorf("a volume's use: %d %v", used, percent)
	}
}

// Each phase offers its action; a stale click does nothing.
func TestUpdatePhases(t *testing.T) {
	for _, ph := range []Phase{Checking, Downloading, Verifying, Applying, RestartWait} {
		if _, _, ok := (&Update{Phase: ph}).Primary(); ok {
			t.Errorf("%s has an action", ph)
		}
	}
	if _, _, ok := (&Update{Phase: Idle, Note: "n"}).Primary(); ok {
		t.Error("an unavailable update has an action")
	}
	u := &Update{Phase: Idle, Current: "0.1.0", Progress: -1}
	stale := *u
	u.Advance(*u)
	if u.Phase != Available || u.Target == "" {
		t.Fatalf("check: %+v", u)
	}
	u.Advance(stale)
	if u.Phase != Available {
		t.Error("a stale click advanced")
	}
	u.Advance(*u)
	if u.Phase != Staged || u.Progress != 100 {
		t.Errorf("download: %+v", u)
	}
	u.Advance(*u)
	if u.Phase != RestartWait {
		t.Errorf("apply: %+v", u)
	}
	f := &Update{Phase: Downloading, Error: "e", Retry: Status}
	if a, label, ok := f.Primary(); !ok || a != Status || label != "update_retry" {
		t.Error("a failed request retries its own action")
	}
}

func TestAddPort(t *testing.T) {
	ports := []Port{{Remote: 3000, Local: 13000, Listening: true}}
	for _, bad := range [][2]string{{"", ""}, {"0", ""}, {"70000", ""}, {"80", "-1"}, {"80", "x"}} {
		if _, p := AddPort(ports, bad[0], bad[1]); p != "port_invalid" {
			t.Errorf("%v: %q", bad, p)
		}
	}
	if _, p := AddPort(ports, "3000", ""); p != "port_exists" {
		t.Error("a repeated port")
	}
	if x, p := AddPort(ports, "8080", "0"); p != "" || x.Local == 0 || !x.Listening {
		t.Errorf("auto port %+v %q", x, p)
	}
	if x, _ := AddPort(ports, "8080", "9000"); x.Local != 9000 {
		t.Error("the local port")
	}
}

// The header's status follows the Node's connection and what is known of
// it.
func TestConnection(t *testing.T) {
	for _, x := range []struct {
		name string
		host Host
		want crychic.Connection
	}{
		{"connected", Host{Runtime: Runtime{Known: true, Version: "0.1.0"}}, crychic.Online},
		{"before its facts", Host{}, crychic.Reconnecting},
		{"offline", Host{Offline: true, Runtime: Runtime{Known: true}}, crychic.Offline},
		{"preview failed read", Host{Runtime: Runtime{Known: true, Error: "closed"}}, crychic.Offline},
		{"first read failed", Host{Live: true, Runtime: Runtime{Version: "0.5.10", Error: "inspect failed"}}, crychic.Online},
		{"refresh failed", Host{Live: true, Runtime: Runtime{Known: true, Error: "inspect failed"}}, crychic.Online},
		{"controller disconnected", Host{Live: true, Offline: true, Runtime: Runtime{Version: "0.5.10"}}, crychic.Offline},
		{"older host", Host{Live: true, Runtime: Runtime{Version: "0.5.10", Error: "host_version_older"}}, crychic.Offline},
		{"newer host", Host{Live: true, Runtime: Runtime{Error: "host_version_newer"}}, crychic.Offline},
		{"unverified host", Host{Live: true, Runtime: Runtime{Error: "host_version_unknown"}}, crychic.Offline},
		{"unverified controller", Host{Live: true, Runtime: Runtime{Error: "controller_version_unknown"}}, crychic.Offline},
	} {
		if got := x.host.Connection(); got != x.want {
			t.Errorf("%s: %v, want %v", x.name, got, x.want)
		}
	}
}

// The history follows the samples: a minute of them at most, started again
// after a pause, kept as it is by a sample that is not newer, and each
// process's by its PID and start.
func TestFollow(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	sample := func(second int, cpu float64) *Metrics {
		return &Metrics{
			At: start.Add(time.Duration(second) * time.Second), CPU: cpu, MemoryUsed: 1, Memory: 4,
			Received: 2048, Transmitted: 1024, Interval: 2 * time.Second,
			Disks:     []Disk{{Mount: "/", Total: 10, ReadBytes: 7, Written: 9}},
			Processes: []Process{{Name: "node", PID: 41, Started: 5, CPU: cpu}, {Name: "node", PID: 41, Started: 6, CPU: 1}},
		}
	}
	first := sample(0, 10)
	first.Follow(nil)
	if len(first.History) != 1 {
		t.Fatalf("the first sample's history: %v", first.History)
	}
	if p := first.History[0]; p.CPU != 10 || p.Memory != 25 || p.Received != 1024 || p.Transmitted != 512 || p.Disks["/"] != [2]float64{7, 9} {
		t.Errorf("the first point: %+v", p)
	}
	second := sample(1, 20)
	second.Follow(first)
	if len(second.History) != 2 || second.History[0].CPU != 10 || second.History[1].CPU != 20 {
		t.Errorf("the next sample's history: %+v", second.History)
	}
	if got := second.Processes[0].History; !slices.Equal(got, []float64{10, 20}) {
		t.Errorf("a process's history: %v", got)
	}
	if got := second.Processes[1].History; !slices.Equal(got, []float64{1, 1}) {
		t.Errorf("a reused PID's history: %v", got)
	}
	if len(first.History) != 1 {
		t.Error("following a sample changed its history")
	}
	// A sample that is not newer keeps the history.
	stale := sample(1, 99)
	stale.Follow(second)
	if len(stale.History) != 2 || stale.History[1].CPU != 20 || !slices.Equal(stale.Processes[0].History, []float64{10, 20}) {
		t.Errorf("a repeated sample: %+v %v", stale.History, stale.Processes[0].History)
	}
	// A pause starts it again.
	late := sample(30, 30)
	late.Follow(second)
	if len(late.History) != 1 || late.History[0].CPU != 30 || !slices.Equal(late.Processes[0].History, []float64{30}) {
		t.Errorf("after a pause: %+v %v", late.History, late.Processes[0].History)
	}
	// A minute at most.
	last := first
	for i := 1; i < HistoryLimit+10; i++ {
		next := sample(i, float64(i))
		next.Follow(last)
		last = next
	}
	if len(last.History) != HistoryLimit || last.History[HistoryLimit-1].CPU != float64(HistoryLimit+9) || len(last.Processes[0].History) != HistoryLimit {
		t.Errorf("the history holds %d points and %d loads", len(last.History), len(last.Processes[0].History))
	}
	// A value the sample does not have breaks the line.
	bare := &Metrics{At: start, CPU: math.NaN()}
	bare.Follow(nil)
	if p := bare.History[0]; !math.IsNaN(p.CPU) || !math.IsNaN(p.Memory) || !math.IsNaN(p.Received) || !math.IsNaN(p.Transmitted) {
		t.Errorf("a sample without values: %+v", p)
	}
}

// The disk card follows the chosen volume, else the root, else the first,
// and the GPU card the chosen accelerator, else the first. The Node lists
// only real volumes, so every disk of a sample is one.
func TestChoices(t *testing.T) {
	m := &Metrics{Disks: []Disk{
		{Mount: "/Volumes/Web", FileSystem: "apfs", Total: 1 << 40},
		{Mount: "/", FileSystem: "APFS", Total: 1 << 40},
		{Mount: "/boot", FileSystem: "ext4", Total: 1 << 30},
	}}
	for chosen, want := range map[string]string{"": "/", "/boot": "/boot", "/gone": "/"} {
		if d, ok := m.Volume(chosen); !ok || d.Mount != want {
			t.Errorf("chosen %q: %q %v, want %q", chosen, d.Mount, ok, want)
		}
	}
	if d, ok := (&Metrics{Disks: []Disk{{Mount: "/data", Total: 1}, {Mount: "/more", Total: 1}}}).Volume(""); !ok || d.Mount != "/data" {
		t.Errorf("without a root: %q %v", d.Mount, ok)
	}
	if _, ok := (&Metrics{}).Volume(""); ok {
		t.Error("a host without a volume has one")
	}

	first := &Metrics{At: time.Unix(100, 0), GPUs: []GPU{{ID: "a", Name: "Integrated", Usage: 12.5}, {ID: "b", Name: "Discrete", Usage: math.NaN()}}}
	first.Follow(nil)
	for chosen, want := range map[string]string{"": "a", "b": "b", "gone": "a"} {
		if g, ok := first.GPU(chosen); !ok || g.ID != want {
			t.Errorf("chosen accelerator %q: %q %v, want %q", chosen, g.ID, ok, want)
		}
	}
	if _, ok := (&Metrics{}).GPU(""); ok {
		t.Error("a host without an accelerator has one")
	}
	// The history keeps each accelerator's load, and none for one unknown.
	next := &Metrics{At: time.Unix(101, 0), GPUs: []GPU{{ID: "a", Usage: 50}, {ID: "b", Usage: 75}}}
	next.Follow(first)
	if got := gpuHistory(next, "a"); len(got) != 2 || got[0] != 12.5 || got[1] != 50 {
		t.Errorf("the first accelerator's history: %v", got)
	}
	if got := gpuHistory(next, "b"); len(got) != 2 || !math.IsNaN(got[0]) || got[1] != 75 {
		t.Errorf("the second accelerator's history: %v", got)
	}
}

// The processes sort by the chosen column and keep the search's matches by
// name or PID; an unknown load sorts below every known one.
func TestSortProcesses(t *testing.T) {
	rows := []Process{
		{Name: "node", PID: 41, CPU: 3, Memory: 30},
		{Name: "Zed", PID: 7, CPU: math.NaN(), Memory: 90},
		{Name: "gopls", PID: 410, CPU: 12, Memory: 60},
	}
	names := func(query, column string, descending bool) []string {
		var out []string
		for _, x := range SortProcesses(rows, query, column, descending) {
			out = append(out, x.Name)
		}
		return out
	}
	for _, x := range []struct {
		query, column string
		descending    bool
		want          []string
	}{
		{"", "cpu", true, []string{"gopls", "node", "Zed"}},
		{"", "cpu", false, []string{"Zed", "node", "gopls"}},
		{"", "memory", true, []string{"Zed", "gopls", "node"}},
		{"", "name", false, []string{"gopls", "node", "Zed"}},
		{"", "pid", false, []string{"Zed", "node", "gopls"}},
		{" ZE ", "cpu", true, []string{"Zed"}},
		{"41", "pid", false, []string{"node", "gopls"}},
		{"none", "cpu", true, nil},
	} {
		if got := names(x.query, x.column, x.descending); !slices.Equal(got, x.want) {
			t.Errorf("%q by %s descending %v: %v, want %v", x.query, x.column, x.descending, got, x.want)
		}
	}
	if rows[0].Name != "node" {
		t.Error("sorting changed the sample's order")
	}
}

// follows reports whether want shows in texts in its order, each after the
// one before.
func follows(texts, want []string) (string, bool) {
	at := 0
	for _, w := range want {
		i := slices.Index(texts[at:], w)
		if i < 0 {
			return w, false
		}
		at += i + 1
	}
	return "", true
}
