//go:build !sailry_no_bot

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	botnode "github.com/sailry/sailry-harness/modules/bot/node"
)

func botModules() []moduleapi.Module {
	return []moduleapi.Module{botnode.Module()}
}
