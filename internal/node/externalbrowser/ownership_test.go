package externalbrowser

import (
	"testing"

	"github.com/chromedp/cdproto/target"
)

func TestSessionOwnedPages(t *testing.T) {
	pages := []*target.Info{
		{TargetID: "nested", OpenerID: "popup", Type: "page"},
		{TargetID: "foreign-popup", OpenerID: "other", Type: "page"},
		{TargetID: "mine", Type: "page"},
		{TargetID: "popup", OpenerID: "mine", Type: "page"},
		{TargetID: "other", Type: "page"},
		{TargetID: "worker", OpenerID: "mine", Type: "worker"},
	}
	managed := &session{ownedTargets: map[target.ID]bool{"mine": true, "closed": true}}
	if got := managed.ownedPages(pages); len(got) != 3 || got[0] != pages[0] || got[1] != pages[2] || got[2] != pages[3] || len(managed.ownedTargets) != 3 {
		t.Fatalf("unexpected managed targets: %v", managed.ownedTargets)
	}
	attached := &session{attached: true, ownedTargets: map[target.ID]bool{"mine": true}}
	if got := attached.ownedPages(pages); len(got) != 1 || got[0] != pages[2] {
		t.Fatalf("unexpected attached targets: %v", attached.ownedTargets)
	}
	if got := managed.ownedPages(pages[:1]); len(got) != 1 || got[0] != pages[0] || len(managed.ownedTargets) != 1 {
		t.Fatalf("lost live popup or retained stale targets: %v", managed.ownedTargets)
	}
}

func TestLastSessionGuardsProfileUntilShutdown(t *testing.T) {
	var browsers Browsers
	closed := 0
	sb := &sharedBrowser{browsers: &browsers, refs: 2, rootInUse: true, allocCancel: func() {
		closed++
		if browsers.sharedMu.TryLock() {
			browsers.sharedMu.Unlock()
			t.Error("profile can reopen before process cleanup")
		}
	}}
	browsers.shared = sb
	sb.release(true, false)
	if closed != 0 || browsers.shared != sb || sb.rootInUse {
		t.Fatal("closing the root session affected the remaining session")
	}
	sb.release(false, false)
	if closed != 1 || browsers.shared != nil || !browsers.sharedMu.TryLock() {
		t.Fatal("last session did not release the managed profile")
	}
	browsers.sharedMu.Unlock()
}
