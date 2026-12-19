package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativeLostSaveResponseAfterUndo(t *testing.T) {
	for _, outcome := range []string{"committed", "not committed", "close before refresh", "another write after commit"} {
		t.Run(outcome, func(t *testing.T) {
			profile := t.TempDir()
			p, tab := fixture(t)
			p.profileDir = profile
			base := tab.canvas.Clone()
			remote := base.Clone()
			posts := make(chan func(*ui.Context), 8)
			p.services.Post = func(fn func(*ui.Context)) bool { posts <- fn; return true }
			p.services.PrepareOn = func(node protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
				return protocol.Request{Target: node, Command: cmd}, nil
			}
			p.services.ExecuteOn = func(_ context.Context, _ protocol.NodeID, r protocol.Request) (protocol.Output, error) {
				var req model.Request
				if err := json.Unmarshal(r.Command.Data.(*protocol.NativeModuleCall).Input, &req); err != nil {
					return protocol.Output{}, err
				}
				var result model.Result
				switch req.Action {
				case "save":
					if outcome != "not committed" {
						updated, err := req.Patch.Apply(remote)
						if err != nil {
							return protocol.Output{}, err
						}
						remote = updated
						remote.Revision++
						if outcome == "another write after commit" {
							remote.Nodes[0].X = 150
							remote.Revision++
						}
					}
					return protocol.Output{}, errors.New("response lost")
				case "list":
					result.Canvases = []model.Summary{{ID: remote.ID, Name: remote.Name, Revision: remote.Revision}}
				case "read":
					result.Canvas = &remote
				}
				data, err := json.Marshal(result)
				return protocol.Output{Kind: "native_module_result", Data: protocol.NativeModuleResult{Output: data}}, err
			}
			deadline := time.After(3 * time.Second)
			step := func() {
				t.Helper()
				select {
				case fn := <-posts:
					fn(nil)
				case <-deadline:
					t.Fatal("save or refresh did not complete")
				}
			}
			tab.canvas.Name = "Sent"
			tab.checkpoint(base.Clone())
			p.save(nil, tab)
			tab.undoLast()
			for tab.saving {
				step()
			}
			if outcome == "close before refresh" {
				p.close()
				drafts, err := p.readLocal()
				if err != nil || len(drafts) != 1 {
					t.Fatalf("lost unresolved draft: %d drafts, %v", len(drafts), err)
				}
				for _, d := range drafts {
					if d.Inflight == nil || d.Inflight.Name != "Sent" || !sameContents(d.Canvas, base) {
						t.Fatal("saved draft lacks the undo or the sent snapshot")
					}
				}
				return
			}
			for p.listing || tab.loading {
				step()
			}
			if outcome == "another write after commit" {
				if !sameContents(tab.canvas, base) || tab.recovery.remote == nil || !tab.dirty() || tab.autosave.timer != nil {
					t.Fatal("ambiguous write must preserve the undo for explicit resolution")
				}
				p.resolve(nil, &form{action: "reload", tab: tab})
				if tab.dirty() || tab.canvas.Nodes[0].X != 150 || tab.recovery.blocked() {
					t.Fatal("explicit reload did not settle the conflict")
				}
				return
			}
			if !sameContents(tab.canvas, base) || tab.autosave.inflight != nil || tab.recovery.blocked() || tab.autosave.failed {
				t.Fatal("refresh lost the undo or left the save unresolved")
			}
			if outcome == "committed" {
				if tab.canvas.Revision != 3 || tab.committed.Name != "Sent" || !tab.dirty() || tab.autosave.timer == nil {
					t.Fatal("undo not scheduled against the acknowledged revision")
				}
			} else if tab.dirty() || tab.autosave.timer != nil || tab.autosave.file != nil {
				t.Fatal("rejected save left a phantom draft or retry")
			}
		})
	}
}

func TestCreativeAutosaveDebouncesAndGuardsRevision(t *testing.T) {
	p, tab := fixture(t)
	posts := make(chan func(*ui.Context), 4)
	calls := make(chan model.Request, 4)
	p.services.Post = func(fn func(*ui.Context)) bool { posts <- fn; return true }
	p.services.PrepareOn = func(node protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
		return protocol.Request{Target: node, Command: cmd}, nil
	}
	p.services.ExecuteOn = func(ctx context.Context, _ protocol.NodeID, r protocol.Request) (protocol.Output, error) {
		var req model.Request
		if err := json.Unmarshal(r.Command.Data.(*protocol.NativeModuleCall).Input, &req); err != nil {
			t.Error(err)
		}
		calls <- req
		<-ctx.Done()
		return protocol.Output{}, ctx.Err()
	}
	for _, name := range []string{"First", "Second", "Last"} {
		before := tab.canvas.Clone()
		tab.canvas.Name = name
		tab.checkpoint(before)
	}
	select {
	case <-posts:
		t.Fatal("saved before debounce")
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case fn := <-posts:
		fn(nil)
	case <-time.After(3 * time.Second):
		t.Fatal("no autosave")
	}
	select {
	case req := <-calls:
		if req.Expected != 2 || req.Patch == nil || req.Patch.Name == nil || *req.Patch.Name != "Last" || req.Canvas != nil {
			t.Fatal("autosave did not patch the final edit against its base")
		}
	case <-time.After(time.Second):
		t.Fatal("no request")
	}
	if !tab.saving || len(posts) != 0 {
		t.Fatal("overlapping autosave callbacks")
	}
}
