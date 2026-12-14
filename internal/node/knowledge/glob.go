package knowledge

import (
	"github.com/sailry/sailry-harness/internal/node/knowledge/contract"
	"regexp"
)

func Glob(pattern string) (*regexp.Regexp, error) { return contract.Glob(pattern) }
