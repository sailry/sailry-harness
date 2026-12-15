package node

import (
	"net/http"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProviderClientBoundToCapture(t *testing.T) {
	node := &Node{}
	ref := protocol.PluginReference{Name: "example", Digest: "pinned"}
	turn := protocol.TurnID{1}
	base := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if node.providerClient(base, ref, turn) != base {
		t.Fatal("changed the default client")
	}
	wrapper := &http.Transport{}
	var seen []string
	node.modules.ProviderTransport = func(name, digest, id string, transport http.RoundTripper) http.RoundTripper {
		if name != ref.Name || digest != ref.Digest {
			return nil
		}
		if transport != http.DefaultTransport {
			t.Fatal("lost default transport")
		}
		seen = append(seen, id)
		return wrapper
	}
	for _, r := range []protocol.PluginReference{{}, {Name: ref.Name, Digest: "updated"}, {Name: "other", Digest: ref.Digest}} {
		if node.providerClient(base, r, turn) != base {
			t.Fatal("unrelated request used package transport")
		}
	}
	for _, id := range []protocol.TurnID{{}, turn} {
		c := node.providerClient(base, ref, id)
		if c.Transport != wrapper || base.Transport != nil || c.Timeout != base.Timeout || c.CheckRedirect == nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
			t.Fatal("wrapper changed shared client or request policy")
		}
	}
	if len(seen) != 2 || seen[0] != "" || seen[1] != turn.String() {
		t.Fatal("incorrect turn attribution")
	}
}
