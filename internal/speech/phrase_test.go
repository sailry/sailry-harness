package speech_test

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/speech"
)

func TestPhraseEnd(t *testing.T) {
	const second = speech.SampleRate
	audio := make([]float32, 16*second)
	for _, gain := range []float32{0.1, 0.0001} {
		for i := range audio {
			audio[i] = gain
		}
		clear(audio[second : second+second/4])
		if end := speech.PhraseEnd(audio[:2*second]); end != 0 {
			t.Fatalf("short hesitation split at %d", end)
		}
		if end := speech.PhraseEnd(audio); end != 15*second {
			t.Fatalf("continuous speech split at %d", end)
		}
		clear(audio[13*second : 13*second+second/5])
		if end := speech.PhraseEnd(audio); end <= 13*second || end >= 13*second+second/5 {
			t.Fatalf("missed the gap before the limit at %d", end)
		}
		clear(audio[2*second : 3*second])
		if end := speech.PhraseEnd(audio); end <= 2*second || end >= 3*second {
			t.Fatalf("missed a pause at %d", end)
		}
	}
}
