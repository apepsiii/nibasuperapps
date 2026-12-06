package academic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

const MaxEraporDescRunes = 300

var (
	ErrForbiddenAssignment = errors.New("anda tidak memiliki akses ke penugasan mengajar ini")
	ErrInvalidInput        = errors.New("data masukan tidak valid")
)

// Service enforces business validation and cross-table workflows for Epic 7 academic & rollover.
type Service struct {
	repo *Repository
}

// NewService constructs an academic Service.
func NewService(db *sql.DB) *Service {
	return &Service{repo: NewRepository(db)}
}

// TruncateRunes truncates text safely on rune/word boundaries within maxRunes.
func TruncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	cut := strings.TrimSpace(string(runes[:maxRunes-3]))
	if lastSpace := strings.LastIndex(cut, " "); lastSpace > maxRunes/2 {
		cut = strings.TrimSpace(cut[:lastSpace])
	}
	return cut + "..."
}

// BuildAchievementDescriptions creates e-Rapor SMK dual-sided descriptions (<= 300 chars each).
func BuildAchievementDescriptions(scores []StudentTPScore, kktp float64) (highestDesc, lowestDesc string) {
	if len(scores) == 0 {
		return "", ""
	}

	// Deduplicate by TPID, averaging multiple assessments targeting the same TP.
	type aggTP struct {
		tpID  int
		desc  string
		total float64
		count int
	}
	byTP := make(map[int]*aggTP)
	for _, sc := range scores {
		d := strings.TrimSpace(sc.TPDescription)
		if d == "" {
			continue
		}
		entry, ok := byTP[sc.TPID]
		if !ok {
			entry = &aggTP{tpID: sc.TPID, desc: d}
			byTP[sc.TPID] = entry
		}
		entry.total += sc.Score
		entry.count++
	}
	if len(byTP) == 0 {
		return "", ""
	}

	type scoredTP struct {
		tpID int
		desc string
		avg  float64
	}
	items := make([]scoredTP, 0, len(byTP))
	for _, e := range byTP {
		items = append(items, scoredTP{tpID: e.tpID, desc: e.desc, avg: e.total / float64(e.count)})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].avg == items[j].avg {
			return items[i].tpID < items[j].tpID
		}
		return items[i].avg > items[j].avg
	})

	var highParts []string
	var lowParts []string
	for _, it := range items {
		if it.avg >= kktp && len(highParts) < 2 {
			highParts = append(highParts, strings.TrimSuffix(it.desc, "."))
		} else if it.avg < kktp && len(lowParts) < 2 {
			lowParts = append(lowParts, strings.TrimSuffix(it.desc, "."))
		}
	}
	if len(highParts) == 0 {
		highParts = append(highParts, strings.TrimSuffix(items[0].desc, "."))
	}
	if len(lowParts) == 0 && len(items) > 1 {
		last := items[len(items)-1]
		lowParts = append(lowParts, strings.TrimSuffix(last.desc, "."))
	}

	highestDesc = TruncateRunes("Menunjukkan penguasaan yang baik dalam "+strings.Join(highParts, " serta ")+".", MaxEraporDescRunes)
	if len(lowParts) > 0 {
		lowestDesc = TruncateRunes("Perlu penguatan dan pendampingan dalam "+strings.Join(lowParts, " serta ")+".", MaxEraporDescRunes)
	}
	return highestDesc, lowestDesc
}

func (s *Service) checkTeacherScope(ctx context.Context, staffID int, isTeacher bool, assignmentID int) error {
	if !isTeacher {
		return nil
	}
	ok, err := s.repo.TeacherCanAccessAssignment(ctx, staffID, assignmentID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbiddenAssignment
	}
	return nil
}

func (s *Service) ListLearningObjectives(ctx context.Context, subjectID, academicYearID int, gradeLevel string) ([]LearningObjective, error) {
	if academicYearID == 0 {
		p, err := s.repo.GetActiveAcademicPeriod(ctx)
		if err == nil && p.ID > 0 {
			academicYearID = p.ID
		}
	}
	return s.repo.ListLearningObjectives(ctx, subjectID, academicYearID, gradeLevel)
}

func (s *Service) CreateLearningObjective(ctx context.Context, actor iam.ActorContext, in LearningObjective) (int, error) {
	if in.SubjectID <= 0 || strings.TrimSpace(in.Description) == "" {
		return 0, fmt.Errorf("%w: subject_id dan description wajib diisi", ErrInvalidInput)
	}
	in.GradeLevel = strings.ToUpper(strings.TrimSpace(in.GradeLevel))
	if in.GradeLevel != "X" && in.GradeLevel != "XI" && in.GradeLevel != "XII" {
		in.GradeLevel = "X"
	}
	in.Phase = strings.ToUpper(strings.TrimSpace(in.Phase))
	if in.Phase != "E" && in.Phase != "F" {
		if in.GradeLevel == "X" {
			in.Phase = "E"
		} else {
			in.Phase = "F"
		}
	}
	if in.AcademicYearID <= 0 {
		p, _ := s.repo.GetActiveAcademicPeriod(ctx)
		in.AcademicYearID = p.ID
	}
	if in.AcademicYearID <= 0 {
		return 0, fmt.Errorf("%w: tahun ajaran aktif belum tersedia", ErrInvalidInput)
	}
	in.Description = strings.TrimSpace(in.Description)
	in.ElementName = strings.TrimSpace(in.ElementName)
	in.TPCode = strings.TrimSpace(in.TPCode)
	in.EraporTPUUID = strings.TrimSpace(in.EraporTPUUID)
	in.IsActive = true
	return s.repo.CreateLearningObjective(ctx, actor, in)
}

func (s *Service) ListAssessmentPlans(ctx context.Context, staffID int, isTeacher bool, assignmentID int) ([]AssessmentPlan, error) {
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, assignmentID); err != nil {
		return nil, err
	}
	return s.repo.ListAssessmentPlans(ctx, assignmentID)
}

func (s *Service) CreateAssessmentPlan(ctx context.Context, staffID int, isTeacher bool, in AssessmentPlan) (int, error) {
	if in.AssignmentID <= 0 || strings.TrimSpace(in.Title) == "" {
		return 0, fmt.Errorf("%w: assignment_id dan title wajib diisi", ErrInvalidInput)
	}
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, in.AssignmentID); err != nil {
		return 0, err
	}
	switch in.AssessmentCategory {
	case "formatif", "sumatif_lingkup_materi", "sumatif_akhir_semester":
	default:
		return 0, fmt.Errorf("%w: assessment_category harus formatif, sumatif_lingkup_materi, atau sumatif_akhir_semester", ErrInvalidInput)
	}
	if in.Weight <= 0 {
		in.Weight = 1.0
	}
	if in.AcademicYearID <= 0 {
		p, _ := s.repo.GetActiveAcademicPeriod(ctx)
		in.AcademicYearID = p.ID
	}
	in.Title = strings.TrimSpace(in.Title)
	return s.repo.CreateAssessmentPlan(ctx, in)
}

// SaveTPScoresAndGenerateDescriptions atomically saves TP scores and optionally generates <=300 char e-Rapor descriptions.
func (s *Service) SaveTPScoresAndGenerateDescriptions(ctx context.Context, staffID int, isTeacher bool, assignmentID int, items []StudentTPScore, autoDescribe bool) (int, error) {
	if assignmentID <= 0 {
		return 0, fmt.Errorf("%w: assignment_id wajib diisi", ErrInvalidInput)
	}
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, assignmentID); err != nil {
		return 0, err
	}
	info, err := s.repo.GetAssignmentInfo(ctx, assignmentID)
	if err != nil {
		return 0, err
	}
	kktp := s.resolveKKTP(ctx, info.SubjectID, info.AcademicYear, info.Semester)

	for i := range items {
		if items[i].Score < 0 {
			items[i].Score = 0
		} else if items[i].Score > 100 {
			items[i].Score = 100
		}
		items[i].IsAchieved = items[i].Score >= kktp
	}

	var savedCount int
	err = shared.WithTx(ctx, s.repo.db, func(txCtx context.Context, tx *sql.Tx) error {
		cnt, err := s.repo.UpsertStudentTPScoresTx(txCtx, tx, items)
		if err != nil {
			return err
		}
		savedCount = cnt
		return nil
	})
	if err != nil {
		return 0, err
	}

	if autoDescribe {
		if _, err := s.GenerateEraporDescriptions(ctx, staffID, isTeacher, assignmentID); err != nil {
			return savedCount, err
		}
	}
	return savedCount, nil
}

// GenerateEraporDescriptions computes average TP scores + <=300 char highest/lowest descriptions and updates subject_grades.
func (s *Service) GenerateEraporDescriptions(ctx context.Context, staffID int, isTeacher bool, assignmentID int) (int, error) {
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, assignmentID); err != nil {
		return 0, err
	}
	info, matrix, err := s.repo.GetAssignmentTPMatrix(ctx, assignmentID)
	if err != nil {
		return 0, err
	}
	kktp := s.resolveKKTP(ctx, info.SubjectID, info.AcademicYear, info.Semester)

	upsertGrade := `
		INSERT INTO subject_grades (
			student_id, assignment_id, final_score, competency_desc,
			highest_achievement_desc, lowest_achievement_desc, erapor_sync_status, status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, 'ready_export', 'draft', CURRENT_TIMESTAMP)
		ON CONFLICT(student_id, assignment_id) DO UPDATE SET
			final_score = CASE WHEN subject_grades.final_score = 0 THEN excluded.final_score ELSE subject_grades.final_score END,
			competency_desc = excluded.competency_desc,
			highest_achievement_desc = excluded.highest_achievement_desc,
			lowest_achievement_desc = excluded.lowest_achievement_desc,
			erapor_sync_status = CASE WHEN subject_grades.erapor_sync_status = 'synced' THEN 'synced' ELSE 'ready_export' END,
			updated_at = CURRENT_TIMESTAMP`
	if s.repo.dialect.IsMySQL() {
		upsertGrade = `
		INSERT INTO subject_grades (
			student_id, assignment_id, final_score, competency_desc,
			highest_achievement_desc, lowest_achievement_desc, erapor_sync_status, status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, 'ready_export', 'draft', CURRENT_TIMESTAMP)
		ON DUPLICATE KEY UPDATE
			final_score = IF(final_score = 0, VALUES(final_score), final_score),
			competency_desc = VALUES(competency_desc),
			highest_achievement_desc = VALUES(highest_achievement_desc),
			lowest_achievement_desc = VALUES(lowest_achievement_desc),
			erapor_sync_status = IF(erapor_sync_status = 'synced', 'synced', 'ready_export'),
			updated_at = CURRENT_TIMESTAMP`
	}

	updated := 0
	err = shared.WithTx(ctx, s.repo.db, func(txCtx context.Context, tx *sql.Tx) error {
		for _, row := range matrix {
			if len(row.Scores) == 0 {
				continue
			}
			var sum float64
			for _, sc := range row.Scores {
				sum += sc.Score
			}
			avg := math.Round((sum/float64(len(row.Scores)))*100) / 100
			hi, lo := BuildAchievementDescriptions(row.Scores, kktp)
			combined := hi
			if lo != "" {
				combined = TruncateRunes(hi+" "+lo, MaxEraporDescRunes)
			}
			if _, err := tx.ExecContext(txCtx, upsertGrade, row.StudentID, assignmentID, avg, combined, hi, lo); err != nil {
				return err
			}
			updated++
		}
		return nil
	})
	return updated, err
}

func (s *Service) resolveKKTP(ctx context.Context, subjectID int, year string, semester int) float64 {
	var kktp float64
	if err := s.repo.db.QueryRowContext(ctx, `
		SELECT COALESCE(kktp, 75) FROM grading_schemes
		WHERE subject_id = ? AND academic_year = ? AND semester = ? LIMIT 1
	`, subjectID, year, semester).Scan(&kktp); err == nil && kktp > 0 {
		return kktp
	}
	return 75.0
}

func (s *Service) GetTPMatrix(ctx context.Context, staffID int, isTeacher bool, assignmentID int) (AssignmentInfo, []StudentTPMatrixItem, error) {
	if err := s.checkTeacherScope(ctx, staffID, isTeacher, assignmentID); err != nil {
		return AssignmentInfo{}, nil, err
	}
	return s.repo.GetAssignmentTPMatrix(ctx, assignmentID)
}

func (s *Service) ListP5SubElements(ctx context.Context, projectID int) ([]P5SubElement, error) {
	return s.repo.ListP5SubElements(ctx, projectID)
}

func (s *Service) CreateP5SubElement(ctx context.Context, in P5SubElement) (int, error) {
	if in.ProjectID <= 0 || strings.TrimSpace(in.DimensionCode) == "" || strings.TrimSpace(in.ElementName) == "" || strings.TrimSpace(in.SubElementName) == "" {
		return 0, fmt.Errorf("%w: project_id, dimension_code, element_name, dan sub_element_name wajib diisi", ErrInvalidInput)
	}
	in.DimensionCode = strings.TrimSpace(in.DimensionCode)
	in.ElementName = strings.TrimSpace(in.ElementName)
	in.SubElementName = strings.TrimSpace(in.SubElementName)
	return s.repo.CreateP5SubElement(ctx, in)
}

func (s *Service) SaveP5SubElementScores(ctx context.Context, items []P5StudentSubElementScore) (int, error) {
	for i := range items {
		lvl := strings.ToUpper(strings.TrimSpace(items[i].AchievementLevel))
		switch lvl {
		case "BB", "MB", "BSH", "SB":
			items[i].AchievementLevel = lvl
		default:
			return 0, fmt.Errorf("%w: achievement_level harus BB, MB, BSH, atau SB", ErrInvalidInput)
		}
	}
	return s.repo.UpsertP5SubElementScores(ctx, items)
}

func (s *Service) ListPKLIndustries(ctx context.Context) ([]PKLIndustryV2, error) {
	return s.repo.ListPKLIndustriesV2(ctx)
}

func (s *Service) CreatePKLIndustry(ctx context.Context, actor iam.ActorContext, in PKLIndustryV2) (int, error) {
	if strings.TrimSpace(in.Name) == "" {
		return 0, fmt.Errorf("%w: nama DUDI wajib diisi", ErrInvalidInput)
	}
	in.Name = strings.TrimSpace(in.Name)
	in.IsActive = true
	return s.repo.CreatePKLIndustryV2(ctx, actor, in)
}

func (s *Service) ListPKLPlacements(ctx context.Context, year string, mentorStaffID int) ([]PKLPlacementV2, error) {
	if strings.TrimSpace(year) == "" {
		p, _ := s.repo.GetActiveAcademicPeriod(ctx)
		year = p.Name
	}
	return s.repo.ListPKLPlacementsV2(ctx, year, mentorStaffID)
}

// GradePKLPlacementDual computes final score from DUDI (70%) + School mentor (30%) unless overridden.
func (s *Service) GradePKLPlacementDual(ctx context.Context, placementID int, mentorStaffID int, enforceMentor bool, in PKLPlacementV2) (PKLPlacementV2, error) {
	if placementID <= 0 {
		return PKLPlacementV2{}, fmt.Errorf("%w: placement id tidak valid", ErrInvalidInput)
	}
	in.DudiScore = math.Max(0, math.Min(100, in.DudiScore))
	in.SchoolScore = math.Max(0, math.Min(100, in.SchoolScore))
	if in.FinalScore <= 0 && (in.DudiScore > 0 || in.SchoolScore > 0) {
		in.FinalScore = math.Round((in.DudiScore*0.70+in.SchoolScore*0.30)*100) / 100
	}
	if strings.TrimSpace(in.Predicate) == "" {
		switch {
		case in.FinalScore >= 90:
			in.Predicate = "Sangat Baik"
		case in.FinalScore >= 75:
			in.Predicate = "Baik"
		case in.FinalScore >= 60:
			in.Predicate = "Cukup"
		default:
			in.Predicate = "Perlu Bimbingan"
		}
	}
	if in.ReportSignatory != "dudi" {
		in.ReportSignatory = "kepsek"
	}
	in.CompetencyDesc = TruncateRunes(in.CompetencyDesc, MaxEraporDescRunes)
	if err := s.repo.UpdatePKLPlacementGradeV2(ctx, placementID, mentorStaffID, enforceMentor, in); err != nil {
		return PKLPlacementV2{}, err
	}
	return in, nil
}

func (s *Service) UpsertMapping(ctx context.Context, actor iam.ActorContext, in EraporSyncMapping) error {
	switch in.EntityType {
	case "student", "staff", "class", "subject", "assignment", "tp", "p5_project":
	default:
		return fmt.Errorf("%w: entity_type tidak valid", ErrInvalidInput)
	}
	if in.LocalID <= 0 {
		return fmt.Errorf("%w: local_id harus positif", ErrInvalidInput)
	}
	return s.repo.UpsertEraporSyncMapping(ctx, actor, in)
}

func (s *Service) ListSyncLogs(ctx context.Context, page shared.PageRequest) (shared.PageResponse[EraporSyncLog], error) {
	return s.repo.ListSyncLogs(ctx, page)
}

func (s *Service) UpsertGradeTarget(ctx context.Context, in StudentGradeTarget) error {
	if in.StudentID <= 0 || in.SubjectID <= 0 {
		return fmt.Errorf("%w: student_id dan subject_id wajib diisi", ErrInvalidInput)
	}
	if in.AcademicYearID <= 0 {
		p, _ := s.repo.GetActiveAcademicPeriod(ctx)
		in.AcademicYearID = p.ID
	}
	in.BaselineScore = math.Max(0, math.Min(100, in.BaselineScore))
	in.TargetScore = math.Max(0, math.Min(100, in.TargetScore))
	return s.repo.UpsertGradeTarget(ctx, in)
}

func (s *Service) CreateExternalAssessment(ctx context.Context, in ExternalAssessment) (int, error) {
	if in.StudentID <= 0 || strings.TrimSpace(in.AssessmentType) == "" || strings.TrimSpace(in.Title) == "" {
		return 0, fmt.Errorf("%w: student_id, assessment_type, dan title wajib diisi", ErrInvalidInput)
	}
	if in.AcademicYearID <= 0 {
		p, _ := s.repo.GetActiveAcademicPeriod(ctx)
		in.AcademicYearID = p.ID
	}
	return s.repo.CreateExternalAssessment(ctx, in)
}

func (s *Service) ListExternalAssessments(ctx context.Context, studentID, yearID int) ([]ExternalAssessment, error) {
	return s.repo.ListExternalAssessments(ctx, studentID, yearID)
}

func (s *Service) LoadAgentSyncBundle(ctx context.Context) (AgentSyncBundle, error) {
	return s.repo.LoadAgentSyncBundle(ctx)
}

func (s *Service) AcknowledgeAgentSync(ctx context.Context, actorUserID *int, assignmentIDs []int, status, notes, method string) error {
	return s.repo.AcknowledgeAgentSync(ctx, actorUserID, assignmentIDs, status, notes, method)
}
