package protocol

import (
	"fmt"
	"strings"
	"testing"
)

type historyEntry struct {
	Display ToolDisplay `json:"display"`
}

func (e *historyEntry) DecodeJSON(d *Decoder) error {
	return d.Object(e, []string{"display"}, true)
}

func TestHistoryDecoderSharesOnlyIdenticalDisplays(t *testing.T) {
	const first = `{"display":{"label":"Read","locales":{"fr":"Lire"},"input":{}}}`
	var history HistoryDecoder
	var a, b, c, d historyEntry
	row := []byte(first)
	if err := history.Decode(row, &a); err != nil {
		t.Fatal(err)
	}
	clear(row) // Scan may reuse its RawBytes on the next record.
	if err := history.Decode([]byte(first), &b); err != nil {
		t.Fatal(err)
	}
	if a.Display.Input == nil || a.Display.Input != b.Display.Input || len(history.displays) != 1 {
		t.Fatal("identical definitions were decoded independently")
	}
	if err := history.Decode([]byte(strings.Replace(first, "Lire", "Ouvrir", 1)), &c); err != nil {
		t.Fatal(err)
	}
	if c.Display.Locales["fr"] != "Ouvrir" || a.Display.Locales["fr"] != "Lire" || len(history.displays) != 2 {
		t.Fatal("different revisions shared a definition")
	}
	if err := history.Decode([]byte(`{"display":{"label":"Read","unknown":true}}`), &d); err == nil || len(history.displays) != 2 {
		t.Fatal("invalid display bypassed strict decoding")
	}
	if err := Decode([]byte(first), &d); err != nil {
		t.Fatal(err)
	}
	if a.Display.Input == d.Display.Input {
		t.Fatal("ordinary decode retained history state")
	}
}

func TestHistoryDecoderBoundsDisplayIndex(t *testing.T) {
	var history HistoryDecoder
	var entry historyEntry
	decode := func(label string) {
		t.Helper()
		if err := history.Decode([]byte(fmt.Sprintf(`{"display":{"label":%q}}`, label)), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Display.Label != label {
			t.Fatal("unexpected label")
		}
	}
	decode(strings.Repeat("a", 17<<10))
	if len(history.displays) != 0 {
		t.Fatal("indexed oversized display")
	}
	for i := range 128 {
		decode(fmt.Sprint(i))
	}
	if len(history.displays) != 64 {
		t.Fatalf("indexed %d definitions", len(history.displays))
	}
}
