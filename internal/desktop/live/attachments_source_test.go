package live

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLocalAttachmentSourceRejections(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, test := range []struct {
		name, path, key string
		code            protocol.ErrorCode
		cause           error
	}{
		{"directory", root, "files_upload_directory", protocol.ErrorCodeInvalidRequest, nil},
		{"relative", "relative.txt", "files_upload_source", protocol.ErrorCodeInvalidRequest, nil},
		{"missing", filepath.Join(root, "missing.txt"), "files_upload_source", "", os.ErrNotExist},
	} {
		t.Run(test.name, func(t *testing.T) {
			source, err := localSource(t.Context(), test.path, nil, "")
			var sourceError *attachmentSourceError
			if !errors.As(err, &sourceError) || sourceError.key != test.key || faultCode(err) != test.code || source.reader != nil {
				t.Fatalf("source rejection lost its outcome: source %+v, error %v", source, err)
			}
			if test.cause != nil && !errors.Is(err, test.cause) {
				t.Fatalf("source rejection lost its I/O cause: %v", err)
			}
		})
	}
}

func TestDraftAttachmentSourceRejections(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct {
		name, path, key, reason, code string
		level                         slog.Level
	}{
		{"directory", root, "files_upload_directory", "directory", "invalid_request", slog.LevelWarn},
		{"relative", "relative.txt", "files_upload_source", "not_absolute", "invalid_request", slog.LevelError},
		{"missing", filepath.Join(root, "missing.txt"), "files_upload_source", "read_failed", "internal", slog.LevelError},
	} {
		t.Run(test.name, func(t *testing.T) {
			testDraftAttachmentSourceRejection(t, test.path, test.key, test.reason, test.code, test.level)
		})
	}
}

func testDraftAttachmentSourceRejection(t *testing.T, path, key, reason, code string, level slog.Level) {
	t.Helper()
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	var mu sync.Mutex
	var records []struct {
		level  slog.Level
		fields logging.Fields
	}
	logging.SetReport(func(level slog.Level, fields logging.Fields) {
		operation, _ := fields["operation"].(string)
		if fields["area"] != "desktop" || !strings.HasPrefix(operation, "files_upload_") {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		records = append(records, struct {
			level  slog.Level
			fields logging.Fields
		}{level, fields})
	})
	defer logging.SetReport(nil)
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	transport := &conversationTestTransport{snapshot: snapshot, conversation: protocol.DefaultConversationSnapshot()}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r, err := NewWithPreferences(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "preferences.json")))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.newDraft(nil)
	draft := r.App.Sidebar.Selected
	cv, comp := r.App.Data.Find(draft), r.App.Composer(draft)
	var view *ui.Context
	var actions *conversationActions
	run := windowActions(t, 660, 480)
	tester := func() {
		run(func(c *ui.Context) {
			view = c
			r.drain(c)
			_, action := r.conversation(c, cv, comp)
			actions = action.(*conversationActions)
			r.finishFrame()
		})
	}
	settle := func() {
		for range 6 {
			r.workers.Wait()
			tester()
		}
	}
	settle()
	comp.AttachPaths(view, []string{path}, actions)
	if len(comp.Attachments) != 1 || comp.Attachments[0].Status != composer.Preparing {
		t.Fatalf("source was not staged for asynchronous validation: %+v", comp.Attachments)
	}
	settle()
	mu.Lock()
	if len(records) != 1 || records[0].level != level || records[0].fields["operation"] != key || records[0].fields["reason"] != reason || records[0].fields["code"] != code {
		t.Errorf("source refusal diagnostics = %+v; want %v, %s, %s, %s", records, level, key, reason, code)
	} else {
		safe := logging.Remote(records[0].fields)
		if safe["cause_code"] != "attachment_"+reason || safe["operation"] != key || safe["code"] != code || safe["detail"] != nil || safe["reason"] != nil {
			t.Errorf("remote source diagnostics lost their bounded cause or exposed local fields: %v", safe)
		}
	}
	mu.Unlock()
	if len(comp.Attachments) != 1 {
		t.Fatalf("source rejection removed its card: %+v", comp.Attachments)
	}
	attachment := comp.Attachments[0]
	record := r.attachments.items[attachment]
	if attachment.Path != path || attachment.Status != composer.Failed || attachment.Error != key || record == nil || record.running || record.pending != nil || record.ready != nil {
		t.Fatalf("source rejection lost its failed, removable card: %+v, record %+v", attachment, record)
	}
	actions.Discard(attachment)
	settle()
	if len(comp.Attachments) != 0 || r.attachments.items[attachment] != nil {
		t.Fatal("the rejected source card could not be removed")
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	for _, request := range transport.requests {
		switch request.Command.Kind {
		case "upload_attachment", "finish_attachment_upload", "discard_attachment":
			t.Errorf("rejected source reached the Node: %s", request.Command.Kind)
		}
	}
}

func TestAttachmentSourceInvalidRequestsRemainErrors(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	var severity slog.Level
	var fields logging.Fields
	logging.SetReport(func(level slog.Level, values logging.Fields) { severity, fields = level, values })
	defer logging.SetReport(nil)
	for _, test := range []struct {
		name string
		err  error
	}{
		{"upload descriptor", fileActionFault(protocol.ErrorCodeInvalidRequest, "attachment upload descriptor changed")},
		{"unclassified source", &attachmentSourceError{key: "files_upload_source", err: fileActionFault(protocol.ErrorCodeInvalidRequest, "unclassified source failure")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields = nil
			shown := false
			tester := mountFixtureWindow(t, func(c *ui.Context) {
				if !shown {
					shown = true
					c.Post(func() { (&Runtime{}).attachmentOutcome(c, test.err) })
				}
			}, 400, 200, "", ui.TesterOptions{})
			tester.Frame()
			if fields == nil || severity != slog.LevelError || fields["code"] != "invalid_request" {
				t.Fatalf("an invalid request was incorrectly downgraded: %v, %v", severity, fields)
			}
		})
	}
}

func TestFolderAttachmentRejectionsWarnWithoutInternalSentryError(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	var severity slog.Level
	var fields logging.Fields
	logging.SetReport(func(level slog.Level, values logging.Fields) { severity, fields = level, values })
	defer logging.SetReport(nil)

	emptyDir := t.TempDir()
	tooManyDir := t.TempDir()
	for i := range 3 {
		if err := os.WriteFile(filepath.Join(tooManyDir, fmt.Sprintf("f%d.txt", i)), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tooLargeDir := t.TempDir()
	largeFile, err := os.Create(filepath.Join(tooLargeDir, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := largeFile.Truncate(attachmentMaximum + 1); err != nil {
		largeFile.Close()
		t.Fatal(err)
	}
	largeFile.Close()

	tooManyDirs := t.TempDir()
	for i := range maxPickedDirectories {
		if err := os.Mkdir(filepath.Join(tooManyDirs, fmt.Sprint(i)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tooManyDirs, "a.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		dir        string
		capacity   int
		wantReason string
		wantOp     string
	}{
		{"empty directory", emptyDir, composer.MaxAttachments, "empty_directory", "files_upload_source"},
		{"exceeds capacity", tooManyDir, 2, "too_many", "chat_attachment_limit"},
		{"exceeds size", tooLargeDir, composer.MaxAttachments, "too_large", "files_upload_too_large"},
		{"exceeds directories", tooManyDirs, composer.MaxAttachments, "too_large", "files_upload_too_large"},
	}

	symlinkDir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(symlinkDir, "outside")); err == nil {
		cases = append(cases, struct {
			name       string
			dir        string
			capacity   int
			wantReason string
			wantOp     string
		}{"symlink in folder", symlinkDir, composer.MaxAttachments, "special_source", "files_upload_special_source"})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, pickErr := collectPicked(t.Context(), view.PickDirectory, []string{tc.dir}, tc.capacity)
			if pickErr == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			var sourceError *attachmentSourceError
			if !errors.As(pickErr, &sourceError) || sourceError.reason != tc.wantReason {
				t.Fatalf("expected attachmentSourceError reason=%q, got %T (%v)", tc.wantReason, pickErr, pickErr)
			}
			fields = nil
			shown := false
			tester := mountFixtureWindow(t, func(c *ui.Context) {
				if !shown {
					shown = true
					c.Post(func() { (&Runtime{}).attachmentOutcome(c, pickErr) })
				}
			}, 400, 200, "", ui.TesterOptions{})
			tester.Frame()
			if fields == nil || severity != slog.LevelWarn || fields["operation"] != tc.wantOp || fields["reason"] != tc.wantReason {
				t.Fatalf("expected warn log operation=%q reason=%q, got level=%v fields=%v", tc.wantOp, tc.wantReason, severity, fields)
			}
		})
	}
}
