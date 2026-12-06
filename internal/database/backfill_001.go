package database

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/pkg/utils"
)

type roleSeed struct {
	Code        string
	Name        string
	Description string
}

type permSeed struct {
	Code        string
	Module      string
	Description string
}

var defaultRolesSeed = []roleSeed{
	{
		Code:        "superadmin",
		Name:        "Super Administrator",
		Description: "Akses penuh manajemen sistem, IAM, akademik, sarpras, & keuangan transisi; tanpa akses catatan rahasia BK/UKS.",
	},
	{
		Code:        "kepsek",
		Name:        "Kepala Sekolah",
		Description: "Monitoring eksekutif lintas modul, audit log, & persetujuan penghapusan poin.",
	},
	{
		Code:        "kurikulum",
		Name:        "Waka Kurikulum",
		Description: "Manajemen mata pelajaran, jadwal KBM, pengampu, kalender akademik, & laporan kurikulum.",
	},
	{
		Code:        "kesiswaan",
		Name:        "Waka Kesiswaan",
		Description: "Manajemen data siswa, Buku Induk, presensi, poin karakter, PPDB, & pembinaan umum.",
	},
	{
		Code:        "bk",
		Name:        "Guru BK / Konselor",
		Description: "Akses modul Wellbeing & Konseling 3-Tier, poin karakter, serta info medis darurat.",
	},
	{
		Code:        "uks",
		Name:        "Petugas UKS / Kesehatan",
		Description: "Manajemen rekam medis UKS, kunjungan kesehatan, & status darurat siswa.",
	},
	{
		Code:        "bendahara",
		Name:        "Staf Keuangan / Bendahara",
		Description: "Manajemen tagihan SPP, kasir pembayaran, tabungan siswa, pembukuan, & laporan keuangan.",
	},
	{
		Code:        "sarpras",
		Name:        "Staf Sarpras & Aset",
		Description: "Manajemen aset inventaris, peminjaman, tiket perawatan, & jadwal bel.",
	},
	{
		Code:        "tu",
		Name:        "Tata Usaha / Operator Dapodik",
		Description: "Pengelolaan Buku Induk Dapodik, registrasi siswa, presensi, & identitas resmi sekolah.",
	},
	{
		Code:        "operator_sholat",
		Name:        "Operator Presensi Sholat",
		Description: "Operator lapangan pencatatan presensi ibadah sholat berjamaah.",
	},
}

var defaultPermissionsSeed = []permSeed{
	// System & IAM
	{Code: "system.rbac.manage", Module: "system", Description: "Kelola akun pengguna, role, dan matriks hak akses"},
	{Code: "system.settings.manage", Module: "system", Description: "Kelola pengaturan sekolah, IoT, hari libur, dan integrasi AI/WA"},
	{Code: "system.backup.manage", Module: "system", Description: "Unduh backup dan pulihkan database sistem"},
	{Code: "system.audit.read", Module: "system", Description: "Lihat log audit keamanan dan akses data sensitif"},

	// Students & Buku Induk Dapodik
	{Code: "students.basic.read", Module: "students", Description: "Lihat profil dasar siswa (nama, NIS, kelas, kartu)"},
	{Code: "students.basic.write", Module: "students", Description: "Tambah, ubah, hapus, dan impor data dasar siswa"},
	{Code: "students.buku_induk.read", Module: "students", Description: "Lihat data lengkap Buku Induk Dapodik & orang tua/wali"},
	{Code: "students.buku_induk.write", Module: "students", Description: "Ubah data kependudukan, ayah/ibu/wali, periodik, KIP/PIP, & registrasi Buku Induk"},
	{Code: "students.buku_induk.print", Module: "students", Description: "Cetak Buku Induk Digital resmi peserta didik"},

	// Academic & Bell
	{Code: "academic.master.read", Module: "academic", Description: "Lihat master jurusan, kelas, mata pelajaran, & pengampu"},
	{Code: "academic.master.write", Module: "academic", Description: "Kelola master akademik, jadwal KBM, jurnal guru, rapor, PKL, & kartu ujian"},
	{Code: "academic.bell.manage", Module: "academic", Description: "Kelola jadwal bel otomatis, pustaka audio, & pengumuman"},

	// Attendance & Prayer
	{Code: "attendance.logs.read", Module: "attendance", Description: "Lihat presensi harian siswa & staf serta kalender kehadiran"},
	{Code: "attendance.logs.write", Module: "attendance", Description: "Catat presensi manual/bulk, izin siswa, & registrasi wajah"},
	{Code: "attendance.prayer.manage", Module: "attendance", Description: "Catat dan kelola laporan presensi sholat berjamaah"},

	// Pastoral / Points
	{Code: "pastoral.points.read", Module: "pastoral", Description: "Lihat profil poin karakter, prestasi, & pelanggaran siswa"},
	{Code: "pastoral.points.write", Module: "pastoral", Description: "Catat poin prestasi/pelanggaran, klaim poin, aturan, & reward"},
	{Code: "pastoral.points.delete", Module: "pastoral", Description: "Hapus riwayat catatan poin prestasi/pelanggaran"},

	// Wellbeing / BK (3-Tier Privacy)
	{Code: "wellbeing.general_note.read", Module: "wellbeing", Description: "Baca catatan pembinaan umum siswa (Tier 1)"},
	{Code: "wellbeing.general_note.write", Module: "wellbeing", Description: "Buat/ubah catatan pembinaan umum siswa (Tier 1)"},
	{Code: "wellbeing.counseling.read", Module: "wellbeing", Description: "Baca catatan konseling pribadi siswa (Tier 2)"},
	{Code: "wellbeing.counseling.write", Module: "wellbeing", Description: "Buat/ubah catatan konseling pribadi siswa (Tier 2)"},
	{Code: "wellbeing.safeguarding.read", Module: "wellbeing", Description: "Baca kasus perlindungan anak terproteksi ACL (Tier 3)"},
	{Code: "wellbeing.safeguarding.write", Module: "wellbeing", Description: "Kelola kasus perlindungan anak terproteksi ACL (Tier 3)"},

	// Medical / UKS
	{Code: "medical.records.read", Module: "medical", Description: "Baca rekam medis lengkap & kunjungan UKS siswa"},
	{Code: "medical.records.write", Module: "medical", Description: "Catat rekam medis & kunjungan UKS siswa"},
	{Code: "medical.emergency.read", Module: "medical", Description: "Lihat informasi alergi/darurat medis siswa"},

	// Finance
	{Code: "finance.invoices.read", Module: "finance", Description: "Lihat tagihan SPP, tarif, diskon, & kartu kontrol SPP"},
	{Code: "finance.invoices.write", Module: "finance", Description: "Kelola jenis tagihan, tarif, diskon, & generate tagihan massal"},
	{Code: "finance.payments.write", Module: "finance", Description: "Terima pembayaran kasir, checkout, cetak kuitansi, & void transaksi"},
	{Code: "finance.savings.read", Module: "finance", Description: "Lihat saldo & mutasi tabungan siswa"},
	{Code: "finance.savings.write", Module: "finance", Description: "Catat transaksi setoran & penarikan tabungan siswa"},
	{Code: "finance.reports.read", Module: "finance", Description: "Lihat dasbor keuangan, buku besar jurnal, & ekspor Excel"},
	{Code: "finance.expenses.write", Module: "finance", Description: "Catat pengeluaran operasional sekolah"},

	// PPDB
	{Code: "ppdb.applicants.read", Module: "ppdb", Description: "Lihat daftar pendaftar & periode PPDB Online"},
	{Code: "ppdb.applicants.write", Module: "ppdb", Description: "Kelola periode, verifikasi status, & konversi pendaftar PPDB ke siswa"},

	// Sarpras
	{Code: "sarpras.assets.read", Module: "sarpras", Description: "Lihat inventaris aset, lokasi, peminjaman, & tiket perawatan"},
	{Code: "sarpras.assets.write", Module: "sarpras", Description: "Kelola master aset, persetujuan peminjaman, & tiket perawatan"},

	// Reports
	{Code: "reports.general.read", Module: "reports", Description: "Lihat dan ekspor laporan operasional harian/mingguan/bulanan & English Quest"},
}

var defaultRolePermissionsMatrix = map[string][]string{
	// Superadmin IT: full operational access for v2.2 transition, ZERO access to wellbeing.* and medical.*
	"superadmin": {
		"system.rbac.manage", "system.settings.manage", "system.backup.manage", "system.audit.read",
		"students.basic.read", "students.basic.write", "students.buku_induk.read", "students.buku_induk.write", "students.buku_induk.print",
		"academic.master.read", "academic.master.write", "academic.bell.manage",
		"attendance.logs.read", "attendance.logs.write", "attendance.prayer.manage",
		"pastoral.points.read", "pastoral.points.write", "pastoral.points.delete",
		"finance.invoices.read", "finance.invoices.write", "finance.payments.write", "finance.savings.read", "finance.savings.write", "finance.reports.read", "finance.expenses.write",
		"ppdb.applicants.read", "ppdb.applicants.write",
		"sarpras.assets.read", "sarpras.assets.write",
		"reports.general.read",
	},
	"kepsek": {
		"system.audit.read",
		"students.basic.read", "students.buku_induk.read", "students.buku_induk.print",
		"academic.master.read",
		"attendance.logs.read",
		"pastoral.points.read", "pastoral.points.delete",
		"wellbeing.general_note.read", "wellbeing.counseling.read",
		"medical.records.read", "medical.emergency.read",
		"finance.invoices.read", "finance.savings.read", "finance.reports.read",
		"ppdb.applicants.read",
		"sarpras.assets.read",
		"reports.general.read",
	},
	"kurikulum": {
		"students.basic.read", "students.buku_induk.read",
		"academic.master.read", "academic.master.write", "academic.bell.manage",
		"attendance.logs.read",
		"reports.general.read",
	},
	"kesiswaan": {
		"students.basic.read", "students.basic.write", "students.buku_induk.read", "students.buku_induk.write", "students.buku_induk.print",
		"attendance.logs.read", "attendance.logs.write", "attendance.prayer.manage",
		"pastoral.points.read", "pastoral.points.write",
		"wellbeing.general_note.read", "wellbeing.general_note.write",
		"medical.emergency.read",
		"ppdb.applicants.read", "ppdb.applicants.write",
		"reports.general.read",
	},
	"bk": {
		"students.basic.read", "students.buku_induk.read",
		"attendance.logs.read",
		"pastoral.points.read", "pastoral.points.write",
		"wellbeing.general_note.read", "wellbeing.general_note.write",
		"wellbeing.counseling.read", "wellbeing.counseling.write",
		"wellbeing.safeguarding.read", "wellbeing.safeguarding.write",
		"medical.emergency.read",
		"reports.general.read",
	},
	"uks": {
		"students.basic.read",
		"attendance.logs.read",
		"medical.records.read", "medical.records.write", "medical.emergency.read",
	},
	"bendahara": {
		"students.basic.read",
		"finance.invoices.read", "finance.invoices.write", "finance.payments.write",
		"finance.savings.read", "finance.savings.write", "finance.reports.read", "finance.expenses.write",
		"ppdb.applicants.read",
	},
	"sarpras": {
		"sarpras.assets.read", "sarpras.assets.write",
		"academic.bell.manage",
	},
	"tu": {
		"system.settings.manage",
		"students.basic.read", "students.basic.write", "students.buku_induk.read", "students.buku_induk.write", "students.buku_induk.print",
		"academic.master.read", "academic.master.write",
		"attendance.logs.read", "attendance.logs.write",
		"ppdb.applicants.read", "ppdb.applicants.write",
		"reports.general.read",
	},
	"operator_sholat": {
		"students.basic.read",
		"attendance.prayer.manage",
	},
}

func migration001bIAMBackfill() Migration {
	return Migration{
		Version: "001b_v2_iam_buku_induk_backfill",
		Name:    "backfill_roles_users_guardians_attendance_and_workdays",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 1"},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return BackfillIAMAndBukuInduk(ctx, exec, dialect)
		},
	}
}

// BackfillIAMAndBukuInduk idempotently seeds default RBAC roles/permissions and
// migrates v1 admin, operators, guardians, student metadata, attendance FKs, and
// work days into the v2 schema without losing or duplicating records.
func BackfillIAMAndBukuInduk(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	if err := seedRolesAndPermissions(ctx, exec, dialect); err != nil {
		return fmt.Errorf("seed roles/permissions: %w", err)
	}
	if err := migrateAdminAndOperatorsToUsers(ctx, exec, dialect); err != nil {
		return fmt.Errorf("migrate admin/operators to users: %w", err)
	}
	if err := backfillStudentsAndGuardians(ctx, exec, dialect); err != nil {
		return fmt.Errorf("backfill students/guardians: %w", err)
	}
	if err := backfillAttendanceLogForeignKeys(ctx, exec, dialect); err != nil {
		return fmt.Errorf("backfill attendance_logs FKs: %w", err)
	}
	if err := backfillSchoolWorkDaysAndProfile(ctx, exec, dialect); err != nil {
		return fmt.Errorf("backfill school_work_days/school_profile: %w", err)
	}
	return nil
}

func tableExists(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect, table string) (bool, error) {
	if err := validateIdentifier(table); err != nil {
		return false, err
	}
	var count int
	if dialect.IsMySQL() {
		err := exec.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
			table,
		).Scan(&count)
		return count > 0, err
	}
	err := exec.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`,
		table,
	).Scan(&count)
	return count > 0, err
}

func seedRolesAndPermissions(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	ins := dialect.InsertIgnoreVerb()

	for _, r := range defaultRolesSeed {
		q := fmt.Sprintf(`%s INTO roles (code, name, description, is_system) VALUES (?, ?, ?, 1)`, ins)
		if _, err := exec.ExecContext(ctx, q, r.Code, r.Name, r.Description); err != nil {
			return err
		}
	}

	for _, p := range defaultPermissionsSeed {
		q := fmt.Sprintf(`%s INTO permissions (code, module, description) VALUES (?, ?, ?)`, ins)
		if _, err := exec.ExecContext(ctx, q, p.Code, p.Module, p.Description); err != nil {
			return err
		}
	}

	roleIDs, err := loadCodeIDMap(ctx, exec, "roles")
	if err != nil {
		return err
	}
	permIDs, err := loadCodeIDMap(ctx, exec, "permissions")
	if err != nil {
		return err
	}

	for roleCode, permCodes := range defaultRolePermissionsMatrix {
		roleID, ok := roleIDs[roleCode]
		if !ok {
			continue
		}
		for _, permCode := range permCodes {
			permID, ok := permIDs[permCode]
			if !ok {
				continue
			}
			q := fmt.Sprintf(`%s INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, ins)
			if _, err := exec.ExecContext(ctx, q, roleID, permID); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadCodeIDMap(ctx context.Context, exec shared.SQLExecutor, table string) (map[string]int, error) {
	if err := validateIdentifier(table); err != nil {
		return nil, err
	}
	rows, err := exec.QueryContext(ctx, fmt.Sprintf(`SELECT id, code FROM %s`, table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int)
	for rows.Next() {
		var id int
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		out[code] = id
	}
	return out, rows.Err()
}

func ensureBcryptHash(raw string) (string, error) {
	if strings.HasPrefix(raw, "$2a$") || strings.HasPrefix(raw, "$2b$") || strings.HasPrefix(raw, "$2y$") {
		return raw, nil
	}
	if raw == "" {
		raw = "changeme123"
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

func migrateAdminAndOperatorsToUsers(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	ins := dialect.InsertIgnoreVerb()
	roleIDs, err := loadCodeIDMap(ctx, exec, "roles")
	if err != nil {
		return err
	}

	// 1. Migrate configured admin_user from config.yaml -> users (superadmin)
	adminUsername := strings.ToLower(strings.TrimSpace(config.GetAdminUser()))
	if adminUsername == "" {
		adminUsername = "admin"
	}
	adminPass := config.GetAdminPass()
	mustChange := 0
	if adminUsername == "admin" && (adminPass == "" || adminPass == "admin123" || adminPass == "admin-secret-key-change-me") {
		mustChange = 1
	}
	adminHash, err := ensureBcryptHash(adminPass)
	if err != nil {
		return err
	}

	var existingAdminID int
	err = exec.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, adminUsername).Scan(&existingAdminID)
	if err == sql.ErrNoRows {
		q := fmt.Sprintf(`%s INTO users (username, email, password_hash, full_name, is_active, must_change_password) VALUES (?, '', ?, ?, 1, ?)`, ins)
		if _, err := exec.ExecContext(ctx, q, adminUsername, adminHash, "Administrator Sistem", mustChange); err != nil {
			return err
		}
		if err := exec.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, adminUsername).Scan(&existingAdminID); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	if superRoleID, ok := roleIDs["superadmin"]; ok && existingAdminID > 0 {
		q := fmt.Sprintf(`%s INTO user_roles (user_id, role_id) VALUES (?, ?)`, ins)
		if _, err := exec.ExecContext(ctx, q, existingAdminID, superRoleID); err != nil {
			return err
		}
	}

	// 2. Migrate rows from legacy `operators` table -> users (operator_sholat)
	hasOperators, err := tableExists(ctx, exec, dialect, "operators")
	if err != nil || !hasOperators {
		return err
	}

	type opRow struct {
		username string
		password string
		name     string
		isActive bool
	}
	rows, err := exec.QueryContext(ctx, `SELECT username, password, name, is_active FROM operators ORDER BY id ASC`)
	if err != nil {
		return err
	}
	var ops []opRow
	for rows.Next() {
		var op opRow
		if err := rows.Scan(&op.username, &op.password, &op.name, &op.isActive); err != nil {
			rows.Close()
			return err
		}
		ops = append(ops, op)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	opRoleID := roleIDs["operator_sholat"]
	for _, op := range ops {
		uname := strings.ToLower(strings.TrimSpace(op.username))
		if uname == "" {
			continue
		}
		fullName := strings.TrimSpace(op.name)
		if fullName == "" {
			fullName = uname
		}
		activeFlag := 0
		if op.isActive {
			activeFlag = 1
		}

		var uid int
		err := exec.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, uname).Scan(&uid)
		if err == sql.ErrNoRows {
			hash, herr := ensureBcryptHash(op.password)
			if herr != nil {
				return herr
			}
			q := fmt.Sprintf(`%s INTO users (username, email, password_hash, full_name, is_active, must_change_password) VALUES (?, '', ?, ?, ?, 0)`, ins)
			if _, err := exec.ExecContext(ctx, q, uname, hash, fullName, activeFlag); err != nil {
				return err
			}
			if err := exec.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, uname).Scan(&uid); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}

		// Do not add operator_sholat to the primary superadmin if usernames collided.
		if opRoleID > 0 && uid > 0 && uname != adminUsername {
			q := fmt.Sprintf(`%s INTO user_roles (user_id, role_id) VALUES (?, ?)`, ins)
			if _, err := exec.ExecContext(ctx, q, uid, opRoleID); err != nil {
				return err
			}
		}
	}

	return nil
}

func parseLegacyDate(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" {
		return "", false
	}
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	for _, layout := range []string{
		"2006-01-02",
		"02-01-2006",
		"02/01/2006",
		"2006/01/02",
		"2-1-2006",
		"2/1/2006",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func backfillStudentsAndGuardians(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	// 1. Copy students.nis_siswa -> students.nisn where missing
	if _, err := exec.ExecContext(ctx, `
		UPDATE students
		SET nisn = TRIM(nis_siswa)
		WHERE (nisn IS NULL OR nisn = '')
		  AND nis_siswa IS NOT NULL
		  AND TRIM(nis_siswa) != ''
	`); err != nil {
		return err
	}

	// 2. Copy students.birthday -> students.birth_date (validated YYYY-MM-DD)
	bRows, err := exec.QueryContext(ctx, `
		SELECT id, COALESCE(birthday, '')
		FROM students
		WHERE birth_date IS NULL
		  AND birthday IS NOT NULL
		  AND TRIM(birthday) != ''
	`)
	if err != nil {
		return err
	}
	type bdayItem struct {
		id  int
		raw string
	}
	var bdays []bdayItem
	for bRows.Next() {
		var item bdayItem
		if err := bRows.Scan(&item.id, &item.raw); err != nil {
			bRows.Close()
			return err
		}
		bdays = append(bdays, item)
	}
	if err := bRows.Err(); err != nil {
		bRows.Close()
		return err
	}
	bRows.Close()

	for _, item := range bdays {
		if formatted, ok := parseLegacyDate(item.raw); ok {
			if _, err := exec.ExecContext(ctx, `UPDATE students SET birth_date = ? WHERE id = ?`, formatted, item.id); err != nil {
				return err
			}
		}
	}

	// 3. Extract students.parent_phone & parent_name -> guardians & student_guardians (sibling-aware)
	sRows, err := exec.QueryContext(ctx, `
		SELECT id, COALESCE(parent_phone, ''), COALESCE(parent_name, '')
		FROM students
		ORDER BY id ASC
	`)
	if err != nil {
		return err
	}
	type stuParent struct {
		id    int
		phone string
		name  string
	}
	var stuList []stuParent
	for sRows.Next() {
		var sp stuParent
		if err := sRows.Scan(&sp.id, &sp.phone, &sp.name); err != nil {
			sRows.Close()
			return err
		}
		stuList = append(stuList, sp)
	}
	if err := sRows.Err(); err != nil {
		sRows.Close()
		return err
	}
	sRows.Close()

	ins := dialect.InsertIgnoreVerb()
	for _, sp := range stuList {
		normPhone := utils.FormatPhone(sp.phone)
		cleanName := strings.TrimSpace(sp.name)
		if normPhone == "" && cleanName == "" {
			continue
		}

		if normPhone == "" {
			// Name-only legacy row: keep strictly idempotent per student.
			var existingLinks int
			if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM student_guardians WHERE student_id = ?`, sp.id).Scan(&existingLinks); err != nil {
				return err
			}
			if existingLinks > 0 {
				continue
			}
			res, err := exec.ExecContext(
				ctx,
				`INSERT INTO guardians (full_name, gender, phone, is_portal_active) VALUES (?, 'L', '', 1)`,
				cleanName,
			)
			if err != nil {
				return err
			}
			gid, err := res.LastInsertId()
			if err != nil {
				return err
			}
			q := fmt.Sprintf(`%s INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact, is_billing_contact, has_custody, lives_with_student) VALUES (?, ?, 'wali', 1, 1, 1, 1)`, ins)
			if _, err := exec.ExecContext(ctx, q, sp.id, gid); err != nil {
				return err
			}
			continue
		}

		// Phone present: normalize and match existing guardian so siblings share 1 guardian_id.
		var guardianID int64
		var existingName string
		err := exec.QueryRowContext(
			ctx,
			`SELECT id, full_name FROM guardians WHERE phone = ? ORDER BY id ASC LIMIT 1`,
			normPhone,
		).Scan(&guardianID, &existingName)
		if err == sql.ErrNoRows {
			fullName := cleanName
			if fullName == "" {
				fullName = "Orang Tua / Wali"
			}
			res, err := exec.ExecContext(
				ctx,
				`INSERT INTO guardians (full_name, gender, phone, is_portal_active) VALUES (?, 'L', ?, 1)`,
				fullName, normPhone,
			)
			if err != nil {
				return err
			}
			guardianID, err = res.LastInsertId()
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if cleanName != "" && existingName == "Orang Tua / Wali" {
			if _, err := exec.ExecContext(ctx, `UPDATE guardians SET full_name = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, cleanName, guardianID); err != nil {
				return err
			}
		}

		// Prevent duplicate relationship rows if guardian was later categorized as ayah_kandung/ibu_kandung.
		var alreadyLinked int
		if err := exec.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM student_guardians WHERE student_id = ? AND guardian_id = ?`,
			sp.id, guardianID,
		).Scan(&alreadyLinked); err != nil {
			return err
		}
		if alreadyLinked > 0 {
			continue
		}

		q := fmt.Sprintf(`%s INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact, is_billing_contact, has_custody, lives_with_student) VALUES (?, ?, 'wali', 1, 1, 1, 1)`, ins)
		if _, err := exec.ExecContext(ctx, q, sp.id, guardianID); err != nil {
			return err
		}
	}

	return nil
}

func backfillAttendanceLogForeignKeys(ctx context.Context, exec shared.SQLExecutor, _ shared.Dialect) error {
	// Batch load staff identity lookup maps (no N+1).
	staffByID := make(map[int]bool)
	staffByRFID := make(map[string]int)
	staffByName := make(map[string]int)
	stRows, err := exec.QueryContext(ctx, `SELECT id, COALESCE(rfid_uid, ''), COALESCE(name, '') FROM staff`)
	if err != nil {
		return err
	}
	for stRows.Next() {
		var id int
		var rfid, name string
		if err := stRows.Scan(&id, &rfid, &name); err != nil {
			stRows.Close()
			return err
		}
		staffByID[id] = true
		if rfid = strings.TrimSpace(rfid); rfid != "" {
			staffByRFID[rfid] = id
		}
		if nameKey := strings.ToLower(strings.TrimSpace(name)); nameKey != "" {
			if _, exists := staffByName[nameKey]; !exists {
				staffByName[nameKey] = id
			}
		}
	}
	if err := stRows.Err(); err != nil {
		stRows.Close()
		return err
	}
	stRows.Close()

	// Batch load student identity lookup maps (no N+1).
	studentByRFID := make(map[string]int)
	studentByName := make(map[string]int)
	stuRows, err := exec.QueryContext(ctx, `SELECT id, COALESCE(rfid_uid, ''), COALESCE(name, '') FROM students`)
	if err != nil {
		return err
	}
	for stuRows.Next() {
		var id int
		var rfid, name string
		if err := stuRows.Scan(&id, &rfid, &name); err != nil {
			stuRows.Close()
			return err
		}
		if rfid = strings.TrimSpace(rfid); rfid != "" {
			studentByRFID[rfid] = id
		}
		if nameKey := strings.ToLower(strings.TrimSpace(name)); nameKey != "" {
			if _, exists := studentByName[nameKey]; !exists {
				studentByName[nameKey] = id
			}
		}
	}
	if err := stuRows.Err(); err != nil {
		stuRows.Close()
		return err
	}
	stuRows.Close()

	// Fetch candidate attendance_logs rows needing staff_id or student_id.
	logRows, err := exec.QueryContext(ctx, `
		SELECT id, student_id, staff_id, COALESCE(rfid_uid, ''), COALESCE(user_name, ''), COALESCE(user_type, '')
		FROM attendance_logs
		WHERE staff_id IS NULL OR student_id IS NULL OR student_id = 0
	`)
	if err != nil {
		return err
	}
	type logCandidate struct {
		id        int
		studentID sql.NullInt64
		staffID   sql.NullInt64
		rfid      string
		userName  string
		userType  string
	}
	var candidates []logCandidate
	for logRows.Next() {
		var lc logCandidate
		if err := logRows.Scan(&lc.id, &lc.studentID, &lc.staffID, &lc.rfid, &lc.userName, &lc.userType); err != nil {
			logRows.Close()
			return err
		}
		candidates = append(candidates, lc)
	}
	if err := logRows.Err(); err != nil {
		logRows.Close()
		return err
	}
	logRows.Close()

	for _, lc := range candidates {
		rfid := strings.TrimSpace(lc.rfid)
		nameKey := strings.ToLower(strings.TrimSpace(lc.userName))

		if strings.EqualFold(strings.TrimSpace(lc.userType), "Staff") {
			if lc.staffID.Valid && lc.staffID.Int64 > 0 {
				continue
			}
			resolvedStaffID := 0
			// v1 staff face/manual handlers temporarily wrote staffID into attendance_logs.student_id.
			if lc.studentID.Valid && lc.studentID.Int64 > 0 && staffByID[int(lc.studentID.Int64)] {
				resolvedStaffID = int(lc.studentID.Int64)
			} else if rfid != "" && staffByRFID[rfid] > 0 {
				resolvedStaffID = staffByRFID[rfid]
			} else if nameKey != "" && staffByName[nameKey] > 0 {
				resolvedStaffID = staffByName[nameKey]
			}
			if resolvedStaffID > 0 {
				if _, err := exec.ExecContext(ctx, `UPDATE attendance_logs SET staff_id = ? WHERE id = ?`, resolvedStaffID, lc.id); err != nil {
					return err
				}
			}
			continue
		}

		// Student branch
		if lc.studentID.Valid && lc.studentID.Int64 > 0 {
			continue
		}
		resolvedStudentID := 0
		if rfid != "" && studentByRFID[rfid] > 0 {
			resolvedStudentID = studentByRFID[rfid]
		} else if nameKey != "" && studentByName[nameKey] > 0 {
			resolvedStudentID = studentByName[nameKey]
		}
		if resolvedStudentID > 0 {
			if _, err := exec.ExecContext(ctx, `UPDATE attendance_logs SET student_id = ? WHERE id = ?`, resolvedStudentID, lc.id); err != nil {
				return err
			}
		}
	}

	return nil
}

func backfillSchoolWorkDaysAndProfile(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	workDaysStr := "1,2,3,4,5"
	if ok, _ := tableExists(ctx, exec, dialect, "school_settings"); ok {
		var raw string
		if err := exec.QueryRowContext(ctx, `SELECT setting_value FROM school_settings WHERE setting_key = 'work_days'`).Scan(&raw); err == nil && strings.TrimSpace(raw) != "" {
			workDaysStr = raw
		}
	}

	arrStart, arrEnd, depStart, depEnd := "06:00", "07:15", "15:30", "17:00"
	if ok, _ := tableExists(ctx, exec, dialect, "attendance_settings"); ok {
		rows, err := exec.QueryContext(ctx, `SELECT setting_key, COALESCE(setting_value, '') FROM attendance_settings WHERE setting_key IN ('arrival_start','arrival_end','departure_start','departure_end')`)
		if err == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil && strings.TrimSpace(v) != "" {
					switch k {
					case "arrival_start":
						arrStart = strings.TrimSpace(v)
					case "arrival_end":
						arrEnd = strings.TrimSpace(v)
					case "departure_start":
						depStart = strings.TrimSpace(v)
					case "departure_end":
						depEnd = strings.TrimSpace(v)
					}
				}
			}
			rows.Close()
		}
	}

	activeDays := make(map[int]bool)
	for _, token := range strings.Split(workDaysStr, ",") {
		if day, err := strconv.Atoi(strings.TrimSpace(token)); err == nil && day >= 1 && day <= 7 {
			activeDays[day] = true
		}
	}

	ins := dialect.InsertIgnoreVerb()
	for day := 1; day <= 7; day++ {
		isWork := 0
		if activeDays[day] {
			isWork = 1
		}
		q := fmt.Sprintf(`%s INTO school_work_days (day_of_week, is_work_day, arrival_start, arrival_end, departure_start, departure_end) VALUES (?, ?, ?, ?, ?, ?)`, ins)
		if _, err := exec.ExecContext(ctx, q, day, isWork, arrStart, arrEnd, depStart, depEnd); err != nil {
			return err
		}
	}

	schoolName := "SMK NIBA Business School"
	if ok, _ := tableExists(ctx, exec, dialect, "school_settings"); ok {
		var customName string
		if err := exec.QueryRowContext(ctx, `SELECT setting_value FROM school_settings WHERE setting_key = 'school_name'`).Scan(&customName); err == nil && strings.TrimSpace(customName) != "" {
			schoolName = strings.TrimSpace(customName)
		}
	}
	qProfile := fmt.Sprintf(`%s INTO school_profile (id, school_name, school_status, accreditation_grade) VALUES (1, ?, 'Swasta', 'A')`, ins)
	if _, err := exec.ExecContext(ctx, qProfile, schoolName); err != nil {
		return err
	}

	return nil
}
