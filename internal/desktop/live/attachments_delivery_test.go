package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPublicationDeliveryBoundary(t *testing.T) {
	r := &Runtime{ctx: t.Context()}
	r.initAttachments()
	defer r.closeAttachments()
	session, tree := protocol.SessionID{1}, protocol.WorktreeID{2}
	prior, current, joined := protocol.TurnID{3}, protocol.TurnID{4}, protocol.TurnID{5}
	state := client.ConversationState{Connected: true, Snapshot: protocol.DefaultConversationSnapshot()}
	page := &state.Snapshot.Page
	page.Session = session
	for i, id := range []protocol.TurnID{prior, current, joined} {
		run := protocol.DefaultConversationRun()
		run.Session, run.Worktree, run.Turn, run.Sequence = session, tree, id, uint64(i+1)
		run.Kind, run.Status = protocol.ConversationRunKindTask, protocol.ConversationStatusCompleted
		page.Runs = append(page.Runs, run)
	}
	page.Runs[2].Joined = &current
	add := func(turn protocol.TurnID, id, author, kind string, data any) {
		e := protocol.DefaultConversationEntry()
		e.Turn, e.ID, e.Author, e.Sequence = turn, id, author, uint64(len(page.Entries)+1)
		e.Parts = []protocol.ConversationPart{{Kind: kind, Data: data}}
		page.Entries = append(page.Entries, e)
	}
	publish := func(turn protocol.TurnID, id string, version uint32, fail bool) {
		call := protocol.DefaultConversationPartToolCallPayload()
		call.Name, call.ID, call.Presentation = "write_brief", &id, protocol.ToolPresentationHidden
		add(turn, id+"-call", "assistant", "tool_call", call)
		summary := protocol.DefaultToolDetailSummary()
		summary.Published, summary.HasDetails, summary.Revision = true, true, id
		if fail {
			summary.Failure = &protocol.ToolFailure{}
		}
		artifact := protocol.ArtifactSummary{ID: protocol.ArtifactID{6}, Title: "review", Kind: protocol.ArtifactKindPreview, Revision: version}
		summary.Publications = []protocol.ToolDetailPublication{
			{Index: 0, Block: protocol.ToolContentBlock{Kind: "artifact", Data: protocol.ToolContentBlockArtifactPayload{Artifact: artifact}}},
			{Index: 1, Block: protocol.ToolContentBlock{Kind: "file", Data: protocol.ToolContentFile{Path: "report.pdf", Revision: &id}}},
			{Index: 2, Block: protocol.ToolContentBlock{Kind: "file", Data: protocol.ToolContentFile{Path: "chart.png", Revision: &id}}},
		}
		result := protocol.DefaultConversationPartToolResultPayload()
		result.Name, result.ID, result.Summary = call.Name, &id, &summary
		add(turn, id, "tool", "tool_result", result)
	}
	publish(prior, "history", 1, false)
	publish(current, "draft", 2, false)
	publish(joined, "final", 3, false)
	publish(current, "invalid", 4, true)
	add(current, "answer", "assistant", "text", "Summary")
	for _, status := range []protocol.ConversationStatus{"running", "stopping", "cancelled", "failed", "interrupted", "completed", "running"} {
		t.Run(string(status), func(t *testing.T) {
			page.Runs[1].Status = status
			cv := &viewmodel.Conversation{ID: session.String()}
			cv.Turns, cv.Session, cv.Waiting, cv.Queue = Conversation(state)
			if len(cv.Turns) != 2 {
				t.Fatalf("expected two visible turns, got %d", len(cv.Turns))
			}
			cv.Turns[1].Files = []conversation.File{{ID: "uploaded", Path: "user.png"}}
			for range 2 {
				r.projectConversationAssets(cv, state, attachmentParts(*page))
			}
			if len(cv.Turns[1].Images) != 1 || cv.Turns[1].Images[0].ID != "uploaded" {
				t.Fatal("lost or duplicated user image")
			}
			for n, turn := range cv.Turns {
				var files []conversation.File
				var images []conversation.Image
				var links int
				for _, block := range turn.Reply.Blocks {
					if block.Kind == conversation.TextBlock && len(files) > 0 {
						t.Fatal("publication before final text")
					}
					files = append(files, block.Files...)
					images = append(images, block.Images...)
					for _, call := range block.Calls {
						if call.Output == nil {
							continue
						}
						for _, link := range call.Output.Publications {
							if _, ok := r.attachmentDescriptor(cv.ID, link.ID); !ok || link.Image != nil {
								t.Fatalf("detail link not bound or eager thumbnail: %+v", link)
							}
							links++
						}
					}
				}
				if links != (n+1)*3 {
					t.Fatalf("turn %d: got %d tool links", n, links)
				}
				if n == 1 && status != "completed" && status != "cancelled" {
					if len(files)+len(images) != 0 {
						t.Fatal("premature publication")
					}
					continue
				}
				if len(files) != 2 || len(images) != 1 || files[0].Image == nil {
					t.Fatalf("incorrect publications: files=%+v images=%+v", files, images)
				}
				doc, _ := r.attachmentDescriptor(cv.ID, files[0].ID)
				if doc.artifact == nil || doc.artifact.Revision != []uint32{1, 3}[n] {
					t.Fatal("wrong document revision")
				}
				for _, id := range []string{files[1].ID, images[0].ID} {
					file, _ := r.attachmentDescriptor(cv.ID, id)
					if file.revision == nil || *file.revision != []string{"history", "final"}[n] {
						t.Fatal("wrong file revision")
					}
				}
			}
		})
	}
}
