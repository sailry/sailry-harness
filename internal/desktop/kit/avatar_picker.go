package kit

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The avatar picker's grid: every picture pickerCell across, pickerGap
// apart, pickerColumns to a row, pickerRows rows.
const (
	pickerCell    = 44
	pickerGap     = 8
	pickerColumns = 6
	pickerRows    = 4
	pickerTrigger = 48
)

// AvatarPickerProps is what an AvatarPicker shows. Draw draws an avatar
// identifier (protocol.RoleAvatarSeed) at a size, or the owner's default
// for ""; the labels are localized by the caller.
type AvatarPickerProps struct {
	Label    string // the trigger's accessible name, as "Avatar"
	None     string // the default choice, as "Default"
	Shuffle  string // the button that deals new pictures
	SeedName func(seed string) string
	Draw     func(c *ui.Context, avatar string, size float32) ui.Element
	Disabled bool
}

// avatarChoices fills the grid with new random avatars after the chosen one, which
// stays first so the grid always shows it.
func avatarChoices(chosen string) []string {
	choices := make([]string, 0, pickerColumns*pickerRows)
	if _, ok := protocol.RoleAvatarSeed(chosen); ok {
		choices = append(choices, chosen)
	}
	for len(choices) < pickerColumns*pickerRows {
		if avatar := icons.RandomAvatar(); !slices.Contains(choices, avatar) {
			choices = append(choices, avatar)
		}
	}
	return choices
}
