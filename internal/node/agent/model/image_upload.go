package model

import (
	"io"
	"net/http"
	"sync"
)

// Keep the small JSON template and the original files for retries. Every
// upload gets its own expansion so a retained HTTP request or response
// stream does not pin a second, base64-encoded copy of the files.
type imageRequest struct {
	template []byte
	images   responseImages
}

func (r imageRequest) expand() ([]byte, error) {
	// Never expand in place over a shared request template.
	return r.images.finish(r.template[:len(r.template):len(r.template)])
}

func (r imageRequest) open() (*imageUpload, error) {
	raw, err := r.expand()
	if err != nil {
		return nil, err
	}
	return &imageUpload{source: r, raw: raw}, nil
}

type imageUpload struct {
	source imageRequest
	mu     sync.Mutex
	raw    []byte
	offset int
}

func (u *imageUpload) Read(dst []byte) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.offset >= len(u.raw) {
		return 0, io.EOF
	}
	n := copy(dst, u.raw[u.offset:])
	u.offset += n
	if u.offset == len(u.raw) {
		u.raw = nil
	}
	return n, nil
}

func (u *imageUpload) Close() error {
	u.mu.Lock()
	u.raw = nil
	u.mu.Unlock()
	return nil
}

func (u *imageUpload) snapshot() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.raw
}

func (u *imageUpload) prepare(request *http.Request) *http.Request {
	request.ContentLength = int64(len(u.snapshot()))
	source := u.source
	request.GetBody = func() (io.ReadCloser, error) { return source.open() }
	return preparedRequestObservation{upload: u}.attach(request)
}
