package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const notificationTargetPayloadLimit = 16 * 1024

func ReadNotifications(ctx context.Context, db *sql.Conn) ([]protocol.NotificationNotice, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	return readBodies[protocol.NotificationNotice](ctx, db, `SELECT n.body FROM notifications n LEFT JOIN sessions s ON s.id=json_extract(n.body,'$.content.session') LEFT JOIN projects p ON p.id=s.project WHERE CASE WHEN json_extract(n.body,'$.content.session') IS NULL THEN coalesce(n.owner,(SELECT id FROM users WHERE local=1))=?1 WHEN s.project IS NULL THEN coalesce(s.owner,(SELECT id FROM users WHERE local=1))=?1 ELSE p.visibility='shared' OR coalesce(p.owner,(SELECT id FROM users WHERE local=1))=?1 END ORDER BY n.sequence DESC LIMIT 200`, user.ID.String())
}

func putNotice(ctx context.Context, db *sql.Conn, value protocol.NotificationNotice) error {
	body, err := encode(value)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "UPDATE notifications SET body=?2 WHERE id=?1", value.ID.String(), body)
	return err
}

func validateNotificationDraft(ctx context.Context, db *sql.Conn, content protocol.NotificationDraft) error {
	switch content.Kind {
	case protocol.NotificationKindInfo, protocol.NotificationKindSuccess, protocol.NotificationKindWarning, protocol.NotificationKindError:
	default:
		return invalid("invalid notification kind")
	}
	if strings.TrimSpace(content.Title) == "" || len(content.Title) > 512 || len(content.Message) > 4096 {
		return invalid("invalid notification content")
	}
	if p := content.Presentation; p != nil {
		if strings.TrimSpace(p.Heading) == "" || len(p.Heading) > 128 || len(p.Locales) > 32 {
			return invalid("invalid notification presentation")
		}
		for locale, heading := range p.Locales {
			valid := locale != "" && len(locale) <= 32
			for _, b := range []byte(locale) {
				if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-') {
					valid = false
				}
			}
			if !valid || strings.TrimSpace(heading) == "" || len(heading) > 128 {
				return invalid("invalid notification presentation")
			}
		}
	}
	if content.Session != nil {
		if err := CheckSessionAccess(ctx, db, *content.Session); err != nil {
			return err
		}
		if err := requireSession(ctx, db, *content.Session); err != nil {
			return err
		}
	}
	if details := content.Details; details != nil {
		var body string
		switch value := details.Data.(type) {
		case *protocol.NotificationDetailsTextPayload:
			if value != nil {
				body = value.Body
			}
		case protocol.NotificationDetailsTextPayload:
			body = value.Body
		}
		if details.Kind != "text" || strings.TrimSpace(body) == "" || len(body) > 8192 {
			return invalid("notification details must be bounded text")
		}
	}
	if target := content.Target; target != nil {
		page := target.Page
		if page == "" || len(page) > 128 || strings.TrimSpace(page) != page || strings.ContainsFunc(page, unicode.IsControl) {
			return invalid("invalid notification target page")
		}
		if len(target.Payload) > 0 {
			if len(target.Payload) > notificationTargetPayloadLimit || !json.Valid(target.Payload) {
				return invalid("invalid notification target payload")
			}
		}
	}
	if content.Key != "" {
		if len(content.Key) > 256 || strings.TrimSpace(content.Key) != content.Key || strings.ContainsFunc(content.Key, unicode.IsControl) {
			return invalid("invalid notification key")
		}
	}
	return nil
}

func notificationCommand(ctx context.Context, db *sql.Conn, command protocol.Command) (protocol.Output, []protocol.Event, error) {
	switch input := command.Data.(type) {
	case *protocol.CommandPublishNotificationPayload:
		info, err := ReadPlugin(ctx, db, input.Package.Name)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if info == nil {
			if native, ok := NativeStorageInfoForReference(input.Package); ok {
				info = &native
			}
		}
		if info == nil {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotFound, "notification plugin is unavailable")
		}
		summary := info.Summary
		if summary.Name != input.Package.Name || summary.Digest != input.Package.Digest || summary.SettingsRevision != input.Package.SettingsRevision {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeRevisionConflict, "notification plugin changed")
		}
		if !summary.Enabled || summary.Compatibility.Kind != "compatible" {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotConfigured, "notification plugin is disabled")
		}
		content := input.Content
		if err := validateNotificationDraft(ctx, db, content); err != nil {
			return protocol.Output{}, nil, err
		}
		value, err := insertNotice(ctx, db, input.Package.Name, content, time.Now().UnixMilli())
		return protocol.Output{Kind: "notification", Data: value}, []protocol.Event{{Kind: "notification_changed", Data: value}}, err
	case *protocol.CommandMarkNotificationReadPayload:
		value, err := readBody[protocol.NotificationNotice](ctx, db, "SELECT body FROM notifications WHERE id=?1", input.ID.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if value == nil {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotFound, "notification is unavailable")
		}
		if value.Read {
			return protocol.Output{Kind: "notification", Data: *value}, nil, nil
		}
		value.Read = true
		if err := putNotice(ctx, db, *value); err != nil {
			return protocol.Output{}, nil, err
		}
		return protocol.Output{Kind: "notification", Data: *value}, []protocol.Event{{Kind: "notification_changed", Data: *value}}, nil
	}
	var ids []protocol.NotificationID
	switch input := command.Data.(type) {
	case *protocol.CommandMarkNotificationsReadPayload:
		ids = input.IDs
	case *protocol.CommandDismissReadNotificationsPayload:
		ids = input.IDs
	case *protocol.CommandDismissNotificationsPayload:
		ids = input.IDs
	}
	if len(ids) > protocol.NotificationLimit {
		return protocol.Output{}, nil, invalid("too many notifications")
	}
	changed := []protocol.NotificationID{}
	for _, id := range ids {
		if command.Kind == "dismiss_notifications" {
			if err := retainResourceAudience(ctx, db, "notification", id.String()); err != nil {
				return protocol.Output{}, nil, err
			}
			if _, err := db.ExecContext(ctx, "DELETE FROM notifications WHERE id=?1", id.String()); err != nil {
				return protocol.Output{}, nil, err
			}
			continue
		}
		value, err := readBody[protocol.NotificationNotice](ctx, db, "SELECT body FROM notifications WHERE id=?1", id.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if value == nil {
			continue
		}
		if command.Kind == "mark_notifications_read" && !value.Read {
			value.Read = true
			if err := putNotice(ctx, db, *value); err != nil {
				return protocol.Output{}, nil, err
			}
			changed = append(changed, id)
		}
		if command.Kind == "dismiss_read_notifications" && value.Read {
			if err := retainResourceAudience(ctx, db, "notification", id.String()); err != nil {
				return protocol.Output{}, nil, err
			}
			if _, err := db.ExecContext(ctx, "DELETE FROM notifications WHERE id=?1", id.String()); err != nil {
				return protocol.Output{}, nil, err
			}
			changed = append(changed, id)
		}
	}
	output := protocol.Output{Kind: "notifications_updated"}
	if command.Kind == "dismiss_notifications" {
		output.Kind = "notifications_dismissed"
		changed = ids
	}
	if len(changed) == 0 {
		return output, nil, nil
	}
	if command.Kind == "mark_notifications_read" {
		return output, []protocol.Event{{Kind: "notifications_read", Data: protocol.EventNotificationsReadPayload{IDs: changed}}}, nil
	}
	return output, []protocol.Event{{Kind: "notifications_dismissed", Data: protocol.EventNotificationsDismissedPayload{IDs: changed}}}, nil
}
