package application

import (
	"path/filepath"
	"testing"

	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/identity"
)

func TestRemoteHostsDisabledKeepsLocalClient(t *testing.T) {
	backend, err := openBackend(t.Context(), startupOptions{DataDir: filepath.Join(t.TempDir(), "profile"), disableRemoteHosts: true}, identity.DefaultDesktop(), hostassembly.Harness())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := backend.Close(); err != nil {
			t.Error(err)
		}
	}()
	if backend.Network != nil || backend.Node.Link() != nil {
		t.Fatal("unexpected remote network")
	}
	if !backend.Client.Connected() {
		t.Fatal("local client is disconnected")
	}
}
