package node

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOptionalCommands(t *testing.T) {
	n := new(Node)
	for _, test := range []struct {
		enabled  bool
		commands []string
	}{
		{hooksAvailable, []string{"read_hooks", "save_hooks"}},
		{knowledgeAvailable, []string{"list_knowledge_collections"}},
		{link.RemoteAvailable, []string{"read_network_settings", "probe_network", "install_host", "install_wsl_host"}},
	} {
		if test.enabled {
			continue
		}
		for _, kind := range test.commands {
			err := n.checkCommandModule(protocol.Command{Kind: kind})
			var fault *protocol.Fault
			if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotConfigured {
				t.Errorf("%s: %v", kind, err)
			}
		}
	}
	if !link.RemoteAvailable {
		path := filepath.Join(t.TempDir(), "unused")
		if n, err := StartWithOptions(t.Context(), path, Options{Network: &link.NetworkScope{}}); n != nil || err == nil {
			t.Fatal("network was accepted")
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("created profile for unsupported configuration: %v", err)
		}
	}
}
