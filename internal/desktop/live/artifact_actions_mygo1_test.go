//go:build mygo1

package live

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Keep the real conversation actions, overview read and gallery mounted while
// a background inventory read and feed-only deliveries change the file list.
func TestProjectArtifactsRetainedGallery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, cv, id := cacheTestRuntime(t)
		state := cacheTestFrame(t, r, cv, id)
		project, tree := protocol.ProjectID{2}, protocol.WorktreeID{1}
		r.snapshot()
		r.snapshotCopy.Sessions[0].Project = &project
		r.snapshotCopy.Sessions[0].Worktree = tree
		r.snapshotCopy.Worktrees = []protocol.Worktree{{ID: tree, Main: true, Project: &project}}
		read := &overviewRead{mounted: true, worktree: tree, loaded: true,
			revision: state.Snapshot.Page.Revision, loadedRevision: state.Snapshot.Page.Revision,
			inventory: state.InventoryVersion, loadedInventory: state.InventoryVersion}
		r.overviews = map[protocol.SessionID]*overviewRead{id: read}
		act := &conversationActions{r: r, cv: cv}
		var clicked string
		var mounts, releases int
		assembly := shell.Assembly{EnableProjects: true, WorkspacePages: []shell.NativePage{{
			Page: "artifact-test", HideRail: true, Feature: shell.Feature{ID: "artifact-test"},
			Render: func(*ui.Context, *shell.App) {},
			ArtifactAction: func(c *ui.Context, source shell.ArtifactContext) {
				mounts++
				ui.OnCleanup(func() { releases++ })
				for _, path := range source.Paths {
					label := "Use " + path
					kit.Ghost(c, label, false).OnClick(func() { clicked = path }).Children(func() { ui.Text(label) })
				}
			},
		}}}
		app := shell.NewLiveWithAssembly(r.App.Data, assembly)
		r.App = app
		app.Sidebar.Selected, app.NavOpen = cv.ID, false
		app.Hooks.Conversation = func(c *ui.Context, _ *viewmodel.Conversation, comp *composer.State) (*composer.Context, shell.ConversationActions) {
			act.c, act.comp = c, comp
			app.TrackSession(cv.Node, cv.ID, cv)
			return &composer.Context{Readonly: true}, act
		}
		app.Hooks.Overview = r.sessionOverview
		tt := uitest.New(app.View, 1380, 820, 1, "en", uitest.Quiet)
		t.Cleanup(tt.Close)
		settle := func() {
			for range 3 {
				tt.Frame()
				tt.Advance(200 * time.Millisecond)
			}
		}
		click := func(label string) {
			t.Helper()
			button, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || button.Disabled || button.Offscreen {
				t.Fatalf("missing button %q: %v", label, tt.Texts())
			}
			b := button.Bounds
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			settle()
		}
		settle()
		click(i18n.New().In("en", "chat_assets_title"))
		if !read.open || mounts != 0 {
			t.Fatalf("empty gallery: open=%v mounts=%d", read.open, mounts)
		}
		generation := read.generation
		read.applyPage(protocol.ConversationAssetsPage{Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(1, "first.pdf")}}, false)
		app.Notify()
		settle()
		click("Use first.pdf")
		app.NotifySessionOn(cv.Node, cv.ID)
		app.Notify()
		settle()
		if clicked != "first.pdf" || mounts != 1 || releases != 0 {
			t.Fatalf("unchanged inventory: clicked=%q mounts=%d releases=%d", clicked, mounts, releases)
		}
		read.applyPage(protocol.ConversationAssetsPage{Groups: []protocol.ConversationAssetsGroup{overviewFixtureAsset(2, "second.pdf")}}, false)
		app.NotifySessionOn(cv.Node, cv.ID)
		settle()
		click("Use second.pdf")
		if clicked != "second.pdf" || tt.HasText("Use first.pdf") || mounts != 2 || releases != 1 {
			t.Fatalf("replaced inventory: clicked=%q mounts=%d releases=%d", clicked, mounts, releases)
		}
		read.applyPage(protocol.ConversationAssetsPage{}, false)
		app.NotifySessionOn(cv.Node, cv.ID)
		settle()
		if tt.HasText("Use second.pdf") || releases != 2 || !read.open || read.generation != generation {
			t.Fatal("empty inventory retained action or restarted gallery", releases, read.open, read.generation)
		}
	})
}
