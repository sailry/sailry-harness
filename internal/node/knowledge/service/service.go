package service

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/jonboulle/clockwork"
	"lukechampine.com/blake3"

	"github.com/sailry/sailry-harness/internal/node/knowledge"
	"github.com/sailry/sailry-harness/internal/node/knowledge/source"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// batch bounds the texts of one embedding call.
const batch = 4

// RemoteEmbedding is an authenticated route for one owner and one immutable
// embedding space. It is never used for collections pinned to a local model.
type RemoteEmbedding struct {
	Owner     protocol.UserID
	Model     string
	Dimension int
	Encode    func(context.Context, []string, bool) ([][]float32, error)
}

func (remote *RemoteEmbedding) applies(stored store.KnowledgeStored) bool {
	return remote != nil && stored.Collection.Definition.Model == nil && stored.Capture.User != nil && *stored.Capture.User == remote.Owner
}

// embeddingRoute keeps the encoder and model used for one batch together.
type embeddingRoute struct {
	model  string
	choice protocol.ModelsLocalChoice
	remote *RemoteEmbedding
}

func (service *Service) encode(ctx context.Context, route embeddingRoute, texts []string, query bool) ([][]float32, error) {
	if route.remote != nil {
		return route.remote.Encode(ctx, texts, query)
	}
	return service.options.Encode(ctx, route.model, route.choice, texts, query)
}

// Options connects the service to the Node that owns it.
type Options struct {
	Node protocol.NodeID
	// Index is the knowledge database of the profile.
	Index *store.Handle
	// Context restores the stored source principal for one background collection.
	Context func(context.Context, store.KnowledgeStored) (context.Context, error)
	// Catalog lists every registered collection.
	Catalog func(ctx context.Context) ([]store.KnowledgeStored, error)
	// Allowed lists the collections a request may read.
	Allowed func(ctx context.Context, request protocol.Request) ([]store.KnowledgeStored, error)
	// Progress records and publishes the progress of one collection.
	Progress func(ctx context.Context, id protocol.KnowledgeID, generation uint64, progress protocol.KnowledgeProgress) error
	// Root resolves the current directory of a captured worktree.
	Root func(ctx context.Context, worktree protocol.WorktreeID) (string, error)
	// RemoteEmbedding resolves a user's optional background-authorized encoder.
	RemoteEmbedding func(context.Context) (*RemoteEmbedding, error)
	// Choice is the saved embedding selection.
	Choice func() protocol.ModelsLocalChoice
	// Dimension is the vector size of a registered embedding model and the
	// content identity of its definition.
	Dimension func(model string) (dimension int, identity string, found bool)
	// Installed lists the embedding models that can run.
	Installed func() (map[string]bool, error)
	// Encode embeds at most four texts. Query texts run ahead of background
	// document work.
	Encode func(ctx context.Context, model string, choice protocol.ModelsLocalChoice, texts []string, query bool) ([][]float32, error)
	// Offsets returns the byte range of every model token of a text.
	Offsets func(ctx context.Context, model string, choice protocol.ModelsLocalChoice, text string) ([][2]int, error)
	// Sources reads the next page of the plugin values a storage collection
	// indexes; after continues a scan.
	Sources func(ctx context.Context, stored store.KnowledgeStored, after *string) (store.KnowledgeStoragePage, error)
	// Source captures one plugin value of a storage collection, or nil.
	Source func(ctx context.Context, stored store.KnowledgeStored, key string) (*store.KnowledgeStorageRecord, error)
	// SourceCurrent reports whether a captured plugin value is unchanged.
	SourceCurrent func(ctx context.Context, stored store.KnowledgeStored, record store.KnowledgeStorageRecord) (bool, error)
	// Plan captures what one plugin storage search may rank.
	Plan func(ctx context.Context, request protocol.Request) (store.SemanticPlan, error)
	// Materialize reads the values a plugin storage search selected and
	// reports a selection that went stale.
	Materialize func(ctx context.Context, request protocol.Request, plan store.SemanticPlan, selection store.SemanticSelection) (protocol.PluginStorageSearchPage, bool, error)
	// OCR reads images and scanned PDF pages.
	OCR   *source.OCR
	Clock clockwork.Clock
	// Working, when set, brackets a collection from its first changed source
	// to the end of its pass.
	Working func() func()
}

// Service owns the retrieval index and the worker that maintains it.
type Service struct {
	options Options
	index   Index
	wake    chan struct{}
	stop    context.Context
	halt    context.CancelFunc
	done    chan struct{}
	started bool

	mu     sync.Mutex
	pass   context.Context
	cancel context.CancelFunc

	// failures and retry belong to the goroutine running passes. epoch
	// advances with Invalidate, which forgets counted attempts.
	failures map[protocol.KnowledgeID]*failures
	retry    bool
	epoch    atomic.Uint64
}

// New prepares a service; Start runs its worker.
func New(options Options) *Service {
	service := &Service{options: options, index: newIndex(options.Index, options.Clock), wake: make(chan struct{}, 1), done: make(chan struct{}), failures: map[protocol.KnowledgeID]*failures{}}
	service.stop, service.halt = context.WithCancel(context.Background())
	service.pass, service.cancel = context.WithCancel(service.stop)
	return service
}

// Start runs the indexing worker and requests the first pass.
func (service *Service) Start() {
	service.started = true
	go service.run()
	service.Refresh()
}

// Close cancels indexing and waits for a started worker.
func (service *Service) Close() {
	service.halt()
	if service.started {
		<-service.done
	}
}

// Refresh asks the worker for another pass.
func (service *Service) Refresh() {
	select {
	case service.wake <- struct{}{}:
	default:
	}
}

// Invalidate cancels the running pass and asks for another one that tries
// every failed source again.
func (service *Service) Invalidate() {
	service.epoch.Add(1)
	service.mu.Lock()
	service.cancel()
	service.pass, service.cancel = context.WithCancel(service.stop)
	service.mu.Unlock()
	service.Refresh()
}

func unavailable() error {
	return newFault(protocol.ErrorCodeUnavailable, "knowledge service is unavailable")
}

// binding captures what a collection is indexed for. The model is the
// collection's own or the selected one, when it is registered.
func (service *Service) binding(stored store.KnowledgeStored, choice protocol.ModelsLocalChoice) Binding {
	collection := stored.Collection
	var name *string
	if stored.Capture.Package != nil {
		name = &stored.Capture.Package.Name
	}
	binding := Binding{
		ID:         collection.ID,
		Generation: collection.Progress.Generation,
		Scope: blake3.Sum256([]byte(encoded([]any{
			collection.Owner, collection.Definition.Source, collection.Definition.Globs, collection.Definition.Tags,
			name, stored.Capture.Worktree, stored.Capture.Session, stored.Automatic,
		}))),
		Rebuild: collection.Rebuild,
		Paused:  collection.Paused,
	}
	model := ""
	if collection.Definition.Model != nil {
		model = *collection.Definition.Model
	} else if choice.Enabled && choice.Model != nil {
		model = *choice.Model
	}
	if model != "" {
		if dimension, identity, found := service.options.Dimension(model); found {
			binding.Model, binding.Identity, binding.Dimension = model, identity, dimension
		}
	}
	return binding
}

// Remote routes use UTF-8 character bounds for splitting. Changing that
// policy invalidates the vectors independently of the model revision.
func (binding *Binding) remoteModel(model string, dimension int) {
	binding.Model, binding.Identity, binding.Dimension = model, "utf8-v1", dimension
}

func nonzero(vector []float32) bool {
	return slices.ContainsFunc(vector, func(value float32) bool { return value != 0 })
}

// prepared is what one search may read: the admitted bindings, the query
// vector of each of their models and whether any of them is still indexing.
type prepared struct {
	collections map[protocol.KnowledgeID]store.KnowledgeStored
	bindings    []Binding
	embeddings  []Embedding
	indexing    bool
}

func (service *Service) prepare(ctx context.Context, request protocol.Request, query protocol.KnowledgeQuery) (prepared, error) {
	result := prepared{collections: map[protocol.KnowledgeID]store.KnowledgeStored{}}
	if err := knowledge.ValidateQuery(query); err != nil {
		return result, err
	}
	allowed, err := service.options.Allowed(ctx, request)
	if err != nil {
		return result, err
	}
	choice := service.options.Choice()
	var models []string
	identities := map[string]string{}
	var remote *RemoteEmbedding
	resolved := false
	for _, stored := range allowed {
		if len(query.Collections) != 0 && !slices.Contains(query.Collections, stored.Collection.ID) {
			continue
		}
		if len(query.Refs) != 0 && !slices.Contains(query.Refs, protocol.KnowledgeRef{Node: stored.Collection.Node, ID: stored.Collection.ID}) {
			continue
		}
		result.collections[stored.Collection.ID] = stored
		binding := service.binding(stored, choice)
		if query.Mode != protocol.KnowledgeModeKeyword && !binding.Paused && stored.Collection.Definition.Model == nil {
			if !resolved && service.options.RemoteEmbedding != nil {
				remote, err = service.options.RemoteEmbedding(ctx)
				if err != nil {
					return result, err
				}
				resolved = true
			}
			if remote.applies(stored) {
				// Do not send a query for a model that has no matching index yet.
				if progress := stored.Collection.Progress; progress.Chunks > 0 && progress.Model != nil && *progress.Model == remote.Model {
					binding.remoteModel(remote.Model, remote.Dimension)
				} else {
					binding.Model = ""
				}
			}
		}
		result.bindings = append(result.bindings, binding)
		status := stored.Collection.Progress.Status
		result.indexing = result.indexing || status == protocol.KnowledgeStatusPending || status == protocol.KnowledgeStatusIndexing
		if !stored.Collection.Paused && binding.Model != "" && !slices.Contains(models, binding.Model) {
			models = append(models, binding.Model)
			identities[binding.Model] = binding.Identity
		}
	}
	slices.Sort(models)
	if query.Mode == protocol.KnowledgeModeKeyword {
		return result, nil
	}
	for _, model := range models {
		route := embeddingRoute{model: model, choice: choice}
		if remote != nil && remote.Model == model {
			route.remote = remote
		}
		vectors, err := service.encode(ctx, route, []string{query.Query}, true)
		if err != nil {
			if code(err) == protocol.ErrorCodeNotConfigured {
				continue
			}
			return result, err
		}
		if len(vectors) != 1 {
			return result, newFault(protocol.ErrorCodeInternal, "embedding query count differs")
		}
		if nonzero(vectors[0]) {
			result.embeddings = append(result.embeddings, Embedding{Model: model, Identity: identities[model], Values: vectors[0]})
		}
	}
	return result, nil
}

// Query answers a search with the collections the request may read.
func (service *Service) Query(ctx context.Context, request protocol.Request, query protocol.KnowledgeQuery) (protocol.KnowledgePage, error) {
	prepared, err := service.prepare(ctx, request, query)
	if err != nil {
		return protocol.DefaultKnowledgePage(), err
	}
	page, err := service.index.Search(ctx, query, prepared.bindings, prepared.embeddings, prepared.indexing)
	if err != nil {
		return page, err
	}
	// Cached keywords remain searchable during a rebuild and while a collection
	// is paused. A private, moved or deleted memory must stop supplying its
	// cached snippet as soon as the owner's change commits.
	hits := page.Hits[:0]
	batch := page
	for {
		for _, hit := range batch.Hits {
			collection, ok := prepared.collections[hit.Citation.Collection]
			if !ok {
				return protocol.DefaultKnowledgePage(), newFault(protocol.ErrorCodePermissionDenied, "knowledge collection is not accessible")
			}
			if collection.IsPersonalMemoryStorage() {
				if _, err := service.value(ctx, collection, hit.Citation); err != nil {
					if code(err) == protocol.ErrorCodeRevisionConflict || code(err) == protocol.ErrorCodeNotFound {
						continue
					}
					return protocol.DefaultKnowledgePage(), err
				}
			}
			hits = append(hits, hit)
		}
		page.NextOffset = batch.NextOffset
		left := int(min(query.Limit, knowledge.PageLimit)) - len(hits)
		if left <= 0 || batch.NextOffset == nil {
			break
		}
		next := query
		next.Limit, next.Offset = uint16(left), *batch.NextOffset
		batch, err = service.index.Search(ctx, next, prepared.bindings, prepared.embeddings, prepared.indexing)
		if err != nil {
			return protocol.DefaultKnowledgePage(), err
		}
	}
	page.Hits = hits
	current, err := service.options.Allowed(ctx, request)
	if err != nil {
		return protocol.DefaultKnowledgePage(), err
	}
	available := make(map[protocol.KnowledgeID]store.KnowledgeStored, len(current))
	for _, stored := range current {
		available[stored.Collection.ID] = stored
	}
	for index := range page.Hits {
		hit := &page.Hits[index]
		captured, admitted := prepared.collections[hit.Citation.Collection]
		latest, accessible := available[hit.Citation.Collection]
		if !admitted || !accessible {
			return protocol.DefaultKnowledgePage(), newFault(protocol.ErrorCodePermissionDenied, "knowledge collection is not accessible")
		}
		if !store.SameKnowledgeStored(captured, latest) {
			return protocol.DefaultKnowledgePage(), changedSource()
		}
		hit.Citation.Node = service.options.Node
		hit.Citation.Link = knowledge.CitationURL(hit.Citation)
	}
	return page, nil
}
