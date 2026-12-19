//go:build mygo1

package composer

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type discussionActions struct {
	Actions
	sent []Message
}

func (a *discussionActions) Send(m Message) { a.sent = append(a.sent, m) }

func discussionComposer(t *testing.T, discussion bool, width int) (*ui.Tester, *State, *Context, *discussionActions) {
	t.Helper()
	state, ctx := fixedModelFixture()
	state.Mode, state.Permission = Plan, FullAccess
	ctx.DiscussionOnly = discussion
	ctx.Activity.Connected = true
	ctx.SelectMode = func(key string) { t.Fatalf("the composer chose mode %q", key) }
	ctx.Commands = []Reference{
		{ID: "mode/flagship", Kind: ModeCommand, Label: "/flagship", Insert: "composer_mode_flagship"},
		{ID: "compact", Kind: Compact, Label: "/compact"},
	}
	ctx.GroupChatTeams = []Reference{{ID: "group-team", Kind: TeamReference, Label: "Group team"}}
	ctx.References = []Reference{{ID: "projects", Kind: Page, Label: "Projects", Children: []Reference{{ID: "p", Kind: ProjectReference, Label: "Project"}}}}
	state.SelectTeam = func(id string) bool { t.Fatalf("the composer selected team %q", id); return false }
	actions := &discussionActions{}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End)).Children(func() { View(c, state, ctx, actions) })
	}, width, 680, "en")
	tt.Frame()
	tt.Frame()
	return tt, state, ctx, actions
}

func discussionOptions(tt *ui.Tester) []string {
	var options []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleListItem {
			options = append(options, info.Name)
		}
	}
	return options
}

func hasButton(tt *ui.Tester, label string) bool {
	_, ok := tt.AccessByRole(ui.RoleButton, label)
	return ok
}

func TestDiscussionOnlyComposerLocksExecution(t *testing.T) {
	mode, permission := i18n.In("en", "composer_mode_plan"), i18n.In("en", "composer_permission_full")
	for _, viewport := range []struct {
		name  string
		width int
	}{{"wide", 760}, {"compact", 300}} {
		t.Run(viewport.name+"/control", func(t *testing.T) {
			uitest.Parallel(t)
			tt, _, _, _ := discussionComposer(t, false, viewport.width)
			if tt.HasText(mode) || !tt.HasText(permission) {
				t.Fatalf("an ordinary conversation should show permission directly without mode: %q", tt.Texts())
			}
			if hasButton(tt, i18n.In("en", "composer_settings")) {
				t.Fatalf("composer must not fold toolbar into settings button at width %d", viewport.width)
			}
		})
		t.Run(viewport.name+"/discussion", func(t *testing.T) {
			uitest.Parallel(t)
			tt, state, _, actions := discussionComposer(t, true, viewport.width)
			if tt.HasText(mode) || tt.HasText(permission) {
				t.Fatalf("a discussion shows its mode or permission: %q", tt.Texts())
			}
			if !hasButton(tt, i18n.In("en", "composer_attachment")) {
				t.Fatal("a discussion lost its attachment button")
			}
			if hasButton(tt, i18n.In("en", "composer_settings")) {
				t.Fatalf("discussion must not fold into settings button at width %d", viewport.width)
			}
			clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_model_settings")+": Lead model")
			if tt.HasText(mode) || tt.HasText(permission) {
				t.Fatalf("the discussion's settings show its mode or permission: %q", tt.Texts())
			}
			for _, label := range []string{"Current team", "Reviewer", i18n.In("en", "composer_team_lead"), i18n.In("en", "composer_execution_model")} {
				if hasButton(tt, label) {
					t.Fatalf("the discussion's settings offered %q", label)
				}
			}
			clickModelControl(t, tt, ui.RoleButton, "Lead model")
			clickModelControl(t, tt, ui.RoleListItem, "Other lead model")
			if state.Model != "other-lead" || state.member != "" {
				t.Fatalf("the discussion model did not change alone: model %q, member %q", state.Model, state.member)
			}
			if state.picker || state.settings {
				// Close the popover so the draft takes the keys.
				state.picker, state.settings = false, false
				state.Refresh(ToolbarPart)
				tt.Frame()
			}
			if err := tt.Click(i18n.In("en", "composer")); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Shift, ui.KeyTab)
			tt.Frame()
			if state.Mode != Plan {
				t.Fatalf("Shift+Tab changed a discussion's mode to %v", state.Mode)
			}
			tt.Type("/")
			tt.Frame()
			if options := discussionOptions(tt); slices.Contains(options, "/flagship") || !slices.Contains(options, "/compact") {
				t.Fatalf("the discussion's commands are %q", options)
			}
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			tt.Type("@")
			tt.Frame()
			if options := discussionOptions(tt); !slices.Contains(options, "Group team") || !slices.Contains(options, "Projects") {
				t.Fatalf("the discussion lost its recipients or projects: %q", options)
			}
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			tt.Type("hello")
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if len(actions.sent) != 1 {
				t.Fatalf("the discussion did not send its message: %+v", actions.sent)
			}
			if m := actions.sent[0]; m.Text != "hello" || m.Mode != Code || m.Permission != AskFirst || m.Team != "" || m.Model != "other-lead" {
				t.Fatalf("the discussion message carried execution settings: %+v", m)
			}
			if state.Mode != Plan || state.Permission != FullAccess || state.Team != "current" {
				t.Fatal("sending a discussion rewrote the draft's own settings")
			}
		})
	}
}

func TestHideModeControlsKeepsOtherComposerControls(t *testing.T) {
	mode, permission := i18n.In("en", "composer_mode_plan"), i18n.In("en", "composer_permission_full")
	for _, width := range []int{760, 300} {
		tt, state, ctx, actions := discussionComposer(t, false, width)
		ctx.HideModeControls = true
		state.Refresh(ToolbarPart)
		tt.Frame()
		if tt.HasText(mode) || tt.HasText(permission) {
			t.Fatalf("width %d: hidden mode controls still show: %q", width, tt.Texts())
		}
		if !hasButton(tt, i18n.In("en", "composer_attachment")) {
			t.Fatalf("width %d: the attachment button was removed", width)
		}
		if width < compactWidth {
			attach, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_attachment"))
			if !ok {
				t.Fatalf("width %d: missing attachment button", width)
			}
			if hasButton(tt, i18n.In("en", "composer_settings")) {
				t.Fatalf("width %d: composer must not collapse into settings button", width)
			}
			modelBtn, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "composer_model_settings")+": Current team")
			if !ok {
				t.Fatalf("width %d: missing icon-only model chip: %q", width, tt.Texts())
			}
			send, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "send"))
			if !ok {
				t.Fatalf("width %d: missing send button", width)
			}
			if modelBtn.Bounds.X <= attach.Bounds.X+attach.Bounds.W+10 || modelBtn.Bounds.X >= send.Bounds.X {
				t.Fatalf("width %d: icon-only model button did not stay in the right-side model slot (attach=%+v, model=%+v, send=%+v)", width, attach.Bounds, modelBtn.Bounds, send.Bounds)
			}
			clickModelControl(t, tt, ui.RoleButton, i18n.In("en", "composer_model_settings")+": Current team")
			if tt.HasText(mode) || tt.HasText(permission) {
				t.Fatalf("width %d: model popover show mode or permission: %q", width, tt.Texts())
			}
			state.picker = false
			state.Refresh(ToolbarPart)
			tt.Frame()
		}
		if err := tt.Click(i18n.In("en", "composer")); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
		if state.Mode != Plan {
			t.Fatalf("width %d: Shift+Tab changed a hidden mode to %v", width, state.Mode)
		}
		tt.Type("/")
		tt.Frame()
		if options := discussionOptions(tt); slices.Contains(options, "/flagship") || !slices.Contains(options, "/compact") {
			t.Fatalf("width %d: commands are %q", width, options)
		}
		tt.Key(0, ui.KeyBackspace)
		tt.Frame()
		tt.Type("hello")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if len(actions.sent) != 1 {
			t.Fatalf("width %d: the message was not sent: %+v", width, actions.sent)
		}
		// Unlike a discussion, the team and model still go with the message.
		if m := actions.sent[0]; m.Mode != Code || m.Permission != AskFirst || m.Team != "current" || m.Model != state.Model {
			t.Fatalf("width %d: hidden controls changed the message: %+v", width, m)
		}
	}
}

func TestDiscussionOnlyModelPopoverHasNoTeams(t *testing.T) {
	for _, width := range []int{760, 300} {
		state, ctx := fixedModelFixture()
		ctx.DiscussionOnly = true
		ctx.FixedRecipient = FixedRecipient{Role: "reviewer"}
		state.member = "partner"
		tt := openModelControls(state, ctx, width, layerMain)
		if state.member != "" {
			t.Fatalf("width %d: a member stayed open", width)
		}
		for _, label := range []string{"Current team", "Other team", "Reviewer", "Partner", i18n.In("en", "composer_execution_model")} {
			if hasButton(tt, label) {
				t.Fatalf("width %d: the discussion popover offered %q", width, label)
			}
		}
		clickModelControl(t, tt, ui.RoleButton, "Lead model")
		clickModelControl(t, tt, ui.RoleListItem, "Other lead model")
		if state.Model != "other-lead" || state.MemberModels["reviewer"].Model != "role" {
			t.Fatalf("width %d: the discussion model edited a member", width)
		}
	}
}

func TestDiscussionComposerStaysExpandedAtMediumWidth(t *testing.T) {
	uitest.Parallel(t)
	tt, _, _, _ := discussionComposer(t, true, 500)
	if hasButton(tt, i18n.In("en", "composer_settings")) {
		t.Fatal("discussion composer collapsed to settings icon despite having 500px width")
	}
	if !hasButton(tt, i18n.In("en", "composer_model_settings")+": Lead model") {
		t.Fatalf("discussion composer hid model chip at 500px width: %q", tt.Texts())
	}
}

func TestPickerKeySyncsSlashCompactBeforeStaleNewSession(t *testing.T) {
	uitest.Parallel(t)
	tt, state, ctx, _ := discussionComposer(t, true, 760)
	ctx.HideModelPicker = true
	state.Refresh(ToolbarPart)
	var newCount int
	var compactFocuses []string
	ctx.NewSession = func() { newCount++ }
	ctx.Compact = func(focus string) { compactFocuses = append(compactFocuses, focus) }
	ctx.Commands = []Reference{
		{ID: "model", Kind: Page, Label: "/model"},
		{ID: "reasoning", Kind: Page, Label: "/reasoning"},
		{ID: "new", Kind: NewSession, Label: "/new"},
		{ID: "compact", Kind: Compact, Label: "/compact"},
	}
	tt.Frame()
	if err := tt.Click(i18n.In("en", "composer")); err != nil {
		t.Fatal(err)
	}
	tt.Type("/")
	tt.Frame()
	options := discussionOptions(tt)
	if slices.Contains(options, "/model") || slices.Contains(options, "/reasoning") {
		t.Fatalf("HideModelPicker still offered model/reasoning commands: %q", options)
	}
	if !slices.Contains(options, "/new") || !slices.Contains(options, "/compact") {
		t.Fatalf("expected /new and /compact in slash commands: %q", options)
	}
	// Simulate typing "/compact keep API notes" before a frame updates st.at:
	// Enter must run Compact with the focus, never the stale /new row at index 0.
	tt.Type("compact keep API notes")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if newCount != 0 {
		t.Fatalf("Enter on /compact triggered NewSession %d times", newCount)
	}
	if !slices.Equal(compactFocuses, []string{"keep API notes"}) {
		t.Fatalf("compact focuses = %q, want [\"keep API notes\"]", compactFocuses)
	}
	if state.Draft != "" {
		t.Fatalf("draft not cleared after /compact: %q", state.Draft)
	}
}

func TestLongTaskStaysEnabledUntilSwitchedOff(t *testing.T) {
	for _, tc := range []struct {
		name       string
		discussion bool
		width      int
	}{{"project", false, 760}, {"bot", true, 360}} {
		t.Run(tc.name, func(t *testing.T) {
			uitest.Parallel(t)
			tt, s, ctx, actions := discussionComposer(t, tc.discussion, tc.width)
			label := i18n.In("en", "composer_long_task")
			if hasButton(tt, label) {
				t.Fatal("long tasks appeared without product opt-in")
			}
			ctx.LongTaskMode = new(bool)
			s.Mode = Code
			s.Refresh(ToolbarPart)
			tt.Frame()
			tt.Frame()
			clickModelControl(t, tt, ui.RoleButton, label)
			if !ctx.longTaskEnabled() || s.Reply(ctx.Models, "reply").LongTask {
				t.Fatal("only a composer submission can request a long task")
			}
			for _, text := range []string{"first", "next"} {
				if err := tt.Click(i18n.In("en", "composer")); err != nil {
					t.Fatal(err)
				}
				tt.Type(text)
				tt.Frame()
				tt.Key(0, ui.KeyEnter)
				tt.Frame()
			}
			if len(actions.sent) != 2 || !actions.sent[0].LongTask || !actions.sent[1].LongTask || !ctx.longTaskEnabled() {
				t.Fatalf("unexpected sends: %+v", actions.sent)
			}
			s.KeepFailedDraft(actions.sent[0], true)
			if !ctx.longTaskEnabled() || s.Draft != "first" {
				t.Fatal("failed draft lost its policy")
			}
			for i := range ctx.Models {
				ctx.Models[i].NoTools = true
			}
			s.Refresh(ToolbarPart)
			if s.deliverable(ctx) {
				t.Fatal("model change silently downgraded the message")
			}
			tt.Frame()
			clickModelControl(t, tt, ui.RoleButton, label)
			if ctx.longTaskEnabled() || !s.deliverable(ctx) {
				t.Fatal("could not opt out after model change")
			}
		})
	}
}
