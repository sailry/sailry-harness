package live

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Each window starts with the same published Node snapshot. Host management is
// absent from this product, independently of whether its preference file works.
func TestStartupWithoutHostManagement(t *testing.T) {
	for _, tc := range []struct {
		name      string
		malformed bool
	}{{"valid", false}, {"malformed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			profile := t.TempDir()
			prefs := preferences.ForStartup(profile)
			prefs.Data.Appearance.Mode = "dark"
			if err := prefs.FinishStartup(); err != nil {
				t.Fatal(err)
			}
			if tc.malformed {
				if err := os.WriteFile(prefs.Path, []byte(`{"version":1}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			prefs = preferences.ForStartup(profile)
			snapshot := protocol.DefaultSnapshot()
			snapshot.Node = protocol.NodeID{1}
			snapshot.Projects = []protocol.Project{{ID: protocol.NewProjectID(), Name: "Studio project", Path: filepath.Join(profile, "project")}}
			provider := protocol.DefaultConversationProvider()
			provider.ID, provider.Enabled, provider.Name = protocol.NewProviderID(), true, "Studio provider"
			provider.Api, provider.Authentication = "responses", "api_key"
			provider.Models = []protocol.ConversationModel{{ID: "studio-model"}}
			snapshot.Providers = []protocol.ConversationProvider{provider}
			transport := &conversationTestTransport{snapshot: snapshot, handle: func(req protocol.Request) (link.Response, bool) {
				switch req.Command.Kind {
				case "inspect_host", "read_host_metrics", "read_hooks", "read_python_settings", "read_network_settings":
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotConfigured}}, true
				}
				return link.Response{}, false
			}}
			controller := client.New(transport)
			if err := controller.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer controller.Close()
			runtime, err := NewWithAssembly(t.Context(), controller, prefs, shell.Assembly{})
			if err != nil {
				t.Fatal(err)
			}
			defer runtime.Close()
			window := closeTestWindow(runtime)
			closeLiveTester(t, window)
			runtime.enqueue(func(c *ui.Context) { runtime.networkFrame(c) })
			window.Frame()
			runtime.workers.Wait()
			window.Frame()
			runtime.workers.Wait()
			if got := window.HasText(i18n.In("en", "preferences_read_failed")); got != tc.malformed {
				t.Errorf("preference read diagnostic=%t, want %t", got, tc.malformed)
			}
			if len(runtime.App.Data.Models) != 1 || runtime.App.Data.Models[0].Name != "studio-model" || len(runtime.App.Data.Projects) != 1 || runtime.App.Data.Projects[0].Name != "Studio project" {
				t.Errorf("startup lost models/projects: %v / %v", runtime.App.Data.Models, runtime.App.Data.Projects)
			}
			transport.mu.Lock()
			defer transport.mu.Unlock()
			for _, req := range transport.requests {
				switch req.Command.Kind {
				case "inspect_host", "read_host_metrics", "read_hooks", "read_python_settings", "read_network_settings":
					t.Errorf("startup issued unavailable administration command %s", req.Command.Kind)
				}
			}
		})
	}
}
