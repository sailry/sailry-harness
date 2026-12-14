//go:build sailry_no_speech

package desktop

import "github.com/sailry/sailry-harness/internal/desktop/shell"

func appendSpeech(m []shell.Module) []shell.Module { return m }
