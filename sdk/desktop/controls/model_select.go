package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// ModelOption is one model a ModelSelect lists, as view.Services.ModelOptions
// returns them for a Node.
type (
	ModelKind              = kit.ModelKind
	ModelOption            = kit.ModelOption
	ModelFeatureOption     = kit.ModelFeatureOption
	ModelPickerSlotContext = kit.ModelPickerSlotContext
	ModelPickerHooks       = kit.ModelPickerHooks
	RoleOption             = kit.RoleOption
	TeamOption             = kit.TeamOption
)

const (
	ModelKindAll       = kit.ModelKindAll
	ModelKindChat      = kit.ModelKindChat
	ModelKindImage     = kit.ModelKindImage
	ModelKindVideo     = kit.ModelKindVideo
	ModelKindAudio     = kit.ModelKindAudio
	ModelKindEmbedding = kit.ModelKindEmbedding
)

// ModelSelectProps configures a ModelSelect.
type ModelSelectProps = kit.ModelSelectProps

// ModelSelect is the Desktop's model picker: models grouped by provider,
// with their efforts beside them.
func ModelSelect(c *ui.Context, props ModelSelectProps) ui.Element { return kit.ModelSelect(c, props) }
