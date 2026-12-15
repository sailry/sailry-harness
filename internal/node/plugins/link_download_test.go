package plugins

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestInstallLinkValidation(t *testing.T) {
	for _, raw := range []string{
		"https://downloads.example.org/plugin.zip?signature=a%2Bb&expires=1",
		"https://files.example.org:8443/download", "https://1.1.1.1/package",
		"https://[2606:4700:4700::1111]/plugin.zip",
	} {
		if !ValidateInstallURL(raw) {
			t.Errorf("rejected %q", raw)
		}
	}
	for _, raw := range []string{
		"http://example.org/plugin.zip", "file:///tmp/example.zip", "https://user:secret@example.org",
		"https://example.org#other", "https://example.org:", "https://example.org:0",
		"https://example.org:65536", "https://example.org/a b", "https://example.org/\n",
		"https://server", "https://host.lOcalhost.", "https://a.LOCAL", "https://metadata.google.internal",
		"https://127.1", "https://0177.0.0.1", "https://0x7f000001", "https://2130706433",
		"https://[::ffff:10.0.0.1]", "https://[fe80::1%25en0]", "https://[::1]",
		"https://192.168.0.4", "https://100.100.100.200", "https://169.254.169.254",
		"https://[64:ff9b::a00:1]", "https://[2002:c000:0204::]", "https://[fd00:ec2::254]",
	} {
		if ValidateInstallURL(raw) {
			t.Errorf("accepted %q", raw)
		}
	}
	// A valid hostname may resolve to any of these when a new socket opens.
	for _, peer := range []string{"127.0.0.1:443", "[::ffff:172.16.0.1]:443", "169.254.169.254:443", "[::1]:443", "unresolved.test:443"} {
		if checkInstallPeer("tcp", peer, nil) == nil {
			t.Errorf("accepted peer %q", peer)
		}
	}
}

func TestInstallLinkRedirects(t *testing.T) {
	for _, target := range []string{"https://cdn.example.org/file.zip?token=private", "http://example.org/file", "https://localhost/file", "https://127.0.0.1", "https://user:private@cdn.example.org"} {
		calls := 0
		ok := strings.HasPrefix(target, "https://cdn.")
		rt := scriptHTTPTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return &http.Response{Request: req, StatusCode: 302, Header: http.Header{"Location": {target}}, Body: http.NoBody}, nil
			}
			if !ok || req.Header.Get("Referer") != "" || req.URL.String() != target {
				t.Fatal("unexpected redirect or leaked source URL")
			}
			return &http.Response{Request: req, StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader("data"))}, nil
		})
		var w strings.Builder
		final, err := downloadInstallArchive(t.Context(), "https://example.org/file?key=private", &w, rt, 4)
		if ok {
			if err != nil || final != "https://cdn.example.org/file.zip" || w.String() != "data" || calls != 2 {
				t.Fatal("valid redirect failed")
			}
		} else if err == nil || final != "" || calls != 1 || w.Len() != 0 || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe redirect")
		}
	}
}

func TestInstallLinkDownloadLimits(t *testing.T) {
	for _, fixture := range []struct {
		size   int64
		body   string
		status int
	}{
		{-1, "12345", 200}, {5, "12345", 200}, {4, "123", 200}, {-1, "", 200}, {4, "1234", 206}, {4, "1234", 404},
	} {
		rt := scriptHTTPTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{Request: req, StatusCode: fixture.status, ContentLength: fixture.size, Body: io.NopCloser(strings.NewReader(fixture.body))}, nil
		})
		var dst strings.Builder
		if _, err := downloadInstallArchive(t.Context(), "https://example.org/", &dst, rt, 4); err == nil || dst.Len() > 4 {
			t.Fatalf("package accepted or exceeded cap: %+v", fixture)
		}
	}
	raw := "https://example.org/download?token=private"
	rt := scriptHTTPTransport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New(req.URL.String())
	})
	if _, err := downloadInstallArchive(t.Context(), raw, io.Discard, rt, 4); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("transport error exposed a query")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := DownloadInstallArchive(ctx, raw, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled transfer returned %v", err)
	}
}
