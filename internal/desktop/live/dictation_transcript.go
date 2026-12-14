//go:build sailry_with_onnx && !sailry_no_speech && !sailry_no_onnx

package live

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/speech"
)

// A preview belongs only to the current phrase. A pause seals it and
// advances the audio offset, so later recognition cannot rewrite it.
type dictationTranscript struct {
	confirmed string
	preview   string
	offset    int
	decoded   int
}

func joinSpeech(prefix, phrase string) string {
	if prefix == "" || phrase == "" {
		return prefix + phrase
	}
	left, _ := utf8.DecodeLastRuneInString(prefix)
	right, _ := utf8.DecodeRuneInString(phrase)
	if (unicode.Is(unicode.Latin, left) || unicode.IsDigit(left) || strings.ContainsRune(".!?,;:", left)) &&
		(unicode.Is(unicode.Latin, right) || unicode.IsDigit(right)) {
		return prefix + " " + phrase
	}
	return prefix + phrase
}

func (t *dictationTranscript) update(ctx context.Context, recognizer dictationRecognizer, audio []float32, finish bool) (string, error) {
	for t.offset < len(audio) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// A long digital pause after a sealed phrase carries no context.
		// Do not let it consume the next phrase's recognition window.
		if t.offset > 0 && t.decoded == 0 {
			for t.offset < len(audio) && audio[t.offset] == 0 {
				t.offset++
			}
			if t.offset == len(audio) {
				break
			}
		}
		remaining := audio[t.offset:]
		end := speech.PhraseEnd(remaining)
		seal := end != 0 || finish
		if !seal && len(remaining) < t.decoded+speech.SampleRate {
			break
		}
		if end == 0 {
			end = len(remaining)
		}
		if end != t.decoded {
			text, err := recognizer.recognize(remaining[:end])
			if err != nil {
				return "", err
			}
			if text = strings.TrimSpace(text); text != "" {
				t.preview = text
			}
			t.decoded = end
		}
		if !seal {
			break
		}
		t.confirmed = joinSpeech(t.confirmed, t.preview)
		t.preview, t.decoded = "", 0
		t.offset += end
	}
	return joinSpeech(t.confirmed, t.preview), nil
}

type dictationSnapshot struct {
	audio []float32
	final bool
}

type dictationResult struct {
	text string
	err  error
}

// The device has a two-second ring buffer. Decode on a single separate
// worker so even a slow preview cannot stall microphone reads. Each snapshot
// is an immutable prefix of the append-only recording.
func (s *dictationSession) transcribe(recognizer dictationRecognizer, snapshots <-chan dictationSnapshot, done chan<- dictationResult) {
	defer close(done)
	var t dictationTranscript
	var previous string
	for snapshot := range snapshots {
		text, err := t.update(s.ctx, recognizer, snapshot.audio, snapshot.final)
		if err != nil || snapshot.final {
			done <- dictationResult{text: text, err: err}
			return
		}
		if text != "" && text != previous {
			s.post(func(c *ui.Context) { s.insert(c, text) })
			previous = text
		}
	}
}
