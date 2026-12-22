package live

import "github.com/sailry/sailry-harness/internal/protocol"

// TranscriptImageSource only identifies static, revisioned attachments.
// Thumbnail arrival and layout changes have their own image subscriptions.
// On reconnect, the resolver must run again to restart failed transfers.
func (x *conversationActions) TranscriptImageSource(id string) any {
	r, session := x.r, x.cv.ID
	d, ok := r.attachmentDescriptor(session, id)
	if !ok || r.controller == nil || d.attachment == nil || d.attachment.Spec.Revision == "" || d.gifSource() ||
		d.path != "" || d.remoteURL != "" || d.artifact != nil || !r.attachmentConversationVisible(session) {
		return nil
	}
	source := struct {
		owner     *attachmentState
		image     protocol.ConversationImage
		connected bool
	}{owner: r.attachments, connected: r.controller.Connected()}
	source.image.Attachment = *d.attachment
	if d.image != nil {
		source.image = *d.image
	}
	return source
}
