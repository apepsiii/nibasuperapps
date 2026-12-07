package studentportal

// AcademicPeriod identifies a school academic year and semester.
type AcademicPeriod struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Semester int    `json:"semester"`
}

// TPScoreDTO represents a student's score for one Learning Objective (TP).
type TPScoreDTO struct {
	TPID               int     `json:"tp_id"`
	TPCode             string  `json:"tp_code"`
	ElementName        string  `json:"element_name"`
	Description        string  `json:"description"`
	AssessmentTitle    string  `json:"assessment_title"`
	AssessmentCategory string  `json:"assessment_category"`
	Score              float64 `json:"score"`
	IsAchieved         bool    `json:"is_achieved"`
}

// SubjectAchievementDTO summarizes a student's e-Rapor SMK subject grade and TP details.
type SubjectAchievementDTO struct {
	AssignmentID           int          `json:"assignment_id"`
	SubjectID              int          `json:"subject_id"`
	SubjectCode            string       `json:"subject_code"`
	SubjectName            string       `json:"subject_name"`
	FinalScore             float64      `json:"final_score"`
	LMSScore               float64      `json:"lms_score"`
	PracticeScore          float64      `json:"practice_score"`
	STSScore               float64      `json:"sts_score"`
	SASScore               float64      `json:"sas_score"`
	CompetencyDesc         string       `json:"competency_desc"`
	HighestAchievementDesc string       `json:"highest_achievement_desc"`
	LowestAchievementDesc  string       `json:"lowest_achievement_desc"`
	ERaporSyncStatus       string       `json:"erapor_sync_status"`
	Status                 string       `json:"status"`
	TPScores               []TPScoreDTO `json:"tp_scores"`
}

// GradeTargetDTO compares a student's target score with their current grade.
type GradeTargetDTO struct {
	SubjectID     int     `json:"subject_id"`
	SubjectCode   string  `json:"subject_code"`
	SubjectName   string  `json:"subject_name"`
	BaselineScore float64 `json:"baseline_score"`
	TargetScore   float64 `json:"target_score"`
	CurrentScore  float64 `json:"current_score"`
	Gap           float64 `json:"gap"`
	Notes         string  `json:"notes"`
}

// P5SubElementScoreDTO represents a P5 sub-element achievement level (BB/MB/BSH/SB).
type P5SubElementScoreDTO struct {
	ProjectID        int    `json:"project_id"`
	ProjectTitle     string `json:"project_title"`
	Theme            string `json:"theme"`
	DimensionCode    string `json:"dimension_code"`
	ElementName      string `json:"element_name"`
	SubElementName   string `json:"sub_element_name"`
	AchievementLevel string `json:"achievement_level"`
	Notes            string `json:"notes"`
}

// ExternalAssessmentDTO represents an external competency exam or certification (UKK/BNSP/ANBK/TOEIC).
type ExternalAssessmentDTO struct {
	ID             int     `json:"id"`
	AcademicYear   string  `json:"academic_year"`
	AssessmentType string  `json:"assessment_type"`
	Title          string  `json:"title"`
	Organizer      string  `json:"organizer"`
	Score          float64 `json:"score"`
	Predicate      string  `json:"predicate"`
	CertificateNo  string  `json:"certificate_no"`
	AssessedAt     string  `json:"assessed_at"`
}

// AcademicHighlightsResponse aggregates e-Rapor V2 achievements, grade targets, P5 sub-elements, and external assessments.
type AcademicHighlightsResponse struct {
	AcademicYear        string                  `json:"academic_year"`
	AcademicYearID      int                     `json:"academic_year_id"`
	Semester            int                     `json:"semester"`
	SubjectAchievements []SubjectAchievementDTO `json:"subject_achievements"`
	GradeTargets        []GradeTargetDTO        `json:"grade_targets"`
	P5SubElements       []P5SubElementScoreDTO  `json:"p5_sub_elements"`
	ExternalAssessments []ExternalAssessmentDTO `json:"external_assessments"`
}

// ExtracurricularAttendanceSummary aggregates H/S/I/A counts for an enrolled extracurricular.
type ExtracurricularAttendanceSummary struct {
	Present       int `json:"present"`
	Sick          int `json:"sick"`
	Permission    int `json:"permission"`
	Absent        int `json:"absent"`
	TotalSessions int `json:"total_sessions"`
}

// EnrolledExtracurricularDTO describes an extracurricular the student is actively enrolled in.
type EnrolledExtracurricularDTO struct {
	EnrollmentID      int                                `json:"enrollment_id"`
	ExtracurricularID int                                `json:"extracurricular_id"`
	Name              string                             `json:"name"`
	Category          string                             `json:"category"`
	ScheduleInfo      string                             `json:"schedule_info"`
	CoachName         string                             `json:"coach_name"`
	EnrolledAt        string                             `json:"enrolled_at"`
	Attendance        ExtracurricularAttendanceSummary   `json:"attendance"`
}

// AvailableExtracurricularDTO describes an active school extracurricular with quota status.
type AvailableExtracurricularDTO struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Category        string `json:"category"`
	ScheduleInfo    string `json:"schedule_info"`
	Description     string `json:"description"`
	CoachName       string `json:"coach_name"`
	MaxQuota        int    `json:"max_quota"`
	CurrentEnrolled int    `json:"current_enrolled"`
	IsEnrolled      bool   `json:"is_enrolled"`
}

// ExtracurricularsResponse is returned by GET /api/student/extracurriculars.
type ExtracurricularsResponse struct {
	AcademicYear    string                        `json:"academic_year"`
	AcademicYearID  int                           `json:"academic_year_id"`
	CanSelfEnroll   bool                          `json:"can_self_enroll"`
	Enrolled        []EnrolledExtracurricularDTO  `json:"enrolled"`
	Available       []AvailableExtracurricularDTO `json:"available"`
}

// EnrollExtracurricularRequest is the payload for POST /api/student/extracurriculars/enroll.
type EnrollExtracurricularRequest struct {
	ExtracurricularID int `json:"extracurricular_id"`
}

// CategoryBreakdownDTO aggregates Dual-Point totals by rule category.
type CategoryBreakdownDTO struct {
	Category string `json:"category"`
	Points   int    `json:"points"`
	Count    int    `json:"count"`
}

// PointV2LogDTO represents a single achievement or violation record for the logged-in student.
type PointV2LogDTO struct {
	ID          int    `json:"id"`
	RuleCode    string `json:"rule_code"`
	RuleName    string `json:"rule_name"`
	Category    string `json:"category"`
	Points      int    `json:"points"`
	Occurrence  int    `json:"occurrence,omitempty"`
	Description string `json:"description"`
	RecordedBy  string `json:"recorded_by"`
	CreatedAt   string `json:"created_at"`
}

// PointsV2Response is returned by GET /api/student/points/v2.
type PointsV2Response struct {
	AcademicYear         string                 `json:"academic_year"`
	AchievementPoints    int                    `json:"achievement_points"`
	ViolationPoints      int                    `json:"violation_points"`
	NetScore             int                    `json:"net_score"`
	AchievementGrade     string                 `json:"achievement_grade"`
	ViolationLevel       string                 `json:"violation_level"`
	AchievementBreakdown []CategoryBreakdownDTO `json:"achievement_breakdown"`
	ViolationBreakdown   []CategoryBreakdownDTO `json:"violation_breakdown"`
	RecentAchievements   []PointV2LogDTO        `json:"recent_achievements"`
	RecentViolations     []PointV2LogDTO        `json:"recent_violations"`
}

// DapodikSummaryDTO holds read-only verified Dapodik identity & address fields (no NIK / No. KK).
type DapodikSummaryDTO struct {
	Religion           string `json:"religion"`
	Citizenship        string `json:"citizenship"`
	AddressStreet      string `json:"address_street"`
	RT                 string `json:"rt"`
	RW                 string `json:"rw"`
	Kelurahan          string `json:"kelurahan"`
	Kecamatan          string `json:"kecamatan"`
	City               string `json:"city"`
	Province           string `json:"province"`
	PostalCode         string `json:"postal_code"`
	ResidenceType      string `json:"residence_type"`
	TransportationMode string `json:"transportation_mode"`
}

// GuardianContactDTO holds read-only guardian relation metadata with masked phone.
type GuardianContactDTO struct {
	FullName         string `json:"full_name"`
	Relationship     string `json:"relationship"`
	PhoneMasked      string `json:"phone_masked"`
	IsPrimaryContact bool   `json:"is_primary_contact"`
	IsBillingContact bool   `json:"is_billing_contact"`
}

// WelfareBadgeDTO holds read-only KIP/PIP/KPS-PKH eligibility status (no bank account number).
type WelfareBadgeDTO struct {
	HasKIP               bool   `json:"has_kip"`
	HasKPSPKH            bool   `json:"has_kps_pkh"`
	IsPIPEligible        bool   `json:"is_pip_eligible"`
	KIPName              string `json:"kip_name"`
	PIPEligibilityReason string `json:"pip_eligibility_reason"`
}

// StudentProfile360Response preserves legacy /api/student/profile keys while enriching Dapodik 360° & KIP/PIP.
type StudentProfile360Response struct {
	ID              int                  `json:"id"`
	NIS             string               `json:"nis"`
	NISSiswa        string               `json:"nis_siswa"`
	NISN            string               `json:"nisn"`
	Name            string               `json:"name"`
	Nickname        string               `json:"nickname"`
	Gender          string               `json:"gender"`
	BirthPlace      string               `json:"birth_place"`
	BirthDate       string               `json:"birth_date"`
	Email           string               `json:"email"`
	Class           string               `json:"class"`
	MajorName       string               `json:"major_name"`
	Status          string               `json:"status"`
	PortalMode      string               `json:"portal_mode"`
	Photo           string               `json:"photo"`
	Birthday        string               `json:"birthday"`
	ParentName      string               `json:"parent_name"`
	ParentPhone     string               `json:"parent_phone"`
	UsingDefaultPin bool                 `json:"using_default_pin"`
	DapodikSummary  *DapodikSummaryDTO   `json:"dapodik_summary,omitempty"`
	Guardians       []GuardianContactDTO `json:"guardians"`
	WelfareBadge    WelfareBadgeDTO      `json:"welfare_badge"`
}

// MedicalCardDTO exposes strictly safe emergency first-aid info (zero clinical UKS / BK data).
type MedicalCardDTO struct {
	BloodType            string `json:"blood_type"`
	Rhesus               string `json:"rhesus"`
	Allergies            string `json:"allergies"`
	MedicationPermission bool   `json:"medication_permission"`
}

// ActivityExemptionDTO represents an active physical activity dispensation (PJOK / Bengkel / Upacara).
type ActivityExemptionDTO struct {
	ID             int    `json:"id"`
	ExemptionScope string `json:"exemption_scope"`
	StartDate      string `json:"start_date"`
	EndDate        string `json:"end_date"`
	Reason         string `json:"reason"`
	IsActive       bool   `json:"is_active"`
}

// MedicalSafetyResponse is returned by GET /api/student/medical-safety.
type MedicalSafetyResponse struct {
	MedicalCard      MedicalCardDTO         `json:"medical_card"`
	ActiveExemptions []ActivityExemptionDTO `json:"active_exemptions"`
}
