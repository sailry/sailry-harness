package kit

import (
	"math"
	"strconv"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/egoist/mygo/ui/markdown/parser"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type documentImageRun struct {
	markdown string
	link     string
	image    bool
	width    float32
	height   float32
}

// paragraphImageRuns uses already resolved link and image destinations, so a
// reference definition elsewhere in the document is not lost when runs split.
func paragraphImageRuns(d *parser.Document, i int) []documentImageRun {
	if d.Block(i).Kind != parser.Paragraph {
		return nil
	}
	in := d.Inlines(i)
	image := false
	for _, n := range in {
		if n.Kind == parser.FootnoteRef {
			// Footnote numbering belongs to the complete native view.
			return nil
		}
		if n.Kind == parser.Image || n.Kind == parser.HTML && strings.Contains(strings.ToLower(n.Text), "<img") {
			image = true
		}
	}
	if !image {
		return nil
	}
	var source strings.Builder
	var write func(int, int)
	write = func(from, to int) {
		for k := from; k < to; k = in[k].Next {
			n := in[k]
			var tag string
			switch n.Kind {
			case parser.HTML:
				source.WriteString(n.Text)
			case parser.Image:
				node := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img, Attr: []html.Attribute{
					{Key: "src", Val: n.Dest}, {Key: "alt", Val: parser.PlainText(in[k+1 : n.Next])}, {Key: "title", Val: n.Title},
				}}
				_ = html.Render(&source, node)
			case parser.Link:
				node := &html.Node{Type: html.ElementNode, Data: "a", DataAtom: atom.A, Attr: []html.Attribute{{Key: "href", Val: n.Dest}}}
				var opening strings.Builder
				_ = html.Render(&opening, node)
				source.WriteString(strings.TrimSuffix(opening.String(), "</a>"))
				write(k+1, n.Next)
				source.WriteString("</a>")
			case parser.Emphasis:
				tag = "em"
			case parser.Strong:
				tag = "strong"
			case parser.Strikethrough:
				tag = "del"
			case parser.Code:
				node := &html.Node{Type: html.ElementNode, Data: "code", DataAtom: atom.Code}
				node.AppendChild(&html.Node{Type: html.TextNode, Data: n.Text})
				_ = html.Render(&source, node)
			case parser.SoftBreak:
				source.WriteByte('\n')
			case parser.LineBreak:
				source.WriteString("<br>")
			default:
				text := n.Text
				if n.Kind == parser.Math {
					text = d.Source()[n.Start:n.End]
				}
				_ = html.Render(&source, &html.Node{Type: html.TextNode, Data: text})
			}
			if tag != "" {
				source.WriteString("<" + tag + ">")
				write(k+1, n.Next)
				source.WriteString("</" + tag + ">")
			}
		}
	}
	write(0, len(in))
	return splitDocumentImages(source.String())
}

// splitDocumentImages retains ancestor formatting on either side of an image.
// Cloning only the current ancestors keeps a surrounding link on both text
// runs and records its destination for the image's native link.
func splitDocumentImages(source string) []documentImageRun {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(source), body)
	if err != nil {
		return nil
	}
	var runs []documentImageRun
	image := false
	root := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	parents := map[*html.Node]*html.Node{}
	flush := func() {
		md, err := htmltomarkdown.ConvertNode(root)
		if err == nil && strings.TrimSpace(string(md)) != "" {
			runs = append(runs, documentImageRun{markdown: string(md)})
		}
		root = &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
		clear(parents)
	}
	var visit func(*html.Node, []*html.Node)
	visit = func(n *html.Node, ancestors []*html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.Img {
			image = true
			flush()
			md, err := htmltomarkdown.ConvertNode(n)
			if err != nil || strings.TrimSpace(string(md)) == "" {
				return
			}
			w, h := htmlImageDimensions(n)
			run := documentImageRun{markdown: string(md), image: true, width: w, height: h}
			for _, parent := range ancestors {
				if parent.DataAtom == atom.A {
					for _, attr := range parent.Attr {
						if attr.Key == "href" {
							run.link = attr.Val
						}
					}
				}
			}
			runs = append(runs, run)
			return
		}
		if n.FirstChild != nil {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				visit(child, append(ancestors, n))
			}
			return
		}
		parent := root
		for _, ancestor := range ancestors {
			copy := parents[ancestor]
			if copy == nil {
				copy = &html.Node{Type: ancestor.Type, Data: ancestor.Data, DataAtom: ancestor.DataAtom, Attr: ancestor.Attr}
				parent.AppendChild(copy)
				parents[ancestor] = copy
			}
			parent = copy
		}
		parent.AppendChild(&html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Attr: n.Attr})
	}
	for _, n := range nodes {
		visit(n, nil)
	}
	flush()
	if !image {
		return nil
	}
	return runs
}

func collectHTMLImageSizes(n *html.Node, out *map[string][2]float32) {
	if n == nil {
		return
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.Img {
		var src string
		for _, a := range n.Attr {
			if a.Key == "src" {
				src = strings.TrimSpace(a.Val)
				break
			}
		}
		if src != "" {
			if w, h := htmlImageDimensions(n); w > 0 || h > 0 {
				if *out == nil {
					*out = map[string][2]float32{}
				}
				(*out)[src] = [2]float32{w, h}
			}
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		collectHTMLImageSizes(child, out)
	}
}

func htmlImageDimensions(n *html.Node) (width, height float32) {
	var style string
	for _, a := range n.Attr {
		switch strings.ToLower(a.Key) {
		case "width":
			width = parseHTMLDimension(a.Val)
		case "height":
			height = parseHTMLDimension(a.Val)
		case "style":
			style = a.Val
		}
	}
	if style != "" && (width == 0 || height == 0) {
		for _, decl := range strings.Split(style, ";") {
			prop, val, ok := strings.Cut(decl, ":")
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(prop)) {
			case "width":
				if width == 0 {
					width = parseHTMLDimension(val)
				}
			case "height":
				if height == 0 {
					height = parseHTMLDimension(val)
				}
			}
		}
	}
	return width, height
}

func parseHTMLDimension(raw string) float32 {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || strings.HasSuffix(s, "%") {
		return 0
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, "px"))
	v, err := strconv.ParseFloat(s, 32)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return float32(v)
}
