//go:build darwin && integration

package live

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// DocumentProbe drives the production preview views with a minimal frame
// host. No Node, user project or saved session participates in the test.
func DocumentProbe(ctx context.Context, done func(error)) {
	// The parent cannot inspect the sandboxed DOM. Have each fixture answer
	// a probe only after its expected content is in the document.
	const check = `addEventListener("message", e => {
		if (e.source === parent && e.data === "probe" && document.body.innerText.includes("Preview"))
			parent.postMessage({rendered:true},"*")
	})`
	pdf := probePDF()
	src := richDocumentSource{id: "pdf", name: "fixture.pdf", digest: richDocumentDigest(pdf), data: pdf, immutable: true}
	html := documentSource{page: "html", content: protocol.ArtifactContent{
		Html: "<!doctype html><body style='background:#339966'><p>Preview HTML</p>" + strings.Repeat("<p>A line</p>", 1024) + "<script>" + check + "</script></body>",
	}}
	artifact := documentSource{viewID: "artifact", content: protocol.ArtifactContent{
		Artifact: protocol.ArtifactSummary{Kind: protocol.ArtifactKindDocument, Revision: 1}, Html: "<h1>Preview artifact</h1>",
		View: &protocol.ArtifactViewContent{
			Template: "<!doctype html><html><head></head><body></body></html>",
			Scripts:  []string{"window.sailryDocument={mount(d){document.body.innerHTML=d.html;document.body.style.background='#ff9911';" + check + "}}"},
		},
	}}
	p := &documentProbe{Runtime: &Runtime{ctx: ctx, App: &shell.App{Panel: &panel.State{}}}}
	// Keep this inactive window away from the center, where other test
	// windows can fully cover it and suspend drawing and WebKit timers.
	w := mygo.NewWindow(mygo.WindowOptions{Title: "Sailry document probe", Hidden: true, X: 28, Y: 48, Width: 560, Height: 680, Content: ui.View(func(c *ui.Context) {
		// Drain only work owned by this probe and sweep after the build, as
		// Runtime.afterFrame does. Do not wake the UI to help a close succeed.
		p.mu.Lock()
		queue := p.queue
		p.queue = nil
		p.mu.Unlock()
		for _, f := range queue {
			f(c)
		}
		ok := true
		switch p.mode {
		case "html":
			ok = p.documentView(c, html)
		case "artifact":
			ok = p.documentView(c, artifact)
		case "pdf":
			ok = p.richDocumentView(c, src)
		default:
			ui.Row(c).Grow(1)
		}
		p.documentFrame()
		if p.closedFrame != nil {
			if len(p.browser.documents)+len(p.browser.docViews) != 0 || p.browser.docServer != nil {
				p.failure = fmt.Errorf("first close frame retained document resources")
			}
			close(p.closedFrame)
			p.closedFrame = nil
		}
		if !ok {
			p.failure = fmt.Errorf("%s preview unavailable", p.mode)
		}
	})})
	p.invalidate = w.Invalidate
	p.SetWebViewWindow(w)
	w.ShowInactive()
	go func() {
		err := p.run()
		mygo.RunOnMain(func() {
			p.closeDocuments()
			w.Close()
			done(err)
		})
	}()
}

type documentProbe struct {
	*Runtime
	mode        string
	failure     error
	closedFrame chan struct{}
}

type probeView struct {
	view                 *mygo.WebView
	listener             string
	active, queued, keys int
	failed               error
}

func (p *documentProbe) show(mode string) {
	browserMain(p.ctx, func() bool { p.mode = mode; p.wake(); return true })
}

func (p *documentProbe) closePreview() error {
	frame := make(chan struct{})
	browserMain(p.ctx, func() bool { p.mode = ""; p.closedFrame = frame; p.wake(); return true })
	select {
	case <-frame:
		return p.inspect().failed
	case <-time.After(5 * time.Second):
		return fmt.Errorf("no frame after closing the preview")
	case <-p.ctx.Done():
		return p.ctx.Err()
	}
}

// Inspect without invalidating the window.
func (p *documentProbe) inspect() probeView {
	state, ran := browserMain(p.ctx, func() probeView {
		b := p.browser
		s := probeView{active: len(b.documents) + len(b.docViews), keys: len(b.docDigests) + len(b.docFailed), failed: p.failure}
		p.mu.Lock()
		s.queued = len(p.queue)
		p.mu.Unlock()
		if d := b.documents[p.mode]; d != nil {
			s.view = d.view
		}
		if d := b.docViews[p.mode]; d != nil {
			s.view = d.view
			if u, err := url.Parse(d.viewerURL); err != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
				s.failed = fmt.Errorf("invalid viewer endpoint")
			} else {
				s.listener = u.Host
			}
		}
		if len(b.docViews) == 0 && b.docServer != nil {
			s.failed = fmt.Errorf("server remains after last rich document")
		}
		if s.active > 1 {
			s.failed = fmt.Errorf("unexpected simultaneous previews: %d", s.active)
		}
		return s
	})
	if !ran {
		return probeView{failed: p.ctx.Err()}
	}
	return state
}

func (p *documentProbe) ready(mode string) (probeView, error) {
	start := time.Now()
	p.show(mode)
	script := `const f = document.querySelector('iframe');
	if (!f || f.contentDocument !== null || document.readyState !== 'complete') return false;
	if (!window.checking) {
		window.checking = true;
		addEventListener("message", e => {
			if (e.source === f.contentWindow && e.data?.rendered === true) window.rendered = true
		})
	}
	f.contentWindow.postMessage("probe","*");
	return window.rendered === true`
	if mode == "pdf" {
		script = `return Array.from(document.querySelectorAll('canvas')).some(c=>{
			if(c.width<=250 || c.height<=300) return false;
			const pixel = c.getContext('2d').getImageData(c.width/4,c.height/4,1,1).data;
			return pixel[2] > 155 && pixel[0] < 100 && pixel[3] === 255;
		})`
	}
	for time.Since(start) < 10*time.Second && browserSleep(p.ctx, 20*time.Millisecond) {
		state := p.inspect()
		if state.failed != nil {
			return state, state.failed
		}
		if state.view == nil {
			continue
		}
		page := state.view.Page()
		if ready, err := page.EvalContext(p.ctx, script); err == nil && ready == true && !page.IsLoading() {
			fmt.Printf("%s=%dms ", mode, time.Since(start).Milliseconds())
			return state, nil
		}
	}
	state := p.inspect()
	if state.view == nil {
		return state, fmt.Errorf("%s view missing, %d active, %d queued", mode, state.active, state.queued)
	}
	text, err := state.view.Page().EvalContext(p.ctx, `return JSON.stringify({
		path:location.pathname.split("/").pop(), ready:document.readyState, visibility:document.visibilityState,
		size:[innerWidth,innerHeight], viewer:!!window.sailryDocViewer, nodes:document.querySelectorAll("*").length,
		canvases:[...document.querySelectorAll("canvas")].map(c=>[c.width,c.height]),
		assets:performance.getEntriesByType("resource").map(e=>e.name.split("/").pop()),
		text:document.body?.innerText.slice(0,200)
	})`)
	return state, fmt.Errorf("%s preview did not load: %v (%v)", mode, text, err)
}

func (p *documentProbe) sample(label string) error {
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	rss, err := exec.CommandContext(p.ctx, "/bin/ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return err
	}
	s := p.inspect()
	fmt.Printf("%s hostRSSKiB=%s heapKiB=%d goroutines=%d active=%d cachedKeys=%d queue=%d\n", label, strings.TrimSpace(string(rss)), mem.HeapAlloc>>10, runtime.NumGoroutine(), s.active, s.keys, s.queued)
	if s.failed != nil {
		return s.failed
	}
	if s.active+s.keys+s.queued != 0 {
		return fmt.Errorf("%s retained preview state", label)
	}
	return nil
}

func (p *documentProbe) run() error {
	time.Sleep(400 * time.Millisecond)
	if err := p.sample("initial"); err != nil {
		return err
	}
	modes := []string{"html", "pdf", "artifact"}
	for round := 1; round <= 15; round++ {
		fmt.Printf("round=%d ", round)
		var views []probeView
		for _, mode := range modes {
			s, err := p.ready(mode)
			if err != nil {
				return err
			}
			views = append(views, s)
		}
		if err := p.closePreview(); err != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond)
		for i, s := range views {
			if !s.view.IsDestroyed() {
				return fmt.Errorf("round %d retained the %s WebView", round, modes[i])
			}
			if s.listener != "" {
				if conn, err := net.DialTimeout("tcp", s.listener, time.Second); err == nil {
					conn.Close()
					return fmt.Errorf("PDF listener remains open")
				}
			}
		}
		if err := p.sample("closed"); err != nil {
			return err
		}
	}
	// Interrupt loads rather than waiting for the pages to finish.
	for round := 1; round <= 4; round++ {
		start := time.Now()
		for range 12 {
			for _, mode := range modes {
				p.show(mode)
				time.Sleep(28 * time.Millisecond)
			}
		}
		if err := p.closePreview(); err != nil {
			return err
		}
		time.Sleep(500 * time.Millisecond)
		if err := p.sample(fmt.Sprintf("burst=%d elapsed=%s", round, time.Since(start))); err != nil {
			return err
		}
	}
	time.Sleep(2500 * time.Millisecond)
	return p.sample("settled")
}

// A blue rectangle on a single PDF page with a text layer.
func probePDF() []byte {
	content := "0.2 0.5 0.8 rg 25 40 340 450 re f\nBT 1 1 1 rg /F1 24 Tf 45 250 Td (Sailry PDF fixture) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 540] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var document bytes.Buffer
	document.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = document.Len()
		fmt.Fprintf(&document, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	start := document.Len()
	fmt.Fprintf(&document, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&document, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&document, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	return document.Bytes()
}
