package api

import "github.com/sailry/sailry-harness/internal/node/contract"

var ErrSteerUnsupported = contract.ErrSteerUnsupported

type TurnContext = contract.TurnContext
type TurnBackend = contract.TurnBackend
type ExternalTurnRequest = contract.ExternalTurnRequest
type TurnSink = contract.TurnSink
type ExternalToolCall = contract.ExternalToolCall
type ExternalToolResult = contract.ExternalToolResult
type ExternalPermissionRequest = contract.ExternalPermissionRequest
type ExternalPermissionOption = contract.ExternalPermissionOption
type ExternalPermissionDecision = contract.ExternalPermissionDecision
type ExternalUsage = contract.ExternalUsage
