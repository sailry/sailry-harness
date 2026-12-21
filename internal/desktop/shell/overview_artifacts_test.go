package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type retainedArtifactSource struct {
	ConversationActions
	ArtifactContext
	reads int
}

func (s *retainedArtifactSource) ProjectArtifacts() ArtifactContext {
	s.reads++
	return s.ArtifactContext
}

func TestOverviewArtifactsInPlace(t *testing.T) {
	var app App
	var mounted ArtifactContext
	var mounts, releases int
	app.nativePages = []NativePage{{ArtifactAction: func(_ *ui.Context, scope ArtifactContext) {
		mounted = scope
		mounts++
		ui.OnCleanup(func() { releases++ })
	}}}
	source := &retainedArtifactSource{}
	source.Node, source.Project, source.Session = "local", "design", "chat"
	source.Paths = []string{"first.pdf"}
	entry := &overviewPopover{act: source, shown: true}
	var executed string
	bind := func(label string) {
		source.Execute = func(protocol.Command, func(*ui.Context, protocol.Output, error)) { executed = label }
	}
	bind("first")
	visible := ui.NewSignal(true)
	tt := uitest.New(func(c *ui.Context) {
		ui.Show(visible, func() { app.overviewArtifacts(c, source.Session, entry) })
	}, 320, 200, 1, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	defer checkShellSignals(t, tt)
	tt.Frame()
	if mounts != 1 || mounted.Execute == nil {
		t.Fatal("missing initial action")
	}
	first := mounted
	bind("rebound")
	app.NotifySession(source.Session)
	tt.Frame()
	first.Execute(protocol.Command{}, nil)
	if executed != "rebound" || mounts != 1 || releases != 0 {
		t.Fatal("callback update remounted the picker or kept the old action")
	}
	// Both the action pointer and the backing array stay the same.
	source.Paths[0] = "second.pdf"
	app.NotifySession(source.Session)
	tt.Frame()
	if mounts != 2 || releases != 1 || first.Paths[0] != "first.pdf" || mounted.Paths[0] != "second.pdf" {
		t.Fatal("in-place path update did not replace just the artifact controls")
	}
	previous := mounted
	source.Project = "other"
	bind("other")
	app.NotifySession(source.Session)
	tt.Frame()
	previous.Execute(protocol.Command{}, nil)
	if executed != "rebound" || mounted.Project != "other" || mounts != 3 || releases != 2 {
		t.Fatal("an old picker was redirected to the new owner")
	}
	reads := source.reads
	app.NotifySession(source.Session)
	visible.Set(false)
	tt.Frame()
	app.NotifySession(source.Session)
	tt.Frame()
	if source.reads != reads || releases != 3 {
		t.Fatal("unmounted artifact controls retained a pending refresh or subscription")
	}
}
