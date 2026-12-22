package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
)

func TestAttachmentProgressRejectsLateUpdates(t *testing.T) {
	r := &Runtime{ctx: t.Context()}
	r.initAttachments()
	defer r.closeAttachments()
	a := &composer.Attachment{Status: composer.Preparing}
	record := &attachmentRecord{composer: composer.New(""), running: true}
	r.attachments.items[a] = record
	r.updateAttachmentProgress(a, record, 10, 100)
	r.updateAttachmentProgress(a, record, 50, 100)
	r.updateAttachmentProgress(a, record, 20, 100)
	if a.Status != composer.Sending || a.Size != 100 || a.Progress != 0.5 {
		t.Fatalf("upload regressed: %+v", a)
	}
	for _, status := range []composer.AttachmentStatus{composer.Publishing, composer.Ready, composer.Removing, composer.Failed, composer.Uncertain} {
		a.Status = status
		r.updateAttachmentProgress(a, record, 90, 100)
		if a.Status != status || a.Progress != 0.5 {
			t.Fatalf("progress overrode status %d: %+v", status, a)
		}
	}
	a.Status = composer.Preparing
	r.attachments.items[a] = &attachmentRecord{composer: record.composer, running: true}
	r.updateAttachmentProgress(a, record, 100, 100)
	if a.Status != composer.Preparing {
		t.Fatal("previous upload advanced a retry")
	}
}
