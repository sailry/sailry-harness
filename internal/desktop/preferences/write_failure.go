package preferences

import (
	"errors"
	"os"
)

type writeFailure struct {
	stage string
	err   error
}

func (e *writeFailure) Error() string {
	_, reason := WriteFailure(e)
	return "write desktop preferences: " + e.stage + "/" + reason
}

func (e *writeFailure) Unwrap() error { return e.err }

// WriteFailure exposes only the fixed write step and system error category.
// The underlying error remains available through errors.Is and errors.As.
func WriteFailure(err error) (stage, reason string) {
	var failure *writeFailure
	if !errors.As(err, &failure) || failure == nil {
		return "", ""
	}
	return failure.stage, FileFailureReason(failure.err)
}

// FileFailureReason classifies file operations without exposing a path.
func FileFailureReason(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case errors.Is(err, os.ErrNotExist):
		return "not_found"
	case errors.Is(err, os.ErrExist):
		return "already_exists"
	default:
		return writeFailureReason(err)
	}
}
