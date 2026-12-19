package protocol

import (
	"encoding/json"
	"fmt"
	"reflect"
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

type historyPresentation struct {
	Displays  map[string]ToolDisplay      `json:"displays"`
	Groupings map[string]ToolGrouping     `json:"groupings"`
	Tools     map[string]ToolPresentation `json:"tools"`
}

func (v *historyPresentation) DecodeJSON(d *Decoder) error { return d.Object(v, nil, true) }

func TestHistoryDecoderSharesPresentationMaps(t *testing.T) {
	const row = `{"displays":{"read":{"label":"Read"}},"groupings":{"read":"sequence"},"tools":{"read":"details"}}`
	var h HistoryDecoder
	decode := func(data string) historyPresentation {
		t.Helper()
		buf := []byte(data)
		var got, want historyPresentation
		if err := h.Decode(buf, &got); err != nil {
			t.Fatal(err)
		}
		clear(buf)
		if err := Decode([]byte(data), &want); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("history differs from ordinary decoding: %+v, want %+v, error %v", got, want, err)
		}
		return got
	}
	a, b := decode(row), decode(row)
	if reflect.ValueOf(a.Displays).Pointer() != reflect.ValueOf(b.Displays).Pointer() ||
		reflect.ValueOf(a.Groupings).Pointer() != reflect.ValueOf(b.Groupings).Pointer() ||
		reflect.ValueOf(a.Tools).Pointer() != reflect.ValueOf(b.Tools).Pointer() {
		t.Fatal("identical presentation maps were not shared")
	}
	decode(strings.Replace(row, "Read", "Open", 1))
	decode(strings.ReplaceAll(row, "read", "other"))
	decode(strings.Replace(row, "sequence", "standalone", 1))
	decode(strings.Replace(row, "details", "content", 1))
	if err := h.Decode([]byte(strings.Replace(row, "details", "unknown", 1)), new(historyPresentation)); err == nil {
		t.Fatal("invalid presentation bypassed validation")
	}
	before := len(h.maps)
	decode(strings.Replace(row, "Read", strings.Repeat("a", 17<<10), 1))
	if len(h.maps) != before {
		t.Fatal("indexed an oversized presentation map")
	}
	for i := range 80 {
		decode(strings.Replace(row, "Read", fmt.Sprint(i), 1))
	}
	if len(h.maps) != 64 || a.Displays["read"].Label != "Read" {
		t.Fatal("unbounded index or changed historical display")
	}
}

type historyString struct {
	Text string `json:"text"`
}

func (v *historyString) DecodeJSON(d *Decoder) error { return d.Object(v, []string{"text"}, true) }

func TestHistoryDecoderRepeatedText(t *testing.T) {
	var history HistoryDecoder
	text := strings.Repeat("value", 1024)
	var a, b, c historyString
	row, err := json.Marshal(historyString{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	escaped := strings.Replace(string(row), "value", `\u0076alue`, 1)
	if err := history.Decode(row, &a); err != nil {
		t.Fatal(err)
	}
	clear(row)
	if err := history.Decode([]byte(escaped), &b); err != nil {
		t.Fatal(err)
	}
	if a.Text != text || b.Text != text || len(history.text) != 1 || history.textBytes != len(text) {
		t.Fatal("identical text was not reused")
	}
	if err := history.Decode([]byte(strings.Replace(escaped, "alue", "alum", 1)), &c); err != nil {
		t.Fatal(err)
	}
	if a.Text != text || b.Text != text || c.Text == text || len(history.text) != 2 {
		t.Fatal("history text changed after buffer reuse")
	}
	for i := range 600 {
		row, err := json.Marshal(historyString{Text: fmt.Sprint(i, text)})
		if err != nil {
			t.Fatal(err)
		}
		if err := history.Decode(row, &c); err != nil {
			t.Fatal(err)
		}
	}
	if len(history.text) > 512 || history.textBytes > 8<<20 {
		t.Fatal("unbounded history text index")
	}
}
