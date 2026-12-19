package creativenode

import (
	"context"
	"embed"
	"encoding/json"
	"sync"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

const canvasSkillPath = "skills/canvas/SKILL.md"

//go:embed skills/canvas/SKILL.md
var canvasSkills embed.FS

var canvasSkill = sync.OnceValue(func() []moduleapi.BuiltInSkill {
	content, err := canvasSkills.ReadFile(canvasSkillPath)
	if err != nil {
		return nil
	}
	skill, err := plugins.ParseSkill(content, "canvas")
	if err != nil {
		return nil
	}
	skill.Path = canvasSkillPath
	return []moduleapi.BuiltInSkill{{Package: ModuleID, Skill: skill, Tree: canvasSkills}}
})

func (*module) Skills() []moduleapi.BuiltInSkill { return canvasSkill() }

// The destination is transient session state. Never put canvas contents or
// user-controlled labels in the prompt, or fetch a board on an unrelated turn.
func (*module) ModelContextForTurn(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation) ([]string, error) {
	if host == nil || !canvasTurn(inv) || !canvasWritable(inv) || inv.Session.Delegation != nil {
		return nil, nil
	}
	// Automatic placement is handled by the output observer. Do not point the
	// model at a stale manual link or put a window-specific route in its prompt.
	if inv.Message.OutputRoute != nil || len(inv.Message.References) != 0 {
		return nil, nil
	}
	result, err := invoke(ctx, host, inv, model.Request{Action: "get_destination"})
	d := result.Destination
	if err != nil || d == nil || !model.ValidID(d.CanvasID) || d.FrameID != "" && !model.ValidID(d.FrameID) {
		// Failure to resolve a link must not disrupt ordinary artifact delivery.
		return nil, nil
	}
	data, err := json.Marshal(d)
	if err != nil || len(data) > 256 {
		return nil, nil
	}
	return []string{"Creative Space linked output destination: " + string(data) + ". Keep normal delivery. Prefer automatic return of supported project files. For other requested outputs, use creative-space:canvas and check for existing references before adding. Never auto-create or infer write permission from @ context."}, nil
}
