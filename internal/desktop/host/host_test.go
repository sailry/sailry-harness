package host

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestHostLabels(t *testing.T) {
	// A live host's names are its own; the preview's are i18n keys.
	var live, local, preview, process string
	tt := uitest.New(func(c *ui.Context) {
		live = (&Host{Live: true, Name: "git"}).label(c, "git")
		local = (&Host{Live: true}).label(c, "local_host_name")
		preview = (&Host{}).label(c, "remote_host_name")
		process = (&Host{}).label(c, "metrics_worker")
	}, 100, 100, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	if live != "git" || local != i18n.In("en", "local_host_name") || preview != i18n.In("en", "remote_host_name") || process != i18n.In("en", "metrics_worker") {
		t.Errorf("labels: live %q, local %q, preview %q, process %q", live, local, preview, process)
	}
}

// The monitor's charts read the sample under the pointer: a tip names its
// time and each series' value, follows the pointer to another sample, shows
// a new value of the same sample in place, and goes when the pointer
// leaves. A value the sample did not have reads as a dash.
func TestChartTip(t *testing.T) {
	start := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	history := make([]Point, HistoryLimit)
	down, up := make([]float64, HistoryLimit), make([]float64, HistoryLimit)
	for i := range history {
		history[i] = Point{At: start.Add(time.Duration(i) * time.Second)}
		down[i], up[i] = float64(i)*1024, float64(i)*512
	}
	up[30] = math.NaN()
	values := ui.NewSignalFunc(down, nil)
	// The plot has no axes, so its area is the chart's box: 590 wide from
	// 100, a sample every 10.
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Padding(100), style.Align(style.Start)).Children(func() {
			ui.Box().Style(style.Width(590)).Children(func() {
				areaChart(c, 100, "Network", func() plot {
					p := theme.Of(c)
					return plot{top: 64 * 1024, read: rates(c, history), all: []series{{values.Get(), p.Chart[1], "Download"}, {up, p.Chart[3], "Upload"}}}
				})
			})
		})
	}, 1000, 400, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	rate := func(kib string) string { return i18n.In("en", "metrics_rate", "value", kib+" KiB") }
	shows := func(want ...string) bool {
		for _, text := range want {
			if !tt.HasText(text) {
				return false
			}
		}
		return true
	}
	if tt.HasText("Download") || tt.HasText("09:00:30") {
		t.Fatalf("a chart shows a tip without the pointer: %q", tt.Texts())
	}
	hover := func(x, y float32) {
		tt.MoveTo(ui.Point{X: x, Y: y})
		tt.Frame()
		tt.Frame()
	}
	hover(100+10*30+2, 150)
	if !shows("09:00:30", "Download", rate("30.0"), "Upload", dash) {
		t.Fatalf("the tip at the thirty-first sample: %q", tt.Texts())
	}
	hover(100+10*45-2, 120)
	if !shows("09:00:45", rate("45.0"), rate("22.5")) || tt.HasText("09:00:30") || tt.HasText(dash) {
		t.Fatalf("the tip at the forty-sixth sample: %q", tt.Texts())
	}
	// The sample's value changes under a resting pointer: the tip reads it
	// where it stands.
	before, _ := tt.Find("09:00:45")
	down[45] = 7 * 1024
	values.Set(down)
	tt.Frame()
	after, _ := tt.Find("09:00:45")
	if !shows(rate("7.0")) || tt.HasText(rate("45.0")) || before != after {
		t.Fatalf("the tip after a new value: at %v then %v: %q", before, after, tt.Texts())
	}
	hover(50, 350)
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("09:00:45") || tt.HasText("Download") {
		t.Fatalf("the tip stays after the pointer left: %q", tt.Texts())
	}
}

func TestLiveHostUnknownDetail(t *testing.T) {
	h := Host{Live: true, Name: "host_unknown", Detail: "host_unknown", Runtime: Runtime{Version: "0.5.10", ProtocolMin: 2, ProtocolMax: 2}}
	var name string
	var tags []string
	tt := uitest.New(func(c *ui.Context) {
		name, tags = h.label(c, h.Name), h.detail(c)
	}, 100, 100, 1, "zh-CN", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	want := []string{i18n.In("zh-CN", "host_unknown"), i18n.In("zh-CN", "host_version") + " 0.5.10", i18n.In("zh-CN", "host_protocol") + " v2"}
	if name != h.Name || !slices.Equal(tags, want) {
		t.Errorf("live host name %q, tags %q; want %q, %q", name, tags, h.Name, want)
	}
}

// A live host's page is the reference's: the header once, with the
// computer's and Sailry's uptimes apart and the platform on one line; then
// the processor, the memory, the utilization, the network, the storage and
// the processes; then the running agents and the projects, with no runtime
// section: the header's line names the host's and the protocol's versions.
// Every volume the Node lists shows, and no preview note. The accelerator
// has its card where the sample has one. A process's right-click menu is the
// system's and asks before it ends one. An offline host keeps what is known
// under a warning.
func TestPage(t *testing.T) {
	const platform = "darwin 27.2 arm64"
	m := &Metrics{
		At: time.Unix(1_800_000_000, 0), CPU: 12.5, Cores: []float64{10, 20}, Load: &[3]float64{1, 0.5, 0.25},
		MemoryUsed: 8 << 30, MemoryCached: 4 << 30, Memory: 32 << 30,
		Received: 1024, Transmitted: 512, Interval: time.Second, Totals: true,
		Disks: []Disk{
			{Mount: "/", FileSystem: "apfs", Total: 1 << 40, Available: 1 << 39},
			{Mount: "/Volumes/Web", FileSystem: "apfs", Total: 1 << 40, Available: 1 << 38},
		},
		GPUs: []GPU{{ID: "7", Name: "Apple M4 Pro", Usage: 37.5}},
		Processes: []Process{
			{Name: "sailry-node", PID: 41, Started: 9, CPU: 3, Memory: 1 << 20},
			{Name: "launchd", PID: 1, Started: 2, CPU: 1, Memory: 1 << 20},
		}, ProcessCount: 2,
	}
	m.Follow(nil)
	h := &Host{
		Live: true, ID: "local", Name: "studio", Local: true, OS: "macos", Detail: platform,
		Runtime: Runtime{
			Version: "0.1.0",
			Uptime:  6*24*time.Hour + 9*time.Hour, NodeUptime: 5 * time.Minute, ProtocolMin: 1, ProtocolMax: 1, Known: true,
		},
		Metrics: m,
	}
	st := &State{}
	type stopped struct {
		process Process
		force   bool
	}
	var stops []stopped
	act := Actions{StopProcess: func(x Process, force bool) { stops = append(stops, stopped{x, force}) }}
	// Reduce Transparency keeps the shader interpreter out of the headless
	// frames; the window is tall enough for the whole page.
	opaque := ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { Page(c, st, h, act) })
	}, 1200, 2400, 1, "en", opaque)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	defer func() {
		if reads := tt.Untracked(); len(reads) != 0 {
			t.Errorf("untracked monitor reads: %v", reads)
		}
	}()
	en := func(key string, args ...any) string { return i18n.In("en", key, args...) }
	// The header's line: the platform, then the two versions after their labels.
	// The header's facts are tags: the platform, then the versions.
	line, hostVersion, protocolVersion := platform, en("host_version")+" 0.1.0", en("host_protocol")+" v1"
	count := func() map[string]int {
		out := map[string]int{}
		for _, text := range tt.Texts() {
			out[text]++
		}
		return out
	}

	t.Run("sections in order", func(t *testing.T) {
		order := []string{
			"studio", en("live_connected"), line, hostVersion, protocolVersion, en("host_uptime"), en("host_node_uptime"),
			en("metrics_cpu"), en("metrics_gpu"), "Apple M4 Pro", en("metrics_memory"), en("host_utilization"), en("metrics_network"), en("metrics_disks"),
			en("host_storage"), en("host_process_search"), en("host_pid"),
		}
		if missing, ok := follows(tt.Texts(), order); !ok {
			t.Errorf("no %q in its place: %q", missing, tt.Texts())
		}
	})
	t.Run("header once", func(t *testing.T) {
		shown := count()
		// The platform and the versions are the header's tags, once each.
		if shown[line] != 1 || shown[hostVersion] != 1 || shown[protocolVersion] != 1 {
			t.Errorf("the header's tags show %d, %d and %d times: %q", shown[line], shown[hostVersion], shown[protocolVersion], tt.Texts())
		}
		// The computer's uptime and Sailry's are two facts.
		days := en("host_uptime_days", "count", 6) + " " + en("host_uptime_hours", "count", 9)
		if shown[days] != 1 || shown[en("host_uptime_minutes", "count", 5)] != 1 {
			t.Errorf("uptimes: %q", tt.Texts())
		}
		for _, key := range []string{"metrics_preview", "workspace_host_status", "host_activity_hint"} {
			if tt.HasText(en(key)) {
				t.Errorf("a live host shows the preview's %s", key)
			}
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, en("live_revoke")); ok {
			t.Error("the page has a Remove pairing button")
		}
	})
	t.Run("no runtime section", func(t *testing.T) {
		// The section's title and its grid's labels (AGENTS.md, Removed UI): their
		// copy is out of the catalog, so they are named as they read. The
		// versions' labels show in the header's line alone.
		shown := count()
		for _, text := range []string{
			"Runtime", "Host type", "Worktrees", "Sessions", "Terminal", "System version", "Time zone", "UTC",
			en("host_version"), en("host_protocol"), "0.1.0", "v1", en("host_unknown"),
		} {
			if shown[text] != 0 {
				t.Errorf("the page shows %q of the removed runtime section: %q", text, tt.Texts())
			}
		}
		// A version not known is left out of the line.
		version := h.Runtime.Version
		h.Runtime.Version, h.Runtime.ProtocolMax = "", 0
		st.Refresh()
		tt.Frame()
		if shown := count(); shown[platform] != 1 {
			t.Errorf("the line without versions: %q", tt.Texts())
		}
		h.Runtime.Version, h.Runtime.ProtocolMax = version, 1
		st.Refresh()
		tt.Frame()
	})
	t.Run("no projects or sessions", func(t *testing.T) {
		for _, text := range []string{en("workspace_running"), en("host_activity_hint"), en("projects"), en("project_add"), "sailry-harness", "No projects on this host"} {
			if tt.HasText(text) {
				t.Errorf("host page shows %q", text)
			}
		}
		for _, text := range tt.Texts() {
			if strings.Contains(text, "Add a project") {
				t.Errorf("host page shows the removed empty state %q", text)
			}
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, en("project_add")); ok {
			t.Error("host page has an Add project button")
		}
	})
	t.Run("chart tip", func(t *testing.T) {
		// The utilization's one sample is at the plot's right edge, over its
		// time on the axis: the tip names the time again and each series'
		// value beside the legend's.
		clock := Clock(m.At)
		tick, ok := tt.Find(clock)
		if shown := count(); !ok || shown[clock] != 1 || shown["12.5%"] != 1 || shown["25.0%"] != 1 || shown["37.5%"] != 1 {
			t.Fatalf("the utilization before the pointer: %v %q", ok, tt.Texts())
		}
		tt.MoveTo(ui.Point{X: tick.X + tick.W/2 - 4, Y: tick.Y - 60})
		tt.Frame()
		tt.Frame()
		if shown := count(); shown[clock] != 2 || shown["12.5%"] != 2 || shown["25.0%"] != 2 || shown["37.5%"] != 2 {
			t.Errorf("the utilization's tip: %q", tt.Texts())
		}
		tt.MoveTo(ui.Point{X: 4, Y: 4})
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if shown := count(); shown[clock] != 1 || shown["12.5%"] != 1 {
			t.Errorf("the tip stays after the pointer left: %q", tt.Texts())
		}
	})
	t.Run("volumes", func(t *testing.T) {
		shown := count()
		if shown["/"] == 0 || shown["/Volumes/Web"] == 0 {
			t.Errorf("volumes: / %d, /Volumes/Web %d", shown["/"], shown["/Volumes/Web"])
		}
		if !tt.HasText(en("host_partition_count", "count", 2)) {
			t.Errorf("the storage does not count its volumes: %q", tt.Texts())
		}
	})
	t.Run("accelerator", func(t *testing.T) {
		// The card's figure and the utilization's legend; a host with one
		// accelerator has no choice of it.
		shown := count()
		if shown["37.5"] != 1 || shown["37.5%"] != 1 || shown["Apple M4 Pro"] != 1 {
			t.Errorf("the accelerator's load: %q", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleMenuButton, en("metrics_gpu")); ok {
			t.Error("one accelerator has a choice")
		}
		// Several: the card follows the chosen one.
		m.GPUs = append(m.GPUs, GPU{ID: "8", Name: "Radeon Pro", Usage: math.NaN()})
		st.Refresh()
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleMenuButton, en("metrics_gpu")); !ok || !tt.HasText("Apple M4 Pro") {
			t.Errorf("two accelerators have no choice: %q", tt.Texts())
		}
		st.gpu.Set("8")
		tt.Frame()
		if shown := count(); shown["37.5"] != 0 || !tt.HasText("Radeon Pro") {
			t.Errorf("the chosen accelerator: %q", tt.Texts())
		}
		// A sample without one has no card and no series: the Node reads
		// only macOS's.
		gpus := m.GPUs
		m.GPUs = nil
		st.Refresh()
		tt.Frame()
		if tt.HasText(en("metrics_gpu")) {
			t.Errorf("a host without an accelerator shows one: %q", tt.Texts())
		}
		m.GPUs = gpus[:1]
		st.gpu.Set("")
		st.Refresh()
		tt.Frame()
	})
	t.Run("process table look", func(t *testing.T) {
		// The application's table look (kit.TableFrame, kit.TableCell), as a
		// package's tables: rows exactly 36 apart under a filled header, a
		// line between them, and plain cells.
		header, headed := tt.AccessByRole(ui.RoleColumnHeader, en("host_process_name"))
		title := header.Bounds
		first, shown := tt.Find("sailry-node")
		second, also := tt.Find("launchd")
		if !headed || !shown || !also {
			t.Fatalf("the table lists no processes: %q", tt.Texts())
		}
		if pitch := second.Y - first.Y; pitch < 35.5 || pitch > 36.5 {
			t.Errorf("rows are %v apart, want 36", pitch)
		}
		// Past the name only the table's own fills are drawn.
		at := func(y float32) [3]uint8 {
			pixel := tt.Image().RGBAAt(int(first.X+first.W+40), int(y))
			return [3]uint8{pixel.R, pixel.G, pixel.B}
		}
		middle := first.Y + first.H/2
		ground := at(middle)
		if at(title.Y+title.H/2) == ground {
			t.Errorf("the header is not filled: %v; title %v, first %v, second %v, image %v", ground, title, first, second, tt.Image().Bounds())
		}
		separated := false
		for y := middle + 12; y <= middle+24; y++ {
			separated = separated || at(y) != ground
		}
		if !separated {
			t.Error("no separator between the first two rows")
		}
		// No letter tile before a name and no bar of the memory's share
		// (AGENTS.md, Removed UI).
		texts := count()
		if texts["s"] != 0 || texts["l"] != 0 {
			t.Errorf("a process has a letter tile: %q", tt.Texts())
		}
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleProgress && (info.Name == "sailry-node" || info.Name == "launchd") {
				t.Errorf("the process %s has a memory bar", info.Name)
			}
		}
		// The loads end their column: each row's ends where the other's does,
		// before the PID's column.
		edge := func(text string, row ui.Rect) float32 {
			r, ok := tt.Find(text)
			if !ok || r.Y+r.H/2 < row.Y || r.Y+r.H/2 > row.Y+row.H {
				t.Fatalf("no %q in its process's row at %v: %v %v", text, row, ok, r)
			}
			return r.X + r.W
		}
		pid, headed := tt.AccessByRole(ui.RoleColumnHeader, en("host_pid"))
		if !headed {
			t.Fatalf("the process table has no PID column: %q", tt.Texts())
		}
		if a, b := edge(Percent(3), first), edge(Percent(1), second); a != b || a <= first.X+first.W || a >= pid.Bounds.X {
			t.Errorf("the loads end at %v and %v, want one edge before the PID's column at %v", a, b, pid.Bounds.X)
		}
	})
	t.Run("process menu", func(t *testing.T) {
		stop, force := en("host_process_stop"), en("host_process_force_stop")
		menu := func(name string) {
			t.Helper()
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no process %q: %q", name, tt.Texts())
			}
			tt.RightClickAt(ui.Point{X: r.X + 2, Y: r.Y + r.H/2})
		}
		menu("sailry-node")
		want := []string{en("host_process_details"), en("host_process_copy_pid"), en("host_process_copy_name"), "-", stop, force}
		if got := tt.Menu(); !slices.Equal(got, want) {
			t.Fatalf("the process menu is %q, want %q", got, want)
		}
		if err := tt.ChooseMenuItem(en("host_process_copy_pid")); err != nil || tt.Clipboard() != "41" {
			t.Errorf("Copy PID: %v, clipboard %q", err, tt.Clipboard())
		}
		// End process asks first, naming the process and what follows once;
		// Cancel sends nothing.
		shows := func(part string) int {
			n := 0
			for _, text := range tt.Texts() {
				if strings.Contains(text, part) {
					n++
				}
			}
			return n
		}
		menu("sailry-node")
		if err := tt.ChooseMenuItem(stop); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if shows("sailry-node · PID 41") != 1 || shows(en("host_process_stop_confirm")) != 1 {
			t.Fatalf("the confirmation: %q", tt.Texts())
		}
		if err := tt.Click(en("settings_cancel")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if len(stops) != 0 || shows(en("host_process_stop_confirm")) != 0 {
			t.Fatalf("cancel: %+v %q", stops, tt.Texts())
		}
		// The rows sort again under an open menu: the item acts on the
		// process the menu was opened on.
		menu("sailry-node")
		st.sort.Set(ui.SortOrder{Column: "cpu"})
		tt.Frame()
		if err := tt.ChooseMenuItem(force); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if shows("sailry-node · PID 41") != 1 || shows(en("host_process_force_confirm")) != 1 {
			t.Fatalf("the forced stop's confirmation: %q", tt.Texts())
		}
		var confirm ui.Rect
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == force {
				confirm = info.Bounds
			}
		}
		tt.ClickAt(ui.Point{X: confirm.X + confirm.W/2, Y: confirm.Y + confirm.H/2})
		tt.Frame()
		tt.Frame()
		if len(stops) != 1 || stops[0].process.PID != 41 || stops[0].process.Started != 9 || !stops[0].force {
			t.Fatalf("the confirmed stop: %+v", stops)
		}
		// The system's first process is not one to end, and no second
		// request is sent while one runs.
		menu("launchd")
		if tt.ChooseMenuItem(stop) == nil {
			t.Error("PID 1 could be ended")
		}
		tt.CloseMenu()
		h.Stopping = true
		st.Refresh()
		tt.Frame()
		menu("sailry-node")
		if tt.ChooseMenuItem(force) == nil {
			t.Error("a second stop could be asked while one runs")
		}
		tt.CloseMenu()
		h.Stopping = false
		st.Refresh()
		// A Windows host has only the forced stop.
		h.OS = "windows"
		st.Refresh()
		tt.Frame()
		menu("sailry-node")
		if got := tt.Menu(); slices.Contains(got, stop) || !slices.Contains(got, force) {
			t.Errorf("a Windows host's process menu is %q", got)
		}
		// The details name the process as it was.
		if err := tt.ChooseMenuItem(en("host_process_details")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(en("host_process_details")) || !tt.HasText("41") {
			t.Errorf("the details: %q", tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		h.OS = "macos"
		st.Refresh()
		tt.Frame()
		if len(stops) != 1 {
			t.Errorf("stops: %+v", stops)
		}
	})
	t.Run("summary column", func(t *testing.T) {
		panel := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(style.Size(style.Fill)).Children(func() { MetricsPanel(c, st, h) })
		}, 560, 1200, 1, "en", opaque)
		t.Cleanup(panel.Close)
		panel.Frame()
		shown := map[string]int{}
		for _, text := range panel.Texts() {
			shown[text]++
		}
		if shown["/"] == 0 || shown["/Volumes/Web"] == 0 || shown["sailry-node"] == 0 {
			t.Errorf("the summary's volumes and processes: %q", panel.Texts())
		}
	})
	t.Run("offline", func(t *testing.T) {
		h.Offline, h.Metrics, h.MetricsError = true, nil, "Host is disconnected"
		st.Refresh()
		tt.Frame()
		tt.Frame()
		if !tt.HasText(en("connections_offline")) || !tt.HasText(en("host_sampling_failed")) {
			t.Errorf("no offline status or warning: %q", tt.Texts())
		}
		if tt.HasText(en("host_utilization")) || tt.HasText("Host is disconnected") {
			t.Errorf("an offline host shows a sample or the error's text in the page: %q", tt.Texts())
		}
		if missing, ok := follows(tt.Texts(), []string{"studio", line, hostVersion, protocolVersion}); !ok {
			t.Errorf("no %q offline: %q", missing, tt.Texts())
		}
		if tt.HasText(en("projects")) || tt.HasText(en("project_add")) {
			t.Errorf("an offline host shows the removed projects section: %q", tt.Texts())
		}
	})
}

// A sample can change both the ordering of rows and the count while the
// user is typing. Neither should remount the search or its enclosing page.
func TestRefreshRetainsProcessSearch(t *testing.T) {
	h, s := &Host{Live: true, ID: "studio", Name: "studio"}, &State{}
	mounts := 0
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			Page(c, s, h, Actions{Dialogs: func(*ui.Context) { mounts++ }})
		})
	}, 1200, 2200, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	search := i18n.In("en", "host_process_search")
	if tt.HasText(search) {
		t.Fatal("search appeared before the first sample")
	}
	h.Metrics = &Metrics{ProcessCount: 2, CPU: 15.5, Processes: []Process{
		{Name: "node", PID: 90, Started: 7, CPU: 4.5},
		{Name: "other", PID: 87, Started: 2, CPU: 1},
	}}
	s.Refresh()
	tt.Frame()
	if !tt.HasText("15.5%") || !tt.HasText("other") {
		t.Fatalf("missing first sample: %q", tt.Texts())
	}
	if err := tt.Focus(search); err != nil {
		t.Fatal(err)
	}
	tt.Type("no")
	if !tt.HasText("node") || tt.HasText("other") {
		t.Fatalf("unfiltered rows: %q", tt.Texts())
	}
	h.Metrics = &Metrics{ProcessCount: 3, CPU: 45.5, Processes: []Process{
		{Name: "node", PID: 90, Started: 7, CPU: 8.5},
		{Name: "other", PID: 87, Started: 2, CPU: 9},
		{Name: "notebook", PID: 99, Started: 9, CPU: 11.5},
	}}
	s.Refresh()
	tt.Frame()
	if !tt.Focused(search) || !tt.HasText("45.5%") || !tt.HasText("8.5%") || tt.HasText("4.5%") || tt.HasText("other") {
		t.Fatalf("focus or sample lost: %q", tt.Texts())
	}
	if _, ok := follows(tt.Texts(), []string{"notebook", "node"}); !ok {
		t.Fatalf("refreshed processes out of order: %q", tt.Texts())
	}
	tt.Type("de")
	if s.query.Peek() != "node" || tt.HasText("notebook") || !tt.HasText("8.5%") || mounts != 1 {
		t.Fatalf("typing interrupted across samples: mounts=%d query=%q rows=%q", mounts, s.query.Peek(), tt.Texts())
	}
	h.MetricsError = "offline"
	s.Refresh()
	tt.Frame()
	if tt.HasText("45.5%") || !tt.HasText(i18n.In("en", "host_sampling_failed")) {
		t.Fatalf("failed sample did not hide stale data: %q", tt.Texts())
	}
	h.MetricsError = ""
	s.Refresh()
	tt.Frame()
	if !tt.HasText("8.5%") || tt.HasText("notebook") || mounts != 1 {
		t.Fatalf("filter lost after reconnect: %q", tt.Texts())
	}
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Errorf("untracked process refresh reads: %v", reads)
	}
}

func TestUpdateDialogTracksHostWithoutRemount(t *testing.T) {
	h := &Host{Live: true, ID: "studio", Update: &Update{Phase: Checking, Progress: -1}}
	var s State
	s.OpenUpdate(h)
	var sent []Update
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Page(c, &s, h, Actions{HideDeviceMetrics: true, Update: func(u Update) { sent = append(sent, u) }})
	}, 800, 600, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText(i18n.In("en", "live_update_checking")) || tt.HasText(i18n.In("en", "metrics_processes")) {
		t.Fatalf("pre-opened update or hidden metrics: %q", tt.Texts())
	}
	h.Update = nil
	s.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "update_target_changed")) {
		t.Fatalf("missing changed target: %q", tt.Texts())
	}
	for _, phase := range []Phase{Available, Staged} {
		h.Update = &Update{Phase: phase, Target: "next", Current: "old", Progress: -1}
		s.Refresh()
		tt.Frame()
		_, label, _ := h.Update.Primary()
		if err := tt.Click(i18n.In("en", "live_"+label)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(sent) == 0 || sent[len(sent)-1] != *h.Update || s.updating.Peek() != (phase != Staged) {
			t.Fatalf("phase %q sent %+v, open=%v", phase, sent, s.updating.Peek())
		}
	}
	if len(sent) != 2 {
		t.Fatalf("expected one download and one apply, got %+v", sent)
	}
}
