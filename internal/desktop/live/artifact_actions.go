package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProjectArtifacts uses the same delivered rows as the visible gallery. A
// document title or attachment name is never authority to use a project path.
func (x *conversationActions) ProjectArtifacts() shell.ArtifactContext {
	r := x.r
	if r.controller == nil || !x.owned() || !r.controller.Connected() {
		return shell.ArtifactContext{}
	}
	s, ok := r.session(x.cv.ID)
	if !ok || s.ID.String() != x.cv.ID || s.Project == nil || *s.Project == (protocol.ProjectID{}) || s.Worktree == (protocol.WorktreeID{}) {
		return shell.ArtifactContext{}
	}
	read := r.overviews[s.ID]
	if read == nil || !read.open || read.projection == nil || read.worktree != s.Worktree {
		return shell.ArtifactContext{}
	}
	for _, w := range r.snapshot().Worktrees {
		if w.ID != s.Worktree {
			continue
		}
		scope, ok := r.projectOutputContext(s, w)
		if !ok {
			break
		}
		if read.projection.files == nil {
			read.projection.files = read.projection.projectFiles(w.ID)
		}
		scope.App = r.App
		// Keep picker reads independent from simultaneous composer requests.
		scope.Execute = func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) {
			r.executeScoped("artifacts/"+s.ID.String(), cmd, done)
		}
		return shell.ArtifactContext{OutputContext: scope, Node: r.controller.Target().String(), Paths: read.projection.files}
	}
	return shell.ArtifactContext{}
}

func (p *overviewProjection) projectFiles(worktree protocol.WorktreeID) []string {
	paths := []string{}
	seen := make(map[string]bool)
	for _, group := range [][]composer.OverviewAsset{p.output, p.sources} {
		for _, item := range group {
			row := p.byID[item.ID]
			if row == nil || row.group.Worktree != worktree || row.target.Kind != "file" {
				continue
			}
			file, ok := detail[protocol.ConversationAssetsTargetFilePayload](row.target.Data)
			if ok && file.Path != "" && !seen[file.Path] {
				seen[file.Path] = true
				paths = append(paths, file.Path)
			}
		}
	}
	return paths
}
