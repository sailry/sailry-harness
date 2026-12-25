package updater

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// Network work stages a verified file separately from installation.

// Progress is a download's position, or its verification.
type Progress struct {
	Copied, Total uint64
	Verifying     bool
}

// staged is a downloaded, verified and extracted release. Its directory is
// removed when the update is abandoned.
type staged struct {
	directory string
	archive   string
	selection *Selection
}

func cancelled() *Failure { return failure("updates_cancelled", "update transfer was cancelled") }

// newClient follows only safe redirects and never retries.
func newClient(config *Config) *http.Client {
	return &http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		next.Header.Del("Referer")
		if err := config.validateURL(next.URL.String()); err != nil {
			return err
		}
		if via[len(via)-1].URL.Scheme == "https" && next.URL.Scheme != "https" {
			return failure("updates_network_failed", "update redirects must not downgrade HTTPS")
		}
		// The first previous request is the initial one, not a redirect hop.
		if len(via) > 5 {
			return failure("updates_network_failed", "update redirects exceed their limit or repeat a requested URL")
		}
		for _, previous := range via {
			if previous.URL.String() == next.URL.String() {
				return failure("updates_network_failed", "update redirects exceed their limit or repeat a requested URL")
			}
		}
		return nil
	}}
}

func get(ctx context.Context, client *http.Client, config *Config, source string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Sailry/"+config.Version)
	return client.Do(request)
}

// transferFailure names a failed request: the caller's cancellation, a
// refused redirect, or the network.
func transferFailure(ctx context.Context, err error, detail string) *Failure {
	if errors.Is(ctx.Err(), context.Canceled) {
		return cancelled()
	}
	var refused *Failure
	if errors.As(err, &refused) {
		return refused
	}
	// Network errors may include a signed URL or proxy credentials. Keep
	// only the cause category in the quiet check log and manual check UI.
	var dns *net.DNSError
	var network net.Error
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &dns):
		detail += " (DNS lookup failed)"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		detail += " (timeout)"
	case errors.As(err, &cert):
		detail += " (TLS verification failed)"
	case errors.Is(err, syscall.ECONNREFUSED):
		detail += " (connection refused)"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETDOWN):
		detail += " (network unreachable)"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		detail += " (connection interrupted)"
	}
	return failure("updates_network_failed", detail)
}

// check asks the source for the newest signed release this build accepts.
// It returns nil when the build is current.
func check(ctx context.Context, client *http.Client, config *Config) (*Selection, error) {
	releases, err := list(ctx, client, config)
	if err != nil {
		return nil, err
	}
	var combined candidate
	for _, release := range releases {
		data, err := body(ctx, client, config, release.catalog, maxManifest)
		if err != nil {
			return nil, err
		}
		if err := release.authenticate(data, config); err != nil {
			return nil, err
		}
		found, err := config.candidate(data)
		if err != nil {
			return nil, err
		}
		if found.selection != nil {
			found.selection.Notes = release.notes
			combined.selection = prefer(combined.selection, found.selection)
		}
		combined.hasRelease = combined.hasRelease || found.hasRelease
		combined.hasTarget = combined.hasTarget || found.hasTarget
		combined.incompatible = combined.incompatible || found.incompatible
		if combined.selection != nil {
			break
		}
	}
	if config.Required != "" && combined.selection == nil && !combined.incompatible {
		return nil, failure("compatibility_update_unavailable", "the requested Desktop version has no compatible signed release")
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, cancelled()
	}
	return finish(combined)
}

// A refused metadata request reached a configured source. Do not expose
// query strings or arbitrary server content in the diagnostic.
func metadataFailure(response *http.Response) *Failure {
	code := response.StatusCode
	key := "updates_check_failed"
	detail := response.Request.URL.Hostname() + " returned HTTP " + strconv.Itoa(code) + " for update metadata"
	limited := response.Header.Get("X-RateLimit-Remaining") == "0" || response.Header.Get("Retry-After") != ""
	switch {
	case code == http.StatusTooManyRequests || (code == http.StatusForbidden && limited):
		key = "updates_rate_limited"
		if seconds, err := strconv.ParseUint(response.Header.Get("Retry-After"), 10, 32); err == nil {
			detail += ". Retry after " + strconv.FormatUint(seconds, 10) + " seconds"
		} else if reset, err := strconv.ParseInt(response.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && reset > 0 {
			detail += ". Rate limit resets at " + time.Unix(reset, 0).UTC().Format(time.RFC3339)
		}
	case code == http.StatusForbidden || code == http.StatusUnauthorized:
		key = "updates_access_denied"
	}
	return failure(key, detail)
}

func body(ctx context.Context, client *http.Client, config *Config, source string, limit int64) ([]byte, error) {
	if err := config.validateURL(source); err != nil {
		return nil, err
	}
	request, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	response, err := get(request, client, config, source)
	if err != nil {
		return nil, transferFailure(ctx, err, "the update metadata request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, metadataFailure(response)
	}
	if response.ContentLength > limit {
		return nil, invalid("update metadata exceeds its size limit")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, transferFailure(ctx, err, "the update metadata transfer was interrupted")
	}
	if int64(len(data)) > limit {
		return nil, invalid("update metadata exceeds its size limit")
	}
	return data, nil
}

var githubDownloads = regexp.MustCompile(`^https://github[.]com/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+/releases/download$`)

func selectMirrors(allowed, selected []string) []string {
	var hosts []string
	for _, host := range selected {
		if slices.Contains(allowed, host) && packageComponent(host) && !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// Only public, versioned GitHub ZIPs are eligible. Never forward a query,
// nonstandard path, feed, or signed URL to another host.
func mirrorable(base string, release Release) bool {
	return githubDownloads.MatchString(base) && packageComponent(release.Name) &&
		packageComponent(release.Version) && release.URL == base+"/v"+release.Version+"/"+release.Name
}

// download stages the selected archive under root, verifies it against the
// signed catalog and the publisher's keys, and extracts it for validation.
func download(ctx context.Context, client *http.Client, config *Config, selection *Selection, root string, progress func(Progress), mirrors ...string) (result *staged, err error) {
	if err := config.revalidate(selection); err != nil {
		return nil, err
	}
	if mirrorable(config.Downloads, selection.Release) {
		for _, host := range mirrors {
			if ctx.Err() != nil {
				return nil, cancelled()
			}
			// Each attempt owns its temporary directory and progress. The
			// signed selection stays untouched through verification and install.
			result, err = downloadAt(ctx, client, config, selection, root, progress, host)
			if err == nil {
				return result, nil
			}
			switch asFailure(err).Key {
			case "updates_network_failed", "updates_package_invalid", "updates_digest_invalid":
			default:
				return nil, err
			}
		}
	}
	if ctx.Err() != nil {
		return nil, cancelled()
	}
	return downloadAt(ctx, client, config, selection, root, progress, "")
}

func downloadAt(ctx context.Context, client *http.Client, config *Config, selection *Selection, root string, progress func(Progress), mirror string) (result *staged, err error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, ioFailure(err)
	}
	directory, err := os.MkdirTemp(root, "download-")
	if err != nil {
		return nil, ioFailure(err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(directory)
		}
	}()
	release := selection.Release
	archive := filepath.Join(directory, release.Name)
	destination, err := os.OpenFile(archive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, ioFailure(err)
	}
	defer destination.Close()
	progress(Progress{Total: release.Size})
	request, stop := context.WithTimeout(ctx, 30*time.Minute)
	defer stop()
	address := release.URL
	var idle *time.Timer
	if mirror != "" {
		address = "https://" + mirror + "/" + address
		// A stalled mirror must not block the next route for the entire download timeout.
		idle = time.AfterFunc(20*time.Second, stop)
		defer idle.Stop()
	}
	source, err := http.NewRequestWithContext(request, http.MethodGet, address, nil)
	if err != nil {
		return nil, invalid("invalid update URL")
	}
	source.Header.Set("User-Agent", "Sailry/"+config.Version)
	source.Header.Set("Accept-Encoding", "identity")
	response, err := client.Do(source)
	if err != nil {
		return nil, transferFailure(ctx, err, "the update asset request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, failure("updates_network_failed", "the update asset server rejected the request")
	}
	if response.ContentLength >= 0 && uint64(response.ContentLength) != release.Size {
		return nil, failure("updates_package_invalid", "the update asset length differs from signed metadata")
	}
	var copied uint64
	last := time.Now()
	buffer := make([]byte, 64*1024)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			if idle != nil {
				idle.Reset(30 * time.Second)
			}
			copied += uint64(n)
			if copied > release.Size {
				return nil, failure("updates_package_invalid", "the update asset exceeds its signed size")
			}
			if _, err := destination.Write(buffer[:n]); err != nil {
				return nil, ioFailure(err)
			}
			if copied == release.Size || time.Since(last) >= 75*time.Millisecond {
				progress(Progress{Copied: copied, Total: release.Size})
				last = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, transferFailure(ctx, readErr, "the update asset transfer was interrupted")
		}
	}
	if copied != release.Size {
		return nil, failure("updates_package_invalid", "the update asset is incomplete")
	}
	if err := destination.Sync(); err != nil {
		return nil, ioFailure(err)
	}
	if err := destination.Close(); err != nil {
		return nil, ioFailure(err)
	}
	if ctx.Err() != nil {
		return nil, cancelled()
	}
	progress(Progress{Copied: copied, Total: release.Size, Verifying: true})
	// Cancellation waits for this read-only tail to end.
	if err := verifyArchive(archive, release, config.Keys); err != nil {
		return nil, err
	}
	contents := filepath.Join(directory, "contents")
	if err := os.Mkdir(contents, 0o700); err != nil {
		return nil, ioFailure(err)
	}
	if _, err := config.extract(archive, release, contents); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, cancelled()
	}
	return &staged{directory: directory, archive: archive, selection: selection}, nil
}
