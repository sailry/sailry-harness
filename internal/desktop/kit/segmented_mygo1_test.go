//go:build mygo1

package kit

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestKitSegmentedNativeChoice(t *testing.T) {
	selected := ui.NewSignal(0)
	disabled := ui.NewSignal(false)
	changes := 0
	options := []string{"One", "Two", "Three"}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Padding(20), style.Gap(8), style.Align(style.Start)).Children(func() {
			ui.TextInput(ui.NewSignal("")).Label("Name").Style(style.Width(240))
			Segmented(c, "seg", selected, options, SegmentedProps{Block: true}).Label("Pick").Disabled(disabled).
				OnChange(func() { changes++ })
		})
	}, 400, 200, "en")
	t.Cleanup(tt.Close)
	input, _ := tt.AccessNamed("Name")
	track, ok := tt.AccessNamed("Pick")
	if !ok || track.Bounds.W != 360 || math.Abs(float64(input.Bounds.H-track.Bounds.H)) > 1 {
		t.Fatalf("input %v, track %v", input.Bounds, track.Bounds)
	}
	one, _ := tt.AccessNamed("One")
	two, ok := tt.AccessNamed("Two")
	if !ok || !one.Checked || two.Checked || math.Abs(float64(one.Bounds.W-two.Bounds.W)) > 1 {
		t.Fatalf("choices %+v, %+v", one, two)
	}
	tt.ClickAt(two.Bounds.Center())
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	three, ok := tt.AccessNamed("Three")
	if !ok || !three.Checked || !three.Focused || selected.Peek() != 2 || changes != 2 {
		t.Fatalf("choice %+v, selected %d, changes %d", three, selected.Peek(), changes)
	}
	disabled.Set(true)
	tt.Frame()
	tt.ClickAt(one.Bounds.Center())
	tt.Frame()
	if selected.Peek() != 2 || changes != 2 {
		t.Fatalf("disabled selection %d, changes %d", selected.Peek(), changes)
	}
	selected.Set(0)
	tt.Frame()
	if one, _ := tt.AccessNamed("One"); !one.Checked || changes != 2 {
		t.Fatalf("external selection %+v, changes %d", one, changes)
	}
	if len(tt.OwnedWrites()) > 0 || len(tt.Untracked()) > 0 {
		t.Fatalf("untracked %v, owned writes %v", tt.Untracked(), tt.OwnedWrites())
	}
}

func TestKitSegmentedNaturalWidth(t *testing.T) {
	options := []string{"A", "Much longer label"}
	o := SegmentedProps{Block: true, Natural: true, Icons: []*ui.SVG{nil, icons.Eye}, Disabled: true}
	var width float32
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		width = SegmentedWidth(c, options, o)
		ui.Column().Style(style.Width(width)).Children(func() {
			Segmented(c, "choice", ui.NewSignal(0), options, o).Label("Choice")
		})
	}, 450, 100, "en")
	t.Cleanup(tt.Close)
	first, _ := tt.AccessNamed(options[0])
	second, ok := tt.AccessNamed(options[1])
	if !ok || !second.Disabled || second.Bounds.W <= first.Bounds.W || math.Abs(float64(first.Bounds.W+second.Bounds.W+10-width)) > 1 {
		t.Fatalf("width %v, first %+v, second %+v", width, first, second)
	}
}
