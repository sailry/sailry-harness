package knowledge

import (
	"github.com/sailry/sailry-harness/internal/node/searchtext"
)

func Field(text string) string  { return searchtext.Field(text) }
func Index(text string) string  { return searchtext.Index(text) }
func Phrase(text string) string { return searchtext.Phrase(text) }
func Query(text string) string  { return searchtext.Query(text) }
