package pastoral

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

var validTahfidzTypes = map[string]bool{
	"ziyadah":  true,
	"murajaah": true,
	"tasmi":    true,
	"mutabaah": true,
}

func (s *Service) ListTahfidzLogs(ctx context.Context, studentID int, subType, startDate, endDate string, page shared.PageRequest) (shared.PageResponse[TahfidzLogDTO], error) {
	subType = strings.ToLower(strings.TrimSpace(subType))
	if subType != "" && !validTahfidzTypes[subType] {
		return shared.PageResponse[TahfidzLogDTO]{}, fmt.Errorf("%w: tipe setoran harus ziyadah, murajaah, tasmi, atau mutabaah", ErrValidation)
	}
	if strings.TrimSpace(startDate) != "" || strings.TrimSpace(endDate) != "" {
		if _, _, err := shared.DateRangeStrings(startDate, endDate); err != nil {
			return shared.PageResponse[TahfidzLogDTO]{}, fmt.Errorf("%w: %v", ErrValidation, err)
		}
	}
	return s.repo.ListTahfidzLogs(ctx, studentID, subType, strings.TrimSpace(startDate), strings.TrimSpace(endDate), page)
}

func (s *Service) CreateTahfidzLog(ctx context.Context, actor iam.ActorContext, actorType string, req CreateTahfidzLogRequest) (TahfidzLogDTO, error) {
	if req.StudentID <= 0 {
		return TahfidzLogDTO{}, fmt.Errorf("%w: siswa wajib dipilih", ErrValidation)
	}
	req.SubmissionType = strings.ToLower(strings.TrimSpace(req.SubmissionType))
	if req.SubmissionType == "" {
		req.SubmissionType = "ziyadah"
	}
	if !validTahfidzTypes[req.SubmissionType] {
		return TahfidzLogDTO{}, fmt.Errorf("%w: tipe setoran harus ziyadah, murajaah, tasmi, atau mutabaah", ErrValidation)
	}
	req.SurahName = strings.TrimSpace(req.SurahName)
	if req.SurahName == "" {
		if req.SubmissionType == "mutabaah" {
			req.SurahName = "Mutabaah Yaumiyah"
		} else {
			return TahfidzLogDTO{}, fmt.Errorf("%w: nama surah/kegiatan wajib diisi", ErrValidation)
		}
	}
	if len(req.SurahName) > 80 {
		req.SurahName = req.SurahName[:80]
	}

	if req.SubmissionType == "mutabaah" {
		if req.AyatStart <= 0 {
			req.AyatStart = 1
		}
		if req.AyatEnd < req.AyatStart {
			req.AyatEnd = req.AyatStart
		}
		if req.Juz < 1 || req.Juz > 30 {
			req.Juz = 30
		}
	} else {
		if req.AyatStart <= 0 || req.AyatEnd < req.AyatStart {
			return TahfidzLogDTO{}, fmt.Errorf("%w: rentang ayat tidak valid (ayat_end >= ayat_start > 0)", ErrValidation)
		}
		if req.Juz < 1 || req.Juz > 30 {
			return TahfidzLogDTO{}, fmt.Errorf("%w: juz harus antara 1 sampai 30", ErrValidation)
		}
	}

	recDate := strings.TrimSpace(req.RecordedDate)
	if recDate == "" {
		recDate = time.Now().Format("2006-01-02")
	} else {
		parsed, err := time.Parse("2006-01-02", recDate)
		if err != nil {
			return TahfidzLogDTO{}, fmt.Errorf("%w: format recorded_date harus YYYY-MM-DD", ErrValidation)
		}
		recDate = parsed.Format("2006-01-02")
	}
	req.RecordedDate = recDate

	req.QualityGrade = strings.TrimSpace(req.QualityGrade)
	if req.QualityGrade == "" {
		req.QualityGrade = "Lancar"
	}
	req.Notes = strings.TrimSpace(req.Notes)

	var logID int
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		stuOK, err := s.repo.StudentExists(ctx, tx, req.StudentID)
		if err != nil {
			return err
		}
		if !stuOK {
			return ErrNotFound
		}
		if req.MentorStaffID != nil && *req.MentorStaffID > 0 {
			stOK, err := s.repo.StaffExists(ctx, tx, *req.MentorStaffID)
			if err != nil {
				return err
			}
			if !stOK {
				req.MentorStaffID = nil
			}
		}

		id, err := s.repo.InsertTahfidzLog(ctx, tx, req)
		if err != nil {
			return err
		}
		logID = id

		sid := req.StudentID
		return s.iamRepo.RecordAuditLog(ctx, tx, iam.AuditLogInput{
			ActorType:  actorType,
			ActorID:    actor.UserID,
			ActorName:  s.resolveActorName(actor),
			Action:     "CREATE",
			Module:     "tahfidz",
			EntityType: "student_tahfidz_log",
			EntityID:   id,
			StudentID:  &sid,
			NewValues:  req,
			Reason:     fmt.Sprintf("Mencatat %s %s (%d-%d) Juz %d", req.SubmissionType, req.SurahName, req.AyatStart, req.AyatEnd, req.Juz),
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})
	if err != nil {
		return TahfidzLogDTO{}, err
	}

	return TahfidzLogDTO{
		ID:             logID,
		StudentID:      req.StudentID,
		RecordedDate:   req.RecordedDate,
		SurahName:      req.SurahName,
		AyatStart:      req.AyatStart,
		AyatEnd:        req.AyatEnd,
		Juz:            req.Juz,
		SubmissionType: req.SubmissionType,
		QualityGrade:   req.QualityGrade,
		Notes:          req.Notes,
		MentorStaffID:  req.MentorStaffID,
		CreatedAt:      time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

func (s *Service) DeleteTahfidzLog(ctx context.Context, actor iam.ActorContext, actorType string, logID int) error {
	if logID <= 0 {
		return fmt.Errorf("%w: ID setoran tahfidz tidak valid", ErrValidation)
	}
	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		studentID, err := s.repo.DeleteTahfidzLog(ctx, tx, logID)
		if err != nil {
			return err
		}
		sid := studentID
		return s.iamRepo.RecordAuditLog(ctx, tx, iam.AuditLogInput{
			ActorType:  actorType,
			ActorID:    actor.UserID,
			ActorName:  s.resolveActorName(actor),
			Action:     "DELETE",
			Module:     "tahfidz",
			EntityType: "student_tahfidz_log",
			EntityID:   logID,
			StudentID:  &sid,
			Reason:     fmt.Sprintf("Menghapus catatan tahfidz #%d", logID),
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})
}

func (s *Service) GetStudentTahfidzSummary(ctx context.Context, studentID int) (TahfidzStudentSummaryDTO, error) {
	if studentID <= 0 {
		return TahfidzStudentSummaryDTO{}, fmt.Errorf("%w: ID siswa tidak valid", ErrValidation)
	}
	ok, err := s.repo.StudentExists(ctx, s.db, studentID)
	if err != nil {
		return TahfidzStudentSummaryDTO{}, err
	}
	if !ok {
		return TahfidzStudentSummaryDTO{}, ErrNotFound
	}
	return s.repo.GetStudentTahfidzSummary(ctx, studentID, 25)
}
