package viewapi

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestActionCardStructuredDataCardRendersStatusRowsAndButtons(t *testing.T) {
	uitest.Parallel(t)
	var clickedRow, clickedButton bool
	card := ActionCard{
		Code:       "#T-3",
		Badge:      "Harbor API",
		Title:      "Add rate limiter",
		Detail:     "Token bucket for POST /bookings",
		Status:     "In progress",
		StatusTone: CardToneWarning,
		Meta:       []string{"Dev Bot"},
		Rows: []CardRow{
			{ID: "2", Code: "#T-2", Title: "Audit focus order", Badge: "Beacon", Status: "Waiting", StatusTone: CardToneWarning, Open: func() { clickedRow = true }},
		},
		Buttons: []CardButton{
			{Label: "Confirm start", Primary: true, Run: func() { clickedButton = true }},
		},
	}
	if !card.structured() {
		t.Fatal("expected structured data card mode")
	}
	tt := uitest.Fast(func(c *ui.Context) {
		card.Render(c)
	}, 640, 480, "en")
	if err := tt.Click("#T-2 Audit focus order"); err != nil {
		t.Fatalf("clicking card row: %v", err)
	}
	tt.Frame()
	if !clickedRow {
		t.Fatal("clicking card row did not invoke Open")
	}
	if err := tt.Click("Confirm start"); err != nil {
		t.Fatalf("clicking primary card button: %v", err)
	}
	tt.Frame()
	if !clickedButton {
		t.Fatal("clicking primary card button did not invoke Run")
	}
}
