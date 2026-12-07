package database

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/shared"
)

// legacyV1StudentPortalDDL mirrors the pre-versioned baseline DDL created by
// repository.RunMigrations, so the test exercises the real upgrade path where
// point_rules / point_claims / announcements already exist.
var legacyV1StudentPortalDDL = []string{
	`CREATE TABLE IF NOT EXISTS announcements (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT,
		message TEXT,
		audio_file TEXT,
		scheduled_at DATETIME,
		played_at DATETIME,
		status TEXT,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE TABLE IF NOT EXISTS point_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		category TEXT,
		name TEXT,
		points INTEGER,
		description TEXT
	)`,
	`CREATE TABLE IF NOT EXISTS point_claims (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		student_id INTEGER NOT NULL,
		rule_id INTEGER NOT NULL,
		description TEXT,
		evidence TEXT,
		status TEXT DEFAULT 'pending',
		submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		reviewed_at DATETIME,
		reviewed_by INTEGER,
		FOREIGN KEY(student_id) REFERENCES students(id),
		FOREIGN KEY(rule_id) REFERENCES point_rules(id)
	)`,
}

func TestMigration006_StudentPortal_SQLite(t *testing.T) {
	db := openMemorySQLite(t)
	seedBaselineV1AcademicAndSarprasTables(t, db)

	for _, stmt := range legacyV1StudentPortalDDL {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	// Legacy rows must survive the migration untouched.
	_, err := db.Exec(`INSERT INTO students (id, rfid_uid, nis, name, status) VALUES (1, 'RFID-E8', '31001', 'Siswa Legacy', 'active')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO staff (id, rfid_uid, nip, name, role) VALUES (1, 'STAFF-E8', '198001', 'Pak Budi', 'Guru')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO point_rules (id, category, name, points, description) VALUES (1, 'Prestasi', 'Juara 1 Lomba', 50, 'Lomba')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO point_claims (student_id, rule_id, description, status) VALUES (1, 1, 'Olimpiade', 'pending')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO announcements (id, title, message, created_at) VALUES (1, 'Pengumuman Lama', 'Isi', '2026-11-01 08:00:00')`)
	require.NoError(t, err)

	ctx := context.Background()
	res1, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, res1.Applied, "006_v3_student_portal")

	// Re-run must be idempotent (checksum integrity + skipped).
	res2, err := RunDefaultMigrations(ctx, db)
	require.NoError(t, err)
	assert.Empty(t, res2.Applied)
	assert.Contains(t, res2.Skipped, "006_v3_student_portal")

	for _, tbl := range []string{"point_rules", "point_claims", "student_announcement_reads", "student_broadcast_reads"} {
		ok, err := shared.TableExists(ctx, db, shared.DialectSQLite, tbl)
		require.NoError(t, err)
		assert.True(t, ok, "expected table %s to exist", tbl)
	}

	var ruleCount, claimCount, announceCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM point_rules`).Scan(&ruleCount))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM point_claims WHERE student_id = 1 AND rule_id = 1`).Scan(&claimCount))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM announcements`).Scan(&announceCount))
	assert.Equal(t, 1, ruleCount, "legacy point_rules rows must be preserved")
	assert.Equal(t, 1, claimCount, "legacy point_claims rows must be preserved")
	assert.Equal(t, 1, announceCount, "legacy announcements rows must be preserved")

	// Read receipts enforce PK + FK with foreign_keys = ON.
	_, err = db.Exec(`INSERT INTO student_announcement_reads (student_id, announcement_id) VALUES (1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO student_announcement_reads (student_id, announcement_id) VALUES (1, 1)`)
	assert.Error(t, err, "duplicate read receipt must violate the composite primary key")
	_, err = db.Exec(`INSERT INTO student_announcement_reads (student_id, announcement_id) VALUES (1, 999)`)
	assert.Error(t, err, "receipt for unknown announcement must violate the foreign key")
	_, err = db.Exec(`INSERT INTO student_broadcast_reads (student_id, campaign_id) VALUES (1, 999)`)
	assert.Error(t, err, "receipt for unknown campaign must violate the foreign key")

	// Indexes are created on both engines' shared names.
	for _, idx := range []string{"idx_point_claims_student", "idx_point_claims_status", "idx_student_announcement_reads_student", "idx_student_broadcast_reads_student"} {
		var count int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&count))
		assert.Equal(t, 1, count, "expected index %s", idx)
	}
}

func TestMigration006_DualEngineDDL(t *testing.T) {
	mysql := strings.Join(buildMigration006DDL(shared.DialectMySQL), "\n")
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS point_rules",
		"CREATE TABLE IF NOT EXISTS point_claims",
		"CREATE TABLE IF NOT EXISTS student_announcement_reads",
		"CREATE TABLE IF NOT EXISTS student_broadcast_reads",
		"PRIMARY KEY (student_id, announcement_id)",
		"PRIMARY KEY (student_id, campaign_id)",
		"ENGINE=InnoDB",
	} {
		assert.Contains(t, mysql, fragment)
	}
	assert.NotContains(t, mysql, "AUTOINCREMENT", "MySQL DDL must never use SQLite AUTOINCREMENT")
	assert.Contains(t, mysql, "AUTO_INCREMENT")

	sqlite := strings.Join(buildMigration006DDL(shared.DialectSQLite), "\n")
	assert.Contains(t, sqlite, "INTEGER PRIMARY KEY AUTOINCREMENT")
	assert.NotContains(t, sqlite, "AUTO_INCREMENT")
	assert.NotContains(t, sqlite, "ENGINE=")
}
