package database

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"nibasuperapps/internal/modules/shared"
)

func openMemorySQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys = ON;")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMigratorDeterministicOrderAndIdempotency(t *testing.T) {
	db := openMemorySQLite(t)
	ctx := context.Background()

	// Intentionally register out of order to verify version sorting.
	m2 := Migration{
		Version: "002_add_notes_col",
		Name:    "add_notes_col",
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			if err := AddColumnIfNotExists(ctx, exec, dialect, "demo_items", "notes", "TEXT DEFAULT ''"); err != nil {
				return err
			}
			// Calling a second time must be idempotent.
			if err := AddColumnIfNotExists(ctx, exec, dialect, "demo_items", "notes", "TEXT DEFAULT ''"); err != nil {
				return err
			}
			return CreateIndexIfNotExists(ctx, exec, dialect, "demo_items", "idx_demo_items_code", "code", true)
		},
	}
	m1 := Migration{
		Version: "001_create_demo",
		Name:    "create_demo_table",
		SQLite: []string{
			`CREATE TABLE demo_items (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				code VARCHAR(32) NOT NULL
			)`,
		},
		MySQL: []string{
			`CREATE TABLE demo_items (
				id INT PRIMARY KEY AUTO_INCREMENT,
				code VARCHAR(32) NOT NULL
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		},
	}

	migrator, err := NewMigrator(db, "", m2, m1)
	require.NoError(t, err)
	assert.Equal(t, shared.DialectSQLite, migrator.dialect)

	pendingBefore, err := migrator.Pending(ctx)
	require.NoError(t, err)
	require.Len(t, pendingBefore, 2)
	assert.Equal(t, "001_create_demo", pendingBefore[0].Version)
	assert.Equal(t, "002_add_notes_col", pendingBefore[1].Version)

	res1, err := migrator.Apply(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"001_create_demo", "002_add_notes_col"}, res1.Applied)
	assert.Empty(t, res1.Skipped)

	// Second Apply must skip all already-applied migrations cleanly.
	res2, err := migrator.Apply(ctx)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Equal(t, []string{"001_create_demo", "002_add_notes_col"}, res2.Skipped)

	applied, err := migrator.Applied(ctx)
	require.NoError(t, err)
	require.Len(t, applied, 2)
	assert.False(t, applied[0].AppliedAt.IsZero())

	// Verify table + column + unique index work as expected.
	_, err = db.Exec(`INSERT INTO demo_items (code, notes) VALUES ('A1', 'ok')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO demo_items (code, notes) VALUES ('A1', 'dup')`)
	assert.Error(t, err)
}

func TestMigratorDetectsChecksumDriftAndRollbackOnError(t *testing.T) {
	db := openMemorySQLite(t)
	ctx := context.Background()

	m1 := Migration{
		Version: "001_init",
		Name:    "init",
		SQLite:  []string{`CREATE TABLE t1 (id INTEGER PRIMARY KEY)`},
	}
	mig, err := NewMigrator(db, shared.DialectSQLite, m1)
	require.NoError(t, err)
	_, err = mig.Apply(ctx)
	require.NoError(t, err)

	// Tampered SQL for same version must fail loudly.
	tampered := Migration{
		Version: "001_init",
		Name:    "init",
		SQLite:  []string{`CREATE TABLE t1 (id INTEGER PRIMARY KEY, extra TEXT)`},
	}
	mig2, err := NewMigrator(db, shared.DialectSQLite, tampered)
	require.NoError(t, err)
	_, err = mig2.Apply(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksum mismatch")

	// Failing migration must roll back partial DDL/DML and not write schema_migrations.
	failing := Migration{
		Version: "002_failing",
		Name:    "failing",
		SQLite: []string{
			`CREATE TABLE should_rollback (id INTEGER PRIMARY KEY)`,
			`INVALID SQL SYNTAX HERE`,
		},
	}
	mig3, err := NewMigrator(db, shared.DialectSQLite, m1, failing)
	require.NoError(t, err)
	_, err = mig3.Apply(ctx)
	require.Error(t, err)

	var exists int
	err = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='should_rollback'`).Scan(&exists)
	require.NoError(t, err)
	assert.Equal(t, 0, exists)

	applied, err := mig3.Applied(ctx)
	require.NoError(t, err)
	assert.Len(t, applied, 1)
}

func TestMigratorRejectsInvalidDefinitions(t *testing.T) {
	db := openMemorySQLite(t)

	_, err := NewMigrator(nil, shared.DialectSQLite)
	assert.Error(t, err)

	_, err = NewMigrator(db, shared.DialectSQLite, Migration{Version: "", Name: "x", SQLite: []string{"SELECT 1"}})
	assert.Error(t, err)

	_, err = NewMigrator(db, shared.DialectSQLite, Migration{Version: "001", Name: "x"})
	assert.Error(t, err)

	_, err = NewMigrator(
		db,
		shared.DialectSQLite,
		Migration{Version: "001", Name: "a", SQLite: []string{"SELECT 1"}},
		Migration{Version: "001", Name: "b", SQLite: []string{"SELECT 1"}},
	)
	assert.Error(t, err)

	emptyMig, err := NewMigrator(db, shared.DialectSQLite)
	require.NoError(t, err)
	resEmpty, err := emptyMig.Apply(context.Background())
	require.NoError(t, err)
	assert.Empty(t, resEmpty.Applied)
}

func TestDDLHelpersValidationAndDialectSelection(t *testing.T) {
	db := openMemorySQLite(t)
	ctx := context.Background()

	err := CreateIndexIfNotExists(ctx, db, shared.DialectSQLite, "bad;table", "idx_x", "id", false)
	assert.Error(t, err)

	err = CreateIndexIfNotExists(ctx, db, shared.DialectSQLite, "students", "idx_x", "id; DROP TABLE students", false)
	assert.Error(t, err)

	err = AddColumnIfNotExists(ctx, db, shared.DialectSQLite, "students", "bad col", "TEXT")
	assert.Error(t, err)

	m := Migration{
		Version: "001_x",
		Name:    "x",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 2"},
	}
	migSQLite, err := NewMigrator(db, shared.DialectSQLite, m)
	require.NoError(t, err)
	assert.Equal(t, []string{"SELECT 1"}, migSQLite.statementsForDialect(m))

	migMySQL, err := NewMigrator(db, shared.DialectMySQL, m)
	require.NoError(t, err)
	assert.Equal(t, []string{"SELECT 2"}, migMySQL.statementsForDialect(m))
}
