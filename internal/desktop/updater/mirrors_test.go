package updater

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"testing"
)

type mirrorTransport func(*http.Request) (*http.Response, error)

func (f mirrorTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMirrorDownload(t *testing.T) {
	unsignedBundles(t)
	feed := newFeed(t)
	feed.publish(fixtureRelease{version: "1.2.3"})
	config := feed.config(Stable, "1.0.0")
	config.Downloads = "https://github.com/org/repo/releases/download"
	releases, err := config.parse(feed.files["/download/v1.2.3/update-v1.json"])
	if err != nil {
		t.Fatal(err)
	}
	entry := releases[0]
	data := feed.files["/download/v1.2.3/"+entry.Name]
	entry.URL = config.Downloads + "/v1.2.3/" + entry.Name
	selection, err := config.selectRelease(signCatalog(t, payload{Releases: []Release{entry}}, feed.private))
	if err != nil || selection == nil {
		t.Fatalf("selection: %v", err)
	}
	for _, address := range []string{entry.URL + "?token=private", "https://other.example/file.zip", config.Downloads + "/v1.2.4/" + entry.Name} {
		other := entry
		other.URL = address
		if mirrorable(config.Downloads, other) {
			t.Fatal("unexpected mirror URL")
		}
	}
	allowed := []string{"slow.example", "bad.example", "good.example"}
	selected := selectMirrors(allowed, []string{"unknown.invalid", "bad.example", "slow.example", "bad.example", "good.example"})
	if !slices.Equal(selected, []string{"bad.example", "slow.example", "good.example"}) {
		t.Fatal(selected)
	}
	for _, tt := range []struct {
		name    string
		mirrors []string
		want    []string
	}{
		{"mirror", selected, selected},
		{"origin", selected[:2], []string{"bad.example", "slow.example", "github.com"}},
		{"direct", nil, []string{"github.com"}},
		{"cancel", selected, []string{"bad.example"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var seen []string
			client := &http.Client{Transport: mirrorTransport(func(r *http.Request) (*http.Response, error) {
				host := r.URL.Host
				seen = append(seen, host)
				expected := entry.URL
				if host != "github.com" {
					expected = "https://" + host + "/" + entry.URL
				}
				if r.URL.String() != expected {
					t.Fatal(r.URL)
				}
				status, body := 200, data
				if host == "bad.example" {
					body = make([]byte, len(data))
				}
				if host == "slow.example" {
					status = 503
				}
				if tt.name == "cancel" {
					cancel()
					return nil, context.Canceled
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
			})}
			staged, err := download(ctx, client, &config, selection, t.TempDir(), func(Progress) {}, tt.mirrors...)
			if tt.name == "cancel" {
				if err == nil || asFailure(err).Key != "updates_cancelled" {
					t.Fatalf("cancel: %v", err)
				}
			} else if err != nil || staged == nil || staged.selection.Release != entry {
				t.Fatalf("download: %v", err)
			}
			if !slices.Equal(seen, tt.want) {
				t.Fatalf("routes: %v", seen)
			}
		})
	}
}
