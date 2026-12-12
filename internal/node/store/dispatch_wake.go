package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	dispatcher "github.com/sailry/sailry-harness/internal/node/dispatch"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// WakeMissedPolicy controls what happens when a module wake schedule fires late
// after the Node was stopped or asleep.
type WakeMissedPolicy string

const (
	WakeMissedSkip     WakeMissedPolicy = "skip"
	WakeMissedCoalesce WakeMissedPolicy = "coalesce"
)

// WakeSchedule describes one module-owned durable wake schedule stored in the
// module's native dispatch namespace.
type WakeSchedule struct {
	Key      string // module-chosen, e.g. "brief/<project>"
	Revision uint64
	Enabled  bool
	Topic    string
	Payload  json.RawMessage
	Timing   protocol.DispatchTiming // reuse once/every/weekly
	Missed   WakeMissedPolicy        // "skip" | "coalesce" (default coalesce: one catch-up run)
	NextMs   *int64                  // read-only
}

const (
	wakeJobKindModule = "module"
	wakeKeyMaxLen     = 256
	wakeMaxAttempts   = 3
	// wakeSkipGraceMs bounds normal timer and sleep-recheck jitter (exceeding
	// dispatch.Recheck = 30s) so on-time runs still fire under WakeMissedSkip
	// while slots missed during downtime or sleep are dropped.
	wakeSkipGraceMs       = 60 * 1000
	wakeRetryMaxBackoffMs = 15 * 60 * 1000
)

func wakeRetryBackoffMs(attempt int) int64 {
	switch attempt {
	case 1:
		return 1 * 60 * 1000
	case 2:
		return 5 * 60 * 1000
	default:
		return wakeRetryMaxBackoffMs
	}
}

func validateWakeKey(key string) error {
	if len(key) == 0 || len(key) > wakeKeyMaxLen || !utf8.ValidString(key) {
		return invalid("wake key must be a non-empty printable string up to 256 bytes")
	}
	for _, r := range key {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return invalid("wake key must be a non-empty printable string up to 256 bytes")
		}
	}
	return nil
}

func validateWakeDedupeKey(key string) error {
	if key == "" {
		return nil
	}
	if len(key) > wakeKeyMaxLen || !utf8.ValidString(key) {
		return invalid("wake dedupe key must be a printable string up to 256 bytes")
	}
	for _, r := range key {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return invalid("wake dedupe key must be a printable string up to 256 bytes")
		}
	}
	return nil
}

func validateWakeMissed(policy WakeMissedPolicy) (WakeMissedPolicy, error) {
	switch policy {
	case "", WakeMissedCoalesce:
		return WakeMissedCoalesce, nil
	case WakeMissedSkip:
		return WakeMissedSkip, nil
	default:
		return "", invalid("wake missed policy must be skip or coalesce")
	}
}

func normalizeWakePayload(payload json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		return json.RawMessage("null"), nil
	}
	if !json.Valid(trimmed) {
		return nil, invalid("wake payload must be valid JSON")
	}
	return bytes.Clone(trimmed), nil
}

func wakeFault(err error) *protocol.Fault {
	if err == nil {
		return nil
	}
	var failure *protocol.Fault
	if errors.As(err, &failure) {
		return failure
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "wake callback timed out"}
	}
	if errors.Is(err, context.Canceled) {
		return &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "wake callback was cancelled"}
	}
	message := strings.TrimSpace(err.Error())
	if message == "" {
		message = "wake callback failed"
	}
	message = truncateUTF8Bytes(message, 1024)
	return &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: message}
}

func requireRegisteredWakeNamespace(ctx context.Context, namespace string) error {
	if err := dispatchName(namespace); err != nil {
		return err
	}
	if !hasNativeWakeNamespace(ctx, namespace) {
		return fault(protocol.ErrorCodePermissionDenied, "wake namespace is not registered")
	}
	return nil
}

// SetNativeWakeSchedule upserts one module-owned wake schedule keyed by
// (namespace, input.Key) with optimistic revision checking.
func SetNativeWakeSchedule(ctx context.Context, db *sql.Conn, namespace string, input WakeSchedule, timestamp int64) (WakeSchedule, []protocol.Event, error) {
	if err := requireRegisteredWakeNamespace(ctx, namespace); err != nil {
		return WakeSchedule{}, nil, err
	}
	if err := validateWakeKey(input.Key); err != nil {
		return WakeSchedule{}, nil, err
	}
	if err := dispatchName(input.Topic); err != nil {
		return WakeSchedule{}, nil, err
	}
	missed, err := validateWakeMissed(input.Missed)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	payload, err := normalizeWakePayload(input.Payload)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	if err := dispatchData(payload); err != nil {
		return WakeSchedule{}, nil, err
	}
	timing := input.Timing
	if timing.Kind == "weekly" {
		value, ok := protocol.DataAs[protocol.DispatchTimingWeeklyPayload](timing.Data)
		if !ok {
			return WakeSchedule{}, nil, invalid("schedule timing is invalid")
		}
		value.Weekdays = append(protocol.Bytes{}, value.Weekdays...)
		slices.Sort(value.Weekdays)
		timing.Data = value
	}
	first, err := dispatcher.First(timing, timestamp)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	user, err := pluginUserID(ctx, db)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	previous, err := readBody[protocol.DispatchSchedule](ctx, db, "SELECT body FROM dispatch_user_schedules WHERE user=?1 AND package=?2 AND wake_key=?3", user, namespace, input.Key)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	var revision uint64
	id := protocol.NewScheduleID()
	if previous != nil {
		revision = previous.Revision
		id = previous.ID
	}
	if err := checkRevision(revision, input.Revision); err != nil {
		return WakeSchedule{}, nil, err
	}
	if previous == nil {
		if err := dispatchCapacity(ctx, db, "dispatch_user_schedules", namespace); err != nil {
			return WakeSchedule{}, nil, err
		}
	}
	nextRev, err := nextRevision(input.Revision)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	nextMs := &first
	if previous != nil && (timing.Kind == "once" || previous.Enabled || (previous.NextMs != nil && *previous.NextMs > timestamp)) {
		oldTiming, err := encode(previous.Timing)
		if err != nil {
			return WakeSchedule{}, nil, err
		}
		newTiming, err := encode(timing)
		if err != nil {
			return WakeSchedule{}, nil, err
		}
		if bytes.Equal(oldTiming, newTiming) {
			nextMs = previous.NextMs
		}
	}
	schedule := protocol.DispatchSchedule{
		ID:       id,
		Revision: nextRev,
		Enabled:  input.Enabled,
		Topic:    input.Topic,
		Payload:  payload,
		Timing:   timing,
		NextMs:   nextMs,
	}
	if err := bindStoredDispatchLocation(ctx, db, &schedule); err != nil {
		return WakeSchedule{}, nil, err
	}
	if err := dispatchBudget(ctx, db, "dispatch_user_schedules", namespace, "id", schedule.ID.String(), schedule); err != nil {
		return WakeSchedule{}, nil, err
	}
	body, err := encode(schedule)
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	var due *int64
	if schedule.Enabled {
		due = schedule.NextMs
	}
	_, err = db.ExecContext(ctx,
		"INSERT INTO dispatch_user_schedules(package,id,next_ms,body,user,wake_key,missed_policy) VALUES(?1,?2,?3,?4,?5,?6,?7) ON CONFLICT(user,package,id) DO UPDATE SET next_ms=excluded.next_ms,body=excluded.body,wake_key=excluded.wake_key,missed_policy=excluded.missed_policy",
		namespace, schedule.ID.String(), due, body, user, input.Key, string(missed))
	if err != nil {
		return WakeSchedule{}, nil, err
	}
	saved := WakeSchedule{
		Key:      input.Key,
		Revision: schedule.Revision,
		Enabled:  schedule.Enabled,
		Topic:    schedule.Topic,
		Payload:  bytes.Clone(schedule.Payload),
		Timing:   schedule.Timing,
		Missed:   missed,
		NextMs:   cloneInt64Ptr(schedule.NextMs),
	}
	return saved, []protocol.Event{dispatchChanged([]string{namespace})}, nil
}

// RemoveNativeWakeSchedule deletes one module-owned wake schedule when its
// revision matches expectedRevision.
func RemoveNativeWakeSchedule(ctx context.Context, db *sql.Conn, namespace, key string, expectedRevision uint64) ([]protocol.Event, error) {
	if err := requireRegisteredWakeNamespace(ctx, namespace); err != nil {
		return nil, err
	}
	if err := validateWakeKey(key); err != nil {
		return nil, err
	}
	user, err := pluginUserID(ctx, db)
	if err != nil {
		return nil, err
	}
	schedule, err := readBody[protocol.DispatchSchedule](ctx, db, "SELECT body FROM dispatch_user_schedules WHERE user=?1 AND package=?2 AND wake_key=?3", user, namespace, key)
	if err != nil {
		return nil, err
	}
	if schedule == nil {
		return nil, fault(protocol.ErrorCodeNotFound, "wake schedule is unavailable")
	}
	if err := checkRevision(schedule.Revision, expectedRevision); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM dispatch_user_schedules WHERE user=?1 AND package=?2 AND id=?3", user, namespace, schedule.ID.String()); err != nil {
		return nil, err
	}
	return []protocol.Event{dispatchChanged([]string{namespace})}, nil
}

// ListNativeWakeSchedules lists module-owned wake schedules in namespace whose
// Key starts with prefix (or all schedules when prefix is empty).
func ListNativeWakeSchedules(ctx context.Context, db *sql.Conn, namespace, prefix string) ([]WakeSchedule, error) {
	if err := requireRegisteredWakeNamespace(ctx, namespace); err != nil {
		return nil, err
	}
	user, err := pluginUserID(ctx, db)
	if err != nil {
		return nil, err
	}
	node, err := storageNode(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx,
		"SELECT wake_key,coalesce(missed_policy,'coalesce'),body FROM dispatch_user_schedules WHERE user=?1 AND package=?2 AND wake_key IS NOT NULL ORDER BY wake_key",
		user, namespace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WakeSchedule{}
	for rows.Next() {
		var key, missed string
		var body []byte
		if err := rows.Scan(&key, &missed, &body); err != nil {
			return nil, err
		}
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		var schedule protocol.DispatchSchedule
		if err := json.Unmarshal(body, &schedule); err != nil {
			return nil, err
		}
		if err := bindDispatchLocation(node, &schedule); err != nil {
			return nil, err
		}
		policy := WakeMissedPolicy(missed)
		if policy == "" {
			policy = WakeMissedCoalesce
		}
		out = append(out, WakeSchedule{
			Key:      key,
			Revision: schedule.Revision,
			Enabled:  schedule.Enabled,
			Topic:    schedule.Topic,
			Payload:  bytes.Clone(schedule.Payload),
			Timing:   schedule.Timing,
			Missed:   policy,
			NextMs:   cloneInt64Ptr(schedule.NextMs),
		})
	}
	return out, rows.Err()
}

// PublishNativeWake enqueues a topic event for a registered WakeProvider. A
// non-empty dedupeKey collapses duplicate publishes while a matching job is
// still queued, returning the pending job's existing EventID.
func PublishNativeWake(ctx context.Context, db *sql.Conn, namespace, topic string, payload json.RawMessage, dedupeKey string, timestamp int64) (protocol.EventID, []protocol.Event, error) {
	if err := requireRegisteredWakeNamespace(ctx, namespace); err != nil {
		return protocol.EventID{}, nil, err
	}
	if err := dispatchName(topic); err != nil {
		return protocol.EventID{}, nil, err
	}
	if err := validateWakeDedupeKey(dedupeKey); err != nil {
		return protocol.EventID{}, nil, err
	}
	normalized, err := normalizeWakePayload(payload)
	if err != nil {
		return protocol.EventID{}, nil, err
	}
	if err := dispatchData(normalized); err != nil {
		return protocol.EventID{}, nil, err
	}
	user, actor, err := pluginUserIDs(ctx, db)
	if err != nil {
		return protocol.EventID{}, nil, err
	}
	if dedupeKey != "" {
		existing, err := readBody[protocol.DispatchJob](ctx, db,
			"SELECT body FROM dispatch_jobs WHERE package=?1 AND queue=?2 AND dedupe_key=?3 AND status='queued' AND wake_kind=?4 AND "+dispatchJobFilter("", 5, 6)+" ORDER BY sequence ASC LIMIT 1",
			namespace, topic, dedupeKey, wakeJobKindModule, user, actor)
		if err != nil {
			return protocol.EventID{}, nil, err
		}
		if existing != nil {
			return existing.Event.ID, nil, nil
		}
	}
	event := protocol.DispatchEvent{
		ID:          protocol.NewEventID(),
		Source:      protocol.DispatchSource{Package: namespace, Topic: topic},
		Payload:     normalized,
		TimestampMs: timestamp,
	}
	if _, err := enqueueNativeWakeJob(ctx, db, namespace, topic, event, dedupeKey, timestamp); err != nil {
		return protocol.EventID{}, nil, err
	}
	storageUser, err := pluginUserID(ctx, db)
	if err != nil {
		return protocol.EventID{}, nil, err
	}
	if err := recordDispatchEvent(ctx, db, storageUser, event); err != nil {
		return protocol.EventID{}, nil, err
	}
	return event.ID, []protocol.Event{dispatchChanged([]string{namespace})}, nil
}

func enqueueNativeWakeJob(ctx context.Context, db *sql.Conn, namespace, topic string, event protocol.DispatchEvent, dedupeKey string, timestamp int64) (protocol.DispatchJob, error) {
	user, actor, err := pluginUserIDs(ctx, db)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	storage, err := pluginUserID(ctx, db)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	job := protocol.DispatchJob{
		ID:        protocol.NewJobID(),
		Event:     event,
		Handler:   topic,
		Queue:     topic,
		Request:   protocol.NewRequestID(),
		Status:    protocol.DispatchStatusQueued,
		CreatedMs: timestamp,
	}
	if err := bindStoredDispatchLocation(ctx, db, &job); err != nil {
		return protocol.DispatchJob{}, err
	}
	// Avoid overlapping a wake schedule with its own unfinished previous run,
	// while still allowing distinct schedules sharing a topic to queue in order.
	if event.Schedule != nil {
		var busy bool
		if err := db.QueryRowContext(ctx,
			"SELECT EXISTS(SELECT 1 FROM dispatch_jobs WHERE status IN ('queued','running') AND package=?1 AND wake_kind=?2 AND json_extract(body,'$.event.schedule')=?3 AND "+dispatchJobFilter("", 4, 5)+")",
			namespace, wakeJobKindModule, event.Schedule.String(), user, actor).Scan(&busy); err != nil {
			return protocol.DispatchJob{}, err
		}
		if busy {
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
	// Native wake jobs run in-process via WakeProvider.OnWake and have no
	// protocol Command callback.
	callback := []byte("null")
	capture, err := encodeDispatchCapture(nil, false)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	sequence, err := NextCounter(ctx, db, CounterDispatchJobs)
	if err != nil {
		return protocol.DispatchJob{}, err
	}
	var dedupe any
	if dedupeKey != "" {
		dedupe = dedupeKey
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO dispatch_jobs(id,package,queue,status,body,callback,reference,sequence,user,storage_user,wake_kind,attempt,not_before_ms,dedupe_key) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,0,NULL,?12)",
		job.ID.String(), namespace, job.Queue, string(job.Status), body, callback, capture, sequence, user, storage, wakeJobKindModule, dedupe); err != nil {
		return protocol.DispatchJob{}, err
	}
	if job.Status != protocol.DispatchStatusQueued {
		err = pruneDispatchJobs(ctx, db)
	}
	return job, err
}

func putWakeDispatchJob(ctx context.Context, db *sql.Conn, job protocol.DispatchJob, attempt int, notBeforeMs *int64) error {
	if err := bindStoredDispatchLocation(ctx, db, &job); err != nil {
		return err
	}
	user, actor, err := pluginUserIDs(ctx, db)
	if err != nil {
		return err
	}
	body, err := encode(job)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		"UPDATE dispatch_jobs SET status=?2,body=?3,attempt=?4,not_before_ms=?5 WHERE id=?1 AND "+dispatchJobFilter("", 6, 7),
		job.ID.String(), string(job.Status), body, attempt, notBeforeMs, user, actor)
	return err
}

func nextWakeRetry(ctx context.Context, db *sql.Conn, timestamp int64) (*int64, error) {
	user, actor, err := pluginUserIDs(ctx, db)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx,
		"SELECT package,min(not_before_ms) FROM dispatch_jobs WHERE status='queued' AND wake_kind=?1 AND not_before_ms IS NOT NULL AND not_before_ms>?2 AND "+dispatchJobFilter("", 3, 4)+" GROUP BY package",
		wakeJobKindModule, timestamp, user, actor)
	if err != nil {
		return nil, err
	}
	var next *int64
	for rows.Next() {
		var pkg string
		var due int64
		if err = rows.Scan(&pkg, &due); err != nil {
			break
		}
		if !hasNativeWakeNamespace(ctx, pkg) {
			continue
		}
		if next == nil || due < *next {
			value := due
			next = &value
		}
	}
	return next, errors.Join(err, rows.Err(), rows.Close())
}

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}
