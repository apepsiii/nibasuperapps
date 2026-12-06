package students

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Profile360Permissions represents server-evaluated RBAC flags for Student Profile 360°.
type Profile360Permissions struct {
	CanViewBukuInduk       bool `json:"can_view_buku_induk"`
	CanEditBukuInduk       bool `json:"can_edit_buku_induk"`
	CanPrintBukuInduk      bool `json:"can_print_buku_induk"`
	CanViewAttendance      bool `json:"can_view_attendance"`
	CanViewAcademic        bool `json:"can_view_academic"`
	CanViewPastoral        bool `json:"can_view_pastoral"`
	CanResetPoints         bool `json:"can_reset_points"`
	CanViewFinance         bool `json:"can_view_finance"`
	CanViewWellbeing       bool `json:"can_view_wellbeing"`
	CanViewMedical         bool `json:"can_view_medical"`
	CanViewExemptions      bool `json:"can_view_exemptions"`
	CanViewDisciplinary    bool `json:"can_view_disciplinary"`
	CanViewRegisters       bool `json:"can_view_registers"`
	CanViewExtracurricular bool `json:"can_view_extracurricular"`
	CanViewTahfidz         bool `json:"can_view_tahfidz"`
}

type Attendance360 struct {
	AttendanceRate  float64 `json:"attendance_rate"`
	WorkingDays     int     `json:"working_days"`
	PresentDays     int     `json:"present_days"`
	LateDays        int     `json:"late_days"`
	PermissionDays  int     `json:"permission_days"`
	SickDays        int     `json:"sick_days"`
	AlphaDays       int     `json:"alpha_days"`
	TotalAbsentDays int     `json:"total_absent_days"`
	PrayerLogs7Days int     `json:"prayer_logs_7_days"`
}

type Academic360 struct {
	AverageFinalScore   float64 `json:"average_final_score"`
	GradedSubjectsCount int     `json:"graded_subjects_count"`
	SubmittedTasksCount int     `json:"submitted_tasks_count"`
	PKLIndustryName     string  `json:"pkl_industry_name,omitempty"`
	PKLPredicate        string  `json:"pkl_predicate,omitempty"`
}

type Pastoral360 struct {
	TotalPoints       int `json:"total_points"`
	AchievementPoints int `json:"achievement_points"`
	ViolationPoints   int `json:"violation_points"`
	EnglishXP         int `json:"english_xp"`
}

type FinanceInvoiceItem360 struct {
	ID           int64  `json:"id"`
	InvoiceNo    string `json:"invoice_no"`
	FeeTypeName  string `json:"fee_type_name"`
	Period       string `json:"period"`
	AcademicYear string `json:"academic_year"`
	Amount       int64  `json:"amount"`
	PaidAmount   int64  `json:"paid_amount"`
	Status       string `json:"status"`
	DueDate      string `json:"due_date"`
}

type FinancePaymentItem360 struct {
	ID          int64  `json:"id"`
	ReceiptNo   string `json:"receipt_no"`
	TotalAmount int64  `json:"total_amount"`
	Method      string `json:"method"`
	PaidAt      string `json:"paid_at"`
}

type Finance360 struct {
	TotalBilled        int64                   `json:"total_billed"`
	TotalPaid          int64                   `json:"total_paid"`
	UnpaidAmount       int64                   `json:"unpaid_amount"`
	UnpaidInvoiceCount int                     `json:"unpaid_invoice_count"`
	SavingsBalance     int64                   `json:"savings_balance"`
	RecentInvoices     []FinanceInvoiceItem360 `json:"recent_invoices"`
	RecentPayments     []FinancePaymentItem360 `json:"recent_payments"`
}

type WellbeingCaseSummary360 struct {
	ID              int    `json:"id"`
	CaseCode        string `json:"case_code"`
	Category        string `json:"category"`
	SensitivityTier int    `json:"sensitivity_tier"`
	Status          string `json:"status"`
	SummaryNeutral  string `json:"summary_neutral"`
	UpdatedAt       string `json:"updated_at"`
}

type Wellbeing360 struct {
	TierScope      string                    `json:"tier_scope"`
	OpenCasesCount int                       `json:"open_cases_count"`
	Cases          []WellbeingCaseSummary360 `json:"cases"`
}

type MedicalVisitItem360 struct {
	ID         int    `json:"id"`
	VisitedAt  string `json:"visited_at"`
	Complaints string `json:"complaints"`
	Outcome    string `json:"outcome"`
}

type Medical360 struct {
	BloodType         string                `json:"blood_type"`
	Rhesus            string                `json:"rhesus"`
	Allergies         string                `json:"allergies"`
	ChronicConditions string                `json:"chronic_conditions"`
	EmergencyNotes    string                `json:"emergency_notes"`
	RecentVisits      []MedicalVisitItem360 `json:"recent_visits,omitempty"`
}

type ExemptionItem360 struct {
	ID             int    `json:"id"`
	ExemptionScope string `json:"exemption_scope"`
	StartDate      string `json:"start_date"`
	EndDate        string `json:"end_date"`
	Reason         string `json:"reason"`
	IsActive       bool   `json:"is_active"`
}

type DisciplinaryItem360 struct {
	ID                 int    `json:"id"`
	ActionType         string `json:"action_type"`
	LetterNumber       string `json:"letter_number"`
	StartDate          string `json:"start_date"`
	EndDate            string `json:"end_date,omitempty"`
	Reason             string `json:"reason"`
	ParentAcknowledged bool   `json:"parent_acknowledged"`
}

type RegisterItem360 struct {
	RegisterID   int    `json:"register_id"`
	RegisterCode string `json:"register_code"`
	RegisterName string `json:"register_name"`
	Notes        string `json:"notes,omitempty"`
}

type ExtracurricularItem360 struct {
	ExtracurricularID int    `json:"extracurricular_id"`
	Name              string `json:"name"`
	Status            string `json:"status"`
	EnrolledAt        string `json:"enrolled_at"`
}

type TahfidzLogItem360 struct {
	ID             int    `json:"id"`
	RecordedDate   string `json:"recorded_date"`
	SurahName      string `json:"surah_name"`
	AyatStart      int    `json:"ayat_start"`
	AyatEnd        int    `json:"ayat_end"`
	Juz            int    `json:"juz"`
	SubmissionType string `json:"submission_type"`
	QualityGrade   string `json:"quality_grade"`
}

type Tahfidz360 struct {
	TotalEntries int                 `json:"total_entries"`
	TotalAyat    int                 `json:"total_ayat"`
	LatestJuz    int                 `json:"latest_juz"`
	LatestSurah  string              `json:"latest_surah"`
	RecentLogs   []TahfidzLogItem360 `json:"recent_logs"`
}

type BukuIndukSummary360 struct {
	CompletenessScore int  `json:"completeness_score"`
	IsDapodikReady    bool `json:"is_dapodik_ready"`
	ErrorCount        int  `json:"error_count"`
	WarningCount      int  `json:"warning_count"`
	SiblingsCount     int  `json:"siblings_count"`
}

// FeedEvent360 represents one activity event in the student's 7-Day Feed, filtered server-side by RBAC.
type FeedEvent360 struct {
	Domain     string `json:"domain"`
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle"`
	Status     string `json:"status"`
	OccurredAt string `json:"occurred_at"`
	BadgeTone  string `json:"badge_tone"`
}

// Profile360Bundle is the RBAC-projected Student Profile 360° response.
// Unpermitted domains remain nil and are omitted from JSON and HTML output.
type Profile360Bundle struct {
	Student          StudentCore              `json:"student"`
	Permissions      Profile360Permissions    `json:"permissions"`
	ProjectedDomains []string                 `json:"projected_domains"`
	BukuIndukSummary *BukuIndukSummary360     `json:"buku_induk_summary,omitempty"`
	Attendance       *Attendance360           `json:"attendance,omitempty"`
	Academic         *Academic360             `json:"academic,omitempty"`
	Pastoral         *Pastoral360             `json:"pastoral,omitempty"`
	Finance          *Finance360              `json:"finance,omitempty"`
	Wellbeing        *Wellbeing360            `json:"wellbeing,omitempty"`
	Medical          *Medical360              `json:"medical,omitempty"`
	Exemptions       []ExemptionItem360       `json:"exemptions,omitempty"`
	Disciplinary     []DisciplinaryItem360    `json:"disciplinary,omitempty"`
	CustomRegisters  []RegisterItem360        `json:"custom_registers,omitempty"`
	Extracurriculars []ExtracurricularItem360 `json:"extracurriculars,omitempty"`
	Tahfidz          *Tahfidz360              `json:"tahfidz,omitempty"`
	SevenDayFeed     []FeedEvent360           `json:"seven_day_feed"`
}

func (s *Service) resolvePermissionSet(ctx context.Context, userID int) (map[string]bool, error) {
	permSet := make(map[string]bool)
	if userID <= 0 {
		return permSet, nil
	}
	perms, err := s.iamRepo.GetUserPermissions(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, p := range perms {
		permSet[p] = true
	}
	return permSet, nil
}

func (s *Service) tableExists(ctx context.Context, table string) bool {
	var cnt int
	if shared.DetectDialect(s.db).IsMySQL() {
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
			table,
		).Scan(&cnt); err != nil {
			return false
		}
		return cnt > 0
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`,
		table,
	).Scan(&cnt); err != nil {
		return false
	}
	return cnt > 0
}

// GetProfile360 projects student data strictly on the server based on actor's RBAC permissions
// and writes a VIEW_SENSITIVE audit entry whenever sensitive domains are accessed.
func (s *Service) GetProfile360(ctx context.Context, actor iam.ActorContext, studentID int) (Profile360Bundle, error) {
	core, err := s.repo.GetStudentCore(ctx, s.db, studentID)
	if err != nil {
		return Profile360Bundle{}, err
	}

	permSet, err := s.resolvePermissionSet(ctx, actor.UserID)
	if err != nil {
		return Profile360Bundle{}, err
	}

	perms := Profile360Permissions{
		CanViewBukuInduk:       permSet["students.buku_induk.read"],
		CanEditBukuInduk:       permSet["students.buku_induk.write"],
		CanPrintBukuInduk:      permSet["students.buku_induk.print"],
		CanViewAttendance:      permSet["attendance.logs.read"] || permSet["attendance.prayer.manage"],
		CanViewAcademic:        permSet["academic.master.read"],
		CanViewPastoral:        permSet["pastoral.points.read"],
		CanResetPoints:         permSet["pastoral.points.delete"],
		CanViewFinance:         permSet["finance.invoices.read"] || permSet["finance.savings.read"],
		CanViewWellbeing:       permSet["wellbeing.general_note.read"] || permSet["wellbeing.counseling.read"] || permSet["wellbeing.safeguarding.read"],
		CanViewMedical:         permSet["medical.records.read"] || permSet["medical.emergency.read"],
		CanViewExemptions:      permSet["medical.exemption.read"] || permSet["medical.records.read"] || permSet["medical.emergency.read"],
		CanViewDisciplinary:    permSet["pastoral.disciplinary.read"],
		CanViewRegisters:       permSet["pastoral.register.read"],
		CanViewExtracurricular: permSet["pastoral.extracurricular.read"] || permSet["academic.master.read"],
		CanViewTahfidz:         permSet["pastoral.tahfidz.read"],
	}

	bundle := Profile360Bundle{
		Student:          core,
		Permissions:      perms,
		ProjectedDomains: []string{"basic"},
		SevenDayFeed:     make([]FeedEvent360, 0),
	}

	now := time.Now()
	sevenDaysAgo := now.AddDate(0, 0, -6)
	feedStartDate := sevenDaysAgo.Format("2006-01-02")
	feedEndDateExcl := now.AddDate(0, 0, 1).Format("2006-01-02")
	feedStartTS := feedStartDate + " 00:00:00"
	feedEndTS := feedEndDateExcl + " 00:00:00"
	castType := s.repo.charCastType()

	var sensitiveAccessed []string

	// 1. Attendance & Prayer (only queried if permitted)
	if perms.CanViewAttendance {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "attendance")
		att := s.loadAttendance360(ctx, core, now, feedStartDate, feedEndDateExcl, castType, &bundle.SevenDayFeed)
		bundle.Attendance = &att
	}

	// 2. Academic & LMS (only queried if permitted)
	if perms.CanViewAcademic {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "academic")
		acad := s.loadAcademic360(ctx, studentID, feedStartTS, feedEndTS, castType, &bundle.SevenDayFeed)
		bundle.Academic = &acad
	}

	// 3. Pastoral / Points (only queried if permitted)
	if perms.CanViewPastoral {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "pastoral")
		sensitiveAccessed = append(sensitiveAccessed, "pastoral")
		past := s.loadPastoral360(ctx, studentID, feedStartTS, feedEndTS, castType, &bundle.SevenDayFeed)
		bundle.Pastoral = &past
	}

	// 4. Buku Induk Dapodik Summary (only queried if permitted)
	if perms.CanViewBukuInduk {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "buku_induk")
		sensitiveAccessed = append(sensitiveAccessed, "buku_induk")
		if bi, biErr := s.GetBukuIndukBundle(ctx, studentID, false); biErr == nil {
			bundle.BukuIndukSummary = &BukuIndukSummary360{
				CompletenessScore: bi.Validation.CompletenessScore,
				IsDapodikReady:    bi.Validation.IsDapodikReady,
				ErrorCount:        bi.Validation.ErrorCount,
				WarningCount:      bi.Validation.WarningCount,
				SiblingsCount:     len(bi.Siblings),
			}
		}
	}

	// 5. Finance (strictly omitted for non-finance roles like BK / Kurikulum)
	if perms.CanViewFinance {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "finance")
		sensitiveAccessed = append(sensitiveAccessed, "finance")
		fin := s.loadFinance360(ctx, studentID, permSet, feedStartTS, feedEndTS, castType, &bundle.SevenDayFeed)
		bundle.Finance = &fin
	}

	// 6. Wellbeing / BK (strictly omitted for Bendahara / Superadmin / Kurikulum)
	if perms.CanViewWellbeing {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "wellbeing")
		sensitiveAccessed = append(sensitiveAccessed, "wellbeing")
		wb := s.loadWellbeing360(ctx, actor.UserID, studentID, permSet, feedStartTS, feedEndTS, castType, &bundle.SevenDayFeed)
		bundle.Wellbeing = &wb
	}

	// 7. Medical / UKS (strictly omitted for Bendahara / Superadmin / Kurikulum)
	if perms.CanViewMedical {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "medical")
		sensitiveAccessed = append(sensitiveAccessed, "medical")
		med := s.loadMedical360(ctx, studentID, permSet, feedStartTS, feedEndTS, castType, &bundle.SevenDayFeed)
		bundle.Medical = &med
	}

	// 8. Activity Exemptions PJOK/Bengkel (strictly omitted for Bendahara / Superadmin)
	if perms.CanViewExemptions {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "exemptions")
		sensitiveAccessed = append(sensitiveAccessed, "exemptions")
		bundle.Exemptions = s.loadExemptions360(ctx, studentID, feedStartDate, feedEndDateExcl, castType, &bundle.SevenDayFeed)
	}

	// 9. Disciplinary Actions SP1/SP2/SP3/Skorsing
	if perms.CanViewDisciplinary {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "disciplinary")
		sensitiveAccessed = append(sensitiveAccessed, "disciplinary")
		bundle.Disciplinary = s.loadDisciplinary360(ctx, studentID, feedStartDate, feedEndDateExcl, castType, &bundle.SevenDayFeed)
	}

	// 10. Custom Registers (Kohort Khusus)
	if perms.CanViewRegisters {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "custom_registers")
		bundle.CustomRegisters = s.loadRegisters360(ctx, studentID)
	}

	// 11. Extracurricular Enrollments
	if perms.CanViewExtracurricular {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "extracurriculars")
		bundle.Extracurriculars = s.loadExtracurriculars360(ctx, studentID, castType)
	}

	// 12. Tahfidz & Mutabaah Yaumiyah
	if perms.CanViewTahfidz {
		bundle.ProjectedDomains = append(bundle.ProjectedDomains, "tahfidz")
		th := s.loadTahfidz360(ctx, studentID, feedStartDate, feedEndDateExcl, castType, &bundle.SevenDayFeed)
		bundle.Tahfidz = &th
	}

	// Sort 7-day feed newest first
	sort.SliceStable(bundle.SevenDayFeed, func(i, j int) bool {
		return bundle.SevenDayFeed[i].OccurredAt > bundle.SevenDayFeed[j].OccurredAt
	})
	if len(bundle.SevenDayFeed) > 40 {
		bundle.SevenDayFeed = bundle.SevenDayFeed[:40]
	}

	// Lapis 4: Read-access audit logging for sensitive projections
	if len(sensitiveAccessed) > 0 && actor.UserID > 0 {
		reason := fmt.Sprintf("Membuka Student Profile 360° [domain: %s]", strings.Join(sensitiveAccessed, ", "))
		_ = s.recordStudentAudit(ctx, s.db, actor, studentID, "VIEW_SENSITIVE", "student_profile_360", studentID, nil, map[string]any{
			"projected_domains": bundle.ProjectedDomains,
		}, reason)
	}

	return bundle, nil
}

func (s *Service) loadAttendance360(ctx context.Context, core StudentCore, now time.Time, feedStartDate, feedEndDateExcl, castType string, feed *[]FeedEvent360) Attendance360 {
	var att Attendance360
	monthStartFull, monthEndFull := shared.HalfOpenMonthRange(now.Year(), now.Month())
	monthStart := monthStartFull[:10]
	monthEnd := monthEndFull[:10]

	_ = s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(COUNT(CASE WHEN status IN ('Datang', 'Hadir') THEN 1 END), 0),
			COALESCE(COUNT(CASE WHEN status = 'Terlambat' THEN 1 END), 0),
			COALESCE(COUNT(CASE WHEN status LIKE 'Izin%' THEN 1 END), 0),
			COALESCE(COUNT(CASE WHEN status LIKE 'Sakit%' THEN 1 END), 0),
			COALESCE(COUNT(CASE WHEN status = 'Alpha' THEN 1 END), 0)
		FROM attendance_logs
		WHERE (student_id = ? OR (rfid_uid != '' AND rfid_uid = ?)) AND date >= ? AND date < ?
	`, core.ID, core.RFIDUID, monthStart, monthEnd).Scan(
		&att.PresentDays, &att.LateDays, &att.PermissionDays, &att.SickDays, &att.AlphaDays,
	)

	totalAttended := att.PresentDays + att.LateDays
	att.TotalAbsentDays = att.PermissionDays + att.SickDays + att.AlphaDays
	att.WorkingDays = totalAttended + att.TotalAbsentDays
	if att.WorkingDays > 0 {
		att.AttendanceRate = (float64(totalAttended) / float64(att.WorkingDays)) * 100
	}

	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM prayer_logs
		WHERE student_id = ? AND date >= ? AND date < ?
	`, core.ID, feedStartDate, feedEndDateExcl).Scan(&att.PrayerLogs7Days)

	// Gate attendance feed events (7 days)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT status, COALESCE(CAST(timestamp AS %s), CAST(date AS %s)), COALESCE(method, 'RFID')
		FROM attendance_logs
		WHERE (student_id = ? OR (rfid_uid != '' AND rfid_uid = ?)) AND date >= ? AND date < ?
		ORDER BY date DESC, id DESC
		LIMIT 15
	`, castType, castType), core.ID, core.RFIDUID, feedStartDate, feedEndDateExcl)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var status, ts, method string
			if rows.Scan(&status, &ts, &method) == nil {
				tone := "emerald"
				if status == "Terlambat" {
					tone = "amber"
				} else if status == "Alpha" {
					tone = "rose"
				} else if strings.HasPrefix(status, "Izin") || strings.HasPrefix(status, "Sakit") {
					tone = "blue"
				}
				*feed = append(*feed, FeedEvent360{
					Domain:     "attendance",
					Title:      "Presensi Gerbang: " + status,
					Subtitle:   "Metode: " + method,
					Status:     status,
					OccurredAt: ts,
					BadgeTone:  tone,
				})
			}
		}
	}

	// Student leave requests (7 days)
	lRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT leave_type, start_date, end_date, status, COALESCE(CAST(created_at AS %s), start_date)
		FROM student_leave_requests
		WHERE student_id = ? AND start_date >= ? AND start_date < ?
		ORDER BY id DESC
		LIMIT 5
	`, castType), core.ID, feedStartDate, feedEndDateExcl)
	if err == nil {
		defer lRows.Close()
		for lRows.Next() {
			var ltype, sd, ed, st, created string
			if lRows.Scan(&ltype, &sd, &ed, &st, &created) == nil {
				*feed = append(*feed, FeedEvent360{
					Domain:     "attendance",
					Title:      "Pengajuan Izin: " + ltype,
					Subtitle:   fmt.Sprintf("%s s/d %s", sd, ed),
					Status:     st,
					OccurredAt: created,
					BadgeTone:  "blue",
				})
			}
		}
	}

	return att
}

func (s *Service) loadAcademic360(ctx context.Context, studentID int, feedStartTS, feedEndTS, castType string, feed *[]FeedEvent360) Academic360 {
	var acad Academic360
	_ = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(AVG(final_score), 0), COUNT(*)
		FROM subject_grades
		WHERE student_id = ?
	`, studentID).Scan(&acad.AverageFinalScore, &acad.GradedSubjectsCount)

	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM lms_submissions WHERE student_id = ?
	`, studentID).Scan(&acad.SubmittedTasksCount)

	_ = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(ind.name, ''), COALESCE(p.predicate, '')
		FROM pkl_placements p
		LEFT JOIN pkl_industries ind ON ind.id = p.industry_id
		WHERE p.student_id = ?
		ORDER BY p.id DESC
		LIMIT 1
	`, studentID).Scan(&acad.PKLIndustryName, &acad.PKLPredicate)

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(a.title, 'Tugas LMS'), COALESCE(sub.score, 0), COALESCE(CAST(sub.submitted_at AS %s), '')
		FROM lms_submissions sub
		JOIN lms_assignments a ON a.id = sub.assignment_id
		WHERE sub.student_id = ? AND sub.submitted_at >= ? AND sub.submitted_at < ?
		ORDER BY sub.submitted_at DESC
		LIMIT 10
	`, castType), studentID, feedStartTS, feedEndTS)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var title, ts string
			var score float64
			if rows.Scan(&title, &score, &ts) == nil {
				sub := "Dikumpulkan"
				if score > 0 {
					sub = fmt.Sprintf("Nilai: %.1f", score)
				}
				*feed = append(*feed, FeedEvent360{
					Domain:     "academic",
					Title:      "Tugas LMS: " + title,
					Subtitle:   sub,
					Status:     "submitted",
					OccurredAt: ts,
					BadgeTone:  "indigo",
				})
			}
		}
	}

	return acad
}

func (s *Service) loadPastoral360(ctx context.Context, studentID int, feedStartTS, feedEndTS, castType string, feed *[]FeedEvent360) Pastoral360 {
	var p Pastoral360
	var legacyPts int
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(points), 0) FROM student_achievement_points WHERE student_id = ? AND deleted_at IS NULL`, studentID).Scan(&p.AchievementPoints)
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(points), 0) FROM student_violation_points WHERE student_id = ? AND deleted_at IS NULL`, studentID).Scan(&p.ViolationPoints)
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(points_change), 0) FROM student_points WHERE student_id = ?`, studentID).Scan(&legacyPts)
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(total_xp, 0) FROM english_streaks WHERE student_id = ?`, studentID).Scan(&p.EnglishXP)

	p.TotalPoints = legacyPts + p.EnglishXP
	if p.TotalPoints == 0 && (p.AchievementPoints > 0 || p.ViolationPoints > 0) {
		p.TotalPoints = p.AchievementPoints - p.ViolationPoints
	}

	achRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT points, COALESCE(description, ''), COALESCE(CAST(created_at AS %s), '')
		FROM student_achievement_points
		WHERE student_id = ? AND deleted_at IS NULL AND created_at >= ? AND created_at < ?
		ORDER BY id DESC
		LIMIT 10
	`, castType), studentID, feedStartTS, feedEndTS)
	if err == nil {
		defer achRows.Close()
		for achRows.Next() {
			var pts int
			var desc, ts string
			if achRows.Scan(&pts, &desc, &ts) == nil {
				*feed = append(*feed, FeedEvent360{
					Domain:     "pastoral",
					Title:      fmt.Sprintf("Poin Prestasi (+%d)", pts),
					Subtitle:   desc,
					Status:     "achievement",
					OccurredAt: ts,
					BadgeTone:  "emerald",
				})
			}
		}
	}

	violRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT points, COALESCE(description, ''), COALESCE(CAST(created_at AS %s), '')
		FROM student_violation_points
		WHERE student_id = ? AND deleted_at IS NULL AND created_at >= ? AND created_at < ?
		ORDER BY id DESC
		LIMIT 10
	`, castType), studentID, feedStartTS, feedEndTS)
	if err == nil {
		defer violRows.Close()
		for violRows.Next() {
			var pts int
			var desc, ts string
			if violRows.Scan(&pts, &desc, &ts) == nil {
				*feed = append(*feed, FeedEvent360{
					Domain:     "pastoral",
					Title:      fmt.Sprintf("Catatan Pelanggaran (-%d)", pts),
					Subtitle:   desc,
					Status:     "violation",
					OccurredAt: ts,
					BadgeTone:  "rose",
				})
			}
		}
	}

	return p
}

func (s *Service) loadFinance360(ctx context.Context, studentID int, permSet map[string]bool, feedStartTS, feedEndTS, castType string, feed *[]FeedEvent360) Finance360 {
	fin := Finance360{
		RecentInvoices: make([]FinanceInvoiceItem360, 0),
		RecentPayments: make([]FinancePaymentItem360, 0),
	}

	if permSet["finance.invoices.read"] {
		_ = s.db.QueryRowContext(ctx, `
			SELECT
				COALESCE(SUM(amount), 0),
				COALESCE(SUM(paid_amount), 0),
				COALESCE(SUM(CASE WHEN status != 'paid' THEN (amount - paid_amount) ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN status != 'paid' THEN 1 ELSE 0 END), 0)
			FROM student_invoices
			WHERE student_id = ?
		`, studentID).Scan(&fin.TotalBilled, &fin.TotalPaid, &fin.UnpaidAmount, &fin.UnpaidInvoiceCount)

		invRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT si.id, COALESCE(si.invoice_no, ''), COALESCE(ft.name, 'Tagihan'),
			       si.period, si.academic_year, si.amount, si.paid_amount, si.status, COALESCE(CAST(si.due_date AS %s), '')
			FROM student_invoices si
			LEFT JOIN fee_types ft ON ft.id = si.fee_type_id
			WHERE si.student_id = ?
			ORDER BY si.id DESC
			LIMIT 8
		`, castType), studentID)
		if err == nil {
			defer invRows.Close()
			for invRows.Next() {
				var item FinanceInvoiceItem360
				if invRows.Scan(&item.ID, &item.InvoiceNo, &item.FeeTypeName, &item.Period, &item.AcademicYear, &item.Amount, &item.PaidAmount, &item.Status, &item.DueDate) == nil {
					fin.RecentInvoices = append(fin.RecentInvoices, item)
				}
			}
		}

		payRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, receipt_no, total_amount, method, COALESCE(CAST(paid_at AS %s), '')
			FROM payment_transactions
			WHERE student_id = ? AND voided_at IS NULL
			ORDER BY id DESC
			LIMIT 8
		`, castType), studentID)
		if err == nil {
			defer payRows.Close()
			for payRows.Next() {
				var p FinancePaymentItem360
				if payRows.Scan(&p.ID, &p.ReceiptNo, &p.TotalAmount, &p.Method, &p.PaidAt) == nil {
					fin.RecentPayments = append(fin.RecentPayments, p)
					if p.PaidAt >= feedStartTS && p.PaidAt < feedEndTS {
						*feed = append(*feed, FeedEvent360{
							Domain:     "finance",
							Title:      fmt.Sprintf("Pembayaran SPP (%s)", strings.ToUpper(p.Method)),
							Subtitle:   fmt.Sprintf("Kuitansi %s • Rp %d", p.ReceiptNo, p.TotalAmount),
							Status:     "paid",
							OccurredAt: p.PaidAt,
							BadgeTone:  "emerald",
						})
					}
				}
			}
		}
	}

	if permSet["finance.savings.read"] {
		_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(balance, 0) FROM student_savings_accounts WHERE student_id = ?`, studentID).Scan(&fin.SavingsBalance)
	}

	return fin
}

func (s *Service) loadWellbeing360(ctx context.Context, userID, studentID int, permSet map[string]bool, feedStartTS, feedEndTS, castType string, feed *[]FeedEvent360) Wellbeing360 {
	maxTier := 0
	tierScope := ""
	if permSet["wellbeing.general_note.read"] {
		maxTier = 1
		tierScope = "Tier 1 (Umum)"
	}
	if permSet["wellbeing.counseling.read"] {
		maxTier = 2
		tierScope = "Tier 1-2 (Konseling)"
	}
	canCheckTier3 := 0
	if permSet["wellbeing.safeguarding.read"] {
		maxTier = 3
		canCheckTier3 = 1
		tierScope = "Tier 1-3 (Safeguarding + ACL)"
	} else if permSet["wellbeing.counseling.read"] {
		canCheckTier3 = 1
	}

	wb := Wellbeing360{
		TierScope: tierScope,
		Cases:     make([]WellbeingCaseSummary360, 0),
	}

	if !s.tableExists(ctx, "wellbeing_cases") {
		return wb
	}

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT wc.id, wc.case_code, wc.category, wc.sensitivity_tier, wc.status,
		       COALESCE(wc.summary_neutral, ''), COALESCE(CAST(wc.updated_at AS %s), '')
		FROM wellbeing_cases wc
		WHERE wc.student_id = ?
		  AND (
		      (wc.sensitivity_tier < 3 AND wc.sensitivity_tier <= ?)
		      OR (
		          wc.sensitivity_tier = 3 AND ? = 1 AND (
		              wc.opened_by_user_id = ?
		              OR wc.lead_counselor_user_id = ?
		              OR EXISTS (SELECT 1 FROM wellbeing_case_acl acl WHERE acl.case_id = wc.id AND acl.user_id = ?)
		          )
		      )
		  )
		ORDER BY wc.updated_at DESC
		LIMIT 10
	`, castType), studentID, maxTier, canCheckTier3, userID, userID, userID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var c WellbeingCaseSummary360
			if rows.Scan(&c.ID, &c.CaseCode, &c.Category, &c.SensitivityTier, &c.Status, &c.SummaryNeutral, &c.UpdatedAt) == nil {
				if c.Status == "open" || c.Status == "monitoring" {
					wb.OpenCasesCount++
				}
				wb.Cases = append(wb.Cases, c)
				if c.UpdatedAt >= feedStartTS && c.UpdatedAt < feedEndTS {
					*feed = append(*feed, FeedEvent360{
						Domain:     "wellbeing",
						Title:      "Kasus BK: " + c.CaseCode,
						Subtitle:   c.SummaryNeutral,
						Status:     c.Status,
						OccurredAt: c.UpdatedAt,
						BadgeTone:  "purple",
					})
				}
			}
		}
	}
	return wb
}

func (s *Service) loadMedical360(ctx context.Context, studentID int, permSet map[string]bool, feedStartTS, feedEndTS, castType string, feed *[]FeedEvent360) Medical360 {
	med := Medical360{
		RecentVisits: make([]MedicalVisitItem360, 0),
	}
	if s.tableExists(ctx, "student_medical_profiles") {
		_ = s.db.QueryRowContext(ctx, `
			SELECT COALESCE(blood_type, ''), COALESCE(rhesus, ''), COALESCE(allergies, ''),
			       COALESCE(chronic_conditions, ''), COALESCE(emergency_notes, '')
			FROM student_medical_profiles
			WHERE student_id = ?
		`, studentID).Scan(&med.BloodType, &med.Rhesus, &med.Allergies, &med.ChronicConditions, &med.EmergencyNotes)
	}

	if permSet["medical.records.read"] && s.tableExists(ctx, "uks_visit_logs") {
		rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, COALESCE(CAST(visited_at AS %s), ''), complaints, outcome
			FROM uks_visit_logs
			WHERE student_id = ?
			ORDER BY visited_at DESC
			LIMIT 10
		`, castType), studentID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var v MedicalVisitItem360
				if rows.Scan(&v.ID, &v.VisitedAt, &v.Complaints, &v.Outcome) == nil {
					med.RecentVisits = append(med.RecentVisits, v)
					if v.VisitedAt >= feedStartTS && v.VisitedAt < feedEndTS {
						*feed = append(*feed, FeedEvent360{
							Domain:     "medical",
							Title:      "Kunjungan UKS",
							Subtitle:   v.Complaints,
							Status:     v.Outcome,
							OccurredAt: v.VisitedAt,
							BadgeTone:  "amber",
						})
					}
				}
			}
		}
	}
	return med
}

func (s *Service) loadExemptions360(ctx context.Context, studentID int, feedStartDate, feedEndDateExcl, castType string, feed *[]FeedEvent360) []ExemptionItem360 {
	out := make([]ExemptionItem360, 0)
	if !s.tableExists(ctx, "student_activity_exemptions") {
		return out
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, exemption_scope, CAST(start_date AS %s), CAST(end_date AS %s), reason, is_active
		FROM student_activity_exemptions
		WHERE student_id = ?
		ORDER BY id DESC
		LIMIT 10
	`, castType, castType), studentID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it ExemptionItem360
			var active int
			if rows.Scan(&it.ID, &it.ExemptionScope, &it.StartDate, &it.EndDate, &it.Reason, &active) == nil {
				it.IsActive = active == 1
				out = append(out, it)
				if it.StartDate >= feedStartDate && it.StartDate < feedEndDateExcl {
					*feed = append(*feed, FeedEvent360{
						Domain:     "medical",
						Title:      "Dispensasi Fisik: " + it.ExemptionScope,
						Subtitle:   it.Reason,
						Status:     fmt.Sprintf("%s s/d %s", it.StartDate, it.EndDate),
						OccurredAt: it.StartDate + " 00:00:00",
						BadgeTone:  "amber",
					})
				}
			}
		}
	}
	return out
}

func (s *Service) loadDisciplinary360(ctx context.Context, studentID int, feedStartDate, feedEndDateExcl, castType string, feed *[]FeedEvent360) []DisciplinaryItem360 {
	out := make([]DisciplinaryItem360, 0)
	if !s.tableExists(ctx, "student_disciplinary_actions") {
		return out
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, action_type, COALESCE(letter_number, ''), CAST(start_date AS %s),
		       COALESCE(CAST(end_date AS %s), ''), reason, parent_acknowledged
		FROM student_disciplinary_actions
		WHERE student_id = ?
		ORDER BY id DESC
		LIMIT 10
	`, castType, castType), studentID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it DisciplinaryItem360
			var ack int
			if rows.Scan(&it.ID, &it.ActionType, &it.LetterNumber, &it.StartDate, &it.EndDate, &it.Reason, &ack) == nil {
				it.ParentAcknowledged = ack == 1
				out = append(out, it)
				if it.StartDate >= feedStartDate && it.StartDate < feedEndDateExcl {
					*feed = append(*feed, FeedEvent360{
						Domain:     "disciplinary",
						Title:      "Sanksi Formal: " + strings.ToUpper(it.ActionType),
						Subtitle:   it.Reason,
						Status:     it.LetterNumber,
						OccurredAt: it.StartDate + " 00:00:00",
						BadgeTone:  "rose",
					})
				}
			}
		}
	}
	return out
}

func (s *Service) loadRegisters360(ctx context.Context, studentID int) []RegisterItem360 {
	out := make([]RegisterItem360, 0)
	if !s.tableExists(ctx, "custom_register_members") {
		return out
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT cr.id, cr.code, cr.name, COALESCE(crm.notes, '')
		FROM custom_register_members crm
		JOIN custom_registers cr ON cr.id = crm.register_id
		WHERE crm.student_id = ?
		ORDER BY cr.name ASC
	`, studentID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it RegisterItem360
			if rows.Scan(&it.RegisterID, &it.RegisterCode, &it.RegisterName, &it.Notes) == nil {
				out = append(out, it)
			}
		}
	}
	return out
}

func (s *Service) loadExtracurriculars360(ctx context.Context, studentID int, castType string) []ExtracurricularItem360 {
	out := make([]ExtracurricularItem360, 0)
	if !s.tableExists(ctx, "extracurricular_enrollments") {
		return out
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT ee.extracurricular_id, COALESCE(e.name, ''), ee.status, COALESCE(CAST(ee.enrolled_at AS %s), '')
		FROM extracurricular_enrollments ee
		JOIN extracurriculars e ON e.id = ee.extracurricular_id
		WHERE ee.student_id = ?
		ORDER BY ee.id DESC
	`, castType), studentID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it ExtracurricularItem360
			if rows.Scan(&it.ExtracurricularID, &it.Name, &it.Status, &it.EnrolledAt) == nil {
				out = append(out, it)
			}
		}
	}
	return out
}

func (s *Service) loadTahfidz360(ctx context.Context, studentID int, feedStartDate, feedEndDateExcl, castType string, feed *[]FeedEvent360) Tahfidz360 {
	th := Tahfidz360{RecentLogs: make([]TahfidzLogItem360, 0)}
	if !s.tableExists(ctx, "student_tahfidz_logs") {
		return th
	}
	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN submission_type IN ('ziyadah', 'murajaah', 'tasmi') THEN (ayat_end - ayat_start + 1) ELSE 0 END), 0)
		FROM student_tahfidz_logs
		WHERE student_id = ?
	`, studentID).Scan(&th.TotalEntries, &th.TotalAyat)

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, CAST(recorded_date AS %s), surah_name, ayat_start, ayat_end, juz, submission_type, COALESCE(quality_grade, 'Lancar')
		FROM student_tahfidz_logs
		WHERE student_id = ?
		ORDER BY id DESC
		LIMIT 10
	`, castType), studentID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it TahfidzLogItem360
			if rows.Scan(&it.ID, &it.RecordedDate, &it.SurahName, &it.AyatStart, &it.AyatEnd, &it.Juz, &it.SubmissionType, &it.QualityGrade) == nil {
				if th.LatestSurah == "" {
					th.LatestSurah = it.SurahName
					th.LatestJuz = it.Juz
				}
				th.RecentLogs = append(th.RecentLogs, it)
				if it.RecordedDate >= feedStartDate && it.RecordedDate < feedEndDateExcl {
					*feed = append(*feed, FeedEvent360{
						Domain:     "tahfidz",
						Title:      fmt.Sprintf("Tahfidz (%s): %s", it.SubmissionType, it.SurahName),
						Subtitle:   fmt.Sprintf("Juz %d • Ayat %d-%d (%s)", it.Juz, it.AyatStart, it.AyatEnd, it.QualityGrade),
						Status:     it.QualityGrade,
						OccurredAt: it.RecordedDate + " 00:00:00",
						BadgeTone:  "emerald",
					})
				}
			}
		}
	}
	return th
}
