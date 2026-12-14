package contract

import (
	"context"
	"github.com/sailry/sailry-harness/internal/office"
)

type OCR struct {
	Signature func(context.Context) ([32]byte, error)
	Parts     func(ctx context.Context, name string, data []byte) ([]office.Part, error)
}
