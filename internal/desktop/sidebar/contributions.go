package sidebar

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
)

// SectionRowActions gives a SectionRow's MenuBuilder access to inline rename
// and the sidebar's delete confirmation dialog.
type SectionRowActions struct {
	StartRename   func()
	ConfirmDelete func(title string, run func())
}

// SectionRow is one entry of a Section, drawn as a sidebar row.
type SectionRow struct {
	Key         string
	Title       string
	Description string              // accessible status of the parent row
	Detail      string              // optional 2nd-line preview when two-line mode is active
	Leading     func(c *ui.Context) // an icon or avatar
	LeadingKey  string              // optional identity of all captured Leading inputs. Empty redraws every snapshot
	Trailing    func(c *ui.Context) // a count or status, optional
	TrailingKey string              // optional identity of all captured Trailing inputs. Empty redraws every snapshot
	Selected    bool
	Running     bool
	Unread      bool
	Open        func()
	Menu        []SessionMenuEntry // optional right-click context menu
	MenuBuilder func(c *ui.Context, m *ui.Menu, actions SectionRowActions)
	OnRename    func(title string) // optional inline rename commit handler
	Collapsible bool               // renders as a collapsible parent row (like SidebarProjectRow)
	DefaultOpen bool               // initial expansion state when Collapsible is true
	AddLabel    string             // localized tooltip for the hover "+" button
	Add         func()             // optional hover "+" action beside the disclosure chevron
	Children    []SectionRow       // indented child rows shown when expanded
	ChildLimit  int                // caps visible child rows before Show more / Show less; 0 shows all
	Drag        *panes.Drag        // optional drag-to-split payload for workspace panes
}

// SessionMenuTarget describes the row that opened the native context menu.
type SessionMenuTarget struct {
	Node, Project, Session string
	Title, ProjectName     string
}

type SessionMenuEntry struct {
	Label  string
	Danger bool
	Run    func()
}

// NewSessionEntry is an item a native page adds to the New session button's
// menu. Entries of one Group sit together, apart from other groups.
type NewSessionEntry struct {
	Key   string
	Group string
	Icon  *ui.SVG
	Label string // localized
	Run   func()
}
