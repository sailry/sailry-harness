package composer

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewKeepsPressedInventoryDuringProgress(t *testing.T) {
	for _, docked := range []bool{true, false} {
		t.Run(fmt.Sprintf("docked=%t", docked), func(t *testing.T) {
			s := OverviewState{Docked: docked, all: map[string]bool{"output": true}}
			var opened string
			o := &Overview{
				Session: true, Turn: true, Status: conversation.Running, Active: true, Elapsed: time.Second,
				Steps:      []conversation.Step{{Text: "Build", State: conversation.StepInProgress}, {Text: "Test"}},
				GitChanges: &Changes{Added: 1},
				OpenAsset:  func(string) { t.Error("called old handler") },
			}
			add := func() {
				id := fmt.Sprintf("file-%d.txt", len(o.Output))
				o.Output = append(o.Output, OverviewAsset{ID: id, Name: id})
			}
			for range 40 {
				add()
			}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(style.Size(style.Fill), style.Align(style.End)).Children(func() {
					if docked {
						OverviewPanel(c, &s, o)
					} else {
						OverviewButton(c, &s, o, 32)
					}
				})
			}, 360, 640, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			if !docked {
				if err := tt.Click(i18n.In("en", "chat_assets_title")); err != nil {
					t.Fatal(err)
				}
				tt.Advance(200 * time.Millisecond)
			}
			tt.Frame()
			tt.Frame()
			b, ok := tt.AccessByRole(ui.RoleButton, o.Output[0].Name)
			if !ok {
				t.Fatalf("no file button: %q", tt.Texts())
			}
			before := len(tt.Remakes())
			at := b.Bounds.Center()
			tt.Press(at, 0)
			o.Steps[0].State = conversation.StepCompleted
			o.Elapsed += time.Second
			o.Loading = true
			s.Publish()
			tt.Frame()
			o.GitChanges.Added++
			o.Loading = false
			o.Output[1].Name = "renamed.txt"
			o.OpenAsset = func(id string) { opened = id }
			add()
			s.Refresh()
			tt.Frame()
			if !tt.HasText("renamed.txt") || !tt.HasText("1/2") || !docked && (!tt.HasText("file-40.txt") || !tt.HasText("2s")) {
				t.Errorf("stale inventory or progress: %q", tt.Texts())
			}
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() && rec.Made >= 40 {
					t.Errorf("%s rebuilt %d nodes for progress or one file", rec.At, rec.Made)
				}
			}
			tt.Release(at)
			tt.Frame()
			if opened != o.Output[0].ID {
				t.Errorf("inventory press opened %q", opened)
			}
			// The last row of a docked gallery mounts as it comes into view.
			if docked {
				s.scroll.ScrollTo(0, s.scroll.MaxY())
				tt.Frame()
				tt.Frame()
				if tt.HasText("file-40.txt") || !tt.HasText("file-19.txt") {
					t.Fatal("context did not stay capped at the 20 newest files")
				}
				if err := tt.Click(i18n.In("en", "chat_assets_view_more")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				s.historyScroll.ScrollTo(0, s.historyScroll.MaxY())
				tt.Frame()
				tt.Frame()
				if !tt.HasText("file-40.txt") {
					t.Fatal("missing appended file at end of inventory")
				}
			}
		})
	}
}

// Group visibility, counters and the clicked revision can all change while
// a live diff is being pressed. Keep the file's interactive row by path.
func TestOverviewLiveChangesAndVisibleGroups(t *testing.T) {
	s := OverviewState{Docked: true}
	o := &Overview{Session: true}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		i18n.Bind(c, nil)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			s.GroupButton(c)
			OverviewPanel(c, &s, o)
		})
	}, 400, 680, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if s.hasGroups {
		t.Fatal("empty inventory has groups")
	}
	o.GitChanges = &Changes{Added: 1, Recent: []ChangedFile{{Path: "one.go", Added: 1}}}
	s.Publish()
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, "one.go")
	if !ok || !s.anyOpen {
		t.Fatalf("missing initial change: %q", tt.Texts())
	}
	at := b.Bounds.Center()
	tt.Press(at, 0)
	var target string
	o.OpenChange = func(turn, path string) { target = turn + "/" + path }
	o.Changes = []OverviewChange{{Path: "one.go", Added: 103, Turn: "next"}, {Path: "two.go", Added: 5}}
	o.Citations = []conversation.Citation{{Title: "Reference", URI: "https://example.org"}}
	s.Publish()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if target != "next/one.go" || !tt.HasText("+108") || !tt.HasText("two.go") {
		t.Errorf("live diff press opened %q: %q", target, tt.Texts())
	}
	if err := tt.Click(i18n.In("en", "chat_assets_fold_all")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.anyOpen || tt.HasText("one.go") {
		t.Fatal("live groups did not fold")
	}
	o.Changes = nil
	o.GitChanges = nil
	o.Citations = nil
	s.Publish()
	tt.Frame()
	if s.hasGroups {
		t.Fatal("empty inventory kept stale groups")
	}
	o.Output = []OverviewAsset{{ID: "new", Name: "new.txt"}}
	s.Publish()
	tt.Frame()
	if !s.anyOpen || !tt.HasText("new.txt") {
		t.Fatalf("fold affected a group that did not exist: %q", tt.Texts())
	}
}

func TestOverviewVisibleThumbnailFollowsResolverAvailability(t *testing.T) {
	s := OverviewState{Docked: true}
	o := &Overview{Session: true, Output: []OverviewAsset{{ID: "one", Name: "one.png", Picture: true}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		OverviewPanel(c, &s, o)
	}, 360, 500, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	var readers, starts int
	o.ResolveThumbnail = func(id string, detail bool) *conversation.Image {
		starts++
		readers++
		ui.OnCleanup(func() { readers-- })
		return nil
	}
	s.Publish()
	tt.Frame()
	o.Steps = []conversation.Step{{Text: "Verify"}}
	s.Publish()
	tt.Frame()
	if starts != 1 || readers != 1 {
		t.Errorf("thumbnail starts=%d readers=%d, want one stable reader", starts, readers)
	}
	o.ResolveThumbnail = nil
	s.Publish()
	tt.Frame()
	if readers != 0 {
		t.Errorf("removed resolver kept %d thumbnail readers", readers)
	}
}
