//go:build mygo1

package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestKitOTPInput(t *testing.T) {
	value := ui.NewSignal("")
	var completed []string
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Padding(20)).Children(func() {
			InputOTP(c, "otp", value, InputOTPProps{OnComplete: func(s string) { completed = append(completed, s) }}).Label("Code")
		})
	}, 400, 200, "en")
	t.Cleanup(tt.Close)
	field, ok := tt.AccessByRole(ui.RoleTextField, "Code")
	if !ok || field.Bounds.W != 6*32+5*8 || field.Bounds.H != 32 {
		t.Fatalf("code field: %+v", field)
	}
	tt.ClickAt(field.Bounds.Center())
	for _, r := range "12a3456789" {
		tt.Type(string(r))
		tt.Frame()
	}
	if value.Peek() != "123456" || !slices.Equal(completed, []string{"123456"}) {
		t.Fatalf("code %q, completed %q", value.Peek(), completed)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if value.Peek() != "12345" {
		t.Fatalf("backspace left %q", value.Peek())
	}
	tt.Command("selectAll")
	tt.SetClipboard(" 654-321 ")
	tt.Command("paste")
	tt.Frame()
	if value.Peek() != "654321" || !slices.Equal(completed, []string{"123456", "654321"}) {
		t.Fatalf("paste %q, completed %q", value.Peek(), completed)
	}
	if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatalf("untracked %v, owned writes %v", tt.Untracked(), tt.OwnedWrites())
	}
}

func TestKitOTPPairing(t *testing.T) {
	value := ui.NewSignal("é-猫４5extra")
	var completed []string
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			InputOTP(c, "otp", value, InputOTPProps{Length: 4, Alphanumeric: true, Size: SizeLarge, Fill: true,
				OnComplete: func(s string) { completed = append(completed, s) }}).Label("Pair")
			DisplayOTP(c, "pending", "")
		})
	}, 360, 160, "en")
	t.Cleanup(tt.Close)
	field, ok := tt.AccessByRole(ui.RoleTextField, "Pair")
	if !ok || field.Bounds.W != 360 || field.Bounds.H != 56 || value.Peek() != "é猫４5" || len(completed) != 0 {
		t.Fatalf("pairing %+v, value %q, completed %q", field, value.Peek(), completed)
	}
	if !tt.HasExactText("–") {
		t.Fatalf("missing pending code: %q", tt.Texts())
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTextField && info.Name != "Pair" {
			t.Fatalf("display registered an editor: %+v", info)
		}
	}
	value.Set("-ab-12")
	tt.Frame()
	if value.Peek() != "ab12" || !slices.Equal(completed, []string{"ab12"}) {
		t.Fatalf("external code %q, completed %q", value.Peek(), completed)
	}
}
