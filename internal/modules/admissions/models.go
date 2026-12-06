package admissions

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrValidation = errors.New("validasi data PPDB gagal")
	ErrNotFound   = errors.New("data PPDB tidak ditemukan")
	ErrConflict   = errors.New("konflik status atau kuota PPDB")
	ErrForbidden  = errors.New("akses ditolak")
)

const (
	StageEnquiry    = "enquiry"
	StageRegistered = "registered"
	StageTested     = "tested"
	StageAccepted   = "accepted"
	StagePaidRereg  = "paid_rereg"
	StageEnrolled   = "enrolled"
	StageRejected   = "rejected"
)

const DefaultSiblingDiscountPct = 10

const (
	MaxPPDBDocBytes = 5 * 1024 * 1024 // 5 MB
)

var AllowedPPDBStages = map[string]bool{
	StageEnquiry:    true,
	StageRegistered: true,
	StageTested:     true,
	StageAccepted:   true,
	StagePaidRereg:  true,
	StageEnrolled:   true,
	StageRejected:   true,
}

var AllowedPPDBDocTypes = map[string]bool{
	"kk":          true,
	"akta_lahir":  true,
	"ijazah_skl":  true,
	"rapor_smp":   true,
	"pas_foto":    true,
	"kip_pkh":     true,
	"bukti_bayar": true,
	"lainnya":     true,
}

var AllowedPPDBDocExts = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".pdf":  "application/pdf",
}

// PeriodDTO represents a PPDB admissions period.
type PeriodDTO struct {
	ID           int    `json:"id"`
	AcademicYear string `json:"academic_year"`
	Title        string `json:"title"`
	IsActive     bool   `json:"is_active"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
}

// QuotaDTO represents configured capacity and real-time occupancy per period, major, and wave.
type QuotaDTO struct {
	PeriodID                 int    `json:"period_id"`
	PeriodTitle              string `json:"period_title"`
	AcademicYear             string `json:"academic_year"`
	MajorID                  int    `json:"major_id"`
	MajorName                string `json:"major_name"`
	MajorCode                string `json:"major_code"`
	WaveNumber               int    `json:"wave_number"`
	Quota                    int    `json:"quota"`
	TotalApplicants          int    `json:"total_applicants"`
	AcceptedCount            int    `json:"accepted_count"`
	EnrolledCount            int    `json:"enrolled_count"`
	RemainingQuota           int    `json:"remaining_quota"`
	RegistrationFeeTypeID    *int   `json:"registration_fee_type_id,omitempty"`
	RegistrationFeeName      string `json:"registration_fee_name,omitempty"`
	RegistrationFeeAmount    int64  `json:"registration_fee_amount"`
	ReregistrationFeeTypeID  *int   `json:"reregistration_fee_type_id,omitempty"`
	ReregistrationFeeName    string `json:"reregistration_fee_name,omitempty"`
	ReregistrationFeeAmount  int64  `json:"reregistration_fee_amount"`
}

// UpsertQuotaRequest configures major quota and optional auto-billing fee types per wave.
type UpsertQuotaRequest struct {
	PeriodID                int  `json:"period_id"`
	MajorID                 int  `json:"major_id"`
	WaveNumber              int  `json:"wave_number"`
	Quota                   int  `json:"quota"`
	RegistrationFeeTypeID   *int `json:"registration_fee_type_id"`
	ReregistrationFeeTypeID *int `json:"reregistration_fee_type_id"`
}

// DocumentDTO stores a single PPDB uploaded verification document.
type DocumentDTO struct {
	ID                 int    `json:"id"`
	ApplicantID        int    `json:"applicant_id"`
	DocType            string `json:"doc_type"`
	FileURL            string `json:"file_url"`
	FileKey            string `json:"file_key,omitempty"`
	VerificationStatus string `json:"verification_status"`
	RejectionNote      string `json:"rejection_note,omitempty"`
	VerifiedByUserID   *int   `json:"verified_by_user_id,omitempty"`
	VerifiedAt         string `json:"verified_at,omitempty"`
	CreatedAt          string `json:"created_at"`
}

// ApplicantInvoiceDTO represents a BIGINT Rupiah invoice bound to an applicant (and later linked to student).
type ApplicantInvoiceDTO struct {
	ID             int64  `json:"id"`
	InvoiceNo      string `json:"invoice_no"`
	StudentID      *int   `json:"student_id,omitempty"`
	PPDBApplicantID *int  `json:"ppdb_applicant_id,omitempty"`
	AcademicYear   string `json:"academic_year"`
	FeeTypeID      int    `json:"fee_type_id"`
	FeeTypeName    string `json:"fee_type_name"`
	Period         string `json:"period"`
	GrossAmount    int64  `json:"gross_amount"`
	DiscountAmount int64  `json:"discount_amount"`
	DiscountReason string `json:"discount_reason"`
	Amount         int64  `json:"amount"`
	PaidAmount     int64  `json:"paid_amount"`
	Status         string `json:"status"`
	DueDate        string `json:"due_date"`
}

// SiblingMatchDTO holds auto-detected or explicit active sibling information for discounts.
type SiblingMatchDTO struct {
	StudentID   int    `json:"student_id"`
	NIS         string `json:"nis"`
	Name        string `json:"name"`
	ClassName   string `json:"class_name"`
	GuardianID  int    `json:"guardian_id,omitempty"`
	GuardianName string `json:"guardian_name,omitempty"`
	MatchSource string `json:"match_source"`
}

// ApplicantDTO is the rich V2 applicant record (backward-compatible with legacy PPDB fields).
type ApplicantDTO struct {
	ID                   int                  `json:"id"`
	PeriodID             int                  `json:"period_id"`
	AcademicYear         string               `json:"academic_year,omitempty"`
	PeriodTitle          string               `json:"period_title,omitempty"`
	RegNumber            string               `json:"reg_number"`
	Name                 string               `json:"name"`
	NISN                 string               `json:"nisn"`
	Phone                string               `json:"phone"`
	OriginSchool         string               `json:"origin_school"`
	FeederSchoolID       *int                 `json:"feeder_school_id,omitempty"`
	MajorID              int                  `json:"major_id"`
	MajorName            string               `json:"major_name,omitempty"`
	AttachmentURL        string               `json:"attachment_url"`
	Status               string               `json:"status"`
	Stage                string               `json:"stage"`
	WaveNumber           int                  `json:"wave_number"`
	GuardianName         string               `json:"guardian_name"`
	GuardianPhone        string               `json:"guardian_phone"`
	MedicalAllergies     string               `json:"medical_allergies"`
	HasSiblingStudentID  *int                 `json:"has_sibling_student_id,omitempty"`
	SiblingStudentName   string               `json:"sibling_student_name,omitempty"`
	ReferrerLabel        string               `json:"referrer_label"`
	TestSchedule         string               `json:"test_schedule,omitempty"`
	TestScore            float64              `json:"test_score"`
	OfferLetterNo        string               `json:"offer_letter_no,omitempty"`
	ConvertedStudentID   *int                 `json:"converted_student_id,omitempty"`
	CreatedAt            string               `json:"created_at"`
	DocumentCount        int                  `json:"document_count"`
	ValidDocumentCount   int                  `json:"valid_document_count"`
	TotalBilled          int64                `json:"total_billed"`
	TotalPaid            int64                `json:"total_paid"`
	Documents            []DocumentDTO        `json:"documents,omitempty"`
	Invoices             []ApplicantInvoiceDTO `json:"invoices,omitempty"`
	DetectedSibling      *SiblingMatchDTO     `json:"detected_sibling,omitempty"`
}

// PublicRegisterRequest accepts both minimal v1 fields and rich v2 onboarding fields.
type PublicRegisterRequest struct {
	PeriodID            int    `json:"period_id"`
	WaveNumber          int    `json:"wave_number"`
	Name                string `json:"name"`
	NISN                string `json:"nisn"`
	Phone               string `json:"phone"`
	OriginSchool        string `json:"origin_school"`
	FeederSchoolID      *int   `json:"feeder_school_id"`
	MajorID             int    `json:"major_id"`
	AttachmentURL       string `json:"attachment_url"`
	GuardianName        string `json:"guardian_name"`
	GuardianPhone       string `json:"guardian_phone"`
	MedicalAllergies    string `json:"medical_allergies"`
	HasSiblingStudentID *int   `json:"has_sibling_student_id"`
	ReferrerLabel       string `json:"referrer_label"`
	PrivacyConsent      *bool  `json:"privacy_consent"`
}

// AdvanceStageRequest transitions an applicant across the PPDB pipeline.
type AdvanceStageRequest struct {
	Stage                string   `json:"stage"`
	TestSchedule         string   `json:"test_schedule"`
	TestScore            *float64 `json:"test_score"`
	IssueOfferLetter     *bool    `json:"issue_offer_letter"`
	AutoBill             *bool    `json:"auto_bill"`
	FeeTypeID            int      `json:"fee_type_id"`
	DueDate              string   `json:"due_date"`
	SiblingStudentID     *int     `json:"sibling_student_id"`
	SiblingDiscountPct   *int     `json:"sibling_discount_pct"`
	SiblingDiscountAmt   *int64   `json:"sibling_discount_amount"`
	SendWA               *bool    `json:"send_wa"`
}

// GenerateInvoiceRequest manually triggers an idempotent PPDB invoice for an applicant.
type GenerateInvoiceRequest struct {
	FeeTypeID          int    `json:"fee_type_id"`
	PeriodLabel        string `json:"period"`
	DueDate            string `json:"due_date"`
	Amount             int64  `json:"amount"`
	SiblingStudentID   *int   `json:"sibling_student_id"`
	SiblingDiscountPct *int   `json:"sibling_discount_pct"`
	SiblingDiscountAmt *int64 `json:"sibling_discount_amount"`
	DiscountReason     string `json:"discount_reason"`
}

// VerifyDocumentRequest updates verification_status on ppdb_documents.
type VerifyDocumentRequest struct {
	VerificationStatus string `json:"verification_status"`
	RejectionNote      string `json:"rejection_note"`
}

// ConvertApplicantRequest converts an accepted/paid applicant into Buku Induk Dapodik + student enrollment.
type ConvertApplicantRequest struct {
	ClassID                int    `json:"class_id"`
	NIS                    string `json:"nis"`
	Gender                 string `json:"gender"`
	BirthPlace             string `json:"birth_place"`
	BirthDate              string `json:"birth_date"`
	AcademicYear           string `json:"academic_year"`
	Semester               int    `json:"semester"`
	EnrollmentPathway      string `json:"enrollment_pathway"`
	EnrolledDate           string `json:"enrolled_date"`
	GuardianNIK            string `json:"guardian_nik"`
	GuardianRelation       string `json:"guardian_relation"`
	NoKK                   string `json:"no_kk"`
	HasKIP                 bool   `json:"has_kip"`
	KIPNumber              string `json:"kip_number"`
	CohortCode             string `json:"cohort_code"`
	RegisterSiblingDiscFee int    `json:"register_sibling_discount_fee_type_id"`
	RegisterSiblingDiscPct int    `json:"register_sibling_discount_pct"`
	CreateSavingsAccount   *bool  `json:"create_savings_account"`
}

// OverviewDTO summarizes admissions occupancy and billing.
type OverviewDTO struct {
	ActivePeriod       *PeriodDTO       `json:"active_period"`
	TotalApplicants    int              `json:"total_applicants"`
	StageCounts        map[string]int   `json:"stage_counts"`
	TotalBilled        int64            `json:"total_billed"`
	TotalPaid          int64            `json:"total_paid"`
	Quotas             []QuotaDTO       `json:"quotas"`
}

// ReferenceOption is a lightweight dropdown item for the PPDB UI.
type ReferenceOption struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Extra  string `json:"extra,omitempty"`
	Amount int64  `json:"amount,omitempty"`
}

// OfferLetterViewData renders the printable A4 PPDB offer letter template.
type OfferLetterViewData struct {
	Applicant     ApplicantDTO
	SchoolName    string
	SchoolAddress string
	SchoolPhone   string
	AcademicYear  string
	IssuedDate    string
	TotalNet      int64
	TotalDiscount int64
}

func legacyStatusForStage(stage string) string {
	switch stage {
	case StageEnquiry, StageRegistered:
		return "pending"
	case StageTested:
		return "verified"
	case StageAccepted, StagePaidRereg, StageEnrolled:
		return "accepted"
	case StageRejected:
		return "rejected"
	default:
		return "pending"
	}
}

func stageForLegacyStatus(status string, convertedID *int) string {
	if convertedID != nil && *convertedID > 0 {
		return StageEnrolled
	}
	switch status {
	case "verified":
		return StageTested
	case "accepted":
		return StageAccepted
	case "rejected":
		return StageRejected
	default:
		return StageRegistered
	}
}

// parseDateInput validates YYYY-MM-DD and returns cleaned string.
func parseDateInput(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if _, err := time.Parse("2006-01-02", raw); err != nil {
		return "", false
	}
	return raw, true
}
