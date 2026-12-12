package assets

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	hubProbeTimeout = 2500 * time.Millisecond
	hubProbeTTL     = 10 * time.Minute
)

var (
	hubProbeMu       sync.Mutex
	hubProbeCached   protocol.ModelsHub
	hubProbeCachedAt time.Time
)

// FastestHubCached returns the cached latency-probed hub when fresh.
func FastestHubCached() (protocol.ModelsHub, bool) {
	hubProbeMu.Lock()
	defer hubProbeMu.Unlock()
	if hubProbeCached != "" && time.Since(hubProbeCachedAt) < hubProbeTTL {
		return hubProbeCached, true
	}
	return "", false
}

// ResetHubProbeCache clears the cached latency probe (for tests).
func ResetHubProbeCache() {
	hubProbeMu.Lock()
	hubProbeCached = ""
	hubProbeCachedAt = time.Time{}
	hubProbeMu.Unlock()
}

// ProbeFastestHub races lightweight HEAD requests to ModelScope and Hugging
// Face and caches the first successful hub for hubProbeTTL.
func ProbeFastestHub(ctx context.Context, client *http.Client) protocol.ModelsHub {
	if cached, ok := FastestHubCached(); ok {
		return cached
	}
	if client == nil {
		client = Client(nil)
	}
	index := firstReachable(ctx, client, "https://huggingface.co/", "https://modelscope.cn/")
	if index < 0 {
		return protocol.ModelsHubHuggingFace
	}
	winner := protocol.ModelsHubHuggingFace
	if index == 1 {
		winner = protocol.ModelsHubModelScope
	}
	hubProbeMu.Lock()
	hubProbeCached = winner
	hubProbeCachedAt = time.Now()
	hubProbeMu.Unlock()
	return winner
}

// firstReachable races HEAD requests through the download transport. A fast
// rejection is not an available source. Join cancelled probes before returning.
func firstReachable(ctx context.Context, client *http.Client, addresses ...string) int {
	probeCtx, cancel := context.WithTimeout(ctx, hubProbeTimeout)
	defer cancel()
	results := make(chan int, len(addresses))
	for index, address := range addresses {
		go func() {
			result := -1
			defer func() { results <- result }()
			req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, address, nil)
			if err != nil {
				return
			}
			resp, err := client.Do(req)
			if err != nil {
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				result = index
			}
		}()
	}
	winner := -1
	for range addresses {
		if index := <-results; index >= 0 && winner < 0 {
			winner = index
			cancel()
		}
	}
	return winner
}

// PrepareMirrored probes actual model files, independently of the catalog
// cache. Only sources with identical pinned assets are interchangeable.
func PrepareMirrored(ctx context.Context, client *http.Client, directory string, primary, alternate []Download, notify func(Progress)) error {
	if len(primary) == 0 || len(primary) != len(alternate) {
		return ErrInvalidAsset
	}
	for i, d := range primary {
		if d.File != alternate[i].File || !validAddress(d.URL) || !validAddress(alternate[i].URL) {
			return ErrInvalidAsset
		}
	}
	choose := func(root *os.Root, index int) []Download {
		if preferAlternate(ctx, client, root, primary[index], alternate[index]) {
			primary, alternate = alternate, primary
		}
		return primary
	}
	err := prepare(ctx, client, directory, primary, notify, choose)
	if ctx.Err() == nil && (errors.Is(err, ErrDownload) || errors.Is(err, ErrInvalidAsset)) {
		return Prepare(ctx, client, directory, alternate, notify)
	}
	return err
}

// A range validator belongs to its original endpoint. Prefer resuming there
// over restarting at a mirror that happened to answer the probe first.
func preferAlternate(ctx context.Context, client *http.Client, root *os.Root, primary, alternate Download) bool {
	name := partName(primary.File)
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() {
		saved := readCheckpoint(root, name+".json")
		if saved.usable(primary.File.Size, uint64(info.Size())) && saved.Received > 0 {
			switch saved.Endpoint {
			case primary.endpoint():
				return false
			case alternate.endpoint():
				return true
			}
		}
	}
	return firstReachable(ctx, client, primary.URL.String(), alternate.URL.String()) == 1
}
