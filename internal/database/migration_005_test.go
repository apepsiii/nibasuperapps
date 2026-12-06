package database

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/shared"
)

func TestMigration005_EraporAlumniCentral_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1AcademicAndSarprasTables(t, db)

	// Seed baseline Domain C v1 tables that migration 005 alters and extends.
	v1AcademicDDL := []string{
		`CREATE TABLE IF NOT EXISTS subject_grades (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			assignment_id INTEGER NOT NULL,
			lms_score REAL NOT NULL DEFAULT 0,
			practice_score REAL NOT NULL DEFAULT 0,
			sts_score REAL NOT NULL DEFAULT 0,
			sas_score REAL NOT NULL DEFAULT 0,
			final_score REAL NOT NULL DEFAULT 0,
			is_overridden INTEGER NOT NULL DEFAULT 0,
			competency_desc TEXT DEFAULT '',
			status TEXT NOT NULL DEFAULT 'draft',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(student_id, assignment_id)
		)`,
		`CREATE TABLE IF NOT EXISTS p5_projects (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			title TEXT NOT NULL,
			theme TEXT DEFAULT '',
			dimensions TEXT DEFAULT '',
			description TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS pkl_industries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			address TEXT DEFAULT '',
			contact_person TEXT DEFAULT '',
			contact_phone TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS pkl_placements (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			industry_id INTEGER NOT NULL,
			mentor_staff_id INTEGER,
			academic_year TEXT NOT NULL,
			start_date TEXT DEFAULT '',
			end_date TEXT DEFAULT '',
			final_score REAL DEFAULT 0,
			predicate TEXT DEFAULT '',
			notes TEXT DEFAULT '',
			UNIQUE(student_id, academic_year)
		)`,
	}
	for _, stmt := range v1AcademicDDL {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "005_v2_erapor_alumni_central")
	assert.Contains(t, res1.Applied, "005b_v2_erapor_central_permissions_seed")

	// Re-run must be idempotent
	res2, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)

	expectedTables := []string{
		"learning_objectives",
		"assessment_plans",
		"assessment_plan_tps",
		"student_tp_scores",
		"student_grade_targets",
		"p5_project_dimensions",
		"p5_sub_elements",
		"p5_student_sub_element_scores",
		"external_assessments",
		"erapor_sync_mappings",
		"erapor_sync_logs",
		"alumni_profiles",
		"academic_rollover_logs",
		"analytics_student_risk_snapshots",
	}
	for _, tbl := range expectedTables {
		ok, err := shared.TableExists(ctx, db, shared.DialectSQLite, tbl)
		require.NoError(t, err)
		assert.True(t, ok, "expected table %s to exist", tbl)
	}

	// Verify altered columns on v1 tables
	for _, pair := range [][2]string{
		{"subject_grades", "highest_achievement_desc"},
		{"subject_grades", "lowest_achievement_desc"},
		{"subject_grades", "erapor_sync_status"},
		{"pkl_industries", "mou_number"},
		{"pkl_placements", "dudi_score"},
		{"pkl_placements", "school_score"},
		{"pkl_placements", "report_signatory"},
		{"class_timetables", "is_archived"},
		{"teacher_assignments", "is_archived"},
	} {
		ok, err := columnExists(ctx, db, shared.DialectSQLite, pair[0], pair[1])
		require.NoError(t, err)
		assert.True(t, ok, "expected column %s.%s", pair[0], pair[1])
	}

	// Verify Epic 7 permissions & role matrix (bendahara gets central.bi.read & central.ai.query, not erapor/rollover)
	var permCount int
	err = db.QueryRow(`SELECT COUNT(*) FROM permissions WHERE code IN ('academic.erapor.sync', 'academic.rollover.manage', 'academic.alumni.read', 'academic.alumni.write', 'central.bi.read', 'central.bi.recompute', 'central.ai.query')`).Scan(&permCount)
	require.NoError(t, err)
	assert.Equal(t, 7, permCount)

	var bendaharaRollover int
	err = db.QueryRow(`
		SELECT COUNT(*) FROM role_permissions rp
		JOIN roles r ON r.id = rp.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE r.code = 'bendahara' AND p.code = 'academic.rollover.manage'
	`).Scan(&bendaharaRollover)
	require.NoError(t, err)
	assert.Equal(t, 0, bendaharaRollover)
}

func TestMigration005_MySQLDDL_ContainsRequiredDefinitions(t *testing.T) {
	stmts := strings.Join(buildMigration005DDL(shared.DialectMySQL), "\n")
	assert.Contains(t, stmts, "CREATE TABLE IF NOT EXISTS learning_objectives")
	assert.Contains(t, stmts, "CREATE TABLE IF NOT EXISTS alumni_profiles")
	assert.Contains(t, stmts, "CREATE TABLE IF NOT EXISTS analytics_student_risk_snapshots")
	assert.Contains(t, stmts, "unpaid_invoice_amount BIGINT NOT NULL DEFAULT 0")
	assert.Contains(t, stmts, "carried_over_unpaid_amount BIGINT NOT NULL DEFAULT 0")
	assert.Contains(t, stmts, "ENGINE=InnoDB")
	assert.NotContains(t, stmts, "AUTOINCREMENT")
}
