package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestChatTableSpansTheReplyAndKeepsItsCells(t *testing.T) {
	uitest.Parallel(t)
	src := "| Check | Result |\n| --- | :---: |\n| `go test` | ok |\n| race | **passed** |\n"
	var options markdown.Options
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Background(func() style.Color { return theme.Of(c).Background }), style.Padding(20)).Children(func() {
			Markdown(c, src, MarkdownProps{Variant: Chat, Options: &options})
		})
	}, 720, 200, 1, "", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	table, ok := tt.AccessByRole(ui.RoleTable, "")
	if !ok {
		t.Fatal("the reply drew no table")
	}
	// The window's 720 less the column's padding on either side.
	if got, want := table.Bounds.W, float32(720-2*20); got < want-1 || got > want+1 {
		t.Fatalf("the table is %v wide in a %v wide reply", got, want)
	}
	// Both the frame and the tinted header must follow the rounded corners.
	img := tt.Image()
	bg := img.RGBAAt(0, 0)
	r := table.Bounds
	for _, x := range []int{int(r.X), int(r.X+r.W) - 1} {
		if img.RGBAAt(x, int(r.Y+r.H/2)) == bg || img.RGBAAt(x, int(r.Y)) != bg || img.RGBAAt(x, int(r.Y+r.H)-1) != bg {
			t.Fatalf("expected a rounded table border at x=%d", x)
		}
	}
	if img.RGBAAt(int(r.X)+2, int(r.Y)+2) != bg || img.RGBAAt(int(r.X+r.W/2), int(r.Y)+2) == bg {
		t.Fatal("the tinted header did not clip to the rounded table frame")
	}
	texts := tt.Texts()
	for _, cell := range []string{"Check", "Result", "go test", "ok", "race", "passed"} {
		if !slices.Contains(texts, cell) {
			t.Fatalf("cell %q is missing from %q", cell, texts)
		}
	}
	headers, cells := 0, 0
	for _, a := range tt.AccessAll() {
		switch a.Role {
		case ui.RoleColumnHeader:
			headers++
		case ui.RoleCell:
			cells++
		}
	}
	if headers != 2 || cells != 4 {
		t.Fatalf("the table has %d headers and %d cells, want 2 and 4", headers, cells)
	}
}
