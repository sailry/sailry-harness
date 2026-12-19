package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) outputDestinationControl(s protocol.Session, w protocol.Worktree) func(*ui.Context) {
	scope, ok := r.projectOutputContext(s, w)
	if !ok {
		return nil
	}
	return r.App.OutputDestinations(scope)
}

func (r *Runtime) projectOutputContext(s protocol.Session, w protocol.Worktree) (shell.OutputContext, bool) {
	if s.Project == nil || s.ID == (protocol.SessionID{}) || s.Archived || s.Delegation != nil ||
		s.Config.Resource != nil || s.Config.Assistant != nil || !w.Main || w.Project == nil ||
		*w.Project != *s.Project || s.Worktree != w.ID {
		return shell.OutputContext{}, false
	}
	var owner string
	if r.controller != nil {
		owner = r.controller.Target().String()
	}
	return shell.OutputContext{
		OwnerNode: owner, Project: s.Project.String(), Session: s.ID.String(),
		Execute: func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) {
			r.executeScoped("output/"+s.ID.String(), cmd, done)
		},
		Report: func(c *ui.Context, err error) {
			r.reportKeys(c, err, "chat_action_failed", "session_changed", "chat_action_unknown")
		},
	}, true
}
