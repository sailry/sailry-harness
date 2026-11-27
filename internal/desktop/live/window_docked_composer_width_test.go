package live

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

// ComposerMaxWidth widens only the composer-only surface and drops its own
// side gutter; ComposerEditorMinHeight raises only the editor's minimum. The
// default mount keeps the two-line editor, and toolbar sizes never change.
func TestMountedComposerMaxWidthSpansHostContent(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	snapshot.Providers[1].Models[0].Tools = true
	source := &conversationTestTransport{snapshot: snapshot}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	host := &windowViewHost{runtime: r}
	measure := func(id string, maxWidth, minHeight float32, width int) (field, attach ui.AccessInfo) {
		t.Helper()
		mount := host.mountConversation(view.ConversationSpec{
			Association:             &view.ConversationAssociation{Namespace: "studio", Kind: "document", ID: id},
			Profile:                 &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
			ComposerMaxWidth:        maxWidth,
			ComposerEditorMinHeight: minHeight,
		})
		t.Cleanup(mount.Close)
		window := ui.NewTester(func(c *ui.Context) { r.drain(c); mount.RenderComposer(c) }, width, 400)
		window.SetLocale("en")
		window.Frame()
		window.Frame()
		var ok bool
		if field, ok = window.AccessByRole(ui.RoleTextField, i18n.In("en", "composer")); !ok {
			t.Fatalf("%s: no editor", id)
		}
		if attach, ok = window.AccessByRole(ui.RoleButton, i18n.In("en", "composer_attachment")); !ok {
			t.Fatalf("%s: no Attach", id)
		}
		return field, attach
	}
	// The surface pads its editor by 12 on each side.
	const inset = 12
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.5 }

	native, nativeAttach := measure("native", 0, 0, 1200)
	if want := float32(composer.Width - 2*24 - 2*inset); !near(native.Bounds.W, want) {
		t.Fatalf("default composer editor is %v wide, want %v", native.Bounds.W, want)
	}
	if !near(native.Bounds.H, 42) {
		t.Fatalf("default editor is %v tall, want the two-line 42", native.Bounds.H)
	}
	wide, wideAttach := measure("wide", 956, 0, 1200)
	if want := float32(956 - 2*inset); !near(wide.Bounds.W, want) || !near(wide.Bounds.X, (1200-956)/2+inset) {
		t.Fatalf("wide editor at x=%v w=%v, want x=%v w=%v", wide.Bounds.X, wide.Bounds.W, (1200-956)/2+inset, want)
	}
	if !near(wide.Bounds.H, native.Bounds.H) || !near(wideAttach.Bounds.W, nativeAttach.Bounds.W) || !near(wideAttach.Bounds.H, nativeAttach.Bounds.H) {
		t.Fatalf("width changed sizes: editor h %v→%v, Attach %vx%v→%vx%v", native.Bounds.H, wide.Bounds.H,
			nativeAttach.Bounds.W, nativeAttach.Bounds.H, wideAttach.Bounds.W, wideAttach.Bounds.H)
	}
	// Narrower than its maximum, it fills the host's column with no gutter.
	narrow, _ := measure("narrow", 956, 0, 640)
	if !near(narrow.Bounds.X, inset) || !near(narrow.Bounds.W, 640-2*inset) {
		t.Fatalf("narrow editor at x=%v w=%v, want flush with the host", narrow.Bounds.X, narrow.Bounds.W)
	}
	tall, tallAttach := measure("tall", 956, 68, 1200)
	if !near(tall.Bounds.H, 68) || !near(tall.Bounds.W, wide.Bounds.W) || !near(tallAttach.Bounds.H, nativeAttach.Bounds.H) {
		t.Fatalf("raised editor %vx%v, Attach h %v; want h 68, w %v, Attach h %v", tall.Bounds.W, tall.Bounds.H, tallAttach.Bounds.H, wide.Bounds.W, nativeAttach.Bounds.H)
	}
}
