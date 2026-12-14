package web

import (
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/openai/openai-go/v3/packages/ssestream"
)

// nativeStreamBody bounds total bytes consumed by the official SSE decoder,
// including comments and unknown events. A single large event cannot bypass it.
type nativeStreamBody struct {
	io.ReadCloser
	remaining int64
}

func (body *nativeStreamBody) Read(target []byte) (int, error) {
	if int64(len(target)) > body.remaining+1 {
		target = target[:body.remaining+1]
	}
	count, err := body.ReadCloser.Read(target)
	body.remaining -= int64(count)
	if body.remaining < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	return count, err
}

func nativeEvents(response *http.Response, now time.Time) (map[string]any, error) {
	stream := *response
	stream.Header = response.Header.Clone()
	stream.Header.Set("Content-Type", "text/event-stream")
	stream.Body = &nativeStreamBody{ReadCloser: response.Body, remaining: searchBodyLimit}
	decoder := ssestream.NewDecoder(&stream)
	defer decoder.Close()
	output := map[uint64]map[string]any{}
	for decoder.Next() {
		event := decoder.Event()
		if string(event.Data) == "[DONE]" {
			break
		}
		value, err := nativeDecode(event.Data)
		if err != nil {
			return nil, nativeInvalid("model search stream contains invalid JSON")
		}
		kind, present := value["type"].(string)
		if !present {
			kind = event.Type
		}
		switch kind {
		case "response.output_item.done":
			index, ok := jsonUint(value["output_index"])
			if !ok {
				return nil, nativeInvalid("model search output index is missing")
			}
			item, ok := value["item"].(map[string]any)
			if !ok {
				return nil, nativeInvalid("model search output item is missing")
			}
			output[index] = item
		case "response.completed":
			completed, ok := value["response"].(map[string]any)
			if !ok {
				return nil, nativeInvalid("model search stream has no completed response")
			}
			items, array := completed["output"].([]any)
			if len(output) > 0 && (completed["output"] == nil || array && len(items) == 0) {
				indexes := make([]uint64, 0, len(output))
				for index := range output {
					indexes = append(indexes, index)
				}
				slices.Sort(indexes)
				items = make([]any, 0, len(indexes))
				for _, index := range indexes {
					items = append(items, output[index])
				}
				completed["output"] = items
			}
			return completed, nil
		case "response.failed":
			return nil, nativeUpstream(jsonAt(value, "response", "error"), now)
		case "error":
			upstream := any(value)
			if nested, ok := value["error"]; ok {
				upstream = nested
			}
			return nil, nativeUpstream(upstream, now)
		case "response.incomplete":
			return nil, nativeInvalid("model search response did not complete")
		}
	}
	return nil, nativeInterrupted()
}
