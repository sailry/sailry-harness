package live

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type inlineVideoActions struct {
	conversation.Actions
	generation, resources uint64
	opened                string
}

func (a *inlineVideoActions) TranscriptGeneration() uint64       { return a.generation }
func (a *inlineVideoActions) TranscriptPageRevision() uint64     { return 1 }
func (a *inlineVideoActions) TranscriptResourceRevision() uint64 { return a.resources }
func (a *inlineVideoActions) FileAction(file conversation.File, action conversation.FileAction) {
	if action == conversation.OpenExternal {
		a.opened = file.ID
	}
}

func TestInlineVideoFailureRetainsActionsDuringOutput(t *testing.T) {
	// An unavailable attachment fails when the stage enters the viewport.
	// Publishing a text delta must not start the resolver or lose a press.
	r := &Runtime{}
	a := &inlineVideoActions{generation: 1, resources: 1}
	state := conversation.New()
	var starts int
	session := &conversation.Session{ResolveVideo: func(stage ui.Element, id string, file conversation.File) (*ui.VideoPlayer, bool) {
		starts++
		return r.resolveConversationVideo(stage, id, file)
	}}
	turns := []conversation.Turn{{ID: "turn", User: "Render", Reply: conversation.Reply{Status: conversation.Running, Phase: conversation.Generating, Blocks: []conversation.Block{
		{Kind: conversation.FilesBlock, Files: []conversation.File{{ID: "missing", Path: "movie.mp4", Mime: "video/mp4"}}},
		{Text: "Output"},
	}}}}
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, i18n.New())
		theme.Apply(c, "", theme.Light)
		conversation.View(c, state, "session", turns, session, a)
	}, 920, 810, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	for range 4 {
		tt.Frame()
	}
	button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "files_open_system"))
	if !ok || !tt.HasText(i18n.In("en", "artifact_preview_failed")) {
		t.Fatalf("missing video fallback: %q", tt.Texts())
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	before := len(tt.Remakes())
	update := func() {
		a.generation++
		turns[0].Reply.Blocks[1].Text += " next"
		state.UpdateSession("session", turns, session, a)
		tt.Frame()
	}
	for range 6 {
		update()
	}
	tt.Release(point)
	tt.Frame()
	if starts != 1 || a.opened != "missing" {
		t.Fatalf("resolver starts=%d opened=%q", starts, a.opened)
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && (strings.Contains(rec.At, "attachments_video_view.go:") || strings.Contains(rec.At, "transcript_list.go:")) {
			t.Fatalf("video remounted: %+v", rec)
		}
	}
	a.resources++
	update()
	if starts != 2 {
		t.Fatalf("resource change started resolver %d times", starts)
	}
}
