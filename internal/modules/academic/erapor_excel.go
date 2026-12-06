package academic

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// GenerateEraporTemplateExcel builds an e-Rapor SMK compatible Excel template (.xlsx)
// pre-filled with student NIS/NISN, final scores, and <=300 char achievement descriptions.
func (s *Service) GenerateEraporTemplateExcel(ctx context.Context, actor iam.ActorContext, assignmentID int, staffID int, isTeacher bool) ([]byte, string, error) {
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, assignmentID); err != nil {
		return nil, "", err
	}
	info, matrix, err := s.repo.GetAssignmentTPMatrix(ctx, assignmentID)
	if err != nil {
		return nil, "", err
	}
	period, _ := s.repo.GetActiveAcademicPeriod(ctx)

	var token string
	_ = s.repo.db.QueryRowContext(ctx, `SELECT COALESCE(erapor_token, '') FROM erapor_sync_mappings WHERE entity_type = 'assignment' AND local_id = ? LIMIT 1`, assignmentID).Scan(&token)

	f := excelize.NewFile()
	sheet := "Nilai eRapor SMK"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{
		"No", "StudentID", "NIS", "NISN", "Nama Siswa",
		"Nilai Akhir", "Capaian Kompetensi Tertinggi", "Capaian Perlu Peningkatan", "Token Pembelajaran",
	}
	for idx, h := range headers {
		col, _ := excelize.ColumnNumberToName(idx + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
	}

	for i, st := range matrix {
		rowNum := i + 2
		hi := TruncateRunes(st.HighestAchievement, MaxEraporDescRunes)
		lo := TruncateRunes(st.LowestAchievement, MaxEraporDescRunes)
		_ = f.SetCellValue(sheet, fmt.Sprintf("A%d", rowNum), i+1)
		_ = f.SetCellValue(sheet, fmt.Sprintf("B%d", rowNum), st.StudentID)
		_ = f.SetCellValue(sheet, fmt.Sprintf("C%d", rowNum), st.StudentNIS)
		_ = f.SetCellValue(sheet, fmt.Sprintf("D%d", rowNum), st.StudentNISN)
		_ = f.SetCellValue(sheet, fmt.Sprintf("E%d", rowNum), st.StudentName)
		_ = f.SetCellValue(sheet, fmt.Sprintf("F%d", rowNum), st.FinalScore)
		_ = f.SetCellValue(sheet, fmt.Sprintf("G%d", rowNum), hi)
		_ = f.SetCellValue(sheet, fmt.Sprintf("H%d", rowNum), lo)
		_ = f.SetCellValue(sheet, fmt.Sprintf("I%d", rowNum), token)
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}

	_ = shared.WithTx(ctx, s.repo.db, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `
			UPDATE subject_grades
			SET erapor_sync_status = CASE WHEN erapor_sync_status = 'synced' THEN 'synced' ELSE 'ready_export' END
			WHERE assignment_id = ?
		`, assignmentID); err != nil {
			return err
		}
		var uidPtr *int
		if actor.UserID > 0 {
			u := actor.UserID
			uidPtr = &u
		}
		return s.repo.RecordSyncLogTx(txCtx, tx, EraporSyncLog{
			SyncDirection:     "export_to_erapor",
			SyncMethod:        "excel_template_fill",
			AssignmentID:      &assignmentID,
			AcademicYearID:    period.ID,
			AffectedRows:      len(matrix),
			Status:            "success",
			Notes:             fmt.Sprintf("Export template e-Rapor assignment #%d (subj=%d)", assignmentID, info.SubjectID),
			PerformedByUserID: uidPtr,
		})
	})

	filename := fmt.Sprintf("erapor_smk_assignment_%d.xlsx", assignmentID)
	return buf.Bytes(), filename, nil
}

// ImportEraporLegerExcel imports an Excel leger / filled e-Rapor template back into subject_grades atomically.
func (s *Service) ImportEraporLegerExcel(ctx context.Context, actor iam.ActorContext, assignmentID int, staffID int, isTeacher bool, r io.Reader) (int, error) {
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, assignmentID); err != nil {
		return 0, err
	}
	f, err := excelize.OpenReader(r)
	if err != nil {
		return 0, fmt.Errorf("%w: file Excel tidak valid (%v)", ErrInvalidInput, err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return 0, fmt.Errorf("%w: workbook Excel kosong", ErrInvalidInput)
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return 0, fmt.Errorf("%w: gagal membaca baris Excel (%v)", ErrInvalidInput, err)
	}
	if len(rows) < 2 {
		return 0, fmt.Errorf("%w: tidak ada baris nilai untuk diimpor", ErrInvalidInput)
	}

	// Build NIS / StudentID lookup for class students in this assignment (single query)
	info, matrix, err := s.repo.GetAssignmentTPMatrix(ctx, assignmentID)
	if err != nil {
		return 0, err
	}
	_ = info
	byStudentID := make(map[int]bool, len(matrix))
	byNIS := make(map[string]int, len(matrix))
	byNISN := make(map[string]int, len(matrix))
	for _, st := range matrix {
		byStudentID[st.StudentID] = true
		if st.StudentNIS != "" {
			byNIS[strings.TrimSpace(st.StudentNIS)] = st.StudentID
		}
		if st.StudentNISN != "" {
			byNISN[strings.TrimSpace(st.StudentNISN)] = st.StudentID
		}
	}

	upsertSQL := `
		INSERT INTO subject_grades (
			student_id, assignment_id, final_score, competency_desc,
			highest_achievement_desc, lowest_achievement_desc,
			erapor_sync_status, erapor_synced_at, status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, 'synced', CURRENT_TIMESTAMP, 'submitted', CURRENT_TIMESTAMP)
		ON CONFLICT(student_id, assignment_id) DO UPDATE SET
			final_score = excluded.final_score,
			competency_desc = excluded.competency_desc,
			highest_achievement_desc = excluded.highest_achievement_desc,
			lowest_achievement_desc = excluded.lowest_achievement_desc,
			erapor_sync_status = 'synced',
			erapor_synced_at = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP`
	if s.repo.dialect.IsMySQL() {
		upsertSQL = `
		INSERT INTO subject_grades (
			student_id, assignment_id, final_score, competency_desc,
			highest_achievement_desc, lowest_achievement_desc,
			erapor_sync_status, erapor_synced_at, status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, 'synced', CURRENT_TIMESTAMP, 'submitted', CURRENT_TIMESTAMP)
		ON DUPLICATE KEY UPDATE
			final_score = VALUES(final_score),
			competency_desc = VALUES(competency_desc),
			highest_achievement_desc = VALUES(highest_achievement_desc),
			lowest_achievement_desc = VALUES(lowest_achievement_desc),
			erapor_sync_status = 'synced',
			erapor_synced_at = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP`
	}

	period, _ := s.repo.GetActiveAcademicPeriod(ctx)
	imported := 0

	err = shared.WithTx(ctx, s.repo.db, func(txCtx context.Context, tx *sql.Tx) error {
		for _, cols := range rows[1:] {
			if len(cols) < 6 {
				continue
			}
			var studentID int
			if idParsed, parseErr := strconv.Atoi(strings.TrimSpace(cols[1])); parseErr == nil && byStudentID[idParsed] {
				studentID = idParsed
			} else if sid, ok := byNIS[strings.TrimSpace(cols[2])]; ok {
				studentID = sid
			} else if sid, ok := byNISN[strings.TrimSpace(cols[3])]; ok {
				studentID = sid
			}
			if studentID <= 0 {
				continue
			}
			score, err := strconv.ParseFloat(strings.TrimSpace(cols[5]), 64)
			if err != nil {
				continue
			}
			if score < 0 {
				score = 0
			} else if score > 100 {
				score = 100
			}
			hi := ""
			lo := ""
			if len(cols) > 6 {
				hi = TruncateRunes(cols[6], MaxEraporDescRunes)
			}
			if len(cols) > 7 {
				lo = TruncateRunes(cols[7], MaxEraporDescRunes)
			}
			combined := hi
			if lo != "" {
				combined = TruncateRunes(strings.TrimSpace(hi+" "+lo), MaxEraporDescRunes)
			}
			if _, err := tx.ExecContext(txCtx, upsertSQL, studentID, assignmentID, score, combined, hi, lo); err != nil {
				return err
			}
			imported++
		}

		var uidPtr *int
		if actor.UserID > 0 {
			u := actor.UserID
			uidPtr = &u
		}
		if err := s.repo.RecordSyncLogTx(txCtx, tx, EraporSyncLog{
			SyncDirection:     "import_from_erapor",
			SyncMethod:        "leger_import",
			AssignmentID:      &assignmentID,
			AcademicYearID:    period.ID,
			AffectedRows:      imported,
			Status:            "success",
			Notes:             fmt.Sprintf("Import leger Excel e-Rapor assignment #%d", assignmentID),
			PerformedByUserID: uidPtr,
		}); err != nil {
			return err
		}
		if actor.UserID > 0 {
			_ = s.repo.iamRepo.RecordAuditLog(txCtx, tx, iam.AuditLogInput{
				ActorType:  "user",
				ActorID:    actor.UserID,
				ActorName:  actor.DisplayName(),
				Action:     "IMPORT",
				Module:     "academic",
				EntityType: "subject_grades",
				EntityID:   assignmentID,
				NewValues:  map[string]any{"assignment_id": assignmentID, "imported_rows": imported},
				IPAddress:  actor.IPAddress,
				UserAgent:  actor.UserAgent,
			})
		}
		return nil
	})
	return imported, err
}
