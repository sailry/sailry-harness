package docviewer

import (
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestRegisterImmutableLifetime(t *testing.T) {
	s, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	client := http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	src := bytes.Repeat([]byte("document"), 128<<10)
	for i := range 40 {
		register := s.RegisterImmutable
		shared := i%2 == 0
		if !shared {
			register = s.Register
		}
		address, release := register("preview.pdf", src)
		s.mu.RLock()
		for _, doc := range s.docs {
			if (&doc.data[0] == &src[0]) != shared {
				t.Errorf("cycle %d: wrong document ownership", i)
			}
		}
		s.mu.RUnlock()
		req, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=4-67")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusPartialContent || !bytes.Equal(body, src[4:68]) {
			t.Fatalf("cycle %d: range response %d, %v", i, resp.StatusCode, err)
		}
		release()
		release()
		if len(s.docs) != 0 {
			t.Fatal("released document retained by server")
		}
		resp, err = client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("released URL returned %d", resp.StatusCode)
		}
	}
}

func BenchmarkDocumentRegistration(b *testing.B) {
	s := &Server{docs: make(map[string]servedDoc)}
	data := make([]byte, 8<<20)
	for _, shared := range []bool{false, true} {
		name, register := "copy", s.Register
		if shared {
			name, register = "immutable", s.RegisterImmutable
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, release := register("preview.pdf", data)
				release()
			}
			if len(s.docs) != 0 {
				b.Fatal("server retained preview bytes")
			}
		})
	}
}
