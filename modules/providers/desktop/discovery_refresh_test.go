package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDiscoveryKeepsProviderDialogMounted(t *testing.T) {
	for _, width := range []int{680, 1100} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := testController()
			m.Live, m.Catalog.Updated = true, true
			var finish func([]preview.ChannelModel)
			m.ProviderActions.Discover = func(d settings.ProviderDraft, done func([]preview.ChannelModel)) {
				finish = done
			}
			e := &m.provider
			ch := preview.Channel{ID: "gateway", Name: "Original"}
			for i := range 40 {
				ch.Models = append(ch.Models, preview.ChannelModel{ID: fmt.Sprintf("service-%02d", i)})
			}
			e.edit(m, &ch)
			tt := uitest.New(func(c *ui.Context) {
				i18n.Bind(c, testCatalog)
				providerEditorDialog(c, m)
			}, width, 1000, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			defer tt.Close()
			defer checkProviderSignals(t, tt)
			tt.Frame()
			tt.Advance(time.Second)
			field := func(key string) ui.AccessInfo {
				t.Helper()
				f, ok := tt.AccessByRole(ui.RoleTextField, testCatalog.In("en", key))
				if !ok {
					t.Fatalf("missing %s: %q", key, tt.Texts())
				}
				return f
			}
			f := field("model_library_query")
			tt.ClickAt(f.Bounds.Center())
			tt.Type("service-")
			tt.Frame()
			for _, result := range [][]preview.ChannelModel{nil, {{ID: "service-new"}}} {
				before := len(tt.Remakes())
				btn, ok := tt.AccessByRole(ui.RoleButton, testCatalog.In("en", "provider_discover"))
				if !ok {
					t.Fatal("missing discovery button")
				}
				tt.ClickAt(btn.Bounds.Center())
				tt.Frame()
				if finish == nil || !e.probing || !field("settings_name").Disabled {
					t.Fatalf("missing discovery state: %q", tt.Texts())
				}
				tt.ClickAt(field("model_library_query").Bounds.Center())
				finish(result)
				finish = nil
				tt.Frame()
				for _, r := range tt.Remakes()[before:] {
					if r.Made >= len(ch.Models) || r.Retired >= len(ch.Models) {
						t.Fatalf("discovery replaced the editor or list: %+v", r)
					}
				}
				if e.probing || field("settings_name").Disabled || field("model_library_query").Value != "service-" {
					t.Fatal("discovery lost draft or left controls locked")
				}
				tt.Type("0")
				tt.Frame()
				if field("model_library_query").Value != "service-0" {
					t.Fatalf("discovery interrupted search focus: %q", field("model_library_query").Value)
				}
				tt.Key(0, ui.KeyBackspace)
				tt.Frame()
				tt.Advance(time.Second)
			}
			if !tt.HasText("service-new") {
				t.Fatalf("missing discovered model: %q", tt.Texts())
			}
		})
	}
}
