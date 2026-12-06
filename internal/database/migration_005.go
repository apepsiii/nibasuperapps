package database

import (
	"context"
	"fmt"

	"nibasuperapps/internal/modules/shared"
)

func buildMigration005DDL(d shared.Dialect) []string {
	pk := d.AutoIncrementPK()
	intT := intColType(d)
	boolT := d.BooleanType()
	opts := d.TableOptions()

	return []string{
		// 1. e-Rapor SMK: Tujuan Pembelajaran (TP)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS learning_objectives (
			id %s,
			subject_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			grade_level VARCHAR(10) NOT NULL CHECK (grade_level IN ('X', 'XI', 'XII')),
			phase VARCHAR(5) NOT NULL DEFAULT 'E' CHECK (phase IN ('E', 'F')),
			element_name VARCHAR(150) DEFAULT '',
			tp_code VARCHAR(30) DEFAULT '',
			description TEXT NOT NULL,
			erapor_tp_uuid VARCHAR(64) DEFAULT '',
			created_by_staff_id %s NULL,
			is_active %s NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			FOREIGN KEY (created_by_staff_id) REFERENCES staff(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, boolT, opts),

		// 2. e-Rapor SMK: Rencana Penilaian Formatif & Sumatif
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS assessment_plans (
			id %s,
			assignment_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			assessment_category VARCHAR(40) NOT NULL CHECK (assessment_category IN ('formatif', 'sumatif_lingkup_materi', 'sumatif_akhir_semester')),
			title VARCHAR(150) NOT NULL,
			weight DECIMAL(5,2) NOT NULL DEFAULT 1.00 CHECK (weight > 0),
			lms_assignment_id %s NULL,
			is_included_in_erapor %s NOT NULL DEFAULT 1 CHECK (is_included_in_erapor IN (0, 1)),
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (assignment_id) REFERENCES teacher_assignments(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
		)%s`, pk, intT, intT, intT, boolT, opts),

		// 3. Relasi Rencana Penilaian <-> Tujuan Pembelajaran
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS assessment_plan_tps (
			assessment_plan_id %s NOT NULL,
			tp_id %s NOT NULL,
			PRIMARY KEY (assessment_plan_id, tp_id),
			FOREIGN KEY (assessment_plan_id) REFERENCES assessment_plans(id) ON DELETE CASCADE,
			FOREIGN KEY (tp_id) REFERENCES learning_objectives(id) ON DELETE CASCADE
		)%s`, intT, intT, opts),

		// 4. Nilai Formatif / Sumatif per Siswa per TP
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_tp_scores (
			id %s,
			student_id %s NOT NULL,
			assessment_plan_id %s NOT NULL,
			tp_id %s NOT NULL,
			score DECIMAL(5,2) NOT NULL DEFAULT 0 CHECK (score BETWEEN 0 AND 100),
			is_achieved %s NOT NULL DEFAULT 1 CHECK (is_achieved IN (0, 1)),
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (assessment_plan_id) REFERENCES assessment_plans(id) ON DELETE CASCADE,
			FOREIGN KEY (tp_id) REFERENCES learning_objectives(id) ON DELETE CASCADE,
			UNIQUE (student_id, assessment_plan_id, tp_id)
		)%s`, pk, intT, intT, intT, boolT, opts),

		// 5. Target & Baseline Nilai (Tracking Manager)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS student_grade_targets (
			id %s,
			student_id %s NOT NULL,
			subject_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			baseline_score DECIMAL(5,2) NOT NULL DEFAULT 0 CHECK (baseline_score BETWEEN 0 AND 100),
			target_score DECIMAL(5,2) NOT NULL DEFAULT 75 CHECK (target_score BETWEEN 0 AND 100),
			notes TEXT,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (subject_id) REFERENCES subjects(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			UNIQUE (student_id, subject_id, academic_year_id)
		)%s`, pk, intT, intT, intT, opts),

		// 6. Normalisasi Dimensi P5 & Sub-Elemen P5
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS p5_project_dimensions (
			project_id %s NOT NULL,
			dimension_code VARCHAR(60) NOT NULL,
			PRIMARY KEY (project_id, dimension_code),
			FOREIGN KEY (project_id) REFERENCES p5_projects(id) ON DELETE CASCADE
		)%s`, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS p5_sub_elements (
			id %s,
			project_id %s NOT NULL,
			dimension_code VARCHAR(60) NOT NULL,
			element_name VARCHAR(150) NOT NULL,
			sub_element_name TEXT NOT NULL,
			FOREIGN KEY (project_id) REFERENCES p5_projects(id) ON DELETE CASCADE
		)%s`, pk, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS p5_student_sub_element_scores (
			id %s,
			sub_element_id %s NOT NULL,
			student_id %s NOT NULL,
			achievement_level VARCHAR(10) NOT NULL DEFAULT 'BSH' CHECK (achievement_level IN ('BB', 'MB', 'BSH', 'SB')),
			notes TEXT,
			FOREIGN KEY (sub_element_id) REFERENCES p5_sub_elements(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE (sub_element_id, student_id)
		)%s`, pk, intT, intT, opts),

		// 7. Asesmen Eksternal (UKK, ANBK, TOEIC, Sertifikasi LSP/BNSP)
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS external_assessments (
			id %s,
			student_id %s NOT NULL,
			academic_year_id %s NOT NULL,
			assessment_type VARCHAR(60) NOT NULL,
			title VARCHAR(150) NOT NULL,
			organizer VARCHAR(150) DEFAULT '',
			score DECIMAL(6,2) NOT NULL DEFAULT 0,
			predicate VARCHAR(60) DEFAULT '',
			certificate_no VARCHAR(100) DEFAULT '',
			assessed_at DATE NULL,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE
		)%s`, pk, intT, intT, opts),

		// 8. Mapping & Log Sinkronisasi e-Rapor SMK Resmi
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS erapor_sync_mappings (
			id %s,
			entity_type VARCHAR(30) NOT NULL CHECK (entity_type IN ('student', 'staff', 'class', 'subject', 'assignment', 'tp', 'p5_project')),
			local_id %s NOT NULL,
			erapor_uuid VARCHAR(80) NOT NULL DEFAULT '',
			erapor_token VARCHAR(191) NOT NULL DEFAULT '',
			last_synced_at DATETIME NULL,
			UNIQUE (entity_type, local_id)
		)%s`, pk, intT, opts),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS erapor_sync_logs (
			id %s,
			sync_direction VARCHAR(20) NOT NULL CHECK (sync_direction IN ('export_to_erapor', 'import_from_erapor')),
			sync_method VARCHAR(30) NOT NULL CHECK (sync_method IN ('excel_template_fill', 'local_agent_hybrid', 'leger_import', 'postgres_bridge')),
			assignment_id %s NULL,
			academic_year_id %s NOT NULL,
			affected_rows %s NOT NULL DEFAULT 0,
			status VARCHAR(20) NOT NULL DEFAULT 'success' CHECK (status IN ('success', 'partial', 'failed')),
			notes TEXT,
			performed_by_user_id %s NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			FOREIGN KEY (performed_by_user_id) REFERENCES users(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, intT, opts),

		// 9. V2-029: Alumni & Tracer Study SMK
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS alumni_profiles (
			id %s,
			student_id %s NOT NULL UNIQUE,
			graduation_year %s NOT NULL,
			major_id %s NULL,
			current_activity VARCHAR(40) NOT NULL DEFAULT 'unknown' CHECK (current_activity IN ('working', 'studying', 'entrepreneur', 'seeking', 'unknown')),
			institution_or_company VARCHAR(200) DEFAULT '',
			position_or_major VARCHAR(150) DEFAULT '',
			is_relevant_to_major %s NOT NULL DEFAULT 1 CHECK (is_relevant_to_major IN (0, 1)),
			contact_phone VARCHAR(30) DEFAULT '',
			notes TEXT,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			FOREIGN KEY (major_id) REFERENCES majors(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, boolT, opts),

		// 10. V2-029: Audit Trail End-of-Year Rollover
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS academic_rollover_logs (
			id %s,
			source_academic_year VARCHAR(30) NOT NULL,
			source_semester %s NOT NULL,
			target_academic_year VARCHAR(30) NOT NULL,
			target_semester %s NOT NULL,
			promoted_count %s NOT NULL DEFAULT 0,
			graduated_count %s NOT NULL DEFAULT 0,
			retained_count %s NOT NULL DEFAULT 0,
			cloned_tariffs %s NOT NULL DEFAULT 0,
			cloned_schemes %s NOT NULL DEFAULT 0,
			cloned_homerooms %s NOT NULL DEFAULT 0,
			carried_over_unpaid_amount BIGINT NOT NULL DEFAULT 0,
			carried_over_savings_amount BIGINT NOT NULL DEFAULT 0,
			performed_by_user_id %s NULL,
			summary_json TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (performed_by_user_id) REFERENCES users(id) ON DELETE SET NULL
		)%s`, pk, intT, intT, intT, intT, intT, intT, intT, intT, intT, opts),

		// 11. V2-030: NIBA Central Early Warning Radar Snapshot
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS analytics_student_risk_snapshots (
			id %s,
			snapshot_date DATE NOT NULL,
			academic_year_id %s NOT NULL,
			student_id %s NOT NULL,
			attendance_rate_30d DECIMAL(5,2) NOT NULL DEFAULT 100.00,
			unexplained_absence_count %s NOT NULL DEFAULT 0,
			below_kktp_subject_count %s NOT NULL DEFAULT 0,
			missing_lms_task_count %s NOT NULL DEFAULT 0,
			violation_points_sem %s NOT NULL DEFAULT 0,
			has_active_wellbeing_case %s NOT NULL DEFAULT 0 CHECK (has_active_wellbeing_case IN (0, 1)),
			unpaid_invoice_amount BIGINT NOT NULL DEFAULT 0 CHECK (unpaid_invoice_amount >= 0),
			risk_score DECIMAL(5,2) NOT NULL DEFAULT 0 CHECK (risk_score BETWEEN 0 AND 100),
			risk_level VARCHAR(20) NOT NULL DEFAULT 'low' CHECK (risk_level IN ('low', 'medium', 'high', 'critical')),
			FOREIGN KEY (academic_year_id) REFERENCES academic_years(id) ON DELETE CASCADE,
			FOREIGN KEY (student_id) REFERENCES students(id) ON DELETE CASCADE,
			UNIQUE (snapshot_date, student_id)
		)%s`, pk, intT, intT, intT, intT, intT, intT, boolT, opts),
	}
}

func migration005EraporAlumniCentral() Migration {
	return Migration{
		Version: "005_v2_erapor_alumni_central",
		Name:    "domain_c_erapor_smk_alumni_rollover_domain_g_central_bi",
		SQLite:  buildMigration005DDL(shared.DialectSQLite),
		MySQL:   buildMigration005DDL(shared.DialectMySQL),
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			intT := intColType(dialect)
			boolT := dialect.BooleanType()

			type colSpec struct {
				table string
				col   string
				def   string
			}
			alters := []colSpec{
				// subject_grades v2 extensions
				{"subject_grades", "highest_achievement_desc", "TEXT"},
				{"subject_grades", "lowest_achievement_desc", "TEXT"},
				{"subject_grades", "erapor_sync_status", "VARCHAR(20) NOT NULL DEFAULT 'draft'"},
				{"subject_grades", "erapor_synced_at", "DATETIME NULL"},

				// pkl_industries v2 extensions
				{"pkl_industries", "industry_sector", "VARCHAR(120) DEFAULT ''"},
				{"pkl_industries", "city", "VARCHAR(100) DEFAULT ''"},
				{"pkl_industries", "mou_number", "VARCHAR(100) DEFAULT ''"},
				{"pkl_industries", "mou_start_date", "DATE NULL"},
				{"pkl_industries", "mou_end_date", "DATE NULL"},
				{"pkl_industries", "quota_per_period", intT + " NOT NULL DEFAULT 0"},
				{"pkl_industries", "is_active", boolT + " NOT NULL DEFAULT 1"},

				// pkl_placements v2 extensions (dual evaluator: DUDI + School + attendance summary)
				{"pkl_placements", "sk_number", "VARCHAR(100) DEFAULT ''"},
				{"pkl_placements", "dudi_instructor_name", "VARCHAR(150) DEFAULT ''"},
				{"pkl_placements", "dudi_instructor_phone", "VARCHAR(30) DEFAULT ''"},
				{"pkl_placements", "dudi_score", "DECIMAL(5,2) NOT NULL DEFAULT 0"},
				{"pkl_placements", "school_score", "DECIMAL(5,2) NOT NULL DEFAULT 0"},
				{"pkl_placements", "att_present_days", intT + " NOT NULL DEFAULT 0"},
				{"pkl_placements", "att_sick_days", intT + " NOT NULL DEFAULT 0"},
				{"pkl_placements", "att_absent_days", intT + " NOT NULL DEFAULT 0"},
				{"pkl_placements", "competency_desc", "TEXT"},
				{"pkl_placements", "report_signatory", "VARCHAR(20) NOT NULL DEFAULT 'kepsek'"},

				// Rollover archival columns
				{"class_timetables", "is_archived", boolT + " NOT NULL DEFAULT 0"},
				{"class_timetables", "archived_at", "DATETIME NULL"},
				{"teacher_assignments", "is_archived", boolT + " NOT NULL DEFAULT 0"},
				{"teacher_assignments", "archived_at", "DATETIME NULL"},
			}

			tablePresence := make(map[string]bool)
			for _, a := range alters {
				exists, seen := tablePresence[a.table]
				if !seen {
					var err error
					exists, err = shared.TableExists(ctx, exec, dialect, a.table)
					if err != nil {
						return err
					}
					tablePresence[a.table] = exists
				}
				if !exists {
					continue
				}
				if err := AddColumnIfNotExists(ctx, exec, dialect, a.table, a.col, a.def); err != nil {
					return err
				}
			}

			indexes := []struct {
				table   string
				name    string
				columns string
				unique  bool
			}{
				{"learning_objectives", "idx_lo_subject_year_grade", "subject_id, academic_year_id, grade_level", false},
				{"assessment_plans", "idx_assess_plan_assign", "assignment_id, academic_year_id", false},
				{"student_tp_scores", "idx_tp_scores_student", "student_id, tp_id", false},
				{"erapor_sync_logs", "idx_erapor_logs_year_date", "academic_year_id, created_at", false},
				{"alumni_profiles", "idx_alumni_year_activity", "graduation_year, current_activity", false},
				{"analytics_student_risk_snapshots", "idx_risk_snapshot_level", "snapshot_date, risk_level", false},
				{"analytics_student_risk_snapshots", "idx_risk_snapshot_student", "student_id, snapshot_date", false},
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

var epic7PermissionsSeed = []permSeed{
	{Code: "academic.erapor.sync", Module: "academic", Description: "Kelola TP, rencana penilaian e-Rapor SMK, P5 sub-elemen, serta sinkronisasi agent/leger"},
	{Code: "academic.rollover.manage", Module: "academic", Description: "Jalankan End-of-Year Rollover Wizard penutupan dan kloning tahun ajaran"},
	{Code: "academic.alumni.read", Module: "academic", Description: "Lihat data profil alumni dan statistik Tracer Study"},
	{Code: "academic.alumni.write", Module: "academic", Description: "Kelola profil alumni dan pembaruan Tracer Study"},
	{Code: "central.bi.read", Module: "central", Description: "Lihat dasbor pimpinan NIBA Central BI dan Early Warning Radar (terproyeksi RBAC)"},
	{Code: "central.bi.recompute", Module: "central", Description: "Hitung ulang snapshot risiko dini siswa pada NIBA Central BI"},
	{Code: "central.ai.query", Module: "central", Description: "Gunakan AI Q&A Reporting Analyst patuh RBAC pada NIBA Central"},
}

var epic7RoleMatrix = map[string][]string{
	"superadmin": {
		"academic.erapor.sync", "academic.rollover.manage",
		"academic.alumni.read", "academic.alumni.write",
		"central.bi.read", "central.bi.recompute", "central.ai.query",
	},
	"kepsek": {
		"academic.rollover.manage", "academic.alumni.read",
		"central.bi.read", "central.bi.recompute", "central.ai.query",
	},
	"kurikulum": {
		"academic.erapor.sync", "academic.rollover.manage",
		"academic.alumni.read", "academic.alumni.write",
		"central.bi.read", "central.bi.recompute", "central.ai.query",
	},
	"kesiswaan": {
		"academic.alumni.read", "academic.alumni.write",
		"central.bi.read", "central.bi.recompute", "central.ai.query",
	},
	"bendahara": {
		"central.bi.read", "central.ai.query",
	},
	"sarpras": {
		"central.bi.read",
	},
	"tu": {
		"academic.alumni.read", "academic.alumni.write",
	},
}

func migration005bEraporCentralPermissionsSeed() Migration {
	return Migration{
		Version: "005b_v2_erapor_central_permissions_seed",
		Name:    "seed_epic7_erapor_alumni_central_permissions",
		SQLite:  []string{"SELECT 1"},
		MySQL:   []string{"SELECT 1"},
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return BackfillEpic7Permissions(ctx, exec, dialect)
		},
	}
}

// BackfillEpic7Permissions idempotently seeds Epic 7 permissions and assigns them to default roles.
func BackfillEpic7Permissions(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
	ins := dialect.InsertIgnoreVerb()

	for _, p := range epic7PermissionsSeed {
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

	for roleCode, perms := range epic7RoleMatrix {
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
