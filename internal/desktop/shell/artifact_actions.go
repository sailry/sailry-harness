//go:build !mygo1

package shell

import "github.com/egoist/mygo/ui"

// ArtifactContext contains only files from the conversation's project. Execute
// stays bound to the Node that supplied them, regardless of workspace focus.
type ArtifactContext struct {
	OutputContext
	Node  string
	Paths []string
}

// ArtifactSource is an optional capability of the displayed conversation.
type ArtifactSource interface {
	ProjectArtifacts() ArtifactContext
}

func (a *App) artifactActions(c *ui.Context, source ArtifactSource) {
	var scope ArtifactContext
	for _, page := range a.nativePages {
		if page.ArtifactAction == nil {
			continue
		}
		if scope.Paths == nil {
			scope = source.ProjectArtifacts()
			if len(scope.Paths) == 0 {
				return
			}
		}
		page.ArtifactAction(c.Key(page.Page), scope)
	}
}
