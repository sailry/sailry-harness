package sidebar

import (
	"slices"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func requestDelete(t *testing.T, s *State, targets ...*viewmodel.Conversation) {
	t.Helper()
	var ctx *ui.Context
	tt := ui.NewTester(func() { ctx = ui.Current() }, 300, 200)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	ctx.Post(func() { s.confirmDelete(ctx, targets...) })
	tt.Frame()
	if writes := tt.OwnedWrites(); len(writes) > 0 {
		t.Fatalf("render-time deletion request: %v", writes)
	}
}

func TestConfirmDeleteKeepsShownHostAndRevision(t *testing.T) {
	row := &viewmodel.Conversation{ID: "shared", Node: "first", Revision: 5, Title: "First host session"}
	s := New(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{row}}, row.ID)
	var removed []*viewmodel.Conversation
	s.Actions = &Actions{Delete: func(targets []*viewmodel.Conversation) { removed = targets }}
	requestDelete(t, s, row)
	if !s.confirm.open || s.confirm.message != i18n.In("en", "session_delete_private_named", "name", row.Title) || len(removed) != 0 {
		t.Fatalf("single private session prompt = %q, removed = %v", s.confirm.message, removed)
	}
	row.Node, row.Revision = "second", 7
	s.confirm.run()
	if len(removed) != 1 || removed[0].ID != "shared" || removed[0].Node != "first" || removed[0].Revision != 5 {
		t.Fatalf("confirmation changed its target: %+v", removed)
	}
}

func TestConfirmDeleteNamesRunningSessionsOnce(t *testing.T) {
	idle := &viewmodel.Conversation{ID: "idle", Node: "local", Revision: 1, Title: "Idle"}
	running := &viewmodel.Conversation{ID: "running", Node: "local", Revision: 2, Title: "Running", Status: viewmodel.Running}
	waiting := &viewmodel.Conversation{ID: "waiting", Node: "local", Revision: 3, Title: "Waiting", Status: viewmodel.Waiting}
	for _, test := range []struct {
		name    string
		targets []*viewmodel.Conversation
		want    string
	}{
		{"idle", []*viewmodel.Conversation{idle}, i18n.In("en", "session_delete_private_named", "name", idle.Title)},
		{"one running", []*viewmodel.Conversation{running}, i18n.In("en", "session_delete_private_named", "name", running.Title) + " " + i18n.In("en", "session_delete_running_one")},
		{"batch", []*viewmodel.Conversation{idle, running, waiting}, i18n.In("en", "session_delete_many_confirm", "count", 3) + " " + i18n.In("en", "session_delete_running_many", "count", 2)},
		{"idle batch", []*viewmodel.Conversation{idle, idle}, i18n.In("en", "session_delete_many_confirm", "count", 2)},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := New(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{idle, running, waiting}}, idle.ID)
			var removed []*viewmodel.Conversation
			s.Actions = &Actions{Delete: func(rows []*viewmodel.Conversation) { removed = rows }}
			requestDelete(t, s, test.targets...)
			if !s.confirm.open || s.confirm.message != test.want {
				t.Fatalf("prompt = %q, want %q", s.confirm.message, test.want)
			}
			s.confirm.run()
			if len(removed) != len(test.targets) {
				t.Fatalf("removed %d of %d targets", len(removed), len(test.targets))
			}
		})
	}
}

func TestSidebarBatchDeleteConfirmsCapturedTargetsOnce(t *testing.T) {
	first := &viewmodel.Conversation{Node: "local", ID: "shared", Revision: 5}
	second := &viewmodel.Conversation{Node: "remote", ID: "shared", Revision: 8}
	other := &viewmodel.Conversation{Node: "local", ID: "other", Revision: 12}
	targets := []*viewmodel.Conversation{first, second}
	s := New(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{first, second, other}}, first.ID)
	var removals [][]*viewmodel.Conversation
	s.Actions = &Actions{Delete: func(rows []*viewmodel.Conversation) { removals = append(removals, rows) }}
	var prompts []kit.Confirmation
	var answer func(int)
	const label = "Selected sessions"
	tt := ui.NewTester(func() {
		c := ui.Current()
		kit.BindConfirmations(c, func(request kit.Confirmation, done func(int)) {
			prompts = append(prompts, request)
			answer = done
		})
		ui.ButtonBase().Key("selection").Label(label).Style(st.Size(160, 28)).ContextMenu(func(m *ui.Menu) {
			s.BatchSessionMenu(c, m, targets)
		})
		Dialogs(c, s)
	}, 300, 200)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	chooseDelete := func() {
		t.Helper()
		if err := tt.RightClick(label); err != nil {
			t.Fatal(err)
		}
		want := []string{i18n.In("en", "workspace_archive"), i18n.In("en", "session_delete")}
		if menu := tt.Menu(); !slices.Equal(menu, want) {
			t.Fatalf("batch menu = %v, want %v", menu, want)
		}
		if err := tt.ChooseMenuItem(i18n.In("en", "session_delete")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	chooseDelete()
	wantMessage := i18n.In("en", "session_delete_many_confirm", "count", 2)
	if len(prompts) != 1 || prompts[0].Message != wantMessage || len(removals) != 0 {
		t.Fatalf("choosing delete: prompts=%v removals=%v, want one prompt %q before deleting", prompts, removals, wantMessage)
	}
	answer(0)
	tt.Frame()
	if s.confirm.open || len(prompts) != 1 || len(removals) != 0 {
		t.Fatal("cancel did not discard the batch")
	}
	chooseDelete()
	if len(prompts) != 2 || len(removals) != 0 {
		t.Fatal("opening another delete prompt submitted a deletion")
	}
	first.Node, first.Revision = "elsewhere", 6
	targets[1] = other
	s.SelectOn(other.Node, other.ID)
	answer(1)
	tt.Frame()
	tt.Frame()
	if len(prompts) != 2 || len(removals) != 1 || s.confirm.open || s.Selected != other.ID {
		t.Fatalf("confirmation: prompts=%d removals=%d open=%t selected=%q", len(prompts), len(removals), s.confirm.open, s.Selected)
	}
	got := removals[0]
	if len(got) != 2 || got[0].Node != "local" || got[0].ID != "shared" || got[0].Revision != 5 ||
		got[1].Node != "remote" || got[1].ID != "shared" || got[1].Revision != 8 {
		t.Fatalf("batch deletion did not keep both host revisions: %+v", got)
	}
}

func TestPreviewBatchDeletePreservesRemainingHost(t *testing.T) {
	selected := &viewmodel.Conversation{Node: "local", ID: "shared"}
	remaining := &viewmodel.Conversation{Node: "remote", ID: "shared"}
	projectRow := &viewmodel.Conversation{Node: "local", ID: "project-session"}
	localProject := &viewmodel.Project{ID: "local-project", Host: "local", Conversations: []*viewmodel.Conversation{selected, projectRow}}
	remoteProject := &viewmodel.Project{ID: "remote-project", Host: "remote", Conversations: []*viewmodel.Conversation{remaining}}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{localProject, remoteProject}}, "")
	s.SelectOn(selected.Node, selected.ID)
	requestDelete(t, s, selected, projectRow)
	if s.Current() != selected || len(localProject.Conversations) != 2 || len(remoteProject.Conversations) != 1 {
		t.Fatal("prompt changed the preview before confirmation")
	}
	s.confirm.run()
	if s.Current() != remaining || len(localProject.Conversations) != 0 || !slices.Equal(remoteProject.Conversations, []*viewmodel.Conversation{remaining}) {
		t.Fatal("confirming the batch did not preserve the remaining host's session")
	}
}
