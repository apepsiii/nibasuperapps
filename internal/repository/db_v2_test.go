package repository

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitDBCreatesSchemaMigrations(t *testing.T) {
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "initdb_v2.db"))

	db := InitDB()
	require.NotNil(t, db)
	defer db.Close()

	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'`).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	// Re-running versioned migrations must be idempotent.
	require.NoError(t, RunVersionedMigrations(db))
}
