package live

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWorkspaceImageWhileQuestionPending(t *testing.T) {
	r, source, _ := readRecoveryFixture(t)
	snapshot, session, tree := conversationLinkSnapshot(1, t.TempDir())
	r.snapshotCopy, r.snapshotRevision, r.snapshotRead = snapshot, r.controller.Revision(), true
	r.conversationSeen = map[protocol.SessionID]bool{session.ID: true}
	turn := protocol.TurnID{1}
	state := client.ConversationState{Snapshot: protocol.DefaultConversationSnapshot(), Connected: true}
	state.Snapshot.Node, state.Snapshot.Page.Session = snapshot.Node, session.ID
	state.Snapshot.Page.Runs = []protocol.ConversationRun{{Session: session.ID, Turn: turn, Worktree: tree.ID, Status: "running"}}
	r.conversationCopies = map[protocol.SessionID]conversationCopy{session.ID: {state: state, ok: true}}
	const path, prompt, option = "art/concept.png", "Which design?", "Use this design"
	ink := color.RGBA{R: 32, G: 192, B: 124, A: 255}
	pixels := image.NewRGBA(image.Rect(0, 0, 160, 100))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, pixels); err != nil {
		t.Fatal(err)
	}
	source.image, source.opens = data.Bytes(), map[protocol.StreamID]int{}
	respond := source.handle
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "download_file" {
			return respond(req)
		}
		in, ok := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
		if !ok || in.Worktree != tree.ID || in.Path != path {
			t.Errorf("wrong image source: %+v", in)
		}
		d := cardThumbnailDownload(tree.ID, path, protocol.StreamID{1}, source.image)
		if in.ThumbnailEdge == 0 {
			d.Stream, d.Thumbnail = protocol.StreamID{2}, nil
		}
		return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
	}
	cv := &viewmodel.Conversation{ID: session.ID.String()}
	cv.Session.ResolveImage, cv.Session.ResolveViewerImage = r.resolveConversationImage, r.resolveConversationViewerImage
	cv.Session.Embed = func(_, origin, dest, label string, image bool) (conversation.Embed, bool) {
		return r.chatEmbed(cv, origin, dest, label, image)
	}
	comp := r.App.Composer(cv.ID)
	ctx := &composer.Context{Activity: composer.Activity{Connected: true}}
	view := conversation.New()
	var c *ui.Context
	var actions *conversationActions
	tt := mountFixtureWindow(t, func(current *ui.Context) {
		c = current
		mountRuntimeOwner(c, r)
		theme.Apply(c, "", theme.Dark)
		actions = &conversationActions{r: r, c: c, cv: cv, comp: comp}
		windowColumn(c, func() {
			conversation.Docked(c, view, cv.ID, cv.Turns, &cv.Session, actions, func() { composer.View(c, comp, ctx, actions) })
		})
		ui.AfterFrame(func() { view.FinishFrame(); r.pruneAttachmentImages() })
	}, 1040, 760, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	tt.Frame()
	ctx.Interactions.Question = &composer.Ask{ID: "pick", Prompt: prompt, Kind: composer.AskChoice, Options: []string{option, "Try another"}}
	cv.Turns = []conversation.Turn{{ID: turn.String(), User: "Show the preview", Reply: conversation.Reply{Status: conversation.Running, Phase: conversation.WaitingUser, Blocks: []conversation.Block{
		{Kind: conversation.TextBlock, SourceTurn: turn.String(), Text: "![Concept](" + path + ")"},
		{Kind: conversation.QuestionBlock, Question: &conversation.Question{CallID: "pick", Prompt: prompt, State: conversation.QuestionPending}},
	}}}}
	view.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
	comp.Refresh()
	tt.Frame()
	tt.Frame()
	// Only deliver worker completions. No transcript, composer or session refresh.
	drain := func() {
		r.workers.Wait()
		c.Post(func() { drainRuntimeQueue(r, c) })
		tt.Frame()
	}
	drain()
	tile, ok := tt.AccessByRole(ui.RoleButton, "concept.png")
	pt := tile.Bounds.Center()
	if !ok || !tt.HasText(option) || tt.Image().RGBAAt(int(pt.X), int(pt.Y)) != ink || source.opens[protocol.StreamID{1}] != 1 || source.opens[protocol.StreamID{2}] != 0 {
		t.Fatalf("missing image beside the open question: %v, reads %v, %q", tile.Bounds, source.opens, tt.Texts())
	}
	tt.ClickAt(pt)
	tt.Frame()
	drain()
	if !tt.HasText("100%") || source.opens[protocol.StreamID{2}] != 1 || tt.Image().RGBAAt(520, 380) != ink {
		t.Fatalf("original not shown: reads %v, %q", source.opens, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText(option) {
		if err := tt.Click(i18n.In("en", "question_reply")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if tt.HasText("100%") || !tt.HasText(option) {
		t.Fatalf("lost pending question after preview: %q", tt.Texts())
	}
}
