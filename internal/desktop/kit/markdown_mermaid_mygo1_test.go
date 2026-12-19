//go:build mygo1

package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDocumentHTMLMermaidFence(t *testing.T) {
	uitest.Parallel(t)
	const source = "<pre><code class=\"language-mermaid\">flowchart TB\nA --&gt; B</code></pre>"
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Markdown(c, source, MarkdownProps{})
	}, 800, 600, "")
	t.Cleanup(tester.Close)
	tester.Frame()
	if picture, ok := tester.AccessByRole(ui.RoleImage, "flowchart"); !ok || picture.Bounds.W <= 0 || picture.Bounds.H <= 0 {
		t.Fatal("the nested Markdown view of a document HTML block lost its Mermaid renderer")
	}
}

func TestMarkdownMermaidFenceDispatch(t *testing.T) {
	uitest.Parallel(t)
	const source = "```mermaid\nflowchart TB\nA --> B\n```\n\n```mermaid\nunreadable diagram\n```\n\n```other\ncustom language\n```\n\n```chart\nordinary code\n```"
	handlers := map[string]func(*ui.Context, *markdown.CodeBlockView){
		"other": func(c *ui.Context, b *markdown.CodeBlockView) { ui.Text("handler: " + strings.TrimSpace(b.Code())) },
	}
	options := markdown.Options{Code: handlers, CodeBlock: func(c *ui.Context, b *markdown.CodeBlockView) {
		ui.Text("source: " + strings.TrimSpace(b.Code()))
	}}
	version := ui.NewSignal(0)
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { version.Get(); Markdown(c, source, MarkdownProps{Options: &options}) })
	}, 800, 700, "")
	t.Cleanup(tester.Close)
	tester.Frame()
	if picture, ok := tester.AccessByRole(ui.RoleImage, "flowchart"); !ok || picture.Bounds.W <= 0 || picture.Bounds.H <= 0 {
		t.Fatal("the closed Mermaid fence is not a diagram")
	}
	for _, want := range []string{"source: unreadable diagram", "handler: custom language", "source: ordinary code"} {
		if !tester.HasText(want) {
			t.Errorf("missing %q in %q", want, tester.Texts())
		}
	}
	if handlers["mermaid"] != nil {
		t.Error("default renderer changed the caller's shared code map")
	}
	options.Code["mermaid"] = func(c *ui.Context, _ *markdown.CodeBlockView) { ui.Text("custom diagram") }
	version.Set(1)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleImage, "flowchart"); ok || !tester.HasText("custom diagram") {
		t.Fatal("the caller's explicit Mermaid renderer did not take precedence")
	}
}
