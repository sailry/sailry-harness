package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
)

func TestManifest(t *testing.T) {
	var output bytes.Buffer
	if err := manifest(&output); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Name, Path, Type, Description string
		Origins                       []string `json:"allowed_origins"`
	}
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "com.sailry.tab" || got.Description == "" || got.Type != "stdio" || len(got.Origins) != 1 || got.Origins[0] != tabbridge.Origin {
		t.Fatalf("unexpected registration: %+v", got)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got.Path) || got.Path != executable {
		t.Fatalf("host path %q, want %q", got.Path, executable)
	}
}
