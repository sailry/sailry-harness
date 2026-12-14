package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// ModelOption is one model a ModelSelect lists, as view.Services.ModelOptions
// returns them for a Node.
type (
	ModelKind              = kit.ModelKind
	ModelSelection         = kit.ModelSelection
	ModelSelectionWindow   = kit.ModelSelectionWindow
	ModelPickerView        = kit.ModelPickerView
	ModelPickerRenderer    = kit.ModelPickerRenderer
	ModelSelectionRequest  = kit.ModelSelectionRequest
	ModelSelectionResult   = kit.ModelSelectionResult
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

// TrackModelSelection gives custom overlays the same lifecycle as ModelSelect.
// Call it while open in a Harness window and check Active before applying a result.
func TrackModelSelection(c *ui.Context, open *bool, r ModelSelectionRequest) *ModelSelection {
	return kit.TrackModelSelection(c, open, r)
}

// RenderModelPicker lets a product overlay participate in WithModelPicker.
// Render the product's own body when this returns false.
func RenderModelPicker(c *ui.Context, open *bool, options func() ModelSelectProps) bool {
	if open == nil || !*open || !kit.HasModelPicker(c) || options == nil {
		return false
	}
	return kit.RenderModelPicker(c, open, options())
}
