//go:build !sailry_no_knowledge

package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type embeddingFixture struct {
	serviceTestModule
	model                      moduleapi.EmbeddingModel
	allow                      bool
	tokens, documents, queries atomic.Int32
	output                     [][]float32
	err                        error
}

func newEmbeddingFixture(id string) *embeddingFixture {
	return &embeddingFixture{serviceTestModule: serviceTestModule(id), model: moduleapi.EmbeddingModel{ID: localmodels.DefaultEmbedding, Revision: "fixture-r1", Tokenizer: "fixture-t1", Dimension: 2}}
}
func (f *embeddingFixture) EmbeddingModel() moduleapi.EmbeddingModel { return f.model }
func (f *embeddingFixture) AllowEmbedding(context.Context, moduleapi.EmbeddingInput) bool {
	return f.allow
}
func (f *embeddingFixture) EmbeddingOffsets(_ context.Context, text string) ([][2]int, error) {
	f.tokens.Add(1)
	return [][2]int{{0, len(text)}}, f.err
}
func (f *embeddingFixture) Embed(_ context.Context, input moduleapi.EmbeddingInput, texts []string) ([][]float32, error) {
	switch input {
	case moduleapi.EmbeddingDocument:
		f.documents.Add(1)
	case moduleapi.EmbeddingQuery:
		f.queries.Add(1)
	default:
		return nil, errors.New("unknown input")
	}
	if f.output != nil || f.err != nil {
		return f.output, f.err
	}
	v := make([][]float32, len(texts))
	for i := range v {
		v[i] = []float32{1, 0}
	}
	return v, nil
}

func indexedEmbeddingFixture(t *testing.T, n *Node, pin *string) (string, protocol.KnowledgeProgress, func(protocol.KnowledgeMode) protocol.KnowledgePage) {
	t.Helper()
	folder := t.TempDir()
	path := filepath.Join(folder, "note.txt")
	if err := os.WriteFile(path, []byte("An offline multilingual fixture."), 0600); err != nil {
		t.Fatal(err)
	}
	created := commandFixture(t, n, protocol.Command{Kind: "create_knowledge_collection", Data: &protocol.CommandCreateKnowledgeCollectionPayload{Definition: protocol.KnowledgeDefinition{
		Name: "Fixture " + filepath.Base(folder), Model: pin, Globs: []string{}, Tags: []string{}, SharedWith: []string{},
		Source: protocol.KnowledgeSource{Kind: "directory", Data: &protocol.KnowledgeSourceDirectoryPayload{Path: folder}},
	}}}).Data.(protocol.KnowledgeCollection)
	deadline := time.Now().Add(8 * time.Second)
	var progress protocol.KnowledgeProgress
	for {
		for _, c := range commandFixture(t, n, protocol.Command{Kind: "list_knowledge_collections"}).Data.([]protocol.KnowledgeCollection) {
			if c.ID == created.ID {
				progress = c.Progress
			}
		}
		if progress.Status == protocol.KnowledgeStatusReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("index failed: %+v", progress)
		}
		time.Sleep(20 * time.Millisecond)
	}
	query := func(mode protocol.KnowledgeMode) protocol.KnowledgePage {
		return commandFixture(t, n, protocol.Command{Kind: "query_knowledge", Data: &protocol.KnowledgeQuery{Query: "semantic", Mode: mode, Collections: []protocol.KnowledgeID{created.ID}, Tags: []string{}, Limit: 5}}).Data.(protocol.KnowledgePage)
	}
	return path, progress, query
}

func TestNativeKnowledgeEmbedding(t *testing.T) {
	f := newEmbeddingFixture("fixture/embedding")
	f.allow = true
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{f}})
	checkPinnedEmbedding(t, n, f)
}

func checkPinnedEmbedding(t *testing.T, n *Node, f *embeddingFixture) {
	t.Helper()
	path, progress, query := indexedEmbeddingFixture(t, n, &f.model.ID)
	if progress.Model == nil || *progress.Model != f.model.ID || f.documents.Load() == 0 || f.tokens.Load() == 0 {
		t.Fatalf("provider not used: %+v", progress)
	}
	query(protocol.KnowledgeModeKeyword)
	if f.queries.Load() != 0 {
		t.Fatal("keyword query disclosed to encoder")
	}
	page := query(protocol.KnowledgeModeSemantic)
	if f.queries.Load() != 1 || len(page.Hits) != 1 || page.Hits[0].Citation.Path != path || page.Mode != protocol.KnowledgeModeSemantic {
		t.Fatalf("unexpected result: %+v", page)
	}
}

// A workspace extension is inactive until it has successfully bound.
type unboundEmbeddingFixture struct {
	*embeddingFixture
	moduleapi.WorkspaceExtension
}

func TestNativeKnowledgeEmbeddingGuards(t *testing.T) {
	f := newEmbeddingFixture("fixture/embedding")
	id := f.model.ID
	ctx := t.Context()
	var local atomic.Int32
	base := knowledgeOptions{
		Choice:    func() protocol.ModelsLocalChoice { return protocol.ModelsLocalChoice{} },
		Installed: func() (map[string]bool, error) { return map[string]bool{"other": true}, nil },
		Dimension: func(name string) (int, string, bool) { return 384, "builtin", name == id || name == "other" },
		Encode: func(context.Context, string, protocol.ModelsLocalChoice, []string, bool) ([][]float32, error) {
			local.Add(1)
			return nil, nil
		},
	}
	configure := func(modules ...moduleapi.Module) (knowledgeOptions, error) {
		opts := base
		n := &Node{modules: moduleapi.Assembly{Modules: modules}}
		err := n.configureKnowledgeEmbedding(&opts)
		return opts, err
	}
	for _, modules := range [][]moduleapi.Module{nil, {unboundEmbeddingFixture{embeddingFixture: f}}} {
		opts, err := configure(modules...)
		if err != nil {
			t.Fatal(err)
		}
		if d, identity, ok := opts.Dimension(id); !ok || d != 384 || identity != "builtin" {
			t.Fatal("local path changed without an active provider")
		}
	}
	if _, err := configure(f, newEmbeddingFixture("fixture/another")); err == nil {
		t.Fatal("duplicate providers accepted")
	}
	for _, mutate := range []func(*moduleapi.EmbeddingModel){
		func(m *moduleapi.EmbeddingModel) { m.ID = "unregistered" },
		func(m *moduleapi.EmbeddingModel) { m.Tokenizer = " " },
		func(m *moduleapi.EmbeddingModel) { m.Revision = "" },
		func(m *moduleapi.EmbeddingModel) { m.Dimension = 0 },
	} {
		bad := newEmbeddingFixture("bad")
		mutate(&bad.model)
		if _, err := configure(bad); err == nil {
			t.Fatalf("invalid declaration accepted: %+v", bad.model)
		}
	}
	choice := base.Choice()
	opts, err := configure(f)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Choice().Enabled {
		t.Fatal("provider enabled indexing")
	}
	if _, err := opts.Offsets(ctx, id, choice, "private"); err == nil {
		t.Fatal("tokenization without consent")
	}
	texts := []string{"private"}
	for _, query := range []bool{true, false} {
		if _, err := opts.Encode(ctx, id, choice, texts, query); err == nil {
			t.Fatal("encoding without consent")
		}
	}
	if f.tokens.Load()+f.queries.Load()+f.documents.Load()+local.Load() != 0 {
		t.Fatal("private input released")
	}
	if _, err := opts.Encode(ctx, "other", choice, texts, true); err != nil || local.Load() != 1 {
		t.Fatal("unrelated model was replaced")
	}
	f.allow = true
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := opts.Encode(cancelled, id, choice, texts, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := opts.Encode(ctx, id, protocol.ModelsLocalChoice{Enabled: true}, texts, true); err == nil {
		t.Fatal("stale choice accepted")
	}
	if _, err := opts.Encode(ctx, id, choice, make([]string, 5), false); err == nil {
		t.Fatal("oversize batch accepted")
	}
	if f.queries.Load()+f.documents.Load() != 0 {
		t.Fatal("invalid batch released")
	}
	for _, out := range [][][]float32{{}, {{1}}, {{0, 0, 0}}, {{1, 2}, {2, 1}}, {{1, float32(math.NaN())}}, {{float32(math.Inf(1)), 1}}} {
		f.output = out
		if _, err := opts.Encode(ctx, id, choice, texts, true); err == nil {
			t.Fatalf("invalid vectors accepted %v", out)
		}
	}
	f.err = errors.New("private")
	if _, err := opts.Encode(ctx, id, choice, texts, true); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatalf("provider error exposed: %v", err)
	}
	if _, err := opts.Offsets(ctx, id, choice, "private"); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatalf("provider error exposed: %v", err)
	}
	seen := map[string]bool{"builtin": true}
	for _, model := range []moduleapi.EmbeddingModel{
		f.model,
		{ID: id, Revision: "fixture-r2", Tokenizer: f.model.Tokenizer, Dimension: 2},
		{ID: id, Revision: "fixture-r1", Tokenizer: "fixture-t2", Dimension: 2},
		{ID: id, Revision: "fixture-r1", Tokenizer: "fixture-t1", Dimension: 3},
	} {
		f.model = model
		next, err := configure(f)
		if err != nil {
			t.Fatal(err)
		}
		dimension, identity, found := next.Dimension(id)
		if !found || dimension != model.Dimension || identity == "" || seen[identity] {
			t.Fatal("incompatible vector spaces share an index")
		}
		seen[identity] = true
	}
}

func TestAIKnowledgeEmbedding(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		var input struct {
			Model string
			Input []string
		}
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer "+aiFixtureKey ||
			json.NewDecoder(r.Body).Decode(&input) != nil || input.Model != "org/vectors" || len(input.Input) != 1 {
			t.Error("unexpected embedding request")
		}
		fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0]}]}`)
	}))
	defer server.Close()
	f := newEmbeddingFixture("fixture/embedding")
	f.allow = true
	n := serviceTestNode(t, aiTestAssembly(f))
	ctx, provider := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, server.URL+"/v1")
	settings := protocol.DefaultAISettings()
	update := func(b protocol.AIBinding) {
		t.Helper()
		settings.Bindings[protocol.AIEmbedding] = b
		settings = saveAIProfile(t, n, ctx, settings)
	}
	binding := protocol.AIBinding{Provider: provider, Model: "org/vectors", Dimension: 2}
	update(binding)
	if route, err := n.knowledgeAIEmbedding(ctx); err != nil || route != nil {
		t.Fatalf("route without background consent: %v", err)
	}
	binding.AllowBackground = true
	binding.Dimension = 0
	update(binding)
	if route, err := n.knowledgeAIEmbedding(ctx); err != nil || route != nil {
		t.Fatalf("route without an explicit dimension: %v", err)
	}
	binding.Dimension = 2
	update(binding)
	route, err := n.knowledgeAIEmbedding(ctx)
	if err != nil || route == nil {
		t.Fatalf("missing route: %v", err)
	}
	user, _ := store.UserFromContext(ctx)
	user.ID = protocol.NewUserID()
	other := store.WithUser(ctx, user)
	if store.KnowledgeEmbeddingID(other, settings.Bindings[protocol.AIEmbedding]) == route.Model {
		t.Fatal("different owners share the same index")
	}
	for _, denied := range []context.Context{other, t.Context(), store.WithCapturedUser(ctx, user.ID)} {
		if _, err := route.Encode(denied, []string{"private"}, false); err == nil {
			t.Fatal("encoder accepted a different principal")
		}
	}
	if posts.Load() != 0 {
		t.Fatal("unauthorized request")
	}
	// A collection pin stays local even when the owner opted into cloud indexing.
	checkPinnedEmbedding(t, n, f)
	if posts.Load() != 0 {
		t.Fatal("pinned collection disclosed to a remote provider")
	}
	path, progress, query := indexedEmbeddingFixture(t, n, nil)
	if progress.Model == nil || *progress.Model != route.Model || posts.Load() != 1 {
		t.Fatalf("remote index missing: %+v requests=%d", progress, posts.Load())
	}
	query(protocol.KnowledgeModeKeyword)
	if posts.Load() != 1 {
		t.Fatal("keyword query sent to provider")
	}
	page := query(protocol.KnowledgeModeSemantic)
	if posts.Load() != 2 || len(page.Hits) != 1 || page.Hits[0].Citation.Path != path || page.Mode != protocol.KnowledgeModeSemantic {
		t.Fatalf("unexpected AI result: %+v", page)
	}
	citation := page.Hits[0].Citation
	commandFixture(t, n, protocol.Command{Kind: "read_knowledge_citation", Data: &protocol.KnowledgeCitationRequest{Collection: citation.Collection, Chunk: citation.Chunk, Revision: citation.Revision, Limit: 20}})
	binding.Model = "org/other"
	update(binding)
	next, err := n.knowledgeAIEmbedding(ctx)
	if err != nil || next == nil || next.Model == route.Model {
		t.Fatalf("changed model reused an index: %v", err)
	}
	if _, err := route.Encode(ctx, []string{"stale"}, false); err == nil || posts.Load() != 2 {
		t.Fatal("stale model sent a request")
	}
}
