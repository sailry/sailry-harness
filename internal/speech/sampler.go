package speech

import "github.com/sailry/sailry-harness/internal/audiowire"

// Sampler converts a stream at another rate to SampleRate.
type Sampler = audiowire.Sampler

// NewSampler converts from rate, in Hz.
func NewSampler(rate uint32) *Sampler { return audiowire.NewSampler(rate) }
