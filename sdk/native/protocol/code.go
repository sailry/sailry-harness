package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	Command            = protocol.Command
	DatabaseEngine     = protocol.DatabaseEngine
	DatabaseProfile    = protocol.DatabaseProfile
	ErrorCode          = protocol.ErrorCode
	Fault              = protocol.Fault
	FileLineRange      = protocol.FileLineRange
	FileLines          = protocol.FileLines
	NodeID             = protocol.NodeID
	Output             = protocol.Output
	Project            = protocol.Project
	ProjectsAppearance = protocol.ProjectsAppearance
	ProjectsDraft      = protocol.ProjectsDraft
	ProjectsSource     = protocol.ProjectsSource
	Request            = protocol.Request
	RequestOutcome     = protocol.RequestOutcome
	CompletedRequest   = protocol.Result[protocol.Output, protocol.Fault]
	RequestID          = protocol.RequestID
	SshID              = protocol.SshID
	ToolOperation      = protocol.ToolOperation
	Update             = protocol.Update
	WorktreeID         = protocol.WorktreeID
)

const (
	DatabaseEngineMysql        = protocol.DatabaseEngineMysql
	DatabaseEnginePostgres     = protocol.DatabaseEnginePostgres
	DatabaseEngineSqlite       = protocol.DatabaseEngineSqlite
	ErrorCodeBusy              = protocol.ErrorCodeBusy
	ErrorCodeLimitExceeded     = protocol.ErrorCodeLimitExceeded
	ErrorCodeCancelled         = protocol.ErrorCodeCancelled
	ErrorCodeExpired           = protocol.ErrorCodeExpired
	ErrorCodeInternal          = protocol.ErrorCodeInternal
	ErrorCodeInvalidRequest    = protocol.ErrorCodeInvalidRequest
	ErrorCodeNotConfigured     = protocol.ErrorCodeNotConfigured
	ErrorCodeNotFound          = protocol.ErrorCodeNotFound
	ErrorCodePermissionDenied  = protocol.ErrorCodePermissionDenied
	ErrorCodeRevisionConflict  = protocol.ErrorCodeRevisionConflict
	ErrorCodeUnavailable       = protocol.ErrorCodeUnavailable
	ToolOperationFindFiles     = protocol.ToolOperationFindFiles
	ToolOperationReadFileLines = protocol.ToolOperationReadFileLines
	ToolOperationSearchFiles   = protocol.ToolOperationSearchFiles
)

func DefaultProjectsAppearance() ProjectsAppearance { return protocol.DefaultProjectsAppearance() }

func NewRequest(target NodeID, command Command) Request { return protocol.NewRequest(target, command) }

func NewRequestID() RequestID { return protocol.NewRequestID() }

func ParseWorktreeID(value string) (WorktreeID, error) { return protocol.ParseWorktreeID(value) }
