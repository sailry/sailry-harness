package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
)

type schemaObject struct {
	kind string
	name string
}

type schemaObjects map[schemaObject]string

type schemaPlan struct {
	statements []string
	created    map[string]bool
	added      map[schemaObject]bool
	rebuilt    map[string]bool
	needsFKOff bool
}

func prepareSchemaPlan(ctx context.Context, connection *sql.Conn, path string, expected schemaObjects) (schemaPlan, error) {
	actual, err := readSchemaObjects(ctx, connection)
	if err != nil {
		return schemaPlan{}, err
	}
	if err := removeSearchBacking(actual, expected, path); err != nil {
		return schemaPlan{}, err
	}
	plan := schemaPlan{
		created: make(map[string]bool),
		added:   make(map[schemaObject]bool),
		rebuilt: make(map[string]bool),
	}
	for _, identity := range sortedObjects(expected) {
		if identity.kind != "table" {
			continue
		}
		wantedSQL := expected[identity]
		storedSQL, exists := actual[identity]
		if !exists {
			plan.statements = append(plan.statements, wantedSQL)
			plan.created[identity.name] = true
			continue
		}
		wanted, err := parseTable(wantedSQL)
		if err != nil {
			return schemaPlan{}, err
		}
		stored, err := parseTable(storedSQL)
		if err != nil {
			return schemaPlan{}, err
		}
		needsRebuild := !sameTableShape(wanted, stored)
		var dropCols []string
		if !needsRebuild {
			for _, field := range sortedKeys(stored.columns) {
				if _, exists := wanted.columns[field]; exists {
					continue
				}
				if extraColumnCompatible(stored.columns[field]) {
					continue
				}
				if canDropExtraColumn(stored.columns[field]) {
					dropCols = append(dropCols, field)
					continue
				}
				needsRebuild = true
				break
			}
		}
		if !needsRebuild {
			for _, field := range sortedKeys(wanted.columns) {
				if existing, exists := stored.columns[field]; exists && schemaColumn(identity.name, field, existing) != schemaColumn(identity.name, field, wanted.columns[field]) {
					needsRebuild = true
					break
				}
			}
		}
		if !needsRebuild {
			for _, field := range sortedKeys(wanted.columns) {
				if _, exists := stored.columns[field]; exists {
					continue
				}
				_, hasDefault := upgradeColumnDefault(identity.name, field)
				normalized := normalizeSQL(wanted.columns[field])
				if !hasDefault && strings.Contains(normalized, "NOT NULL") && !strings.Contains(normalized, "DEFAULT") {
					var populated bool
					if err := connection.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+quoteIdentifier(identity.name)+")").Scan(&populated); err != nil {
						return schemaPlan{}, err
					}
					if populated {
						needsRebuild = true
						break
					}
				}
			}
		}
		if needsRebuild {
			if err := appendTableRebuild(&plan, identity.name, wantedSQL, wanted, stored); err != nil {
				return schemaPlan{}, err
			}
			continue
		}
		for _, field := range dropCols {
			plan.statements = append(plan.statements, "ALTER TABLE "+quoteIdentifier(identity.name)+" DROP COLUMN "+quoteIdentifier(field))
		}
		for _, field := range sortedKeys(wanted.columns) {
			if _, exists := stored.columns[field]; exists {
				continue
			}
			declaration := wanted.columns[field]
			defaultValue, hasDefault := upgradeColumnDefault(identity.name, field)
			normalized := normalizeSQL(declaration)
			if hasDefault && !strings.Contains(normalized, "DEFAULT") {
				declaration += " DEFAULT X'" + strings.ToUpper(hex.EncodeToString(defaultValue)) + "'"
			}
			plan.statements = append(plan.statements, "ALTER TABLE "+quoteIdentifier(identity.name)+" ADD COLUMN "+declaration)
			plan.added[schemaObject{identity.name, field}] = true
		}
	}
	for _, identity := range sortedObjects(expected) {
		if identity.kind == "table" {
			continue
		}
		if identity.kind == "index" && plan.rebuilt[indexTargetTable(expected[identity])] {
			plan.statements = append(plan.statements, expected[identity])
			continue
		}
		stored, exists := actual[identity]
		if !exists {
			plan.statements = append(plan.statements, expected[identity])
		} else if normalizeSQL(stored) != normalizeSQL(expected[identity]) {
			if identity.kind == "index" && !strings.Contains(normalizeSQL(expected[identity]), "USING FTS(") && !strings.Contains(normalizeSQL(stored), "USING FTS(") {
				plan.statements = append(plan.statements, "DROP INDEX IF EXISTS "+quoteIdentifier(identity.name), expected[identity])
				continue
			}
			return schemaPlan{}, incompatibleDatabase(path, fmt.Sprintf("schema object %q does not match the current definition", identity.name))
		}
	}
	return plan, nil
}

func (plan schemaPlan) apply(ctx context.Context, connection *sql.Conn) error {
	for _, statement := range plan.statements {
		if _, err := connection.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func schemaColumn(table, name, declaration string) string {
	normalized := normalizeSQL(declaration)
	if _, supported := upgradeColumnDefault(table, name); !supported {
		return normalized
	}
	index := strings.LastIndex(normalized, "DEFAULT X'")
	if index < 0 || !strings.HasSuffix(normalized, "'") {
		return normalized
	}
	literal := normalized[index+len("DEFAULT X'") : len(normalized)-1]
	value, err := hex.DecodeString(literal)
	if err != nil || !matchesUpgradeDefault(table, name, value) {
		return normalized
	}
	return strings.TrimSpace(normalized[:index])
}

// extraColumnCompatible reports whether an extra column present in storage
// (such as one added by a newer release or retired by an upgrade) can stay in
// place without breaking INSERT statements that omit it.
func extraColumnCompatible(declaration string) bool {
	normalized := normalizeSQL(declaration)
	if strings.Contains(normalized, "PRIMARY KEY") || strings.Contains(normalized, "UNIQUE") {
		return false
	}
	return !strings.Contains(normalized, "NOT NULL") || strings.Contains(normalized, "DEFAULT")
}

// canDropExtraColumn reports whether an incompatible extra column (NOT NULL
// without DEFAULT) can be dropped safely via ALTER TABLE DROP COLUMN.
func canDropExtraColumn(declaration string) bool {
	normalized := normalizeSQL(declaration)
	return !strings.Contains(normalized, "PRIMARY KEY") && !strings.Contains(normalized, "UNIQUE")
}

func appendTableRebuild(plan *schemaPlan, tableName, wantedSQL string, wanted, stored tableDefinition) error {
	paren := strings.IndexByte(wantedSQL, '(')
	if paren < 0 {
		return invalidDefinition()
	}
	tempName := "__sailry_rebuild_" + tableName
	tempCreateSQL := "CREATE TABLE " + quoteIdentifier(tempName) + " " + wantedSQL[paren:]

	var insertCols, selectExprs []string
	for _, col := range sortedKeys(wanted.columns) {
		wantedNorm := normalizeSQL(wanted.columns[col])
		if storedDecl, exists := stored.columns[col]; exists {
			insertCols = append(insertCols, quoteIdentifier(col))
			if strings.Contains(wantedNorm, "NOT NULL") && !strings.Contains(normalizeSQL(storedDecl), "NOT NULL") {
				selectExprs = append(selectExprs, "COALESCE("+quoteIdentifier(col)+","+columnDefaultSQL(tableName, col, wanted.columns[col])+")")
			} else {
				selectExprs = append(selectExprs, quoteIdentifier(col))
			}
			continue
		}
		plan.added[schemaObject{tableName, col}] = true
		if strings.Contains(wantedNorm, "NOT NULL") && !strings.Contains(wantedNorm, "DEFAULT") {
			insertCols = append(insertCols, quoteIdentifier(col))
			selectExprs = append(selectExprs, columnDefaultSQL(tableName, col, wanted.columns[col]))
		}
	}

	plan.statements = append(plan.statements, "DROP TABLE IF EXISTS "+quoteIdentifier(tempName), tempCreateSQL)
	if len(insertCols) > 0 {
		plan.statements = append(plan.statements, "INSERT INTO "+quoteIdentifier(tempName)+"("+strings.Join(insertCols, ",")+") SELECT "+strings.Join(selectExprs, ",")+" FROM "+quoteIdentifier(tableName))
	}
	plan.statements = append(plan.statements, "DROP TABLE "+quoteIdentifier(tableName), "ALTER TABLE "+quoteIdentifier(tempName)+" RENAME TO "+quoteIdentifier(tableName))
	plan.rebuilt[tableName] = true
	plan.needsFKOff = true
	return nil
}

func columnDefaultSQL(table, field, declaration string) string {
	if val, ok := upgradeColumnDefault(table, field); ok {
		return "X'" + strings.ToUpper(hex.EncodeToString(val)) + "'"
	}
	fields := strings.Fields(normalizeSQL(declaration))
	if len(fields) >= 2 {
		switch fields[1] {
		case "INTEGER", "INT", "REAL", "NUMERIC", "FLOAT", "DOUBLE", "BOOLEAN":
			return "0"
		case "BLOB":
			return "X''"
		}
	}
	return "''"
}

func indexTargetTable(ddl string) string {
	norm := normalizeSQL(ddl)
	idx := strings.Index(norm, " ON ")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(norm[idx+4:])
	if paren := strings.IndexByte(rest, '('); paren >= 0 {
		rest = rest[:paren]
	}
	if sp := strings.IndexByte(rest, ' '); sp >= 0 {
		rest = rest[:sp]
	}
	return strings.ToLower(normalizeIdentifier(rest))
}
