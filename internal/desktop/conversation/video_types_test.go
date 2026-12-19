package conversation

import (
	"testing"
)

func TestVideoBlockTypes(t *testing.T) {
	for _, tc := range []struct {
		file  File
		video bool
	}{
		{File{Path: "clip.MP4"}, true}, {File{Mime: "video/webm; codecs=vp9"}, true},
		{File{Path: "clip.mov", Mime: "application/octet-stream"}, true},
		{File{Path: "note.mp4", Mime: "text/plain"}, false}, {File{Path: "one.pdf"}, false},
		{File{Path: "document.mp4", Document: true}, false},
	} {
		if videoBlock(Block{Kind: FilesBlock, Files: []File{tc.file}}) != tc.video {
			t.Errorf("wrong video classification: %+v", tc.file)
		}
	}
}
