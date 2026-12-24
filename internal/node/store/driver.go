package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/turso"
	"golang.org/x/sync/semaphore"
)

const allLeases = math.MaxInt64

// Coalesce repeated page writes across short conversation commits. Bound the
// log at a 1 MiB target because MVCC checkpoints block new snapshots during
// COMMIT. The writer still syncs the log on every durable commit.
const mvccCheckpointPragma = "PRAGMA mvcc_checkpoint_threshold=1048576"

// Handle owns one file's writer and its independent read-only connection pool.
type Handle struct {
	path     string
	leases   *semaphore.Weighted
	mu       sync.Mutex
	state    *connections
	stopped  bool
	writeSeq atomic.Uint64
}

type connections struct {
	writeDB *sql.DB
	readDB  *sql.DB
	writer  *writer
}

func OpenHandle(ctx context.Context, path string) (*Handle, error) {
	return openHandleWithSync(ctx, path, !turso.TestFastSyncEnabled())
}

func openHandleWithSync(ctx context.Context, path string, fullSync bool) (*Handle, error) {
	if !utf8.ValidString(path) {
		return nil, &core.InvalidProfileError{Path: path, Reason: "database path must be valid UTF-8"}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	handle := &Handle{path: path, leases: semaphore.NewWeighted(allLeases)}
	handle.writeSeq.Store(1)
	state, err := openConnectionsWithSync(ctx, path, &handle.writeSeq, fullSync)
	if err != nil {
		return nil, err
	}
	handle.state = state
	return handle, nil
}

func (handle *Handle) Path() string { return handle.path }

// WriteSequence returns the current cache generation, or zero while a commit
// or exclusive maintenance is in progress. Both writers and exclusive leases
// advance the sequence on entry and exit; only odd generations are stable.
func (handle *Handle) WriteSequence() uint64 {
	seq := handle.writeSeq.Load()
	if seq%2 == 0 {
		return 0
	}
	return seq
}

func (handle *Handle) Close() error {
	if err := handle.leases.Acquire(context.Background(), allLeases); err != nil {
		return err
	}
	return handle.closeOwned()
}

// closeIdle closes the handle unless a lease is held.
func (handle *Handle) closeIdle() error {
	if !handle.leases.TryAcquire(allLeases) {
		return nil
	}
	return handle.closeOwned()
}

// closeOwned closes the connections under every lease and returns the leases.
func (handle *Handle) closeOwned() error {
	defer handle.leases.Release(allLeases)
	handle.mu.Lock()
	defer handle.mu.Unlock()
	if handle.stopped {
		return nil
	}
	handle.stopped = true
	state := handle.state
	handle.state = nil
	if state == nil {
		return nil
	}
	return state.close()
}

func (handle *Handle) acquire(ctx context.Context) (*connections, error) {
	if err := handle.leases.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	handle.mu.Lock()
	state, stopped := handle.state, handle.stopped
	handle.mu.Unlock()
	if stopped || state == nil {
		handle.leases.Release(1)
		return nil, core.ErrStopped
	}
	return state, nil
}

func openConnections(ctx context.Context, path string, writeSeq *atomic.Uint64) (_ *connections, result error) {
	return openConnectionsWithSync(ctx, path, writeSeq, !turso.TestFastSyncEnabled())
}

func openConnectionsWithSync(ctx context.Context, path string, writeSeq *atomic.Uint64, fullSync bool) (_ *connections, result error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := checkDatabaseFiles(path); err != nil {
		return nil, err
	}
	initialized := false
	if info, err := os.Stat(path); err == nil {
		initialized = info.Size() != 0
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// A missing native runtime must not leave an empty database that blocks startup.
	connector, err := turso.ConnectorWithSync(path, false, fullSync)
	if err != nil {
		return nil, err
	}
	if err := createDatabaseFile(path); err != nil {
		return nil, err
	}
	writeDB := sql.OpenDB(connector)
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	defer func() {
		if result != nil {
			_ = writeDB.Close()
		}
	}()
	connection, err := writeDB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if result != nil {
			_ = connection.Close()
		}
	}()
	mode, err := initializeJournalMode(ctx, connection, initialized)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(mode, "mvcc") && !strings.EqualFold(mode, "wal") {
		return nil, errors.New("Node database is not in MVCC or WAL mode")
	}
	if strings.EqualFold(mode, "mvcc") {
		if _, err := connection.ExecContext(ctx, mvccCheckpointPragma); err != nil {
			return nil, err
		}
	}
	reader, err := turso.ConnectorWithSync(path, true, fullSync)
	if err != nil {
		return nil, err
	}
	readDB := sql.OpenDB(reader)
	// A reader beyond the idle set is reopened with its pragmas on every read;
	// database/sql keeps only two by default. Bound total open readers and
	// release surplus idle connections after inactivity.
	readDB.SetMaxIdleConns(8)
	readDB.SetMaxOpenConns(32)
	readDB.SetConnMaxIdleTime(2 * time.Minute)
	var ready int
	if err := readDB.QueryRowContext(ctx, "SELECT 1").Scan(&ready); err != nil {
		_ = readDB.Close()
		return nil, err
	}
	if err := validateDatabasePrivacy(path); err != nil {
		_ = readDB.Close()
		return nil, err
	}
	state := &connections{
		writeDB: writeDB, readDB: readDB,
		writer: &writer{database: writeDB, connection: connection, jobs: make(chan *writeJob), stop: make(chan struct{}), done: make(chan struct{}), writeSeq: writeSeq},
	}
	go state.writer.run()
	return state, nil
}

func initializeJournalMode(ctx context.Context, connection *sql.Conn, initialized bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	journal, operation := "PRAGMA journal_mode", ctx
	if !initialized {
		// Turso publishes the MVCC header before bootstrapping its metadata.
		// Finish this transition before honoring cancellation so the next
		// owner never opens a half-initialized database.
		journal, operation = "PRAGMA journal_mode=mvcc", context.WithoutCancel(ctx)
	}
	var mode string
	if err := connection.QueryRowContext(operation, journal).Scan(&mode); err != nil {
		return "", err
	}
	return mode, ctx.Err()
}

func checkDatabaseFiles(path string) error {
	for _, file := range core.DatabaseFiles(path) {
		info, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return &core.InvalidProfileError{Path: file, Reason: "database must be a regular file"}
		}
		if err := checkDatabaseLinks(file, info); err != nil {
			return err
		}
	}
	return nil
}

func (state *connections) close() error {
	close(state.writer.stop)
	<-state.writer.done
	var err error
	if connection := state.writer.connection; connection != nil {
		err = connection.Close()
	}
	return errors.Join(err, state.writeDB.Close(), state.readDB.Close())
}
