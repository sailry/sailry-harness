package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
	turso "turso.tech/database/tursogo"
)

type writeJob struct {
	context  context.Context
	callback func(*sql.Conn) error
	done     chan error
	result   error
	timing   writeTiming
}

// run reports a panicking callback as an internal fault, so that the batch
// rolls its savepoint back and the writer, and with it the Node, continues.
func (job *writeJob) run(connection *sql.Conn) (err error) {
	defer func() {
		if recover() != nil {
			fault := &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "storage write failed unexpectedly"}
			err = &commandFailure{stage: "transaction", cause: "storage_panic", error: logging.WrapStack(fault)}
		}
	}()
	return job.callback(connection)
}

type writer struct {
	database   *sql.DB
	connection *sql.Conn
	jobs       chan *writeJob
	stop       chan struct{}
	done       chan struct{}
	commitDone atomic.Pointer[chan struct{}]
	writeSeq   *atomic.Uint64
	// failed is set while the connection could not be replaced after its
	// transaction state became unknown; the next batch tries again.
	failed error
}

// Write submits related SQL without external effects or transaction controls.
// An admitted callback is not replayed, and its caller waits for the commit result.
// A callback returns its first SQL error so that the writer can roll its work back.
func (handle *Handle) Write(ctx context.Context, callback func(*sql.Conn) error) error {
	started := time.Now()
	state, err := handle.acquire(ctx)
	acquired := time.Now()
	if err != nil {
		defer observeWrite(started, acquired, nil)
		return err
	}
	job := &writeJob{context: ctx, callback: callback, done: make(chan error, 1)}
	defer observeWrite(started, acquired, job)
	defer handle.leases.Release(1)
	select {
	case state.writer.jobs <- job:
		return <-job.done
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (writer *writer) run() {
	defer close(writer.done)
	for {
		select {
		case job := <-writer.jobs:
			writer.batch(job)
		case <-writer.stop:
			return
		}
	}
}

const maxWriteBatch = 64

// batch commits the queued jobs together. Its jobs end in one of three ways:
// committed; known to be uncommitted, with the job's own error or a retryable
// busy fault for work another job's failure or a refused COMMIT rolled back;
// or, only when COMMIT failed and the connection can no longer say whether a
// transaction is open, an unknown outcome. The writer then replaces its
// connection, so later batches are not affected.
func (writer *writer) batch(first *writeJob) {
	first.timing.admitted = time.Now()
	ctx := context.WithoutCancel(first.context)
	if writer.failed != nil {
		if err := first.context.Err(); err != nil {
			first.done <- err
			return
		}
		if writer.failed = writer.reopen(ctx); writer.failed != nil {
			first.timing.begin = time.Since(first.timing.admitted)
			if err := first.context.Err(); err != nil {
				first.done <- err
			} else {
				first.done <- writerUnavailable()
			}
			return
		}
	}
	err := writer.begin(first.context)
	first.timing.begin = time.Since(first.timing.admitted)
	if err != nil {
		if first.context.Err() != nil {
			first.done <- err
		} else {
			first.done <- uncommitted(err)
		}
		return
	}
	var completed []*writeJob
	var failure error
	job := first
	for {
		job.result = job.context.Err()
		if job.result == nil {
			_, failure = writer.connection.ExecContext(ctx, "SAVEPOINT sailry_job")
			if failure == nil {
				callbackStarted := time.Now()
				job.result = job.run(writer.connection)
				job.timing.callback = time.Since(callbackStarted)
				if job.result == nil {
					job.result = job.context.Err()
				}
				if job.result != nil {
					if transactionConflict(job.result) {
						job.result = uncommitted(job.result)
					} else {
						job.result = storageFull(job.result)
					}
					_, failure = writer.connection.ExecContext(ctx, "ROLLBACK TO sailry_job")
				}
				if failure == nil {
					_, failure = writer.connection.ExecContext(ctx, "RELEASE sailry_job")
				}
			}
		}
		job.timing.savepoint = time.Since(job.timing.admitted) - job.timing.begin - job.timing.callback
		completed = append(completed, job)
		if failure != nil || len(completed) >= maxWriteBatch {
			break
		}
		select {
		case job = <-writer.jobs:
			job.timing.admitted = time.Now()
			continue
		default:
		}
		break
	}
	commitStarted := time.Now()
	var commit, settle time.Duration
	committing := failure == nil
	if committing {
		done := make(chan struct{})
		writer.commitDone.Store(&done)
		// COMMIT can make changes visible before returning to Go. Invalidate
		// the previous cache generation and reserve the even value until done.
		if writer.writeSeq != nil {
			writer.writeSeq.Add(1)
		}
		_, failure = writer.connection.ExecContext(ctx, "COMMIT")
		close(done)
		writer.commitDone.Store(nil)
		commit = time.Since(commitStarted)
	}
	if failure != nil {
		// Callbacks are not replayed, so the jobs that had succeeded are asked
		// to retry whenever the batch is known to be uncommitted.
		settleStarted := time.Now()
		state := writer.settle(ctx)
		switch {
		case state == nil:
			failure = uncommitted(failure)
		case committing:
			failure = errors.Join(&protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "storage commit could not be confirmed; inspect the target before retrying"}, failure, state)
		default:
			// No commit was attempted, and closing the connection discards
			// the transaction it may still hold.
			failure = uncommitted(errors.Join(failure, state))
		}
		if state != nil {
			writer.recoverConnection(ctx)
		}
		settle = time.Since(settleStarted)
	}
	if committing && writer.writeSeq != nil {
		writer.writeSeq.Add(1)
	}
	for _, job := range completed {
		timing := &job.timing
		timing.batchWait = commitStarted.Sub(timing.admitted) - timing.begin - timing.savepoint - timing.callback
		timing.commit, timing.settle, timing.batchSize = commit, settle, len(completed)
		if job.result == nil {
			job.result = failure
		}
		job.done <- job.result
	}
}

func (writer *writer) begin(ctx context.Context) error {
	cleanup := context.WithoutCancel(ctx)
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := writer.connection.ExecContext(ctx, "BEGIN IMMEDIATE")
		if err == nil {
			return nil
		}
		if state := writer.settle(cleanup); state != nil {
			writer.recoverConnection(cleanup)
			return errors.Join(err, state)
		}
		if !transactionConflict(err) || attempt >= conflictRetries {
			return err
		}
		// Turso may refuse an exclusive writer while a reader is committing.
		// No callback has run, and settle confirmed that no transaction remains.
		if err := waitForConflict(ctx, attempt); err != nil {
			return err
		}
	}
}

// settle leaves the connection outside any transaction, or reports that it
// cannot tell. ROLLBACK ends a transaction that is still open. The engine may end
// the transaction itself when a write statement or a COMMIT cannot complete, and
// ROLLBACK then fails only because none is active; an empty transaction that
// begins and ends proves that state instead of reading it from the error.
func (writer *writer) settle(ctx context.Context) error {
	_, rollback := writer.connection.ExecContext(ctx, "ROLLBACK")
	if rollback == nil {
		return nil
	}
	if _, err := writer.connection.ExecContext(ctx, "BEGIN"); err != nil {
		return errors.Join(rollback, err)
	}
	_, err := writer.connection.ExecContext(ctx, "ROLLBACK")
	return err
}

func writerUnavailable() *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "storage connection could not be reopened; restart Sailry if this persists"}
}

// The caller gets the transaction's outcome, not the failure to restore the
// writer. Report that separate failure once, before later batches retry it.
func (writer *writer) recoverConnection(ctx context.Context) {
	writer.failed = writer.reopen(ctx)
	if writer.failed == nil || errors.Is(writer.failed, context.Canceled) || errors.Is(writer.failed, context.DeadlineExceeded) {
		return
	}
	logging.Emit(slog.LevelError, slog.String("area", "storage"), slog.String("operation", "reopen_writer"),
		slog.String("phase", logging.Failed), slog.String("code", string(protocol.ErrorCodeUnavailable)))
}

// reopen replaces the connection. Closing the old one discards a transaction
// it still holds; the new one must be able to take the write lock.
func (writer *writer) reopen(ctx context.Context) error {
	discard := func(connection *sql.Conn) {
		if connection == nil {
			return
		}
		_ = connection.Raw(func(any) error { return driver.ErrBadConn })
		_ = connection.Close()
	}
	discard(writer.connection)
	writer.connection = nil
	connection, err := writer.database.Conn(ctx)
	if err != nil {
		return err
	}
	var mode string
	if err = connection.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err == nil && strings.EqualFold(mode, "mvcc") {
		_, err = connection.ExecContext(ctx, "PRAGMA mvcc_checkpoint_threshold=527360")
	}
	if err == nil {
		if _, err = connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err == nil {
			_, err = connection.ExecContext(ctx, "ROLLBACK")
		}
	}
	if err != nil {
		discard(connection)
		return err
	}
	writer.connection = connection
	return nil
}

// uncommitted is the result of work that is known not to be stored.
func uncommitted(cause error) error {
	if full := storageFull(cause); full != cause {
		return full
	}
	return errors.Join(&protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "storage transaction was rolled back; retry the operation"}, cause)
}

// IsStorageFull reports when the storage engine could not write for lack of space.
func IsStorageFull(err error) bool {
	return errors.Is(err, turso.ErrTursoDatabaseFull)
}

// storageFull names the disk when the native engine cannot store a change.
func storageFull(cause error) error {
	if !IsStorageFull(cause) {
		return cause
	}
	return errors.Join(&protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "storage is full; free disk space and retry the operation"}, cause)
}
