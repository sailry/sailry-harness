//go:build darwin || linux || windows

package tabbridge

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPendingDiscovery(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, dir)
	}
	discover := func() []invitation {
		t.Helper()
		var in, out bytes.Buffer
		if err := Write(&in, map[string]bool{"discover": true}); err != nil {
			t.Fatal(err)
		}
		if err := Host(Origin, &in, &out); err != nil {
			t.Fatal(err)
		}
		var list []invitation
		if err := Read(&out, &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	if len(discover()) != 0 {
		t.Fatal("expected no requests")
	}
	page, tabs := invitation{strings.Repeat("a", 32), false}, invitation{strings.Repeat("b", 32), true}
	cancel, err := announce(page.Code, page.Background)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if list := discover(); len(list) != 1 || list[0] != page {
		t.Fatal("page missing")
	}
	cancelTabs, err := announce(tabs.Code, tabs.Background)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelTabs()
	if list := discover(); len(list) != 2 || !slices.Contains(list, page) || !slices.Contains(list, tabs) {
		t.Fatal("requests mixed")
	}
	cancel()
	if list := discover(); len(list) != 1 || list[0] != tabs {
		t.Fatal("stale page")
	}
	root, err := pendingDirectory()
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 {
		t.Fatal("unexpected request files")
	}
	expired := time.Now().Add(-PairTimeout - time.Second)
	if err = os.Chtimes(filepath.Join(root, files[0].Name()), expired, expired); err != nil {
		t.Fatal(err)
	}
	if len(discover()) != 0 {
		t.Fatal("expired invitation")
	}
}
