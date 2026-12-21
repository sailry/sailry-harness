package live

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestChildRefreshRetainsCompletedText(t *testing.T) {
	source, parents := childPanelFixture(t, 1, 1)
	controller := client.New(source)
	defer controller.Close()
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	app := r.App
	app.Effects = false
	tt := uitest.New(app.View, 1440, 880, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	defer tt.Close()
	settle := func(ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			tt.Frame()
			if ready() {
				return
			}
			runtime.Gosched()
		}
		t.Fatalf("session did not load: %.400q", tt.Texts())
	}
	parent := parents[0]
	child := source.conversations[parent].Page.Children[0].Run.Session
	app.OpenConversation(parent.String())
	app.Notify()
	settle(func() bool { return app.PanelOwner() == parent.String() && tt.HasText("Delegate round 0") })
	r.openLiveChild(app.Data.Find(parent.String()), child.String())
	app.Notify()
	settle(func() bool { return tt.HasText(childPanelMarker(child)) && tt.HasText("Accepted reply") })
	// A parent tool row can legitimately rebuild on a child update. Check
	// the child's actual selection rather than window-wide remake counts.
	b, ok := tt.Find("Accepted reply")
	if !ok || b.W <= 0 || b.H <= 0 {
		t.Fatalf("child text not visible: %v", b)
	}
	y := b.Y + b.H/2
	tt.Press(ui.Point{X: b.X + 1, Y: y}, 0)
	tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: y})
	tt.MoveTo(ui.Point{X: b.X + b.W - 1, Y: y})
	tt.Frame()
	tt.Release(ui.Point{X: b.X + b.W - 1, Y: y})
	tt.Frame()
	tt.Frame()
	copySelection := func() string {
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		return tt.Clipboard()
	}
	if got := copySelection(); got != "Accepted reply" {
		t.Fatalf("selection before refresh = %q", got)
	}
	tt.SetClipboard("")
	app.NotifySession(child.String())
	tt.Frame()
	if !tt.HasText(childPanelMarker(child)) || !tt.HasText("Accepted reply") {
		t.Fatal("refresh lost the completed child turn")
	}
	if got := copySelection(); got != "Accepted reply" {
		t.Fatalf("refresh lost child selection: copied %q", got)
	}
}
