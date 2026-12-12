package live

import (
	"math/rand/v2"
	"slices"

	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

// starterLimit is how many starters an empty conversation shows when its
// mount offers more, pinned ones aside.
const starterLimit = 3

// pickStarters keeps prompts as they are up to starterLimit. Beyond it, every
// pinned prompt shows first, in order, and the unpinned ones that seed
// selects fill the rest, in their own order.
func pickStarters(prompts []view.ConversationPrompt, seed uint64) []view.ConversationPrompt {
	if len(prompts) <= starterLimit {
		return prompts
	}
	var pinned, others []view.ConversationPrompt
	for _, prompt := range prompts {
		if prompt.Pinned {
			pinned = append(pinned, prompt)
		} else {
			others = append(others, prompt)
		}
	}
	room := max(starterLimit-len(pinned), 0)
	if room >= len(others) {
		return append(pinned, others...)
	}
	chosen := rand.New(rand.NewPCG(seed, seed)).Perm(len(others))[:room]
	slices.Sort(chosen)
	for _, index := range chosen {
		pinned = append(pinned, others[index])
	}
	return pinned
}
