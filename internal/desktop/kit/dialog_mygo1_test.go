//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDialogKeepsPressWhenEarlierOverlayAppears(t *testing.T) {

	open, hover := ui.NewSignal(true), ui.NewSignal(false)
	clicked := 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Box().Style(s.Size(s.Fill))
		ui.Show(hover, func() { ui.Overlay(func() { ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Size(8, 8)) }) })
		Dialog(c, open, func(panel ui.Element) {
			panel.Style(s.Width(240))
			ui.PrimaryButton("Continue").OnPress(func(down bool) {
				if down {
					hover.Set(true)
				}
			}).OnClick(func() { clicked++ })
		})
	}, 600, 400, "")
	t.Cleanup(tt.Close)
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	tt.Frame()
	if hover.Peek() {
		t.Fatal("the earlier overlay is already present before pressing")
	}
	button, ok := tt.AccessByRole(ui.RoleButton, "Continue")
	if !ok {
		t.Fatal("the dialog action is unavailable")
	}
	x, y := button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	if !hover.Peek() {
		t.Fatal("pressing did not introduce the earlier overlay")
	}
	tt.Release(ui.Point{X: x, Y: y})
	tt.Frame()
	if clicked != 1 || !open.Peek() {
		t.Fatalf("dialog action after the overlay appeared: clicked=%d open=%v", clicked, open.Peek())
	}
}

func TestDialogCloseOptionRunsInsteadOfClearingOpen(t *testing.T) {

	open, closed := ui.NewSignal(true), 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Dialog(c, open, func(panel ui.Element) {
			ui.Text("Edit source").Style(s.FontSize(RowFont))
		}, DialogOptions{Close: func() { closed++ }})
	}, 600, 400, "")
	t.Cleanup(tt.Close)
	tt.Frame()
	closeButton, ok := tt.AccessByRole(ui.RoleButton, "Close")
	if !ok {
		t.Fatal("the dialog has no close button")
	}
	tt.ClickAt(closeButton.Bounds.Center())
	tt.Frame()
	if closed != 1 || !open.Peek() {
		t.Fatalf("close button: closed=%d open=%v, want the option to run and the dialog to stay", closed, open.Peek())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open.Peek() || closed != 1 {
		t.Fatalf("Escape: open=%v closed=%d, want Escape to clear open without the option", open.Peek(), closed)
	}
}

func TestDialogHeaderAndFooterSpacing(t *testing.T) {

	t.Run("DialogHeader clears close button and keeps 20/24 DIP rhythm", func(t *testing.T) {
		open := ui.NewSignal(true)
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			Dialog(c, open, func(panel ui.Element) {
				panel.Style(s.Width(360)).Label("modal")
				DialogHeader(c, "A deliberately long dialog title that should stay clear of the close button")
				ui.Box().Style(s.Width(s.Fill), s.Height(40)).Role(ui.RoleRegion).Label("modal-body")
				DialogFooter(c, func() {
					ui.Button("Cancel")
					ui.PrimaryButton("Save")
				})
			})
		}, 600, 480, "")
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Advance(dialogIn.Duration)
		tt.Frame()

		closeBtn, ok := tt.AccessByRole(ui.RoleButton, "Close")
		if !ok {
			t.Fatalf("missing Close button: %+v", tt.AccessAll())
		}
		body, ok := tt.AccessByRole(ui.RoleRegion, "modal-body")
		if !ok {
			t.Fatalf("missing modal-body: %+v", tt.AccessAll())
		}
		saveBtn, ok := tt.AccessByRole(ui.RoleButton, "Save")
		if !ok {
			t.Fatalf("missing Save button: %+v", tt.AccessAll())
		}
		var heading ui.AccessInfo
		foundHeading := false
		for _, info := range tt.AccessAll() {
			if info.Name == "A deliberately long dialog title that should stay clear of the close button" {
				heading = info
				foundHeading = true
				break
			}
		}
		if !foundHeading {
			t.Fatalf("missing dialog title: %+v", tt.AccessAll())
		}
		// Header content right edge must clear the top-right 28x28 close button.
		if heading.Bounds.X+heading.Bounds.W > closeBtn.Bounds.X {
			t.Fatalf("header overlaps close button: heading=%+v close=%+v", heading.Bounds, closeBtn.Bounds)
		}
		// Header bottom padding (8) + dialogGap (12) = 20 DIP before body.
		headerGap := body.Bounds.Y - (heading.Bounds.Y + heading.Bounds.H)
		if headerGap < 19 || headerGap > 21 {
			t.Fatalf("header-to-body gap = %.1f, want 20 (heading=%+v body=%+v)", headerGap, heading.Bounds, body.Bounds)
		}
		// dialogGap (12) + footer top padding (12) = 24 DIP above footer actions.
		footerGap := saveBtn.Bounds.Y - (body.Bounds.Y + body.Bounds.H)
		if footerGap < 23 || footerGap > 25 {
			t.Fatalf("body-to-footer gap = %.1f, want 24 (body=%+v save=%+v)", footerGap, body.Bounds, saveBtn.Bounds)
		}
	})

	t.Run("DialogHeaderRow matches close-button inset and 20 DIP header gap", func(t *testing.T) {
		open := ui.NewSignal(true)
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			Dialog(c, open, func(panel ui.Element) {
				panel.Style(s.Width(360)).Label("modal-row")
				DialogHeaderRow(c, func() {
					ui.Box().Style(s.Grow(1), s.Height(24)).Role(ui.RoleRegion).Label("header-row")
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(40)).Role(ui.RoleRegion).Label("modal-body")
				DialogFooter(c, func() {
					ui.Button("Cancel")
				})
			})
		}, 600, 480, "")
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Advance(dialogIn.Duration)
		tt.Frame()

		closeBtn, ok := tt.AccessByRole(ui.RoleButton, "Close")
		if !ok {
			t.Fatalf("missing Close button: %+v", tt.AccessAll())
		}
		head, ok := tt.AccessByRole(ui.RoleRegion, "header-row")
		if !ok {
			t.Fatalf("missing header-row: %+v", tt.AccessAll())
		}
		body, ok := tt.AccessByRole(ui.RoleRegion, "modal-body")
		if !ok {
			t.Fatalf("missing modal-body: %+v", tt.AccessAll())
		}
		cancelBtn, ok := tt.AccessByRole(ui.RoleButton, "Cancel")
		if !ok {
			t.Fatalf("missing Cancel button: %+v", tt.AccessAll())
		}
		// Panel padding (20) + dialogHeaderInset (32) = 52 vs close button 12+28=40 -> 12 DIP clear.
		if clearance := closeBtn.Bounds.X - (head.Bounds.X + head.Bounds.W); clearance < 10 {
			t.Fatalf("header row clearance from close button = %.1f, want >= 10 (head=%+v close=%+v)", clearance, head.Bounds, closeBtn.Bounds)
		}
		if headerGap := body.Bounds.Y - (head.Bounds.Y + head.Bounds.H); headerGap < 19 || headerGap > 21 {
			t.Fatalf("header-row-to-body gap = %.1f, want 20", headerGap)
		}
		if footerGap := cancelBtn.Bounds.Y - (body.Bounds.Y + body.Bounds.H); footerGap < 23 || footerGap > 25 {
			t.Fatalf("body-to-footer gap = %.1f, want 24", footerGap)
		}
	})
}

func TestBareDialogBackdropAndModalLifetime(t *testing.T) {
	var c *ui.Context
	open := ui.NewSignal(false)
	tt := uitest.Fast(func(ctx *ui.Context) {
		c = ctx
		theme.Apply(c, "", theme.Dark)
		BareDialog(c, open, func(panel ui.Element) { panel.Style(s.Size(200, 100)); ui.Text("Details") })
	}, 600, 400, "")
	defer tt.Close()
	if TakeModal(c) {
		t.Fatal("closed dialog guards commands")
	}
	open.Set(true)
	tt.Frame()
	if !TakeModal(c) || !TakeModal(c) || !tt.HasText("Details") {
		t.Fatal("open dialog should guard successive commands")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Close"); ok {
		t.Fatal("bare dialog has close button")
	}
	tt.ClickAt(ui.Point{X: 10, Y: 10})
	tt.Frame()
	if open.Peek() || TakeModal(c) {
		t.Fatal("backdrop did not dismiss")
	}
}
