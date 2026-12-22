package live

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A one-frame reflow in an anchored table shifts the text above it, even
// when a settled screenshot and the final scroll position look correct.
func TestModelPickerKeepsTranscriptFrames(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
	snapshot.Page = cacheTestPage(id, 1, "Inspect changes")
	const table = "| File | Changes |\n| --- | --- |\n| A | Several lines of layout text to wrap inside a table cell |\n| B | More changes |\n"
	snapshot.Page.Entries[1].Parts = []protocol.ConversationPart{{Kind: "text", Data: strings.Repeat("Retained paragraph.\n\n", 80) + table + "\nEnd of report."}}
	r, cv, _, _ := watchCallbackTranscript(t, snapshot)
	r.initAttachments()
	defer r.closeAttachments()
	comp := r.App.Composer(cv.ID)
	comp.Model = "Model 00"
	ctx := &composer.Context{}
	for i := range 64 {
		name := fmt.Sprintf("Model %02d", i)
		ctx.Models = append(ctx.Models, composer.Model{ID: name, Name: name, Provider: "Provider", Reasoning: true, Efforts: []string{"low", "high"}})
	}
	view := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		actions := &conversationActions{r: r, c: c, cv: cv, comp: comp}
		r.App.BindSession(cv.ID, func() {
			r.beginConversationFrame()
			defer r.finishConversationFrame()
			r.conversationSeen[id] = true
			state, _ := r.conversationState(id)
			r.projectWatchedConversation(c, cv, id, state)
			r.projectControls(c, cv, comp)
			r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
			comp.Refresh()
		})
		conversation.Docked(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions, func() { composer.View(c, comp, ctx, actions) })
	}, 1120, 1024, 1, "en", ui.TesterOptions{Dark: true})
	defer view.Close()
	defer uitest.CheckSignals(t, view)
	view.SetFocused(true)
	view.MoveTo(ui.Point{X: -1, Y: -1})
	view.Frame()
	view.Advance(time.Second)
	view.Frame()
	if !view.HasText("End of report.") {
		t.Fatal("missing anchored reply")
	}
	image := view.Image()
	// The model popover occupies the lower right of this window.
	strip := image.Pix[:image.Stride*260]
	if bytes.Equal(strip, bytes.Repeat(strip[:4], len(strip)/4)) {
		t.Fatal("empty control region")
	}
	check := func(step string) {
		t.Helper()
		if pixels := view.Image().Pix[:len(strip)]; !bytes.Equal(strip, pixels) {
			changed := 0
			for i := range strip {
				if strip[i] != pixels[i] {
					changed++
				}
			}
			t.Fatalf("model %s changed %d bytes of the unrelated transcript", step, changed)
		}
	}
	button := func(role ui.AccessRole, name string) ui.Point {
		t.Helper()
		row, ok := view.AccessByRole(role, name)
		if !ok {
			t.Fatalf("missing %q", name)
		}
		return row.Bounds.Center()
	}
	anchor := button(ui.RoleButton, i18n.In("en", "composer_model_settings")+": Model 00")
	view.ClickAt(anchor)
	check("open")
	view.Advance(400 * time.Millisecond)
	view.ClickAt(button(ui.RoleButton, "Model 00"))
	check("list")
	view.Advance(400 * time.Millisecond)
	first := len(view.Remakes())
	for _, name := range []string{"Model 02", "Model 01", "Model 03", "Model 00"} {
		at := button(ui.RoleListItem, name)
		view.Press(at, 0)
		check("press")
		r.App.NotifySession(cv.ID)
		view.Frame()
		check("notify")
		view.Release(at)
		check("release")
		view.Frame()
		check("selected")
		if comp.Model != name {
			t.Fatalf("press interrupted: selected %q, want %q", comp.Model, name)
		}
	}
	for _, event := range view.Remakes()[first:] {
		if event.Remade() && (event.Made >= len(ctx.Models) || strings.Contains(event.At, "transcript_list.go:")) {
			t.Errorf("replaced %d nodes at %s", event.Made, event.At)
		}
	}
	view.Key(0, ui.KeyEscape)
	check("dismiss")
}
