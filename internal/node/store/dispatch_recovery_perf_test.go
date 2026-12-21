package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDispatchRecoveryReceiptHistory(t *testing.T) {
	f := newDispatchFixture(t, "receipt-history")
	f.write(t, func(ctx context.Context, db *sql.Conn) error {
		for _, n := range []int{0, 10000} {
			if n > 0 {
				if _, err := db.ExecContext(ctx, `WITH RECURSIVE series(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM series WHERE n<?2)
					INSERT INTO requests(caller,id,body,status,result) SELECT ?1,'prior-'||n,zeroblob(256),'completed','{}' FROM series`, f.node[:], n); err != nil {
					return err
				}
			}
			page := DispatchTickState{Recovering: true}
			start := time.Now()
			batch, _, err := page.Page(ctx, db, f.node, 10)
			if err != nil {
				return err
			}
			if len(batch.Work) != 0 || page.After != 0 || page.Recovering {
				return fmt.Errorf("observed unrelated receipts: %+v", page)
			}
			t.Logf("receipts=%d recovery=%v tick=%v", n, page.Recovery, time.Since(start))
		}
		return nil
	})
}

// An admitted, unfinished turn stays running after recovery. A cursor must
// advance past it without re-observing it or claiming new jobs too early.
func TestDispatchRecoveryYieldsBetweenPages(t *testing.T) {
	f := newDispatchFixture(t, "paged")
	var observed, queued protocol.JobID
	f.write(t, func(ctx context.Context, db *sql.Conn) error {
		for i := range recoveryPageSize + 1 {
			handler := f.handler
			if i == 0 {
				handler.Callback.Completion = protocol.DispatchCompletionTurn
			}
			if _, err := enqueueDispatch(ctx, db, &f.reference, handler, f.event(), 1, false); err != nil {
				return err
			}
		}
		work, _, _, err := claimDispatchJobs(ctx, db, f.node, 2)
		if err != nil {
			return err
		}
		if len(work) != recoveryPageSize+1 {
			return fmt.Errorf("claimed %d jobs", len(work))
		}
		observed = work[0].Job
		if _, err := f.admitTurn(ctx, db, work[0].Request); err != nil {
			return err
		}
		return nil
	})
	page := DispatchTickState{Recovering: true}
	f.write(t, func(ctx context.Context, db *sql.Conn) error {
		batch, _, err := page.Page(ctx, db, f.node, 3)
		if err != nil {
			return err
		}
		if !page.Recovering || !batch.Pending || len(batch.Work) != 1 || batch.Work[0].Job != observed {
			return fmt.Errorf("first recovery page: %+v", page)
		}
		return nil
	})
	// An unrelated writer gets a turn before the next recovery page.
	f.write(t, func(ctx context.Context, db *sql.Conn) error {
		job, err := enqueueDispatch(ctx, db, &f.reference, f.handler, f.event(), 4, false)
		queued = job.ID
		return err
	})
	f.write(t, func(ctx context.Context, db *sql.Conn) error {
		batch, _, err := page.Page(ctx, db, f.node, 5)
		if err != nil {
			return err
		}
		if page.Recovering || !batch.Pending || len(batch.Work) != 0 {
			return fmt.Errorf("second recovery page: %+v", page)
		}
		var unknown int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM dispatch_jobs WHERE status='unknown'").Scan(&unknown); err != nil {
			return err
		}
		if unknown != recoveryPageSize {
			return fmt.Errorf("interrupted effects settled as unknown: %d", unknown)
		}
		return nil
	})
	f.write(t, func(ctx context.Context, db *sql.Conn) error {
		batch, _, err := page.Page(ctx, db, f.node, 6)
		if err != nil {
			return err
		}
		if batch.Pending || len(batch.Work) != 1 || batch.Work[0].Job != queued {
			return fmt.Errorf("claim after recovery: %+v", page)
		}
		return nil
	})
}
