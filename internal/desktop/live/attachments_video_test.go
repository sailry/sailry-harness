package live

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStageVideo(t *testing.T) {
	r, source, _ := readRecoveryFixture(t)
	d := attachmentDescriptor{worktree: protocol.WorktreeID{5}, path: "asset.mp4"}
	stream := protocol.StreamID{1}
	data := []byte("\x00\x00\x00\x18ftypmp42fixture")
	download := cardThumbnailDownload(d.worktree, d.path, stream, data)
	download.Thumbnail = nil
	d.revision = new(download.Revision)
	source.images = map[protocol.StreamID][]byte{stream: data}
	source.opens = map[protocol.StreamID]int{}
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind == "download_file" {
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: download}}, true
		}
		return link.Response{}, false
	}
	path, release, err := r.stageVideo(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	release()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("movie bytes: %v", err)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary movie retained: %v", err)
	}
	d.revision = new("outdated")
	if _, _, err = r.stageVideo(t.Context(), d); err == nil || source.opens[stream] != 1 {
		t.Fatal("downloaded a different file revision")
	}
}
