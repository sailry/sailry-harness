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

type historyPayload struct {
	Value json.RawMessage `json:"value"`
}

func (v *historyPayload) DecodeJSON(d *Decoder) error { return d.Object(v, nil, true) }

// Repeated tool reads may refer to the same file revision. Distinct reads
// measure the extra cost when no two payloads can share a backing array.
func BenchmarkHistoryRawPayloads(b *testing.B) {
	for _, distinct := range []bool{false, true} {
		b.Run(fmt.Sprintf("distinct=%t", distinct), func(b *testing.B) {
			var rows [128][]byte
			text := strings.Repeat("source line\n", 1024)
			for i := range rows {
				revision := 1
				if distinct {
					revision += i
				}
				rows[i] = fmt.Appendf(nil, `{"value":{"revision":%d,"text":%q}}`, revision, text)
			}
			b.ReportAllocs()
			for b.Loop() {
				var h HistoryDecoder
				var got [len(rows)]historyPayload
				for i, row := range rows {
					if err := h.Decode(row, &got[i]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

func TestHistoryRawPayloadOwnership(t *testing.T) {
	var h HistoryDecoder
	decode := func(v string, history bool) []byte {
		t.Helper()
		row := []byte(`{"value":` + v + `}`)
		var got historyPayload
		var err error
		if history {
			err = h.Decode(row, &got)
		} else {
			err = Decode(row, &got)
		}
		clear(row)
		if err != nil || string(got.Value) != v {
			t.Fatalf("lost payload of size %d: %v", len(v), err)
		}
		return got.Value
	}
	text := strings.Repeat("x", 2048)
	first := `{"text":"` + text + `"}`
	a, b := decode(first, true), decode(first, true)
	if &a[0] != &b[0] || len(a) != cap(a) || len(h.raw) != 1 {
		t.Fatal("expected shared, clipped history payload")
	}
	other := `{"text":"` + text + `!"}`
	c := decode(other, true)
	if &c[0] == &a[0] || string(a) != first {
		t.Fatal("different payload changed an earlier record")
	}
	ordinary := decode(first, false)
	clear(ordinary)
	if string(a) != first {
		t.Fatal("ordinary decode changed a history payload")
	}
	var fresh HistoryDecoder
	fresh.rawBytes = (8 << 20) - len(first) + 1
	if got := fresh.rawMessage([]byte(first)); string(got) != first || len(fresh.raw) != 0 {
		t.Fatal("indexed a payload beyond the byte limit")
	}
	for i := range 520 {
		decode(fmt.Sprintf(`{"id":%d,"text":"%s"}`, i, text), true)
	}
	if len(h.raw) != 512 || h.rawBytes > 8<<20 {
		t.Fatalf("raw index has %d entries, %d bytes", len(h.raw), h.rawBytes)
	}
}
