package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	CommandClaimTerminalPayload              = protocol.CommandClaimTerminalPayload
	CommandCloseSshTerminalPayload           = protocol.CommandCloseSshTerminalPayload
	CommandCloseTerminalPayload              = protocol.CommandCloseTerminalPayload
	CommandInputTerminalPayload              = protocol.CommandInputTerminalPayload
	CommandInspectTerminalPayload            = protocol.CommandInspectTerminalPayload
	CommandListSshTerminalsPayload           = protocol.CommandListSshTerminalsPayload
	CommandListTerminalToolsPayload          = protocol.CommandListTerminalToolsPayload
	CommandListTerminalsPayload              = protocol.CommandListTerminalsPayload
	CommandOpenTerminalPayload               = protocol.CommandOpenTerminalPayload
	CommandOpenToolTerminalPayload           = protocol.CommandOpenToolTerminalPayload
	CommandRemoveSshPayload                  = protocol.CommandRemoveSshPayload
	CommandResizeTerminalPayload             = protocol.CommandResizeTerminalPayload
	CommandSetTerminalAppearancePayload      = protocol.CommandSetTerminalAppearancePayload
	CommandTrustSshPayload                   = protocol.CommandTrustSshPayload
	FaultDetails                             = protocol.FaultDetails
	FaultDetailsProjectRemovalPayload        = protocol.FaultDetailsProjectRemovalPayload
	OutputDatabaseCancelledPayload           = protocol.OutputDatabaseCancelledPayload
	OutputTerminalInputPayload               = protocol.OutputTerminalInputPayload
	PluginContext                            = protocol.PluginContext
	ProcessAccess                            = protocol.ProcessAccess
	TerminalActivity                         = protocol.TerminalActivity
	TerminalActivityReport                   = protocol.TerminalActivityReport
	TerminalAppearance                       = protocol.TerminalAppearance
	TerminalFrame                            = protocol.TerminalFrame
	TerminalInput                            = protocol.TerminalInput
	TerminalInputPastePayload                = protocol.TerminalInputPastePayload
	TerminalInputTextPayload                 = protocol.TerminalInputTextPayload
	TerminalLaunch                           = protocol.TerminalLaunch
	TerminalRgb                              = protocol.TerminalRgb
	TerminalScreen                           = protocol.TerminalScreen
	TerminalScreenScreenUpdate               = protocol.TerminalScreenScreenUpdate
	TerminalScreenScreenUpdateReplacePayload = protocol.TerminalScreenScreenUpdateReplacePayload
	TerminalSettings                         = protocol.TerminalSettings
	TerminalShell                            = protocol.TerminalShell
	TerminalSnapshot                         = protocol.TerminalSnapshot
	TerminalStatus                           = protocol.TerminalStatus
	TerminalStatusExitedPayload              = protocol.TerminalStatusExitedPayload
	TerminalStatusFailedPayload              = protocol.TerminalStatusFailedPayload
	TerminalToolsTool                        = protocol.TerminalToolsTool
	TerminalToolsToolInfo                    = protocol.TerminalToolsToolInfo
	TerminalVT                               = protocol.TerminalVT
	TerminalViewport                         = protocol.TerminalViewport
	Topic                                    = protocol.Topic
	WslDistribution                          = protocol.WslDistribution
)

const (
	ProcessAccessUnrestricted       = protocol.ProcessAccessUnrestricted
	ProcessAccessWorkspace          = protocol.ProcessAccessWorkspace
	TerminalActivityFailed          = protocol.TerminalActivityFailed
	TerminalActivityIdle            = protocol.TerminalActivityIdle
	TerminalActivityWaitingForInput = protocol.TerminalActivityWaitingForInput
	TerminalActivityWorking         = protocol.TerminalActivityWorking
	TerminalColorSchemeDark         = protocol.TerminalColorSchemeDark
	TerminalColorSchemeLight        = protocol.TerminalColorSchemeLight
	TerminalToolsToolAgy            = protocol.TerminalToolsToolAgy
	TerminalToolsToolClaude         = protocol.TerminalToolsToolClaude
	TerminalToolsToolCodex          = protocol.TerminalToolsToolCodex
	TerminalToolsToolGemini         = protocol.TerminalToolsToolGemini
	TerminalToolsToolGrok           = protocol.TerminalToolsToolGrok
	TerminalToolsToolKimi           = protocol.TerminalToolsToolKimi
	TerminalToolsToolOpencode       = protocol.TerminalToolsToolOpencode
)

var (
	DefaultTerminalScreen = protocol.DefaultTerminalScreen
	NewTerminalID         = protocol.NewTerminalID
	ParseTerminalID       = protocol.ParseTerminalID
)
