package database

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/shared"
)

func seedBaselineV1AcademicAndSarprasTables(t *testing.T, db *sql.DB) {
	t.Helper()
	seedBaselineV1Tables(t, db)
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS asset_locations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			type TEXT,
			capacity INTEGER,
			pic_staff_id INTEGER,
			status TEXT DEFAULT 'active',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS subjects (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			major_id INTEGER,
			category TEXT DEFAULT 'muatan_kejuruan',
			banner_url TEXT DEFAULT '',
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS teacher_assignments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			staff_id INTEGER NOT NULL,
			subject_id INTEGER NOT NULL,
			class_id INTEGER NOT NULL,
			academic_year TEXT DEFAULT '2026/2027',
			semester INTEGER DEFAULT 1,
			banner_url TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS class_timetables (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			assignment_id INTEGER NOT NULL,
			day_of_week INTEGER NOT NULL,
			start_time TEXT NOT NULL,
			end_time TEXT NOT NULL,
			room TEXT DEFAULT '',
			notes TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
	}
	for _, s := range stmts {
		_, err := db.Exec(s)
		require.NoError(t, err)
	}
}

func TestMigration002_HRRoomsAndCover_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1AcademicAndSarprasTables(t, db)

	// Populate legacy v1 data before running migrations
	_, err := db.Exec(`INSERT INTO majors (id, name) VALUES (1, 'Rekayasa Perangkat Lunak')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO classes (id, name, major_id) VALUES (1, 'XII RPL 1', 1), (2, 'XI TKJ 2', 1), (3, 'X AKL 1', 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO staff (id, rfid_uid, nip, name, role) VALUES (1, 'ST-1', '198001', 'Pak Budi', 'Guru Produktif'), (2, 'ST-2', '198002', 'Bu Ani', 'Guru BK')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO asset_locations (id, code, name, type, capacity, status) VALUES (10, 'LAB-RPL-1', 'Lab RPL 1', 'Lab Komputer', 32, 'active')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO subjects (id, code, name, category) VALUES (1, 'PWB', 'Pemrograman Web', 'muatan_kejuruan'), (2, 'MTK', 'Matematika', 'muatan_umum')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO teacher_assignments (id, staff_id, subject_id, class_id) VALUES (1, 1, 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO class_timetables (id, assignment_id, day_of_week, start_time, end_time, room) VALUES (1, 1, 1, '07:30', '09:00', 'Lab RPL 1')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO academic_years (id, name, semester, is_active) VALUES (1, '2026/2027', 1, 1)`)
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "002_v2_hr_rooms_cover")
	assert.Contains(t, res1.Applied, "002b_v2_hr_rooms_cover_backfill")

	// Second run must be idempotent and skip cleanly
	res2, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Contains(t, res2.Skipped, "002_v2_hr_rooms_cover")
	assert.Contains(t, res2.Skipped, "002b_v2_hr_rooms_cover_backfill")

	// Verify 6 new tables exist
	for _, tbl := range []string{
		"staff_hr_profiles", "staff_documents", "staff_leave_requests",
		"rooms", "subject_departments", "teacher_cover_assignments",
	} {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 1, count, "table %s must exist", tbl)
	}

	// Verify column expansions
	checks := map[string][]string{
		"majors":              {"code", "bidang_keahlian", "program_keahlian", "konsentrasi_keahlian", "study_duration_years", "head_of_program_staff_id", "is_active"},
		"classes":             {"grade_level", "rombel_type", "default_room_id", "max_capacity"},
		"subjects":            {"department_id", "curriculum_group", "rapor_sort_order", "weekly_jp", "parent_subject_id"},
		"teacher_assignments": {"teaching_role", "weekly_jp", "sk_mengajar_no"},
		"class_timetables":    {"room_id", "week_cycle"},
	}
	for tbl, cols := range checks {
		for _, col := range cols {
			ok, err := columnExists(ctx, db, shared.DialectSQLite, tbl, col)
			require.NoError(t, err)
			assert.True(t, ok, "%s.%s must exist", tbl, col)
		}
	}

	// Verify backfill results: grade_levels inferred
	var g1, g2, g3 string
	require.NoError(t, db.QueryRow(`SELECT grade_level FROM classes WHERE id = 1`).Scan(&g1))
	require.NoError(t, db.QueryRow(`SELECT grade_level FROM classes WHERE id = 2`).Scan(&g2))
	require.NoError(t, db.QueryRow(`SELECT grade_level FROM classes WHERE id = 3`).Scan(&g3))
	assert.Equal(t, "XII", g1)
	assert.Equal(t, "XI", g2)
	assert.Equal(t, "X", g3)

	// Verify asset_locations synced to rooms
	var roomCode, roomType string
	var assetLocID int
	require.NoError(t, db.QueryRow(`SELECT code, room_type, asset_location_id FROM rooms WHERE asset_location_id = 10`).Scan(&roomCode, &roomType, &assetLocID))
	assert.Equal(t, "LAB-RPL-1", roomCode)
	assert.Equal(t, "lab", roomType)

	// Verify staff_hr_profiles backfilled
	var ptk1, ptk2 string
	require.NoError(t, db.QueryRow(`SELECT ptk_type FROM staff_hr_profiles WHERE staff_id = 1`).Scan(&ptk1))
	require.NoError(t, db.QueryRow(`SELECT ptk_type FROM staff_hr_profiles WHERE staff_id = 2`).Scan(&ptk2))
	assert.Equal(t, "Guru Produktif", ptk1)
	assert.Equal(t, "Guru BK", ptk2)

	// Verify subject_departments seeded and subjects linked
	var deptID sql.NullInt64
	require.NoError(t, db.QueryRow(`SELECT department_id FROM subjects WHERE id = 1`).Scan(&deptID))
	assert.True(t, deptID.Valid)

	// Verify HR/Cover RBAC permissions seeded and mapped
	var permCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM permissions WHERE code IN ('hr.staff.read', 'hr.leave.approve', 'academic.cover.write')`).Scan(&permCount))
	assert.Equal(t, 3, permCount)

	// Verify CHECK constraints: end_date >= start_date on staff_leave_requests
	_, err = db.Exec(`INSERT INTO staff_leave_requests (staff_id, leave_type, start_date, end_date, reason) VALUES (1, 'izin', '2026-12-10', '2026-12-09', 'Invalid range')`)
	assert.Error(t, err, "staff_leave_requests must reject end_date < start_date")

	_, err = db.Exec(`INSERT INTO staff_leave_requests (id, staff_id, leave_type, start_date, end_date, reason) VALUES (1, 1, 'izin', '2026-12-10', '2026-12-11', 'Urusan keluarga')`)
	require.NoError(t, err)
}

func TestMigration002_MySQLDDLValidation(t *testing.T) {
	mysqlDDL := buildMigration002DDL(shared.DialectMySQL)
	require.Len(t, mysqlDDL, 6)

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
