package live

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Exercise the production page directory service and the real conversation
// sidebar in the same window. Each capture takes pixels from the renderer.
func TestWindowDirectoryFolderPixels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		atlas, birch := protocol.ProjectID{1}, protocol.ProjectID{2}
		snap := protocol.DefaultSnapshot()
		snap.Node = protocol.NodeID{7}
		for i, id := range []protocol.ProjectID{atlas, birch} {
			name := []string{"Atlas", "Birch"}[i]
			snap.Projects = append(snap.Projects, protocol.Project{ID: id, Name: name, Path: "/fixture/" + name, Appearance: protocol.DefaultProjectsAppearance()})
		}
		source := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snap, updates: make(chan protocol.Update)}}
		r, services, _ := newWindowServicesFixture(t, source, nil)
		*r.App.Sidebar.Sort = int(sidebar.SortName)
		// The sidebar omits drafts and may hold a filtered copy of the project.
		for _, pr := range r.App.Sidebar.Data.Projects {
			pr.Conversations = []*viewmodel.Conversation{{Node: pr.Host, ID: pr.Name + "-session", Title: pr.Name + " conversation", Updated: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}}
		}
		native := false
		var selected protocol.ProjectID
		setNative, nativeView := windowFixtureBranch()
		tt := mountFixtureWindow(t, func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			fixtureSidebar(c, true, func() {
				nativeView(func(native bool) {
					if native {
						sidebar.View(c, r.App.Sidebar)
						return
					}
					fixtureDirectory(c, func() {
						services.ProjectActions.DrawDirectory(c, "Workbench projects", func(id protocol.ProjectID, _ bool) {
							name := "Atlas document"
							if id == birch {
								name = "Birch document"
							}
							kit.SidebarEntry(c, "work", name, id == selected, true, func() { selected = id })
						})
					})
				})
			})
		}, 320, 600, "en", ui.TesterOptions{})
		settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
		settle()
		rect := func(name string) ui.Rect {
			t.Helper()
			b, ok := tt.Find(name)
			if !ok {
				t.Fatalf("%s absent: %v", name, tt.Texts())
			}
			return b
		}
		click := func(name string) { b := rect(name); clickWindowControl(tt, ui.AccessInfo{Bounds: b}); settle() }
		if !tt.HasText("Atlas document") || !tt.HasText("Birch document") {
			t.Fatal("both folders should be visible")
		}
		click("Atlas document")
		if selected != atlas {
			t.Fatal("child activation did not select its project")
		}
		captures := [2][3]*image.RGBA{}
		sections := [2][3]*image.RGBA{}
		for side := range 2 {
			native = side == 1
			setNative(native)
			settle()
			if !tt.HasText("Sort") {
				t.Fatal("native project sort missing")
			}
			if a, ok := windowAccess(tt, "Atlas"); !ok || !a.Expanded {
				t.Fatal("initial folder not expanded")
			}
			for state := range 3 {
				b := rect("Atlas")
				switch state {
				case 1:
					moveInSidebar(tt, b.X+95, b.Y+b.H/2)
				case 2:
					click("Atlas")
					moveInSidebar(tt, 1, 2)
				default:
					moveInSidebar(tt, 1, 2)
				}
				settle()
				b = rect("Atlas")
				frame := tt.Image()
				box := image.Rect(int(b.X), int(b.Y), int(b.X+b.W), int(b.Y+b.H))
				crop := image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
				draw.Draw(crop, crop.Bounds(), frame, box.Min, draw.Src)
				captures[side][state] = crop
				section := image.NewRGBA(image.Rect(0, 0, box.Dx(), 120))
				draw.Draw(section, section.Bounds(), frame, box.Min, draw.Src)
				sections[side][state] = section
				if state == 2 {
					if a, _ := windowAccess(tt, "Atlas"); a.Expanded {
						t.Fatal("click did not collapse folder")
					}
					if !native && (!tt.HasText("Birch document") || tt.HasText("Atlas document") || selected != atlas) {
						t.Fatal("collapse changed another folder or the open work")
					}
				}
			}
			click("Atlas")
			moveInSidebar(tt, 1, 2)
			settle()
			if a, _ := windowAccess(tt, "Atlas"); !a.Expanded {
				t.Fatalf("folder failed to reopen in view %d, collapsed %v", side, r.App.Sidebar.Collapsed())
			}
		}
		for state := range 3 {
			a, b := captures[0][state], captures[1][state]
			if a.Bounds() != b.Bounds() || !slices.Equal(a.Pix, b.Pix) {
				t.Errorf("folder screenshot differs between workbench and conversation in state %d", state)
			}
		}
		idle, hover, closed := captures[0][0], captures[0][1], captures[0][2]
		if idle.RGBAAt(95, 4) == hover.RGBAAt(95, 4) || idle.RGBAAt(95, 4) != closed.RGBAAt(95, 4) {
			t.Errorf("folder hover/leave background: %v %v %v", idle.RGBAAt(95, 4), hover.RGBAAt(95, 4), closed.RGBAAt(95, 4))
		}
		// The disclosure stays visible. Hover adds a new-session action
		// immediately to its left, without shifting the chevron.
		hasGlyph := func(im *image.RGBA, inset int) bool {
			center := im.Bounds().Dy() / 2
			x := im.Bounds().Dx() - inset
			bg := im.RGBAAt(x, 5)
			for y := center - 6; y < center+6; y++ {
				for col := x - 6; col < x+6; col++ {
					if im.RGBAAt(col, y) != bg {
						return true
					}
				}
			}
			return false
		}
		for _, row := range []*image.RGBA{idle, hover, closed} {
			if !hasGlyph(row, 15) {
				t.Fatal("missing disclosure chevron on the right edge")
			}
			if hasGlyph(row, 42) != (row == hover) {
				t.Fatal("the new-session action should appear only on hover")
			}
		}
		if path := os.Getenv("SAILRY_PROJECT_FOLDER_COMPARISON"); path != "" {
			w, h := sections[0][0].Bounds().Dx(), sections[0][0].Bounds().Dy()
			out := image.NewRGBA(image.Rect(0, 0, w*2+4, h*3+8))
			draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{85, 89, 95, 255}), image.Point{}, draw.Src)
			for side := range 2 {
				for state := range 3 {
					im := sections[side][state]
					pos := image.Pt(side*(w+4), state*(h+4))
					draw.Draw(out, im.Bounds().Add(pos), im, image.Point{}, draw.Src)
				}
			}
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, out); err != nil {
				t.Fatal(err)
			}
		}
	})
}
