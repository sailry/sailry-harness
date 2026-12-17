package plugins

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sailry/sailry-harness/internal/node/web"
	"golang.org/x/net/idna"
)

// ValidateInstallURL checks the user-supplied HTTPS address without resolving it.
// DNS answers are checked on the actual connection, including on redirects.
func ValidateInstallURL(raw string) bool {
	if raw == "" || len(raw) > 8192 || strings.ContainsAny(raw, "#\\") || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		return publicInstallAddress(ip)
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || strings.HasPrefix(u.Host, "[") {
		return false
	}
	ascii = strings.TrimSuffix(strings.ToLower(ascii), ".")
	last := ascii[strings.LastIndexByte(ascii, '.')+1:]
	// Exclude local search names and abbreviated, octal and hex IPv4 forms.
	return len(ascii) <= 253 && strings.Contains(ascii, ".") && !strings.Contains(ascii, "..") &&
		!strings.HasPrefix(ascii, ".") && strings.Trim(last, "0123456789") != "" && !strings.HasPrefix(last, "0x") &&
		last != "localhost" && last != "local" && last != "internal"
}

// Exclude reserved, shared and transition networks in addition to private IPs.
// Literal IPs must be public even when the system uses a Fake-IP proxy.
var installReserved = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicInstallAddress(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, block := range installReserved {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

// DownloadInstallArchive streams an untrusted package to staging. The caller
// must discard partial output on failure and inspect it before installation.
// The returned source URL omits signed query parameters.
func DownloadInstallArchive(ctx context.Context, raw string, dst io.Writer) (string, error) {
	client := newInstallClient()
	defer client.CloseIdleConnections()
	return downloadInstallArchive(ctx, raw, dst, client, MaxPackageBytes)
}

// Use the public web transport for every hop, including system proxies and
// DNS placeholders returned for public hosts by transparent proxies.
func newInstallClient() *http.Client {
	client := web.NewPublicHTTPSClient(2*time.Minute, 5)
	check := client.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		next.Header.Del("Referer")
		if !ValidateInstallURL(next.URL.String()) {
			return http.ErrUseLastResponse
		}
		return check(next, via)
	}
	return client
}

func downloadInstallArchive(ctx context.Context, raw string, dst io.Writer, client *http.Client, limit int64) (string, error) {
	if !ValidateInstallURL(raw) || dst == nil {
		return "", packageFault("invalid plugin download URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", packageFault("invalid plugin download URL")
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		// URL errors can include the entire signed URL.
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", packageFault("plugin download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return "", packageFault("plugin download failed or exceeds the size limit")
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, limit))
	if err == nil && n == limit {
		if extra, e := io.CopyN(io.Discard, resp.Body, 1); extra != 0 || e != io.EOF {
			return "", packageFault("plugin download exceeds the size limit")
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || n == 0 || resp.ContentLength >= 0 && resp.ContentLength != n {
		return "", packageFault("incomplete plugin download")
	}
	final := *resp.Request.URL
	final.RawQuery, final.ForceQuery = "", false
	return final.String(), nil
}
