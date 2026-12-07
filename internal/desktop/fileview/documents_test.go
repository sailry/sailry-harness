package fileview_test

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
)

func TestIsRichDocumentAndConversationKindParity(t *testing.T) {
	supported := []string{
		"report.pdf", "spec.DOCX", "legacy.doc", "template.dot", "template.dotx", "macro.docm", "notes.rtf",
		"doc.odt", "doc.ott", "doc.wps", "doc.wpt", "doc.wpd", "kr.hwp", "kr.hwpx", "doc.pages",
		"sheet.xlsx", "sheet.xls", "sheet.xlsm", "sheet.xlsb", "sheet.xltx",
		"sheet.ods", "sheet.ots", "sheet.et", "sheet.ett", "sheet.numbers",
		"deck.pptx", "deck.ppt", "deck.pptm", "deck.ppsx", "deck.potx",
		"deck.odp", "deck.otp", "deck.dps", "deck.dpt", "deck.key",
		"invoice.ofd", "book.epub", "book.mobi", "book.azw3", "book.fb2",
		"help.chm", "mail.eml", "mail.msg", "plan.xmind",
	}
	for _, name := range supported {
		if !fileview.IsRichDocument(name) {
			t.Fatalf("IsRichDocument(%q) = false, want true", name)
		}
		if kind := conversation.Kind(nil, conversation.File{Path: name}); kind == "" {
			t.Fatalf("conversation.Kind(%q) = empty, want non-empty display label", name)
		}
	}
	excluded := []string{
		"movie.mp4", "clip.mov", "video.webm", "audio.mp3", "sound.wav", "track.flac", "voice.m4a",
		"photo.png", "photo.jpg", "anim.gif", "pic.webp",
		"main.go", "README.md", "index.html", "data.csv", "data.tsv", "notebook.ipynb", "archive.zip", "app.bin",
		"key", "pages", "numbers", "doc", "msg",
	}
	for _, name := range excluded {
		if fileview.IsRichDocument(name) {
			t.Fatalf("IsRichDocument(%q) = true, want false", name)
		}
	}
	for _, extensionless := range []string{"key", "pages", "numbers", "doc", "msg"} {
		if kind := conversation.Kind(nil, conversation.File{Path: extensionless}); kind != "" {
			t.Fatalf("extensionless file %q mislabeled as %q", extensionless, kind)
		}
	}
}
