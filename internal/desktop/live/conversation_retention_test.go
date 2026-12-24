package live

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConversationFeedRetainsMountedResources(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
	snapshot.Page = cacheTestPage(id, 1, "History")
	const url = "https://example.test/fixture.png"
	const late = "sailry-image:picture-3/0"
	const absent = "sailry-image:picture-3/1"
	snapshot.Page.Entries[1].Parts[0].Data = "Previous answer\n\n```go\nvar chartReady = true\n```\n\n![Plot](" + url + ")\n\n![Pending](" + late + ")\n\n![Second](" + absent + ")\n\n| Check | State |\n| --- | --- |\n| Chart | Visible |"
	next := cacheTestPage(id, 2, "New question")
	run := next.Runs[0]
	run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
	snapshot.Page.Runs = append(snapshot.Page.Runs, run)
	snapshot.Page.Entries = append(snapshot.Page.Entries, next.Entries[0])
	draft := protocol.ConversationDraft{ID: "draft", Turn: run.Turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Writing"}}}
	snapshot.Drafts = []protocol.ConversationDraft{draft}
	r, cv, _, publish := watchCallbackTranscript(t, snapshot)
	r.initAttachments()
	defer r.closeAttachments()
	var actions *conversationActions
	var embeds, lateReads, otherReads int
	var resolved string
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		actions = &conversationActions{r: r, c: c, cv: cv, comp: r.App.Composer(cv.ID)}
		r.App.BindSession(cv.ID, func() {
			r.beginConversationFrame()
			defer r.finishConversationFrame()
			r.conversationSeen[id] = true
			state, _ := r.conversationState(id)
			r.projectWatchedConversation(c, cv, id, state)
			r.projectControls(c, cv, actions.comp)
			cv.Session.Embed = func(_, turn, dest, label string, image bool) (conversation.Embed, bool) {
				embed, ok := r.chatEmbed(cv, turn, dest, label, image)
				switch dest {
				case late:
					lateReads++
					if embed.Image != nil {
						resolved = embed.Image.ID
					}
				case absent:
					otherReads++
				default:
					embeds++
				}
				return embed, ok
			}
			// Resolve metadata only; this fixture must never start a remote download.
			r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
		})
		conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions)
	}, 900, 1050, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	revision, page, n := actions.TranscriptResourceRevision(), actions.TranscriptPageRevision(), embeds
	if revision == 0 || page == 0 || n == 0 || !tt.HasText("Chart") || !tt.HasText("Writing") {
		t.Fatalf("invalid projection resource=%d page=%d embeds=%d: %q", revision, page, n, tt.Texts())
	}
	for i := 1; i <= 3; i++ {
		old := actions.TranscriptGeneration()
		before := len(tt.Remakes())
		draft.Parts = []protocol.ConversationPart{{Kind: "text", Data: " more"}}
		publish("delta", draft)
		r.App.NotifySession(cv.ID)
		tt.Frame()
		tt.Advance(time.Second)
		if actions.TranscriptGeneration() == old || !tt.HasText("Writing"+strings.Repeat(" more", i)) {
			t.Fatalf("delta %d was lost: %q", i, tt.Texts())
		}
		if actions.TranscriptPageRevision() != page || actions.TranscriptResourceRevision() != revision || embeds != n {
			t.Fatalf("delta %d rebound resources: page=%d revision=%d embeds=%d", i, actions.TranscriptPageRevision(), actions.TranscriptResourceRevision(), embeds)
		}
		if d, ok := r.attachmentDescriptor(cv.ID, "remote/"+url); !ok || d.remoteURL != url {
			t.Fatal("retained image lost its original source")
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Fatalf("delta rebuilt retained row: %v", rec)
			}
		}
	}
	cache := r.attachmentImages(cv.ID)
	cache.layoutChanged(attachmentKey(cv.ID, "another"))
	tt.Frame()
	if embeds != n {
		t.Fatal("unrelated image layout refreshed the mounted plot")
	}
	run.Status = protocol.ConversationStatusStopping
	publish("run", run)
	r.App.NotifySession(cv.ID)
	tt.Frame()
	if actions.TranscriptResourceRevision() != revision || embeds != n || cv.Turns[1].Reply.Status != conversation.Stopping {
		t.Fatalf("status update disturbed history or was lost: revision=%d embeds=%d status=%v", actions.TranscriptResourceRevision(), embeds, cv.Turns[1].Reply.Status)
	}
	queue := snapshot.Page.Queue
	queue.Revision++
	queue.Paused = true
	publish("queue", queue)
	r.App.NotifySession(cv.ID)
	tt.Frame()
	if actions.TranscriptResourceRevision() != revision || embeds != n {
		t.Fatal("queue changed historical resources")
	}
	entry := next.Entries[1]
	publish("entry", entry)
	r.App.NotifySession(cv.ID)
	tt.Frame()
	if actions.TranscriptResourceRevision() != revision || embeds != n || !tt.HasText("Accepted reply") {
		t.Fatalf("appending another turn disturbed history or dropped text: revision=%d embeds=%d %q", actions.TranscriptResourceRevision(), embeds, tt.Texts())
	}
	if lateReads == 0 || otherReads == 0 || resolved != "" {
		t.Fatalf("missing references were not observed: %d %d %q", lateReads, otherReads, resolved)
	}
	initialLate, initialOther := lateReads, otherReads
	for i := 1; i <= 4; i++ {
		name := fmt.Sprintf("picture-%d", i)
		before := len(tt.Remakes())
		entry.Sequence++
		entry.ID, entry.Author = "call-"+name, "assistant"
		entry.Parts = []protocol.ConversationPart{transcriptTool(name, "read_file")}
		publish("entry", entry)
		r.App.NotifySession(cv.ID)
		tt.Frame()
		entry.Sequence++
		entry.ID, entry.Author = "result-"+name, "tool"
		result := transcriptResult(name, "read_file").Data.(protocol.ConversationPartToolResultPayload)
		attachment := protocol.Attachment{ID: protocol.AttachmentID{byte(i)}, Spec: protocol.AttachmentSpec{Name: "a.png", MediaType: "image/png", Size: 64}}
		result.Images = []protocol.ConversationImage{{Entry: entry.ID, Attachment: attachment}}
		entry.Parts = []protocol.ConversationPart{{Kind: "tool_result", Data: result}}
		publish("entry", entry)
		r.App.NotifySession(cv.ID)
		tt.Frame()
		if i == 3 {
			initialLate++
		}
		if lateReads != initialLate || otherReads != initialOther || i >= 3 && resolved != (protocol.AttachmentID{3}).String() {
			t.Fatalf("tool image %d notified the wrong Markdown placement: late=%d/%d other=%d/%d image=%q", i, lateReads, initialLate, otherReads, initialOther, resolved)
		}
		if actions.TranscriptResourceRevision() != revision || embeds != n {
			t.Fatalf("tool image %d rebuilt unrelated resources: revision=%d, embeds=%d", i, actions.TranscriptResourceRevision(), embeds)
		}
		if d, ok := r.attachmentDescriptor(cv.ID, "remote/"+url); !ok || d.remoteURL != url {
			t.Fatal("appending a tool image removed the previous source")
		}
		image, ok := r.chatEmbed(cv, run.Turn.String(), "sailry-image:"+name+"/0", "", true)
		if !ok || image.Image == nil || image.Image.ID != attachment.ID.String() {
			t.Fatal("new tool image did not resolve")
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Fatalf("tool image rebuilt retained row: %v", rec)
			}
		}
	}
	key := attachmentKey(cv.ID, "remote/"+url)
	cache.failed[key] = true
	before := embeds
	cache.layoutChanged(key)
	tt.Frame()
	if embeds == before || !tt.HasText("Chart") {
		t.Fatalf("image failure did not refresh the affected embed: %q", tt.Texts())
	}
	r.replaceTranscriptAttachmentSources(id)
	if _, ok := r.attachmentDescriptor(cv.ID, "remote/"+url); ok {
		t.Fatal("released feed retained remote registration")
	}
}

func TestTranscriptQueueAttachmentBinding(t *testing.T) {
	id := protocol.SessionID{1}
	feed := &conversationFeed{}
	r := &Runtime{conversationFeeds: map[protocol.SessionID]*conversationFeed{id: feed}, attachments: &attachmentState{files: map[string]attachmentDescriptor{}}}
	file := protocol.Attachment{ID: protocol.AttachmentID{1}}
	page := protocol.DefaultConversationPage()
	page.Session = id
	page.Runs = []protocol.ConversationRun{{Turn: protocol.TurnID{1}, Input: &protocol.ConversationSentInput{Attachments: []protocol.Attachment{file}}}}
	file.ID = protocol.AttachmentID{2}
	page.Queue.Items = []protocol.ConversationPending{{Turn: protocol.TurnID{2}, Attachments: []protocol.Attachment{file}}}
	bind := func(page protocol.ConversationPage) {
		p := &preparedConversation{controls: controlFacts(page)}
		p.state.Snapshot.Page = page
		r.bindTranscriptPage(id, p)
	}
	bind(page)
	before := feed.resourceRevision
	copyPage := page
	copyPage.Runs = []protocol.ConversationRun{page.Runs[0]}
	input := *page.Runs[0].Input
	copyPage.Runs[0].Input = &input
	copyPage.Queue.Items = []protocol.ConversationPending{page.Queue.Items[0]}
	if !samePageMetadata(page, copyPage) {
		t.Fatal("detached input and queue invalidated the page")
	}
	copyPage.Queue.Items[0].Attachments = nil
	if samePageMetadata(page, copyPage) {
		t.Fatal("replacement snapshot kept stale queue attachment")
	}
	bind(copyPage)
	if _, ok := r.attachmentDescriptor(id.String(), file.ID.String()); ok || feed.resourceRevision != before {
		t.Fatal("queue removal kept the file or invalidated history")
	}
	input.Attachments = nil
	if samePageMetadata(page, protocol.ConversationPage{Session: id, Runs: copyPage.Runs, Queue: page.Queue, Revision: page.Revision}) {
		t.Fatal("replacement input was ignored")
	}
}

func TestTranscriptAppendRetainsOnlyUnchangedSources(t *testing.T) {
	page := cacheTestPage(protocol.SessionID{1}, 1, "Original")
	next := page
	next.Runs = append([]protocol.ConversationRun(nil), page.Runs...)
	next.Runs[0].Revision++
	next.Entries = append(append([]protocol.ConversationEntry(nil), page.Entries...), protocol.ConversationEntry{ID: "tool", Parts: []protocol.ConversationPart{{Kind: "tool_call"}}})
	if !retainsTranscriptSources(page, next) || samePageMetadata(page, next) {
		t.Fatal("tool append should only invalidate page metadata")
	}
	feed := &conversationFeed{boundPage: page}
	if feed.retainsAppendedSources(next, []attachmentPart{{entry: len(page.Entries)}}) {
		t.Fatal("new resource ignored")
	}
	attachment := protocol.Attachment{ID: protocol.AttachmentID{9}}
	next.Entries[len(page.Entries)].Parts = []protocol.ConversationPart{{Kind: "image", Data: protocol.ConversationImage{Attachment: attachment}}}
	if !feed.retainsAppendedSources(next, attachmentParts(next)) {
		t.Fatal("a fresh image invalidated unrelated sources")
	}
	feed.sources = map[string]attachmentDescriptor{attachmentKey(page.Session.String(), attachment.ID.String()): {attachment: &attachment}}
	if feed.retainsAppendedSources(next, attachmentParts(next)) {
		t.Fatal("an existing attachment changed identity without invalidation")
	}
	next.Runs = append(next.Runs, protocol.ConversationRun{Turn: protocol.TurnID{2}, Worktree: page.Runs[0].Worktree})
	if !retainsTranscriptSources(page, next) {
		t.Fatal("new run invalidated the previous turn")
	}
	next.Entries = next.Entries[:len(page.Entries)]
	next.Runs[1].Input = &protocol.ConversationSentInput{Attachments: []protocol.Attachment{{ID: protocol.AttachmentID{2}}}}
	if !feed.retainsAppendedSources(next, attachmentParts(next)) {
		t.Fatal("fresh input attachment invalidated previous work")
	}
	next.Runs[1].Input.Attachments[0] = attachment
	next.Runs[1].Input.Attachments[0].Spec.Name = "different.txt"
	if feed.retainsAppendedSources(next, attachmentParts(next)) {
		t.Fatal("changed input attachment reused a previous source")
	}
	next.Runs[1].Input = nil
	next.Runs[1].Worktree[0]++
	if retainsTranscriptSources(page, next) {
		t.Fatal("new root ignored")
	}
	next.Runs = next.Runs[:1]
	next.Runs[0].Worktree[0]++
	if retainsTranscriptSources(page, next) {
		t.Fatal("worktree change ignored")
	}
	next.Runs[0] = page.Runs[0]
	next = protocol.Clone(next)
	if !retainsTranscriptSources(page, next) {
		t.Fatal("unchanged entries detached by a fresh snapshot lost their sources")
	}
	next.Entries[0].Parts = []protocol.ConversationPart{{Kind: "text", Data: "Correction"}}
	if retainsTranscriptSources(page, next) {
		t.Fatal("replacement ignored")
	}
}

func TestToolPublicationsAndSendAnimationStayLocal(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
	page := cacheTestPage(id, 1, "Check files")
	run := &page.Runs[0]
	run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
	page.Entries = page.Entries[:1]
	picture := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{Name: "example.png", MediaType: "image/png", Revision: "initial"}}
	page.Entries[0].Parts = append(page.Entries[0].Parts, protocol.ConversationPart{Kind: "attachment", Data: picture})
	entry := func(author string, parts ...protocol.ConversationPart) protocol.ConversationEntry {
		n := len(page.Entries) + 1
		next := protocol.ConversationEntry{ID: fmt.Sprintf("event-%d", n), Turn: run.Turn, Sequence: uint64(n), Author: author, Parts: parts}
		page.Entries = append(page.Entries, next)
		return next
	}
	for i := range 10 {
		call := fmt.Sprint(i)
		entry("assistant", protocol.ConversationPart{Kind: "text", Data: "Inspect " + call}, transcriptTool(call, "read_fixture"))
		entry("tool", transcriptResult(call, "read_fixture"))
	}
	snapshot.Page = page
	r, cv, _, publish := watchCallbackTranscript(t, snapshot)
	r.initAttachments()
	defer r.closeAttachments()
	var projections, thumbnailReads int
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		comp := r.App.Composer(cv.ID)
		actions := &conversationActions{r: r, c: c, cv: cv, comp: comp}
		ctx := &composer.Context{}
		r.App.BindSession(cv.ID, func() {
			projections++
			r.beginConversationFrame()
			defer r.finishConversationFrame()
			r.conversationSeen[id] = true
			state, _ := r.conversationState(id)
			r.projectWatchedConversation(c, cv, id, state)
			r.projectControls(c, cv, comp)
			cv.Session.ResolveImage = func(_ string, im conversation.Image) conversation.Image {
				if !im.ThumbnailFactsOnly() {
					thumbnailReads++
				}
				im.Width, im.Height = 120, 80
				return im
			}
			comp.Running, comp.Thinking = true, true
			r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
			comp.Refresh(composer.QueuePart, composer.InteractionPart, composer.ActivityPart)
		})
		conversation.Docked(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions, func() { composer.View(c, comp, ctx, actions) })
	}, 1000, 1500, 1, "en", ui.TesterOptions{})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("Inspect 0") {
		t.Fatalf("missing history: %q", tt.Texts())
	}
	if thumbnailReads == 0 {
		t.Fatal("missing input thumbnail")
	}
	initialReads := thumbnailReads
	initial := projections
	start := len(tt.Remakes())
	for range 66 {
		tt.Advance(100 * time.Millisecond)
	}
	if initial != projections {
		t.Fatalf("animation projected session %d times", projections-initial)
	}
	for _, rec := range tt.Remakes()[start:] {
		if rec.Remade() {
			t.Fatalf("animation replaced mounted content: %+v", rec)
		}
	}
	for i := range 4 {
		call := fmt.Sprintf("follow-%d", i)
		for _, next := range []protocol.ConversationEntry{
			entry("assistant", protocol.ConversationPart{Kind: "text", Data: "More " + call}, transcriptTool(call, "read_fixture")),
			entry("tool", transcriptResult(call, "read_fixture")),
		} {
			// A sibling resource changes while the same input remains visible.
			r.conversationFeeds[id].resourceRevision++
			before := len(tt.Remakes())
			publish("entry", next)
			r.App.NotifySession(cv.ID)
			tt.Frame()
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() && (strings.Contains(rec.At, "transcript_list.go:") || rec.Made > 60) {
					t.Fatalf("event %s rebuilt content: %+v", next.ID, rec)
				}
			}
		}
		if thumbnailReads != initialReads {
			t.Fatalf("unrelated publication reloaded input thumbnail %d times", thumbnailReads-initialReads)
		}
		if !tt.HasText("More " + call) {
			t.Fatalf("lost publication: %q", tt.Texts())
		}
	}
}

func TestHistoryPrependKeepsOnlyUnchangedResources(t *testing.T) {
	id := protocol.SessionID{1}
	for _, scenario := range []string{"unchanged", "replaced", "worktree", "collision", "new-root", "image"} {
		t.Run(scenario, func(t *testing.T) {
			feed := &conversationFeed{}
			r := &Runtime{conversationFeeds: map[protocol.SessionID]*conversationFeed{id: feed}, attachments: &attachmentState{files: map[string]attachmentDescriptor{}}}
			bind := func(page protocol.ConversationPage) {
				p := &preparedConversation{controls: controlFacts(page), attachments: attachmentParts(page)}
				p.state.Snapshot.Page = page
				r.bindTranscriptPage(id, p)
			}
			file := protocol.Attachment{ID: protocol.AttachmentID{2}, Spec: protocol.AttachmentSpec{Name: "original.png"}}
			old := cacheTestPage(id, 2, "Read")
			old.Entries[0].Parts = []protocol.ConversationPart{{Kind: "attachment", Data: file}}
			bind(old)
			rev := feed.resourceRevision
			page := cacheTestPage(id, 1, "Earlier")
			page.Entries[0].Parts = []protocol.ConversationPart{{Kind: "attachment", Data: protocol.Attachment{ID: protocol.AttachmentID{1}}}}
			page.Runs = append(page.Runs, old.Runs...)
			page.Entries = append(page.Entries, old.Entries...)
			switch scenario {
			case "replaced":
				file.Spec.Name = "corrected.png"
				page.Entries[2].Parts = []protocol.ConversationPart{{Kind: "attachment", Data: file}}
			case "worktree":
				page.Runs[1].Worktree[0]++
			case "new-root":
				page.Runs[0].Worktree[0]++
			case "collision":
				page.Entries[0].Parts[0].Data = file
			case "image":
				page.Entries[0].Parts[0] = protocol.ConversationPart{Kind: "image", Data: protocol.ConversationImage{Attachment: protocol.Attachment{ID: protocol.AttachmentID{1}}}}
			}
			bind(page)
			if (feed.resourceRevision == rev) != (scenario == "unchanged") {
				t.Fatalf("resource revision %d -> %d", rev, feed.resourceRevision)
			}
			if current, ok := r.attachmentDescriptor(id.String(), file.ID.String()); !ok || current.name != file.Spec.Name {
				t.Fatalf("stale descriptor for %s: %+v", file.Spec.Name, current)
			}
		})
	}
}

func TestTranscriptAdmissionKeepsHistoryResources(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run(fmt.Sprintf("queued=%t", queued), func(t *testing.T) {
			id := protocol.SessionID{1}
			snapshot := protocol.DefaultConversationSnapshot()
			snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
			snapshot.Page = cacheTestPage(id, 1, "Previous")
			const url = "https://example.test/history.png"
			answer := &snapshot.Page.Entries[1]
			text := "Earlier answer\n\n![Plot](" + url + ")\n\n| Chart | Status |\n|---|---|\n| History | Visible |"
			if queued {
				// The preceding run stopped during compaction. Its retained
				// progress must not keep waking the historical table.
				snapshot.Page.Runs[0].Status = protocol.ConversationStatusInterrupted
				text += strings.Repeat("\n| History | Visible |", 24)
				answer.Parts = append(answer.Parts, protocol.ConversationPart{Kind: "resource", Data: json.RawMessage(`{"type":"compacting","started_ms":1000}`)})
			}
			answer.Parts[0].Data = text
			next := cacheTestPage(id, 2, "Next")
			run := next.Runs[0]
			file := protocol.Attachment{ID: protocol.AttachmentID{4}, Spec: protocol.AttachmentSpec{Name: "input.txt", MediaType: "text/plain", Size: 8}}
			queue := snapshot.Page.Queue
			if queued {
				run.Status, run.StartedMs, run.FinishedMs = protocol.ConversationStatusQueued, nil, nil
				snapshot.Page.Runs = append(snapshot.Page.Runs, run)
				queue.Revision++
				queue.Items = []protocol.ConversationPending{{Turn: run.Turn, Kind: run.Kind, Revision: 1, ConfigRevision: 1, Ready: true, Preview: "Next", Attachments: []protocol.Attachment{file}}}
				snapshot.Page.Queue = queue
			}
			r, cv, transport, publish := watchCallbackTranscript(t, snapshot)
			r.initAttachments()
			defer r.closeAttachments()
			var actions *conversationActions
			embeds := 0
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				actions = &conversationActions{r: r, c: c, cv: cv, comp: r.App.Composer(cv.ID)}
				r.App.BindSession(cv.ID, func() {
					r.beginConversationFrame()
					defer r.finishConversationFrame()
					r.conversationSeen[id] = true
					state, _ := r.conversationState(id)
					r.projectWatchedConversation(c, cv, id, state)
					r.projectControls(c, cv, actions.comp)
					cv.Session.Embed = func(_, turn, dest, label string, image bool) (conversation.Embed, bool) {
						if dest == url {
							embeds++
						}
						return r.chatEmbed(cv, turn, dest, label, image)
					}
					r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
				})
				conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions)
			}, 900, 960, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			revision, reads := actions.TranscriptResourceRevision(), embeds
			if reads == 0 || revision == 0 || !tt.HasText("History") {
				t.Fatal("historical Markdown did not mount")
			}
			transport.snapshot.Cursor++
			transport.snapshot.Sessions[0].Revision++
			transport.snapshot.Sessions[0].Config.Model = "different-model"
			if err := r.controller.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			r.App.NotifySession(cv.ID)
			tt.Frame()
			if session, ok := r.session(cv.ID); !ok || session.Config.Model != "different-model" || actions.TranscriptResourceRevision() != revision || embeds != reads {
				t.Fatal("model change was missed or invalidated historical Markdown")
			}
			deliver := func(kind string, payload any) {
				t.Helper()
				publish(kind, payload)
				r.App.NotifySession(cv.ID)
				tt.Frame()
				if actions.TranscriptResourceRevision() != revision || embeds != reads {
					t.Fatalf("%s invalidated historical Markdown: revision=%d/%d reads=%d/%d", kind, actions.TranscriptResourceRevision(), revision, embeds, reads)
				}
				if d, ok := r.attachmentDescriptor(cv.ID, file.ID.String()); !ok || d.attachment == nil || *d.attachment != file {
					t.Fatalf("%s lost the new input source", kind)
				}
			}
			run.Status, run.StartedMs, run.FinishedMs = protocol.ConversationStatusRunning, new(int64(2000)), nil
			run.Input = &protocol.ConversationSentInput{Message: protocol.ConversationInput{Text: "Next", Attachments: []protocol.AttachmentID{file.ID}}, Attachments: []protocol.Attachment{file}}
			deliver("run", run)
			if queued {
				queue.Revision++
				queue.Items = nil
				deliver("queue", queue)
			}
			entry := next.Entries[0]
			entry.Parts = append(entry.Parts, protocol.ConversationPart{Kind: "attachment", Data: file})
			deliver("entry", entry)
			if len(cv.Turns) != 2 || len(cv.Turns[1].Files) != 1 || cv.Turns[1].Files[0].ID != file.ID.String() {
				t.Fatal("input was not published exactly once")
			}
			before := len(tt.Remakes())
			for range 9 {
				tt.Advance(100 * time.Millisecond)
				r.App.NotifySession(cv.ID)
				tt.Frame()
			}
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
					t.Fatalf("waiting for the first token rebuilt a turn: %+v", rec)
				}
			}
		})
	}
}

func TestTranscriptInputHandoffRejectsMissingAndReplacedFiles(t *testing.T) {
	id := protocol.SessionID{1}
	page := cacheTestPage(id, 1, "Original")
	file := protocol.Attachment{ID: protocol.AttachmentID{3}, Spec: protocol.AttachmentSpec{Name: "original.txt", Size: 1}}
	page.Runs[0].Input = &protocol.ConversationSentInput{Attachments: []protocol.Attachment{file}}
	entry := page.Entries[0]
	page.Entries = nil
	feed := &conversationFeed{boundPage: page}
	next := protocol.Clone(page)
	next.Runs[0].Input = nil
	retains := func() bool { return feed.retainsAppendedSources(next, attachmentParts(next)) }
	if retains() {
		t.Fatal("removed input retained the old source")
	}
	next.Entries = []protocol.ConversationEntry{entry}
	if retains() {
		t.Fatal("entry without files retained the old source")
	}
	next.Entries[0].Parts = append(entry.Parts, protocol.ConversationPart{Kind: "attachment", Data: file})
	if !retains() {
		t.Fatal("identical input handoff was invalidated")
	}
	next.Entries[0].Turn = protocol.TurnID{2}
	if retains() {
		t.Fatal("entry on another turn kept the previous input")
	}
	next.Entries[0].Turn = entry.Turn
	file.Spec.Size++
	next.Entries[0].Parts[1].Data = file
	if retains() {
		t.Fatal("same attachment ID masked a changed source")
	}
}

// Filling one long turn can take several read_turn responses. The other
// mounted turn owns links and a large table across the entire sequence.
func TestPartialTurnHistoryKeepsSiblingMounted(t *testing.T) {
	t.Run("prefix", func(t *testing.T) { replayTurnHistory(t, false, false) })
	t.Run("concurrent tail", func(t *testing.T) { replayTurnHistory(t, true, false) })
	t.Run("pictures during output", func(t *testing.T) { replayTurnHistory(t, true, true) })
}

func replayTurnHistory(t *testing.T, concurrent, pictures bool) {
	t.Helper()
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 100
	page := cacheTestPage(id, 8, "Earlier request")
	page.Entries = page.Entries[1:]
	page.Entries[0].Parts[0].Data = "| Item | Value |\n|---|---|\n" + strings.Repeat("| Retained | Result |\n", 20)
	next := cacheTestPage(id, 9, "Read report")
	next.Entries[1].Parts[0].Data = "[Open report](report.html)\n\n| Check | Result |\n|---|---|\n" + strings.Repeat("| Chart | Visible |\n", 20)
	page.Runs = append(page.Runs, next.Runs...)
	page.Entries = append(page.Entries, next.Entries...)
	if concurrent {
		tail := cacheTestPage(id, 10, "Follow up")
		tail.Runs[0].Status, tail.Runs[0].FinishedMs = protocol.ConversationStatusRunning, nil
		page.Runs = append(page.Runs, tail.Runs[0])
		page.Entries = append(page.Entries, tail.Entries[0])
	}
	snapshot.Page = page
	r, cv, _, _ := watchCallbackTranscript(t, snapshot)
	r.initAttachments()
	defer r.closeAttachments()
	var actions *conversationActions
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		actions = &conversationActions{r: r, c: c, cv: cv, comp: r.App.Composer(cv.ID)}
		state := r.conversationCache[id].state
		r.projectWatchedConversation(c, cv, id, state)
		conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions)
	}, 1024, 1800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	revision := actions.TranscriptResourceRevision()
	if revision == 0 || !tt.HasText("Chart") {
		t.Fatalf("missing fixture: %d %q", revision, tt.Texts())
	}
	for i := range 5 {
		entry := protocol.ConversationEntry{Turn: page.Runs[0].Turn, ID: fmt.Sprint("part-", i), Sequence: uint64(15 - i), Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: fmt.Sprintf("Older text %d\n\n", i)}}}
		if pictures {
			entry.Sequence = uint64(15 - 2*i)
			picture := protocol.ConversationImage{Entry: entry.ID, Part: 1, Attachment: protocol.Attachment{ID: protocol.AttachmentID{byte(10 + i)}, Spec: protocol.AttachmentSpec{Name: "plot.png", MediaType: "image/png"}}}
			entry.Parts = append(entry.Parts, protocol.ConversationPart{Kind: "image", Data: picture})
		}
		page.Entries = append([]protocol.ConversationEntry{entry}, page.Entries...)
		if concurrent {
			page.Entries = append(page.Entries, protocol.ConversationEntry{
				Turn: page.Runs[2].Turn, ID: fmt.Sprint("new-", i), Sequence: uint64(20 + i), Author: "assistant",
				Parts: []protocol.ConversationPart{{Kind: "text", Data: fmt.Sprint("New text ", i)}},
			})
		}
		state := r.conversationCache[id].state
		state.Snapshot.Page = page
		p := r.prepareConversation(id, state, "en")
		r.bindTranscriptPage(id, p)
		cv.Turns, cv.Session = p.view.Turns, p.view.Session
		current := r.conversationPresentations[cv]
		current.generation++
		r.saveConversationPresentation(cv, current)
		before := len(tt.Remakes())
		r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
		tt.Frame()
		if concurrent && !strings.Contains(strings.Join(tt.Texts(), " "), fmt.Sprint("New text ", i)) {
			t.Fatalf("missing new text at %d", i)
		}
		if !tt.HasText("Chart") || !tt.HasText("Retained") || !strings.Contains(strings.Join(tt.Texts(), " "), fmt.Sprint("Older text ", i)) {
			t.Fatalf("missing prefix %d: %q", i, tt.Texts())
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Errorf("page %d rebuilt unchanged table: %+v", i, rec)
			}
		}
		if actions.TranscriptResourceRevision() != revision {
			t.Errorf("page %d changed unrelated resources", i)
		}
	}
}

func TestMergedHistoryValidatesRetainedAndAppendedSources(t *testing.T) {
	id := protocol.SessionID{1}
	old := cacheTestPage(id, 3, "Review")
	old.Entries[1].Sequence = 7
	feed := conversationFeed{boundPage: old}
	file := protocol.Attachment{ID: protocol.AttachmentID{8}}
	feed.sources = map[string]attachmentDescriptor{attachmentKey(id.String(), file.ID.String()): {attachment: &file}}
	merged := cacheTestPage(id, 1, "Earlier")
	tail := cacheTestPage(id, 5, "Latest")
	merged.Runs = append(merged.Runs, old.Runs[0], tail.Runs[0])
	gap := protocol.ConversationEntry{ID: "missing", Turn: old.Runs[0].Turn, Sequence: 6, Author: "assistant",
		Parts: []protocol.ConversationPart{{Kind: "text", Data: "Previously missing"}}}
	merged.Entries = append(merged.Entries, old.Entries[0], gap, old.Entries[1], tail.Entries[0])
	retains := func(page protocol.ConversationPage) bool {
		return feed.retainsHistorySources(page, attachmentParts(page))
	}
	if !retains(protocol.Clone(merged)) {
		t.Fatal("disjoint history and live inserts retired the existing bindings")
	}
	for _, tc := range []struct {
		name   string
		change func(*protocol.ConversationPage)
	}{
		{"replacement", func(p *protocol.ConversationPage) { p.Entries[4].Parts[0].Data = "Revised" }},
		{"eviction", func(p *protocol.ConversationPage) { p.Entries = append(p.Entries[:2], p.Entries[3:]...) }},
		{"new root", func(p *protocol.ConversationPage) { p.Runs[0].Worktree[0]++ }},
		{"moved root", func(p *protocol.ConversationPage) { p.Runs[1].Worktree[0]++ }},
		{"reused historical file", func(p *protocol.ConversationPage) {
			p.Entries[3].Parts[0] = protocol.ConversationPart{Kind: "attachment", Data: file}
		}},
		{"reused tail image", func(p *protocol.ConversationPage) {
			p.Entries[5].Parts[0] = protocol.ConversationPart{Kind: "image", Data: protocol.ConversationImage{Attachment: file}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := protocol.Clone(merged)
			tc.change(&p)
			if retains(p) {
				t.Fatal("retained a stale binding")
			}
		})
	}
}

func TestEarlierToolImagePreservesDistinctReferences(t *testing.T) {
	id := protocol.SessionID{1}
	old := cacheTestPage(id, 3, "Review")
	tool := func(call, entry string, n byte) protocol.ConversationPart {
		result := transcriptResult(call, "read_file").Data.(protocol.ConversationPartToolResultPayload)
		result.Images = []protocol.ConversationImage{{Entry: entry, Attachment: protocol.Attachment{ID: protocol.AttachmentID{n}}}}
		return protocol.ConversationPart{Kind: "tool_result", Data: result}
	}
	old.Entries[1].Parts = []protocol.ConversationPart{tool("current", old.Entries[1].ID, 5)}
	feed := conversationFeed{boundPage: old, sources: map[string]attachmentDescriptor{attachmentKey(id.String(), protocol.AttachmentID{5}.String()): {}}}
	merged := cacheTestPage(id, 1, "Earlier")
	merged.Runs = append(merged.Runs, old.Runs...)
	merged.Entries = append(merged.Entries, old.Entries...)
	for _, tc := range []struct {
		call string
		n    byte
		want bool
	}{{"earlier", 3, true}, {"current", 3, false}, {"earlier", 5, false}} {
		merged.Entries[1].Parts = []protocol.ConversationPart{tool(tc.call, merged.Entries[1].ID, tc.n)}
		if got := feed.retainsHistorySources(merged, attachmentParts(merged)); got != tc.want {
			t.Fatalf("call=%s file=%d retained=%v", tc.call, tc.n, got)
		}
	}
}
