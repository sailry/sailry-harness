package speech

import "math"

// PhraseEnd finds a pause in mono PCM at SampleRate. Keep short hesitations
// inside the phrase. Bound continuous speech so an offline decoder never has
// to reprocess an entire recording for each preview.
func PhraseEnd(samples []float32) int {
	const (
		frame = SampleRate / 50
		pause = 32 * frame
		limit = 15 * SampleRate
	)
	var peak float64
	var quiet, gap, split int
	for end := frame; end <= min(len(samples), limit); end += frame {
		var power float64
		for _, v := range samples[end-frame : end] {
			power += float64(v) * float64(v)
		}
		level := math.Sqrt(power / frame)
		peak = max(peak, level)
		// A relative floor also works for quiet microphones.
		if level > max(epsilon, peak*0.05) {
			quiet = 0
			continue
		}
		quiet += frame
		if quiet >= pause && peak > epsilon {
			return end
		}
		// Prefer a short gap over cutting through a word at the limit.
		if end >= limit-3*SampleRate && quiet >= 5*frame && quiet > gap {
			gap, split = quiet, end-quiet/2
		}
	}
	if len(samples) < limit {
		return 0
	}
	if split != 0 {
		return split
	}
	return limit
}
