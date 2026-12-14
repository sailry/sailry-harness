package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/localmodels/questions"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) aiBinding(ctx context.Context, kind protocol.AICapability) (protocol.AIBinding, bool, error) {
	if node.profile == nil || !node.hasAICapability(kind) {
		return protocol.AIBinding{}, false, nil
	}
	var binding protocol.AIBinding
	var found bool
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		settings, err := store.ReadAISettings(ctx, db)
		if err != nil {
			return err
		}
		if binding, found = settings.Bindings[kind]; !found {
			return nil
		}
		return store.ValidateAIBinding(ctx, db, kind, binding)
	})
	if err == nil && found {
		err = node.validateAIAdapter(kind, binding)
	}
	return binding, found, nodeFault(err)
}

// A request is always bound to the admitted actor. Do not implicitly use a
// local account on behalf of an unscoped background worker.
func (node *Node) resolveAIRoute(ctx context.Context, kind protocol.AICapability, expected *uint64, background bool) (protocol.AIBinding, protocol.ConversationProvider, uint64, error) {
	var binding protocol.AIBinding
	var provider protocol.ConversationProvider
	var revision uint64
	if !node.hasAICapability(kind) {
		return binding, provider, 0, mediaFault(protocol.ErrorCodeNotConfigured, "AI capability is disabled")
	}
	if user, ok := store.UserFromContext(ctx); !ok || user.State != "active" || node.profile == nil {
		return binding, provider, 0, permissionDenied()
	}
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		settings, err := store.ReadAISettings(ctx, db)
		if err != nil {
			return err
		}
		revision = settings.Revision
		if expected != nil && *expected != revision {
			return mediaFault(protocol.ErrorCodeRevisionConflict, "AI settings changed")
		}
		var ok bool
		if binding, ok = settings.Bindings[kind]; !ok {
			return mediaFault(protocol.ErrorCodeNotConfigured, "AI capability has no binding")
		}
		if background && !binding.AllowBackground {
			return permissionDenied()
		}
		provider, err = store.CaptureAIProvider(ctx, db, kind, binding)
		return err
	})
	return binding, provider, revision, nodeFault(err)
}

func (node *Node) aiAdapter(binding protocol.AIBinding, kind protocol.AICapability) (moduleapi.AIAdapter, error) {
	id, custom := strings.CutPrefix(binding.Adapter, "module:")
	if !custom {
		return nil, nil
	}
	var adapter moduleapi.AIAdapter
	for _, m := range node.modules.Modules {
		if m.ID() != id || !node.moduleActive(m) {
			continue
		}
		p, ok := m.(moduleapi.AIAdapter)
		if !ok || adapter != nil {
			return nil, mediaFault(protocol.ErrorCodeConflict, "conflicting AI adapter")
		}
		adapter = p
	}
	if adapter == nil {
		return nil, mediaFault(protocol.ErrorCodeNotConfigured, "AI adapter is unavailable")
	}
	manifest, schema, ok := aiManifest(id, adapter)
	if !ok || !slices.Contains(manifest.Capabilities, kind) {
		return nil, mediaFault(protocol.ErrorCodeNotConfigured, "AI adapter does not support this capability")
	}
	if schema == nil && binding.Options != "" {
		return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "AI adapter has no options schema")
	}
	if schema != nil {
		opts := map[string]any{}
		if binding.Options != "" {
			if len(binding.Options) > 16<<10 || json.Unmarshal([]byte(binding.Options), &opts) != nil || opts == nil {
				return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid AI adapter options")
			}
			normalize := strings.NewReplacer("_", "", "-", "")
			for key := range opts {
				switch strings.ToLower(normalize.Replace(key)) {
				case "voice", "dimension", "allowbackground", "provider", "apikey", "credential", "headers", "endpoint", "token", "password", "secret", "authorization":
					return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "reserved AI option")
				}
			}
		}
		if binding.Dimension != 0 {
			opts["dimension"] = binding.Dimension
		}
		if binding.Voice != "" {
			opts["voice"] = binding.Voice
		}
		if binding.AllowBackground {
			opts["allow_background"] = true
		}
		if err := schema.Validate(opts); err != nil {
			return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "AI binding does not match the adapter schema")
		}
	}
	return adapter, nil
}

func (node *Node) validateAIAdapter(kind protocol.AICapability, b protocol.AIBinding) error {
	if !node.hasAICapability(kind) {
		return mediaFault(protocol.ErrorCodeNotConfigured, "AI capability is disabled")
	}
	_, err := node.aiAdapter(b, kind)
	return err
}

func (node *Node) runAI(ctx context.Context, request protocol.AIRequest, background bool) (protocol.AIResult, error) {
	var empty protocol.AIResult
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := validateAIRequest(request); err != nil {
		return empty, err
	}
	b, p, revision, err := node.resolveAIRoute(ctx, request.Capability, request.ExpectedRevision, background)
	if err != nil {
		return empty, err
	}
	// Pin the saved route separately from consumer-specific parameters.
	saved := b
	if request.Dimension != 0 {
		b.Dimension = request.Dimension
	}
	adapter, err := node.aiAdapter(b, request.Capability)
	if err != nil {
		return empty, err
	}
	var outputSchema json.RawMessage
	if adapter != nil && !standardAI(request.Capability) {
		if spec, ok := node.aiSpec(request.Capability); ok {
			if !validateAIPayload(spec.Input, request.Input) {
				return empty, mediaFault(protocol.ErrorCodeInvalidRequest, "AI input does not match capability schema")
			}
			outputSchema = spec.Output
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	// Adapter errors and account diagnostics can contain sensitive content.
	failed := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return mediaFault(protocol.ErrorCodeUnavailable, "AI inference failed")
	}
	binding, err := node.assignedMediaBinding(ctx, p, b.Model, protocol.SessionID{}, protocol.TurnID{})
	if err != nil {
		return empty, failed()
	}
	var post moduleapi.AIHTTPInput
	if adapter != nil {
		post, err = adapter.PrepareAI(ctx, b, request)
	} else {
		post, err = prepareAI(binding, b, request)
	}
	if err != nil {
		return empty, failed()
	}
	// Authentication and adapter preparation can suspend. Recheck both the
	// settings revision and channel revision just before disclosing input.
	current, _, _, err := node.resolveAIRoute(ctx, request.Capability, &revision, background)
	if err != nil {
		return empty, err
	}
	if current != saved {
		return empty, mediaFault(protocol.ErrorCodeRevisionConflict, "AI binding changed")
	}
	mime, data, err := model.PostAI(ctx, binding, post.Path, post.ContentType, post.Body)
	if err != nil {
		return empty, failed()
	}
	response := moduleapi.AIHTTPOutput{ContentType: mime, Body: data}
	var result protocol.AIResult
	if adapter != nil {
		result, err = adapter.DecodeAI(ctx, b, request, response)
	} else {
		result, err = decodeAI(binding, b, request, response)
	}
	if ctx.Err() != nil || err != nil || !validAIResult(request, b, result) || !validateAIPayload(outputSchema, result.Output) {
		return empty, failed()
	}
	result.Model = b.Model
	if binding.Secret != nil {
		key := binding.Secret.Expose()
		if key != "" && (strings.Contains(result.Text, key) || strings.Contains(result.Job, key) || bytes.Contains(result.Data, []byte(key)) || bytes.Contains(result.Output, []byte(key))) {
			return empty, failed()
		}
	}
	return result, nil
}

func standardAI(kind protocol.AICapability) bool {
	switch kind {
	case protocol.AIOCR, protocol.AITranscription, protocol.AISpeech, protocol.AIEmbedding, protocol.AIRerank, protocol.AIDecision, protocol.AIImage, protocol.AIVideo, protocol.AIVision:
		return true
	}
	return false
}

func validateAIRequest(r protocol.AIRequest) error {
	bad := mediaFault(protocol.ErrorCodeInvalidRequest, "invalid AI input")
	if r.Dimension < 0 || r.Dimension > math.MaxUint16 || r.Dimension != 0 && r.Capability != protocol.AIEmbedding {
		return bad
	}
	if len(r.Voice) > 256 || r.Voice != "" && r.Capability != protocol.AISpeech || len(r.Text) > 1<<20 || !utf8.ValidString(r.Text) {
		return bad
	}
	switch r.Capability {
	case protocol.AIImage, protocol.AIVideo:
		if r.Job != "" {
			if r.Capability != protocol.AIVideo || len(r.Job) > 512 || strings.TrimSpace(r.Job) != r.Job {
				return bad
			}
		} else if strings.TrimSpace(r.Text) == "" {
			return bad
		}
	case protocol.AIOCR, protocol.AIVision:
		if len(r.Data) == 0 || len(r.Data) > protocol.MAX_IMAGE_BYTES || r.MIME != "image/png" && r.MIME != "image/jpeg" && r.MIME != "image/webp" {
			return bad
		}
	case protocol.AITranscription:
		if len(r.Data) == 0 || len(r.Data) > 10<<20 || aiAudioExtension(r.MIME) == "" {
			return bad
		}
	case protocol.AISpeech:
		if strings.TrimSpace(r.Text) == "" || utf8.RuneCountInString(r.Text) > model.MaxSpeechCharacters {
			return bad
		}
	case protocol.AIEmbedding, protocol.AIRerank:
		if len(r.Texts) == 0 || len(r.Texts) > 128 || r.Capability == protocol.AIRerank && strings.TrimSpace(r.Text) == "" {
			return bad
		}
		size := 0
		for _, s := range r.Texts {
			size += len(s)
			if size > 1<<20 || !utf8.ValidString(s) {
				return bad
			}
		}
	case protocol.AIDecision:
		return questions.ValidateRequest(r.Decision)
	default:
		if !r.Capability.Valid() || len(r.Input) > protocol.NativeModuleJSONLimit || !json.Valid(r.Input) {
			return bad
		}
	}
	return nil
}

func validAIResult(r protocol.AIRequest, b protocol.AIBinding, out protocol.AIResult) bool {
	switch r.Capability {
	case protocol.AIImage:
		return len(out.Data) > 0 && len(out.Data) <= model.MaxMediaImageBytes && (out.MIME == "image/png" || out.MIME == "image/webp" || out.MIME == "image/jpeg")
	case protocol.AIVideo:
		if len(out.Data) == 0 {
			return strings.TrimSpace(out.Job) != "" && len(out.Job) <= 512
		}
		return len(out.Data) <= model.MaxMediaVideoBytes && (out.MIME == "video/mp4" || out.MIME == "video/webm")
	case protocol.AIOCR, protocol.AIVision, protocol.AITranscription:
		return len(out.Text) <= 1<<20 && utf8.ValidString(out.Text)
	case protocol.AISpeech:
		return len(out.Data) > 0 && len(out.Data) <= model.MaxMediaSpeechBytes && aiAudioExtension(out.MIME) != ""
	case protocol.AIEmbedding:
		if len(out.Vectors) != len(r.Texts) {
			return false
		}
		dim := b.Dimension
		for _, v := range out.Vectors {
			if dim == 0 {
				dim = len(v)
			}
			if len(v) == 0 || len(v) > math.MaxUint16 || len(v) != dim {
				return false
			}
			for _, f := range v {
				if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
					return false
				}
			}
		}
		return true
	case protocol.AIRerank:
		if len(out.Scores) != len(r.Texts) {
			return false
		}
		for _, s := range out.Scores {
			if math.IsNaN(s) || math.IsInf(s, 0) {
				return false
			}
		}
		return true
	case protocol.AIDecision:
		if out.Decision == nil || len(out.Decision.Answers) != len(r.Decision.Questions) {
			return false
		}
		for id, q := range r.Decision.Questions {
			if out.Decision.Answers[id].Kind != q.Kind {
				return false
			}
		}
		return true
	}
	return len(out.Output) <= protocol.NativeModuleJSONLimit && json.Valid(out.Output)
}

var errAIResponse = errors.New("invalid AI response")
