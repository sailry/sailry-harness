package link

import "github.com/sailry/sailry-harness/internal/link/contract"

// Re-export the neutral contracts for existing network clients.
type (
	Response               = contract.Response
	Admission              = contract.Admission
	Subscription           = contract.Subscription
	Handler                = contract.Handler
	ResourceHandler        = contract.ResourceHandler
	ScopedKnowledgeHandler = contract.ScopedKnowledgeHandler
	Transport              = contract.Transport
	Route                  = contract.Route
	ConnectionInfo         = contract.ConnectionInfo
	FaultError             = contract.FaultError
)

const (
	RouteLocal = contract.RouteLocal
	RouteP2P   = contract.RouteP2P
	RouteRelay = contract.RouteRelay
)
