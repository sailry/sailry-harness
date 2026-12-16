package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUnquoteScratchOwnership(t *testing.T) {
	var d Decoder
	first := d.unquote([]byte(`"first\nline"`))
	for _, text := range []string{"other\nline", strings.Repeat("line\t", 20000), "last\nline"} {
		raw, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.unquote(raw); got != text {
			t.Fatalf("decoded string differs for %d bytes", len(text))
		}
		if cap(d.stringsBuf) > 64<<10 {
			t.Fatalf("retained %d bytes of scratch space", cap(d.stringsBuf))
		}
	}
	if first != "first\nline" {
		t.Fatal("later strings overwrote an earlier value")
	}
}
