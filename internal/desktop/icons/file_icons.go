package icons

import (
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Multi-color vector file-type badges rendered via Painter.Image(..., ui.Contain)
// so each language/format keeps its own recognizable palette.
var (
	fileIconGo = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="2" y="4" width="20" height="16" rx="4" fill="#00ADD8"/>` +
		`<path d="M9.6 10.2a2.6 2.6 0 1 0 0 3.6h-1.8v-1.3h3.2v1.2A3.9 3.9 0 1 1 10.5 9.2l-.9 1z" fill="#FFFFFF"/>` +
		`<circle cx="15.8" cy="12" r="2.9" fill="none" stroke="#FFFFFF" stroke-width="1.6"/>` +
		`</svg>`))

	fileIconPython = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M11.8 3C8.5 3 8.7 4.4 8.7 4.4v2.1h3.3v.7H6.6S4 6.9 4 10.7s2.3 3.7 2.3 3.7h1.4v-1.8s-.1-2.3 2.2-2.3h3.8s2.1 0 2.1-2V5.1S16.1 3 11.8 3zm-1.6 1.5a.8.8 0 1 1 0 1.6.8.8 0 0 1 0-1.6z" fill="#2AA198"/>` +
		`<path d="M12.2 21c3.3 0 3.1-1.4 3.1-1.4v-2.1H12v-.7h5.4s2.6.3 2.6-3.5-2.3-3.7-2.3-3.7h-1.4v1.8s.1 2.3-2.2 2.3h-3.8s-2.1 0-2.1 2v3.2S7.9 21 12.2 21zm1.6-1.5a.8.8 0 1 1 0-1.6.8.8 0 0 1 0 1.6z" fill="#38BDF8"/>` +
		`</svg>`))

	fileIconDart = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M6.4 6.4L12.6 3l6.8 6.8v7.6l-3.4 3.4H8.4L3 15.4 6.4 6.4z" fill="#01579B"/>` +
		`<path d="M6.4 6.4h8.2l4.8 4.8v6.2l-13-11z" fill="#40C4FF"/>` +
		`<path d="M6.4 6.4l13 11H8.4L3 12l3.4-5.6z" fill="#29B6F6"/>` +
		`<path d="M8.4 17.4h11l-3.4 3.4H8.4v-3.4z" fill="#0288D1"/>` +
		`</svg>`))

	fileIconTypeScript = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="3" y="3" width="18" height="18" rx="3.5" fill="#3178C6"/>` +
		`<path d="M7 10.2h5.2v1.5h-1.8v5.5H8.8v-5.5H7v-1.5zm10.2 1.7c-.4-.3-.9-.5-1.5-.5-.7 0-1.1.3-1.1.7 0 .5.4.7 1.3 1 1.4.4 2.1 1 2.1 2.1 0 1.3-1 2.1-2.6 2.1-1 0-1.9-.3-2.5-.8l.7-1.3c.5.4 1.1.6 1.8.6.7 0 1.1-.3 1.1-.7 0-.5-.4-.7-1.3-1-1.3-.4-2.1-1-2.1-2.1 0-1.2 1-2.1 2.6-2.1.9 0 1.7.2 2.2.6l-.7 1.4z" fill="#FFFFFF"/>` +
		`</svg>`))

	fileIconJavaScript = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="3" y="3" width="18" height="18" rx="3.5" fill="#F7DF1E"/>` +
		`<path d="M10.4 14.8c0 1.6-.9 2.4-2.4 2.4-.9 0-1.6-.3-2.1-.9l1-1.1c.3.4.6.6 1 .6.5 0 .8-.3.8-1v-4.6h1.7v4.6zm7.3-2.9c-.4-.3-.9-.5-1.5-.5-.7 0-1.1.3-1.1.7 0 .5.4.7 1.3 1 1.4.4 2.1 1 2.1 2.1 0 1.3-1 2.1-2.6 2.1-1 0-1.9-.3-2.5-.8l.7-1.3c.5.4 1.1.6 1.8.6.7 0 1.1-.3 1.1-.7 0-.5-.4-.7-1.3-1-1.3-.4-2.1-1-2.1-2.1 0-1.2 1-2.1 2.6-2.1.9 0 1.7.2 2.2.6l-.7 1.4z" fill="#1F2937"/>` +
		`</svg>`))

	fileIconReact = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<ellipse cx="12" cy="12" rx="9" ry="3.8" fill="none" stroke="#61DAFB" stroke-width="1.5"/>` +
		`<ellipse cx="12" cy="12" rx="9" ry="3.8" transform="rotate(60 12 12)" fill="none" stroke="#61DAFB" stroke-width="1.5"/>` +
		`<ellipse cx="12" cy="12" rx="9" ry="3.8" transform="rotate(120 12 12)" fill="none" stroke="#61DAFB" stroke-width="1.5"/>` +
		`<circle cx="12" cy="12" r="2" fill="#61DAFB"/>` +
		`</svg>`))

	fileIconRust = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<circle cx="12" cy="12" r="7.5" fill="none" stroke="#F97316" stroke-width="2.2"/>` +
		`<circle cx="12" cy="12" r="2.6" fill="#FDBA74"/>` +
		`<path d="M12 2.5v2.4M12 19.1v2.4M2.5 12h2.4M19.1 12h2.4M5.3 5.3l1.7 1.7M17 17l1.7 1.7M18.7 5.3L17 7M7 17l-1.7 1.7" stroke="#F97316" stroke-width="2" stroke-linecap="round"/>` +
		`</svg>`))

	fileIconJSON = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M8.5 4.5C6.8 4.5 6 5.5 6 7v3c0 1-.6 1.7-1.6 2 1 .3 1.6 1 1.6 2v3c0 1.5.8 2.5 2.5 2.5" fill="none" stroke="#F59E0B" stroke-width="2" stroke-linecap="round"/>` +
		`<path d="M15.5 4.5C17.2 4.5 18 5.5 18 7v3c0 1 .6 1.7 1.6 2-1 .3-1.6 1-1.6 2v3c0 1.5-.8 2.5-2.5 2.5" fill="none" stroke="#F59E0B" stroke-width="2" stroke-linecap="round"/>` +
		`<circle cx="12" cy="12" r="1.4" fill="#FBBF24"/>` +
		`</svg>`))

	fileIconYAML = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="4" y="5" width="5" height="2.4" rx="1.2" fill="#F43F5E"/>` +
		`<rect x="11" y="5" width="9" height="2.4" rx="1.2" fill="#FDA4AF"/>` +
		`<rect x="6" y="10.8" width="5" height="2.4" rx="1.2" fill="#F43F5E"/>` +
		`<rect x="13" y="10.8" width="7" height="2.4" rx="1.2" fill="#FDA4AF"/>` +
		`<rect x="6" y="16.6" width="5" height="2.4" rx="1.2" fill="#F43F5E"/>` +
		`<rect x="13" y="16.6" width="5" height="2.4" rx="1.2" fill="#FDA4AF"/>` +
		`</svg>`))

	fileIconMarkdown = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="2.5" y="4.5" width="19" height="15" rx="3" fill="#0EA5E9"/>` +
		`<path d="M5.5 15.5v-7h1.8l2 2.7 2-2.7h1.8v7h-1.8v-4l-2 2.5-2-2.5v4H5.5zm10.8 0l-2.3-3h1.5V8.5h1.6v4h1.5l-2.3 3z" fill="#FFFFFF"/>` +
		`</svg>`))

	fileIconHTML = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M8.5 7.5L3.8 12l4.7 4.5M15.5 7.5l4.7 4.5-4.7 4.5M13.5 5.5l-3 13" fill="none" stroke="#F97316" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"/>` +
		`</svg>`))

	fileIconCSS = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M9.5 4.5l-2 15M16.5 4.5l-2 15M4.5 9.2h15M3.8 14.8h15" fill="none" stroke="#38BDF8" stroke-width="2.1" stroke-linecap="round"/>` +
		`</svg>`))

	fileIconShell = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="2.5" y="4" width="19" height="16" rx="3" fill="#16A34A"/>` +
		`<path d="M6.5 9l3.5 3-3.5 3M12 15h5.5" fill="none" stroke="#FFFFFF" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>` +
		`</svg>`))

	fileIconSQL = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<ellipse cx="12" cy="6.5" rx="7" ry="2.8" fill="#818CF8"/>` +
		`<path d="M5 6.5v5.5c0 1.5 3.1 2.8 7 2.8s7-1.3 7-2.8V6.5" fill="#6366F1"/>` +
		`<path d="M5 12v5.5c0 1.5 3.1 2.8 7 2.8s7-1.3 7-2.8V12" fill="#4F46E5"/>` +
		`<ellipse cx="12" cy="6.5" rx="7" ry="2.8" fill="#A5B4FC"/>` +
		`</svg>`))

	fileIconDocker = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="6" y="9" width="3" height="2.6" rx=".5" fill="#38BDF8"/>` +
		`<rect x="10" y="9" width="3" height="2.6" rx=".5" fill="#38BDF8"/>` +
		`<rect x="14" y="9" width="3" height="2.6" rx=".5" fill="#38BDF8"/>` +
		`<rect x="10" y="5.6" width="3" height="2.6" rx=".5" fill="#38BDF8"/>` +
		`<path d="M3 13h16.5c1.5 0 2.2-.8 2.5-1.5.5.8.4 2.4-.5 3.5-1.4 2-4 3.5-8.5 3.5-5.5 0-9.5-2.5-10-5.5z" fill="#0284C7"/>` +
		`</svg>`))

	fileIconGit = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="4.5" y="4.5" width="15" height="15" rx="3" transform="rotate(45 12 12)" fill="#F05032"/>` +
		`<circle cx="10.2" cy="9.5" r="1.5" fill="#FFFFFF"/>` +
		`<circle cx="10.2" cy="15.2" r="1.5" fill="#FFFFFF"/>` +
		`<circle cx="14.8" cy="12.2" r="1.5" fill="#FFFFFF"/>` +
		`<path d="M10.2 11v2.7M11.3 10.3l2.4 1.3" stroke="#FFFFFF" stroke-width="1.5"/>` +
		`</svg>`))

	fileIconVue = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M2.5 4.5h4.2L12 13.8l5.3-9.3h4.2L12 20.5 2.5 4.5z" fill="#41B883"/>` +
		`<path d="M6.7 4.5h3.2L12 8.2l2.1-3.7h3.2L12 13.8 6.7 4.5z" fill="#35495E"/>` +
		`</svg>`))

	fileIconSwift = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="3" y="3" width="18" height="18" rx="4" fill="#F05138"/>` +
		`<path d="M15.8 7.2c1.8 2.2 2.2 5.2 1 7.6 1.1 1 1.4 2.1 1.2 2.8-1.1-.8-2.4-.9-3.6-.3-2.8 1.3-6.6.4-9.2-2.6 2.6 1.5 5.4 1.4 7.3.1-2.5-1.5-4.7-4-5.9-6.6 1.9 1.6 4.1 2.9 6.3 3.7-1.6-1.7-3-3.8-3.8-5.7 2 1.8 4.4 3.4 6.7 4.3.2-1.2 0-2.3 0-3.3z" fill="#FFFFFF"/>` +
		`</svg>`))

	fileIconC = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="3" y="3" width="18" height="18" rx="3.5" fill="#3B82F6"/>` +
		`<path d="M15.2 9.4a4.2 4.2 0 1 0 0 5.2" fill="none" stroke="#FFFFFF" stroke-width="2.2" stroke-linecap="round"/>` +
		`</svg>`))

	fileIconKotlin = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M4 4h16l-8 8 8 8H4V4z" fill="#A855F7"/>` +
		`<path d="M4 4h8l-8 8V4z" fill="#38BDF8"/>` +
		`<path d="M4 20l8-8 8 8H4z" fill="#F97316"/>` +
		`</svg>`))

	fileIconImage = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="3" y="4" width="18" height="16" rx="3" fill="#9333EA"/>` +
		`<circle cx="8.5" cy="9.2" r="1.8" fill="#FDE047"/>` +
		`<path d="M5 17.5l4.5-5 3.2 3.2 2.3-2.4 4 4.2H5z" fill="#E9D5FF"/>` +
		`</svg>`))

	fileIconConfig = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="4" y="3" width="16" height="18" rx="3" fill="#475569"/>` +
		`<circle cx="12" cy="12" r="3.2" fill="none" stroke="#E2E8F0" stroke-width="1.8"/>` +
		`<path d="M12 6.8v1.6M12 15.6v1.6M6.8 12h1.6M15.6 12h1.6" stroke="#E2E8F0" stroke-width="1.8" stroke-linecap="round"/>` +
		`</svg>`))

	fileIconGeneric = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<path d="M6 3h8l5 5v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z" fill="#64748B"/>` +
		`<path d="M14 3v5h5l-5-5z" fill="#CBD5E1"/>` +
		`<path d="M8 12.5h8M8 16h5.5" stroke="#F8FAFC" stroke-width="1.6" stroke-linecap="round"/>` +
		`</svg>`))
)

// FileTypeIcon returns a colored vector badge matching the filename or
// extension in target (which may be a file:// URI, path, or path:line).
func FileTypeIcon(target string) *ui.SVG {
	name := cleanFileIconTarget(target)
	lower := strings.ToLower(name)
	switch lower {
	case "go.mod", "go.sum", "go.work", "go.work.sum":
		return fileIconGo
	case "justfile", "makefile", "cmakelists.txt":
		return fileIconShell
	case "dockerfile", ".dockerignore":
		return fileIconDocker
	case ".gitignore", ".gitattributes", ".gitmodules":
		return fileIconGit
	case "cargo.toml", "cargo.lock":
		return fileIconRust
	case "pubspec.yaml", "pubspec.lock", "pubspec_overrides.yaml":
		return fileIconDart
	}
	if strings.HasPrefix(lower, "dockerfile.") || strings.HasPrefix(lower, "docker-compose") {
		return fileIconDocker
	}
	if strings.HasPrefix(lower, ".env") {
		return fileIconConfig
	}
	switch strings.ToLower(path.Ext(lower)) {
	case ".go":
		return fileIconGo
	case ".py", ".pyi", ".pyw", ".ipynb":
		return fileIconPython
	case ".dart":
		return fileIconDart
	case ".ts", ".mts", ".cts":
		return fileIconTypeScript
	case ".tsx", ".jsx":
		return fileIconReact
	case ".js", ".mjs", ".cjs":
		return fileIconJavaScript
	case ".rs":
		return fileIconRust
	case ".json", ".jsonc", ".jsonl":
		return fileIconJSON
	case ".yml", ".yaml", ".toml":
		return fileIconYAML
	case ".md", ".mdx", ".markdown":
		return fileIconMarkdown
	case ".html", ".htm", ".xml", ".xhtml":
		return fileIconHTML
	case ".css", ".scss", ".sass", ".less":
		return fileIconCSS
	case ".sh", ".bash", ".zsh", ".fish", ".ps1", ".bat", ".cmd":
		return fileIconShell
	case ".sql", ".db", ".sqlite", ".sqlite3":
		return fileIconSQL
	case ".vue":
		return fileIconVue
	case ".swift":
		return fileIconSwift
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".m", ".mm":
		return fileIconC
	case ".kt", ".kts":
		return fileIconKotlin
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".ico", ".bmp":
		return fileIconImage
	case ".ini", ".conf", ".cfg", ".xcconfig", ".plist", ".lock", ".properties":
		return fileIconConfig
	default:
		return fileIconGeneric
	}
}

func cleanFileIconTarget(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexAny(s, "?#"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, "\\", "/")
	s = strings.TrimRight(s, "/")
	base := path.Base(s)
	// Strip trailing :line or :line-line or :line:col from labels like auth.go:31-43.
	if colon := strings.IndexByte(base, ':'); colon > 0 {
		base = base[:colon]
	}
	return base
}
