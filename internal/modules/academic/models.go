package academic

// AcademicPeriod identifies the active or selected academic year row.
type AcademicPeriod struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Semester      int    `json:"semester"`
	IsActive      bool   `json:"is_active"`
	GradingLocked bool   `json:"grading_locked"`
}

// LearningObjective represents a Tujuan Pembelajaran (TP) aligned with Kurikulum Merdeka SMK.
type LearningObjective struct {
	ID               int    `json:"id"`
	SubjectID        int    `json:"subject_id"`
	SubjectName      string `json:"subject_name,omitempty"`
	AcademicYearID   int    `json:"academic_year_id"`
	GradeLevel       string `json:"grade_level"` // X, XI, XII
	Phase            string `json:"phase"`       // E, F
	ElementName      string `json:"element_name"`
	TPCode           string `json:"tp_code"`
	Description      string `json:"description"`
	EraporTPUUID     string `json:"erapor_tp_uuid"`
	CreatedByStaffID *int   `json:"created_by_staff_id,omitempty"`
	IsActive         bool   `json:"is_active"`
}

// AssessmentPlan defines a formative or summative assessment linked to TPs.
type AssessmentPlan struct {
	ID                 int     `json:"id"`
	AssignmentID       int     `json:"assignment_id"`
	AcademicYearID     int     `json:"academic_year_id"`
	AssessmentCategory string  `json:"assessment_category"` // formatif | sumatif_lingkup_materi | sumatif_akhir_semester
	Title              string  `json:"title"`
	Weight             float64 `json:"weight"`
	LMSAssignmentID    *int    `json:"lms_assignment_id,omitempty"`
	IsIncludedInErapor bool    `json:"is_included_in_erapor"`
	TPIDs              []int   `json:"tp_ids"`
	CreatedAt          string  `json:"created_at"`
}

// StudentTPScore records a student's score against a specific TP inside an AssessmentPlan.
type StudentTPScore struct {
	ID               int     `json:"id"`
	StudentID        int     `json:"student_id"`
	StudentNIS       string  `json:"student_nis,omitempty"`
	StudentNISN      string  `json:"student_nisn,omitempty"`
	StudentName      string  `json:"student_name,omitempty"`
	AssessmentPlanID int     `json:"assessment_plan_id"`
	TPID             int     `json:"tp_id"`
	TPCode           string  `json:"tp_code,omitempty"`
	TPDescription    string  `json:"tp_description,omitempty"`
	Score            float64 `json:"score"`
	IsAchieved       bool    `json:"is_achieved"`
	UpdatedAt        string  `json:"updated_at,omitempty"`
}

// StudentTPMatrixItem is a single student row with calculated e-Rapor summary.
type StudentTPMatrixItem struct {
	StudentID             int              `json:"student_id"`
	StudentNIS            string           `json:"student_nis"`
	StudentNISN           string           `json:"student_nisn"`
	StudentName           string           `json:"student_name"`
	FinalScore            float64          `json:"final_score"`
	HighestAchievement    string           `json:"highest_achievement_desc"`
	LowestAchievement     string           `json:"lowest_achievement_desc"`
	EraporSyncStatus      string           `json:"erapor_sync_status"`
	Scores                []StudentTPScore `json:"scores"`
}

// P5SubElement represents a granular P5 sub-element under a project.
type P5SubElement struct {
	ID             int    `json:"id"`
	ProjectID      int    `json:"project_id"`
	DimensionCode  string `json:"dimension_code"`
	ElementName    string `json:"element_name"`
	SubElementName string `json:"sub_element_name"`
}

// P5StudentSubElementScore stores BB/MB/BSH/SB for a student on a sub-element.
type P5StudentSubElementScore struct {
	ID               int    `json:"id"`
	SubElementID     int    `json:"sub_element_id"`
	StudentID        int    `json:"student_id"`
	StudentNIS       string `json:"student_nis,omitempty"`
	StudentName      string `json:"student_name,omitempty"`
	AchievementLevel string `json:"achievement_level"` // BB, MB, BSH, SB
	Notes            string `json:"notes"`
}

// StudentGradeTarget tracks baseline and target scores for a student-subject pair.
type StudentGradeTarget struct {
	ID             int     `json:"id"`
	StudentID      int     `json:"student_id"`
	StudentName    string  `json:"student_name,omitempty"`
	SubjectID      int     `json:"subject_id"`
	SubjectName    string  `json:"subject_name,omitempty"`
	AcademicYearID int     `json:"academic_year_id"`
	BaselineScore  float64 `json:"baseline_score"`
	TargetScore    float64 `json:"target_score"`
	Notes          string  `json:"notes"`
}

// ExternalAssessment stores UKK, ANBK, TOEIC, LSP/BNSP scores.
type ExternalAssessment struct {
	ID             int     `json:"id"`
	StudentID      int     `json:"student_id"`
	StudentName    string  `json:"student_name,omitempty"`
	AcademicYearID int     `json:"academic_year_id"`
	AssessmentType string  `json:"assessment_type"`
	Title          string  `json:"title"`
	Organizer      string  `json:"organizer"`
	Score          float64 `json:"score"`
	Predicate      string  `json:"predicate"`
	CertificateNo  string  `json:"certificate_no"`
	AssessedAt     string  `json:"assessed_at"`
}

// PKLIndustryV2 extends pkl_industries with MoU & quota metadata.
type PKLIndustryV2 struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Address        string `json:"address"`
	ContactPerson  string `json:"contact_person"`
	ContactPhone   string `json:"contact_phone"`
	IndustrySector string `json:"industry_sector"`
	City           string `json:"city"`
	MoUNumber      string `json:"mou_number"`
	MoUStartDate   string `json:"mou_start_date"`
	MoUEndDate     string `json:"mou_end_date"`
	QuotaPerPeriod int    `json:"quota_per_period"`
	IsActive       bool   `json:"is_active"`
}

// PKLPlacementV2 extends pkl_placements with DUDI + School scores and attendance summary.
type PKLPlacementV2 struct {
	ID                  int     `json:"id"`
	StudentID           int     `json:"student_id"`
	StudentNIS          string  `json:"student_nis"`
	StudentName         string  `json:"student_name"`
	ClassName           string  `json:"class_name"`
	IndustryID          int     `json:"industry_id"`
	IndustryName        string  `json:"industry_name"`
	MentorStaffID       *int    `json:"mentor_staff_id,omitempty"`
	MentorName          string  `json:"mentor_name"`
	AcademicYear        string  `json:"academic_year"`
	StartDate           string  `json:"start_date"`
	EndDate             string  `json:"end_date"`
	SKNumber            string  `json:"sk_number"`
	DudiInstructorName  string  `json:"dudi_instructor_name"`
	DudiInstructorPhone string  `json:"dudi_instructor_phone"`
	DudiScore           float64 `json:"dudi_score"`
	SchoolScore         float64 `json:"school_score"`
	FinalScore          float64 `json:"final_score"`
	Predicate           string  `json:"predicate"`
	AttPresentDays      int     `json:"att_present_days"`
	AttSickDays         int     `json:"att_sick_days"`
	AttAbsentDays       int     `json:"att_absent_days"`
	CompetencyDesc      string  `json:"competency_desc"`
	ReportSignatory     string  `json:"report_signatory"`
	Notes               string  `json:"notes"`
}

// EraporSyncMapping maps local IDs to official e-Rapor UUID/token.
type EraporSyncMapping struct {
	ID           int    `json:"id"`
	EntityType   string `json:"entity_type"`
	LocalID      int    `json:"local_id"`
	EraporUUID   string `json:"erapor_uuid"`
	EraporToken  string `json:"erapor_token"`
	LastSyncedAt string `json:"last_synced_at"`
}

// EraporSyncLog records e-Rapor export/import operations.
type EraporSyncLog struct {
	ID                int64  `json:"id"`
	SyncDirection     string `json:"sync_direction"`
	SyncMethod        string `json:"sync_method"`
	AssignmentID      *int   `json:"assignment_id,omitempty"`
	AcademicYearID    int    `json:"academic_year_id"`
	AffectedRows      int    `json:"affected_rows"`
	Status            string `json:"status"`
	Notes             string `json:"notes"`
	PerformedByUserID *int   `json:"performed_by_user_id,omitempty"`
	CreatedAt         string `json:"created_at"`
}

// AgentAssignmentExport is one assignment packet sent to cmd/erapor-agent.
type AgentAssignmentExport struct {
	AssignmentID   int                  `json:"assignment_id"`
	ClassID        int                  `json:"class_id"`
	ClassName      string               `json:"class_name"`
	SubjectID      int                  `json:"subject_id"`
	SubjectCode    string               `json:"subject_code"`
	SubjectName    string               `json:"subject_name"`
	TeacherNIP     string               `json:"teacher_nip"`
	TeacherName    string               `json:"teacher_name"`
	EraporToken    string               `json:"erapor_token"`
	AcademicYear   string               `json:"academic_year"`
	Semester       int                  `json:"semester"`
	Grades         []AgentGradeExport   `json:"grades"`
}

// AgentGradeExport is a single student's e-Rapor grade payload.
type AgentGradeExport struct {
	StudentID              int     `json:"student_id"`
	NIS                    string  `json:"nis"`
	NISN                   string  `json:"nisn"`
	StudentName            string  `json:"student_name"`
	FinalScore             float64 `json:"final_score"`
	HighestAchievementDesc string  `json:"highest_achievement_desc"`
	LowestAchievementDesc  string  `json:"lowest_achievement_desc"`
	CompetencyDesc         string  `json:"competency_desc"`
	EraporSyncStatus       string  `json:"erapor_sync_status"`
}

// AgentSyncBundle is the JSON contract consumed by cmd/erapor-agent.
type AgentSyncBundle struct {
	AcademicYear AcademicPeriod          `json:"academic_year"`
	Mappings     []EraporSyncMapping     `json:"mappings"`
	Assignments  []AgentAssignmentExport `json:"assignments"`
}

// --- V2-029: Rollover & Alumni Models ---

// RolloverPreflightCheck represents one readiness validation check before year-end closing.
type RolloverPreflightCheck struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Passed  bool   `json:"passed"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

// RolloverPreflightResult summarizes readiness & financial carry-forward preview.
type RolloverPreflightResult struct {
	SourcePeriod             AcademicPeriod           `json:"source_period"`
	ActiveStudentCount       int                      `json:"active_student_count"`
	UnpublishedReportCount   int                      `json:"unpublished_report_count"`
	DraftSubjectGradeCount   int                      `json:"draft_subject_grade_count"`
	CarryForwardUnpaidAmount int64                    `json:"carry_forward_unpaid_amount"`
	CarryForwardSavingsTotal int64                    `json:"carry_forward_savings_total"`
	Ready                    bool                     `json:"ready"`
	Checks                   []RolloverPreflightCheck `json:"checks"`
}

// PromotionGroupRequest defines target class or graduation per batch of students.
type PromotionGroupRequest struct {
	Action        string `json:"action"` // promoted, retained, graduated, transferred
	TargetClassID int    `json:"target_class_id"`
	StudentIDs    []int  `json:"student_ids"`
}

// RolloverExecuteRequest drives the guided end-of-year rollover wizard.
type RolloverExecuteRequest struct {
	SourceAcademicYear    string                  `json:"source_academic_year"`
	SourceSemester        int                     `json:"source_semester"`
	TargetAcademicYear    string                  `json:"target_academic_year"`
	TargetSemester        int                     `json:"target_semester"`
	ForceIgnoreUnpub      bool                    `json:"force_ignore_unpublished"`
	LockSourceGrading     bool                    `json:"lock_source_grading"`
	ArchiveOldSchedules   bool                    `json:"archive_old_schedules"`
	CloneFeeTariffs       bool                    `json:"clone_fee_tariffs"`
	CloneGradingSchemes   bool                    `json:"clone_grading_schemes"`
	CloneHomeroomTeachers bool                    `json:"clone_homeroom_teachers"`
	ActivateTargetPeriod  bool                    `json:"activate_target_period"`
	PromotionGroups       []PromotionGroupRequest `json:"promotion_groups"`
}

// RolloverLog records completed year-end rollovers.
type RolloverLog struct {
	ID                       int64  `json:"id"`
	SourceAcademicYear       string `json:"source_academic_year"`
	SourceSemester           int    `json:"source_semester"`
	TargetAcademicYear       string `json:"target_academic_year"`
	TargetSemester           int    `json:"target_semester"`
	PromotedCount            int    `json:"promoted_count"`
	GraduatedCount           int    `json:"graduated_count"`
	RetainedCount            int    `json:"retained_count"`
	ClonedTariffs            int    `json:"cloned_tariffs"`
	ClonedSchemes            int    `json:"cloned_schemes"`
	ClonedHomerooms          int    `json:"cloned_homerooms"`
	CarriedOverUnpaidAmount  int64  `json:"carried_over_unpaid_amount"`
	CarriedOverSavingsAmount int64  `json:"carried_over_savings_amount"`
	PerformedByUserID        *int   `json:"performed_by_user_id,omitempty"`
	SummaryJSON              string `json:"summary_json"`
	CreatedAt                string `json:"created_at"`
}

// AlumniProfile records post-graduation tracer study data.
type AlumniProfile struct {
	ID                   int64  `json:"id"`
	StudentID            int    `json:"student_id"`
	StudentNIS           string `json:"student_nis,omitempty"`
	StudentNISN          string `json:"student_nisn,omitempty"`
	StudentName          string `json:"student_name,omitempty"`
	GraduationYear       int    `json:"graduation_year"`
	MajorID              *int   `json:"major_id,omitempty"`
	MajorName            string `json:"major_name,omitempty"`
	CurrentActivity      string `json:"current_activity"` // working, studying, entrepreneur, seeking, unknown
	InstitutionOrCompany string `json:"institution_or_company"`
	PositionOrMajor      string `json:"position_or_major"`
	IsRelevantToMajor    bool   `json:"is_relevant_to_major"`
	ContactPhone         string `json:"contact_phone"`
	Notes                string `json:"notes"`
	UpdatedAt            string `json:"updated_at"`
}

// TracerStats aggregates BMW (Bekerja, Melanjutkan, Wirausaha) statistics.
type TracerStats struct {
	TotalAlumni      int            `json:"total_alumni"`
	ByActivity       map[string]int `json:"by_activity"`
	RelevantToMajor  int            `json:"relevant_to_major"`
	RelevancePercent float64        `json:"relevance_percent"`
}
