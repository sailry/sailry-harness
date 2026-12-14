package node

import "github.com/sailry/sailry-harness/internal/protocol"

// activeInferenceProvider selects a native implementation within this Node.
// Recheck active workspace bindings on selection. Never let module order or
// a failed request implicitly decide where to send private data.
func activeInferenceProvider[T any](node *Node, name string) (T, string, error) {
	var provider T
	var owner string
	found := false
	for _, m := range node.modules.Modules {
		p, ok := m.(T)
		if !ok || !node.moduleActive(m) {
			continue
		}
		if found {
			var zero T
			return zero, "", mediaFault(protocol.ErrorCodeConflict, "multiple active "+name+" providers")
		}
		provider, owner, found = p, m.ID(), true
	}
	return provider, owner, nil
}
