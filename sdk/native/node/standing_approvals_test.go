package node_test

import (
	"context"
	"testing"

	sdkview "github.com/sailry/sailry-harness/sdk/desktop/view"
	sdknode "github.com/sailry/sailry-harness/sdk/native/node"
	sdkprotocol "github.com/sailry/sailry-harness/sdk/native/protocol"
)

func TestStandingApprovalsAndUsageSDKAliases(t *testing.T) {
	t.Parallel()
	var _ func(sdknode.Host, context.Context, *sdkprotocol.ProjectID) ([]sdkprotocol.StandingApproval, error) = sdknode.Host.ListStandingApprovals
	var _ sdknode.StandingApproval = sdkprotocol.DefaultStandingApproval()
	var _ sdknode.StandingApprovalScope = sdkprotocol.DefaultStandingApprovalScope()
	var _ sdknode.StandingApprovalID = sdkprotocol.NewStandingApprovalID()
	var _ sdkprotocol.ConversationApprovalSource = sdkprotocol.ConversationApprovalSourceStandingGrant
	var _ = sdknode.ScopedToolConfig{AllowStandingApproval: true}
	var _ sdkprotocol.ErrorCode = sdkprotocol.ErrorCodeBusy
	var _ sdkprotocol.ErrorCode = sdkprotocol.ErrorCodeExpired
	var _ sdkprotocol.ErrorCode = sdkprotocol.ErrorCodeNotFound
	var _ sdkprotocol.ErrorCode = sdkprotocol.ErrorCodeConflict

	q := sdkprotocol.DefaultUsageQuery()
	q.Dimension = sdkprotocol.UsageDimensionProject
	var _ sdkprotocol.UsageReport = sdkprotocol.DefaultUsageReport()
	var _ sdkprotocol.UsageGroup = sdkprotocol.DefaultUsageGroup()
	var _ sdkprotocol.UsageMetrics = sdkprotocol.DefaultUsageMetrics()
	var _ sdkprotocol.UsageCost = sdkprotocol.DefaultUsageCost()
	var _ sdkprotocol.UsagePoint = sdkprotocol.DefaultUsagePoint()
	var _ sdkprotocol.UsageKey

	var _ *sdkview.UsageServices
	var _ sdkview.UsageOverview
	var _ sdkview.UsageSummary
	var _ sdkview.UsageWatch
	var _ sdkview.UsageSource
	var _ sdkview.UsageScopedGroup
}
