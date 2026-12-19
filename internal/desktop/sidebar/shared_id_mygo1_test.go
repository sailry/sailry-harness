//go:build mygo1

package sidebar

import (
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// A click on one host's row selects that host's session and marks its row
// alone, though the other host lists a session of the same ID first.
func TestSelectionKeepsTheClickedHost(t *testing.T) {
	local := &viewmodel.Conversation{Node: "local", ID: "shared", Title: "Local shared"}
	remote := &viewmodel.Conversation{Node: "remote", ID: "shared", Title: "Remote shared"}
	other := &viewmodel.Conversation{Node: "local", ID: "other", Title: "Other"}
	s := New(&viewmodel.Data{Projects: []*viewmodel.Project{
		{Host: "local", ID: "local-proj", Name: "Local Project", Conversations: []*viewmodel.Conversation{local, other}},
		{Host: "remote", ID: "remote-proj", Name: "Remote Project", Conversations: []*viewmodel.Conversation{remote}},
	}}, other.ID)
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill)).Children(func() { View(c, s) })
	}, 300, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	tt.SetLocale("en")
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	settle()

	if err := tt.Click(remote.Title); err != nil {
		t.Fatal(err)
	}
	settle()
	if s.Selected != "shared" || s.SelectedNode() != "remote" || s.Current() != remote || s.current != remote {
		t.Fatalf("remote row selected %q on %q, current %+v", s.Selected, s.SelectedNode(), s.Current())
	}
	if !s.TakeShown() {
		t.Error("the click did not ask the shell to show the session")
	}

	if err := tt.Click(local.Title); err != nil {
		t.Fatal(err)
	}
	settle()
	if s.Selected != "shared" || s.SelectedNode() != "local" || s.current != local {
		t.Fatalf("local row selected %q on %q", s.Selected, s.SelectedNode())
	}

	// Setting Selected to another ID, as recovery and the shell do, drops the
	// host; an ID alone finds the first of it, as before.
	s.SelectOn("remote", "shared")
	s.Selected = other.ID
	if s.SelectedNode() != "" || s.Current() != other {
		t.Error("a bare ID kept the previous selection's host")
	}
	s.Selected = "shared"
	if s.Current() != local {
		t.Error("a bare shared ID did not find its first session")
	}
	// A named host's session missing from the rows marks none of another host.
	s.SelectOn("gone", "shared")
	if s.Current() != nil {
		t.Error("an unlisted host's selection marked another host's row")
	}
}
