package database

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"

	"nibasuperapps/internal/modules/shared"
)

var (
	validDDLIdent          = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	validColumnListPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\s+(ASC|DESC|asc|desc))?(\s*,\s*[a-zA-Z_][a-zA-Z0-9_]*(\s+(ASC|DESC|asc|desc))?)*$`)
)

func validateIdentifier(name string) error {
	if !validDDLIdent.MatchString(name) {
		return fmt.Errorf("invalid SQL identifier %q", name)
	}
	return nil
}

// CreateIndexIfNotExists creates an index safely on both SQLite and MySQL 8+.
// MySQL 8 does not support `CREATE INDEX IF NOT EXISTS`, so INFORMATION_SCHEMA
// is inspected before executing `CREATE INDEX`.
func CreateIndexIfNotExists(
	ctx context.Context,
	exec shared.SQLExecutor,
	dialect shared.Dialect,
	table string,
	indexName string,
	columnsSQL string,
	unique bool,
) error {
	if err := validateIdentifier(table); err != nil {
		return err
	}
	if err := validateIdentifier(indexName); err != nil {
		return err
	}
	if columnsSQL == "" || !validColumnListPattern.MatchString(columnsSQL) {
		return fmt.Errorf("invalid index column list %q", columnsSQL)
	}

	uniqueKW := ""
	if unique {
		uniqueKW = "UNIQUE "
	}

	if dialect.IsMySQL() {
		var count int
		err := exec.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS
			 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?`,
			table, indexName,
		).Scan(&count)
		if err != nil {
			return fmt.Errorf("check mysql index %s.%s: %w", table, indexName, err)
		}
		if count > 0 {
			return nil
		}
		stmt := fmt.Sprintf("CREATE %sINDEX %s ON %s(%s)", uniqueKW, indexName, table, columnsSQL)
		if _, err := exec.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create mysql index %s.%s: %w", table, indexName, err)
		}
		return nil
	}

	stmt := fmt.Sprintf("CREATE %sINDEX IF NOT EXISTS %s ON %s(%s)", uniqueKW, indexName, table, columnsSQL)
	if _, err := exec.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("create sqlite index %s.%s: %w", table, indexName, err)
	}
	return nil
}

// AddColumnIfNotExists adds a column to table only if it does not already exist
// on both SQLite and MySQL 8+.
func AddColumnIfNotExists(
	ctx context.Context,
	exec shared.SQLExecutor,
	dialect shared.Dialect,
	table string,
	column string,
	columnDef string,
) error {
	if err := validateIdentifier(table); err != nil {
		return err
	}
	if err := validateIdentifier(column); err != nil {
		return err
	}

	exists, err := columnExists(ctx, exec, dialect, table, column)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, columnDef)
	if _, err := exec.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, column, err)
	}
	return nil
}

func columnExists(
	ctx context.Context,
	exec shared.SQLExecutor,
	dialect shared.Dialect,
	table string,
	column string,
) (bool, error) {
	if dialect.IsMySQL() {
		var count int
		err := exec.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS
			 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`,
			table, column,
		).Scan(&count)
		if err != nil {
			return false, fmt.Errorf("check mysql column %s.%s: %w", table, column, err)
		}
		return count > 0, nil
	}

	rows, err := exec.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, fmt.Errorf("check sqlite column %s.%s: %w", table, column, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid      int
			name     string
			colType  string
			notNull  int
			dfltVal  sql.NullString
			pk       int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltVal, &pk); err != nil {
			return false, fmt.Errorf("scan sqlite pragma table_info(%s): %w", table, err)
		}
		if name == column {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate sqlite pragma table_info(%s): %w", table, err)
	}
	return false, nil
}
