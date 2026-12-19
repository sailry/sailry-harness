//go:build mygo1

package kit

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestLoopAndChevronMotion(t *testing.T) {
	for _, mark := range []struct {
		name string
		draw func(*ui.Context, float32, s.Color) ui.Element
	}{{"Loop", Loop}, {"Chevrons", Chevrons}} {
		t.Run(mark.name, func(t *testing.T) {
			tt := uitest.New(func(c *ui.Context) {
				mark.draw(c, 32, s.RGB(0, 120, 200)).Label(mark.name)
			}, 32, 32, 1, "", ui.TesterOptions{})
			t.Cleanup(tt.Close)
			if info, ok := tt.AccessByRole(ui.RoleProgress, mark.name); !ok || info.Bounds.W != 32 || info.Bounds.H != 32 {
				t.Fatalf("progress: %+v", info)
			}
			initial := bytes.Clone(tt.Image().Pix)
			tt.Advance(250 * time.Millisecond)
			if !motionDue(tt) || bytes.Equal(initial, tt.Image().Pix) {
				t.Fatal("active mark did not animate")
			}
			tt.SetReduceMotion(true)
			tt.Advance(100 * time.Millisecond)
			still := bytes.Clone(tt.Image().Pix)
			tt.Advance(250 * time.Millisecond)
			if motionDue(tt) || !bytes.Equal(still, tt.Image().Pix) {
				t.Fatal("reduced motion did not stop the mark")
			}
		})
	}
}
