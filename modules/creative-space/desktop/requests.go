package desktop

import (
	"context"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

// Always target the Node that owns the project, even if the user switches
// sessions between dispatch and completion. Never fall back across hosts.
func execute(ctx context.Context, services view.Services, node protocol.NodeID, req model.Request) (model.Result, error) {
	cmd, err := model.Command(req)
	if err != nil {
		return model.Result{}, err
	}
	write := !req.ReadOnly()
	switch {
	case services.PrepareOn != nil && services.ExecuteOn != nil:
		request, err := services.PrepareOn(node, cmd)
		if err != nil {
			return model.Result{}, err
		}
		run := services.ExecuteOn
		if write && services.SettleOn != nil {
			run = services.SettleOn
		}
		return decode(run(ctx, node, request))
	case node == services.Node && services.Prepare != nil && services.Execute != nil:
		run := services.Execute
		if write && services.Settle != nil {
			run = services.Settle
		}
		return decode(run(ctx, services.Prepare(cmd)))
	default:
		return model.Result{}, errors.New("project node unavailable")
	}
}

func decode(out protocol.Output, err error) (model.Result, error) {
	if err != nil {
		return model.Result{}, err
	}
	return model.Decode(out)
}
