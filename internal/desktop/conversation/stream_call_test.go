package conversation

import (
	"fmt"
	"reflect"
	"testing"
)

func TestStreamCallComparison(t *testing.T) {
	// Every exported scalar is observable. Catch new fields accidentally
	// missing from the fast comparison, even when they default to zero.
	for _, sample := range []any{Call{}, Output{}} {
		typ := reflect.TypeOf(sample)
		for i := range typ.NumField() {
			field := typ.Field(i)
			if !field.IsExported() {
				continue
			}
			a, b := Call{}, Call{}
			value := reflect.ValueOf(&b).Elem()
			if _, output := sample.(Output); output {
				a.Output, b.Output = &Output{}, &Output{}
				value = reflect.ValueOf(b.Output).Elem()
			}
			dst := value.Field(i)
			switch dst.Kind() {
			case reflect.Bool:
				dst.SetBool(true)
			case reflect.String:
				dst.SetString("changed")
			case reflect.Uint, reflect.Uint8, reflect.Uint64:
				dst.SetUint(1)
			case reflect.Int:
				dst.SetInt(1)
			case reflect.Pointer:
				dst.Set(reflect.New(dst.Type().Elem()))
			case reflect.Slice:
				dst.Set(reflect.MakeSlice(dst.Type(), 1, 1))
			case reflect.Func:
				dst.Set(reflect.MakeFunc(dst.Type(), func([]reflect.Value) []reflect.Value { panic("unexpected callback") }))
			default:
				t.Fatalf("add a comparison case for %s.%s", typ, field.Name)
			}
			if sameCall(a, b) || sameCall(b, a) {
				t.Errorf("%s.%s did not invalidate the call", typ, field.Name)
			}
		}
	}
}

func BenchmarkTranscriptCallComparison(b *testing.B) {
	var blocks, snapshot []Block
	for i := range 512 {
		key := fmt.Sprintf("call-%d", i)
		blocks = append(blocks, Block{Kind: ToolsBlock, Calls: []Call{{
			ID: key, Name: "read_file", Label: "Read", Detail: "source.go", DetailRevision: key,
			Output: &Output{Text: "Preview", Paths: []string{"source.go"}},
			Load:   func(func(*Output)) func() { return nil },
		}}})
	}
	if !captureBlocks(&snapshot, blocks, 1) {
		b.Fatal("snapshot rejected")
	}
	b.ReportAllocs()
	for b.Loop() {
		if !matchesBlocks(snapshot, blocks) {
			b.Fatal("unchanged calls invalidated the transcript")
		}
	}
}
