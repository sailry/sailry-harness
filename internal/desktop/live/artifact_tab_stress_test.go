package live

import (
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCrossArtifactReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		h := &windowViewHost{runtime: r}
		node, session, id := r.controller.Target(), protocol.SessionID{4}, protocol.ArtifactID{5}
		key := node.String() + "/" + session.String() + "/" + id.String()
		tab := modulePanelTabKey("artifact", key)
		var reads atomic.Int32
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "read_artifact" {
				return respond(req)
			}
			payload, _ := detail[protocol.CommandReadArtifactPayload](req.Command.Data)
			if payload.Session == nil || *payload.Session != session || payload.ID != id {
				t.Error("artifact target changed")
			}
			reads.Add(1)
			content := protocol.ArtifactContent{Artifact: protocol.ArtifactSummary{Title: "Fresh", ID: id}, Html: "<p>Preview</p>"}
			return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}, true
		}
		var released int
		r.App.OpenModulePanelTab(tab, panel.ModuleTab{Title: "Old", OnClose: func() { released++ }})
		for range 32 {
			if !h.openArtifact(node, session, id, "Preview") {
				t.Fatal("open refused")
			}
		}
		settle()
		t.Logf("32 pending opens, %d reads, previous owners released=%d", reads.Load(), released)
		if reads.Load() != 1 || released != 1 || r.App.Panel.Active != tab || r.App.Panel.Title(nil, tab) != "Fresh" {
			t.Fatal("duplicate read, stale owner, or lost tab")
		}
		if !h.closePanelTab("artifact", key) {
			t.Fatal("close refused")
		}
		settle()
		if len(h.panelTabs) != 0 || r.App.Panel.IsModuleTab(tab) {
			t.Fatal("artifact still mounted")
		}
	})
}
