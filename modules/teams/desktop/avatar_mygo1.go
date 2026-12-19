//go:build mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

type avatarKind struct {
	owner string
	draw  func(*ui.Context, string, float32) ui.Element
	known func(string) bool
}

// Use the shared picker for its focus group, keyboard navigation and scoped popover.
func avatarField(c *ui.Context, kind avatarKind, avatar *string, disabled bool) {
	label := i18n.T(c, "role_avatar")
	kit.Field(c, "avatar", label, "", func() {
		kit.AvatarPicker(c, "picker", draftSignal(avatar), kit.AvatarPickerProps{
			Label: label, None: i18n.T(c, "role_avatar_none"), Shuffle: i18n.T(c, "role_avatar_shuffle"),
			Draw: kind.draw, Disabled: disabled, SeedName: func(seed string) string { return i18n.T(c, "role_avatar_seed", "seed", seed) },
		})
	})
}
