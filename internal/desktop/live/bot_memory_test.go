package live

import (
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"

	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotMemoryWriteReadsCanonicalText(t *testing.T) {
	for _, scenario := range []string{"saved", "concurrent revision", "closed settings"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, source := terminalTabsFixture(t)
				role := protocol.NewRoleID()
				latest := protocol.BotMemory{Role: role, Revision: 2, CanUndo: true, Text: "Restored from the Node"}
				receipt := latest.Receipt()
				if scenario == "concurrent revision" {
					latest.Revision++
					latest.Text = "Changed elsewhere"
				}
				allowRead := make(chan struct{})
				current := true
				target := settings.PageTarget{Context: r.ctx, Current: func() bool { return current }}
				source.respond = func(req protocol.Request) link.Response {
					if req.Command.Kind == "undo_bot_memory" {
						return link.Response{Output: protocol.Output{Kind: "bot_memory_revision", Data: receipt}}
					}
					<-allowRead
					return link.Response{Output: protocol.Output{Kind: "bot_memory", Data: latest}}
				}
				calls := 0
				var got protocol.BotMemory
				var outcome kit.Outcome
				r.botMemoryCommand(target, role, protocol.Command{Kind: "undo_bot_memory", Data: protocol.UndoBotMemory{Role: role, ExpectedRevision: 1}}, func(note protocol.BotMemory, result kit.Outcome) {
					calls++
					got, outcome = note, result
				})
				frames := ui.NewTester(func(c *ui.Context) {
					r.mu.Lock()
					callbacks := r.queue
					r.queue = nil
					r.mu.Unlock()
					for _, apply := range callbacks {
						apply(c)
					}
				}, 400, 200)
				synctest.Wait()
				frames.Frame()
				synctest.Wait()
				if scenario == "closed settings" {
					current = false
				}
				close(allowRead)
				synctest.Wait()
				frames.Frame()
				reads := source.sent("read_bot_memory")
				if len(reads) != 1 || len(source.sent("undo_bot_memory")) != 1 {
					t.Fatalf("expected exactly one read after the confirmed edit: %v", reads)
				}
				if read, ok := protocol.DataAs[protocol.ReadBotMemory](reads[0].Data); !ok || read.Role != role {
					t.Fatal("read used another Bot", reads[0])
				}
				switch scenario {
				case "saved":
					if calls != 1 || outcome != kit.Done || got != latest {
						t.Fatalf("editor received %+v, %v (%d callbacks)", got, outcome, calls)
					}
				case "concurrent revision":
					if calls != 1 || outcome != kit.Conflict || got.Text != "" {
						t.Fatalf("a concurrent reread replaced the draft: %+v, %v", got, outcome)
					}
				case "closed settings":
					if calls != 0 {
						t.Fatal("a late reread updated retired settings")
					}
				}
			})
		})
	}
}
