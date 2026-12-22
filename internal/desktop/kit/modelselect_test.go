package kit

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// modelSelectFixture is three providers' models: OpenAI's take efforts and
// have scores, Anthropic's take efforts, the gateway's take none and its
// provider has no brand mark.
func modelSelectFixture() []ModelOption {
	levels := []string{"low", "medium", "high", "xhigh"}
	openai, anthropic := icons.Brand("openai"), icons.Brand("anthropic")
	return []ModelOption{
		{ID: "e5d94674-2f9e-4b43-a92b-8674da01268c/gpt-5.5", Name: "GPT-5.5", Provider: "OpenAI", Mark: openai, Efforts: levels, DefaultEffort: "medium"},
		{ID: "e5d94674-2f9e-4b43-a92b-8674da01268c/gpt-6-luna", Name: "GPT-6 Luna", Provider: "OpenAI", Mark: openai, Efforts: levels, DefaultEffort: "medium"},
		{ID: "e5d94674-2f9e-4b43-a92b-8674da01268c/gpt-6-sol", Name: "GPT-6 Sol", Provider: "OpenAI", Mark: openai, Efforts: levels, DefaultEffort: "medium"},
		{ID: "0b1c/claude-opus-5-5", Name: "Claude Opus 5.5", Provider: "Anthropic", Mark: anthropic, Efforts: []string{"low", "high"}, DefaultEffort: "high"},
		{ID: "0b1c/claude-haiku-5-5", Name: "Claude Haiku 5.5", Provider: "Anthropic", Mark: anthropic},
		{ID: "77aa/qwen-max", Name: "Qwen Max", Provider: "Team gateway"},
		{ID: "77aa/glm-5", Name: "GLM-5", Provider: "Team gateway"},
	}
}

// modelSelectTester draws a ModelSelect 360 wide over props, which a choice
// updates as a call site does.
func modelSelectTester(t *testing.T, props *ModelSelectProps, mode theme.Mode, scale float32, changes *[]string) (*ui.Tester, func()) {
	t.Helper()
	state := ui.NewSignalFunc(props, nil)
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", mode)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Background(func() s.Color { return theme.Of(c).Background })).Children(func() {
			ModelSelectBound(c, func() ModelSelectProps {
				o := *state.Get()
				o.OnChange = func(model, effort string) {
					props.Model, props.Effort = model, effort
					if changes != nil {
						*changes = append(*changes, model+"@"+effort)
					}
					state.Notify()
				}
				if speed := o.OnSpeedChange; speed != nil {
					o.OnSpeedChange = func(v string) { speed(v); state.Notify() }
				}
				return o
			}).Key("select").Style(s.Width(360))
		})
	}, 640, 520, scale, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	return tt, state.Notify
}

func TestModelSelectSnapshotAndBoundAvailability(t *testing.T) {
	for _, bound := range []bool{false, true} {
		disabled := ui.NewSignal(false)
		tt := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			o := ModelSelectProps{Label: "Model", Models: modelSelectFixture()}
			if !bound {
				ModelSelect(c, o)
				return
			}
			ModelSelectBound(c, func() ModelSelectProps { o.Disabled = disabled.Get(); return o })
		}, 640, 520, 1, "en", uitest.Quiet)
		t.Cleanup(tt.Close)
		tt.Frame()
		if err := tt.Click("Model"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("GPT-5.5") {
			t.Fatalf("bound=%t: missing model choices: %q", bound, tt.Texts())
		}
		disabled.Set(true)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if tt.HasText("GPT-5.5") == bound {
			t.Fatalf("bound=%t: unexpected picker visibility after disabling the bound control", bound)
		}
		if len(tt.StaticEffects())+len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites()) > 0 {
			t.Errorf("bound=%t: static=%v reads=%v writes=%v store=%v", bound, tt.StaticEffects(), tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites())
		}
	}
}

// The model select names models by their display names, groups them under
// their providers, tells the chosen one by its fill, shows the efforts of a
// model that has any beside the list, and reports what is chosen.
func TestModelSelect(t *testing.T) {
	uitest.Parallel(t)
	efforts := i18n.In("en", "composer_effort")
	en := func(key string) string { return i18n.In("en", key) }
	rest := func(tt *ui.Tester) {
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	open := func(t *testing.T, tt *ui.Tester) {
		t.Helper()
		trigger, ok := tt.AccessNamed("Model")
		if !ok {
			t.Fatalf("no trigger: %q", tt.Texts())
		}
		tt.ClickAt(trigger.Bounds.Center())
		rest(tt)
	}
	options := func(tt *ui.Tester, list string) (found []ui.AccessInfo) {
		box, ok := tt.AccessByRole(ui.RoleList, list)
		itemRole := ui.RoleListItem
		if !ok {
			box, ok = tt.AccessByRole(ui.RoleRadioGroup, list)
			itemRole = ui.RoleRadio
		}
		if !ok {
			return nil
		}
		for _, x := range tt.AccessAll() {
			if x.Role == itemRole &&
				x.Bounds.X >= box.Bounds.X-1 && x.Bounds.X+x.Bounds.W <= box.Bounds.X+box.Bounds.W+1 &&
				x.Bounds.Y >= box.Bounds.Y-1 && x.Bounds.Y+x.Bounds.H <= box.Bounds.Y+box.Bounds.H+1 {
				found = append(found, x)
			}
		}
		return found
	}
	names := func(list []ui.AccessInfo) (out []string) {
		for _, x := range list {
			out = append(out, x.Name)
		}
		return out
	}
	click := func(t *testing.T, tt *ui.Tester, list, name string) {
		t.Helper()
		for _, x := range options(tt, list) {
			if x.Name == name {
				tt.ClickAt(x.Bounds.Center())
				rest(tt)
				return
			}
		}
		t.Fatalf("no option %q in %q: %q", name, list, tt.Texts())
	}
	raw := func(t *testing.T, tt *ui.Tester) {
		t.Helper()
		for _, text := range tt.Texts() {
			if strings.Contains(text, "/") || strings.Contains(text, "e5d94674") {
				t.Errorf("a raw model ID shows: %q", text)
			}
		}
		for _, x := range tt.AccessAll() {
			if strings.Contains(x.Name+x.Value, "e5d94674") {
				t.Errorf("assistive technology reads a raw model ID: %+v", x)
			}
		}
	}

	t.Run("trigger", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		props := &ModelSelectProps{Label: "Model", Placeholder: "Select model", Models: models}
		tt, refresh := modelSelectTester(t, props, theme.Dark, uitest.Scale, nil)
		if !tt.HasText("Select model") {
			t.Errorf("no placeholder: %q", tt.Texts())
		}
		props.Model, props.Effort = models[0].ID, "high"
		refresh()
		tt.Frame()
		trigger, _ := tt.AccessNamed("Model")
		if !tt.HasText("GPT-5.5") || !tt.HasText("high") || trigger.Value != "GPT-5.5 · high" || trigger.HasPopup != ui.PopupListBox || trigger.Expanded {
			t.Errorf("the trigger shows %q, reads %+v", tt.Texts(), trigger)
		}
		raw(t, tt)
		// A model without efforts shows none, whatever effort is kept.
		props.Model = models[5].ID
		refresh()
		tt.Frame()
		if tt.HasText("high") || !tt.HasText("Qwen Max") {
			t.Errorf("a model without efforts shows %q", tt.Texts())
		}
		// The choice of no model is the trigger's text, not a placeholder.
		props.None, props.Model = "Follow conversation model", ""
		refresh()
		tt.Frame()
		if !tt.HasText("Follow conversation model") || tt.HasText("Select model") {
			t.Errorf("no model shows %q", tt.Texts())
		}
	})

	t.Run("groups and efforts", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		var changes []string
		props := &ModelSelectProps{Label: "Model", Models: models, Model: models[5].ID}
		tt, _ := modelSelectTester(t, props, theme.Dark, 1, &changes)
		open(t, tt)
		raw(t, tt)
		// Single-channel models show directly in one clean sorted list without extra fold clicks.
		want := []string{"Claude Haiku 5.5", "Claude Opus 5.5", "GLM-5", "GPT-5.5", "GPT-6 Luna", "GPT-6 Sol", "Qwen Max"}
		list := options(tt, "Model")
		if !slices.Equal(names(list), want) {
			t.Fatalf("the list offers %q, want %q", names(list), want)
		}
		// Each single-channel model displays its channel name inline.
		for _, provider := range []string{"OpenAI", "Anthropic", "Team gateway"} {
			if !tt.HasText(provider) {
				t.Errorf("missing inline provider name %q in %q", provider, tt.Texts())
			}
		}
		// The chosen row is selected and filled; none is checked; a row is
		// modelRowHeight high and shows no score.
		var fills = map[string]s.Color{}
		for _, x := range list {
			if x.Checked || x.Selected != (x.Name == "Qwen Max") || x.Bounds.H != modelRowHeight {
				t.Errorf("option %+v", x)
			}
			px := tt.Image().RGBAAt(int(x.Bounds.X+3), int(x.Bounds.Y+x.Bounds.H/2))
			fills[x.Name] = s.RGBA(px.R, px.G, px.B, 1)
		}
		if fills["Qwen Max"] == fills["GLM-5"] || fills["GLM-5"] != fills["GPT-6 Sol"] {
			t.Errorf("fills: chosen %v, others %v and %v", fills["Qwen Max"], fills["GLM-5"], fills["GPT-6 Sol"])
		}
		if tt.HasText("71.2") || tt.HasText("47.9") {
			t.Errorf("a row shows a score: %q", tt.Texts())
		}
		// The chosen model takes no effort: bottom effort bar is hidden.
		if _, ok := tt.AccessByRole(ui.RoleList, efforts); ok {
			t.Fatal("a model without efforts shows the effort bar")
		}
		narrow, _ := tt.AccessByRole(ui.RoleList, "Model")
		// A model with efforts is chosen at its default and leaves the
		// popover open with the bottom effort bar; choosing an effort closes it.
		click(t, tt, "Model", "GPT-6 Luna")
		if !slices.Equal(changes, []string{models[1].ID + "@medium"}) {
			t.Fatalf("choosing a model reported %q", changes)
		}
		column := options(tt, efforts)
		if !slices.Equal(names(column), []string{"low", "medium", "high", "xhigh"}) {
			t.Fatalf("the efforts are %q: %q", names(column), tt.Texts())
		}
		for _, x := range column {
			active := x.Selected || x.Checked
			if active != (x.Name == "medium") {
				t.Errorf("effort %+v", x)
			}
		}
		if wide, _ := tt.AccessByRole(ui.RoleList, "Model"); wide.Bounds.W != narrow.Bounds.W || wide.Bounds.X != narrow.Bounds.X {
			t.Errorf("the models were %v and are %v when the bottom effort bar appears", narrow.Bounds, wide.Bounds)
		}
		click(t, tt, efforts, "xhigh")
		if !slices.Equal(changes, []string{models[1].ID + "@medium", models[1].ID + "@xhigh"}) {
			t.Fatalf("choosing an effort reported %q", changes)
		}
		if _, ok := tt.AccessByRole(ui.RoleList, "Model"); ok {
			t.Error("the popover stays open after an effort")
		}
		if trigger, _ := tt.AccessNamed("Model"); trigger.Value != "GPT-6 Luna · xhigh" {
			t.Errorf("the trigger reads %q", trigger.Value)
		}
		// Another model with that effort keeps it; one without takes its
		// default; one without efforts closes at once.
		open(t, tt)
		click(t, tt, "Model", "GPT-5.5")
		click(t, tt, "Model", "Claude Opus 5.5")
		click(t, tt, "Model", "Claude Haiku 5.5")
		if got := changes[2:]; !slices.Equal(got, []string{models[0].ID + "@xhigh", models[3].ID + "@high", models[4].ID + "@"}) {
			t.Errorf("later choices reported %q", got)
		}
		if _, ok := tt.AccessByRole(ui.RoleList, "Model"); ok {
			t.Error("the popover stays open after a model without efforts")
		}
	})

	t.Run("none and auto", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		var changes []string
		props := &ModelSelectProps{Label: "Model", None: "Inherit", AutoEffort: "Auto", Models: models, Model: models[0].ID, Effort: "high"}
		tt, _ := modelSelectTester(t, props, theme.Light, uitest.Scale, &changes)
		open(t, tt)
		if got := names(options(tt, "Model")); !slices.Equal(got, []string{"Inherit", "Claude Haiku 5.5", "Claude Opus 5.5", "GLM-5", "GPT-5.5", "GPT-6 Luna", "GPT-6 Sol", "Qwen Max"}) {
			t.Fatalf("the list offers %q", got)
		}
		if got := names(options(tt, efforts)); !slices.Equal(got, []string{"Auto", "low", "medium", "high", "xhigh"}) {
			t.Fatalf("the efforts are %q", got)
		}
		click(t, tt, efforts, "Auto")
		open(t, tt)
		click(t, tt, "Model", "Inherit")
		open(t, tt)
		if want := []string{models[0].ID + "@", "@"}; !slices.Equal(changes, want) {
			t.Errorf("reported %q, want %q", changes, want)
		}
		for _, x := range options(tt, "Model") {
			if x.Selected != (x.Name == "Inherit") {
				t.Errorf("option %+v", x)
			}
		}
		if _, ok := tt.AccessByRole(ui.RoleList, efforts); ok {
			t.Error("no model shows the effort column")
		}
	})

	t.Run("keyboard", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		var changes []string
		props := &ModelSelectProps{Label: "Model", Models: models, Model: models[4].ID}
		tt, _ := modelSelectTester(t, props, theme.Dark, uitest.Scale, &changes)
		open(t, tt)
		// Expand Team gateway so keyboard navigation can move into it.
		if h, ok := tt.AccessByRole(ui.RoleDisclosure, "Team gateway"); ok && !h.Expanded {
			tt.ClickAt(h.Bounds.Center())
			rest(tt)
		}
		if row, ok := tt.AccessByRole(ui.RoleListItem, "Claude Haiku 5.5"); ok {
			tt.ClickAt(row.Bounds.Center())
			rest(tt)
		}
		// Re-open on models[4] with Team gateway expanded via keyboard Down+Enter.
		open(t, tt)
		key := func(k ui.Key) {
			tt.Key(0, k)
			rest(tt)
		}
		// Expand Team gateway heading and pick Qwen Max.
		if h, ok := tt.AccessByRole(ui.RoleDisclosure, "Team gateway"); ok && !h.Expanded {
			tt.ClickAt(h.Bounds.Center())
			rest(tt)
		}
		click(t, tt, "Model", "Qwen Max")
		if !slices.Equal(changes, []string{models[5].ID + "@"}) {
			t.Fatalf("picking Qwen Max reported %q", changes)
		}
		open(t, tt)
		if h, ok := tt.AccessByRole(ui.RoleDisclosure, "Anthropic"); ok && !h.Expanded {
			tt.ClickAt(h.Bounds.Center())
			rest(tt)
		}
		click(t, tt, "Model", "Claude Opus 5.5")
		// Claude Opus 5.5 has efforts, which show as it is selected.
		if got := names(options(tt, efforts)); !slices.Equal(got, []string{"low", "high"}) {
			t.Fatalf("the efforts of the focused model are %q", got)
		}
		click(t, tt, efforts, "low")
		if got := changes[len(changes)-1]; got != models[3].ID+"@low" {
			t.Fatalf("choosing low effort reported %q", changes)
		}
		open(t, tt)
		key(ui.KeyEscape)
		if _, ok := tt.AccessByRole(ui.RoleList, "Model"); ok {
			t.Error("Escape leaves the popover open")
		}
	})

	// Models of more than one brand get the top icon-only brand bar, which filters
	// them; identical canonical models across multiple channels fold under one
	// model heading and expand their channels on click.
	t.Run("brands and folds", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		for i := range models {
			models[i].Brand = map[string]string{"OpenAI": "openai", "Anthropic": "anthropic", "Team gateway": "qwen"}[models[i].Provider]
		}
		models[5].BrandName = "Qwen"
		// Add a second channel offering the same canonical model gpt-5.5.
		models = append(models, ModelOption{
			ID: "proxy/openai/gpt-5.5", CanonicalID: "gpt-5.5", CanonicalName: "GPT-5.5",
			Name: "GPT-5.5", Provider: "Proxy Hub", ProviderTag: "responses", Brand: "openai",
			Efforts: []string{"low", "medium", "high"}, DefaultEffort: "medium",
		})
		var changes []string
		props := &ModelSelectProps{Label: "Model", Models: models, Model: models[0].ID}
		tt, refresh := modelSelectTester(t, props, theme.Dark, uitest.Scale, &changes)
		open(t, tt)
		rail := names(options(tt, en("provider_type")))
		if !slices.Equal(rail, []string{en("provider_all"), "OpenAI", "Anthropic", "Qwen"}) {
			t.Fatalf("the top brand strip offers %q", rail)
		}
		if _, ok := tt.AccessNamed(en("model_effort")); !ok && !tt.HasText(en("model_effort")) {
			t.Errorf("the effort bar has no label: %q", tt.Texts())
		}
		click(t, tt, en("provider_type"), "Anthropic")
		if got := names(options(tt, "Model")); !slices.Equal(got, []string{"Claude Haiku 5.5", "Claude Opus 5.5"}) {
			t.Fatalf("Anthropic's icon leaves %q", got)
		}
		click(t, tt, en("provider_type"), en("provider_all"))
		// Multi-channel model GPT-5.5 starts expanded because models[0] is selected.
		heading, ok := tt.AccessByRole(ui.RoleDisclosure, "GPT-5.5")
		if !ok || !heading.Expanded || heading.Bounds.H != modelRowHeight {
			t.Fatalf("the GPT-5.5 multi-channel heading reads %+v", heading)
		}
		// Clicking the second channel selects the proxy channel for GPT-5.5.
		click(t, tt, "Model", "Proxy Hub")
		if len(changes) == 0 || changes[len(changes)-1] != "proxy/openai/gpt-5.5@medium" {
			t.Fatalf("clicking channel sub-row reported %q", changes)
		}
		// Folding GPT-5.5 hides its channel sub-rows while keeping other models visible.
		tt.ClickAt(heading.Bounds.Center())
		rest(tt)
		if got := names(options(tt, "Model")); slices.Contains(got, "Proxy Hub") || !slices.Contains(got, "Claude Opus 5.5") {
			t.Fatalf("a folded model group leaves %q", got)
		}
		// One brand gets no brand strip.
		props.Models = modelSelectFixture()
		refresh()
		rest(tt)
		if _, ok := tt.AccessByRole(ui.RoleList, en("provider_type")); ok {
			t.Error("models of no brand show the brand strip")
		}
	})

	t.Run("keyboard preview from clicked search", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		chosen := models[3]
		var changes []string
		props := &ModelSelectProps{Label: "Model", Models: models, Model: chosen.ID, Effort: "high"}
		tt, _ := modelSelectTester(t, props, theme.Dark, 1, &changes)
		open(t, tt)
		search, ok := tt.AccessByRole(ui.RoleTextField, en("search"))
		if !ok {
			t.Fatalf("no search field: %q", tt.Texts())
		}
		tt.ClickAt(search.Bounds.Center())
		rest(tt)
		if got := names(options(tt, efforts)); !slices.Equal(got, chosen.Efforts) {
			t.Fatalf("initial effort levels: %q", got)
		}
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if _, shown := tt.AccessByRole(ui.RoleRadioGroup, efforts); !tt.Focused(models[4].Name) || shown {
			t.Fatalf("the first model has no effort levels: %q", tt.Texts())
		}
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		if got := names(options(tt, efforts)); !tt.Focused(chosen.Name) || !slices.Equal(got, chosen.Efforts) || len(changes) != 0 {
			t.Fatalf("keyboard preview: levels %q, changes %q", got, changes)
		}
	})

	t.Run("search", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		for i := range 3 {
			models = append(models, ModelOption{ID: fmt.Sprintf("77aa/extra-%d", i), Name: fmt.Sprintf("Extra %d", i), Provider: "Team gateway"})
		}
		var changes []string
		props := &ModelSelectProps{Label: "Model", Models: models, Model: models[0].ID, Effort: "low"}
		tt, refresh := modelSelectTester(t, props, theme.Dark, uitest.Scale, &changes)
		open(t, tt)
		tt.Type("claude")
		rest(tt)
		if got := names(options(tt, "Model")); !slices.Equal(got, []string{"Claude Haiku 5.5", "Claude Opus 5.5"}) {
			t.Fatalf("the query leaves %q", got)
		}
		if tt.HasText("OpenAI") || !tt.HasText("Anthropic") {
			t.Errorf("headings under the query: %q", tt.Texts())
		}
		tt.Key(0, ui.KeyDown)
		rest(tt)
		tt.Key(0, ui.KeyEnter)
		rest(tt)
		if !slices.Equal(changes, []string{models[4].ID + "@"}) {
			t.Fatalf("the keys from the query reported %q", changes)
		}
		open(t, tt)
		tt.Type("gateway")
		rest(tt)
		tt.Key(0, ui.KeyEnter)
		rest(tt)
		// Alphabetically under "gateway", Extra 0 comes first.
		if got := changes[1:]; !slices.Equal(got, []string{"77aa/extra-0@"}) {
			t.Fatalf("Enter in the query reported %q", got)
		}
		open(t, tt)
		tt.Type("no such model")
		rest(tt)
		if !tt.HasText(i18n.In("en", "composer_model_empty")) || len(options(tt, "Model")) != 0 {
			t.Errorf("a query without matches shows %q", tt.Texts())
		}
		// Seven models have no query.
		props.Models = models[:7]
		refresh()
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		rest(tt)
		open(t, tt)
		for _, x := range tt.AccessAll() {
			if x.Search {
				t.Error("a short list has a query")
			}
		}
	})

	// A model with speed options ends its row with a bolt that steps off,
	// Fast, Ultrafast and back to off; the efforts' column lists none of
	// them, and a model without them has no bolt.
	t.Run("speed bolt cycles", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		models[0].SpeedOptions = []ModelFeatureOption{{ID: "fast", Name: "Fast"}, {ID: "ultrafast", Name: "Ultrafast"}}
		var props *ModelSelectProps
		props = &ModelSelectProps{
			Label:         "Model",
			Models:        models,
			Model:         models[0].ID,
			Effort:        "high",
			OnSpeedChange: func(speed string) { props.Speed = speed },
		}
		tt, _ := modelSelectTester(t, props, theme.Dark, 1, nil)
		open(t, tt)
		if _, ok := tt.AccessByRole(ui.RoleListItem, "Ultrafast"); ok {
			t.Fatalf("the efforts' column lists the speeds: %q", tt.Texts())
		}
		bolts := 0
		for _, x := range tt.AccessAll() {
			if strings.HasPrefix(x.Name, i18n.In("en", "composer_feature_fast")+" · ") {
				bolts++
			}
		}
		if bolts != 1 {
			t.Fatalf("%d bolts, want the one model with speeds'", bolts)
		}
		press := func(want string) {
			t.Helper()
			for _, x := range tt.AccessAll() {
				if strings.HasPrefix(x.Name, i18n.In("en", "composer_feature_fast")+" · ") {
					tt.ClickAt(x.Bounds.Center())
					tt.Frame()
					if props.Speed != want {
						t.Fatalf("the bolt set %q, want %q", props.Speed, want)
					}
					return
				}
			}
			t.Fatal("no bolt")
		}
		press("fast")
		press("ultrafast")
		press("")
	})

	t.Run("states", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		var changes []string
		props := &ModelSelectProps{Label: "Model", Models: models, Model: "9f00/gone-model", Unavailable: "Model unavailable"}
		tt, refresh := modelSelectTester(t, props, theme.Dark, 1, &changes)
		// A model that is not offered shows its ID after the provider's.
		if !tt.HasText("gone-model") || tt.HasText("9f00/gone-model") {
			t.Errorf("an unknown model shows %q", tt.Texts())
		}
		props.Stored = "Gone Model"
		refresh()
		tt.Frame()
		if trigger, _ := tt.AccessNamed("Model"); !tt.HasText("Gone Model") || trigger.Value != "Gone Model" || trigger.Description != "Model unavailable" {
			t.Errorf("the unavailable model shows %q, trigger %+v", tt.Texts(), trigger)
		}
		// Its name is muted: less apart from the surface than a chosen
		// model's.
		contrast := func(name string) int {
			r, _ := tt.Find(name)
			most := 0
			base := tt.Image().RGBAAt(int(r.X-2), int(r.Y+r.H/2))
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				for x := int(r.X); x < int(r.X+r.W); x++ {
					px := tt.Image().RGBAAt(x, y)
					most = max(most, max(int(px.R)-int(base.R), int(base.R)-int(px.R)))
				}
			}
			return most
		}
		muted := contrast("Gone Model")
		open(t, tt)
		for _, x := range options(tt, "Model") {
			if x.Selected {
				t.Errorf("an unavailable choice selects %q", x.Name)
			}
		}
		if h, ok := tt.AccessByRole(ui.RoleDisclosure, "Team gateway"); ok && !h.Expanded {
			tt.ClickAt(h.Bounds.Center())
			rest(tt)
		}
		click(t, tt, "Model", "GLM-5")
		props.Unavailable = ""
		refresh()
		tt.Frame()
		if full := contrast("GLM-5"); !slices.Equal(changes, []string{models[6].ID + "@"}) || muted >= full {
			t.Errorf("chose %q; the unavailable name is %d apart, a chosen one %d", changes, muted, full)
		}
		if trigger, _ := tt.AccessNamed("Model"); trigger.Description != "" {
			t.Errorf("an available model keeps the warning %q", trigger.Description)
		}
		// Disabled and read-only controls do not open.
		for _, set := range []func(on bool){func(on bool) { props.Disabled = on }, func(on bool) { props.ReadOnly = on }} {
			set(true)
			refresh()
			tt.Frame()
			open(t, tt)
			if _, ok := tt.AccessByRole(ui.RoleList, "Model"); ok {
				t.Error("a disabled or read-only control opens")
			}
			set(false)
			refresh()
		}
		if trigger, _ := tt.AccessNamed("Model"); trigger.Disabled {
			t.Error("the control stays disabled")
		}
	})

	t.Run("optional roles and teams rail", func(t *testing.T) {
		uitest.Parallel(t)
		models := modelSelectFixture()
		var pickedRole, pickedTeam string
		props := &ModelSelectProps{
			Label:        "Model",
			Models:       models,
			Roles:        []RoleOption{{ID: "role-1", Name: "Reviewer", Summary: "GPT-6 Sol"}},
			Teams:        []TeamOption{{ID: "team-1", Name: "Eng Group", Summary: "3 members"}},
			OnSelectRole: func(id string) { pickedRole = id },
			OnSelectTeam: func(id string) { pickedTeam = id },
		}
		tt, _ := modelSelectTester(t, props, theme.Dark, uitest.Scale, nil)
		open(t, tt)
		rail := names(options(tt, en("provider_type")))
		if !slices.Contains(rail, en("composer_rail_bots")) || !slices.Contains(rail, en("composer_rail_groups")) {
			t.Fatalf("rail missing bots/groups switches: %q", rail)
		}
		click(t, tt, en("provider_type"), en("composer_rail_bots"))
		click(t, tt, "Model", "Reviewer")
		if pickedRole != "role-1" {
			t.Fatalf("pickedRole = %q, want role-1", pickedRole)
		}
		open(t, tt)
		click(t, tt, en("provider_type"), en("composer_rail_groups"))
		click(t, tt, "Model", "Eng Group")
		if pickedTeam != "team-1" {
			t.Fatalf("pickedTeam = %q, want team-1", pickedTeam)
		}
	})

	if os.Getenv("SAILRY_SNAPSHOTS") != "" {
		modelSelectSnapshots(t, open, rest)
	}
}

// modelSelectSnapshots saves the control, dark and light, under
// .runtime/ui-shots/model-select: closed, open on one provider, open on
// three with efforts, with the query, and with an unavailable choice.
func modelSelectSnapshots(t *testing.T, open func(*testing.T, *ui.Tester), rest func(*ui.Tester)) {
	shots := filepath.Join("..", "..", "..", ".runtime", "ui-shots", "model-select")
	if err := os.MkdirAll(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	all := modelSelectFixture()
	many := slices.Clone(all)
	for _, name := range []string{"DeepSeek V4", "Kimi K3", "Doubao Pro 2"} {
		many = append(many, ModelOption{ID: "77aa/" + name, Name: name, Provider: "Team gateway"})
	}
	cases := []struct {
		name   string
		props  ModelSelectProps
		opened bool
		query  string
	}{
		{"closed", ModelSelectProps{Label: "Model", Models: all, Model: all[0].ID, Effort: "high"}, false, ""},
		{"closed-placeholder", ModelSelectProps{Label: "Model", Placeholder: "Select model", Models: all}, false, ""},
		{"open-one-provider", ModelSelectProps{Label: "Model", None: "Follow conversation model", Models: all[5:], Model: all[5].ID}, true, ""},
		{"open-three-providers-efforts", ModelSelectProps{Label: "Model", Models: all, Model: all[1].ID, Effort: "high"}, true, ""},
		{"open-search", ModelSelectProps{Label: "Model", Models: many, Model: all[3].ID, Effort: "high"}, true, "gpt"},
		{"unavailable", ModelSelectProps{Label: "Model", Models: all, Model: "9f00/gpt-4-legacy", Stored: "GPT-4 Legacy", Unavailable: "Model unavailable"}, false, ""},
	}
	for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
		for _, shot := range cases {
			props := shot.props
			tt, _ := modelSelectTester(t, &props, mode, 2, nil)
			rest(tt)
			if shot.opened {
				open(t, tt)
				if shot.query != "" {
					tt.Type(shot.query)
					rest(tt)
				}
			}
			suffix := "dark"
			if mode == theme.Light {
				suffix = "light"
			}
			file, err := os.Create(filepath.Join(shots, shot.name+"-"+suffix+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, tt.Image())
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestModelSelectFiltersByKind(t *testing.T) {
	uitest.Parallel(t)
	models := []ModelOption{
		{ID: "p/gpt-5", Name: "GPT-5", Provider: "OpenAI", Brand: "openai", Kind: ModelKindChat},
		{ID: "p/gpt-image-1", Name: "GPT Image 1", Provider: "OpenAI", Brand: "openai", Kind: ModelKindImage},
		{ID: "p/veo-3", Name: "Veo 3", Provider: "Google", Brand: "gemini", Kind: ModelKindVideo},
		{ID: "p/text-embedding-3-large", Name: "Embedding 3", Provider: "OpenAI", Brand: "openai", Kind: ModelKindEmbedding},
	}
	openTexts := func(kinds []ModelKind) []string {
		props := &ModelSelectProps{Label: "Model", Models: models, Kinds: kinds}
		tt, _ := modelSelectTester(t, props, theme.Dark, 1, nil)
		trigger, _ := tt.AccessNamed("Model")
		tt.ClickAt(trigger.Bounds.Center())
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		return tt.Texts()
	}
	// Default (nil Kinds) shows language/chat models only.
	chatTexts := openTexts(nil)
	if !slices.Contains(chatTexts, "GPT-5") || slices.Contains(chatTexts, "GPT Image 1") || slices.Contains(chatTexts, "Veo 3") || slices.Contains(chatTexts, "Embedding 3") {
		t.Fatalf("default ModelSelect should only show chat models, got %q", chatTexts)
	}
	// Explicit ModelKindImage shows only image models.
	imageTexts := openTexts([]ModelKind{ModelKindImage})
	if !slices.Contains(imageTexts, "GPT Image 1") || slices.Contains(imageTexts, "GPT-5") {
		t.Fatalf("image ModelSelect should only show image models, got %q", imageTexts)
	}
	// ModelKindAll shows every model.
	allTexts := openTexts([]ModelKind{ModelKindAll})
	for _, want := range []string{"GPT-5", "GPT Image 1", "Veo 3", "Embedding 3"} {
		if !slices.Contains(allTexts, want) {
			t.Fatalf("all-kinds ModelSelect missing %q: %q", want, allTexts)
		}
	}
}

func TestModelSelectSortsByReleaseDateThenAlphabetical(t *testing.T) {
	uitest.Parallel(t)
	models := []ModelOption{
		{ID: "p/gpt-5.2", Name: "GPT-5.2", Provider: "OpenAI", Brand: "openai", ReleaseDate: "2025-12-01"},
		{ID: "p/codex-custom", Name: "codex-auto-review", Provider: "OpenAI", Brand: "openai"},
		{ID: "p/gpt-6-sol", Name: "GPT-6 Sol", Provider: "OpenAI", Brand: "openai", ReleaseDate: "2026-06-01"},
		{ID: "p/gpt-6-astra", Name: "GPT-6 Astra", Provider: "OpenAI", Brand: "openai", ReleaseDate: "2026-06-01"},
		{ID: "p/gpt-6.1-sol", Name: "GPT-6.1 Sol", Provider: "OpenAI", Brand: "openai", ReleaseDate: "2026-10-01"},
	}
	props := &ModelSelectProps{Label: "Model", Models: models}
	tt, _ := modelSelectTester(t, props, theme.Dark, 1, nil)
	trigger, _ := tt.AccessNamed("Model")
	tt.ClickAt(trigger.Bounds.Center())
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	box, ok := tt.AccessByRole(ui.RoleList, "Model")
	if !ok {
		t.Fatalf("missing Model listbox: %q", tt.Texts())
	}
	var got []string
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleListItem &&
			x.Bounds.X >= box.Bounds.X-1 && x.Bounds.X+x.Bounds.W <= box.Bounds.X+box.Bounds.W+1 &&
			x.Bounds.Y >= box.Bounds.Y-1 && x.Bounds.Y+x.Bounds.H <= box.Bounds.Y+box.Bounds.H+1 {
			got = append(got, x.Name)
		}
	}
	want := []string{"GPT-6.1 Sol", "GPT-6 Astra", "GPT-6 Sol", "GPT-5.2", "codex-auto-review"}
	if !slices.Equal(got, want) {
		t.Fatalf("model order = %q, want %q", got, want)
	}
}

func TestModelPickerTrailingBadge(t *testing.T) {
	uitest.Parallel(t)
	st := &ModelPickerState{}
	changed := ui.NewSignal(0)
	selected := ""
	models := []ModelOption{{ID: "a/chat", Name: "Chat", Provider: "First", Badge: "0.3×", BadgeTooltip: "Default quote", BadgeTooltipLocales: map[string]string{"zh-CN": "Local quote"}}}
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Dynamic(func() {
			changed.Get()
			ModelPickerPanel(c, st, ModelPickerPanelProps{Label: "Models", Models: models, Placement: "composer", OnSelectModel: func(id, _ string, _ bool) { selected = id }})
		})
	}, 380, 360, 1, "zh-CN", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()
	b, ok := tt.Find("0.3×")
	if !ok || b.X < 250 {
		t.Fatalf("missing trailing badge at %v: %q", b, tt.Texts())
	}
	tt.MoveTo(b.Center())
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("Local quote") {
		t.Fatalf("missing localized tooltip: %q", tt.Texts())
	}
	tt.ClickAt(b.Center())
	tt.Frame()
	if selected != "a/chat" {
		t.Fatalf("badge blocked selection: %q", selected)
	}
	tt.MoveTo(ui.Point{})
	models = append(models, ModelOption{ID: "b/chat", Name: "Chat", Provider: "Second", Badge: "0.5×"})
	st.Expanded = map[string]bool{CanonicalModelKey(models[0]): true}
	changed.Notify()
	tt.Frame()
	if !tt.HasText("0.3×") || !tt.HasText("0.5×") {
		t.Fatalf("channel badges lost: %q", tt.Texts())
	}
}

func TestModelSelectRetainsCatalogOnChoiceAndNotifications(t *testing.T) {
	props := ModelSelectProps{Label: "Model", Model: "Example 00", Effort: "low"}
	for i := range 50 {
		id := fmt.Sprintf("Example %02d", i)
		props.Models = append(props.Models, ModelOption{ID: id, Name: id, Provider: "Provider", Efforts: []string{"low", "high"}})
	}
	tt, notify := modelSelectTester(t, &props, theme.Dark, 1, nil)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	before := len(tt.Remakes())
	for _, name := range []string{"Example 02", "Example 03", "Example 01"} {
		row, ok := tt.AccessByRole(ui.RoleListItem, name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		at := row.Bounds.Center()
		tt.Press(at, 0)
		props.Models = slices.Clone(props.Models)
		notify()
		tt.Frame()
		tt.Release(at)
		tt.Frame()
		row, ok = tt.AccessByRole(ui.RoleListItem, name)
		if !ok || !row.Selected || props.Model != name {
			t.Errorf("lost %q during notification, selected %q", name, props.Model)
		}
	}
	for _, remake := range tt.Remakes()[before:] {
		if remake.Remade() && remake.Made >= len(props.Models) {
			t.Errorf("rebuilt %d nodes at %s", remake.Made, remake.At)
		}
	}
	props.Models[2].Name = "Example 02 revised"
	notify()
	tt.Frame()
	if !tt.HasExactText("Example 02 revised") {
		t.Error("lost catalog update")
	}
}

func TestPickerSearchAndExpansionRetainOtherRows(t *testing.T) {
	p := ModelSelectProps{Label: "Choose", Model: "00"}
	for i := range 60 {
		id := fmt.Sprintf("%02d", i)
		p.Models = append(p.Models, ModelOption{ID: id, Name: "Example " + id, Provider: "Gateway"})
	}
	p.Models = append(p.Models, ModelOption{ID: "other/01", Name: "Example 01", Provider: "Second"})
	tt, _ := modelSelectTester(t, &p, theme.Dark, 1, nil)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if err := tt.Click("Choose"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	before := len(tt.Remakes())
	for range 3 {
		h, ok := tt.AccessByRole(ui.RoleDisclosure, "Example 01")
		if !ok {
			t.Fatal("no channels to expand")
		}
		tt.ClickAt(h.Bounds.Center())
		tt.Frame()
	}
	search, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "search"))
	if !ok {
		t.Fatal("missing model search")
	}
	tt.ClickAt(search.Bounds.Center())
	for _, s := range []string{"e", "x", "a", "m", "ple", " 0"} {
		tt.Type(s)
		tt.Frame()
	}
	if tt.HasExactText("Example 21") || !tt.HasExactText("Example 03") {
		t.Fatal("model filter did not narrow results")
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && r.Made >= len(p.Models) {
			t.Errorf("%s replaced %d nodes", r.At, r.Made)
		}
	}
}

func TestModelSelectTriggerRetainsEquivalentSelection(t *testing.T) {
	props := ModelSelectProps{Label: "Model", Model: "chat", Models: []ModelOption{{ID: "chat", Name: "Default", Efforts: []string{"low"}}}, Effort: "low"}
	tt, notify := modelSelectTester(t, &props, theme.Light, 1, nil)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	verify := func() {
		t.Helper()
		before := len(tt.Remakes())
		for range 4 {
			props.Models = slices.Clone(props.Models)
			props.Teams = slices.Clone(props.Teams)
			notify()
			tt.Frame()
		}
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && strings.Contains(r.At, "/kit/modelselect.go:") {
				t.Fatalf("equivalent selection rebuilt %d nodes", r.Made)
			}
		}
	}
	verify()
	props.Models[0].Name = "Renamed"
	props.Models[0].Efforts[0] = "high"
	notify()
	tt.Frame()
	if !tt.HasExactText("Renamed") || tt.HasExactText("low") {
		t.Fatalf("stale model %q", tt.Texts())
	}
	props.Teams = []TeamOption{{ID: "team", Name: "Group", Members: []string{"one", "two"}}}
	props.SelectedTeam = "team"
	notify()
	tt.Frame()
	if !tt.HasExactText("Group") {
		t.Fatal("missing team")
	}
	verify()
	props.Teams[0].Name = "Revised group"
	notify()
	tt.Frame()
	if !tt.HasExactText("Revised group") {
		t.Fatal("stale team")
	}
}
