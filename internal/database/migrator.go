package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"nibasuperapps/internal/modules/shared"
)

// Migration defines a single idempotent, versioned schema/data step across
// SQLite and MySQL 8+.
type Migration struct {
	Version          string
	Name             string
	SQLite           []string
	MySQL            []string
	SQLiteDisableFK  bool
	Up               func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error
}

// AppliedMigration represents a record stored in schema_migrations.
type AppliedMigration struct {
	Version   string
	Name      string
	Checksum  string
	AppliedAt time.Time
}

// ApplyResult summarizes what the migration runner executed or skipped.
type ApplyResult struct {
	Dialect shared.Dialect
	Applied []string
	Skipped []string
}

// Checksum returns a deterministic SHA-256 hex digest of the migration definition
// so unintended edits to already-applied migrations are detected.
func (m Migration) Checksum() string {
	h := sha256.New()
	h.Write([]byte(strings.TrimSpace(m.Version)))
	h.Write([]byte("\n"))
	h.Write([]byte(strings.TrimSpace(m.Name)))
	h.Write([]byte("\n--sqlite--\n"))
	for _, s := range m.SQLite {
		h.Write([]byte(strings.TrimSpace(s)))
		h.Write([]byte(";\n"))
	}
	h.Write([]byte("\n--mysql--\n"))
	for _, s := range m.MySQL {
		h.Write([]byte(strings.TrimSpace(s)))
		h.Write([]byte(";\n"))
	}
	if m.Up != nil {
		h.Write([]byte("\n--has-up-callback--"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Migrator executes versioned SQLite and MySQL migrations tracked in schema_migrations.
type Migrator struct {
	db         *sql.DB
	dialect    shared.Dialect
	migrations []Migration
}

// NewMigrator validates, deduplicates, and sorts migrations for execution against db.
// If dialect is empty, it auto-detects SQLite vs MySQL from db's underlying driver.
func NewMigrator(db *sql.DB, dialect shared.Dialect, migrations ...Migration) (*Migrator, error) {
	if db == nil {
		return nil, errors.New("database handle is nil")
	}
	if dialect == "" {
		dialect = shared.DetectDialect(db)
	}

	seen := make(map[string]struct{}, len(migrations))
	cloned := make([]Migration, 0, len(migrations))
	for _, m := range migrations {
		m.Version = strings.TrimSpace(m.Version)
		m.Name = strings.TrimSpace(m.Name)
		if m.Version == "" {
			return nil, errors.New("migration version cannot be empty")
		}
		if len(m.Version) > 64 {
			return nil, fmt.Errorf("migration version %q exceeds 64 chars", m.Version)
		}
		if m.Name == "" {
			return nil, fmt.Errorf("migration %q name cannot be empty", m.Version)
		}
		if len(m.SQLite) == 0 && len(m.MySQL) == 0 && m.Up == nil {
			return nil, fmt.Errorf("migration %q has no statements or Up callback", m.Version)
		}
		if _, dup := seen[m.Version]; dup {
			return nil, fmt.Errorf("duplicate migration version %q", m.Version)
		}
		seen[m.Version] = struct{}{}
		cloned = append(cloned, m)
	}

	sort.Slice(cloned, func(i, j int) bool {
		return cloned[i].Version < cloned[j].Version
	})

	return &Migrator{
		db:         db,
		dialect:    dialect,
		migrations: cloned,
	}, nil
}

// EnsureSchemaTable idempotently creates the schema_migrations tracking table.
func (m *Migrator) EnsureSchemaTable(ctx context.Context) error {
	ddl := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(64) PRIMARY KEY,
		name VARCHAR(191) NOT NULL,
		checksum VARCHAR(64) NOT NULL DEFAULT '',
		applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)%s`, m.dialect.TableOptions())

	if _, err := m.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("ensure schema_migrations (%s): %w", m.dialect, err)
	}
	return nil
}

// Applied returns all migrations recorded in schema_migrations ordered by version.
func (m *Migrator) Applied(ctx context.Context) ([]AppliedMigration, error) {
	if err := m.EnsureSchemaTable(ctx); err != nil {
		return nil, err
	}

	rows, err := m.db.QueryContext(ctx, `SELECT version, name, checksum, applied_at FROM schema_migrations ORDER BY version ASC`)
	if err != nil {
		return nil, fmt.Errorf("query schema_migrations: %w", err)
	}
	defer rows.Close()

	var list []AppliedMigration
	for rows.Next() {
		var item AppliedMigration
		var rawTime any
		if err := rows.Scan(&item.Version, &item.Name, &item.Checksum, &rawTime); err != nil {
			return nil, fmt.Errorf("scan schema_migrations: %w", err)
		}
		item.AppliedAt = parseTimestamp(rawTime)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema_migrations: %w", err)
	}
	return list, nil
}

// Pending returns registered migrations that have not yet been recorded in schema_migrations.
func (m *Migrator) Pending(ctx context.Context) ([]Migration, error) {
	applied, err := m.Applied(ctx)
	if err != nil {
		return nil, err
	}
	appliedSet := make(map[string]struct{}, len(applied))
	for _, a := range applied {
		appliedSet[a.Version] = struct{}{}
	}

	var pending []Migration
	for _, mig := range m.migrations {
		if _, ok := appliedSet[mig.Version]; !ok {
			pending = append(pending, mig)
		}
	}
	return pending, nil
}

// Apply runs every pending migration in deterministic version order, skipping
// already-applied migrations after verifying checksum integrity.
func (m *Migrator) Apply(ctx context.Context) (ApplyResult, error) {
	res := ApplyResult{Dialect: m.dialect}
	if err := m.EnsureSchemaTable(ctx); err != nil {
		return res, err
	}

	appliedList, err := m.Applied(ctx)
	if err != nil {
		return res, err
	}
	appliedMap := make(map[string]AppliedMigration, len(appliedList))
	for _, a := range appliedList {
		appliedMap[a.Version] = a
	}

	for _, mig := range m.migrations {
		expectedChecksum := mig.Checksum()
		if existing, ok := appliedMap[mig.Version]; ok {
			if existing.Checksum != "" && existing.Checksum != expectedChecksum {
				return res, fmt.Errorf(
					"checksum mismatch for migration %s (%s): db=%s current=%s",
					mig.Version, mig.Name, existing.Checksum, expectedChecksum,
				)
			}
			res.Skipped = append(res.Skipped, mig.Version)
			continue
		}

		if err := m.applyOne(ctx, mig, expectedChecksum); err != nil {
			return res, err
		}
		res.Applied = append(res.Applied, mig.Version)
	}

	return res, nil
}

func (m *Migrator) applyOne(ctx context.Context, mig Migration, checksum string) error {
	stmts := m.statementsForDialect(mig)

	runSteps := func(exec shared.SQLExecutor) error {
		for idx, rawStmt := range stmts {
			stmt := strings.TrimSpace(rawStmt)
			if stmt == "" {
				continue
			}
			if _, err := exec.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migration %s (%s) step %d failed: %w", mig.Version, mig.Name, idx+1, err)
			}
		}
		if mig.Up != nil {
			if err := mig.Up(ctx, exec, m.dialect); err != nil {
				return fmt.Errorf("migration %s (%s) Up callback failed: %w", mig.Version, mig.Name, err)
			}
		}
		if _, err := exec.ExecContext(
			ctx,
			`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
			mig.Version, mig.Name, checksum,
		); err != nil {
			return fmt.Errorf("record schema_migrations %s: %w", mig.Version, err)
		}
		return nil
	}

	// SQLite executes DDL transactionally; MySQL DDL implicitly commits, so
	// MySQL runs each step directly on db and records schema_migrations after success.
	if m.dialect.IsMySQL() {
		return runSteps(m.db)
	}
	if mig.SQLiteDisableFK {
		conn, err := m.db.Conn(ctx)
		if err != nil {
			return fmt.Errorf("acquire sqlite conn for migration %s: %w", mig.Version, err)
		}
		defer conn.Close()

		var fkWasOn int
		_ = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fkWasOn)
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
			return fmt.Errorf("disable sqlite foreign_keys for migration %s: %w", mig.Version, err)
		}
		defer func() {
			if fkWasOn == 1 {
				_, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON")
			}
		}()

		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin sqlite tx for migration %s: %w", mig.Version, err)
		}
		committed := false
		defer func() {
			if !committed {
				_ = tx.Rollback()
			}
		}()

		if err := runSteps(tx); err != nil {
			return err
		}

		// Verify no foreign key integrity issues were introduced by table rebuilds.
		fkRows, fkErr := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
		if fkErr != nil {
			return fmt.Errorf("sqlite foreign_key_check for migration %s: %w", mig.Version, fkErr)
		}
		defer fkRows.Close()
		if fkRows.Next() {
			var tbl, parent string
			var rowid, fkid int64
			_ = fkRows.Scan(&tbl, &rowid, &parent, &fkid)
			return fmt.Errorf("migration %s introduced foreign key violation in table %q (rowid=%d -> %q)", mig.Version, tbl, rowid, parent)
		}
		if err := fkRows.Err(); err != nil {
			return fmt.Errorf("iterate foreign_key_check for migration %s: %w", mig.Version, err)
		}
		if err := fkRows.Close(); err != nil {
			return err
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit sqlite tx for migration %s: %w", mig.Version, err)
		}
		committed = true
		return nil
	}
	return shared.WithTx(ctx, m.db, func(ctx context.Context, tx *sql.Tx) error {
		return runSteps(tx)
	})
}

func (m *Migrator) statementsForDialect(mig Migration) []string {
	if m.dialect.IsMySQL() {
		return mig.MySQL
	}
	return mig.SQLite
}

func parseTimestamp(raw any) time.Time {
	switch v := raw.(type) {
	case time.Time:
		return v
	case []byte:
		return parseTimeString(string(v))
	case string:
		return parseTimeString(v)
	default:
		return time.Time{}
	}
}

func parseTimeString(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
