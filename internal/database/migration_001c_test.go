package database

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/shared"
)

func TestMigration001c_PeriodSyncAndLegacyPoints_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1Tables(t, db)

	// Add legacy point & score tables that exist in production prior to 001c.
	_, err := db.Exec(`
		CREATE TABLE semesters (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			academic_year TEXT NOT NULL,
			start_date DATE NOT NULL,
			end_date DATE NOT NULL,
			is_active BOOLEAN DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE semester_scores (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			semester_id INTEGER NOT NULL,
			composite_score DECIMAL(5,2) DEFAULT 0
		);
		CREATE TABLE student_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			points_change INTEGER NOT NULL,
			description TEXT,
			recorded_by TEXT
		);
		CREATE TABLE student_achievement_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			rule_id INTEGER,
			points INTEGER NOT NULL DEFAULT 0,
			description TEXT,
			recorded_by TEXT DEFAULT 'Admin',
			academic_year TEXT,
			semester_id INTEGER DEFAULT 1,
			deleted_at DATETIME
		);
		CREATE TABLE student_violation_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			rule_id INTEGER,
			occurrence INTEGER DEFAULT 1,
			points INTEGER NOT NULL DEFAULT 0,
			escalation_level INTEGER DEFAULT 1,
			description TEXT,
			recorded_by TEXT DEFAULT 'Admin',
			academic_year TEXT,
			semester_id INTEGER DEFAULT 1,
			deleted_at DATETIME
		);
	`)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO students (id, nis, name, status) VALUES (1, '1001', 'Positif', 'active'), (2, '1002', 'Negatif', 'active'), (3, '1003', 'Nol', 'active')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO academic_years (id, name, semester, is_active) VALUES (1, '2026/2027', 1, 1), (2, '2026/2027', 2, 0)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO semesters (id, name, academic_year, start_date, end_date, is_active) VALUES (1, 'Semester Ganjil', '2026/2027', '2026-07-01', '2026-12-31', 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO semester_scores (student_id, semester_id, composite_score) VALUES (1, 1, 88.5)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO student_points (student_id, points_change, description) VALUES (1, 30, 'A'), (1, -5, 'B'), (2, -15, 'C'), (3, 10, 'D'), (3, -10, 'E')`)
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "001c_v2_period_and_points_consolidation")

	// 1. Verify semesters synced for both semester 1 & semester 2 with academic_year_id
	var semCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM semesters WHERE academic_year_id IS NOT NULL`).Scan(&semCount))
	assert.Equal(t, 2, semCount)

	var scoreAYID int
	require.NoError(t, db.QueryRow(`SELECT academic_year_id FROM semester_scores WHERE student_id = 1`).Scan(&scoreAYID))
	assert.Equal(t, 1, scoreAYID)

	// 2. Verify legacy student_points migration (student 1 -> +25 ach, student 2 -> +15 viol, student 3 -> 0 skipped)
	var achPts, violPts, zeroAch, zeroViol int
	require.NoError(t, db.QueryRow(`SELECT COALESCE(SUM(points), 0) FROM student_achievement_points WHERE student_id = 1 AND recorded_by = 'legacy-migration-v2'`).Scan(&achPts))
	require.NoError(t, db.QueryRow(`SELECT COALESCE(SUM(points), 0) FROM student_violation_points WHERE student_id = 2 AND recorded_by = 'legacy-migration-v2'`).Scan(&violPts))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM student_achievement_points WHERE student_id = 3`).Scan(&zeroAch))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM student_violation_points WHERE student_id = 3`).Scan(&zeroViol))
	assert.Equal(t, 25, achPts)
	assert.Equal(t, 15, violPts)
	assert.Equal(t, 0, zeroAch)
	assert.Equal(t, 0, zeroViol)

	// 3. Re-running ConsolidatePeriodsAndLegacyPoints directly must be 100% idempotent
	require.NoError(t, ConsolidatePeriodsAndLegacyPoints(ctx, db, shared.DialectSQLite))
	var achCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM student_achievement_points WHERE student_id = 1 AND recorded_by = 'legacy-migration-v2'`).Scan(&achCount))
	assert.Equal(t, 1, achCount)
}
