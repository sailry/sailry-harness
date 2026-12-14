// Package contract defines shared Node module values and policies without
// loading the storage backend or the agent runtime.
package contract

import (
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type ApprovalBinding struct {
	Owner                 protocol.PluginReference  `json:"owner"`
	Module                string                    `json:"module,omitempty"`
	Tool                  string                    `json:"tool"`
	Operation             *protocol.ToolOperation   `json:"operation"`
	ArtifactPackage       *protocol.PluginReference `json:"artifact_package,omitempty"`
	DiscussionDocument    bool                      `json:"discussion_document,omitempty"`
	DiscussionProject     bool                      `json:"discussion_project,omitempty"`
	DiscussionAllowed     bool                      `json:"discussion_allowed,omitempty"`
	ProjectTaskPolicy     bool                      `json:"project_task_policy,omitempty"`
	AllowStandingApproval bool                      `json:"allow_standing_approval,omitempty"`
	// StandingOperation and StandingProject let a module's custom write tool
	// (no Operation of its own) match the module's standing grant for that
	// operation in that fixed project.
	StandingOperation *protocol.ToolOperation `json:"standing_operation,omitempty"`
	StandingProject   *protocol.ProjectID     `json:"standing_project,omitempty"`
}

func (v *ApprovalBinding) UnmarshalJSON(data []byte) error {
	type plain ApprovalBinding
	var x plain
	if err := protocol.DecodeObject(data, &x, []string{"owner", "tool"}, true); err != nil {
		return err
	}
	*v = ApprovalBinding(x)
	return nil
}

// WakeMissedPolicy controls what happens when a module wake schedule fires late
// after the Node was stopped or asleep.
type WakeMissedPolicy string

const (
	WakeMissedSkip     WakeMissedPolicy = "skip"
	WakeMissedCoalesce WakeMissedPolicy = "coalesce"
)

// WakeSchedule describes one module-owned durable wake schedule stored in the
// module's native dispatch namespace.
type WakeSchedule struct {
	Key      string // module-chosen, e.g. "brief/<project>"
	Revision uint64
	Enabled  bool
	Topic    string
	Payload  json.RawMessage
	Timing   protocol.DispatchTiming // reuse once/every/weekly
	Missed   WakeMissedPolicy        // "skip" | "coalesce" (default coalesce: one catch-up run)
	NextMs   *int64                  // read-only
}

type ModuleConfigurationValue struct {
	Value json.RawMessage              `json:"value"`
	Index *protocol.PluginStorageIndex `json:"index,omitempty"`
}

func invalid(message string) error {
	return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: message}
}
