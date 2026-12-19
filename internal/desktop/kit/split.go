package kit

import "github.com/egoist/mygo/ui"

// SplitProps set a SplitButton's look: the main action's icon, whether
// it is disabled, 28 high instead of 32 (Kit's small), and filling its
// row's width (Kit's form trigger).
type SplitProps struct {
	Icon     *ui.SVG
	Disabled bool
	Small    bool
	Fill     bool
}
