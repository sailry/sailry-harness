package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	UsageQuery               = protocol.UsageQuery
	UsagePosition            = protocol.UsagePosition
	UsageRequest             = protocol.UsageRequest
	UsagePage                = protocol.UsagePage
	UsageDimension           = protocol.UsageDimension
	UsageMetrics             = protocol.UsageMetrics
	UsageCost                = protocol.UsageCost
	UsageCostBreakdown       = protocol.UsageCostBreakdown
	UsageGeneration          = protocol.UsageGeneration
	UsagePoint               = protocol.UsagePoint
	UsageKey                 = protocol.UsageKey
	UsageKeyModelPayload     = protocol.UsageKeyModelPayload
	UsageKeyAssistantPayload = protocol.UsageKeyAssistantPayload
	UsageKeyWorktreePayload  = protocol.UsageKeyWorktreePayload
	UsageGroup               = protocol.UsageGroup
	UsageReport              = protocol.UsageReport
	ConversationUsage        = protocol.ConversationUsage
)

const (
	UsageDimensionProvider = protocol.UsageDimensionProvider
	UsageDimensionModel    = protocol.UsageDimensionModel
	UsageDimensionProject  = protocol.UsageDimensionProject
	UsageDimensionWorktree = protocol.UsageDimensionWorktree
)

func DefaultUsageQuery() UsageQuery     { return protocol.DefaultUsageQuery() }
func DefaultUsageMetrics() UsageMetrics { return protocol.DefaultUsageMetrics() }
func DefaultUsageCost() UsageCost       { return protocol.DefaultUsageCost() }
func DefaultUsageGroup() UsageGroup     { return protocol.DefaultUsageGroup() }
func DefaultUsageReport() UsageReport   { return protocol.DefaultUsageReport() }
func DefaultUsagePoint() UsagePoint     { return protocol.DefaultUsagePoint() }
func DefaultUsagePage() UsagePage       { return protocol.DefaultUsagePage() }
