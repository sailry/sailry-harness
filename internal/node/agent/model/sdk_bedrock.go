package model

import (
	"bytes"
	"io"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"
)

// bedrockOptions route an Anthropic client's Messages requests through the
// SDK's Bedrock adaptation: the model and stream move into the path, betas
// into the body, and the EventStream response becomes SSE.
func bedrockOptions(config transportConfig, endpoint string) []option.RequestOption {
	key := config.Key
	return []option.RequestOption{
		bedrock.WithConfig(aws.Config{Region: config.Region, BearerAuthTokenProvider: bedrock.NewStaticBearerTokenProvider(key)}),
		// WithConfig addresses the region's public host; a private endpoint
		// replaces it.
		option.WithBaseURL(endpoint),
		// WithConfig prefers AWS_BEARER_TOKEN_BEDROCK from the process
		// environment over the configured key. Registered after it, this
		// middleware runs nearer the wire and restores the captured
		// provider's own key, so no ambient credential leaves the Node.
		option.WithMiddleware(func(request *http.Request, next option.MiddlewareNext) (*http.Response, error) {
			request.Header.Set("Authorization", "Bearer "+key)
			request.Header.Del("X-Api-Key")
			// The adaptation's GetBody rewinds and returns its one reader, so
			// the transport's request capture would drain the body it sends.
			// Each reader here is independent.
			if request.Body != nil && request.Body != http.NoBody {
				raw, err := io.ReadAll(request.Body)
				request.Body.Close()
				if err != nil {
					return nil, err
				}
				request.Body = io.NopCloser(bytes.NewReader(raw))
				request.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
				request.ContentLength = int64(len(raw))
			}
			return next(request)
		}),
	}
}
