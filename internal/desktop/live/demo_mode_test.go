package live

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	desktopplugins "github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/testplugin"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// packageCount writes a count in the composer metric's compact format.
func packageCount(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

func demoTPS(cv *viewmodel.Conversation) string {
	stats := demoStatistics(cv, "")
	if stats == nil || stats.Throughput == nil {
		return "—"
	}
	rate := stats.Throughput
	return fmt.Sprintf("%.1f tok/s", float64(rate.OutputTokens)*1_000_000/float64(rate.ElapsedUs))
}

// subagentTokens are the tokens the subagents of a demo conversation used
// beside the session's own: a quarter of the session's for one that ran to
// its end, half of that for one running or stopped, none for one queued.
func subagentTokens(cv *viewmodel.Conversation) int {
	shares := 0
	for _, turn := range cv.Turns {
		for _, block := range turn.Reply.Blocks {
			for _, child := range block.Children {
				switch child.Status {
				case conversation.ChildQueued:
				case conversation.ChildCompleted, conversation.ChildFailed, conversation.ChildContinued:
					shares += 2
				default:
					shares++
				}
			}
		}
	}
	return cv.Session.Usage.Tokens / 8 * shares
}

// The fixture-only demo presentation over a real Node on a new profile:
// the demo in place of the window's own conversations and the way
// back to them, with no command sent by anything done in the demo and
// nothing on screen that names it one. The Usage page's calls answer from
// the demo's ledger meanwhile and from the Node again after the way back,
// the page's watch moving over with the presentation.
func TestDemoMode(t *testing.T) {
	// The Node must outlive both language tours. The test runner bounds the
	// complete fixture; a separate Node deadline would disconnect it mid-tour.
	ctx := t.Context()
	profile := filepath.Join(t.TempDir(), "profile")
	owner, err := node.StartWithOptions(ctx, profile, node.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Stop(context.Background())
	var mu sync.Mutex
	var kinds []string
	var flying atomic.Int64
	controller := client.New(firstRunTransport{Transport: link.NewLocal(owner.ID(), owner.ID(), owner), mu: &mu, kinds: &kinds, flying: &flying})
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	statistics, err := testplugin.Install(ctx, controller, testplugin.Statistics())
	if err != nil {
		t.Fatal(err)
	}
	if statistics.Summary.Name != pluginStatisticsPackage {
		t.Fatalf("the demo recognizes %q, not the installed fixture %q", pluginStatisticsPackage, statistics.Summary.Name)
	}
	reference := packageReference(statistics.Summary)
	assembly := desktop.Harness()
	testassembly.RegisterTerminalFixture(&assembly)
	r, err := NewWithAssembly(ctx, controller, preferences.ForStartup(profile), assembly)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.App.NavOpen = true
	var asked atomic.Bool
	r.SetUpdate(func(func()) { asked.Store(true) })
	// Tall enough for the whole settings navigation.
	tester := ui.NewTesterWith(r.App.View, 1280, 1600, liveTesterOptions("SAILRY_SNAPSHOTS"))
	window := liveWindow{tester: tester, asked: &asked, flying: &flying}
	tester.SetLocale("en")
	liveTesterScale(tester, "SAILRY_SNAPSHOTS")
	catalog := i18n.New(assembly.Locales...)
	text := func(key string, args ...any) string { return catalog.In("en", key, args...) }
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(kinds)
	}
	settle := func() {
		// The demo's running conversations move in every frame, so a frame
		// here is the Tester's twenty: after the first, another is drawn only
		// for what the workers' answers asked for.
		for round := range 4 {
			r.workers.Wait()
			if round > 0 && !asked.Swap(false) {
				break
			}
			tester.Frame()
		}
		window.rest(200 * time.Millisecond)
		r.workers.Wait()
		tester.Frame()
	}
	// shot saves the frame at 2x in the dark theme to
	// $SAILRY_SNAPSHOTS/name.png, when set, and the context panel's also
	// in the light theme to name-light.png.
	shot := func(name string) {
		t.Helper()
		dir := os.Getenv("SAILRY_SNAPSHOTS")
		if dir == "" {
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		save := func(name string) {
			settle()
			file, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, tester.Image())
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		tester.SetScale(2)
		if strings.HasPrefix(name, "demo-context-panel") {
			save(name + "-light")
		}
		tester.SetDark(true)
		save(name)
		tester.SetDark(false)
		tester.SetScale(1)
		settle()
	}
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatalf("click %q: %v: %q", name, err, tester.Texts())
		}
		settle()
	}
	press := func(name string) {
		t.Helper()
		info, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no %q button: %q", name, tester.Texts())
		}
		tester.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
		settle()
	}
	// Developer launch modes have no controls in the application settings.
	experimental := func() {
		t.Helper()
		r.App.Settings.Open(settings.Experimental)
		r.App.Navigate(shell.SettingsPage)
		settle()
		for _, label := range []string{"Demo mode", "Test mode", "Run acceptance", "Conversation acceptance"} {
			if tester.HasText(label) {
				t.Fatalf("Experimental shows developer control %q", label)
			}
		}
	}
	// The fixture drives the internal presentation switch without adding a
	// runtime control or persisting a developer mode in the user profile.
	flip := func() {
		t.Helper()
		experimental()
		r.App.Settings.DemoMode = !r.App.Settings.DemoMode
		settle()
	}
	// marked reports a text, an accessible name, value or description (a
	// tooltip) or a placeholder on screen that names sample data, in either
	// language: the preview's tag, its notice and its approval toast, the
	// wording the preview's hints share, or the mode's own name.
	fragments := []string{"ui preview", "ui 预览", "sample data", "示例数据", "preview only", "(preview)", "no runtime data", "示例", "（预览）"}
	for _, locale := range []string{"en", "zh-CN"} {
		for _, key := range []string{"preview", "preview_notice", "approval_preview_result", "composer_compression_hint",
			"workspace_memory_only", "workspace_terminal_preview", "resource_browser_preview", "project_editor_preview", "directory_preview", "model_score_preview"} {
			fragments = append(fragments, strings.ToLower(i18n.In(locale, key)))
		}
	}
	marked := func() string {
		shown := tester.Texts()
		for _, info := range tester.AccessAll() {
			shown = append(shown, info.Name, info.Value, info.Description, info.Placeholder)
		}
		for _, s := range shown {
			lower := strings.ToLower(s)
			for _, fragment := range fragments {
				if strings.Contains(lower, fragment) {
					return s
				}
			}
		}
		return ""
	}
	// contextPanel is the composer's context meter, the core's, named by its
	// title and its state; contextPanelSection is the heading of the usage
	// its details list. pressPanel opens it and expands its details.
	contextPanelSection := map[string]string{"en": "Session usage", "zh-CN": "会话用量"}
	contextPanel := func(locale string) (ui.AccessInfo, bool) {
		prefix := i18n.In(locale, "meter_title") + " · "
		for _, info := range tester.AccessAll() {
			if info.Role == ui.RoleButton && strings.HasPrefix(info.Name, prefix) && info.Bounds.Y > shell.HeaderHeight {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}
	pressContextButton := func(at ui.AccessInfo) {
		tester.ClickAt(at.Bounds.X+at.Bounds.W/2, at.Bounds.Y+at.Bounds.H/2)
		for range 4 {
			tester.Advance(250 * time.Millisecond)
			tester.Frame()
		}
	}
	pressPanel := func(locale string, at ui.AccessInfo) {
		pressContextButton(at)
		if details, ok := tester.Access(i18n.In(locale, "meter_show_details")); ok {
			pressContextButton(details)
		}
	}
	// tour opens every demo conversation in the window's language and, on
	// each, the mode menu, the permission menu, the model picker, the session
	// overview, the statistics package's panel and figures and the panel
	// tabs the demo offers, and fails on anything that names sample data.
	tour := func(t *testing.T, locale string) {
		in := func(key string) string { return i18n.In(locale, key) }
		// A frame of the whole window is costly to draw in software and the
		// running conversations ask for one each tick, so the tour draws
		// few, in a window no taller than it needs, and lets time pass only
		// where something has to open.
		step := func() {
			r.workers.Wait()
			tester.Frame()
		}
		// after follows a press or a key, which drew its own frames: another
		// is drawn only for what the Runtime has asked for since.
		after := func() {
			r.workers.Wait()
			if asked.Swap(false) {
				tester.Frame()
			}
		}
		// The theme's animated effects change no text.
		effects := r.App.Effects
		r.App.Effects = false
		tester.SetSize(1280, 800)
		defer func() {
			r.App.Effects = effects
			tester.SetSize(1280, 1600)
		}()
		check := func(id, where string) {
			t.Helper()
			if shown := marked(); shown != "" {
				t.Errorf("%s, %s: the demo is named on screen: %q", id, where, shown)
			}
		}
		shows := func(s string) bool { return tester.HasText(s) || slices.Contains(tester.Texts(), s) }
		// await lets time pass until expect shows ("" for whatever opens)
		// and checks what did.
		await := func(id, where, expect string) {
			t.Helper()
			after()
			for range 8 {
				if expect == "" || shows(expect) {
					break
				}
				tester.Advance(50 * time.Millisecond)
				step()
			}
			if expect != "" && !shows(expect) {
				t.Errorf("%s: the %s does not show %q: %q", id, where, expect, tester.Texts())
			}
			check(id, where)
		}
		// open presses the first button found by name, checks what it opened
		// and closes it. then names a button of what opened to press as
		// well, and the text that shows.
		open := func(id, where, expect string, match func(name string) bool, then ...string) bool {
			t.Helper()
			for _, info := range tester.AccessAll() {
				if info.Role != ui.RoleButton && info.Role != ui.RoleMenuButton && info.Role != ui.RolePopUpButton || !match(info.Name) {
					continue
				}
				tester.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
				await(id, where, expect)
				if len(then) == 2 {
					if inner, ok := tester.AccessByRole(ui.RoleButton, then[0]); ok {
						tester.ClickAt(inner.Bounds.X+inner.Bounds.W/2, inner.Bounds.Y+inner.Bounds.H/2)
						await(id, where+" list", then[1])
					} else {
						t.Errorf("%s: the %s has no %q button", id, where, then[0])
					}
				}
				tester.Key(0, ui.KeyEscape)
				after()
				return true
			}
			return false
		}
		named := func(keys ...string) func(string) bool {
			return func(name string) bool {
				return slices.ContainsFunc(keys, func(key string) bool { return name == in(key) })
			}
		}
		// until draws frames until cond holds: a package's view is mounted
		// and publishes over a few.
		until := func(cond func() bool) bool {
			for range 40 {
				if cond() {
					return true
				}
				tester.Advance(16 * time.Millisecond)
				step()
			}
			return cond()
		}
		demo := r.App.Data
		list := slices.Clone(demo.Unassigned)
		for _, pr := range demo.Projects {
			list = append(list, pr.Conversations...)
		}
		if len(list) < 11 {
			t.Fatalf("the demo has %d conversations", len(list))
		}
		r.App.Navigate(shell.ConversationPage)
		step()
		for _, cv := range list {
			// A row past its group's first five is behind Show more: it opens
			// as its row would, with a tab, since a bare selection has none
			// and the band shows only the other tabs.
			if tester.Click(cv.Title) != nil || r.App.Sidebar.Selected != cv.ID {
				r.App.OpenConversation(cv.ID)
			}
			step()
			if !tester.HasText(cv.Title) {
				t.Errorf("%s is not shown: %q", cv.ID, tester.Texts())
			}
			check(cv.ID, "transcript")
			composed := !cv.Session.ReadOnly
			if got := open(cv.ID, "mode menu", in("composer_mode_plan_description"), named("composer_mode_code", "composer_mode_plan", "composer_mode_flagship")); got != composed {
				t.Errorf("%s: mode menu %v, composer %v", cv.ID, got, composed)
			}
			if got := open(cv.ID, "permission menu", in("composer_permission_full_description"), named("composer_permission_ask", "composer_permission_project", "composer_permission_full")); got != composed {
				t.Errorf("%s: permission menu %v, composer %v", cv.ID, got, composed)
			}
			if got := open(cv.ID, "model picker", in("composer_effort"), func(name string) bool {
				return strings.HasPrefix(name, in("composer_model_settings")+": "+preview.DemoModel)
			}, preview.DemoModel, "DeepSeek V4.1"); got != composed {
				t.Errorf("%s: model picker %v, composer %v", cv.ID, got, composed)
			}
			if !open(cv.ID, "overview", "", named("chat_assets_title")) {
				t.Errorf("%s: no session overview button", cv.ID)
			}
			// A demo conversation has the core's context meter as a session
			// has, and beside a composer the statistics package's figures of
			// the conversation's own usage, the speed to one decimal as the
			// package writes it. The first conversation's meter details and
			// a figure's card are opened.
			if !until(func() bool { _, ok := contextPanel(locale); return ok || !composed }) {
				t.Errorf("%s: the composer has no context meter: %q", cv.ID, tester.Texts())
			} else if cv == list[0] && composed {
				at, _ := contextPanel(locale)
				pressPanel(locale, at)
				await(cv.ID, "context panel", contextPanelSection[locale])
				if os.Getenv("SAILRY_SNAPSHOTS") != "" {
					// The panel has opened all the way in the picture.
					tester.Advance(time.Second)
					step()
					shot("demo-context-panel-" + locale)
				}
				if opened, _ := contextPanel(locale); !opened.Expanded || opened.Disabled {
					t.Errorf("%s: the context panel button is expanded %v, disabled %v", cv.ID, opened.Expanded, opened.Disabled)
				}
				tester.Key(0, ui.KeyEscape)
				step()
			}
			if usage := cv.Session.Usage; composed && usage != nil {
				speed := demoTPS(cv)
				tokens := packageCount(usage.Tokens + subagentTokens(cv))
				if !until(func() bool { return shows(tokens) && shows(speed) }) {
					t.Errorf("%s: the context bar lacks the figures %s and %s: %q", cv.ID, tokens, speed, tester.Texts())
				} else if cv == list[0] {
					at, _ := tester.Find(speed)
					tester.Move(at.X+at.W/2, at.Y+at.H/2)
					tester.Advance(time.Second)
					await(cv.ID, "speed card", "600.0 ms")
					tester.Move(0, 0)
					step()
				}
			}
			// The context meter's tooltip is its name: the first
			// conversation's is hovered open.
			if composed && cv == list[0] {
				if meter, ok := contextPanel(locale); !ok {
					t.Errorf("%s: no context meter", cv.ID)
				} else {
					tester.Move(meter.Bounds.X+meter.Bounds.W/2, meter.Bounds.Y+meter.Bounds.H/2)
					tester.Advance(time.Second)
					step()
					check(cv.ID, "context meter tooltip")
					tester.Move(0, 0)
					step()
				}
			}
			r.App.PanelOpen = true
			for _, kind := range []panel.Kind{panel.Files, panel.Changes, panel.History, panel.Documents} {
				r.App.Panel.Open(kind)
				step()
				check(cv.ID, "panel "+string(kind))
			}
			r.App.PanelOpen = false
			step()
		}
	}
	// The Usage page: the host a page of the statistics package is mounted
	// with, as far as usage goes, and what the page asks it. The switch
	// tells the plugin pages each time it is flipped.
	var page *desktopplugins.Host
	defer func() {
		if page != nil {
			_ = page.Close()
		}
	}()
	sdk := map[string]desktopplugins.HostOperation{}
	ask := func(name string, arguments ...string) (any, error) {
		operation := sdk[name]
		if operation == nil {
			return nil, fmt.Errorf("the SDK has no %s", name)
		}
		raw := make([]json.RawMessage, len(arguments))
		for i, argument := range arguments {
			raw[i] = json.RawMessage(argument)
		}
		body, err := operation(ctx, raw)
		if err != nil {
			return nil, err
		}
		var value any
		return value, json.Unmarshal(body, &value)
	}
	// bind takes the SDK of a page's host, as the page's script does.
	bind := func(host *desktopplugins.Host) error {
		modules, err := host.Modules()
		if err != nil {
			return err
		}
		clear(sdk)
		for _, module := range modules {
			if module.Name != "sailry/sdk" {
				continue
			}
			for _, export := range module.Exports {
				if sdk[export.Name] = export.Sync; export.Sync == nil {
					sdk[export.Name] = export.Async
				}
			}
		}
		return nil
	}
	at := func(value any, path ...string) any {
		for _, key := range path {
			object, _ := value.(map[string]any)
			value = object[key]
		}
		return value
	}
	quote := func(text string) string { return strconv.Quote(text) }
	type usageAnswer struct {
		value any
		err   error
	}
	waiting := make(chan usageAnswer, 1)
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).UnixMilli()
	month := fmt.Sprintf(`{"start_ms":"%d","end_ms":"%d","utc_offset_minutes":0,"dimension":"model","projects":[],"worktrees":[],"providers":[],"models":[],"before":null}`, day-30*86400000, day)
	changes := 0
	if changed := r.App.Hooks.DemoChanged; changed == nil {
		t.Fatal("the plugin pages do not follow the Demo mode switch")
	} else {
		r.App.Hooks.DemoChanged = func() { changes++; changed() }
	}
	settle()
	if tester.HasText(text("close")) {
		click(text("close"))
	}

	// The window's own state: an unsent draft with text in it.
	draft := r.App.Sidebar.Selected
	if !strings.HasPrefix(draft, "draft/") || r.App.Demo() {
		t.Fatalf("a new profile opened on %q, demo %v", draft, r.App.Demo())
	}
	click(text("composer"))
	tester.Type("keep this draft")
	settle()
	if got := r.App.Composer(draft).Draft; got != "keep this draft" {
		t.Fatalf("typing did not reach the draft: %q", got)
	}

	// A sample usage as the statistics a session records, which the
	// statistics package reads over a demo conversation.
	t.Run("statistics", func(t *testing.T) {
		if demoStatistics(&viewmodel.Conversation{}, "sample-model") != nil {
			t.Error("a conversation without usage has statistics")
		}
		tools := func(names ...string) conversation.Block {
			block := conversation.Block{Kind: conversation.ToolsBlock}
			for _, name := range names {
				block.Calls = append(block.Calls, conversation.Call{Name: name})
			}
			return block
		}
		sent := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
		view := &viewmodel.Conversation{ID: "sample", Session: conversation.Session{
			Usage: &conversation.Usage{Tokens: 48200, Speed: 71.4, Cost: 0.0312, Cached: 36400, Turns: 2, Context: 0.24, Window: 200000},
		}, Turns: []conversation.Turn{
			{ID: "1", Sent: sent, Reply: conversation.Reply{Elapsed: 40 * time.Second, Blocks: []conversation.Block{
				tools("read", "read", "command"), {Kind: conversation.TextBlock}}}},
			{ID: "2", Sent: sent.Add(time.Minute), Compaction: &conversation.Compaction{State: conversation.Compacted, Elapsed: 6 * time.Second}},
			{ID: "3", Sent: sent.Add(2 * time.Minute), Compaction: &conversation.Compaction{State: conversation.CompactionFailed, Cause: "the summary did not fit"}},
			{ID: "4", Sent: sent.Add(3 * time.Minute), Compaction: &conversation.Compaction{State: conversation.CompactionUnneeded}},
			{ID: "5", Sent: sent.Add(4 * time.Minute), Reply: conversation.Reply{Elapsed: 70 * time.Second, Blocks: []conversation.Block{
				tools("read"),
				{Kind: conversation.ChildrenBlock, Children: []conversation.Child{
					{ID: "a", Status: conversation.ChildRunning}, {ID: "b", Status: conversation.ChildCompleted}, {ID: "c", Status: conversation.ChildQueued}}},
			}}},
		}}
		got := demoStatistics(view, "sample-model")
		observed := got.Observations
		if got.Turns != 2 || got.Responses != 2 || got.Usage == nil || got.Usage.Input != 42175 || got.Usage.Output != 6025 ||
			got.Usage.CachedInput != 36400 || got.Usage.Reasoning != 1807 || observed.CacheRead == nil || *observed.CacheRead != 36400 ||
			observed.Reasoning == nil || *observed.Reasoning != 1807 || observed.Calls != 2 || observed.Replies != 1 {
			t.Errorf("the tokens are recorded as %+v, %+v", got, got.Usage)
		}
		if got.Cost == nil || got.Cost.UsdMicros != 31200 || got.Cost.Responses != 2 {
			t.Errorf("the cost is recorded as %+v", got.Cost)
		}
		if generation := got.Generation; generation == nil || generation.OutputTokens != 6025 || generation.Responses != 2 ||
			math.Abs(float64(generation.OutputTokens)*1_000_000/float64(generation.ElapsedUs)-71.4) > 0.001 {
			t.Errorf("the speed is recorded as %+v", generation)
		}
		if total := got.Throughput; total == nil || total.OutputTokens != 6025 || total.Responses != 2 ||
			got.Generation == nil || total.ElapsedUs != got.Generation.ElapsedUs+1_200_000 {
			t.Errorf("the throughput is recorded as %+v", total)
		}
		// The context, the model it was measured with and the model's budget:
		// compaction at four fifths of the window.
		if got.ContextTokens == nil || *got.ContextTokens != 48000 || got.ContextLimit == nil || *got.ContextLimit != 200000 ||
			got.ContextModel == nil || *got.ContextModel != "sample-model" {
			t.Errorf("the context is recorded as %v of %v", got.ContextTokens, got.ContextLimit)
		}
		if budget := got.Budget; budget == nil || budget.Model != "sample-model" || budget.ContextLimit != 200000 ||
			budget.TriggerTokens != 160000 || budget.OutputReserve != 32000 {
			t.Errorf("the compaction budget is recorded as %+v", budget)
		}
		// One request a replying turn, in the transcript's order, growing to
		// the context used; each request's categories add up to its tokens
		// and its cached input is within its input.
		if len(observed.Recent) != 2 || observed.Recent[0].Turn != demoTurnID("1") || observed.Recent[1].Turn != demoTurnID("5") ||
			observed.Recent[0].Turn == observed.Recent[1].Turn || observed.Recent[1].TimestampMs != sent.Add(4*time.Minute).UnixMilli() {
			t.Fatalf("the requests are recorded as %+v", observed.Recent)
		}
		composed := map[protocol.ConversationObservationCategoryKind]uint64{}
		for index, request := range observed.Recent {
			attempt := request.Attempts[0]
			var parts uint64
			for _, category := range attempt.Categories {
				parts += *category.Tokens
				composed[category.Kind] += *category.Tokens
			}
			whole := attempt.Usage.Input + attempt.Usage.Output
			if request.TurnIndex == nil || *request.TurnIndex != uint64(index+1) || request.Model != "sample-model" || !attempt.CompleteContext ||
				parts != whole || whole != []uint64{32000, 48000}[index] || attempt.Usage.CachedInput > attempt.Usage.Input ||
				attempt.Usage.Reasoning > attempt.Usage.Output || *attempt.FirstTokenUs >= *attempt.ElapsedUs {
				t.Errorf("request %d is recorded as %+v, usage %+v, categories adding up to %d", index, request, attempt.Usage, parts)
			}
		}
		// A row a kind, as the Node records them. The first request has no
		// earlier reply to carry; both carry tool results, the transcript's
		// calls so far.
		first, last := observed.Recent[0].Attempts[0].Categories, observed.Recent[1].Attempts[0].Categories
		if len(first) != 7 || len(last) != 7 || first[5].Kind != protocol.ConversationObservationCategoryKindAssistant ||
			*first[5].Tokens != 0 || *last[5].Tokens == 0 || *first[6].Items != 3 || *last[6].Items != 4 {
			t.Errorf("the categories are recorded as %+v, then %+v", first, last)
		}
		for _, category := range observed.Composition {
			if *category.Tokens != composed[category.Kind] {
				t.Errorf("the composition counts %d tokens of %s, the requests %d", *category.Tokens, category.Kind, composed[category.Kind])
			}
		}
		if len(observed.Composition) != 7 {
			t.Errorf("the composition is recorded as %+v", observed.Composition)
		}
		// The time to the first token, and the phases, which add up to the
		// active time: no less than the replies and the compaction took.
		latency, phases := observed.Latency, observed.Phases
		if got.FirstTokenUs == nil || *got.FirstTokenUs != 600_000 || *latency.FirstTokenUs != 600_000 || *latency.ResponseUs != 240_000 ||
			*latency.ElapsedUs != 600_000+got.Generation.ElapsedUs/2 {
			t.Errorf("the latency is recorded as %+v, first token %v", latency, got.FirstTokenUs)
		}
		if *phases.WaitingUs != 1_200_000 || *phases.OutputUs != got.Generation.ElapsedUs || *phases.ToolsUs != 4*1_600_000 ||
			*phases.ActiveUs != 116_000_000 || *phases.WaitingUs+*phases.OutputUs+*phases.ToolsUs+*phases.OtherUs != *phases.ActiveUs {
			t.Errorf("the phases are recorded as active %d: waiting %d, output %d, tools %d, other %d",
				*phases.ActiveUs, *phases.WaitingUs, *phases.OutputUs, *phases.ToolsUs, *phases.OtherUs)
		}
		// The tool calls by name; the subagents, the queued one without a
		// share, at the session's price; the compactions that wrote a summary
		// and the last one that ran, which failed.
		if len(observed.Tools) != 2 || observed.Tools["read"] != 3 || observed.Tools["command"] != 1 {
			t.Errorf("the tool calls are recorded as %v", observed.Tools)
		}
		delegated := got.Delegated
		if observed.Children != 3 || delegated.Responses != 3 || delegated.Tokens == nil || delegated.Tokens.Input+delegated.Tokens.Output != 18075 ||
			delegated.Tokens.CachedInput > delegated.Tokens.Input || delegated.Cost == nil || delegated.Cost.UsdMicros != 11700 ||
			delegated.Cost.Responses != 3 || delegated.Generation == nil || delegated.Generation.OutputTokens != delegated.Tokens.Output {
			t.Errorf("the subagents are recorded as %d: %+v, tokens %+v, cost %+v", observed.Children, delegated, delegated.Tokens, delegated.Cost)
		}
		failure, _ := got.LastCompaction.Outcome.Data.(*protocol.ConversationCompactionFailure)
		if observed.Compactions != 1 || got.LastCompaction.Turn != demoTurnID("3") || got.LastCompaction.TurnSequence != 3 ||
			got.LastCompaction.Outcome.Kind != "failed" || failure == nil || failure.Cause == nil || *failure.Cause != "the summary did not fit" {
			t.Errorf("the compactions are recorded as %d, the last %+v", observed.Compactions, got.LastCompaction)
		}
		// The same conversation always records the same.
		if again := demoStatistics(view, "sample-model"); !reflect.DeepEqual(got, again) {
			t.Error("the statistics of a conversation differ from one reading to the next")
		}

		// A conversation without subagents delegated nothing; more cached
		// than input is all of the input; without a speed, a window or a
		// model none of what follows from them is recorded.
		bare := demoStatistics(&viewmodel.Conversation{Session: conversation.Session{Usage: &conversation.Usage{Tokens: 800, Cached: 5000}}}, "")
		if bare.Usage.Input != 700 || bare.Usage.CachedInput != 700 || bare.Generation != nil || bare.Throughput != nil || bare.ContextTokens != nil || bare.ContextLimit != nil ||
			bare.Budget != nil || bare.ContextModel != nil || bare.LastCompaction != nil || bare.FirstTokenUs != nil ||
			len(bare.Observations.Recent) != 0 || bare.Observations.Children != 0 || bare.Delegated.Tokens != nil || bare.Delegated.Cost != nil {
			t.Errorf("a bare usage is recorded as %+v, %+v", bare, bare.Usage)
		}
		body, err := demoComposer(&viewmodel.Conversation{ID: "sample", Session: conversation.Session{Usage: &conversation.Usage{Tokens: 800, Window: 1000}}}, "sample-model", true)
		limit, _ := body["context_limit"].(*uint32)
		selected, _ := body["model"].(*string)
		if err != nil || body["session"] != nil || body["connected"] != true || body["has_messages"] != false || body["sidebar"] != true ||
			body["statistics"] == nil || limit == nil || *limit != 1000 || selected == nil || *selected != "sample-model" {
			t.Errorf("the composer state of a demo conversation is %v, %v", body, err)
		}
		// The tool calls are the transcript's, by name; a question or a plan
		// review is none.
		counted := demoTools([]conversation.Turn{
			{Reply: conversation.Reply{Blocks: []conversation.Block{{Kind: conversation.ToolsBlock, Calls: []conversation.Call{
				{Name: "read"}, {Name: "read"}, {Name: "command"}, {Name: "plan_review", Terminal: true}, {}}}}}},
			{Reply: conversation.Reply{Blocks: []conversation.Block{{Kind: conversation.TextBlock}, {Kind: conversation.ToolsBlock, Calls: []conversation.Call{{Name: "read"}}}}}},
		})
		if len(counted) != 2 || counted["read"] != 3 || counted["command"] != 1 {
			t.Errorf("the transcript's tool calls are counted as %v", counted)
		}
	})

	t.Run("settings", func(t *testing.T) {
		// About ends the navigation and Experimental comes before it.
		system := settings.Groups[len(settings.Groups)-1].Items
		if n := len(system); system[n-1].Section != settings.About || system[n-2].Section != settings.Experimental {
			t.Fatalf("the last group ends with %q, %q", system[n-2].Section, system[n-1].Section)
		}
		experimental()
		if r.App.Settings.DemoMode || r.App.Demo() {
			t.Fatal("Demo mode is on in a new profile")
		}
		about, ok := tester.AccessByRole(ui.RoleButton, text("settings_about"))
		entry, listed := tester.AccessByRole(ui.RoleButton, text("settings_experimental"))
		if !ok || !listed {
			t.Fatalf("the navigation lacks About (%v) or Experimental (%v): %q", ok, listed, tester.Texts())
		}
		for _, info := range tester.AccessAll() {
			if info.Role != ui.RoleButton || info.Bounds.X != about.Bounds.X || info.Bounds.W != about.Bounds.W || info.Name == about.Name {
				continue
			}
			if info.Bounds.Y > about.Bounds.Y {
				t.Errorf("%q comes after About in the navigation", info.Name)
			}
			if info.Bounds.Y > entry.Bounds.Y && info.Bounds.Y < about.Bounds.Y {
				t.Errorf("%q comes between Experimental and About", info.Name)
			}
		}
		// The performance indicator moved here from General.
		if _, ok := tester.AccessByRole(ui.RoleSwitch, text("settings_sidebar_metrics")); !ok {
			t.Errorf("Experimental has no performance indicator switch: %q", tester.Texts())
		}
		r.App.Settings.Open(settings.General)
		settle()
		if _, ok := tester.AccessByRole(ui.RoleSwitch, text("settings_sidebar_metrics")); ok {
			t.Error("General still has the performance indicator switch")
		}
		if _, ok := tester.AccessByRole(ui.RoleSwitch, "Demo mode"); ok {
			t.Error("General has the Demo mode switch")
		}
	})

	t.Run("demo", func(t *testing.T) {
		// Demo mounts reuse the bundle read by the live draft's composer.
		r.App.Navigate(shell.ConversationPage)
		var liveMount *pluginMountedView
		for range 8 {
			settle()
			for key, mounted := range r.pluginViews.mounts {
				if key.name == reference.Name && key.role == "contribution" && key.scope.presentation == draft {
					liveMount = mounted
					break
				}
			}
			if liveMount != nil && (liveMount.mounted != nil || liveMount.failure != nil) {
				break
			}
		}
		if liveMount == nil || liveMount.bundle == nil || liveMount.mounted == nil || liveMount.failure != nil {
			t.Fatalf("statistics fixture did not mount on the live draft: %+v", liveMount)
		}
		visited := len(sent())
		flip()
		if !r.App.Settings.DemoMode || !r.App.Demo() || r.Preferences.Data.DemoMode {
			t.Fatalf("the fixture presentation: setting %v, window %v, preference %v", r.App.Settings.DemoMode, r.App.Demo(), r.Preferences.Data.DemoMode)
		}
		// Settings stay the profile's own: its providers do not list the
		// demo's.
		r.App.Settings.Open(settings.Providers)
		settle()
		if tester.HasText(preview.DemoModel) || !tester.HasText(text("provider_empty_live")) {
			t.Errorf("the providers' settings list the demo's provider: %q", tester.Texts())
		}
		r.App.Navigate(shell.ConversationPage)
		settle()

		// The sidebar and the transcript are the demo's, opened on its first
		// conversation, in the place of the window's own.
		demo := r.App.Data
		cv := demo.Find(preview.DemoStart)
		if cv == nil || r.App.Sidebar.Selected != preview.DemoStart || demo.Find(draft) != nil {
			t.Fatalf("the demo is not on the window: selected %q", r.App.Sidebar.Selected)
		}
		for _, want := range []string{cv.Title, "harbor-api", "lumen-web", demo.Find("lumen-web/metrics").Title, cv.Turns[len(cv.Turns)-1].User} {
			if !tester.HasText(want) {
				t.Errorf("the demo does not show %q: %q", want, tester.Texts())
			}
		}
		// The model is the demo's wherever the composer names it.
		model := text("composer_model_settings") + ": " + preview.DemoModel
		if preview.DemoModel != "DeepSeek V4.1 Pro" || !slices.ContainsFunc(tester.AccessAll(), func(info ui.AccessInfo) bool {
			return info.Role == ui.RoleButton && strings.HasPrefix(info.Name, model)
		}) {
			t.Errorf("the composer's model button does not read %q", model)
		}
		if send, ok := tester.AccessByRole(ui.RoleButton, text("composer_select_model")); ok {
			t.Errorf("the demo's composer has no model: %+v", send)
		}
		if shown := marked(); shown != "" {
			t.Errorf("the demo is named on screen: %q", shown)
		}
		// The context bar's figures are the statistics package's, of the
		// conversation's own usage: tokens, speed, cost, cache rate and
		// turns, each with its rows on hover. The header has the package's
		// context panel, which opens on the same usage. Nothing of it was
		// asked of the Node: the package's view is the one the draft's
		// composer already mounted.
		usage := cv.Session.Usage
		// The conversation's subagents have a share of their own, which the
		// tokens and the cost count in, at the session's price.
		delegated := subagentTokens(cv)
		micros := int(math.Round(usage.Cost * 1_000_000))
		// The package writes whole cents.
		price := func(micros int) string { return fmt.Sprintf("%d.%02d", micros/1_000_000, micros/10_000%100) }
		input, share := usage.Tokens-usage.Tokens/demoOutputShare, micros*delegated/usage.Tokens
		if delegated != 18075 || price(micros) != "0.03" || price(share) != "0.01" || price(micros+share) != "0.04" {
			t.Fatalf("the subagents of the demo's first conversation have %d tokens at $%s", delegated, price(share))
		}
		figures := []string{packageCount(usage.Tokens + delegated), demoTPS(cv), price(micros + share),
			fmt.Sprintf("%.0f%%", 100*float64(usage.Cached)/float64(input))}
		checkMissing := func(figure string) bool { return !tester.HasText(figure) }
		// The statistics package publishes when its contribution mounts. Draw
		// the frames requested by that work without advancing demo playback.
		for range 8 {
			if !slices.ContainsFunc(figures, checkMissing) {
				break
			}
			r.workers.Wait()
			if !asked.Swap(false) {
				break
			}
			tester.Frame()
		}
		for _, figure := range figures {
			if checkMissing(figure) {
				for key, mount := range r.pluginViews.mounts {
					if key.name == pluginStatisticsPackage && key.scope.presentation == pluginDemoPresentation+cv.ID && mount.failure != nil {
						t.Fatalf("the statistics plugin failed to mount for %s: %v", cv.ID, mount.failure)
					}
				}
				t.Fatalf("the context bar lacks the figure %s of %q: %q", figure, figures, tester.Texts())
			}
		}
		shot("demo-figures")
		hover := func(figure string, rows ...string) {
			t.Helper()
			at, _ := tester.Find(figure)
			tester.Move(at.X+at.W/2, at.Y+at.H/2)
			tester.Advance(time.Second)
			settle()
			for _, row := range rows {
				if !tester.HasText(row) {
					t.Errorf("the card of %s lacks %q: %q", figure, row, tester.Texts())
				}
			}
			if shown := marked(); shown != "" {
				t.Errorf("the card of %s names the demo: %q", figure, shown)
			}
			shot("demo-card-" + strings.ReplaceAll(strings.ToLower(rows[0]), " ", "-"))
			tester.Move(0, 0)
			tester.Advance(time.Second)
			settle()
		}
		hover(figures[0], "Tokens", "This session", packageCount(usage.Tokens), "Bots", packageCount(delegated))
		hover(figures[1], "End-to-end TPS", "Average TTFT", "Latest end-to-end TPS", "Latest request TTFT", "600.0 ms")
		hover(figures[2], "Cost", "This session", "$"+price(micros), "Bots", "$"+price(share))
		hover(figures[3], "Cache", "Cached input", packageCount(usage.Cached), "Uncached input", "Input tokens", packageCount(input))
		// The turns, a bare number, are read where they are published.
		published := r.demoPluginRegistry(cv).Entries(protocol.PluginUiSlotStatistics)
		if len(published) != 5 || string(published[4].State.Value) != strconv.Quote(fmt.Sprint(usage.Turns)) ||
			len(published[4].State.Details) != 1 || published[4].State.Details[0].Value != fmt.Sprint(usage.Turns) {
			t.Errorf("the statistics slot over the demo publishes %+v", published)
		}
		panel, ok := contextPanel("en")
		if !ok || panel.Disabled || panel.Expanded {
			t.Fatalf("the composer's context meter: found %v, %+v", ok, panel)
		}
		pressContextButton(panel)
		settle()
		if opened, _ := contextPanel("en"); !opened.Expanded || opened.Disabled || !tester.HasText("Show details") {
			t.Errorf("the context summary: open %v, disabled %v, texts %q", opened.Expanded, opened.Disabled, tester.Texts())
		}
		shows := func(where string, rows ...string) {
			t.Helper()
			for _, row := range rows {
				if !tester.HasText(row) {
					t.Errorf("the context panel lacks %q %s: %q", row, where, tester.Texts())
				}
			}
			if shown := marked(); shown != "" {
				t.Errorf("the context panel names the demo %s: %q", where, shown)
			}
		}
		// The popover opens above the meter and aligns to its right edge.
		panelRow := func(name string) (ui.AccessInfo, bool) {
			right := panel.Bounds.X + panel.Bounds.W
			for _, info := range tester.AccessAll() {
				b := info.Bounds
				if info.Role == ui.RoleButton && info.Name == name && !info.Offscreen && b.W > 0 && b.H > 0 &&
					b.X >= right-400 && b.X+b.W <= right && b.Y >= 0 && b.Y+b.H <= panel.Bounds.Y {
					return info, true
				}
			}
			return ui.AccessInfo{}, false
		}
		pressRow := func(row ui.AccessInfo) {
			b := row.Bounds
			tester.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			tester.Advance(time.Second)
			settle()
		}
		fold := func(t *testing.T, name string) {
			t.Helper()
			if row, ok := panelRow(name); ok {
				pressRow(row)
				return
			}
			t.Fatalf("the context panel has no visible %q button: %q", name, tester.Texts())
		}
		occupied := int(usage.Context * float64(usage.Window))
		count := conversation.Count
		shows("in the summary", r.App.Composer(cv.ID).Model,
			"Tokens used", count(occupied), "Tokens remaining", count(usage.Window-occupied), "Window limit", count(usage.Window),
			"Automatic compaction", count(usage.Window*4/5), "Last request cache hit", "86% · 38.8k / 45k",
			"Session cache hit", fmt.Sprintf("%s · %s / %s", figures[3], count(usage.Cached), count(input)))
		if tester.HasText(contextPanelSection["en"]) {
			t.Error("the context summary shows session usage details")
		}
		fold(t, "Show details")
		if tester.HasText("Tokens remaining") || tester.HasText("Last request cache hit") {
			t.Error("the expanded context panel shows the summary rows")
		}
		if calls := demoTools(cv.Turns); len(calls) == 0 || !tester.HasText("Tool calls") {
			t.Errorf("the context panel counts the tool calls %v: %q", calls, tester.Texts())
		}
		shows("in the expanded view", r.App.Composer(cv.ID).Model, count(occupied), "/ "+count(usage.Window),
			"Until compaction "+count(usage.Window*4/5-occupied), "Output reserve "+count(usage.Window*4/25), "Details", "Show less",
			"Session usage", fmt.Sprintf("%d turns", usage.Turns), "$"+price(micros),
			"Input", count(input), "Cache hit", "Output", count(usage.Tokens/demoOutputShare), text("meter_subagents"),
			"Active time", "Wait", "Reply", "Tools", "Other", "TPS "+demoTPS(cv),
			"Connection averages", "API response", "240.0 ms", "TTFT", "600.0 ms", "Request time")
		shot("demo-context-panel")
		// Its folds: what the context divides into, the tool calls by name
		// and the subagents' usage.
		// Bottom up: an open fold pushes the rows under it down the scroll.
		fold(t, text("meter_subagents"))
		fold(t, "Tool calls")
		fold(t, "Details")
		shows("with its folds open", "System prompt", "Tool definitions", "User messages", "Skills", "Injected content", "Assistant history",
			"Tool results", text("meter_child_usage"), packageCount(delegated))
		shot("demo-context-panel-folds")
		tester.Key(0, ui.KeyEscape)
		settle()
		if closed, _ := contextPanel("en"); closed.Expanded {
			t.Error("Escape left the context panel open")
		}
		// open shows another demo conversation and its context panel.
		open := func(t *testing.T, id string) {
			t.Helper()
			r.App.Sidebar.Selected = id
			settle()
			if panel, ok = contextPanel("en"); !ok {
				t.Fatalf("%s has no context meter: %q", id, tester.Texts())
			}
			pressPanel("en", panel)
			settle()
		}
		// A conversation that ran many subagents counts them all and what
		// they used beside the session.
		review := demo.Find("lumen-web/review")
		children := 0
		for _, turn := range review.Turns {
			for _, block := range turn.Reply.Blocks {
				children += len(block.Children)
			}
		}
		if children < 8 {
			t.Fatalf("the demo's review conversation has %d subagents", children)
		}
		open(t, review.ID)
		fold(t, text("meter_subagents"))
		shows("of a conversation with subagents", text("meter_subagents"), text("meter_child_usage"), packageCount(subagentTokens(review)))
		if !slices.Contains(tester.Texts(), strconv.Itoa(children)) {
			t.Errorf("the context panel does not count %d subagents: %q", children, tester.Texts())
		}
		shot("demo-context-panel-subagents")
		tester.Key(0, ui.KeyEscape)
		settle()
		// A conversation that compacted counts its compactions and names the
		// last one that ran, which opens the transcript at its turn: the
		// demo's own, so no record is asked of a Node and none fails to open.
		handbook := demo.Find("chat/handbook")
		if !slices.ContainsFunc(handbook.Turns, func(turn conversation.Turn) bool {
			return turn.Compaction != nil && turn.Compaction.State == conversation.CompactionFailed
		}) {
			t.Fatal("the demo's handbook conversation has no failed compaction")
		}
		open(t, handbook.ID)
		fold(t, "Details")
		shows("of a conversation that compacted", "1 compactions", "Latest compaction", "Failed")
		shot("demo-context-panel-compaction")
		tester.Key(0, ui.KeyEscape)
		settle()
		t.Run("compaction navigation", func(t *testing.T) {
			t.Cleanup(func() {
				tester.Key(0, ui.KeyEscape)
				tester.SetSize(1280, 1600)
				r.App.Sidebar.Selected = cv.ID
				settle()
			})
			const short = 440
			tester.SetSize(1280, short)
			settle()
			r.App.Messages.List(handbook.ID).ScrollTo(0, ui.Start)
			settle()
			marker := text("chat_compact_failed")
			markerInView := func() (ui.Rect, bool) {
				at, found := tester.Find(marker)
				return at, found && at.W > 0 && at.H > 0 && at.Y >= shell.HeaderHeight && at.Y+at.H <= short
			}
			if at, visible := markerInView(); visible {
				t.Fatalf("the failed compaction shows at %v before it is opened", at)
			}
			open(t, handbook.ID)
			details, ok := panelRow("Details")
			if !ok {
				t.Fatal("the short context panel has no visible Details button")
			}
			if !details.Expanded {
				pressRow(details)
			}
			const label = "Latest compaction"
			if _, visible := panelRow(label); visible {
				t.Fatal("the latest compaction is visible before scrolling the short context panel")
			}
			b := details.Bounds
			for range 6 {
				tester.Scroll(b.X+b.W/2, b.Y+b.H/2, 0, 100)
				if _, visible := panelRow(label); visible {
					break
				}
			}
			if _, visible := panelRow(label); !visible {
				t.Fatalf("the latest compaction is out of view after scrolling: %q", tester.Texts())
			}
			if at, visible := markerInView(); visible {
				t.Fatalf("scrolling the context panel also revealed the transcript marker at %v", at)
			}
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
			settle()
			if at, visible := markerInView(); !visible || tester.HasText("Could not open the record") {
				t.Errorf("the latest compaction opened the transcript at %v, visible %v: %q", at, visible, tester.Texts())
			}
		})
		for _, kind := range sent()[visited:] {
			if kind == "read_plugin_view" || strings.HasPrefix(kind, pluginStatisticsPackage+":") {
				t.Errorf("showing the statistics package over the demo sent %q to the Node", kind)
			}
		}
		// The window state saved meanwhile is the window's own.
		if saved := r.App.Prefs(); saved.PanelOf == preview.DemoStart || len(saved.Panels) != 0 && saved.Panels[preview.DemoStart].Tabs != nil {
			t.Errorf("the demo's panel is saved: %+v", saved)
		}

		// What is done in the demo changes its memory and reaches no Node:
		// an approval, then a message and the reply it plays.
		before := len(sent())
		approvals := len(cv.Waiting.Approvals)
		press(text("approval_live_count", "count", approvals))
		press(text("approval_allow_once"))
		if len(cv.Waiting.Approvals) != approvals-1 {
			t.Fatalf("the decision left %d of %d approvals", len(cv.Waiting.Approvals), approvals)
		}
		if shown := marked(); shown != "" {
			t.Errorf("the decision is named a sample: %q", shown)
		}
		tester.Key(0, ui.KeyEscape)
		settle()
		idle := demo.Find("harbor-api/flaky-test")
		click(idle.Title)
		if r.App.Sidebar.Selected != idle.ID {
			t.Fatalf("selected %q", r.App.Sidebar.Selected)
		}
		turns := len(idle.Turns)
		click(text("composer"))
		tester.Type("Run it once more")
		tester.Key(0, ui.KeyEnter)
		settle()
		if len(idle.Turns) != turns+1 || idle.Turns[turns].User != "Run it once more" {
			t.Fatalf("the message was not sent: %d turns", len(idle.Turns))
		}
		for range 600 {
			if !idle.Playing() {
				break
			}
			tester.Advance(preview.Tick)
		}
		reply := idle.Turns[turns].Reply
		if reply.Status != conversation.Completed || len(reply.Blocks) == 0 {
			t.Fatalf("the demo's reply ended with status %d and %d blocks", reply.Status, len(reply.Blocks))
		}
		settle()
		if shown := marked(); shown != "" {
			t.Errorf("the reply is named a sample: %q", shown)
		}
		if acted := sent()[before:]; len(acted) != 0 {
			t.Errorf("the demo sent commands to the Node: %q", acted)
		}
		if len(controller.Snapshot().Sessions) != 0 {
			t.Errorf("the demo created %d Node sessions", len(controller.Snapshot().Sessions))
		}
		t.Run("everywhere", func(t *testing.T) { tour(t, "en") })
		if acted := sent()[before:]; len(acted) != 0 {
			t.Errorf("the tour sent commands to the Node: %q", acted)
		}

		// The sidebar's menus and the transcript's actions over the demo in a
		// window with a real Node: each changes the demo's memory, none is
		// left to the controller, and the Node hears nothing.
		t.Run("menus and actions", func(t *testing.T) {
			before := len(sent())
			r.App.Navigate(shell.ConversationPage)
			settle()
			project := demo.ProjectOf(idle.ID)
			// menu right-clicks the sidebar's row of that name.
			menu := func(row string) []string {
				t.Helper()
				for _, info := range tester.AccessAll() {
					if info.Name == row && info.Bounds.X >= shell.RailWidth && info.Bounds.X < shell.RailWidth+shell.NavWidth && info.Bounds.Y > shell.HeaderHeight {
						tester.RightClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
						return tester.Menu()
					}
				}
				t.Fatalf("no sidebar row %q: %q", row, tester.Texts())
				return nil
			}
			choose := func(row string, path ...string) {
				t.Helper()
				menu(row)
				if err := tester.ChooseMenuItem(path...); err != nil {
					t.Fatalf("%v: %q", err, tester.Menu())
				}
				settle()
				if shown := marked(); shown != "" {
					t.Errorf("%v names the demo: %q", path, shown)
				}
				if tester.HasText(text("unavailable")) {
					t.Errorf("%v is unavailable", path)
				}
			}
			// The demo's project menu, not the Node's: the bundled entries and
			// nothing a package of this profile contributes.
			items := menu(project.Name)
			want := []string{text("workspace_project"), text("project_edit"), text("workspace_new_session"), text("workspace_new_terminal"),
				text("worktree_manage"), text("workspace_copy_path"), text("project_remove")}
			var top []string
			for _, item := range items {
				if slices.Contains(want, item) {
					top = append(top, item)
				}
			}
			if !slices.Equal(top, want) {
				t.Fatalf("the demo's project menu over a Node is %q", items)
			}
			tester.CloseMenu()
			settle()
			sessions, trees := len(project.Conversations), len(project.Worktrees)
			choose(project.Name, text("workspace_new_session"))
			if len(project.Conversations) != sessions+1 || demo.ProjectOf(r.App.Sidebar.Selected) != project {
				t.Fatalf("New session: %d sessions, selected %q", len(project.Conversations), r.App.Sidebar.Selected)
			}
			choose(project.Name, text("worktree_manage"), text("worktree_create"))
			// The new session it opens is the project's unsent one, made above:
			// a project keeps a single draft.
			if len(project.Worktrees) != max(trees, 1)+1 || len(project.Conversations) != sessions+1 || demo.ProjectOf(r.App.Sidebar.Selected) != project {
				t.Fatalf("Create worktree: %d worktrees, %d sessions", len(project.Worktrees), len(project.Conversations))
			}
			beforeTerminal := len(sent())
			choose(project.Name, text("workspace_new_terminal"))
			terminals := r.App.WorkspaceTerminalIDs()
			if len(terminals) != 1 || r.App.ActiveTerminal() != terminals[0] || len(r.App.Panel.Tabs) != 0 {
				t.Fatalf("New terminal: workspace terminals %v, active %q, panel tabs %v", terminals, r.App.ActiveTerminal(), r.App.Panel.Tabs)
			}
			if !slices.ContainsFunc(tester.Texts(), func(line string) bool { return strings.Contains(line, "go test ./internal/...") }) {
				t.Fatal("New terminal did not render the demo's terminal screen")
			}
			if acted, live := sent()[beforeTerminal:], controller.Snapshot().Terminals; len(acted) != 0 || len(live) != 0 {
				t.Fatalf("demo terminal reached the Node: commands %q, terminals %v", acted, live)
			}
			if saved := r.App.Prefs().WorkspaceTerminals; len(saved) != 0 {
				t.Fatalf("demo terminal leaked into the live workspace preferences: %v", saved)
			}
			choose(project.Name, text("workspace_copy_path"))
			if got := tester.Clipboard(); got != project.Path {
				t.Fatalf("Copy path copied %q", got)
			}
			choose(project.Name, text("project_edit"))
			if !r.App.Sidebar.Draft().Open {
				t.Fatal("Edit project opened no editor")
			}
			press(text("settings_cancel"))
			if r.App.Sidebar.Draft().Open {
				t.Fatal("Cancel left the editor open")
			}
			choose(project.Name, text("workspace_project"))
			if _, id, shown := r.App.ProjectOwner(); !shown || id != project.ID {
				t.Fatalf("Project overview shows page %q, project %q", r.App.Page, id)
			}
			r.App.Navigate(shell.ConversationPage)
			settle()
			// Removal asks, naming the project; it is not confirmed here, as
			// the Usage page below counts the demo's projects.
			choose(project.Name, text("project_remove"))
			if !tester.HasText(text("project_remove_named", "name", project.Path)) {
				t.Fatalf("Remove project did not ask: %q", tester.Texts())
			}
			press(text("settings_cancel"))
			if tester.HasText(text("project_remove_named", "name", project.Path)) || !slices.Contains(demo.Projects, project) {
				t.Fatal("Cancel did not keep the project")
			}

			// A session's menu: what needs the Node or the system is absent,
			// a pin and a fork are made in memory.
			items = menu(idle.Title)
			for _, key := range []string{"conversation_export", "files_open", "session_new_window"} {
				if slices.Contains(items, text(key)) {
					t.Errorf("the demo's session menu offers %q: %q", text(key), items)
				}
			}
			tester.CloseMenu()
			settle()
			choose(idle.Title, text("workspace_pin"))
			if !idle.Pinned {
				t.Fatal("Pin left the session unpinned")
			}
			choose(idle.Title, text("workspace_unpin"))
			if idle.Pinned {
				t.Fatal("Unpin left the session pinned")
			}
			sessions = len(project.Conversations)
			choose(idle.Title, text("session_fork"), text("session_fork_here"))
			fork := demo.Find(r.App.Sidebar.Selected)
			if len(project.Conversations) != sessions+1 || fork == nil || fork == idle || len(fork.Turns) != len(idle.Turns) {
				t.Fatalf("Fork conversation: %d sessions, selected %q", len(project.Conversations), r.App.Sidebar.Selected)
			}

			// Stop ends a reply that plays, and the stopped turn's Retry runs it
			// again: the demo's own actions, where a session's would ask the
			// Node.
			r.App.Sidebar.Selected = idle.ID
			r.App.PanelOpen = false
			settle()
			turns := len(idle.Turns)
			click(text("composer"))
			tester.Type("And once more")
			tester.Key(0, ui.KeyEnter)
			settle()
			if len(idle.Turns) != turns+1 || !idle.Running() {
				t.Fatalf("the message did not run: %d turns of %d, last %+v", len(idle.Turns), turns, idle.Turns[len(idle.Turns)-1])
			}
			r.App.Do("conversation.stop")
			tester.Frame()
			tester.Frame()
			if idle.Running() || idle.Turns[turns].Reply.Status != conversation.Cancelled {
				t.Fatalf("Stop left the demo's turn running %v, status %d", idle.Running(), idle.Turns[turns].Reply.Status)
			}
			settle()
			press(text("chat_retry"))
			if len(idle.Turns) != turns+1 || idle.Turns[turns].Reply.Status == conversation.Cancelled {
				t.Fatalf("Retry did not run the demo's turn again: status %d", idle.Turns[turns].Reply.Status)
			}
			for range 600 {
				if !idle.Playing() {
					break
				}
				tester.Advance(preview.Tick)
			}
			if got := idle.Turns[turns].Reply.Status; got != conversation.Completed {
				t.Fatalf("the retried reply ended with status %d", got)
			}
			settle()
			if shown := marked(); shown != "" {
				t.Errorf("the actions name the demo: %q", shown)
			}
			if acted := sent()[before:]; len(acted) != 0 {
				t.Errorf("the demo's menus and actions sent commands to the Node: %q", acted)
			}
			if len(controller.Snapshot().Sessions) != 0 || len(controller.Snapshot().Projects) != 0 {
				t.Errorf("the demo created %d Node sessions and %d projects", len(controller.Snapshot().Sessions), len(controller.Snapshot().Projects))
			}
		})

		// The Usage page reads the demo's ledger: one source, this device,
		// with figures over the demo's projects and models, and nothing
		// asked of the Node.
		t.Run("usage", func(t *testing.T) {
			if changes != 1 || r.pluginUsageSample() == nil {
				t.Fatalf("the switch told the plugin pages %d times; a sample %v", changes, r.pluginUsageSample() != nil)
			}
			scope := protocol.DefaultPluginContext()
			scope.Package, scope.Surface.Kind = reference, "workspace"
			page = desktopplugins.NewHost(desktopplugins.HostBinding{Context: ctx, Client: controller, Scope: scope,
				UsageSources: r.pluginUsageSources, UsageChanges: r.pluginUsageChanges(ctx), UsageSample: r.pluginUsageSample()})
			if err := bind(page); err != nil {
				t.Fatal(err)
			}
			settle()
			asked := len(sent())
			node := controller.Target().String()

			sources, err := ask("usageSources")
			if list, _ := sources.([]any); err != nil || len(list) != 1 || at(list[0], "node") != node {
				t.Fatalf("the demo's usage sources are %v, %v", sources, err)
			}
			report, err := ask("readUsageChoices", month, quote(node))
			if err != nil {
				t.Fatal(err)
			}
			responses, _ := strconv.ParseUint(fmt.Sprint(at(report, "totals", "responses")), 10, 64)
			groups, _ := at(report, "groups").([]any)
			days, _ := at(report, "days").([]any)
			records, _ := at(report, "requests", "items").([]any)
			if responses == 0 || len(groups) != 3 || at(groups[0], "name") != preview.DemoProvider || len(days) != 30 || len(records) != 20 ||
				at(records[0], "provider_name") != preview.DemoProvider || at(report, "node") != node {
				t.Fatalf("the demo's usage holds %d responses in %d groups, %d days and %d records on %v", responses, len(groups), len(days), len(records), at(report, "node"))
			}
			full, _ := at(report, "totals", "throughput", "elapsed_us").(string)
			generation, _ := at(report, "totals", "generation", "elapsed_us").(string)
			timed, _ := at(report, "totals", "throughput", "responses").(string)
			fullUs, fullErr := strconv.ParseUint(full, 10, 64)
			generationUs, generationErr := strconv.ParseUint(generation, 10, 64)
			timedResponses, timedErr := strconv.ParseUint(timed, 10, 64)
			if fullErr != nil || generationErr != nil || timedErr != nil || fullUs <= generationUs || timedResponses == 0 || timedResponses > responses {
				t.Errorf("the demo's usage reports %v throughput and %v generation", at(report, "totals", "throughput"), at(report, "totals", "generation"))
			}
			inventory, err := ask("readUsageInventory", quote(node))
			providers, _ := at(inventory, "providers").([]any)
			projects, _ := at(inventory, "projects").([]any)
			if err != nil || len(providers) != 1 || at(providers[0], "name") != preview.DemoProvider || len(projects) != 3 || at(projects[0], "name") != "harbor-api" || at(inventory, "node") != node {
				t.Fatalf("the demo's usage chooses between %v, %v", inventory, err)
			}
			if _, err := ask("watchUsage", month, "false"); err != nil {
				t.Fatal(err)
			}
			event, err := ask("nextUsageChange", `""`)
			if observed := fmt.Sprint(at(event, "view", "report", "totals", "responses")); err != nil || at(event, "cursor") != "0" || observed == "0" || observed == "<nil>" || at(event, "view", "connected") != true {
				t.Fatalf("the Usage page's watch observes %v, %v", event, err)
			}
			// The page waits here while the fixture presentation switches back.
			go func() {
				value, err := ask("nextUsageChange", `"0"`)
				waiting <- usageAnswer{value, err}
			}()
			settle()
			if acted := sent()[asked:]; len(acted) != 0 {
				t.Errorf("the Usage page asked the Node in the demo: %q", acted)
			}
		})
	})

	t.Run("back", func(t *testing.T) {
		experimental()
		if !r.App.Settings.DemoMode || !r.App.Demo() {
			t.Fatal("the fixture presentation is off while the demo shows")
		}
		flip()
		if r.App.Settings.DemoMode || r.App.Demo() || r.Preferences.Data.DemoMode {
			t.Fatalf("the fixture presentation: setting %v, window %v, preference %v", r.App.Settings.DemoMode, r.App.Demo(), r.Preferences.Data.DemoMode)
		}
		r.App.Navigate(shell.ConversationPage)
		settle()
		// The window's own conversations are as they were left.
		if r.App.Sidebar.Selected != draft || r.App.Data.Find(draft) == nil || r.App.Data.Find(preview.DemoStart) != nil {
			t.Fatalf("the window came back on %q", r.App.Sidebar.Selected)
		}
		if got := r.App.Composer(draft).Draft; got != "keep this draft" {
			t.Errorf("the draft came back as %q", got)
		}
		if tester.HasText("harbor-api") || len(r.App.Sidebar.Order()) != 0 {
			t.Errorf("the demo stayed in the sidebar: %v", r.App.Sidebar.Order())
		}
		// What the statistics package mounted over the demo left with it.
		for _, owner := range r.pluginViews.registries {
			if strings.HasPrefix(owner.draft, pluginDemoPresentation) {
				t.Errorf("the contributions over %q outlived the demo", owner.draft)
			}
		}
		for key := range r.pluginViews.mounts {
			if strings.HasPrefix(key.scope.presentation, pluginDemoPresentation) {
				t.Errorf("the view mounted over %q outlived the demo", key.scope.presentation)
			}
		}
		if _, ok := tester.AccessByRole(ui.RoleButton, text("composer_select_model")); !ok {
			t.Errorf("the profile without a provider offers a model: %q", tester.Texts())
		}

		// The flip disposes the Usage page, which mounts again in its
		// initial state over the Node's own ledger: a filter chosen over the
		// demo's projects and models matches nothing there. The old mount's
		// host closes, so the call that waited on it ends; a mount that
		// reads no usage stays as it is.
		t.Run("usage", func(t *testing.T) {
			if changes != 2 || r.pluginUsageSample() != nil {
				t.Fatalf("the switch told the plugin pages %d times; a sample %v", changes, r.pluginUsageSample() != nil)
			}
			if page == nil {
				t.Fatal("the demo Usage page was not mounted before switching back")
			}
			asked := len(sent())
			read := func() bool {
				return slices.ContainsFunc(sent()[asked:], func(kind string) bool { return strings.HasSuffix(kind, "read_usage") })
			}
			// The page is mounted for as long as the switch tells it; no
			// frame is drawn meanwhile. Beside it are the package's view
			// over a composer, which cannot read usage, and the page of a
			// package that declares no usage.
			fixture := func(name, surface string, info protocol.PluginInfo, host *desktopplugins.Host) *pluginMountedView {
				scope := protocol.DefaultPluginContext()
				scope.Package, scope.Surface.Kind = reference, surface
				mounted := &pluginMountedView{key: pluginMountKey{role: "navigation", name: name}, owner: r, info: info, scope: scope, host: host}
				mounted.ctx, mounted.cancel = context.WithCancel(ctx)
				r.pluginViews.mounts[mounted.key] = mounted
				return mounted
			}
			host := func(surface string) *desktopplugins.Host {
				scope := protocol.DefaultPluginContext()
				scope.Package, scope.Surface.Kind = reference, surface
				return desktopplugins.NewHost(desktopplugins.HostBinding{Context: ctx, Client: controller, Scope: scope,
					UsageSources: r.pluginUsageSources, UsageChanges: r.pluginUsageChanges(ctx), UsageSample: r.pluginUsageSample()})
			}
			usage := fixture("usage-fixture", "workspace", statistics, page)
			usage.bundle = &protocol.PluginDesktopBundle{Package: reference}
			figures := fixture("figures-fixture", "composer", statistics, host("composer"))
			plain := fixture("plain-fixture", "workspace", protocol.DefaultPluginInfo(), host("workspace"))
			defer func() {
				for _, mounted := range []*pluginMountedView{usage, figures, plain} {
					if r.pluginViews.mounts[mounted.key] == mounted {
						r.dropPluginView(mounted, true)
					}
					delete(r.pluginViews.mounts, mounted.key)
					delete(r.pluginViews.remounts, mounted.key)
				}
			}()
			if !pluginUsesUsage(usage) || pluginUsesUsage(figures) || pluginUsesUsage(plain) {
				t.Fatalf("usage is read by the page %v, the composer view %v, a page without the action %v",
					pluginUsesUsage(usage), pluginUsesUsage(figures), pluginUsesUsage(plain))
			}
			r.demoChanged()
			page = nil // closed with its mount

			// The page's mount is gone and closed, its bundle kept for the
			// next one; the wait on its host ended.
			if r.pluginViews.mounts[usage.key] != nil || usage.host != nil || usage.ctx.Err() == nil {
				t.Fatalf("the Usage page's mount outlived the switch: listed %v, host %v, context %v",
					r.pluginViews.mounts[usage.key] != nil, usage.host != nil, usage.ctx.Err())
			}
			if kept, ok := r.pluginViews.remounts[usage.key]; !ok || kept.Package != reference {
				t.Errorf("the next mount has no bundle to take: %v", ok)
			}
			select {
			case got := <-waiting:
				if got.err == nil {
					t.Errorf("the old page's wait went on after the switch: %v", got.value)
				}
			case <-ctx.Done():
				t.Fatal("the switch did not end the old page's wait")
			}
			// The mounts that read no usage are the ones they were.
			for _, mounted := range []*pluginMountedView{figures, plain} {
				if r.pluginViews.mounts[mounted.key] != mounted || mounted.host == nil || mounted.ctx.Err() != nil {
					t.Errorf("the switch remounted %s, which reads no usage", mounted.key.name)
				}
			}
			if _, kept := r.pluginViews.remounts[plain.key]; kept || len(r.pluginViews.remounts) != 1 {
				t.Errorf("%d mounts wait to be mounted again", len(r.pluginViews.remounts))
			}
			// A second switch finds no page to dispose.
			r.demoChanged()
			if len(r.pluginViews.remounts) != 1 || r.pluginViews.mounts[figures.key] != figures {
				t.Error("a switch without the page changed the mounts")
			}

			// The page mounted again has a new host, as mountPluginView
			// builds it: without a sample and without a watch, so the page
			// starts from its first query, on the Node's own ledger, which
			// a new profile has nothing in.
			page = host("workspace")
			if err := bind(page); err != nil {
				t.Fatal(err)
			}
			if _, err := ask("nextUsageChange", `""`); err == nil {
				t.Error("the new page inherited a watch")
			}
			if _, err := ask("watchUsage", month, "false"); err != nil {
				t.Fatal(err)
			}
			value, err := ask("nextUsageChange", `""`)
			got := usageAnswer{value, err}
			// The Node's watch settles on a report, or on the Node's refusal.
			for got.err == nil && at(got.value, "view", "report") == nil && !(read() && at(got.value, "view", "error") != nil) {
				value, err := ask("nextUsageChange", quote(fmt.Sprint(at(got.value, "cursor"))))
				got = usageAnswer{value, err}
			}
			report := at(got.value, "view", "report")
			if got.err != nil || report == nil {
				t.Fatalf("the new page's watch did not return the Node's ledger: %v, %v", got.value, got.err)
			}
			if groups, _ := at(report, "groups").([]any); at(report, "totals", "responses") != "0" || len(groups) != 0 {
				t.Errorf("the profile's own usage is %v", report)
			}
			if !read() {
				t.Errorf("the Usage page did not ask the Node after the switch: %q", sent()[asked:])
			}
			if err := page.Close(); err != nil {
				t.Error(err)
			}
			page = nil
			settle()
		})
		// The demo starts over the next time.
		flip()
		if again := r.App.Data.Find(preview.DemoStart); again == nil || len(again.Waiting.Approvals) != 4 {
			t.Fatal("the demo did not start over")
		}
		// In Chinese it is written again in Chinese.
		english := r.App.Data.Find(preview.DemoStart).Title
		tester.SetLocale("zh-CN")
		r.App.Navigate(shell.ConversationPage)
		settle()
		if chinese := r.App.Data.Find(preview.DemoStart); chinese == nil || chinese.Title == english || !tester.HasText(chinese.Title) {
			t.Errorf("the demo in Chinese is titled %q", chinese.Title)
		}
		if shown := marked(); shown != "" {
			t.Errorf("the demo is named on screen: %q", shown)
		}
		before := len(sent())
		t.Run("everywhere", func(t *testing.T) { tour(t, "zh-CN") })
		if acted := sent()[before:]; len(acted) != 0 {
			t.Errorf("the tour sent commands to the Node: %q", acted)
		}
		if len(controller.Snapshot().Sessions) != 0 {
			t.Errorf("the demo created %d Node sessions", len(controller.Snapshot().Sessions))
		}
	})
}
