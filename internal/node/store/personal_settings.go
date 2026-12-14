package store

import (
	"context"
	"database/sql"
	"errors"
)

func personalSettingKind(kind string) bool {
	switch kind {
	case "media", "compaction", "search", "terminal", "computer", "external_browser", "suggestions", "ai":
		return true
	}
	return false
}

func personalSettingHasLegacyTable(kind string) bool {
	switch kind {
	case "media", "compaction", "search", "terminal":
		return true
	}
	return false
}

func readPersonalSetting[T any](ctx context.Context, db *sql.Conn, kind string) (*T, error) {
	if !personalSettingKind(kind) {
		return nil, errors.New("invalid personal setting")
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	if personalSettingHasLegacyTable(kind) {
		legacy, err := LegacyStorageUser(ctx, db)
		if err != nil {
			return nil, err
		}
		if user.ID == legacy {
			table := kind + "_settings"
			useLegacy := true
			if optionalConfigurationTable(table) {
				useLegacy, err = tableExists(ctx, db, table)
				if err != nil {
					return nil, err
				}
			}
			if useLegacy {
				return readBody[T](ctx, db, "SELECT body FROM "+table+" WHERE singleton=1")
			}
		}
	}
	return readBody[T](ctx, db, "SELECT body FROM user_personal_settings WHERE user=?1 AND kind=?2", user.ID.String(), kind)
}

func writePersonalSetting(ctx context.Context, db *sql.Conn, kind string, body []byte) error {
	if !personalSettingKind(kind) {
		return errors.New("invalid personal setting")
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return err
	}
	if personalSettingHasLegacyTable(kind) {
		legacy, err := LegacyStorageUser(ctx, db)
		if err != nil {
			return err
		}
		if user.ID == legacy {
			table := kind + "_settings"
			useLegacy := true
			if optionalConfigurationTable(table) {
				useLegacy, err = tableExists(ctx, db, table)
				if err != nil {
					return err
				}
			}
			if useLegacy {
				_, err = db.ExecContext(ctx, "INSERT INTO "+table+"(singleton,body) VALUES(1,?1) ON CONFLICT(singleton) DO UPDATE SET body=excluded.body", body)
				return err
			}
		}
	}
	_, err = db.ExecContext(ctx, "INSERT INTO user_personal_settings(user,kind,body) VALUES(?1,?2,?3) ON CONFLICT(user,kind) DO UPDATE SET body=excluded.body", user.ID.String(), kind, body)
	return err
}
