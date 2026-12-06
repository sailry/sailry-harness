package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func validStoredPlugin(body []byte) error {
	var info protocol.PluginInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return err
	}
	return validateConfiguration(&info)
}

// pruneIncompatiblePlugins removes stored plugin metadata rows that can no
// longer unmarshal or validate under the current protocol (for example after an
// upgrade removes a legacy PluginAction such as "code.index.read"). Uninstalling
// incompatible plugins proactively prevents an old plugin record from blocking
// application startup or backup restore.
func pruneIncompatiblePlugins(ctx context.Context, connection *sql.Conn) error {
	if ok, err := tableExists(ctx, connection, "plugins"); err != nil {
		return err
	} else if ok {
		type badLegacy struct {
			name string
			err  error
		}
		var doomed []badLegacy
		rows, err := connection.QueryContext(ctx, "SELECT name, body FROM plugins WHERE body IS NOT NULL")
		if err != nil {
			return err
		}
		for rows.Next() {
			var name string
			var body []byte
			if err := rows.Scan(&name, &body); err != nil {
				_ = rows.Close()
				return err
			}
			if verr := validStoredPlugin(body); verr != nil {
				doomed = append(doomed, badLegacy{name: name, err: verr})
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		if len(doomed) > 0 {
			hasHandlers, err := tableExists(ctx, connection, "dispatch_handlers")
			if err != nil {
				return err
			}
			hasSchedules, err := tableExists(ctx, connection, "dispatch_schedules")
			if err != nil {
				return err
			}
			for _, item := range doomed {
				log.Printf("WARN sailry area=store operation=prune_incompatible_plugin table=plugins name=%s detail=%q", item.name, item.err.Error())
				if _, err := connection.ExecContext(ctx, "DELETE FROM plugins WHERE name=?1", item.name); err != nil {
					return err
				}
				if hasHandlers {
					if _, err := connection.ExecContext(ctx, "DELETE FROM dispatch_handlers WHERE package=?1", item.name); err != nil {
						return err
					}
				}
				if hasSchedules {
					if _, err := connection.ExecContext(ctx, "DELETE FROM dispatch_schedules WHERE package=?1", item.name); err != nil {
						return err
					}
				}
			}
		}
	}

	if ok, err := tableExists(ctx, connection, "plugin_user_installations"); err != nil {
		return err
	} else if ok {
		type badInstall struct {
			user string
			name string
			err  error
		}
		var doomed []badInstall
		rows, err := connection.QueryContext(ctx, "SELECT user, name, body FROM plugin_user_installations WHERE body IS NOT NULL")
		if err != nil {
			return err
		}
		for rows.Next() {
			var user, name string
			var body []byte
			if err := rows.Scan(&user, &name, &body); err != nil {
				_ = rows.Close()
				return err
			}
			if verr := validStoredPlugin(body); verr != nil {
				doomed = append(doomed, badInstall{user: user, name: name, err: verr})
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		if len(doomed) > 0 {
			hasConnections, err := tableExists(ctx, connection, "plugin_connections")
			if err != nil {
				return err
			}
			hasHandlers, err := tableExists(ctx, connection, "dispatch_user_handlers")
			if err != nil {
				return err
			}
			hasSchedules, err := tableExists(ctx, connection, "dispatch_user_schedules")
			if err != nil {
				return err
			}
			for _, item := range doomed {
				log.Printf("WARN sailry area=store operation=prune_incompatible_plugin table=plugin_user_installations user=%s name=%s detail=%q", item.user, item.name, item.err.Error())
				if _, err := connection.ExecContext(ctx, "DELETE FROM plugin_user_installations WHERE user=?1 AND name=?2", item.user, item.name); err != nil {
					return err
				}
				if hasConnections {
					if _, err := connection.ExecContext(ctx, "DELETE FROM plugin_connections WHERE plugin=?1 AND user=?2", item.name, item.user); err != nil {
						return err
					}
				}
				if hasHandlers {
					if _, err := connection.ExecContext(ctx, "DELETE FROM dispatch_user_handlers WHERE package=?1 AND user=?2", item.name, item.user); err != nil {
						return err
					}
				}
				if hasSchedules {
					if _, err := connection.ExecContext(ctx, "DELETE FROM dispatch_user_schedules WHERE package=?1 AND user=?2", item.name, item.user); err != nil {
						return err
					}
				}
			}
		}
	}

	if ok, err := tableExists(ctx, connection, "plugin_packages"); err != nil {
		return err
	} else if ok {
		type badPackage struct {
			digest string
			name   string
			err    error
		}
		var doomed []badPackage
		rows, err := connection.QueryContext(ctx, "SELECT digest, name, body FROM plugin_packages WHERE body IS NOT NULL")
		if err != nil {
			return err
		}
		for rows.Next() {
			var digest, name string
			var body []byte
			if err := rows.Scan(&digest, &name, &body); err != nil {
				_ = rows.Close()
				return err
			}
			if verr := validStoredPlugin(body); verr != nil {
				doomed = append(doomed, badPackage{digest: digest, name: name, err: verr})
			}
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		for _, item := range doomed {
			log.Printf("WARN sailry area=store operation=prune_incompatible_plugin table=plugin_packages name=%s digest=%s detail=%q", item.name, item.digest, item.err.Error())
			if _, err := connection.ExecContext(ctx, "DELETE FROM plugin_packages WHERE digest=?1", item.digest); err != nil {
				return err
			}
		}
	}

	return nil
}
