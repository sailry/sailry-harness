//go:build mygo1

package live

import (
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestApprovalRedrawRefreshesAndReleasesDetails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inventory, history, details := approvalRedrawFixture(t)
		r, source, cv := childTestRuntime(t, inventory, history)
		// A tester frame may run more than one layout pass. Hold the
		// response until the loading state has actually been observed.
		ready := make(chan struct{})
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind == "read_tool_detail" {
				select {
				case <-ready:
				case <-t.Context().Done():
					return link.Response{}, false
				}
			}
			return details(req)
		}
		parent := history.Page.Session
		approval := history.Page.Approvals[0]
		var ctx composer.Context
		locale, show := "en", true
		step := ui.NewSignal(0)
		frame := uitest.New(func(c *ui.Context) {
			project := func() {
				drainRuntimeQueue(r, c)
				r.beginConversationFrame()
				ctx.Interactions.Approvals = nil
				if show {
					r.conversationSeen[parent] = true
					state, _ := r.conversationState(parent)
					for _, current := range state.Snapshot.Page.Approvals {
						if current.State == protocol.ConversationApprovalStatePending {
							ctx.Interactions.Approvals = append(ctx.Interactions.Approvals, projectApproval(current, nil, locale))
						}
					}
					r.projectInteractionStates(cv, &ctx, locale)
				}
				r.finishConversationFrame()
			}
			r.App.BindSession(cv.ID, project)
			ui.Watch(step.Get, func(n, _ int) {
				if n > 0 {
					project()
				}
			})
		}, 520, 400, 1, "en", ui.TesterOptions{})
		defer frame.Close()
		redraw := func() {
			step.Set(step.Peek() + 1)
			frame.Frame()
		}

		assertTitle := func(want string) {
			t.Helper()
			if len(ctx.Interactions.Approvals) != 1 || ctx.Interactions.Approvals[0].Title != want || ctx.Interactions.Approvals[0].Disabled {
				t.Fatalf("approval should be actionable with title %q: %+v", want, ctx.Interactions.Approvals)
			}
		}
		redraw()
		if len(ctx.Interactions.Approvals) != 1 || !ctx.Interactions.Approvals[0].Loading {
			t.Fatalf("approval should wait for its first detail: %+v", ctx.Interactions.Approvals)
		}
		close(ready)
		synctest.Wait()
		redraw()
		assertTitle("Approval details")
		for range 3 {
			redraw()
		}
		locale = "zh-CN"
		redraw()
		assertTitle("审批详情")
		if len(source.requests) != 1 || source.requests[0].Command.Kind != "read_tool_detail" {
			t.Fatalf("unexpected requests while redrawing approval: %v", source.requests)
		}
		show = false
		redraw()
		if len(r.overviews) != 0 {
			t.Fatal("closing the conversation retained its approval projection")
		}
		show = true
		redraw()
		assertTitle("审批详情")

		approval.State = protocol.ConversationApprovalStateDenied
		source.chat.updates <- protocol.Update{Kind: "conversation_frame", Data: protocol.ConversationFrame{
			Node: history.Node, Session: parent, Sequence: history.Sequence + 1,
			Change: protocol.ConversationChange{Kind: "approval", Data: approval},
		}}
		synctest.Wait()
		r.takeSessionUpdate(parent)
		r.App.NotifySession(cv.ID)
		frame.Frame()
		if len(ctx.Interactions.Approvals) != 0 || len(r.overviews[parent].approvals) != 0 {
			t.Fatal("a resolved approval remained visible or cached")
		}
		if _, _, ok := r.waitingApproval(cv.ID, approval.ID.String(), r.controller.Conversation); ok {
			t.Fatal("a resolved approval was actionable after redraw")
		}
	})
}
