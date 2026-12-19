//go:build mygo1

package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAvatarPickerKeyboardAndShuffle(t *testing.T) {
	avatar := ui.NewSignal("avatar-fox")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(12)).Children(func() {
			AvatarPicker(c, "team", avatar, AvatarPickerProps{
				Label: "Team", None: "Default", Shuffle: "Shuffle",
				Draw: func(c *ui.Context, id string, size float32) ui.Element { return TeamAvatar(c, "team", id, size) },
			})
		})
	}, 480, 440, "en")
	t.Cleanup(tt.Close)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(200 * time.Millisecond)
	}
	click("Team")
	if !tt.Focused("avatar-fox") {
		t.Fatal("the stored choice did not receive focus")
	}
	tt.Key(0, ui.KeyUp)
	if !tt.Focused("Default") {
		t.Fatal("Up did not focus Default")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	if !tt.Focused("avatar-fox") {
		t.Fatal("row navigation lost the first choice")
	}
	click("Shuffle")
	if _, ok := tt.AccessByRole(ui.RoleButton, "avatar-fox"); !ok {
		t.Fatal("shuffling removed the stored choice")
	}
	click("Default")
	if avatar.Peek() != "" || tt.HasText("Shuffle") {
		t.Fatal("choosing Default did not reset and close")
	}
	click("Team")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(200 * time.Millisecond)
	if _, ok := protocol.RoleAvatarSeed(avatar.Peek()); !ok || tt.HasText("Shuffle") {
		t.Fatalf("keyboard choice = %q", avatar.Peek())
	}
	if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatalf("owned writes %v, untracked %v", tt.OwnedWrites(), tt.Untracked())
	}
}

func TestBotAvatarPickerDraft(t *testing.T) {
	avatar := ui.NewSignal("")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		BotAvatarPicker(c, "bot", avatar, BotAvatarPickerProps{Label: "Portrait", None: "Default", Shuffle: "Shuffle", Default: "bot-cat-teal"})
	}, 480, 440, "en")
	t.Cleanup(tt.Close)
	for _, item := range []struct{ label, want string }{{"Portrait", ""}, {"blue", "bot-cat-blue"}, {runeglowPresets["droid"].Label, "bot-droid-blue"}, {"Default", ""}} {
		if err := tt.Click(item.label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(200 * time.Millisecond)
		if got := avatar.Peek(); got != item.want {
			t.Fatalf("%s: got %q, want %q", item.label, got, item.want)
		}
	}
	if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatalf("owned writes %v, untracked %v", tt.OwnedWrites(), tt.Untracked())
	}
}
