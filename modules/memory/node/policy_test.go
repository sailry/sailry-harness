package memorynode

import "testing"

func TestIsCuedPlaybookAndCorrectionPatterns(t *testing.T) {
	positive := []string{
		"Please remember that we deploy with just release.",
		"From now on use CGO_ENABLED=0.",
		"Next time run targeted tests before full suite.",
		"Always use go1.27.3 for this repo.",
		"Never run rm -rf on build cache.",
		"请记住以后发布前先跑 archcheck。",
		"下次遇到这个错误直接清理 cache。",
		"避坑：Windows 下不要弹控制台窗口。",
	}
	for _, msg := range positive {
		if !isCued(msg) {
			t.Errorf("isCued(%q) = false, want true", msg)
		}
	}
	negative := []string{
		"",
		"Remember to check line 42 of main.go.",
		"Fix the panic in auth.go.",
		"帮我看一下这个报错。",
	}
	for _, msg := range negative {
		if isCued(msg) {
			t.Errorf("isCued(%q) = true, want false", msg)
		}
	}
}
