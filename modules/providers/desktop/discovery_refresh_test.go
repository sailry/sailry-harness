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

func TestDiscoveryRetainsExpandedModel(t *testing.T) {
	m := testController()
	m.Live, m.Catalog.Updated = true, true
	var finish func([]preview.ChannelModel)
	m.ProviderActions.Discover = func(_ settings.ProviderDraft, done func([]preview.ChannelModel)) {
		finish = done
	}
	e := &m.provider
	model := preview.ChannelModel{ID: "stable", Context: 128000}
	e.edit(m, &preview.Channel{ID: "fixture", Name: "Example", Models: []preview.ChannelModel{model}})
	e.models[0].open = true
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		providerEditorDialog(c, m)
	}, 1100, 1000, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer checkProviderSignals(t, tt)
	tt.Frame()
	tt.Advance(time.Second)
	field := testCatalog.In("en", "provider_context")
	if _, ok := tt.AccessByRole(ui.RoleTextField, field); !ok {
		t.Fatal("missing expanded form")
	}
	for _, models := range [][]preview.ChannelModel{{model}, {{ID: "other"}}} {
		before := len(tt.Remakes())
		if err := tt.Click(testCatalog.In("en", "provider_discover")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if finish == nil {
			t.Fatal("missing discovery")
		}
		finish(models)
		finish = nil
		tt.Frame()
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && r.Retired > 4 {
				t.Errorf("discovery replaced unchanged details: %+v", r)
			}
		}
	}
	if err := tt.Click(testCatalog.In("en", "provider_discover")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if finish == nil {
		t.Fatal("missing updated discovery")
	}
	model.Context = 256000
	finish([]preview.ChannelModel{model})
	tt.Frame()
	f, ok := tt.AccessByRole(ui.RoleTextField, field)
	if !ok || f.Value != "256000" {
		t.Fatalf("changed context was not applied: %q", f.Value)
	}
	tt.ClickAt(f.Bounds.Center())
	tt.Type("7")
	tt.Frame()
	if e.models[0].context == "256000" {
		t.Fatal("context input points at an old draft")
	}
}

func TestProviderDiscoveryDuringCatalogUpdatesAndModelEdits(t *testing.T) {
	s := settings.NewLive()
	s.SetNativePages([]settings.NativePage{Page()})
	s.Open(settings.Providers)
	m := For(s)
	m.Catalog.Updated = true
	channel := preview.Channel{ID: "example", Name: "Gateway"}
	for i := range 32 {
		channel.Models = append(channel.Models, preview.ChannelModel{ID: fmt.Sprintf("standard-%02d", i)})
	}
	m.Channels = []preview.Channel{channel}
	e := &m.provider
	e.edit(m, &channel)
	var finish func([]preview.ChannelModel)
	m.ProviderActions.Discover = func(_ settings.ProviderDraft, done func([]preview.ChannelModel)) { finish = done }
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 1250, 945, 1, "en", ui.TesterOptions{})
	defer tt.Close()
	defer checkProviderSignals(t, tt)
	tt.Frame()
	tt.Advance(time.Second)
	button := func(key string) ui.Point {
		t.Helper()
		for _, b := range tt.AccessAll() {
			if b.Role == ui.RoleButton && b.Name == testCatalog.In("en", key) && !b.Offscreen && !b.Disabled {
				return b.Bounds.Center()
			}
		}
		t.Fatalf("missing button %q", key)
		return ui.Point{}
	}
	step := func(name string, run func()) {
		t.Helper()
		start := len(tt.Remakes())
		run()
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		for _, r := range tt.Remakes()[start:] {
			if r.Remade() && r.Retired >= len(channel.Models) {
				t.Errorf("%s remounted the form or catalog: %+v", name, r)
			}
		}
	}
	for i := range 4 {
		step("press discovery", func() {
			pt := button("provider_discover")
			tt.Press(pt, 0)
			m.Channels[0].Revision++
			m.Refresh()
			tt.Frame()
			tt.Release(pt)
		})
		if finish == nil || !e.probing {
			t.Fatal("catalog refresh lost discovery press")
		}
		step("finish discovery", func() {
			m.SetBusy(settings.BusyCatalog, i%2 == 0)
			finish([]preview.ChannelModel{{ID: fmt.Sprintf("auto-%d", i)}})
			finish = nil
		})
		if e.probing || len(e.models) != 33+i {
			t.Fatal("lost discovered models")
		}
	}
	first, second := e.models[0], e.models[1]
	step("remove model", func() {
		row, ok := tt.AccessByRole(ui.RoleButton, first.id)
		if !ok {
			t.Fatal("missing first model")
		}
		// The nested remove action is at the trailing edge of the model row.
		tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W - 30, Y: row.Bounds.Center().Y})
	})
	if len(e.models) != 35 || e.models[0] != second || e.models[0] == first {
		t.Fatal("wrong model removed")
	}
	step("change default", func() {
		row, ok := tt.AccessByRole(ui.RoleButton, "standard-02")
		if !ok {
			t.Fatal("missing moved model")
		}
		tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W - 70, Y: row.Bounds.Center().Y})
	})
	if e.def != 1 || e.models[e.def].id != "standard-02" {
		t.Fatal("stale model index after deletion")
	}
	step("add model", func() { tt.ClickAt(button("provider_add_model")) })
	if len(e.models) != 36 || !e.models[35].open {
		t.Fatal("missing draft")
	}

}
