package headless

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoTray(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	var stdout bytes.Buffer
	opts := Options{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stdout}
	for _, args := range [][]string{{"serve", "--data-dir", profile, "--tray"}, {"tray", "--data-dir", profile}} {
		code, err := RunContext(t.Context(), args, opts)
		if code == 0 || err == nil || !strings.Contains(err.Error(), "tray unavailable") {
			t.Fatal(code, err)
		}
		if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if code, err := Run([]string{"serve", "--help"}, opts); code != 0 || err != nil || strings.Contains(stdout.String(), "--tray") || !strings.Contains(stdout.String(), "--headless") {
		t.Fatal(code, err, stdout.String())
	}
}
