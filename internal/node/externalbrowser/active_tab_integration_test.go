//go:build integration && (darwin || linux)

package externalbrowser

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestActiveTabPageIntegration exercises the extension's actual page function
// in an isolated headless browser without CDP. This tests DOM semantics only.
// No extension is installed and no activeTab permission is requested.
func TestActiveTabPageIntegration(t *testing.T) {
	browser := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	if _, err := os.Stat(browser); err != nil {
		browser = ""
		for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
			if path, err := exec.LookPath(name); err == nil {
				browser = path
				break
			}
		}
	}
	if browser == "" {
		t.Skip("no supported browser installed")
	}
	source, err := os.ReadFile("../../../browser/active-tab/extension/page.js")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>Fixture</title>
<input type="password"><input type="file"><button hidden>Hidden</button>
<input id="q" aria-label="Name"><button onclick="document.title = document.getElementById('q').value">Apply</button>
<div style="height:5000px"></div><button>Below</button><script>
%s
const run = (action, args = {}) => runPageAction(location.href, action, args, 'fixture');
const check = (value, name) => { if (!value) { document.title = name; throw Error(name); } };
const full = run('snapshot').result.elements;
check(full.length === 3 && full[2].text === 'Below', 'full');
const shown = run('snapshot', {viewport_only:true}).result.elements;
check(shown.length === 2 && shown[0].label === 'Name' && shown[1].text === 'Apply', 'visible');
check(run('click', {ref:full[1].ref}).error === 'denied', 'stale');
check(run('type', {ref:shown[0].ref, text:'Edited'}).result.success, 'type');
check(run('click', {ref:shown[1].ref}).result.success && document.title === 'Edited', 'click');
check(run('clear', {selector:'#q'}).result.success && document.querySelector('#q').value === '', 'clear');
check(run('snapshot', {max_elements:1}).result.elements.length === 1, 'limit');
document.title = 'Sailry fixture passed';
</script>`, source)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	profile := t.TempDir()
	cmd := exec.CommandContext(ctx, browser, "--headless=new", "--user-data-dir="+profile,
		"--disable-background-networking", "--disable-sync", "--no-first-run", "--no-default-browser-check",
		"--password-store=basic", "--use-mock-keychain", "--dump-dom", server.URL)
	html, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(html, []byte("<title>Sailry fixture passed</title>")) {
		t.Fatalf("page actions failed: %.200s", html)
	}
	if _, err := os.Stat(filepath.Join(profile, "DevToolsActivePort")); !os.IsNotExist(err) {
		t.Fatalf("unexpected debugging port file: %v", err)
	}
}
