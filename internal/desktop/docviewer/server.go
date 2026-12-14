package docviewer

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

const viewerCSP = "default-src 'self' blob: data:; script-src 'self' 'unsafe-eval' 'wasm-unsafe-eval' blob:; worker-src 'self' blob:; style-src 'self' 'unsafe-inline' blob:; img-src 'self' data: blob:; font-src 'self' data: blob:; connect-src 'self' blob: data:; form-action 'none'; object-src 'none'; base-uri 'self'"

type servedDoc struct {
	name    string
	data    []byte
	modTime time.Time
}

// Server serves the embedded file-viewer bundle and registered in-memory
// document bytes over a loopback-only HTTP server with an unguessable token.
type Server struct {
	listener net.Listener
	server   *http.Server
	baseURL  string
	token    string

	mu   sync.RWMutex
	docs map[string]servedDoc
}

// Start starts a loopback-only HTTP server for the embedded document viewer.
func Start() (*Server, error) {
	if !BundleReady() {
		return nil, fmt.Errorf("docviewer bundle is unavailable")
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	token := hex.EncodeToString(raw[:])
	s := &Server{
		listener: ln,
		baseURL:  "http://" + ln.Addr().String() + "/" + token,
		token:    token,
		docs:     map[string]servedDoc{},
	}
	s.server = &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.server.Serve(ln)
	}()
	return s, nil
}

// Close shuts down the loopback server and drops all registered documents.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	clear(s.docs)
	s.mu.Unlock()
	return s.server.Close()
}

// AllowedOrigin reports whether rawURL is allowed to load inside a document
// viewer WebView: only the viewer's own loopback /viewer/ prefix, about:blank,
// or blob URLs originating from the viewer's own loopback address.
func (s *Server) AllowedOrigin(rawURL string) bool {
	if rawURL == "about:blank" {
		return true
	}
	if s == nil || s.baseURL == "" || s.listener == nil {
		return false
	}
	addr := s.listener.Addr().String()
	if strings.HasPrefix(rawURL, "blob:http://"+addr+"/") {
		return true
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" || u.Host != addr {
		return false
	}
	clean := path.Clean(u.Path)
	return clean == "/"+s.token+"/viewer" || strings.HasPrefix(clean, "/"+s.token+"/viewer/")
}

// Register exposes a cloned copy of data under a unique, unguessable loopback URL until release is called.
func (s *Server) Register(name string, data []byte) (docURL string, release func()) {
	return s.RegisterImmutable(name, bytes.Clone(data))
}

// RegisterImmutable shares an application-owned, immutable document with the
// viewer until release. In-flight requests may still read it after release.
// Use Register for caller-owned buffers that might be reused.
func (s *Server) RegisterImmutable(name string, data []byte) (docURL string, release func()) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(fmt.Errorf("docviewer: crypto/rand failed: %w", err))
	}
	key := hex.EncodeToString(raw[:])
	baseName := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if baseName == "" || baseName == "." || baseName == ".." || baseName == "/" {
		baseName = "document"
	}
	s.mu.Lock()
	s.docs[key] = servedDoc{name: baseName, data: data, modTime: time.Now()}
	s.mu.Unlock()
	docURL = s.baseURL + "/doc/" + key + "/" + url.PathEscape(baseName)
	var once sync.Once
	release = func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.docs, key)
			s.mu.Unlock()
		})
	}
	return docURL, release
}

// ViewerURL constructs the viewer entry URL for a registered document.
func (s *Server) ViewerURL(docURL, name, themeName, locale, bg, themeJSON string) string {
	q := url.Values{}
	q.Set("file", docURL)
	q.Set("name", name)
	if themeName != "" {
		q.Set("theme", themeName)
	}
	if locale != "" {
		q.Set("locale", locale)
	}
	if bg != "" {
		q.Set("bg", bg)
	}
	if themeJSON != "" {
		q.Set("tokens", themeJSON)
	}
	return s.baseURL + "/viewer/index.html?" + q.Encode()
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.listener.Addr().String() {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	prefix := "/" + s.token + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")

	switch {
	case strings.HasPrefix(rest, "viewer/"):
		s.serveAsset(w, r, strings.TrimPrefix(rest, "viewer/"))
	case strings.HasPrefix(rest, "doc/"):
		s.serveDocument(w, r, strings.TrimPrefix(rest, "doc/"))
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request, rel string) {
	clean := path.Clean(rel)
	clean = strings.TrimPrefix(clean, "/")
	if strings.HasPrefix(clean, "..") {
		http.NotFound(w, r)
		return
	}
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	data, ok := bundle.get(clean)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if ct := assetContentType(clean); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if clean == "index.html" {
		w.Header().Set("Content-Security-Policy", viewerCSP)
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, path.Base(clean), time.Time{}, bytes.NewReader(data))
}

func (s *Server) serveDocument(w http.ResponseWriter, r *http.Request, rest string) {
	key, reqName, hasName := strings.Cut(rest, "/")
	if key == "" || !hasName {
		http.NotFound(w, r)
		return
	}
	s.mu.RLock()
	doc, ok := s.docs[key]
	s.mu.RUnlock()
	if !ok || reqName != doc.name {
		http.NotFound(w, r)
		return
	}
	if ct := mime.TypeByExtension(strings.ToLower(path.Ext(doc.name))); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, doc.name, doc.modTime, bytes.NewReader(doc.data))
}

func assetContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".bcmap", ".cmap", ".pfb":
		return "application/octet-stream"
	default:
		return mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	}
}
