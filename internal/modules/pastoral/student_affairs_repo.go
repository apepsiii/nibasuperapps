package pastoral

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

// --- V2-021: Extracurriculars (Quota & Attendance), Custom Registers, Disciplinary Actions ---

func (r *Repository) ListExtracurricularsWithQuota(ctx context.Context, academicYearID int) ([]ExtracurricularDTO, error) {
	query := `
		SELECT e.id, e.name, e.coach_staff_id, COALESCE(st.name, ''), e.is_active,
		       COALESCE(e.max_quota, 30), COALESCE(e.category, 'umum'),
		       COALESCE(e.schedule_info, ''), COALESCE(e.description, ''),
		       COALESCE((
		           SELECT COUNT(*)
		           FROM extracurricular_enrollments ee
		           WHERE ee.extracurricular_id = e.id AND ee.academic_year_id = ? AND ee.status = 'active'
		       ), 0)
		FROM extracurriculars e
		LEFT JOIN staff st ON st.id = e.coach_staff_id
		ORDER BY e.name ASC
	`
	rows, err := r.db.QueryContext(ctx, query, academicYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ExtracurricularDTO, 0)
	for rows.Next() {
		var item ExtracurricularDTO
		var coachID sql.NullInt64
		var active int
		if err := rows.Scan(
			&item.ID, &item.Name, &coachID, &item.CoachName, &active,
			&item.MaxQuota, &item.Category, &item.ScheduleInfo, &item.Description,
			&item.ActiveEnrolled,
		); err != nil {
			return nil, err
		}
		if coachID.Valid && coachID.Int64 > 0 {
			v := int(coachID.Int64)
			item.CoachStaffID = &v
		}
		item.IsActive = active == 1
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateExtracurricularQuota(ctx context.Context, exec shared.SQLExecutor, ekskulID int, req UpdateExtracurricularQuotaRequest) error {
	var cnt int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM extracurriculars WHERE id = ?`, ekskulID).Scan(&cnt); err != nil {
		return err
	}
	if cnt == 0 {
		return ErrNotFound
	}
	isActive := 1
	if req.IsActive != nil && !*req.IsActive {
		isActive = 0
	}
	_, err := exec.ExecContext(ctx, `
		UPDATE extracurriculars
		SET name = ?, coach_staff_id = ?, max_quota = ?, category = ?, schedule_info = ?, description = ?, is_active = ?
		WHERE id = ?
	`, req.Name, req.CoachStaffID, req.MaxQuota, req.Category, req.ScheduleInfo, req.Description, isActive, ekskulID)
	return err
}

func (r *Repository) LockAndReadExtracurricularQuota(ctx context.Context, exec shared.SQLExecutor, ekskulID int) (int, bool, string, error) {
	if r.dialect.IsMySQL() {
		var maxQuota int
		var active int
		var name string
		err := exec.QueryRowContext(ctx, `
			SELECT COALESCE(max_quota, 30), is_active, name
			FROM extracurriculars
			WHERE id = ?
			FOR UPDATE
		`, ekskulID).Scan(&maxQuota, &active, &name)
		if err == sql.ErrNoRows {
			return 0, false, "", ErrNotFound
		}
		return maxQuota, active == 1, name, err
	}

	// SQLite: acquire a write lock on the target extracurricular row first inside the transaction
	// so concurrent goroutines serialize before counting active enrollments.
	res, err := exec.ExecContext(ctx, `UPDATE extracurriculars SET is_active = is_active WHERE id = ?`, ekskulID)
	if err != nil {
		return 0, false, "", err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return 0, false, "", ErrNotFound
	}
	var maxQuota int
	var active int
	var name string
	err = exec.QueryRowContext(ctx, `
		SELECT COALESCE(max_quota, 30), is_active, name
		FROM extracurriculars
		WHERE id = ?
	`, ekskulID).Scan(&maxQuota, &active, &name)
	if err == sql.ErrNoRows {
		return 0, false, "", ErrNotFound
	}
	return maxQuota, active == 1, name, err
}

func (r *Repository) GetEnrollmentStatusTx(ctx context.Context, exec shared.SQLExecutor, ekskulID, studentID, ayID int) (int, string, bool, error) {
	var id int
	var status string
	err := exec.QueryRowContext(ctx, `
		SELECT id, status
		FROM extracurricular_enrollments
		WHERE extracurricular_id = ? AND student_id = ? AND academic_year_id = ?
	`, ekskulID, studentID, ayID).Scan(&id, &status)
	if err == sql.ErrNoRows {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return id, status, true, nil
}

func (r *Repository) CountActiveExtracurricularEnrollments(ctx context.Context, exec shared.SQLExecutor, ekskulID, ayID int) (int, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM extracurricular_enrollments
		WHERE extracurricular_id = ? AND academic_year_id = ? AND status = 'active'
	`, ekskulID, ayID).Scan(&cnt)
	return cnt, err
}

func (r *Repository) InsertExtracurricularEnrollment(ctx context.Context, exec shared.SQLExecutor, ekskulID, studentID, ayID int) (int, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO extracurricular_enrollments (extracurricular_id, student_id, academic_year_id, status)
		VALUES (?, ?, ?, 'active')
	`, ekskulID, studentID, ayID)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) ReactivateExtracurricularEnrollment(ctx context.Context, exec shared.SQLExecutor, enrollmentID int) error {
	_, err := exec.ExecContext(ctx, `
		UPDATE extracurricular_enrollments
		SET status = 'active', enrolled_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, enrollmentID)
	return err
}

func (r *Repository) WithdrawExtracurricularEnrollment(ctx context.Context, exec shared.SQLExecutor, enrollmentID int) (int, int, error) {
	var studentID, ekskulID int
	err := exec.QueryRowContext(ctx, `
		SELECT student_id, extracurricular_id FROM extracurricular_enrollments WHERE id = ?
	`, enrollmentID).Scan(&studentID, &ekskulID)
	if err == sql.ErrNoRows {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	_, err = exec.ExecContext(ctx, `UPDATE extracurricular_enrollments SET status = 'withdrawn' WHERE id = ?`, enrollmentID)
	return studentID, ekskulID, err
}

func (r *Repository) ListExtracurricularEnrollments(ctx context.Context, ekskulID, studentID, ayID int, status string, page shared.PageRequest) (shared.PageResponse[ExtracurricularEnrollmentDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if ekskulID > 0 {
		where = append(where, "ee.extracurricular_id = ?")
		args = append(args, ekskulID)
	}
	if studentID > 0 {
		where = append(where, "ee.student_id = ?")
		args = append(args, studentID)
	}
	if ayID > 0 {
		where = append(where, "ee.academic_year_id = ?")
		args = append(args, ayID)
	}
	if status != "" {
		where = append(where, "ee.status = ?")
		args = append(args, status)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("ee.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[ExtracurricularEnrollmentDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT ee.id, ee.extracurricular_id, COALESCE(e.name, ''),
		       ee.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       ee.academic_year_id, COALESCE(ay.name, ''),
		       ee.status, COALESCE(CAST(ee.enrolled_at AS %s), '')
		FROM extracurricular_enrollments ee
		JOIN extracurriculars e ON e.id = ee.extracurricular_id
		JOIN students s ON s.id = ee.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN academic_years ay ON ay.id = ee.academic_year_id
		WHERE %s
		ORDER BY ee.id DESC
		LIMIT ?
	`, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[ExtracurricularEnrollmentDTO]{}, err
	}
	defer rows.Close()

	items := make([]ExtracurricularEnrollmentDTO, 0)
	for rows.Next() {
		var item ExtracurricularEnrollmentDTO
		if err := rows.Scan(
			&item.ID, &item.ExtracurricularID, &item.Extracurricular,
			&item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.AcademicYearID, &item.AcademicYearName,
			&item.Status, &item.EnrolledAt,
		); err != nil {
			return shared.PageResponse[ExtracurricularEnrollmentDTO]{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[ExtracurricularEnrollmentDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(x ExtracurricularEnrollmentDTO) int64 { return int64(x.ID) }), nil
}

func (r *Repository) UpsertExtracurricularAttendance(ctx context.Context, exec shared.SQLExecutor, ekskulID int, sessionDate string, item ExtracurricularAttendanceItem, markedBy *int) error {
	if r.dialect.IsMySQL() {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO extracurricular_attendances (extracurricular_id, session_date, student_id, status, notes, marked_by_staff_id)
			VALUES (?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE status = VALUES(status), notes = VALUES(notes), marked_by_staff_id = VALUES(marked_by_staff_id)
		`, ekskulID, sessionDate, item.StudentID, item.Status, item.Notes, markedBy)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO extracurricular_attendances (extracurricular_id, session_date, student_id, status, notes, marked_by_staff_id)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(extracurricular_id, session_date, student_id) DO UPDATE SET
			status = excluded.status,
			notes = excluded.notes,
			marked_by_staff_id = excluded.marked_by_staff_id
	`, ekskulID, sessionDate, item.StudentID, item.Status, item.Notes, markedBy)
	return err
}

func (r *Repository) ListExtracurricularAttendances(ctx context.Context, ekskulID int, sessionDate, startDate, endDate string, page shared.PageRequest) (shared.PageResponse[ExtracurricularAttendanceDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if ekskulID > 0 {
		where = append(where, "ea.extracurricular_id = ?")
		args = append(args, ekskulID)
	}
	if sessionDate != "" {
		where = append(where, "ea.session_date = ?")
		args = append(args, sessionDate)
	} else if startDate != "" && endDate != "" {
		where = append(where, "ea.session_date >= ? AND ea.session_date <= ?")
		args = append(args, startDate, endDate)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("ea.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[ExtracurricularAttendanceDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT ea.id, ea.extracurricular_id, CAST(ea.session_date AS %s),
		       ea.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       ea.status, COALESCE(ea.notes, ''), ea.marked_by_staff_id
		FROM extracurricular_attendances ea
		JOIN students s ON s.id = ea.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		WHERE %s
		ORDER BY ea.id DESC
		LIMIT ?
	`, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[ExtracurricularAttendanceDTO]{}, err
	}
	defer rows.Close()

	items := make([]ExtracurricularAttendanceDTO, 0)
	for rows.Next() {
		var item ExtracurricularAttendanceDTO
		var markedBy sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.ExtracurricularID, &item.SessionDate,
			&item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.Status, &item.Notes, &markedBy,
		); err != nil {
			return shared.PageResponse[ExtracurricularAttendanceDTO]{}, err
		}
		if markedBy.Valid && markedBy.Int64 > 0 {
			v := int(markedBy.Int64)
			item.MarkedByStaffID = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[ExtracurricularAttendanceDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(a ExtracurricularAttendanceDTO) int64 { return int64(a.ID) }), nil
}

// --- Custom Registers ---

func (r *Repository) ListCustomRegisters(ctx context.Context, academicYearID int) ([]CustomRegisterDTO, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT cr.id, cr.code, cr.name, cr.category, COALESCE(cr.description, ''), cr.is_active,
		       COALESCE(COUNT(crm.student_id), 0)
		FROM custom_registers cr
		LEFT JOIN custom_register_members crm
		       ON crm.register_id = cr.id AND (? = 0 OR crm.academic_year_id = ?)
		GROUP BY cr.id, cr.code, cr.name, cr.category, cr.description, cr.is_active
		ORDER BY cr.name ASC
	`, academicYearID, academicYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CustomRegisterDTO, 0)
	for rows.Next() {
		var item CustomRegisterDTO
		var active int
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.Category, &item.Description, &active, &item.MemberCount); err != nil {
			return nil, err
		}
		item.IsActive = active == 1
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) InsertCustomRegister(ctx context.Context, exec shared.SQLExecutor, req SaveCustomRegisterRequest) (int, error) {
	active := 1
	if req.IsActive != nil && !*req.IsActive {
		active = 0
	}
	res, err := exec.ExecContext(ctx, `
		INSERT INTO custom_registers (code, name, category, description, is_active)
		VALUES (?, ?, ?, ?, ?)
	`, req.Code, req.Name, req.Category, req.Description, active)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) UpdateCustomRegister(ctx context.Context, exec shared.SQLExecutor, id int, req SaveCustomRegisterRequest) error {
	active := 1
	if req.IsActive != nil && !*req.IsActive {
		active = 0
	}
	res, err := exec.ExecContext(ctx, `
		UPDATE custom_registers
		SET code = ?, name = ?, category = ?, description = ?, is_active = ?
		WHERE id = ?
	`, req.Code, req.Name, req.Category, req.Description, active, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) CustomRegisterExists(ctx context.Context, exec shared.SQLExecutor, id int) (bool, error) {
	var cnt int
	err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM custom_registers WHERE id = ?`, id).Scan(&cnt)
	return cnt > 0, err
}

func (r *Repository) ListCustomRegisterMembers(ctx context.Context, registerID, ayID int) ([]CustomRegisterMemberDTO, error) {
	where := []string{"1=1"}
	args := make([]any, 0, 3)
	if registerID > 0 {
		where = append(where, "crm.register_id = ?")
		args = append(args, registerID)
	}
	if ayID > 0 {
		where = append(where, "crm.academic_year_id = ?")
		args = append(args, ayID)
	}
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT crm.register_id, cr.code, cr.name,
		       crm.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       crm.academic_year_id, COALESCE(ay.name, ''),
		       COALESCE(crm.notes, ''), COALESCE(CAST(crm.added_at AS %s), '')
		FROM custom_register_members crm
		JOIN custom_registers cr ON cr.id = crm.register_id
		JOIN students s ON s.id = crm.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN academic_years ay ON ay.id = crm.academic_year_id
		WHERE %s
		ORDER BY s.name ASC
	`, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CustomRegisterMemberDTO, 0)
	for rows.Next() {
		var item CustomRegisterMemberDTO
		if err := rows.Scan(
			&item.RegisterID, &item.RegisterCode, &item.RegisterName,
			&item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.AcademicYearID, &item.AcademicYearName,
			&item.Notes, &item.AddedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertCustomRegisterMember(ctx context.Context, exec shared.SQLExecutor, registerID, studentID, ayID int, notes string) error {
	if r.dialect.IsMySQL() {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO custom_register_members (register_id, student_id, academic_year_id, notes)
			VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE notes = VALUES(notes), added_at = CURRENT_TIMESTAMP
		`, registerID, studentID, ayID, notes)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO custom_register_members (register_id, student_id, academic_year_id, notes)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(register_id, student_id, academic_year_id) DO UPDATE SET
			notes = excluded.notes,
			added_at = CURRENT_TIMESTAMP
	`, registerID, studentID, ayID, notes)
	return err
}

func (r *Repository) DeleteCustomRegisterMember(ctx context.Context, exec shared.SQLExecutor, registerID, studentID, ayID int) error {
	res, err := exec.ExecContext(ctx, `
		DELETE FROM custom_register_members
		WHERE register_id = ? AND student_id = ? AND academic_year_id = ?
	`, registerID, studentID, ayID)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Disciplinary Actions (SP1/SP2/SP3/Suspension) ---

func (r *Repository) ListDisciplinaryActions(ctx context.Context, studentID int, actionType, startDate, endDate string, page shared.PageRequest) (shared.PageResponse[DisciplinaryActionDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if studentID > 0 {
		where = append(where, "da.student_id = ?")
		args = append(args, studentID)
	}
	if actionType != "" {
		where = append(where, "da.action_type = ?")
		args = append(args, actionType)
	}
	if startDate != "" && endDate != "" {
		where = append(where, "da.start_date >= ? AND da.start_date <= ?")
		args = append(args, startDate, endDate)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("da.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[DisciplinaryActionDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT da.id, da.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       da.action_type, COALESCE(da.letter_number, ''), CAST(da.start_date AS %s),
		       COALESCE(CAST(da.end_date AS %s), ''), da.reason, COALESCE(da.attachment_url, ''),
		       COALESCE(da.evidence_url, ''), COALESCE(NULLIF(da.document_url, ''), da.attachment_url, ''),
		       da.parent_acknowledged, da.issued_by_user_id, COALESCE(u.full_name, u.username, ''),
		       COALESCE(CAST(da.created_at AS %s), '')
		FROM student_disciplinary_actions da
		JOIN students s ON s.id = da.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN users u ON u.id = da.issued_by_user_id
		WHERE %s
		ORDER BY da.id DESC
		LIMIT ?
	`, castType, castType, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[DisciplinaryActionDTO]{}, err
	}
	defer rows.Close()

	items := make([]DisciplinaryActionDTO, 0)
	for rows.Next() {
		var item DisciplinaryActionDTO
		var ack int
		if err := rows.Scan(
			&item.ID, &item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.ActionType, &item.LetterNumber, &item.StartDate, &item.EndDate,
			&item.Reason, &item.AttachmentURL, &item.EvidenceURL, &item.DocumentURL, &ack,
			&item.IssuedByUserID, &item.IssuedByName, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[DisciplinaryActionDTO]{}, err
		}
		item.ParentAcknowledged = ack == 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[DisciplinaryActionDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(d DisciplinaryActionDTO) int64 { return int64(d.ID) }), nil
}

func (r *Repository) InsertDisciplinaryAction(ctx context.Context, exec shared.SQLExecutor, req CreateDisciplinaryActionRequest, issuedByUserID int) (int, error) {
	var endDate any
	if req.EndDate != "" {
		endDate = req.EndDate
	}
	ack := 0
	if req.ParentAcknowledged {
		ack = 1
	}
	docURL := req.DocumentURL
	if docURL == "" {
		docURL = req.AttachmentURL
	}
	res, err := exec.ExecContext(ctx, `
		INSERT INTO student_disciplinary_actions (
			student_id, action_type, letter_number, start_date, end_date,
			reason, attachment_url, evidence_url, document_url, parent_acknowledged, issued_by_user_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.StudentID, req.ActionType, req.LetterNumber, req.StartDate, endDate, req.Reason, docURL, req.EvidenceURL, docURL, ack, issuedByUserID)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) UpdateDisciplinaryAcknowledged(ctx context.Context, exec shared.SQLExecutor, actionID int, acknowledged bool) (int, error) {
	var studentID int
	if err := exec.QueryRowContext(ctx, `SELECT student_id FROM student_disciplinary_actions WHERE id = ?`, actionID).Scan(&studentID); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, err
	}
	val := 0
	if acknowledged {
		val = 1
	}
	_, err := exec.ExecContext(ctx, `UPDATE student_disciplinary_actions SET parent_acknowledged = ? WHERE id = ?`, val, actionID)
	return studentID, err
}

func (r *Repository) UpdateDisciplinaryAction(ctx context.Context, exec shared.SQLExecutor, actionID int, req CreateDisciplinaryActionRequest) (int, error) {
	var existingStudentID int
	if err := exec.QueryRowContext(ctx, `SELECT student_id FROM student_disciplinary_actions WHERE id = ?`, actionID).Scan(&existingStudentID); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, err
	}
	var endDate any
	if req.EndDate != "" {
		endDate = req.EndDate
	}
	ack := 0
	if req.ParentAcknowledged {
		ack = 1
	}
	docURL := req.DocumentURL
	if docURL == "" {
		docURL = req.AttachmentURL
	}
	_, err := exec.ExecContext(ctx, `
		UPDATE student_disciplinary_actions
		SET student_id = ?, action_type = ?, letter_number = ?, start_date = ?, end_date = ?,
		    reason = ?, attachment_url = ?, evidence_url = ?, document_url = ?, parent_acknowledged = ?
		WHERE id = ?
	`, req.StudentID, req.ActionType, req.LetterNumber, req.StartDate, endDate, req.Reason, docURL, req.EvidenceURL, docURL, ack, actionID)
	return req.StudentID, err
}

func (r *Repository) DeleteDisciplinaryAction(ctx context.Context, exec shared.SQLExecutor, actionID int) (int, error) {
	var studentID int
	if err := exec.QueryRowContext(ctx, `SELECT student_id FROM student_disciplinary_actions WHERE id = ?`, actionID).Scan(&studentID); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, err
	}
	_, err := exec.ExecContext(ctx, `DELETE FROM student_disciplinary_actions WHERE id = ?`, actionID)
	return studentID, err
}
