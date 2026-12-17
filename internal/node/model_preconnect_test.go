package node

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestModelPreconnectBeforeSession(t *testing.T) {
	connected := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("model selection sent an HTTP request")
	}))
	server.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			select {
			case connected <- struct{}{}:
			default:
			}
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	node := nodeFixture(t)
	p := protocol.DefaultConversationProvider()
	p.ID, p.Name, p.Api, p.Enabled = protocol.NewProviderID(), "Fixture", protocol.ConversationModelApiChatCompletions, true
	p.Authentication, p.Endpoint, p.DefaultModel = protocol.AuthenticationApiKey, server.URL+"/v1", "fixture"
	m := protocol.DefaultConversationModel()
	m.ID, m.Context, m.Output = "fixture", 64000, 8192
	p.Models = []protocol.ConversationModel{m}
	key := protocol.NewSecret("fixture")
	commandFixture(t, node, protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{Provider: p, Secret: &key}})
	cmd := protocol.Command{Kind: "preconnect_model", Data: protocol.ModelPreconnect{Provider: p.ID, Model: m.ID}}
	if cmd.Durable() || commandFixture(t, node, cmd).Kind != "model_preconnect_ack" {
		t.Fatal("expected a transient preconnect hint")
	}
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("no connection before session creation")
	}
}
