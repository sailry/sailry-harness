// Package decision runs CPU-only local decisions through the packaged, pinned
// llama.cpp C API. There is no fallback runtime, model or GPU path.
package decision

import (
	"errors"
	"io/fs"

	"github.com/sailry/sailry-harness/internal/localmodels/questions"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Keep the public bounds shared with providers in builds without llama.cpp.
const (
	MaxQuestions         = questions.MaxQuestions
	MaxOptions           = questions.MaxOptions
	MaxStateBytes        = questions.MaxStateBytes
	MaxInstructionsBytes = questions.MaxInstructionsBytes
	MaxOptionBytes       = questions.MaxOptionBytes
)

// Kind classifies an Error.
type Kind uint8

const (
	// Invalid reports a rejected model file or request.
	Invalid Kind = iota
	// Unavailable reports that the pinned runtime cannot run on this machine.
	Unavailable
	// Native reports a failure inside the native runtime.
	Native
	// Cancelled reports that the caller stopped the request.
	Cancelled
	// IO reports a file that could not be read.
	IO
	// Library reports a native image that could not be loaded.
	Library
)

// Error is every failure this package returns.
type Error struct {
	Kind Kind
	// Message is the reason without the kind's prefix.
	Message string
}

func (e *Error) Error() string {
	switch e.Kind {
	case Invalid:
		return "decision input is invalid: " + e.Message
	case Unavailable:
		return "decision runtime is unavailable: " + e.Message
	case Native:
		return "decision inference failed: " + e.Message
	case Cancelled:
		return "decision inference was cancelled"
	case IO:
		return "decision file could not be read: " + e.Message
	}
	return "decision runtime could not load: " + e.Message
}

func invalid(message string) error     { return &Error{Kind: Invalid, Message: message} }
func unavailable(message string) error { return &Error{Kind: Unavailable, Message: message} }
func native(message string) error      { return &Error{Kind: Native, Message: message} }
func cancelled() error                 { return &Error{Kind: Cancelled} }

// failed reports a file system failure by its cause, without the path.
func failed(err error) error {
	var path *fs.PathError
	if errors.As(err, &path) {
		err = path.Err
	}
	return &Error{Kind: IO, Message: err.Error()}
}

// Available checks the platform and the exact packaged runtime without
// loading a model.
func Available() error {
	_, err := prepared()
	return err
}

// ValidateRequest checks request bounds before loading the local engine.
func ValidateRequest(request *protocol.DecisionRequest) error {
	return questions.ValidateRequest(request)
}
