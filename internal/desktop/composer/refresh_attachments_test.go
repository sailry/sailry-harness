package composer_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type retryUploadActions struct {
	owner
	retried *composer.Attachment
}

func (a *retryUploadActions) Upload(file *composer.Attachment) {
	a.retried = file
	file.Status = composer.Preparing
}

func TestDraftAttachmentSurvivesFullDeliveryAndSiblingCompletion(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	failed := &composer.Attachment{Name: "first.md", Status: composer.Failed}
	other := &composer.Attachment{Name: "second.md", Status: composer.Preparing}
	state.Attachments = []*composer.Attachment{failed, other}
	actions := &retryUploadActions{}
	tt := trayOf(state, actions, "en", func() *composer.Context { return &composer.Context{} })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	button, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_retry"))
	if !ok {
		t.Fatal("missing retry")
	}
	p := button.Bounds.Center()
	tt.Press(p, 0)
	for range 6 {
		state.Refresh()
		tt.Frame()
	}
	other.Status, other.Progress = composer.Sending, .25
	state.Refresh(composer.AttachmentsPart)
	tt.Frame()
	if !tt.HasText("25%") {
		t.Fatal("sibling upload did not start")
	}
	other.Progress = .75
	state.Refresh(composer.AttachmentsPart)
	tt.Frame()
	if !tt.HasText("75%") {
		t.Fatal("status-preserving update left stale progress")
	}
	other.Status, other.Name = composer.Ready, "updated.md"
	state.Refresh(composer.AttachmentsPart)
	tt.Frame()
	tt.Release(p)
	settle(tt)
	if actions.retried != failed || !tt.HasText("updated.md") || tt.HasText("75%") {
		t.Fatalf("lost the pressed attachment or retained stale sibling state: retried=%v texts=%q", actions.retried, tt.Texts())
	}
}

func TestAttachmentProgressRetainsSiblingPress(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	file := &composer.Attachment{Name: "notes.md"}
	failed := &composer.Attachment{Name: "other.md", Status: composer.Failed}
	state.Attachments = []*composer.Attachment{file, failed}
	var transfers preview.Transfers
	start := time.Unix(0, 0)
	transfers.Start(file, start)
	actions := &retryUploadActions{}
	tt := trayOf(state, actions, "en", func() *composer.Context { return &composer.Context{} })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	transfers.Advance(state, start.Add(350*time.Millisecond))
	settle(tt)
	label := i18n.In("en", "chat_retry")
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok || !tt.HasText("10%") {
		t.Fatalf("missing initial upload or retry: %q", tt.Texts())
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	for _, ms := range []time.Duration{500, 650, 800, 950} {
		transfers.Advance(state, start.Add(ms*time.Millisecond))
		tt.Frame()
	}
	if !tt.HasText("50%") || tt.HasText("10%") {
		t.Fatalf("stale upload progress: %q", tt.Texts())
	}
	tt.Release(point)
	settle(tt)
	if actions.retried != failed || !tt.HasText(i18n.In("en", "files_upload_preparing")) {
		t.Fatalf("retry lost the press or did not update: %q", tt.Texts())
	}
	if transfers.Advance(state, start.Add(2*time.Second)) || file.Status != composer.Ready {
		t.Fatal("upload did not finish")
	}
	settle(tt)
	if tt.HasText("50%") {
		t.Fatal("finished upload retained progress")
	}
}
