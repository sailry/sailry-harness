// Package harness selects the shipped Node modules. Products that choose their
// own module set can construct an api.Assembly without importing this preset.
package harness

import (
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/sdk/native/node/api"
)

// Assembly returns the default Harness host assembly.
func Assembly() api.Assembly { return hostassembly.Harness() }

// SupplementalModules returns the ordered preset modules other than Bot.
// Register a configured Bot explicitly, at the position the product requires.
func SupplementalModules() []api.Module { return hostassembly.SupplementalModules() }
