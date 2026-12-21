package composer

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// TestInteractionCapsuleTones checks that a pending approval washes its
// capsule in Warning and a pending question in Info, on both themes, while
// an approval capsule holding only receipts keeps the muted chip: the
// composer's neutral material, untinted.
func TestInteractionCapsuleTones(t *testing.T) {
	uitest.Parallel(t)
	const width, height = 480, 200
	const none, warm, cool = 0, 1, -1 // the wash's lean: none, amber, blue
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		for _, tc := range []struct {
			name, label string
			view        func(s *State, c *ui.Context)
			lean        int
		}{
			{"pending approval", i18n.In("en", "approval_live_count", "count", 1),
				func(s *State, c *ui.Context) { s.approvals(c, []Approval{{ID: "a", Title: "Run"}}, nil) }, warm},
			{"approval receipt", i18n.In("en", "approval_receipt"),
				func(s *State, c *ui.Context) { s.approvals(c, []Approval{{ID: "a", Title: "Run", Receipt: true}}, nil) }, none},
			{"pending question", i18n.In("en", "question_reply"),
				func(s *State, c *ui.Context) { s.ask(c, &Ask{ID: "q", Prompt: "Which?"}, nil) }, cool},
		} {
			t.Run(tc.name, func(t *testing.T) {
				uitest.Parallel(t)
				s := New("local/model")
				tt := uitest.New(func(c *ui.Context) {
					theme.Apply(c, "", mode)
					ui.Dynamic(func() {
						ui.Column().Style(style.Size(style.Fill), style.Padding(40), style.Align(style.Start), style.Background(theme.Of(c).Background)).Children(func() { tc.view(s, c) })
					})
				}, width, height, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
				capsule, ok := tt.AccessNamed(tc.label)
				if !ok {
					t.Fatalf("capsule %q not drawn; texts=%v", tc.label, tt.Texts())
				}
				img := tt.Image()
				scale := float32(img.Bounds().Dx()) / width
				at := func(x, y float32) color.RGBA { return img.RGBAAt(int(x*scale), int(y*scale)) }
				mid := capsule.Bounds.Y + capsule.Bounds.H/2
				// Inside the round end, clear of the border, icon and text,
				// against the page just left of the capsule.
				got, ground := at(capsule.Bounds.X+5, mid), at(capsule.Bounds.X-10, mid)
				// Every chip has the composer's material, so it stands off the page.
				if !far(got, ground, 3) {
					t.Fatalf("chip has no fill: got %v over %v", got, ground)
				}
				// Amber is red over blue; Info blue the other way.
				lean := int(got.R) - int(got.B) - (int(ground.R) - int(ground.B))
				if tc.lean == none {
					if max(lean, -lean) > 3 {
						t.Fatalf("muted chip %v over %v is tinted", got, ground)
					}
					return
				}
				// Both tones must lie outside the neutral tolerance so that
				// rounding or dithering alone cannot satisfy the check.
				if lean*tc.lean <= 3 {
					t.Fatalf("wash %v over %v has insufficient tint in direction %d", got, ground, tc.lean)
				}
			})
		}
	}
}

func far(a, b color.RGBA, d int) bool {
	abs := func(v int) int { return max(v, -v) }
	return abs(int(a.R)-int(b.R)) > d || abs(int(a.G)-int(b.G)) > d || abs(int(a.B)-int(b.B)) > d
}
