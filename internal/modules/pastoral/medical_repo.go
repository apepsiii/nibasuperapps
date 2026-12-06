package pastoral

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

func (r *Repository) GetStudentParentPhone(ctx context.Context, exec shared.SQLExecutor, studentID int) (string, string, error) {
	var studentName, phone string
	// Prefer normalized student_guardians primary contact; fallback to legacy students.parent_phone.
	err := exec.QueryRowContext(ctx, `
		SELECT COALESCE(s.name, ''),
		       COALESCE(
		           (SELECT g.phone
		            FROM student_guardians sg
		            JOIN guardians g ON g.id = sg.guardian_id
		            WHERE sg.student_id = s.id AND TRIM(g.phone) != ''
		            ORDER BY sg.is_primary_contact DESC, sg.id ASC
		            LIMIT 1),
		           s.parent_phone,
		           ''
		       )
		FROM students s
		WHERE s.id = ?
	`, studentID).Scan(&studentName, &phone)
	if err == sql.ErrNoRows {
		return "", "", ErrNotFound
	}
	return studentName, strings.TrimSpace(phone), err
}

func (r *Repository) GetMedicalProfile(ctx context.Context, exec shared.SQLExecutor, studentID int) (MedicalProfileDTO, error) {
	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT s.id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       COALESCE(mp.blood_type, ''), COALESCE(mp.rhesus, ''),
		       COALESCE(mp.allergies, ''), COALESCE(mp.chronic_conditions, ''),
		       COALESCE(mp.immunization_notes, ''), COALESCE(mp.medication_permission, 1),
		       COALESCE(mp.emergency_notes, ''), COALESCE(CAST(mp.updated_at AS %s), '')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN student_medical_profiles mp ON mp.student_id = s.id
		WHERE s.id = ?
	`, castType)

	var item MedicalProfileDTO
	var medPerm int
	err := exec.QueryRowContext(ctx, query, studentID).Scan(
		&item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
		&item.BloodType, &item.Rhesus, &item.Allergies, &item.ChronicConditions,
		&item.ImmunizationNotes, &medPerm, &item.EmergencyNotes, &item.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return MedicalProfileDTO{}, ErrNotFound
	}
	if err != nil {
		return MedicalProfileDTO{}, err
	}
	item.MedicationPermission = medPerm == 1
	return item, nil
}

func (r *Repository) ListMedicalProfiles(ctx context.Context, search string, page shared.PageRequest) (shared.PageResponse[MedicalProfileDTO], error) {
	page = page.Normalize()
	page.Desc = false

	where := []string{"1=1"}
	args := make([]any, 0, 4)
	if pat := shared.PrefixLikePattern(search); pat != "" {
		where = append(where, `(s.nis LIKE ? OR s.name LIKE ?)`)
		args = append(args, pat, pat)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("s.id", page.Cursor, false)
	if err != nil {
		return shared.PageResponse[MedicalProfileDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT s.id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       COALESCE(mp.blood_type, ''), COALESCE(mp.rhesus, ''),
		       COALESCE(mp.allergies, ''), COALESCE(mp.chronic_conditions, ''),
		       COALESCE(mp.immunization_notes, ''), COALESCE(mp.medication_permission, 1),
		       COALESCE(mp.emergency_notes, ''), COALESCE(CAST(mp.updated_at AS %s), '')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN student_medical_profiles mp ON mp.student_id = s.id
		WHERE %s
		ORDER BY s.id ASC
		LIMIT ?
	`, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[MedicalProfileDTO]{}, err
	}
	defer rows.Close()

	items := make([]MedicalProfileDTO, 0)
	for rows.Next() {
		var item MedicalProfileDTO
		var medPerm int
		if err := rows.Scan(
			&item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.BloodType, &item.Rhesus, &item.Allergies, &item.ChronicConditions,
			&item.ImmunizationNotes, &medPerm, &item.EmergencyNotes, &item.UpdatedAt,
		); err != nil {
			return shared.PageResponse[MedicalProfileDTO]{}, err
		}
		item.MedicationPermission = medPerm == 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[MedicalProfileDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(m MedicalProfileDTO) int64 { return int64(m.StudentID) }), nil
}

func (r *Repository) UpsertMedicalProfile(ctx context.Context, exec shared.SQLExecutor, studentID int, req UpsertMedicalProfileRequest) error {
	perm := 0
	if req.MedicationPermission {
		perm = 1
	}
	if r.dialect.IsMySQL() {
		_, err := exec.ExecContext(ctx, `
			INSERT INTO student_medical_profiles (
				student_id, blood_type, rhesus, allergies, chronic_conditions,
				immunization_notes, medication_permission, emergency_notes
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE
				blood_type = VALUES(blood_type),
				rhesus = VALUES(rhesus),
				allergies = VALUES(allergies),
				chronic_conditions = VALUES(chronic_conditions),
				immunization_notes = VALUES(immunization_notes),
				medication_permission = VALUES(medication_permission),
				emergency_notes = VALUES(emergency_notes),
				updated_at = CURRENT_TIMESTAMP
		`, studentID, req.BloodType, req.Rhesus, req.Allergies, req.ChronicConditions, req.ImmunizationNotes, perm, req.EmergencyNotes)
		return err
	}
	_, err := exec.ExecContext(ctx, `
		INSERT INTO student_medical_profiles (
			student_id, blood_type, rhesus, allergies, chronic_conditions,
			immunization_notes, medication_permission, emergency_notes
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(student_id) DO UPDATE SET
			blood_type = excluded.blood_type,
			rhesus = excluded.rhesus,
			allergies = excluded.allergies,
			chronic_conditions = excluded.chronic_conditions,
			immunization_notes = excluded.immunization_notes,
			medication_permission = excluded.medication_permission,
			emergency_notes = excluded.emergency_notes,
			updated_at = CURRENT_TIMESTAMP
	`, studentID, req.BloodType, req.Rhesus, req.Allergies, req.ChronicConditions, req.ImmunizationNotes, perm, req.EmergencyNotes)
	return err
}

func (r *Repository) ListUKSVisits(ctx context.Context, studentID int, startTS, endTS, outcome string, page shared.PageRequest) (shared.PageResponse[UKSVisitLogDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if studentID > 0 {
		where = append(where, "uv.student_id = ?")
		args = append(args, studentID)
	}
	if startTS != "" && endTS != "" {
		where = append(where, "uv.visited_at >= ? AND uv.visited_at < ?")
		args = append(args, startTS, endTS)
	}
	if outcome != "" {
		where = append(where, "uv.outcome = ?")
		args = append(args, outcome)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("uv.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[UKSVisitLogDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT uv.id, uv.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       COALESCE(CAST(uv.visited_at AS %s), ''), uv.complaints,
		       COALESCE(uv.vital_signs, ''), COALESCE(uv.treatment_given, ''),
		       uv.outcome, uv.notified_parent, uv.handled_by_user_id, COALESCE(u.full_name, u.username, '')
		FROM uks_visit_logs uv
		JOIN students s ON s.id = uv.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN users u ON u.id = uv.handled_by_user_id
		WHERE %s
		ORDER BY uv.id DESC
		LIMIT ?
	`, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[UKSVisitLogDTO]{}, err
	}
	defer rows.Close()

	items := make([]UKSVisitLogDTO, 0)
	for rows.Next() {
		var item UKSVisitLogDTO
		var notified int
		if err := rows.Scan(
			&item.ID, &item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.VisitedAt, &item.Complaints, &item.VitalSigns, &item.TreatmentGiven,
			&item.Outcome, &notified, &item.HandledByUserID, &item.HandledByName,
		); err != nil {
			return shared.PageResponse[UKSVisitLogDTO]{}, err
		}
		item.NotifiedParent = notified == 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[UKSVisitLogDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(v UKSVisitLogDTO) int64 { return int64(v.ID) }), nil
}

func (r *Repository) InsertUKSVisit(ctx context.Context, exec shared.SQLExecutor, req CreateUKSVisitRequest, notifiedParent bool, handledByUserID int) (int, error) {
	notified := 0
	if notifiedParent {
		notified = 1
	}
	res, err := exec.ExecContext(ctx, `
		INSERT INTO uks_visit_logs (
			student_id, complaints, vital_signs, treatment_given, outcome, notified_parent, handled_by_user_id
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`, req.StudentID, req.Complaints, req.VitalSigns, req.TreatmentGiven, req.Outcome, notified, handledByUserID)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) ListActivityExemptions(ctx context.Context, studentID int, scope string, activeOnly bool, activeOnDate string, page shared.PageRequest) (shared.PageResponse[ActivityExemptionDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if studentID > 0 {
		where = append(where, "ae.student_id = ?")
		args = append(args, studentID)
	}
	if scope != "" {
		where = append(where, "ae.exemption_scope = ?")
		args = append(args, scope)
	}
	if activeOnly {
		where = append(where, "ae.is_active = 1")
	}
	if activeOnDate != "" {
		where = append(where, "ae.start_date <= ? AND ae.end_date >= ?")
		args = append(args, activeOnDate, activeOnDate)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("ae.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[ActivityExemptionDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT ae.id, ae.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       ae.exemption_scope, CAST(ae.start_date AS %s), CAST(ae.end_date AS %s),
		       ae.reason, COALESCE(ae.medical_note_url, ''),
		       ae.issued_by_user_id, COALESCE(u.full_name, u.username, ''),
		       ae.is_active, COALESCE(CAST(ae.created_at AS %s), '')
		FROM student_activity_exemptions ae
		JOIN students s ON s.id = ae.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN users u ON u.id = ae.issued_by_user_id
		WHERE %s
		ORDER BY ae.id DESC
		LIMIT ?
	`, castType, castType, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[ActivityExemptionDTO]{}, err
	}
	defer rows.Close()

	items := make([]ActivityExemptionDTO, 0)
	for rows.Next() {
		var item ActivityExemptionDTO
		var active int
		if err := rows.Scan(
			&item.ID, &item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.ExemptionScope, &item.StartDate, &item.EndDate,
			&item.Reason, &item.MedicalNoteURL,
			&item.IssuedByUserID, &item.IssuedByName,
			&active, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[ActivityExemptionDTO]{}, err
		}
		item.IsActive = active == 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[ActivityExemptionDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(a ActivityExemptionDTO) int64 { return int64(a.ID) }), nil
}

func (r *Repository) InsertActivityExemption(ctx context.Context, exec shared.SQLExecutor, req CreateExemptionRequest, issuedByUserID int) (int, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO student_activity_exemptions (
			student_id, exemption_scope, start_date, end_date, reason, medical_note_url, issued_by_user_id, is_active
		) VALUES (?, ?, ?, ?, ?, ?, ?, 1)
	`, req.StudentID, req.ExemptionScope, req.StartDate, req.EndDate, req.Reason, req.MedicalNoteURL, issuedByUserID)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) SetActivityExemptionActive(ctx context.Context, exec shared.SQLExecutor, exemptionID int, isActive bool) (int, error) {
	var studentID int
	if err := exec.QueryRowContext(ctx, `SELECT student_id FROM student_activity_exemptions WHERE id = ?`, exemptionID).Scan(&studentID); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, err
	}
	val := 0
	if isActive {
		val = 1
	}
	_, err := exec.ExecContext(ctx, `UPDATE student_activity_exemptions SET is_active = ? WHERE id = ?`, val, exemptionID)
	return studentID, err
}

func (r *Repository) hasAttendanceSettingsTable(ctx context.Context) bool {
	var cnt int
	if r.dialect.IsMySQL() {
		if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'attendance_settings'`).Scan(&cnt); err != nil {
			return false
		}
		return cnt > 0
	}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='attendance_settings'`).Scan(&cnt); err != nil {
		return false
	}
	return cnt > 0
}
