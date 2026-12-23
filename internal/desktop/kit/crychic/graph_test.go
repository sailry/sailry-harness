package crychic

import (
	"bytes"
	"fmt"
	"log/slog"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/sound"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPolicy(t *testing.T) {
	if Unit(math.NaN()) != 0 || Unit(-1) != 0 || Unit(7) != 1 || Unit(math.Inf(1)) != 1 || Unit(0.25) != 0.25 {
		t.Error("Unit leaves a share outside 0 to 1")
	}
}

func TestSetupMutesCues(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	was := sound.Enabled()
	t.Cleanup(func() { sound.SetEnabled(was) })
	sound.SetEnabled(true)
	Setup()
	if sound.Enabled() {
		t.Fatal("Setup left interaction cues enabled")
	}
	sound.Play(sound.Toggle)
	if got := sound.Recent(); len(got) == 0 || got[len(got)-1] != sound.Toggle {
		t.Fatalf("cue did not reach the muted sound path: %v", got)
	}
	stacks := make([]byte, 1<<20)
	stacks = stacks[:runtime.Stack(stacks, true)]
	for _, running := range []string{"github.com/egoist/mygo/audio.", "CrychicUI/sound.watch"} {
		if bytes.Contains(stacks, []byte(running)) {
			t.Errorf("a muted cue started %s", running)
		}
	}
	for _, record := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if !strings.Contains(record, `level=DEBUG msg="crychic: `) {
			t.Errorf("expected a debug sound record, got %q", record)
		}
	}
}

func TestCommitGraphRejectsInvalidHistory(t *testing.T) {
	for _, commits := range [][]GraphCommit{
		nil, {{}}, {{Hash: "a"}, {Hash: "a"}}, {{Hash: "a", Parents: []string{"a"}}},
		{{Hash: "a"}, {Hash: "b", Parents: []string{"a"}}},
	} {
		if _, ok := CommitGraph(nil, "history", commits); ok {
			t.Errorf("accepted %+v", commits)
		}
	}
	if _, ok := CommitGraph(nil, "", []GraphCommit{{Hash: "a"}}); ok {
		t.Error("accepted unnamed history")
	}
}

func TestCommitGraphRowsAndLanes(t *testing.T) {
	commits := []GraphCommit{
		{Hash: "c3d4e5f6a7", Message: "merge parser", Parents: []string{"side", "base"}, Refs: []string{"main", "v1"}, Author: "Ada"},
		{Hash: "side", Message: "parse flags", Lane: 9, Parents: []string{"base"}},
		{Hash: "base", Lane: -2, Parents: []string{"outside"}},
	}
	var top, height, pitch, pad float32
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Effect(func() {
			top, height = CommitGraphRows(c)
			pitch, pad = CommitGraphLanes(c, 1), CommitGraphPad(c)
			if CommitGraphLanes(c, 9) != 8*pitch || CommitGraphLanes(c, -1) != 0 {
				t.Error("invalid lane bounds")
			}
		})
		if _, ok := CommitGraph(c, "history", commits); !ok {
			t.Fatal("declined valid graph")
		}
	}, 560, 180)
	t.Cleanup(tt.Close)
	tt.Frame()
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked row geometry: %v", reads)
	}
	if commits[1].Lane != 9 || commits[2].Lane != -2 || commits[2].Message != "" {
		t.Fatalf("mutated history: %+v", commits)
	}
	list, ok := tt.AccessByRole(ui.RoleList, "history")
	if !ok {
		t.Fatal("no history list")
	}
	for i, name := range []string{"merge parser", "parse flags", "base"} {
		row, ok := tt.AccessByRole(ui.RoleListItem, name)
		if !ok || row.Bounds.Y != list.Bounds.Y+top+float32(i)*height || row.Bounds.H != height {
			t.Errorf("row %q: %+v, list: %+v", name, row.Bounds, list.Bounds)
		}
	}
	if hash, ok := tt.Find("c3d4e5f"); !ok || hash.X != list.Bounds.X+pad+2*pitch {
		t.Fatalf("hash bounds: %+v, text: %q", hash, tt.Texts())
	}
	for _, text := range []string{"main", "v1", "Ada", "merge parser", "parse flags"} {
		if !tt.HasExactText(text) {
			t.Errorf("missing %q: %q", text, tt.Texts())
		}
	}
	// Verify actual paint, not just the accessibility tree. Each position
	// below must contain ink where the background was otherwise empty.
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		img := tt.Image()
		bg := img.RGBAAt(1, 1)
		check := func(name string, lane, row float32) {
			x := int(list.Bounds.X + pad + (lane+0.5)*pitch)
			y := int(list.Bounds.Y + top + (row+0.5)*height)
			if img.RGBAAt(x, y) == bg {
				t.Errorf("dark=%v: no %s at %d,%d", dark, name, x, y)
			}
		}
		check("merge dot", 0, 0)
		check("side dot", 1, 1)
		check("merge curve", 0.5, 0.5)
		check("return curve", 0.5, 1.5)
		check("first lane", 0, 1)
		check("off-page continuation", 0, 2.4)
	}
}

func TestRetainedCommitGraphFollowsSpacing(t *testing.T) {
	light, dark := ui.LightTheme(), ui.DarkTheme()
	light.Spacing, dark.Spacing = 4, 6
	var graph ui.Element
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetThemes(light, dark)
		graph, _ = CommitGraph(c, "history", []GraphCommit{{Hash: "abc", Message: "issue"}})
	}, 420, 120)
	defer tt.Close()
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		tt.Frame()
		unit := float32(4)
		if dark {
			unit = 6
		}
		row, ok := tt.AccessByRole(ui.RoleListItem, "issue")
		hash, found := tt.Find("abc")
		if !graph.Valid() || !ok || !found || row.Bounds.H != 9*unit || row.Bounds.Y != unit || hash.X != 7*unit {
			t.Fatalf("spacing=%v: row=%v hash=%v", unit, row.Bounds, hash)
		}
		img := tt.Image()
		if img.RGBAAt(int(5*unit), int(5.5*unit)) == img.RGBAAt(1, 1) {
			t.Fatalf("spacing=%v: missing commit dot", unit)
		}
	}
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked graph geometry: %v", reads)
	}
}

func TestCommitGraphLongHistoryRests(t *testing.T) {
	const n = 400
	commits := make([]GraphCommit, n)
	for i := range commits {
		k := GraphCommit{Hash: fmt.Sprintf("%07x", n-i), Message: fmt.Sprintf("commit %d", n-i), Author: "Ada"}
		if i+1 < n {
			k.Parents = []string{fmt.Sprintf("%07x", n-i-1)}
		}
		if i%20 == 0 && i+3 < n {
			k.Parents = append(k.Parents, fmt.Sprintf("%07x", n-i-3))
		}
		if i%20 == 1 || i%20 == 2 {
			k.Lane = 1
		}
		commits[i] = k
	}
	var graph ui.Element
	tt := ui.NewTester(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			graph, _ = CommitGraph(ui.Current(), "history", commits)
		})
	}, 480, 200)
	t.Cleanup(tt.Close)
	rows := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleListItem {
			rows++
		}
	}
	if h := graph.LayoutBounds().H; h < n*30 || rows != n {
		t.Fatalf("%d rows, height %v", rows, h)
	}
	tt.Frame()
	before := tt.Stats().Frames
	tt.Advance(10 * time.Second)
	if tt.FrameRequested() || tt.Stats().Frames != before {
		t.Fatal("long history redraws while idle")
	}
}
