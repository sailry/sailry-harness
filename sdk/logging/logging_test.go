package logging_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	internalLogging "github.com/sailry/sailry-harness/internal/node/logging"
	sdklogging "github.com/sailry/sailry-harness/sdk/logging"
)

func TestEmitWritesAllowlistedFieldsAndTriggersReport(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profile")
	stop, err := internalLogging.Install(dir, "host")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	defer stop()

	var mu sync.Mutex
	var reported []struct {
		level  slog.Level
		fields internalLogging.Fields
	}
	internalLogging.SetReport(func(level slog.Level, fields internalLogging.Fields) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, struct {
			level  slog.Level
			fields internalLogging.Fields
		}{level: level, fields: fields})
	})
	defer internalLogging.SetReport(nil)

	sdklogging.Warn("tasks", "migrate",
		sdklogging.Reason("incomplete"),
		sdklogging.Count(3),
		slog.String("secret_token", "should_drop"),
	)

	path, err := internalLogging.CurrentFile()
	if err != nil {
		t.Fatalf("CurrentFile: %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	text := string(body)
	for _, want := range []string{"WARN host", "area=tasks", "operation=migrate", "reason=incomplete", "count=3"} {
		if !strings.Contains(text, want) {
			t.Fatalf("current.log missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "secret_token") || strings.Contains(text, "should_drop") {
		t.Fatalf("current.log leaked non-allowlisted attribute:\n%s", text)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(reported) != 1 {
		t.Fatalf("expected 1 report callback, got %d", len(reported))
	}
	if reported[0].level != slog.LevelWarn {
		t.Fatalf("expected WARN level, got %v", reported[0].level)
	}
	if reported[0].fields["area"] != "tasks" || reported[0].fields["operation"] != "migrate" {
		t.Fatalf("unexpected reported fields: %#v", reported[0].fields)
	}
	if _, leaked := reported[0].fields["secret_token"]; leaked {
		t.Fatalf("report callback leaked non-allowlisted field: %#v", reported[0].fields)
	}
}
