// Package api defines the text encoder used by knowledge retrieval.
package api

// Input selects the prefix a definition prescribes for a text.
type Input uint8

const (
	Query Input = iota
	Document
)

type Encoder interface {
	Encode(Input, []string) ([][]float32, error)
	Offsets(string) ([][2]int, error)
}
