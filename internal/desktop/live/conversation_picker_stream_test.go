package live

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A tool update may arrive with a general delivery. Retain both the
// transcript and the scrolled slash picker while the reply keeps growing.
func TestSlashPickerDuringTranscriptOutput(t *testing.T) {
	for _, host := range []string{"main", "plugin-docked"} {
		t.Run(host, func(t *testing.T) {
			id := protocol.SessionID{1}
			snapshot := protocol.DefaultConversationSnapshot()
			snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 100
			snapshot.Page = cacheTestPage(id, 1, "History")
			next := cacheTestPage(id, 2, "Review the project")
			run := next.Runs[0]
			run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
			snapshot.Page.Runs = append(snapshot.Page.Runs, run)
			snapshot.Page.Entries = append(snapshot.Page.Entries, next.Entries[0])
			for i := range 14 {
				key := fmt.Sprintf("read-%d", i)
				for j, part := range []protocol.ConversationPart{transcriptTool(key, "read_file"), transcriptResult(key, "read_file")} {
					snapshot.Page.Entries = append(snapshot.Page.Entries, protocol.ConversationEntry{
						ID: fmt.Sprintf("%s-%d", key, j), Turn: run.Turn, Author: []string{"assistant", "tool"}[j],
						Sequence: uint64(len(snapshot.Page.Entries) + 1), Parts: []protocol.ConversationPart{part},
					})
				}
			}
			draft := protocol.ConversationDraft{ID: "draft", Turn: run.Turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Writing"}}}
			snapshot.Drafts = []protocol.ConversationDraft{draft}
			r, cv, _, publish := watchCallbackTranscript(t, snapshot)
			r.initAttachments()
			defer r.closeAttachments()
			comp := r.App.Composer(cv.ID)
			comp.Focus()
			ctx := &composer.Context{Docked: true}
			for i := range 24 {
				name := fmt.Sprintf("build-%02d", i)
				ctx.Commands = append(ctx.Commands, composer.Reference{ID: "tools:" + name, Kind: composer.Skill, Label: "/" + name, Description: "Build the project"})
			}
			slot := cv.ID
			if host != "main" {
				slot = "plugin-docked/fixture/" + cv.ID
			}
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				actions := &conversationActions{r: r, c: c, cv: cv, comp: comp}
				r.App.BindSession(cv.ID, func() {
					r.beginConversationFrame()
					defer r.finishConversationFrame()
					r.conversationSeen[id] = true
					state, _ := r.conversationState(id)
					r.projectWatchedConversation(c, cv, id, state)
					r.projectControls(c, cv, comp)
					r.App.Messages.UpdateSlot(slot, cv.ID, cv.Turns, &cv.Session, actions)
					comp.Refresh()
				})
				r.drawDockedConversation(c, slot, cv, comp, ctx, actions, false, nil)
			}, 1024, 930, .5, "en", ui.TesterOptions{Dark: true})
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Type("Please use /b")
			tt.Frame()
			start, ok := tt.Find("/build-04")
			if !ok || !tt.HasText("Writing") {
				t.Fatalf("missing picker or live reply: %v", tt.Texts())
			}
			tt.Scroll(start.Center(), 0, 240)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			anchor, ok := tt.Find("/build-11")
			if !ok || anchor.Y >= start.Y+7*36 {
				t.Fatal("picker did not scroll")
			}
			before := len(tt.Remakes())
			for range 8 {
				draft.Parts = []protocol.ConversationPart{{Kind: "text", Data: " more"}}
				publish("delta", draft)
				r.App.NotifySession(cv.ID)
				for range 2 {
					tt.Frame()
					if rect, ok := tt.Find("/build-11"); !ok || rect != anchor {
						t.Fatalf("picker jumped during output: %v to %v", anchor, rect)
					}
				}
			}
			tt.Advance(time.Second)
			if !tt.HasText("Writing" + strings.Repeat(" more", 8)) {
				t.Fatalf("stream stopped updating: %v", tt.Texts())
			}
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() && (strings.Contains(rec.At, "/conversation/transcript_list.go:") || strings.Contains(rec.At, "/composer/references.go:")) {
					t.Fatalf("delivery remade mounted UI: %+v", rec)
				}
			}
		})
	}
}
