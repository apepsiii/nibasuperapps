package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

func buildMigration002DDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	boolT := d.BooleanType()
	opts := d.TableOptions()

	return []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS staff_hr_profiles (
			staff_id %s PRIMARY KEY,
			nik VARCHAR(30) DEFAULT '',
			nuptk VARCHAR(30) DEFAULT '',
			niy_nigk VARCHAR(40) DEFAULT '',
			nrg VARCHAR(30) DEFAULT '',
			npwp VARCHAR(30) DEFAULT '',
			email VARCHAR(191) DEFAULT '',
			birth_place VARCHAR(100) DEFAULT '',
			birth_date DATE NULL,
			address TEXT,
			ptk_type VARCHAR(50) NOT NULL DEFAULT 'Guru Mapel',
			employment_status VARCHAR(40) NOT NULL DEFAULT 'GTY',
			job_title VARCHAR(100) DEFAULT '',
			department VARCHAR(80) DEFAULT '',
			tmt_pengangkatan DATE NULL,
			join_date DATE NULL,
			contract_end_date DATE NULL,
			base_teaching_hours %s NOT NULL DEFAULT 24 CHECK (base_teaching_hours >= 0),
			last_education VARCHAR(60) DEFAULT '',
			major_education VARCHAR(120) DEFAULT '',
			is_certified_educator %s NOT NULL DEFAULT 0 CHECK (is_certified_educator IN (0, 1)),
			bank_name VARCHAR(60) DEFAULT '',
			bank_account_no VARCHAR(60) DEFAULT '',
			emergency_contact_name VARCHAR(120) DEFAULT '',
			emergency_contact_phone VARCHAR(30) DEFAULT '',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
		)%s`, intT, intT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS staff_documents (
			id %s,
			staff_id %s NOT NULL,
			doc_type VARCHAR(50) NOT NULL,
			title VARCHAR(150) NOT NULL,
			doc_number VARCHAR(100) DEFAULT '',
			issue_date DATE NULL,
			expiry_date DATE NULL,
			file_url VARCHAR(500) DEFAULT '',
			file_key VARCHAR(500) DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE
		)%s`, pk, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS staff_leave_requests (
			id %s,
			staff_id %s NOT NULL,
			leave_type VARCHAR(40) NOT NULL,
			start_date DATE NOT NULL,
			end_date DATE NOT NULL,
			reason TEXT NOT NULL,
			attachment_url VARCHAR(500) DEFAULT '',
			status VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
			approved_by_user_id %s NULL,
			approved_at DATETIME NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			CHECK (end_date >= start_date),
			FOREIGN KEY (staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			FOREIGN KEY (approved_by_user_id) REFERENCES users(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS rooms (
			id %s,
			code VARCHAR(30) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			room_type VARCHAR(40) NOT NULL DEFAULT 'classroom',
			capacity %s NOT NULL DEFAULT 36,
			asset_location_id %s NULL,
			is_schedulable %s NOT NULL DEFAULT 1 CHECK (is_schedulable IN (0, 1)),
			is_active %s NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
			FOREIGN KEY (asset_location_id) REFERENCES asset_locations(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, boolT, boolT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS subject_departments (
			id %s,
			code VARCHAR(30) NOT NULL UNIQUE,
			name VARCHAR(120) NOT NULL,
			head_staff_id %s NULL,
			FOREIGN KEY (head_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)%s`, pk, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS teacher_cover_assignments (
			id %s,
			cover_date DATE NOT NULL,
			timetable_id %s NOT NULL,
			absent_staff_id %s NOT NULL,
			substitute_staff_id %s NULL,
			staff_leave_id %s NULL,
			status VARCHAR(30) NOT NULL DEFAULT 'needed' CHECK (status IN ('needed', 'assigned', 'completed', 'cancelled')),
			instruction_note TEXT,
			assigned_by_user_id %s NULL,
			notified_at DATETIME NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (timetable_id) REFERENCES class_timetables(id) ON DELETE CASCADE,
			FOREIGN KEY (absent_staff_id) REFERENCES staff(id) ON DELETE CASCADE,
			FOREIGN KEY (substitute_staff_id) REFERENCES staff(id) ON DELETE SET NULL,
			FOREIGN KEY (staff_leave_id) REFERENCES staff_leave_requests(id) ON DELETE SET NULL,
			FOREIGN KEY (assigned_by_user_id) REFERENCES users(id) ON DELETE SET NULL,
			UNIQUE (cover_date, timetable_id)
		)%s`, pk, intT, intT, intT, intT, intT, opts),
	}
}

func migration002HRRoomsAndCover() Migration {
	return Migration{
		Version: "002_v2_hr_rooms_cover",
		Name:    "hr_staff_profiles_leave_rooms_departments_and_cover_manager",
		SQLite:  buildMigration002DDL(shared.DialectSQLite),
		MySQL:   buildMigration002DDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			intT := intColType(dialect)
			boolT := dialect.BooleanType()

			type colDef struct {
				col string
				def string
			}
			alterIfTableExists := func(table string, cols []colDef) error {
				exists, err := tableExists(ctx, exec, dialect, table)
				if err != nil || !exists {
					return err
				}
				for _, c := range cols {
					if err := AddColumnIfNotExists(ctx, exec, dialect, table, c.col, c.def); err != nil {
						return err
					}
				}
				return nil
			}

			// 1. Standardize majors (Spektrum Keahlian SMK)
			if err := alterIfTableExists("majors", []colDef{
				{"code", "VARCHAR(20) DEFAULT ''"},
				{"bidang_keahlian", "VARCHAR(150) DEFAULT ''"},
				{"program_keahlian", "VARCHAR(150) DEFAULT ''"},
				{"konsentrasi_keahlian", "VARCHAR(180) DEFAULT ''"},
				{"study_duration_years", intT + " NOT NULL DEFAULT 3"},
				{"head_of_program_staff_id", intT + " NULL"},
				{"is_active", boolT + " NOT NULL DEFAULT 1"},
			}); err != nil {
				return err
			}

			// 2. Standardize classes (explicit grade_level & rombel_type)
			if err := alterIfTableExists("classes", []colDef{
				{"grade_level", "VARCHAR(5) NOT NULL DEFAULT 'X' CHECK (grade_level IN ('X', 'XI', 'XII', 'XIII'))"},
				{"rombel_type", "VARCHAR(30) NOT NULL DEFAULT 'reguler'"},
				{"default_room_id", intT + " NULL"},
				{"max_capacity", intT + " NOT NULL DEFAULT 36"},
			}); err != nil {
				return err
			}

			// 3. Standardize subjects (Kurikulum Merdeka & urutan e-Rapor SMK)
			if err := alterIfTableExists("subjects", []colDef{
				{"department_id", intT + " NULL"},
				{"curriculum_group", "VARCHAR(30) NOT NULL DEFAULT 'kejuruan'"},
				{"rapor_sort_order", intT + " NOT NULL DEFAULT 99"},
				{"weekly_jp", intT + " NOT NULL DEFAULT 2"},
				{"parent_subject_id", intT + " NULL"},
			}); err != nil {
				return err
			}

			// 4. Standardize teacher_assignments (Team Teaching + JP + SK Mengajar)
			if err := alterIfTableExists("teacher_assignments", []colDef{
				{"teaching_role", "VARCHAR(20) NOT NULL DEFAULT 'primary'"},
				{"weekly_jp", intT + " NOT NULL DEFAULT 2"},
				{"sk_mengajar_no", "VARCHAR(80) DEFAULT ''"},
			}); err != nil {
				return err
			}

			// 5. Standardize class_timetables (room_id & week_cycle jadwal blok SMK)
			if err := alterIfTableExists("class_timetables", []colDef{
				{"room_id", intT + " NULL"},
				{"week_cycle", "VARCHAR(20) NOT NULL DEFAULT 'ALL'"},
			}); err != nil {
				return err
			}

			// 6. Composite & lookup indexes
			indexes := []struct {
				table   string
				name    string
				columns string
				unique  bool
			}{
				{"staff_documents", "idx_staff_documents_staff", "staff_id, doc_type", false},
				{"staff_leave_requests", "idx_staff_leave_dates", "staff_id, status, start_date", false},
				{"rooms", "idx_rooms_asset_location", "asset_location_id", false},
				{"teacher_cover_assignments", "idx_cover_date_sub", "cover_date, substitute_staff_id, status", false},
				{"subjects", "idx_subjects_department", "department_id, rapor_sort_order", false},
				{"class_timetables", "idx_class_timetables_room", "room_id", false},
			}
			for _, idx := range indexes {
				exists, err := tableExists(ctx, exec, dialect, idx.table)
				if err != nil {
					return err
				}
				if !exists {
					continue
				}
				if err := CreateIndexIfNotExists(ctx, exec, dialect, idx.table, idx.name, idx.columns, idx.unique); err != nil {
					return err
				}
			}

			return nil
		},
	}
}

var hrCoverPermissionsSeed = []permSeed{
	{Code: "hr.staff.read", Module: "hr", Description: "Lihat profil HR, dokumen kepegawaian, dan data GTK staf"},
	{Code: "hr.staff.write", Module: "hr", Description: "Kelola profil HR staf, NIY/NRG, dan dokumen kepegawaian"},
	{Code: "hr.leave.read", Module: "hr", Description: "Lihat daftar pengajuan cuti dan izin staf/guru"},
	{Code: "hr.leave.write", Module: "hr", Description: "Ajukan atau catat permohonan cuti dan izin staf"},
	{Code: "hr.leave.approve", Module: "hr", Description: "Setujui atau tolak permohonan cuti dan izin staf"},
	{Code: "academic.cover.read", Module: "academic", Description: "Lihat ruangan, rumpun mapel, dan jadwal guru pengganti (Cover Manager)"},
	{Code: "academic.cover.write", Module: "academic", Description: "Kelola ruangan, rumpun mapel, dan penugasan guru pengganti (Cover Manager)"},
}

var hrCoverRoleMatrix = map[string][]string{
	"superadmin": {
		"hr.staff.read", "hr.staff.write",
		"hr.leave.read", "hr.leave.write", "hr.leave.approve",
		"academic.cover.read", "academic.cover.write",
	},
	"kepsek": {
		"hr.staff.read", "hr.leave.read", "hr.leave.approve", "academic.cover.read",
	},
	"kurikulum": {
		"hr.staff.read", "hr.leave.read", "hr.leave.approve",
		"academic.cover.read", "academic.cover.write",
	},
	"tu": {
		"hr.staff.read", "hr.staff.write",
		"hr.leave.read", "hr.leave.write",
		"academic.cover.read",
	},
	"kesiswaan": {
		"academic.cover.read",
	},
}

func migration002bHRRoomsAndCoverBackfill() Migration {
	return Migration{
		Version: "002b_v2_hr_rooms_cover_backfill",
		Name:    "seed_hr_cover_permissions_sync_rooms_and_departments",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 1"},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return BackfillHRRoomsAndCover(ctx, exec, dialect)
		},
	}
}

// BackfillHRRoomsAndCover idempotently seeds HR/Cover permissions, syncs
// asset_locations into rooms, normalizes class grade_levels, seeds subject
// departments, and provisions baseline staff_hr_profiles rows.
func BackfillHRRoomsAndCover(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	if err := seedHRCoverPermissions(ctx, exec, dialect); err != nil {
		return fmt.Errorf("seed hr/cover permissions: %w", err)
	}
	if err := syncAssetLocationsToRooms(ctx, exec, dialect); err != nil {
		return fmt.Errorf("sync rooms from asset_locations: %w", err)
	}
	if err := backfillClassGradeLevels(ctx, exec, dialect); err != nil {
		return fmt.Errorf("backfill classes grade_level: %w", err)
	}
	if err := seedDefaultSubjectDepartments(ctx, exec, dialect); err != nil {
		return fmt.Errorf("seed subject_departments: %w", err)
	}
	if err := backfillStaffHRProfiles(ctx, exec, dialect); err != nil {
		return fmt.Errorf("backfill staff_hr_profiles: %w", err)
	}
	return nil
}

func seedHRCoverPermissions(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	ins := dialect.InsertIgnoreVerb()
	for _, p := range hrCoverPermissionsSeed {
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
	for roleCode, perms := range hrCoverRoleMatrix {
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
	return nil
}

func mapAssetLocationTypeToRoomType(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(lower, "lab"):
		return "lab"
	case strings.Contains(lower, "bengkel") || strings.Contains(lower, "workshop") || strings.Contains(lower, "praktik"):
		return "workshop"
	case strings.Contains(lower, "aula") || strings.Contains(lower, "hall") || strings.Contains(lower, "masjid"):
		return "hall"
	default:
		return "classroom"
	}
}

func syncAssetLocationsToRooms(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	hasLoc, err := tableExists(ctx, exec, dialect, "asset_locations")
	if err != nil || !hasLoc {
		return err
	}
	hasRooms, err := tableExists(ctx, exec, dialect, "rooms")
	if err != nil || !hasRooms {
		return err
	}

	rows, err := exec.QueryContext(ctx, `
		SELECT id, COALESCE(code, ''), COALESCE(name, ''), COALESCE(type, ''), COALESCE(capacity, 36), COALESCE(status, 'active')
		FROM asset_locations
		ORDER BY id ASC
	`)
	if err != nil {
		return err
	}
	type locRow struct {
		id       int
		code     string
		name     string
		locType  string
		capacity int
		status   string
	}
	var locs []locRow
	for rows.Next() {
		var r locRow
		if err := rows.Scan(&r.id, &r.code, &r.name, &r.locType, &r.capacity, &r.status); err != nil {
			rows.Close()
			return err
		}
		locs = append(locs, r)
	}
	rows.Close()

	ins := dialect.InsertIgnoreVerb()
	for _, loc := range locs {
		code := strings.TrimSpace(loc.code)
		if code == "" {
			code = fmt.Sprintf("LOC-%d", loc.id)
		}
		if len(code) > 30 {
			code = code[:30]
		}
		name := strings.TrimSpace(loc.name)
		if name == "" {
			name = code
		}
		capVal := loc.capacity
		if capVal <= 0 {
			capVal = 36
		}
		isActive := 1
		if strings.EqualFold(strings.TrimSpace(loc.status), "inactive") {
			isActive = 0
		}
		roomType := mapAssetLocationTypeToRoomType(loc.locType)

		var existingID int
		err := exec.QueryRowContext(ctx, `SELECT id FROM rooms WHERE asset_location_id = ? OR code = ? LIMIT 1`, loc.id, code).Scan(&existingID)
		if err == sql.ErrNoRows {
			if _, err := exec.ExecContext(ctx,
				fmt.Sprintf(`%s INTO rooms (code, name, room_type, capacity, asset_location_id, is_schedulable, is_active) VALUES (?, ?, ?, ?, ?, 1, ?)`, ins),
				code, name, roomType, capVal, loc.id, isActive,
			); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

func inferGradeLevelFromClassName(name string) string {
	upper := strings.ToUpper(strings.TrimSpace(name))
	switch {
	case strings.HasPrefix(upper, "XIII") || strings.HasPrefix(upper, "13"):
		return "XIII"
	case strings.HasPrefix(upper, "XII") || strings.HasPrefix(upper, "12"):
		return "XII"
	case strings.HasPrefix(upper, "XI") || strings.HasPrefix(upper, "11"):
		return "XI"
	default:
		return "X"
	}
}

func backfillClassGradeLevels(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	hasClasses, err := tableExists(ctx, exec, dialect, "classes")
	if err != nil || !hasClasses {
		return err
	}
	rows, err := exec.QueryContext(ctx, `SELECT id, COALESCE(name, ''), COALESCE(grade_level, '') FROM classes`)
	if err != nil {
		return err
	}
	type clsRow struct {
		id    int
		name  string
		grade string
	}
	var list []clsRow
	for rows.Next() {
		var r clsRow
		if err := rows.Scan(&r.id, &r.name, &r.grade); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()

	for _, r := range list {
		inferred := inferGradeLevelFromClassName(r.name)
		// Only override default 'X' when class name clearly specifies XI/XII/XIII.
		if strings.TrimSpace(r.grade) == "" || (r.grade == "X" && inferred != "X") {
			if _, err := exec.ExecContext(ctx, `UPDATE classes SET grade_level = ? WHERE id = ?`, inferred, r.id); err != nil {
				return err
			}
		}
	}
	return nil
}

func seedDefaultSubjectDepartments(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	hasDepts, err := tableExists(ctx, exec, dialect, "subject_departments")
	if err != nil || !hasDepts {
		return err
	}

	ins := dialect.InsertIgnoreVerb()
	defaults := []struct {
		code string
		name string
	}{
		{"NORM", "Normatif & Umum"},
		{"ADAP", "Adaptif (MIPA & Bahasa)"},
		{"PROD", "Produktif Kejuruan"},
		{"AGAMA", "Pendidikan Agama & Karakter"},
	}
	for _, d := range defaults {
		if _, err := exec.ExecContext(ctx,
			fmt.Sprintf(`%s INTO subject_departments (code, name) VALUES (?, ?)`, ins),
			d.code, d.name,
		); err != nil {
			return err
		}
	}

	hasSubjects, err := tableExists(ctx, exec, dialect, "subjects")
	if err != nil || !hasSubjects {
		return err
	}
	deptMap, err := loadCodeIDMap(ctx, exec, "subject_departments")
	if err != nil {
		return err
	}

	rows, err := exec.QueryContext(ctx, `SELECT id, COALESCE(code, ''), COALESCE(name, ''), COALESCE(category, '') FROM subjects WHERE department_id IS NULL`)
	if err != nil {
		return err
	}
	type subRow struct {
		id       int
		code     string
		name     string
		category string
	}
	var subs []subRow
	for rows.Next() {
		var r subRow
		if err := rows.Scan(&r.id, &r.code, &r.name, &r.category); err != nil {
			rows.Close()
			return err
		}
		subs = append(subs, r)
	}
	rows.Close()

	for _, s := range subs {
		lower := strings.ToLower(s.code + " " + s.name + " " + s.category)
		targetCode := "PROD"
		switch {
		case strings.Contains(lower, "agama") || strings.Contains(lower, "pai") || strings.Contains(lower, "islam") || strings.Contains(lower, "tahfidz") || strings.Contains(lower, "akhlak"):
			targetCode = "AGAMA"
		case strings.Contains(lower, "matematika") || strings.Contains(lower, "bahasa") || strings.Contains(lower, "english") || strings.Contains(lower, "ipa") || strings.Contains(lower, "fisika") || strings.Contains(lower, "kimia") || strings.Contains(lower, "biologi"):
			targetCode = "ADAP"
		case strings.Contains(lower, "umum") || strings.Contains(lower, "ppkn") || strings.Contains(lower, "pancasila") || strings.Contains(lower, "sejarah") || strings.Contains(lower, "pjok") || strings.Contains(lower, "seni"):
			targetCode = "NORM"
		}
		if deptID, ok := deptMap[targetCode]; ok {
			if _, err := exec.ExecContext(ctx, `UPDATE subjects SET department_id = ? WHERE id = ?`, deptID, s.id); err != nil {
				return err
			}
		}
	}
	return nil
}

func inferPTKType(role string) string {
	lower := strings.ToLower(strings.TrimSpace(role))
	switch {
	case strings.Contains(lower, "kepala"):
		return "Kepala Sekolah"
	case strings.Contains(lower, "bk") || strings.Contains(lower, "konselor"):
		return "Guru BK"
	case strings.Contains(lower, "produktif") || strings.Contains(lower, "kejuruan"):
		return "Guru Produktif"
	case strings.Contains(lower, "uks") || strings.Contains(lower, "perawat") || strings.Contains(lower, "kesehatan"):
		return "Petugas UKS"
	case strings.Contains(lower, "tu") || strings.Contains(lower, "tata usaha") || strings.Contains(lower, "admin") || strings.Contains(lower, "staff"):
		return "TU"
	case strings.Contains(lower, "pustaka"):
		return "Pustakawan"
	case strings.Contains(lower, "laboran"):
		return "Laboran"
	default:
		return "Guru Mapel"
	}
}

func backfillStaffHRProfiles(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	hasStaff, err := tableExists(ctx, exec, dialect, "staff")
	if err != nil || !hasStaff {
		return err
	}
	hasHR, err := tableExists(ctx, exec, dialect, "staff_hr_profiles")
	if err != nil || !hasHR {
		return err
	}

	rows, err := exec.QueryContext(ctx, `
		SELECT s.id, COALESCE(s.role, 'Guru')
		FROM staff s
		LEFT JOIN staff_hr_profiles hr ON hr.staff_id = s.id
		WHERE hr.staff_id IS NULL
	`)
	if err != nil {
		return err
	}
	type stRow struct {
		id   int
		role string
	}
	var missing []stRow
	for rows.Next() {
		var r stRow
		if err := rows.Scan(&r.id, &r.role); err != nil {
			rows.Close()
			return err
		}
		missing = append(missing, r)
	}
	rows.Close()

	ins := dialect.InsertIgnoreVerb()
	for _, st := range missing {
		ptkType := inferPTKType(st.role)
		if _, err := exec.ExecContext(ctx,
			fmt.Sprintf(`%s INTO staff_hr_profiles (staff_id, ptk_type, employment_status, job_title) VALUES (?, ?, 'GTY', ?)`, ins),
			st.id, ptkType, strings.TrimSpace(st.role),
		); err != nil {
			return err
		}
	}
	return nil
}
