package pastoral

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"nibasuperapps/internal/modules/shared"
)

func (r *Repository) ListTahfidzLogs(ctx context.Context, studentID int, subType, startDate, endDate string, page shared.PageRequest) (shared.PageResponse[TahfidzLogDTO], error) {
	page = page.Normalize()
	page.Desc = true

	where := []string{"1=1"}
	args := make([]any, 0, 8)
	if studentID > 0 {
		where = append(where, "tl.student_id = ?")
		args = append(args, studentID)
	}
	if subType != "" {
		where = append(where, "tl.submission_type = ?")
		args = append(args, subType)
	}
	if startDate != "" && endDate != "" {
		where = append(where, "tl.recorded_date >= ? AND tl.recorded_date <= ?")
		args = append(args, startDate, endDate)
	}
	cursorSQL, cursorArgs, err := shared.CursorCondition("tl.id", page.Cursor, true)
	if err != nil {
		return shared.PageResponse[TahfidzLogDTO]{}, err
	}
	if cursorSQL != "" {
		where = append(where, cursorSQL)
		args = append(args, cursorArgs...)
	}
	args = append(args, page.FetchLimit())

	castType := r.charCastType()
	query := fmt.Sprintf(`
		SELECT tl.id, tl.student_id, COALESCE(s.name, ''), COALESCE(s.nis, ''), COALESCE(c.name, ''),
		       CAST(tl.recorded_date AS %s), tl.surah_name, tl.ayat_start, tl.ayat_end, tl.juz,
		       tl.submission_type, COALESCE(tl.quality_grade, 'Lancar'), COALESCE(tl.notes, ''),
		       tl.mentor_staff_id, COALESCE(st.name, ''), COALESCE(CAST(tl.created_at AS %s), '')
		FROM student_tahfidz_logs tl
		JOIN students s ON s.id = tl.student_id
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN staff st ON st.id = tl.mentor_staff_id
		WHERE %s
		ORDER BY tl.id DESC
		LIMIT ?
	`, castType, castType, strings.Join(where, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return shared.PageResponse[TahfidzLogDTO]{}, err
	}
	defer rows.Close()

	items := make([]TahfidzLogDTO, 0)
	for rows.Next() {
		var item TahfidzLogDTO
		var mentorID sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.StudentID, &item.StudentName, &item.StudentNIS, &item.ClassName,
			&item.RecordedDate, &item.SurahName, &item.AyatStart, &item.AyatEnd, &item.Juz,
			&item.SubmissionType, &item.QualityGrade, &item.Notes,
			&mentorID, &item.MentorName, &item.CreatedAt,
		); err != nil {
			return shared.PageResponse[TahfidzLogDTO]{}, err
		}
		if mentorID.Valid && mentorID.Int64 > 0 {
			v := int(mentorID.Int64)
			item.MentorStaffID = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return shared.PageResponse[TahfidzLogDTO]{}, err
	}
	return shared.BuildKeysetPage(items, page.Limit, func(t TahfidzLogDTO) int64 { return int64(t.ID) }), nil
}

func (r *Repository) InsertTahfidzLog(ctx context.Context, exec shared.SQLExecutor, req CreateTahfidzLogRequest) (int, error) {
	res, err := exec.ExecContext(ctx, `
		INSERT INTO student_tahfidz_logs (
			student_id, recorded_date, surah_name, ayat_start, ayat_end,
			juz, submission_type, quality_grade, notes, mentor_staff_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.StudentID, req.RecordedDate, req.SurahName, req.AyatStart, req.AyatEnd,
		req.Juz, req.SubmissionType, req.QualityGrade, req.Notes, req.MentorStaffID)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *Repository) DeleteTahfidzLog(ctx context.Context, exec shared.SQLExecutor, logID int) (int, error) {
	var studentID int
	if err := exec.QueryRowContext(ctx, `SELECT student_id FROM student_tahfidz_logs WHERE id = ?`, logID).Scan(&studentID); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, err
	}
	_, err := exec.ExecContext(ctx, `DELETE FROM student_tahfidz_logs WHERE id = ?`, logID)
	return studentID, err
}

func (r *Repository) GetStudentTahfidzSummary(ctx context.Context, studentID int, recentLimit int) (TahfidzStudentSummaryDTO, error) {
	if recentLimit <= 0 || recentLimit > 50 {
		recentLimit = 20
	}
	var sum TahfidzStudentSummaryDTO
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN submission_type IN ('ziyadah', 'murajaah', 'tasmi') THEN (ayat_end - ayat_start + 1) ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN submission_type = 'ziyadah' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN submission_type = 'murajaah' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN submission_type = 'tasmi' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN submission_type = 'mutabaah' THEN 1 ELSE 0 END), 0)
		FROM student_tahfidz_logs
		WHERE student_id = ?
	`, studentID).Scan(
		&sum.TotalEntries, &sum.TotalAyat, &sum.ZiyadahCount, &sum.MurajaahCount, &sum.TasmiCount, &sum.MutabaahCount,
	)
	if err != nil {
		return TahfidzStudentSummaryDTO{}, err
	}

	page, err := r.ListTahfidzLogs(ctx, studentID, "", "", "", shared.PageRequest{Limit: recentLimit, Desc: true})
	if err != nil {
		return TahfidzStudentSummaryDTO{}, err
	}
	sum.RecentLogs = page.Items
	if len(page.Items) > 0 {
		sum.LatestJuz = page.Items[0].Juz
		sum.LatestSurah = page.Items[0].SurahName
		sum.LatestRecorded = page.Items[0].RecordedDate
	}
	return sum, nil
}
