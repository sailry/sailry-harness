package node

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type (
	MarketKind             = protocol.MarketKind
	MarketSourceDescriptor = protocol.MarketSourceDescriptor
	MarketSourceSpec       = moduleapi.MarketSourceSpec
	MarketSourceRegistry   = moduleapi.MarketSourceRegistry
	MarketSourceHost       = moduleapi.MarketSourceHost
)

const (
	MarketKindPlugins = protocol.MarketKindPlugins
	MarketKindSkills  = protocol.MarketKindSkills
	MarketKindThemes  = protocol.MarketKindThemes
	MarketKindBots    = protocol.MarketKindBots
)
