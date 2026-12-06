package database

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/modules/shared"
)

func seedLegacyTablesForBackfill(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS operators (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password TEXT NOT NULL,
			name TEXT NOT NULL,
			phone TEXT,
			photo TEXT,
			is_active BOOLEAN DEFAULT 1,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS school_settings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			setting_key TEXT UNIQUE NOT NULL,
			setting_value TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_settings (
			setting_key TEXT PRIMARY KEY,
			setting_value TEXT,
			point_claim_enabled TEXT DEFAULT 'true'
		)`,
	}
	for _, s := range stmts {
		_, err := db.Exec(s)
		require.NoError(t, err)
	}
}

func TestBackfill001_IdempotentMigrationAndSiblingDetection(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1Tables(t, db)
	seedLegacyTablesForBackfill(t, db)

	// Set non-default config admin for deterministic verification
	cfg := config.GetConfig()
	origUser, origPass := cfg.Auth.AdminUser, cfg.Auth.AdminPass
	cfg.Auth.AdminUser = "admin_test"
	cfg.Auth.AdminPass = "SuperSecret#2026"
	defer func() {
		cfg.Auth.AdminUser = origUser
		cfg.Auth.AdminPass = origPass
	}()

	// Seed legacy operators (1 bcrypt, 1 plaintext, 1 colliding username)
	opHash, err := bcrypt.GenerateFromPassword([]byte("OpPass#1"), bcrypt.MinCost)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO operators (username, password, name, is_active) VALUES ('op_sholat', ?, 'Ustadz Hasan', 1)`, string(opHash))
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO operators (username, password, name, is_active) VALUES ('op_inactive', 'plainpass', 'Nonaktif Op', 0)`)
	require.NoError(t, err)

	// Seed legacy students (2 siblings with different phone formats + 1 name-only guardian + dirty birthday)
	_, err = db.Exec(`
		INSERT INTO students (id, rfid_uid, nis, nis_siswa, name, parent_phone, parent_name, birthday, status)
		VALUES
			(1, 'RFID-S1', '26001', '0081112221', 'Ali', '081234567890', 'Hendra Wijaya', '2009-04-15', 'active'),
			(2, 'RFID-S2', '26002', '0081112222', 'Budi', '+62 812-3456-7890', 'Hendra Wijaya', '15/08/2010', 'active'),
			(3, 'RFID-S3', '26003', '', 'Citra', '', 'Ibu Siti', 'tidak-valid', 'active')
	`)
	require.NoError(t, err)

	// Seed legacy staff
	_, err = db.Exec(`
		INSERT INTO staff (id, rfid_uid, nip, name, role)
		VALUES
			(10, 'RFID-ST1', '198001', 'Pak Wahyu', 'Guru'),
			(11, '', '198002', 'Bu Rina', 'Guru')
	`)
	require.NoError(t, err)

	// Seed legacy attendance_logs missing staff_id and/or student_id
	_, err = db.Exec(`
		INSERT INTO attendance_logs (id, student_id, rfid_uid, user_name, user_type, status, timestamp, date)
		VALUES
			(101, 10, 'RFID-ST1', 'Pak Wahyu', 'Staff', 'Hadir', '2026-12-01 06:50:00', '2026-12-01'),
			(102, NULL, '', 'Bu Rina', 'Staff', 'Hadir', '2026-12-01 07:00:00', '2026-12-01'),
			(103, NULL, 'RFID-S1', 'Ali', 'Siswa', 'Datang', '2026-12-01 06:40:00', '2026-12-01'),
			(104, 0, '', 'Citra', 'Siswa', 'Hadir', '2026-12-01 06:45:00', '2026-12-01')
	`)
	require.NoError(t, err)

	// Seed legacy school_settings & attendance_settings
	_, err = db.Exec(`INSERT INTO school_settings (setting_key, setting_value) VALUES ('work_days', '1,2,3,4,5,6')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO attendance_settings (setting_key, setting_value) VALUES ('arrival_start', '06:15'), ('arrival_end', '07:10')`)
	require.NoError(t, err)

	// Execute migrations (001 + 001b backfill)
	ctx := context.Background()
	res, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res.Applied, "001_v2_iam_and_buku_induk")
	assert.Contains(t, res.Applied, "001b_v2_iam_buku_induk_backfill")

	// 1. Verify all 9 standard roles + operator_sholat exist
	for _, rc := range []string{"superadmin", "kepsek", "kurikulum", "kesiswaan", "bk", "uks", "bendahara", "sarpras", "tu", "operator_sholat"} {
		var cnt int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM roles WHERE code = ?`, rc).Scan(&cnt))
		assert.Equal(t, 1, cnt, "role %s must exist", rc)
	}

	// Verify superadmin has ZERO access to wellbeing.* and medical.*, while bk has wellbeing.*
	var superSensitive int
	require.NoError(t, db.QueryRow(`
		SELECT COUNT(*) FROM role_permissions rp
		JOIN roles r ON r.id = rp.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE r.code = 'superadmin' AND (p.module = 'wellbeing' OR p.module = 'medical')
	`).Scan(&superSensitive))
	assert.Equal(t, 0, superSensitive, "superadmin must have zero access to wellbeing and medical permissions")

	var bkWellbeing int
	require.NoError(t, db.QueryRow(`
		SELECT COUNT(*) FROM role_permissions rp
		JOIN roles r ON r.id = rp.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE r.code = 'bk' AND p.code = 'wellbeing.safeguarding.read'
	`).Scan(&bkWellbeing))
	assert.Equal(t, 1, bkWellbeing)

	// 2. Verify migrated users & roles
	var adminHash string
	var adminActive int
	require.NoError(t, db.QueryRow(`SELECT password_hash, is_active FROM users WHERE username = 'admin_test'`).Scan(&adminHash, &adminActive))
	assert.Equal(t, 1, adminActive)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(adminHash), []byte("SuperSecret#2026")))

	var opRole string
	require.NoError(t, db.QueryRow(`
		SELECT r.code FROM user_roles ur
		JOIN users u ON u.id = ur.user_id
		JOIN roles r ON r.id = ur.role_id
		WHERE u.username = 'op_sholat'
	`).Scan(&opRole))
	assert.Equal(t, "operator_sholat", opRole)

	var inactFlag int
	require.NoError(t, db.QueryRow(`SELECT is_active FROM users WHERE username = 'op_inactive'`).Scan(&inactFlag))
	assert.Equal(t, 0, inactFlag)

	// 3. Verify students.nisn & birth_date backfill
	var nisn1, bdate1, nisn2, bdate2 string
	var bdate3 sql.NullString
	require.NoError(t, db.QueryRow(`SELECT nisn, COALESCE(CAST(birth_date AS TEXT), '') FROM students WHERE id = 1`).Scan(&nisn1, &bdate1))
	require.NoError(t, db.QueryRow(`SELECT nisn, COALESCE(CAST(birth_date AS TEXT), '') FROM students WHERE id = 2`).Scan(&nisn2, &bdate2))
	require.NoError(t, db.QueryRow(`SELECT birth_date FROM students WHERE id = 3`).Scan(&bdate3))
	assert.Equal(t, "0081112221", nisn1)
	assert.Equal(t, "2009-04-15", bdate1)
	assert.Equal(t, "0081112222", nisn2)
	assert.Equal(t, "2010-08-15", bdate2)
	assert.False(t, bdate3.Valid, "invalid legacy birthday must remain NULL rather than failing")

	// 4. Verify sibling detection in guardians & student_guardians
	var gCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM guardians`).Scan(&gCount))
	assert.Equal(t, 2, gCount, "2 siblings with same normalized phone + 1 name-only parent = 2 guardians")

	var gid1, gid2 int
	require.NoError(t, db.QueryRow(`SELECT guardian_id FROM student_guardians WHERE student_id = 1`).Scan(&gid1))
	require.NoError(t, db.QueryRow(`SELECT guardian_id FROM student_guardians WHERE student_id = 2`).Scan(&gid2))
	assert.Equal(t, gid1, gid2, "siblings with 081234567890 and +62 812-3456-7890 must share the exact same guardian_id")

	// 5. Verify attendance_logs.staff_id and student_id backfill
	var staffID101, staffID102, stuID103, stuID104 sql.NullInt64
	require.NoError(t, db.QueryRow(`SELECT staff_id FROM attendance_logs WHERE id = 101`).Scan(&staffID101))
	require.NoError(t, db.QueryRow(`SELECT staff_id FROM attendance_logs WHERE id = 102`).Scan(&staffID102))
	require.NoError(t, db.QueryRow(`SELECT student_id FROM attendance_logs WHERE id = 103`).Scan(&stuID103))
	require.NoError(t, db.QueryRow(`SELECT student_id FROM attendance_logs WHERE id = 104`).Scan(&stuID104))
	assert.Equal(t, int64(10), staffID101.Int64)
	assert.Equal(t, int64(11), staffID102.Int64)
	assert.Equal(t, int64(1), stuID103.Int64)
	assert.Equal(t, int64(3), stuID104.Int64)

	// 6. Verify school_work_days & school_profile
	var satWork, sunWork int
	var satArrStart string
	require.NoError(t, db.QueryRow(`SELECT is_work_day, arrival_start FROM school_work_days WHERE day_of_week = 6`).Scan(&satWork, &satArrStart))
	require.NoError(t, db.QueryRow(`SELECT is_work_day FROM school_work_days WHERE day_of_week = 7`).Scan(&sunWork))
	assert.Equal(t, 1, satWork)
	assert.Equal(t, "06:15", satArrStart)
	assert.Equal(t, 0, sunWork)

	var schoolName string
	require.NoError(t, db.QueryRow(`SELECT school_name FROM school_profile WHERE id = 1`).Scan(&schoolName))
	assert.NotEmpty(t, schoolName)

	// 7. Re-run BackfillIAMAndBukuInduk directly after user customizations -> must remain strictly idempotent!
	_, err = db.Exec(`UPDATE student_guardians SET relationship = 'ayah_kandung' WHERE student_id = 1`)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE school_work_days SET arrival_start = '06:30' WHERE day_of_week = 6`)
	require.NoError(t, err)

	require.NoError(t, BackfillIAMAndBukuInduk(ctx, db, shared.DialectSQLite))
	require.NoError(t, BackfillIAMAndBukuInduk(ctx, db, shared.DialectSQLite))

	var gCountAfter, sgCountAfter int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM guardians`).Scan(&gCountAfter))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM student_guardians`).Scan(&sgCountAfter))
	assert.Equal(t, 2, gCountAfter)
	assert.Equal(t, 3, sgCountAfter)

	var satArrAfter string
	require.NoError(t, db.QueryRow(`SELECT arrival_start FROM school_work_days WHERE day_of_week = 6`).Scan(&satArrAfter))
	assert.Equal(t, "06:30", satArrAfter, "re-running backfill must not overwrite customized school_work_days")
}
