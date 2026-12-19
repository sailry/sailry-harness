//go:build mygo1

package composer_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type recipientOwner struct {
	composer.Actions
	sent, guided, queued []composer.Message
}

func (o *recipientOwner) Send(m composer.Message)  { o.sent = append(o.sent, m) }
func (o *recipientOwner) Guide(m composer.Message) { o.guided = append(o.guided, m) }
func (o *recipientOwner) Queue(m composer.Message) { o.queued = append(o.queued, m) }

func recipientRoster(rows ...composer.Reference) composer.Reference {
	return composer.Reference{ID: "agents", Kind: composer.Page, Label: "reference_agents", Key: true, Alias: "agents", Children: rows}
}

func recipientComposer(t *testing.T, ctx *composer.Context) (*ui.Tester, *composer.State, *recipientOwner) {
	t.Helper()
	ctx.Models = []composer.Model{{ID: "model"}}
	ctx.Activity.Connected = true
	s := composer.New("model")
	actions := &recipientOwner{}
	tt := trayOf(s, actions, "en", func() *composer.Context { return ctx })
	if err := tt.Click(i18n.In("en", "composer")); err != nil {
		t.Fatal(err)
	}
	return tt, s, actions
}

func recipientKey(tt *ui.Tester, key ui.Key) {
	tt.Key(0, key)
	tt.Frame()
	tt.Frame()
}

func TestRecipientRootSearchUsesRosterWithoutOpeningFiles(t *testing.T) {
	uitest.Parallel(t)
	first := composer.Reference{ID: "role-a", Kind: composer.Agent, Label: "Research", Description: "First"}
	second := composer.Reference{ID: "role-b", Kind: composer.Agent, Label: "Research", Description: "Second", Insert: `{"id":"role-b","revision":3}`}
	tt, s, actions := recipientComposer(t, &composer.Context{
		Teams: []composer.Team{{ID: "execution-team", Name: "Research execution team"}},
		References: []composer.Reference{
			{ID: "files", Kind: composer.Page, Label: "Files", Children: []composer.Reference{{ID: "research.txt", Kind: composer.File, Label: "research.txt"}}},
			{ID: "skill", Kind: composer.Skill, Label: "Research skill"},
			recipientRoster(first, second),
			{ID: "unscoped", Kind: composer.TeamReference, Label: "Research unscoped team"},
		},
	})
	s.SetReferenceChildren(func(composer.Reference) ([]composer.Reference, bool) {
		t.Fatal("root search read a page's dynamic children")
		return nil, false
	})
	tt.Type("@Research")
	tt.Frame()
	var options []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleListItem {
			options = append(options, info.Name)
		}
	}
	if !slices.Equal(options, []string{"Research skill", "Research", "Research"}) {
		t.Fatalf("root search exposed %q, want the skill and the two roster roles", options)
	}
	recipientKey(tt, ui.KeyDown)
	recipientKey(tt, ui.KeyDown)
	recipientKey(tt, ui.KeyEnter)
	if s.Draft != "@Research " || len(s.References) != 1 || s.References[0].ID != second.ID || s.References[0].Insert != second.Insert {
		t.Fatalf("choosing the second same-name role left draft %q and references %+v", s.Draft, s.References)
	}
	if len(actions.sent) != 0 {
		t.Fatal("selecting a role submitted a message")
	}
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 || actions.sent[0].Text != "@Research" || len(actions.sent[0].References) != 1 || actions.sent[0].References[0].ID != second.ID {
		t.Fatalf("send did not carry the selected role and text: %+v", actions.sent)
	}

	tt.Type("Ask @Research")
	tt.Frame()
	recipientKey(tt, ui.KeyEscape)
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 2 || actions.sent[1].Text != "Ask @Research" || len(actions.sent[1].References) != 0 {
		t.Fatalf("bare @text was not sent as plain text: %+v", actions.sent)
	}
}

func TestRecipientRosterPageTracksCurrentChoices(t *testing.T) {
	uitest.Parallel(t)
	old := composer.Reference{ID: "old", Kind: composer.Agent, Label: "Previous role"}
	current := composer.Reference{ID: "current", Kind: composer.Agent, Label: "Current role"}
	ctx := &composer.Context{References: []composer.Reference{recipientRoster(old)}}
	tt, s, _ := recipientComposer(t, ctx)
	tt.Type("@agents")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if _, ok := tt.AccessByRole(ui.RoleListItem, old.Label); !ok {
		t.Fatal("the existing roster page did not open")
	}
	ctx.References = []composer.Reference{recipientRoster(current)}
	s.Refresh(composer.ReferencesPart)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, old.Label); ok {
		t.Fatal("the open roster page kept a removed role")
	}
	recipientKey(tt, ui.KeyEnter)
	if len(s.References) != 1 || s.References[0].ID != current.ID {
		t.Fatalf("selecting on the updated roster page left %+v", s.References)
	}
}

func TestRecipientChipMutualExclusionAndRemoval(t *testing.T) {
	uitest.Parallel(t)
	// The same ID under different kinds must not collapse a file and a team,
	// or let a role and a team both be chosen. The recipient names also match.
	role := composer.Reference{ID: "shared", Kind: composer.Agent, Label: "Research", Insert: "role selection"}
	team := composer.Reference{ID: "shared", Kind: composer.TeamReference, Label: "Research", Insert: "team selection"}
	file := composer.Reference{ID: "shared", Kind: composer.File, Label: "notes.txt"}
	tt, s, actions := recipientComposer(t, &composer.Context{
		References:     []composer.Reference{file, recipientRoster(role)},
		GroupChatTeams: []composer.Reference{team},
	})
	s.Team = "execution-team"
	s.SelectTeam = func(string) bool { t.Fatal("selecting a recipient changed execution team"); return false }
	tt.Type("Keep @notes")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	tt.Type("@Res")
	tt.Frame()
	for _, key := range []string{"teams_roles", "teams_groups"} {
		if !slices.Contains(tt.Texts(), i18n.In("en", key)) {
			t.Fatalf("candidate group %q is missing from %q", key, tt.Texts())
		}
	}
	recipientKey(tt, ui.KeyDown)
	recipientKey(tt, ui.KeyEnter)
	if s.Draft != "Keep @notes.txt @Research " || len(s.References) != 2 || s.References[0].Kind != composer.File || s.References[1].Kind != composer.TeamReference {
		t.Fatalf("selecting the team left draft %q and references %+v", s.Draft, s.References)
	}
	if s.Team != "execution-team" || len(actions.sent)+len(actions.guided)+len(actions.queued) != 0 {
		t.Fatal("selecting the team recipient changed execution or submitted the draft")
	}

	tt.Type("@Res")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if s.Draft != "Keep @notes.txt @Research @Res" || len(s.References) != 2 || s.References[1].Kind != composer.TeamReference {
		t.Fatalf("selecting a second recipient changed the draft: %q, %+v", s.Draft, s.References)
	}
	recipientKey(tt, ui.KeyEscape)
	for range len("@Res ") { // Remove the attempted query and the space after the chosen chip.
		recipientKey(tt, ui.KeyBackspace)
	}
	recipientKey(tt, ui.KeyBackspace)
	if s.Draft != "Keep @notes.txt " || len(s.References) != 1 || s.References[0].Kind != composer.File {
		t.Fatalf("removing the recipient did not leave text and the file chip: %q, %+v", s.Draft, s.References)
	}

	tt.Type("@Res")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 || actions.sent[0].Text != "Keep @notes.txt @Research" || len(actions.sent[0].References) != 2 || actions.sent[0].References[1].Insert != role.Insert {
		t.Fatalf("send did not preserve text and references after replacing the recipient: %+v", actions.sent)
	}
}

func TestRecipientReferenceSurvivesFailedDraftRetry(t *testing.T) {
	uitest.Parallel(t)
	team := composer.Reference{ID: "team-1", Kind: composer.TeamReference, Label: "Research", Insert: `{"id":"team-1","revision":4}`}
	tt, s, actions := recipientComposer(t, &composer.Context{GroupChatTeams: []composer.Reference{team}})
	tt.Type("Retry @Res")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	recipientKey(tt, ui.KeyTab)
	if len(actions.queued) != 1 || actions.queued[0].Text != "Retry @Research" || len(actions.queued[0].References) != 1 || actions.queued[0].References[0].Insert != team.Insert {
		t.Fatalf("queued message lost the team reference: %+v", actions.queued)
	}
	pending := actions.queued[0]
	s.Draft = "Newer draft"
	s.Refresh(composer.DraftPart)
	s.KeepFailedDraft(pending, true)
	if s.Draft != "Newer draft" || len(s.References) != 0 {
		t.Fatal("recovery replaced a newer draft")
	}
	s.Draft = ""
	s.Refresh(composer.DraftPart)
	tt.Frame()
	restoreLabel := i18n.In("en", "chat_restore_draft")
	if err := tt.Click(restoreLabel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleButton && item.Name == restoreLabel && !item.Expanded && !item.Disabled {
			b := item.Bounds
			tt.ClickAt(b.Center())
			break
		}
	}
	tt.Frame()
	if s.Draft != "Retry @Research " || len(s.References) != 1 || s.References[0].ID != team.ID || s.References[0].Insert != team.Insert {
		t.Fatalf("restoring the pending draft lost input: %q, %+v", s.Draft, s.References)
	}
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 || actions.sent[0].Text != pending.Text || len(actions.sent[0].References) != 1 || actions.sent[0].References[0].Insert != team.Insert {
		t.Fatalf("retry changed the captured recipient: %+v", actions.sent)
	}
}

func TestGroupAndTeamComposerListsRolesAndTeamsWithInsertMention(t *testing.T) {
	uitest.Parallel(t)
	roleA := composer.Reference{ID: "role-a", Kind: composer.Agent, Label: "Maya", Description: "UI", Insert: `{"id":"role-a","revision":1}`}
	roleB := composer.Reference{ID: "role-b", Kind: composer.Agent, Label: "Liam", Description: "Backend", Insert: `{"id":"role-b","revision":2}`}
	team := composer.Reference{ID: "team-1", Kind: composer.TeamReference, Label: "FastDev", Insert: `{"id":"team-1","revision":3}`}
	project := composer.Reference{ID: "proj-1", Kind: composer.ProjectReference, Label: "Atlas"}

	// Group chat: bare @ lists teams and roles immediately at the top.
	groupCtx := &composer.Context{
		DiscussionOnly: true,
		References: []composer.Reference{
			{ID: "context", Kind: composer.Page, Label: "reference_context", Key: true},
			{ID: "projects", Kind: composer.Page, Label: "projects", Key: true, Children: []composer.Reference{project}},
			recipientRoster(roleA, roleB),
		},
		GroupChatTeams: []composer.Reference{team},
	}
	tt, s, actions := recipientComposer(t, groupCtx)
	tt.Type("@")
	tt.Frame()
	var options []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleListItem {
			options = append(options, info.Name)
		}
	}
	if len(options) < 3 || options[0] != "FastDev" || options[1] != "Maya" || options[2] != "Liam" {
		t.Fatalf("bare @ in group chat listed %q; want teams and roles first", options)
	}
	if slices.Contains(options, i18n.In("en", "reference_agents")) {
		t.Fatalf("group chat bare @ duplicated the agents sub-page: %q", options)
	}

	// InsertMention inserts a structured chip, preserves user text, replaces
	// a previous recipient cleanly, and sends the exact structured payload.
	s.Draft = "Please check this"
	s.References = nil
	if !s.InsertMention(team, false) {
		t.Fatal("InsertMention(team) failed")
	}
	if s.Draft != "@FastDev Please check this" || len(s.References) != 1 || s.References[0].Kind != composer.TeamReference || s.References[0].ID != team.ID {
		t.Fatalf("after InsertMention(team): draft=%q refs=%+v", s.Draft, s.References)
	}
	if !s.InsertMention(roleA, false) {
		t.Fatal("InsertMention(roleA) failed")
	}
	if s.Draft != "@Maya Please check this" || len(s.References) != 1 || s.References[0].Kind != composer.Agent || s.References[0].ID != roleA.ID {
		t.Fatalf("after replacing with roleA: draft=%q refs=%+v", s.Draft, s.References)
	}
	if !s.InsertMention(roleA, false) || s.Draft != "@Maya Please check this" {
		t.Fatalf("re-inserting same role mutated draft: %q", s.Draft)
	}
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 || actions.sent[0].Text != "@Maya Please check this" ||
		len(actions.sent[0].References) != 1 || actions.sent[0].References[0].Insert != roleA.Insert {
		t.Fatalf("send after InsertMention = %+v", actions.sent)
	}

	// Team Bot chat (FixedRecipient.Team): bare @ lists member roles at top.
	teamCtx := &composer.Context{
		FixedRecipient: composer.FixedRecipient{Team: "team-1"},
		References: []composer.Reference{
			{ID: "context", Kind: composer.Page, Label: "reference_context", Key: true},
			recipientRoster(roleA, roleB),
		},
	}
	ttTeam, _, _ := recipientComposer(t, teamCtx)
	ttTeam.Type("@")
	ttTeam.Frame()
	var teamOpts []string
	for _, info := range ttTeam.AccessAll() {
		if info.Role == ui.RoleListItem {
			teamOpts = append(teamOpts, info.Name)
		}
	}
	if len(teamOpts) < 2 || teamOpts[0] != "Maya" || teamOpts[1] != "Liam" {
		t.Fatalf("bare @ in team chat listed %q; want member roles first", teamOpts)
	}
}

func TestExecutorMentionsStayTextForTheAssistant(t *testing.T) {
	uitest.Parallel(t)
	role := composer.Reference{ID: "role", Kind: composer.Agent, Label: "Builder", Insert: "role selection"}
	team := composer.Reference{ID: "team", Kind: composer.TeamReference, Label: "Frontend", Insert: "team selection"}
	file := composer.Reference{ID: "notes", Kind: composer.File, Label: "notes.txt"}
	tt, s, actions := recipientComposer(t, &composer.Context{
		ExecutorMentions: true,
		References:       []composer.Reference{file, recipientRoster(role)},
		GroupChatTeams:   []composer.Reference{team},
	})
	tt.Type("Let @Build")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	tt.Type("and @Front")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	tt.Type("read @notes")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if len(s.References) != 3 {
		t.Fatalf("executor mentions did not allow a role and a team together: %q, %+v", s.Draft, s.References)
	}
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(actions.sent))
	}
	sent := actions.sent[0]
	if sent.Text != "Let @Builder and @Frontend read @notes.txt" || len(sent.References) != 1 || sent.References[0].Kind != composer.File {
		t.Fatalf("executor mentions were sent as recipients or lost their text: %+v", sent)
	}
}

func TestGroupMembersShareOneAddressedMessage(t *testing.T) {
	uitest.Parallel(t)
	alex := composer.Reference{ID: "a", Kind: composer.Agent, Label: "Alex"}
	bob := composer.Reference{ID: "b", Kind: composer.Agent, Label: "Bob"}
	zoe := composer.Reference{ID: "z", Kind: composer.Agent, Label: "Zoe"}
	ctx := &composer.Context{GroupMemberMentions: true, References: []composer.Reference{recipientRoster(alex, bob, zoe)}}
	tt, s, actions := recipientComposer(t, ctx)
	for _, query := range []string{"Discuss @Alex", "@Bob"} {
		tt.Type(query)
		tt.Frame()
		recipientKey(tt, ui.KeyEnter)
	}
	if !s.InsertMention(zoe, true) || !s.InsertMention(bob, true) {
		t.Fatal("member shortcut failed")
	}
	tt.Frame()
	if err := tt.Click(i18n.In("en", "send")); err != nil {
		t.Fatal(err)
	}
	if len(actions.sent) != 1 {
		t.Fatalf("sent %d messages, draft %q", len(actions.sent), s.Draft)
	}
	message := actions.sent[0]
	var ids []string
	for _, ref := range message.References {
		ids = append(ids, ref.ID)
	}
	if message.Text != "@Zoe Discuss @Alex @Bob" || !slices.Equal(ids, []string{"z", "a", "b"}) {
		t.Fatalf("group message %q addressed %v", message.Text, ids)
	}
}

func TestProjectTeamComposerExpandsRosterAtRootAndAllowsMultiBotMentions(t *testing.T) {
	uitest.Parallel(t)
	roleA := composer.Reference{ID: "role-a", Kind: composer.Agent, Label: "Maya", Description: "UI", Insert: `{"id":"role-a","revision":1}`}
	roleB := composer.Reference{ID: "role-b", Kind: composer.Agent, Label: "Liam", Description: "Backend", Insert: `{"id":"role-b","revision":2}`}
	file := composer.Reference{ID: "notes", Kind: composer.File, Label: "notes.txt"}
	ctx := &composer.Context{
		ShowRosterAtRoot:    true,
		GroupMemberMentions: true,
		References: []composer.Reference{
			file,
			{ID: "context", Kind: composer.Page, Label: "reference_context", Key: true},
			recipientRoster(roleA, roleB),
		},
	}
	tt, _, actions := recipientComposer(t, ctx)
	tt.Type("@")
	tt.Frame()
	var options []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleListItem {
			options = append(options, info.Name)
		}
	}
	if len(options) < 3 || options[0] != "Maya" || options[1] != "Liam" {
		t.Fatalf("bare @ in project team session listed %q; want team roles at top", options)
	}
	if slices.Contains(options, i18n.In("en", "reference_agents")) {
		t.Fatalf("project team bare @ duplicated the agents sub-page: %q", options)
	}
	recipientKey(tt, ui.KeyEnter)
	tt.Type("and @Liam")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	tt.Type("check @notes")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(actions.sent))
	}
	sent := actions.sent[0]
	var ids []string
	for _, ref := range sent.References {
		ids = append(ids, ref.ID)
	}
	if sent.Text != "@Maya and @Liam check @notes.txt" || !slices.Equal(ids, []string{"role-a", "role-b", "notes"}) {
		t.Fatalf("project team multi-bot send = %q refs=%v", sent.Text, ids)
	}
}
