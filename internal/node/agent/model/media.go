package model

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // provider images that are re-encoded as PNG
	"image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/netproxy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
	_ "golang.org/x/image/webp" // provider images that are re-encoded as PNG
)

// MediaChannel names the provider endpoint that serves one media kind.
type MediaChannel string

const (
	// MediaChat sends an image part through the model's normal chat request.
	MediaChat MediaChannel = "chat"
	// MediaImages is the OpenAI-compatible POST /images/generations endpoint.
	MediaImages MediaChannel = "images"
	// MediaImageTool is the Responses API hosted image generation tool.
	MediaImageTool MediaChannel = "image_tool"
	// MediaGemini is Gemini's native generateContent image output.
	MediaGemini MediaChannel = "gemini"
	// MediaVideos is the OpenAI-compatible POST /videos job endpoint.
	MediaVideos MediaChannel = "videos"
	// MediaSpeech is the OpenAI-compatible POST /audio/speech endpoint.
	MediaSpeech MediaChannel = "speech"
	// Music uses a dedicated endpoint. This internal route never enters the
	// four persisted media assignments or the wire MediaKind enum.
	MediaMusic MediaChannel       = "music"
	MusicKind  protocol.MediaKind = "music"
)

const (
	MaxMediaImageBytes  = 64 << 20
	MaxMediaVideoBytes  = 512 << 20
	MaxMediaSpeechBytes = 8 << 20
	// MaxSpeechCharacters is the input bound of the speech endpoint.
	MaxSpeechCharacters = 4096
	// MediaVideoPoll is the production interval between video job reads.
	MediaVideoPoll = 5 * time.Second

	mediaImageDeadline  = 600 * time.Second
	mediaVideoDeadline  = 540 * time.Second
	mediaSpeechDeadline = 120 * time.Second
	mediaJSONBytes      = 1 << 20
)

// MediaChannelFor selects the channel driver for one media kind from the
// model's capability tags and its provider's API and authentication. A model
// without the tag, or on a channel without a driver, has no route.
func MediaChannelFor(kind protocol.MediaKind, provider protocol.ConversationProvider, entry protocol.ConversationModel) (MediaChannel, bool) {
	keyed := provider.Authentication == protocol.AuthenticationApiKey
	compatible := provider.Api == protocol.ConversationModelApiChatCompletions || provider.Api == protocol.ConversationModelApiResponses
	if provider.Api == protocol.ConversationModelApiPlugin && kind != protocol.MediaKindVision {
		// A model tag (including a manual one) cannot grant a new transport
		// to a plugin. The captured adapter must opt in to this operation.
		if !PluginBound(provider) || entry.Locked {
			return "", false
		}
		bound := **provider.Binding
		if bound.Package == nil || bound.Adapter.Adapter == "" || !keyed && (provider.Authentication != protocol.AuthenticationPlugin || bound.Auth == nil) {
			return "", false
		}
		declared := bound.Adapter.Capabilities
		switch kind {
		case protocol.MediaKindImage:
			if declared.Images && slices.Contains(entry.Generates, protocol.MediaGenerationImage) {
				return MediaImages, true
			}
			if declared.ImageTool && slices.Contains(entry.Generates, protocol.MediaGenerationImageTool) {
				return MediaImageTool, true
			}
		case protocol.MediaKindVideo:
			if declared.Videos && slices.Contains(entry.Generates, protocol.MediaGenerationVideo) {
				return MediaVideos, true
			}
		case protocol.MediaKindSpeech:
			if declared.Speech && !entry.MusicOnly() && slices.Contains(entry.Generates, protocol.MediaGenerationSpeech) {
				return MediaSpeech, true
			}
		}
		return "", false
	}
	switch kind {
	case protocol.MediaKindVision:
		if !entry.AcceptsInput("image") {
			return "", false
		}
		if provider.Api == protocol.ConversationModelApiPlugin {
			return MediaChat, PluginBound(provider) && (**provider.Binding).Adapter != nil && (**provider.Binding).Adapter.Capabilities.Vision
		}
		switch provider.Authentication {
		case protocol.AuthenticationApiKey, protocol.AuthenticationPlugin:
			return MediaChat, true
		case protocol.AuthenticationChatGpt, protocol.AuthenticationChatGptOAuth:
			return MediaChat, provider.Api == protocol.ConversationModelApiResponses
		case protocol.AuthenticationCopilot:
			return MediaChat, compatible
		case protocol.AuthenticationClaudeOAuth:
			return MediaChat, provider.Api == protocol.ConversationModelApiAnthropic
		}
	case protocol.MediaKindImage:
		if slices.Contains(entry.Generates, protocol.MediaGenerationImage) && keyed {
			if compatible {
				return MediaImages, true
			}
			if provider.Api == protocol.ConversationModelApiGemini {
				return MediaGemini, true
			}
		}
		if slices.Contains(entry.Generates, protocol.MediaGenerationImageTool) && provider.Api == protocol.ConversationModelApiResponses &&
			(keyed || provider.Authentication == protocol.AuthenticationChatGptOAuth || provider.Authentication == protocol.AuthenticationCopilot) {
			return MediaImageTool, true
		}
	case protocol.MediaKindVideo:
		if slices.Contains(entry.Generates, protocol.MediaGenerationVideo) && keyed && compatible {
			return MediaVideos, true
		}
	case protocol.MediaKindSpeech:
		if keyed && compatible && !entry.MusicOnly() && slices.Contains(entry.Generates, protocol.MediaGenerationSpeech) {
			return MediaSpeech, true
		}
	case MusicKind:
		if keyed && compatible && entry.DeclaresOutput("music") {
			return MediaMusic, true
		}
	}
	return "", false
}

// MediaOutput is one generated asset and the usage its provider reported.
type MediaOutput struct {
	Data      []byte
	MediaType string
	Usage     canonical.Usage
	// Job identifies an accepted provider job that outlives a local stop.
	Job string
	// Ended reports that the provider ended Job without a video, so nothing
	// remains to fetch.
	Ended bool
}

type mediaCall struct {
	binding Binding
	config  transportConfig
	client  *http.Client
	secrets []protocol.Secret
}

// newGenerationCall grants only the selected native endpoint. Other clients
// of newMediaCall (notably arbitrary PostAI operations) stay unavailable to
// adapters. The normal transport resolves the captured account headers and
// checks expiry, provider, endpoint, package and flow before sending.
func newGenerationCall(binding Binding, kind protocol.MediaKind, channel MediaChannel) (*mediaCall, error) {
	if binding.Provider.Api != protocol.ConversationModelApiPlugin {
		return newMediaCall(binding)
	}
	model := metadata(binding)
	if model == nil || !binding.Provider.Enabled {
		return nil, &Failure{Kind: NotConfigured, Message: "plugin media model is unavailable"}
	}
	if selected, ok := MediaChannelFor(kind, binding.Provider, *model); !ok || selected != channel {
		return nil, &Failure{Kind: Unsupported, Message: "plugin does not provide this media channel"}
	}
	if _, err := pluginAddress(binding.Provider.Endpoint); err != nil {
		return nil, err
	}
	// Change only the local transport selection. Never convert an OAuth
	// grant to an API key or expose its serialized record as a bearer token.
	binding.Provider.Api = protocol.ConversationModelApiChatCompletions
	if channel == MediaImageTool {
		binding.Provider.Api = protocol.ConversationModelApiResponses
	}
	call, err := newMediaCall(binding)
	if err != nil {
		return nil, err
	}
	for name, value := range call.config.Headers {
		if !validPluginHeader(name, value) {
			return nil, &Failure{Kind: InvalidRequest, Message: "model credential header is invalid"}
		}
	}
	return call, nil
}

func newMediaCall(binding Binding) (*mediaCall, error) {
	config, err := transportBinding(binding)
	if err != nil {
		return nil, err
	}
	call := &mediaCall{binding: binding, config: config, client: &http.Client{Transport: netproxy.Transport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if binding.Secret != nil {
		call.secrets = []protocol.Secret{*binding.Secret}
	}
	call.secrets = append(call.secrets, config.Protection...)
	return call, nil
}

// request authorizes one provider request exactly as the model transport does.
func (call *mediaCall) request(ctx context.Context, method, path string, body any) (*http.Request, error) {
	target, err := url.Parse(call.config.Endpoint)
	if err != nil {
		return nil, err
	}
	target.Path = strings.TrimRight(target.Path, "/") + path
	query := target.Query()
	for key, value := range call.config.Query {
		query.Set(key, value)
	}
	target.RawQuery = query.Encode()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range call.config.Headers {
		request.Header.Set(key, value)
	}
	return request, nil
}

// send returns a successful response. A provider refusal becomes a bounded,
// redacted failure that never echoes the request.
func (call *mediaCall) send(request *http.Request) (*http.Response, error) {
	response, err := call.client.Do(request)
	if err != nil {
		if request.Context().Err() != nil {
			return nil, mediaContextFailure(request.Context())
		}
		return nil, &Failure{Kind: Network, Message: "media provider request failed"}
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return response, nil
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	kind := InvalidRequest
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		kind = Authentication
	case response.StatusCode == http.StatusTooManyRequests:
		kind = RateLimited
	case response.StatusCode >= 500:
		kind = Unavailable
	case response.StatusCode >= 300 && response.StatusCode < 400:
		kind = InvalidResponse
	}
	status := uint16(response.StatusCode)
	return nil, &Failure{Kind: kind, Message: fmt.Sprintf("media provider returned HTTP %d%s", response.StatusCode, call.diagnostic(body)), status: &status}
}

func (call *mediaCall) diagnostic(body []byte) string {
	var decoded struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &decoded) != nil || len(decoded.Error) == 0 {
		return ""
	}
	var message string
	var object struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(decoded.Error, &message) != nil && json.Unmarshal(decoded.Error, &object) == nil {
		message = object.Message
	}
	return call.detail(message)
}

func (call *mediaCall) detail(message string) string {
	message = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(message))
	if message == "" {
		return ""
	}
	// Redact before truncation so a cut can never leave a partial credential.
	message = safeDiagnostic(message, call.secrets)
	if len(message) > 300 {
		end := 300
		for end > 0 && !utf8.RuneStart(message[end]) {
			end--
		}
		message = message[:end]
	}
	return ": " + message
}

func mediaContextFailure(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Failure{Kind: Unavailable, Message: "media provider request timed out"}
	}
	return &Failure{Kind: Cancelled, Message: "media request was cancelled"}
}

// bounded reads a whole body and refuses one byte more than the limit.
func bounded(ctx context.Context, body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, mediaContextFailure(ctx)
		}
		return nil, &Failure{Kind: Network, Message: "media provider response was interrupted"}
	}
	if int64(len(data)) > limit {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider response exceeds the size limit"}
	}
	return data, nil
}

func (call *mediaCall) json(request *http.Request, limit int64, target any) error {
	response, err := call.send(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := bounded(request.Context(), response.Body, limit)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, target) != nil {
		return &Failure{Kind: InvalidResponse, Message: "media provider returned an invalid response"}
	}
	return nil
}

type mediaTokens struct {
	Input  *uint64 `json:"input_tokens"`
	Output *uint64 `json:"output_tokens"`
	Total  *uint64 `json:"total_tokens"`
}

// usage always reports input and output so the usage tables count the call.
func (tokens *mediaTokens) usage() canonical.Usage {
	var zero uint64
	usage := canonical.Usage{Input: &zero, Output: &zero}
	if tokens == nil {
		return usage
	}
	if tokens.Input != nil {
		usage.Input = tokens.Input
	}
	if tokens.Output != nil {
		usage.Output = tokens.Output
	}
	usage.Total = tokens.Total
	return usage
}

// base64 output is bounded by its encoded length before decoding.
func decodeMedia(encoded string, limit int) ([]byte, error) {
	if base64.StdEncoding.DecodedLen(len(encoded)) > limit+3 {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider response exceeds the size limit"}
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider returned invalid image data"}
	}
	if len(data) > limit {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider response exceeds the size limit"}
	}
	return data, nil
}

// pngImage keeps provider PNG bytes and re-encodes any other decodable image,
// because the generation tools promise a real PNG file.
func pngImage(data []byte) ([]byte, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 64<<20 {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider returned an unsupported image"}
	}
	if format == "png" {
		return data, nil
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider returned an unsupported image"}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, decoded); err != nil || encoded.Len() > MaxMediaImageBytes {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider returned an unsupported image"}
	}
	return encoded.Bytes(), nil
}

// GenerateImage runs one image generation on the channel selected for the
// bound model and returns PNG bytes.
func GenerateImage(ctx context.Context, binding Binding, channel MediaChannel, prompt string) (MediaOutput, error) {
	return GenerateImageWithOptions(ctx, binding, channel, prompt, "", 0, 0)
}

// GenerateImageWithOptions runs one image generation carrying optional aspect
// ratio and pixel dimensions to OpenAI-compatible image gateways. Sizing options
// apply to the MediaImages channel; aspect_ratio is sent only to managed gateways.
func GenerateImageWithOptions(ctx context.Context, binding Binding, channel MediaChannel, prompt, ratio string, width, height int) (MediaOutput, error) {
	call, err := newGenerationCall(binding, protocol.MediaKindImage, channel)
	if err != nil {
		return MediaOutput{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaImageDeadline)
	defer cancel()
	var output MediaOutput
	switch channel {
	case MediaImages:
		output, err = call.imagesWithOptions(ctx, prompt, ratio, width, height)
	case MediaImageTool:
		output, err = call.imageTool(ctx, prompt)
	case MediaGemini:
		output, err = call.gemini(ctx, prompt)
	default:
		return MediaOutput{}, &Failure{Kind: Unsupported, Message: "provider does not support image generation"}
	}
	if err != nil {
		return MediaOutput{}, err
	}
	if output.Data, err = pngImage(output.Data); err != nil {
		return MediaOutput{}, err
	}
	output.MediaType = "image/png"
	return output, nil
}

func (call *mediaCall) imagesWithOptions(ctx context.Context, prompt, ratio string, width, height int) (MediaOutput, error) {
	if width < 0 || height < 0 || (width == 0) != (height == 0) {
		return MediaOutput{}, &Failure{Kind: InvalidRequest, Message: "image width and height must both be positive"}
	}
	body := map[string]any{"model": call.config.Model, "prompt": prompt}
	if width > 0 && height > 0 {
		body["size"] = fmt.Sprintf("%dx%d", width, height)
	}
	if managed := strings.TrimSpace(call.binding.Provider.ManagedSource) != ""; managed {
		if r := strings.TrimSpace(ratio); r != "" {
			body["aspect_ratio"] = r
		}
	}
	request, err := call.request(ctx, http.MethodPost, "/images/generations", body)
	if err != nil {
		return MediaOutput{}, err
	}
	var decoded struct {
		Data []struct {
			Encoded string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
		Usage *mediaTokens `json:"usage"`
	}
	if err := call.json(request, MaxMediaImageBytes*4/3+mediaJSONBytes, &decoded); err != nil {
		return MediaOutput{}, err
	}
	if len(decoded.Data) == 0 {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned no image"}
	}
	output := MediaOutput{Usage: decoded.Usage.usage()}
	if decoded.Data[0].Encoded != "" {
		output.Data, err = decodeMedia(decoded.Data[0].Encoded, MaxMediaImageBytes)
		return output, err
	}
	output.Data, err = call.download(ctx, decoded.Data[0].URL, MaxMediaImageBytes)
	return output, err
}

// download reads a provider-hosted result without the provider's credentials
// unless the result lives on the provider's own origin.
func (call *mediaCall) download(ctx context.Context, location string, limit int64) ([]byte, error) {
	data, _, err := call.downloadWithType(ctx, location, limit)
	return data, err
}

func (call *mediaCall) downloadWithType(ctx context.Context, location string, limit int64) ([]byte, string, error) {
	target, err := url.Parse(location)
	base, baseErr := url.Parse(call.config.Endpoint)
	if err != nil || baseErr != nil || target.Host == "" || target.User != nil {
		return nil, "", &Failure{Kind: InvalidResponse, Message: "media provider returned an invalid result location"}
	}
	same := target.Scheme == base.Scheme && target.Host == base.Host
	if target.Scheme != "https" && !same {
		return nil, "", &Failure{Kind: InvalidResponse, Message: "media provider returned an insecure result location"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, "", err
	}
	if same {
		for key, value := range call.config.Headers {
			request.Header.Set(key, value)
		}
	}
	response, err := call.send(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	data, err := bounded(ctx, response.Body, limit)
	if err != nil {
		return nil, "", err
	}
	return data, strings.ToLower(strings.TrimSpace(response.Header.Get("Content-Type"))), nil
}

// imageTool asks the Responses API to run its hosted image generation tool and
// reads the streamed result.
func (call *mediaCall) imageTool(ctx context.Context, prompt string) (MediaOutput, error) {
	body := map[string]any{}
	for key, value := range call.config.JSON {
		body[key] = value
	}
	body["model"], body["store"], body["stream"] = call.config.Model, false, true
	body["tools"] = []any{map[string]any{"type": "image_generation", "output_format": "png"}}
	body["tool_choice"] = map[string]any{"type": "image_generation"}
	if call.binding.Provider.Authentication == protocol.AuthenticationApiKey {
		body["input"] = []any{map[string]any{"role": "user", "content": prompt}}
	} else {
		body["input"] = []any{map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": prompt}}}}
	}
	request, err := call.request(ctx, http.MethodPost, "/responses", body)
	if err != nil {
		return MediaOutput{}, err
	}
	request.Header.Set("Accept", "text/event-stream")
	response, err := call.send(request)
	if err != nil {
		return MediaOutput{}, err
	}
	defer response.Body.Close()
	const line = MaxMediaImageBytes*4/3 + mediaJSONBytes
	reader := bufio.NewReaderSize(io.LimitReader(response.Body, 2*line), 64<<10)
	var output MediaOutput
	var encoded string
	terminal := false
	for !terminal {
		data, err := reader.ReadSlice('\n')
		var long []byte
		for errors.Is(err, bufio.ErrBufferFull) {
			if len(long)+len(data) > line {
				return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider response exceeds the size limit"}
			}
			long = append(long, data...)
			data, err = reader.ReadSlice('\n')
		}
		if long != nil {
			data = append(long, data...)
		}
		if payload, ok := bytes.CutPrefix(bytes.TrimSpace(data), []byte("data:")); ok {
			var event struct {
				Type string `json:"type"`
				Item struct {
					Type   string `json:"type"`
					Result string `json:"result"`
				} `json:"item"`
				Response struct {
					Usage *mediaTokens `json:"usage"`
					Error *struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"response"`
				Message string `json:"message"`
			}
			if json.Unmarshal(bytes.TrimSpace(payload), &event) == nil {
				switch event.Type {
				case "response.output_item.done":
					if event.Item.Type == "image_generation_call" && event.Item.Result != "" {
						encoded = event.Item.Result
					}
				case "response.completed":
					output.Usage, terminal = event.Response.Usage.usage(), true
				case "response.incomplete", "response.failed", "error":
					detail := event.Message
					if event.Response.Error != nil {
						detail = event.Response.Error.Message
					}
					return MediaOutput{}, &Failure{Kind: Unavailable, Message: "image generation did not complete" + call.detail(detail)}
				}
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return MediaOutput{}, mediaContextFailure(ctx)
			}
			break
		}
	}
	if !terminal {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider response ended before completion"}
	}
	if encoded == "" {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned no image"}
	}
	output.Data, err = decodeMedia(encoded, MaxMediaImageBytes)
	return output, err
}

func (call *mediaCall) gemini(ctx context.Context, prompt string) (MediaOutput, error) {
	name := strings.TrimPrefix(call.config.Model, "models/")
	if name == "" || strings.ContainsAny(name, "/:") || strings.ContainsFunc(name, unicode.IsControl) {
		return MediaOutput{}, &Failure{Kind: InvalidRequest, Message: "Gemini image model identifier is invalid"}
	}
	version := "/v1beta"
	if strings.HasSuffix(strings.TrimRight(call.config.Endpoint, "/"), "/v1") {
		version = ""
	}
	request, err := call.request(ctx, http.MethodPost, version+"/models/"+url.PathEscape(name)+":generateContent", map[string]any{
		"contents":         []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": prompt}}}},
		"generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}},
	})
	if err != nil {
		return MediaOutput{}, err
	}
	var decoded struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Inline *struct {
						Data string `json:"data"`
					} `json:"inlineData"`
					File *struct {
						MIME string `json:"mimeType"`
						URI  string `json:"fileUri"`
					} `json:"fileData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		Usage *struct {
			Prompt     *uint64 `json:"promptTokenCount"`
			Candidates *uint64 `json:"candidatesTokenCount"`
			Total      *uint64 `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := call.json(request, MaxMediaImageBytes*4/3+mediaJSONBytes, &decoded); err != nil {
		return MediaOutput{}, err
	}
	var tokens *mediaTokens
	if decoded.Usage != nil {
		tokens = &mediaTokens{Input: decoded.Usage.Prompt, Output: decoded.Usage.Candidates, Total: decoded.Usage.Total}
	}
	output := MediaOutput{Usage: tokens.usage()}
	var location string
	for _, candidate := range decoded.Candidates {
		for _, part := range candidate.Content.Parts {
			if part.Inline != nil && part.Inline.Data != "" {
				output.Data, err = decodeMedia(part.Inline.Data, MaxMediaImageBytes)
				return output, err
			}
			// Some compatible providers host the result. Prefer inline bytes
			// anywhere in the response to avoid an unnecessary download.
			if file := part.File; location == "" && file != nil && strings.HasPrefix(strings.ToLower(file.MIME), "image/") {
				location = strings.TrimSpace(file.URI)
			}
		}
	}
	if location != "" {
		output.Data, err = call.download(ctx, location, MaxMediaImageBytes)
		return output, err
	}
	return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned no image"}
}

// GenerateVideo submits one OpenAI-compatible video job, waits for it and
// downloads the MP4. Stopping locally does not cancel an accepted job.
func GenerateVideo(ctx context.Context, binding Binding, prompt string, poll time.Duration) (MediaOutput, error) {
	return generateVideo(ctx, binding, prompt, "", poll)
}

// ResumeVideo waits for a job an earlier call submitted and downloads its
// MP4. It never submits a job, so a prompt is not paid for twice.
func ResumeVideo(ctx context.Context, binding Binding, job string, poll time.Duration) (MediaOutput, error) {
	return generateVideo(ctx, binding, "", job, poll)
}

func generateVideo(ctx context.Context, binding Binding, prompt, resume string, poll time.Duration) (MediaOutput, error) {
	call, err := newGenerationCall(binding, protocol.MediaKindVideo, MediaVideos)
	if err != nil {
		return MediaOutput{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	// A resumed job is read after the first interval like any queued one.
	current := videoJob{ID: resume, Status: "queued"}
	if resume == "" {
		current, err = call.submitVideo(ctx, prompt, "")
		if err != nil {
			return MediaOutput{}, err
		}
	}
	id := current.ID
	if !providers.PathSegment(id) {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned an invalid video job"}
	}
	output := MediaOutput{Job: id}
	timer := time.NewTimer(poll)
	defer timer.Stop()
	for {
		switch current.Status {
		case "completed":
			output.Usage = current.Usage.usage()
			output.Data, err = call.downloadVideo(ctx, id)
			if err != nil {
				return output, err
			}
			output.MediaType = "video/mp4"
			return output, nil
		case "queued", "in_progress":
		case "failed", "cancelled":
			detail := ""
			if current.Error != nil {
				detail = call.detail(current.Error.Message)
			}
			output.Ended = true
			return output, &Failure{Kind: Unavailable, Message: "video generation " + current.Status + detail}
		default:
			return output, &Failure{Kind: InvalidResponse, Message: "media provider returned an unknown video status"}
		}
		select {
		case <-ctx.Done():
			return output, mediaContextFailure(ctx)
		case <-timer.C:
			timer.Reset(poll)
		}
		current, err = call.readVideo(ctx, id)
		if err != nil {
			return output, err
		}
	}
}

// SynthesizeSpeech reads text aloud through the OpenAI-compatible speech
// endpoint and returns audio bytes.
func SynthesizeSpeech(ctx context.Context, binding Binding, text, voice string) (MediaOutput, error) {
	return SynthesizeSpeechWithOptions(ctx, binding, text, voice, 0)
}

// SynthesizeSpeechWithOptions reads text aloud through the OpenAI-compatible
// speech endpoint with optional speaking rate and returns audio bytes.
func SynthesizeSpeechWithOptions(ctx context.Context, binding Binding, text, voice string, speed float64) (MediaOutput, error) {
	return SynthesizeSpeechWithReference(ctx, binding, text, voice, speed, nil, "")
}

// SynthesizeSpeechWithReference reads text aloud with optional speaking rate
// and reference audio bytes for voice cloning when supported by the gateway.
func SynthesizeSpeechWithReference(ctx context.Context, binding Binding, text, voice string, speed float64, refAudio []byte, refExt string) (MediaOutput, error) {
	call, err := newGenerationCall(binding, protocol.MediaKindSpeech, MediaSpeech)
	if err != nil {
		return MediaOutput{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaSpeechDeadline)
	defer cancel()
	body := map[string]any{
		"model":           call.config.Model,
		"input":           text,
		"voice":           voice,
		"response_format": "mp3",
	}
	if speed > 0 {
		body["speed"] = speed
	}
	if len(refAudio) > 0 {
		if strings.TrimSpace(call.binding.Provider.ManagedSource) == "" {
			return MediaOutput{}, &Failure{Kind: InvalidRequest, Message: "reference audio is not supported by this speech provider"}
		}
		body["reference_audio_base64"] = base64.StdEncoding.EncodeToString(refAudio)
		if ext := strings.TrimSpace(refExt); ext != "" {
			body["reference_audio_ext"] = ext
		}
	}
	request, err := call.request(ctx, http.MethodPost, "/audio/speech", body)
	if err != nil {
		return MediaOutput{}, err
	}
	response, err := call.send(request)
	if err != nil {
		return MediaOutput{}, err
	}
	defer response.Body.Close()
	return decodeAudioMediaResponse(ctx, call, response, MaxMediaSpeechBytes)
}

const maxMediaMusicBytes = 32 << 20

// GenerateMusic generates a music track through the OpenAI-compatible
// /music/generations endpoint and returns audio bytes.
func GenerateMusic(ctx context.Context, binding Binding, prompt, style string, instrumental bool, durationSec int) (MediaOutput, error) {
	call, err := newMediaCall(binding)
	if err != nil {
		return MediaOutput{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	body := map[string]any{
		"model":           call.config.Model,
		"prompt":          prompt,
		"response_format": "mp3",
	}
	if s := strings.TrimSpace(style); s != "" {
		body["style"] = s
	}
	if instrumental {
		body["instrumental"] = true
	}
	if durationSec > 0 {
		body["duration"] = durationSec
		body["seconds"] = durationSec
	}
	request, err := call.request(ctx, http.MethodPost, "/music/generations", body)
	if err != nil {
		return MediaOutput{}, err
	}
	response, err := call.send(request)
	if err != nil {
		return MediaOutput{}, err
	}
	defer response.Body.Close()
	return decodeAudioMediaResponse(ctx, call, response, maxMediaMusicBytes)
}

func decodeAudioMediaResponse(ctx context.Context, call *mediaCall, response *http.Response, limit int64) (MediaOutput, error) {
	ct := strings.ToLower(strings.TrimSpace(response.Header.Get("Content-Type")))
	bodyReader := io.Reader(response.Body)
	readLimit := limit
	if strings.Contains(ct, "application/json") {
		readLimit = limit*4/3 + mediaJSONBytes
	} else if ct == "" {
		br := bufio.NewReader(response.Body)
		if peek, _ := br.Peek(64); len(peek) > 0 {
			if trimmed := bytes.TrimSpace(peek); len(trimmed) > 0 && trimmed[0] == '{' {
				readLimit = limit*4/3 + mediaJSONBytes
			}
		}
		bodyReader = br
	}
	data, err := bounded(ctx, bodyReader, readLimit)
	if err != nil {
		return MediaOutput{}, err
	}
	if len(data) == 0 {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned no audio"}
	}
	if isHTMLPayload(ct, data) {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned HTML instead of audio"}
	}
	trimmedData := bytes.TrimSpace(data)
	isJSON := strings.Contains(ct, "application/json") || (!strings.HasPrefix(ct, "audio/") && len(trimmedData) > 0 && trimmedData[0] == '{')
	if isJSON {
		var parsed struct {
			Audio    string `json:"audio"`
			AudioURL string `json:"audio_url"`
			URL      string `json:"url"`
			Data     []struct {
				B64JSON string `json:"b64_json"`
				Audio   string `json:"audio"`
				URL     string `json:"url"`
			} `json:"data"`
			Choices []struct {
				Message struct {
					Content string `json:"content"`
					Audio   *struct {
						Data   string `json:"data"`
						URL    string `json:"url"`
						Format string `json:"format"`
					} `json:"audio"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(data, &parsed); err != nil {
			return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned invalid audio JSON"}
		}
		b64 := strings.TrimSpace(parsed.Audio)
		audioURL := strings.TrimSpace(parsed.AudioURL)
		if audioURL == "" {
			audioURL = strings.TrimSpace(parsed.URL)
		}
		if b64 == "" && audioURL == "" && len(parsed.Data) > 0 {
			b64 = strings.TrimSpace(parsed.Data[0].B64JSON)
			if b64 == "" {
				b64 = strings.TrimSpace(parsed.Data[0].Audio)
			}
			if audioURL == "" {
				audioURL = strings.TrimSpace(parsed.Data[0].URL)
			}
		}
		if b64 == "" && audioURL == "" {
			for _, ch := range parsed.Choices {
				if ch.Message.Audio != nil {
					if d := strings.TrimSpace(ch.Message.Audio.Data); d != "" {
						b64 = d
						if f := strings.ToLower(strings.TrimSpace(ch.Message.Audio.Format)); f != "" {
							ct = "audio/" + f
						}
						break
					}
					if u := strings.TrimSpace(ch.Message.Audio.URL); u != "" {
						audioURL = u
						break
					}
				}
				if cb64, curl := extractAudioRefFromContent(ch.Message.Content); cb64 != "" || curl != "" {
					b64 = cb64
					audioURL = curl
					break
				}
			}
		}
		if b64 != "" {
			if idx := strings.Index(b64, ","); idx >= 0 && strings.HasPrefix(b64, "data:") {
				header := strings.ToLower(b64[len("data:"):idx])
				if semi := strings.Index(header, ";"); semi >= 0 {
					header = strings.TrimSpace(header[:semi])
				}
				if strings.HasPrefix(header, "audio/") {
					ct = header
				}
				b64 = b64[idx+1:]
			}
			if int64(base64.StdEncoding.DecodedLen(len(b64))) > limit+3 {
				return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned invalid base64 audio"}
			}
			decoded, derr := base64.StdEncoding.DecodeString(b64)
			if derr != nil || len(decoded) == 0 || int64(len(decoded)) > limit {
				return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned invalid base64 audio"}
			}
			data = decoded
		} else if audioURL != "" {
			dlBytes, dlCT, berr := call.downloadWithType(ctx, audioURL, limit)
			if berr != nil {
				return MediaOutput{}, berr
			}
			if len(dlBytes) == 0 {
				return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "downloaded audio is empty"}
			}
			ct = strings.ToLower(strings.TrimSpace(dlCT))
			if isHTMLPayload(ct, dlBytes) || strings.Contains(ct, "text/") || strings.Contains(ct, "application/json") {
				return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "downloaded audio URL returned non-audio content"}
			}
			data = dlBytes
		} else {
			return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media provider returned no audio payload"}
		}
	} else if int64(len(data)) > limit {
		return MediaOutput{}, &Failure{Kind: InvalidResponse, Message: "media response exceeded the size limit"}
	}
	mediaType := "audio/mpeg"
	switch {
	case strings.Contains(ct, "wav") || (len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE"):
		mediaType = "audio/wav"
	case strings.Contains(ct, "opus"):
		mediaType = "audio/opus"
	case strings.Contains(ct, "webm"):
		mediaType = "audio/webm"
	case strings.Contains(ct, "pcm"):
		mediaType = "audio/pcm"
	case strings.Contains(ct, "ogg") || (len(data) >= 4 && string(data[:4]) == "OggS"):
		mediaType = "audio/ogg"
	case strings.Contains(ct, "flac") || (len(data) >= 4 && string(data[:4]) == "fLaC"):
		mediaType = "audio/flac"
	case strings.Contains(ct, "mp4") || strings.Contains(ct, "m4a") || strings.Contains(ct, "aac") || (len(data) >= 12 && string(data[4:8]) == "ftyp"):
		mediaType = "audio/mp4"
	}
	return MediaOutput{Data: data, MediaType: mediaType, Usage: (*mediaTokens)(nil).usage()}, nil
}

func isHTMLPayload(contentType string, data []byte) bool {
	if strings.Contains(contentType, "text/html") {
		return true
	}
	head := bytes.TrimSpace(data)
	if len(head) > 32 {
		head = head[:32]
	}
	low := strings.ToLower(string(head))
	return strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html")
}

func hasAudioURLExtension(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.ToLower(parsed.Path)
	for _, ext := range []string{".mp3", ".wav", ".ogg", ".flac", ".m4a", ".aac", ".opus", ".webm"} {
		if strings.HasSuffix(p, ext) {
			return true
		}
	}
	return false
}

func extractAudioRefFromContent(content string) (b64 string, audioURL string) {
	if idx := strings.Index(content, "data:audio/"); idx >= 0 {
		rest := content[idx:]
		end := strings.IndexAny(rest, " \t\r\n)\"'<>]")
		if end > 0 {
			rest = rest[:end]
		}
		return strings.TrimSpace(rest), ""
	}
	for _, marker := range []string{"](https://", "](http://"} {
		if idx := strings.Index(content, marker); idx >= 0 {
			rest := content[idx+2:]
			if end := strings.IndexByte(rest, ')'); end > 0 {
				return "", strings.TrimSpace(rest[:end])
			}
		}
	}
	trimmed := strings.TrimSpace(content)
	if (strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://")) && !strings.ContainsAny(trimmed, " \t\r\n") {
		return "", trimmed
	}
	for _, scheme := range []string{"https://", "http://"} {
		if idx := strings.Index(content, scheme); idx >= 0 {
			rest := content[idx:]
			if end := strings.IndexAny(rest, " \t\r\n)\"'<>]"); end > 0 {
				rest = rest[:end]
			}
			candidate := strings.TrimSpace(rest)
			if hasAudioURLExtension(candidate) {
				return "", candidate
			}
		}
	}
	return "", ""
}
