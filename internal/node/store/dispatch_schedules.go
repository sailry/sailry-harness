package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"sort"

	dispatcher "github.com/sailry/sailry-harness/internal/node/dispatch"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func saveDispatchSchedule(ctx context.Context, db *sql.Conn, packageName string, schedule protocol.DispatchSchedule, timestamp int64) (protocol.DispatchSchedule, error) {
	if err := bindStoredDispatchLocation(ctx, db, &schedule); err != nil {
		return protocol.DispatchSchedule{}, err
	}
	if err := dispatchName(schedule.Topic); err != nil {
		return protocol.DispatchSchedule{}, err
	}
	if err := dispatchData(schedule.Payload); err != nil {
		return protocol.DispatchSchedule{}, err
	}
	if schedule.Timing.Kind == "weekly" {
		value, ok := protocol.DataAs[protocol.DispatchTimingWeeklyPayload](schedule.Timing.Data)
		if !ok {
			return protocol.DispatchSchedule{}, invalid("schedule timing is invalid")
		}
		value.Weekdays = append(protocol.Bytes{}, value.Weekdays...)
		slices.Sort(value.Weekdays)
		schedule.Timing.Data = value
	}
	first, err := dispatcher.First(schedule.Timing, timestamp)
	if err != nil {
		return protocol.DispatchSchedule{}, err
	}
	user, userErr := pluginUserID(ctx, db)
	if userErr != nil {
		return protocol.DispatchSchedule{}, userErr
	}
	previous, err := readBody[protocol.DispatchSchedule](ctx, db, "SELECT body FROM dispatch_user_schedules WHERE package=?1 AND id=?2 AND user=?3", packageName, schedule.ID.String(), user)
	if err != nil {
		return protocol.DispatchSchedule{}, err
	}
	var revision uint64
	if previous != nil {
		revision = previous.Revision
	}
	if err := checkRevision(revision, schedule.Revision); err != nil {
		return protocol.DispatchSchedule{}, err
	}
	if previous == nil {
		if err := dispatchCapacity(ctx, db, "dispatch_user_schedules", packageName); err != nil {
			return protocol.DispatchSchedule{}, err
		}
	}
	schedule.Revision, err = nextRevision(schedule.Revision)
	if err != nil {
		return protocol.DispatchSchedule{}, err
	}
	schedule.NextMs = &first
	if previous != nil && (schedule.Timing.Kind == "once" || previous.Enabled || (previous.NextMs != nil && *previous.NextMs > timestamp)) {
		oldTiming, err := encode(previous.Timing)
		if err != nil {
			return protocol.DispatchSchedule{}, err
		}
		newTiming, err := encode(schedule.Timing)
		if err != nil {
			return protocol.DispatchSchedule{}, err
		}
		if bytes.Equal(oldTiming, newTiming) {
			schedule.NextMs = previous.NextMs
		}
	}
	return schedule, putDispatchSchedule(ctx, db, packageName, schedule)
}

func putDispatchSchedule(ctx context.Context, db *sql.Conn, packageName string, schedule protocol.DispatchSchedule) error {
	if err := bindStoredDispatchLocation(ctx, db, &schedule); err != nil {
		return err
	}
	user, userErr := pluginUserID(ctx, db)
	if userErr != nil {
		return userErr
	}
	if err := dispatchBudget(ctx, db, "dispatch_user_schedules", packageName, "id", schedule.ID.String(), schedule); err != nil {
		return err
	}
	body, err := encode(schedule)
	if err != nil {
		return err
	}
	var due *int64
	if schedule.Enabled {
		due = schedule.NextMs
	}
	_, err = db.ExecContext(ctx, "INSERT INTO dispatch_user_schedules(package,id,next_ms,body,user) VALUES(?1,?2,?3,?4,?5) ON CONFLICT(user,package,id) DO UPDATE SET next_ms=excluded.next_ms,body=excluded.body",
		packageName, schedule.ID.String(), due, body, user)
	return err
}

// Native tasks and reminders save a handler under the schedule's own ID.
// Its immutable reference distinguishes migrated schedules from removed packages
// that happened to use the same namespace.
const scheduleHandlerJoin = ` FROM dispatch_user_schedules s LEFT JOIN dispatch_user_handlers h
	ON h.user=s.user AND h.package=s.package AND h.name=s.id AND h.source=s.package
	AND h.topic=json_extract(s.body,'$.topic') `

func dueDispatchSchedules(ctx context.Context, db *sql.Conn, timestamp int64) ([]string, error) {
	user, userErr := pluginUserID(ctx, db)
	if userErr != nil {
		return nil, userErr
	}
	type record struct {
		packageName, identity, digest string
		isWake                        bool
		missedPolicy                  string
	}
	rows, err := db.QueryContext(ctx, `SELECT s.package,s.id,coalesce(json_extract(h.reference,'$.digest'),''),s.wake_key IS NOT NULL,coalesce(s.missed_policy,'')`+scheduleHandlerJoin+
		`WHERE s.next_ms<=?1 AND s.user=?2 ORDER BY s.next_ms`, timestamp, user)
	if err != nil {
		return nil, err
	}
	records := []record{}
	for rows.Next() {
		var item record
		if err = rows.Scan(&item.packageName, &item.identity, &item.digest, &item.isWake, &item.missedPolicy); err != nil {
			break
		}
		records = append(records, item)
	}
	readErr := rows.Err()
	closeErr := rows.Close()
	if err = errors.Join(err, readErr, closeErr); err != nil {
		return nil, err
	}
	changed := []string{}
	// Most ticks find nothing due and read no plugin.
	if len(records) == 0 {
		return changed, nil
	}
	plugins, err := ReadPluginInfos(ctx, db)
	if err != nil {
		return nil, err
	}
	enabled := map[string]bool{}
	installed := map[string]bool{}
	for _, info := range plugins {
		installed[info.Summary.Name] = true
		if info.Summary.Enabled {
			enabled[info.Summary.Name] = true
		}
	}
	records = slices.DeleteFunc(records, func(item record) bool {
		if item.isWake {
			return !hasNativeWakeNamespace(ctx, item.packageName)
		}
		if item.packageName == dispatchNativeOwner || enabled[item.packageName] {
			return false
		}
		return installed[item.packageName] || !nativeDispatchCapture(ctx, item.packageName, item.digest)
	})
	attempted := 0
	for _, item := range records {
		if attempted == 64 {
			break
		}
		schedule, err := dispatchRequired[protocol.DispatchSchedule](ctx, db, "dispatch_user_schedules", item.packageName, "id", item.identity)
		if err != nil {
			return nil, err
		}
		scheduled, next, err := dispatcher.Occurrence(schedule, timestamp)
		if err != nil {
			var failure *protocol.Fault
			if errors.As(err, &failure) && failure.Code == protocol.ErrorCodeInvalidRequest {
				continue
			}
			return nil, err
		}
		attempted++
		if item.isWake {
			policy := WakeMissedPolicy(item.missedPolicy)
			if policy == "" {
				policy = WakeMissedCoalesce
			}
			if policy == WakeMissedSkip && timestamp-scheduled > wakeSkipGraceMs {
				schedule.NextMs = next
				if err := putDispatchSchedule(ctx, db, item.packageName, schedule); err != nil {
					return nil, err
				}
				changed = append(changed, item.packageName)
				continue
			}
			event := protocol.DispatchEvent{
				ID: protocol.NewEventID(), Source: protocol.DispatchSource{Package: item.packageName, Topic: schedule.Topic},
				Payload: schedule.Payload, TimestampMs: timestamp, Schedule: &schedule.ID, ScheduledMs: &scheduled,
			}
			if _, err := db.ExecContext(ctx, "SAVEPOINT dispatch_due"); err != nil {
				return nil, err
			}
			_, publishErr := enqueueNativeWakeJob(ctx, db, item.packageName, schedule.Topic, event, "", timestamp)
			if publishErr == nil {
				publishErr = recordDispatchEvent(ctx, db, user, event)
			}
			if publishErr != nil {
				_, rollbackErr := db.ExecContext(ctx, "ROLLBACK TO dispatch_due")
				_, releaseErr := db.ExecContext(ctx, "RELEASE dispatch_due")
				if err := errors.Join(rollbackErr, releaseErr); err != nil {
					return nil, err
				}
				var failure *protocol.Fault
				if errors.As(publishErr, &failure) && failure.Code == protocol.ErrorCodeBusy {
					continue
				}
				return nil, publishErr
			}
			if _, err := db.ExecContext(ctx, "RELEASE dispatch_due"); err != nil {
				return nil, err
			}
			changed = append(changed, item.packageName)
			schedule.NextMs = next
			if err := putDispatchSchedule(ctx, db, item.packageName, schedule); err != nil {
				return nil, err
			}
			continue
		}
		event := protocol.DispatchEvent{
			ID: protocol.NewEventID(), Source: protocol.DispatchSource{Package: item.packageName, Topic: schedule.Topic},
			Payload: schedule.Payload, TimestampMs: timestamp, Schedule: &schedule.ID, ScheduledMs: &scheduled,
		}
		if _, err := db.ExecContext(ctx, "SAVEPOINT dispatch_due"); err != nil {
			return nil, err
		}
		_, owners, publishErr := publishDispatch(ctx, db, event, timestamp)
		if publishErr != nil {
			_, rollbackErr := db.ExecContext(ctx, "ROLLBACK TO dispatch_due")
			_, releaseErr := db.ExecContext(ctx, "RELEASE dispatch_due")
			if err := errors.Join(rollbackErr, releaseErr); err != nil {
				return nil, err
			}
			var failure *protocol.Fault
			if errors.As(publishErr, &failure) && failure.Code == protocol.ErrorCodeBusy {
				continue
			}
			return nil, publishErr
		}
		if _, err := db.ExecContext(ctx, "RELEASE dispatch_due"); err != nil {
			return nil, err
		}
		changed = append(changed, owners...)
		schedule.NextMs = next
		if err := putDispatchSchedule(ctx, db, item.packageName, schedule); err != nil {
			return nil, err
		}
	}
	sort.Strings(changed)
	return slices.Compact(changed), nil
}

func nextDispatchSchedule(ctx context.Context, db *sql.Conn, timestamp int64) (*int64, error) {
	user, userErr := pluginUserID(ctx, db)
	if userErr != nil {
		return nil, userErr
	}
	type record struct {
		packageName, digest string
		isWake              bool
		due                 int64
	}
	rows, err := db.QueryContext(ctx, `SELECT s.package,coalesce(json_extract(h.reference,'$.digest'),'') AS digest,s.wake_key IS NOT NULL AS is_wake,min(s.next_ms)`+scheduleHandlerJoin+
		`WHERE s.next_ms IS NOT NULL AND s.user=?1 GROUP BY s.package,digest,is_wake`, user)
	if err != nil {
		return nil, err
	}
	records := []record{}
	for rows.Next() {
		var item record
		if err = rows.Scan(&item.packageName, &item.digest, &item.isWake, &item.due); err != nil {
			break
		}
		records = append(records, item)
	}
	readErr := rows.Err()
	closeErr := rows.Close()
	if err = errors.Join(err, readErr, closeErr); err != nil {
		return nil, err
	}
	var next *int64
	for _, item := range records {
		if item.isWake {
			if !hasNativeWakeNamespace(ctx, item.packageName) {
				continue
			}
		} else if item.packageName != dispatchNativeOwner {
			info, err := ReadPlugin(ctx, db, item.packageName)
			if err != nil {
				return nil, err
			}
			if info == nil {
				if !nativeDispatchCapture(ctx, item.packageName, item.digest) {
					continue
				}
			} else if !info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" {
				continue
			}
		}
		due := item.due
		if due <= timestamp {
			due = math.MaxInt64
			if timestamp <= math.MaxInt64-1000 {
				due = timestamp + 1000
			}
		}
		if next == nil || due < *next {
			next = &due
		}
	}
	return next, nil
}
