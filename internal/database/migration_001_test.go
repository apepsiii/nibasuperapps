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

func seedBaselineV1Tables(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS majors (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS classes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT,
			major_id INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS students (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			rfid_uid TEXT UNIQUE,
			nis TEXT,
			name TEXT,
			parent_phone TEXT,
			class_id INTEGER,
			photo TEXT DEFAULT '',
			parent_name TEXT DEFAULT '',
			birthday TEXT DEFAULT '',
			status TEXT DEFAULT 'active',
			nis_siswa TEXT DEFAULT '',
			password TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS staff (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			rfid_uid TEXT UNIQUE,
			nip TEXT,
			name TEXT,
			phone TEXT,
			role TEXT,
			gender TEXT DEFAULT 'L'
		)`,
		`CREATE TABLE IF NOT EXISTS academic_years (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			is_active INTEGER NOT NULL DEFAULT 0,
			start_date TEXT DEFAULT '',
			end_date TEXT DEFAULT '',
			grading_locked INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(name, semester)
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER,
			rfid_uid TEXT,
			user_name TEXT,
			user_type TEXT,
			status TEXT,
			timestamp DATETIME,
			date DATE,
			method TEXT DEFAULT 'RFID'
		)`,
	}
	for _, s := range stmts {
		_, err := db.Exec(s)
		require.NoError(t, err)
	}
}

func TestMigration001_IAMAndBukuInduk_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1Tables(t, db)

	// Insert pre-existing v1 data to verify ALTER TABLE works on populated tables.
	_, err := db.Exec(`INSERT INTO students (id, rfid_uid, nis, nis_siswa, name, birthday, status) VALUES (1, 'RFID-1', '2026001', '0081234567', 'Ahmad Fauzi', '2009-05-12', 'active')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO staff (id, rfid_uid, nip, name, role) VALUES (1, 'STAFF-1', '198001', 'Pak Budi', 'Guru')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO academic_years (id, name, semester, is_active) VALUES (1, '2026/2027', 1, 1)`)
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "001_v2_iam_and_buku_induk")

	// Second run must skip cleanly (idempotency + checksum integrity).
	res2, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Contains(t, res2.Skipped, "001_v2_iam_and_buku_induk")

	expectedTables := []string{
		"users", "user_sessions", "roles", "permissions",
		"role_permissions", "user_roles", "unified_audit_logs", "data_privacy_consents",
		"school_profile", "school_work_days", "feeder_schools",
		"guardians", "student_guardians", "student_dapodik_profiles",
		"student_registrations", "student_periodic_records", "student_welfare_programs",
	}
	for _, tbl := range expectedTables {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&count)
		require.NoError(t, err, "check table %s", tbl)
		assert.Equal(t, 1, count, "table %s must exist", tbl)
	}

	// Verify altered columns on students and attendance_logs.
	for _, col := range []string{"nisn", "nik", "nickname", "gender", "birth_place", "birth_date", "email", "major_id", "created_at", "updated_at"} {
		ok, err := columnExists(ctx, db, shared.DialectSQLite, "students", col)
		require.NoError(t, err)
		assert.True(t, ok, "students.%s must exist", col)
	}
	for _, col := range []string{"staff_id", "leave_request_id", "note"} {
		ok, err := columnExists(ctx, db, shared.DialectSQLite, "attendance_logs", col)
		require.NoError(t, err)
		assert.True(t, ok, "attendance_logs.%s must exist", col)
	}

	// Verify CHECK constraints and Foreign Keys work as designed.
	_, err = db.Exec(`INSERT INTO school_profile (id, school_name, school_status) VALUES (2, 'Invalid', 'Swasta')`)
	assert.Error(t, err, "school_profile must enforce id = 1 singleton CHECK")

	_, err = db.Exec(`INSERT INTO school_work_days (day_of_week, is_work_day) VALUES (8, 1)`)
	assert.Error(t, err, "school_work_days must enforce day_of_week BETWEEN 1 AND 7")

	_, err = db.Exec(`INSERT INTO guardians (full_name, gender) VALUES ('Wali Uji', 'X')`)
	assert.Error(t, err, "guardians must enforce gender IN ('L', 'P')")

	_, err = db.Exec(`INSERT INTO guardians (id, full_name, gender, phone) VALUES (1, 'Pak Ahmad', 'L', '628111111111')`)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact) VALUES (999, 1, 'ayah_kandung', 1)`)
	assert.Error(t, err, "student_guardians must reject nonexistent student_id via FK")

	_, err = db.Exec(`INSERT INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact) VALUES (1, 1, 'ayah_kandung', 1)`)
	require.NoError(t, err)

	_, err = db.Exec(`INSERT INTO student_periodic_records (student_id, academic_year_id, measured_date, height_cm) VALUES (1, 1, '2026-07-15', -10)`)
	assert.Error(t, err, "student_periodic_records must enforce height_cm > 0")

	_, err = db.Exec(`INSERT INTO student_periodic_records (student_id, academic_year_id, measured_date, height_cm, weight_kg) VALUES (1, 1, '2026-07-15', 165.5, 55.0)`)
	require.NoError(t, err)
}

func TestMigration001_MySQLDDLValidation(t *testing.T) {
	mysqlDDL := buildMigration001DDL(shared.DialectMySQL)
	require.Len(t, mysqlDDL, 17)

	for i, stmt := range mysqlDDL {
		assert.Contains(t, stmt, "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci", "statement %d must include InnoDB utf8mb4", i+1)
		assert.NotContains(t, stmt, "AUTOINCREMENT", "MySQL DDL must not contain SQLite AUTOINCREMENT")
		assert.NotContains(t, strings.ToUpper(stmt), "TEXT DEFAULT ''", "MySQL 8 does not allow DEFAULT '' on TEXT columns")
		assert.NotContains(t, strings.ToUpper(stmt), "TEXT NOT NULL DEFAULT ''", "MySQL 8 does not allow DEFAULT '' on TEXT columns")
	}

	joined := strings.Join(mysqlDDL, "\n")
	assert.Contains(t, joined, "INT PRIMARY KEY AUTO_INCREMENT")
	assert.Contains(t, joined, "BIGINT PRIMARY KEY AUTO_INCREMENT")
	assert.Contains(t, joined, "TINYINT(1)")
}
