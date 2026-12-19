//go:build !mygo1

package live

import "context"

// The immediate renderer re-resolves each visible placement on every frame.
type attachmentVisibility struct{}

func (r *Runtime) observePendingAttachment()                                {}
func (r *Runtime) observeAttachmentTile(*attachmentImageState, string) bool { return false }
func (r *Runtime) observeAttachmentImage(*attachmentVisibility) bool        { return false }
func (v *attachmentVisibility) mounted() bool                               { return false }
func (v *attachmentVisibility) changed()                                    {}
func (r *Runtime) attachmentTileChanged(*attachmentImageState, string)      {}
func (r *Runtime) pruneAttachmentMounts(*attachmentImageState)              {}

func attachmentSessionContext(parent, previous context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(parent)
}
