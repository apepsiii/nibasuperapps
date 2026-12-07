package studentportal

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"
)

// Service orchestrates business logic and privacy-safe projection for Student Portal v3.1.
type Service struct {
	repo *Repository
}

// NewService constructs a studentportal service.
func NewService(db *sql.DB) *Service {
	return &Service{repo: NewRepository(db)}
}

// GetAcademicHighlights returns e-Rapor subject achievements (with batch-loaded TP scores),
// grade targets compared against current scores, P5 sub-elements, and external assessments.
func (s *Service) GetAcademicHighlights(ctx context.Context, studentID int, yearName string, semester int) (AcademicHighlightsResponse, error) {
	if studentID <= 0 {
		return AcademicHighlightsResponse{}, ErrValidation
	}
	explicitYear := strings.TrimSpace(yearName) != ""
	period, err := s.repo.ResolveAcademicPeriod(ctx, yearName, semester)
	if err != nil {
		return AcademicHighlightsResponse{}, err
	}

	subjects, err := s.repo.GetStudentSubjectGrades(ctx, studentID, period.Name, period.Semester)
	if err != nil {
		return AcademicHighlightsResponse{}, err
	}

	assignIDs := make([]int, 0, len(subjects))
	currentScoreBySubject := make(map[int]float64, len(subjects))
	for _, sg := range subjects {
		assignIDs = append(assignIDs, sg.AssignmentID)
		currentScoreBySubject[sg.SubjectID] = sg.FinalScore
	}

	tpByAssign, err := s.repo.GetStudentTPScoresBatch(ctx, studentID, assignIDs)
	if err != nil {
		return AcademicHighlightsResponse{}, err
	}
	for i := range subjects {
		if tps, ok := tpByAssign[subjects[i].AssignmentID]; ok {
			subjects[i].TPScores = tps
		}
	}

	targets, err := s.repo.GetStudentGradeTargets(ctx, studentID, period.ID)
	if err != nil {
		return AcademicHighlightsResponse{}, err
	}
	for i := range targets {
		cur := currentScoreBySubject[targets[i].SubjectID]
		targets[i].CurrentScore = cur
		targets[i].Gap = math.Round((cur-targets[i].TargetScore)*100) / 100
	}

	p5List, err := s.repo.GetStudentP5SubElements(ctx, studentID, period.Name, period.Semester)
	if err != nil {
		return AcademicHighlightsResponse{}, err
	}

	extList, err := s.repo.GetStudentExternalAssessments(ctx, studentID, period.ID, explicitYear)
	if err != nil {
		return AcademicHighlightsResponse{}, err
	}

	return AcademicHighlightsResponse{
		AcademicYear:        period.Name,
		AcademicYearID:      period.ID,
		Semester:            period.Semester,
		SubjectAchievements: subjects,
		GradeTargets:        targets,
		P5SubElements:       p5List,
		ExternalAssessments: extList,
	}, nil
}

// GetExtracurriculars returns the student's enrolled extracurriculars (with batch attendance summaries)
// and active extracurriculars with quota metadata.
func (s *Service) GetExtracurriculars(ctx context.Context, studentID int) (ExtracurricularsResponse, error) {
	if studentID <= 0 {
		return ExtracurricularsResponse{}, ErrValidation
	}
	period, err := s.repo.ResolveAcademicPeriod(ctx, "", 0)
	if err != nil {
		return ExtracurricularsResponse{}, err
	}

	enrolled, err := s.repo.GetStudentEnrolledExtracurriculars(ctx, studentID, period.ID)
	if err != nil {
		return ExtracurricularsResponse{}, err
	}
	ekskulIDs := make([]int, 0, len(enrolled))
	enrolledSet := make(map[int]bool, len(enrolled))
	for _, e := range enrolled {
		ekskulIDs = append(ekskulIDs, e.ExtracurricularID)
		enrolledSet[e.ExtracurricularID] = true
	}

	attMap, err := s.repo.GetStudentEkskulAttendanceBatch(ctx, studentID, ekskulIDs)
	if err != nil {
		return ExtracurricularsResponse{}, err
	}
	for i := range enrolled {
		if sum, ok := attMap[enrolled[i].ExtracurricularID]; ok {
			enrolled[i].Attendance = sum
		}
	}

	available, err := s.repo.ListAvailableExtracurriculars(ctx, period.ID)
	if err != nil {
		return ExtracurricularsResponse{}, err
	}
	for i := range available {
		available[i].IsEnrolled = enrolledSet[available[i].ID]
	}

	return ExtracurricularsResponse{
		AcademicYear:   period.Name,
		AcademicYearID: period.ID,
		CanSelfEnroll:  s.repo.IsSelfEnrollEkskulEnabled(ctx),
		Enrolled:       enrolled,
		Available:      available,
	}, nil
}

// EnrollExtracurricular performs a quota-safe self-enrollment when enabled in school_settings.
func (s *Service) EnrollExtracurricular(ctx context.Context, studentID, ekskulID int) (int, error) {
	if studentID <= 0 || ekskulID <= 0 {
		return 0, fmt.Errorf("%w: ekstrakurikuler tidak valid", ErrValidation)
	}
	if !s.repo.IsSelfEnrollEkskulEnabled(ctx) {
		return 0, fmt.Errorf("%w: pendaftaran mandiri ekstrakurikuler tidak diaktifkan", ErrForbidden)
	}
	period, err := s.repo.ResolveAcademicPeriod(ctx, "", 0)
	if err != nil {
		return 0, err
	}
	if period.ID <= 0 {
		return 0, fmt.Errorf("%w: tahun ajaran aktif belum tersedia", ErrValidation)
	}
	return s.repo.EnrollStudentExtracurricularTx(ctx, studentID, ekskulID, period.ID)
}

// GetPointsV2 returns the student's Dual-Point v2 profile, grade/level labels, and category breakdowns.
func (s *Service) GetPointsV2(ctx context.Context, studentID int, yearName string) (PointsV2Response, error) {
	if studentID <= 0 {
		return PointsV2Response{}, ErrValidation
	}
	year := strings.TrimSpace(yearName)
	if year == "" {
		period, err := s.repo.ResolveAcademicPeriod(ctx, "", 0)
		if err == nil {
			year = period.Name
		}
	}
	res, err := s.repo.GetStudentPointsV2(ctx, studentID, year)
	if err != nil {
		return PointsV2Response{}, err
	}
	res.AchievementGrade = achievementGradeLabel(res.AchievementPoints)
	res.ViolationLevel = violationLevelLabel(res.ViolationPoints)
	return res, nil
}

// GetProfile360 returns read-only Dapodik 360°, guardian contacts (masked), and KIP/PIP status.
func (s *Service) GetProfile360(ctx context.Context, studentID int) (StudentProfile360Response, error) {
	if studentID <= 0 {
		return StudentProfile360Response{}, ErrValidation
	}
	return s.repo.GetStudentProfile360(ctx, studentID)
}

// GetMedicalSafety returns UU PDP-compliant first-aid medical card and active activity dispensations.
func (s *Service) GetMedicalSafety(ctx context.Context, studentID int) (MedicalSafetyResponse, error) {
	if studentID <= 0 {
		return MedicalSafetyResponse{}, ErrValidation
	}
	today := time.Now().Format("2006-01-02")
	return s.repo.GetMedicalSafety(ctx, studentID, today)
}

func achievementGradeLabel(points int) string {
	switch {
	case points >= 151:
		return "Anugerah Waluya Utama (≥151 Poin)"
	case points >= 126:
		return "Anugerah Waluya Madya (126–150 Poin)"
	case points >= 101:
		return "Anugerah Waluya Muda (101–125 Poin)"
	case points >= 76:
		return "Pancawaluya Utama (76–100 Poin)"
	case points >= 51:
		return "Pancawaluya Madya (51–75 Poin)"
	case points >= 26:
		return "Pancawaluya Pratama (26–50 Poin)"
	case points >= 1:
		return "Pancawaluya Dasar (1–25 Poin)"
	default:
		return "Belum Ada Poin Prestasi"
	}
}

func violationLevelLabel(points int) string {
	switch {
	case points >= 76:
		return "Panggilan Orang Tua / Konferensi Kasus (≥76 Poin)"
	case points >= 51:
		return "Pembinaan Khusus Kepala Sekolah / Wakasek (51–75 Poin)"
	case points >= 31:
		return "SP2 & Konseling BK Intensif (31–50 Poin)"
	case points >= 16:
		return "SP1 & Pembinaan Wali Kelas (16–30 Poin)"
	case points >= 1:
		return "Teguran Lisan / Pembinaan Ringan (1–15 Poin)"
	default:
		return "Aman / Tidak Ada Pelanggaran"
	}
}
