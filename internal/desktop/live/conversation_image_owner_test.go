package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProvisionalConversationImageSource(t *testing.T) {
	r, _, _ := readRecoveryFixture(t)
	id := protocol.SessionID{2}
	r.conversationSeen = map[protocol.SessionID]bool{id: true}
	x := &conversationActions{r: r, cv: &viewmodel.Conversation{ID: id.String()}}
	file := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{Name: "plot.png", MediaType: "image/png", Revision: "first"}}
	source := func() any { return x.TranscriptImageSource(file.ID.String()) }
	if source() != nil {
		t.Fatal("unregistered source retained")
	}
	r.registerConversationAttachment(x.cv.ID, file)
	before := source()
	if before == nil || before != source() || len(r.attachments.imageSessions) != 0 {
		t.Fatal("unstable source or projection started image loading")
	}
	file.Spec.Revision = "second"
	r.registerConversationAttachment(x.cv.ID, file)
	if after := source(); after == nil || after == before {
		t.Fatal("ignored changed attachment revision")
	}
	file.Spec.Revision = ""
	r.registerConversationAttachment(x.cv.ID, file)
	if source() != nil {
		t.Fatal("unversioned source retained")
	}
	file.Spec.Revision, file.Spec.MediaType = "third", "image/gif"
	r.registerConversationAttachment(x.cv.ID, file)
	if source() != nil {
		t.Fatal("animated source retained")
	}
}
