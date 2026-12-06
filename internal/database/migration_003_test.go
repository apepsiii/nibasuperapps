package database

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/shared"
)

func TestMigration003_PastoralWellbeingMedical_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1AcademicAndSarprasTables(t, db)

	// Pre-create v1 extracurriculars without new quota columns to test ALTER TABLE idempotency.
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS extracurriculars (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE,
		coach_staff_id INTEGER,
		is_active INTEGER NOT NULL DEFAULT 1
	)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO extracurriculars (id, name) VALUES (1, 'Pramuka')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO students (id, rfid_uid, nis, name, status) VALUES (1, 'RF-1', '2026001', 'Budi Santoso', 'active')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO staff (id, rfid_uid, nip, name, role) VALUES (1, 'ST-1', '198001', 'Ustadz Hasan', 'Pembina')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO academic_years (id, name, semester, is_active) VALUES (1, '2026/2027', 1, 1)`)
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "003_v2_pastoral_wellbeing_medical")
	assert.Contains(t, res1.Applied, "003b_v2_pastoral_permissions_backfill")

	// Second run must be idempotent and skip cleanly.
	res2, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Contains(t, res2.Skipped, "003_v2_pastoral_wellbeing_medical")
	assert.Contains(t, res2.Skipped, "003b_v2_pastoral_permissions_backfill")

	// Verify all 12 Domain D tables exist.
	domainDTables := []string{
		"wellbeing_cases",
		"wellbeing_notes",
		"wellbeing_case_acl",
		"student_medical_profiles",
		"uks_visit_logs",
		"student_activity_exemptions",
		"student_disciplinary_actions",
		"custom_registers",
		"custom_register_members",
		"extracurricular_enrollments",
		"extracurricular_attendances",
		"student_tahfidz_logs",
	}
	for _, tbl := range domainDTables {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 1, count, "table %s must exist", tbl)
	}

	// Verify extracurriculars columns expanded cleanly.
	for _, col := range []string{"max_quota", "category", "schedule_info", "description"} {
		ok, err := columnExists(ctx, db, shared.DialectSQLite, "extracurriculars", col)
		require.NoError(t, err)
		assert.True(t, ok, "extracurriculars.%s must exist", col)
	}

	// Verify seeded Epic 5 permissions and strict privacy isolation for superadmin & bendahara.
	for _, permCode := range []string{
		"medical.exemption.read", "medical.exemption.write",
		"pastoral.disciplinary.read", "pastoral.disciplinary.write",
		"pastoral.register.read", "pastoral.register.write",
		"pastoral.extracurricular.read", "pastoral.extracurricular.write",
		"pastoral.tahfidz.read", "pastoral.tahfidz.write",
	} {
		var cnt int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM permissions WHERE code = ?`, permCode).Scan(&cnt))
		assert.Equal(t, 1, cnt, "permission %s must be seeded", permCode)
	}

	for _, restrictedRole := range []string{"superadmin", "bendahara"} {
		var forbiddenCount int
		err := db.QueryRow(`
			SELECT COUNT(*)
			FROM role_permissions rp
			JOIN roles r ON r.id = rp.role_id
			JOIN permissions p ON p.id = rp.permission_id
			WHERE r.code = ? AND (p.code LIKE 'wellbeing.%' OR p.code LIKE 'medical.%')
		`, restrictedRole).Scan(&forbiddenCount)
		require.NoError(t, err)
		assert.Equal(t, 0, forbiddenCount, "%s must retain zero access to wellbeing.* and medical.*", restrictedRole)
	}

	// Verify default custom_registers seeded idempotently.
	var regCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM custom_registers`).Scan(&regCount))
	assert.GreaterOrEqual(t, regCount, 4)

	// Verify CHECK constraints:
	// 1. wellbeing_cases sensitivity_tier IN (1,2,3)
	var adminID int
	require.NoError(t, db.QueryRow(`SELECT id FROM users ORDER BY id ASC LIMIT 1`).Scan(&adminID))
	_, err = db.Exec(`INSERT INTO wellbeing_cases (case_code, student_id, category, sensitivity_tier, opened_by_user_id) VALUES ('WB-BAD', 1, 'bullying', 4, ?)`, adminID)
	assert.Error(t, err, "wellbeing_cases must reject sensitivity_tier = 4")

	// 2. student_activity_exemptions end_date >= start_date
	_, err = db.Exec(`INSERT INTO student_activity_exemptions (student_id, exemption_scope, start_date, end_date, reason, issued_by_user_id) VALUES (1, 'pjok', '2026-12-10', '2026-12-08', 'Cedera', ?)`, adminID)
	assert.Error(t, err, "student_activity_exemptions must reject end_date < start_date")

	// 3. student_tahfidz_logs juz BETWEEN 1 AND 30 & ayat_end >= ayat_start & submission_type includes mutabaah
	_, err = db.Exec(`INSERT INTO student_tahfidz_logs (student_id, recorded_date, surah_name, ayat_start, ayat_end, juz, submission_type, mentor_staff_id) VALUES (1, '2026-12-06', 'An-Naba', 10, 5, 30, 'ziyadah', 1)`)
	assert.Error(t, err, "student_tahfidz_logs must reject ayat_end < ayat_start")

	_, err = db.Exec(`INSERT INTO student_tahfidz_logs (student_id, recorded_date, surah_name, ayat_start, ayat_end, juz, submission_type, mentor_staff_id) VALUES (1, '2026-12-06', 'Al-Mulk', 1, 15, 29, 'mutabaah', 1)`)
	require.NoError(t, err, "student_tahfidz_logs must accept mutabaah submission_type")
}

func TestMigration003_MySQLDDLValidation(t *testing.T) {
	mysqlDDL := buildMigration003DDL(shared.DialectMySQL)
	require.Len(t, mysqlDDL, 13)

	for i, stmt := range mysqlDDL {
		assert.Contains(t, stmt, "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci", "statement %d must include InnoDB utf8mb4", i+1)
		assert.NotContains(t, stmt, "AUTOINCREMENT", "MySQL DDL must not contain SQLite AUTOINCREMENT")
		assert.NotContains(t, strings.ToUpper(stmt), "TEXT DEFAULT ''", "MySQL 8 does not allow DEFAULT '' on TEXT columns")
		assert.NotContains(t, strings.ToUpper(stmt), "TEXT NOT NULL DEFAULT ''", "MySQL 8 does not allow DEFAULT '' on TEXT columns")
	}

	joined := strings.Join(mysqlDDL, "\n")
	assert.Contains(t, joined, "INT PRIMARY KEY AUTO_INCREMENT")
	assert.Contains(t, joined, "TINYINT(1)")
}
