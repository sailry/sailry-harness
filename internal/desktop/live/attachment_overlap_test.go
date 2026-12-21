package live

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type overlapAttachmentTransport struct {
	*conversationTestTransport
	streams workspaceUploadTransport
	pending map[protocol.StreamID]chan link.Response
}

func (s *overlapAttachmentTransport) Open(ctx context.Context, id protocol.StreamID) (link.Stream, error) {
	return s.streams.Open(ctx, id)
}

func (s *overlapAttachmentTransport) Dispatch(ctx context.Context, req protocol.Request) (link.Admission, error) {
	if req.Command.Kind != "finish_attachment_upload" {
		return s.conversationTestTransport.Dispatch(ctx, req)
	}
	// Hold the completion, not the shared transport lock, while the other session sends.
	finish, _ := detail[protocol.CommandFinishAttachmentUploadPayload](req.Command.Data)
	done := make(chan link.Response, 1)
	s.mu.Lock()
	s.pending[finish.Stream] = done
	s.mu.Unlock()
	return link.Admission{Receipt: protocol.Receipt{ID: req.ID, Durable: req.Command.Durable()}, Completion: done}, nil
}

func TestAttachmentPublicationDoesNotBlockAnotherSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		snapshot := conversationDefaultsSnapshot()
		first := snapshot.Sessions[0]
		second := first
		second.ID, second.Activity.Title = protocol.SessionID{2}, "Other session"
		second.Config.Permission = protocol.PermissionProject
		snapshot.Sessions = append(snapshot.Sessions, second)
		source := &overlapAttachmentTransport{
			conversationTestTransport: &conversationTestTransport{snapshot: snapshot},
			streams:                   workspaceUploadTransport{bytes: make(map[protocol.StreamID][]byte)},
			pending:                   make(map[protocol.StreamID]chan link.Response),
		}
		specs := make(map[protocol.StreamID]protocol.AttachmentSpec)
		var submitted []protocol.CommandSubmitTurnPayload
		turn := protocol.TurnID{9}
		source.handle = func(req protocol.Request) (link.Response, bool) {
			switch req.Command.Kind {
			case "upload_attachment":
				spec, _ := detail[protocol.AttachmentSpec](req.Command.Data)
				stream := protocol.StreamID{byte(len(specs) + 1)}
				specs[stream] = spec
				return link.Response{Output: protocol.Output{Kind: "attachment_upload", Data: protocol.AttachmentUpload{Stream: stream, Spec: spec}}}, true
			case "submit_turn":
				input, _ := detail[protocol.CommandSubmitTurnPayload](req.Command.Data)
				submitted = append(submitted, input)
				ack := protocol.QueuedTurn{Session: input.Session, Request: req.ID, ID: turn}
				return link.Response{Output: protocol.Output{Kind: "queued_turn", Data: ack}}, true
			}
			return link.Response{}, false
		}
		controller := client.New(source)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r := &Runtime{ctx: t.Context(), controller: controller, Preferences: &preferences.Store{},
			App: shell.NewLive(Sidebar(snapshot, preferences.Data{})), busy: map[string]bool{}, uncertain: map[string]protocol.Request{},
			composerBases: map[*composer.State]protocol.SessionConfig{}}
		r.initAttachments()
		defer r.closeAttachments()
		open := func(id protocol.SessionID) *conversationActions {
			t.Helper()
			r.OpenSession(id.String())
			if r.App.Sidebar.Selected != id.String() {
				t.Fatalf("failed to select session %v", id)
			}
			return &conversationActions{r: r, cv: r.App.Data.Find(id.String()), comp: r.App.Composer(id.String())}
		}
		drain := func() {
			synctest.Wait()
			drainRuntimeQueue(r, nil)
		}
		a := open(first.ID)
		a.comp.Draft = "Compare these images"
		var cards []*composer.Attachment
		for i, name := range []string{"one.png", "two.png", "three.png"} {
			cards = append(cards, &composer.Attachment{Name: name, Mime: "image/png", Data: cardPNG(t, i+1, 2)})
		}
		a.comp.AttachPicked(nil, cards, a)
		drain()
		checkImages := func(ready, publishing int) {
			t.Helper()
			if a.comp.Draft != "Compare these images" || !slices.Equal(a.comp.Attachments, cards) {
				t.Fatal("switching sessions or applying a receipt changed the image draft")
			}
			var gotReady, gotPublishing int
			for _, card := range cards {
				switch card.Status {
				case composer.Ready:
					gotReady++
				case composer.Publishing:
					gotPublishing++
				case composer.Preparing:
				default:
					t.Fatalf("unexpected upload state for %s: %v", card.Name, card.Status)
				}
			}
			if gotReady != ready || gotPublishing != publishing || len(specs) != ready+publishing || len(source.pending) != publishing {
				t.Fatalf("started %d, awaiting %d confirmations, cards ready/publishing %d/%d; want %d/%d", len(specs), len(source.pending), gotReady, gotPublishing, ready, publishing)
			}
		}
		checkImages(0, 2)

		b := open(second.ID)
		r.applyComposer(b.comp, second.Config)
		b.Send(composer.Message{Text: "Send independently", Model: b.comp.Model, Mode: b.comp.Mode, Permission: b.comp.Permission})
		b.comp.Draft = "Typed before receipt"
		a = open(first.ID)
		drain()
		if len(submitted) != 1 || submitted[0].Session != second.ID || submitted[0].Message.Text != "Send independently" || len(submitted[0].Message.Attachments) != 0 {
			t.Fatalf("wrong submission while uploads are blocked: %+v", submitted)
		}
		if p := r.composerOutgoing[b.cv.ID]; p == nil || p.turn != turn {
			t.Fatal("the other session did not receive its turn before an upload slot was released")
		}
		checkImages(0, 2)
		b = open(second.ID)
		confirm := func(n byte) {
			t.Helper()
			stream := protocol.StreamID{n}
			done := source.pending[stream]
			if done == nil {
				t.Fatalf("upload %d never reached publication", n)
			}
			delete(source.pending, stream)
			attachment := protocol.Attachment{ID: protocol.AttachmentID{n}, Spec: specs[stream]}
			done <- link.Response{Output: protocol.Output{Kind: "attachment", Data: attachment}}
			drain()
		}
		confirm(1)
		checkImages(1, 2)
		confirm(3)
		confirm(2)
		if b.comp.Draft != "Typed before receipt" || len(b.comp.Attachments) != 0 {
			t.Fatal("a late receipt changed the other session's new draft")
		}
		a = open(first.ID)
		checkImages(3, 0)
	})
}
