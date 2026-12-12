package logging

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRepeatedInstallReleasesWriters(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	for range 12 {
		stop, err := Install(profile, "host")
		if err != nil {
			t.Fatal(err)
		}
		Emit(slog.LevelInfo, slog.String("area", "command"))
		file := installed.Load().file
		stop()
		select {
		case <-file.done:
		default:
			t.Fatal("rotation worker still running after close")
		}
		if file.file != nil {
			t.Fatal("active log is still open")
		}
	}
}

func TestClosedLogHandlerCannotReopenOrReport(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	stop, err := Install(profile, "host")
	if err != nil {
		t.Fatal(err)
	}
	old := slog.Default()
	Emit(slog.LevelInfo, slog.String("area", "command"))
	path, err := CurrentFile()
	stop()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stop, err = Install(filepath.Join(t.TempDir(), "other"), "host")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	called := false
	SetReport(func(slog.Level, Fields) { called = true })
	defer SetReport(nil)
	old.Error(Target, "area", "command")
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if called || before.Size() != after.Size() {
		t.Fatalf("closed handler called new receiver: %v, extra bytes: %d", called, after.Size()-before.Size())
	}
}

func TestArchiveRetentionAfterClose(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	stop, err := Install(profile, "host")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	dir := installed.Load().directory
	for i := range 7 {
		timestamp := time.Now().UTC().Add(-time.Duration(i+1) * time.Hour)
		name := "current-" + timestamp.Format(archiveTime) + ".log"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	Emit(slog.LevelInfo, slog.String("area", "command"))
	stop()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	for _, entry := range entries {
		if entry.Name() == current || entry.Name() == lockName {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".log.gz") {
			t.Fatal("unexpected archive", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(gz)
		if err != nil || gz.Close() != nil || string(decoded)+".gz" != entry.Name() {
			t.Fatal("archive corruption", entry.Name())
		}
		count++
	}
	if count != retainedFiles-1 {
		t.Fatalf("got %d backups", count)
	}
}

func TestConcurrentLogShutdown(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	for range 8 {
		stop, err := Install(profile, "host")
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		start := make(chan struct{})
		writer := slog.Default()
		for range 32 {
			group.Go(func() {
				<-start
				for range 64 {
					writer.Info(Target, "area", "command")
				}
			})
		}
		close(start)
		Emit(slog.LevelInfo, slog.String("area", "runtime"))
		stop()
		group.Wait()
	}
}
