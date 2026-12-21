package conversation

import (
	"cmp"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// flatRowsShot writes the frame to $SAILRY_SNAPSHOTS/conversation-tool-rows-<name>.png, when set.
func flatRowsShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("SAILRY_SNAPSHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "conversation-tool-rows-"+name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// rowButtons are the buttons whose names start with label, top to bottom.
func rowButtons(tt *ui.Tester, label string) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && !a.Offscreen && strings.HasPrefix(a.Name, label) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b ui.AccessInfo) int { return cmp.Compare(a.Bounds.Y, b.Bounds.Y) })
	return out
}

// clickRow clicks the lowest button named label: the row of an open group
// rather than the group's header, which repeats its latest call.
func clickRow(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	rows := rowButtons(tt, label)
	if len(rows) == 0 {
		t.Fatalf("no row %q: %q", label, tt.Texts())
	}
	r := rows[len(rows)-1].Bounds
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
}

// inOrder reports whether texts holds want in that order, other texts
// between them allowed.
func inOrder(texts []string, want ...string) bool {
	for _, text := range texts {
		if len(want) > 0 && text == want[0] {
			want = want[1:]
		}
	}
	return len(want) == 0
}

func textCount(tt *ui.Tester, text string) int {
	n := 0
	for _, s := range tt.Texts() {
		if s == text {
			n++
		}
	}
	return n
}

// Calls fold by tool, wherever they sit in the run: a tool used several
// times is one closed row showing its latest call, the running one, and
// counting the rest, in the order the tool first ran; another tool, and a
// failed call, keep rows of their own. Opening the tool's row reveals its
// calls in order, and each still opens straight onto its own result.
func TestConsecutiveToolRowsFold(t *testing.T) {
	read := func(id, path string) Call {
		return Call{ID: id, Name: "read", Label: "Read file", Icon: "file-text", Detail: path, Code: true, Output: &Output{Text: "out " + path}}
	}
	current := read("r4", "current.go")
	current.Running, current.Output = true, nil
	calls := []Call{
		read("r1", "a.go"),
		read("r2", "b.go"),
		{ID: "g1", Name: "grep", Label: "Search", Icon: "search", Detail: "c.go", Code: true, Output: &Output{Text: "out c.go"}},
		current,
		{ID: "err", Name: "command", Label: "Command", Code: true, Failed: true, Error: "Command failed"},
	}
	const label = "Read file"
	for _, size := range []uint8{12, 14, 18} {
		for _, width := range []int{480, 900} {
			t.Run(fmt.Sprintf("size_%d_width_%d", size, width), func(t *testing.T) {
				s := New()
				running := slices.Clone(calls)
				loads := 0
				running[1].Load = func(apply func(*Output)) func() {
					loads++
					apply(&Output{Text: "out b.go"})
					return nil
				}
				turns := []Turn{{ID: "turn", User: "Inspect", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: callBlocks(running...)}}}
				tt := ui.NewTester(func() {
					c := ui.Current()
					theme.Apply(c, "", theme.Light)
					kit.SetPreferences(c, kit.Preferences{MessageTextSize: size})
					ui.Column().Style(st.Size(st.Fill), st.Background(func() st.Color { return theme.Of(c).Background })).Children(func() { View(c, s, "session", turns, nil, still{}) })
				}, float32(width), 700)
				tt.SetLocale("en")
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.Frame()
				summaryDetail := "Read file ×3, Search, Command"
				groups := rowButtons(tt, i18n.In("en", "tool_summary_working")+" "+summaryDetail)
				if len(groups) != 1 || groups[0].Expanded || !tt.HasText(summaryDetail) || tt.HasText("Command failed") {
					t.Fatalf("the run should fold into one closed concise summary row: %q", tt.Texts())
				}
				for _, detail := range []string{"a.go", "b.go", "c.go", "current.go"} {
					if tt.HasText(detail) {
						t.Fatalf("the folded summary row displays %q: %q", detail, tt.Texts())
					}
				}
				flatRowsShot(t, tt, fmt.Sprintf("closed-%d-%d", size, width))
				if err := tt.Click(summaryDetail); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if loads != 0 {
					t.Fatal("opening the run's summary row fetched a call's details")
				}
				// Opened, the run lists each tool in first-run order: the read
				// kind row (showing its latest call and count), then Search and
				// the failed Command.
				readGroups := rowButtons(tt, label)
				if len(readGroups) != 1 || readGroups[0].Expanded || textCount(tt, label) != 1 || !tt.HasText("current.go") || !tt.HasText("×3") {
					t.Fatalf("the read calls, the running one included, should fold into one closed row showing the latest: %q", tt.Texts())
				}
				for _, detail := range []string{"a.go", "b.go"} {
					if tt.HasText(detail) {
						t.Fatalf("the folded read row displays %q: %q", detail, tt.Texts())
					}
				}
				search := rowButtons(tt, "Search")
				command, ok := tt.Find("Command")
				if len(search) != 1 || search[0].Expanded || !ok || textCount(tt, "Command") != 1 || tt.HasText("Command failed") ||
					!(readGroups[0].Bounds.Y < search[0].Bounds.Y && search[0].Bounds.Y < command.Y) {
					t.Fatalf("the other tools' rows are not in first-run order after the read row: %q", tt.Texts())
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if loads != 0 {
					t.Fatal("opening a tool's row fetched a call's details")
				}
				// Opened, the header stays and each read call is a row of its
				// own, in order, indented on the rail, the running call (no
				// output yet, so a plain row) last; Search stays level with
				// the header.
				readButtons := rowButtons(tt, label)
				if len(readButtons) != 3 || !readButtons[0].Expanded || textCount(tt, "a.go") != 1 || textCount(tt, "b.go") != 1 || textCount(tt, "current.go") != 2 {
					t.Fatalf("expected the expanded read row over its three calls: %+v %q", readButtons, tt.Texts())
				}
				for i, r := range readButtons[1:] {
					if r.Expanded || r.Bounds.X <= readButtons[0].Bounds.X || r.Bounds.X != readButtons[1].Bounds.X || r.Bounds.Y <= readButtons[i].Bounds.Y {
						t.Fatalf("read call %d is not an indented closed row below the one before: %+v", i, readButtons)
					}
				}
				if !inOrder(tt.Texts(), "×3", "current.go", "a.go", "b.go", "current.go", "Search", "c.go", "Command") {
					t.Fatalf("the read calls are out of order: %q", tt.Texts())
				}
				if search = rowButtons(tt, "Search"); len(search) != 1 || search[0].Expanded || search[0].Bounds.X != readButtons[0].Bounds.X {
					t.Fatalf("expected Search level with the read row %v, got %+v", readButtons[0].Bounds, search)
				}
				if err := tt.Click("b.go"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("out b.go") || tt.HasText("out a.go") || tt.HasText("out c.go") || loads != 1 {
					t.Fatalf("one click did not open its own result alone: %q, %d detail loads", tt.Texts(), loads)
				}
				result, _ := tt.Find("out b.go")
				rows := rowButtons(tt, label)
				if row, next := rows[2].Bounds, rowButtons(tt, "Search")[0].Bounds; result.Y <= row.Y || result.Y+result.H > next.Y {
					t.Fatalf("the result %v is not between its row %v and the next tool's %v", result, row, next)
				}
				if !inOrder(tt.Texts(), "a.go", "b.go", "out b.go", "current.go", "Search") {
					t.Fatalf("the result is not right under its own row: %q", tt.Texts())
				}
				flatRowsShot(t, tt, fmt.Sprintf("open-%d-%d", size, width))
			})
		}
	}
}

// A tool's row whose earlier call fails stays closed when the run fails:
// the failure is not loaded or shown until that call's own row is opened.
func TestFailedToolGroupRequiresManualDisclosure(t *testing.T) {
	const failure = "the plugin could not read the changes\nCode: changes_unavailable"
	s := New()
	loads := 0
	calls := []Call{
		{ID: "review", Name: "review_scope", Label: "Review scope", Detail: "src/", Running: true},
		{ID: "review2", Name: "review_scope", Label: "Review scope", Detail: "docs/", Output: &Output{Text: "successful output"}},
	}
	turns := []Turn{{ID: "run", User: "Review", Reply: Reply{Status: Running, Phase: ExecutingTool,
		Blocks: []Block{{Kind: ToolsBlock, Calls: calls}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "session", turns, nil, still{})
	}, 900, 700)
	tt.SetLocale("en")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	summaryDetail := "Review scope ×2"
	if !tt.HasText(summaryDetail) || tt.HasText("docs/") || tt.HasText("src/") {
		t.Fatalf("the tool's calls were not folded into a concise summary: %q", tt.Texts())
	}
	calls[0].Running, calls[0].Failed = false, true
	calls[0].Output = &Output{}
	calls[0].Load = func(apply func(*Output)) func() {
		loads++
		apply(&Output{Failure: failure})
		return nil
	}
	turns[0].Reply.Status, turns[0].Reply.Phase = Failed, PhaseNone
	s.NotifySession("session")
	tt.Frame()
	if rows := rowButtons(tt, i18n.In("en", "tool_summary_worked")); len(rows) != 1 || rows[0].Expanded || tt.HasText("src/") || tt.HasText(failure) || loads != 0 {
		t.Fatalf("the failed run did not keep the summary row folded: %q, %d detail loads", tt.Texts(), loads)
	}
	if err := tt.Click(summaryDetail); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("src/") || tt.HasText(failure) || loads != 0 {
		t.Fatalf("opening the summary row did not leave the call's result folded: %q, %d detail loads", tt.Texts(), loads)
	}
	clickRow(t, tt, "Review scope src/")
	tt.Frame()
	if !tt.HasText(failure) || tt.HasText("successful output") || loads != 1 {
		t.Fatalf("opening the failed call did not reveal just its result: %q, %d detail loads", tt.Texts(), loads)
	}
}

// A row listing the files its call touched opens onto their links, once
// each, without the aggregate preview or a Copy action; a failure still
// shows.
func TestToolRowPathList(t *testing.T) {
	s := New()
	var links []string
	s.OpenLink = func(_ *ui.Context, _, link string) bool { links = append(links, link); return true }
	calls := []Call{
		{ID: "find", Name: "find", Label: "Find files", Icon: "search", Output: &Output{Text: "aggregate", Paths: []string{"a/one.go", "a/two.go", "a/one.go"}}},
		{ID: "find2", Name: "find", Label: "Find more", Icon: "search", Output: &Output{Failure: "partial listing", Paths: []string{"b/three.go", "b/four.go"}, Notices: []string{"One folder was skipped"}}},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		s.tools(c, calls, false)
	}, 900, 600)
	tt.SetLocale("en")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	// Both calls start folded under one concise summary row; expanding it
	// reveals each call as a closed row of its own, the failure included.
	if err := tt.Click("Find files, Find more"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a, b := rowButtons(tt, "Find files"), rowButtons(tt, "Find more"); len(a) != 1 || len(b) != 1 || a[0].Expanded || b[0].Expanded {
		t.Fatalf("each call should be a closed row of its own: %q", tt.Texts())
	}
	if tt.HasText("a/one.go") || tt.HasText("aggregate") || tt.HasText("b/three.go") || tt.HasText("partial listing") {
		t.Fatalf("closed rows exposed their results: %q", tt.Texts())
	}
	clickRow(t, tt, "Find more")
	tt.Frame()
	if !tt.HasText("b/three.go") || !tt.HasText("partial listing") || !tt.HasText("One folder was skipped") || tt.HasText("Partial results") {
		t.Fatalf("opening a failed path list lost its details: %q", tt.Texts())
	}
	if err := tt.Click("Find files"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// A path row is a button labelled with its path.
	if len(rowButtons(tt, "a/one.go")) != 1 || len(rowButtons(tt, "a/two.go")) != 1 || tt.HasText("aggregate") {
		t.Fatalf("the path row: %q", tt.Texts())
	}
	if _, shown := tt.AccessByRole(ui.RoleButton, i18n.In("en", "tool_copy")); shown {
		t.Fatal("a path list offers a raw-result Copy action")
	}
	if err := tt.Click("a/two.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(links) != 1 || !strings.Contains(links[0], "a/two.go") {
		t.Fatalf("the path opened %q", links)
	}
	clickRow(t, tt, "Find more")
	tt.Frame()
	if tt.HasText("b/three.go") || tt.HasText("partial listing") || !tt.HasText("a/one.go") {
		t.Fatalf("closing a failed path list changed a neighboring result: %q", tt.Texts())
	}
}

// A command's row opens from the keyboard onto the last lines of its
// retained 100, which Show all reveals in place without a note of the
// lines left out; Copy takes the whole original output, and the keyboard
// closes the row again. Two calls of the tool fold into one row, which the
// keyboard opens first to reach each call's own.
func TestToolRowCommandKeyboard(t *testing.T) {
	var lines []string
	for i := range 130 {
		lines = append(lines, fmt.Sprintf("line %03d", i))
	}
	text := strings.Join(lines, "\n")
	s := New()
	calls := []Call{
		{ID: "cmd", Name: "command", Label: "Run", Icon: "square-terminal", Detail: "make", Code: true, Output: &Output{Text: text, Command: true}},
		{ID: "cmd2", Name: "command", Label: "Run", Icon: "square-terminal", Detail: "make test", Code: true, Output: &Output{Text: "ok", Command: true}},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		s.tools(c, calls, true)
	}, 900, 2400)
	tt.SetLocale("en")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	summaryRows := rowButtons(tt, i18n.In("en", "tool_summary_worked"))
	if len(summaryRows) != 1 || !summaryRows[0].Focused || !strings.Contains(summaryRows[0].Name, "×2") {
		t.Fatalf("Tab did not focus the summary row: %+v", summaryRows)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	before := tt.Texts()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	summaryRows = rowButtons(tt, i18n.In("en", "tool_summary_worked"))
	rows := rowButtons(tt, "Run")
	if len(summaryRows) != 1 || !summaryRows[0].Expanded || len(rows) != 2 || !rows[0].Focused || rows[1].Focused || !strings.HasSuffix(rows[0].Name, "make") {
		t.Fatalf("Tab did not move from the open summary row to its first call: summary=%+v rows=%+v", summaryRows, rows)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	shown, hidden := lastLines(text)
	if hidden != 30 {
		t.Fatalf("hidden %d lines, want 30", hidden)
	}
	copyLabel := i18n.In("en", "tool_copy")
	var added []string
	for _, s := range tt.Texts() {
		if !slices.Contains(before, s) && s != copyLabel {
			added = append(added, s)
		}
	}
	retained := strings.Split(shown, "\n")
	preview := strings.Join(retained[len(retained)-previewLines:], "\n")
	showAll := i18n.In("en", "output_show_all", "count", len(retained))
	if len(added) == 0 || added[0] != preview || slices.ContainsFunc(added[1:], func(s string) bool { return s != showAll }) {
		t.Fatalf("Enter opened %q, want the last %d lines and %q", added, previewLines, showAll)
	}
	if err := tt.Click(showAll); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if textCount(tt, shown) != 1 || textCount(tt, preview) != 0 || tt.HasText(i18n.In("en", "diff_more_lines", "count", 30)) {
		t.Fatalf("Show all did not reveal the retained 100 lines alone: %q", tt.Texts())
	}
	if err := tt.Click(i18n.In("en", "output_show_less")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if textCount(tt, preview) != 1 || textCount(tt, shown) != 0 {
		t.Fatalf("Show less did not return to the preview: %q", tt.Texts())
	}
	if rows := rowButtons(tt, "Run"); !rows[0].Expanded || rows[1].Expanded {
		t.Fatalf("the open row is not the focused one: %+v", rows)
	}
	b, ok := tt.AccessByRole(ui.RoleButton, copyLabel)
	if !ok {
		t.Fatal("no Copy action on the command's output")
	}
	tt.MoveTo(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	tt.Frame()
	if err := tt.Click(copyLabel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Clipboard() != text {
		t.Fatalf("Copy took %d bytes, want the original %d", len(tt.Clipboard()), len(text))
	}
	focus := func() {
		t.Helper()
		for range 8 {
			if rows := rowButtons(tt, "Run"); rows[0].Focused {
				return
			}
			tt.Key(ui.Shift, ui.KeyTab)
			tt.Frame()
		}
		t.Fatalf("Shift-Tab did not return to the row: %+v", rowButtons(tt, "Run"))
	}
	focus()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if textCount(tt, preview) != 0 {
		t.Fatalf("Space did not close the row: %q", tt.Texts())
	}
}

func TestPendingToolCopyYieldsToLaterCopy(t *testing.T) {
	s := New()
	var pending context.Context
	output := Output{Text: "Retained preview", Command: true, Copy: func(ctx context.Context) { pending = ctx }}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Children(func() {
			ui.Dynamic(func() { s.output(c, &output, false) })
			ui.Button("Copy newer text").OnClick(func() { s.copyText(c, "newer text") })
		})
	}, 900, 600)
	tt.SetLocale("en")
	tt.Frame()
	copyLabel := i18n.In("en", "tool_copy")
	button, ok := tt.AccessByRole(ui.RoleButton, copyLabel)
	if !ok {
		t.Fatal("retained output is missing its Copy action")
	}
	tt.MoveTo(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tt.Frame()
	if err := tt.Click(copyLabel); err != nil || pending == nil || pending.Err() != nil {
		t.Fatalf("asynchronous copy did not start: %v", err)
	}
	if err := tt.Click("Copy newer text"); err != nil {
		t.Fatal(err)
	}
	if pending.Err() == nil || tt.Clipboard() != "newer text" {
		t.Fatal("a newer copy left an older request able to overwrite the clipboard")
	}
}

// A settled turn's rows stay still, whatever their calls last reported.
func TestHistoryToolRowsStill(t *testing.T) {
	calls := []Call{runningCall("a", "read", "a.go", false), settledCall("b", "grep", "b.go", false, true)}
	turns := []Turn{{ID: "turn", User: "Inspect", Reply: Reply{Status: Completed, Blocks: []Block{{Kind: ToolsBlock, Calls: calls}, {Kind: TextBlock, Text: "Done"}}}}}
	completed := i18n.In("en", "turn_completed")
	expectSweeps(t, sweeps(t, turns, []string{completed}, "read, grep"), map[string]bool{"read, grep": false})
	lit := sweeps(t, turns, []string{completed, "read, grep"}, "a.go", "b.go")
	expectSweeps(t, lit, map[string]bool{"a.go": false, "b.go": false})
}

// While a run streams, its calls start, settle and fail on rows by tool:
// the read row, closed and showing its latest call, stays where it first
// appeared as later reads fold into it, a new tool's row joins below it,
// and the task's progress card keeps below the rows instead of splitting
// the run.
func TestStreamingToolRunKeepsItsPlace(t *testing.T) {
	read := func(id, path string) Call {
		return Call{ID: id, Name: "read_file", Label: "Read file", Icon: "file-text", Detail: path, Code: true, Output: &Output{Text: "out " + path}}
	}
	progress := Block{Kind: ProgressBlock, Steps: []Step{{Text: "Inspect", State: StepInProgress}, {Text: "Report"}}}
	a, b, c := read("a", "a.go"), read("b", "b.go"), read("c", "c.go")
	d := Call{ID: "d", Name: "command", Label: "Command", Detail: "make", Code: true}
	running := func(call Call) Call { call.Running, call.Output = true, nil; return call }
	awaiting := func(call Call) Call { call.AwaitingModel = true; return call }
	failed := func(call Call) Call { call.Failed, call.Error = true, "exit 2"; return call }
	steps := [][]Block{
		callBlocks(a, running(b)),
		append(callBlocks(a, awaiting(b)), progress),
		append(append(callBlocks(a, b), progress), callBlocks(running(c))...),
		append(append(callBlocks(a, b), progress), callBlocks(awaiting(c), failed(d))...),
	}
	plan := i18n.In("en", "task_progress")
	exploring := i18n.In("en", "tool_summary_exploring")
	working := i18n.In("en", "tool_summary_working")
	wantLabels := []string{exploring, exploring, exploring, working}
	wantDetails := []string{
		i18n.In("en", "tool_summary_read", "count", 2),
		i18n.In("en", "tool_summary_read", "count", 2),
		i18n.In("en", "tool_summary_read", "count", 3),
		i18n.In("en", "tool_summary_read", "count", 3) + i18n.In("en", "tool_summary_separator") + "Command",
	}
	s := New()
	turns := sweepTurn(ExecutingTool, steps[0]...)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill), st.Background(func() st.Color { return theme.Of(c).Background })).Children(func() { View(c, s, "session", turns, nil, still{}) })
	}, 900, 700)
	tt.SetLocale("en")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	var header, card ui.Rect
	for i, blocks := range steps {
		turns[0].Reply.Blocks = blocks
		s.NotifySession("session")
		tt.Frame()
		groups := rowButtons(tt, wantLabels[i]+" "+wantDetails[i])
		if len(groups) != 1 || groups[0].Expanded || !tt.HasText(wantDetails[i]) {
			t.Fatalf("step %d: want one closed summary row %q %q, got %+v: %q", i, wantLabels[i], wantDetails[i], groups, tt.Texts())
		}
		for _, hidden := range []string{"a.go", "b.go", "c.go", "make"} {
			if tt.HasText(hidden) {
				t.Fatalf("step %d: %q shows outside the closed summary row: %q", i, hidden, tt.Texts())
			}
		}
		if i == 0 {
			header = groups[0].Bounds
			continue
		}
		// Its position and height stay put as calls stream into the summary.
		if g := groups[0].Bounds; g.X != header.X || g.Y != header.Y || g.H != header.H {
			t.Fatalf("step %d: the summary row moved from %v to %v", i, header, g)
		}
		r, ok := tt.Find(plan)
		if !ok || r.Y <= header.Y+header.H {
			t.Fatalf("step %d: the progress card is not below the summary row: %q", i, tt.Texts())
		}
		if card.H == 0 {
			card = r
		} else if r != card {
			t.Fatalf("step %d: the progress card moved from %v to %v", i, card, r)
		}
	}
	flatRowsShot(t, tt, "streaming-closed")
	if err := tt.Click(wantDetails[len(wantDetails)-1]); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Read file"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Inside the open summary and read group, the read rows keep the run's
	// order, and the command's row follows them before the progress card.
	if texts := tt.Texts(); !inOrder(texts, "×3", "c.go", "a.go", "b.go", "c.go", "make", plan) || textCount(tt, "a.go") != 1 || textCount(tt, "b.go") != 1 {
		t.Fatalf("the reads are missing or out of order in the open row: %q", texts)
	}
	flatRowsShot(t, tt, "streaming-open")
}

// A call joining an open group comes in below the others, growing from
// nothing; while the system asks for less motion it is whole at once.
func TestToolJoiningOpenGroupEnters(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		calls := []Call{
			{ID: "a", Name: "read", Label: "Read file", Detail: "a.go", Code: true},
			{ID: "b", Name: "list", Label: "List dir", Detail: "b.go", Code: true},
		}
		s := New()
		count := ui.NewSignal(len(calls))
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			ui.DynamicOn(count.Get, func(n int) { s.tools(c, calls[:n], true) })
		}, 600, 400)
		tt.SetLocale("en")
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduce})
		tt.Frame()
		if err := tt.Click("Read file, List dir"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		before, _ := tt.Find("a.go")
		// d follows c, so the header repeats d and c.go names c's row alone.
		calls = append(calls, Call{ID: "c", Name: "grep", Label: "Search", Detail: "c.go", Code: true, Running: true},
			Call{ID: "d", Name: "command", Label: "Command", Detail: "d.go", Code: true, Running: true})
		count.Set(len(calls))
		tt.Frame()
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
		// AccessNamed returns the visible clip; Find returns the full layout box.
		midAccess, ok := tt.AccessNamed("c.go")
		mid := midAccess.Bounds
		if !ok {
			t.Fatal("joining tool has no accessible text")
		}
		if a, _ := tt.Find("a.go"); a != before {
			t.Fatalf("reduce %v: an earlier row moved from %v to %v", reduce, before, a)
		}
		// A real clip reveals part of the text before the whole line, not a
		// hidden row that switches on at the end of the animation.
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
		partial, ok := tt.AccessNamed("c.go")
		if !ok || !reduce && (partial.Bounds.H <= 0 || partial.Bounds.H >= before.H) {
			t.Fatalf("reduce %v: expected a visible entry, got %v (full height %v)", reduce, partial.Bounds, before.H)
		}
		tt.Advance(time.Second)
		tt.Frame()
		end, ok := tt.Find("c.go")
		if !ok || end.Y <= before.Y || end.H != before.H {
			t.Fatalf("reduce %v: the new call is not a whole row below the others at %v: %q", reduce, end, tt.Texts())
		}
		if growing := mid.H < end.H; growing == reduce {
			t.Fatalf("reduce %v: the new row was %v high during the entry and %v after it", reduce, mid.H, end.H)
		}
	}
}

// An open group is the transcript's own content, with no viewport of its
// own: it shows its latest rows, a run that grows keeps showing its newest,
// Show earlier adds earlier rows above them, and the wheel over the rows
// scrolls the transcript.
func TestToolGroupShowsLatestRowsWithoutInnerScroll(t *testing.T) {
	s := New()
	var calls []Call
	appendTool := func() {
		id := fmt.Sprintf("tool-%02d", len(calls)+1)
		calls = append(calls, Call{ID: id, Name: "read", Label: "Read file", Detail: id, Code: true})
	}
	for range 10 {
		appendTool()
	}
	count := ui.NewSignal(len(calls))
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.ScrollView().Key("transcript").Style(st.Size(st.Fill)).Children(func() {
			ui.DynamicOn(count.Get, func(n int) { s.tools(c, calls[:n], true) })
			ui.Box().Key("tail").Style(st.Height(600), st.Shrink(0))
		})
	}, 600, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.SetLocale("en")
	if err := tt.Click("Read file ×10"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	latest := func(stage string) {
		t.Helper()
		for i, call := range calls {
			if shown := tt.HasText(call.Detail); shown != (i >= len(calls)-shownRows) {
				t.Fatalf("%s: %q shown %v, want the latest %d rows: %q", stage, call.Detail, shown, shownRows, tt.Texts())
			}
		}
	}
	latest("open")
	appendTool()
	count.Set(len(calls))
	tt.Frame()
	latest("append")
	earlier := i18n.In("en", "tool_rows_earlier", "count", len(calls)-shownRows)
	if err := tt.Click(earlier); err != nil {
		t.Fatalf("no %q: %v; %q", earlier, err, tt.Texts())
	}
	tt.Frame()
	for _, call := range calls {
		if !tt.HasText(call.Detail) {
			t.Fatalf("Show earlier left %q out: %q", call.Detail, tt.Texts())
		}
	}
	if tt.HasText(earlier) {
		t.Fatalf("Show earlier stayed with nothing left to show: %q", tt.Texts())
	}
	row, _ := tt.Find("tool-05")
	tt.Scroll(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2}, 0, 120)
	if moved, _ := tt.Find("tool-05"); moved.Y >= row.Y {
		t.Fatalf("the wheel over the group did not scroll the transcript: %v then %v", row, moved)
	}
}

func TestToolGroupKeepsExpandedCallVisibleWhenAppending(t *testing.T) {
	s := New()
	var calls []Call
	appendRead := func(i int) {
		id := fmt.Sprintf("read-%02d", i)
		calls = append(calls, Call{ID: id, Name: "read", Label: "Read file", Detail: id + ".txt", Code: true, Output: &Output{Text: "read result"}})
	}
	for i := 1; i <= 10; i++ {
		appendRead(i)
	}
	count := ui.NewSignal(len(calls))
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(count.Get, func(n int) { s.tools(c, calls[:n], true) })
	}, 700, 640)
	tt.SetLocale("en")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if err := tt.Click("Read file ×10"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("read-08.txt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("read result") {
		t.Fatal("opening the call did not show its detail")
	}

	for i := 11; i <= 17; i++ {
		appendRead(i)
		count.Set(len(calls))
	}
	tt.Frame()
	if !tt.HasText("read-08.txt") || !tt.HasText("read result") {
		t.Fatalf("appending calls evicted the expanded row: %q", tt.Texts())
	}
	calls = append(calls, Call{ID: "search", Name: "search", Label: "Search files", Detail: "pattern"})
	tt.Frame()
	if !tt.HasText("read-08.txt") || !tt.HasText("read result") {
		t.Fatalf("creation of the subgroup hid the expanded row: %q", tt.Texts())
	}
}

func TestToolTableShowsAndCopiesRowsPastExpandedTextLimit(t *testing.T) {
	rows := make([][]string, expandedLines+1)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("row-%03d", i)}
	}
	output := &Output{Table: &Table{Columns: []string{"id"}, Rows: rows}}
	calls := []Call{{ID: "query", Name: "database_query", Label: "Query database", Output: output}}
	s := New()
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.ScrollView().Style(st.Size(st.Fill)).Children(func() { ui.Column().Style(st.Shrink(0)).Children(func() { s.tools(c, calls, true) }) })
	}, 600, 720)
	tt.SetLocale("en")
	if err := tt.Click("Query database"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(i18n.In("en", "output_show_all", "count", len(rows))); err != nil {
		t.Fatalf("show all table rows: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: 300, Y: 650}, 0, 100000)
	tt.Frame()
	if row, ok := tt.Find("row-400"); !ok || row.Y+row.H <= 0 || row.Y >= 720 {
		t.Fatalf("the last table row cannot be reached by scrolling: %+v, found %v", row, ok)
	}
	copyText := copyOf(output)
	if !strings.Contains(copyText, "row-000") || !strings.Contains(copyText, "row-400") {
		t.Fatal("copy omitted rows from the full table")
	}
}

func TestFailedCommandStaysFoldedAfterStop(t *testing.T) {
	const failure = "exit status 2"
	s := New()
	call := Call{ID: "command", Name: "run_command", Label: "Command", Detail: "make", Code: true, Standalone: true, Failed: true, Output: &Output{Failure: failure, Command: true}}
	turns := []Turn{{ID: "run", User: "Build", Reply: Reply{Blocks: []Block{{Kind: ToolsBlock, Calls: []Call{call}}}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		View(c, s, "session", turns, nil, still{})
	}, 900, 700)
	tt.SetLocale("en")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, status := range []RunStatus{Running, Stopping, Cancelled} {
		turns[0].Reply.Status = status
		s.NotifySession("session")
		tt.Frame()
		if !tt.HasText(call.Label) || !tt.HasText(call.Detail) || tt.HasText(failure) {
			t.Fatalf("status %d did not show just the command summary: %q", status, tt.Texts())
		}
	}
	if err := tt.Click(call.Label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(call.Detail) || !tt.HasText(failure) {
		t.Fatalf("opening the command lost its input or failure: %q", tt.Texts())
	}
}

// Expanding a tool group or one of its rows must settle its exact height on
// the click frame so hovering over the rows never causes the group or content
// below it to jump.
func TestToolGroupExpandNoHoverJitter(t *testing.T) {
	for _, count := range []int{2, 3, 4, 5, 6, 8} {
		for _, size := range []uint8{12, 14, 18} {
			t.Run(fmt.Sprintf("calls_%d_size_%d", count, size), func(t *testing.T) {
				s := New()
				calls := make([]Call, count)
				for i := range count {
					detail := fmt.Sprintf("dir-%02d", i+1)
					calls[i] = Call{
						ID:     detail,
						Name:   "list_directory",
						Label:  "List directory",
						Icon:   "folder",
						Detail: detail,
						Code:   true,
						Output: &Output{Text: "line1\nline2\nline3\nline4"},
					}
				}
				const marker = "below-group-marker"
				tt := ui.NewTester(func() {
					c := ui.Current()
					theme.Apply(c, "", theme.Dark)
					kit.SetPreferences(c, kit.Preferences{MessageTextSize: size})
					ui.Column().Style(st.Width(st.Fill), st.Gap(8)).Children(func() {
						ui.Dynamic(func() { s.tools(c, calls, false) })
						ui.Text(marker).Style(st.FontSize(float32(size)))
					})
				}, 700, 600)
				tt.SetLocale("en")
				tt.Frame()

				// Click the folded summary header to expand it (single frame after click).
				summaryDetail := i18n.In("en", "tool_summary_list", "count", count)
				if err := tt.Click(summaryDetail); err != nil {
					t.Fatal(err)
				}
				tt.Frame()

				afterExpand, ok := tt.Find(marker)
				if !ok {
					t.Fatalf("marker below group disappeared after expand: %q", tt.Texts())
				}
				firstVisible := fmt.Sprintf("dir-%02d", max(1, count-4))
				rowBox, ok := tt.Find(firstVisible)
				if !ok {
					t.Fatalf("expected row %q after expand: %q", firstVisible, tt.Texts())
				}

				// Move pointer over the expanded row and rebuild (simulating hover).
				tt.MoveTo(ui.Point{X: rowBox.X + rowBox.W/2, Y: rowBox.Y + rowBox.H/2})
				tt.Frame()
				afterHover, _ := tt.Find(marker)
				if afterHover != afterExpand {
					t.Fatalf("hover after group expand moved content below from %v to %v", afterExpand, afterHover)
				}

				// For short groups, opening and closing an inner row must also
				// settle its height on the click frame without shifting on hover.
				if count == 2 {
					if err := tt.Click("dir-01"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					afterRowOpen, _ := tt.Find(marker)
					if afterRowOpen.Y <= afterExpand.Y {
						t.Fatalf("expanding inner row did not push content below down: before=%v after=%v", afterExpand, afterRowOpen)
					}
					tt.MoveTo(ui.Point{X: afterRowOpen.X + 4, Y: afterRowOpen.Y + 4})
					tt.Frame()
					if afterRowHover, _ := tt.Find(marker); afterRowHover != afterRowOpen {
						t.Fatalf("hover after inner row expand moved content below from %v to %v", afterRowOpen, afterRowHover)
					}
					if err := tt.Click("dir-01"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					afterRowClose, _ := tt.Find(marker)
					if afterRowClose != afterExpand {
						t.Fatalf("collapsing inner row did not restore height immediately: got=%v want=%v", afterRowClose, afterExpand)
					}
					tt.MoveTo(ui.Point{X: rowBox.X + rowBox.W/2, Y: rowBox.Y + rowBox.H/2})
					tt.Frame()
					if afterCloseHover, _ := tt.Find(marker); afterCloseHover != afterExpand {
						t.Fatalf("hover after inner row collapse moved content below from %v to %v", afterExpand, afterCloseHover)
					}
				}
			})
		}
	}
}

func TestTreeToolGroupsAndScrollReveal(t *testing.T) {
	t.Run("homogeneous repeated calls collapse without count suffix or double nesting", func(t *testing.T) {
		s := New()
		calls := make([]Call, 5)
		for i := range calls {
			calls[i] = Call{
				ID: fmt.Sprintf("rc-%d", i), Name: "read_review_change", Label: "Read review change", Icon: "code",
				Output: &Output{Text: fmt.Sprintf("diff chunk %d", i)},
			}
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			s.tools(c, calls, false)
		}, 700, 500)
		tt.SetLocale("en")
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		summaryDetail := "Read review change ×5"
		if !tt.HasText(summaryDetail) || textCount(tt, "Read review change") != 0 {
			t.Fatalf("5 identical calls should collapse into a single summary row: %q", tt.Texts())
		}
		if err := tt.Click(summaryDetail); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := textCount(tt, "Read review change"); got != 5 {
			t.Fatalf("opening summary showed %d call rows (no double nesting), want 5: %q", got, tt.Texts())
		}
		clickRow(t, tt, "Read review change")
		tt.Frame()
		if !tt.HasText("diff chunk 4") {
			t.Fatalf("opening an individual call inside a collapsed group did not show its output: %q", tt.Texts())
		}
	})

	t.Run("all-bare identical calls stay a single row without count", func(t *testing.T) {
		s := New()
		calls := make([]Call, 4)
		for i := range calls {
			calls[i] = Call{ID: fmt.Sprintf("bare-%d", i), Name: "ping", Label: "Check status", Icon: "code"}
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			s.tools(c, calls, false)
		}, 700, 400)
		tt.SetLocale("en")
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		summaryDetail := "Check status ×4"
		if !tt.HasText(summaryDetail) || len(rowButtons(tt, i18n.In("en", "tool_summary_worked"))) != 1 {
			t.Fatalf("bare identical calls should render a single summary row: %q", tt.Texts())
		}
		// Opened, each call is a plain row: with nothing to show, none opens.
		if err := tt.Click(summaryDetail); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if textCount(tt, "Check status") != 4 || len(rowButtons(tt, "Check status")) != 0 {
			t.Fatalf("the summary row did not open onto its four plain calls: %q", tt.Texts())
		}
	})

	t.Run("same-tool calls fold into one row that keeps its warning", func(t *testing.T) {
		s := New()
		calls := []Call{
			{ID: "ls", Name: "list_dir", Label: "List directory", Icon: "folder", Output: &Output{Text: "dir"}},
			{ID: "r1", Name: "read_file", Label: "Read file", Icon: "file-text", Detail: "ARCHITECTURE.md", Code: true, Output: &Output{Text: "arch"}},
			{ID: "r2", Name: "read_file", Label: "Read file", Icon: "file-text", Detail: "go.mod", Code: true, Output: &Output{Text: "mod"}},
			{ID: "r3", Name: "read_file", Label: "Read file", Icon: "file-text", Detail: "missing.go", Code: true, Warning: true, Output: &Output{Failure: "not found", ToolFailure: true}},
			{ID: "cmd", Name: "run_command", Label: "Command", Icon: "square-terminal", Detail: "pwd && ls", Code: true, Output: &Output{Text: "/workspace\nREADME.md", Command: true}},
		}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			s.tools(c, calls, false)
		}, 700, 600)
		tt.SetLocale("en")
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		summaryDetail := "List directory, " + i18n.In("en", "tool_summary_read", "count", 3) + ", " + i18n.In("en", "tool_summary_command", "count", 1)
		if !tt.HasText(summaryDetail) || tt.HasText("ARCHITECTURE.md") || tt.HasText("go.mod") {
			t.Fatalf("the run did not fold into one concise summary row: %q", tt.Texts())
		}
		if err := tt.Click(summaryDetail); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		// Inside the open summary, the Read file calls fold into one row naming
		// the latest, the warning read, and counting three files; the other
		// tools keep rows of their own.
		if tt.HasText("ARCHITECTURE.md") || tt.HasText("go.mod") || !tt.HasText("×3") {
			t.Fatalf("same-tool calls did not fold into one row: %q", tt.Texts())
		}
		if !tt.HasText("missing.go") || !tt.HasText("List directory") || !tt.HasText("pwd && ls") {
			t.Fatalf("warning call or sibling tool was hidden: %q", tt.Texts())
		}
		branch := rowButtons(tt, "Read file")
		if len(branch) != 1 || branch[0].Expanded {
			t.Fatalf("expected one closed Read file row, got %+v", branch)
		}
		tt.ClickAt(ui.Point{X: branch[0].Bounds.X + branch[0].Bounds.W/2, Y: branch[0].Bounds.Y + branch[0].Bounds.H/2})
		tt.Frame()
		if !tt.HasText("ARCHITECTURE.md") || !tt.HasText("go.mod") || textCount(tt, "missing.go") != 2 || len(rowButtons(tt, "Read file")) != 4 {
			t.Fatalf("opening the Read file row did not reveal each of its calls: %q", tt.Texts())
		}
		if !inOrder(tt.Texts(), "List directory", "Read file", "ARCHITECTURE.md", "go.mod", "missing.go", "pwd && ls") {
			t.Fatalf("the rows are out of order: %q", tt.Texts())
		}
	})

	t.Run("expanding bottom command reveals full output in short and virtualized groups", func(t *testing.T) {
		const cmdOutput = "line-1\nline-2\nline-3\nline-4\nline-5-tail"
		// The commands fold into one summary row; 12 of them page their
		// earliest behind Show earlier (shownRows).
		for _, total := range []int{4, 12} {
			t.Run(fmt.Sprintf("rows_%d", total), func(t *testing.T) {
				s := New()
				calls := make([]Call, total)
				for i := range total - 1 {
					calls[i] = Call{
						ID: fmt.Sprintf("t-%d", i), Name: "run_command", Label: "Command", Icon: "square-terminal",
						Detail: fmt.Sprintf("step %d", i), Code: true,
						Output: &Output{Text: fmt.Sprintf("out %d", i), Command: true},
					}
				}
				var applyAsync func(*Output)
				calls[total-1] = Call{
					ID: "cmd-last", Name: "run_command", Label: "Command", Icon: "square-terminal",
					Detail: "pwd && ls", Code: true, DetailRevision: "rev-1", Output: &Output{},
					Load: func(apply func(*Output)) func() {
						applyAsync = apply
						return nil
					},
				}
				tt := ui.NewTester(func() {
					c := ui.Current()
					theme.Apply(c, "", theme.Dark)
					ui.Column().Style(st.Width(st.Fill)).Children(func() {
						s.tools(c, calls, false)
					})
				}, 700, 600)
				tt.SetLocale("en")
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.Frame()
				summaryDetail := i18n.In("en", "tool_summary_command", "count", total)
				if head := rowButtons(tt, i18n.In("en", "tool_summary_worked")); len(head) != 1 || !strings.Contains(head[0].Name, summaryDetail) {
					t.Fatalf("the commands did not fold into one summary row: %+v %q", head, tt.Texts())
				}
				if err := tt.Click(summaryDetail); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if applyAsync != nil {
					t.Fatal("opening the tool's row loaded a call's output")
				}
				if tt.HasText("step 0") != (total <= shownRows) {
					t.Fatalf("the earliest call should show only when the group fits %d rows: %q", shownRows, tt.Texts())
				}
				clickRow(t, tt, "Command")
				tt.Frame()
				if applyAsync == nil {
					t.Fatal("clicking the bottom command row did not start loading its output")
				}
				// Simulate async IPC returning the command output on a subsequent frame.
				applyAsync(&Output{Text: cmdOutput, Command: true})
				tt.Frame()
				tt.Frame()
				bounds, ok := tt.Find(cmdOutput)
				if !ok || bounds.H < 80 {
					t.Fatalf("expanded command output at bottom of %d-row group was clipped: found=%v bounds=%v texts=%q", total, ok, bounds, tt.Texts())
				}
			})
		}
	})
}
