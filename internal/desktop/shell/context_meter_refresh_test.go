package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestContextMeterKeepsPressAndUpdatesOpenSummary(t *testing.T) {
	a := New(preview.Load())
	cv := a.Data.Find(a.Sidebar.Selected)
	usage := *cv.Session.Usage
	usage.Context, usage.Window = .1, 100000
	cv.Session.Usage = &usage
	tt := uitest.New(a.View, 1360, 1024, 1, "en", ui.TesterOptions{Dark: true})
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	at := ring(t, a, tt).Center()
	tt.Press(at, 0)
	for range 3 {
		copy := *cv.Session.Usage
		cv.Session.Usage = &copy
		a.Notify()
		tt.Frame()
	}
	// Crossing an occupancy threshold changes the accessible name while
	// the button is down. The same button must still handle release.
	cv.Session.Usage.Context = .6
	a.NotifySession(cv.ID)
	tt.Frame()
	tt.Release(at)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.Composer(cv.ID).Meter.Open || !tt.HasText("60% used") {
		t.Fatalf("a repeated window notification dropped the meter press or summary: %v", a.Composer(cv.ID).Meter.Open)
	}
	before := len(tt.Remakes())
	a.Notify()
	tt.Frame()
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "context_meter") {
			t.Errorf("unchanged meter remade %d nodes at %s", rec.Made, rec.At)
		}
	}
	more := i18n.In("en", "meter_show_details")
	details, ok := tt.AccessNamed(more)
	if !ok {
		t.Fatal("missing detail action")
	}
	tt.Press(details.Bounds.Center(), 0)
	cv.Session.Usage.Context = .11
	cv.Session.Usage.Speed = 123
	a.NotifySession(cv.ID)
	tt.Frame()
	if !tt.HasText("11% used") || !tt.HasText("123/s") {
		t.Errorf("summary missed new usage: %q", tt.Texts())
	}
	tt.Release(details.Bounds.Center())
	tt.Frame()
	if !a.Composer(cv.ID).Meter.Expanded {
		t.Error("usage update dropped the details press")
	}
}
