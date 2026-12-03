package wire

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationSyncPaging(t *testing.T) {
	body, err := json.Marshal(map[string]string{"setting": strings.Repeat("界", protocol.MAX_FRAME_BYTES/3+1)})
	if err != nil {
		t.Fatal(err)
	}
	sync := protocol.ConfigurationSyncReply{Configuration: strings.Repeat("a", 64), Plugins: strings.Repeat("b", 64), Document: body}
	reply := Reply{Kind: ReplyCompleted, Completed: &Response{Output: &protocol.Output{Kind: "configuration_sync", Data: sync}}}
	var frames []Reply
	var stream bytes.Buffer
	if err := WriteReply(reply, func(frame Reply) error {
		frames = append(frames, frame)
		return Write(&stream, frame, true)
	}); err != nil {
		t.Fatal(err)
	}
	if len(frames) < 3 || frames[0].Kind != ReplySnapshotStart {
		t.Fatal("large configuration was not paged")
	}
	received, err := NewReader(true).Reply(&stream)
	if err != nil || received.Completed == nil || received.Completed.Output.Kind != "configuration_sync" {
		t.Fatalf("configuration did not complete: %v", err)
	}
	got := received.Completed.Output.Data.(*protocol.ConfigurationSyncReply)
	if sync.Configuration != got.Configuration || sync.Plugins != got.Plugins || !bytes.Equal(sync.Document, got.Document) {
		t.Fatal("configuration snapshot changed in transit")
	}
	t.Run("incomplete", func(t *testing.T) {
		var truncated bytes.Buffer
		for _, frame := range frames[:2] {
			if err := Write(&truncated, frame, true); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := NewReader(true).Reply(&truncated); err == nil || out.Completed != nil {
			t.Fatal("an interrupted snapshot exposed a configuration")
		}
	})
	t.Run("out of order", func(t *testing.T) {
		var assembly Assembly
		if _, err := assembly.Accept(frames[0]); err != nil {
			t.Fatal(err)
		}
		if out, err := assembly.Accept(frames[2]); err == nil || out != nil {
			t.Fatal("an out-of-order snapshot exposed a configuration")
		}
	})
	t.Run("mixed snapshots", func(t *testing.T) {
		var assembly Assembly
		for i, frame := range frames {
			if i == 2 {
				page := *frame.SnapshotPage
				page.Data = strings.Replace(page.Data, "界", "文", 1)
				frame.SnapshotPage = &page
			}
			out, err := assembly.Accept(frame)
			if out != nil || (err != nil) != (i == len(frames)-1) {
				t.Fatalf("mixed configuration at part %d: result=%t, err=%v", i, out != nil, err)
			}
		}
	})
}
