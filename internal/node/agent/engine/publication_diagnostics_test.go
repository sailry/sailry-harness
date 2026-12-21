package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
)

func TestSlowPublicationDiagnostics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		r := &Runtime{}
		unlock := r.LockPublication()
		owner := r.publicationOwner.Load()
		time.Sleep(time.Second)
		unlock()
		if owner == 0 || r.publicationOwner.Load() != 0 {
			t.Fatal("publication owner not scoped to lock lifetime")
		}
		unlock = r.LockPublication()
		caller := r.publicationOwner.Load()
		unlock()
		// Mutex waits do not advance the synctest clock. Supply the elapsed
		// wait separately, using two real lock sites.
		observePublication(caller, owner, 2*time.Second, 0)
		path, err := logging.CurrentFile()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Count(text, "operation=slow_publication") != 2 || strings.Count(text, "area=agent") != 2 {
			t.Fatalf("expected only slow hold and slow wait: %s", text)
		}
		if caller == owner || !strings.HasPrefix(publicationSite(owner), "publication_diagnostics_test.go:") {
			t.Fatal("missing distinct acquisition sites")
		}
		for _, field := range []string{"duration_us=1000000", "duration_us=2000000", "holder=" + publicationSite(owner) + " wait_us=0 hold_us=1000000",
			"holder=" + publicationSite(caller) + " wait_us=2000000 hold_us=0 owner_at_entry=" + publicationSite(owner)} {
			if !strings.Contains(text, field) {
				t.Errorf("missing %q: %s", field, text)
			}
		}
	})
}
