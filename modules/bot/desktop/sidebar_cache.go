package botdesktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// One slot per sorted contact. The catalog drops these on a node switch.
// Rows handed to the shell are immutable; an open menu can still own them.
type sidebarRowCache []sidebarContactRow

type sidebarContactRow struct {
	input sidebarContactInput
	row   shell.SidebarSectionRow
}

type sidebarContactInput struct {
	node                                           protocol.NodeID
	key, id, kind, name, locale                    string
	selected, pinned, builtin, connected, editable bool
	dialog                                         *channelDialogState
}
