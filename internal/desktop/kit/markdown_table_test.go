package kit

import (
	"slices"
	"testing"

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
		ui.Column(c).Fill().Padding(20).Children(func() {
			Markdown(c, src, MarkdownProps{Variant: Chat, Options: &options})
		})
	}, 720, 400, uitest.Scale, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	tt.Frame()
	table, ok := tt.AccessByRole(ui.RoleTable, "")
	if !ok {
		t.Fatal("the reply drew no table")
	}
	// The window's 720 less the column's padding on either side.
	if got, want := table.Bounds.W, float32(720-2*20); got < want-1 || got > want+1 {
		t.Fatalf("the table is %v wide in a %v wide reply", got, want)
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
