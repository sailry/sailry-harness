package tokens

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/pkoukk/tiktoken-go"
	loader "github.com/pkoukk/tiktoken-go-loader"
)

func TestCountMatchesO200K(t *testing.T) {
	tiktoken.SetBpeLoader(loader.NewOfflineLoader())
	reference, err := tiktoken.GetEncoding(tiktoken.MODEL_O200K_BASE)
	if err != nil {
		t.Fatal(err)
	}
	check := func(s string) {
		t.Helper()
		want := len(reference.Encode(s, []string{"all"}, nil))
		if got := Text(s); got != uint64(want) {
			t.Fatalf("count(%q) = %d, want %d", s, got, want)
		}
	}
	for _, s := range []string{
		"", "hello world!", "\t \r\n \t\t\n\n  A   B  ", "\x00\xff\xfe\xc2\xbb", "\u4e2d\u6587\u6d4b\u8bd5\U0001F680\u0301", "don't I've I'm",
		strings.Repeat("Abc", 600), strings.Repeat("x", 1025), strings.Repeat(" ", 2048),
		strings.Repeat("\u4e2d\u6587\u6d4b\u8bd5", 307),
		"<|endoftext|><|endofprompt|> x<|endoftext|>", "<|fim_prefix|>",
		"\u2160\u00a0\u0085\v\f \r\n\u2028 \u2029 a\tb\u3000\u3000c", "I'\u017f he's hello'LL",
	} {
		check(s)
	}
	letters := rand.New(rand.NewPCG(11, 5))
	// Exercise one long piece at a time, including non-power-of-two
	// lengths where equal-ranked candidates span different tree levels.
	for _, size := range []int{255, 256, 257, 511, 512, 513, 1023, 1024, 1025} {
		check(strings.Repeat("a", size))
		const alphabet = "abcde"
		var word strings.Builder
		for range size {
			word.WriteByte(alphabet[letters.IntN(len(alphabet))])
		}
		check(word.String())
	}
	rng := rand.New(rand.NewPCG(5, 9))
	choices := []string{
		"\u4e2d", "\u65e5", "\u200d", "\u00df", "\u0300", "\u00a0", "\u0130", "\u2075", "\u091c", "\u064a",
		"\U0001F469\u200d\U0001F4BB", "\u00c7", "\u2007",
		"\t", "\n", "\r", " ", "  ", "   ", "/", "\\", "\v", "\f",
		"<|endoftext|>", "<|endofprompt|>", "?", "A", "word", "ASDF", "0", "123456", "'t", "'s", "'RE", "'\u017f", ":", ",", "[]", "\x01",
	}
	for range 512 {
		var sample strings.Builder
		for range 32 {
			sample.WriteString(choices[rng.IntN(len(choices))])
		}
		check(sample.String())
	}
}

func BenchmarkTextHistory(b *testing.B) {
	text := strings.Repeat("The workspace has 231 files. Read tools.go and inspect the result.\nfunc (r *Runtime) run(x int) error { return nil }\n\u4e2d\u6587\u6d4b\u8bd5 2026  hello!\n", 32) + "<|endoftext|>"
	Text(text)
	b.SetBytes(int64(len(text)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Text(text)
	}
}

func BenchmarkTextLongPiece(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"Chinese", strings.Repeat("\u4e2d\u6587\u6d4b\u8bd5", 2048)},
		{"Repeated", strings.Repeat("x", 24576)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			Text(tc.text)
			b.SetBytes(int64(len(tc.text)))
			b.ReportAllocs()
			for b.Loop() {
				Text(tc.text)
			}
		})
	}
}
