package icons

import "testing"

func TestFileTypeIconMatchesCommonLanguages(t *testing.T) {
	cases := []struct {
		target string
		want   *uiSVGCheck
	}{
		{"file:///workspace/example/.github/scripts/test_bootstrap.py#L540-L567", &uiSVGCheck{fileIconPython}},
		{"apps/mobile/tool/prepare.dart#L1-L22", &uiSVGCheck{fileIconDart}},
		{"auth.go:31-43", &uiSVGCheck{fileIconGo}},
		{"go.mod", &uiSVGCheck{fileIconGo}},
		{"justfile", &uiSVGCheck{fileIconShell}},
		{"Dockerfile", &uiSVGCheck{fileIconDocker}},
		{"src/App.tsx", &uiSVGCheck{fileIconReact}},
		{"src/index.ts", &uiSVGCheck{fileIconTypeScript}},
		{"config.yml", &uiSVGCheck{fileIconYAML}},
		{"README.md", &uiSVGCheck{fileIconMarkdown}},
		{"unknown.bin", &uiSVGCheck{fileIconGeneric}},
	}
	for _, tc := range cases {
		got := FileTypeIcon(tc.target)
		if got == nil {
			t.Fatalf("FileTypeIcon(%q) = nil", tc.target)
		}
		if got != tc.want.svg {
			t.Fatalf("FileTypeIcon(%q) returned unexpected icon", tc.target)
		}
	}
}

type uiSVGCheck struct{ svg any }
