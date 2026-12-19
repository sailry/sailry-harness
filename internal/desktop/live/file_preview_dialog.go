package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
)

// previewDialog is the window-facing part of a read. Its address identifies
// the opening independently of a file ID reused for subsequent reads.
type previewDialog struct {
	open      bool
	file      conversation.File
	view      fileview.View
	callbacks fileview.Callbacks
}
