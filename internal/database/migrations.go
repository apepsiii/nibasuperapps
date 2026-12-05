package database

import (
	"context"
	"database/sql"

	"nibasuperapps/internal/modules/shared"
)

// DefaultMigrations returns the ordered list of versioned v2 database migrations.
// Epic 2+ migrations (e.g. 001_v2_iam_and_buku_induk) will be registered here.
func DefaultMigrations() []Migration {
	return nil
}

// RunDefaultMigrations ensures schema_migrations exists and applies all
// registered v2 migrations idempotently for the database's detected dialect.
func RunDefaultMigrations(ctx context.Context, db *sql.DB) (ApplyResult, error) {
	m, err := NewMigrator(db, shared.DetectDialect(db), DefaultMigrations()...)
	if err != nil {
		return ApplyResult{}, err
	}
	return m.Apply(ctx)
}
