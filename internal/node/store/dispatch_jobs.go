package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	dispatcher "github.com/sailry/sailry-harness/internal/node/dispatch"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ListDispatchJobs returns one history page of dispatch jobs (including native
// module wake jobs) for packageName.
func ListDispatchJobs(ctx context.Context, db *sql.Conn, packageName string, before *uint64, limit uint16) (protocol.DispatchPage, error) {
	return listDispatchJobs(ctx, db, packageName, before, limit)
}

// ReadDispatchJob returns one stored dispatch job (including native module wake
// jobs) by ID in packageName.
func ReadDispatchJob(ctx context.Context, db *sql.Conn, packageName string, id protocol.JobID) (protocol.DispatchJob, error) {
	return dispatchRequired[protocol.DispatchJob](ctx, db, "dispatch_jobs", packageName, "id", id.String())
}

func listDispatchJobs(ctx context.Context, db *sql.Conn, packageName string, before *uint64, limit uint16) (protocol.DispatchPage, error) {
	if limit < 1 || limit > 100 || before != nil && (*before == 0 || *before > math.MaxInt64) {
		return protocol.DispatchPage{}, invalid("invalid dispatch page bounds")
	}
	cursor := uint64(math.MaxInt64)
	if before != nil {
		cursor = *before
	}
	node, err := storageNode(ctx, db)
	if err != nil {
		return protocol.DispatchPage{}, err
	}
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return protocol.DispatchPage{}, userErr
	}
	rows, err := db.QueryContext(ctx, "SELECT sequence,body FROM dispatch_jobs WHERE package=?1 AND sequence<?2 AND "+dispatchJobFilter("", 4, 5)+" ORDER BY sequence DESC LIMIT ?3", packageName, cursor, int(limit)+1, user, actor)
	if err != nil {
		return protocol.DispatchPage{}, err
	}
	defer rows.Close()
	page := protocol.DispatchPage{Jobs: []protocol.DispatchJob{}}
	for rows.Next() {
		var sequence uint64
		var body []byte
		if err := rows.Scan(&sequence, &body); err != nil {
			return protocol.DispatchPage{}, err
		}
		if len(page.Jobs) == int(limit) {
			page.NextBefore = &cursor
			break
		}
		var job protocol.DispatchJob
		if err := json.Unmarshal(body, &job); err != nil {
			return protocol.DispatchPage{}, err
		}
		if err := bindDispatchLocation(node, &job); err != nil {
			return protocol.DispatchPage{}, err
		}
		page.Jobs = append(page.Jobs, job)
		cursor = sequence
	}
	return page, rows.Err()
}

func putDispatchJob(ctx context.Context, db *sql.Conn, job protocol.DispatchJob) error {
	if err := bindStoredDispatchLocation(ctx, db, &job); err != nil {
		return err
	}
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return userErr
	}
	body, err := encode(job)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "UPDATE dispatch_jobs SET status=?2,body=?3 WHERE id=?1 AND "+dispatchJobFilter("", 4, 5), job.ID.String(), string(job.Status), body, user, actor)
	return err
}

func cancelDispatchJob(ctx context.Context, db *sql.Conn, packageName string, identity protocol.JobID, timestamp int64) (protocol.DispatchJob, error) {
	job, err := dispatchRequired[protocol.DispatchJob](ctx, db, "dispatch_jobs", packageName, "id", identity.String())
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	if job.Status != protocol.DispatchStatusQueued {
		return protocol.DispatchJob{}, fault(protocol.ErrorCodeConflict, "only queued callbacks can be cancelled")
	}
	job.Status, job.FinishedMs = protocol.DispatchStatusCancelled, &timestamp
	if err := putDispatchJob(ctx, db, job); err != nil {
		return protocol.DispatchJob{}, err
	}
	return job, pruneDispatchJobs(ctx, db)
}

func cancelDispatchPending(ctx context.Context, db *sql.Conn, packageName, handler string, timestamp int64) error {
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return userErr
	}
	jobs, err := readBodies[protocol.DispatchJob](ctx, db, "SELECT body FROM dispatch_jobs WHERE package=?1 AND status='queued' AND json_extract(body,'$.handler')=?2 AND "+dispatchJobFilter("", 3, 4), packageName, handler, user, actor)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		job.Status, job.FinishedMs = protocol.DispatchStatusCancelled, &timestamp
		if err := putDispatchJob(ctx, db, job); err != nil {
			return err
		}
	}
	return pruneDispatchJobs(ctx, db)
}

func dispatchResult(ctx context.Context, db *sql.Conn, node protocol.NodeID, packageName string, identity protocol.JobID) (protocol.RequestOutcome, error) {
	job, err := dispatchRequired[protocol.DispatchJob](ctx, db, "dispatch_jobs", packageName, "id", identity.String())
	if err != nil {
		return protocol.RequestOutcome{}, err
	}
	var status string
	var result sql.NullString
	err = db.QueryRowContext(ctx, "SELECT status,result FROM requests WHERE id=?1 AND caller=?2", job.Request.String(), node[:]).Scan(&status, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.RequestOutcome{Kind: "not_admitted"}, nil
	}
	if err != nil {
		return protocol.RequestOutcome{}, err
	}
	switch status {
	case "admitted", "unknown":
		return protocol.RequestOutcome{Kind: status}, nil
	case "completed":
		outcome, err := decodeDispatchReceipt(result)
		if err != nil {
			return protocol.RequestOutcome{}, err
		}
		return protocol.RequestOutcome{Kind: "completed", Data: outcome}, nil
	default:
		return protocol.RequestOutcome{}, fault(protocol.ErrorCodeInternal, "invalid stored request status")
	}
}

func ReadDispatchTurn(ctx context.Context, db *sql.Conn, node protocol.NodeID, packageName string, identity protocol.JobID) (protocol.TurnID, error) {
	outcome, err := dispatchResult(ctx, db, node, packageName, identity)
	if err != nil {
		return protocol.TurnID{}, err
	}
	if outcome.Kind == "completed" {
		result, ok := protocol.DataAs[protocol.Result[protocol.Output, protocol.Fault]](outcome.Data)
		if ok && result.Ok != nil && result.Ok.Kind == "queued_turn" {
			turn, ok := protocol.DataAs[protocol.QueuedTurn](result.Ok.Data)
			if ok {
				return turn.ID, nil
			}
		}
	}
	return protocol.TurnID{}, fault(protocol.ErrorCodeConflict, "callback has not admitted a turn")
}

func decodeDispatchReceipt(value sql.NullString) (protocol.Result[protocol.Output, protocol.Fault], error) {
	var result protocol.Result[protocol.Output, protocol.Fault]
	if !value.Valid || json.Unmarshal([]byte(value.String), &result) != nil {
		return result, fault(protocol.ErrorCodeInternal, "stored request outcome is invalid")
	}
	return result, nil
}

// claimDispatchJobs starts every claimable queued job. A job whose package or
// callback is no longer authorized fails here; its notices are the returned events.
func claimDispatchJobs(ctx context.Context, db *sql.Conn, node protocol.NodeID, timestamp int64) ([]dispatcher.Work, []string, []protocol.Event, error) {
	work, owners, notices, _, err := claimDispatchJobsBatch(ctx, db, node, timestamp)
	return work, owners, notices, err
}

func claimDispatchJobsBatch(ctx context.Context, db *sql.Conn, node protocol.NodeID, timestamp int64) ([]dispatcher.Work, []string, []protocol.Event, bool, error) {
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return nil, nil, nil, false, userErr
	}
	type record struct {
		owner, queue, identity, wakeKind string
		attempt                          int
	}
	rows, err := db.QueryContext(ctx,
		"SELECT j.package,j.queue,j.id,coalesce(j.wake_kind,''),j.attempt FROM dispatch_jobs j WHERE j.status='queued' AND (j.not_before_ms IS NULL OR j.not_before_ms<=?3) AND (j.wake_kind IS NULL OR NOT EXISTS(SELECT 1 FROM dispatch_jobs r WHERE r.status='running' AND r.package=j.package AND r.queue=j.queue AND r.wake_kind='module' AND "+dispatchJobFilter("r.", 1, 2)+")) AND "+dispatchJobFilter("j.", 1, 2)+" ORDER BY j.sequence",
		user, actor, timestamp)
	if err != nil {
		return nil, nil, nil, false, err
	}
	records := []record{}
	claimedWakeQueue := map[[2]string]bool{}
	morePending := false
	for rows.Next() {
		var item record
		if err = rows.Scan(&item.owner, &item.queue, &item.identity, &item.wakeKind, &item.attempt); err != nil {
			break
		}
		if item.wakeKind == wakeJobKindModule {
			if !hasNativeWakeNamespace(ctx, item.owner) {
				continue
			}
			key := [2]string{item.owner, item.queue}
			if claimedWakeQueue[key] {
				continue
			}
			if len(records) >= 128 {
				morePending = true
				break
			}
			claimedWakeQueue[key] = true
		} else if len(records) >= 128 {
			morePending = true
			break
		}
		records = append(records, item)
	}
	readErr := rows.Err()
	closeErr := rows.Close()
	if err = errors.Join(err, readErr, closeErr); err != nil {
		return nil, nil, nil, false, err
	}
	work := []dispatcher.Work{}
	owners := []string{}
	notices := []protocol.Event{}
	for _, item := range records {
		job, callback, reference, err := readDispatchInvocation(ctx, db, item.identity)
		if err != nil {
			return nil, nil, nil, false, err
		}
		jobContext, err := DispatchJobContext(ctx, db, job.ID)
		if err != nil {
			return nil, nil, nil, false, err
		}
		if item.wakeKind == wakeJobKindModule {
			owners = append(owners, item.owner)
			if err := bindDispatchLocation(node, &job); err != nil {
				job.Status, job.Error, job.FinishedMs = protocol.DispatchStatusFailed, wakeFault(err), &timestamp
				if err := putWakeDispatchJob(ctx, db, job, item.attempt, nil); err != nil {
					return nil, nil, nil, false, err
				}
				notice, err := dispatchNotice(ctx, db, job, nil, timestamp)
				if err != nil {
					return nil, nil, nil, false, err
				}
				notices = append(notices, notice...)
				continue
			}
			nextAttempt := item.attempt + 1
			job.Status, job.StartedMs, job.FinishedMs, job.Error = protocol.DispatchStatusRunning, &timestamp, nil, nil
			actorUser, err := CurrentUser(jobContext, db)
			if err != nil {
				return nil, nil, nil, false, err
			}
			storageUser, err := CapturedUser(jobContext, db)
			if err != nil {
				return nil, nil, nil, false, err
			}
			if err := putWakeDispatchJob(ctx, db, job, nextAttempt, nil); err != nil {
				return nil, nil, nil, false, err
			}
			work = append(work, dispatcher.Work{
				User:        actorUser,
				StorageUser: storageUser,
				Job:         job.ID,
				Completion:  protocol.DispatchCompletionCommand,
				Wake: &dispatcher.WakeWork{
					Namespace:   item.owner,
					Topic:       job.Event.Source.Topic,
					EventID:     job.Event.ID,
					Payload:     bytes.Clone(job.Event.Payload),
					Schedule:    job.Event.Schedule,
					ScheduledMs: cloneInt64Ptr(job.Event.ScheduledMs),
					Attempt:     nextAttempt,
				},
			})
			continue
		}
		var authorityErr error
		if reference != nil {
			_, authorityErr = dispatchPackageVersion(jobContext, db, *reference)
		} else {
			authorityErr = dispatchNativeCallback(item.owner, job, callback)
		}
		var request protocol.Request
		if authorityErr == nil {
			request, authorityErr = dispatchRequest(node, job, callback, reference)
		}
		owners = append(owners, item.owner)
		if authorityErr == nil {
			job.Status, job.StartedMs = protocol.DispatchStatusRunning, &timestamp
			actor, err := CurrentUser(jobContext, db)
			if err != nil {
				return nil, nil, nil, false, err
			}
			storage, err := CapturedUser(jobContext, db)
			if err != nil {
				return nil, nil, nil, false, err
			}
			work = append(work, dispatcher.Work{User: actor, StorageUser: storage, Job: job.ID, Request: request, Completion: callback.Completion})
		} else {
			job.Status, job.Error, job.FinishedMs = protocol.DispatchStatusFailed, dispatchFault(authorityErr), &timestamp
		}
		if err := putDispatchJob(ctx, db, job); err != nil {
			return nil, nil, nil, false, err
		}
		notice, err := dispatchNotice(ctx, db, job, reference, timestamp)
		if err != nil {
			return nil, nil, nil, false, err
		}
		notices = append(notices, notice...)
	}
	if len(owners) != 0 {
		if err := pruneDispatchJobs(ctx, db); err != nil {
			return nil, nil, nil, false, err
		}
	}
	return work, owners, notices, morePending, nil
}

func dispatchPackageVersion(ctx context.Context, db *sql.Conn, reference protocol.PluginReference) (protocol.PluginInfo, error) {
	current, err := dispatchCurrent(ctx, db, reference.Name)
	if err != nil {
		return protocol.PluginInfo{}, err
	}
	if IsNativeStorageReference(dispatchReference(current.Summary)) && !nativeDispatchCapture(ctx, reference.Name, reference.Digest) {
		return protocol.PluginInfo{}, fault(protocol.ErrorCodeNotConfigured, "dispatch plugin is not installed")
	}
	return ReadPluginVersion(ctx, db, reference)
}

func dispatchPackage(ctx context.Context, db *sql.Conn, node, caller protocol.NodeID, submitted protocol.Request) (*protocol.PluginInfo, bool, error) {
	if caller != node {
		return nil, false, nil
	}
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return nil, false, userErr
	}
	var identity string
	var sessionStart bool
	err := db.QueryRowContext(ctx, "SELECT id,coalesce(json_extract(reference,'$.session_start'),0) FROM dispatch_jobs WHERE status='running' AND wake_kind IS NULL AND json_extract(body,'$.request')=?1 AND "+dispatchJobFilter("", 2, 3), submitted.ID.String(), user, actor).Scan(&identity, &sessionStart)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	job, callback, reference, err := readDispatchInvocation(ctx, db, identity)
	if err != nil {
		return nil, false, err
	}
	expected, err := dispatchRequest(node, job, callback, reference)
	if err != nil {
		return nil, false, err
	}
	original, err := encode(expected)
	if err != nil {
		return nil, false, err
	}
	actual, err := encode(submitted)
	if err != nil {
		return nil, false, err
	}
	if !bytes.Equal(original, actual) {
		return nil, false, fault(protocol.ErrorCodePermissionDenied, "dispatch callback does not match its claimed job")
	}
	if reference != nil {
		info, err := dispatchPackageVersion(ctx, db, *reference)
		return &info, sessionStart, err
	}
	return nil, false, dispatchNativeCallback(dispatchNativeOwner, job, callback)
}

func readDispatchInvocation(ctx context.Context, db *sql.Conn, identity string) (protocol.DispatchJob, protocol.DispatchCallback, *protocol.PluginReference, error) {
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return protocol.DispatchJob{}, protocol.DispatchCallback{}, nil, userErr
	}
	var body, encodedCallback, encodedReference []byte
	var wakeKind string
	if err := db.QueryRowContext(ctx, "SELECT body,callback,reference,coalesce(wake_kind,'') FROM dispatch_jobs WHERE id=?1 AND "+dispatchJobFilter("", 2, 3), identity, user, actor).Scan(&body, &encodedCallback, &encodedReference, &wakeKind); err != nil {
		return protocol.DispatchJob{}, protocol.DispatchCallback{}, nil, err
	}
	var job protocol.DispatchJob
	var callback protocol.DispatchCallback
	var reference *protocol.PluginReference
	if err := json.Unmarshal(body, &job); err != nil {
		return job, callback, reference, err
	}
	if err := bindStoredDispatchLocation(ctx, db, &job); err != nil {
		return job, callback, reference, err
	}
	if wakeKind != wakeJobKindModule {
		if err := json.Unmarshal(encodedCallback, &callback); err != nil {
			return job, callback, reference, err
		}
	}
	err := json.Unmarshal(encodedReference, &reference)
	return job, callback, reference, err
}

func FinishDispatch(ctx context.Context, db *sql.Conn, identity protocol.JobID, result error, timestamp int64) ([]protocol.Event, error) {
	return FinishDispatchAttempt(ctx, db, identity, 0, result, timestamp)
}

// FinishDispatchAttempt settles a claimed callback. A native wake reuses its
// job ID across attempts, so an old completion must never finish a newer one.
// A zero attempt is used by ordinary callbacks and recovery under the writer.
func FinishDispatchAttempt(ctx context.Context, db *sql.Conn, identity protocol.JobID, claimed int, result error, timestamp int64) ([]protocol.Event, error) {
	_, hasUser := UserFromContext(ctx)
	_, hasCaptured := CapturedUserFromContext(ctx)
	if !hasUser || !hasCaptured {
		captured, captureErr := DispatchJobContext(ctx, db, identity)
		if errors.Is(captureErr, sql.ErrNoRows) {
			return nil, nil
		}
		if captureErr != nil {
			return nil, captureErr
		}
		ctx = captured
	}
	var owner, wakeKind string
	var attempt int
	if err := db.QueryRowContext(ctx, "SELECT package,coalesce(wake_kind,''),attempt FROM dispatch_jobs WHERE id=?1", identity.String()).Scan(&owner, &wakeKind, &attempt); err != nil {
		// An uncertain commit may already have ended this job and pruned it
		// under the history limit. There is no running owner left to settle.
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	job, err := dispatchRequired[protocol.DispatchJob](ctx, db, "dispatch_jobs", owner, "id", identity.String())
	if err != nil {
		return nil, err
	}
	if wakeKind == wakeJobKindModule {
		if claimed > 0 && claimed < attempt {
			return nil, nil
		}
		if claimed > attempt {
			return nil, fault(protocol.ErrorCodeConflict, "wake attempt has not started")
		}
		// The end write committed but its acknowledgement was lost. Keep the
		// original backoff even when the retry deadline has already passed.
		if job.Status == protocol.DispatchStatusQueued && attempt > 0 && job.Error != nil && result != nil {
			return nil, nil
		}
	}
	if job.Status != protocol.DispatchStatusRunning {
		switch job.Status {
		case protocol.DispatchStatusCompleted, protocol.DispatchStatusFailed, protocol.DispatchStatusCancelled, protocol.DispatchStatusUnknown:
			// Only the end write is retried. Preserve the first committed
			// outcome, timestamp and notice after an uncertain commit.
			return nil, nil
		}
		return nil, fault(protocol.ErrorCodeConflict, "callback is not running")
	}
	if wakeKind == wakeJobKindModule {
		if result == nil {
			job.Status, job.Error, job.FinishedMs = protocol.DispatchStatusCompleted, nil, &timestamp
			if err := putWakeDispatchJob(ctx, db, job, attempt, nil); err != nil {
				return nil, err
			}
			if err := pruneDispatchJobs(ctx, db); err != nil {
				return nil, err
			}
			return []protocol.Event{dispatchChanged([]string{owner})}, nil
		}
		job.Error = wakeFault(result)
		if attempt < wakeMaxAttempts {
			notBefore := timestamp + wakeRetryBackoffMs(attempt)
			job.Status, job.FinishedMs = protocol.DispatchStatusQueued, nil
			if err := putWakeDispatchJob(ctx, db, job, attempt, &notBefore); err != nil {
				return nil, err
			}
			return []protocol.Event{dispatchChanged([]string{owner})}, nil
		}
		job.Status, job.FinishedMs = protocol.DispatchStatusFailed, &timestamp
		if err := putWakeDispatchJob(ctx, db, job, attempt, nil); err != nil {
			return nil, err
		}
		notices, err := dispatchNotice(ctx, db, job, nil, timestamp)
		if err != nil {
			return nil, err
		}
		if err := pruneDispatchJobs(ctx, db); err != nil {
			return nil, err
		}
		return append([]protocol.Event{dispatchChanged([]string{owner})}, notices...), nil
	}
	job.Error, job.FinishedMs = dispatchFault(result), &timestamp
	switch {
	case result == nil:
		job.Status = protocol.DispatchStatusCompleted
	case job.Error.Code == protocol.ErrorCodeOutcomeUnknown:
		job.Status = protocol.DispatchStatusUnknown
	case job.Error.Code == protocol.ErrorCodeCancelled:
		job.Status = protocol.DispatchStatusCancelled
	default:
		job.Status = protocol.DispatchStatusFailed
	}
	if err := putDispatchJob(ctx, db, job); err != nil {
		return nil, err
	}
	_, _, reference, err := readDispatchInvocation(ctx, db, identity.String())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	notices, err := dispatchNotice(ctx, db, job, reference, timestamp)
	if err != nil {
		return nil, err
	}
	if err := pruneDispatchJobs(ctx, db); err != nil {
		return nil, err
	}
	return append([]protocol.Event{dispatchChanged([]string{owner})}, notices...), nil
}

func pruneDispatchJobs(ctx context.Context, db *sql.Conn) error {
	user, actor, err := pluginUserIDs(ctx, db)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM dispatch_jobs WHERE "+dispatchJobFilter("", 1, 2)+" AND status NOT IN ('queued','running') AND sequence NOT IN (SELECT sequence FROM dispatch_jobs WHERE "+dispatchJobFilter("", 1, 2)+" ORDER BY sequence DESC LIMIT 2048)", user, actor)
	return err
}

// Only the serial dispatcher claims work. Do not claim new jobs until its
// running set has been recovered. The cursor advances only after commit;
// running callbacks being observed can therefore stay running across pages.
const recoveryPageSize = 16

type DispatchTickState struct {
	After                      int64
	Recovering                 bool
	Recovery, Due, Claim, Next time.Duration
}

func recoverDispatchJobs(ctx context.Context, db *sql.Conn, node protocol.NodeID, timestamp int64, state *DispatchTickState, batch *dispatcher.Batch) ([]string, []protocol.Event, error) {
	user, actor, userErr := pluginUserIDs(ctx, db)
	if userErr != nil {
		return nil, nil, userErr
	}
	type runningRecord struct {
		owner, wakeKind, storage string
		attempt                  int
		sequence                 int64
		body                     []byte
	}
	rows, err := db.QueryContext(ctx, `SELECT package,coalesce(wake_kind,''),attempt,body,sequence,coalesce(storage_user,user)
		FROM dispatch_jobs WHERE status='running' AND sequence>?3 AND `+dispatchJobFilter("", 1, 2)+` ORDER BY sequence LIMIT ?4`, user, actor, state.After, recoveryPageSize+1)
	if err != nil {
		return nil, nil, err
	}
	records := []runningRecord{}
	for rows.Next() {
		var item runningRecord
		if err = rows.Scan(&item.owner, &item.wakeKind, &item.attempt, &item.body, &item.sequence, &item.storage); err != nil {
			break
		}
		records = append(records, item)
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return nil, nil, err
	}
	owners := []string{}
	notices := []protocol.Event{}
	state.Recovering = len(records) > recoveryPageSize
	for _, item := range records[:min(len(records), recoveryPageSize)] {
		state.After = item.sequence
		var job protocol.DispatchJob
		if err := json.Unmarshal(item.body, &job); err != nil {
			return nil, nil, err
		}
		if item.wakeKind == wakeJobKindModule {
			if item.attempt < wakeMaxAttempts {
				jobCtx, err := DispatchJobContext(ctx, db, job.ID)
				if err != nil {
					return nil, nil, err
				}
				job.Status, job.StartedMs, job.FinishedMs, job.Error = protocol.DispatchStatusQueued, nil, nil, nil
				if err := putWakeDispatchJob(jobCtx, db, job, item.attempt, nil); err != nil {
					return nil, nil, err
				}
				owners = append(owners, item.owner)
				continue
			}
			events, err := FinishDispatch(ctx, db, job.ID, fault(protocol.ErrorCodeUnavailable, "wake callback was interrupted after maximum attempts"), timestamp)
			if err != nil {
				return nil, nil, err
			}
			for _, event := range events {
				if changed, ok := event.Data.(protocol.EventDispatchChangedPayload); ok {
					owners = append(owners, changed.Packages...)
				} else {
					notices = append(notices, event)
				}
			}
			continue
		}
		_, callback, _, err := readDispatchInvocation(ctx, db, job.ID.String())
		if err != nil {
			return nil, nil, err
		}
		var stored sql.NullString
		err = db.QueryRowContext(ctx, "SELECT result FROM requests WHERE caller=?1 AND id=?2 AND status='completed'", node[:], job.Request.String()).Scan(&stored)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
		var outcome error
		if err == nil && stored.Valid {
			result, err := decodeDispatchReceipt(stored)
			if err != nil {
				return nil, nil, err
			}
			if result.Err != nil {
				outcome = result.Err
			} else if callback.Completion == protocol.DispatchCompletionTurn {
				if result.Ok == nil || result.Ok.Kind != "queued_turn" {
					outcome = invalid("turn callback did not admit a turn")
				} else {
					turn, ok := protocol.DataAs[protocol.QueuedTurn](result.Ok.Data)
					if !ok {
						return nil, nil, fault(protocol.ErrorCodeInternal, "stored turn admission is invalid")
					}
					run, err := ReadAgentRun(ctx, db, turn.ID)
					if err != nil {
						outcome = err
					} else {
						finished, result := dispatcher.TurnResult(run)
						if !finished {
							work, err := observeDispatchTurn(ctx, db, node, item.storage, job)
							if err != nil {
								return nil, nil, err
							}
							batch.Work = append(batch.Work, work)
							continue
						}
						outcome = result
					}
				}
			}
		} else {
			outcome = fault(protocol.ErrorCodeOutcomeUnknown, "callback was interrupted; its side effects were not replayed")
		}
		events, err := FinishDispatch(ctx, db, job.ID, outcome, timestamp)
		if err != nil {
			return nil, nil, err
		}
		for _, event := range events {
			if changed, ok := event.Data.(protocol.EventDispatchChangedPayload); ok {
				owners = append(owners, changed.Packages...)
			} else {
				notices = append(notices, event)
			}
		}
	}
	return owners, notices, nil
}

// Fetch the body only for an admitted turn still being observed. A join
// against requests can scan the caller's entire receipt history even when
// there are no interrupted jobs.
func observeDispatchTurn(ctx context.Context, db *sql.Conn, node protocol.NodeID, storageID string, job protocol.DispatchJob) (dispatcher.Work, error) {
	var body []byte
	if err := db.QueryRowContext(ctx, "SELECT body FROM requests WHERE caller=?1 AND id=?2 AND status='completed'", node[:], job.Request.String()).Scan(&body); err != nil {
		return dispatcher.Work{}, err
	}
	var request protocol.Request
	if err := json.Unmarshal(body, &request); err != nil {
		return dispatcher.Work{}, err
	}
	storage, err := protocol.ParseUserID(storageID)
	if err != nil {
		return dispatcher.Work{}, err
	}
	current, err := CurrentUser(ctx, db)
	if err != nil {
		return dispatcher.Work{}, err
	}
	return dispatcher.Work{User: current, StorageUser: storage, Job: job.ID, Request: request, Completion: protocol.DispatchCompletionTurn}, nil
}

func DispatchTick(ctx context.Context, db *sql.Conn, node protocol.NodeID, timestamp int64, recovering bool) (dispatcher.Batch, []protocol.Event, error) {
	state := DispatchTickState{Recovering: recovering}
	return state.tick(ctx, db, node, timestamp, false)
}

// Page yields the writer after one page of interrupted callbacks. Callers
// discard the updated state and all work if the transaction fails.
func (s *DispatchTickState) Page(ctx context.Context, db *sql.Conn, node protocol.NodeID, timestamp int64) (dispatcher.Batch, []protocol.Event, error) {
	return s.tick(ctx, db, node, timestamp, true)
}

func (s *DispatchTickState) tick(ctx context.Context, db *sql.Conn, node protocol.NodeID, timestamp int64, yield bool) (dispatcher.Batch, []protocol.Event, error) {
	batch := dispatcher.Batch{Work: []dispatcher.Work{}}
	owners := []string{}
	events := []protocol.Event{}
	start := time.Now()
	for s.Recovering {
		resuming := s.After != 0
		changed, notices, err := recoverDispatchJobs(ctx, db, node, timestamp, s, &batch)
		s.Recovery = time.Since(start)
		if err != nil {
			return batch, nil, err
		}
		owners, events = append(owners, changed...), append(events, notices...)
		// Never claim below a saved recovery cursor. A lost commit response
		// would otherwise leave those claims behind that cursor on retry.
		if yield && (s.Recovering || resuming) {
			batch.Pending = true
			if len(owners) != 0 {
				events = append(events, dispatchChanged(owners))
			}
			return batch, events, nil
		}
	}
	start = time.Now()
	due, err := dueDispatchSchedules(ctx, db, timestamp)
	s.Due = time.Since(start)
	if err != nil {
		return batch, nil, err
	}
	owners = append(owners, due...)
	start = time.Now()
	work, changed, notices, pending, err := claimDispatchJobsBatch(ctx, db, node, timestamp)
	s.Claim = time.Since(start)
	if err != nil {
		return batch, nil, err
	}
	events = append(events, notices...)
	batch.Work = append(batch.Work, work...)
	batch.Pending = pending
	owners = append(owners, changed...)
	start = time.Now()
	defer func() { s.Next = time.Since(start) }()
	batch.NextMs, err = nextDispatchSchedule(ctx, db, timestamp)
	if err != nil {
		return batch, nil, err
	}
	retryMs, err := nextWakeRetry(ctx, db, timestamp)
	if err != nil {
		return batch, nil, err
	}
	if retryMs != nil && (batch.NextMs == nil || *retryMs < *batch.NextMs) {
		batch.NextMs = retryMs
	}
	if len(owners) != 0 {
		events = append(events, dispatchChanged(owners))
	}
	return batch, events, nil
}
