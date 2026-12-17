package browserextension

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestBundle(t *testing.T) {
	root := t.TempDir()
	path, err := extract(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, ".DS_Store"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if again, err := extract(root); err != nil || again != path {
		t.Fatal("bundle not reusable")
	}
	for _, file := range []string{"manifest.json", "worker.js", "page.js", "background.js", "capture.js", "popup.html", "popup.js", "scene.js", "popup.zh-CN.json"} {
		if _, err := os.Stat(filepath.Join(path, file)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Version string
		Icons   map[string]string
		Action  struct {
			Icons map[string]string `json:"default_icon"`
		}
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "Sailry Browser "+manifest.Version {
		t.Fatal("release folder does not match manifest")
	}
	for _, size := range []int{16, 32, 48, 128} {
		key := strconv.Itoa(size)
		file := manifest.Icons[key]
		if file == "" || manifest.Action.Icons[key] != file {
			t.Fatalf("missing %dpx icon", size)
		}
		data, err := os.ReadFile(filepath.Join(path, file))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != size || cfg.Height != size {
			t.Fatalf("invalid icon %s", file)
		}
	}
	if err := os.WriteFile(filepath.Join(path, "worker.js"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := extract(root); err == nil {
		t.Fatal("accepted a modified worker")
	}
}

func TestSharedPreparation(t *testing.T) {
	conflict := errors.New("registration conflict")
	for _, test := range []struct {
		name          string
		chrome, edge  error
		failedBrowser string
	}{
		{"both", nil, nil, ""},
		{"only chrome", nil, conflict, "Edge"},
		{"only edge", conflict, nil, "Chrome"},
		{"neither", conflict, conflict, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls []string
			result, err := prepare(t.TempDir(), func(browser string) error {
				calls = append(calls, browser)
				if browser == "chrome" {
					return test.chrome
				}
				return test.edge
			})
			if !slices.Equal(calls, []string{"chrome", "edge"}) {
				t.Fatalf("unexpected registrations: %v", calls)
			}
			if test.chrome != nil && test.edge != nil {
				if !errors.Is(err, conflict) || result.Path == "" {
					t.Fatalf("unexpected failure result: %+v %v", result, err)
				}
				return
			}
			if err != nil || result.Path == "" || result.FailedBrowser != test.failedBrowser {
				t.Fatalf("unexpected result: %+v %v", result, err)
			}
		})
	}
}
