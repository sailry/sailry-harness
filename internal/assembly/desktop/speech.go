//go:build !sailry_no_speech

package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	speech "github.com/sailry/sailry-harness/modules/speech/desktop"
)

func appendSpeech(m []shell.Module) []shell.Module { return append(m, speech.Register) }
