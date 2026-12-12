package assets

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestMirroredModelRouting(t *testing.T) {
	const body = "verified"
	source := func(host string) []Download {
		return []Download{{
			File: File{Name: "model.bin", Size: uint64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))},
			URL:  &url.URL{Scheme: "https", Host: host, Path: "/model.bin"},
		}}
	}
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"fast mirror", []string{"mirror.invalid"}},
		{"rejected probe", []string{"primary.invalid"}},
		{"failed transfer", []string{"mirror.invalid", "primary.invalid"}},
		{"corrupt transfer", []string{"mirror.invalid", "primary.invalid"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gets []string
			client := Client(failingTransport(func(r *http.Request) (*http.Response, error) {
				mirror := r.URL.Host == "mirror.invalid"
				if r.Method == http.MethodHead {
					if tc.name == "rejected probe" {
						if mirror {
							return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
						}
					} else if !mirror {
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
				}
				gets = append(gets, r.URL.Host)
				data := body
				if mirror && tc.name == "failed transfer" {
					return nil, errors.New("fixture disconnected")
				}
				if mirror && tc.name == "corrupt transfer" {
					data = "bad-data"
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), ContentLength: int64(len(data))}, nil
			}))
			if err := PrepareMirrored(t.Context(), client, t.TempDir(), source("primary.invalid"), source("mirror.invalid"), func(Progress) {}); err != nil || !slices.Equal(gets, tc.want) {
				t.Fatalf("transfers %v, want %v, error %v", gets, tc.want, err)
			}
		})
	}
	mismatch := source("other.invalid")
	mismatch[0].File.SHA256 = strings.Repeat("0", 64)
	if err := PrepareMirrored(t.Context(), nil, t.TempDir(), source("primary.invalid"), mismatch, func(Progress) {}); !errors.Is(err, ErrInvalidAsset) {
		t.Fatalf("mismatched mirror accepted: %v", err)
	}
	t.Run("a faster mirror does not discard a resumable download", func(t *testing.T) {
		directory := t.TempDir()
		primary, alternate := source("primary.invalid"), source("mirror.invalid")
		notify := func(Progress) {}
		const tag = `"fixture"`
		disconnected := Client(failingTransport(func(*http.Request) (*http.Response, error) {
			body, writer := io.Pipe()
			go func() {
				_, _ = io.WriteString(writer, "ver")
				_ = writer.CloseWithError(io.ErrUnexpectedEOF)
			}()
			return &http.Response{StatusCode: 200, Body: body, ContentLength: 8, Header: http.Header{"Etag": {tag}}}, nil
		}))
		if err := Prepare(t.Context(), disconnected, directory, primary, notify); !errors.Is(err, ErrDownload) {
			t.Fatalf("expected an interrupted transfer, got %v", err)
		}
		// A failed attempt at both origins must not erase the saved prefix.
		offline := Client(failingTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}))
		if err := PrepareMirrored(t.Context(), offline, directory, primary, alternate, notify); !errors.Is(err, ErrDownload) {
			t.Fatalf("expected an offline transfer, got %v", err)
		}
		client := Client(failingTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodHead {
				if r.URL.Host == "primary.invalid" {
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
			}
			if r.URL.Host != "primary.invalid" || r.Header.Get("Range") != "bytes=3-" || r.Header.Get("If-Range") != tag {
				t.Fatalf("lost checkpoint: %s %v", r.URL.Host, r.Header)
			}
			return &http.Response{StatusCode: 206, Body: io.NopCloser(strings.NewReader("ified")), ContentLength: 5,
				Header: http.Header{"Etag": {tag}, "Content-Range": {"bytes 3-7/8"}}}, nil
		}))
		if err := PrepareMirrored(t.Context(), client, directory, primary, alternate, notify); err != nil {
			t.Fatal(err)
		}
		cached := Client(failingTransport(func(r *http.Request) (*http.Response, error) {
			t.Errorf("cached model triggered a %s request", r.Method)
			return nil, errors.New("unexpected request")
		}))
		if err := PrepareMirrored(t.Context(), cached, directory, primary, alternate, notify); err != nil {
			t.Fatal(err)
		}
	})
}
