package live

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectArtifactsUseDeliveredOwnerFiles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, cv, id := cacheTestRuntime(t)
		project := protocol.ProjectID{2}
		tree := protocol.WorktreeID{1}
		r.snapshot()
		r.snapshotCopy.Sessions[0].Project = &project
		r.snapshotCopy.Sessions[0].Worktree = tree
		r.snapshotCopy.Worktrees = []protocol.Worktree{{ID: tree, Main: true, Project: &project}}
		groups := []protocol.ConversationAssetsGroup{
			overviewFixtureAsset(6, "generated/poster.png"), overviewFixtureAsset(5, "report.pdf"),
			overviewFixtureAsset(4, "prior/worktree.png"), overviewFixtureAsset(3, "incomplete.png"),
			overviewFixtureAsset(2, "report.pdf"), overviewFixtureAsset(1, "reference.mov"),
		}
		groups[0].Items = append(groups[0].Items,
			protocol.ConversationAssetsTarget{Kind: "attachment", Data: protocol.Attachment{Spec: protocol.AttachmentSpec{Name: "attachment.jpg"}}},
			protocol.ConversationAssetsTarget{Kind: "image", Data: protocol.ConversationImage{}},
			protocol.ConversationAssetsTarget{Kind: "document", Data: protocol.ArtifactSummary{Title: "doc.html"}})
		groups[2].Worktree = protocol.WorktreeID{9}
		groups[3].Turn = protocol.TurnID{8}
		groups[5].Kind = protocol.ConversationAssetsKindResource
		read := &overviewRead{open: true, worktree: tree, groups: groups}
		read.projectAssets(overviewDelivery{hidden: map[protocol.TurnID]bool{groups[3].Turn: true}})
		r.overviews = map[protocol.SessionID]*overviewRead{id: read}
		act := &conversationActions{r: r, cv: cv}
		got := act.ProjectArtifacts()
		if got.Node != cv.Node || got.Project != project.String() || got.Session != id.String() || got.Execute == nil || !slices.Equal(got.Paths, []string{"generated/poster.png", "report.pdf", "reference.mov"}) {
			t.Fatalf("wrong owner or paths: %+v", got)
		}
		deny := func() {
			t.Helper()
			if a := act.ProjectArtifacts(); len(a.Paths) != 0 || a.Execute != nil {
				t.Fatal("unexpected artifact source", a)
			}
		}
		cv.Node = protocol.NodeID{6}.String()
		deny()
		cv.Node = got.Node
		r.snapshotCopy.Worktrees[0].Main = false
		deny()
		r.snapshotCopy.Worktrees[0].Main = true
		other := protocol.ProjectID{8}
		r.snapshotCopy.Worktrees[0].Project = &other
		deny()
		r.snapshotCopy.Worktrees[0].Project = &project
		read.worktree = protocol.WorktreeID{6}
		deny()
		read.worktree = tree
		read.open = false
		deny()
	})
}
