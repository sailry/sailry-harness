package kit

import (
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestToastOutcomesExpireWithoutButtons(t *testing.T) {
	uitest.Parallel(t)
	for _, sample := range []struct {
		name    string
		publish func(*ui.Context, string)
	}{
		{"message", Message},
		{"error", func(c *ui.Context, text string) { Error(c, text, "Failure detail") }},
		{"notification", func(c *ui.Context, text string) { Notify(c, text, "Notice detail") }},
		{"done", func(c *ui.Context, text string) { Toast(c, Done, text) }},
		{"failed", func(c *ui.Context, text string) { Toast(c, Failed, text) }},
		{"conflict", func(c *ui.Context, text string) { Toast(c, Conflict, text) }},
		{"uncertain", func(c *ui.Context, text string) { Toast(c, Uncertain, text) }},
	} {
		t.Run(sample.name, func(t *testing.T) {
			uitest.Parallel(t)
			message := "Toast fixture " + sample.name
			shown := false
			window := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				SetPreferences(c, Preferences{ToastSeconds: 3})
				if !shown {
					shown = true
					c.Post(func() { sample.publish(c, message) })
				}
				ToastHost(c)
			}, 600, 400, "en")
			t.Cleanup(window.Close)
			window.Advance(2 * time.Second)
			if !window.HasText(message) {
				t.Fatalf("the toast ended before its selected duration: %q", window.Texts())
			}
			for _, item := range window.AccessAll() {
				if item.Role == ui.RoleButton {
					t.Fatalf("unexpected toast button: %+v", item)
				}
			}
			window.Advance(1500 * time.Millisecond)
			if window.HasText(message) {
				t.Fatalf("the toast did not expire: %q", window.Texts())
			}
		})
	}
}

func TestToastIgnoresPublisherAction(t *testing.T) {
	uitest.Parallel(t)
	shown, ran, closed := false, 0, 0
	window := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		if !shown {
			shown = true
			c.Post(func() {
				c.AddToast(ui.Toast{Title: "Action fixture", Description: "Legacy publisher",
					Timeout: 3 * time.Second, Action: "Apply", OnAction: func() { ran++ }, OnClose: func() { closed++ }})
			})
		}
		ToastHost(c)
	}, 600, 400, "en")
	t.Cleanup(window.Close)
	window.Advance(time.Second)
	body, ok := toastStatus(window)
	if !ok || !window.HasText("Action fixture") || window.HasText("Apply") {
		t.Fatalf("unexpected toast content: %+v", window.Texts())
	}
	for _, item := range window.AccessAll() {
		if item.Role == ui.RoleButton {
			t.Fatalf("unexpected toast button: %+v", item)
		}
	}
	window.ClickAt(body.Bounds.Center())
	window.MoveTo(ui.Point{})
	window.Advance(4 * time.Second)
	if ran != 0 || closed != 1 || window.HasText("Action fixture") {
		t.Fatalf("toast lifecycle: actions %d, closures %d, text %q", ran, closed, window.Texts())
	}
}

func toastStatus(window *ui.Tester) (ui.AccessInfo, bool) {
	for _, item := range window.AccessAll() {
		if item.Role == ui.RoleStatus {
			return item, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestToastStackOnlyInterceptsVisibleToasts(t *testing.T) {
	uitest.Parallel(t)
	shown, clicks := false, 0
	window := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.ButtonBase().Key("behind").Style(s.Size(s.Fill)).OnClick(func() { clicks++ })
		if !shown {
			shown = true
			c.Post(func() {
				for _, title := range []string{"First", "Second"} {
					c.AddToast(ui.Toast{ID: title, Title: title, Timeout: 3 * time.Second})
				}
			})
		}
		ToastHost(c)
	}, 600, 400, "en")
	t.Cleanup(window.Close)
	window.Advance(time.Second)
	front, ok := window.Find("Second")
	if !ok {
		t.Fatal("the newest toast did not appear")
	}
	y := front.Y + front.H/2
	// Both points are inside the centered stack's width but outside the
	// two short toasts. They must reach the controls below the overlay.
	for _, x := range []float32{120, 480} {
		window.ClickAt(ui.Point{X: x, Y: y})
	}
	if clicks != 2 {
		t.Fatalf("the transparent margins passed through %d of 2 clicks", clicks)
	}
	window.MoveTo(ui.Point{X: 300, Y: y})
	window.Frame()
	window.Advance(time.Second)
	first, ok := window.Find("First")
	if !ok || first.Y <= front.Y+front.H {
		t.Fatalf("hover did not expand the stack: first %v, second %v", first, front)
	}
	window.ClickAt(ui.Point{X: 300, Y: y})
	window.Advance(4 * time.Second)
	if clicks != 2 || !window.HasText("First") || !window.HasText("Second") {
		t.Fatalf("a visible toast passed through a click or expired while hovered: clicks %d, texts %q", clicks, window.Texts())
	}
	window.MoveTo(ui.Point{X: 480, Y: y})
	window.Advance(4 * time.Second)
	if window.HasText("First") || window.HasText("Second") {
		t.Fatal("the transparent margin paused toast expiry")
	}
}

func TestToastStaysAboveNestedDialogs(t *testing.T) {
	uitest.Parallel(t)
	for _, sample := range []struct {
		name   string
		mode   theme.Mode
		reduce bool
	}{{"light frost", theme.Light, false}, {"dark frost", theme.Dark, false},
		{"light opaque", theme.Light, true}, {"dark opaque", theme.Dark, true}} {
		t.Run(sample.name, func(t *testing.T) {
			uitest.Parallel(t)
			outer, inner := ui.NewSignal(true), ui.NewSignal(false)
			var ctx *ui.Context
			danger := theme.Look("", sample.mode == theme.Dark).Danger.SRGB()
			window := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", sample.mode)
				ctx = c
				Dialog(c, outer, func(p ui.Element) { ui.Box().Style(s.Size(480, 280)) })
				Dialog(c, inner, func(p ui.Element) { p.Label("Nested folder picker"); ui.Box().Style(s.Size(552, 352)) }, DialogOptions{Bleed: true})
				ToastHost(c)
			}, 600, 400, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: sample.reduce}})
			t.Cleanup(window.Close)
			ctx.AddToast(ui.Toast{ID: "layer-fixture", Type: "error", Title: "Unable to read folder", Timeout: time.Minute})
			window.Frame()
			window.Advance(time.Second)
			before := window.Image()
			button, ok := toastStatus(window)
			if !ok {
				t.Fatal("the fixture toast did not appear")
			}
			// Sample the error icon's solid pixels, so a backdrop painted
			// over the toast fails even when accessibility and clicks work.
			var ink []image.Point
			for y := int(button.Bounds.Y); y < int(button.Bounds.Y+button.Bounds.H); y++ {
				for x := int(button.Bounds.X); x < int(button.Bounds.X+button.Bounds.W); x++ {
					p := before.RGBAAt(x, y)
					if toastChannelDifference(p.R, danger.R) <= 2 && toastChannelDifference(p.G, danger.G) <= 2 && toastChannelDifference(p.B, danger.B) <= 2 {
						ink = append(ink, image.Pt(x, y))
					}
				}
			}
			if len(ink) < 4 {
				t.Fatalf("the fixture error icon has only %d solid pixels", len(ink))
			}
			// The picker opens after the toast already exists, and its panel
			// covers the toast's screen position. The window still draws the
			// shared toast host last, above every backdrop and dialog panel.
			inner.Set(true)
			window.Frame()
			for range 10 {
				window.Advance(40 * time.Millisecond)
				after := window.Image()
				for _, point := range ink {
					p, q := before.RGBAAt(point.X, point.Y), after.RGBAAt(point.X, point.Y)
					if toastChannelDifference(p.R, q.R) > 2 || toastChannelDifference(p.G, q.G) > 2 || toastChannelDifference(p.B, q.B) > 2 {
						t.Fatalf("the nested dialog dimmed or covered the toast at %v: %v became %v", point, p, q)
					}
				}
			}
			button, ok = toastStatus(window)
			if !ok {
				t.Fatalf("the nested dialog hid its toast: %+v", window.AccessAll())
			}
			x, y := button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2
			panel, ok := window.AccessByRole(ui.RoleDialog, "Nested folder picker")
			if !ok || x < panel.Bounds.X || x >= panel.Bounds.X+panel.Bounds.W || y < panel.Bounds.Y || y >= panel.Bounds.Y+panel.Bounds.H {
				t.Fatalf("the fixture toast no longer overlaps the nested dialog: toast=%+v dialog=%+v", button, panel)
			}
			window.ClickAt(ui.Point{X: x, Y: y})
			window.Frame()
			if !outer.Peek() || !inner.Peek() || !window.HasText("Unable to read folder") {
				t.Fatalf("toast press changed the dialog or the toast: outer=%v inner=%v", outer.Peek(), inner.Peek())
			}
		})
	}
}

func toastChannelDifference(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestToastPublishedFromOpenDialog(t *testing.T) {
	uitest.Parallel(t)
	for _, source := range []string{"dialog action", "queued result"} {
		t.Run(source, func(t *testing.T) {
			uitest.Parallel(t)
			outer, inner := ui.NewSignal(true), ui.NewSignal(true)
			danger := theme.Look("", false).Danger.SRGB()
			const message = "Unable to read folder"
			window := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				Dialog(c, outer, func(ui.Element) { ui.Box().Style(s.Size(480, 280)) })
				Dialog(c, inner, func(ui.Element) {
					ui.Column().Style(s.Size(552, 352), s.Padding(40)).Children(func() {
						Secondary(c, "Read folder").OnClick(func() {
							publish := func() { Toast(c, Failed, message) }
							if source == "dialog action" {
								publish()
							} else {
								c.Post(publish)
							}
						})
					})
				}, DialogOptions{Bleed: true})
				ToastHost(c)
			}, 600, 400, 1, "en", uitest.Quiet)
			t.Cleanup(window.Close)
			window.Advance(time.Second)
			if err := window.Click("Read folder"); err != nil {
				t.Fatal(err)
			}
			window.Frame()
			window.Advance(time.Second)
			if !window.HasText(message) || !outer.Peek() || !inner.Peek() {
				t.Fatalf("the open modal swallowed the result: outer=%v inner=%v texts=%q", outer.Peek(), inner.Peek(), window.Texts())
			}
			var bounds ui.Rect
			for _, item := range window.AccessAll() {
				if item.Role == ui.RoleStatus {
					bounds = item.Bounds
				}
			}
			pixels, solid := window.Image(), 0
			for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
				for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
					p := pixels.RGBAAt(x, y)
					if toastChannelDifference(p.R, danger.R) <= 2 && toastChannelDifference(p.G, danger.G) <= 2 && toastChannelDifference(p.B, danger.B) <= 2 {
						solid++
					}
				}
			}
			if solid < 4 {
				t.Fatalf("the modal covered or dimmed the new toast's error icon: %d solid pixels, bounds=%v", solid, bounds)
			}
		})
	}
}

func TestToastSurfaceResistsModalBackdropDimming(t *testing.T) {
	uitest.Parallel(t)
	outer, inner := ui.NewSignal(false), ui.NewSignal(false)
	var ctx *ui.Context
	window := uitest.New(func(c *ui.Context) {
		ctx = c
		theme.Apply(c, "", theme.Light)
		ui.Box().Style(s.Size(s.Fill), s.Background(func() s.Color { return theme.Of(c).Background }))
		Dialog(c, outer, func(ui.Element) { ui.Box().Style(s.Size(640, 440)) })
		Dialog(c, inner, func(p ui.Element) { p.Label("Folder picker"); ui.Box().Style(s.Size(952, 680)) }, DialogOptions{Bleed: true})
		ToastHost(c)
	}, 1000, 1000, 1, "en", ui.TesterOptions{})
	t.Cleanup(window.Close)
	publish := func(id string) {
		ctx.AddToast(ui.Toast{ID: id, Type: "error", Title: "Unable to read folder", Timeout: time.Minute})
	}
	publish("surface-before")
	status := func() ui.Rect {
		t.Helper()
		for _, item := range window.AccessAll() {
			if item.Role == ui.RoleStatus {
				return item.Bounds
			}
		}
		t.Fatal("the fixture toast did not appear")
		return ui.Rect{}
	}
	window.Frame()
	window.Advance(time.Second)
	beforeBounds := status()
	// The lower centre is the surface itself, clear of text, icon, border
	// and rounded corners. A tall window leaves the toast over the modal
	// masks above both centred panels, as in the reported folder picker.
	point := image.Pt(int(beforeBounds.X+beforeBounds.W/2), int(beforeBounds.Y+beforeBounds.H-6))
	before := window.Image().RGBAAt(point.X, point.Y)
	outer.Set(true)
	inner.Set(true)
	window.Frame()
	window.Advance(time.Second)
	ctx.CloseToast("surface-before")
	publish("surface-after")
	window.Frame()
	window.Advance(time.Second)
	afterBounds := status()
	panel, ok := window.AccessByRole(ui.RoleDialog, "Folder picker")
	if !ok || afterBounds.Y+afterBounds.H >= panel.Bounds.Y || point.X <= int(afterBounds.X) || point.X >= int(afterBounds.X+afterBounds.W) {
		t.Fatalf("the fixture toast no longer sits over the masks outside the panels: toast=%v panel=%+v", afterBounds, panel)
	}
	after := window.Image().RGBAAt(point.X, point.Y)
	if toastChannelDifference(before.R, after.R) > 16 || toastChannelDifference(before.G, after.G) > 16 || toastChannelDifference(before.B, after.B) > 16 {
		t.Fatalf("the modal masks visibly dimmed the foreground notification surface: %v became %v", before, after)
	}
}
