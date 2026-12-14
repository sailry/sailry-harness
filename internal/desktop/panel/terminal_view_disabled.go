//go:build sailry_no_terminal

package panel

import "github.com/egoist/mygo/ui"

const terminalEnabled = false

func (*State) TerminalView(*ui.Context, string) {}
