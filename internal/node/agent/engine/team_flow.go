package engine

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func (r *Runtime) teamStepReport(x *execution) Tool {
	tool := jsonTool("report_team_step", "Record the outcome of this squad step. Give the next member concrete instructions or evidence. For review and test, set passed to false to return corrections to implementation.", `{"type":"object","additionalProperties":false,"required":["passed","result"],"properties":{"passed":{"type":"boolean"},"result":{"type":"string","minLength":1,"maxLength":16384}}}`, false, false, func(ctx context.Context, call canonical.ToolRequest) ToolResult {
		var input struct {
			Passed bool   `json:"passed"`
			Result string `json:"result"`
		}
		if err := json.Unmarshal(call.Arguments, &input); err != nil {
			return ToolResult{Failure: model.Fault(err)}
		}
		err := r.db.Write(ctx, func(db *sql.Conn) error {
			return store.ReportTeamStep(ctx, db, x.inv.Run.Turn, input.Passed, input.Result)
		})
		if err != nil {
			return ToolResult{Failure: model.Fault(err)}
		}
		return ToolResult{Value: "Step result recorded."}
	})
	tool.teamStepReport = true
	return tool
}
