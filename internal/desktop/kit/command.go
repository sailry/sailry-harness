package kit

import "github.com/egoist/mygo/ui"

// CommandItem is a row of a Command dialog.
type CommandItem struct {
	ID       string
	Label    string
	Detail   string // muted text at the row's end, as a commit or a count
	Icon     *ui.SVG
	Group    string // its heading; rows of a group are consecutive
	Folder   bool   // it opens a list of its own: a chevron
	Checked  bool   // the current one: a check
	Disabled bool
}

// CommandProps are a Command dialog's texts and hooks.
type CommandProps struct {
	Placeholder string // the query's placeholder and label
	Empty       string // shown when no row matches
	Width       float32
	// Back is Backspace on an empty query and Escape on an empty one: it
	// reports whether it went back (a folder to its root), else Escape
	// closes.
	Back func() bool
}
