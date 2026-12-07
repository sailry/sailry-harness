package viewapi

import (
	"path"
	"strings"
)

// RichDocumentLimit is the maximum size loaded for rich document previews (64 MiB).
const RichDocumentLimit = 64 << 20

// IsRichDocument reports whether name is a rich document format handled by
// the embedded offline document previewer (PDF, Office, OFD, eBook, email,
// mindmap, etc.; excludes media, images, HTML, Markdown, and source code).
func IsRichDocument(name string) bool {
	switch strings.ToLower(path.Ext(strings.ReplaceAll(name, "\\", "/"))) {
	case ".pdf",
		".doc", ".docx", ".dot", ".dotx", ".docm", ".rtf",
		".odt", ".ott", ".wps", ".wpt", ".wpd", ".hwp", ".hwpx", ".pages",
		".xls", ".xlsx", ".xlsm", ".xlsb", ".xltx",
		".ods", ".ots", ".et", ".ett", ".numbers",
		".ppt", ".pptx", ".pptm", ".ppsx", ".potx",
		".odp", ".otp", ".dps", ".dpt", ".key",
		".ofd", ".epub", ".mobi", ".azw3", ".fb2", ".chm", ".eml", ".msg", ".xmind":
		return true
	}
	return false
}
