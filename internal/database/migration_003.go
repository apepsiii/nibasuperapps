package database

import (
	"context"
	"fmt"

	"nibasuperapps/internal/modules/shared"
)

func buildMigration003DDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	boolT := d.BooleanType()
	opts := d.TableOptions()

	return []string{
		// Ensure baseline v1 extracurriculars exists even in minimal test databases before FK references.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS extracurriculars (
			id %s,
			name VARCHAR(120) NOT NULL UNIQUE,
			coach_staff_id %s NULL,
			is_active %s NOT NULL DEFAULT 1,
			max_quota %s NOT NULL DEFAULT 30,
			category VARCHAR(60) NOT NULL DEFAULT 'umum',
			schedule_info VARCHAR(150) DEFAULT '',
			description TEXT,
			FOREIGN KEY (coach_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)%s`, pk, intT, boolT, intT, opts),

		// 1. Wellbeing & Konseling BK (3-Tier + ACL)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS wellbeing_cases (
			id %s,
			case_code VARCHAR(40) NOT NULL UNIQUE,
			student_id %s NOT NULL,
			category VARCHAR(50) NOT NULL,
			sensitivity_tier %s NOT NULL DEFAULT 2 CHECK (sensitivity_tier IN (1, 2, 3)),
			status VARCHAR(30) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'monitoring', 'referred', 'closed')),
			opened_by_user_id %s NOT NULL,
			lead_counselor_user_id %s NULL,
			summary_neutral VARCHAR(255) DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (opened_by_user_id) REFERENCES users(id),
			FOREIGN KEY (lead_counselor_user_id) REFERENCES users(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS wellbeing_notes (
			id %s,
			case_id %s NOT NULL,
			author_user_id %s NOT NULL,
			note_type VARCHAR(30) NOT NULL DEFAULT 'counseling',
			note_body TEXT NOT NULL,
			follow_up_action TEXT,
			is_encrypted %s NOT NULL DEFAULT 0 CHECK (is_encrypted IN (0, 1)),
			recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (case_id) REFERENCES wellbeing_cases(id) ON DELETE CASCADE,
			FOREIGN KEY (author_user_id) REFERENCES users(id)
		)%s`, pk, intT, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS wellbeing_case_acl (
			case_id %s NOT NULL,
			user_id %s NOT NULL,
			access_level VARCHAR(20) NOT NULL DEFAULT 'read' CHECK (access_level IN ('read', 'write')),
			granted_by_user_id %s NOT NULL,
			granted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (case_id, user_id),
			FOREIGN KEY (case_id) REFERENCES wellbeing_cases(id) ON DELETE CASCADE,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			FOREIGN KEY (granted_by_user_id) REFERENCES users(id)
		)%s`, intT, intT, intT, opts),

		// 2. Medical Centre (UKS & Rekam Medis)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_medical_profiles (
			student_id %s PRIMARY KEY,
			blood_type VARCHAR(5) DEFAULT '' CHECK (blood_type IN ('', 'A', 'B', 'AB', 'O')),
			rhesus VARCHAR(5) DEFAULT '' CHECK (rhesus IN ('', '+', '-')),
			allergies TEXT,
			chronic_conditions TEXT,
			immunization_notes TEXT,
			medication_permission %s NOT NULL DEFAULT 1 CHECK (medication_permission IN (0, 1)),
			emergency_notes TEXT,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)%s`, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS uks_visit_logs (
			id %s,
			student_id %s NOT NULL,
			visited_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			complaints TEXT NOT NULL,
			vital_signs TEXT,
			treatment_given TEXT,
			outcome VARCHAR(40) NOT NULL DEFAULT 'returned_to_class' CHECK (outcome IN ('returned_to_class', 'rest_at_uks', 'sent_home', 'hospital_referral')),
			notified_parent %s NOT NULL DEFAULT 0 CHECK (notified_parent IN (0, 1)),
			handled_by_user_id %s NOT NULL,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (handled_by_user_id) REFERENCES users(id)
		)%s`, pk, intT, boolT, intT, opts),

		// 3. Izin Medis PJOK & Praktik Bengkel
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_activity_exemptions (
			id %s,
			student_id %s NOT NULL,
			exemption_scope VARCHAR(40) NOT NULL CHECK (exemption_scope IN ('pjok', 'praktik_bengkel', 'upacara', 'all_physical')),
			start_date DATE NOT NULL,
			end_date DATE NOT NULL,
			reason TEXT NOT NULL,
			medical_note_url VARCHAR(500) DEFAULT '',
			issued_by_user_id %s NOT NULL,
			is_active %s NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			CHECK (end_date >= start_date),
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (issued_by_user_id) REFERENCES users(id)
		)%s`, pk, intT, intT, boolT, opts),

		// 4. Sanksi Formal (SP1/SP2/SP3, Skorsing, Mutasi, Pengeluaran)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_disciplinary_actions (
			id %s,
			student_id %s NOT NULL,
			action_type VARCHAR(40) NOT NULL CHECK (action_type IN ('sp1', 'sp2', 'sp3', 'suspension', 'expulsion', 'withdrawal')),
			letter_number VARCHAR(80) DEFAULT '',
			start_date DATE NOT NULL,
			end_date DATE NULL,
			reason TEXT NOT NULL,
			attachment_url VARCHAR(500) DEFAULT '',
			parent_acknowledged %s NOT NULL DEFAULT 0 CHECK (parent_acknowledged IN (0, 1)),
			issued_by_user_id %s NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			CHECK (end_date IS NULL OR end_date >= start_date),
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (issued_by_user_id) REFERENCES users(id)
		)%s`, pk, intT, boolT, intT, opts),

		// 5. Custom Student Registers (Kohort Khusus)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS custom_registers (
			id %s,
			code VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			category VARCHAR(50) NOT NULL DEFAULT 'general',
			description TEXT,
			is_active %s NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1))
		)%s`, pk, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS custom_register_members (
			register_id %s NOT NULL,
			student_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			notes TEXT,
			added_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (register_id, student_id, academic_year_id),
			FOREIGN KEY (register_id) REFERENCES custom_registers(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
		)%s`, intT, intT, intT, opts),

		// 6. Ekstrakurikuler Penuh (Kuota, Pendaftaran, & Presensi)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS extracurricular_enrollments (
			id %s,
			extracurricular_id %s NOT NULL,
			student_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'withdrawn')),
			enrolled_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (extracurricular_id) REFERENCES extracurriculars(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			UNIQUE (extracurricular_id, student_id, academic_year_id)
		)%s`, pk, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS extracurricular_attendances (
			id %s,
			extracurricular_id %s NOT NULL,
			session_date DATE NOT NULL,
			student_id %s NOT NULL,
			status VARCHAR(5) NOT NULL DEFAULT 'H' CHECK (status IN ('H', 'S', 'I', 'A')),
			notes VARCHAR(255) DEFAULT '',
			marked_by_staff_id %s NULL,
			FOREIGN KEY (extracurricular_id) REFERENCES extracurriculars(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (marked_by_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			UNIQUE (extracurricular_id, session_date, student_id)
		)%s`, pk, intT, intT, intT, opts),

		// 7. Modul Islam Terpadu: Tahfidz & Mutabaah Yaumiyah
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_tahfidz_logs (
			id %s,
			student_id %s NOT NULL,
			recorded_date DATE NOT NULL,
			surah_name VARCHAR(80) NOT NULL,
			ayat_start %s NOT NULL CHECK (ayat_start > 0),
			ayat_end %s NOT NULL,
			juz %s NOT NULL DEFAULT 30 CHECK (juz BETWEEN 1 AND 30),
			submission_type VARCHAR(20) NOT NULL DEFAULT 'ziyadah' CHECK (submission_type IN ('ziyadah', 'murajaah', 'tasmi', 'mutabaah')),
			quality_grade VARCHAR(20) DEFAULT 'Lancar',
			notes TEXT,
			mentor_staff_id %s NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			CHECK (ayat_end >= ayat_start),
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (mentor_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, intT, intT, opts),
	}
}

func migration003PastoralWellbeingMedical() Migration {
	return Migration{
		Version: "003_v2_pastoral_wellbeing_medical",
		Name:    "domain_d_wellbeing_medical_exemptions_disciplinary_registers_ekskul_tahfidz",
		SQLite:  buildMigration003DDL(shared.DialectSQLite),
		MySQL:   buildMigration003DDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			intT := intColType(dialect)

			// Expand existing v1 `extracurriculars` table idempotently with quota & metadata.
			ekskulCols := []struct {
				col string
				def string
			}{
				{"max_quota", intT + " NOT NULL DEFAULT 30"},
				{"category", "VARCHAR(60) NOT NULL DEFAULT 'umum'"},
				{"schedule_info", "VARCHAR(150) DEFAULT ''"},
				{"description", "TEXT"},
			}
			for _, ec := range ekskulCols {
				if err := AddColumnIfNotExists(ctx, exec, dialect, "extracurriculars", ec.col, ec.def); err != nil {
					return err
				}
			}

			// Create composite & SARGable lookup indexes across Domain D tables.
			indexes := []struct {
				table   string
				name    string
				columns string
				unique  bool
			}{
				{"wellbeing_cases", "idx_wellbeing_student_status", "student_id, status, sensitivity_tier", false},
				{"wellbeing_cases", "idx_wellbeing_tier_updated", "sensitivity_tier, updated_at", false},
				{"wellbeing_notes", "idx_wellbeing_notes_case", "case_id, id", false},
				{"uks_visit_logs", "idx_uks_visit_student_date", "student_id, visited_at", false},
				{"uks_visit_logs", "idx_uks_visit_date", "visited_at", false},
				{"student_activity_exemptions", "idx_exemptions_student_dates", "student_id, is_active, start_date, end_date", false},
				{"student_disciplinary_actions", "idx_disciplinary_student_date", "student_id, start_date", false},
				{"extracurricular_enrollments", "idx_ekskul_enroll_lookup", "extracurricular_id, academic_year_id, status", false},
				{"extracurricular_attendances", "idx_ekskul_att_session", "extracurricular_id, session_date", false},
				{"student_tahfidz_logs", "idx_tahfidz_student_date", "student_id, recorded_date", false},
				{"student_tahfidz_logs", "idx_tahfidz_type_date", "submission_type, recorded_date", false},
			}
			for _, idx := range indexes {
				if err := CreateIndexIfNotExists(ctx, exec, dialect, idx.table, idx.name, idx.columns, idx.unique); err != nil {
					return err
				}
			}

			return nil
		},
	}
}

var pastoralPermissionsSeed = []permSeed{
	{Code: "medical.exemption.read", Module: "medical", Description: "Lihat data dispensasi PJOK, upacara, & praktik bengkel siswa"},
	{Code: "medical.exemption.write", Module: "medical", Description: "Kelola dispensasi PJOK, upacara, & praktik bengkel siswa"},
	{Code: "pastoral.disciplinary.read", Module: "pastoral", Description: "Lihat riwayat sanksi formal (SP1/SP2/SP3/Skorsing)"},
	{Code: "pastoral.disciplinary.write", Module: "pastoral", Description: "Catat dan kelola sanksi formal (SP1/SP2/SP3/Skorsing)"},
	{Code: "pastoral.register.read", Module: "pastoral", Description: "Lihat kohort & register khusus siswa (KIP/PIP, Beasiswa, LKS)"},
	{Code: "pastoral.register.write", Module: "pastoral", Description: "Kelola kohort & keanggotaan register khusus siswa"},
	{Code: "pastoral.extracurricular.read", Module: "pastoral", Description: "Lihat pendaftaran ekstrakurikuler berkuota & presensi kegiatan"},
	{Code: "pastoral.extracurricular.write", Module: "pastoral", Description: "Kelola pendaftaran ekstrakurikuler berkuota & presensi kegiatan"},
	{Code: "pastoral.tahfidz.read", Module: "pastoral", Description: "Lihat setoran hafalan Tahfidz & Mutabaah Yaumiyah siswa"},
	{Code: "pastoral.tahfidz.write", Module: "pastoral", Description: "Catat dan kelola setoran hafalan Tahfidz & Mutabaah Yaumiyah"},
}

// Keep superadmin & bendahara strictly ZERO-access to wellbeing.* and medical.*!
var pastoralRoleMatrix = map[string][]string{
	"superadmin": {
		"pastoral.disciplinary.read", "pastoral.disciplinary.write",
		"pastoral.register.read", "pastoral.register.write",
		"pastoral.extracurricular.read", "pastoral.extracurricular.write",
		"pastoral.tahfidz.read", "pastoral.tahfidz.write",
	},
	"kepsek": {
		"medical.exemption.read",
		"pastoral.disciplinary.read", "pastoral.register.read",
		"pastoral.extracurricular.read", "pastoral.tahfidz.read",
	},
	"kurikulum": {
		"medical.exemption.read",
		"pastoral.extracurricular.read", "pastoral.extracurricular.write",
		"pastoral.tahfidz.read",
	},
	"kesiswaan": {
		"medical.exemption.read",
		"pastoral.disciplinary.read", "pastoral.disciplinary.write",
		"pastoral.register.read", "pastoral.register.write",
		"pastoral.extracurricular.read", "pastoral.extracurricular.write",
		"pastoral.tahfidz.read", "pastoral.tahfidz.write",
	},
	"bk": {
		"medical.exemption.read",
		"pastoral.disciplinary.read", "pastoral.disciplinary.write",
		"pastoral.register.read", "pastoral.tahfidz.read",
	},
	"uks": {
		"medical.exemption.read", "medical.exemption.write",
	},
	"tu": {
		"pastoral.register.read", "pastoral.register.write",
		"pastoral.extracurricular.read",
	},
	"bendahara": {
		"pastoral.register.read",
	},
}

var defaultCustomRegistersSeed = []struct {
	Code        string
	Name        string
	Category    string
	Description string
}{
	{Code: "KIP_PIP", Name: "Penerima KIP / PIP", Category: "welfare", Description: "Kohort siswa penerima Program Indonesia Pintar / KIP"},
	{Code: "BEASISWA", Name: "Beasiswa Prestasi & Yayasan", Category: "scholarship", Description: "Kohort penerima beasiswa akademik/non-akademik"},
	{Code: "LKS", Name: "Kontingen LKS & Olimpiade", Category: "competition", Description: "Kohort siswa delegasi Lomba Kompetensi Siswa SMK & olimpiade"},
	{Code: "TAHFIDZ", Name: "Program Unggulan Tahfidz", Category: "islamic", Description: "Kohort khusus pembinaan tahfidz intensif"},
}

func migration003bPastoralPermissionsBackfill() Migration {
	return Migration{
		Version: "003b_v2_pastoral_permissions_backfill",
		Name:    "seed_pastoral_medical_tahfidz_permissions_and_default_registers",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 1"},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return BackfillPastoralPermissionsAndDefaults(ctx, exec, dialect)
		},
	}
}

// BackfillPastoralPermissionsAndDefaults idempotently seeds Epic 5 granular permissions,
// assigns safe role defaults (preserving superadmin/bendahara zero-access on wellbeing.* and medical.*),
// and ensures baseline custom_registers cohorts exist.
func BackfillPastoralPermissionsAndDefaults(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	ins := dialect.InsertIgnoreVerb()

	for _, p := range pastoralPermissionsSeed {
		if _, err := exec.ExecContext(ctx,
			fmt.Sprintf(`%s INTO permissions (code, module, description) VALUES (?, ?, ?)`, ins),
			p.Code, p.Module, p.Description,
		); err != nil {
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

	for roleCode, perms := range pastoralRoleMatrix {
		roleID, ok := roleIDs[roleCode]
		if !ok {
			continue
		}
		for _, permCode := range perms {
			permID, ok := permIDs[permCode]
			if !ok {
				continue
			}
			if _, err := exec.ExecContext(ctx,
				fmt.Sprintf(`%s INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, ins),
				roleID, permID,
			); err != nil {
				return err
			}
		}
	}

	for _, reg := range defaultCustomRegistersSeed {
		if _, err := exec.ExecContext(ctx,
			fmt.Sprintf(`%s INTO custom_registers (code, name, category, description, is_active) VALUES (?, ?, ?, ?, 1)`, ins),
			reg.Code, reg.Name, reg.Category, reg.Description,
		); err != nil {
			return err
		}
	}

	return nil
}
