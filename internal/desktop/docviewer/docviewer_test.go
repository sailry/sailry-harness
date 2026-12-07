package docviewer

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBundleReadyAndServer(t *testing.T) {
	if !BundleReady() {
		t.Fatal("BundleReady() = false, expected embedded index.html in bundle.tar.gz")
	}
	srv, err := Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	payload := []byte("%PDF-1.4\nhello world document payload")
	docURL, release := srv.Register("report.pdf", payload)
	docURL2, release2 := srv.Register("report.pdf", payload)
	defer release2()
	if docURL == docURL2 || strings.Contains(docURL, "/doc/d1/") {
		t.Fatalf("Register must use random non-sequential doc keys: %q vs %q", docURL, docURL2)
	}
	viewerURL := srv.ViewerURL(docURL, "report.pdf", "dark", "zh-CN", "#111111", `{"background":"#111111ff"}`)

	addr := srv.listener.Addr().String()
	if !srv.AllowedOrigin(viewerURL) || !srv.AllowedOrigin("about:blank") || !srv.AllowedOrigin("blob:http://"+addr+"/abc") {
		t.Fatalf("AllowedOrigin rejected valid viewer/blob URL: %q", viewerURL)
	}
	if srv.AllowedOrigin(docURL) || srv.AllowedOrigin(srv.baseURL+"/viewer/%2e%2e/doc/x/y") || srv.AllowedOrigin("blob:https://evil.example/abc") || srv.AllowedOrigin("https://example.com/") || srv.AllowedOrigin("http://127.0.0.1:80/wrong") {
		t.Fatal("AllowedOrigin accepted untrusted or direct /doc/ URL")
	}

	// Non-ASCII / space / # filename round-trip
	specialURL, releaseSpecial := srv.Register("2026 年度报告 #1.pdf", payload)
	defer releaseSpecial()
	specialResp, err := http.Get(specialURL)
	if err != nil {
		t.Fatalf("GET special filename doc: %v", err)
	}
	specialBody, _ := io.ReadAll(specialResp.Body)
	specialResp.Body.Close()
	if specialResp.StatusCode != http.StatusOK || !bytes.Equal(specialBody, payload) {
		t.Fatalf("special filename doc: status=%d len=%d", specialResp.StatusCode, len(specialBody))
	}

	resp, err := http.Get(viewerURL)
	if err != nil {
		t.Fatalf("GET viewer: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "viewer") {
		t.Fatalf("viewer response: status=%d body=%q", resp.StatusCode, string(body))
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("missing CSP on viewer index: %q", csp)
	}
	if idx := strings.Index(csp, "script-src "); idx >= 0 {
		scriptSrc := csp[idx:]
		if end := strings.IndexByte(scriptSrc, ';'); end >= 0 {
			scriptSrc = scriptSrc[:end]
		}
		if strings.Contains(scriptSrc, "'unsafe-inline'") {
			t.Fatalf("viewer script-src must not allow unsafe-inline: %q", scriptSrc)
		}
	} else {
		t.Fatalf("viewer CSP missing script-src: %q", csp)
	}

	bootResp, err := http.Get(srv.baseURL + "/viewer/boot.js")
	if err != nil {
		t.Fatalf("GET /viewer/boot.js: %v", err)
	}
	bootBody, _ := io.ReadAll(bootResp.Body)
	bootResp.Body.Close()
	if bootResp.StatusCode != http.StatusOK || !strings.Contains(bootResp.Header.Get("Content-Type"), "text/javascript") || len(bootBody) == 0 {
		t.Fatalf("boot.js response: status=%d ct=%q len=%d", bootResp.StatusCode, bootResp.Header.Get("Content-Type"), len(bootBody))
	}

	// Document GET + Range request
	docResp, err := http.Get(docURL)
	if err != nil {
		t.Fatalf("GET doc: %v", err)
	}
	got, _ := io.ReadAll(docResp.Body)
	docResp.Body.Close()
	if docResp.StatusCode != http.StatusOK || !bytes.Equal(got, payload) {
		t.Fatalf("doc response: status=%d len=%d", docResp.StatusCode, len(got))
	}
	if cd := docResp.Header.Get("Content-Disposition"); cd != "attachment" {
		t.Fatalf("doc Content-Disposition=%q, want attachment", cd)
	}
	if csp := docResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("doc CSP=%q, want sandbox", csp)
	}

	// Wrong filename for valid doc key must 404
	wrongNameURL := strings.Replace(docURL, "report.pdf", "other.pdf", 1)
	wrongNameResp, err := http.Get(wrongNameURL)
	if err != nil {
		t.Fatalf("GET wrong doc name: %v", err)
	}
	wrongNameResp.Body.Close()
	if wrongNameResp.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong doc name status=%d, want 404", wrongNameResp.StatusCode)
	}

	// Wrong Host header must 403
	hostReq, _ := http.NewRequest(http.MethodGet, viewerURL, nil)
	hostReq.Host = "evil.example"
	hostResp, err := http.DefaultClient.Do(hostReq)
	if err != nil {
		t.Fatalf("GET wrong host: %v", err)
	}
	hostResp.Body.Close()
	if hostResp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong host status=%d, want 403", hostResp.StatusCode)
	}

	// Asset path traversal must 404 (not serve index.html)
	travResp, err := http.Get(srv.baseURL + "/viewer/%2e%2e/secret")
	if err != nil {
		t.Fatalf("GET traversal: %v", err)
	}
	travResp.Body.Close()
	if travResp.StatusCode != http.StatusNotFound {
		t.Fatalf("traversal status=%d, want 404", travResp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, docURL, nil)
	req.Header.Set("Range", "bytes=0-7")
	rangeResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Range GET doc: %v", err)
	}
	part, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || string(part) != "%PDF-1.4" {
		t.Fatalf("range response: status=%d part=%q", rangeResp.StatusCode, string(part))
	}

	// Wrong token returns 404
	badURL := strings.Replace(docURL, "/"+srv.token+"/", "/deadbeef/", 1)
	badResp, err := http.Get(badURL)
	if err != nil {
		t.Fatalf("GET bad token: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong token status=%d, want 404", badResp.StatusCode)
	}

	// After release, doc returns 404
	release()
	goneResp, err := http.Get(docURL)
	if err != nil {
		t.Fatalf("GET released doc: %v", err)
	}
	goneResp.Body.Close()
	if goneResp.StatusCode != http.StatusNotFound {
		t.Fatalf("released doc status=%d, want 404", goneResp.StatusCode)
	}
}
