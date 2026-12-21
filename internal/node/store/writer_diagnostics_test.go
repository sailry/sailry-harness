package store

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
)

func TestSlowWriteDiagnostics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const query = "SELECT 'private-sql'"
		handle, _ := writerFailureFixture(t, &readAdmissionScript{t: t, steps: []readAdmissionStep{
			{query: "BEGIN IMMEDIATE"}, {query: "SAVEPOINT sailry_job"}, {query: "RELEASE sailry_job"}, {query: "COMMIT"},
			{query: "BEGIN IMMEDIATE", before: func() { time.Sleep(2 * time.Second) }},
			{query: "SAVEPOINT sailry_job"}, {query: query}, {query: "RELEASE sailry_job"},
			{query: "SAVEPOINT sailry_job"}, {query: "ROLLBACK TO sailry_job"}, {query: "RELEASE sailry_job"},
			{query: "COMMIT", before: func() { time.Sleep(5 * time.Second) }},
		}})
		if err := handle.Write(t.Context(), func(*sql.Conn) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if err := handle.leases.Acquire(t.Context(), allLeases); err != nil {
			t.Fatal(err)
		}
		entered := make(chan struct{})
		first := make(chan error, 1)
		go func() {
			first <- handle.Write(t.Context(), func(conn *sql.Conn) error {
				close(entered)
				time.Sleep(3 * time.Second)
				_, err := conn.ExecContext(t.Context(), query)
				return err
			})
		}()
		time.Sleep(time.Second)
		handle.leases.Release(allLeases)
		<-entered
		failure := errors.New("private-error")
		err := handle.Write(t.Context(), func(*sql.Conn) error {
			time.Sleep(4 * time.Second)
			return failure
		})
		if err != failure {
			t.Fatalf("second result: %v", err)
		}
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		path, err := logging.CurrentFile()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, field := range []string{"area=storage", "operation=slow_write", "caller=writer_diagnostics_test.go:", "commit_us=5000000", "batch_size=2"} {
			if strings.Count(text, field) != 2 {
				t.Errorf("expected two %q records: %s", field, text)
			}
		}
		for _, field := range []string{"duration_us=15000000", "duration_us=12000000", "acquire_us=1000000 queue_us=0 begin_us=2000000",
			"acquire_us=0 queue_us=3000000 begin_us=0", "callback_us=3000000 batch_wait_us=4000000", "callback_us=4000000 batch_wait_us=0"} {
			if !strings.Contains(text, field) {
				t.Errorf("missing %q: %s", field, text)
			}
		}
		if strings.Contains(text, "private-") || strings.Contains(text, "store/") {
			t.Errorf("unexpected SQL, error or source path: %s", text)
		}
	})
}
