package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/turso"
)

const applicationID = 0x5341494c

type Store struct {
	Node        *Handle
	Knowledge   *Handle
	NodeID      protocol.NodeID
	Profile     string
	moduleDBsMu sync.Mutex
	moduleDBs   map[string]*Handle
}

func (storage *Store) Close() error {
	var errs []error
	storage.moduleDBsMu.Lock()
	handles := storage.moduleDBs
	storage.moduleDBs = nil
	storage.moduleDBsMu.Unlock()
	for _, h := range handles {
		if h != nil {
			errs = append(errs, h.Close())
		}
	}
	if storage.Knowledge != nil {
		errs = append(errs, storage.Knowledge.Close())
	}
	if storage.Node != nil {
		errs = append(errs, storage.Node.Close())
		forgetProviderGrantKey(storage.NodeID)
	}
	return errors.Join(errs...)
}

// CloseIdle closes each database that no read or write is using.
func (storage *Store) CloseIdle() error {
	var errs []error
	storage.moduleDBsMu.Lock()
	handles := maps.Clone(storage.moduleDBs)
	storage.moduleDBsMu.Unlock()
	for _, h := range handles {
		if h != nil {
			errs = append(errs, h.closeIdle())
		}
	}
	if storage.Knowledge != nil {
		errs = append(errs, storage.Knowledge.closeIdle())
	}
	if storage.Node != nil {
		errs = append(errs, storage.Node.closeIdle())
	}
	return errors.Join(errs...)
}

// Open is called only by the owner of the profile's advisory lock.
func Open(ctx context.Context, profile string, node protocol.NodeID) (*Store, error) {
	return OpenWithSchema(ctx, profile, node)
}

// OpenWithSchema opens the profile store and includes any additional module
// SQLite DDL statements in node.turso's schema creation, upgrade, and audit.
func OpenWithSchema(ctx context.Context, profile string, node protocol.NodeID, extraDDL ...string) (_ *Store, failure error) {
	return openWithSchemaSync(ctx, profile, node, !turso.TestFastSyncEnabled(), extraDDL...)
}

func openWithSchemaSync(ctx context.Context, profile string, node protocol.NodeID, fullSync bool, extraDDL ...string) (_ *Store, failure error) {
	storage := filepath.Join(profile, "storage")
	if err := core.PrivateDirectory(storage); err != nil {
		return nil, err
	}
	path, _, err := nodeDatabasePath(ctx, storage)
	if err != nil {
		return nil, err
	}
	handle, err := openHandleWithSync(ctx, path, fullSync)
	if err != nil {
		return nil, err
	}
	defer func() {
		if failure != nil && handle != nil {
			_ = handle.Close()
		}
	}()
	definition, err := prepareSchema(ctx, handle, node, extraDDL...)
	if err != nil {
		return nil, err
	}
	if definition.state == schemaUpdate {
		if err := rehearseSchemaUpdate(ctx, handle, definition, node); err != nil {
			return nil, err
		}
	}
	if err := applySchemaInitialization(ctx, handle, definition, node); err != nil {
		return nil, err
	}
	pruneExpiredUpgradeCopies(filepath.Join(storage, "backups"), time.Now())
	knowledge, err := openOrRecoverKnowledgeSync(ctx, storage, fullSync)
	if err != nil {
		return nil, err
	}
	return &Store{Node: handle, Knowledge: knowledge, NodeID: node, Profile: profile}, nil
}

func applySchemaInitialization(ctx context.Context, handle *Handle, definition currentSchema, node protocol.NodeID) error {
	if !definition.plan.needsFKOff {
		return handle.Write(ctx, func(connection *sql.Conn) error {
			return definition.initialize(ctx, connection, node)
		})
	}
	exclusive, err := handle.Exclusive(ctx)
	if err != nil {
		return err
	}
	defer exclusive.Close()
	conn := exclusive.Connection()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys=ON")
	}()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := definition.initialize(ctx, conn, node); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		return err
	}
	return nil
}

func openKnowledge(ctx context.Context, path string) (*Handle, error) {
	return openKnowledgeSync(ctx, path, !turso.TestFastSyncEnabled())
}

func openKnowledgeSync(ctx context.Context, path string, fullSync bool) (*Handle, error) {
	knowledge, err := openHandleWithSync(ctx, path, fullSync)
	if err != nil {
		return nil, err
	}
	if err := knowledge.Write(ctx, func(connection *sql.Conn) error {
		if _, err := connection.ExecContext(ctx, KnowledgeSchema); err != nil {
			return err
		}
		var version int64
		if err := connection.QueryRowContext(ctx, "SELECT version FROM metadata WHERE singleton=1").Scan(&version); err != nil {
			return err
		}
		if version != 1 {
			return errors.New("knowledge index: unexpected derived index format")
		}
		return nil
	}); err != nil {
		_ = knowledge.Close()
		return nil, err
	}
	return knowledge, nil
}

func openOrRecoverKnowledge(ctx context.Context, storage string) (*Handle, error) {
	return openOrRecoverKnowledgeSync(ctx, storage, !turso.TestFastSyncEnabled())
}

func openOrRecoverKnowledgeSync(ctx context.Context, storage string, fullSync bool) (*Handle, error) {
	path := filepath.Join(storage, "knowledge.turso")
	knowledge, err := openKnowledgeSync(ctx, path, fullSync)
	if err == nil {
		return knowledge, nil
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrPermission) {
		return nil, err
	}
	log.Printf("WARN sailry area=store operation=recover_knowledge path=%q err=%q", path, err.Error())
	archiveDir := filepath.Join(storage, "backups", "knowledge-recovered-"+time.Now().UTC().Format("20060102-150405.000000000"))
	_ = core.PrivateDirectory(filepath.Join(storage, "backups"))
	_ = core.PrivateDirectory(archiveDir)
	for _, member := range core.DatabaseFiles(path) {
		if _, statErr := os.Lstat(member); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		dest := filepath.Join(archiveDir, filepath.Base(member))
		if renameErr := os.Rename(member, dest); renameErr != nil {
			_ = os.Remove(member)
		}
	}
	return openKnowledgeSync(ctx, path, fullSync)
}

type schemaState uint8

const (
	schemaFresh schemaState = iota
	schemaCurrent
	schemaUpdate
)

type currentSchema struct {
	state    schemaState
	expected schemaObjects
	plan     schemaPlan
	path     string
	extraDDL []string
}

func prepareSchema(ctx context.Context, handle *Handle, node protocol.NodeID, extraDDL ...string) (currentSchema, error) {
	definition := currentSchema{path: handle.Path(), extraDDL: slices.Clone(extraDDL)}
	err := handle.Read(ctx, func(connection *sql.Conn) error {
		fresh, err := schemaOwnership(ctx, connection, definition.path)
		if err != nil {
			return err
		}
		if !fresh {
			if err := verifyNodeIdentity(ctx, connection, definition.path, node); err != nil {
				return err
			}
			if err := verifyGeneration(ctx, connection, definition.path); err != nil {
				return err
			}
		}
		var pluginIndexes []string
		if !fresh {
			var declared uint64
			if err := connection.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('plugins','plugin_values')").Scan(&declared); err != nil {
				return err
			}
			if declared == 2 {
				pluginIndexes, err = PluginSearchDefinitions(ctx, connection)
				if err != nil {
					return err
				}
			}
		}
		additional := make([]string, 0, len(definition.extraDDL)+len(pluginIndexes))
		additional = append(additional, definition.extraDDL...)
		additional = append(additional, pluginIndexes...)
		definition.expected, err = referenceSchema(ctx, filepath.Dir(handle.Path()), additional...)
		if err != nil {
			return err
		}
		if fresh {
			definition.state = schemaFresh
			return nil
		}
		definition.plan, err = prepareSchemaPlan(ctx, connection, definition.path, definition.expected)
		if err != nil {
			return err
		}
		definition.state = schemaUpdate
		if len(definition.plan.statements) != 0 {
			return nil
		}
		if err := verifySchemaObjects(ctx, connection, definition.path, definition.expected); err != nil {
			return err
		}
		pending, err := upgradesNeeded(ctx, connection)
		if err != nil {
			return err
		}
		if !pending {
			definition.state = schemaCurrent
		}
		return nil
	})
	return definition, err
}

func (definition currentSchema) initialize(ctx context.Context, connection *sql.Conn, node protocol.NodeID) error {
	switch definition.state {
	case schemaFresh:
		if _, err := connection.ExecContext(ctx, NodeSchema); err != nil {
			return err
		}
		for _, ddl := range definition.extraDDL {
			if _, err := connection.ExecContext(ctx, ddl); err != nil {
				return err
			}
		}
	case schemaUpdate:
		if err := definition.plan.apply(ctx, connection); err != nil {
			return err
		}
		if err := applyUpgrades(ctx, connection); err != nil {
			return err
		}
	}
	if definition.plan.added[schemaObject{"project_task_routes", "tracking"}] {
		if _, err := connection.ExecContext(ctx, `UPDATE project_task_routes SET tracking='idle' WHERE id IN
			(SELECT id FROM project_task_work WHERE json_extract(body,'$.state') IN ('submitted','needs_input'))`); err != nil {
			return err
		}
	}
	if definition.plan.added[schemaObject{"session_associations", "directory"}] {
		// Older native discussions retained the participant in the session's
		// original roster. Preserve that restriction before a product module is
		// selected, including when another assembly opens the same profile.
		if _, err := connection.ExecContext(ctx, `UPDATE session_associations AS a SET directory=coalesce((
			SELECT CASE WHEN json_extract(r.roles,'$.team.id')=a.identity THEN 'team'
			WHEN json_extract(r.roles,'$.selected_role')=a.identity THEN 'role' ELSE '' END
			FROM session_revisions r WHERE r.session=a.session ORDER BY r.revision LIMIT 1),'')
			WHERE a.namespace!='' AND a.namespace!='plugin' AND a.namespace NOT LIKE 'plugin:%'
			AND a.group_members IS NULL AND a.channel IS NULL AND length(a.identity)=36
			AND EXISTS (SELECT 1 FROM sessions s WHERE s.id=a.session AND s.project IS NULL)`); err != nil {
			return err
		}
	}
	if definition.plan.added[schemaObject{"agent_delegations", "stop_requested"}] {
		// Older stores recorded explicit child stops only in the expiring request ledger.
		if _, err := connection.ExecContext(ctx, `UPDATE agent_delegations SET stop_requested=1 WHERE turn IN (
			SELECT json_extract(result,'$.Ok.data.turn') FROM requests WHERE status='completed'
			AND json_extract(result,'$.Ok.kind')='run' AND json_extract(result,'$.Ok.data.status') IN ('stopping','cancelled')
			AND CASE WHEN json_valid(body) THEN json_extract(body,'$.command.kind')='stop_turn'
				AND json_extract(body,'$.command.data.turn')=json_extract(result,'$.Ok.data.turn') END)`); err != nil {
			return err
		}
	}
	if definition.state == schemaUpdate && definition.plan.added[schemaObject{"database_profiles", "password_target"}] {
		if err := reconcileDatabaseTargets(ctx, connection); err != nil {
			return err
		}
	}
	if definition.state == schemaUpdate && definition.plan.added[schemaObject{"projects", "visibility"}] {
		// Rust projects predate the visibility field and were shared. Preserve
		// existing explicit choices when a later schema already has the column.
		if _, err := connection.ExecContext(ctx, "UPDATE projects SET visibility='shared'"); err != nil {
			return err
		}
	}
	if definition.state == schemaUpdate && definition.plan.created["agent_usage_records"] {
		if err := backfillAgentUsageRecords(ctx, connection); err != nil {
			return err
		}
	}
	if definition.state != schemaCurrent {
		if err := initializeDefaults(ctx, connection); err != nil {
			return err
		}
		if definition.state == schemaFresh || definition.plan.created["local_model_settings"] {
			if err := initializeLocalModels(ctx, connection); err != nil {
				return err
			}
		}
		if err := verifySchemaObjects(ctx, connection, definition.path, definition.expected); err != nil {
			return err
		}
	}
	if _, err := connection.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id=%d; PRAGMA user_version=1", applicationID)); err != nil {
		return err
	}
	var stored []byte
	err := connection.QueryRowContext(ctx, "SELECT identity FROM node WHERE singleton=1").Scan(&stored)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := connection.ExecContext(ctx, "INSERT INTO node(singleton,identity,tool_defaults,tool_metadata_names) VALUES(1,?1,1,1)", node[:]); err != nil {
			return err
		}
	case err != nil:
		return err
	case !bytes.Equal(stored, node[:]):
		return identityDatabaseError(definition.path, "node identity does not match link.key")
	}
	if definition.state != schemaCurrent {
		if err := initializeUsers(ctx, connection); err != nil {
			return err
		}
		if err := InitializeIdentity(ctx, connection); err != nil {
			return err
		}
		if definition.plan.added[schemaObject{"agent_runs", "compaction_default"}] {
			if err := backfillCompactionDefaults(ctx, connection); err != nil {
				return err
			}
		}
		if definition.state == schemaFresh || definition.plan.created["plugin_user_installations"] {
			if err := initializePluginUsers(ctx, connection); err != nil {
				return err
			}
		}
		if definition.state == schemaUpdate && definition.plan.created["local_oauth_grants"] {
			if err := moveLocalOAuthGrants(ctx, connection); err != nil {
				return err
			}
		}
		if err := InitializeConfigurationUsers(ctx, connection); err != nil {
			return err
		}
		if err := initializeResourceUsers(ctx, connection); err != nil {
			return err
		}
	}
	if err := RetireImportedPeerRoutes(ctx, connection); err != nil {
		return err
	}
	if err := pruneIncompatiblePlugins(ctx, connection); err != nil {
		return err
	}
	validate := validateStored
	if definition.state == schemaCurrent {
		validate = validateStartup
	}
	if err := validate(ctx, connection); err != nil {
		return err
	}
	// Every connection enforces foreign keys, so a newly created database or
	// one this build left current holds no orphan and is not scanned again at
	// each start. Upgraded and restored databases are audited.
	if definition.state != schemaUpdate {
		return nil
	}
	return auditReferences(ctx, connection, definition.extraDDL...)
}

func rehearseSchemaUpdate(ctx context.Context, handle *Handle, definition currentSchema, node protocol.NodeID) error {
	closed, err := handle.Pause(ctx)
	if err != nil {
		return err
	}
	defer closed.Close()
	preview, err := previewDatabase(handle.Path())
	if err != nil {
		return err
	}
	defer preview.close()
	rehearsal, err := OpenHandle(ctx, preview.path)
	if err != nil {
		return err
	}
	rehearsalError := applySchemaInitialization(ctx, rehearsal, definition, node)
	if err := errors.Join(rehearsalError, rehearsal.Close()); err != nil {
		return err
	}
	if _, err := saveBeforeUpgrade(handle.Path()); err != nil {
		return err
	}
	return closed.Reopen(ctx)
}

func schemaOwnership(ctx context.Context, connection *sql.Conn, path string) (bool, error) {
	var application, version int64
	if err := connection.QueryRowContext(ctx, "PRAGMA application_id").Scan(&application); err != nil {
		return false, err
	}
	if err := connection.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return false, err
	}
	if application == 0 && version == 0 {
		objects, err := readSchemaObjects(ctx, connection)
		if err != nil {
			return false, err
		}
		if len(objects) == 0 {
			return true, nil
		}
	}
	if application != applicationID {
		return false, incompatibleDatabase(path, fmt.Sprintf("application_id is %#x, expected %#x", application, applicationID))
	}
	if version != 1 {
		return false, incompatibleDatabase(path, fmt.Sprintf("user_version is %d, expected 1", version))
	}
	return false, nil
}

func verifyNodeIdentity(ctx context.Context, connection *sql.Conn, path string, node protocol.NodeID) error {
	var stored []byte
	if err := connection.QueryRowContext(ctx, "SELECT identity FROM node WHERE singleton=1").Scan(&stored); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if len(stored) != len(node) {
		return incompatibleDatabase(path, "the database has no valid Node identity; restore a complete profile backup")
	}
	if !bytes.Equal(stored, node[:]) {
		return identityDatabaseError(path, "node identity does not match link.key")
	}
	return nil
}

// verifyGeneration permits the known generation or its additive schema default.
// Ownership and identity were verified before inspecting this legacy column.
func verifyGeneration(ctx context.Context, connection *sql.Conn, path string) error {
	var declared, current bool
	if err := connection.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('node') WHERE name='storage_generation'").Scan(&declared); err != nil {
		return err
	}
	if !declared {
		return nil
	}
	if err := connection.QueryRowContext(ctx, "SELECT CASE WHEN typeof(storage_generation)='integer' AND storage_generation=1 THEN 1 ELSE 0 END FROM node WHERE singleton=1").Scan(&current); err != nil {
		return err
	}
	if !current {
		return incompatibleDatabase(path, "node.storage_generation is invalid or unsupported")
	}
	return nil
}

var (
	baseReferenceSchemaMu    sync.RWMutex
	baseReferenceSchemaCache schemaObjects
)

func referenceSchema(ctx context.Context, parent string, additional ...string) (schemaObjects, error) {
	if len(additional) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return cachedBaseReferenceSchema()
	}
	directory := filepath.Join(parent, ".schema-reference-"+uuid.NewString())
	if err := core.PrivateDirectory(directory); err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	return buildReferenceSchemaAt(ctx, directory, additional...)
}

func cachedBaseReferenceSchema() (schemaObjects, error) {
	baseReferenceSchemaMu.RLock()
	cached := baseReferenceSchemaCache
	baseReferenceSchemaMu.RUnlock()
	if cached != nil {
		return maps.Clone(cached), nil
	}
	baseReferenceSchemaMu.Lock()
	defer baseReferenceSchemaMu.Unlock()
	if baseReferenceSchemaCache != nil {
		return maps.Clone(baseReferenceSchemaCache), nil
	}
	directory, err := os.MkdirTemp("", "sailry-schema-ref-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	objects, err := buildReferenceSchemaAt(context.Background(), directory)
	if err != nil {
		return nil, err
	}
	baseReferenceSchemaCache = objects
	return maps.Clone(objects), nil
}

func buildReferenceSchemaAt(ctx context.Context, directory string, additional ...string) (schemaObjects, error) {
	handle, err := OpenHandle(ctx, filepath.Join(directory, "reference.turso"))
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	if err := handle.Write(ctx, func(connection *sql.Conn) error {
		if _, err := connection.ExecContext(ctx, NodeSchema); err != nil {
			return err
		}
		for _, definition := range additional {
			if _, err := connection.ExecContext(ctx, definition); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var objects schemaObjects
	err = handle.Read(ctx, func(connection *sql.Conn) error {
		var err error
		objects, err = readSchemaObjects(ctx, connection)
		if err == nil {
			err = removeSearchBacking(objects, objects, handle.Path())
		}
		return err
	})
	return objects, err
}

func readSchemaObjects(ctx context.Context, connection *sql.Conn) (schemaObjects, error) {
	rows, err := connection.QueryContext(ctx, "SELECT name,type,sql FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*' AND sql IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	objects := make(schemaObjects)
	for rows.Next() {
		var name, kind, declaration string
		if err := rows.Scan(&name, &kind, &declaration); err != nil {
			return nil, err
		}
		if kind == "table" && name == "__turso_internal_mvcc_meta" {
			stored, err := parseTable(declaration)
			if err != nil {
				return nil, err
			}
			expected, err := parseTable("CREATE TABLE __turso_internal_mvcc_meta(k TEXT,v INTEGER NOT NULL)")
			if err != nil {
				return nil, err
			}
			if !sameTableShape(expected, stored) || !maps.Equal(expected.columns, stored.columns) {
				return nil, errors.New("invalid native database metadata; existing data was not changed")
			}
			continue
		}
		objects[schemaObject{kind, name}] = declaration
	}
	return objects, rows.Err()
}

func sortedObjects(objects schemaObjects) []schemaObject {
	identities := make([]schemaObject, 0, len(objects))
	for identity := range objects {
		identities = append(identities, identity)
	}
	slices.SortFunc(identities, func(left, right schemaObject) int {
		if comparison := strings.Compare(left.kind, right.kind); comparison != 0 {
			return comparison
		}
		return strings.Compare(left.name, right.name)
	})
	return identities
}

func verifySchemaObjects(ctx context.Context, connection *sql.Conn, path string, expected schemaObjects) error {
	actual, err := readSchemaObjects(ctx, connection)
	if err != nil {
		return err
	}
	if err := removeSearchBacking(actual, expected, path); err != nil {
		return err
	}
	for _, identity := range sortedObjects(expected) {
		storedSQL, exists := actual[identity]
		if !exists {
			return incompatibleDatabase(path, fmt.Sprintf("schema object %q is missing", identity.name))
		}
		if normalizeSQL(storedSQL) == normalizeSQL(expected[identity]) {
			continue
		}
		if identity.kind != "table" {
			return incompatibleDatabase(path, fmt.Sprintf("schema object %q does not match the current definition", identity.name))
		}
		wanted, err := parseTable(expected[identity])
		if err != nil {
			return err
		}
		stored, err := parseTable(storedSQL)
		if err != nil {
			return err
		}
		for _, field := range sortedKeys(wanted.columns) {
			existing, exists := stored.columns[field]
			if !exists {
				return incompatibleDatabase(path, fmt.Sprintf("column %s.%s is missing", identity.name, field))
			}
			if schemaColumn(identity.name, field, existing) != schemaColumn(identity.name, field, wanted.columns[field]) {
				return incompatibleDatabase(path, fmt.Sprintf("column %s.%s does not match the current definition", identity.name, field))
			}
		}
		for _, field := range sortedKeys(stored.columns) {
			if _, exists := wanted.columns[field]; !exists && !extraColumnCompatible(stored.columns[field]) {
				return incompatibleDatabase(path, fmt.Sprintf("column %s.%s is not part of the current schema", identity.name, field))
			}
		}
		if !sameTableShape(wanted, stored) {
			return incompatibleDatabase(path, fmt.Sprintf("table %q does not match the current constraints", identity.name))
		}
	}
	return nil
}

// Native FTS backing objects are lazy and belong only to an exact declared index.
func removeSearchBacking(actual, expected schemaObjects, path string) error {
	for _, identity := range sortedObjects(expected) {
		if identity.kind != "index" || !strings.Contains(normalizeSQL(expected[identity]), "USING FTS(") {
			continue
		}
		table := "__turso_internal_fts_dir_" + identity.name
		index := table + "_key"
		tableObject, indexObject := schemaObject{"table", table}, schemaObject{"index", index}
		tableSQL, hasTable := actual[tableObject]
		indexSQL, hasIndex := actual[indexObject]
		delete(actual, tableObject)
		delete(actual, indexObject)
		if !hasTable && !hasIndex {
			continue
		}
		expectedTable := "CREATE TABLE " + table + " (path TEXT NOT NULL, chunk_no INTEGER NOT NULL, bytes BLOB NOT NULL)"
		expectedIndex := "CREATE INDEX IF NOT EXISTS " + index + " ON " + table + " USING backing_btree (path, chunk_no, bytes)"
		if !hasTable || !hasIndex || normalizeSQL(tableSQL) != normalizeSQL(expectedTable) || normalizeSQL(indexSQL) != normalizeSQL(expectedIndex) {
			return incompatibleDatabase(path, "native search backing objects do not match their declared index")
		}
	}
	return nil
}

// auditReferences refuses storage in which a row names a missing parent.
func auditReferences(ctx context.Context, connection *sql.Conn, extraDDL ...string) error {
	tables, err := schemaTableNames(NodeSchema)
	if err != nil {
		return err
	}
	for _, ddl := range extraDDL {
		extraTables, err := schemaTableNames(ddl)
		if err != nil {
			return err
		}
		tables = append(tables, extraTables...)
	}
	for _, table := range tables {
		if err := auditTableReferences(ctx, connection, table); err != nil {
			return err
		}
	}
	return nil
}

func auditTableReferences(ctx context.Context, connection *sql.Conn, table string) error {
	// Turso 0.8.3 exposes the foreign key declarations, but does not implement
	// foreign_key_check. Audit those same declarations without changing data.
	rows, err := connection.QueryContext(ctx, "PRAGMA foreign_key_list("+quoteIdentifier(table)+")")
	if err != nil {
		return err
	}
	type columns struct{ child, parent string }
	type foreignKey struct {
		parent  string
		columns map[int]columns
	}
	keys := map[int]*foreignKey{}
	for rows.Next() {
		var id, position int
		var parent, childColumn, parentColumn, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &position, &parent, &childColumn, &parentColumn, &onUpdate, &onDelete, &match); err != nil {
			_ = rows.Close()
			return err
		}
		key := keys[id]
		if key == nil {
			key = &foreignKey{parent: parent, columns: map[int]columns{}}
			keys[id] = key
		}
		if _, duplicate := key.columns[position]; duplicate || key.parent != parent {
			_ = rows.Close()
			return errors.New("invalid stored foreign key declaration")
		}
		key.columns[position] = columns{childColumn, parentColumn}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, key := range keys {
		var present, matching []string
		for _, column := range key.columns {
			present = append(present, "c."+quoteIdentifier(column.child)+" IS NOT NULL")
			matching = append(matching, "p."+quoteIdentifier(column.parent)+"=c."+quoteIdentifier(column.child))
		}
		query := "SELECT EXISTS(SELECT 1 FROM " + quoteIdentifier(table) + " c WHERE " + strings.Join(present, " AND ") + " AND NOT EXISTS(SELECT 1 FROM " + quoteIdentifier(key.parent) + " p WHERE " + strings.Join(matching, " AND ") + "))"
		var invalid bool
		if err := connection.QueryRowContext(ctx, query).Scan(&invalid); err != nil {
			return err
		}
		if invalid {
			return fmt.Errorf("invalid stored reference in %s; existing data was not changed", table)
		}
	}
	return nil
}
