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

func projectPage(rows ...composer.Reference) composer.Reference {
	return composer.Reference{ID: "projects", Kind: composer.Page, Label: "projects", Key: true, Children: rows}
}

func TestProjectReferenceSearchUsesCurrentProjectPage(t *testing.T) {
	uitest.Parallel(t)
	first := composer.Reference{ID: "one", Kind: composer.ProjectReference, Label: "Research"}
	second := composer.Reference{ID: "two", Kind: composer.ProjectReference, Label: "New research"}
	role := composer.Reference{ID: "one", Kind: composer.Agent, Label: "Research"}
	file := composer.Reference{ID: "research.txt", Kind: composer.File, Label: "Research notes"}
	files := composer.Reference{ID: "files", Kind: composer.Page, Label: "Files", Children: []composer.Reference{file}}
	ctx := &composer.Context{References: []composer.Reference{files, recipientRoster(role), projectPage(first, second, file)}}
	tt, s, _ := recipientComposer(t, ctx)
	s.SetReferenceChildren(func(composer.Reference) ([]composer.Reference, bool) {
		t.Fatal("project search opened dynamic reference rows")
		return nil, false
	})
	tt.Type("@sEaR")
	tt.Frame()
	var options []string
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleListItem {
			options = append(options, info.Name)
		}
	}
	if !slices.Equal(options, []string{role.Label, first.Label, second.Label}) {
		t.Fatalf("top-level project search returned %q", options)
	}
	for _, key := range []string{"teams_roles", "projects"} {
		if !slices.Contains(tt.Texts(), i18n.In("en", key)) {
			t.Fatalf("candidate group %q missing from %q", key, tt.Texts())
		}
	}

	for range len("sEaR") {
		recipientKey(tt, ui.KeyBackspace)
	}
	tt.Type("projects")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if _, ok := tt.AccessByRole(ui.RoleListItem, first.Label); !ok {
		t.Fatal("the projects page did not open")
	}
	ctx.References[2] = projectPage(second, file)
	s.Refresh(composer.ReferencesPart)
	tt.Frame()
	for _, label := range []string{first.Label, file.Label} {
		if _, ok := tt.AccessByRole(ui.RoleListItem, label); ok {
			t.Fatalf("projects page offered %q after the listing changed", label)
		}
	}
	recipientKey(tt, ui.KeyEnter)
	if s.Draft != "@New research " || len(s.References) != 1 || s.References[0].Kind != composer.ProjectReference || s.References[0].ID != second.ID {
		t.Fatalf("selecting on the updated project page left %q and %+v", s.Draft, s.References)
	}
}

func TestProjectReferenceChipsCoexistWithSameNameRecipient(t *testing.T) {
	uitest.Parallel(t)
	for _, test := range []struct {
		name string
		kind composer.ReferenceKind
	}{{"role", composer.Agent}, {"team", composer.TeamReference}} {
		t.Run(test.name, func(t *testing.T) {
			recipient := composer.Reference{ID: "shared", Kind: test.kind, Label: "Research", Insert: "captured recipient"}
			first := composer.Reference{ID: "shared", Kind: composer.ProjectReference, Label: "Research"}
			second := composer.Reference{ID: "second", Kind: composer.ProjectReference, Label: "Research"}
			ctx := &composer.Context{References: []composer.Reference{projectPage(first, second)}}
			if test.kind == composer.Agent {
				ctx.References = append(ctx.References, recipientRoster(recipient))
			} else {
				ctx.GroupChatTeams = []composer.Reference{recipient}
			}
			tt, s, actions := recipientComposer(t, ctx)
			s.Host, s.Project, s.Worktree, s.Team = "current-host", "current-project", "current-worktree", "execution-team"
			s.SelectTeam = func(string) bool { t.Fatal("choosing a reference changed the execution team"); return false }
			check := func(draft string, rows ...composer.Reference) {
				t.Helper()
				if s.Draft != draft || !slices.EqualFunc(s.References, rows, func(a, b composer.Reference) bool {
					return a.Kind == b.Kind && a.ID == b.ID && a.Insert == b.Insert
				}) {
					t.Fatalf("draft %q with %+v, want %q with %+v", s.Draft, s.References, draft, rows)
				}
			}
			tt.Type("Ask ")
			for i := range 3 {
				tt.Type("@Res")
				tt.Frame()
				for range i {
					recipientKey(tt, ui.KeyDown)
				}
				recipientKey(tt, ui.KeyEnter)
			}
			check("Ask @Research @Research @Research ", recipient, first, second)
			if s.Host != "current-host" || s.Project != "current-project" || s.Worktree != "current-worktree" || s.Team != "execution-team" || len(actions.sent)+len(actions.guided)+len(actions.queued) != 0 {
				t.Fatal("choosing a reference moved the conversation or submitted the draft")
			}

			recipientKey(tt, ui.KeyBackspace) // trailing space
			recipientKey(tt, ui.KeyBackspace) // only the last project
			check("Ask @Research @Research ", recipient, first)
			for range len(" @Research ") {
				recipientKey(tt, ui.KeyLeft)
			}
			recipientKey(tt, ui.KeyBackspace) // only the recipient
			check("Ask  @Research ", first)
			recipientKey(tt, ui.KeyEnter)
			if len(actions.sent) != 1 || actions.sent[0].Text != "Ask  @Research" || len(actions.sent[0].References) != 1 || actions.sent[0].References[0].ID != first.ID || actions.sent[0].References[0].Kind != composer.ProjectReference {
				t.Fatalf("send did not carry only the remaining project: %+v", actions.sent)
			}
		})
	}
}

func TestDeletingProjectChipLeavesIdenticalBareText(t *testing.T) {
	uitest.Parallel(t)
	project := composer.Reference{ID: "one", Kind: composer.ProjectReference, Label: "Research"}
	tt, s, actions := recipientComposer(t, &composer.Context{References: []composer.Reference{projectPage(project)}})
	tt.Type("@Research @Res")
	tt.Frame()
	recipientKey(tt, ui.KeyEnter)
	if s.Draft != "@Research @Research " || len(s.References) != 1 {
		t.Fatalf("selecting a project left %q and %+v", s.Draft, s.References)
	}
	recipientKey(tt, ui.KeyBackspace)
	recipientKey(tt, ui.KeyBackspace)
	if s.Draft != "@Research " || len(s.References) != 0 {
		t.Fatalf("deleting a project left %q and %+v", s.Draft, s.References)
	}
	recipientKey(tt, ui.KeyEnter)
	if len(actions.sent) != 1 || actions.sent[0].Text != "@Research" || len(actions.sent[0].References) != 0 {
		t.Fatalf("bare text became a project reference: %+v", actions.sent)
	}
}
