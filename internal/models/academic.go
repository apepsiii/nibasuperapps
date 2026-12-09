package models

// TeacherJournal records the official teaching log for one class meeting.
type TeacherJournal struct {
	ID                 int                `json:"id"`
	AssignmentID       int                `json:"assignment_id"`
	MeetingID          *int               `json:"meeting_id,omitempty"`
	JournalDate        string             `json:"journal_date"`
	MeetingOrder       int                `json:"meeting_order"`
	LessonTopic        string             `json:"lesson_topic"`
	LearningObjectives string             `json:"learning_objectives"`
	TeachingMethod     string             `json:"teaching_method"`
	LearningMedia      string             `json:"learning_media"`
	Activities         string             `json:"activities"`
	Assessment         string             `json:"assessment"`
	StudentIssues      string             `json:"student_issues"`
	FollowUp           string             `json:"follow_up"`
	AttendanceSummary  map[string]int     `json:"attendance_summary"`
	Status             string             `json:"status"`
	RejectionReason    string             `json:"rejection_reason,omitempty"`
	SubmittedAt        string             `json:"submitted_at,omitempty"`
	ApprovedBy         string             `json:"approved_by,omitempty"`
	ApprovedAt         string             `json:"approved_at,omitempty"`
	CreatedAt          string             `json:"created_at"`
	UpdatedAt          string             `json:"updated_at"`
	Assignment         *TeacherAssignment `json:"assignment,omitempty"`
}

// AcademicCalendarEvent represents a published school academic calendar item.
type AcademicCalendarEvent struct {
	ID           int    `json:"id"`
	AcademicYear string `json:"academic_year"`
	Semester     int    `json:"semester"`
	Title        string `json:"title"`
	Category     string `json:"category"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
	Description  string `json:"description"`
	Color        string `json:"color"`
	IsPublished  bool   `json:"is_published"`
	CreatedBy    string `json:"created_by,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// AcademicYear represents a school academic year and semester configuration.
type AcademicYear struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Semester      int    `json:"semester"`
	IsActive      bool   `json:"is_active"`
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	GradingLocked bool   `json:"grading_locked"`
	CreatedAt     string `json:"created_at"`
}

// HomeroomTeacher maps a staff member as homeroom teacher (Wali Kelas) for a class in a period.
type HomeroomTeacher struct {
	ID           int    `json:"id"`
	ClassID      int    `json:"class_id"`
	ClassName    string `json:"class_name,omitempty"`
	StaffID      int    `json:"staff_id"`
	StaffName    string `json:"staff_name,omitempty"`
	StaffNIP     string `json:"staff_nip,omitempty"`
	AcademicYear string `json:"academic_year"`
	Semester     int    `json:"semester"`
	CreatedAt    string `json:"created_at"`
}

// StudentEnrollment tracks a student's historical class placement per academic period.
type StudentEnrollment struct {
	ID           int    `json:"id"`
	StudentID    int    `json:"student_id"`
	StudentNIS   string `json:"student_nis,omitempty"`
	StudentName  string `json:"student_name,omitempty"`
	ClassID      int    `json:"class_id"`
	ClassName    string `json:"class_name,omitempty"`
	AcademicYear string `json:"academic_year"`
	Semester     int    `json:"semester"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
}

// GradingScheme defines component weights (summing to 100) and KKTP for a subject per period.
type GradingScheme struct {
	ID             int     `json:"id"`
	SubjectID      int     `json:"subject_id"`
	SubjectName    string  `json:"subject_name,omitempty"`
	AcademicYear   string  `json:"academic_year"`
	Semester       int     `json:"semester"`
	WeightLMS      int     `json:"weight_lms"`
	WeightPractice int     `json:"weight_practice"`
	WeightSTS      int     `json:"weight_sts"`
	WeightSAS      int     `json:"weight_sas"`
	KKTP           float64 `json:"kktp"`
}

// SubjectGrade stores official Kurikulum Merdeka report grades per student and teaching assignment.
type SubjectGrade struct {
	ID             int     `json:"id"`
	StudentID      int     `json:"student_id"`
	StudentNIS     string  `json:"student_nis,omitempty"`
	StudentName    string  `json:"student_name,omitempty"`
	AssignmentID   int     `json:"assignment_id"`
	LMSScore       float64 `json:"lms_score"`
	PracticeScore  float64 `json:"practice_score"`
	STSScore       float64 `json:"sts_score"`
	SASScore       float64 `json:"sas_score"`
	FinalScore     float64 `json:"final_score"`
	IsOverridden   bool    `json:"is_overridden"`
	CompetencyDesc string  `json:"competency_desc"`
	Status         string  `json:"status"`
	UpdatedAt      string  `json:"updated_at"`
}

// Extracurricular represents a school extracurricular activity.
type Extracurricular struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	CoachStaffID *int   `json:"coach_staff_id,omitempty"`
	CoachName    string `json:"coach_name,omitempty"`
	IsActive     bool   `json:"is_active"`
}

// StudentExtracurricular records a student's extracurricular predicate and description per semester.
type StudentExtracurricular struct {
	ID                int    `json:"id"`
	ExtracurricularID int    `json:"extracurricular_id"`
	Extracurricular   string `json:"extracurricular_name,omitempty"`
	StudentID         int    `json:"student_id"`
	AcademicYear      string `json:"academic_year"`
	Semester          int    `json:"semester"`
	Predicate         string `json:"predicate"`
	Description       string `json:"description"`
}

// P5Project represents a Kurikulum Merdeka P5 / Kokurikuler project.
type P5Project struct {
	ID           int    `json:"id"`
	AcademicYear string `json:"academic_year"`
	Semester     int    `json:"semester"`
	Title        string `json:"title"`
	Theme        string `json:"theme"`
	Dimensions   string `json:"dimensions"`
	Description  string `json:"description"`
}

// P5StudentAssessment records a student's P5 dimension achievement (BB/MB/BSH/SB).
type P5StudentAssessment struct {
	ID              int    `json:"id"`
	ProjectID       int    `json:"project_id"`
	ProjectTitle    string `json:"project_title,omitempty"`
	StudentID       int    `json:"student_id"`
	StudentNIS      string `json:"student_nis,omitempty"`
	StudentName     string `json:"student_name,omitempty"`
	DimensionScores string `json:"dimension_scores"`
	Notes           string `json:"notes"`
}

// ReportCard stores a student's finalized/published semester report card metadata.
type ReportCard struct {
	ID              int    `json:"id"`
	StudentID       int    `json:"student_id"`
	StudentNIS      string `json:"student_nis,omitempty"`
	StudentName     string `json:"student_name,omitempty"`
	ClassID         int    `json:"class_id"`
	ClassName       string `json:"class_name,omitempty"`
	AcademicYear    string `json:"academic_year"`
	Semester        int    `json:"semester"`
	AttSakit        int    `json:"att_sakit"`
	AttIzin         int    `json:"att_izin"`
	AttAlpa         int    `json:"att_alpa"`
	HomeroomNote    string `json:"homeroom_note"`
	PromotionStatus string `json:"promotion_status"`
	Status          string `json:"status"` // draft | finalized | published
	PublishedAt     string `json:"published_at,omitempty"`
}

// PKLIndustry represents an industry partner (DUDI) for student internships.
type PKLIndustry struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	ContactPerson string `json:"contact_person"`
	ContactPhone  string `json:"contact_phone"`
}

// PKLPlacement maps a student to an industry partner and mentor teacher for an academic year.
type PKLPlacement struct {
	ID                  int     `json:"id"`
	StudentID           int     `json:"student_id"`
	StudentNIS          string  `json:"student_nis,omitempty"`
	StudentName         string  `json:"student_name,omitempty"`
	ClassName           string  `json:"class_name,omitempty"`
	IndustryID          int     `json:"industry_id"`
	IndustryName        string  `json:"industry_name,omitempty"`
	IndustrySector      string  `json:"industry_sector,omitempty"`
	City                string  `json:"city,omitempty"`
	MoUNumber           string  `json:"mou_number,omitempty"`
	MentorStaffID       *int    `json:"mentor_staff_id,omitempty"`
	MentorName          string  `json:"mentor_name,omitempty"`
	AcademicYear        string  `json:"academic_year"`
	StartDate           string  `json:"start_date"`
	EndDate             string  `json:"end_date"`
	SKNumber            string  `json:"sk_number,omitempty"`
	DUDIInstructorName  string  `json:"dudi_instructor_name,omitempty"`
	DUDIInstructorPhone string  `json:"dudi_instructor_phone,omitempty"`
	DUDIScore           float64 `json:"dudi_score"`
	SchoolScore         float64 `json:"school_score"`
	FinalScore          float64 `json:"final_score"`
	Predicate           string  `json:"predicate"`
	AttPresentDays      int     `json:"att_present_days"`
	AttSickDays         int     `json:"att_sick_days"`
	AttAbsentDays       int     `json:"att_absent_days"`
	CompetencyDesc      string  `json:"competency_desc,omitempty"`
	ReportSignatory     string  `json:"report_signatory,omitempty"`
	Notes               string  `json:"notes"`
}

// PKLJournal stores a student's daily/weekly internship log entry.
type PKLJournal struct {
	ID          int    `json:"id"`
	PlacementID int    `json:"placement_id"`
	JournalDate string `json:"journal_date"`
	Activity    string `json:"activity"`
	Status      string `json:"status"`
	MentorNote  string `json:"mentor_note"`
}

// FeeType defines a school billing category (SPP, Praktik, Ujian, Gedung, Event).
type FeeType struct {
	ID             int    `json:"id"`
	Code           string `json:"code"`
	Name           string `json:"name"`
	DefaultAmount  int64  `json:"default_amount"`
	IsMonthly      bool   `json:"is_monthly"`
	BillingCycle   string `json:"billing_cycle"` // monthly | semester | annual | event
	AllowPartial   bool   `json:"allow_partial"`
	MinInstallment int64  `json:"min_installment"`
}

// FeeTariff defines per-academic-year and per-grade/major fee amounts.
type FeeTariff struct {
	ID           int    `json:"id"`
	FeeTypeID    int    `json:"fee_type_id"`
	FeeTypeName  string `json:"fee_type_name,omitempty"`
	AcademicYear string `json:"academic_year"`
	GradeLevel   string `json:"grade_level"` // X | XI | XII | ALL
	MajorID      *int   `json:"major_id,omitempty"`
	MajorName    string `json:"major_name,omitempty"`
	Amount       int64  `json:"amount"`
}

// StudentFeeDiscount stores a scholarship or fee reduction template for a student.
type StudentFeeDiscount struct {
	ID            int     `json:"id"`
	StudentID     int     `json:"student_id"`
	StudentName   string  `json:"student_name,omitempty"`
	FeeTypeID     int     `json:"fee_type_id"`
	FeeTypeName   string  `json:"fee_type_name,omitempty"`
	AcademicYear  string  `json:"academic_year"`
	DiscountType  string  `json:"discount_type"` // percent | fixed
	DiscountValue float64 `json:"discount_value"`
	Reason        string  `json:"reason"`
	IsActive      bool    `json:"is_active"`
}

// StudentInvoice represents a billing invoice bound to a student's academic_year and snapshot class_id,
// or pre-conversion PPDB applicant via ppdb_applicant_id.
type StudentInvoice struct {
	ID              int    `json:"id"`
	InvoiceNo       string `json:"invoice_no"`
	StudentID       int    `json:"student_id"`
	PPDBApplicantID *int   `json:"ppdb_applicant_id,omitempty"`
	StudentNIS      string `json:"student_nis,omitempty"`
	StudentName     string `json:"student_name,omitempty"`
	ClassID         int    `json:"class_id"`
	ClassName       string `json:"class_name,omitempty"`
	AcademicYear    string `json:"academic_year"`
	FeeTypeID       int    `json:"fee_type_id"`
	FeeTypeName     string `json:"fee_type_name,omitempty"`
	IsMonthly       bool   `json:"is_monthly"`
	BillingCycle    string `json:"billing_cycle,omitempty"`
	AllowPartial    bool   `json:"allow_partial,omitempty"`
	MinInstallment  int64  `json:"min_installment,omitempty"`
	Period          string `json:"period"`
	GrossAmount     int64  `json:"gross_amount"`
	DiscountAmount  int64  `json:"discount_amount"`
	DiscountReason  string `json:"discount_reason"`
	Amount          int64  `json:"amount"` // net_amount = gross_amount - discount_amount
	PaidAmount      int64  `json:"paid_amount"`
	Status          string `json:"status"` // unpaid | partial | paid
	DueDate         string `json:"due_date"`
}

// PaymentTransaction is the receipt header for 1 or more partial/full invoice payments.
type PaymentTransaction struct {
	ID              int    `json:"id"`
	ReceiptNo       string `json:"receipt_no"`
	StudentID       int    `json:"student_id"`
	PPDBApplicantID *int   `json:"ppdb_applicant_id,omitempty"`
	ShiftID         *int   `json:"shift_id,omitempty"`
	CashierUserID   *int   `json:"cashier_user_id,omitempty"`
	StudentNIS      string `json:"student_nis,omitempty"`
	StudentName     string `json:"student_name,omitempty"`
	ClassName       string `json:"class_name,omitempty"`
	TotalAmount     int64  `json:"total_amount"`
	CashReceived    int64  `json:"cash_received"`
	ChangeAmount    int64  `json:"change_amount"`
	Method          string `json:"method"`
	Note            string `json:"note"`
	RecordedBy      string `json:"recorded_by"`
	PaidAt          string `json:"paid_at"`
	VoidedAt        string `json:"voided_at,omitempty"`
	VoidReason      string `json:"void_reason,omitempty"`
	VoidedBy        string `json:"voided_by,omitempty"`
}

// CashierShift tracks daily cashier drawer open/close reconciliation.
type CashierShift struct {
	ID               int    `json:"id"`
	ShiftNo          string `json:"shift_no"`
	CashierUserID    *int   `json:"cashier_user_id,omitempty"`
	CashierUsername  string `json:"cashier_username"`
	CashierName      string `json:"cashier_name"`
	OpeningCash      int64  `json:"opening_cash"`
	TotalCashIn      int64  `json:"total_cash_in"`
	TotalTransferIn  int64  `json:"total_transfer_in"`
	TotalQRISIn      int64  `json:"total_qris_in"`
	TotalSavingsIn   int64  `json:"total_savings_in"`
	TotalSavingsOut  int64  `json:"total_savings_out"`
	TotalExpenseCash int64  `json:"total_expense_cash"`
	TotalVoidAmount  int64  `json:"total_void_amount"`
	TxCount          int    `json:"tx_count"`
	VoidCount        int    `json:"void_count"`
	ExpectedCash     int64  `json:"expected_cash"`
	ActualCash       int64  `json:"actual_cash"`
	CashVariance     int64  `json:"cash_variance"`
	Status           string `json:"status"` // open | closed
	OpenedAt         string `json:"opened_at"`
	ClosedAt         string `json:"closed_at,omitempty"`
	ClosedBy         string `json:"closed_by,omitempty"`
	Notes            string `json:"notes,omitempty"`
}

// FeePayment records a payment allocation against a StudentInvoice.
type FeePayment struct {
	ID            int    `json:"id"`
	TransactionID int    `json:"transaction_id"`
	InvoiceID     int    `json:"invoice_id"`
	InvoiceNo     string `json:"invoice_no,omitempty"`
	FeeTypeName   string `json:"fee_type_name,omitempty"`
	Period        string `json:"period,omitempty"`
	InstallmentNo int    `json:"installment_no"`
	Amount        int64  `json:"amount"`
	Method        string `json:"method"`
	PaidAt        string `json:"paid_at"`
	RecordedBy    string `json:"recorded_by"`
	ReceiptNo     string `json:"receipt_no"`
	IsVoided      bool   `json:"is_voided"`
}

// StudentSavingsAccount stores a student's current school savings balance.
type StudentSavingsAccount struct {
	StudentID   int    `json:"student_id"`
	StudentNIS  string `json:"student_nis,omitempty"`
	StudentName string `json:"student_name,omitempty"`
	ClassName   string `json:"class_name,omitempty"`
	Balance     int64  `json:"balance"`
	UpdatedAt   string `json:"updated_at"`
}

// StudentSavingsTransaction records a deposit, withdrawal, or invoice deduction on student savings.
type StudentSavingsTransaction struct {
	ID           int    `json:"id"`
	TxNo         string `json:"tx_no"`
	StudentID    int    `json:"student_id"`
	TxType       string `json:"tx_type"` // deposit | withdraw | pay_invoice
	Amount       int64  `json:"amount"`
	BalanceAfter int64  `json:"balance_after"`
	Note         string `json:"note"`
	RecordedBy   string `json:"recorded_by"`
	CreatedAt    string `json:"created_at"`
}

// FinanceJournalEntry represents an immutable double-entry accounting ledger line.
type FinanceJournalEntry struct {
	ID          int    `json:"id"`
	TxRef       string `json:"tx_ref"`
	EntryDate   string `json:"entry_date"`
	AccountCode string `json:"account_code"`
	AccountName string `json:"account_name"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
	Description string `json:"description"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
}

// FinanceExpense represents a school operational or activity cash outflow.
type FinanceExpense struct {
	ID          int    `json:"id"`
	ExpenseNo   string `json:"expense_no"`
	Category    string `json:"category"`
	AccountCode string `json:"account_code"`
	Department  string `json:"department"`
	Amount      int64  `json:"amount"`
	Method      string `json:"method"`
	Description string `json:"description"`
	ExpenseDate string `json:"expense_date"`
	RecordedBy  string `json:"recorded_by"`
	CreatedAt   string `json:"created_at"`
}

// PPDBPeriod represents an admissions registration wave.
type PPDBPeriod struct {
	ID           int    `json:"id"`
	AcademicYear string `json:"academic_year"`
	Title        string `json:"title"`
	IsActive     bool   `json:"is_active"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
}

// PPDBApplicant stores a prospective student's PPDB application.
type PPDBApplicant struct {
	ID                 int    `json:"id"`
	PeriodID           int    `json:"period_id"`
	RegNumber          string `json:"reg_number"`
	Name               string `json:"name"`
	NISN               string `json:"nisn"`
	Phone              string `json:"phone"`
	OriginSchool       string `json:"origin_school"`
	MajorID            int    `json:"major_id"`
	MajorName          string `json:"major_name,omitempty"`
	AttachmentURL      string `json:"attachment_url"`
	Status             string `json:"status"` // pending | verified | accepted | rejected
	ConvertedStudentID *int   `json:"converted_student_id,omitempty"`
	CreatedAt          string `json:"created_at"`
}

// ExamPeriod defines an exam session and its eligibility gate thresholds.
type ExamPeriod struct {
	ID                     int     `json:"id"`
	AcademicYear           string  `json:"academic_year"`
	Semester               int     `json:"semester"`
	Title                  string  `json:"title"`
	ExamType               string  `json:"exam_type"` // STS | SAS | US
	StartDate              string  `json:"start_date"`
	EndDate                string  `json:"end_date"`
	IsActive               bool    `json:"is_active"`
	RequireFinanceClear    bool    `json:"require_finance_clear"`
	MaxUnpaidAmount        int64   `json:"max_unpaid_amount"`
	RequireGradeClear      bool    `json:"require_grade_clear"`
	MinTaskCompletionPct   float64 `json:"min_task_completion_pct"`
}

// ExamCard stores a student's participant number, room/seat assignment, and QR verification token.
type ExamCard struct {
	ID                int    `json:"id"`
	ExamPeriodID      int    `json:"exam_period_id"`
	StudentID         int    `json:"student_id"`
	ParticipantNumber string `json:"participant_number"`
	RoomName          string `json:"room_name"`
	SeatNumber        string `json:"seat_number"`
	QRToken           string `json:"qr_token"`
	IssuedAt          string `json:"issued_at"`
}

// ExamCardOverride stores an administrative dispensation bypassing finance or grade gates.
type ExamCardOverride struct {
	ID            int    `json:"id"`
	ExamPeriodID  int    `json:"exam_period_id"`
	StudentID     int    `json:"student_id"`
	BypassFinance bool   `json:"bypass_finance"`
	BypassGrades  bool   `json:"bypass_grades"`
	Reason        string `json:"reason"`
	ApprovedBy    string `json:"approved_by"`
	ExpiresAt     string `json:"expires_at"`
}

// ExamEligibilityResult summarizes whether a student may print their exam card and why.
type ExamEligibilityResult struct {
	Eligible          bool       `json:"eligible"`
	FinanceOK         bool       `json:"finance_ok"`
	UnpaidAmount      int64      `json:"unpaid_amount"`
	GradesOK          bool       `json:"grades_ok"`
	TaskCompletionPct float64    `json:"task_completion_pct"`
	MissingTasks      int        `json:"missing_tasks"`
	HasOverride       bool       `json:"has_override"`
	OverrideReason    string     `json:"override_reason,omitempty"`
	ExamPeriod        ExamPeriod `json:"exam_period"`
	Card              *ExamCard  `json:"card,omitempty"`
}
