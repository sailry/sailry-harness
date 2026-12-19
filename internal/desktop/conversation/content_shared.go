package conversation

import (
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

// Content blocks of a message beyond text and tools (live/messages/*,
// content/files, content/images): file cards, thumbnails and the image
// viewer, visuals, grounding, model retries,
// compaction turns, the changes card and citations.

const (
	previewFiles = 3
	deltaWidth   = 88
	thumbMax     = 240
)

// Kind is a file's kind label (content/files kind): the office formats,
// PDF, notebooks, HTML and Markdown by extension, else its MIME type.
func Kind(c *ui.Context, f File) string {
	base := f.Path[strings.LastIndexByte(f.Path, '/')+1:]
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		return f.Mime
	}
	ext := strings.ToLower(base[dot+1:])
	switch ext {
	case "docx", "doc", "dot", "dotx", "docm", "wps", "wpt":
		return "Word"
	case "rtf":
		return "RTF"
	case "odt", "ott":
		return "OpenDocument Text"
	case "wpd":
		return "WordPerfect"
	case "hwp", "hwpx":
		return "Hangul"
	case "pages":
		return "Pages"
	case "xlsx", "xls", "xlsm", "xlsb", "xltx", "et", "ett":
		return "Excel"
	case "ods", "ots":
		return "OpenDocument Spreadsheet"
	case "numbers":
		return "Numbers"
	case "pptx", "ppt", "pptm", "ppsx", "potx", "dps", "dpt":
		return "PowerPoint"
	case "odp", "otp":
		return "OpenDocument Presentation"
	case "key":
		return "Keynote"
	case "pdf":
		return "PDF"
	case "ofd":
		return "OFD"
	case "epub", "mobi", "azw3", "fb2":
		return "eBook"
	case "eml", "msg":
		return "Email"
	case "xmind":
		return "Mindmap"
	case "chm":
		return "CHM"
	case "ipynb":
		return "Notebook"
	case "html", "htm":
		return "HTML"
	case "md", "markdown", "mdown":
		return i18n.T(c, "content_document")
	}
	return f.Mime
}

// FileIcon is a file's icon by kind.
func FileIcon(f File) *ui.SVG {
	switch f.Kind {
	case CodeFile:
		return icons.FileCode
	case ImageFile:
		return icons.FileImage
	case MarkdownFile, TextFile, DocumentFile:
		return icons.FileText
	}
	return icons.File
}

// thumbnails are a message's pictures: Kit's Images, rounded, wrapping, a
// mosaic while a reply loads; one opens the image viewer on the gallery of
// them all. A single picture keeps its proportions up to 240 DIPs and is never
// enlarged; several are equal squares, cropped to cover, so mixed sizes form an
// even grid. The user's own picture of unknown size holds a still 48-DIP
// placeholder until its size is known.
func (s *State) thumbnails(c *ui.Context, key string, list []Image, end bool) {
	s.imageList(c, key, list, end, false)
}

func replyTileSize(count int) float32 {
	switch count {
	case 1:
		return thumbMax
	case 2:
		return 160
	default:
		return 112
	}
}

func thumbnailSize(im Image, end bool) (w, h float32) {
	w, h = float32(im.Width), float32(im.Height)
	if (w <= 0 || h <= 0) && im.Source != nil {
		w, h = ui.ImageSize(im.Source)
	}
	if w <= 0 || h <= 0 {
		if end {
			return 48, 48
		}
		return thumbMax, thumbMax
	}
	return w, h
}

// webLink reports an http or https address with a host and no credentials:
// the only destinations a search result opens.
func webLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

func markerExplicitLabel(c *ui.Context, m *Marker) string {
	if m == nil {
		return ""
	}
	if s := m.Locales[i18n.Match(c.Locale())]; s != "" {
		return s
	}
	return strings.TrimSpace(m.Label)
}

func markerLabel(c *ui.Context, m *Marker) string {
	if m == nil {
		return ""
	}
	if label := markerExplicitLabel(c, m); label != "" {
		return label
	}
	key := m.FallbackKey
	if key == "" {
		key = "turn_continued"
	}
	return i18n.T(c, key)
}

// markerSummary strips a leading bracketed metadata header (such as
// "[Rework requested for #T-16]") when body text follows and collapses
// whitespace into a single-line preview for collapsed trigger rows.
func markerSummary(detail string) string {
	s := strings.TrimSpace(detail)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		if nl := strings.IndexByte(s, '\n'); nl > 0 {
			head := strings.TrimSpace(s[:nl])
			rest := strings.TrimSpace(s[nl+1:])
			if strings.HasSuffix(head, "]") && rest != "" {
				s = rest
			}
		}
	}
	return strings.Join(strings.Fields(s), " ")
}

// Cite places the answer's sources: " [n](<uri>)" after the rune at each
// citation's End, in order, and those without an End after the text. The view
// shows the numbers as links.
func Cite(text string, cites []Citation) string {
	if len(cites) == 0 {
		return text
	}
	runes := utf8.RuneCountInString(text)
	at := map[int][]int{} // byte offset → citation numbers
	var order []int
	offset := func(r int) int {
		if r >= runes {
			return len(text)
		}
		n := 0
		for i := range text {
			if n == r {
				return i
			}
			n++
		}
		return len(text)
	}
	for i, ct := range cites {
		pos := len(text)
		if ct.End > 0 {
			pos = offset(ct.End)
		}
		if _, ok := at[pos]; !ok {
			order = append(order, pos)
		}
		at[pos] = append(at[pos], i)
	}
	// Offsets in ascending order.
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && order[j] < order[j-1]; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	var b strings.Builder
	copied := 0
	for _, pos := range order {
		b.WriteString(text[copied:pos])
		for _, i := range at[pos] {
			uri := strings.NewReplacer("<", "%3C", ">", "%3E", "\\", "%5C", "\n", "%0A", "\r", "%0D").Replace(cites[i].URI)
			fmt.Fprintf(&b, " [%d](<%s>)", i+1, uri)
		}
		copied = pos
	}
	b.WriteString(text[copied:])
	return b.String()
}

// revealKey names the platform's file manager.
func revealKey() string {
	switch runtime.GOOS {
	case "darwin":
		return "files_reveal_finder"
	case "windows":
		return "files_reveal_explorer"
	}
	return "files_reveal_manager"
}
