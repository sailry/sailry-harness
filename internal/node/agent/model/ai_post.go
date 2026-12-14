package model

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// PostAI issues a single bounded POST through the same transport as media
// operations. An adapter supplies a relative operation, never a host, query,
// redirect target, credential or set of headers.
func PostAI(ctx context.Context, binding Binding, operation, contentType string, body []byte) (string, []byte, error) {
	invalid := &Failure{Kind: InvalidRequest, Message: "invalid AI operation"}
	if len(operation) > 512 || len(operation) < 2 || operation[0] != '/' || operation != path.Clean(operation) || strings.ContainsAny(operation, "?#%\\") || len(body) == 0 || len(body) > protocol.MAX_FRAME_BYTES {
		return "", nil, invalid
	}
	if _, _, err := mime.ParseMediaType(contentType); err != nil || len(contentType) > 256 || strings.ContainsAny(contentType, "\r\n") {
		return "", nil, invalid
	}
	call, err := newMediaCall(binding)
	if err != nil {
		return "", nil, err
	}
	request, err := call.request(ctx, http.MethodPost, operation, nil)
	if err != nil {
		return "", nil, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	response, err := call.send(request)
	if err != nil {
		return "", nil, err
	}
	defer response.Body.Close()
	data, err := bounded(ctx, response.Body, protocol.MAX_FRAME_BYTES)
	if err != nil {
		return "", nil, err
	}
	// Some misconfigured gateways echo request headers even with a 2xx.
	for _, secret := range call.secrets {
		if key := secret.Expose(); len(key) > 0 && bytes.Contains(data, []byte(key)) {
			return "", nil, &Failure{Kind: InvalidResponse, Message: "AI response disclosed a credential"}
		}
	}
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	return media, data, nil
}
