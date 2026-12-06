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

func (s *Service) GetRolloverPreflight(ctx context.Context, sourceYear string, sourceSem int) (RolloverPreflightResult, error) {
	return s.repo.GetRolloverPreflight(ctx, sourceYear, sourceSem)
}

func (s *Service) ExecuteRollover(ctx context.Context, actor iam.ActorContext, req RolloverExecuteRequest) (RolloverLog, error) {
	period, _ := s.repo.GetActiveAcademicPeriod(ctx)
	if strings.TrimSpace(req.SourceAcademicYear) == "" {
		req.SourceAcademicYear = period.Name
	}
	if req.SourceSemester != 1 && req.SourceSemester != 2 {
		req.SourceSemester = period.Semester
	}
	if strings.TrimSpace(req.TargetAcademicYear) == "" {
		return RolloverLog{}, fmt.Errorf("%w: target_academic_year wajib diisi", ErrInvalidInput)
	}
	if req.TargetSemester != 1 && req.TargetSemester != 2 {
		return RolloverLog{}, fmt.Errorf("%w: target_semester harus 1 atau 2", ErrInvalidInput)
	}
	if req.SourceAcademicYear == req.TargetAcademicYear && req.SourceSemester == req.TargetSemester {
		return RolloverLog{}, fmt.Errorf("%w: tahun ajaran & semester tujuan tidak boleh identik dengan periode asal", ErrInvalidInput)
	}

	for _, grp := range req.PromotionGroups {
		switch grp.Action {
		case "promoted", "retained":
			if grp.TargetClassID <= 0 {
				return RolloverLog{}, fmt.Errorf("%w: target_class_id wajib diisi untuk aksi %s", ErrInvalidInput, grp.Action)
			}
		case "graduated", "transferred":
		default:
			return RolloverLog{}, fmt.Errorf("%w: aksi rombel %q tidak dikenal", ErrInvalidInput, grp.Action)
		}
	}

	preflight, err := s.repo.GetRolloverPreflight(ctx, req.SourceAcademicYear, req.SourceSemester)
	if err != nil {
		return RolloverLog{}, err
	}
	if preflight.UnpublishedReportCount > 0 && !req.ForceIgnoreUnpub {
		return RolloverLog{}, fmt.Errorf("%w: masih terdapat %d rapor belum terbit; terbitkan seluruh rapor atau centang konfirmasi paksa", ErrInvalidInput, preflight.UnpublishedReportCount)
	}

	return s.repo.ExecuteRolloverTx(ctx, actor, req)
}

func (s *Service) ListRolloverLogs(ctx context.Context, page shared.PageRequest) (shared.PageResponse[RolloverLog], error) {
	return s.repo.ListRolloverLogs(ctx, page)
}

func (s *Service) ListAlumni(ctx context.Context, page shared.PageRequest, gradYear int, activity string, q string) (shared.PageResponse[AlumniProfile], error) {
	return s.repo.ListAlumni(ctx, page, gradYear, activity, q)
}

func validateAlumniProfile(in *AlumniProfile) error {
	if in.StudentID <= 0 {
		return fmt.Errorf("%w: student_id wajib diisi", ErrInvalidInput)
	}
	if in.GraduationYear <= 0 {
		in.GraduationYear = time.Now().Year()
	}
	act := strings.TrimSpace(in.CurrentActivity)
	if act == "" {
		act = "unknown"
	}
	switch act {
	case "working", "studying", "entrepreneur", "seeking", "unknown":
		in.CurrentActivity = act
	default:
		return fmt.Errorf("%w: current_activity harus working, studying, entrepreneur, seeking, atau unknown", ErrInvalidInput)
	}
	in.InstitutionOrCompany = strings.TrimSpace(in.InstitutionOrCompany)
	in.PositionOrMajor = strings.TrimSpace(in.PositionOrMajor)
	in.ContactPhone = strings.TrimSpace(in.ContactPhone)
	in.Notes = strings.TrimSpace(in.Notes)
	return nil
}

func (s *Service) UpsertAlumniProfile(ctx context.Context, actor iam.ActorContext, in AlumniProfile) error {
	if err := validateAlumniProfile(&in); err != nil {
		return err
	}
	return s.repo.UpsertAlumniProfile(ctx, actor, in)
}

func (s *Service) GetStudentAlumniTracer(ctx context.Context, studentID int) (AlumniProfile, bool, error) {
	prof, status, err := s.repo.GetStudentAlumniProfile(ctx, studentID)
	if err == sql.ErrNoRows && status == "graduated" {
		return AlumniProfile{
			StudentID:       studentID,
			GraduationYear:  time.Now().Year(),
			CurrentActivity: "unknown",
		}, true, nil
	}
	if err != nil {
		return AlumniProfile{}, status == "graduated", err
	}
	return prof, status == "graduated", nil
}

func (s *Service) StudentUpdateAlumniTracer(ctx context.Context, studentID int, in AlumniProfile) error {
	existing, isGrad, err := s.GetStudentAlumniTracer(ctx, studentID)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if !isGrad {
		return ErrForbiddenAssignment
	}
	in.StudentID = studentID
	if in.GraduationYear <= 0 {
		in.GraduationYear = existing.GraduationYear
	}
	if in.MajorID == nil {
		in.MajorID = existing.MajorID
	}
	if err := validateAlumniProfile(&in); err != nil {
		return err
	}
	return s.repo.UpsertAlumniProfile(ctx, iam.ActorContext{}, in)
}

func (s *Service) GetTracerStats(ctx context.Context, gradYear int) (TracerStats, error) {
	return s.repo.GetTracerStats(ctx, gradYear)
}
