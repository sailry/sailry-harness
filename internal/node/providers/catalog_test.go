package providers

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCatalogRejectsEmptySnapshot(t *testing.T) {
	if _, err := ParseCatalog([]byte(`{"fixture":{"models":{}}}`)); err == nil {
		t.Fatal("empty catalog could replace usable model metadata")
	}
}

func TestCatalogModelInputModalities(t *testing.T) {
	for _, row := range []struct {
		field string
		want  []string
	}{
		{field: ""},
		{field: `,"modalities":{"input":null}`},
		{field: `,"modalities":{"input":[]}`, want: []string{}},
		{field: `,"modalities":{"input":["text","image","video","audio","pdf"]}`, want: []string{"text", "image", "video", "audio", "pdf"}},
	} {
		model, err := CatalogModel(json.RawMessage(`{"id":"fixture","tool_call":false,"reasoning":true` + row.field + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(model.Inputs, row.want) || model.Tools == nil || *model.Tools || model.Reasoning == nil || !*model.Reasoning {
			t.Fatalf("catalog metadata for %s = %+v, want inputs %#v and independent capabilities", row.field, model, row.want)
		}
	}
	for _, kind := range []string{"PDF", "application/pdf", " images ", "tool_call", "reasoning"} {
		if _, err := CatalogModel(json.RawMessage(`{"id":"fixture","modalities":{"input":["` + kind + `"]}}`)); err == nil {
			t.Errorf("catalog accepted unsupported input %q", kind)
		}
	}
}

func BenchmarkCanonicalModelIndex(b *testing.B) {
	catalog, err := BundledCatalog()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		buildCanonicalModelIndex(catalog)
	}
}

func TestCanonicalIndexFromValidatedEntries(t *testing.T) {
	raw := []byte(`{"fixture":{"models":{"one":{"id":"vendor/one","canonical_model_id":"base/one-v2","name":" Model One ","modalities":{"output":["image"]},"last_updated":"2026-02-01"},"two":{"id":"vendor/two"}}}}`)
	catalog, err := ParseCatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	index := buildCanonicalModelIndex(catalog)
	if one := index["one"]; one.ID != "one-v2" || one.Name != "Model One" || one.Kind != "image" || one.ReleaseDate != "2026-02-01" {
		t.Fatalf("lost display metadata: %+v", one)
	}
	if two := index["two"]; two.ID != "two" || two.Name != "vendor/two" {
		t.Fatalf("lost fallback name: %+v", two)
	}
}
