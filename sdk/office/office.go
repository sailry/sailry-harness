// Package office exposes bounded positioned text extraction to native modules.
package office

import (
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const Limit = office.Limit

type Part = office.Part
type Page = protocol.KnowledgePositionPagePayload
type Section = protocol.KnowledgePositionSectionPayload
type Slide = protocol.KnowledgePositionSlidePayload
type Cells = protocol.KnowledgePositionCellsPayload

func Parts(name string, data []byte) ([]Part, error) { return office.Parts(name, data) }

func PDFPages(name string, data []byte, pages []uint32) ([]Part, uint32, error) {
	return office.PDFPages(name, data, pages)
}
