package docviewer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"path"
	"strings"
	"sync"
)

//go:embed bundle.tar.gz
var bundleArchive []byte

var (
	bundleOnce  sync.Once
	bundleFiles map[string][]byte
)

func loadBundle() map[string][]byte {
	bundleOnce.Do(func() {
		files := map[string][]byte{}
		if len(bundleArchive) == 0 {
			bundleFiles = files
			return
		}
		gz, err := gzip.NewReader(bytes.NewReader(bundleArchive))
		if err != nil {
			bundleFiles = files
			return
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err != nil {
				break
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
			name = strings.TrimPrefix(name, "/")
			if name == "" || name == "." || strings.HasPrefix(name, "..") {
				continue
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				continue
			}
			files[name] = data
		}
		bundleFiles = files
	})
	return bundleFiles
}

// BundleReady reports whether the embedded file-viewer web bundle is available
// without eagerly decompressing the archive into memory.
func BundleReady() bool {
	return len(bundleArchive) > 0
}
