package composer_test

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestUnchangedQueueRefreshDoesNotReplayFade(t *testing.T) {
	uitest.Parallel(t)
	const message = "Keep the queued message visible"
	tt, refresh := motionTray(false, 1, func() *composer.Context {
		return &composer.Context{Queue: []composer.Queued{{ID: "a", Text: message}}}
	})
	defer tt.Close()
	settle(tt)
	row, ok := tt.Find(message)
	if !ok || row.W <= 0 || row.H <= 0 {
		t.Fatalf("missing row: %+v", row)
	}
	// Motion is enabled. Sample the first frames rather than the eventual
	// resting image, which would also match after a replayed fade.
	pixels := func() []byte {
		img := tt.Image()
		var data []byte
		for y := int(row.Y); y < int(row.Y+row.H); y++ {
			left, right := img.PixOffset(int(row.X), y), img.PixOffset(int(row.X+row.W), y)
			data = append(data, img.Pix[left:right]...)
		}
		return data
	}
	before := pixels()
	for i := range 3 {
		refresh()
		tt.Frame()
		if !bytes.Equal(pixels(), before) {
			t.Fatalf("unchanged row changed appearance on refresh %d", i+1)
		}
	}
}

func TestQueueRefreshKeepsPressSelectionAndCurrentCallbacks(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	var loaded, saved int
	var text string
	item := func(version int) composer.Queued {
		return composer.Queued{ID: "a", Text: "Queued", Revision: 1,
			Load: func(done func(string, bool)) { loaded = version; done("Full message", true) },
			Save: func(value string, done func(bool)) { saved, text = version, value; done(true) },
		}
	}
	ctx := &composer.Context{Queue: []composer.Queued{item(1)}}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	settle(tt)
	label := i18n.In("en", "queue_edit")
	edit, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatal("missing queue edit button")
	}
	point := edit.Bounds.Center()
	tt.Press(point, 0)
	ctx.Queue = []composer.Queued{item(2)}
	state.Refresh(composer.QueuePart)
	tt.Frame()
	tt.Release(point)
	settle(tt)
	if loaded != 2 || !tt.Focused(label) {
		t.Fatalf("refresh dropped the press or used a stale loader: load=%d, focus=%v", loaded, tt.Focused(label))
	}
	tt.Type("z")
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	ctx.Queue = []composer.Queued{item(3)}
	state.Refresh()
	tt.Frame()
	tt.Type("X")
	tt.Frame()
	area, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || strings.Contains(area.Value, "z") || !strings.Contains(area.Value, "X") || !strings.Contains(area.Value, "Full message") {
		t.Fatalf("unchanged refresh disturbed the editor selection: %+v", area)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if saved != 3 || text != area.Value {
		t.Fatalf("saved %q with callback %d, want %q with callback 3", text, saved, area.Value)
	}
	ctx.Queue[0].Text = "Updated in place"
	state.Refresh(composer.QueuePart)
	settle(tt)
	if !tt.HasText(ctx.Queue[0].Text) || tt.HasText("Queued") {
		t.Fatalf("an actual queue update was suppressed: %q", tt.Texts())
	}
}

func TestQueueEditorRetainsAttachmentPressAcrossDeliveries(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	var opened *composer.Attachment
	state.SetAttachmentCallbacks(&composer.AttachmentCallbacks{ViewerImage: func(a *composer.Attachment) ui.ImageSource {
		opened = a
		return a.Image
	}})
	picture := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 32)))
	queue := func() []composer.Queued {
		return []composer.Queued{{ID: "q", Text: "Queued", Attachments: []*composer.Attachment{
			{ID: "pic", Name: "diagram.png", Image: picture, Status: composer.Ready},
			{ID: "file", Name: "notes.md", Status: composer.Ready},
		}}}
	}
	ctx := &composer.Context{Queue: queue()}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	if err := tt.Click(i18n.In("en", "queue_edit")); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	card, ok := tt.AccessNamed("diagram.png")
	if !ok || !tt.HasText("notes.md") {
		t.Fatalf("missing queue attachments: %q", tt.Texts())
	}
	point := card.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	before := len(tt.Remakes())
	for range 4 {
		ctx.Queue = queue() // The live projection creates fresh descriptors.
		state.Refresh(composer.QueuePart)
		tt.Frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "/composer/queue.go:") {
			t.Errorf("unchanged queue remade %d nodes at %s", r.Made, r.At)
			break
		}
	}
	ctx.Queue[0].Attachments[1].Name = "latest.md"
	state.Refresh(composer.QueuePart)
	tt.Frame()
	tt.Release(point)
	settle(tt)
	if !tt.HasText("latest.md") || opened != ctx.Queue[0].Attachments[0] {
		t.Fatalf("lost the press or showed stale attachments: opened=%p, want=%p, texts=%q", opened, ctx.Queue[0].Attachments[0], tt.Texts())
	}
}
