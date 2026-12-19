// Package fileview is the application's one file preview: the right panel's
// artifact tab and the preview dialog draw a file through it, whatever holds
// the file (a conversation, a project, a remote host), so every place that
// shows a file shows it the same way.
package fileview

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
)

// Limit is the most a preview reads of a file: past it the file shows as
// too large (conversation.PreviewLarge).
const Limit = 2 << 20

// Callbacks are what the file's owner does for it. A nil OpenExternal leaves
// Open out, as for a file on no disk another app can read.
type Callbacks struct {
	OpenExternal func()
	Download     func()
	Image        func(kit.ImageAction, conversation.Image)
	Markdown     *markdown.Options
	// Render draws a preview the owner draws itself (a published artifact's
	// document), reporting whether it did.
	Render func(*ui.Context, conversation.File) bool
}
