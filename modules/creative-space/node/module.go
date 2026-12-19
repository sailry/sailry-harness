// Package creativenode serves project-scoped canvases on the execution Node.
package creativenode

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

const ModuleID = model.ModuleID

type module struct{}

func Module() moduleapi.Module { return &module{} }

func (*module) ID() string                { return ModuleID }
func (*module) ReplacesPlugins() []string { return nil }

var _ moduleapi.ModuleServiceProvider = (*module)(nil)

// invoke binds tool requests to their turn, never to a model-selected project
// or session. Use the execution host, not state on the shared module definition.
func invoke(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation, req model.Request) (model.Result, error) {
	if host == nil || inv == nil || inv.Session.Project == nil || inv.Session.ID == (protocol.SessionID{}) {
		return model.Result{}, denied()
	}
	service, ok := moduleapi.ServiceFor(host, ModuleID)
	if !ok || service == nil {
		return model.Result{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "Creative Space is unavailable"}
	}
	project := *inv.Session.Project
	if (req.Project != "" && req.Project != project.String()) || (req.Session != "" && req.Session != inv.Session.ID.String()) {
		return model.Result{}, denied()
	}
	req.Project = project.String()
	req.Session = inv.Session.ID.String()
	command, err := model.Command(req)
	if err != nil {
		return model.Result{}, err
	}
	call, ok := protocol.DataAs[protocol.NativeModuleCall](command.Data)
	if !ok || command.Kind != protocol.CallNativeModule {
		return model.Result{}, invalid("Invalid canvas command")
	}
	output, err := service.Call(ctx, inv.Caller, protocol.NewRequestID(), call)
	if err != nil {
		return model.Result{}, err
	}
	var result model.Result
	if err := json.Unmarshal(output, &result); err != nil {
		return model.Result{}, err
	}
	return result, nil
}
