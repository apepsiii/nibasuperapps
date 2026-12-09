package database

import (
	"context"
	"database/sql"

	"nibasuperapps/internal/modules/shared"
)

// DefaultMigrations returns the ordered list of versioned v2 database migrations.
func DefaultMigrations() []Migration {
	return []Migration{
		migration001IAMAndBukuInduk(),
		migration001bIAMBackfill(),
		migration001cPeriodAndPointsConsolidation(),
		migration002HRRoomsAndCover(),
		migration002bHRRoomsAndCoverBackfill(),
		migration003PastoralWellbeingMedical(),
		migration003bPastoralPermissionsBackfill(),
		migration004FinanceBigintPPDBParent(),
		migration004bFinancePPDBParentSeed(),
		migration005EraporAlumniCentral(),
		migration005bEraporCentralPermissionsSeed(),
		migration006StudentPortal(),
		migration007FinancePOSRevamp(),
		migration008ERPImprovements(),
	}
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
