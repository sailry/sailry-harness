package theme

import (
	"errors"
	"runtime"
	"slices"
)

// installFailure retains the original operation across the worker/UI boundary.
// Neither file names nor remote error text are used to classify a failure.
type installFailure struct {
	stage string
	err   error
	pcs   []uintptr
}

func (e *installFailure) Error() string       { return e.err.Error() }
func (e *installFailure) Unwrap() error       { return e.err }
func (e *installFailure) StackPCs() []uintptr { return slices.Clone(e.pcs) }

func failedInstall(stage string, err error) error {
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	return &installFailure{stage: stage, err: err, pcs: slices.Clone(pcs[:n])}
}

// InstallStage returns a fixed step, never text from the underlying error.
func InstallStage(err error) string {
	var failure *installFailure
	if errors.As(err, &failure) {
		return failure.stage
	}
	return ""
}
