// Package icons exposes shared artwork used by native page contributions.
package icons

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

// Brand is the mark of a brand such as "github" or "sentry" for ui.Icon,
// drawn in the text color; nil when the collection has none.
func Brand(id string) *ui.SVG { return icons.Brand(id) }

var (
	Database       = icons.ByName("reicon:ui/database")
	Network        = icons.Network
	Terminal       = icons.Terminal
	Command        = icons.Command
	Inbox          = icons.Inbox
	Bot            = icons.Bot
	Users          = icons.Users
	Settings2      = icons.Settings2
	CircleX        = icons.CircleX
	CircleUser     = icons.CircleUser
	CircleCheck    = icons.CircleCheck
	TriangleAlert  = icons.TriangleAlert
	Shield         = icons.Shield
	ShieldQuestion = icons.ShieldQuestion
	ShieldCheck    = icons.ShieldCheck
	ShieldAlert    = icons.ShieldAlert
	Code           = icons.Code
	ListChecks     = icons.ListChecks
	Plus           = icons.Plus
	FolderPlus     = icons.FolderPlus
	Search         = icons.Search
	Download       = icons.Download
	Plug           = icons.Plug
	Trash          = icons.Trash
	ArrowUp        = icons.ArrowUp
	Upload         = icons.Upload
	Pencil         = icons.Pencil
	HardDrive      = icons.HardDrive
	Close          = icons.Close
	Play           = icons.Play
	Square         = icons.Square
	File           = icons.File
	FileText       = icons.FileText
	Table          = icons.EditorTable
	// Scan is the viewfinder glyph, for reading text from a picture (OCR).
	Scan = icons.ByName("phosphor:scan")
)

// Harness ReIcon glyphs for product sidebar rows, drawn in the row's text
// color (ui.Icon) like Database.
var (
	ImageEdit = icons.ByName("reicon:newicons/edit")
	Picture   = icons.ByName("reicon:video/image")
	Person    = icons.ByName("reicon:users/user")
	Tasks     = icons.ByName("reicon:ui/tasks")
	Cards     = icons.ByName("reicon:newicons/cards")
	VideoPlay = icons.ByName("reicon:video/play")
	Grid2     = icons.ByName("reicon:newicons/grid2")
	Flash     = icons.ByName("reicon:newicons/flash2")
	Heart     = icons.ByName("reicon:like/heart")
	Crown     = icons.ByName("reicon:ui/crown")
)
