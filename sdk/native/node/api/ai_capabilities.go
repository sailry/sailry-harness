package api

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type AICapabilityProvider = moduleapi.AICapabilityProvider

// AIProviderModule adds the specified capabilities to this host. Drivers
// register separately and never implicitly enable a capability.
func AIProviderModule(id string, kinds ...AICapability) Module {
	return moduleapi.AIProviderModule(id, kinds...)
}

type AICapabilitySpec = protocol.AICapabilitySpec
type AIHost = moduleapi.AIHost
type AISpecProvider = moduleapi.AISpecProvider
type AISettings = protocol.AISettings

func AIExtension(id string, specs ...AICapabilitySpec) Module {
	return moduleapi.AIExtension(id, specs...)
}

// AIDriverModule registers one codec. It does not enable its target features.
func AIDriverModule(id string, adapter AIAdapter) Module {
	return moduleapi.AIDriverModule(id, adapter)
}
