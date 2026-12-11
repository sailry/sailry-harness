package memorynode

import "testing"

func BenchmarkIsCued(b *testing.B) {
	samples := []string{
		"Fix the panic in internal/node/agent/engine/turn.go",
		"Next time always run go vet before pushing",
		"请记住以后发布前先跑 archcheck",
		"帮我看一下这个报错是什么原因",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for _, s := range samples {
			_ = isCued(s)
		}
	}
}
