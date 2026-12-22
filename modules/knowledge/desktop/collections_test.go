package desktop

import (
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

var testCatalog = i18n.New(Locales)

// The Knowledge page's collections say their state and send their pause,
// resume and update through ModelActions.
func TestKnowledgeCollections(t *testing.T) {
	en := func(key string, args ...any) string { return testCatalog.In("en", key, args...) }
	m := settings.NewLive()
	m.SetNativePages([]settings.NativePage{Page()})
	m.Open(settings.Knowledge)
	type call struct {
		id     string
		paused bool
		update bool
	}
	var calls []call
	m.ModelActions = &settings.ModelActions{
		CollectionPause:  func(id string, paused bool) { calls = append(calls, call{id: id, paused: paused}) },
		CollectionUpdate: func(id string) { calls = append(calls, call{id: id, update: true}) },
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		settings.Page(c, m, nil, settings.Look{})
	}, 900, 700)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")

	t.Run("empty, loading and failed collections", func(t *testing.T) {
		refreshes := 0
		m.RefreshCollections = func() { refreshes++ }
		m.Refresh()
		tt.Frame()
		if !tt.HasText(en("knowledge_collections_empty")) || !tt.HasText(en("knowledge_collections_hint")) {
			t.Fatalf("empty host: %q", tt.Texts())
		}
		clickButton(t, tt, en("refresh"))
		m.CollectionsLoading = true
		m.Refresh()
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleButton, en("refresh")); ok || !tt.HasText(en("knowledge_collections_loading")) || tt.HasText(en("knowledge_collections_empty")) {
			t.Fatalf("loading host: %q", tt.Texts())
		}
		m.CollectionsLoading, m.CollectionsFailed = false, true
		m.Refresh()
		tt.Frame()
		if !tt.HasText(en("knowledge_collections_failed")) || tt.HasText(en("knowledge_collections_empty")) {
			t.Fatalf("failed host: %q", tt.Texts())
		}
		clickButton(t, tt, en("settings_retry"))
		m.Collections = []viewmodel.KnowledgeCollection{{ID: "notes", Name: "Notes"}}
		m.CollectionsFailed, m.CollectionsPartial = false, true
		m.Refresh()
		tt.Frame()
		if !tt.HasText(en("knowledge_collections_partial")) || !tt.HasText("Notes") {
			t.Fatalf("partial catalog: %q", tt.Texts())
		}
		clickButton(t, tt, en("settings_retry"))
		if refreshes != 3 {
			t.Fatalf("refresh requests = %d", refreshes)
		}
		m.CollectionsPartial = false
	})

	t.Run("rows say what each collection is doing", func(t *testing.T) {
		m.Collections = []viewmodel.KnowledgeCollection{
			{ID: "a", Name: "Waiting", State: viewmodel.KnowledgePending},
			{ID: "b", Name: "Reading", State: viewmodel.KnowledgeIndexing, Sources: 12},
			{ID: "c", Name: "Done", State: viewmodel.KnowledgeReady, Sources: 40},
			{ID: "d", Name: "Partly", State: viewmodel.KnowledgeReady, Sources: 40, Failed: 2, Reason: "scan.png: OCR failed"},
			{ID: "e", Name: "Broken", State: viewmodel.KnowledgeFailed, Reason: "worktree is unavailable"},
		}
		m.Refresh()
		tt.Frame()
		for _, want := range []string{
			en("knowledge_collections"), "Waiting", en("knowledge_collection_pending"),
			en("knowledge_collection_indexing", "count", 12),
			en("knowledge_collection_ready", "count", 40),
			en("knowledge_collection_failures", "count", 2, "reason", "scan.png: OCR failed"),
			en("knowledge_collection_failed", "reason", "worktree is unavailable"),
		} {
			if !tt.HasText(want) {
				t.Fatalf("no %q in %q", want, tt.Texts())
			}
		}
	})

	t.Run("pause, resume and update name their collection", func(t *testing.T) {
		m.Collections = []viewmodel.KnowledgeCollection{{ID: "c", Name: "Done", State: viewmodel.KnowledgeReady, Sources: 40}}
		m.Refresh()
		tt.Frame()
		clickButton(t, tt, en("knowledge_pause"))
		clickButton(t, tt, en("knowledge_update"))
		m.Collections[0].State = viewmodel.KnowledgePaused
		m.Refresh()
		tt.Frame()
		if !tt.HasText(en("knowledge_collection_paused")) || !findButton(t, tt, en("knowledge_update")).Disabled {
			t.Fatalf("a paused row: %q", tt.Texts())
		}
		clickButton(t, tt, en("knowledge_resume"))
		want := []call{{id: "c", paused: true}, {id: "c", update: true}, {id: "c"}}
		if len(calls) != len(want) {
			t.Fatalf("calls = %+v", calls)
		}
		for i := range want {
			if calls[i] != want[i] {
				t.Fatalf("calls = %+v", calls)
			}
		}
	})

	t.Run("a row with an action under way is locked", func(t *testing.T) {
		calls = nil
		m.Collections = []viewmodel.KnowledgeCollection{{ID: "c", Name: "Done", State: viewmodel.KnowledgeReady, Busy: true}}
		m.Refresh()
		tt.Frame()
		if !findButton(t, tt, en("knowledge_pause")).Disabled || !findButton(t, tt, en("knowledge_update")).Disabled {
			t.Fatal("a busy row offers its actions")
		}
		clickButton(t, tt, en("knowledge_pause"))
		if len(calls) != 0 {
			t.Fatalf("a busy row sent %+v", calls)
		}
	})
}

func TestKnowledgeEmbeddingContribution(t *testing.T) {
	collections := shell.Assemble(Module(CollectionsOnly))
	embedding := shell.Assemble(Module())
	en := func(key string) string { return testCatalog.In("en", key) }
	s := settings.New()
	s.Collections = []viewmodel.KnowledgeCollection{{ID: "notes", Name: "Notes", State: viewmodel.KnowledgeReady}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		settings.Page(c, s, nil, settings.Look{})
	}, 900, 1000)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	s.SetNativePages(collections.SettingsPages)
	s.Open(settings.Knowledge)
	s.Knowledge.Tab = 1
	s.Refresh()
	tt.Frame()
	if !tt.HasText(en("knowledge_collections")) || tt.HasText(en("knowledge_default_model")) || s.LibraryRequest().Open {
		t.Fatalf("collection-only page: %q, library: %+v", tt.Texts(), s.LibraryRequest())
	}

	s.SetNativePages(embedding.SettingsPages)
	s.Knowledge.Tab = 0
	s.Refresh()
	tt.Frame()
	model, hasModel := tt.AccessByRole(ui.RoleButton, en("knowledge_default_model"))
	group, hasGroup := tt.AccessByRole(ui.RoleText, en("knowledge_collections"))
	if !features.ONNX {
		if hasModel || !hasGroup || s.LibraryRequest().Open {
			t.Fatal("disabled embedding library still visible or collections lost")
		}
		return
	}
	if !hasModel || !hasGroup || model.Bounds.Y >= group.Bounds.Y {
		t.Fatalf("embedding controls must appear before collections: %q", tt.Texts())
	}

	s.Knowledge.Tab = 1
	s.Refresh()
	tt.Frame()
	if req := s.LibraryRequest(); !req.Open || req.Kind != settings.ModelsEmbedding {
		t.Fatalf("embedding library request: %+v", req)
	}
	s.Knowledge.Catalog = nil
	s.LibraryLoad = preview.Fetch{Loaded: true}
	s.Library = []preview.LibraryModel{{ID: "org/embedder", Kind: settings.ModelsEmbedding, Name: "Embedder", Source: "model_library_huggingface"}}
	s.Refresh()
	tt.Frame()
	clickButton(t, tt, en("knowledge_model_details"))
	tt.Advance(time.Second)
	if _, open := tt.AccessByRole(ui.RoleTextField, en("model_library_query_prefix")); !open {
		t.Fatalf("embedding details did not open: %q", tt.Texts())
	}

	s.SetNativePages(collections.SettingsPages)
	s.Refresh()
	tt.Frame()
	tt.Advance(time.Second)
	if _, open := tt.AccessByRole(ui.RoleTextField, en("model_library_query_prefix")); open || s.LibraryRequest().Open {
		t.Fatalf("collection-only page shows the embedding library: %q", tt.Texts())
	}
}

func findButton(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	button, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no %q button: %q", name, tt.Texts())
	}
	return button
}

func clickButton(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	button := findButton(t, tt, name)
	tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tt.Frame()
}

func TestCollectionActionsSurviveRefresh(t *testing.T) {
	s := settings.NewLive()
	s.RefreshCollections = func() { t.Error("outdated refresh callback") }
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, testCatalog)
		collections(c, s)
	}, 900, 700)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	point := findButton(t, tt, testCatalog.In("en", "refresh")).Bounds.Center()
	tt.Press(point, 0)
	refreshed := false
	s.RefreshCollections = func() { refreshed = true }
	for range 6 {
		s.Refresh()
		tt.Frame()
	}
	tt.Release(point)
	tt.Frame()
	if !refreshed {
		t.Fatal("lost refresh press")
	}
	s.Collections = []viewmodel.KnowledgeCollection{{ID: "first", Name: "First"}, {ID: "second", Name: "Second"}}
	var paused string
	s.ModelActions = &settings.ModelActions{CollectionPause: func(id string, _ bool) { paused = id }}
	s.Refresh()
	tt.Frame()
	point = findButton(t, tt, testCatalog.In("en", "knowledge_pause")).Bounds.Center()
	tt.Press(point, 0)
	s.Collections[1].Name = "Renamed"
	s.Refresh()
	tt.Frame()
	tt.Release(point)
	tt.Frame()
	if paused != "first" || !tt.HasText("Renamed") {
		t.Fatalf("unrelated collection update interrupted action: %q, %v", paused, tt.Texts())
	}
}
