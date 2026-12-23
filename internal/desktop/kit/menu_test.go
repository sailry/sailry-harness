package kit

import (
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// The menu paints the floating color, highlights in accent.background
// (Palette.Hover), not the primary, and reports the item chosen.
func TestMenuLooksAndChooses(t *testing.T) {
	var p *theme.Palette
	got := ""
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		p = ui.Untrack(func() *theme.Palette { return theme.Of(c) })
		ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
			MenuButton(c, "test", func(b ui.Element) {
				GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") })
			}, func(m *Menu) {
				for _, o := range []string{"Alpha", "Beta"} {
					if m.Item(o).Checked(o == "Alpha").Shortcut("⌘1").Chosen() {
						got = o
					}
				}
			})
		})
	}, 400, 300, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond) // the panel's popup motion
	r, ok := tt.Find("Beta")
	if !ok {
		t.Fatal("menu does not show")
	}
	at := func(x, y float32) s.Color {
		c := tt.Image().RGBAAt(int(x), int(y))
		return s.RGBA(c.R, c.G, c.B, 1)
	}
	near := func(a, b s.Color) bool {
		d := func(x, y uint8) bool { return int(x)-int(y) <= 3 && int(y)-int(x) <= 3 }
		return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
	}
	tt.MoveTo(r.Center())
	tt.Advance(200 * time.Millisecond) // the row's color transition
	// The panel over the window, the highlight over the panel.
	blend := func(over, under s.Color) s.Color {
		a := float32(over.A) / 255
		mix := func(o, u uint8) uint8 { return uint8(float32(o)*a + float32(u)*(1-a) + 0.5) }
		return s.RGBA(mix(over.R, under.R), mix(over.G, under.G), mix(over.B, under.B), 1)
	}
	panel := blend(p.Floating(), at(4, 4))
	if c := at(r.X+r.W/2, r.Y-1); !near(c, panel) {
		t.Errorf("panel %v, want floating %v", c, panel)
	}
	if c, want := at(r.X+r.W/2, r.Y+r.H/2), blend(p.Hover, panel); !near(c, want) {
		t.Errorf("highlight %v, want accent.background %v", c, want)
	}
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond) // the panel's exit
	if got != "Beta" || tt.HasText("Alpha") {
		t.Errorf("chose %q, menu open %v", got, tt.HasText("Alpha"))
	}
	// Sweep retains mounted triggers. Unmounting one forgets its open state.
	t.Run("swept", func(t *testing.T) {
		shown := ui.NewSignal(true)
		var ctx *ui.Context
		tt := uitest.Fast(func(c *ui.Context) {
			ctx = c
			ui.AfterFrame(func() { SweepMenus(c) })
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
				ui.Show(shown, func() {
					MenuButton(c, "swept", func(b ui.Element) {
						GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") })
					}, func(m *Menu) { m.Item("Alpha") })
				})
			})
		}, 400, 300, "")
		t.Cleanup(tt.Close)
		if err := tt.Click("Open"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(200 * time.Millisecond)
		if !tt.HasText("Alpha") {
			t.Fatal("the click did not open a swept menu")
		}
		shown.Set(false)
		tt.Frame()
		tt.Frame()
		if states := len(windowMenus[ctx]); states != 0 {
			t.Errorf("%d menu states kept without a button", states)
		}
		shown.Set(true)
		tt.Advance(200 * time.Millisecond)
		if tt.HasText("Alpha") {
			t.Error("the menu came back open with its button")
		}
	})
	// A submenu opens from its item and its items are chosen as the menu's.
	t.Run("Submenu", func(t *testing.T) {
		got := ""
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
				MenuButton(c, "test", func(b ui.Element) {
					GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") })
				}, func(m *Menu) {
					if m.Item("Alpha").Chosen() {
						got = "Alpha"
					}
					m.Submenu("More", func(m *Menu) {
						for _, o := range []string{"Beta", "Gamma"} {
							if m.Item(o).Chosen() {
								got = o
							}
						}
					})
				})
			})
		}, 400, 300, "")
		t.Cleanup(tt.Close)
		if err := tt.Click("Open"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(200 * time.Millisecond)
		r, ok := tt.Find("More")
		if !ok {
			t.Fatal("no submenu item")
		}
		tt.MoveTo(r.Center())
		tt.Frame()
		tt.Advance(200 * time.Millisecond)
		if err := tt.Click("Gamma"); err != nil {
			t.Fatalf("the submenu does not open: %v %q", err, tt.Texts())
		}
		tt.Advance(200 * time.Millisecond)
		if got != "Gamma" || tt.HasText("Alpha") {
			t.Errorf("chose %q, menu open %v", got, tt.HasText("Alpha"))
		}
	})
	// An item's own button runs its action and closes the menu without
	// choosing the item.
	t.Run("item action", func(t *testing.T) {
		chosen, acted := false, 0
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
				MenuButton(c, "test", func(b ui.Element) {
					GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") })
				}, func(m *Menu) {
					if m.Item("Host").Action("Update", func() { acted++ }).Chosen() {
						chosen = true
					}
				})
			})
		}, 400, 300, "")
		t.Cleanup(tt.Close)
		if err := tt.Click("Open"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(200 * time.Millisecond)
		b, ok := tt.Find("Update")
		if !ok {
			t.Fatalf("no action button: %q", tt.Texts())
		}
		tt.ClickAt(b.Center())
		tt.Frame()
		tt.Advance(200 * time.Millisecond)
		if acted != 1 || chosen || tt.HasText("Host") {
			t.Errorf("the action ran %d times, chose the item %v, menu open %v", acted, chosen, tt.HasText("Host"))
		}
	})
	// An item with a description is a choice row: its icon in a tile of its
	// tint, the checked one with a selected fill, the highlight alone filled, a
	// warning's description in the warning color, and nothing redrawn at
	// rest.
	t.Run("choice rows", func(t *testing.T) {
		var p *theme.Palette
		tt := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			p = ui.Untrack(func() *theme.Palette { return theme.Of(c) })
			ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
				MenuButton(c, "choices", func(b ui.Element) {
					GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") })
				}, func(m *Menu) {
					m.Item("Alpha").Description("First").Icon(icons.Map).Tint(theme.Tints[0]).Checked(true).Chosen()
					m.Item("Beta").Description("Second").Icon(icons.Bot).Chosen()
					m.Item("Gamma").Description("Third").Icon(icons.TriangleAlert).Tint(theme.Tints[3]).Warning().Chosen()
				})
			})
		}, 400, 300, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		if err := tt.Click("Open"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(200 * time.Millisecond)
		item := func(name string) ui.AccessInfo {
			t.Helper()
			for _, e := range tt.AccessAll() {
				if e.Name == name && (e.Role == ui.RoleMenuItem || e.Role == ui.RoleMenuItemCheckBox) {
					return e
				}
			}
			t.Fatalf("no item %q: %q", name, tt.Texts())
			return ui.AccessInfo{}
		}
		at := func(x, y float32) s.Color {
			c := tt.Image().RGBAAt(int(x), int(y))
			return s.RGBA(c.R, c.G, c.B, 1)
		}
		// edge is a row's fill, in its padding before the tile.
		edge := func(name string) s.Color {
			b := item(name).Bounds
			return at(b.X+3, b.Y+b.H/2)
		}
		// chroma is the most colored pixel of box: how far its channels are
		// apart, and whether it is warm (the warning color's hue).
		chroma := func(box ui.Rect) (most int, warm bool) {
			for y := int(box.Y); y < int(box.Y+box.H); y++ {
				for x := int(box.X); x < int(box.X+box.W); x++ {
					c := tt.Image().RGBAAt(x, y)
					r, g, b := int(c.R), int(c.G), int(c.B)
					if d := max(r, g, b) - min(r, g, b); d > most {
						most, warm = d, r-b > 60 && g-b > 30
					}
				}
			}
			return most, warm
		}
		tile := func(name string) ui.Rect {
			b := item(name).Bounds
			return ui.Rect{X: b.X + 8, Y: b.Y + (b.H-choiceTile)/2, W: choiceTile, H: choiceTile}
		}
		if alpha, beta := item("Alpha"), item("Beta"); !alpha.Checked || beta.Checked {
			t.Errorf("checked: Alpha %v, Beta %v", alpha.Checked, beta.Checked)
		}
		if got, want := edge("Alpha"), blend(p.SelectionAccent(), edge("Beta")); !near(got, want) {
			t.Errorf("the checked row is %v, want the selected fill %v", got, want)
		}
		if most, _ := chroma(tile("Alpha")); most < 60 {
			t.Errorf("the tinted tile's color is %d apart, want its tint", most)
		}
		if most, _ := chroma(tile("Beta")); most > 40 {
			t.Errorf("the tile without a tint is %d apart, want the neutral gray", most)
		}
		if _, warm := chroma(tile("Gamma")); !warm {
			t.Error("the amber tile is not warm")
		}
		for name, want := range map[string]bool{"Second": false, "Third": true} {
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no description %q", name)
			}
			if most, warm := chroma(r); (most > 60 && warm) != want {
				t.Errorf("description %q is %d apart, warm %v; in the warning color: want %v", name, most, warm, want)
			}
		}
		rest := edge("Beta")
		g := item("Gamma").Bounds
		tt.MoveTo(g.Center())
		tt.Advance(200 * time.Millisecond)
		if got, want := edge("Gamma"), blend(p.Hover, rest); !near(got, want) {
			t.Errorf("the highlighted row is %v, want accent.background %v", got, want)
		}
		if got, want := edge("Alpha"), blend(p.SelectionAccent(), rest); !near(got, want) {
			t.Errorf("the checked row is %v beside the highlight, want the selected fill %v", got, want)
		}
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Error("the open menu keeps redrawing at rest")
		}
	})
}

// The select uses the text input's border for pointer and keyboard feedback.
func TestSelectFocusFitsField(t *testing.T) {
	chosen, text := ui.NewSignal("Alpha"), ui.NewSignal("")
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(s.Size(s.Fill), s.Padding(20), s.Gap(8)).Children(func() {
			b := Select(c, "select", "Pick", chosen, []string{"Alpha"}, false)
			b.Style(s.Width(s.Fill))
			ui.TextInput(text).Label("Name").Style(s.Width(s.Fill))
		})
	}, 240, 150, 1, "", uitest.Quiet)
	t.Cleanup(tt.Close)
	edge := func(label string) [6]color.RGBA {
		t.Helper()
		control, ok := tt.AccessNamed(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		x, y := int(control.Bounds.X), int(control.Bounds.Y+control.Bounds.H/2)
		img := tt.Image()
		var pixels [6]color.RGBA
		for i := range pixels {
			pixels[i] = img.RGBAAt(x-3+i, y)
		}
		return pixels
	}
	hover := func(label string) [6]color.RGBA {
		control, _ := tt.AccessNamed(label)
		tt.MoveTo(control.Bounds.Center())
		tt.Frame()
		return edge(label)
	}
	rest := edge("Pick")
	if got, want := hover("Pick"), hover("Name"); got != want || got == rest {
		t.Fatalf("hovered select edge %v, input %v, resting %v", got, want, rest)
	}
	tt.MoveTo(ui.Point{})
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	focused := edge("Pick")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if want := edge("Name"); focused != want || focused[3] == rest[3] {
		t.Fatalf("focused select edge %v, input %v, resting %v", focused, want, rest)
	}
}

// The form controls line up with a text input.
func TestControlsMatchInput(t *testing.T) {
	// A select has a text input's height, and its dropdown is as wide as it.
	t.Run("Select", func(t *testing.T) {
		chosen, text := ui.NewSignal("Alpha"), ui.NewSignal("")
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20), s.Gap(8)).Children(func() {
				ui.TextInput(text).Label("Name").Style(s.Width(240))
				b := Select(c, "test-select", "Pick", chosen, []string{"Alpha", "Beta"}, false)
				b.Style(s.Width(240))
			})
		}, 400, 400, "")
		t.Cleanup(tt.Close)
		in, _ := tt.AccessNamed("Name")
		sel, ok := tt.AccessNamed("Pick")
		if !ok || in.Bounds.H != sel.Bounds.H {
			t.Fatalf("input %v, select %v", in.Bounds, sel.Bounds)
		}
		tt.ClickAt(sel.Bounds.Center())
		tt.Frame()
		tt.Advance(200 * time.Millisecond) // the panel's popup motion
		menu, ok := tt.AccessByRole(ui.RoleMenu, "Pick")
		if !ok || menu.Bounds.W != sel.Bounds.W {
			t.Errorf("dropdown %v, select %v", menu.Bounds, sel.Bounds)
		}
	})
	// A Segmented is as high as a text input.
	t.Run("Segmented", func(t *testing.T) {
		chosen, text := ui.NewSignal(0), ui.NewSignal("")
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20), s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.TextInput(text).Label("Name").Style(s.Width(240))
				Segmented(c, "seg", chosen, []string{"One", "Two"}, SegmentedProps{}).Label("Pick")
			})
		}, 400, 300, "")
		t.Cleanup(tt.Close)
		in, _ := tt.AccessNamed("Name")
		seg, ok := tt.AccessNamed("Pick")
		if d := in.Bounds.H - seg.Bounds.H; !ok || d > 1 || d < -1 {
			t.Errorf("input %v, segmented %v", in.Bounds, seg.Bounds)
		}
	})
}

// A checked plain item is drawn in the selected fill, never with a check
// mark, whichever side an older caller asks the check for: its label lines
// up with the others' and the row is filled at rest.
func TestMenuCheckedFill(t *testing.T) {
	for name, o := range map[string]MenuOptions{"default": {}, "check right": {CheckRight: true}} {
		t.Run(name, func(t *testing.T) {
			var p *theme.Palette
			tt := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				p = ui.Untrack(func() *theme.Palette { return theme.Of(c) })
				ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
					MenuButton(c, "checked", func(b ui.Element) {
						GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") })
					}, func(m *Menu) {
						m.Item("Alpha").Checked(true).Chosen()
						m.Item("Beta").Chosen()
					}, o)
				})
			}, 400, 300, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			t.Cleanup(tt.Close)
			if err := tt.Click("Open"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(200 * time.Millisecond)
			var alpha, beta ui.AccessInfo
			for _, e := range tt.AccessAll() {
				switch e.Name {
				case "Alpha":
					alpha = e
				case "Beta":
					beta = e
				}
			}
			if !alpha.Checked || beta.Checked {
				t.Fatalf("checked: Alpha %v, Beta %v", alpha.Checked, beta.Checked)
			}
			a, _ := tt.Find("Alpha")
			b, _ := tt.Find("Beta")
			if a.X != b.X {
				t.Errorf("Alpha's label starts at %v, Beta's at %v: a check slot shows", a.X, b.X)
			}
			at := func(x, y float32) s.Color {
				c := tt.Image().RGBAAt(int(x), int(y))
				return s.RGBA(c.R, c.G, c.B, 1)
			}
			rest := at(beta.Bounds.X+3, beta.Bounds.Y+beta.Bounds.H/2)
			got := at(alpha.Bounds.X+3, alpha.Bounds.Y+alpha.Bounds.H/2)
			want := p.SelectionAccent()
			a2 := float32(want.A) / 255
			mix := func(o, u uint8) uint8 { return uint8(float32(o)*a2 + float32(u)*(1-a2) + 0.5) }
			want = s.RGBA(mix(want.R, rest.R), mix(want.G, rest.G), mix(want.B, rest.B), 1)
			d := func(x, y uint8) bool { return int(x)-int(y) <= 3 && int(y)-int(x) <= 3 }
			if !d(got.R, want.R) || !d(got.G, want.G) || !d(got.B, want.B) {
				t.Errorf("the checked row is %v, want the selected fill %v", got, want)
			}
			// Nothing drawn after the label: the row's end is the fill alone.
			end := at(alpha.Bounds.X+alpha.Bounds.W-12, alpha.Bounds.Y+alpha.Bounds.H/2)
			if !d(end.R, want.R) || !d(end.G, want.G) || !d(end.B, want.B) {
				t.Errorf("the checked row's end is %v, want the fill %v alone (no check)", end, want)
			}
		})
	}
}

func TestMenuKeyboardAndSelectSignal(t *testing.T) {
	chosen := ui.NewSignal("a")
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		SelectField(c, "pick", chosen, SelectProps{Label: "Choice", Options: []SelectOption{{Value: "a", Label: "Alpha"}, {Value: "b", Label: "Beta", Disabled: true}, {Value: "c", Label: "Gamma"}}})
	}, 400, 300, "")
	defer tt.Close()
	for _, k := range []ui.Key{ui.KeyTab, ui.KeyDown, ui.KeyDown, ui.KeyEnter} {
		tt.Key(0, k)
		tt.Frame()
	}
	if chosen.Peek() != "c" || !tt.HasText("Gamma") {
		t.Fatalf("chosen %q, texts %q", chosen.Peek(), tt.Texts())
	}
	chosen.Set("a")
	tt.Frame()
	if !tt.HasText("Alpha") {
		t.Fatal("external value did not update the trigger")
	}
}

func TestOpenMenuTracksRowsAndRetainsPress(t *testing.T) {
	label := ui.NewSignal("Before")
	publication := ui.NewSignal(0)
	chosen := -1
	tt := uitest.Fast(func(c *ui.Context) {
		MenuButton(c, "bound-menu", func(b ui.Element) { GhostLook(c, b.Label("Open"), false).Children(func() { ui.Text("Open") }) }, func(m *Menu) {
			n := publication.Get()
			if m.Item(label.Get()).Chosen() {
				chosen = n
			}
		})
	}, 360, 320, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	label.Set("After")
	tt.Frame()
	r, ok := tt.Find("After")
	if !ok || tt.HasText("Before") {
		t.Fatalf("stale menu: %q", tt.Texts())
	}
	point := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(point, 0)
	for i := 1; i <= 4; i++ {
		publication.Set(i)
		tt.Frame()
	}
	tt.Release(point)
	tt.Frame()
	if chosen != 4 {
		t.Fatalf("menu lost press or used stale action: %d", chosen)
	}
}
