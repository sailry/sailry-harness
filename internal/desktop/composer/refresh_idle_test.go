package composer

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestComposerUnchangedDeliveryDoesNotRepaint(t *testing.T) {
	for _, scenario := range []string{"empty", "populated", "workspace"} {
		t.Run(scenario, func(t *testing.T) {
			active := scenario == "populated"
			s := New("demo")
			ctx := &Context{Models: []Model{{ID: "demo"}}}
			if active {
				s.Dictation.Chat = &VoiceChat{Caption: "Original"}
				ctx.EndControls = []EndControl{{Caption: func(c *ui.Context, v ControlContext) { ui.Text(v.ChatCaption) }}}
				s.Draft = "@file"
				s.References = []Reference{{Kind: File, ID: "file", Label: "file"}}
				ctx.Hosts = []Host{{ID: "one", Name: "Local"}, {ID: "two", Name: "Remote"}}
			}
			if scenario == "workspace" {
				ctx.Docked = true
				ctx.WorkspaceProject = &WorkspaceProjectPicker{Node: "node", Selected: "one"}
				ctx.Projects = []Project{{Host: "node", ID: "one", Name: "First"}, {Host: "node", ID: "two", Name: "Second"}}
			}
			tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 1040, 620, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Advance(time.Second)
			tt.Frame()
			if active && (!tt.HasExactText("Original") || !tt.HasExactText("Local") || len(s.References) == 0) {
				t.Fatalf("missing controls: %v", tt.Texts())
			}
			before := tt.Stats()
			start := len(tt.Remakes())
			for range 8 {
				ctx.Hosts = slices.Clone(ctx.Hosts)
				if ctx.WorkspaceProject != nil {
					updated := *ctx.WorkspaceProject
					updated.Select = func(id string) { updated.Selected = id }
					ctx.WorkspaceProject = &updated
				}
				s.Refresh()
				if tt.FrameRequested() {
					t.Fatal("unchanged delivery requested a frame")
				}
				tt.Frame()
			}
			after := tt.Stats()
			if before.Painted != after.Painted || before.Measured != after.Measured || len(tt.Remakes()) != start {
				t.Errorf("unchanged update: painted=%d measured=%d remakes=%v", after.Painted-before.Painted, after.Measured-before.Measured, tt.Remakes()[start:])
			}
			if scenario == "workspace" {
				if err := tt.Click("First"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click("Second"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if ctx.WorkspaceProject.Selected != "two" || !tt.HasExactText("Second") {
					t.Fatalf("stale picker: %v", tt.Texts())
				}
			}
			if active {
				s.References = nil
				s.Refresh(DraftPart)
				tt.Frame()
				if tt.Stats().Painted == after.Painted || s.Draft != "@file" {
					t.Fatal("removing the chip did not repaint the unchanged text")
				}
				s.Dictation.Chat.Caption = "Changed"
				ctx.Hosts[0].Name = "Renamed"
				s.Refresh(VoiceCaptionPart, LocationPart)
				tt.Frame()
				if !tt.HasExactText("Changed") || !tt.HasExactText("Renamed") {
					t.Fatal(tt.Texts())
				}
			}
		})
	}
}

func TestComposerSnapshotSlotsFollowRendererChanges(t *testing.T) {
	s := New("demo")
	ctx := &Context{}
	tt := uitest.Fast(func(c *ui.Context) { View(c, s, ctx, &discussionActions{}) }, 1040, 620, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for _, label := range []string{"one", "two"} {
		ctx.OutputDestination = func(*ui.Context) { ui.Text("destination " + label) }
		ctx.CheckoutControl = func(*ui.Context, bool) { ui.Text("checkout " + label) }
		s.Refresh(LocationPart, ToolbarPart)
		tt.Frame()
		if !tt.HasExactText("destination "+label) || !tt.HasExactText("checkout "+label) {
			t.Fatal(tt.Texts())
		}
	}
	ctx.OutputDestination = nil
	ctx.CheckoutControl = nil
	s.Refresh()
	tt.Frame()
	if tt.HasExactText("destination two") || tt.HasExactText("checkout two") {
		t.Fatal(tt.Texts())
	}
}
