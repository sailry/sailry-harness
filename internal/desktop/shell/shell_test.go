package shell

import (
	"crypto/sha256"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// opaque keeps the software shader interpreter out of every headless frame:
// frosted surfaces fall back to their opaque fill under Reduce Transparency.
var opaque = ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}}

// The external test package supplies the same page definitions as the desktop
// binaries without making the shell import the modules that depend on it.
var TestHarnessAssembly func() Assembly

func newTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	return newTesterLocale(t, "en")
}

func newTesterLocale(t *testing.T, locale string) (*App, *ui.Tester) {
	t.Helper()
	a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	tt := uitest.New(a.View, 1280, 820, 1, locale, opaque)
	t.Cleanup(tt.Close)
	tt.Frame()
	return a, tt
}

// newFastTester builds the same App at uitest.Scale when screenshots are not
// requested, cutting software rasterization cost for non-pixel shell tests.
func newFastTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	if os.Getenv("SAILRY_SNAPSHOTS") != "" {
		return newTester(t)
	}
	a := NewWithAssembly(preview.Load(), TestHarnessAssembly())
	tt := uitest.Fast(a.View, 1280, 820, "en")
	t.Cleanup(tt.Close)
	return a, tt
}

// Changing the retained settings route must drive the controller even when
// no background work happens to wake the window.
func TestSettingsNavigationDrivesWindow(t *testing.T) {
	a, tt := newFastTester(t)
	var bound settings.Section
	a.Hooks.BeforeFrame = func(*ui.Context) {
		if a.Page == SettingsPage {
			bound = a.Settings.Section
		}
	}
	a.Navigate(SettingsPage)
	still(tt)
	for _, section := range []settings.Section{settings.Conversation, settings.Shortcuts, settings.General, settings.Conversation} {
		name := i18n.In("en", string(section))
		button, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || button.Offscreen || button.Disabled {
			t.Fatalf("missing settings button %q", name)
		}
		tt.ClickAt(button.Bounds.Center())
		tt.Frame()
		if a.Settings.Section != section || bound != section {
			t.Fatalf("clicked %s: visible %s, controller still bound to %s", section, a.Settings.Section, bound)
		}
	}
}

func TestSettingsNavigationKeepsScroll(t *testing.T) {
	a, tt := newFastTester(t)
	tt.Resize(1280, 500)
	a.Navigate(SettingsPage)
	still(tt)
	row := func(section settings.Section) ui.Rect {
		t.Helper()
		button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", string(section)))
		if !ok || button.Offscreen || button.Disabled {
			t.Fatalf("settings row %s not visible", section)
		}
		return button.Bounds
	}
	tt.Scroll(row(settings.General).Center(), 0, 1200)
	still(tt)
	before := row(settings.Permissions)
	for _, section := range []settings.Section{settings.Permissions, settings.Backup, settings.Backup} {
		tt.ClickAt(row(section).Center())
		if a.Settings.Section != section {
			t.Fatalf("click did not open %s", section)
		}
		for range 3 {
			after := row(settings.Permissions)
			if d := after.Y - before.Y; d > 1 || d < -1 {
				t.Fatalf("opening %s moved the menu from %v to %v", section, before, after)
			}
			tt.Frame()
		}
	}
	uitest.CheckSignals(t, tt)
}

func TestSettingsPreferenceDrivesWindow(t *testing.T) {
	a, tt := newFastTester(t)
	var notifications bool
	a.Hooks.BeforeFrame = func(*ui.Context) { notifications = a.Settings.Notify[0] }
	a.Navigate(SettingsPage)
	a.Settings.Open(settings.General)
	still(tt)
	item, ok := tt.AccessByRole(ui.RoleSwitch, i18n.In("en", "settings_notify_system"))
	if !ok || item.Disabled || item.Offscreen {
		t.Fatal("no notification switch")
	}
	tt.ClickAt(item.Bounds.Center())
	tt.Frame()
	if notifications == item.Checked || notifications != a.Settings.Notify[0] {
		t.Fatal("the window did not receive the notification preference change")
	}
}

// clickTree clicks the file tree's row labelled label, not a tab of the
// same name.
func clickTree(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	e, ok := tt.AccessByRole(ui.RoleTreeItem, label)
	if !ok {
		t.Fatalf("no tree row %q", label)
	}
	b := e.Bounds
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
}

// codeHas reports whether an editor or diff side labelled label shows s.
// A reply's code block carries the same label, and the transcript, which
// fills its pane, may have built one above the view.
func codeHas(tt *ui.Tester, label, s string) bool {
	for _, e := range tt.AccessAll() {
		if e.Name == label && strings.Contains(e.Value, s) {
			return true
		}
	}
	return false
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v\ntexts: %q", label, err, tt.Texts())
	}
}

// clickItem clicks the control named name among the menu items and menu
// buttons, past texts of the same name elsewhere in the window.
func clickItem(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for _, role := range []ui.AccessRole{ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio, ui.RoleMenuButton} {
		if info, ok := tt.AccessByRole(role, name); ok {
			b := info.Bounds
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			return
		}
	}
	t.Fatalf("no menu item %q: %q", name, tt.Texts())
}

// snapshot writes the last frame to $SAILRY_SNAPSHOTS/name.png, when set.
func snapshot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("SAILRY_SNAPSHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func testSidebarOpensConversation(t *testing.T) {
	a, tt := newTester(t)
	snapshot(t, tt, "conversation-light")
	if !tt.HasText("Virtualized transcript stress test") {
		t.Fatalf("the large conversation is not shown: %q", tt.Texts())
	}
	click(t, tt, "Port the neutral theme tokens")
	if a.Sidebar.Selected != "sailry-go/theme" {
		t.Fatalf("selected %q", a.Sidebar.Selected)
	}
	// The header names it and the transcript shows its last message.
	cv := a.Data.Find("sailry-go/theme")
	if !tt.HasText(cv.Turns[len(cv.Turns)-1].User) {
		t.Errorf("the transcript of %q is not shown: %q", cv.Title, tt.Texts())
	}
	// The header tab has the same title. Check the sidebar row itself.
	rows := sidebarNamed(tt, cv.Title)
	for _, info := range rows {
		if info.Role == ui.RoleButton && info.Selected && !info.Offscreen {
			return
		}
	}
	t.Errorf("the sidebar row is not selected for assistive technology: %+v", rows)
}

func testSidebarShowMore(t *testing.T) {
	_, tt := newTester(t)
	hidden := "CI macOS capacity notes" // past the initial limit in sailry-public
	if tt.HasText(hidden) {
		t.Fatal("rows past the limit show before Show more")
	}
	// The last toggle belongs to the projects viewport.
	var more ui.AccessInfo
	var viewport ui.Rect
	for _, info := range tt.AccessAll() {
		if b := info.Bounds; info.Role == ui.RoleScroll && b.X >= RailWidth && b.X < RailWidth+NavWidth && b.H > 0 {
			viewport = b
		}
		if info.Role == ui.RoleButton && info.Name == "Show more" && info.Bounds.X >= RailWidth && info.Bounds.X < RailWidth+NavWidth {
			more = info
		}
	}
	y := viewport.Y + viewport.H/2
	tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: y}, 0, more.Bounds.Y-y)
	tt.Frame()
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "Show more" && info.Bounds.X >= RailWidth && info.Bounds.X < RailWidth+NavWidth {
			more = info
		}
	}
	tt.ClickAt(ui.Point{X: more.Bounds.X + more.Bounds.W/2, Y: more.Bounds.Y + more.Bounds.H/2})
	tt.Frame()
	if !tt.HasText(hidden) || !tt.HasText("Show less") {
		t.Errorf("Show more did not show the rest: %q", tt.Texts())
	}
}

// clickButton clicks the button assistive technology names so, where a text
// would match another element first.
func clickButton(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q: %q", name, tt.Texts())
	}
	b := info.Bounds
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
}

func TestComposerSend(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "Port the neutral theme tokens")
	send, _ := tt.AccessByRole(ui.RoleButton, "Send")
	if !send.Disabled {
		t.Fatalf("Send is enabled with an empty draft: %+v", send)
	}
	click(t, tt, i18n.In("en", "composer"))
	tt.Type("Make the borders lighter")
	if send, _ = tt.AccessByRole(ui.RoleButton, "Send"); send.Disabled {
		t.Fatal("Send is disabled with a draft")
	}
	cv := a.Data.Find("sailry-go/theme")
	n := len(cv.Turns)
	click(t, tt, "Send")
	if len(cv.Turns) != n+1 || cv.Turns[n].User != "Make the borders lighter" {
		t.Fatalf("not sent: %d turns", len(cv.Turns))
	}
	if a.Composer(cv.ID).Draft != "" {
		t.Error("the draft stays after sending")
	}
	// The reply runs: Stop replaces Send until it is pressed.
	if _, ok := tt.AccessByRole(ui.RoleButton, "Stop"); !ok {
		t.Fatalf("no Stop while the reply runs: %q", tt.Texts())
	}
	tt.Advance(100 * time.Millisecond)
	snapshot(t, tt, "running")
	click(t, tt, "Stop")
	if _, ok := tt.AccessByRole(ui.RoleButton, "Send"); !ok {
		t.Error("Send does not come back after Stop")
	}
	if st := cv.Turns[n].Reply.Status; st != conversation.Cancelled {
		t.Errorf("stopped reply has status %d", st)
	}
	// Enter sends too.
	click(t, tt, i18n.In("en", "composer"))
	tt.Type("Again")
	tt.Key(0, ui.KeyEnter)
	if last := cv.Turns[len(cv.Turns)-1]; last.User != "Again" {
		t.Errorf("Enter did not send: %d turns, last %q", len(cv.Turns), last.User)
	}
}

// The sent reply plays to its end: the run completes and its answer shows.
func TestReplyPlays(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "Port the neutral theme tokens")
	click(t, tt, i18n.In("en", "composer"))
	tt.Type("Hello")
	tt.Key(0, ui.KeyEnter)
	cv := a.Data.Find("sailry-go/theme")
	for range 200 {
		if !cv.Playing() {
			break
		}
		tt.Advance(preview.Tick)
	}
	r := cv.Turns[len(cv.Turns)-1].Reply
	if r.Status != conversation.Completed || cv.Status != preview.Idle {
		t.Fatalf("the reply did not complete: status %d", r.Status)
	}
	if !tt.HasText(i18n.In("en", "turn_completed")) {
		t.Errorf("no completed status: %q", tt.Texts())
	}
}

// The live reply's approvals and question wait in the composer's capsules;
// a decision there changes the preview's row and says so in a toast.
func TestApprovalsAndQuestion(t *testing.T) {
	a, tt := newTester(t)
	cv := a.Data.Find(preview.Big)
	if len(cv.Waiting.Approvals) != 2 {
		t.Fatalf("%d approvals", len(cv.Waiting.Approvals))
	}
	fields := func() (n int) {
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleTextField {
				n++
			}
		}
		return n
	}
	closed := fields()
	clickButton(t, tt, i18n.In("en", "approval_live_count", "count", 2))
	snapshot(t, tt, "approvals")
	// Deny takes no reason (AGENTS.md, Removed UI): the popover has no reason
	// field and Deny no menu.
	t.Run("no deny reason", func(t *testing.T) {
		if open := fields(); open != closed {
			t.Errorf("the approval popover adds a field: %d text fields, %d without it", open, closed)
		}
		for _, e := range tt.AccessAll() {
			if e.Role != ui.RoleText && (e.Name == "Deny with reason" || e.Name == "Reason") {
				t.Errorf("the approval popover has a %q control", e.Name)
			}
		}
	})
	// One request at a time, paged by its position.
	if !tt.HasText("1/2") || !tt.HasText("internal/kit/loader.go") {
		t.Fatalf("the approvals do not show the first request: %q", tt.Texts())
	}
	clickButton(t, tt, i18n.In("en", "knowledge_next"))
	if !tt.HasText("2/2") || !tt.HasText("go vet ./...") {
		t.Fatalf("next does not show the second request: %q", tt.Texts())
	}
	clickButton(t, tt, i18n.In("en", "knowledge_previous"))
	clickButton(t, tt, i18n.In("en", "approval_allow_once"))
	if len(cv.Waiting.Approvals) != 1 {
		t.Fatalf("the decision did not resolve the approval: %d left", len(cv.Waiting.Approvals))
	}
	if !tt.HasText(i18n.In("en", "approval_preview_result")) {
		t.Errorf("no preview toast: %q", tt.Texts())
	}
	// The question: choose an option and submit.
	clickButton(t, tt, i18n.In("en", "question_reply"))
	tt.Advance(time.Second) // the popover's entrance
	tt.Frame()
	// The popover sits above its capsule, right-aligned with it, 8 DIPs
	// apart (Anchor::BottomRight, bottom_2): Submit ends at Kit's popover
	// padding (12) and MyGo's border (1).
	capsule, _ := tt.AccessByRole(ui.RoleButton, i18n.In("en", "question_reply"))
	submit, _ := tt.AccessByRole(ui.RoleButton, i18n.In("en", "interaction_submit"))
	cb, sb := capsule.Bounds, submit.Bounds
	if d := (cb.X + cb.W) - (sb.X + sb.W); d < 12 || d > 14 {
		t.Errorf("the question popover is not right-aligned with its capsule: capsule %v, Submit %v", cb, sb)
	}
	if d := cb.Y - (sb.Y + sb.H); d < 20 || d > 22 {
		t.Errorf("the question popover is not 8 DIPs above its capsule: capsule %v, Submit %v", cb, sb)
	}
	click(t, tt, "Use the spinner")
	clickButton(t, tt, i18n.In("en", "interaction_submit"))
	if cv.Waiting.Question != nil {
		t.Fatal("the answer did not close the question")
	}
}

func TestModelPickerAndEffort(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, i18n.In("en", "composer_model_settings")+": Claude Opus 5.5")
	tt.Advance(time.Second) // the popover's entrance
	tt.Frame()
	snapshot(t, tt, "model-picker")
	if !tt.HasText("medium") {
		t.Fatalf("the picker does not show the effort: %q", tt.Texts())
	}
	// The effort slider steps with the arrows.
	slider, ok := tt.AccessByRole(ui.RoleSlider, "Reasoning effort")
	if !ok {
		t.Fatalf("no effort slider")
	}
	click(t, tt, "Reasoning effort")
	tt.Key(0, ui.KeyRight)
	comp := a.Composer(preview.Big)
	if got := composer.Efforts[int(comp.Effort)]; got != "high" {
		t.Errorf("effort %q after Right from medium (slider %+v)", got, slider)
	}
	// At the highest level a sheen crosses the fill: it is light over the
	// gradient, so a point of the fill only ever gets brighter than it rests.
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	x, y := int(slider.Bounds.X+slider.Bounds.W*0.4), int(slider.Bounds.Y+7+5)
	seen := map[int]int{}
	lo, hi, rest := 1<<30, 0, 0
	for range 32 {
		tt.Advance(50 * time.Millisecond)
		px := tt.Image().RGBAAt(x, y)
		v := int(px.R) + int(px.G) + int(px.B)
		seen[v]++
		lo, hi = min(lo, v), max(hi, v)
		if seen[v] > seen[rest] {
			rest = v
		}
	}
	if hi < rest+10 || lo < rest-2 {
		t.Errorf("the sheen over the highest effort's fill: rest %d, darkest %d, lightest %d", rest, lo, hi)
	}
	// Clicking a reasoning model keeps the picker open and shows its effort strip.
	clickButton(t, tt, "Claude Opus 5.5") // the panel's model, which opens the list
	clickOption := func(name string) {
		t.Helper()
		row, ok := tt.AccessByRole(ui.RoleListItem, name)
		if !ok {
			t.Fatalf("no option %q: %q", name, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		tt.Frame()
	}
	clickOption(i18n.In("en", "provider_openai"))
	clickOption("GPT-5.2")
	tt.Frame()
	pickerContained(t, tt, "after clicking a model", "Reasoning effort", ui.Rect{W: 1280, H: 820}, "GPT-5.2")
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, ""); ok {
		t.Errorf("a menu opens over the model list: %q", tt.Texts())
	}
	high, ok := tt.AccessByRole(ui.RoleRadio, "high")
	if !ok {
		t.Fatalf("no effort option high beside the model list: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: high.Bounds.X + high.Bounds.W/2, Y: high.Bounds.Y + high.Bounds.H/2})
	tt.Frame()
	if comp.Model != "gpt-5.2" {
		t.Fatalf("model %q", comp.Model)
	}
	if panels, _ := popups(tt); len(panels) != 1 {
		t.Fatalf("%d popovers after choosing an effort, want the one open", len(panels))
	}
	if got := composer.Efforts[int(comp.Effort)]; got != "high" {
		t.Errorf("effort %q after choosing high", got)
	}
	// A model without reasoning shows the default effort, its slider off.
	// The picker stays open on its main panel after a choice.
	clickButton(t, tt, "GPT-5.2")
	clickOption(i18n.In("en", "provider_anthropic"))
	clickOption("Claude Haiku 5.5")
	if comp.Model != "claude-haiku-5-5" {
		t.Fatalf("model %q", comp.Model)
	}
	if !tt.HasText(i18n.In("en", "composer_effort_unavailable")) {
		t.Errorf("no default effort for a model without reasoning: %q", tt.Texts())
	}
	// The brand strip names each family by its brand's mark.
	clickButton(t, tt, "Claude Haiku 5.5")
	for _, family := range []string{"provider_anthropic", "provider_openai", "provider_gemini"} {
		if _, ok := tt.AccessByRole(ui.RoleListItem, i18n.In("en", family)); !ok {
			t.Errorf("the brand strip lacks %q", family)
		}
	}
	for _, id := range []string{"anthropic", "openai", "gemini"} {
		if icons.Brand(id) == nil {
			t.Errorf("family %q has no mark", id)
		}
	}
	tt.SetLocale("zh-CN")
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		snapshot(t, tt, "model-picker-families-"+map[bool]string{false: "light", true: "dark"}[dark])
	}
	t.Run("in the window", pickerInShell)
}

func TestWorktreeMenu(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "main")
	// The menu is kit.Menu, drawn in the window.
	for _, want := range []string{"sailry-go", "split-view", i18n.In("en", "location_create")} {
		if !tt.HasText(want) {
			t.Fatalf("worktree menu lacks %q: %q", want, tt.Texts())
		}
	}
	clickItem(t, tt, "split-view")
	tt.Frame()
	if w := a.Composer(preview.Big).Worktree; w != "split-view" {
		t.Errorf("worktree %q", w)
	}
}

func checkShellSignals(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for kind, sites := range map[string][]string{
		"untracked read": tt.Untracked(),
		"owned write":    tt.OwnedWrites(),
		"store write":    tt.StoreWrites(),
		"static effect":  tt.StaticEffects(),
	} {
		if len(sites) != 0 {
			t.Errorf("%s (%d), first at %s", kind, len(sites), sites[0])
		}
	}
}

func TestSettingsNavigation(t *testing.T) {
	a, tt := newTester(t)
	defer checkShellSignals(t, tt)
	click(t, tt, "Settings")
	if a.Page != SettingsPage || a.Settings.Section != settings.General {
		t.Fatalf("page %q section %q", a.Page, a.Settings.Section)
	}
	click(t, tt, i18n.In("en", "settings_providers"))
	snapshot(t, tt, "providers-light")
	for _, want := range []string{"Anthropic", "OpenAI", i18n.In("en", "settings_providers_description")} {
		if !tt.HasText(want) {
			t.Errorf("Providers lacks %q", want)
		}
	}
	// The search filters the list.
	click(t, tt, a.translations.In("en", "provider_list_search"))
	tt.Type("open")
	if tt.HasText("Anthropic") || !tt.HasText("OpenAI") && !tt.HasText("OpenRouter") {
		t.Errorf("search did not filter: %q", tt.Texts())
	}
	click(t, tt, i18n.In("en", "settings_plugins"))
	if a.Settings.Section != settings.Plugins || !tt.HasText("Terminal") || !tt.HasText(i18n.In("en", "settings_filter_all")) {
		t.Fatalf("Plugins not shown: %q", tt.Texts())
	}
	snapshot(t, tt, "plugins-light")
	// A plugin's switch turns it off.
	// The responsive grid measures the page before laying out the cards.
	tt.Frame()
	plugin := &a.Settings.Packages[0]
	sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.In("en", "plugins_enabled")+" "+plugin.Name)
	if !ok || !sw.Checked {
		t.Fatalf("switch %+v", sw)
	}
	click(t, tt, i18n.In("en", "plugins_enabled")+" "+plugin.Name)
	if plugin.Enabled {
		t.Error("the switch did not turn the plugin off")
	}
	click(t, tt, i18n.In("en", "settings_filter_enabled"))
	if tt.HasText(plugin.Description) || !tt.HasText("Linear") {
		t.Errorf("enabled plugins: %q", tt.Texts())
	}
	click(t, tt, i18n.In("en", "settings_filter_disabled"))
	if !tt.HasText(plugin.Description) || tt.HasText("Linear") {
		t.Errorf("disabled plugins: %q", tt.Texts())
	}
	click(t, tt, i18n.In("en", "settings_filter_all"))
	tt.Frame()
	// Without a card selected the fold toggle has nothing to show. A card
	// opens the plugin's titled details in the right card. The toggle shuts them.
	if fold, ok := headerButton(tt, i18n.In("en", "details")); !ok || !fold.Disabled {
		t.Errorf("the fold toggle with nothing selected is %+v", fold)
	}
	click(t, tt, plugin.Description)
	tt.Advance(time.Second)
	if a.Settings.Details == nil || !tt.HasText(i18n.In("en", "market_plugin_details")) {
		t.Fatalf("details not shown: %+v", a.Settings.Details)
	}
	tt.Frame()
	snapshot(t, tt, "plugin-details-light")
	title, _ := tt.Find(i18n.In("en", "market_plugin_details"))
	if !inPanelStrip(title, 1280-cardGap-a.PanelWidth) || title.X != 1280-cardGap-a.PanelWidth+1+14 {
		t.Errorf("the details' title is at %v, want inside the right card", title)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "close")); ok {
		t.Error("the details keep a close button")
	}
	if fold, ok := headerButton(tt, i18n.In("en", "details")); !ok || fold.Disabled {
		t.Errorf("the fold toggle with details is %+v", fold)
	}
	clickButton(t, tt, i18n.In("en", "details"))
	tt.Advance(time.Second)
	if a.Settings.Details != nil {
		t.Error("the fold toggle kept the details")
	}
	// The details close with their page however it is left: Settings does
	// not come back with them, by its key or by the rail.
	for _, open := range []func(){func() { tt.Key(ui.Cmd, ui.KeyComma) }, func() { clickButton(t, tt, i18n.In("en", "settings")) }} {
		settle(tt)
		click(t, tt, plugin.Description)
		tt.Advance(time.Second)
		if a.Settings.Details == nil {
			t.Fatal("details not shown")
		}
		tt.Key(ui.Cmd, ui.KeyN)
		tt.Frame()
		open()
		tt.Advance(time.Second)
		if a.Page != SettingsPage || a.Settings.Details != nil {
			t.Fatalf("Settings came back on page %q with details %+v", a.Page, a.Settings.Details)
		}
	}
	// Back to the conversation, the rail's Projects entry.
	clickButton(t, tt, i18n.In("en", "projects"))
	if a.Page != ConversationPage {
		t.Error("the rail does not go back to conversations")
	}
}

func TestThemeSwitch(t *testing.T) {
	a, tt := newTester(t)
	defer checkShellSignals(t, tt)
	bg := func() string {
		c := tt.Image().At(640, 600)
		r, g, b, _ := c.RGBA()
		return fmt.Sprint(r>>8, g>>8, b>>8)
	}
	light := bg()
	click(t, tt, "Settings")
	click(t, tt, i18n.In("en", "settings_appearance"))
	click(t, tt, i18n.In("en", "appearance_dark"))
	if a.Mode != theme.Dark {
		t.Fatalf("mode %d", a.Mode)
	}
	click(t, tt, i18n.In("en", "settings_providers"))
	snapshot(t, tt, "providers-dark")
	click(t, tt, i18n.In("en", "conversation"))
	snapshot(t, tt, "conversation-dark")
	if dark := bg(); dark == light {
		t.Errorf("the panel stays %s in dark mode", dark)
	}
	// System follows the desktop.
	a.Mode = theme.System
	a.Notify()
	tt.SetDark(true)
	tt.Frame()
	if bg() == light {
		t.Error("System does not follow the dark desktop")
	}
}

func TestChinese(t *testing.T) {
	a := New(preview.Load())
	tt := uitest.New(a.View, 1280, 820, 1, "zh-CN", opaque)
	t.Cleanup(tt.Close)
	tt.Frame()
	for _, want := range []string{i18n.In("zh-CN", "conversation"), i18n.In("zh-CN", "preview")} {
		if !tt.HasText(want) {
			t.Errorf("zh-CN lacks %q: %q", want, tt.Texts())
		}
	}
	snapshot(t, tt, "conversation-zh")
}

// newChat opens a new conversation in the active project.
func newChat(t *testing.T, a *App, tt *ui.Tester) *preview.Conversation {
	t.Helper()
	before := a.Sidebar.Selected
	a.Sidebar.NewSession(a.Data.Projects[0])
	a.Notify()
	tt.Frame()
	cv := a.Data.Find(a.Sidebar.Selected)
	if cv == nil || cv.ID == before || len(cv.Turns) != 0 {
		t.Fatalf("no new conversation: %q", a.Sidebar.Selected)
	}
	return cv
}

// A new conversation welcomes; a mode card puts its prompt in the draft.
func TestWelcome(t *testing.T) {
	a, tt := newTester(t)
	cv := newChat(t, a, tt)
	if !tt.HasText(i18n.In("en", "welcome_title")) {
		t.Fatalf("no welcome: %q", tt.Texts())
	}
	if title, ok := mainHeaderTitle(tt, a.Data.Projects[0].Name, RailWidth+NavWidth); ok {
		t.Fatalf("new session still shows the project breadcrumb at %v", title)
	}
	clickButton(t, tt, i18n.In("en", "welcome_review"))
	if got, want := a.Composer(cv.ID).Draft, i18n.In("en", "welcome_review_prompt"); got != want {
		t.Errorf("draft %q, want the card's prompt", got)
	}
	if len(a.Messages.Recent) != 0 || a.Messages.OpenRecent != nil {
		t.Fatalf("welcome page should omit recent sessions list, got %d entries", len(a.Messages.Recent))
	}
}

func TestWelcomeShortcutSurvivesBackgroundRefresh(t *testing.T) {
	a, tt := newTester(t)
	cv := newChat(t, a, tt)
	still(tt)
	btn, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "welcome_review"))
	if !ok {
		t.Fatal("missing review shortcut")
	}
	pt := btn.Bounds.Center()
	start := len(tt.Remakes())
	tt.Press(pt, 0)
	for range 6 {
		a.Notify()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && r.Retired >= 5 && strings.Contains(r.At, "composer/composer.go") {
			t.Errorf("replaced shortcuts on a background update: %+v", r)
		}
	}
	tt.Release(pt)
	still(tt)
	if got, want := a.Composer(cv.ID).Draft, i18n.In("en", "welcome_review_prompt"); got != want {
		t.Errorf("background refresh interrupted shortcut: %q, want %q", got, want)
	}
	a.Messages.DefaultCards = []conversation.WelcomeCard{{Title: "welcome_build", FillPrompt: "welcome_build_prompt"}}
	a.Notify()
	still(tt)
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "welcome_explore")); ok {
		t.Fatal("shortcut kept its old title")
	}
	a.Messages.DefaultCards[0].Title = "welcome_explore"
	a.Notify()
	still(tt)
	clickButton(t, tt, i18n.In("en", "welcome_explore"))
	if got := a.Composer(cv.ID).Draft; got != i18n.In("en", "welcome_build_prompt") {
		t.Errorf("updated shortcut used a stale prompt: %q", got)
	}
}

func TestComposerDraftDefaultsToMostRecentProject(t *testing.T) {
	now := time.Now()
	older := &viewmodel.Project{
		ID: "old-proj", Host: "local", Name: "Older", Branch: "main",
		Conversations: []*viewmodel.Conversation{{ID: "c1", Updated: now.Add(-2 * time.Hour)}},
	}
	newer := &viewmodel.Project{
		ID: "new-proj", Host: "local", Name: "Newer", Branch: "dev",
		Conversations: []*viewmodel.Conversation{{ID: "c2", Updated: now.Add(-5 * time.Minute)}},
	}
	app := NewLive(&viewmodel.Data{
		Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "local", Local: true}}},
		Projects:  []*viewmodel.Project{older, newer},
	})
	comp := app.Composer("draft/fresh")
	if comp.Project != "new-proj" || comp.Host != "local" || comp.Worktree != "dev" {
		t.Fatalf("draft composer = %+v, want most recent project new-proj/dev", comp)
	}

	emptyApp := NewLive(&viewmodel.Data{
		Workspace: &viewmodel.Workspace{Hosts: []viewmodel.Host{{ID: "local", Local: true}}},
	})
	emptyComp := emptyApp.Composer("draft/empty")
	if emptyComp.Project != "" {
		t.Fatalf("empty projects draft composer selected %q, want empty", emptyComp.Project)
	}
}

// The built-in and installed themes paint the transcript and welcome in both
// modes, each differently.
func TestThemePackages(t *testing.T) {
	installTestTheme(t)
	seen := map[string]string{}
	for _, pkg := range theme.Packages() {
		for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
			name := fmt.Sprintf("%s-%d", pkg.ID, mode)
			a, tt := newTester(t)
			a.Theme, a.Mode = pkg.ID, mode
			a.Notify()
			tt.Frame()
			snapshot(t, tt, "theme-"+name)
			sum := fmt.Sprintf("%x", sha256.Sum256(tt.Image().Pix))
			if other, ok := seen[sum]; ok {
				t.Errorf("%s paints as %s", name, other)
			}
			seen[sum] = name
			newChat(t, a, tt)
			tt.Advance(100 * time.Millisecond)
			snapshot(t, tt, "welcome-"+name)
			if !tt.HasText(i18n.In("en", "welcome_title")) {
				t.Errorf("%s: no welcome", name)
			}
		}
	}
}

func installTestTheme(t *testing.T) *theme.Package {
	t.Helper()
	pkg, err := theme.Parse([]byte(`{
		"version":1,"id":"appearance-fixture","name":"Appearance fixture","package_version":"1.0.0",
		"license":{"author":"Sailry","name":"CC0-1.0","text":"Synthetic theme fixture, dedicated to the public domain under CC0 1.0"},
		"light":{"theme":{"mode":"light","colors":{"background":"#eff7fc","accent.background":"#2c6d9d","foreground":"#182f40"}}},
		"dark":{"theme":{"mode":"dark","colors":{"background":"#162633","accent.background":"#80bddf","foreground":"#edf6fc"}}}
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	theme.SetInstalled([]*theme.Package{pkg})
	t.Cleanup(func() { theme.SetInstalled(nil) })
	return pkg
}

// Appearance applies a theme package from its card, shows its details in
// a dialog from the card's right-click menu and turns the effects off.
func TestAppearancePackages(t *testing.T) {
	pkg := installTestTheme(t)
	a, tt := newTester(t)
	var window *ui.Context
	a.Hooks.BeforeFrame = func(c *ui.Context) { window = c }
	click(t, tt, "Settings")
	click(t, tt, i18n.In("en", "settings_appearance"))
	info, ok := tt.AccessByRole(ui.RoleSwitch, i18n.In("en", "appearance_effects"))
	if !ok {
		t.Fatalf("no effects switch: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	if a.Effects {
		t.Error("the effects switch does not turn them off")
	}
	tt.Scroll(ui.Point{X: 800, Y: 600}, 0, 1400)
	tt.Frame()
	clickButton(t, tt, pkg.Name)
	tt.Frame()
	if a.Theme != pkg.ID || theme.Of(window).Package != pkg {
		t.Fatalf("model=%q palette=%q after choosing %s", a.Theme, theme.Of(window).Package.ID, pkg.Name)
	}
	// The header's fold toggle is named Details too: the page is under it.
	listed := tt.HasText(pkg.Release)
	for _, info := range tt.AccessAll() {
		listed = listed || info.Name == i18n.In("en", "appearance_details") && info.Bounds.Y >= HeaderHeight+mainHeaderHeight
	}
	if listed {
		t.Errorf("the page still lists the details: %q", tt.Texts())
	}
	if err := tt.RightClick(pkg.Name); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(i18n.In("en", "appearance_details")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(pkg.Release) || !tt.HasText(pkg.License.Author) || !tt.HasText(i18n.In("en", "appearance_information")) {
		t.Errorf("no details dialog of %s: %q", pkg.Name, tt.Texts())
	}
	snapshot(t, tt, "appearance-installed-theme")
	clickButton(t, tt, i18n.In("en", "close"))
	tt.Advance(time.Second)
	tt.Frame()
	builtinLabel := i18n.In("en", "settings_theme_builtin")
	var builtinBtn *ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == builtinLabel && info.Bounds.Y >= HeaderHeight {
			candidate := info
			builtinBtn = &candidate
		}
	}
	if builtinBtn == nil {
		t.Fatalf("no visible button %q: %q", builtinLabel, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: builtinBtn.Bounds.X + builtinBtn.Bounds.W/2, Y: builtinBtn.Bounds.Y + builtinBtn.Bounds.H/2})
	tt.Frame()
	if a.Theme != "" || theme.Of(window).Package != theme.Builtin {
		t.Errorf("model=%q palette=%q after choosing the default", a.Theme, theme.Of(window).Package.ID)
	}
}

// A file without a native preview opens no tab: Open hands it to the
// system's app, and a file that is not there toasts the failure.
func TestOpenUnsupportedFile(t *testing.T) {
	a := New(preview.Load())
	f := conversation.File{ID: "x/pdf", Path: "exports/missing-invoice.pdf", Kind: conversation.OtherFile}
	tt := uitest.New(a.View, 1280, 820, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	x := &actions{a: a, c: a.context}
	x.OpenFile(f)
	a.Notify()
	tt.Frame()
	tt.Frame()
	if a.Panel.Active.Kind == panel.Artifact {
		t.Errorf("an unsupported file opened a tab: %v", a.Panel.Tabs)
	}
	if !tt.HasText(i18n.In("en", "files_open_failed")) {
		t.Errorf("no failure toast: %q", tt.Texts())
	}
}

// Editing a queued message shows its files as the draft's cards, below
// the actions and at the text's inset, without the draft's Remove.
func TestQueueEditorShowsAttachments(t *testing.T) {
	_, tt := newTester(t)
	unfoldQueue(t, tt)
	edit := i18n.In("en", "queue_edit")
	var last ui.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == edit && e.Bounds.Y > last.Bounds.Y {
			last = e
		}
	}
	if last.Name == "" {
		t.Fatal("no queued message to edit")
	}
	tt.ClickAt(ui.Point{X: last.Bounds.X + last.Bounds.W/2, Y: last.Bounds.Y + last.Bounds.H/2})
	tt.Advance(time.Second)
	tt.Frame()
	snapshot(t, tt, "queue-editor")
	var input ui.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Name == edit && e.Multiline {
			input = e
		}
	}
	if input.Value != "Add the numbers to the report" {
		t.Fatalf("the editor does not show the message: %+v", input)
	}
	card, ok := tt.AccessNamed("benchmarks.md")
	if !ok {
		t.Fatalf("the editor does not show the message's file: %q", tt.Texts())
	}
	save, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "queue_save"))
	if !ok || card.Bounds.Y > save.Bounds.Y+save.Bounds.H || card.Bounds.Y+card.Bounds.H < save.Bounds.Y ||
		card.Bounds.X+card.Bounds.W > save.Bounds.X {
		t.Fatalf("the file %v is not on the actions' row before them %v", card.Bounds, save.Bounds)
	}
	// The text area pads its text by 4: the card starts where the text does.
	if d := card.Bounds.X - (input.Bounds.X + 4); d < -0.5 || d > 0.5 {
		t.Errorf("the file at x %v is not at the text's inset %v", card.Bounds.X, input.Bounds.X+4)
	}
	// The strip's edge fade leaves the card itself opaque: its name is
	// drawn in the foreground, not all but masked away.
	img, darkest := tt.Image(), uint8(255)
	for y := int(card.Bounds.Y); y < int(card.Bounds.Y+card.Bounds.H); y++ {
		for x := int(card.Bounds.X); x < int(card.Bounds.X+card.Bounds.W); x++ {
			darkest = min(darkest, img.RGBAAt(x, y).G)
		}
	}
	if darkest > 96 {
		t.Errorf("the file card is faded: its darkest pixel is %d", darkest)
	}
	tt.MoveTo(ui.Point{X: card.Bounds.X + card.Bounds.W/2, Y: card.Bounds.Y + card.Bounds.H/2})
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_attachment_remove")); ok {
		t.Error("a queued message's file offers Remove")
	}
}

// Tab queues behind the running reply; @ opens the references, a page
// opens on Enter and a row becomes a chip; Escape closes the picker
// before it stops the reply.
func TestComposerQueueReferencesEscape(t *testing.T) {
	a, tt := newTester(t)
	cv := a.Data.Find(preview.Big)
	comp := a.Composer(preview.Big)
	if !cv.Running() {
		t.Fatal("the big conversation does not run")
	}
	n := len(cv.Queue)
	click(t, tt, i18n.In("en", "composer"))
	tt.Type("Queue me")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if len(cv.Queue) != n+1 || cv.Queue[n].Text != "Queue me" || comp.Draft != "" {
		t.Fatalf("Tab did not queue: %d queued, draft %q", len(cv.Queue), comp.Draft)
	}
	tt.Type("@")
	tt.Frame()
	if !tt.HasText(i18n.In("en", "reference_title")) {
		t.Fatalf("@ opens no picker: %q", tt.Texts())
	}
	// The keys move the selection past a pointer at rest over a row; the
	// pointer takes it by moving.
	options := func() (rows []ui.AccessInfo, selected int) {
		t.Helper()
		picker, ok := tt.AccessByRole(ui.RoleList, i18n.In("en", "reference_title"))
		if !ok {
			t.Fatal("missing reference list")
		}
		selected = -1
		for _, x := range tt.AccessAll() {
			if x.Role == ui.RoleListItem && x.Selectable && !x.Offscreen && picker.Bounds.Contains(x.Bounds.Center()) {
				if x.Selected {
					selected = len(rows)
				}
				rows = append(rows, x)
			}
		}
		return rows, selected
	}
	rows, _ := options()
	if len(rows) < 4 {
		t.Fatalf("%d rows in the picker", len(rows))
	}
	third := rows[2].Bounds
	tt.MoveTo(ui.Point{X: third.X + third.W/2, Y: third.Y + third.H/2})
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Frame()
	if _, selected := options(); selected != 1 {
		t.Errorf("Down with the pointer at rest over the third row selects row %d", selected)
	}
	tt.MoveTo(ui.Point{X: third.X + third.W/2 + 4, Y: third.Y + third.H/2})
	tt.Frame()
	if _, selected := options(); selected != 2 {
		t.Errorf("the pointer moving over the third row selects row %d", selected)
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Key(0, ui.KeyDown) // Agents
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // @reviewer
	tt.Frame()
	if comp.Draft != "@reviewer " || len(comp.References) != 1 {
		t.Fatalf("no chip: draft %q, references %v", comp.Draft, comp.References)
	}
	tt.Type(" @")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(i18n.In("en", "reference_title")) || !cv.Running() {
		t.Fatalf("Escape did not close the picker alone (running %v)", cv.Running())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if cv.Running() {
		t.Error("Escape with the picker closed does not stop the reply")
	}
}

func TestSettingsHeaderRetainsTitleOnPublication(t *testing.T) {
	a, tt := newFastTester(t)
	a.Navigate(SettingsPage)
	still(tt)
	defer uitest.CheckSignals(t, tt)
	before := len(tt.Remakes())
	for range 8 {
		a.Settings.Refresh()
		a.Notify()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && r.Made > 0 && strings.Contains(r.At, "/shell/header.go:") {
			t.Errorf("unchanged settings header remade %d nodes: %s", r.Made, r.At)
			break
		}
	}
	for _, section := range []settings.Section{settings.Shortcuts, settings.General} {
		a.Settings.Open(section)
		tt.Frame()
		name := i18n.In("en", string(section))
		found := false
		for _, item := range tt.AccessAll() {
			if item.Name == name && item.Bounds.Y < HeaderHeight && item.Role == ui.RoleText {
				found = true
			}
		}
		if !found {
			t.Fatalf("header lost title %q", name)
		}
	}
}
