//go:build sailry_no_ocr

package host

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

func appendOcr(modules []moduleapi.Module) []moduleapi.Module {
	return modules
}
