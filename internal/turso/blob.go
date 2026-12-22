package turso

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
)

// QueryBlob reads a single binary column by text key. The pinned Turso SDK
// (0.8.3, turso_statement_row_value_bytes) copies the native result into a
// fresh Go slice on every Next. Return that owned copy without database/sql
// cloning it again. Other drivers may lend their result only until Close.
func QueryBlob(ctx context.Context, db *sql.Conn, query, key string) ([]byte, error) {
	var data []byte
	err := db.Raw(func(raw any) (err error) {
		conn, ok := raw.(*connection)
		if !ok {
			return driver.ErrSkip
		}
		rows, err := conn.QueryContext(ctx, query, []driver.NamedValue{{Ordinal: 1, Value: key}})
		if err != nil {
			return err
		}
		defer func() {
			if closeErr := rows.Close(); err == nil {
				err = closeErr
			}
		}()
		var row [1]driver.Value
		if err = rows.Next(row[:]); err == io.EOF {
			return sql.ErrNoRows
		}
		if err != nil {
			return err
		}
		switch value := row[0].(type) {
		case []byte:
			data = value
		case string:
			data = []byte(value)
		case nil:
		default:
			return errors.New("expected a binary column")
		}
		return ctx.Err()
	})
	if errors.Is(err, driver.ErrSkip) {
		err = db.QueryRowContext(ctx, query, key).Scan(&data)
	}
	return data, err
}
