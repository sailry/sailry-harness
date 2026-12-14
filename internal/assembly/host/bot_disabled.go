//go:build sailry_no_bot

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func botModules() []moduleapi.Module { return nil }
