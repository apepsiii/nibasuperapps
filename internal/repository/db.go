package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"strings"

	_ "github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/database"
	"nibasuperapps/internal/modules/shared"
)

var dbDriver string

func InitDB() *sql.DB {
	cfg := config.GetDBConfig()
	dbDriver = cfg.Driver

	var dsn string
	var driverName string

	if cfg.Driver == "mysql" {
		driverName = "mysql"
		dsn = cfg.GetDSN()
		log.Printf("Connecting to MySQL: %s:%s/%s", cfg.Host, cfg.Port, cfg.Name)
	} else {
		driverName = "sqlite"
		dsn = cfg.Path
		if dsn != ":memory:" && !strings.Contains(dsn, "_pragma") {
			separator := "?"
			if strings.Contains(dsn, "?") {
				separator = "&"
			}
			dsn += separator + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)"
		}
		log.Printf("Connecting to SQLite: %s", cfg.Path)
	}

	db, err := sql.Open(driverName, dsn)
	if err != nil {
		log.Fatal("Gagal membuka database:", err)
	}

	if cfg.Driver == "mysql" {
		db.SetMaxOpenConns(25)
		db.SetMaxIdleConns(5)
	} else {
		db.Exec("PRAGMA busy_timeout = 5000;")
		db.Exec("PRAGMA foreign_keys = ON;")
		if cfg.Path != ":memory:" {
			db.Exec("PRAGMA journal_mode = WAL;")
			db.Exec("PRAGMA synchronous = NORMAL;")
		}
		db.SetMaxOpenConns(10)
		db.SetMaxIdleConns(5)
	}

	if err := db.Ping(); err != nil {
		log.Fatal("Gagal ping database:", err)
	}

	RunMigrations(db)

	// Ensure empty string rfid_uid is converted to NULL so UNIQUE constraints allow multiple records without RFID
	_, _ = db.Exec("UPDATE staff SET rfid_uid = NULL WHERE rfid_uid = ''")
	_, _ = db.Exec("UPDATE students SET rfid_uid = NULL WHERE rfid_uid = ''")

	SeedDefaultData(db)
	SeedPointRules(db)
	SeedEnglishBadges(db)
	SeedAttendanceInsights(db)
	SeedAssetData(db)
	SeedDualTrackPointRules(db)

	// Run audit trail migration
	if err := MigrationAuditTrail(db); err != nil {
		log.Printf("Warning: Audit trail migration failed: %v", err)
	} else {
		log.Println("✅ Audit trail migration completed successfully")
	}

	// Run semester scores migration
	if err := MigrationSemesterScores(db); err != nil {
		log.Printf("Warning: Semester scores migration failed: %v", err)
	} else {
		log.Println("✅ Semester scores migration completed successfully")
	}

	// Run versioned v2 migrations (schema_migrations)
	if err := RunVersionedMigrations(db); err != nil {
		log.Fatalf("Gagal menjalankan versioned migrations v2: %v", err)
	}
	log.Println("✅ Versioned schema_migrations runner completed successfully")

	return db
}

// RunVersionedMigrations runs idempotent v2 schema_migrations on top of the baseline schema.
func RunVersionedMigrations(db *sql.DB) error {
	_, err := database.RunDefaultMigrations(context.Background(), db)
	return err
}

func SeedPointRules(db *sql.DB) {
	var count int
	db.QueryRow("SELECT COUNT(*) FROM point_rules").Scan(&count)
	if count > 0 {
		return
	}

	rules := []struct {
		code, category, name, description, tier string
		points                                  int
	}{
		// A.1.1 Ibadah Shalat
		{"A.1.1.1", "A.1 - Keagamaan", "Shalat Dhuhur/Ashar insidental (diawasi)", "Melaksanakan shalat fardhu Dhuhur/Ashar di sekolah (insidental/diawasi)", "Dasar", 5},
		{"A.1.1.2", "A.1 - Keagamaan", "Shalat Dhuhur & Ashar rutin di sekolah", "Melaksanakan shalat fardhu Dhuhur & Ashar rutin di sekolah", "Pembiasaan", 10},
		{"A.1.1.3", "A.1 - Keagamaan", "Shalat 5 waktu (laporan mandiri)", "Melaksanakan shalat fardhu 5 waktu (laporan mandiri/buku mutaba'ah)", "Konsistensi", 15},
		{"A.1.1.4", "A.1 - Keagamaan", "Shalat 5 waktu tepat waktu", "Melaksanakan shalat fardhu 5 waktu selalu tepat waktu", "Disiplin", 20},
		{"A.1.1.5", "A.1 - Keagamaan", "Shalat 5 waktu berjamaah di masjid", "Melaksanakan shalat fardhu 5 waktu secara berjamaah di masjid/mushola", "Komunitas", 30},
		{"A.1.1.6", "A.1 - Keagamaan", "Shalat Dhuha insidental", "Melaksanakan Shalat Dhuha (insidental di sekolah)", "Dasar Sunnah", 10},
		{"A.1.1.7", "A.1 - Keagamaan", "Shalat Dhuha rutin", "Melaksanakan Shalat Dhuha rutin setiap hari sebelum KBM", "Istiqomah", 25},
		{"A.1.1.8", "A.1 - Keagamaan", "Shalat Tahajud", "Melaksanakan Shalat Tahajud (minimal 1-2 kali seminggu)", "Kesadaran", 30},
		{"A.1.1.9", "A.1 - Keagamaan", "Shalat Rawatib", "Melaksanakan Shalat Rawatib (Qobliyah/Ba'diyah) menyertai shalat wajib", "Pendalaman", 35},
		{"A.1.1.10", "A.1 - Keagamaan", "Muadzin shalat berjamaah", "Menjadi Muadzin untuk shalat berjamaah di sekolah", "Keberanian", 40},
		{"A.1.1.11", "A.1 - Keagamaan", "Imam shalat fardhu", "Menjadi Imam shalat fardhu di lingkungan sekolah/keluarga", "Kepemimpinan", 50},

		// A.1.2 Interaksi dengan Al-Qur'an
		{"A.1.2.1", "A.1 - Keagamaan", "Bisa membaca Al-Qur'an (Iqro)", "Mampu membaca Al-Qur'an (lulus Iqro/dasar)", "Dasar", 10},
		{"A.1.2.2", "A.1 - Keagamaan", "Baca Al-Qur'an tartil", "Membaca Al-Qur'an dengan tartil dan tajwid yang benar", "Kompetensi", 20},
		{"A.1.2.3", "A.1 - Keagamaan", "Tilawah 1 lembar/hari", "Rutin tilawah Al-Qur'an minimal 1 lembar per hari", "Pembiasaan", 25},
		{"A.1.2.4", "A.1 - Keagamaan", "One Day One Juz (ODOJ)", "Rutin tilawah Al-Qur'an One Day One Juz (ODOJ)", "Istiqomah", 40},
		{"A.1.2.5", "A.1 - Keagamaan", "Hafal surat pendek", "Hafal surat-surat pendek (Juz 30/Amma) minimal 10 surat", "Dasar Hafalan", 20},
		{"A.1.2.6", "A.1 - Keagamaan", "Hafal penuh Juz 30", "Hafal penuh Juz 30 (Juz Amma)", "Menengah", 40},
		{"A.1.2.7", "A.1 - Keagamaan", "Hafal 1-3 Juz di luar Juz 30", "Hafal 1-3 Juz Al-Qur'an (di luar Juz 30)", "Prestasi", 60},
		{"A.1.2.8", "A.1 - Keagamaan", "Hafal 5 Juz atau lebih", "Hafal 5 Juz Al-Qur'an atau lebih", "Visi Masa Depan", 80},
		{"A.1.2.9", "A.1 - Keagamaan", "Tutor Al-Qur'an sebaya", "Menjadi pembimbing/tutor sebaya membaca Al-Qur'an di sekolah", "Kepemimpinan", 50},

		// A.1.3 Puasa, Syiar, Kepemimpinan
		{"A.1.3.1", "A.1 - Keagamaan", "Puasa Ramadhan penuh", "Melaksanakan Puasa Ramadhan sebulan penuh", "Wajib", 20},
		{"A.1.3.2", "A.1 - Keagamaan", "Puasa Sunnah", "Melaksanakan Puasa Sunnah (Senin-Kamis atau Ayyamul Bidh)", "Kesadaran", 35},
		{"A.1.3.3", "A.1 - Keagamaan", "Ikut kajian rohis rutin", "Mengikuti kajian keislaman/rohis rutin di sekolah", "Partisipasi", 15},
		{"A.1.3.4", "A.1 - Keagamaan", "Kajian di luar sekolah", "Mengikuti kajian keislaman di luar sekolah (masjid raya/majelis taklim)", "Proaktif", 25},
		{"A.1.3.5", "A.1 - Keagamaan", "Panitia PHBI", "Aktif sebagai panitia Peringatan Hari Besar Islam (PHBI) di sekolah", "Tangkas/Sosial", 40},
		{"A.1.3.6", "A.1 - Keagamaan", "Kultum di sekolah", "Memberikan Kultum (Kuliah Tujuh Menit) di sekolah", "Komunikasi", 50},
		{"A.1.3.7", "A.1 - Keagamaan", "Ketua DKM/ROHIS", "Menjadi ketua DKM Sekolah / Ketua Rohis", "Kepemimpinan", 70},
		{"A.1.3.8", "A.1 - Keagamaan", "Lomba MTQ/Ceramah tingkat Kota", "Mewakili sekolah lomba MTQ/Ceramah/Nasyid tingkat Kota", "Kompetitif", 60},
		{"A.1.3.9", "A.1 - Keagamaan", "Juara MTQ/Ceramah Provinsi/Nasional", "Juara MTQ/Ceramah/Kaligrafi tingkat Provinsi/Nasional", "Visi Nasional", 100},

		// A.2 Sosial & Nasionalisme
		{"A.2.1", "A.2 - Sosial", "Upacara Bendera tepat waktu", "Hadir tepat waktu dan tertib mengikuti Upacara Bendera", "Nasionalisme Dasar", 10},
		{"A.2.2", "A.2 - Sosial", "Piket kelas bertanggung jawab", "Melaksanakan piket kelas dengan penuh tanggung jawab tanpa ditegur", "Disiplin", 15},
		{"A.2.3", "A.2 - Sosial", "Menjenguk teman/guru sakit", "Menjenguk/membantu teman atau guru yang sedang sakit/musibah", "Empati/Sosial", 20},
		{"A.2.4", "A.2 - Sosial", "Jaga fasilitas sekolah", "Aktif menjaga fasilitas sekolah (tidak membuang sampah sembarangan)", "Karakter", 25},
		{"A.2.5", "A.2 - Sosial", "Pettugas Upacara Bendera", "Menjadi petugas Upacara Bendera (Pengibar, Pembaca UUD, Dirijen)", "Keberanian", 35},
		{"A.2.6", "A.2 - Sosial", "Inisiator donasi/bantuan", "Menginisiasi penggalangan dana/donasi untuk bencana/sosial", "Inisiatif/Pemimpin", 50},
		{"A.2.7", "A.2 - Sosial", "Pengurus OSIS/MPK", "Menjadi Pengurus OSIS, MPK, atau Komandan Paskibra/PMR", "Kepemimpinan", 60},
		{"A.2.8", "A.2 - Sosial", "Paskibraka/Duta Pemuda Kota", "Mewakili sekolah dalam ajang Paskibraka/Duta Pemuda tingkat Kota", "Prestasi Kota", 75},
		{"A.2.9", "A.2 - Sosial", "Paskibraka/Duta Pemuda Provinsi/Nasional", "Terpilih sebagai Paskibraka/Duta Pemuda tingkat Provinsi/Nasional", "Visi Nasional", 100},

		// A.3 Kewirausahaan
		{"A.3.1", "A.3 - Kewirausahaan", "Baca literatur bisnis", "Aktif berdiskusi dan membaca literatur/buku bisnis (di luar modul wajib)", "Minat Belajar", 10},
		{"A.3.2", "A.3 - Kewirausahaan", "Susun Business Model Canvas", "Mampu menyusun Business Model Canvas (BMC) untuk ide usaha", "Cerdas/Kreatif", 25},
		{"A.3.3", "A.3 - Kewirausahaan", "Berjualan di sekolah", "Berani berjualan/menawarkan produk secara langsung di lingkungan sekolah", "Tangkas/Mental", 35},
		{"A.3.4", "A.3 - Kewirausahaan", "Gunakan media sosial untuk jualan", "Memanfaatkan media sosial/e-commerce secara aktif untuk berjualan", "Inovatif", 40},
		{"A.3.5", "A.3 - Kewirausahaan", "hasilkan omzet konsisten", "Menghasilkan omzet dari usaha mandiri secara konsisten (laporan bulanan)", "Praktisi Bisnis", 50},
		{"A.3.6", "A.3 - Kewirausahaan", "Kolaborasi bisnis proyek", "Menginisiasi kolaborasi bisnis/proyek dengan teman lintas kelas/jurusan", "Kolaboratif", 60},
		{"A.3.7", "A.3 - Kewirausahaan", "Produk diliput media", "Produk/jasanya diliput media atau diakui oleh pihak eksternal/industri", "Validasi Pasar", 70},
		{"A.3.8", "A.3 - Kewirausahaan", "Lomba Business Plan Kota", "Mewakili sekolah lomba Business Plan/Inovasi Bisnis tingkat Kota", "Kompetitif", 75},
		{"A.3.9", "A.3 - Kewirausahaan", "Juara Bisnis/Nasional atau punya IUMK", "Juara 1,2,3 kompetisi wirausaha tingkat Nasional / Memiliki IUMK", "Visi Masa Depan", 100},

		// A.4 Akademik & Bahasa
		{"A.4.1", "A.4 - Akademik", "Kehadiran kelas 100%", "Tingkat kehadiran kelas 100% dalam satu semester", "Disiplin", 20},
		{"A.4.2", "A.4 - Akademik", "Aktif di kelas", "Aktif bertanya, menjawab, dan berdiskusi di kelas", "Tangkas/Cerdas", 25},
		{"A.4.3", "A.4 - Akademik", "Peringkat 10 besar", "Masuk peringkat 10 besar paralel di angkatan", "Konsistensi", 40},
		{"A.4.4", "A.4 - Akademik", "Presentasi Bahasa Inggris", "Berani presentasi menggunakan Bahasa Inggris/Asing di depan kelas", "Visi Global", 45},
		{"A.4.5", "A.4 - Akademik", "Sertifikasi keahlian", "Lulus sertifikasi keahlian komputer/akuntansi/bahasa (TOEFL/TOEIC)", "Kompetensi Ekstra", 60},
		{"A.4.6", "A.4 - Akademik", "Juara Kelas/Umum", "Juara 1 Kelas atau Juara Umum Angkatan", "Prestasi Puncak", 70},
		{"A.4.7", "A.4 - Akademik", "Lomba Akademik Kota", "Mengikuti Olympiade Siswa/LKS tingkat Kota/Kabupaten", "Kompetitif", 65},
		{"A.4.8", "A.4 - Akademik", "Juara LKS/Olympiade Nasional", "Meraih Medali/Juara LKS/Olympiade Akademik tingkat Nasional", "Visi Nasional", 100},

		// A.5 Kesehatan, Bakat, Seni & Olahraga
		{"A.5.1", "A.5 - Ekstrakurikuler", "Senam/olahraga antusias", "Rutin mengikuti senam/olahraga bersama dengan antusias", "Sehat/Bahagia", 10},
		{"A.5.2", "A.5 - Ekstrakurikuler", "Sikap 5S (Senyum, Salam, Sopan, Santun, Steril)", "Menunjukkan sikap ceria, ramah (5S) dan membawa energi positif di sekolah", "Bahagia/Karakter", 20},
		{"A.5.3", "A.5 - Ekstrakurikuler", "Aktif ekskul", "Terdaftar dan aktif minimal dalam 1 kegiatan Ekstrakurikuler", "Eksplorasi Diri", 25},
		{"A.5.4", "A.5 - Ekstrakurikuler", "Ciptakan karya seni", "Menciptakan karya seni (lukisan, puisi, musik, desain) yang dipublikasikan", "Kreatif/Inovatif", 40},
		{"A.5.5", "A.5 - Ekstrakurikuler", "Kelola akun publikasi", "Mengelola akun publikasi/jurnalistik/kreatif sekolah dengan baik", "Inovatif", 50},
		{"A.5.6", "A.5 - Ekstrakurikuler", "Kapten tim olahraga/seni", "Menjadi anggota inti/kapten tim olahraga atau kesenian sekolah", "Kepemimpinan Tim", 60},
		{"A.5.7", "A.5 - Ekstrakurikuler", "Juara O2SN/FLS2N Kota", "Juara kompetisi olahraga/seni (O2SN/FLS2N) tingkat Kota", "Kompetitif", 75},
		{"A.5.8", "A.5 - Ekstrakurikuler", "Juara O2SN/FLS2N Nasional", "Juara kompetisi olahraga/seni tingkat Provinsi/Nasional", "Visi Nasional", 100},
	}

	for _, r := range rules {
		// point_rules table schema: (id, category, name, points, description).
		// The rule code/tier are kept in the struct for reference only and are
		// folded into the description so the seed still carries that context.
		fullDesc := r.description
		if r.code != "" || r.tier != "" {
			fullDesc = fmt.Sprintf("[%s | %s] %s", r.code, r.tier, r.description)
		}
		if config.IsMySQL() {
			db.Exec(`INSERT IGNORE INTO point_rules (category, name, points, description) VALUES (?, ?, ?, ?)`,
				r.category, r.name, r.points, fullDesc)
		} else {
			db.Exec(`INSERT OR IGNORE INTO point_rules (category, name, points, description) VALUES (?, ?, ?, ?)`,
				r.category, r.name, r.points, fullDesc)
		}
	}
}

func RunMigrations(db *sql.DB) {
	if config.IsMySQL() {
		runMySQLMigrations(db)
	} else {
		runSQLiteMigrations(db)
	}
	SeedAdminRoles(db)
	EnsureDeviceToken(db)
}

// EnsureDeviceToken guarantees a device_token row exists. Fresh installs get a
// random token; existing installs keep whatever an operator configured.
func EnsureDeviceToken(db *sql.DB) {
	if db == nil {
		return
	}
	var existing string
	err := db.QueryRow(
		"SELECT setting_value FROM attendance_settings WHERE setting_key = 'device_token'",
	).Scan(&existing)
	if err == nil && existing != "" {
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return
	}
	token := hex.EncodeToString(b)
	_, _ = db.Exec(
		"INSERT OR REPLACE INTO attendance_settings (setting_key, setting_value) VALUES ('device_token', ?)",
		token,
	)
	log.Printf("Generated new device_token for IoT/kiosk endpoints. Retrieve it from Admin → Pengaturan.")
}

// SeedAdminRoles ensures the configured admin account always has an explicit
// role row. Without it, role-based authorization cannot be evaluated and every
// privileged action would be denied.
func SeedAdminRoles(db *sql.DB) {
	username := config.GetAuth().AdminUser
	if username == "" {
		return
	}
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM admin_roles WHERE username = ?", username).Scan(&count)
	if err != nil || count > 0 {
		return
	}
	if config.IsMySQL() {
		_, _ = db.Exec("INSERT IGNORE INTO admin_roles (username, role, is_active) VALUES (?, 'superadmin', 1)", username)
	} else {
		_, _ = db.Exec("INSERT OR IGNORE INTO admin_roles (username, role, is_active) VALUES (?, 'superadmin', 1)", username)
	}
}

func runSQLiteMigrations(db *sql.DB) {
	// === Core schema: create all tables IF NOT EXISTS ===
	// This runs on every startup and is idempotent. Schema matches the
	// production DB so a fresh deployment bootstraps correctly.
	schema := []string{
		`CREATE TABLE IF NOT EXISTS schedules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			time TEXT,
			label TEXT,
			audio_file TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS audio_files (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			file_name TEXT,
			display_name TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS majors (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS classes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT,
			major_id INTEGER,
			wa_group_id TEXT DEFAULT ''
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
		`CREATE TABLE IF NOT EXISTS staff_faces (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			staff_id INTEGER NOT NULL UNIQUE,
			descriptor TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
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
		`CREATE TABLE IF NOT EXISTS attendance_settings (
			setting_key TEXT PRIMARY KEY,
			setting_value TEXT,
			point_claim_enabled TEXT DEFAULT 'true'
		)`,
		`CREATE TABLE IF NOT EXISTS prayer_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER,
			rfid_uid TEXT,
			name TEXT,
			class_name TEXT,
			prayer_type TEXT,
			timestamp DATETIME,
			date DATE,
			status TEXT DEFAULT 'Hadir',
			recorded_by TEXT DEFAULT 'RFID'
		)`,
		`CREATE TABLE IF NOT EXISTS student_sessions (
			token TEXT PRIMARY KEY,
			student_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_student_sessions_expires ON student_sessions(expires_at)`,
		`CREATE TABLE IF NOT EXISTS parent_sessions (
			token TEXT PRIMARY KEY,
			parent_phone TEXT NOT NULL,
			parent_name TEXT DEFAULT '',
			student_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_parent_sessions_expires ON parent_sessions(expires_at)`,
		`CREATE TABLE IF NOT EXISTS magic_login_tokens (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			token TEXT NOT NULL UNIQUE,
			request_code TEXT NOT NULL UNIQUE,
			phone TEXT DEFAULT '',
			user_type TEXT DEFAULT '',
			user_id INTEGER DEFAULT 0,
			status TEXT DEFAULT 'pending',
			session_token TEXT DEFAULT '',
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_magic_tokens_code ON magic_login_tokens(request_code)`,
		`CREATE INDEX IF NOT EXISTS idx_magic_tokens_token ON magic_login_tokens(token)`,
		`CREATE TABLE IF NOT EXISTS operator_sessions (
			token TEXT PRIMARY KEY,
			operator_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (operator_id) REFERENCES operators(id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_operator_sessions_expires ON operator_sessions(expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_attendance_logs_student_date ON attendance_logs(student_id, date)`,
		`CREATE INDEX IF NOT EXISTS idx_attendance_logs_date ON attendance_logs(date)`,
		`CREATE INDEX IF NOT EXISTS idx_attendance_logs_rfid ON attendance_logs(rfid_uid)`,
		`CREATE INDEX IF NOT EXISTS idx_students_class_id ON students(class_id)`,
		`CREATE TABLE IF NOT EXISTS whatsapp_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			target TEXT,
			message TEXT,
			status TEXT,
			response TEXT,
			timestamp DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS student_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER,
			rule_id INTEGER,
			reward_id INTEGER,
			points_change INTEGER,
			description TEXT,
			timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS devices (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT,
			ip_address TEXT,
			status TEXT,
			last_sync TEXT
		)`,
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
		`CREATE TABLE IF NOT EXISTS holidays (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			date TEXT NOT NULL,
			name TEXT NOT NULL,
			type TEXT,
			description TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS school_settings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			setting_key TEXT UNIQUE NOT NULL,
			setting_value TEXT
		)`,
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
		`CREATE TABLE IF NOT EXISTS admin_roles (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			role TEXT NOT NULL DEFAULT 'operator',
			is_active BOOLEAN DEFAULT 1,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS running_texts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			content TEXT,
			is_active BOOLEAN DEFAULT 1
		)`,
		`CREATE TABLE IF NOT EXISTS signage_media (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			filename TEXT,
			file_type TEXT,
			duration INTEGER DEFAULT 10,
			is_active BOOLEAN DEFAULT 1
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
		`CREATE TABLE IF NOT EXISTS point_rewards (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT,
			points_cost INTEGER,
			stock INTEGER,
			description TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_insights (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			category TEXT NOT NULL,
			message TEXT NOT NULL,
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS english_quests (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			date TEXT NOT NULL UNIQUE,
			title TEXT NOT NULL,
			description TEXT,
			quest_type TEXT NOT NULL DEFAULT 'written',
			topic TEXT DEFAULT '',
			vocabulary_words TEXT DEFAULT '',
			quiz_question TEXT DEFAULT '',
			quiz_choices TEXT DEFAULT '',
			quiz_answer TEXT DEFAULT '',
			xp_reward INTEGER DEFAULT 10,
			created_by TEXT DEFAULT 'admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS english_submissions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			quest_id INTEGER NOT NULL,
			quest_type TEXT NOT NULL,
			content TEXT DEFAULT '',
			audio_file TEXT DEFAULT '',
			vocab_words TEXT DEFAULT '',
			quiz_answer TEXT DEFAULT '',
			xp_earned INTEGER DEFAULT 0,
			status TEXT DEFAULT 'pending',
			feedback TEXT DEFAULT '',
			submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			reviewed_at DATETIME,
			reviewed_by TEXT DEFAULT '',
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(quest_id) REFERENCES english_quests(id)
		)`,
		`CREATE TABLE IF NOT EXISTS english_streaks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL UNIQUE,
			current_streak INTEGER DEFAULT 0,
			longest_streak INTEGER DEFAULT 0,
			total_xp INTEGER DEFAULT 0,
			last_submit_date TEXT DEFAULT '',
			FOREIGN KEY(student_id) REFERENCES students(id)
		)`,
		`CREATE TABLE IF NOT EXISTS english_badges (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			description TEXT,
			icon TEXT DEFAULT '🏅',
			condition_type TEXT NOT NULL,
			condition_value INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS english_student_badges (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			badge_id INTEGER NOT NULL,
			earned_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(student_id, badge_id),
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(badge_id) REFERENCES english_badges(id)
		)`,
		`CREATE TABLE IF NOT EXISTS ai_settings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			setting_key TEXT UNIQUE NOT NULL,
			setting_value TEXT,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		// === DUAL-TRACK POINT SYSTEM ===
		`CREATE TABLE IF NOT EXISTS achievement_rules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			category TEXT NOT NULL,
			category_code TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT,
			points INTEGER NOT NULL DEFAULT 0,
			min_points INTEGER DEFAULT 0,
			max_points INTEGER DEFAULT 0,
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS violation_rules (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			category TEXT NOT NULL,
			category_code TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT,
			points_1 INTEGER NOT NULL DEFAULT 0,
			points_2 INTEGER NOT NULL DEFAULT 0,
			points_3 INTEGER NOT NULL DEFAULT 0,
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS student_achievement_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			rule_id INTEGER,
			pending_id INTEGER,
			points INTEGER NOT NULL DEFAULT 0,
			description TEXT,
			recorded_by TEXT DEFAULT 'Admin',
			approved_by TEXT,
			approved_at DATETIME,
			academic_year TEXT,
			semester_id INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME,
			deleted_by TEXT,
			deletion_reason TEXT,
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(rule_id) REFERENCES achievement_rules(id)
		)`,
		`CREATE TABLE IF NOT EXISTS student_violation_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			rule_id INTEGER,
			occurrence INTEGER DEFAULT 1,
			points INTEGER NOT NULL DEFAULT 0,
			escalation_level INTEGER DEFAULT 1,
			description TEXT,
			recorded_by TEXT DEFAULT 'Admin',
			recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			academic_year TEXT,
			semester_id INTEGER DEFAULT 1,
			redemption_status TEXT DEFAULT 'none',
			redemption_points INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME,
			deleted_by TEXT,
			deletion_reason TEXT,
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(rule_id) REFERENCES violation_rules(id)
		)`,
		// === SARPRAS TABLES ===
		`CREATE TABLE IF NOT EXISTS asset_categories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			description TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS asset_funding_sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			description TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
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
		`CREATE TABLE IF NOT EXISTS assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			inventory_code TEXT NOT NULL UNIQUE,
			qr_code TEXT UNIQUE,
			category_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			specification TEXT,
			brand TEXT,
			serial_number TEXT,
			acquisition_year INTEGER,
			acquisition_date DATE,
			purchase_price REAL,
			funding_source_id INTEGER,
			location_id INTEGER,
			pic_staff_id INTEGER,
			condition TEXT DEFAULT 'good',
			quantity INTEGER DEFAULT 1,
			unit TEXT,
			notes TEXT,
			photo_url TEXT,
			is_borrowable INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME,
			created_by INTEGER,
			FOREIGN KEY (category_id) REFERENCES asset_categories(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (funding_source_id) REFERENCES asset_funding_sources(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_borrowings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			borrower_type TEXT NOT NULL,
			borrower_id INTEGER NOT NULL,
			purpose TEXT NOT NULL,
			borrow_date DATETIME NOT NULL,
			due_date DATETIME NOT NULL,
			return_date DATETIME,
			status TEXT DEFAULT 'pending',
			approved_by INTEGER,
			approved_at DATETIME,
			rejection_reason TEXT,
			return_condition TEXT,
			return_notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME,
			FOREIGN KEY (asset_id) REFERENCES assets(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_maintenance_tickets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ticket_number TEXT NOT NULL UNIQUE,
			asset_id INTEGER,
			location_id INTEGER,
			title TEXT NOT NULL,
			description TEXT NOT NULL,
			priority TEXT DEFAULT 'medium',
			status TEXT DEFAULT 'open',
			reported_by INTEGER NOT NULL,
			reported_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			assigned_to INTEGER,
			photo_urls TEXT,
			resolution_notes TEXT,
			resolved_at DATETIME,
			closed_at DATETIME,
			cost REAL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_movements (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			from_location_id INTEGER,
			to_location_id INTEGER NOT NULL,
			moved_by INTEGER NOT NULL,
			moved_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			reason TEXT,
			notes TEXT,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (from_location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (to_location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_disposals (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			disposal_date DATE NOT NULL,
			reason TEXT NOT NULL,
			description TEXT,
			book_value REAL,
			disposal_value REAL,
			approved_by INTEGER,
			approved_at DATETIME,
			document_url TEXT,
			created_by INTEGER NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (asset_id) REFERENCES assets(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_label_templates (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			paper_size TEXT DEFAULT 'A4',
			layout TEXT,
			include_logo INTEGER DEFAULT 1,
			include_school_name INTEGER DEFAULT 1,
			include_qr_code INTEGER DEFAULT 1,
			include_inventory_code INTEGER DEFAULT 1,
			include_asset_name INTEGER DEFAULT 1,
			include_funding_source INTEGER DEFAULT 1,
			qr_size INTEGER DEFAULT 50,
			font_size INTEGER DEFAULT 10,
			is_default INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS asset_stock_opname (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_name TEXT NOT NULL,
			start_date DATE NOT NULL,
			end_date DATE,
			status TEXT DEFAULT 'ongoing',
			created_by INTEGER NOT NULL,
			notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			completed_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS asset_stock_opname_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			opname_id INTEGER NOT NULL,
			asset_id INTEGER NOT NULL,
			expected_location_id INTEGER,
			actual_location_id INTEGER,
			expected_condition TEXT,
			actual_condition TEXT,
			status TEXT,
			scanned_by INTEGER,
			scanned_at DATETIME,
			notes TEXT,
			FOREIGN KEY (opname_id) REFERENCES asset_stock_opname(id),
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (expected_location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (actual_location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE IF NOT EXISTS subjects (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			major_id INTEGER,
			category TEXT DEFAULT 'muatan_kejuruan',
			banner_url TEXT DEFAULT '',
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS teacher_assignments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			staff_id INTEGER NOT NULL,
			subject_id INTEGER NOT NULL,
			class_id INTEGER NOT NULL,
			academic_year TEXT DEFAULT '2026/2027',
			semester INTEGER DEFAULT 1,
			banner_url TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			UNIQUE(staff_id, subject_id, class_id, academic_year, semester)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_ta_staff ON teacher_assignments(staff_id)`,
		`CREATE INDEX IF NOT EXISTS idx_ta_class ON teacher_assignments(class_id)`,
		`CREATE TABLE IF NOT EXISTS teacher_sessions (
			token TEXT PRIMARY KEY,
			staff_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_teacher_sessions_expires ON teacher_sessions(expires_at)`,
		`CREATE TABLE IF NOT EXISTS lms_meetings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			assignment_id INTEGER NOT NULL,
			meeting_order INTEGER NOT NULL,
			title TEXT NOT NULL,
			description TEXT DEFAULT '',
			meeting_date DATE NOT NULL,
			is_published INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lms_meetings_assignment ON lms_meetings(assignment_id)`,
		`CREATE TABLE IF NOT EXISTS academic_calendar_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			academic_year TEXT NOT NULL,
			semester INTEGER DEFAULT 1,
			title TEXT NOT NULL,
			category TEXT NOT NULL DEFAULT 'other',
			start_date DATE NOT NULL,
			end_date DATE NOT NULL,
			description TEXT DEFAULT '',
			color TEXT DEFAULT '#18181b',
			is_published INTEGER DEFAULT 1,
			created_by TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_academic_calendar_dates ON academic_calendar_events(start_date, end_date)`,
		`CREATE TABLE IF NOT EXISTS teacher_journals (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			assignment_id INTEGER NOT NULL,
			meeting_id INTEGER,
			journal_date DATE NOT NULL,
			meeting_order INTEGER DEFAULT 0,
			lesson_topic TEXT NOT NULL,
			learning_objectives TEXT DEFAULT '',
			teaching_method TEXT DEFAULT '',
			learning_media TEXT DEFAULT '',
			activities TEXT DEFAULT '',
			assessment TEXT DEFAULT '',
			student_issues TEXT DEFAULT '',
			follow_up TEXT DEFAULT '',
			attendance_summary TEXT DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'draft',
			rejection_reason TEXT DEFAULT '',
			submitted_at DATETIME,
			approved_by TEXT DEFAULT '',
			approved_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE SET NULL,
			UNIQUE(assignment_id, journal_date, meeting_order)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_teacher_journals_assignment_date ON teacher_journals(assignment_id, journal_date)`,
		`CREATE TABLE IF NOT EXISTS lms_attendances (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			meeting_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			status TEXT DEFAULT 'H',
			notes TEXT DEFAULT '',
			marked_by_staff_id INTEGER,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (marked_by_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE(meeting_id, student_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lms_attendances_meeting ON lms_attendances(meeting_id)`,
		`CREATE TABLE IF NOT EXISTS lms_materials (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			meeting_id INTEGER NOT NULL,
			title TEXT NOT NULL,
			type TEXT NOT NULL,
			content_url TEXT DEFAULT '',
			file_key TEXT DEFAULT '',
			file_size INTEGER DEFAULT 0,
			text_content TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_assignments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			meeting_id INTEGER NOT NULL,
			title TEXT NOT NULL,
			instructions TEXT DEFAULT '',
			allowed_type TEXT DEFAULT 'any',
			due_date DATETIME,
			max_points INTEGER DEFAULT 100,
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_submissions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			assignment_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			submission_type TEXT DEFAULT 'file',
			file_url TEXT DEFAULT '',
			file_key TEXT DEFAULT '',
			link_url TEXT DEFAULT '',
			text_content TEXT DEFAULT '',
			submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			is_late INTEGER DEFAULT 0,
			score REAL,
			feedback TEXT DEFAULT '',
			graded_by INTEGER,
			graded_at DATETIME,
			FOREIGN KEY (assignment_id) REFERENCES lms_assignments(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (graded_by) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE(assignment_id, student_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lms_submissions_assignment ON lms_submissions(assignment_id)`,
		`CREATE TABLE IF NOT EXISTS lms_quizzes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			meeting_id INTEGER NOT NULL,
			title TEXT NOT NULL,
			description TEXT DEFAULT '',
			time_limit_minutes INTEGER DEFAULT 30,
			passing_score REAL DEFAULT 75.0,
			shuffle_questions INTEGER DEFAULT 0,
			shuffle_options INTEGER DEFAULT 0,
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quiz_questions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			quiz_id INTEGER NOT NULL,
			question_text TEXT NOT NULL,
			question_image TEXT DEFAULT '',
			points INTEGER DEFAULT 10,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (quiz_id) REFERENCES lms_quizzes(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quiz_options (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			question_id INTEGER NOT NULL,
			option_text TEXT NOT NULL,
			is_correct INTEGER DEFAULT 0,
			FOREIGN KEY (question_id) REFERENCES lms_quiz_questions(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quiz_attempts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			quiz_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			completed_at DATETIME,
			score REAL DEFAULT 0,
			total_correct INTEGER DEFAULT 0,
			is_passed INTEGER DEFAULT 0,
			FOREIGN KEY (quiz_id) REFERENCES lms_quizzes(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE(quiz_id, student_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lms_quiz_attempts_quiz ON lms_quiz_attempts(quiz_id)`,
		`CREATE TABLE IF NOT EXISTS lms_discussions (id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL, author_type TEXT NOT NULL, author_id INTEGER NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'open', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS lms_discussion_comments (id INTEGER PRIMARY KEY AUTOINCREMENT, discussion_id INTEGER NOT NULL, parent_id INTEGER, author_type TEXT NOT NULL, author_id INTEGER NOT NULL, body TEXT NOT NULL, created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (discussion_id) REFERENCES lms_discussions(id) ON DELETE CASCADE, FOREIGN KEY (parent_id) REFERENCES lms_discussion_comments(id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS lms_discussion_reactions (id INTEGER PRIMARY KEY AUTOINCREMENT, discussion_id INTEGER, comment_id INTEGER, author_type TEXT NOT NULL, author_id INTEGER NOT NULL, reaction_type TEXT NOT NULL DEFAULT 'like', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (discussion_id) REFERENCES lms_discussions(id) ON DELETE CASCADE, FOREIGN KEY (comment_id) REFERENCES lms_discussion_comments(id) ON DELETE CASCADE, UNIQUE(discussion_id, comment_id, author_type, author_id, reaction_type))`,
		`CREATE INDEX IF NOT EXISTS idx_lms_discussions_meeting ON lms_discussions(meeting_id, status)`,
		`CREATE TABLE IF NOT EXISTS notifications (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			recipient_type TEXT NOT NULL DEFAULT 'student',
			recipient_id INTEGER NOT NULL,
			title TEXT NOT NULL,
			message TEXT DEFAULT '',
			notif_type TEXT DEFAULT 'info',
			ref_id INTEGER DEFAULT 0,
			is_read INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_notifications_recipient ON notifications(recipient_type, recipient_id, is_read)`,
		`CREATE TABLE IF NOT EXISTS lms_question_bank (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			staff_id INTEGER NOT NULL,
			subject_id INTEGER,
			question_text TEXT NOT NULL,
			question_image TEXT DEFAULT '',
			points INTEGER DEFAULT 10,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS lms_question_bank_options (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			bank_question_id INTEGER NOT NULL,
			option_text TEXT NOT NULL,
			is_correct INTEGER DEFAULT 0,
			FOREIGN KEY (bank_question_id) REFERENCES lms_question_bank(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lms_question_bank_staff ON lms_question_bank(staff_id, subject_id)`,
		`CREATE TABLE IF NOT EXISTS student_leave_requests (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			leave_type TEXT NOT NULL DEFAULT 'Izin',
			start_date TEXT NOT NULL,
			end_date TEXT NOT NULL,
			reason TEXT NOT NULL,
			attachment_url TEXT DEFAULT '',
			attachment_key TEXT DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			admin_note TEXT DEFAULT '',
			reviewed_by TEXT DEFAULT '',
			reviewed_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_student_leave_requests_student ON student_leave_requests(student_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_student_leave_requests_status ON student_leave_requests(status, start_date)`,
		`CREATE TABLE IF NOT EXISTS class_timetables (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			assignment_id INTEGER NOT NULL,
			day_of_week INTEGER NOT NULL,
			start_time TEXT NOT NULL,
			end_time TEXT NOT NULL,
			room TEXT DEFAULT '',
			notes TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_class_timetables_assignment ON class_timetables(assignment_id, day_of_week)`,
		`CREATE INDEX IF NOT EXISTS idx_class_timetables_day_time ON class_timetables(day_of_week, start_time)`,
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
		`CREATE TABLE IF NOT EXISTS homeroom_teachers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			class_id INTEGER NOT NULL,
			staff_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			UNIQUE(class_id, academic_year, semester)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_homeroom_staff ON homeroom_teachers(staff_id, academic_year, semester)`,
		`CREATE TABLE IF NOT EXISTS student_enrollments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			class_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			status TEXT NOT NULL DEFAULT 'active',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			UNIQUE(student_id, academic_year, semester)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_enrollments_class_period ON student_enrollments(class_id, academic_year, semester)`,
		`CREATE TABLE IF NOT EXISTS grading_schemes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			subject_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			weight_lms INTEGER NOT NULL DEFAULT 40,
			weight_practice INTEGER NOT NULL DEFAULT 20,
			weight_sts INTEGER NOT NULL DEFAULT 20,
			weight_sas INTEGER NOT NULL DEFAULT 20,
			kktp REAL NOT NULL DEFAULT 75,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
			UNIQUE(subject_id, academic_year, semester)
		)`,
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
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE,
			UNIQUE(student_id, assignment_id)
		)`,
		`CREATE TABLE IF NOT EXISTS extracurriculars (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			coach_staff_id INTEGER,
			is_active INTEGER NOT NULL DEFAULT 1,
			FOREIGN KEY (coach_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS student_extracurriculars (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			extracurricular_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			predicate TEXT NOT NULL DEFAULT 'Baik',
			description TEXT DEFAULT '',
			FOREIGN KEY (extracurricular_id) REFERENCES extracurriculars(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE(extracurricular_id, student_id, academic_year, semester)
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
		`CREATE TABLE IF NOT EXISTS p5_student_assessments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			dimension_scores TEXT DEFAULT '{}',
			notes TEXT DEFAULT '',
			FOREIGN KEY (project_id) REFERENCES p5_projects(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE(project_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS report_cards (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			class_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			att_sakit INTEGER NOT NULL DEFAULT 0,
			att_izin INTEGER NOT NULL DEFAULT 0,
			att_alpa INTEGER NOT NULL DEFAULT 0,
			homeroom_note TEXT DEFAULT '',
			promotion_status TEXT DEFAULT '',
			status TEXT NOT NULL DEFAULT 'draft',
			published_at DATETIME,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			UNIQUE(student_id, academic_year, semester)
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
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (industry_id) REFERENCES pkl_industries(id) ON DELETE CASCADE,
			FOREIGN KEY (mentor_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE(student_id, academic_year)
		)`,
		`CREATE TABLE IF NOT EXISTS pkl_journals (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			placement_id INTEGER NOT NULL,
			journal_date TEXT NOT NULL,
			activity TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			mentor_note TEXT DEFAULT '',
			FOREIGN KEY (placement_id) REFERENCES pkl_placements(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS fee_types (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			default_amount REAL NOT NULL DEFAULT 0,
			is_monthly INTEGER NOT NULL DEFAULT 1,
			billing_cycle TEXT NOT NULL DEFAULT 'monthly',
			allow_partial INTEGER NOT NULL DEFAULT 0,
			min_installment REAL NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS fee_tariffs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			fee_type_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL,
			grade_level TEXT NOT NULL DEFAULT 'ALL',
			major_id INTEGER,
			amount REAL NOT NULL DEFAULT 0,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL,
			UNIQUE(fee_type_id, academic_year, grade_level, major_id)
		)`,
		`CREATE TABLE IF NOT EXISTS student_fee_discounts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			fee_type_id INTEGER NOT NULL,
			academic_year TEXT NOT NULL DEFAULT '',
			discount_type TEXT NOT NULL DEFAULT 'percent',
			discount_value REAL NOT NULL DEFAULT 0,
			reason TEXT DEFAULT '',
			is_active INTEGER NOT NULL DEFAULT 1,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS student_invoices (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			invoice_no TEXT DEFAULT '',
			student_id INTEGER NOT NULL,
			class_id INTEGER DEFAULT 0,
			academic_year TEXT NOT NULL DEFAULT '2026/2027',
			fee_type_id INTEGER NOT NULL,
			period TEXT NOT NULL,
			gross_amount REAL NOT NULL DEFAULT 0,
			discount_amount REAL NOT NULL DEFAULT 0,
			discount_reason TEXT DEFAULT '',
			amount REAL NOT NULL DEFAULT 0,
			paid_amount REAL NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'unpaid',
			due_date TEXT DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			UNIQUE(student_id, fee_type_id, academic_year, period)
		)`,
		`CREATE TABLE IF NOT EXISTS payment_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			receipt_no TEXT NOT NULL UNIQUE,
			student_id INTEGER NOT NULL,
			total_amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			note TEXT DEFAULT '',
			recorded_by TEXT DEFAULT 'Admin',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			voided_at DATETIME,
			void_reason TEXT DEFAULT '',
			voided_by TEXT DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS fee_payments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			transaction_id INTEGER DEFAULT 0,
			invoice_id INTEGER NOT NULL,
			installment_no INTEGER NOT NULL DEFAULT 1,
			amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by TEXT DEFAULT '',
			receipt_no TEXT NOT NULL,
			is_voided INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS student_savings_accounts (
			student_id INTEGER PRIMARY KEY,
			balance REAL NOT NULL DEFAULT 0,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS student_savings_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_no TEXT NOT NULL UNIQUE,
			student_id INTEGER NOT NULL,
			tx_type TEXT NOT NULL,
			amount REAL NOT NULL DEFAULT 0,
			balance_after REAL NOT NULL DEFAULT 0,
			note TEXT DEFAULT '',
			recorded_by TEXT DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS finance_journal_entries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tx_ref TEXT NOT NULL,
			entry_date TEXT NOT NULL,
			account_code TEXT NOT NULL,
			account_name TEXT NOT NULL,
			debit REAL NOT NULL DEFAULT 0,
			credit REAL NOT NULL DEFAULT 0,
			description TEXT DEFAULT '',
			created_by TEXT DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_fje_txref ON finance_journal_entries(tx_ref)`,
		`CREATE TABLE IF NOT EXISTS finance_activity_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor TEXT NOT NULL DEFAULT 'Admin',
			action TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			entity_id INTEGER DEFAULT 0,
			summary TEXT NOT NULL,
			details_json TEXT DEFAULT '{}',
			ip_address TEXT DEFAULT '',
			user_agent TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS finance_expenses (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			expense_no TEXT NOT NULL UNIQUE,
			category TEXT NOT NULL,
			amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			description TEXT DEFAULT '',
			expense_date TEXT NOT NULL,
			recorded_by TEXT DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS ppdb_periods (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			academic_year TEXT NOT NULL,
			title TEXT NOT NULL,
			is_active INTEGER NOT NULL DEFAULT 1,
			start_date TEXT DEFAULT '',
			end_date TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS ppdb_applicants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			period_id INTEGER NOT NULL,
			reg_number TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			nisn TEXT DEFAULT '',
			phone TEXT DEFAULT '',
			origin_school TEXT DEFAULT '',
			major_id INTEGER NOT NULL,
			attachment_url TEXT DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			converted_student_id INTEGER,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (period_id) REFERENCES ppdb_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS exam_periods (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			academic_year TEXT NOT NULL,
			semester INTEGER NOT NULL DEFAULT 1,
			title TEXT NOT NULL,
			exam_type TEXT NOT NULL DEFAULT 'SAS',
			start_date TEXT DEFAULT '',
			end_date TEXT DEFAULT '',
			is_active INTEGER NOT NULL DEFAULT 1,
			require_finance_clear INTEGER NOT NULL DEFAULT 1,
			max_unpaid_amount REAL NOT NULL DEFAULT 0,
			require_grade_clear INTEGER NOT NULL DEFAULT 1,
			min_task_completion_pct REAL NOT NULL DEFAULT 80
		)`,
		`CREATE TABLE IF NOT EXISTS exam_cards (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			exam_period_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			participant_number TEXT NOT NULL,
			room_name TEXT DEFAULT '',
			seat_number TEXT DEFAULT '',
			qr_token TEXT NOT NULL UNIQUE,
			issued_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (exam_period_id) REFERENCES exam_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE(exam_period_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS exam_card_overrides (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			exam_period_id INTEGER NOT NULL,
			student_id INTEGER NOT NULL,
			bypass_finance INTEGER NOT NULL DEFAULT 0,
			bypass_grades INTEGER NOT NULL DEFAULT 0,
			reason TEXT DEFAULT '',
			approved_by TEXT DEFAULT '',
			expires_at TEXT DEFAULT '',
			FOREIGN KEY (exam_period_id) REFERENCES exam_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE(exam_period_id, student_id)
		)`,
	}
	for _, ddl := range schema {
		if _, err := db.Exec(ddl); err != nil {
			log.Printf("schema create warning: %v", err)
		}
	}

	// === Column additions for legacy DBs ===
	migrations := []struct {
		table  string
		column string
		alter  string
	}{
		{"attendance_logs", "method", "ALTER TABLE attendance_logs ADD COLUMN method TEXT DEFAULT 'RFID'"},
		{"attendance_logs", "note", "ALTER TABLE attendance_logs ADD COLUMN note TEXT DEFAULT ''"},
		{"attendance_logs", "student_id", "ALTER TABLE attendance_logs ADD COLUMN student_id INTEGER"},
		{"classes", "wa_group_id", "ALTER TABLE classes ADD COLUMN wa_group_id TEXT DEFAULT ''"},
		{"prayer_logs", "status", "ALTER TABLE prayer_logs ADD COLUMN status TEXT DEFAULT 'Hadir'"},
		{"prayer_logs", "student_id", "ALTER TABLE prayer_logs ADD COLUMN student_id INTEGER"},
		{"students", "parent_name", "ALTER TABLE students ADD COLUMN parent_name TEXT DEFAULT ''"},
		{"prayer_logs", "recorded_by", "ALTER TABLE prayer_logs ADD COLUMN recorded_by TEXT DEFAULT 'RFID'"},
		{"students", "birthday", "ALTER TABLE students ADD COLUMN birthday TEXT DEFAULT ''"},
		{"students", "status", "ALTER TABLE students ADD COLUMN status TEXT DEFAULT 'active'"},
		{"students", "nis_siswa", "ALTER TABLE students ADD COLUMN nis_siswa TEXT DEFAULT ''"},
		{"students", "password", "ALTER TABLE students ADD COLUMN password TEXT DEFAULT ''"},
		{"attendance_settings", "point_claim_enabled", "ALTER TABLE attendance_settings ADD COLUMN point_claim_enabled TEXT DEFAULT 'true'"},
		{"student_violation_points", "escalation_level", "ALTER TABLE student_violation_points ADD COLUMN escalation_level INTEGER DEFAULT 1"},
		{"student_violation_points", "semester_id", "ALTER TABLE student_violation_points ADD COLUMN semester_id INTEGER DEFAULT 1"},
		{"student_violation_points", "redemption_status", "ALTER TABLE student_violation_points ADD COLUMN redemption_status TEXT DEFAULT 'none'"},
		{"student_violation_points", "redemption_points", "ALTER TABLE student_violation_points ADD COLUMN redemption_points INTEGER DEFAULT 0"},
		{"student_violation_points", "recorded_at", "ALTER TABLE student_violation_points ADD COLUMN recorded_at DATETIME"},
		{"student_achievement_points", "pending_id", "ALTER TABLE student_achievement_points ADD COLUMN pending_id INTEGER"},
		{"student_achievement_points", "approved_by", "ALTER TABLE student_achievement_points ADD COLUMN approved_by TEXT"},
		{"student_achievement_points", "approved_at", "ALTER TABLE student_achievement_points ADD COLUMN approved_at DATETIME"},
		{"student_achievement_points", "semester_id", "ALTER TABLE student_achievement_points ADD COLUMN semester_id INTEGER DEFAULT 1"},
		{"student_violation_points", "deleted_at", "ALTER TABLE student_violation_points ADD COLUMN deleted_at DATETIME"},
		{"student_violation_points", "deleted_by", "ALTER TABLE student_violation_points ADD COLUMN deleted_by TEXT"},
		{"student_violation_points", "deletion_reason", "ALTER TABLE student_violation_points ADD COLUMN deletion_reason TEXT"},
		{"staff", "gender", "ALTER TABLE staff ADD COLUMN gender TEXT DEFAULT 'L'"},
		{"staff", "password", "ALTER TABLE staff ADD COLUMN password TEXT DEFAULT ''"},
		{"students", "phone", "ALTER TABLE students ADD COLUMN phone TEXT DEFAULT ''"},
		{"subjects", "banner_url", "ALTER TABLE subjects ADD COLUMN banner_url TEXT DEFAULT ''"},
		{"teacher_assignments", "banner_url", "ALTER TABLE teacher_assignments ADD COLUMN banner_url TEXT DEFAULT ''"},
		{"lms_quizzes", "shuffle_questions", "ALTER TABLE lms_quizzes ADD COLUMN shuffle_questions INTEGER DEFAULT 0"},
		{"lms_quizzes", "shuffle_options", "ALTER TABLE lms_quizzes ADD COLUMN shuffle_options INTEGER DEFAULT 0"},
		{"fee_types", "billing_cycle", "ALTER TABLE fee_types ADD COLUMN billing_cycle TEXT DEFAULT 'monthly'"},
		{"fee_types", "allow_partial", "ALTER TABLE fee_types ADD COLUMN allow_partial INTEGER DEFAULT 0"},
		{"fee_types", "min_installment", "ALTER TABLE fee_types ADD COLUMN min_installment REAL DEFAULT 0"},
		{"student_invoices", "invoice_no", "ALTER TABLE student_invoices ADD COLUMN invoice_no TEXT DEFAULT ''"},
		{"student_invoices", "class_id", "ALTER TABLE student_invoices ADD COLUMN class_id INTEGER DEFAULT 0"},
		{"student_invoices", "academic_year", "ALTER TABLE student_invoices ADD COLUMN academic_year TEXT DEFAULT '2026/2027'"},
		{"student_invoices", "gross_amount", "ALTER TABLE student_invoices ADD COLUMN gross_amount REAL DEFAULT 0"},
		{"student_invoices", "discount_amount", "ALTER TABLE student_invoices ADD COLUMN discount_amount REAL DEFAULT 0"},
		{"student_invoices", "discount_reason", "ALTER TABLE student_invoices ADD COLUMN discount_reason TEXT DEFAULT ''"},
		{"fee_payments", "transaction_id", "ALTER TABLE fee_payments ADD COLUMN transaction_id INTEGER DEFAULT 0"},
		{"fee_payments", "installment_no", "ALTER TABLE fee_payments ADD COLUMN installment_no INTEGER DEFAULT 1"},
		{"fee_payments", "is_voided", "ALTER TABLE fee_payments ADD COLUMN is_voided INTEGER DEFAULT 0"},
	}

	for _, m := range migrations {
		var colCount int
		db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('" + m.table + "') WHERE name='" + m.column + "'").Scan(&colCount)
		if colCount == 0 {
			db.Exec(m.alter)
		}
	}

	// Drop legacy UNIQUE constraint on fee_payments.receipt_no so 1 receipt can cover multiple invoices
	var uqCount int
	if db.QueryRow(`SELECT COUNT(*) FROM pragma_index_list('fee_payments') WHERE "unique" = 1`).Scan(&uqCount) == nil && uqCount > 0 {
		_, _ = db.Exec(`CREATE TABLE fee_payments_new (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			transaction_id INTEGER DEFAULT 0,
			invoice_id INTEGER NOT NULL,
			installment_no INTEGER NOT NULL DEFAULT 1,
			amount REAL NOT NULL DEFAULT 0,
			method TEXT NOT NULL DEFAULT 'cash',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by TEXT DEFAULT '',
			receipt_no TEXT NOT NULL,
			is_voided INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
		)`)
		_, _ = db.Exec(`INSERT INTO fee_payments_new (id, transaction_id, invoice_id, installment_no, amount, method, paid_at, recorded_by, receipt_no, is_voided)
			SELECT id, COALESCE(transaction_id,0), invoice_id, COALESCE(installment_no,1), amount, method, paid_at, recorded_by, receipt_no, COALESCE(is_voided,0) FROM fee_payments`)
		_, _ = db.Exec(`DROP TABLE fee_payments`)
		_, _ = db.Exec(`ALTER TABLE fee_payments_new RENAME TO fee_payments`)
	}
}

func runMySQLMigrations(db *sql.DB) {
	// === Core schema: create all tables IF NOT EXISTS (MySQL syntax) ===
	schema := []string{
		`CREATE TABLE IF NOT EXISTS schedules (
			id INT PRIMARY KEY AUTO_INCREMENT,
			time VARCHAR(10),
			label VARCHAR(255),
			audio_file VARCHAR(255)
		)`,
		`CREATE TABLE IF NOT EXISTS audio_files (
			id INT PRIMARY KEY AUTO_INCREMENT,
			file_name VARCHAR(255),
			display_name VARCHAR(255)
		)`,
		`CREATE TABLE IF NOT EXISTS majors (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(255)
		)`,
		`CREATE TABLE IF NOT EXISTS classes (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(255),
			major_id INT,
			wa_group_id VARCHAR(255) DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS students (
			id INT PRIMARY KEY AUTO_INCREMENT,
			rfid_uid VARCHAR(100) UNIQUE,
			nis VARCHAR(50),
			name VARCHAR(255),
			parent_phone VARCHAR(30),
			class_id INT,
			photo VARCHAR(255) DEFAULT '',
			parent_name VARCHAR(255) DEFAULT '',
			birthday VARCHAR(20) DEFAULT '',
			status VARCHAR(20) DEFAULT 'active',
			nis_siswa VARCHAR(50) DEFAULT '',
			password VARCHAR(255) DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS staff (
			id INT PRIMARY KEY AUTO_INCREMENT,
			rfid_uid VARCHAR(100) UNIQUE,
			nip VARCHAR(50) UNIQUE,
			name VARCHAR(255),
			phone VARCHAR(30),
			role VARCHAR(50),
			gender VARCHAR(10) DEFAULT 'L'
		)`,
		`CREATE TABLE IF NOT EXISTS staff_faces (
			id INT PRIMARY KEY AUTO_INCREMENT,
			staff_id INT NOT NULL UNIQUE,
			descriptor TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_logs (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT,
			rfid_uid VARCHAR(100),
			user_name VARCHAR(255),
			user_type VARCHAR(20),
			status VARCHAR(30),
			timestamp DATETIME,
			date DATE,
			method VARCHAR(50) DEFAULT 'RFID'
		)`,
		`CREATE TABLE IF NOT EXISTS attendance_settings (
			setting_key VARCHAR(100) PRIMARY KEY,
			setting_value TEXT,
			point_claim_enabled VARCHAR(10) DEFAULT 'true'
		)`,
		`CREATE TABLE IF NOT EXISTS prayer_logs (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT,
			rfid_uid VARCHAR(100),
			name VARCHAR(255),
			class_name VARCHAR(255),
			prayer_type VARCHAR(20),
			timestamp DATETIME,
			date DATE,
			status VARCHAR(50) DEFAULT 'Hadir',
			recorded_by VARCHAR(50) DEFAULT 'RFID'
		)`,
		`CREATE TABLE IF NOT EXISTS student_sessions (
			token VARCHAR(64) PRIMARY KEY,
			student_id INT NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id)
		)`,
		`CREATE TABLE IF NOT EXISTS parent_sessions (
			token VARCHAR(64) PRIMARY KEY,
			parent_phone VARCHAR(30) NOT NULL,
			parent_name VARCHAR(255) DEFAULT '',
			student_id INT NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id)
		)`,
		`CREATE TABLE IF NOT EXISTS magic_login_tokens (
			id INT PRIMARY KEY AUTO_INCREMENT,
			token VARCHAR(64) NOT NULL UNIQUE,
			request_code VARCHAR(32) NOT NULL UNIQUE,
			phone VARCHAR(30) DEFAULT '',
			user_type VARCHAR(20) DEFAULT '',
			user_id INT DEFAULT 0,
			status VARCHAR(20) DEFAULT 'pending',
			session_token VARCHAR(64) DEFAULT '',
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS operator_sessions (
			token VARCHAR(64) PRIMARY KEY,
			operator_id INT NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (operator_id) REFERENCES operators(id)
		)`,
		`CREATE TABLE IF NOT EXISTS whatsapp_logs (
			id INT PRIMARY KEY AUTO_INCREMENT,
			target VARCHAR(30),
			message TEXT,
			status VARCHAR(20),
			response TEXT,
			timestamp DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS student_points (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT,
			rule_id INT,
			reward_id INT,
			points_change INT,
			description TEXT,
			timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by VARCHAR(50)
		)`,
		`CREATE TABLE IF NOT EXISTS devices (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(255),
			ip_address VARCHAR(50),
			status VARCHAR(20),
			last_sync VARCHAR(50)
		)`,
		`CREATE TABLE IF NOT EXISTS announcements (
			id INT PRIMARY KEY AUTO_INCREMENT,
			title VARCHAR(255),
			message TEXT,
			audio_file VARCHAR(255),
			scheduled_at DATETIME,
			played_at DATETIME,
			status VARCHAR(20),
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS holidays (
			id INT PRIMARY KEY AUTO_INCREMENT,
			date DATE NOT NULL,
			name VARCHAR(255) NOT NULL,
			type VARCHAR(50),
			description TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS school_settings (
			id INT PRIMARY KEY AUTO_INCREMENT,
			setting_key VARCHAR(100) UNIQUE NOT NULL,
			setting_value TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS operators (
			id INT PRIMARY KEY AUTO_INCREMENT,
			username VARCHAR(100) UNIQUE NOT NULL,
			password VARCHAR(255) NOT NULL,
			name VARCHAR(255) NOT NULL,
			phone VARCHAR(30),
			photo VARCHAR(255),
			is_active TINYINT DEFAULT 1,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS admin_roles (
			id INT PRIMARY KEY AUTO_INCREMENT,
			username VARCHAR(100) UNIQUE NOT NULL,
			role VARCHAR(50) NOT NULL DEFAULT 'operator',
			is_active TINYINT DEFAULT 1,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS running_texts (
			id INT PRIMARY KEY AUTO_INCREMENT,
			content TEXT,
			is_active TINYINT DEFAULT 1
		)`,
		`CREATE TABLE IF NOT EXISTS signage_media (
			id INT PRIMARY KEY AUTO_INCREMENT,
			filename VARCHAR(255),
			file_type VARCHAR(20),
			duration INT DEFAULT 10,
			is_active TINYINT DEFAULT 1
		)`,
		`CREATE TABLE IF NOT EXISTS point_rules (
			id INT PRIMARY KEY AUTO_INCREMENT,
			category VARCHAR(100),
			name VARCHAR(255),
			points INT,
			description TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS point_claims (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			rule_id INT NOT NULL,
			description TEXT,
			evidence TEXT,
			status VARCHAR(20) DEFAULT 'pending',
			submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			reviewed_at DATETIME,
			reviewed_by INT,
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(rule_id) REFERENCES point_rules(id)
		)`,
		`CREATE TABLE IF NOT EXISTS point_rewards (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(255),
			points_cost INT,
			stock INT,
			description TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS english_quests (
			id INT PRIMARY KEY AUTO_INCREMENT,
			date DATE NOT NULL UNIQUE,
			title VARCHAR(255) NOT NULL,
			description TEXT,
			quest_type VARCHAR(50) NOT NULL DEFAULT 'written',
			topic VARCHAR(255) DEFAULT '',
			vocabulary_words TEXT DEFAULT '',
			quiz_question TEXT DEFAULT '',
			quiz_choices TEXT DEFAULT '',
			quiz_answer VARCHAR(255) DEFAULT '',
			xp_reward INT DEFAULT 10,
			created_by VARCHAR(100) DEFAULT 'admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS english_submissions (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			quest_id INT NOT NULL,
			quest_type VARCHAR(50) NOT NULL,
			content TEXT DEFAULT '',
			audio_file VARCHAR(255) DEFAULT '',
			vocab_words TEXT DEFAULT '',
			quiz_answer VARCHAR(255) DEFAULT '',
			xp_earned INT DEFAULT 0,
			status VARCHAR(20) DEFAULT 'pending',
			feedback TEXT DEFAULT '',
			submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			reviewed_at DATETIME,
			reviewed_by VARCHAR(100) DEFAULT '',
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(quest_id) REFERENCES english_quests(id)
		)`,
		`CREATE TABLE IF NOT EXISTS english_streaks (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL UNIQUE,
			current_streak INT DEFAULT 0,
			longest_streak INT DEFAULT 0,
			total_xp INT DEFAULT 0,
			last_submit_date DATE DEFAULT NULL,
			FOREIGN KEY(student_id) REFERENCES students(id)
		)`,
		`CREATE TABLE IF NOT EXISTS english_badges (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			icon VARCHAR(10) DEFAULT '🏅',
			condition_type VARCHAR(50) NOT NULL,
			condition_value INT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS english_student_badges (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			badge_id INT NOT NULL,
			earned_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE KEY(student_id, badge_id),
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(badge_id) REFERENCES english_badges(id)
		)`,
		`CREATE TABLE IF NOT EXISTS ai_settings (
			id INT PRIMARY KEY AUTO_INCREMENT,
			setting_key VARCHAR(100) UNIQUE NOT NULL,
			setting_value TEXT,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
		)`,
		// === DUAL-TRACK POINT SYSTEM (MySQL) ===
		`CREATE TABLE IF NOT EXISTS achievement_rules (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(20) NOT NULL UNIQUE,
			category VARCHAR(100) NOT NULL,
			category_code VARCHAR(10) NOT NULL,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			points INT NOT NULL DEFAULT 0,
			min_points INT DEFAULT 0,
			max_points INT DEFAULT 0,
			is_active TINYINT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS violation_rules (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(20) NOT NULL UNIQUE,
			category VARCHAR(100) NOT NULL,
			category_code VARCHAR(10) NOT NULL,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			points_1 INT NOT NULL DEFAULT 0,
			points_2 INT NOT NULL DEFAULT 0,
			points_3 INT NOT NULL DEFAULT 0,
			is_active TINYINT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS student_achievement_points (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			rule_id INT,
			pending_id INT,
			points INT NOT NULL DEFAULT 0,
			description TEXT,
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			approved_by VARCHAR(100),
			approved_at DATETIME,
			academic_year VARCHAR(20),
			semester_id INT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME,
			deleted_by VARCHAR(100),
			deletion_reason TEXT,
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(rule_id) REFERENCES achievement_rules(id)
		)`,
		`CREATE TABLE IF NOT EXISTS student_violation_points (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			rule_id INT,
			occurrence INT DEFAULT 1,
			points INT NOT NULL DEFAULT 0,
			escalation_level INT DEFAULT 1,
			description TEXT,
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			academic_year VARCHAR(20),
			semester_id INT DEFAULT 1,
			redemption_status VARCHAR(50) DEFAULT 'none',
			redemption_points INT DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME,
			deleted_by VARCHAR(100),
			deletion_reason TEXT,
			FOREIGN KEY(student_id) REFERENCES students(id),
			FOREIGN KEY(rule_id) REFERENCES violation_rules(id)
		)`,
		// === SARPRAS TABLES (MySQL) ===
		`CREATE TABLE IF NOT EXISTS asset_categories (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS asset_funding_sources (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS asset_locations (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(255) NOT NULL,
			type VARCHAR(50),
			capacity INT,
			pic_staff_id INT,
			status VARCHAR(20) DEFAULT 'active',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS assets (
			id INT PRIMARY KEY AUTO_INCREMENT,
			inventory_code VARCHAR(100) NOT NULL UNIQUE,
			qr_code VARCHAR(255) UNIQUE,
			category_id INT NOT NULL,
			name VARCHAR(255) NOT NULL,
			specification TEXT,
			brand VARCHAR(100),
			serial_number VARCHAR(100),
			acquisition_year INT,
			acquisition_date DATE,
			purchase_price DECIMAL(15,2),
			funding_source_id INT,
			location_id INT,
			pic_staff_id INT,
			condition VARCHAR(20) DEFAULT 'good',
			quantity INT DEFAULT 1,
			unit VARCHAR(20),
			notes TEXT,
			photo_url VARCHAR(255),
			is_borrowable TINYINT DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			created_by INT,
			FOREIGN KEY (category_id) REFERENCES asset_categories(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (funding_source_id) REFERENCES asset_funding_sources(id),
			INDEX idx_category (category_id),
			INDEX idx_location (location_id),
			INDEX idx_condition (condition),
			INDEX idx_borrowable (is_borrowable)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_borrowings (
			id INT PRIMARY KEY AUTO_INCREMENT,
			asset_id INT NOT NULL,
			borrower_type VARCHAR(20) NOT NULL,
			borrower_id INT NOT NULL,
			purpose TEXT NOT NULL,
			borrow_date DATETIME NOT NULL,
			due_date DATETIME NOT NULL,
			return_date DATETIME,
			status VARCHAR(20) DEFAULT 'pending',
			approved_by INT,
			approved_at DATETIME,
			rejection_reason TEXT,
			return_condition VARCHAR(20),
			return_notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			INDEX idx_status (status),
			INDEX idx_borrower (borrower_type, borrower_id),
			INDEX idx_dates (borrow_date, due_date)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_maintenance_tickets (
			id INT PRIMARY KEY AUTO_INCREMENT,
			ticket_number VARCHAR(50) NOT NULL UNIQUE,
			asset_id INT,
			location_id INT,
			title VARCHAR(255) NOT NULL,
			description TEXT NOT NULL,
			priority VARCHAR(20) DEFAULT 'medium',
			status VARCHAR(20) DEFAULT 'open',
			reported_by INT NOT NULL,
			reported_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			assigned_to INT,
			photo_urls TEXT,
			resolution_notes TEXT,
			resolved_at DATETIME,
			closed_at DATETIME,
			cost DECIMAL(15,2),
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (location_id) REFERENCES asset_locations(id),
			INDEX idx_status (status),
			INDEX idx_priority (priority)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_movements (
			id INT PRIMARY KEY AUTO_INCREMENT,
			asset_id INT NOT NULL,
			from_location_id INT,
			to_location_id INT NOT NULL,
			moved_by INT NOT NULL,
			moved_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			reason TEXT,
			notes TEXT,
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (from_location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (to_location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_disposals (
			id INT PRIMARY KEY AUTO_INCREMENT,
			asset_id INT NOT NULL,
			disposal_date DATE NOT NULL,
			reason VARCHAR(100) NOT NULL,
			description TEXT,
			book_value DECIMAL(15,2),
			disposal_value DECIMAL(15,2),
			approved_by INT,
			approved_at DATETIME,
			document_url VARCHAR(255),
			created_by INT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (asset_id) REFERENCES assets(id)
		)`,
		`CREATE TABLE IF NOT EXISTS asset_label_templates (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(100) NOT NULL,
			paper_size VARCHAR(20) DEFAULT 'A4',
			layout TEXT,
			include_logo TINYINT DEFAULT 1,
			include_school_name TINYINT DEFAULT 1,
			include_qr_code TINYINT DEFAULT 1,
			include_inventory_code TINYINT DEFAULT 1,
			include_asset_name TINYINT DEFAULT 1,
			include_funding_source TINYINT DEFAULT 1,
			qr_size INT DEFAULT 50,
			font_size INT DEFAULT 10,
			is_default TINYINT DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS asset_stock_opname (
			id INT PRIMARY KEY AUTO_INCREMENT,
			session_name VARCHAR(255) NOT NULL,
			start_date DATE NOT NULL,
			end_date DATE,
			status VARCHAR(20) DEFAULT 'ongoing',
			created_by INT NOT NULL,
			notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			completed_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS asset_stock_opname_items (
			id INT PRIMARY KEY AUTO_INCREMENT,
			opname_id INT NOT NULL,
			asset_id INT NOT NULL,
			expected_location_id INT,
			actual_location_id INT,
			expected_condition VARCHAR(20),
			actual_condition VARCHAR(20),
			status VARCHAR(20),
			scanned_by INT,
			scanned_at DATETIME,
			notes TEXT,
			FOREIGN KEY (opname_id) REFERENCES asset_stock_opname(id),
			FOREIGN KEY (asset_id) REFERENCES assets(id),
			FOREIGN KEY (expected_location_id) REFERENCES asset_locations(id),
			FOREIGN KEY (actual_location_id) REFERENCES asset_locations(id)
		)`,
		`CREATE TABLE IF NOT EXISTS student_faces (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL UNIQUE,
			descriptor TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS subjects (
			id INT PRIMARY KEY AUTO_INCREMENT,
			code VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(255) NOT NULL,
			major_id INT,
			category VARCHAR(50) DEFAULT 'muatan_kejuruan',
			banner_url VARCHAR(500) DEFAULT '',
			is_active TINYINT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS teacher_assignments (
			id INT PRIMARY KEY AUTO_INCREMENT,
			staff_id INT NOT NULL,
			subject_id INT NOT NULL,
			class_id INT NOT NULL,
			academic_year VARCHAR(20) DEFAULT '2026/2027',
			semester INT DEFAULT 1,
			banner_url VARCHAR(500) DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			UNIQUE KEY uq_teacher_assignment (staff_id, subject_id, class_id, academic_year, semester)
		)`,
		`CREATE TABLE IF NOT EXISTS teacher_sessions (
			token VARCHAR(255) PRIMARY KEY,
			staff_id INT NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_meetings (
			id INT PRIMARY KEY AUTO_INCREMENT,
			assignment_id INT NOT NULL,
			meeting_order INT NOT NULL,
			title VARCHAR(255) NOT NULL,
			description TEXT,
			meeting_date DATE NOT NULL,
			is_published TINYINT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS academic_calendar_events (
			id INT PRIMARY KEY AUTO_INCREMENT,
			academic_year VARCHAR(20) NOT NULL,
			semester INT DEFAULT 1,
			title VARCHAR(255) NOT NULL,
			category VARCHAR(50) NOT NULL DEFAULT 'other',
			start_date DATE NOT NULL,
			end_date DATE NOT NULL,
			description TEXT,
			color VARCHAR(20) DEFAULT '#18181b',
			is_published TINYINT DEFAULT 1,
			created_by VARCHAR(100) DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_academic_calendar_dates ON academic_calendar_events(start_date, end_date)`,
		`CREATE TABLE IF NOT EXISTS teacher_journals (
			id INT PRIMARY KEY AUTO_INCREMENT,
			assignment_id INT NOT NULL,
			meeting_id INT,
			journal_date DATE NOT NULL,
			meeting_order INT DEFAULT 0,
			lesson_topic VARCHAR(255) NOT NULL,
			learning_objectives TEXT,
			teaching_method VARCHAR(255) DEFAULT '',
			learning_media VARCHAR(255) DEFAULT '',
			activities TEXT,
			assessment TEXT,
			student_issues TEXT,
			follow_up TEXT,
			attendance_summary TEXT,
			status VARCHAR(20) NOT NULL DEFAULT 'draft',
			rejection_reason TEXT,
			submitted_at DATETIME,
			approved_by VARCHAR(100) DEFAULT '',
			approved_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE SET NULL,
			UNIQUE KEY uq_teacher_journal (assignment_id, journal_date, meeting_order)
		)`,
		`CREATE INDEX idx_teacher_journals_assignment_date ON teacher_journals(assignment_id, journal_date)`,
		`CREATE TABLE IF NOT EXISTS lms_attendances (
			id INT PRIMARY KEY AUTO_INCREMENT,
			meeting_id INT NOT NULL,
			student_id INT NOT NULL,
			status VARCHAR(10) DEFAULT 'H',
			notes TEXT,
			marked_by_staff_id INT,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (marked_by_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE KEY uq_lms_attendance (meeting_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS lms_materials (
			id INT PRIMARY KEY AUTO_INCREMENT,
			meeting_id INT NOT NULL,
			title VARCHAR(255) NOT NULL,
			type VARCHAR(50) NOT NULL,
			content_url TEXT,
			file_key VARCHAR(255) DEFAULT '',
			file_size BIGINT DEFAULT 0,
			text_content LONGTEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_assignments (
			id INT PRIMARY KEY AUTO_INCREMENT,
			meeting_id INT NOT NULL,
			title VARCHAR(255) NOT NULL,
			instructions LONGTEXT,
			allowed_type VARCHAR(50) DEFAULT 'any',
			due_date DATETIME,
			max_points INT DEFAULT 100,
			is_active TINYINT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_submissions (
			id INT PRIMARY KEY AUTO_INCREMENT,
			assignment_id INT NOT NULL,
			student_id INT NOT NULL,
			submission_type VARCHAR(50) DEFAULT 'file',
			file_url TEXT,
			file_key VARCHAR(255) DEFAULT '',
			link_url TEXT,
			text_content LONGTEXT,
			submitted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			is_late TINYINT DEFAULT 0,
			score FLOAT,
			feedback TEXT,
			graded_by INT,
			graded_at DATETIME,
			FOREIGN KEY (assignment_id) REFERENCES lms_assignments(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (graded_by) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE KEY uq_lms_submission (assignment_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quizzes (
			id INT PRIMARY KEY AUTO_INCREMENT,
			meeting_id INT NOT NULL,
			title VARCHAR(255) NOT NULL,
			description TEXT,
			time_limit_minutes INT DEFAULT 30,
			passing_score FLOAT DEFAULT 75.0,
			shuffle_questions TINYINT DEFAULT 0,
			shuffle_options TINYINT DEFAULT 0,
			is_active TINYINT DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quiz_questions (
			id INT PRIMARY KEY AUTO_INCREMENT,
			quiz_id INT NOT NULL,
			question_text TEXT NOT NULL,
			question_image VARCHAR(255) DEFAULT '',
			points INT DEFAULT 10,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (quiz_id) REFERENCES lms_quizzes(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quiz_options (
			id INT PRIMARY KEY AUTO_INCREMENT,
			question_id INT NOT NULL,
			option_text TEXT NOT NULL,
			is_correct TINYINT DEFAULT 0,
			FOREIGN KEY (question_id) REFERENCES lms_quiz_questions(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS lms_quiz_attempts (
			id INT PRIMARY KEY AUTO_INCREMENT,
			quiz_id INT NOT NULL,
			student_id INT NOT NULL,
			started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			completed_at DATETIME,
			score FLOAT DEFAULT 0,
			total_correct INT DEFAULT 0,
			is_passed TINYINT DEFAULT 0,
			FOREIGN KEY (quiz_id) REFERENCES lms_quizzes(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE KEY uq_lms_quiz_attempt (quiz_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS lms_discussions (id INT PRIMARY KEY AUTO_INCREMENT, meeting_id INT NOT NULL, author_type VARCHAR(20) NOT NULL, author_id INT NOT NULL, body TEXT NOT NULL, status VARCHAR(20) NOT NULL DEFAULT 'open', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (meeting_id) REFERENCES lms_meetings(id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS lms_discussion_comments (id INT PRIMARY KEY AUTO_INCREMENT, discussion_id INT NOT NULL, parent_id INT, author_type VARCHAR(20) NOT NULL, author_id INT NOT NULL, body TEXT NOT NULL, created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (discussion_id) REFERENCES lms_discussions(id) ON DELETE CASCADE, FOREIGN KEY (parent_id) REFERENCES lms_discussion_comments(id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS lms_discussion_reactions (id INT PRIMARY KEY AUTO_INCREMENT, discussion_id INT, comment_id INT, author_type VARCHAR(20) NOT NULL, author_id INT NOT NULL, reaction_type VARCHAR(20) NOT NULL DEFAULT 'like', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (discussion_id) REFERENCES lms_discussions(id) ON DELETE CASCADE, FOREIGN KEY (comment_id) REFERENCES lms_discussion_comments(id) ON DELETE CASCADE, UNIQUE KEY uq_lms_discussion_reaction (discussion_id, comment_id, author_type, author_id, reaction_type))`,
		`CREATE INDEX idx_lms_discussions_meeting ON lms_discussions(meeting_id, status)`,
		`CREATE TABLE IF NOT EXISTS notifications (
			id INT PRIMARY KEY AUTO_INCREMENT,
			recipient_type VARCHAR(20) NOT NULL DEFAULT 'student',
			recipient_id INT NOT NULL,
			title VARCHAR(255) NOT NULL,
			message TEXT,
			notif_type VARCHAR(30) DEFAULT 'info',
			ref_id INT DEFAULT 0,
			is_read TINYINT DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_notifications_recipient ON notifications(recipient_type, recipient_id, is_read)`,
		`CREATE TABLE IF NOT EXISTS lms_question_bank (
			id INT PRIMARY KEY AUTO_INCREMENT,
			staff_id INT NOT NULL,
			subject_id INT,
			question_text TEXT NOT NULL,
			question_image VARCHAR(255) DEFAULT '',
			points INT DEFAULT 10,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS lms_question_bank_options (
			id INT PRIMARY KEY AUTO_INCREMENT,
			bank_question_id INT NOT NULL,
			option_text TEXT NOT NULL,
			is_correct TINYINT DEFAULT 0,
			FOREIGN KEY (bank_question_id) REFERENCES lms_question_bank(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX idx_lms_question_bank_staff ON lms_question_bank(staff_id, subject_id)`,
		`CREATE INDEX IF NOT EXISTS idx_student_points_student ON student_points(student_id)`,
		`CREATE INDEX IF NOT EXISTS idx_student_points_timestamp ON student_points(timestamp)`,
		`CREATE TABLE IF NOT EXISTS student_leave_requests (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			leave_type VARCHAR(30) NOT NULL DEFAULT 'Izin',
			start_date VARCHAR(20) NOT NULL,
			end_date VARCHAR(20) NOT NULL,
			reason TEXT NOT NULL,
			attachment_url VARCHAR(500) DEFAULT '',
			attachment_key VARCHAR(500) DEFAULT '',
			status VARCHAR(20) NOT NULL DEFAULT 'pending',
			admin_note TEXT DEFAULT '',
			reviewed_by VARCHAR(100) DEFAULT '',
			reviewed_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX idx_student_leave_requests_student ON student_leave_requests(student_id, status)`,
		`CREATE INDEX idx_student_leave_requests_status ON student_leave_requests(status, start_date)`,
		`CREATE TABLE IF NOT EXISTS class_timetables (
			id INT PRIMARY KEY AUTO_INCREMENT,
			assignment_id INT NOT NULL,
			day_of_week INT NOT NULL,
			start_time VARCHAR(10) NOT NULL,
			end_time VARCHAR(10) NOT NULL,
			room VARCHAR(100) DEFAULT '',
			notes TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX idx_class_timetables_assignment ON class_timetables(assignment_id, day_of_week)`,
		`CREATE INDEX idx_class_timetables_day_time ON class_timetables(day_of_week, start_time)`,
		`CREATE TABLE IF NOT EXISTS academic_years (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			is_active TINYINT(1) NOT NULL DEFAULT 0,
			start_date VARCHAR(20) DEFAULT '',
			end_date VARCHAR(20) DEFAULT '',
			grading_locked TINYINT(1) NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE KEY uq_academic_year_sem (name, semester)
		)`,
		`CREATE TABLE IF NOT EXISTS homeroom_teachers (
			id INT PRIMARY KEY AUTO_INCREMENT,
			class_id INT NOT NULL,
			staff_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			UNIQUE KEY uq_homeroom_class_period (class_id, academic_year, semester)
		)`,
		`CREATE INDEX idx_homeroom_staff ON homeroom_teachers(staff_id, academic_year, semester)`,
		`CREATE TABLE IF NOT EXISTS student_enrollments (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			class_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			status VARCHAR(30) NOT NULL DEFAULT 'active',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			UNIQUE KEY uq_enrollment_student_period (student_id, academic_year, semester)
		)`,
		`CREATE INDEX idx_enrollments_class_period ON student_enrollments(class_id, academic_year, semester)`,
		`CREATE TABLE IF NOT EXISTS grading_schemes (
			id INT PRIMARY KEY AUTO_INCREMENT,
			subject_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			weight_lms INT NOT NULL DEFAULT 40,
			weight_practice INT NOT NULL DEFAULT 20,
			weight_sts INT NOT NULL DEFAULT 20,
			weight_sas INT NOT NULL DEFAULT 20,
			kktp DOUBLE NOT NULL DEFAULT 75,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
			UNIQUE KEY uq_grading_scheme (subject_id, academic_year, semester)
		)`,
		`CREATE TABLE IF NOT EXISTS subject_grades (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			assignment_id INT NOT NULL,
			lms_score DOUBLE NOT NULL DEFAULT 0,
			practice_score DOUBLE NOT NULL DEFAULT 0,
			sts_score DOUBLE NOT NULL DEFAULT 0,
			sas_score DOUBLE NOT NULL DEFAULT 0,
			final_score DOUBLE NOT NULL DEFAULT 0,
			is_overridden TINYINT(1) NOT NULL DEFAULT 0,
			competency_desc TEXT DEFAULT '',
			status VARCHAR(20) NOT NULL DEFAULT 'draft',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE,
			UNIQUE KEY uq_subject_grade (student_id, assignment_id)
		)`,
		`CREATE TABLE IF NOT EXISTS extracurriculars (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(120) NOT NULL UNIQUE,
			coach_staff_id INT,
			is_active TINYINT(1) NOT NULL DEFAULT 1,
			FOREIGN KEY (coach_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)`,
		`CREATE TABLE IF NOT EXISTS student_extracurriculars (
			id INT PRIMARY KEY AUTO_INCREMENT,
			extracurricular_id INT NOT NULL,
			student_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			predicate VARCHAR(40) NOT NULL DEFAULT 'Baik',
			description TEXT DEFAULT '',
			FOREIGN KEY (extracurricular_id) REFERENCES extracurriculars(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE KEY uq_student_ekskul (extracurricular_id, student_id, academic_year, semester)
		)`,
		`CREATE TABLE IF NOT EXISTS p5_projects (
			id INT PRIMARY KEY AUTO_INCREMENT,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			title VARCHAR(200) NOT NULL,
			theme VARCHAR(150) DEFAULT '',
			dimensions TEXT DEFAULT '',
			description TEXT DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS p5_student_assessments (
			id INT PRIMARY KEY AUTO_INCREMENT,
			project_id INT NOT NULL,
			student_id INT NOT NULL,
			dimension_scores TEXT DEFAULT '{}',
			notes TEXT DEFAULT '',
			FOREIGN KEY (project_id) REFERENCES p5_projects(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE KEY uq_p5_student (project_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS report_cards (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			class_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			att_sakit INT NOT NULL DEFAULT 0,
			att_izin INT NOT NULL DEFAULT 0,
			att_alpa INT NOT NULL DEFAULT 0,
			homeroom_note TEXT DEFAULT '',
			promotion_status VARCHAR(60) DEFAULT '',
			status VARCHAR(20) NOT NULL DEFAULT 'draft',
			published_at DATETIME,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (class_id) REFERENCES classes(id) ON DELETE CASCADE,
			UNIQUE KEY uq_report_card (student_id, academic_year, semester)
		)`,
		`CREATE TABLE IF NOT EXISTS pkl_industries (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(200) NOT NULL,
			address TEXT DEFAULT '',
			contact_person VARCHAR(120) DEFAULT '',
			contact_phone VARCHAR(40) DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS pkl_placements (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			industry_id INT NOT NULL,
			mentor_staff_id INT,
			academic_year VARCHAR(30) NOT NULL,
			start_date VARCHAR(20) DEFAULT '',
			end_date VARCHAR(20) DEFAULT '',
			final_score DOUBLE DEFAULT 0,
			predicate VARCHAR(30) DEFAULT '',
			notes TEXT DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (industry_id) REFERENCES pkl_industries(id) ON DELETE CASCADE,
			FOREIGN KEY (mentor_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE KEY uq_pkl_student_year (student_id, academic_year)
		)`,
		`CREATE TABLE IF NOT EXISTS pkl_journals (
			id INT PRIMARY KEY AUTO_INCREMENT,
			placement_id INT NOT NULL,
			journal_date VARCHAR(20) NOT NULL,
			activity TEXT NOT NULL,
			status VARCHAR(20) NOT NULL DEFAULT 'pending',
			mentor_note TEXT DEFAULT '',
			FOREIGN KEY (placement_id) REFERENCES pkl_placements(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS fee_types (
			id INT PRIMARY KEY AUTO_INCREMENT,
			name VARCHAR(120) NOT NULL UNIQUE,
			default_amount DOUBLE NOT NULL DEFAULT 0,
			is_monthly TINYINT(1) NOT NULL DEFAULT 1,
			billing_cycle VARCHAR(20) NOT NULL DEFAULT 'monthly',
			allow_partial TINYINT(1) NOT NULL DEFAULT 0,
			min_installment DOUBLE NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS fee_tariffs (
			id INT PRIMARY KEY AUTO_INCREMENT,
			fee_type_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL,
			grade_level VARCHAR(10) NOT NULL DEFAULT 'ALL',
			major_id INT,
			amount DOUBLE NOT NULL DEFAULT 0,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL,
			UNIQUE KEY uq_fee_tariff (fee_type_id, academic_year, grade_level, major_id)
		)`,
		`CREATE TABLE IF NOT EXISTS student_fee_discounts (
			id INT PRIMARY KEY AUTO_INCREMENT,
			student_id INT NOT NULL,
			fee_type_id INT NOT NULL,
			academic_year VARCHAR(30) NOT NULL DEFAULT '',
			discount_type VARCHAR(20) NOT NULL DEFAULT 'percent',
			discount_value DOUBLE NOT NULL DEFAULT 0,
			reason VARCHAR(255) DEFAULT '',
			is_active TINYINT(1) NOT NULL DEFAULT 1,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS student_invoices (
			id INT PRIMARY KEY AUTO_INCREMENT,
			invoice_no VARCHAR(50) DEFAULT '',
			student_id INT NOT NULL,
			class_id INT DEFAULT 0,
			academic_year VARCHAR(30) NOT NULL DEFAULT '2026/2027',
			fee_type_id INT NOT NULL,
			period VARCHAR(40) NOT NULL,
			gross_amount DOUBLE NOT NULL DEFAULT 0,
			discount_amount DOUBLE NOT NULL DEFAULT 0,
			discount_reason VARCHAR(255) DEFAULT '',
			amount DOUBLE NOT NULL DEFAULT 0,
			paid_amount DOUBLE NOT NULL DEFAULT 0,
			status VARCHAR(20) NOT NULL DEFAULT 'unpaid',
			due_date VARCHAR(20) DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (fee_type_id) REFERENCES fee_types(id) ON DELETE CASCADE,
			UNIQUE KEY uq_student_invoice (student_id, fee_type_id, academic_year, period)
		)`,
		`CREATE TABLE IF NOT EXISTS payment_transactions (
			id INT PRIMARY KEY AUTO_INCREMENT,
			receipt_no VARCHAR(60) NOT NULL UNIQUE,
			student_id INT NOT NULL,
			total_amount DOUBLE NOT NULL DEFAULT 0,
			method VARCHAR(30) NOT NULL DEFAULT 'cash',
			note TEXT DEFAULT '',
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			voided_at DATETIME,
			void_reason VARCHAR(255) DEFAULT '',
			voided_by VARCHAR(100) DEFAULT '',
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS fee_payments (
			id INT PRIMARY KEY AUTO_INCREMENT,
			transaction_id INT DEFAULT 0,
			invoice_id INT NOT NULL,
			installment_no INT NOT NULL DEFAULT 1,
			amount DOUBLE NOT NULL DEFAULT 0,
			method VARCHAR(30) NOT NULL DEFAULT 'cash',
			paid_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			recorded_by VARCHAR(100) DEFAULT '',
			receipt_no VARCHAR(60) NOT NULL,
			is_voided TINYINT(1) NOT NULL DEFAULT 0,
			FOREIGN KEY (invoice_id) REFERENCES student_invoices(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS student_savings_accounts (
			student_id INT PRIMARY KEY,
			balance DOUBLE NOT NULL DEFAULT 0,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS student_savings_transactions (
			id INT PRIMARY KEY AUTO_INCREMENT,
			tx_no VARCHAR(60) NOT NULL UNIQUE,
			student_id INT NOT NULL,
			tx_type VARCHAR(20) NOT NULL,
			amount DOUBLE NOT NULL DEFAULT 0,
			balance_after DOUBLE NOT NULL DEFAULT 0,
			note TEXT DEFAULT '',
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS finance_journal_entries (
			id INT PRIMARY KEY AUTO_INCREMENT,
			tx_ref VARCHAR(60) NOT NULL,
			entry_date VARCHAR(20) NOT NULL,
			account_code VARCHAR(20) NOT NULL,
			account_name VARCHAR(100) NOT NULL,
			debit DOUBLE NOT NULL DEFAULT 0,
			credit DOUBLE NOT NULL DEFAULT 0,
			description TEXT DEFAULT '',
			created_by VARCHAR(100) DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX idx_fje_txref ON finance_journal_entries(tx_ref)`,
		`CREATE TABLE IF NOT EXISTS finance_activity_logs (
			id INT PRIMARY KEY AUTO_INCREMENT,
			actor VARCHAR(100) NOT NULL DEFAULT 'Admin',
			action VARCHAR(60) NOT NULL,
			entity_type VARCHAR(60) NOT NULL,
			entity_id INT DEFAULT 0,
			summary TEXT NOT NULL,
			details_json LONGTEXT,
			ip_address VARCHAR(64) DEFAULT '',
			user_agent TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS finance_expenses (
			id INT PRIMARY KEY AUTO_INCREMENT,
			expense_no VARCHAR(60) NOT NULL UNIQUE,
			category VARCHAR(80) NOT NULL,
			amount DOUBLE NOT NULL DEFAULT 0,
			method VARCHAR(30) NOT NULL DEFAULT 'cash',
			description TEXT DEFAULT '',
			expense_date VARCHAR(20) NOT NULL,
			recorded_by VARCHAR(100) DEFAULT 'Admin',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS ppdb_periods (
			id INT PRIMARY KEY AUTO_INCREMENT,
			academic_year VARCHAR(30) NOT NULL,
			title VARCHAR(150) NOT NULL,
			is_active TINYINT(1) NOT NULL DEFAULT 1,
			start_date VARCHAR(20) DEFAULT '',
			end_date VARCHAR(20) DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS ppdb_applicants (
			id INT PRIMARY KEY AUTO_INCREMENT,
			period_id INT NOT NULL,
			reg_number VARCHAR(40) NOT NULL UNIQUE,
			name VARCHAR(150) NOT NULL,
			nisn VARCHAR(30) DEFAULT '',
			phone VARCHAR(30) DEFAULT '',
			origin_school VARCHAR(150) DEFAULT '',
			major_id INT NOT NULL,
			attachment_url VARCHAR(500) DEFAULT '',
			status VARCHAR(20) NOT NULL DEFAULT 'pending',
			converted_student_id INT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (period_id) REFERENCES ppdb_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS exam_periods (
			id INT PRIMARY KEY AUTO_INCREMENT,
			academic_year VARCHAR(30) NOT NULL,
			semester INT NOT NULL DEFAULT 1,
			title VARCHAR(150) NOT NULL,
			exam_type VARCHAR(20) NOT NULL DEFAULT 'SAS',
			start_date VARCHAR(20) DEFAULT '',
			end_date VARCHAR(20) DEFAULT '',
			is_active TINYINT(1) NOT NULL DEFAULT 1,
			require_finance_clear TINYINT(1) NOT NULL DEFAULT 1,
			max_unpaid_amount DOUBLE NOT NULL DEFAULT 0,
			require_grade_clear TINYINT(1) NOT NULL DEFAULT 1,
			min_task_completion_pct DOUBLE NOT NULL DEFAULT 80
		)`,
		`CREATE TABLE IF NOT EXISTS exam_cards (
			id INT PRIMARY KEY AUTO_INCREMENT,
			exam_period_id INT NOT NULL,
			student_id INT NOT NULL,
			participant_number VARCHAR(50) NOT NULL,
			room_name VARCHAR(60) DEFAULT '',
			seat_number VARCHAR(20) DEFAULT '',
			qr_token VARCHAR(80) NOT NULL UNIQUE,
			issued_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (exam_period_id) REFERENCES exam_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE KEY uq_exam_card (exam_period_id, student_id)
		)`,
		`CREATE TABLE IF NOT EXISTS exam_card_overrides (
			id INT PRIMARY KEY AUTO_INCREMENT,
			exam_period_id INT NOT NULL,
			student_id INT NOT NULL,
			bypass_finance TINYINT(1) NOT NULL DEFAULT 0,
			bypass_grades TINYINT(1) NOT NULL DEFAULT 0,
			reason TEXT DEFAULT '',
			approved_by VARCHAR(100) DEFAULT '',
			expires_at VARCHAR(20) DEFAULT '',
			FOREIGN KEY (exam_period_id) REFERENCES exam_periods(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE KEY uq_exam_override (exam_period_id, student_id)
		)`,
	}
	for _, ddl := range schema {
		if _, err := db.Exec(ddl); err != nil {
			log.Printf("schema create warning: %v", err)
		}
	}

	// === Column additions for legacy DBs ===
	migrations := []struct {
		table  string
		column string
		alter  string
	}{
		{"attendance_logs", "method", "ALTER TABLE attendance_logs ADD COLUMN method VARCHAR(50) DEFAULT 'RFID'"},
		{"attendance_logs", "note", "ALTER TABLE attendance_logs ADD COLUMN note TEXT DEFAULT ''"},
		{"attendance_logs", "student_id", "ALTER TABLE attendance_logs ADD COLUMN student_id INT"},
		{"classes", "wa_group_id", "ALTER TABLE classes ADD COLUMN wa_group_id VARCHAR(255) DEFAULT ''"},
		{"prayer_logs", "status", "ALTER TABLE prayer_logs ADD COLUMN status VARCHAR(50) DEFAULT 'Hadir'"},
		{"prayer_logs", "student_id", "ALTER TABLE prayer_logs ADD COLUMN student_id INT"},
		{"students", "parent_name", "ALTER TABLE students ADD COLUMN parent_name VARCHAR(255) DEFAULT ''"},
		{"prayer_logs", "recorded_by", "ALTER TABLE prayer_logs ADD COLUMN recorded_by VARCHAR(50) DEFAULT 'RFID'"},
		{"students", "birthday", "ALTER TABLE students ADD COLUMN birthday VARCHAR(20) DEFAULT ''"},
		{"students", "status", "ALTER TABLE students ADD COLUMN status VARCHAR(20) DEFAULT 'active'"},
		{"students", "nis_siswa", "ALTER TABLE students ADD COLUMN nis_siswa VARCHAR(50) DEFAULT ''"},
		{"students", "password", "ALTER TABLE students ADD COLUMN password VARCHAR(255) DEFAULT ''"},
		{"attendance_settings", "point_claim_enabled", "ALTER TABLE attendance_settings ADD COLUMN point_claim_enabled VARCHAR(10) DEFAULT 'true'"},
		{"student_violation_points", "escalation_level", "ALTER TABLE student_violation_points ADD COLUMN escalation_level INT DEFAULT 1"},
		{"student_violation_points", "semester_id", "ALTER TABLE student_violation_points ADD COLUMN semester_id INT DEFAULT 1"},
		{"student_violation_points", "redemption_status", "ALTER TABLE student_violation_points ADD COLUMN redemption_status VARCHAR(50) DEFAULT 'none'"},
		{"student_violation_points", "redemption_points", "ALTER TABLE student_violation_points ADD COLUMN redemption_points INT DEFAULT 0"},
		{"student_violation_points", "recorded_at", "ALTER TABLE student_violation_points ADD COLUMN recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP"},
		{"student_achievement_points", "pending_id", "ALTER TABLE student_achievement_points ADD COLUMN pending_id INT"},
		{"student_achievement_points", "approved_by", "ALTER TABLE student_achievement_points ADD COLUMN approved_by VARCHAR(100)"},
		{"student_achievement_points", "approved_at", "ALTER TABLE student_achievement_points ADD COLUMN approved_at DATETIME"},
		{"student_achievement_points", "semester_id", "ALTER TABLE student_achievement_points ADD COLUMN semester_id INT DEFAULT 1"},
		{"student_violation_points", "deleted_at", "ALTER TABLE student_violation_points ADD COLUMN deleted_at DATETIME"},
		{"student_violation_points", "deleted_by", "ALTER TABLE student_violation_points ADD COLUMN deleted_by VARCHAR(100)"},
		{"student_violation_points", "deletion_reason", "ALTER TABLE student_violation_points ADD COLUMN deletion_reason TEXT"},
		{"staff", "gender", "ALTER TABLE staff ADD COLUMN gender VARCHAR(10) DEFAULT 'L'"},
		{"staff", "password", "ALTER TABLE staff ADD COLUMN password VARCHAR(255) DEFAULT ''"},
		{"students", "phone", "ALTER TABLE students ADD COLUMN phone VARCHAR(30) DEFAULT ''"},
		{"subjects", "banner_url", "ALTER TABLE subjects ADD COLUMN banner_url VARCHAR(500) DEFAULT ''"},
		{"teacher_assignments", "banner_url", "ALTER TABLE teacher_assignments ADD COLUMN banner_url VARCHAR(500) DEFAULT ''"},
		{"fee_types", "billing_cycle", "ALTER TABLE fee_types ADD COLUMN billing_cycle VARCHAR(20) DEFAULT 'monthly'"},
		{"fee_types", "allow_partial", "ALTER TABLE fee_types ADD COLUMN allow_partial TINYINT(1) DEFAULT 0"},
		{"fee_types", "min_installment", "ALTER TABLE fee_types ADD COLUMN min_installment DOUBLE DEFAULT 0"},
		{"student_invoices", "invoice_no", "ALTER TABLE student_invoices ADD COLUMN invoice_no VARCHAR(50) DEFAULT ''"},
		{"student_invoices", "class_id", "ALTER TABLE student_invoices ADD COLUMN class_id INT DEFAULT 0"},
		{"student_invoices", "academic_year", "ALTER TABLE student_invoices ADD COLUMN academic_year VARCHAR(30) DEFAULT '2026/2027'"},
		{"student_invoices", "gross_amount", "ALTER TABLE student_invoices ADD COLUMN gross_amount DOUBLE DEFAULT 0"},
		{"student_invoices", "discount_amount", "ALTER TABLE student_invoices ADD COLUMN discount_amount DOUBLE DEFAULT 0"},
		{"student_invoices", "discount_reason", "ALTER TABLE student_invoices ADD COLUMN discount_reason VARCHAR(255) DEFAULT ''"},
		{"fee_payments", "transaction_id", "ALTER TABLE fee_payments ADD COLUMN transaction_id INT DEFAULT 0"},
		{"fee_payments", "installment_no", "ALTER TABLE fee_payments ADD COLUMN installment_no INT DEFAULT 1"},
		{"fee_payments", "is_voided", "ALTER TABLE fee_payments ADD COLUMN is_voided TINYINT(1) DEFAULT 0"},
	}

	for _, m := range migrations {
		var colCount int
		db.QueryRow("SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?", m.table, m.column).Scan(&colCount)
		if colCount == 0 {
			db.Exec(m.alter)
		}
	}

	// Drop legacy UNIQUE index on fee_payments.receipt_no in MySQL if present
	var idxCount int
	if db.QueryRow(`SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'fee_payments' AND INDEX_NAME = 'receipt_no' AND NON_UNIQUE = 0`).Scan(&idxCount) == nil && idxCount > 0 {
		_, _ = db.Exec(`ALTER TABLE fee_payments DROP INDEX receipt_no`)
	}
}

func SeedDefaultData(db *sql.DB) {
	var countSettings int
	db.QueryRow("SELECT COUNT(*) FROM attendance_settings").Scan(&countSettings)
	if countSettings == 0 {
		if config.IsMySQL() {
			seedMySQLData(db)
		} else {
			seedSQLiteData(db)
		}
	}
	SeedSIAKADDefaults(db)
}

// SeedSIAKADDefaults ensures an active academic year exists and backfills active students into student_enrollments.
func SeedSIAKADDefaults(db *sql.DB) {
	var countAY int
	if err := db.QueryRow("SELECT COUNT(*) FROM academic_years").Scan(&countAY); err == nil && countAY == 0 {
		db.Exec(`INSERT INTO academic_years (name, semester, is_active, start_date, end_date, grading_locked) VALUES (?, ?, 1, '', '', 0)`,
			"2026/2027", 1)
	}

	var activeYear string
	var activeSem int
	if err := db.QueryRow("SELECT name, semester FROM academic_years WHERE is_active = 1 LIMIT 1").Scan(&activeYear, &activeSem); err == nil && activeYear != "" {
		if config.IsMySQL() {
			db.Exec(`INSERT IGNORE INTO student_enrollments (student_id, class_id, academic_year, semester, status)
				SELECT id, class_id, ?, ?, 'active' FROM students WHERE status = 'active' AND class_id IS NOT NULL AND class_id > 0`,
				activeYear, activeSem)
		} else {
			db.Exec(`INSERT OR IGNORE INTO student_enrollments (student_id, class_id, academic_year, semester, status)
				SELECT id, class_id, ?, ?, 'active' FROM students WHERE status = 'active' AND class_id IS NOT NULL AND class_id > 0`,
				activeYear, activeSem)
		}
	}
	_ = database.SyncPeriods(context.Background(), db, shared.DetectDialect(db))
}

func seedSQLiteData(db *sql.DB) {
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "arrival_start", "06:00")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "arrival_end", "07:15")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "departure_start", "15:30")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "departure_end", "17:00")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "onesender_api_url", "https://onesender.my.id/api/v1/messages")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "onesender_api_token", "")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "onesender_username", "")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "onesender_device_id", "")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "school_wa_phone", "")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_template_in", "Halo, Ananda {name} telah hadir di sekolah pada pukul {time}. Status: {status}.")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_template_late", "Halo, Ananda {name} terlambat hadir di sekolah pada pukul {time}.")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_template_out", "Halo, Ananda {name} telah pulang sekolah pada pukul {time}.")

	staffIn := "✅ KONFIRMASI KEDATANGAN GURU/STAF\n\nYth. Bapak/Ibu {teacher_name},\n\nPresensi {type} Anda pada hari {date} telah berhasil dicatat sistem.\n\n🕒 Pukul: {time} WIB\n\nSelamat bertugas dan semoga hari Anda menyenangkan!\n\n— Sistem Presensi Sekolah —"
	staffOut := "✅ KONFIRMASI KEPULANGAN GURU/STAF\n\nYth. Bapak/Ibu {teacher_name},\n\nPresensi {type} Anda pada hari {date} telah berhasil dicatat sistem.\n\n🕒 Pukul: {time} WIB\n\nTerima kasih atas dedikasi hari ini. Selamat beristirahat.\n\n— Sistem Presensi Sekolah —"

	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_template_staff_in", staffIn)
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_template_staff_out", staffOut)
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_image_link", "https://via.placeholder.com/150")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "dzuhur_start", "11:30")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "dzuhur_end", "13:00")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "ashar_start", "15:00")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "ashar_end", "16:00")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "birthday_enabled", "false")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "birthday_time", "08:00")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_template_birthday", "🎂🎉 Selamat Ulang Tahun, {name}! 🎉🎂\n\nSemoga tahun ini dipenuhi kebahagiaan!")
	db.Exec("INSERT INTO attendance_settings VALUES (?, ?)", "wa_image_birthday", "https://via.placeholder.com/300x300?text=Happy+Birthday")
	db.Exec("INSERT INTO school_settings VALUES (?, ?)", "work_days", "1,2,3,4,5")
}

func seedMySQLData(db *sql.DB) {
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "arrival_start", "06:00")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "arrival_end", "07:15")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "departure_start", "15:30")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "departure_end", "17:00")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "onesender_api_url", "https://onesender.my.id/api/v1/messages")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "onesender_api_token", "")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "onesender_username", "")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "onesender_device_id", "")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "school_wa_phone", "")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_template_in", "Halo, Ananda {name} telah hadir di sekolah pada pukul {time}. Status: {status}.")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_template_late", "Halo, Ananda {name} terlambat hadir di sekolah pada pukul {time}.")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_template_out", "Halo, Ananda {name} telah pulang sekolah pada pukul {time}.")

	staffIn := "✅ KONFIRMASI KEDATANGAN GURU/STAF\n\nYth. Bapak/Ibu {teacher_name},\n\nPresensi {type} Anda pada hari {date} telah berhasil dicatat sistem.\n\n🕒 Pukul: {time} WIB\n\nSelamat bertugas dan semoga hari Anda menyenangkan!\n\n— Sistem Presensi Sekolah —"
	staffOut := "✅ KONFIRMASI KEPULANGAN GURU/STAF\n\nYth. Bapak/Ibu {teacher_name},\n\nPresensi {type} Anda pada hari {date} telah berhasil dicatat sistem.\n\n🕒 Pukul: {time} WIB\n\nTerima kasih atas dedikasi hari ini. Selamat beristirahat.\n\n— Sistem Presensi Sekolah —"

	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_template_staff_in", staffIn)
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_template_staff_out", staffOut)
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_image_link", "https://via.placeholder.com/150")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "dzuhur_start", "11:30")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "dzuhur_end", "13:00")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "ashar_start", "15:00")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "ashar_end", "16:00")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "birthday_enabled", "false")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "birthday_time", "08:00")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_template_birthday", "🎂🎉 Selamat Ulang Tahun, {name}! 🎉🎂\n\nSemoga tahun ini dipenuhi kebahagiaan!")
	db.Exec("INSERT IGNORE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)", "wa_image_birthday", "https://via.placeholder.com/300x300?text=Happy+Birthday")
	db.Exec("INSERT IGNORE INTO school_settings (setting_key, setting_value) VALUES (?, ?)", "work_days", "1,2,3,4,5")
}

func SeedEnglishBadges(db *sql.DB) {
	var count int
	db.QueryRow("SELECT COUNT(*) FROM english_badges").Scan(&count)
	if count > 0 {
		return
	}
	badges := []struct {
		code, name, desc, icon, condType string
		condVal                          int
	}{
		{"first_submit", "First Step", "Submit setoran pertama", "🌱", "total_submissions", 1},
		{"streak_3", "3-Day Streak", "3 hari berturut-turut", "🔥", "streak", 3},
		{"streak_7", "Week Warrior", "7 hari berturut-turut", "⚡", "streak", 7},
		{"streak_30", "Monthly Master", "30 hari berturut-turut", "👑", "streak", 30},
		{"xp_100", "XP Hunter", "Kumpulkan 100 XP", "💎", "total_xp", 100},
		{"xp_500", "XP Legend", "Kumpulkan 500 XP", "🏆", "total_xp", 500},
		{"vocab_10", "Word Collector", "Submit 10 vocabulary", "📚", "vocab_submissions", 10},
		{"quiz_10", "Quiz Champion", "Jawab 10 quiz dengan benar", "🎯", "quiz_correct", 10},
		{"writing_10", "Writer", "Submit 10 tulisan", "✍️", "writing_submissions", 10},
	}
	for _, b := range badges {
		db.Exec(`INSERT OR IGNORE INTO english_badges (code, name, description, icon, condition_type, condition_value) VALUES (?, ?, ?, ?, ?, ?)`,
			b.code, b.name, b.desc, b.icon, b.condType, b.condVal)
	}
}

func SeedAttendanceInsights(db *sql.DB) {
	var count int
	db.QueryRow("SELECT COUNT(*) FROM attendance_insights").Scan(&count)
	if count > 0 {
		return
	}

	insights := []struct {
		category string
		message  string
	}{
		// Early messages
		{"early", "Kamu lebih cepat {minutes} menit dari hari kemarin. Pertahankan! 🎉"},
		{"early", "Hebat! Kamu datang {minutes} menit lebih awal. Good job! 👏"},
		{"early", "Wow! {minutes} menit lebih cepat dari kemarin. Amazing! ⚡"},
		{"early", "Keren! Hari ini kamu {minutes} menit lebih pagi. Keep going! 💪"},
		{"early", "Luar biasa! Lebih cepat {minutes} menit. Disiplin sekali! 🌟"},

		// On time messages
		{"ontime", "Tepat waktu seperti biasa. Keep it up! 💪"},
		{"ontime", "Konsisten! Terus pertahankan kedisiplinanmu. 🌟"},
		{"ontime", "Perfect timing! Kamu selalu on time. Excellent! ✨"},
		{"ontime", "Disiplin adalah kunci kesuksesan. Great! 🎯"},
		{"ontime", "Selalu tepat waktu, kamu memang bisa diandalkan! 💯"},

		// Late messages
		{"late", "Kamu terlambat {minutes} menit hari ini. Besok lebih awal ya! ⏰"},
		{"late", "Ayo, besok datang lebih pagi! Kamu bisa! 💪"},
		{"late", "Terlambat {minutes} menit. Mari perbaiki besok! 🚀"},
		{"late", "Besok coba berangkat lebih pagi ya. Semangat! ⚡"},
		{"late", "Jangan sampai terlambat lagi. Kamu pasti bisa! 🎯"},

		// Sick messages
		{"sick", "Semoga lekas sembuh ya! 🏥💚"},
		{"sick", "Istirahat yang cukup dan jaga kesehatan. Get well soon! 🌈"},
		{"sick", "Semoga cepat pulih dan bisa kembali sekolah. Stay strong! 💪"},
		{"sick", "Jaga kesehatan dan minum obat teratur. Semoga cepat sehat! 🙏"},
		{"sick", "Sakit memang tidak enak. Semoga segera sembuh! 💖"},

		// Permission messages
		{"permission", "Ada keperluan hari ini. Semoga lancar! 🙏"},
		{"permission", "Semoga urusannya berjalan lancar. 📝"},
		{"permission", "Take care dan sampai jumpa besok! 👋"},
		{"permission", "Semoga keperluan hari ini berjalan baik. See you! 🌟"},
		{"permission", "Hati-hati di jalan. Sampai jumpa lagi! 🚗"},
	}

	for _, ins := range insights {
		db.Exec(`INSERT INTO attendance_insights (category, message, is_active) VALUES (?, ?, 1)`,
			ins.category, ins.message)
	}
}
