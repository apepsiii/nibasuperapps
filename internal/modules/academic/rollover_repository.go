package academic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// GetRolloverPreflight evaluates report card lock/publish status, draft grades, and financial carry-forward balances.
func (r *Repository) GetRolloverPreflight(ctx context.Context, sourceYear string, sourceSem int) (RolloverPreflightResult, error) {
	period, _ := r.GetActiveAcademicPeriod(ctx)
	if strings.TrimSpace(sourceYear) == "" {
		sourceYear = period.Name
	}
	if sourceSem != 1 && sourceSem != 2 {
		sourceSem = period.Semester
	}
	period.Name = sourceYear
	period.Semester = sourceSem

	var res RolloverPreflightResult
	res.SourcePeriod = period

	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM students WHERE status = 'active'`).Scan(&res.ActiveStudentCount)
	_ = r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM report_cards
		WHERE academic_year = ? AND semester = ? AND status != 'published'
	`, sourceYear, sourceSem).Scan(&res.UnpublishedReportCount)

	_ = r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM subject_grades sg
		JOIN teacher_assignments ta ON ta.id = sg.assignment_id
		WHERE ta.academic_year = ? AND ta.semester = ? AND sg.status != 'submitted'
	`, sourceYear, sourceSem).Scan(&res.DraftSubjectGradeCount)

	if hasInv, _ := shared.TableExists(ctx, r.db, r.dialect, "student_invoices"); hasInv {
		_ = r.db.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(CASE WHEN amount > paid_amount THEN amount - paid_amount ELSE 0 END), 0)
			FROM student_invoices WHERE status != 'paid' AND status != 'void'
		`).Scan(&res.CarryForwardUnpaidAmount)
	}
	if hasSav, _ := shared.TableExists(ctx, r.db, r.dialect, "student_savings_accounts"); hasSav {
		_ = r.db.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(balance), 0) FROM student_savings_accounts
		`).Scan(&res.CarryForwardSavingsTotal)
	}

	res.Ready = res.UnpublishedReportCount == 0
	res.Checks = []RolloverPreflightCheck{
		{
			Key:     "report_cards_published",
			Label:   "Publikasi Rapor Wali Kelas",
			Passed:  res.UnpublishedReportCount == 0,
			Count:   res.UnpublishedReportCount,
			Message: fmt.Sprintf("%d rapor berstatus belum terbit (draft)", res.UnpublishedReportCount),
		},
		{
			Key:     "subject_grades_submitted",
			Label:   "Finalisasi Nilai Mapel Guru",
			Passed:  res.DraftSubjectGradeCount == 0,
			Count:   res.DraftSubjectGradeCount,
			Message: fmt.Sprintf("%d entri nilai mapel masih berstatus draft", res.DraftSubjectGradeCount),
		},
		{
			Key:     "finance_carry_forward",
			Label:   "Saldo Tunggakan & Tabungan Carry-Forward",
			Passed:  true,
			Count:   res.ActiveStudentCount,
			Message: fmt.Sprintf("Tunggakan Rp %d & Tabungan Rp %d terjaga otomatis", res.CarryForwardUnpaidAmount, res.CarryForwardSavingsTotal),
		},
	}
	return res, nil
}

// ExecuteRolloverTx performs end-of-year closing, student promotions/graduations, alumni provisioning, archival, and cloning atomically.
func (r *Repository) ExecuteRolloverTx(ctx context.Context, actor iam.ActorContext, req RolloverExecuteRequest) (RolloverLog, error) {
	var out RolloverLog
	out.SourceAcademicYear = req.SourceAcademicYear
	out.SourceSemester = req.SourceSemester
	out.TargetAcademicYear = req.TargetAcademicYear
	out.TargetSemester = req.TargetSemester

	gradYear := time.Now().Year()
	if parts := strings.Split(req.SourceAcademicYear, "/"); len(parts) == 2 {
		if y, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && y > 2000 {
			gradYear = y
		}
	}

	err := shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		// 1. Ensure source & target periods exist
		sourceID, err := r.ResolveOrCreateAcademicYearTx(txCtx, tx, req.SourceAcademicYear, req.SourceSemester)
		if err != nil {
			return err
		}
		targetID, err := r.ResolveOrCreateAcademicYearTx(txCtx, tx, req.TargetAcademicYear, req.TargetSemester)
		if err != nil {
			return err
		}

		// 2. Lock source grading if requested
		if req.LockSourceGrading {
			if _, err := tx.ExecContext(txCtx, `UPDATE academic_years SET grading_locked = 1 WHERE id = ?`, sourceID); err != nil {
				return err
			}
		}

		// 3. Archive old timetables and teacher assignments if requested
		if req.ArchiveOldSchedules {
			if _, err := tx.ExecContext(txCtx, `
				UPDATE teacher_assignments
				SET is_archived = 1, archived_at = CURRENT_TIMESTAMP
				WHERE academic_year = ? AND semester = ? AND COALESCE(is_archived, 0) = 0
			`, req.SourceAcademicYear, req.SourceSemester); err != nil {
				return err
			}
			if _, err := tx.ExecContext(txCtx, `
				UPDATE class_timetables
				SET is_archived = 1, archived_at = CURRENT_TIMESTAMP
				WHERE assignment_id IN (
					SELECT id FROM teacher_assignments WHERE academic_year = ? AND semester = ?
				) AND COALESCE(is_archived, 0) = 0
			`, req.SourceAcademicYear, req.SourceSemester); err != nil {
				return err
			}
		}

		// 4. Process promotions / retentions / graduations atomically
		ins := r.dialect.InsertIgnoreVerb()
		upsertEnrollmentSQL := `INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status)
			VALUES (?, ?, ?, ?, 'active')
			ON CONFLICT(student_id, academic_year, semester) DO UPDATE SET class_id = excluded.class_id, status = 'active'`
		if r.dialect.IsMySQL() {
			upsertEnrollmentSQL = `INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status)
				VALUES (?, ?, ?, ?, 'active')
				ON DUPLICATE KEY UPDATE class_id = VALUES(class_id), status = 'active'`
		}

		for _, grp := range req.PromotionGroups {
			for _, sid := range grp.StudentIDs {
				if sid <= 0 {
					continue
				}
				if _, err := tx.ExecContext(txCtx, `
					UPDATE student_enrollments SET status = ?
					WHERE student_id = ? AND academic_year = ? AND semester = ?
				`, grp.Action, sid, req.SourceAcademicYear, req.SourceSemester); err != nil {
					return err
				}

				if grp.Action == "graduated" || grp.Action == "transferred" {
					newStatus := "graduated"
					if grp.Action == "transferred" {
						newStatus = "inactive"
					}
					if _, err := tx.ExecContext(txCtx, `UPDATE students SET status = ? WHERE id = ?`, newStatus, sid); err != nil {
						return err
					}
					if grp.Action == "graduated" {
						var majorNull sql.NullInt64
						var phone string
						_ = tx.QueryRowContext(txCtx, `
							SELECT cl.major_id, COALESCE(s.parent_phone, '')
							FROM students s
							LEFT JOIN classes cl ON cl.id = s.class_id
							WHERE s.id = ?
						`, sid).Scan(&majorNull, &phone)
						var majorPtr any
						if majorNull.Valid && majorNull.Int64 > 0 {
							majorPtr = majorNull.Int64
						}
						if _, err := tx.ExecContext(txCtx, fmt.Sprintf(`
							%s INTO alumni_profiles (student_id, graduation_year, major_id, current_activity, contact_phone)
							VALUES (?, ?, ?, 'unknown', ?)
						`, ins), sid, gradYear, majorPtr, phone); err != nil {
							return err
						}
						out.GraduatedCount++
					}
					continue
				}

				if _, err := tx.ExecContext(txCtx, `UPDATE students SET class_id = ?, status = 'active' WHERE id = ?`, grp.TargetClassID, sid); err != nil {
					return err
				}
				if _, err := tx.ExecContext(txCtx, upsertEnrollmentSQL, sid, grp.TargetClassID, req.TargetAcademicYear, req.TargetSemester); err != nil {
					return err
				}
				if grp.Action == "retained" {
					out.RetainedCount++
				} else {
					out.PromotedCount++
				}
			}
		}

		// 5. Clone configurations idempotently
		if req.CloneFeeTariffs && req.SourceAcademicYear != req.TargetAcademicYear {
			if hasTariff, _ := shared.TableExists(txCtx, tx, r.dialect, "fee_tariffs"); hasTariff {
				res, err := tx.ExecContext(txCtx, `
					INSERT INTO fee_tariffs (fee_type_id, academic_year, grade_level, major_id, amount)
					SELECT ft.fee_type_id, ?, ft.grade_level, ft.major_id, ft.amount
					FROM fee_tariffs ft
					WHERE ft.academic_year = ?
					  AND NOT EXISTS (
						SELECT 1 FROM fee_tariffs ft2
						WHERE ft2.fee_type_id = ft.fee_type_id
						  AND ft2.academic_year = ?
						  AND ft2.grade_level = ft.grade_level
						  AND COALESCE(ft2.major_id, 0) = COALESCE(ft.major_id, 0)
					  )
				`, req.TargetAcademicYear, req.SourceAcademicYear, req.TargetAcademicYear)
				if err != nil {
					return err
				}
				n, _ := res.RowsAffected()
				out.ClonedTariffs = int(n)
			}
		}

		if req.CloneGradingSchemes {
			res, err := tx.ExecContext(txCtx, fmt.Sprintf(`
				%s INTO grading_schemes (subject_id, academic_year, semester, weight_lms, weight_practice, weight_sts, weight_sas, kktp)
				SELECT subject_id, ?, ?, weight_lms, weight_practice, weight_sts, weight_sas, kktp
				FROM grading_schemes WHERE academic_year = ? AND semester = ?
			`, ins), req.TargetAcademicYear, req.TargetSemester, req.SourceAcademicYear, req.SourceSemester)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			out.ClonedSchemes = int(n)
		}

		if req.CloneHomeroomTeachers {
			res, err := tx.ExecContext(txCtx, fmt.Sprintf(`
				%s INTO homeroom_teachers (class_id, staff_id, academic_year, semester)
				SELECT class_id, staff_id, ?, ?
				FROM homeroom_teachers WHERE academic_year = ? AND semester = ?
			`, ins), req.TargetAcademicYear, req.TargetSemester, req.SourceAcademicYear, req.SourceSemester)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			out.ClonedHomerooms = int(n)
		}

		// 6. Activate target academic period if requested
		if req.ActivateTargetPeriod {
			if _, err := tx.ExecContext(txCtx, `UPDATE academic_years SET is_active = 0`); err != nil {
				return err
			}
			if _, err := tx.ExecContext(txCtx, `UPDATE academic_years SET is_active = 1 WHERE id = ?`, targetID); err != nil {
				return err
			}
		}

		// 7. Carry-forward snapshot totals
		if hasInv, _ := shared.TableExists(txCtx, tx, r.dialect, "student_invoices"); hasInv {
			_ = tx.QueryRowContext(txCtx, `
				SELECT COALESCE(SUM(CASE WHEN amount > paid_amount THEN amount - paid_amount ELSE 0 END), 0)
				FROM student_invoices WHERE status != 'paid' AND status != 'void'
			`).Scan(&out.CarriedOverUnpaidAmount)
		}
		if hasSav, _ := shared.TableExists(txCtx, tx, r.dialect, "student_savings_accounts"); hasSav {
			_ = tx.QueryRowContext(txCtx, `SELECT COALESCE(SUM(balance), 0) FROM student_savings_accounts`).Scan(&out.CarriedOverSavingsAmount)
		}

		summaryBytes, _ := json.Marshal(map[string]any{
			"source_id":         sourceID,
			"target_id":         targetID,
			"locked":            req.LockSourceGrading,
			"archived":          req.ArchiveOldSchedules,
			"activated_target":  req.ActivateTargetPeriod,
			"promotion_batches": len(req.PromotionGroups),
		})
		out.SummaryJSON = string(summaryBytes)

		var uidPtr any
		if actor.UserID > 0 {
			u := actor.UserID
			uidPtr = u
			out.PerformedByUserID = &u
		}
		res, err := tx.ExecContext(txCtx, `
			INSERT INTO academic_rollover_logs (
				source_academic_year, source_semester, target_academic_year, target_semester,
				promoted_count, graduated_count, retained_count,
				cloned_tariffs, cloned_schemes, cloned_homerooms,
				carried_over_unpaid_amount, carried_over_savings_amount,
				performed_by_user_id, summary_json
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, out.SourceAcademicYear, out.SourceSemester, out.TargetAcademicYear, out.TargetSemester,
			out.PromotedCount, out.GraduatedCount, out.RetainedCount,
			out.ClonedTariffs, out.ClonedSchemes, out.ClonedHomerooms,
			out.CarriedOverUnpaidAmount, out.CarriedOverSavingsAmount,
			uidPtr, out.SummaryJSON)
		if err != nil {
			return err
		}
		logID, _ := res.LastInsertId()
		out.ID = logID

		_ = r.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.DisplayName(),
			Action:     "ROLLOVER",
			Module:     "academic",
			EntityType: "academic_rollover_logs",
			EntityID:   int(logID),
			NewValues:  out,
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
		return nil
	})
	return out, err
}

// ListRolloverLogs returns keyset-paginated history of year-end rollovers.
func (r *Repository) ListRolloverLogs(ctx context.Context, page shared.PageRequest) (shared.PageResponse[RolloverLog], error) {
	page = page.Normalize()
	cond, condArgs, err := shared.CursorCondition("id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[RolloverLog]{}, err
	}
	if cond == "" {
		cond = "1=1"
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, source_academic_year, source_semester, target_academic_year, target_semester,
		       promoted_count, graduated_count, retained_count,
		       cloned_tariffs, cloned_schemes, cloned_homerooms,
		       carried_over_unpaid_amount, carried_over_savings_amount,
		       performed_by_user_id, COALESCE(summary_json, ''), COALESCE(created_at, '')
		FROM academic_rollover_logs
		WHERE %s
		ORDER BY id DESC
		LIMIT ?
	`, cond), append(condArgs, page.FetchLimit())...)
	if err != nil {
		return shared.PageResponse[RolloverLog]{}, err
	}
	defer rows.Close()

	items := make([]RolloverLog, 0)
	for rows.Next() {
		var item RolloverLog
		var uidNull sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.SourceAcademicYear, &item.SourceSemester, &item.TargetAcademicYear, &item.TargetSemester,
			&item.PromotedCount, &item.GraduatedCount, &item.RetainedCount,
			&item.ClonedTariffs, &item.ClonedSchemes, &item.ClonedHomerooms,
			&item.CarriedOverUnpaidAmount, &item.CarriedOverSavingsAmount,
			&uidNull, &item.SummaryJSON, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[RolloverLog]{}, err
		}
		if uidNull.Valid {
			v := int(uidNull.Int64)
			item.PerformedByUserID = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[RolloverLog]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(x RolloverLog) int64 { return x.ID }), nil
}

// ListAlumni returns keyset-paginated alumni profiles with filters.
func (r *Repository) ListAlumni(ctx context.Context, page shared.PageRequest, gradYear int, activity string, q string) (shared.PageResponse[AlumniProfile], error) {
	page = page.Normalize()
	cond, args, err := shared.CursorCondition("ap.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[AlumniProfile]{}, err
	}
	if cond == "" {
		cond = "1=1"
	}
	if gradYear > 0 {
		cond += " AND ap.graduation_year = ?"
		args = append(args, gradYear)
	}
	if strings.TrimSpace(activity) != "" {
		cond += " AND ap.current_activity = ?"
		args = append(args, strings.TrimSpace(activity))
	}
	if strings.TrimSpace(q) != "" {
		pat := shared.PrefixLikePattern(q)
		cond += " AND (s.name LIKE ? OR s.nis LIKE ?)"
		args = append(args, pat, pat)
	}

	args = append(args, page.FetchLimit())
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ap.id, ap.student_id, COALESCE(s.nis, ''), COALESCE(s.nisn, COALESCE(s.nis_siswa, '')), COALESCE(s.name, ''),
		       ap.graduation_year, ap.major_id, COALESCE(m.name, ''),
		       ap.current_activity, COALESCE(ap.institution_or_company, ''), COALESCE(ap.position_or_major, ''),
		       ap.is_relevant_to_major, COALESCE(ap.contact_phone, ''), COALESCE(ap.notes, ''), COALESCE(ap.updated_at, '')
		FROM alumni_profiles ap
		JOIN students s ON s.id = ap.student_id
		LEFT JOIN majors m ON m.id = ap.major_id
		WHERE %s
		ORDER BY ap.id DESC
		LIMIT ?
	`, cond), args...)
	if err != nil {
		return shared.PageResponse[AlumniProfile]{}, err
	}
	defer rows.Close()

	items := make([]AlumniProfile, 0)
	for rows.Next() {
		var a AlumniProfile
		var majNull sql.NullInt64
		var rel int
		if err := rows.Scan(
			&a.ID, &a.StudentID, &a.StudentNIS, &a.StudentNISN, &a.StudentName,
			&a.GraduationYear, &majNull, &a.MajorName,
			&a.CurrentActivity, &a.InstitutionOrCompany, &a.PositionOrMajor,
			&rel, &a.ContactPhone, &a.Notes, &a.UpdatedAt,
		); err != nil {
			return shared.PageResponse[AlumniProfile]{}, err
		}
		if majNull.Valid {
			v := int(majNull.Int64)
			a.MajorID = &v
		}
		a.IsRelevantToMajor = rel == 1
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[AlumniProfile]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(x AlumniProfile) int64 { return x.ID }), nil
}

// UpsertAlumniProfile creates or updates an alumni tracer study record.
func (r *Repository) UpsertAlumniProfile(ctx context.Context, actor iam.ActorContext, in AlumniProfile) error {
	upsertSQL := `
		INSERT INTO alumni_profiles (
			student_id, graduation_year, major_id, current_activity,
			institution_or_company, position_or_major, is_relevant_to_major,
			contact_phone, notes, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(student_id) DO UPDATE SET
			graduation_year = excluded.graduation_year,
			major_id = COALESCE(excluded.major_id, alumni_profiles.major_id),
			current_activity = excluded.current_activity,
			institution_or_company = excluded.institution_or_company,
			position_or_major = excluded.position_or_major,
			is_relevant_to_major = excluded.is_relevant_to_major,
			contact_phone = excluded.contact_phone,
			notes = excluded.notes,
			updated_at = CURRENT_TIMESTAMP`
	if r.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO alumni_profiles (
			student_id, graduation_year, major_id, current_activity,
			institution_or_company, position_or_major, is_relevant_to_major,
			contact_phone, notes, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON DUPLICATE KEY UPDATE
			graduation_year = VALUES(graduation_year),
			major_id = COALESCE(VALUES(major_id), major_id),
			current_activity = VALUES(current_activity),
			institution_or_company = VALUES(institution_or_company),
			position_or_major = VALUES(position_or_major),
			is_relevant_to_major = VALUES(is_relevant_to_major),
			contact_phone = VALUES(contact_phone),
			notes = VALUES(notes),
			updated_at = CURRENT_TIMESTAMP`
	}

	return shared.WithTx(ctx, r.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, upsertSQL,
			in.StudentID, in.GraduationYear, in.MajorID, in.CurrentActivity,
			in.InstitutionOrCompany, in.PositionOrMajor, boolToInt(in.IsRelevantToMajor),
			in.ContactPhone, in.Notes); err != nil {
			return err
		}
		if actor.UserID > 0 {
			_ = r.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
				ActorType:  "user",
				ActorID:    actor.UserID,
				ActorName:  actor.DisplayName(),
				Action:     "UPSERT",
				Module:     "academic",
				EntityType: "alumni_profiles",
				EntityID:   in.StudentID,
				StudentID:  &in.StudentID,
				NewValues:  in,
				IPAddress:  actor.IPAddress,
				UserAgent:  actor.UserAgent,
			})
		}
		return nil
	})
}

// GetStudentAlumniProfile retrieves tracer profile for the student portal.
func (r *Repository) GetStudentAlumniProfile(ctx context.Context, studentID int) (AlumniProfile, string, error) {
	var stStatus string
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(status, 'active') FROM students WHERE id = ?`, studentID).Scan(&stStatus); err != nil {
		return AlumniProfile{}, "", err
	}
	var a AlumniProfile
	var majNull sql.NullInt64
	var rel int
	err := r.db.QueryRowContext(ctx, `
		SELECT ap.id, ap.student_id, COALESCE(s.nis, ''), COALESCE(s.nisn, COALESCE(s.nis_siswa, '')), COALESCE(s.name, ''),
		       ap.graduation_year, ap.major_id, COALESCE(m.name, ''),
		       ap.current_activity, COALESCE(ap.institution_or_company, ''), COALESCE(ap.position_or_major, ''),
		       ap.is_relevant_to_major, COALESCE(ap.contact_phone, ''), COALESCE(ap.notes, ''), COALESCE(ap.updated_at, '')
		FROM alumni_profiles ap
		JOIN students s ON s.id = ap.student_id
		LEFT JOIN majors m ON m.id = ap.major_id
		WHERE ap.student_id = ?
	`, studentID).Scan(
		&a.ID, &a.StudentID, &a.StudentNIS, &a.StudentNISN, &a.StudentName,
		&a.GraduationYear, &majNull, &a.MajorName,
		&a.CurrentActivity, &a.InstitutionOrCompany, &a.PositionOrMajor,
		&rel, &a.ContactPhone, &a.Notes, &a.UpdatedAt,
	)
	if err == nil {
		if majNull.Valid {
			v := int(majNull.Int64)
			a.MajorID = &v
		}
		a.IsRelevantToMajor = rel == 1
	}
	return a, stStatus, err
}

// GetTracerStats returns BMW tracer statistics grouped by activity.
func (r *Repository) GetTracerStats(ctx context.Context, gradYear int) (TracerStats, error) {
	stats := TracerStats{
		ByActivity: map[string]int{
			"working":      0,
			"studying":     0,
			"entrepreneur": 0,
			"seeking":      0,
			"unknown":      0,
		},
	}
	query := `SELECT current_activity, COUNT(*), COALESCE(SUM(is_relevant_to_major), 0) FROM alumni_profiles`
	var args []any
	if gradYear > 0 {
		query += ` WHERE graduation_year = ?`
		args = append(args, gradYear)
	}
	query += ` GROUP BY current_activity`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	for rows.Next() {
		var act string
		var cnt, rel int
		if err := rows.Scan(&act, &cnt, &rel); err != nil {
			return stats, err
		}
		stats.ByActivity[act] = cnt
		stats.TotalAlumni += cnt
		stats.RelevantToMajor += rel
	}
	if stats.TotalAlumni > 0 {
		stats.RelevancePercent = float64(int((float64(stats.RelevantToMajor)/float64(stats.TotalAlumni))*10000)) / 100
	}
	return stats, rows.Err()
}
