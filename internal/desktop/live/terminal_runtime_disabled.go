//go:build sailry_no_terminal

package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

func (*Runtime) bindTerminalRuntime(func(shell.TerminalRuntimeHost) shell.TerminalRuntimeBinding) {}
func (*windowViewHost) installTerminalServices(*view.Services)                                    {}
