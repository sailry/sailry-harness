//go:build mygo1

package composer_test

import (
	"math"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// AboveSlot's row sits 8 over the input surface. A queue, folded or
// unfolded, shows between the row and the surface, so neither covers the
// other, and the activity strip keeps its own room over the row.
func TestAboveSlotSitsOverQueueAndSurface(t *testing.T) {
	uitest.Parallel(t)
	const rowH, gap = 32, 8
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.5 }
	measure := func(t *testing.T, queue []composer.Queued, unfold bool) (row, field ui.AccessInfo, tt *ui.Tester) {
		t.Helper()
		tt = tray("en", func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}, MaxWidth: 700,
				AboveSlot: func(c *ui.Context) {
					ui.ButtonBase().Label("shortcut").Style(s.Width(s.Fill), s.Height(rowH))
				}}
		})
		tt.SetScale(1)
		settle(tt)
		if unfold {
			fold(t, tt, "en", len(queue))
		}
		var ok bool
		if row, ok = tt.AccessByRole(ui.RoleButton, "shortcut"); !ok {
			t.Fatal("no above row")
		}
		if field, ok = tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer")); !ok {
			t.Fatal("no editor")
		}
		return row, field, tt
	}
	t.Run("no queue", func(t *testing.T) {
		uitest.Parallel(t)
		row, field, _ := measure(t, nil, false)
		if got := field.Bounds.Y - 12 - (row.Bounds.Y + row.Bounds.H); !near(got, gap) || !near(row.Bounds.H, rowH) {
			t.Fatalf("row bottom to surface %v (h %v), want %v", got, row.Bounds.H, gap)
		}
	})
	for _, unfold := range []bool{false, true} {
		name := "folded queue"
		if unfold {
			name = "unfolded queue"
		}
		t.Run(name, func(t *testing.T) {
			uitest.Parallel(t)
			queue := four()
			row, field, tt := measure(t, queue, unfold)
			header, ok := queueHeader(tt, "en", len(queue))
			if !ok || header.Expanded != unfold {
				t.Fatalf("header %+v, found %v", header, ok)
			}
			bottom := row.Bounds.Y + row.Bounds.H
			if header.Bounds.Y < bottom+gap-0.5 || header.Bounds.Y+header.Bounds.H > field.Bounds.Y-12+0.5 {
				t.Fatalf("queue header %+v not between row bottom %v and surface %v", header.Bounds, bottom, field.Bounds.Y-12)
			}
			if unfold {
				// Every row's control lies under the above row, over the surface.
				seen := 0
				for _, e := range tt.AccessAll() {
					if e.Role == ui.RoleButton && e.Name == i18n.In("en", "queue_edit") {
						seen++
						if e.Bounds.Y < bottom || e.Bounds.Y+e.Bounds.H > field.Bounds.Y-12 {
							t.Fatalf("queued row control %+v overlaps the row (bottom %v) or surface (%v)", e.Bounds, bottom, field.Bounds.Y-12)
						}
					}
				}
				if seen == 0 {
					t.Fatal("expanded queue has no measurable edit controls")
				}
			}
		})
	}
}
