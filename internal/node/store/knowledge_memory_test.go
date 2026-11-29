package store

import (
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMemoryKnowledgeSourcesCannotExposePrivateBodyPages(t *testing.T) {
	id := protocol.NewRequestID().String()
	key, page := "memory/entry/"+id, "memory/body/8"
	body := []byte(fmt.Sprintf(`{"summary":{"id":%q},"body_page":"8"}`, id))
	private := []byte(fmt.Sprintf(`{"summary":{"id":%q,"bot":%q},"body_page":"8"}`, id, protocol.NewRoleID().String()))
	pointer := &protocol.PluginStorageSource{Key: page, Pointer: "/bodies/" + id + "/body"}
	for _, tc := range []struct {
		name, key string
		body      []byte
		source    *protocol.PluginStorageSource
		want      bool
	}{
		{"public entry", key, body, pointer, true},
		{"private entry", key, private, pointer, false},
		{"private metadata", key, private, nil, false},
		{"entire mixed page", page, body, nil, false},
		{"foreign pointer into mixed page", key, body, &protocol.PluginStorageSource{Key: page, Pointer: "/bodies/other/body"}, false},
		{"foreign pointer into private metadata", "memory/catalog", body, &protocol.PluginStorageSource{Key: key, Pointer: "/summary/title"}, false},
		{"arbitrary index pointing to a mixed page", "other", body, pointer, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := publicMemorySource(NativeMemoryReference(), tc.key, tc.body, tc.source); got != tc.want {
				t.Fatalf("public knowledge source = %v, want %v", got, tc.want)
			}
		})
	}
}
