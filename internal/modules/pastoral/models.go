package pastoral

import "errors"

var (
	ErrNotFound          = errors.New("data tidak ditemukan")
	ErrForbidden         = errors.New("anda tidak memiliki hak akses ke data ini")
	ErrValidation        = errors.New("input tidak valid")
	ErrConflict          = errors.New("data sudah ada atau terjadi konflik")
	ErrQuotaFull         = errors.New("kuota ekstrakurikuler sudah penuh")
	ErrEncryptionFailure = errors.New("kunci atau proses enkripsi wellbeing Tier 3 tidak valid")
)

// WellbeingCaseDTO represents a BK/Wellbeing case header.
type WellbeingCaseDTO struct {
	ID                   int    `json:"id"`
	CaseCode             string `json:"case_code"`
	StudentID            int    `json:"student_id"`
	StudentName          string `json:"student_name"`
	StudentNIS           string `json:"student_nis"`
	ClassName            string `json:"class_name"`
	Category             string `json:"category"`
	SensitivityTier      int    `json:"sensitivity_tier"`
	Status               string `json:"status"`
	OpenedByUserID       int    `json:"opened_by_user_id"`
	OpenedByName         string `json:"opened_by_name"`
	LeadCounselorUserID  *int   `json:"lead_counselor_user_id,omitempty"`
	LeadCounselorName    string `json:"lead_counselor_name,omitempty"`
	SummaryNeutral       string `json:"summary_neutral"`
	NoteCount            int    `json:"note_count"`
	CreatedAt            string `json:"created_at"`
	UpdatedAt            string `json:"updated_at"`
}

// WellbeingNoteDTO represents a single counseling/pastoral note inside a case.
type WellbeingNoteDTO struct {
	ID             int    `json:"id"`
	CaseID         int    `json:"case_id"`
	AuthorUserID   int    `json:"author_user_id"`
	AuthorName     string `json:"author_name"`
	NoteType       string `json:"note_type"`
	NoteBody       string `json:"note_body"`
	FollowUpAction string `json:"follow_up_action"`
	IsEncrypted    bool   `json:"is_encrypted"`
	RecordedAt     string `json:"recorded_at"`
}

// WellbeingCaseACLDTO represents explicit case-level access for Tier 2/3 cases.
type WellbeingCaseACLDTO struct {
	CaseID        int    `json:"case_id"`
	UserID        int    `json:"user_id"`
	Username      string `json:"username"`
	FullName      string `json:"full_name"`
	AccessLevel   string `json:"access_level"`
	GrantedByID   int    `json:"granted_by_user_id"`
	GrantedByName string `json:"granted_by_name"`
	GrantedAt     string `json:"granted_at"`
}

// WellbeingCaseDetailDTO bundles a Wellbeing case with decrypted notes and ACL list.
type WellbeingCaseDetailDTO struct {
	Case  WellbeingCaseDTO      `json:"case"`
	Notes []WellbeingNoteDTO    `json:"notes"`
	ACL   []WellbeingCaseACLDTO `json:"acl"`
}

type CreateWellbeingCaseRequest struct {
	StudentID           int    `json:"student_id"`
	Category            string `json:"category"`
	SensitivityTier     int    `json:"sensitivity_tier"`
	LeadCounselorUserID *int   `json:"lead_counselor_user_id"`
	SummaryNeutral      string `json:"summary_neutral"`
	InitialNoteType     string `json:"initial_note_type"`
	InitialNoteBody     string `json:"initial_note_body"`
	InitialFollowUp     string `json:"initial_follow_up"`
}

type UpdateWellbeingCaseRequest struct {
	Status              string `json:"status"`
	Category            string `json:"category"`
	LeadCounselorUserID *int   `json:"lead_counselor_user_id"`
	SummaryNeutral      string `json:"summary_neutral"`
}

type AddWellbeingNoteRequest struct {
	NoteType       string `json:"note_type"`
	NoteBody       string `json:"note_body"`
	FollowUpAction string `json:"follow_up_action"`
}

type GrantWellbeingACLRequest struct {
	UserID      int    `json:"user_id"`
	AccessLevel string `json:"access_level"`
}

// StudentOptionDTO is a lightweight picker item for pastoral/medical forms.
type StudentOptionDTO struct {
	ID        int    `json:"id"`
	NIS       string `json:"nis"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
}

// UserOptionDTO is a lightweight picker item for BK counselors and ACL assignment.
type UserOptionDTO struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	FullName string `json:"full_name"`
}

// MedicalProfileDTO represents student_medical_profiles.
type MedicalProfileDTO struct {
	StudentID            int    `json:"student_id"`
	StudentName          string `json:"student_name,omitempty"`
	StudentNIS           string `json:"student_nis,omitempty"`
	ClassName            string `json:"class_name,omitempty"`
	BloodType            string `json:"blood_type"`
	Rhesus               string `json:"rhesus"`
	Allergies            string `json:"allergies"`
	ChronicConditions    string `json:"chronic_conditions"`
	ImmunizationNotes    string `json:"immunization_notes"`
	MedicationPermission bool   `json:"medication_permission"`
	EmergencyNotes       string `json:"emergency_notes"`
	UpdatedAt            string `json:"updated_at,omitempty"`
}

type UpsertMedicalProfileRequest struct {
	BloodType            string `json:"blood_type"`
	Rhesus               string `json:"rhesus"`
	Allergies            string `json:"allergies"`
	ChronicConditions    string `json:"chronic_conditions"`
	ImmunizationNotes    string `json:"immunization_notes"`
	MedicationPermission bool   `json:"medication_permission"`
	EmergencyNotes       string `json:"emergency_notes"`
}

// UKSVisitLogDTO represents a single UKS visit entry.
type UKSVisitLogDTO struct {
	ID              int    `json:"id"`
	StudentID       int    `json:"student_id"`
	StudentName     string `json:"student_name"`
	StudentNIS      string `json:"student_nis"`
	ClassName       string `json:"class_name"`
	VisitedAt       string `json:"visited_at"`
	Complaints      string `json:"complaints"`
	VitalSigns      string `json:"vital_signs"`
	TreatmentGiven  string `json:"treatment_given"`
	Outcome         string `json:"outcome"`
	NotifiedParent  bool   `json:"notified_parent"`
	HandledByUserID int    `json:"handled_by_user_id"`
	HandledByName   string `json:"handled_by_name"`
}

type CreateUKSVisitRequest struct {
	StudentID      int    `json:"student_id"`
	Complaints     string `json:"complaints"`
	VitalSigns     string `json:"vital_signs"`
	TreatmentGiven string `json:"treatment_given"`
	Outcome        string `json:"outcome"`
	NotifyParent   bool   `json:"notify_parent"`
}

// ActivityExemptionDTO represents student_activity_exemptions (PJOK/Bengkel/Upacara).
type ActivityExemptionDTO struct {
	ID             int    `json:"id"`
	StudentID      int    `json:"student_id"`
	StudentName    string `json:"student_name"`
	StudentNIS     string `json:"student_nis"`
	ClassName      string `json:"class_name"`
	ExemptionScope string `json:"exemption_scope"`
	StartDate      string `json:"start_date"`
	EndDate        string `json:"end_date"`
	Reason         string `json:"reason"`
	MedicalNoteURL string `json:"medical_note_url"`
	IssuedByUserID int    `json:"issued_by_user_id"`
	IssuedByName   string `json:"issued_by_name"`
	IsActive       bool   `json:"is_active"`
	CreatedAt      string `json:"created_at"`
}

type CreateExemptionRequest struct {
	StudentID      int    `json:"student_id"`
	ExemptionScope string `json:"exemption_scope"`
	StartDate      string `json:"start_date"`
	EndDate        string `json:"end_date"`
	Reason         string `json:"reason"`
	MedicalNoteURL string `json:"medical_note_url"`
}

// ExtracurricularDTO represents an extracurricular with quota stats.
type ExtracurricularDTO struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	CoachStaffID   *int   `json:"coach_staff_id,omitempty"`
	CoachName      string `json:"coach_name,omitempty"`
	IsActive       bool   `json:"is_active"`
	MaxQuota       int    `json:"max_quota"`
	ActiveEnrolled int    `json:"active_enrolled"`
	Category       string `json:"category"`
	ScheduleInfo   string `json:"schedule_info"`
	Description    string `json:"description"`
}

type UpdateExtracurricularQuotaRequest struct {
	Name         string `json:"name"`
	CoachStaffID *int   `json:"coach_staff_id"`
	MaxQuota     int    `json:"max_quota"`
	Category     string `json:"category"`
	ScheduleInfo string `json:"schedule_info"`
	Description  string `json:"description"`
	IsActive     *bool  `json:"is_active"`
}

type ExtracurricularEnrollmentDTO struct {
	ID                int    `json:"id"`
	ExtracurricularID int    `json:"extracurricular_id"`
	Extracurricular   string `json:"extracurricular_name"`
	StudentID         int    `json:"student_id"`
	StudentName       string `json:"student_name"`
	StudentNIS        string `json:"student_nis"`
	ClassName         string `json:"class_name"`
	AcademicYearID    int    `json:"academic_year_id"`
	AcademicYearName  string `json:"academic_year_name"`
	Status            string `json:"status"`
	EnrolledAt        string `json:"enrolled_at"`
}

type EnrollExtracurricularRequest struct {
	ExtracurricularID int `json:"extracurricular_id"`
	StudentID         int `json:"student_id"`
	AcademicYearID    int `json:"academic_year_id"`
}

type ExtracurricularAttendanceDTO struct {
	ID                int    `json:"id"`
	ExtracurricularID int    `json:"extracurricular_id"`
	SessionDate       string `json:"session_date"`
	StudentID         int    `json:"student_id"`
	StudentName       string `json:"student_name"`
	StudentNIS        string `json:"student_nis"`
	ClassName         string `json:"class_name"`
	Status            string `json:"status"`
	Notes             string `json:"notes"`
	MarkedByStaffID   *int   `json:"marked_by_staff_id,omitempty"`
}

type ExtracurricularAttendanceItem struct {
	StudentID int    `json:"student_id"`
	Status    string `json:"status"`
	Notes     string `json:"notes"`
}

type SaveExtracurricularAttendanceRequest struct {
	ExtracurricularID int                             `json:"extracurricular_id"`
	SessionDate       string                          `json:"session_date"`
	MarkedByStaffID   *int                            `json:"marked_by_staff_id"`
	Items             []ExtracurricularAttendanceItem `json:"items"`
}

// CustomRegisterDTO represents a cohort register master record.
type CustomRegisterDTO struct {
	ID          int    `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	IsActive    bool   `json:"is_active"`
	MemberCount int    `json:"member_count"`
}

type SaveCustomRegisterRequest struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	IsActive    *bool  `json:"is_active"`
}

type CustomRegisterMemberDTO struct {
	RegisterID       int    `json:"register_id"`
	RegisterCode     string `json:"register_code"`
	RegisterName     string `json:"register_name"`
	StudentID        int    `json:"student_id"`
	StudentName      string `json:"student_name"`
	StudentNIS       string `json:"student_nis"`
	ClassName        string `json:"class_name"`
	AcademicYearID   int    `json:"academic_year_id"`
	AcademicYearName string `json:"academic_year_name"`
	Notes            string `json:"notes"`
	AddedAt          string `json:"added_at"`
}

type AddRegisterMemberRequest struct {
	StudentID      int    `json:"student_id"`
	AcademicYearID int    `json:"academic_year_id"`
	Notes          string `json:"notes"`
}

// DisciplinaryActionDTO represents formal SP1/SP2/SP3/suspension/expulsion/withdrawal.
type DisciplinaryActionDTO struct {
	ID                 int    `json:"id"`
	StudentID          int    `json:"student_id"`
	StudentName        string `json:"student_name"`
	StudentNIS         string `json:"student_nis"`
	ClassName          string `json:"class_name"`
	ActionType         string `json:"action_type"`
	LetterNumber       string `json:"letter_number"`
	StartDate          string `json:"start_date"`
	EndDate            string `json:"end_date,omitempty"`
	Reason             string `json:"reason"`
	AttachmentURL      string `json:"attachment_url"`
	EvidenceURL        string `json:"evidence_url"`
	DocumentURL        string `json:"document_url"`
	ParentAcknowledged bool   `json:"parent_acknowledged"`
	IssuedByUserID     int    `json:"issued_by_user_id"`
	IssuedByName       string `json:"issued_by_name"`
	CreatedAt          string `json:"created_at"`
}

type CreateDisciplinaryActionRequest struct {
	StudentID          int    `json:"student_id"`
	ActionType         string `json:"action_type"`
	LetterNumber       string `json:"letter_number"`
	StartDate          string `json:"start_date"`
	EndDate            string `json:"end_date"`
	Reason             string `json:"reason"`
	AttachmentURL      string `json:"attachment_url"`
	EvidenceURL        string `json:"evidence_url"`
	DocumentURL        string `json:"document_url"`
	ParentAcknowledged bool   `json:"parent_acknowledged"`
}

// TahfidzLogDTO represents student_tahfidz_logs.
type TahfidzLogDTO struct {
	ID             int    `json:"id"`
	StudentID      int    `json:"student_id"`
	StudentName    string `json:"student_name"`
	StudentNIS     string `json:"student_nis"`
	ClassName      string `json:"class_name"`
	RecordedDate   string `json:"recorded_date"`
	SurahName      string `json:"surah_name"`
	AyatStart      int    `json:"ayat_start"`
	AyatEnd        int    `json:"ayat_end"`
	Juz            int    `json:"juz"`
	SubmissionType string `json:"submission_type"`
	QualityGrade   string `json:"quality_grade"`
	Notes          string `json:"notes"`
	MentorStaffID  *int   `json:"mentor_staff_id,omitempty"`
	MentorName     string `json:"mentor_name,omitempty"`
	CreatedAt      string `json:"created_at"`
}

type CreateTahfidzLogRequest struct {
	StudentID      int    `json:"student_id"`
	RecordedDate   string `json:"recorded_date"`
	SurahName      string `json:"surah_name"`
	AyatStart      int    `json:"ayat_start"`
	AyatEnd        int    `json:"ayat_end"`
	Juz            int    `json:"juz"`
	SubmissionType string `json:"submission_type"`
	QualityGrade   string `json:"quality_grade"`
	Notes          string `json:"notes"`
	MentorStaffID  *int   `json:"mentor_staff_id"`
}

// TahfidzStudentSummaryDTO summarizes a student's memorization progress for portal & Profile 360°.
type TahfidzStudentSummaryDTO struct {
	TotalEntries   int             `json:"total_entries"`
	TotalAyat      int             `json:"total_ayat"`
	ZiyadahCount   int             `json:"ziyadah_count"`
	MurajaahCount  int             `json:"murajaah_count"`
	TasmiCount     int             `json:"tasmi_count"`
	MutabaahCount  int             `json:"mutabaah_count"`
	LatestJuz      int             `json:"latest_juz"`
	LatestSurah    string          `json:"latest_surah"`
	LatestRecorded string          `json:"latest_recorded"`
	RecentLogs     []TahfidzLogDTO `json:"recent_logs"`
}
