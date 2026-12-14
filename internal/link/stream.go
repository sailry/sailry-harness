package link

import "github.com/sailry/sailry-harness/internal/link/contract"

type Stream = contract.Stream

func StreamPair() (Stream, Stream) { return contract.StreamPair() }
