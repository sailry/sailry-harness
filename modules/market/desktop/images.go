package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/web"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Market card pictures are the public HTTPS addresses a skill directory names for a
// publisher or a skill. Pictures near the viewport are decoded to marketImageEdge.
// Theme catalog previews use higher limits and the system proxy transport (matching
// theme.Market) so large preview banners load cleanly behind proxies.
const (
	marketImageBytes     = 512 << 10
	marketImageEdge      = 96
	marketImageFetches   = 6
	marketImageLimit     = 96
	marketImageDeadline  = 20 * time.Second
	marketImageRedirects = 4
	// marketImagePixels bounds the size a picture's header may declare: the
	// decoder allocates it before scaling down.
	marketImagePixels  = 4 << 20
	themeImageBytes    = 8 << 20
	themeImageEdge     = 640
	themeImagePixels   = 16 << 20
	themeImageDeadline = 30 * time.Second
	imageRetryCooldown = 15 * time.Second
)

type marketImage struct {
	bitmap   *ui.Bitmap
	cancel   context.CancelFunc
	frame    uint64
	failedAt time.Time
}

type marketImageKey struct {
	address  string
	sourceID string
	isTheme  bool
}

type injectedHeaderKeysCtxKey struct{}

type marketImages struct {
	frame       uint64
	entries     map[marketImageKey]*marketImage
	slots       chan struct{}
	client      *http.Client
	themeClient *http.Client
}

func newThemePreviewClient() *http.Client {
	return &http.Client{
		Transport: netproxy.Transport(),
		Timeout:   themeImageDeadline,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > marketImageRedirects || req.URL.Scheme != "https" || req.URL.User != nil {
				return errors.New("theme preview redirect is not allowed")
			}
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
				req.Header.Del("Proxy-Authorization")
				req.Header.Del("X-Api-Key")
				if injected, ok := req.Context().Value(injectedHeaderKeysCtxKey{}).([]string); ok {
					for _, k := range injected {
						req.Header.Del(k)
					}
				}
			}
			return nil
		},
	}
}

func newMarketImages() *marketImages {
	return &marketImages{
		entries:     map[marketImageKey]*marketImage{},
		slots:       make(chan struct{}, marketImageFetches),
		client:      web.NewPublicHTTPSClient(marketImageDeadline, marketImageRedirects),
		themeClient: newThemePreviewClient(),
	}
}

func (images *marketImages) closeIdle() {
	if images == nil {
		return
	}
	if images.client != nil {
		images.client.CloseIdleConnections()
	}
	if images.themeClient != nil {
		images.themeClient.CloseIdleConnections()
	}
}

func (images *marketImages) clearFailed() {
	if images == nil {
		return
	}
	for key, entry := range images.entries {
		if entry.bitmap == nil && entry.cancel == nil {
			delete(images.entries, key)
		}
	}
}

// Keep the working set near the viewport. Evict only between frames so
// visible cards and their pending requests cannot evict each other.
func (images *marketImages) beginFrame() {
	if len(images.entries) > marketImageLimit {
		for key, entry := range images.entries {
			if entry.frame != images.frame {
				images.remove(key, entry)
			}
		}
	}
	images.frame++
}

func (images *marketImages) remove(key marketImageKey, entry *marketImage) {
	if entry.cancel != nil {
		entry.cancel()
	}
	delete(images.entries, key)
}

// image is the picture at address once fetched, else nil while it is
// fetched or when it could not be. Call it on the UI thread.
func (c *catalogController) image(address string) *ui.Bitmap {
	return c.imageWith(address, false, "")
}

func (c *catalogController) cachedImage(address string) *ui.Bitmap {
	if c.images != nil && c.visible() {
		if entry := c.images.entries[marketImageKey{address: address}]; entry != nil {
			return entry.bitmap
		}
	}
	return nil
}

// themeImage fetches a theme catalog preview picture with theme-appropriate
// size/resolution limits and the system proxy transport.
func (c *catalogController) themeImage(address, sourceID string) *ui.Bitmap {
	if sourceID == "" && c.model != nil {
		sourceID = c.model.ActiveSourceID(protocol.MarketKindThemes, c.activeLocale())
	}
	return c.imageWith(address, true, sourceID)
}

func (c *catalogController) imageWith(address string, isTheme bool, sourceID string) *ui.Bitmap {
	if !c.visible() {
		return nil
	}
	if c.images == nil {
		c.images = newMarketImages()
		context.AfterFunc(c.service.Context, c.images.closeIdle)
	}
	images := c.images
	key := marketImageKey{address: address, sourceID: sourceID, isTheme: isTheme}
	if entry, exists := images.entries[key]; exists {
		if entry.bitmap == nil && entry.cancel == nil && !entry.failedAt.IsZero() && time.Since(entry.failedAt) >= imageRetryCooldown {
			delete(images.entries, key)
		} else {
			entry.frame = images.frame
			return entry.bitmap
		}
	}
	entry := &marketImage{frame: images.frame}
	images.entries[key] = entry
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		entry.failedAt = time.Now()
		return nil
	}
	var headersFn func(context.Context) (http.Header, error)
	if isTheme && c.service != nil && c.service.ThemeHeaders != nil {
		src := sourceID
		target := address
		fn := c.service.ThemeHeaders
		headersFn = func(ctx context.Context) (http.Header, error) {
			return fn(src, target, ctx)
		}
	}
	ctx, cancel := context.WithCancel(c.service.Context)
	entry.cancel = cancel
	if !c.service.Run(func() {
		defer cancel()
		bitmap, _ := images.fetchWith(ctx, address, isTheme, headersFn)
		c.service.Enqueue(func(*ui.Context) {
			// A pruned entry stays released; the card asks again when shown.
			if images.entries[key] == entry {
				entry.bitmap, entry.cancel = bitmap, nil
				if bitmap == nil {
					entry.failedAt = time.Now()
				}
			}
		})
	}) {
		cancel()
		entry.cancel = nil
		entry.failedAt = time.Now()
	}
	return nil
}

func (images *marketImages) fetchWith(ctx context.Context, address string, isTheme bool, headersFn func(context.Context) (http.Header, error)) (*ui.Bitmap, error) {
	select {
	case images.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-images.slots }()
	client := images.client
	maxBytes, maxEdge, maxPixels := marketImageBytes, marketImageEdge, marketImagePixels
	if isTheme {
		if images.themeClient != nil {
			client = images.themeClient
		}
		maxBytes, maxEdge, maxPixels = themeImageBytes, themeImageEdge, themeImagePixels
	}
	var hdrs http.Header
	reqCtx := ctx
	if headersFn != nil {
		var err error
		hdrs, err = headersFn(ctx)
		if err != nil {
			return nil, err
		}
		if len(hdrs) > 0 {
			keys := make([]string, 0, len(hdrs))
			for k := range hdrs {
				keys = append(keys, k)
			}
			reqCtx = context.WithValue(ctx, injectedHeaderKeysCtxKey{}, keys)
		}
	}
	request, err := http.NewRequestWithContext(reqCtx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Sailry/"+link.CurrentProductVersion())
	request.Header.Del("Referer")
	for k, vals := range hdrs {
		for _, v := range vals {
			request.Header.Add(k, v)
		}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 || response.ContentLength > int64(maxBytes) {
		return nil, errors.New("market picture is unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, int64(maxBytes+1)))
	if err != nil || len(data) > maxBytes {
		return nil, errors.New("market picture is unavailable")
	}
	header, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || header.Width <= 0 || header.Height <= 0 || header.Width > maxPixels/header.Height {
		return nil, errors.New("market picture is unavailable")
	}
	return ui.DecodeBitmapScaled(data, maxEdge)
}

// pruneImages releases the pictures no card in keep names.
func (c *catalogController) pruneImages(keep map[marketImageKey]bool) {
	images := c.images
	if images == nil {
		return
	}
	for key, entry := range images.entries {
		if !keep[key] {
			images.remove(key, entry)
		}
	}
}
