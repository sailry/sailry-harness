package docviewer

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"io/fs"
	"sync"
	"time"
)

//go:embed bundle.zip
var bundleArchive []byte

// Keep only the index between bursts. A PDF font or a missing asset must
// never cause unrelated office renderers to be decompressed.
var bundleIndex = sync.OnceValue(func() *zip.Reader {
	reader, err := zip.NewReader(bytes.NewReader(bundleArchive), int64(len(bundleArchive)))
	if err != nil {
		return nil
	}
	entry, err := fs.Stat(reader, "index.html")
	if err != nil || entry.Size() == 0 {
		return nil
	}
	return reader
})

const bundleIdleTimeout = 30 * time.Second

var bundle bundleCache

type bundleCache struct {
	mu    sync.Mutex
	idle  *time.Timer
	files map[string][]byte
}

func (b *bundleCache) get(name string) ([]byte, bool) {
	index := bundleIndex()
	if index == nil {
		return nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.files[name]
	if !ok {
		var err error
		data, err = fs.ReadFile(index, name)
		if err != nil {
			return nil, false
		}
		if b.files == nil {
			b.files = make(map[string][]byte)
		}
		b.files[name] = data
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(bundleIdleTimeout, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.idle == timer {
			// In-flight responses still own their immutable slices.
			b.files = nil
			b.idle = nil
		}
	})
	b.idle = timer
	return data, true
}

// BundleReady checks the entry point without decompressing the archive.
func BundleReady() bool {
	return bundleIndex() != nil
}
