package composer

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewGalleryUsesNeutralActiveView(t *testing.T) {
	uitest.Parallel(t)
	var s OverviewState
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.System)
		ui.Row().Style(style.Size(style.Fill), style.Align(style.Start), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() {
			ui.Dynamic(func() { s.galleryActions(c) })
			ui.Box().Style(style.Size(8), style.Background(func() style.Color { return theme.Of(c).Active }))
		})
	}, 96, 48, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	for _, night := range []bool{true, false} {
		tt.SetDark(night)
		for _, x := range []int{16, 48, 16} {
			at := ui.Point{X: float32(x), Y: 16}
			tt.ClickAt(at)
			for _, pointer := range []ui.Point{at, {X: 88, Y: 40}} {
				tt.MoveTo(pointer)
				img := tt.Image()
				if img.RGBAAt(68, 4) == img.RGBAAt(88, 40) {
					t.Fatal("missing neutral selection swatch")
				}
				if got, want := img.RGBAAt(x, 5), img.RGBAAt(68, 4); got != want {
					t.Fatalf("dark=%v active x=%d fill=%v, want neutral selection %v", night, x, got, want)
				}
				if img.RGBAAt(64-x, 5) != img.RGBAAt(88, 40) {
					t.Fatalf("dark=%v inactive view still filled", night)
				}
			}
		}
	}
}

func TestOverviewGalleryGridAndList(t *testing.T) {
	uitest.Parallel(t)
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 245, G: 8, B: 8, A: 255}), image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(img)
	defer bitmap.ReleasePixels()
	var opened string
	var s OverviewState
	o := &Overview{
		Output: []OverviewAsset{
			{ID: "one", Name: "images/one.png", Time: "22:18"},
			{ID: "two", Name: "two.md", Label: "Notes"},
			{ID: "three", Name: "images/a-long-name-that-does-not-fit.png"},
			{ID: "four", Name: "four.png"},
		},
		OpenAsset: func(id string) { opened = id },
		ResolveThumbnail: func(id string, detail bool) *conversation.Image {
			if id == "one" {
				return &conversation.Image{Source: bitmap}
			}
			return nil
		},
	}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			ui.Dynamic(func() { ui.Row().Style(style.Width(style.Fill)).Children(func() { s.galleryActions(c) }) })
			ui.Dynamic(func() { s.gallery(c, o, false) })
		})
	}, 318, 400, 1, "en", uitest.Quiet)
	tt.Frame()
	card := func(index int) ui.Rect {
		t.Helper()
		button, ok := tt.AccessByRole(ui.RoleButton, o.Output[index].Name)
		if !ok {
			t.Fatalf("missing card %d: %q", index, tt.Texts())
		}
		return button.Bounds
	}
	first, second, last := card(0), card(1), card(2)
	if first != (ui.Rect{X: 0, Y: 37, W: 100, H: 93}) || second.X != 109 || last.X != 218 || last.Y != first.Y || last.H != first.H {
		t.Fatalf("bad grid %v %v %v: %q", first, second, last, tt.Texts())
	}
	checkLabels := func() {
		t.Helper()
		if tt.HasText("22:18") || !slices.Contains(tt.Texts(), "one.png") || !tt.HasText("Notes") || !tt.HasText("four.png") {
			t.Fatalf("expected four short captions without timestamps: %q", tt.Texts())
		}
	}
	checkLabels()
	if r, ok := tt.Find("one.png"); !ok || r.Y != first.Y+65+7 || r.W != first.W {
		t.Fatalf("caption %v below first tile %v", r, first)
	}
	checkImage := func(r ui.Rect) {
		t.Helper()
		if px := tt.Image().RGBAAt(int(r.X+20), int(r.Y+15)); px.R < 220 || px.G > 30 {
			t.Fatalf("missing thumbnail in %v: %v", r, px)
		}
	}
	checkImage(first)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(i18n.In("en", "directory_list"))
	a, b := card(0), card(1)
	if a.X != b.X || a.Y+a.H+2 != b.Y || a.W != 318 || math.Abs(float64(a.H-47.75)) > 0.01 {
		t.Fatalf("bad list %v %v", a, b)
	}
	checkLabels()
	checkImage(a)
	click("two.md")
	if opened != "two" {
		t.Fatalf("opened %q", opened)
	}
	click(i18n.In("en", "directory_grid"))
	if card(0) != first {
		t.Fatalf("grid size changed: %v vs %v", first, card(0))
	}
	click("images/one.png")
	if opened != "one" {
		t.Fatalf("opened %q", opened)
	}
}

func TestOverviewGalleryResolvesOnlyVisibleTiles(t *testing.T) {
	uitest.Parallel(t)
	var s OverviewState
	scroll := ui.NewScrollState()
	var reads []string
	o := &Overview{Session: true, Output: []OverviewAsset{
		{ID: "one", Name: "one.png"},
		{ID: "two", Name: "two.png"},
		{ID: "three", Name: "three.png"},
		{ID: "four", Name: "four.png"},
		{ID: "five", Name: "five.png"},
	}, ResolveThumbnail: func(id string, detail bool) *conversation.Image {
		reads = append(reads, id)
		return nil
	}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		reads = reads[:0]
		ui.ScrollView().Style(style.Size(style.Fill)).TrackScroll(scroll).Children(func() {
			ui.Dynamic(func() { s.gallery(c, o, false) })
		})
	}, 318, 96, "en")
	tt.Frame()
	if !slices.Equal(reads, []string{"one", "two", "three"}) {
		t.Fatalf("visible tile requests %v, want first row", reads)
	}
	reads = reads[:0]
	scroll.ScrollTo(0, 106)
	tt.Frame()
	tt.Frame()
	if !slices.Equal(reads, []string{"four", "five"}) {
		t.Fatalf("visible tile requests %v, want last row", reads)
	}
	reads = reads[:0]
	o.Output = o.Output[:3]
	s.Publish()
	tt.Frame()
	tt.Frame()
	if !slices.Equal(reads, []string{"one", "two", "three"}) {
		t.Fatalf("collapsed gallery requested %v, want first row", reads)
	}
}

func TestOverviewGalleryRespondsToPaneWidth(t *testing.T) {
	uitest.Parallel(t)
	var s OverviewState

	o := &Overview{}
	for i := range 51 {
		name := fmt.Sprintf("file-%02d.md", i)
		o.Output = append(o.Output, OverviewAsset{ID: name, Name: name})
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { ui.Dynamic(func() { s.gallery(c, o, false) }) })
	}, 320, 650, "en")
	for _, tc := range []struct{ width, columns int }{{318, 3}, {724, 6}, {470, 4}, {970, 8}, {200, 1}, {226, 2}, {318, 3}} {
		tt.Resize(float32(tc.width), 650)
		tt.Frame()
		tt.Frame()
		wantW := float32(tc.width+9)/float32(tc.columns) - 9
		for i, a := range o.Output[:tc.columns] {
			button, ok := tt.AccessByRole(ui.RoleButton, a.Name)
			if ok != (i < tc.columns) {
				t.Fatalf("width=%d, item=%d, visible=%v", tc.width, i, ok)
			}
			if !ok {
				break
			}
			b := button.Bounds
			if math.Abs(float64(b.W-wantW)) > 0.01 || math.Abs(float64(b.X-float32(i)*(wantW+9))) > 0.01 || b.Y != 5 {
				t.Fatalf("width=%d, item=%d, bounds=%v, want width %v", tc.width, i, b, wantW)
			}
		}
	}
	fourth, ok := tt.AccessByRole(ui.RoleButton, o.Output[3].Name)
	if !ok || fourth.Bounds.Y != 5+93+11 || fourth.Bounds.X != 0 {
		t.Fatalf("fourth tile %v", fourth.Bounds)
	}
	o.Output = o.Output[:1]
	s.Publish()
	tt.Frame()
	b, _ := tt.AccessByRole(ui.RoleButton, o.Output[0].Name)
	if b.Bounds.W != 100 || b.Bounds.X != 0 {
		t.Fatalf("single result stretched: %v", b.Bounds)
	}
}

func TestOverviewRecentOutputsAndPagedHistory(t *testing.T) {
	for _, list := range []bool{false, true} {
		t.Run(fmt.Sprintf("list=%v", list), func(t *testing.T) {
			s := OverviewState{Docked: true}
			s.galleryList().Set(list)
			o := &Overview{Session: true, ResolveThumbnail: func(id string, detail bool) *conversation.Image {
				return &conversation.Image{ID: id}
			}}
			add := func(n int) {
				for range n {
					id := fmt.Sprintf("picture-%02d.png", len(o.Output)+1)
					o.Output = append(o.Output, OverviewAsset{ID: id, Name: id, Picture: true})
				}
			}
			var calls int
			o.Load = func(more bool) {
				if !more || s.historyScroll == nil {
					t.Fatal("page requested outside history")
				}
				calls++
			}
			add(20)
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Dark); OverviewPanel(c, &s, o) }, 358, 500, "zh-CN")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			settle := func() {
				for range 4 {
					s.Publish()
					tt.Frame()
				}
			}
			settle()
			if tt.HasText("查看更多") {
				t.Fatal("exactly 20 items with no older page should have no history link")
			}
			o.More, o.Before = true, 101
			settle()
			s.scroll.ScrollTo(0, s.scroll.MaxY())
			settle()
			y := s.scroll.Y()
			if calls != 0 || !tt.HasText("查看更多") || !tt.HasText("picture-20.png") || y <= 0 {
				t.Fatalf("recent page: %d calls at %v: %q", calls, y, tt.Texts())
			}
			if err := tt.Click("查看更多"); err != nil {
				t.Fatal(err)
			}
			settle()
			if s.historyScroll == nil || s.historyScroll.Y() != 0 || calls != 0 {
				t.Fatal("history did not open at the top")
			}
			s.historyScroll.ScrollTo(0, s.historyScroll.MaxY())
			settle()
			if calls != 1 {
				t.Fatalf("history requested %d pages at the edge", calls)
			}
			add(26)
			o.Before = 50
			settle()
			if calls != 1 {
				t.Fatal("appending rows triggered another page")
			}
			if err := tt.Click("返回上下文"); err != nil {
				t.Fatal(err)
			}
			settle()
			if s.historyScroll != nil || s.scroll.Y() != y || !tt.Focused("查看更多") || !tt.HasText("picture-20.png") || tt.HasText("picture-21.png") || calls != 1 {
				t.Fatalf("return: %d calls, scroll=%v want %v, texts=%q", calls, s.scroll.Y(), y, tt.Texts())
			}
		})
	}
}
