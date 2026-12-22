package projectsdesktop

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestProjectOverviewCenteredInMainPane(t *testing.T) {
	const paneX = 248
	for _, tc := range []struct {
		name          string
		width, height int
		scroll        bool
	}{
		{"wide", 1200, 640, false},
		{"narrow", 400, 220, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := &viewmodel.Project{Name: "Example", Path: "/example", Branch: "main"}
			state := &shell.ProjectOverview{Actions: shell.ProjectActions{
				NewSession:  func(*viewmodel.Project) {},
				NewTerminal: func(*viewmodel.Project) {},
				Terminals:   func() []shell.ProjectTerminal { return nil },
			}}
			tt := uitest.Fast(func(c *ui.Context) {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 0, 0, paneX)).Children(func() {
					renderOverview(c, state, shell.ProjectView{Project: project, HostName: "Local"})
				})
			}, paneX+tc.width, tc.height, "en")
			t.Cleanup(tt.Close)

			center := paneX + float32(tc.width)/2
			left := center - float32(min(theme.ContentWidth, tc.width-2*24))/2
			if title, ok := tt.Find(project.Name); !ok || title.X != left {
				t.Fatalf("project title = %+v, want left edge at %g", title, left)
			}
			if tc.scroll {
				tt.Scroll(ui.Point{X: center, Y: 100}, 0, 1000)
				tt.Frame()
			}
			empty, ok := tt.Find(i18n.In("en", "project_sessions_empty"))
			if !ok || empty.Y < 0 || empty.Y+empty.H > float32(tc.height) {
				t.Fatalf("empty state not visible: %+v", empty)
			}
			if x := empty.X + empty.W/2; x < center-1 || x > center+1 {
				t.Fatalf("empty state centered at %g, want main pane center %g", x, center)
			}
		})
	}
}

func TestOverviewPressSurvivesEquivalentDeliveryAndOpensLatestSession(t *testing.T) {
	session := viewmodel.Conversation{ID: "s", Title: "Original"}
	current := &viewmodel.Project{Name: "Project", Conversations: []*viewmodel.Conversation{&session}}
	var opened *viewmodel.Conversation
	state := &shell.ProjectOverview{Actions: shell.ProjectActions{OpenSession: func(cv *viewmodel.Conversation, done func(bool)) { opened = cv; done(true) }}}
	rev := ui.NewSignal(0)
	tt := uitest.Fast(func(c *ui.Context) {
		renderOverview(c, state, shell.ProjectView{Project: current, Current: func() *viewmodel.Project { return current }, Observe: func() { rev.Get() }})
	}, 900, 650, "en")
	t.Cleanup(tt.Close)
	bounds, ok := tt.Find("Original")
	if !ok {
		t.Fatal("missing row")
	}
	tt.Press(bounds.Center(), 0)
	next := session
	current = &viewmodel.Project{Name: "Project", Conversations: []*viewmodel.Conversation{&next}}
	rev.Set(1)
	tt.Frame()
	tt.Release(bounds.Center())
	tt.Frame()
	if opened != &next {
		t.Fatalf("opened %p, want latest session %p", opened, &next)
	}
	next.Title = "Updated"
	rev.Set(2)
	tt.Frame()
	if _, ok := tt.Find("Updated"); !ok {
		t.Fatal("rename did not reach row")
	}
}
