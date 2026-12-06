package students

import (
	"fmt"
	"nibasuperapps/internal/modules/iam"
)

// StudentCore holds the master identity attributes from the students table.
type StudentCore struct {
	ID         int    `json:"id"`
	NIS        string `json:"nis"`
	NISN       string `json:"nisn"`
	NIK        string `json:"nik"`
	RFIDUID    string `json:"rfid_uid"`
	Name       string `json:"name"`
	Nickname   string `json:"nickname"`
	Gender     string `json:"gender"`
	BirthPlace string `json:"birth_place"`
	BirthDate  string `json:"birth_date"`
	Birthday   string `json:"birthday"`
	Email      string `json:"email"`
	Phone      string `json:"parent_phone"`
	ParentName string `json:"parent_name"`
	ClassID    *int   `json:"class_id"`
	ClassName  string `json:"class_name"`
	MajorID    *int   `json:"major_id"`
	MajorName  string `json:"major_name"`
	Photo      string `json:"photo"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// DapodikProfile stores population, household, and address fields from student_dapodik_profiles.
type DapodikProfile struct {
	StudentID          int      `json:"student_id"`
	NoKK               string   `json:"no_kk"`
	BirthCertRegNo     string   `json:"birth_cert_reg_no"`
	Religion           string   `json:"religion"`
	Citizenship        string   `json:"citizenship"`
	SpecialNeeds       string   `json:"special_needs"`
	DailyLanguage      string   `json:"daily_language"`
	ChildOrder         int      `json:"child_order"`
	SiblingsCount      int      `json:"siblings_count"`
	AddressStreet      string   `json:"address_street"`
	RT                 string   `json:"rt"`
	RW                 string   `json:"rw"`
	Hamlet             string   `json:"hamlet"`
	Kelurahan          string   `json:"kelurahan"`
	Kecamatan          string   `json:"kecamatan"`
	City               string   `json:"city"`
	Province           string   `json:"province"`
	PostalCode         string   `json:"postal_code"`
	Latitude           *float64 `json:"latitude,omitempty"`
	Longitude          *float64 `json:"longitude,omitempty"`
	ResidenceType      string   `json:"residence_type"`
	TransportationMode string   `json:"transportation_mode"`
	UpdatedAt          string   `json:"updated_at,omitempty"`
}

// GuardianLink represents one linked parent/guardian record for a student.
type GuardianLink struct {
	LinkID                 int    `json:"link_id"`
	GuardianID             int    `json:"guardian_id"`
	Relationship           string `json:"relationship"`
	GuardianRelationDetail string `json:"guardian_relation_detail"`
	IsPrimaryContact       bool   `json:"is_primary_contact"`
	IsBillingContact       bool   `json:"is_billing_contact"`
	HasCustody             bool   `json:"has_custody"`
	LivesWithStudent       bool   `json:"lives_with_student"`
	NIK                    string `json:"nik"`
	FullName               string `json:"full_name"`
	Gender                 string `json:"gender"`
	BirthYear              *int   `json:"birth_year"`
	BirthDate              string `json:"birth_date"`
	LifeStatus             string `json:"life_status"`
	EducationLevel         string `json:"education_level"`
	Occupation             string `json:"occupation"`
	MonthlyIncomeRange     string `json:"monthly_income_range"`
	SpecialNeeds           string `json:"special_needs"`
	Phone                  string `json:"phone"`
	Email                  string `json:"email"`
	Address                string `json:"address"`
	IsPortalActive         bool   `json:"is_portal_active"`
}

// SiblingSummary describes another student sharing a parent/guardian record.
type SiblingSummary struct {
	StudentID          int    `json:"student_id"`
	NIS                string `json:"nis"`
	NISN               string `json:"nisn"`
	Name               string `json:"name"`
	ClassName          string `json:"class_name"`
	Status             string `json:"status"`
	Relationship       string `json:"relationship"`
	SharedGuardianName string `json:"shared_guardian_name"`
}

// StudentRegistration captures entry, feeder school, previous certificates, and exit/mutation data.
type StudentRegistration struct {
	StudentID             int    `json:"student_id"`
	RegistrationType      string `json:"registration_type"`
	EnrollmentPathway     string `json:"enrollment_pathway"`
	EnrolledDate          string `json:"enrolled_date"`
	EntryAcademicYear     string `json:"entry_academic_year"`
	EntryClassName        string `json:"entry_class_name"`
	FeederSchoolID        *int   `json:"feeder_school_id"`
	FeederSchoolName      string `json:"feeder_school_name,omitempty"`
	OriginSchoolName      string `json:"origin_school_name"`
	PrevExamParticipantNo string `json:"prev_exam_participant_no"`
	PrevDiplomaNo         string `json:"prev_diploma_no"`
	PrevSKHUNNo           string `json:"prev_skhun_no"`
	PrevDiplomaYear       *int   `json:"prev_diploma_year"`
	ExitDate              string `json:"exit_date"`
	ExitReason            string `json:"exit_reason"`
	ExitNote              string `json:"exit_note"`
	SMKDiplomaNo          string `json:"smk_diploma_no"`
	SMKDiplomaDate        string `json:"smk_diploma_date"`
	SMKSkhunNo            string `json:"smk_skhun_no"`
	DestinationAfterExit  string `json:"destination_after_exit"`
	UpdatedAt             string `json:"updated_at,omitempty"`
}

// PeriodicRecord stores per-semester physical & commute measurements.
type PeriodicRecord struct {
	ID                  int      `json:"id"`
	StudentID           int      `json:"student_id"`
	AcademicYearID      int      `json:"academic_year_id"`
	AcademicYearName    string   `json:"academic_year_name,omitempty"`
	Semester            int      `json:"semester,omitempty"`
	MeasuredDate        string   `json:"measured_date"`
	HeightCM            *float64 `json:"height_cm"`
	WeightKG            *float64 `json:"weight_kg"`
	HeadCircumferenceCM *float64 `json:"head_circumference_cm"`
	DistanceToSchoolKM  *float64 `json:"distance_to_school_km"`
	TravelTimeMinutes   *int     `json:"travel_time_minutes"`
	Notes               string   `json:"notes"`
	CreatedAt           string   `json:"created_at,omitempty"`
}

// WelfareProgram stores KPS/PKH, KIP, and PIP eligibility data.
type WelfareProgram struct {
	StudentID             int    `json:"student_id"`
	HasKPSPKH             bool   `json:"has_kps_pkh"`
	KPSPKHNumber          string `json:"kps_pkh_number"`
	HasKIP                bool   `json:"has_kip"`
	KIPNumber             string `json:"kip_number"`
	KIPName               string `json:"kip_name"`
	IsPIPEligible         bool   `json:"is_pip_eligible"`
	PIPEligibilityReason  string `json:"pip_eligibility_reason"`
	PIPBankName           string `json:"pip_bank_name"`
	PIPBankAccountNo      string `json:"pip_bank_account_no"`
	PIPBankAccountHolder  string `json:"pip_bank_account_holder"`
	UpdatedAt             string `json:"updated_at,omitempty"`
}

// FeederSchool represents an SMP/MTs origin feeder school master entry.
type FeederSchool struct {
	ID         int    `json:"id"`
	NPSN       string `json:"npsn"`
	Name       string `json:"name"`
	SchoolType string `json:"school_type"`
	City       string `json:"city"`
	IsPartner  bool   `json:"is_partner"`
	PICName    string `json:"pic_name"`
	PICPhone   string `json:"pic_phone"`
}

// ReferenceOption holds simple id+name options for dropdowns.
type ReferenceOption struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Semester int    `json:"semester,omitempty"`
	IsActive bool   `json:"is_active,omitempty"`
}

// ValidationIssue highlights one missing or invalid Dapodik field.
type ValidationIssue struct {
	Field    string `json:"field"`
	Section  string `json:"section"`
	Label    string `json:"label"`
	Severity string `json:"severity"` // "error" or "warning"
}

// DapodikValidationReport summarizes completeness of a student's Buku Induk record.
type DapodikValidationReport struct {
	StudentID         int               `json:"student_id"`
	NIS               string            `json:"nis"`
	NISN              string            `json:"nisn"`
	StudentName       string            `json:"student_name"`
	ClassName         string            `json:"class_name"`
	Status            string            `json:"status"`
	CompletenessScore int               `json:"completeness_score"`
	IsDapodikReady    bool              `json:"is_dapodik_ready"`
	SectionScores     map[string]bool   `json:"section_scores"`
	ErrorCount        int               `json:"error_count"`
	WarningCount      int               `json:"warning_count"`
	MissingFields     []ValidationIssue `json:"missing_fields"`
}

// BatchValidationSummary aggregates Dapodik readiness across students.
type BatchValidationSummary struct {
	TotalStudents  int                       `json:"total_students"`
	ReadyCount     int                       `json:"ready_count"`
	AverageScore   int                       `json:"average_score"`
	Items          []DapodikValidationReport `json:"items"`
}

// BukuIndukBundle aggregates all Buku Induk sections plus reference dropdowns for UI/Print.
type BukuIndukBundle struct {
	Student         StudentCore             `json:"student"`
	Profile         DapodikProfile          `json:"profile"`
	Guardians       []GuardianLink          `json:"guardians"`
	Siblings        []SiblingSummary        `json:"siblings"`
	Registration    StudentRegistration     `json:"registration"`
	PeriodicRecords []PeriodicRecord        `json:"periodic_records"`
	Welfare         WelfareProgram          `json:"welfare"`
	Validation      DapodikValidationReport `json:"validation"`
	SchoolProfile   *iam.SchoolProfileDTO   `json:"school_profile,omitempty"`
	FeederSchools   []FeederSchool          `json:"feeder_schools,omitempty"`
	AcademicYears   []ReferenceOption       `json:"academic_years,omitempty"`
	Classes         []ReferenceOption       `json:"classes,omitempty"`
	Majors          []ReferenceOption       `json:"majors,omitempty"`
}

// UpdateCoreRequest updates core identity fields in students.
type UpdateCoreRequest struct {
	NIS        string `json:"nis"`
	NISN       string `json:"nisn"`
	NIK        string `json:"nik"`
	RFIDUID    string `json:"rfid_uid"`
	Name       string `json:"name"`
	Nickname   string `json:"nickname"`
	Gender     string `json:"gender"`
	BirthPlace string `json:"birth_place"`
	BirthDate  string `json:"birth_date"`
	Email      string `json:"email"`
	ClassID    *int   `json:"class_id"`
	MajorID    *int   `json:"major_id"`
	Status     string `json:"status"`
}

// UpsertGuardiansRequest saves the ordered parent/guardian list for one student.
type UpsertGuardiansRequest struct {
	Guardians []GuardianLink `json:"guardians"`
}

// CreateFeederSchoolRequest creates a new origin feeder school record.
type CreateFeederSchoolRequest struct {
	NPSN       string `json:"npsn"`
	Name       string `json:"name"`
	SchoolType string `json:"school_type"`
	City       string `json:"city"`
	IsPartner  bool   `json:"is_partner"`
	PICName    string `json:"pic_name"`
	PICPhone   string `json:"pic_phone"`
}

func (g GuardianLink) BirthYearStr() string {
	if g.BirthYear == nil {
		return "-"
	}
	return fmt.Sprintf("%d", *g.BirthYear)
}

func (p PeriodicRecord) HeightStr() string {
	if p.HeightCM == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f", *p.HeightCM)
}

func (p PeriodicRecord) WeightStr() string {
	if p.WeightKG == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f", *p.WeightKG)
}

func (p PeriodicRecord) HeadCircumferenceStr() string {
	if p.HeadCircumferenceCM == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f", *p.HeadCircumferenceCM)
}

func (p PeriodicRecord) DistanceStr() string {
	if p.DistanceToSchoolKM == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *p.DistanceToSchoolKM)
}

func (p PeriodicRecord) TravelTimeStr() string {
	if p.TravelTimeMinutes == nil {
		return "-"
	}
	return fmt.Sprintf("%d", *p.TravelTimeMinutes)
}
