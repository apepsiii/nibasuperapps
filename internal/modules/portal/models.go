package portal

import "errors"

const ParentSessionCookie = "parent_session"

var (
	ErrValidation   = errors.New("validasi portal orang tua gagal")
	ErrUnauthorized = errors.New("sesi atau kredensial orang tua tidak valid")
	ErrForbidden    = errors.New("akses data anak ditolak")
	ErrNotFound     = errors.New("data tidak ditemukan")
	ErrConflict     = errors.New("konflik jadwal atau data sudah terisi")
)

type ParentSession struct {
	Token       string `json:"-"`
	GuardianID  int    `json:"guardian_id"`
	ParentPhone string `json:"parent_phone"`
	ParentName  string `json:"parent_name"`
	StudentID   int    `json:"student_id"`
}

type ParentLoginRequest struct {
	Phone string `json:"phone"`
	PIN   string `json:"pin"`
}

type ChangePINRequest struct {
	CurrentPIN string `json:"current_pin"`
	NewPIN     string `json:"new_pin"`
}

type ChildSummary struct {
	ID         int    `json:"id"`
	NIS        string `json:"nis"`
	Name       string `json:"name"`
	ClassID    int    `json:"class_id"`
	ClassName  string `json:"class_name"`
	GradeLevel string `json:"grade_level"`
	MajorName  string `json:"major_name"`
	Photo      string `json:"photo"`
}

type ChildAttendanceStat struct {
	Present30d    int `json:"present_30d"`
	Late30d       int `json:"late_30d"`
	Permission30d int `json:"permission_30d"`
	Alpha30d      int `json:"alpha_30d"`
}

type ChildAttendanceLog struct {
	Date      string `json:"date"`
	Timestamp string `json:"timestamp"`
	Method    string `json:"method"`
	Status    string `json:"status"`
}

type ChildInvoiceItem struct {
	ID             int    `json:"id"`
	InvoiceNo      string `json:"invoice_no"`
	FeeTypeName    string `json:"fee_type_name"`
	AcademicYear   string `json:"academic_year"`
	Period         string `json:"period"`
	DueDate        string `json:"due_date"`
	Amount         int64  `json:"amount"`
	PaidAmount     int64  `json:"paid_amount"`
	DiscountAmount int64  `json:"discount_amount"`
	Remaining      int64  `json:"remaining"`
	Status         string `json:"status"`
}

type ChildReportCardItem struct {
	ID              int    `json:"id"`
	AcademicYear    string `json:"academic_year"`
	Semester        int    `json:"semester"`
	ClassName       string `json:"class_name"`
	AttSakit        int    `json:"att_sakit"`
	AttIzin         int    `json:"att_izin"`
	AttAlpa         int    `json:"att_alpa"`
	HomeroomNote    string `json:"homeroom_note"`
	PromotionStatus string `json:"promotion_status"`
	PublishedAt     string `json:"published_at"`
}

type ChildTahfidzItem struct {
	SurahName    string `json:"surah_name"`
	AyahStart    int    `json:"ayah_start"`
	AyahEnd      int    `json:"ayah_end"`
	LogType      string `json:"log_type"`
	QualityGrade string `json:"quality_grade"`
	RecordedDate string `json:"recorded_date"`
}

type ParentInboxItem struct {
	CampaignID int    `json:"campaign_id"`
	Title      string `json:"title"`
	Channel    string `json:"channel"`
	Status     string `json:"status"`
	SentAt     string `json:"sent_at"`
}

type ParentOverviewDTO struct {
	GuardianID      int                   `json:"guardian_id"`
	ParentName      string                `json:"parent_name"`
	ParentPhone     string                `json:"parent_phone"`
	ActiveStudentID int                   `json:"active_student_id"`
	ActiveChild     *ChildSummary         `json:"active_child"`
	Children        []ChildSummary        `json:"children"`
	AttendanceStats ChildAttendanceStat   `json:"attendance_stats"`
	AttendanceLogs  []ChildAttendanceLog  `json:"attendance_logs"`
	Invoices        []ChildInvoiceItem    `json:"invoices"`
	UnpaidTotal     int64                 `json:"unpaid_total"`
	ReportCards     []ChildReportCardItem `json:"report_cards"`
	TahfidzLogs     []ChildTahfidzItem    `json:"tahfidz_logs"`
	Inbox           []ParentInboxItem     `json:"inbox"`
}

type BookingEvent struct {
	ID                  int    `json:"id"`
	AcademicYearID      int    `json:"academic_year_id"`
	AcademicYearName    string `json:"academic_year_name,omitempty"`
	Title               string `json:"title"`
	EventDate           string `json:"event_date"`
	SlotDurationMinutes int    `json:"slot_duration_minutes"`
	IsPublished         bool   `json:"is_published"`
	TotalSlots          int    `json:"total_slots"`
	AvailableSlots      int    `json:"available_slots"`
	BookedSlots         int    `json:"booked_slots"`
}

type CreateBookingEventRequest struct {
	AcademicYearID      int    `json:"academic_year_id"`
	Title               string `json:"title"`
	EventDate           string `json:"event_date"`
	SlotDurationMinutes int    `json:"slot_duration_minutes"`
	IsPublished         *bool  `json:"is_published"`
}

type BookingSlot struct {
	ID           int    `json:"id"`
	EventID      int    `json:"event_id"`
	EventTitle   string `json:"event_title,omitempty"`
	EventDate    string `json:"event_date,omitempty"`
	StaffID      int    `json:"staff_id"`
	StaffName    string `json:"staff_name,omitempty"`
	ClassID      *int   `json:"class_id,omitempty"`
	ClassName    string `json:"class_name,omitempty"`
	StartTime    string `json:"start_time"`
	EndTime      string `json:"end_time"`
	GuardianID   *int   `json:"guardian_id,omitempty"`
	GuardianName string `json:"guardian_name,omitempty"`
	StudentID    *int   `json:"student_id,omitempty"`
	StudentName  string `json:"student_name,omitempty"`
	Status       string `json:"status"`
	Notes        string `json:"notes,omitempty"`
	BookedAt     string `json:"booked_at,omitempty"`
	IsMine       bool   `json:"is_mine,omitempty"`
}

type GenerateSlotsRequest struct {
	StaffID         int    `json:"staff_id"`
	ClassID         *int   `json:"class_id"`
	StartTime       string `json:"start_time"` // HH:MM
	EndTime         string `json:"end_time"`   // HH:MM
	DurationMinutes int    `json:"duration_minutes,omitempty"`
}

type BookSlotRequest struct {
	StudentID int    `json:"student_id"`
	Notes     string `json:"notes"`
}

type BroadcastAudienceFilter struct {
	TargetGroup string `json:"target_group"` // guardians | students | staff
	ClassID     int    `json:"class_id,omitempty"`
	MajorID     int    `json:"major_id,omitempty"`
	ArrearsOnly bool   `json:"arrears_only,omitempty"`
	CohortCode  string `json:"cohort_code,omitempty"`
}

type CreateBroadcastRequest struct {
	Title           string                  `json:"title"`
	Channel         string                  `json:"channel"` // whatsapp | email | portal
	AudienceFilter  BroadcastAudienceFilter `json:"audience_filter"`
	MessageTemplate string                  `json:"message_template"`
}

type BroadcastTarget struct {
	RecipientType string `json:"recipient_type"` // guardian | student | staff
	RecipientID   int    `json:"recipient_id"`
	Name          string `json:"name"`
	TargetAddress string `json:"target_address"`
	StudentName   string `json:"student_name,omitempty"`
	ClassName     string `json:"class_name,omitempty"`
	UnpaidTotal   int64  `json:"unpaid_total,omitempty"`
}

type BroadcastPreviewResponse struct {
	TotalTargets int               `json:"total_targets"`
	Samples      []BroadcastTarget `json:"samples"`
}

type BroadcastCampaign struct {
	ID              int    `json:"id"`
	Title           string `json:"title"`
	Channel         string `json:"channel"`
	AudienceFilter  string `json:"audience_filter_json"`
	MessageTemplate string `json:"message_template"`
	TotalTargets    int    `json:"total_targets"`
	SentCount       int    `json:"sent_count"`
	Status          string `json:"status"`
	CreatedByUserID int    `json:"created_by_user_id"`
	CreatedByName   string `json:"created_by_name,omitempty"`
	CreatedAt       string `json:"created_at"`
}

type BroadcastRecipient struct {
	ID            int    `json:"id"`
	CampaignID    int    `json:"campaign_id"`
	RecipientType string `json:"recipient_type"`
	RecipientID   int    `json:"recipient_id"`
	TargetAddress string `json:"target_address"`
	Status        string `json:"status"`
	ErrorMessage  string `json:"error_message,omitempty"`
	SentAt        string `json:"sent_at,omitempty"`
}

type BroadcastDetailResponse struct {
	Campaign   BroadcastCampaign                   `json:"campaign"`
	Recipients []BroadcastRecipient                `json:"recipients"`
}

type ReferenceOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Code string `json:"code,omitempty"`
}

type PortalReferencesDTO struct {
	AcademicYears []ReferenceOption `json:"academic_years"`
	Classes       []ReferenceOption `json:"classes"`
	Majors        []ReferenceOption `json:"majors"`
	Staff         []ReferenceOption `json:"staff"`
	Cohorts       []ReferenceOption `json:"cohorts"`
}
