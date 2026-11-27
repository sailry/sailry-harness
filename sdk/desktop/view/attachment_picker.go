package view

import "github.com/sailry/sailry-harness/internal/desktop/viewapi"

type AttachmentPickMode = viewapi.AttachmentPickMode
type AttachmentSelection = viewapi.AttachmentSelection
type ComposerAttachment = viewapi.ComposerAttachment
type ProductAttachment = viewapi.ProductAttachment

const (
	PickSingleFile    = viewapi.PickSingleFile
	PickMultipleFiles = viewapi.PickMultipleFiles
	PickDirectory     = viewapi.PickDirectory
)
