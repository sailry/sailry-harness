package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func publishDispatch(ctx context.Context, db *sql.Conn, event protocol.DispatchEvent, timestamp int64) ([]protocol.JobID, []string, error) {
	user, userErr := pluginUserID(ctx, db)
	if userErr != nil {
		return nil, nil, userErr
	}
	type record struct{ body, reference []byte }
	rows, err := db.QueryContext(ctx, "SELECT body,reference FROM dispatch_user_handlers WHERE source=?1 AND topic=?2 AND user=?3 ORDER BY rowid", event.Source.Package, event.Source.Topic, user)
	if err != nil {
		return nil, nil, err
	}
	records := []record{}
	for rows.Next() {
		var item record
		if err = rows.Scan(&item.body, &item.reference); err != nil {
			break
		}
		records = append(records, item)
	}
	readErr := rows.Err()
	closeErr := rows.Close()
	if err = errors.Join(err, readErr, closeErr); err != nil {
		return nil, nil, err
	}
	jobs := []protocol.JobID{}
	owners := []string{event.Source.Package}
	for _, item := range records {
		var handler protocol.DispatchHandler
		var reference *protocol.PluginReference
		if err := json.Unmarshal(item.body, &handler); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal(item.reference, &reference); err != nil {
			return nil, nil, err
		}
		sessionStart, err := dispatchSessionStart(item.reference)
		if err != nil {
			return nil, nil, err
		}
		if !handler.Enabled {
			continue
		}
		if reference != nil {
			info, err := ReadPlugin(ctx, db, reference.Name)
			if err != nil {
				return nil, nil, err
			}
			if info == nil && nativeDispatchCapture(ctx, reference.Name, reference.Digest) {
				native, _ := NativeStorageInfo(reference.Name)
				info = &native
			}
			if info == nil || !info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" {
				continue
			}
			current := dispatchReference(info.Summary)
			reference = &current
			owners = append(owners, current.Name)
		} else if err := dispatchNativeHandler(handler); err != nil {
			return nil, nil, err
		}
		job, err := enqueueDispatch(ctx, db, reference, handler, event, timestamp, sessionStart)
		if err != nil {
			return nil, nil, err
		}
		jobs = append(jobs, job.ID)
	}
	if err := recordDispatchEvent(ctx, db, user, event); err != nil {
		return nil, nil, err
	}
	sort.Strings(owners)
	return jobs, slices.Compact(owners), nil
}

func recordDispatchEvent(ctx context.Context, db *sql.Conn, user string, event protocol.DispatchEvent) error {
	body, err := encode(event)
	if err != nil {
		return err
	}
	sequence, err := NextCounter(ctx, db, CounterDispatchEvents)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO dispatch_events(id,body,sequence,user) VALUES(?1,?2,?3,?4)", event.ID.String(), body, sequence, user); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM dispatch_events WHERE user=?1 AND sequence NOT IN (SELECT sequence FROM dispatch_events WHERE user=?1 ORDER BY sequence DESC LIMIT 2048)", user)
	return err
}

func enqueueDispatch(ctx context.Context, db *sql.Conn, reference *protocol.PluginReference, handler protocol.DispatchHandler, event protocol.DispatchEvent, timestamp int64, sessionStart bool) (protocol.DispatchJob, error) {
	if err := bindStoredDispatchLocation(ctx, db, &handler); err != nil {
		return protocol.DispatchJob{}, err
	}
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return protocol.DispatchJob{}, userErr
	}
	storage, storageErr := pluginUserID(ctx, db)
	if storageErr != nil {
		return protocol.DispatchJob{}, storageErr
	}
	owner := dispatchNativeOwner
	if reference != nil {
		owner = reference.Name
	}
	job := protocol.DispatchJob{
		ID: protocol.NewJobID(), Event: event, Handler: handler.Name, Queue: handler.Queue,
		Request: protocol.NewRequestID(), Status: protocol.DispatchStatusQueued, CreatedMs: timestamp,
		ExecutionNode: handler.ExecutionNode,
	}
	// A scheduled occurrence never overlaps its own handler's previous run: it
	// is recorded as skipped instead of started. An explicit enqueue or a
	// published event is not a schedule and always runs.
	if event.Schedule != nil {
		var busy bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM dispatch_jobs WHERE status IN ('queued','running') AND package=?1 AND json_extract(body,'$.handler')=?2 AND "+dispatchJobFilter("", 3, 4)+")", owner, handler.Name, user, actor).Scan(&busy); err != nil {
			return protocol.DispatchJob{}, err
		}
		if busy {
			// A reminder edit can replace a one-shot occurrence while the old
			// delivery is in flight. The old callback validates its captured value
			// and skips stale versions. Keep the new occurrence due until it exits.
			if owner == NativeRemindersNamespace && handler.Callback.Command != nil && handler.Callback.Command.Kind == "deliver_reminder" {
				return protocol.DispatchJob{}, fault(protocol.ErrorCodeBusy, "a previous reminder delivery is still running")
			}
			job.Status, job.FinishedMs = protocol.DispatchStatusCancelled, &timestamp
			job.Error = &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "scheduled occurrence was skipped: the previous run has not finished"}
		}
	}
	if job.Status == protocol.DispatchStatusQueued {
		var pending int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM dispatch_jobs WHERE status='queued' AND "+dispatchJobFilter("", 1, 2), user, actor).Scan(&pending); err != nil {
			return protocol.DispatchJob{}, err
		}
		if pending >= dispatchMaxPending {
			return protocol.DispatchJob{}, fault(protocol.ErrorCodeBusy, "pending dispatch capacity exhausted")
		}
	}
	body, err := encode(job)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	callback, err := encode(handler.Callback)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	capture, err := encodeDispatchCapture(reference, sessionStart)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	sequence, err := NextCounter(ctx, db, CounterDispatchJobs)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO dispatch_jobs(id,package,queue,status,body,callback,reference,sequence,user,storage_user) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)",
		job.ID.String(), owner, job.Queue, string(job.Status), body, callback, capture, sequence, user, storage); err != nil {
		return protocol.DispatchJob{}, err
	}
	if job.Status != protocol.DispatchStatusQueued {
		err = pruneDispatchJobs(ctx, db)
	}
	return job, err
}
