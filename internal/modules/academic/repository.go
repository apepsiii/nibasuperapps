package academic

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Repository handles Dual-Engine persistence for e-Rapor SMK, P5 Sub-Elements, PKL/DUDI, Rollover, and Alumni.
type Repository struct {
	db      *sql.DB
	dialect shared.Dialect
	iamRepo *iam.Repository
}

// NewRepository constructs an academic repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db:      db,
		dialect: shared.DetectDialect(db),
		iamRepo: iam.NewRepository(db),
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// GetActiveAcademicPeriod resolves the active academic year record (with ID).
func (r *Repository) GetActiveAcademicPeriod(ctx context.Context) (AcademicPeriod, error) {
	var p AcademicPeriod
	var activeInt, lockedInt int
	err := r.db.QueryRowContext(ctx, `
		SELECT id, name, semester, is_active, COALESCE(grading_locked, 0)
		FROM academic_years
		WHERE is_active = 1
		ORDER BY id DESC LIMIT 1
	`).Scan(&p.ID, &p.Name, &p.Semester, &activeInt, &lockedInt)
	if err == nil {
		p.IsActive = activeInt == 1
		p.GradingLocked = lockedInt == 1
		return p, nil
	}
	// Fallback to latest academic year row
	err = r.db.QueryRowContext(ctx, `
		SELECT id, name, semester, is_active, COALESCE(grading_locked, 0)
		FROM academic_years
		ORDER BY id DESC LIMIT 1
	`).Scan(&p.ID, &p.Name, &p.Semester, &activeInt, &lockedInt)
	if err == nil {
		p.IsActive = activeInt == 1
		p.GradingLocked = lockedInt == 1
		return p, nil
	}
	return AcademicPeriod{ID: 0, Name: "2026/2027", Semester: 1}, nil
}

// ResolveOrCreateAcademicYear finds an academic_years row or inserts it inside tx.
func (r *Repository) ResolveOrCreateAcademicYearTx(ctx context.Context, tx *sql.Tx, name string, semester int) (int, error) {
	var id int
	err := tx.QueryRowContext(ctx, `SELECT id FROM academic_years WHERE name = ? AND semester = ? LIMIT 1`, name, semester).Scan(&id)
	if err == nil && id > 0 {
		return id, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO academic_years (name, semester, is_active, grading_locked) VALUES (?, ?, 0, 0)`, name, semester)
	if err != nil {
		return 0, err
	}
	newID, _ := res.LastInsertId()
	return int(newID), nil
}

// TeacherCanAccessAssignment checks direct assignment or approved active cover assignment.
func (r *Repository) TeacherCanAccessAssignment(ctx context.Context, staffID, assignmentID int) (bool, error) {
	if staffID <= 0 || assignmentID <= 0 {
		return false, nil
	}
	var cnt int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM teacher_assignments WHERE id = ? AND staff_id = ?
	`, assignmentID, staffID).Scan(&cnt)
	if err == nil && cnt > 0 {
		return true, nil
	}
	hasCover, err := shared.TableExists(ctx, r.db, r.dialect, "teacher_cover_assignments")
	if err != nil || !hasCover {
		return false, nil
	}
	today := time.Now().Format("2006-01-02")
	err = r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM teacher_cover_assignments
		WHERE timetable_id IN (SELECT id FROM class_timetables WHERE assignment_id = ?)
		  AND cover_staff_id = ?
		  AND cover_date = ?
		  AND status IN ('assigned', 'completed')
	`, assignmentID, staffID, today).Scan(&cnt)
	return err == nil && cnt > 0, nil
}

// ListLearningObjectives returns TPs filtered by subject/academic year/grade level.
func (r *Repository) ListLearningObjectives(ctx context.Context, subjectID, academicYearID int, gradeLevel string) ([]LearningObjective, error) {
	query := `
		SELECT lo.id, lo.subject_id, COALESCE(sub.name, ''), lo.academic_year_id,
		       lo.grade_level, lo.phase, COALESCE(lo.element_name, ''), COALESCE(lo.tp_code, ''),
		       lo.description, COALESCE(lo.erapor_tp_uuid, ''), lo.created_by_staff_id, lo.is_active
		FROM learning_objectives lo
		JOIN subjects sub ON sub.id = lo.subject_id
		WHERE 1=1`
	var args []any
	if subjectID > 0 {
		query += ` AND lo.subject_id = ?`
		args = append(args, subjectID)
	}
	if academicYearID > 0 {
		query += ` AND lo.academic_year_id = ?`
		args = append(args, academicYearID)
	}
	if strings.TrimSpace(gradeLevel) != "" {
		query += ` AND lo.grade_level = ?`
		args = append(args, strings.TrimSpace(gradeLevel))
	}
	query += ` ORDER BY lo.subject_id ASC, lo.tp_code ASC, lo.id ASC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]LearningObjective, 0)
	for rows.Next() {
		var item LearningObjective
		var staffNull sql.NullInt64
		var act int
		if err := rows.Scan(
			&item.ID, &item.SubjectID, &item.SubjectName, &item.AcademicYearID,
			&item.GradeLevel, &item.Phase, &item.ElementName, &item.TPCode,
			&item.Description, &item.EraporTPUUID, &staffNull, &act,
		); err != nil {
			return nil, err
		}
		if staffNull.Valid {
			v := int(staffNull.Int64)
			item.CreatedByStaffID = &v
		}
		item.IsActive = act == 1
		list = append(list, item)
	}
	return list, rows.Err()
}

// CreateLearningObjective inserts a new TP and records audit log if actor is admin.
func (r *Repository) CreateLearningObjective(ctx context.Context, actor iam.ActorContext, in LearningObjective) (int, error) {
	var newID int64
	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(txCtx, `
			INSERT INTO learning_objectives (
				subject_id, academic_year_id, grade_level, phase, element_name,
				tp_code, description, erapor_tp_uuid, created_by_staff_id, is_active
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, in.SubjectID, in.AcademicYearID, in.GradeLevel, in.Phase, in.ElementName,
			in.TPCode, in.Description, in.EraporTPUUID, in.CreatedByStaffID, boolToInt(in.IsActive))
		if err != nil {
			return err
		}
		newID, _ = res.LastInsertId()
		if actor.UserID > 0 {
			_ = r.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
				ActorType:  "user",
				ActorID:    actor.UserID,
				ActorName:  actor.DisplayName(),
				Action:     "CREATE",
				Module:     "academic",
				EntityType: "learning_objectives",
				EntityID:   int(newID),
				NewValues:  in,
				IPAddress:  actor.IPAddress,
				UserAgent:  actor.UserAgent,
			})
		}
		return nil
	})
	return int(newID), err
}

// ListAssessmentPlans lists formative/summative plans for an assignment, batch-loading linked TP IDs.
func (r *Repository) ListAssessmentPlans(ctx context.Context, assignmentID int) ([]AssessmentPlan, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, assignment_id, academic_year_id, assessment_category, title, weight,
		       lms_assignment_id, is_included_in_erapor, COALESCE(created_at, '')
		FROM assessment_plans
		WHERE assignment_id = ?
		ORDER BY id ASC
	`, assignmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	plans := make([]AssessmentPlan, 0)
	planIDs := make([]int, 0)
	for rows.Next() {
		var p AssessmentPlan
		var lmsNull sql.NullInt64
		var inc int
		if err := rows.Scan(
			&p.ID, &p.AssignmentID, &p.AcademicYearID, &p.AssessmentCategory,
			&p.Title, &p.Weight, &lmsNull, &inc, &p.CreatedAt,
		); err != nil {
			return nil, err
		}
		if lmsNull.Valid {
			v := int(lmsNull.Int64)
			p.LMSAssignmentID = &v
		}
		p.IsIncludedInErapor = inc == 1
		p.TPIDs = []int{}
		plans = append(plans, p)
		planIDs = append(planIDs, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(planIDs) == 0 {
		return plans, nil
	}

	// Batch load assessment_plan_tps (zero N+1)
	args := make([]any, len(planIDs))
	for i, id := range planIDs {
		args[i] = id
	}
	tpRows, err := r.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT assessment_plan_id, tp_id FROM assessment_plan_tps WHERE assessment_plan_id IN (%s) ORDER BY tp_id ASC`,
			shared.Placeholders(len(planIDs))),
		args...)
	if err != nil {
		return nil, err
	}
	defer tpRows.Close()

	byPlan := make(map[int][]int, len(planIDs))
	for tpRows.Next() {
		var pid, tpid int
		if err := tpRows.Scan(&pid, &tpid); err != nil {
			return nil, err
		}
		byPlan[pid] = append(byPlan[pid], tpid)
	}
	for i := range plans {
		if ids, ok := byPlan[plans[i].ID]; ok {
			plans[i].TPIDs = ids
		}
	}
	return plans, tpRows.Err()
}

// CreateAssessmentPlan creates an assessment plan and binds TP IDs atomically.
func (r *Repository) CreateAssessmentPlan(ctx context.Context, in AssessmentPlan) (int, error) {
	var planID int64
	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(txCtx, `
			INSERT INTO assessment_plans (
				assignment_id, academic_year_id, assessment_category, title,
				weight, lms_assignment_id, is_included_in_erapor
			) VALUES (?, ?, ?, ?, ?, ?, ?)
		`, in.AssignmentID, in.AcademicYearID, in.AssessmentCategory, in.Title,
			in.Weight, in.LMSAssignmentID, boolToInt(in.IsIncludedInErapor))
		if err != nil {
			return err
		}
		planID, _ = res.LastInsertId()

		ins := r.dialect.InsertIgnoreVerb()
		for _, tpID := range in.TPIDs {
			if tpID <= 0 {
				continue
			}
			if _, err := tx.ExecContext(txCtx,
				fmt.Sprintf(`%s INTO assessment_plan_tps (assessment_plan_id, tp_id) VALUES (?, ?)`, ins),
				planID, tpID); err != nil {
				return err
			}
		}
		return nil
	})
	return int(planID), err
}

// AssignmentInfo holds key assignment fields without SELECT *.
type AssignmentInfo struct {
	ID           int
	StaffID      int
	SubjectID    int
	ClassID      int
	AcademicYear string
	Semester     int
}

// GetAssignmentInfo returns metadata for a teacher_assignments row.
func (r *Repository) GetAssignmentInfo(ctx context.Context, assignmentID int) (AssignmentInfo, error) {
	var a AssignmentInfo
	err := r.db.QueryRowContext(ctx, `
		SELECT id, staff_id, subject_id, class_id, COALESCE(academic_year, '2026/2027'), COALESCE(semester, 1)
		FROM teacher_assignments WHERE id = ?
	`, assignmentID).Scan(&a.ID, &a.StaffID, &a.SubjectID, &a.ClassID, &a.AcademicYear, &a.Semester)
	return a, err
}

// UpsertStudentTPScoresTx saves TP scores and returns affected count.
func (r *Repository) UpsertStudentTPScoresTx(ctx context.Context, tx *sql.Tx, items []StudentTPScore) (int, error) {
	upsertSQL := `
		INSERT INTO student_tp_scores (student_id, assessment_plan_id, tp_id, score, is_achieved, updated_at)
		VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(student_id, assessment_plan_id, tp_id) DO UPDATE SET
			score = excluded.score,
			is_achieved = excluded.is_achieved,
			updated_at = CURRENT_TIMESTAMP`
	if r.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO student_tp_scores (student_id, assessment_plan_id, tp_id, score, is_achieved, updated_at)
		VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON DUPLICATE KEY UPDATE
			score = VALUES(score),
			is_achieved = VALUES(is_achieved),
			updated_at = CURRENT_TIMESTAMP`
	}

	count := 0
	for _, item := range items {
		if item.StudentID <= 0 || item.AssessmentPlanID <= 0 || item.TPID <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, upsertSQL, item.StudentID, item.AssessmentPlanID, item.TPID, item.Score, boolToInt(item.IsAchieved)); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// GetAssignmentTPMatrix loads students in class, their TP scores, and subject_grades summary in batched queries.
func (r *Repository) GetAssignmentTPMatrix(ctx context.Context, assignmentID int) (AssignmentInfo, []StudentTPMatrixItem, error) {
	info, err := r.GetAssignmentInfo(ctx, assignmentID)
	if err != nil {
		return info, nil, err
	}

	sRows, err := r.db.QueryContext(ctx, `
		SELECT id, COALESCE(nis, ''), COALESCE(nisn, COALESCE(nis_siswa, '')), COALESCE(name, '')
		FROM students
		WHERE class_id = ? AND status = 'active'
		ORDER BY name ASC
	`, info.ClassID)
	if err != nil {
		return info, nil, err
	}
	defer sRows.Close()

	rowsList := make([]StudentTPMatrixItem, 0)
	byStudent := make(map[int]int)
	for sRows.Next() {
		var st StudentTPMatrixItem
		if err := sRows.Scan(&st.StudentID, &st.StudentNIS, &st.StudentNISN, &st.StudentName); err != nil {
			return info, nil, err
		}
		st.EraporSyncStatus = "draft"
		st.Scores = []StudentTPScore{}
		byStudent[st.StudentID] = len(rowsList)
		rowsList = append(rowsList, st)
	}
	if err := sRows.Err(); err != nil {
		return info, nil, err
	}
	if len(rowsList) == 0 {
		return info, rowsList, nil
	}

	// Batch load subject_grades
	gRows, err := r.db.QueryContext(ctx, `
		SELECT student_id, COALESCE(final_score, 0),
		       COALESCE(highest_achievement_desc, ''), COALESCE(lowest_achievement_desc, ''),
		       COALESCE(erapor_sync_status, 'draft')
		FROM subject_grades
		WHERE assignment_id = ?
	`, assignmentID)
	if err == nil {
		defer gRows.Close()
		for gRows.Next() {
			var sid int
			var fs float64
			var hi, lo, st string
			if gRows.Scan(&sid, &fs, &hi, &lo, &st) == nil {
				if idx, ok := byStudent[sid]; ok {
					rowsList[idx].FinalScore = fs
					rowsList[idx].HighestAchievement = hi
					rowsList[idx].LowestAchievement = lo
					rowsList[idx].EraporSyncStatus = st
				}
			}
		}
	}

	// Batch load TP scores across plans belonging to this assignment
	scRows, err := r.db.QueryContext(ctx, `
		SELECT ts.id, ts.student_id, ts.assessment_plan_id, ts.tp_id,
		       COALESCE(lo.tp_code, ''), COALESCE(lo.description, ''), ts.score, ts.is_achieved
		FROM student_tp_scores ts
		JOIN assessment_plans ap ON ap.id = ts.assessment_plan_id
		JOIN learning_objectives lo ON lo.id = ts.tp_id
		WHERE ap.assignment_id = ?
		ORDER BY ts.student_id ASC, ts.assessment_plan_id ASC, lo.tp_code ASC, ts.tp_id ASC
	`, assignmentID)
	if err != nil {
		return info, rowsList, err
	}
	defer scRows.Close()

	for scRows.Next() {
		var sc StudentTPScore
		var ach int
		if err := scRows.Scan(&sc.ID, &sc.StudentID, &sc.AssessmentPlanID, &sc.TPID, &sc.TPCode, &sc.TPDescription, &sc.Score, &ach); err != nil {
			return info, rowsList, err
		}
		sc.IsAchieved = ach == 1
		if idx, ok := byStudent[sc.StudentID]; ok {
			rowsList[idx].Scores = append(rowsList[idx].Scores, sc)
		}
	}
	return info, rowsList, scRows.Err()
}

// ListP5SubElements returns sub-elements for a P5 project.
func (r *Repository) ListP5SubElements(ctx context.Context, projectID int) ([]P5SubElement, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, project_id, dimension_code, element_name, sub_element_name
		FROM p5_sub_elements
		WHERE project_id = ?
		ORDER BY id ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]P5SubElement, 0)
	for rows.Next() {
		var item P5SubElement
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.DimensionCode, &item.ElementName, &item.SubElementName); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// CreateP5SubElement inserts a P5 sub-element and syncs p5_project_dimensions.
func (r *Repository) CreateP5SubElement(ctx context.Context, in P5SubElement) (int, error) {
	var newID int64
	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		ins := r.dialect.InsertIgnoreVerb()
		if _, err := tx.ExecContext(txCtx,
			fmt.Sprintf(`%s INTO p5_project_dimensions (project_id, dimension_code) VALUES (?, ?)`, ins),
			in.ProjectID, in.DimensionCode); err != nil {
			return err
		}
		res, err := tx.ExecContext(txCtx, `
			INSERT INTO p5_sub_elements (project_id, dimension_code, element_name, sub_element_name)
			VALUES (?, ?, ?, ?)
		`, in.ProjectID, in.DimensionCode, in.ElementName, in.SubElementName)
		if err != nil {
			return err
		}
		newID, _ = res.LastInsertId()
		return nil
	})
	return int(newID), err
}

// UpsertP5SubElementScores saves BB/MB/BSH/SB scores in a transaction.
func (r *Repository) UpsertP5SubElementScores(ctx context.Context, items []P5StudentSubElementScore) (int, error) {
	upsertSQL := `
		INSERT INTO p5_student_sub_element_scores (sub_element_id, student_id, achievement_level, notes)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(sub_element_id, student_id) DO UPDATE SET
			achievement_level = excluded.achievement_level,
			notes = excluded.notes`
	if r.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO p5_student_sub_element_scores (sub_element_id, student_id, achievement_level, notes)
		VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			achievement_level = VALUES(achievement_level),
			notes = VALUES(notes)`
	}

	cnt := 0
	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		for _, item := range items {
			if item.SubElementID <= 0 || item.StudentID <= 0 {
				continue
			}
			if _, err := tx.ExecContext(txCtx, upsertSQL, item.SubElementID, item.StudentID, item.AchievementLevel, item.Notes); err != nil {
				return err
			}
			cnt++
		}
		return nil
	})
	return cnt, err
}

// ListPKLIndustriesV2 returns expanded DUDI partner records.
func (r *Repository) ListPKLIndustriesV2(ctx context.Context) ([]PKLIndustryV2, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, COALESCE(address, ''), COALESCE(contact_person, ''), COALESCE(contact_phone, ''),
		       COALESCE(industry_sector, ''), COALESCE(city, ''), COALESCE(mou_number, ''),
		       COALESCE(CAST(mou_start_date AS CHAR), ''), COALESCE(CAST(mou_end_date AS CHAR), ''),
		       COALESCE(quota_per_period, 0), COALESCE(is_active, 1)
		FROM pkl_industries
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]PKLIndustryV2, 0)
	for rows.Next() {
		var item PKLIndustryV2
		var act int
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Address, &item.ContactPerson, &item.ContactPhone,
			&item.IndustrySector, &item.City, &item.MoUNumber, &item.MoUStartDate, &item.MoUEndDate,
			&item.QuotaPerPeriod, &act,
		); err != nil {
			return nil, err
		}
		item.IsActive = act == 1
		list = append(list, item)
	}
	return list, rows.Err()
}

// CreatePKLIndustryV2 creates a DUDI record with MoU and quota metadata.
func (r *Repository) CreatePKLIndustryV2(ctx context.Context, actor iam.ActorContext, in PKLIndustryV2) (int, error) {
	var newID int64
	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		var startPtr, endPtr any
		if strings.TrimSpace(in.MoUStartDate) != "" {
			startPtr = strings.TrimSpace(in.MoUStartDate)
		}
		if strings.TrimSpace(in.MoUEndDate) != "" {
			endPtr = strings.TrimSpace(in.MoUEndDate)
		}
		res, err := tx.ExecContext(txCtx, `
			INSERT INTO pkl_industries (
				name, address, contact_person, contact_phone,
				industry_sector, city, mou_number, mou_start_date, mou_end_date, quota_per_period, is_active
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, in.Name, in.Address, in.ContactPerson, in.ContactPhone,
			in.IndustrySector, in.City, in.MoUNumber, startPtr, endPtr, in.QuotaPerPeriod, boolToInt(in.IsActive))
		if err != nil {
			return err
		}
		newID, _ = res.LastInsertId()
		_ = r.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.DisplayName(),
			Action:     "CREATE",
			Module:     "academic",
			EntityType: "pkl_industries",
			EntityID:   int(newID),
			NewValues:  in,
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
		return nil
	})
	return int(newID), err
}

// ListPKLPlacementsV2 lists PKL placements including dual DUDI+School scores.
func (r *Repository) ListPKLPlacementsV2(ctx context.Context, academicYear string, mentorStaffID int) ([]PKLPlacementV2, error) {
	query := `
		SELECT p.id, p.student_id, COALESCE(s.nis, ''), COALESCE(s.name, ''), COALESCE(cl.name, ''),
		       p.industry_id, COALESCE(i.name, ''), p.mentor_staff_id, COALESCE(st.name, ''),
		       p.academic_year, COALESCE(p.start_date, ''), COALESCE(p.end_date, ''),
		       COALESCE(p.sk_number, ''), COALESCE(p.dudi_instructor_name, ''), COALESCE(p.dudi_instructor_phone, ''),
		       COALESCE(p.dudi_score, 0), COALESCE(p.school_score, 0), COALESCE(p.final_score, 0),
		       COALESCE(p.predicate, ''), COALESCE(p.att_present_days, 0), COALESCE(p.att_sick_days, 0),
		       COALESCE(p.att_absent_days, 0), COALESCE(p.competency_desc, ''), COALESCE(p.report_signatory, 'kepsek'),
		       COALESCE(p.notes, '')
		FROM pkl_placements p
		JOIN students s ON s.id = p.student_id
		LEFT JOIN classes cl ON cl.id = s.class_id
		JOIN pkl_industries i ON i.id = p.industry_id
		LEFT JOIN staff st ON st.id = p.mentor_staff_id
		WHERE 1=1`
	var args []any
	if strings.TrimSpace(academicYear) != "" {
		query += ` AND p.academic_year = ?`
		args = append(args, strings.TrimSpace(academicYear))
	}
	if mentorStaffID > 0 {
		query += ` AND p.mentor_staff_id = ?`
		args = append(args, mentorStaffID)
	}
	query += ` ORDER BY s.name ASC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]PKLPlacementV2, 0)
	for rows.Next() {
		var p PKLPlacementV2
		var mNull sql.NullInt64
		if err := rows.Scan(
			&p.ID, &p.StudentID, &p.StudentNIS, &p.StudentName, &p.ClassName,
			&p.IndustryID, &p.IndustryName, &mNull, &p.MentorName,
			&p.AcademicYear, &p.StartDate, &p.EndDate,
			&p.SKNumber, &p.DudiInstructorName, &p.DudiInstructorPhone,
			&p.DudiScore, &p.SchoolScore, &p.FinalScore,
			&p.Predicate, &p.AttPresentDays, &p.AttSickDays, &p.AttAbsentDays,
			&p.CompetencyDesc, &p.ReportSignatory, &p.Notes,
		); err != nil {
			return nil, err
		}
		if mNull.Valid {
			v := int(mNull.Int64)
			p.MentorStaffID = &v
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// UpdatePKLPlacementGradeV2 updates dual scores, attendance days, competency description, and final score.
func (r *Repository) UpdatePKLPlacementGradeV2(ctx context.Context, placementID int, mentorStaffID int, enforceMentor bool, in PKLPlacementV2) error {
	query := `
		UPDATE pkl_placements
		SET dudi_instructor_name = ?, dudi_instructor_phone = ?,
		    dudi_score = ?, school_score = ?, final_score = ?, predicate = ?,
		    att_present_days = ?, att_sick_days = ?, att_absent_days = ?,
		    competency_desc = ?, report_signatory = ?, notes = ?
		WHERE id = ?`
	args := []any{
		in.DudiInstructorName, in.DudiInstructorPhone,
		in.DudiScore, in.SchoolScore, in.FinalScore, in.Predicate,
		in.AttPresentDays, in.AttSickDays, in.AttAbsentDays,
		in.CompetencyDesc, in.ReportSignatory, in.Notes,
		placementID,
	}
	if enforceMentor {
		query += ` AND mentor_staff_id = ?`
		args = append(args, mentorStaffID)
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UpsertEraporSyncMapping binds a local entity ID to official e-Rapor UUID/token.
func (r *Repository) UpsertEraporSyncMapping(ctx context.Context, actor iam.ActorContext, in EraporSyncMapping) error {
	upsertSQL := `
		INSERT INTO erapor_sync_mappings (entity_type, local_id, erapor_uuid, erapor_token, last_synced_at)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(entity_type, local_id) DO UPDATE SET
			erapor_uuid = excluded.erapor_uuid,
			erapor_token = excluded.erapor_token,
			last_synced_at = CURRENT_TIMESTAMP`
	if r.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO erapor_sync_mappings (entity_type, local_id, erapor_uuid, erapor_token, last_synced_at)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON DUPLICATE KEY UPDATE
			erapor_uuid = VALUES(erapor_uuid),
			erapor_token = VALUES(erapor_token),
			last_synced_at = CURRENT_TIMESTAMP`
	}
	return shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, upsertSQL, in.EntityType, in.LocalID, in.EraporUUID, in.EraporToken); err != nil {
			return err
		}
		if actor.UserID > 0 {
			_ = r.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
				ActorType:  "user",
				ActorID:    actor.UserID,
				ActorName:  actor.DisplayName(),
				Action:     "UPSERT",
				Module:     "academic",
				EntityType: "erapor_sync_mappings",
				EntityID:   in.LocalID,
				NewValues:  in,
				IPAddress:  actor.IPAddress,
				UserAgent:  actor.UserAgent,
			})
		}
		return nil
	})
}

// RecordSyncLogTx inserts a row into erapor_sync_logs.
func (r *Repository) RecordSyncLogTx(ctx context.Context, exec shared.SQLExecutor, logEntry EraporSyncLog) error {
	if exec == nil {
		exec = r.db
	}
	var uidPtr any
	if logEntry.PerformedByUserID != nil && *logEntry.PerformedByUserID > 0 {
		uidPtr = *logEntry.PerformedByUserID
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO erapor_sync_logs (
			sync_direction, sync_method, assignment_id, academic_year_id,
			affected_rows, status, notes, performed_by_user_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, logEntry.SyncDirection, logEntry.SyncMethod, logEntry.AssignmentID,
		logEntry.AcademicYearID, logEntry.AffectedRows, logEntry.Status,
		logEntry.Notes, uidPtr)
	return err
}

// ListSyncLogs returns keyset-paginated e-Rapor sync logs.
func (r *Repository) ListSyncLogs(ctx context.Context, page shared.PageRequest) (shared.PageResponse[EraporSyncLog], error) {
	page = page.Normalize()
	cond, condArgs, err := shared.CursorCondition("id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[EraporSyncLog]{}, err
	}
	if cond == "" {
		cond = "1=1"
	}
	query := fmt.Sprintf(`
		SELECT id, sync_direction, sync_method, assignment_id, academic_year_id,
		       affected_rows, status, COALESCE(notes, ''), performed_by_user_id, COALESCE(created_at, '')
		FROM erapor_sync_logs
		WHERE %s
		ORDER BY id DESC
		LIMIT ?
	`, cond)
	args := append(condArgs, page.FetchLimit())
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[EraporSyncLog]{}, err
	}
	defer rows.Close()

	items := make([]EraporSyncLog, 0)
	for rows.Next() {
		var item EraporSyncLog
		var assignNull, userNull sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.SyncDirection, &item.SyncMethod, &assignNull,
			&item.AcademicYearID, &item.AffectedRows, &item.Status, &item.Notes,
			&userNull, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[EraporSyncLog]{}, err
		}
		if assignNull.Valid {
			v := int(assignNull.Int64)
			item.AssignmentID = &v
		}
		if userNull.Valid {
			v := int(userNull.Int64)
			item.PerformedByUserID = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[EraporSyncLog]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(x EraporSyncLog) int64 { return x.ID }), nil
}

// UpsertGradeTarget saves a student's baseline/target score.
func (r *Repository) UpsertGradeTarget(ctx context.Context, in StudentGradeTarget) error {
	upsertSQL := `
		INSERT INTO student_grade_targets (student_id, subject_id, academic_year_id, baseline_score, target_score, notes)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(student_id, subject_id, academic_year_id) DO UPDATE SET
			baseline_score = excluded.baseline_score,
			target_score = excluded.target_score,
			notes = excluded.notes`
	if r.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO student_grade_targets (student_id, subject_id, academic_year_id, baseline_score, target_score, notes)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			baseline_score = VALUES(baseline_score),
			target_score = VALUES(target_score),
			notes = VALUES(notes)`
	}
	_, err := r.db.ExecContext(ctx, upsertSQL, in.StudentID, in.SubjectID, in.AcademicYearID, in.BaselineScore, in.TargetScore, in.Notes)
	return err
}

// CreateExternalAssessment saves a UKK/ANBK/TOEIC/BNSP record.
func (r *Repository) CreateExternalAssessment(ctx context.Context, in ExternalAssessment) (int, error) {
	var datePtr any
	if strings.TrimSpace(in.AssessedAt) != "" {
		datePtr = strings.TrimSpace(in.AssessedAt)
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO external_assessments (
			student_id, academic_year_id, assessment_type, title,
			organizer, score, predicate, certificate_no, assessed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, in.StudentID, in.AcademicYearID, in.AssessmentType, in.Title,
		in.Organizer, in.Score, in.Predicate, in.CertificateNo, datePtr)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return int(id), nil
}

// ListExternalAssessments returns external assessments filtered by student or year.
func (r *Repository) ListExternalAssessments(ctx context.Context, studentID, academicYearID int) ([]ExternalAssessment, error) {
	query := `
		SELECT ea.id, ea.student_id, COALESCE(s.name, ''), ea.academic_year_id,
		       ea.assessment_type, ea.title, COALESCE(ea.organizer, ''),
		       ea.score, COALESCE(ea.predicate, ''), COALESCE(ea.certificate_no, ''),
		       COALESCE(CAST(ea.assessed_at AS CHAR), '')
		FROM external_assessments ea
		JOIN students s ON s.id = ea.student_id
		WHERE 1=1`
	var args []any
	if studentID > 0 {
		query += ` AND ea.student_id = ?`
		args = append(args, studentID)
	}
	if academicYearID > 0 {
		query += ` AND ea.academic_year_id = ?`
		args = append(args, academicYearID)
	}
	query += ` ORDER BY ea.id DESC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]ExternalAssessment, 0)
	for rows.Next() {
		var item ExternalAssessment
		if err := rows.Scan(
			&item.ID, &item.StudentID, &item.StudentName, &item.AcademicYearID,
			&item.AssessmentType, &item.Title, &item.Organizer,
			&item.Score, &item.Predicate, &item.CertificateNo, &item.AssessedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// LoadAgentSyncBundle returns active period, mappings, and batched assignment grades for cmd/erapor-agent.
func (r *Repository) LoadAgentSyncBundle(ctx context.Context) (AgentSyncBundle, error) {
	period, err := r.GetActiveAcademicPeriod(ctx)
	if err != nil {
		return AgentSyncBundle{}, err
	}
	bundle := AgentSyncBundle{
		AcademicYear: period,
		Mappings:     []EraporSyncMapping{},
		Assignments:  []AgentAssignmentExport{},
	}

	mRows, err := r.db.QueryContext(ctx, `
		SELECT id, entity_type, local_id, COALESCE(erapor_uuid, ''), COALESCE(erapor_token, ''), COALESCE(last_synced_at, '')
		FROM erapor_sync_mappings
		ORDER BY entity_type ASC, local_id ASC
	`)
	if err == nil {
		defer mRows.Close()
		for mRows.Next() {
			var m EraporSyncMapping
			if mRows.Scan(&m.ID, &m.EntityType, &m.LocalID, &m.EraporUUID, &m.EraporToken, &m.LastSyncedAt) == nil {
				bundle.Mappings = append(bundle.Mappings, m)
			}
		}
	}

	tokenByAssign := make(map[int]string)
	for _, m := range bundle.Mappings {
		if m.EntityType == "assignment" {
			tokenByAssign[m.LocalID] = m.EraporToken
		}
	}

	aRows, err := r.db.QueryContext(ctx, `
		SELECT ta.id, ta.class_id, COALESCE(cl.name, ''), ta.subject_id, COALESCE(sub.code, ''), COALESCE(sub.name, ''),
		       COALESCE(st.nip, ''), COALESCE(st.name, ''), COALESCE(ta.academic_year, ?), COALESCE(ta.semester, ?)
		FROM teacher_assignments ta
		JOIN classes cl ON cl.id = ta.class_id
		JOIN subjects sub ON sub.id = ta.subject_id
		JOIN staff st ON st.id = ta.staff_id
		WHERE ta.academic_year = ? AND ta.semester = ? AND COALESCE(ta.is_archived, 0) = 0
		ORDER BY cl.name ASC, sub.name ASC
	`, period.Name, period.Semester, period.Name, period.Semester)
	if err != nil {
		return bundle, err
	}
	defer aRows.Close()

	assignIDs := make([]int, 0)
	assignIdx := make(map[int]int)
	for aRows.Next() {
		var a AgentAssignmentExport
		if err := aRows.Scan(
			&a.AssignmentID, &a.ClassID, &a.ClassName, &a.SubjectID, &a.SubjectCode, &a.SubjectName,
			&a.TeacherNIP, &a.TeacherName, &a.AcademicYear, &a.Semester,
		); err != nil {
			return bundle, err
		}
		a.EraporToken = tokenByAssign[a.AssignmentID]
		a.Grades = []AgentGradeExport{}
		assignIdx[a.AssignmentID] = len(bundle.Assignments)
		bundle.Assignments = append(bundle.Assignments, a)
		assignIDs = append(assignIDs, a.AssignmentID)
	}
	if len(assignIDs) == 0 {
		return bundle, nil
	}

	args := make([]any, len(assignIDs))
	for i, id := range assignIDs {
		args[i] = id
	}
	gRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT sg.assignment_id, sg.student_id, COALESCE(s.nis, ''), COALESCE(s.nisn, COALESCE(s.nis_siswa, '')),
		       COALESCE(s.name, ''), COALESCE(sg.final_score, 0),
		       COALESCE(sg.highest_achievement_desc, ''), COALESCE(sg.lowest_achievement_desc, ''),
		       COALESCE(sg.competency_desc, ''), COALESCE(sg.erapor_sync_status, 'draft')
		FROM subject_grades sg
		JOIN students s ON s.id = sg.student_id
		WHERE sg.assignment_id IN (%s)
		ORDER BY sg.assignment_id ASC, s.name ASC
	`, shared.Placeholders(len(assignIDs))), args...)
	if err != nil {
		return bundle, err
	}
	defer gRows.Close()

	for gRows.Next() {
		var aid int
		var g AgentGradeExport
		if err := gRows.Scan(
			&aid, &g.StudentID, &g.NIS, &g.NISN, &g.StudentName,
			&g.FinalScore, &g.HighestAchievementDesc, &g.LowestAchievementDesc,
			&g.CompetencyDesc, &g.EraporSyncStatus,
		); err != nil {
			return bundle, err
		}
		if idx, ok := assignIdx[aid]; ok {
			bundle.Assignments[idx].Grades = append(bundle.Assignments[idx].Grades, g)
		}
	}
	return bundle, gRows.Err()
}

// AcknowledgeAgentSync marks synced assignments/grades and records an erapor_sync_logs entry.
func (r *Repository) AcknowledgeAgentSync(ctx context.Context, actorUserID *int, assignmentIDs []int, status, notes, method string) error {
	period, _ := r.GetActiveAcademicPeriod(ctx)
	if method == "" {
		method = "local_agent_hybrid"
	}
	if status != "success" && status != "partial" && status != "failed" {
		status = "success"
	}
	return shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		affected := 0
		if status != "failed" && len(assignmentIDs) > 0 {
			args := make([]any, len(assignmentIDs))
			for i, id := range assignmentIDs {
				args[i] = id
			}
			res, err := tx.ExecContext(txCtx, fmt.Sprintf(`
				UPDATE subject_grades
				SET erapor_sync_status = 'synced', erapor_synced_at = CURRENT_TIMESTAMP
				WHERE assignment_id IN (%s)
			`, shared.Placeholders(len(assignmentIDs))), args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			affected = int(n)
		}
		var firstAssign *int
		if len(assignmentIDs) == 1 {
			firstAssign = &assignmentIDs[0]
		}
		return r.RecordSyncLogTx(txCtx, tx, EraporSyncLog{
			SyncDirection:     "export_to_erapor",
			SyncMethod:        method,
			AssignmentID:      firstAssign,
			AcademicYearID:    period.ID,
			AffectedRows:      affected,
			Status:            status,
			Notes:             notes,
			PerformedByUserID: actorUserID,
		})
	})
}
