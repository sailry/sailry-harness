package viewapi

import "github.com/sailry/sailry-harness/internal/protocol"

type AttachmentPickMode uint8

const (
	PickSingleFile AttachmentPickMode = iota
	PickMultipleFiles
	PickDirectory
)

// AttachmentSelection describes one admitted selection. Directories counts
// selected folder references. Files and Bytes count only explicit uploads.
type AttachmentSelection struct {
	Directories, Files int
	Bytes              uint64
}

// ComposerAttachment names a published Node attachment. A zero Worktree
// identifies a private draft belonging to the authenticated controller.
type ComposerAttachment struct {
	Node                         protocol.NodeID
	Worktree                     protocol.WorktreeID
	ID                           protocol.AttachmentID
	Name, RelativeName, Revision string
	Size                         uint64
}

// ProductAttachment is an in-memory file the user explicitly selected through
// a native product's scoped UI. Key is a nonempty identity unique in the batch;
// Name is a filename, not a path. MediaType does not include parameters; an
// empty value uses application/octet-stream. The composer copies Data.
type ProductAttachment struct {
	Key, Name, MediaType string
	Data                 []byte
}
