package studentportal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

var (
	ErrNotFound         = errors.New("data tidak ditemukan")
	ErrConflict         = errors.New("konflik kapasitas atau duplikasi")
	ErrForbidden        = errors.New("fitur tidak diizinkan")
	ErrValidation       = errors.New("input tidak valid")
)

// Repository executes Dual-Engine (SQLite + MySQL 8+) SARGable queries for Student Portal v3.1.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
}

// NewRepository constructs a studentportal repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
	}
}

func (r *Repository) charCastType() string {
	if r.dialect.IsMySQL() {
		return "CHAR"
	}
	return "TEXT"
}

// ResolveAcademicPeriod resolves the requested (year, semester) or the active academic_years row.
func (r *Repository) ResolveAcademicPeriod(ctx context.Context, yearName string, semester int) (AcademicPeriod, error) {
	yearName = strings.TrimSpace(yearName)
	if yearName != "" {
		var p AcademicPeriod
		if semester > 0 {
			err := r.db.QueryRowContext(ctx, `
				SELECT id, name, semester
				FROM academic_years
				WHERE name = ? AND semester = ?
				LIMIT 1
			`, yearName, semester).Scan(&p.ID, &p.Name, &p.Semester)
			if err == nil {
				return p, nil
			}
			return AcademicPeriod{ID: 0, Name: yearName, Semester: semester}, nil
		}
		err := r.db.QueryRowContext(ctx, `
			SELECT id, name, semester
			FROM academic_years
			WHERE name = ?
			ORDER BY is_active DESC, semester DESC, id DESC
			LIMIT 1
		`, yearName).Scan(&p.ID, &p.Name, &p.Semester)
		if err == nil {
			return p, nil
		}
		return AcademicPeriod{ID: 0, Name: yearName, Semester: 1}, nil
	}

	var p AcademicPeriod
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, semester
		FROM academic_years
		WHERE is_active = 1
		ORDER BY id DESC LIMIT 1
	`).Scan(&p.ID, &p.Name, &p.Semester)
	if err == nil {
		return p, nil
	}
	err = r.db.QueryRowContext(ctx, `
		SELECT id, name, semester
		FROM academic_years
		ORDER BY id DESC LIMIT 1
	`).Scan(&p.ID, &p.Name, &p.Semester)
	if err == nil {
		return p, nil
	}
	return AcademicPeriod{ID: 0, Name: "", Semester: 1}, nil
}

// GetStudentSubjectGrades loads e-Rapor subject grades for the student in a given academic period.
func (r *Repository) GetStudentSubjectGrades(ctx context.Context, studentID int, yearName string, semester int) ([]SubjectAchievementDTO, error) {
	query := `
		SELECT sg.assignment_id, sub.id, COALESCE(sub.code, ''), COALESCE(sub.name, ''),
		       sg.final_score, sg.lms_score, sg.practice_score, sg.sts_score, sg.sas_score,
		       COALESCE(sg.competency_desc, ''), COALESCE(sg.highest_achievement_desc, ''),
		       COALESCE(sg.lowest_achievement_desc, ''), COALESCE(sg.erapor_sync_status, 'draft'),
		       COALESCE(sg.status, 'draft')
		FROM subject_grades sg
		JOIN teacher_assignments ta ON ta.id = sg.assignment_id
		JOIN subjects sub ON sub.id = ta.subject_id
		WHERE sg.student_id = ?`
	args := []any{studentID}
	if yearName != "" {
		query += ` AND ta.academic_year = ?`
		args = append(args, yearName)
	}
	if semester > 0 {
		query += ` AND ta.semester = ?`
		args = append(args, semester)
	}
	query += ` ORDER BY COALESCE(sub.rapor_sort_order, 999) ASC, sub.name ASC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]SubjectAchievementDTO, 0)
	for rows.Next() {
		var item SubjectAchievementDTO
		if err := rows.Scan(
			&item.AssignmentID, &item.SubjectID, &item.SubjectCode, &item.SubjectName,
			&item.FinalScore, &item.LMSScore, &item.PracticeScore, &item.STSScore, &item.SASScore,
			&item.CompetencyDesc, &item.HighestAchievementDesc, &item.LowestAchievementDesc,
			&item.ERaporSyncStatus, &item.Status,
		); err != nil {
			return nil, err
		}
		item.TPScores = []TPScoreDTO{}
		list = append(list, item)
	}
	return list, rows.Err()
}

// GetStudentTPScoresBatch fetches TP scores across multiple assignments in one IN (...) query (anti-N+1).
func (r *Repository) GetStudentTPScoresBatch(ctx context.Context, studentID int, assignmentIDs []int) (map[int][]TPScoreDTO, error) {
	out := make(map[int][]TPScoreDTO)
	if len(assignmentIDs) == 0 {
		return out, nil
	}

	args := make([]any, 0, len(assignmentIDs)+1)
	args = append(args, studentID)
	for _, aid := range assignmentIDs {
		args = append(args, aid)
	}

	query := fmt.Sprintf(`
		SELECT ap.assignment_id, ts.tp_id, COALESCE(lo.tp_code, ''), COALESCE(lo.element_name, ''),
		       COALESCE(lo.description, ''), COALESCE(ap.title, ''), COALESCE(ap.assessment_category, ''),
		       ts.score, ts.is_achieved
		FROM student_tp_scores ts
		JOIN assessment_plans ap ON ap.id = ts.assessment_plan_id
		JOIN learning_objectives lo ON lo.id = ts.tp_id
		WHERE ts.student_id = ? AND ap.assignment_id IN (%s)
		ORDER BY ap.assignment_id ASC, lo.tp_code ASC, ts.tp_id ASC
	`, shared.Placeholders(len(assignmentIDs)))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var assignID, achieved int
		var item TPScoreDTO
		if err := rows.Scan(
			&assignID, &item.TPID, &item.TPCode, &item.ElementName,
			&item.Description, &item.AssessmentTitle, &item.AssessmentCategory,
			&item.Score, &achieved,
		); err != nil {
			return nil, err
		}
		item.IsAchieved = achieved == 1
		out[assignID] = append(out[assignID], item)
	}
	return out, rows.Err()
}

// GetStudentGradeTargets loads baseline & target grades for the student in an academic year.
func (r *Repository) GetStudentGradeTargets(ctx context.Context, studentID, ayID int) ([]GradeTargetDTO, error) {
	query := `
		SELECT sgt.subject_id, COALESCE(sub.code, ''), COALESCE(sub.name, ''),
		       sgt.baseline_score, sgt.target_score, COALESCE(sgt.notes, '')
		FROM student_grade_targets sgt
		JOIN subjects sub ON sub.id = sgt.subject_id
		WHERE sgt.student_id = ?`
	args := []any{studentID}
	if ayID > 0 {
		query += ` AND sgt.academic_year_id = ?`
		args = append(args, ayID)
	}
	query += ` ORDER BY sub.name ASC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]GradeTargetDTO, 0)
	for rows.Next() {
		var item GradeTargetDTO
		if err := rows.Scan(
			&item.SubjectID, &item.SubjectCode, &item.SubjectName,
			&item.BaselineScore, &item.TargetScore, &item.Notes,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// GetStudentP5SubElements loads P5 sub-element scores for the student.
func (r *Repository) GetStudentP5SubElements(ctx context.Context, studentID int, yearName string, semester int) ([]P5SubElementScoreDTO, error) {
	query := `
		SELECT p.id, COALESCE(p.title, ''), COALESCE(p.theme, ''),
		       COALESCE(se.dimension_code, ''), COALESCE(se.element_name, ''), COALESCE(se.sub_element_name, ''),
		       ps.achievement_level, COALESCE(ps.notes, '')
		FROM p5_student_sub_element_scores ps
		JOIN p5_sub_elements se ON se.id = ps.sub_element_id
		JOIN p5_projects p ON p.id = se.project_id
		WHERE ps.student_id = ?`
	args := []any{studentID}
	if yearName != "" {
		query += ` AND p.academic_year = ?`
		args = append(args, yearName)
	}
	if semester > 0 {
		query += ` AND p.semester = ?`
		args = append(args, semester)
	}
	query += ` ORDER BY p.id DESC, se.id ASC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]P5SubElementScoreDTO, 0)
	for rows.Next() {
		var item P5SubElementScoreDTO
		if err := rows.Scan(
			&item.ProjectID, &item.ProjectTitle, &item.Theme,
			&item.DimensionCode, &item.ElementName, &item.SubElementName,
			&item.AchievementLevel, &item.Notes,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// GetStudentExternalAssessments loads external certifications/assessments (UKK/BNSP/ANBK/TOEIC).
func (r *Repository) GetStudentExternalAssessments(ctx context.Context, studentID, ayID int, filterByYear bool) ([]ExternalAssessmentDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT ea.id, COALESCE(ay.name, ''), ea.assessment_type, ea.title,
		       COALESCE(ea.organizer, ''), ea.score, COALESCE(ea.predicate, ''),
		       COALESCE(ea.certificate_no, ''), COALESCE(CAST(ea.assessed_at AS %s), '')
		FROM external_assessments ea
		LEFT JOIN academic_years ay ON ay.id = ea.academic_year_id
		WHERE ea.student_id = ?`, castType)
	args := []any{studentID}
	if filterByYear && ayID > 0 {
		query += ` AND ea.academic_year_id = ?`
		args = append(args, ayID)
	}
	query += ` ORDER BY ea.assessed_at DESC, ea.id DESC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]ExternalAssessmentDTO, 0)
	for rows.Next() {
		var item ExternalAssessmentDTO
		if err := rows.Scan(
			&item.ID, &item.AcademicYear, &item.AssessmentType, &item.Title,
			&item.Organizer, &item.Score, &item.Predicate,
			&item.CertificateNo, &item.AssessedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// IsSelfEnrollEkskulEnabled reads school_settings.allow_student_ekskul_enroll.
func (r *Repository) IsSelfEnrollEkskulEnabled(ctx context.Context) bool {
	var val string
	err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(setting_value, '') FROM school_settings WHERE setting_key = 'allow_student_ekskul_enroll' LIMIT 1
	`).Scan(&val)
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// GetStudentEnrolledExtracurriculars returns the student's active extracurricular enrollments for the period.
func (r *Repository) GetStudentEnrolledExtracurriculars(ctx context.Context, studentID, ayID int) ([]EnrolledExtracurricularDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT ee.id, ee.extracurricular_id, COALESCE(e.name, ''), COALESCE(e.category, 'umum'),
		       COALESCE(e.schedule_info, ''), COALESCE(st.name, ''),
		       COALESCE(CAST(ee.enrolled_at AS %s), '')
		FROM extracurricular_enrollments ee
		JOIN extracurriculars e ON e.id = ee.extracurricular_id
		LEFT JOIN staff st ON st.id = e.coach_staff_id
		WHERE ee.student_id = ? AND ee.status = 'active'`, castType)
	args := []any{studentID}
	if ayID > 0 {
		query += ` AND ee.academic_year_id = ?`
		args = append(args, ayID)
	}
	query += ` ORDER BY e.name ASC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]EnrolledExtracurricularDTO, 0)
	for rows.Next() {
		var item EnrolledExtracurricularDTO
		if err := rows.Scan(
			&item.EnrollmentID, &item.ExtracurricularID, &item.Name, &item.Category,
			&item.ScheduleInfo, &item.CoachName, &item.EnrolledAt,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// GetStudentEkskulAttendanceBatch aggregates H/S/I/A attendance counts across multiple extracurriculars (anti-N+1).
func (r *Repository) GetStudentEkskulAttendanceBatch(ctx context.Context, studentID int, ekskulIDs []int) (map[int]ExtracurricularAttendanceSummary, error) {
	out := make(map[int]ExtracurricularAttendanceSummary)
	if len(ekskulIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ekskulIDs)+1)
	args = append(args, studentID)
	for _, eid := range ekskulIDs {
		args = append(args, eid)
	}

	query := fmt.Sprintf(`
		SELECT extracurricular_id, status, COUNT(*)
		FROM extracurricular_attendances
		WHERE student_id = ? AND extracurricular_id IN (%s)
		GROUP BY extracurricular_id, status
	`, shared.Placeholders(len(ekskulIDs)))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var eid, cnt int
		var st string
		if err := rows.Scan(&eid, &st, &cnt); err != nil {
			return nil, err
		}
		sum := out[eid]
		switch strings.ToUpper(strings.TrimSpace(st)) {
		case "H":
			sum.Present += cnt
		case "S":
			sum.Sick += cnt
		case "I":
			sum.Permission += cnt
		case "A":
			sum.Absent += cnt
		}
		sum.TotalSessions += cnt
		out[eid] = sum
	}
	return out, rows.Err()
}

// ListAvailableExtracurriculars lists active extracurriculars with active enrollment counts.
func (r *Repository) ListAvailableExtracurriculars(ctx context.Context, ayID int) ([]AvailableExtracurricularDTO, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT e.id, e.name, COALESCE(e.category, 'umum'), COALESCE(e.schedule_info, ''),
		       COALESCE(e.description, ''), COALESCE(st.name, ''),
		       COALESCE(e.max_quota, 30), COALESCE(ec.cnt, 0)
		FROM extracurriculars e
		LEFT JOIN staff st ON st.id = e.coach_staff_id
		LEFT JOIN (
			SELECT extracurricular_id, COUNT(*) AS cnt
			FROM extracurricular_enrollments
			WHERE academic_year_id = ? AND status = 'active'
			GROUP BY extracurricular_id
		) ec ON ec.extracurricular_id = e.id
		WHERE e.is_active = 1
		ORDER BY e.name ASC
	`, ayID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]AvailableExtracurricularDTO, 0)
	for rows.Next() {
		var item AvailableExtracurricularDTO
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Category, &item.ScheduleInfo,
			&item.Description, &item.CoachName, &item.MaxQuota, &item.CurrentEnrolled,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// EnrollStudentExtracurricularTx performs an atomic, quota-locked extracurricular enrollment.
func (r *Repository) EnrollStudentExtracurricularTx(ctx context.Context, studentID, ekskulID, ayID int) (int, error) {
	var enrollmentID int
	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		var maxQuota, activeInt int
		if r.dialect.IsMySQL() {
			err := tx.QueryRowContext(txCtx, `
				SELECT COALESCE(max_quota, 30), is_active
				FROM extracurriculars WHERE id = ? FOR UPDATE
			`, ekskulID).Scan(&maxQuota, &activeInt)
			if err == sql.ErrNoRows {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		} else {
			// Acquire write lock on the target extracurricular row before counting.
			res, err := tx.ExecContext(txCtx, `UPDATE extracurriculars SET is_active = is_active WHERE id = ?`, ekskulID)
			if err != nil {
				return err
			}
			if aff, _ := res.RowsAffected(); aff == 0 {
				return ErrNotFound
			}
			if err := tx.QueryRowContext(txCtx, `
				SELECT COALESCE(max_quota, 30), is_active FROM extracurriculars WHERE id = ?
			`, ekskulID).Scan(&maxQuota, &activeInt); err != nil {
				return err
			}
		}
		if activeInt != 1 {
			return fmt.Errorf("%w: ekstrakurikuler sedang tidak aktif", ErrValidation)
		}

		var existingID int
		var existingStatus string
		err := tx.QueryRowContext(txCtx, `
			SELECT id, status
			FROM extracurricular_enrollments
			WHERE extracurricular_id = ? AND student_id = ? AND academic_year_id = ?
		`, ekskulID, studentID, ayID).Scan(&existingID, &existingStatus)
		if err == nil {
			if existingStatus == "active" {
				enrollmentID = existingID
				return nil
			}
		} else if err != sql.ErrNoRows {
			return err
		}

		var currentCount int
		if err := tx.QueryRowContext(txCtx, `
			SELECT COUNT(*)
			FROM extracurricular_enrollments
			WHERE extracurricular_id = ? AND academic_year_id = ? AND status = 'active'
		`, ekskulID, ayID).Scan(&currentCount); err != nil {
			return err
		}
		if maxQuota > 0 && currentCount >= maxQuota {
			return fmt.Errorf("%w: kuota ekstrakurikuler sudah penuh (%d/%d)", ErrConflict, currentCount, maxQuota)
		}

		if existingID > 0 {
			if _, err := tx.ExecContext(txCtx, `
				UPDATE extracurricular_enrollments SET status = 'active', enrolled_at = CURRENT_TIMESTAMP WHERE id = ?
			`, existingID); err != nil {
				return err
			}
			enrollmentID = existingID
			return nil
		}

		res, err := tx.ExecContext(txCtx, `
			INSERT INTO extracurricular_enrollments (extracurricular_id, student_id, academic_year_id, status)
			VALUES (?, ?, ?, 'active')
		`, ekskulID, studentID, ayID)
		if err != nil {
			return err
		}
		newID, _ := res.LastInsertId()
		enrollmentID = int(newID)
		return nil
	})
	return enrollmentID, err
}

// GetStudentPointsV2 loads Dual-Point totals, category breakdowns, and recent entries for a student.
func (r *Repository) GetStudentPointsV2(ctx context.Context, studentID int, yearName string) (PointsV2Response, error) {
	out := PointsV2Response{
		AcademicYear:         yearName,
		AchievementBreakdown: []CategoryBreakdownDTO{},
		ViolationBreakdown:   []CategoryBreakdownDTO{},
		RecentAchievements:   []PointV2LogDTO{},
		RecentViolations:     []PointV2LogDTO{},
	}

	yearFilter := ""
	args := []any{studentID}
	if yearName != "" {
		yearFilter = " AND academic_year = ?"
		args = append(args, yearName)
	}

	_ = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(points), 0)
		FROM student_achievement_points
		WHERE student_id = ? AND deleted_at IS NULL`+yearFilter, args...).Scan(&out.AchievementPoints)
	_ = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(points), 0)
		FROM student_violation_points
		WHERE student_id = ? AND deleted_at IS NULL`+yearFilter, args...).Scan(&out.ViolationPoints)

	out.NetScore = out.AchievementPoints - out.ViolationPoints
	if out.NetScore < 0 {
		out.NetScore = 0
	}

	achYearFilter := ""
	if yearName != "" {
		achYearFilter = " AND sap.academic_year = ?"
	}
	aBreakRows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(ar.category, 'Lainnya') AS category, COALESCE(SUM(sap.points), 0), COUNT(*)
		FROM student_achievement_points sap
		LEFT JOIN achievement_rules ar ON sap.rule_id = ar.id
		WHERE sap.student_id = ? AND sap.deleted_at IS NULL`+achYearFilter+`
		GROUP BY COALESCE(ar.category, 'Lainnya')
		ORDER BY SUM(sap.points) DESC
	`, args...)
	if err == nil {
		defer aBreakRows.Close()
		for aBreakRows.Next() {
			var b CategoryBreakdownDTO
			if aBreakRows.Scan(&b.Category, &b.Points, &b.Count) == nil {
				out.AchievementBreakdown = append(out.AchievementBreakdown, b)
			}
		}
	}

	violYearFilter := ""
	if yearName != "" {
		violYearFilter = " AND svp.academic_year = ?"
	}
	vBreakRows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(vr.category, 'Lainnya') AS category, COALESCE(SUM(svp.points), 0), COUNT(*)
		FROM student_violation_points svp
		LEFT JOIN violation_rules vr ON svp.rule_id = vr.id
		WHERE svp.student_id = ? AND svp.deleted_at IS NULL`+violYearFilter+`
		GROUP BY COALESCE(vr.category, 'Lainnya')
		ORDER BY SUM(svp.points) DESC
	`, args...)
	if err == nil {
		defer vBreakRows.Close()
		for vBreakRows.Next() {
			var b CategoryBreakdownDTO
			if vBreakRows.Scan(&b.Category, &b.Points, &b.Count) == nil {
				out.ViolationBreakdown = append(out.ViolationBreakdown, b)
			}
		}
	}

	castType := r.charCastType()
	aLogRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT sap.id, COALESCE(ar.code, ''), COALESCE(ar.name, ''), COALESCE(ar.category, 'Lainnya'),
		       sap.points, COALESCE(sap.description, ''), COALESCE(sap.recorded_by, ''),
		       COALESCE(CAST(sap.created_at AS %s), '')
		FROM student_achievement_points sap
		LEFT JOIN achievement_rules ar ON sap.rule_id = ar.id
		WHERE sap.student_id = ? AND sap.deleted_at IS NULL`+achYearFilter+`
		ORDER BY sap.id DESC LIMIT 30
	`, castType), args...)
	if err == nil {
		defer aLogRows.Close()
		for aLogRows.Next() {
			var item PointV2LogDTO
			if aLogRows.Scan(&item.ID, &item.RuleCode, &item.RuleName, &item.Category, &item.Points, &item.Description, &item.RecordedBy, &item.CreatedAt) == nil {
				out.RecentAchievements = append(out.RecentAchievements, item)
			}
		}
	}

	vLogRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT svp.id, COALESCE(vr.code, ''), COALESCE(vr.name, ''), COALESCE(vr.category, 'Lainnya'),
		       svp.points, COALESCE(svp.occurrence, 1), COALESCE(svp.description, ''), COALESCE(svp.recorded_by, ''),
		       COALESCE(CAST(svp.created_at AS %s), '')
		FROM student_violation_points svp
		LEFT JOIN violation_rules vr ON svp.rule_id = vr.id
		WHERE svp.student_id = ? AND svp.deleted_at IS NULL`+violYearFilter+`
		ORDER BY svp.id DESC LIMIT 30
	`, castType), args...)
	if err == nil {
		defer vLogRows.Close()
		for vLogRows.Next() {
			var item PointV2LogDTO
			if vLogRows.Scan(&item.ID, &item.RuleCode, &item.RuleName, &item.Category, &item.Points, &item.Occurrence, &item.Description, &item.RecordedBy, &item.CreatedAt) == nil {
				out.RecentViolations = append(out.RecentViolations, item)
			}
		}
	}

	return out, nil
}

// GetStudentProfile360 loads core profile + Dapodik summary + masked guardian contacts + KIP/PIP status.
// Zero wellbeing, UKS visit, or internal disciplinary queries are ever executed here.
func (r *Repository) GetStudentProfile360(ctx context.Context, studentID int) (StudentProfile360Response, error) {
	castType := r.charCastType()
	var (
		out      StudentProfile360Response
		photo    string
		password string
	)
	err := r.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT s.id, COALESCE(s.nis,''), COALESCE(s.nis_siswa,''), COALESCE(s.nisn,''),
		       COALESCE(s.name,''), COALESCE(s.nickname,''), COALESCE(s.gender,''),
		       COALESCE(s.birth_place,''), COALESCE(CAST(s.birth_date AS %s),''), COALESCE(s.email,''),
		       COALESCE(c.name,''), COALESCE(m.name,''), COALESCE(s.status,'active'),
		       COALESCE(s.photo,''), COALESCE(s.password,''),
		       COALESCE(s.birthday,''), COALESCE(s.parent_name,''), COALESCE(s.parent_phone,'')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN majors m ON m.id = COALESCE(s.major_id, c.major_id)
		WHERE s.id = ?
	`, castType), studentID).Scan(
		&out.ID, &out.NIS, &out.NISSiswa, &out.NISN,
		&out.Name, &out.Nickname, &out.Gender,
		&out.BirthPlace, &out.BirthDate, &out.Email,
		&out.Class, &out.MajorName, &out.Status,
		&photo, &password,
		&out.Birthday, &out.ParentName, &out.ParentPhone,
	)
	if err == sql.ErrNoRows {
		return StudentProfile360Response{}, ErrNotFound
	}
	if err != nil {
		return StudentProfile360Response{}, err
	}
	if photo != "" {
		out.Photo = "/assets/photos/" + photo
	}
	out.UsingDefaultPin = password == ""
	switch strings.ToLower(strings.TrimSpace(out.Status)) {
	case "graduated", "alumni":
		out.PortalMode = "alumni"
	default:
		out.PortalMode = "student"
	}

	var dap DapodikSummaryDTO
	if err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(religion,''), COALESCE(citizenship,'WNI'),
		       COALESCE(address_street,''), COALESCE(rt,''), COALESCE(rw,''),
		       COALESCE(kelurahan,''), COALESCE(kecamatan,''), COALESCE(city,''),
		       COALESCE(province,''), COALESCE(postal_code,''),
		       COALESCE(residence_type,''), COALESCE(transportation_mode,'')
		FROM student_dapodik_profiles
		WHERE student_id = ?
	`, studentID).Scan(
		&dap.Religion, &dap.Citizenship,
		&dap.AddressStreet, &dap.RT, &dap.RW,
		&dap.Kelurahan, &dap.Kecamatan, &dap.City,
		&dap.Province, &dap.PostalCode,
		&dap.ResidenceType, &dap.TransportationMode,
	); err == nil {
		out.DapodikSummary = &dap
	}

	out.Guardians = []GuardianContactDTO{}
	gRows, gErr := r.db.QueryContext(ctx, `
		SELECT COALESCE(g.full_name,''), COALESCE(sg.relationship,''), COALESCE(g.phone,''),
		       COALESCE(sg.is_primary_contact,0), COALESCE(sg.is_billing_contact,0)
		FROM student_guardians sg
		JOIN guardians g ON g.id = sg.guardian_id
		WHERE sg.student_id = ?
		ORDER BY sg.is_primary_contact DESC, sg.id ASC
	`, studentID)
	if gErr == nil {
		defer gRows.Close()
		for gRows.Next() {
			var gc GuardianContactDTO
			var phone string
			var prim, bill int
			if gRows.Scan(&gc.FullName, &gc.Relationship, &phone, &prim, &bill) == nil {
				gc.PhoneMasked = maskPhoneNumber(phone)
				gc.IsPrimaryContact = prim == 1
				gc.IsBillingContact = bill == 1
				out.Guardians = append(out.Guardians, gc)
			}
		}
	}

	var kip, kps, pip int
	_ = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(has_kip,0), COALESCE(has_kps_pkh,0), COALESCE(is_pip_eligible,0),
		       COALESCE(kip_name,''), COALESCE(pip_eligibility_reason,'')
		FROM student_welfare_programs
		WHERE student_id = ?
	`, studentID).Scan(&kip, &kps, &pip, &out.WelfareBadge.KIPName, &out.WelfareBadge.PIPEligibilityReason)
	out.WelfareBadge.HasKIP = kip == 1
	out.WelfareBadge.HasKPSPKH = kps == 1
	out.WelfareBadge.IsPIPEligible = pip == 1

	return out, nil
}

// GetMedicalSafety returns only emergency first-aid card fields and active activity exemptions (UU PDP safe).
// Clinical uks_visit_logs and wellbeing_* records are strictly never queried.
func (r *Repository) GetMedicalSafety(ctx context.Context, studentID int, today string) (MedicalSafetyResponse, error) {
	out := MedicalSafetyResponse{
		MedicalCard:      MedicalCardDTO{MedicationPermission: true},
		ActiveExemptions: []ActivityExemptionDTO{},
	}

	var medPerm int
	err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(blood_type,''), COALESCE(rhesus,''), COALESCE(allergies,''), COALESCE(medication_permission,1)
		FROM student_medical_profiles
		WHERE student_id = ?
	`, studentID).Scan(&out.MedicalCard.BloodType, &out.MedicalCard.Rhesus, &out.MedicalCard.Allergies, &medPerm)
	if err == nil {
		out.MedicalCard.MedicationPermission = medPerm == 1
	}

	castType := r.charCastType()
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, COALESCE(exemption_scope,''), COALESCE(CAST(start_date AS %s),''),
		       COALESCE(CAST(end_date AS %s),''), COALESCE(reason,''), COALESCE(is_active,1)
		FROM student_activity_exemptions
		WHERE student_id = ? AND is_active = 1 AND end_date >= ?
		ORDER BY start_date DESC, id DESC
	`, castType, castType), studentID, today)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	for rows.Next() {
		var ex ActivityExemptionDTO
		var act int
		if rows.Scan(&ex.ID, &ex.ExemptionScope, &ex.StartDate, &ex.EndDate, &ex.Reason, &act) == nil {
			ex.IsActive = act == 1
			out.ActiveExemptions = append(out.ActiveExemptions, ex)
		}
	}
	return out, rows.Err()
}

func maskPhoneNumber(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	n := len(s)
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	if n <= 7 {
		return s[:2] + strings.Repeat("*", n-4) + s[n-2:]
	}
	return s[:4] + strings.Repeat("*", n-7) + s[n-3:]
}
