package composer

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewDetailNavigation(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 48)))
	defer bitmap.ReleasePixels()
	var opened string
	img := func(name string) OverviewAsset {
		return OverviewAsset{ID: name, Name: "images/" + name, Picture: true, Thumbnail: &conversation.Image{Source: bitmap}}
	}
	o := &Overview{
		Session:   true,
		Output:    []OverviewAsset{img("one.png"), {ID: "readme", Name: "README.md"}, img("two.png")},
		Sources:   []OverviewAsset{img("src.png"), img("other.png")},
		OpenAsset: func(id string) { opened = id },
	}
	s := OverviewState{Docked: true, disclosures: map[string]*ui.Signal[bool]{"sources": ui.NewSignal(true)}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Dark); OverviewPanel(c, &s, o) }, 358, 760, "en")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	check := func(id, index string) {
		t.Helper()
		if s.detailID != id || !tt.HasText(index) || !tt.HasText(id) {
			t.Fatalf("want %s %s: got %q %q", id, index, s.detailID, tt.Texts())
		}
	}
	back := i18n.In("en", "chat_assets_back")
	click("images/one.png")
	check("one.png", "1 / 2")
	if opened != "" || !tt.Focused(back) || tt.HasText("README.md") || !s.hasGroups || !s.anyOpen {
		t.Fatalf("unexpected detail state: opened=%q back=%v texts=%v", opened, tt.Focused(back), tt.Texts())
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	check("two.png", "2 / 2")
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	check("one.png", "1 / 2")
	click(i18n.In("en", "chat_image_next"))
	check("two.png", "2 / 2")
	click(i18n.In("en", "chat_image_previous"))
	check("one.png", "1 / 2")
	click("images/two.png")
	check("two.png", "2 / 2")
	click(i18n.In("en", "chat_image_preview"))
	if opened != "two.png" {
		t.Fatalf("full viewer opened %q", opened)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused("images/one.png") || tt.HasText(back) {
		t.Fatalf("Escape lost original focus %v", tt.Texts())
	}
	click("README.md")
	if opened != "readme" || tt.HasText(back) {
		t.Fatalf("ordinary file opened %q", opened)
	}
	click("images/src.png")
	check("src.png", "1 / 2")
	click(i18n.In("en", "chat_image_next"))
	check("other.png", "2 / 2")
	click(back)
	if !tt.Focused("images/src.png") {
		t.Fatal("back lost source focus")
	}
	click("images/src.png")
	s.foldCommand = new(false)
	s.Refresh()
	tt.Frame()
	if s.detailID != "" || tt.HasText(back) || s.anyOpen {
		t.Fatalf("fold left detail active: %v", tt.Texts())
	}
}

func TestOverviewDetailVisibilityAndScroll(t *testing.T) {
	if galleryColumns(316) != 3 || galleryColumns(970) != 8 {
		t.Fatal("pane border changed the number of columns")
	}
	s := OverviewState{Docked: true}
	s.historyScroll = ui.NewScrollState()
	reads := map[string]int{}
	o := &Overview{Session: true, ResolveThumbnail: func(id string, detail bool) *conversation.Image {
		reads[id]++
		return &conversation.Image{ID: id}
	}}
	for i := range 40 {
		id := fmt.Sprintf("%d.png", i)
		o.Output = append(o.Output, OverviewAsset{ID: id, Name: id, Picture: true})
	}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 358, 550, "en")
	clear(reads)
	s.historyScroll.ScrollTo(0, 530)
	tt.Frame()
	tt.Frame()
	original := s.historyScroll.Y()
	a := o.Output[18]
	clear(reads)
	if err := tt.Click(a.Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if original <= 0 || s.detailID != a.ID || reads[a.ID] == 0 || reads["39.png"] != 0 || len(reads) > 8 {
		t.Fatalf("scroll=%v detail=%q reads=%v", original, s.detailID, reads)
	}
	clear(reads)
	s.detailScroll.ScrollTo(0, s.detailScroll.MaxY())
	tt.Frame()
	tt.Frame()
	if reads["39.png"] == 0 || reads["0.png"] != 0 || reads[a.ID] != 0 {
		t.Fatalf("offscreen tiles retained: %v", reads)
	}
	// A background inventory update must not remount the detail or jump to
	// the selected item while the user is browsing other thumbnails.
	detailY := s.detailScroll.Y()
	prior := o.Output
	o.Output = append([]OverviewAsset{{ID: "new", Name: "new.png", Picture: true}}, prior...)
	s.Refresh()
	tt.Frame()
	tt.Frame()
	if detailY <= 0 || s.detailScroll.Y() != detailY || s.detailID != a.ID || !tt.HasText("20 / 41") {
		t.Fatalf("inventory update lost selection or scroll: id=%q scroll=%v want %v", s.detailID, s.detailScroll.Y(), detailY)
	}
	o.Output = prior
	s.Refresh()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if s.historyScroll.Y() != original || !tt.Focused(a.Name) {
		t.Fatalf("restored scroll=%v, want %v, focused=%v", s.historyScroll.Y(), original, tt.Focused(a.Name))
	}
	s.openDetail(o, a, false)
	tt.Frame()
	o.Output = o.Output[:4]
	s.Refresh()
	tt.Frame()
	if s.detailID != "" || !tt.HasText(i18n.In("en", "chat_assets_back")) || tt.HasText("Image preview") {
		t.Fatal("removed image kept its detail open")
	}
}

func TestOverviewDetailRestoresNarrowGalleryEnd(t *testing.T) {
	s := OverviewState{Docked: true}
	s.historyScroll = ui.NewScrollState()
	o := &Overview{Session: true, ResolveThumbnail: func(id string, detail bool) *conversation.Image { return &conversation.Image{ID: id} }}
	for i := range 40 {
		id := fmt.Sprintf("%d.png", i)
		o.Output = append(o.Output, OverviewAsset{ID: id, Name: id, Picture: true})
	}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 310, 530, "en")
	tt.Frame()
	s.historyScroll.ScrollTo(0, s.historyScroll.MaxY())
	tt.Frame()
	tt.Frame()
	original := s.historyScroll.Y()
	if err := tt.Click("39.png"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(i18n.In("en", "composer_back")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if original <= 0 || s.historyScroll.Y() != original || !tt.Focused("39.png") {
		t.Fatalf("restored narrow gallery scroll=%v, want %v, focused=%v", s.historyScroll.Y(), original, tt.Focused("39.png"))
	}
}

func TestOverviewDetailWithoutThumbnailOpensOriginal(t *testing.T) {
	var s OverviewState
	var opened string
	o := &Overview{OpenAsset: func(id string) { opened = id }}
	for _, a := range []OverviewAsset{
		{ID: "unavailable", Picture: true},
		{ID: "missing", Picture: true, Thumbnail: &conversation.Image{Missing: true}},
	} {
		s.openDetail(o, a, false)
		if s.detailID != "" || opened != a.ID {
			t.Fatalf("unavailable image %q: detail=%q opened=%q", a.ID, s.detailID, opened)
		}
	}
}

func TestOverviewDetailKeepsNavigationWhileInventoryChanges(t *testing.T) {
	s := OverviewState{Docked: true}
	o := &Overview{Session: true, ResolveThumbnail: func(id string, detail bool) *conversation.Image { return &conversation.Image{ID: id} }}
	for i := range 40 {
		id := fmt.Sprintf("%d.png", i)
		o.Output = append(o.Output, OverviewAsset{ID: id, Name: id, Picture: true})
	}
	s.openDetail(o, o.Output[1], false)
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 358, 550, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	next, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_image_next"))
	if !ok {
		t.Fatal("missing next image action")
	}
	before := len(tt.Remakes())
	at := next.Bounds.Center()
	tt.Press(at, 0)
	o.Steps = append(o.Steps, conversation.Step{})
	s.Publish()
	tt.Frame()
	o.Output = append([]OverviewAsset{{ID: "new", Name: "new.png", Picture: true}}, o.Output...)
	s.Refresh()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if s.detailID != "2.png" || !tt.HasText("4 / 20") || !tt.Focused(i18n.In("en", "chat_assets_back")) {
		t.Errorf("lost navigation after inserting a picture: %q, %q", s.detailID, tt.Texts())
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && rec.Made >= len(o.Output) {
			t.Errorf("%s remade %d nodes while browsing pictures", rec.At, rec.Made)
		}
	}
}

func TestOverviewMeterSurvivesPreviewChanges(t *testing.T) {
	s := OverviewState{Docked: true}
	o := &Overview{
		Session:          true,
		Usage:            &conversation.ContextStats{Tokens: new(uint64(2000)), Limit: 10000},
		Output:           []OverviewAsset{{ID: "file", Name: "preview.png", Picture: true}},
		ResolveThumbnail: func(id string, detail bool) *conversation.Image { return &conversation.Image{ID: id} },
	}
	s.openDetail(o, o.Output[0], false)
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 358, 550, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	*o.Usage.Tokens = 3000
	s.Publish()
	tt.Frame()
	if !tt.HasText("30%") {
		t.Errorf("stale usage while the preview remained open: %q", tt.Texts())
	}
	meter, ok := tt.AccessByRole(ui.RoleDisclosure, i18n.In("en", "chat_assets_usage"))
	if !ok {
		t.Fatal("missing meter")
	}
	at := meter.Bounds.Center()
	tt.Press(at, 0)
	o.Output = nil
	o.Usage = &conversation.ContextStats{Tokens: new(uint64(3000)), Limit: 10000}
	s.Publish()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if !s.usageOpen || s.detailID != "" {
		t.Fatalf("removing the picture interrupted a meter press: open=%v detail=%q", s.usageOpen, s.detailID)
	}
}

func TestOverviewScrollReadsOlderPictures(t *testing.T) {
	for _, detail := range []bool{false, true} {
		t.Run(fmt.Sprintf("detail=%t", detail), func(t *testing.T) {
			s := OverviewState{Docked: true}
			s.historyScroll = ui.NewScrollState()
			o := &Overview{Session: true, More: true, Before: 100, ResolveThumbnail: func(id string, detail bool) *conversation.Image { return &conversation.Image{ID: id} }}
			var requests []uint64
			o.Load = func(more bool) {
				if !more {
					t.Fatal("reset history while paging")
				}
				requests = append(requests, o.Before)
			}
			appendPage := func() {
				for range 42 {
					id := fmt.Sprintf("%d.png", len(o.Output))
					o.Output = append(o.Output, OverviewAsset{ID: id, Name: id, Picture: true})
				}
			}
			appendPage()
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 358, 550, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			scroll := s.historyScroll
			if detail {
				if err := tt.Click("0.png"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				scroll = s.detailScroll
			}
			settle := func() {
				for range 5 {
					s.Publish()
					tt.Frame()
				}
			}
			settle()
			if len(requests) != 0 {
				t.Fatalf("offscreen read: %v", requests)
			}
			scroll.ScrollTo(0, scroll.MaxY()-55)
			settle()
			if len(requests) != 1 || requests[0] != 100 {
				t.Fatalf("near end: %v", requests)
			}
			y := scroll.Y()
			o.Before = 50
			appendPage()
			settle()
			if len(requests) != 1 || y != scroll.Y() || detail && s.detailID != "0.png" {
				t.Fatalf("after append: %v y=%v want %v selected %q", requests, scroll.Y(), y, s.detailID)
			}
			scroll.ScrollTo(0, scroll.MaxY())
			settle()
			if len(requests) != 2 || requests[1] != 50 {
				t.Fatalf("second end: %v", requests)
			}
			o.More, o.Before = false, 0
			settle()
			if len(requests) != 2 {
				t.Fatalf("continued past end: %v", requests)
			}
		})
	}
}

func TestOverviewSparseHistoryDoesNotDrain(t *testing.T) {
	s := OverviewState{Docked: true}
	calls := 0
	o := &Overview{Session: true, More: true, Before: 80, Load: func(more bool) {
		if !more {
			t.Fatal("history request discarded the existing inventory")
		}
		calls++
	}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 358, 550, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle := func() {
		for range 5 {
			s.Publish()
			tt.Frame()
		}
	}
	settle()
	if calls != 0 {
		t.Fatal("context fetched an older page automatically")
	}
	if err := tt.Click(i18n.In("en", "chat_assets_view_more")); err != nil {
		t.Fatal(err)
	}
	settle()
	if calls != 1 {
		t.Fatalf("empty history viewport made %d requests", calls)
	}
	o.Before = 40
	settle()
	if calls != 1 {
		t.Fatalf("scanned another sparse page automatically: %d", calls)
	}
	if err := tt.Click(i18n.In("en", "chat_assets_more")); err != nil {
		t.Fatal(err)
	}
	o.Failed = true
	settle()
	if calls != 2 {
		t.Fatalf("failed history read retried automatically: %d", calls)
	}
	if err := tt.Click(i18n.In("en", "chat_retry")); err != nil {
		t.Fatal(err)
	}
	o.Failed, o.More, o.Before = false, false, 0
	o.Output = []OverviewAsset{{ID: "earlier", Name: "earlier.pdf"}}
	settle()
	if calls != 3 || !tt.HasText("earlier.pdf") {
		t.Fatalf("retry: calls %d, texts %v", calls, tt.Texts())
	}
}
