package database

import (
	"context"
	"fmt"

	"nibasuperapps/internal/modules/shared"
)

func intColType(d shared.Dialect) string {
	if d.IsMySQL() {
		return "INT"
	}
	return "INTEGER"
}

func buildMigration001DDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	bigPK := d.BigIntAutoIncrementPK()
	intT := intColType(d)
	boolT := d.BooleanType()
	opts := d.TableOptions()

	return []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS roles (
			id %s,
			code VARCHAR(60) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			description TEXT,
			is_system %s NOT NULL DEFAULT 0
		)%s`, pk, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS permissions (
			id %s,
			code VARCHAR(120) NOT NULL UNIQUE,
			module VARCHAR(50) NOT NULL,
			description TEXT
		)%s`, pk, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS role_permissions (
			role_id %s NOT NULL,
			permission_id %s NOT NULL,
			PRIMARY KEY (role_id, permission_id),
			FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE,
			FOREIGN KEY (permission_id) REFERENCES permissions(id) ON DELETE CASCADE
		)%s`, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS users (
			id %s,
			staff_id %s NULL,
			username VARCHAR(100) NOT NULL UNIQUE,
			email VARCHAR(191) DEFAULT '',
			password_hash VARCHAR(255) NOT NULL,
			full_name VARCHAR(150) NOT NULL,
			is_active %s NOT NULL DEFAULT 1,
			must_change_password %s NOT NULL DEFAULT 0,
			last_login_at DATETIME NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)%s`, pk, intT, boolT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS user_sessions (
			token VARCHAR(128) PRIMARY KEY,
			user_id %s NOT NULL,
			ip_address VARCHAR(64) DEFAULT '',
			user_agent TEXT,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		)%s`, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS user_roles (
			user_id %s NOT NULL,
			role_id %s NOT NULL,
			PRIMARY KEY (user_id, role_id),
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE
		)%s`, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS unified_audit_logs (
			id %s,
			actor_type VARCHAR(30) NOT NULL,
			actor_id %s NOT NULL DEFAULT 0,
			actor_name VARCHAR(150) NOT NULL,
			action VARCHAR(50) NOT NULL,
			module VARCHAR(50) NOT NULL,
			entity_type VARCHAR(60) NOT NULL,
			entity_id %s NOT NULL DEFAULT 0,
			student_id %s NULL,
			old_values_json TEXT,
			new_values_json TEXT,
			reason TEXT,
			ip_address VARCHAR(64) DEFAULT '',
			user_agent TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)%s`, bigPK, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS data_privacy_consents (
			id %s,
			subject_type VARCHAR(20) NOT NULL CHECK (subject_type IN ('student', 'guardian', 'staff')),
			subject_id %s NOT NULL,
			consent_type VARCHAR(60) NOT NULL,
			is_granted %s NOT NULL DEFAULT 1 CHECK (is_granted IN (0, 1)),
			granted_by_name VARCHAR(150) DEFAULT '',
			source_channel VARCHAR(40) DEFAULT 'ppdb',
			granted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			revoked_at DATETIME NULL
		)%s`, pk, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS school_profile (
			id %s PRIMARY KEY CHECK (id = 1),
			npsn VARCHAR(16) NOT NULL DEFAULT '',
			nss VARCHAR(30) DEFAULT '',
			school_name VARCHAR(180) NOT NULL,
			school_status VARCHAR(20) NOT NULL DEFAULT 'Swasta' CHECK (school_status IN ('Swasta', 'Negeri')),
			foundation_name VARCHAR(180) DEFAULT '',
			accreditation_grade VARCHAR(5) DEFAULT 'A',
			accreditation_sk VARCHAR(100) DEFAULT '',
			npwp VARCHAR(40) DEFAULT '',
			address_street TEXT,
			kelurahan VARCHAR(100) DEFAULT '',
			kecamatan VARCHAR(100) DEFAULT '',
			city VARCHAR(100) DEFAULT '',
			province VARCHAR(100) DEFAULT '',
			postal_code VARCHAR(10) DEFAULT '',
			phone VARCHAR(30) DEFAULT '',
			email VARCHAR(191) DEFAULT '',
			website VARCHAR(191) DEFAULT '',
			logo_url VARCHAR(500) DEFAULT '',
			letterhead_url VARCHAR(500) DEFAULT '',
			headmaster_staff_id %s NULL,
			waka_kurikulum_staff_id %s NULL,
			treasurer_staff_id %s NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (headmaster_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			FOREIGN KEY (waka_kurikulum_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			FOREIGN KEY (treasurer_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)%s`, intT, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS school_work_days (
			day_of_week %s PRIMARY KEY CHECK (day_of_week BETWEEN 1 AND 7),
			is_work_day %s NOT NULL DEFAULT 1 CHECK (is_work_day IN (0, 1)),
			arrival_start VARCHAR(5) NOT NULL DEFAULT '06:00',
			arrival_end VARCHAR(5) NOT NULL DEFAULT '07:15',
			departure_start VARCHAR(5) NOT NULL DEFAULT '15:30',
			departure_end VARCHAR(5) NOT NULL DEFAULT '17:00'
		)%s`, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS feeder_schools (
			id %s,
			npsn VARCHAR(20) DEFAULT '',
			name VARCHAR(150) NOT NULL,
			school_type VARCHAR(20) DEFAULT 'SMP',
			city VARCHAR(100) DEFAULT '',
			is_partner %s NOT NULL DEFAULT 0,
			pic_name VARCHAR(120) DEFAULT '',
			pic_phone VARCHAR(30) DEFAULT ''
		)%s`, pk, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS guardians (
			id %s,
			nik VARCHAR(20) DEFAULT '',
			full_name VARCHAR(150) NOT NULL,
			gender VARCHAR(1) NOT NULL DEFAULT 'L' CHECK (gender IN ('L', 'P')),
			birth_year %s NULL CHECK (birth_year IS NULL OR (birth_year BETWEEN 1920 AND 2020)),
			birth_date DATE NULL,
			life_status VARCHAR(30) NOT NULL DEFAULT 'Masih Hidup' CHECK (life_status IN ('Masih Hidup', 'Meninggal', 'Tidak Diketahui')),
			education_level VARCHAR(50) DEFAULT '',
			occupation VARCHAR(120) DEFAULT '',
			monthly_income_range VARCHAR(60) DEFAULT '',
			special_needs VARCHAR(80) NOT NULL DEFAULT 'Tidak',
			phone VARCHAR(30) NOT NULL DEFAULT '',
			email VARCHAR(191) DEFAULT '',
			address TEXT,
			is_portal_active %s NOT NULL DEFAULT 1 CHECK (is_portal_active IN (0, 1)),
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)%s`, pk, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_guardians (
			id %s,
			student_id %s NOT NULL,
			guardian_id %s NOT NULL,
			relationship VARCHAR(30) NOT NULL CHECK (relationship IN ('ayah_kandung', 'ibu_kandung', 'wali', 'ayah_tiri', 'ibu_tiri')),
			guardian_relation_detail VARCHAR(60) DEFAULT '',
			is_primary_contact %s NOT NULL DEFAULT 0 CHECK (is_primary_contact IN (0, 1)),
			is_billing_contact %s NOT NULL DEFAULT 0 CHECK (is_billing_contact IN (0, 1)),
			has_custody %s NOT NULL DEFAULT 1 CHECK (has_custody IN (0, 1)),
			lives_with_student %s NOT NULL DEFAULT 1 CHECK (lives_with_student IN (0, 1)),
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (guardian_id) REFERENCES guardians(id) ON DELETE CASCADE,
			UNIQUE (student_id, guardian_id, relationship)
		)%s`, pk, intT, intT, boolT, boolT, boolT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_dapodik_profiles (
			student_id %s PRIMARY KEY,
			no_kk VARCHAR(20) DEFAULT '',
			birth_cert_reg_no VARCHAR(80) DEFAULT '',
			religion VARCHAR(30) NOT NULL DEFAULT 'Islam',
			citizenship VARCHAR(10) NOT NULL DEFAULT 'WNI' CHECK (citizenship IN ('WNI', 'WNA')),
			special_needs VARCHAR(100) NOT NULL DEFAULT 'Tidak',
			daily_language VARCHAR(60) DEFAULT 'Indonesia',
			child_order %s NOT NULL DEFAULT 1 CHECK (child_order >= 1),
			siblings_count %s NOT NULL DEFAULT 0 CHECK (siblings_count >= 0),
			address_street TEXT,
			rt VARCHAR(5) DEFAULT '',
			rw VARCHAR(5) DEFAULT '',
			hamlet VARCHAR(100) DEFAULT '',
			kelurahan VARCHAR(100) DEFAULT '',
			kecamatan VARCHAR(100) DEFAULT '',
			city VARCHAR(100) DEFAULT '',
			province VARCHAR(100) DEFAULT '',
			postal_code VARCHAR(10) DEFAULT '',
			latitude DECIMAL(10,7) NULL,
			longitude DECIMAL(10,7) NULL,
			residence_type VARCHAR(50) DEFAULT 'Bersama Orang Tua',
			transportation_mode VARCHAR(60) DEFAULT 'Kendaraan Pribadi',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)%s`, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_registrations (
			student_id %s PRIMARY KEY,
			registration_type VARCHAR(40) NOT NULL DEFAULT 'Siswa Baru' CHECK (registration_type IN ('Siswa Baru', 'Pindahan', 'Kembali Bersekolah')),
			enrollment_pathway VARCHAR(40) NOT NULL DEFAULT 'Reguler',
			enrolled_date DATE NULL,
			entry_academic_year VARCHAR(30) DEFAULT '',
			entry_class_name VARCHAR(50) DEFAULT '',
			feeder_school_id %s NULL,
			origin_school_name VARCHAR(150) DEFAULT '',
			prev_exam_participant_no VARCHAR(60) DEFAULT '',
			prev_diploma_no VARCHAR(80) DEFAULT '',
			prev_skhun_no VARCHAR(80) DEFAULT '',
			prev_diploma_year %s NULL,
			exit_date DATE NULL,
			exit_reason VARCHAR(40) DEFAULT '' CHECK (exit_reason IN ('', 'Lulus', 'Mutasi', 'Dikeluarkan', 'Mengundurkan Diri', 'Putus Sekolah', 'Wafat')),
			exit_note TEXT,
			smk_diploma_no VARCHAR(80) DEFAULT '',
			smk_diploma_date DATE NULL,
			smk_skhun_no VARCHAR(80) DEFAULT '',
			destination_after_exit VARCHAR(200) DEFAULT '',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (feeder_school_id) REFERENCES feeder_schools(id) ON DELETE SET NULL
		)%s`, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_periodic_records (
			id %s,
			student_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			measured_date DATE NOT NULL,
			height_cm DECIMAL(5,1) NULL CHECK (height_cm IS NULL OR height_cm > 0),
			weight_kg DECIMAL(5,1) NULL CHECK (weight_kg IS NULL OR weight_kg > 0),
			head_circumference_cm DECIMAL(5,1) NULL,
			distance_to_school_km DECIMAL(6,2) NULL CHECK (distance_to_school_km IS NULL OR distance_to_school_km >= 0),
			travel_time_minutes %s NULL CHECK (travel_time_minutes IS NULL OR travel_time_minutes >= 0),
			notes VARCHAR(255) DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			UNIQUE (student_id, academic_year_id)
		)%s`, pk, intT, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_welfare_programs (
			student_id %s PRIMARY KEY,
			has_kps_pkh %s NOT NULL DEFAULT 0 CHECK (has_kps_pkh IN (0, 1)),
			kps_pkh_number VARCHAR(60) DEFAULT '',
			has_kip %s NOT NULL DEFAULT 0 CHECK (has_kip IN (0, 1)),
			kip_number VARCHAR(60) DEFAULT '',
			kip_name VARCHAR(150) DEFAULT '',
			is_pip_eligible %s NOT NULL DEFAULT 0 CHECK (is_pip_eligible IN (0, 1)),
			pip_eligibility_reason VARCHAR(150) DEFAULT '',
			pip_bank_name VARCHAR(80) DEFAULT '',
			pip_bank_account_no VARCHAR(60) DEFAULT '',
			pip_bank_account_holder VARCHAR(150) DEFAULT '',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE
		)%s`, intT, boolT, boolT, boolT, opts),
	}
}

func migration001IAMAndBukuInduk() Migration {
	return Migration{
		Version: "001_v2_iam_and_buku_induk",
		Name:    "iam_rbac_audit_privacy_school_profile_and_buku_induk",
		SQLite:  buildMigration001DDL(shared.DialectSQLite),
		MySQL:   buildMigration001DDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			intT := intColType(dialect)

			// 1. Expand core `students` columns without breaking legacy columns.
			studentCols := []struct {
				col string
				def string
			}{
				{"nisn", "VARCHAR(20) DEFAULT ''"},
				{"nik", "VARCHAR(20) DEFAULT ''"},
				{"nickname", "VARCHAR(80) DEFAULT ''"},
				{"gender", "VARCHAR(1) NOT NULL DEFAULT '' CHECK (gender IN ('', 'L', 'P'))"},
				{"birth_place", "VARCHAR(100) DEFAULT ''"},
				{"birth_date", "DATE NULL"},
				{"email", "VARCHAR(191) DEFAULT ''"},
				{"major_id", intT + " NULL"},
				{"created_at", "DATETIME NULL"},
				{"updated_at", "DATETIME NULL"},
			}
			for _, sc := range studentCols {
				if err := AddColumnIfNotExists(ctx, exec, dialect, "students", sc.col, sc.def); err != nil {
					return err
				}
			}

			// 2. Expand `attendance_logs` with strict staff_id & leave_request_id FK targets.
			attCols := []struct {
				col string
				def string
			}{
				{"staff_id", intT + " NULL"},
				{"leave_request_id", intT + " NULL"},
				{"note", "TEXT"},
			}
			for _, ac := range attCols {
				if err := AddColumnIfNotExists(ctx, exec, dialect, "attendance_logs", ac.col, ac.def); err != nil {
					return err
				}
			}

			// 3. Create composite and lookup indexes idempotently on both SQLite & MySQL.
			indexes := []struct {
				table   string
				name    string
				columns string
				unique  bool
			}{
				{"user_sessions", "idx_user_sessions_expires", "expires_at", false},
				{"unified_audit_logs", "idx_audit_module_created", "module, created_at", false},
				{"unified_audit_logs", "idx_audit_student_created", "student_id, created_at", false},
				{"data_privacy_consents", "idx_privacy_subject", "subject_type, subject_id, consent_type", false},
				{"guardians", "idx_guardians_phone", "phone", false},
				{"guardians", "idx_guardians_nik", "nik", false},
				{"students", "idx_students_nis", "nis", false},
				{"students", "idx_students_nisn", "nisn", false},
				{"students", "idx_students_nik", "nik", false},
				{"attendance_logs", "idx_attendance_logs_staff_date", "staff_id, date", false},
				{"attendance_logs", "idx_attendance_logs_usertype_date", "user_type, date", false},
				{"attendance_logs", "idx_attendance_logs_student_date", "student_id, date", false},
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
