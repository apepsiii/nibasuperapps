package central

// PermScope expresses server-side RBAC visibility flags evaluated before running BI queries.
type PermScope struct {
	Academic   bool `json:"academic"`
	Attendance bool `json:"attendance"`
	Pastoral   bool `json:"pastoral"`
	Finance    bool `json:"finance"`
	Sarpras    bool `json:"sarpras"`
	PPDB       bool `json:"ppdb"`
	Alumni     bool `json:"alumni"`
	Wellbeing  bool `json:"wellbeing"`
	Medical    bool `json:"medical"`
}

// AcademicKPI aggregates academic performance & PKL participation.
type AcademicKPI struct {
	ActiveStudents     int     `json:"active_students"`
	AverageSubjectScore float64 `json:"average_subject_score"`
	GradedEntries      int     `json:"graded_entries"`
	ActivePKLStudents  int     `json:"active_pkl_students"`
}

// AttendanceKPI aggregates 30-day student & staff attendance health.
type AttendanceKPI struct {
	WindowStartDate      string  `json:"window_start_date"`
	WindowEndDate        string  `json:"window_end_date"`
	TotalStudentLogs30d  int     `json:"total_student_logs_30d"`
	PresentOrLate30d     int     `json:"present_or_late_30d"`
	UnexplainedAbsent30d int     `json:"unexplained_absent_30d"`
	AttendanceRate30d    float64 `json:"attendance_rate_30d"`
}

// PastoralKPI aggregates behavior points.
type PastoralKPI struct {
	AchievementEntries int `json:"achievement_entries"`
	ViolationEntries   int `json:"violation_entries"`
	TotalViolationPts  int `json:"total_violation_points"`
}

// FinanceKPI aggregates BIGINT Rupiah tuition receivables, collections, savings, and expenses.
type FinanceKPI struct {
	UnpaidInvoicesAmount  int64 `json:"unpaid_invoices_amount"`
	UnpaidInvoiceCount    int   `json:"unpaid_invoice_count"`
	CollectedAmount30d    int64 `json:"collected_amount_30d"`
	TotalStudentSavings   int64 `json:"total_student_savings"`
	TotalExpensesAmount   int64 `json:"total_expenses_amount"`
	DepartmentBudgetLimit int64 `json:"department_budget_limit"`
}

// SarprasKPI aggregates BIGINT Rupiah asset valuation and maintenance tickets.
type SarprasKPI struct {
	TotalAssets          int   `json:"total_assets"`
	TotalAssetValue      int64 `json:"total_asset_value"`
	OpenMaintenanceCount int   `json:"open_maintenance_count"`
}

// PPDBKPI aggregates registration funnel counts.
type PPDBKPI struct {
	TotalApplicants int `json:"total_applicants"`
	AcceptedCount   int `json:"accepted_count"`
	PaidReregCount  int `json:"paid_rereg_count"`
	EnrolledCount   int `json:"enrolled_count"`
}

// AlumniKPI aggregates tracer study employment metrics.
type AlumniKPI struct {
	TotalAlumni      int     `json:"total_alumni"`
	WorkingCount     int     `json:"working_count"`
	StudyingCount    int     `json:"studying_count"`
	EntrepreneurCnt  int     `json:"entrepreneur_count"`
	RelevancePercent float64 `json:"relevance_percent"`
}

// WellbeingKPI aggregates sensitive BK case counts (STRICTLY projected away unless Wellbeing=true).
type WellbeingKPI struct {
	OpenCasesCount       int `json:"open_cases_count"`
	MonitoringCasesCount int `json:"monitoring_cases_count"`
}

// MedicalKPI aggregates UKS visit metrics (STRICTLY projected away unless Medical=true).
type MedicalKPI struct {
	UKSVisits30d int `json:"uks_visits_30d"`
}

// RiskSummary aggregates counts per risk tier for the latest snapshot date.
type RiskSummary struct {
	LatestSnapshotDate string `json:"latest_snapshot_date"`
	LowCount           int    `json:"low_count"`
	MediumCount        int    `json:"medium_count"`
	HighCount          int    `json:"high_count"`
	CriticalCount      int    `json:"critical_count"`
}

// CentralKPIReport is the RBAC-projected cross-module executive summary.
type CentralKPIReport struct {
	AcademicYearName string         `json:"academic_year_name"`
	Semester         int            `json:"semester"`
	Scope            PermScope      `json:"scope"`
	RiskSummary      RiskSummary    `json:"risk_summary"`
	Academic         *AcademicKPI   `json:"academic,omitempty"`
	Attendance       *AttendanceKPI `json:"attendance,omitempty"`
	Pastoral         *PastoralKPI   `json:"pastoral,omitempty"`
	Finance          *FinanceKPI    `json:"finance,omitempty"`
	Sarpras          *SarprasKPI    `json:"sarpras,omitempty"`
	PPDB             *PPDBKPI       `json:"ppdb,omitempty"`
	Alumni           *AlumniKPI     `json:"alumni,omitempty"`
	Wellbeing        *WellbeingKPI  `json:"wellbeing,omitempty"`
	Medical          *MedicalKPI    `json:"medical,omitempty"`
}

// StudentRiskSnapshot represents one row of analytics_student_risk_snapshots (RBAC projected).
type StudentRiskSnapshot struct {
	ID                      int64   `json:"id"`
	SnapshotDate            string  `json:"snapshot_date"`
	AcademicYearID          int     `json:"academic_year_id"`
	StudentID               int     `json:"student_id"`
	StudentNIS              string  `json:"student_nis"`
	StudentName             string  `json:"student_name"`
	ClassName               string  `json:"class_name"`
	AttendanceRate30d       float64 `json:"attendance_rate_30d"`
	UnexplainedAbsenceCount int     `json:"unexplained_absence_count"`
	BelowKKTPSubjectCount   int     `json:"below_kktp_subject_count"`
	MissingLMSTaskCount     int     `json:"missing_lms_task_count"`
	ViolationPointsSem      int     `json:"violation_points_sem"`
	HasActiveWellbeingCase  *bool   `json:"has_active_wellbeing_case,omitempty"`
	UnpaidInvoiceAmount     *int64  `json:"unpaid_invoice_amount,omitempty"`
	RiskScore               float64 `json:"risk_score"`
	RiskLevel               string  `json:"risk_level"`
}

// AIAskRequest is the question payload for NIBA Central AI Q&A Analyst.
type AIAskRequest struct {
	Question string `json:"question"`
}

// AIAskResponse returns RBAC-filtered analytics citations and the generated answer.
type AIAskResponse struct {
	Question       string         `json:"question"`
	MatchedViews   []string       `json:"matched_views"`
	BlockedDomains []string       `json:"blocked_domains"`
	UsedExternalAI bool           `json:"used_external_ai"`
	Model          string         `json:"model,omitempty"`
	Answer         string         `json:"answer"`
	SummaryData    map[string]any `json:"summary_data"`
}
