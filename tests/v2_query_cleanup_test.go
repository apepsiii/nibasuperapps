package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/database"
	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/repository"
)

func TestV2012_BatchQuestionBankAndGradingSync(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()
	repository.SeedSIAKADDefaults(app.DB)

	res, err := app.DB.Exec(`INSERT INTO staff (nip, name, role) VALUES ('198501', 'Bu Sari', 'Guru')`)
	require.NoError(t, err)
	staffID, _ := res.LastInsertId()

	res, err = app.DB.Exec(`INSERT INTO majors (name) VALUES ('TKJ')`)
	require.NoError(t, err)
	majorID, _ := res.LastInsertId()

	res, err = app.DB.Exec(`INSERT INTO classes (name, major_id) VALUES ('XI TKJ 1', ?)`, majorID)
	require.NoError(t, err)
	classID, _ := res.LastInsertId()

	res, err = app.DB.Exec(`INSERT INTO subjects (code, name, major_id, is_active) VALUES ('ASJ', 'Administrasi Sistem Jaringan', ?, 1)`, majorID)
	require.NoError(t, err)
	sub1ID, _ := res.LastInsertId()
	res, err = app.DB.Exec(`INSERT INTO subjects (code, name, major_id, is_active) VALUES ('AIJ', 'Administrasi Infrastruktur Jaringan', ?, 1)`, majorID)
	require.NoError(t, err)
	sub2ID, _ := res.LastInsertId()

	// Seed 2 bank questions with options
	res, err = app.DB.Exec(`INSERT INTO lms_question_bank (staff_id, subject_id, question_text, points) VALUES (?, ?, 'Apa itu VLAN?', 10)`, staffID, sub1ID)
	require.NoError(t, err)
	q1ID, _ := res.LastInsertId()
	_, _ = app.DB.Exec(`INSERT INTO lms_question_bank_options (bank_question_id, option_text, is_correct) VALUES (?, 'Virtual LAN', 1), (?, 'Very Large Area', 0)`, q1ID, q1ID)

	res, err = app.DB.Exec(`INSERT INTO lms_question_bank (staff_id, subject_id, question_text, points) VALUES (?, ?, 'Port default SSH?', 20)`, staffID, sub1ID)
	require.NoError(t, err)
	q2ID, _ := res.LastInsertId()
	_, _ = app.DB.Exec(`INSERT INTO lms_question_bank_options (bank_question_id, option_text, is_correct) VALUES (?, '22', 1), (?, '80', 0), (?, '443', 0)`, q2ID, q2ID, q2ID)

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/guru/question-bank?subject_id="+strconv.FormatInt(sub1ID, 10), nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set("teacher_id", int(staffID))
	require.NoError(t, handler.GetQuestionBank(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var bankResp []struct {
		ID      int `json:"id"`
		Options []struct {
			Text      string `json:"text"`
			IsCorrect bool   `json:"is_correct"`
		} `json:"options"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &bankResp))
	require.Len(t, bankResp, 2)
	optCounts := map[int]int{}
	for _, q := range bankResp {
		optCounts[q.ID] = len(q.Options)
	}
	assert.Equal(t, 2, optCounts[int(q1ID)])
	assert.Equal(t, 3, optCounts[int(q2ID)])

	// Custom scheme only for sub1ID; sub2ID should get defaults (40/20/20/20, KKTP 75)
	_, err = app.DB.Exec(`INSERT INTO grading_schemes (subject_id, academic_year, semester, weight_lms, weight_practice, weight_sts, weight_sas, kktp)
		VALUES (?, '2026/2027', 1, 50, 20, 15, 15, 80)`, sub1ID)
	require.NoError(t, err)

	req = httptest.NewRequest(http.MethodGet, "/admin/grading-schemes", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminListGradingSchemes(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var gsResp struct {
		Data []struct {
			SubjectID int `json:"subject_id"`
			WeightLMS int `json:"weight_lms"`
			KKTP      int `json:"kktp"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &gsResp))
	var foundSub1, foundSub2 bool
	for _, gs := range gsResp.Data {
		if gs.SubjectID == int(sub1ID) {
			foundSub1 = true
			assert.Equal(t, 50, gs.WeightLMS)
			assert.Equal(t, 80, gs.KKTP)
		}
		if gs.SubjectID == int(sub2ID) {
			foundSub2 = true
			assert.Equal(t, 40, gs.WeightLMS)
			assert.Equal(t, 75, gs.KKTP)
		}
	}
	assert.True(t, foundSub1 && foundSub2)

	// Multi-student batch SyncLMSGradesToSubjectGrades (assignments + quizzes + override preservation)
	res, _ = app.DB.Exec(`INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, '2026/2027', 1)`, staffID, sub1ID, classID)
	assignID, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO students (nis, name, class_id, status) VALUES ('3001', 'Rina', ?, 'active')`, classID)
	s1ID, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO students (nis, name, class_id, status) VALUES ('3002', 'Seno', ?, 'active')`, classID)
	s2ID, _ := res.LastInsertId()

	// Pre-seed overridden grade for Seno
	_, _ = app.DB.Exec(`INSERT INTO subject_grades (student_id, assignment_id, practice_score, sts_score, sas_score, final_score, is_overridden) VALUES (?, ?, 80, 80, 80, 95, 1)`, s2ID, assignID)

	res, err = app.DB.Exec(`INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date) VALUES (?, 1, 'M1', '2026-08-01')`, assignID)
	require.NoError(t, err)
	meetID, _ := res.LastInsertId()
	res, err = app.DB.Exec(`INSERT INTO lms_assignments (meeting_id, title, max_points) VALUES (?, 'T1', 100)`, meetID)
	require.NoError(t, err)
	lmsAssignID, _ := res.LastInsertId()
	res, err = app.DB.Exec(`INSERT INTO lms_quizzes (meeting_id, title) VALUES (?, 'K1')`, meetID)
	require.NoError(t, err)
	quizID, _ := res.LastInsertId()

	// Rina gets 80 on assignment & 100 on quiz -> avg 90; Seno gets 60 on assignment & no quiz -> avg 30
	_, err = app.DB.Exec(`INSERT INTO lms_submissions (assignment_id, student_id, score) VALUES (?, ?, 80), (?, ?, 60)`, lmsAssignID, s1ID, lmsAssignID, s2ID)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO lms_quiz_attempts (quiz_id, student_id, score, completed_at) VALUES (?, ?, 100, '2026-08-02 10:00:00')`, quizID, s1ID)
	require.NoError(t, err)

	req = httptest.NewRequest(http.MethodPost, "/api/guru/subject-grades/"+strconv.FormatInt(assignID, 10)+"/sync-lms", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("assignment_id")
	c.SetParamValues(strconv.FormatInt(assignID, 10))
	require.NoError(t, handler.SyncLMSGradesToSubjectGrades(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var lms1, final1, lms2, final2 float64
	require.NoError(t, app.DB.QueryRow(`SELECT lms_score, final_score FROM subject_grades WHERE student_id = ? AND assignment_id = ?`, s1ID, assignID).Scan(&lms1, &final1))
	require.NoError(t, app.DB.QueryRow(`SELECT lms_score, final_score FROM subject_grades WHERE student_id = ? AND assignment_id = ?`, s2ID, assignID).Scan(&lms2, &final2))
	assert.Equal(t, 90.0, lms1)
	assert.Equal(t, 45.0, final1) // 50% of 90
	assert.Equal(t, 30.0, lms2)
	assert.Equal(t, 95.0, final2) // preserved because is_overridden=1
}

func TestV2012_SargableDateRangesAndLowercaseMethod(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	res, _ := app.DB.Exec(`INSERT INTO classes (name) VALUES ('X DKV 1')`)
	classID, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO students (nis, name, rfid_uid, class_id, status) VALUES ('4001', 'Tari', 'RFID-4001', ?, 'active')`, classID)
	studID, _ := res.LastInsertId()

	// Seed attendance across month boundary: 2026-11-30, 2026-12-01, 2026-12-31, 2027-01-01
	_, err := app.DB.Exec(`INSERT INTO attendance_logs (student_id, rfid_uid, user_name, user_type, status, method, timestamp, date) VALUES
		(?, 'RFID-4001', 'Tari', 'Siswa', 'Datang', 'RFID', '2026-11-30 07:00:00', '2026-11-30'),
		(?, 'RFID-4001', 'Tari', 'Siswa', 'Datang', 'RFID', '2026-12-01 07:05:00', '2026-12-01'),
		(?, 'RFID-4001', 'Tari', 'Siswa', 'Terlambat', 'RFID', '2026-12-31 07:35:00', '2026-12-31'),
		(?, 'RFID-4001', 'Tari', 'Siswa', 'Datang', 'RFID', '2027-01-01 07:00:00', '2027-01-01')`,
		studID, studID, studID, studID)
	require.NoError(t, err)

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/student/calendar?id=%d&month=12&year=2026", studID), nil)
	rec := httptest.NewRecorder()
	require.NoError(t, handler.GetStudentCalendar(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)

	var calResp struct {
		Calendar map[string][]handler.CalendarLog `json:"calendar"`
		Stats    struct {
			Present int `json:"present"`
			Late    int `json:"late"`
		} `json:"stats"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &calResp))
	assert.Equal(t, 1, calResp.Stats.Present)
	assert.Equal(t, 1, calResp.Stats.Late)
	assert.Len(t, calResp.Calendar, 2)

	// Daily & Monthly reports using half-open timestamp range
	req = httptest.NewRequest(http.MethodGet, "/admin/reports/daily?date=2026-12-01&type=student&format=json", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.DailyReport(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var repResp handler.ReportData
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &repResp))
	assert.Equal(t, 1, repResp.TotalPresent)

	req = httptest.NewRequest(http.MethodGet, "/admin/reports/monthly?month=2026-12&type=student&format=json", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.MonthlyReport(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &repResp))
	assert.Equal(t, 1, repResp.TotalPresent)
	assert.Equal(t, 1, repResp.TotalLate)

	// Finance dashboard & transactions: mixed-case legacy method + inclusive date boundaries
	_, err = app.DB.Exec(`INSERT INTO payment_transactions (receipt_no, student_id, total_amount, method, paid_at) VALUES
		('KWT-BOUND-1', ?, 100000, 'QRIS', '2026-12-01 00:00:00'),
		('KWT-BOUND-2', ?, 150000, 'cash', '2026-12-31 23:59:59'),
		('KWT-BOUND-OUT', ?, 999000, 'transfer', '2027-01-01 00:00:00')`, studID, studID, studID)
	require.NoError(t, err)

	req = httptest.NewRequest(http.MethodGet, "/admin/finance/dashboard?preset=custom&start_date=2026-12-01&end_date=2026-12-31", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminGetFinanceDashboard(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var dash struct {
		Summary struct {
			IncomeInvoices float64 `json:"income_invoices"`
		} `json:"summary"`
		ByMethod map[string]float64 `json:"by_method"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dash))
	assert.Equal(t, 250000.0, dash.Summary.IncomeInvoices)
	assert.Equal(t, 100000.0, dash.ByMethod["qris"])
	assert.Equal(t, 150000.0, dash.ByMethod["cash"])

	req = httptest.NewRequest(http.MethodGet, "/admin/finance/transactions?start_date=2026-12-01&end_date=2026-12-31", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminListTransactions(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var txList struct {
		Data []struct {
			ReceiptNo string `json:"receipt_no"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &txList))
	assert.Len(t, txList.Data, 2)
}

func TestV2013_KeysetPaginationAndBatchTx(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()
	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()

	// 1. Keyset Pagination on Accounting Ledger
	for i := 1; i <= 5; i++ {
		ref := fmt.Sprintf("JRN-%d", i)
		_, err := app.DB.Exec(`INSERT INTO finance_journal_entries (tx_ref, entry_date, account_code, account_name, debit, credit, description)
			VALUES (?, '2026-12-05', '1101', 'Kas Tunai', 10000, 0, ?), (?, '2026-12-05', '1201', 'Piutang', 0, 10000, ?)`,
			ref, ref, ref, ref)
		require.NoError(t, err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/finance/ledger?limit=4", nil)
	rec := httptest.NewRecorder()
	require.NoError(t, handler.AdminGetAccountingLedger(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var ledPage1 struct {
		Data       []struct{ ID int `json:"id"` } `json:"data"`
		HasMore    bool                          `json:"has_more"`
		NextCursor *int64                        `json:"next_cursor"`
		IsBalanced bool                          `json:"is_balanced"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ledPage1))
	assert.Len(t, ledPage1.Data, 4)
	assert.True(t, ledPage1.HasMore)
	assert.True(t, ledPage1.IsBalanced)
	require.NotNil(t, ledPage1.NextCursor)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/finance/ledger?limit=4&cursor=%d", *ledPage1.NextCursor), nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminGetAccountingLedger(app.DB)(e.NewContext(req, rec)))
	var ledPage2 struct {
		Data    []struct{ ID int `json:"id"` } `json:"data"`
		HasMore bool                          `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ledPage2))
	assert.Len(t, ledPage2.Data, 4)
	assert.True(t, ledPage2.Data[0].ID < int(*ledPage1.NextCursor))

	// 2. Keyset Pagination on Finance Activity Logs
	for i := 1; i <= 3; i++ {
		_, err := app.DB.Exec(`INSERT INTO finance_activity_logs (actor, action, entity_type, entity_id, summary) VALUES ('admin', 'TEST_ACT', 'test', ?, ?)`, i, fmt.Sprintf("Log %d", i))
		require.NoError(t, err)
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/activity-logs?limit=2", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminListFinanceActivityLogs(app.DB)(e.NewContext(req, rec)))
	var actP1 struct {
		Data       []struct{ ID int `json:"id"` } `json:"data"`
		HasMore    bool                          `json:"has_more"`
		NextCursor *int64                        `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &actP1))
	assert.Len(t, actP1.Data, 2)
	assert.True(t, actP1.HasMore)
	require.NotNil(t, actP1.NextCursor)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/finance/activity-logs?limit=2&cursor=%d", *actP1.NextCursor), nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminListFinanceActivityLogs(app.DB)(e.NewContext(req, rec)))
	var actP2 struct {
		Data    []struct{ ID int `json:"id"` } `json:"data"`
		HasMore bool                          `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &actP2))
	assert.Len(t, actP2.Data, 1)
	assert.False(t, actP2.HasMore)

	// 3. Keyset Pagination on Daily Attendance
	for i := 1; i <= 3; i++ {
		_, err := app.DB.Exec(`INSERT INTO attendance_logs (rfid_uid, user_name, user_type, status, method, timestamp, date)
			VALUES (?, ?, 'Siswa', 'Datang', 'RFID', '2026-12-06 07:00:00', '2026-12-06')`,
			fmt.Sprintf("RF-%d", i), fmt.Sprintf("Siswa %d", i))
		require.NoError(t, err)
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/attendance/daily?date=2026-12-06&limit=2", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.GetDailyAttendance(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var attP1 struct {
		Success bool                          `json:"success"`
		Data    []struct{ ID int `json:"id"` } `json:"data"`
		Meta    struct {
			HasMore    bool   `json:"has_more"`
			NextCursor *int64 `json:"next_cursor"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &attP1))
	assert.True(t, attP1.Success)
	assert.Len(t, attP1.Data, 2)
	assert.True(t, attP1.Meta.HasMore)
	require.NotNil(t, attP1.Meta.NextCursor)

	// 4. Keyset Pagination on WhatsApp Logs
	for i := 1; i <= 3; i++ {
		_, err := app.DB.Exec(`INSERT INTO whatsapp_logs (target, message, status, response, timestamp) VALUES (?, 'Halo', 'success', 'ok', '2026-12-06 07:05:00')`, fmt.Sprintf("62811100%d", i))
		require.NoError(t, err)
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/wa-logs?limit=2", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.GetWhatsAppLogs(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var waP1 struct {
		Success bool                          `json:"success"`
		Data    []struct{ ID int `json:"id"` } `json:"data"`
		Meta    struct {
			HasMore    bool   `json:"has_more"`
			NextCursor *int64 `json:"next_cursor"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &waP1))
	assert.True(t, waP1.Success)
	assert.Len(t, waP1.Data, 2)
	assert.True(t, waP1.Meta.HasMore)
	require.NotNil(t, waP1.Meta.NextCursor)

	// 5. Keyset Pagination on Unified Audit Logs (IAM)
	for i := 1; i <= 3; i++ {
		_, err := app.DB.Exec(`INSERT INTO unified_audit_logs (actor_type, actor_id, actor_name, action, module, entity_type, entity_id, reason)
			VALUES ('user', 1, 'admin', 'UPDATE', 'finance', 'invoice', ?, 'test')`, i)
		require.NoError(t, err)
	}
	iamH := iam.NewHandler(app.DB)
	req = httptest.NewRequest(http.MethodGet, "/admin/iam/audit-logs?limit=2", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, iamH.ListAuditLogs(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var audP1 struct {
		Success bool                            `json:"success"`
		Data    []struct{ ID int64 `json:"id"` } `json:"data"`
		Meta    struct {
			HasMore    bool   `json:"has_more"`
			NextCursor *int64 `json:"next_cursor"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &audP1))
	assert.True(t, audP1.Success)
	assert.Len(t, audP1.Data, 2)
	assert.True(t, audP1.Meta.HasMore)

	// 6. Atomic AdminGenerateClassInvoices with batch discount resolution
	res, _ := app.DB.Exec(`INSERT INTO classes (name) VALUES ('XII RPL 2')`)
	clsID, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO students (nis, name, class_id, status) VALUES ('5001', 'Ayu', ?, 'active')`, clsID)
	sAyu, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO students (nis, name, class_id, status) VALUES ('5002', 'Budi', ?, 'active')`, clsID)
	sBudi, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO fee_types (name, default_amount, is_monthly, billing_cycle) VALUES ('SPP Batch', 250000, 1, 'monthly')`)
	ftID, _ := res.LastInsertId()
	_, _ = app.DB.Exec(`INSERT INTO student_fee_discounts (student_id, fee_type_id, academic_year, discount_type, discount_value, reason, is_active) VALUES (?, ?, '2026/2027', 'fixed', 50000, 'Yatim', 1)`, sAyu, ftID)

	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/generate", strings.NewReader(fmt.Sprintf(`{"class_id":%d,"fee_type_id":%d,"academic_year":"2026/2027","period":"2026-12"}`, clsID, ftID)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminGenerateClassInvoices(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)

	var ayuNet, budiNet float64
	require.NoError(t, app.DB.QueryRow(`SELECT amount FROM student_invoices WHERE student_id = ? AND fee_type_id = ?`, sAyu, ftID).Scan(&ayuNet))
	require.NoError(t, app.DB.QueryRow(`SELECT amount FROM student_invoices WHERE student_id = ? AND fee_type_id = ?`, sBudi, ftID).Scan(&budiNet))
	assert.Equal(t, 200000.0, ayuNet)
	assert.Equal(t, 250000.0, budiNet)
}

func TestV2014_PeriodSync_PromoteBridge_LegacyPointsMigration(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()
	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()

	// 1. Creating & activating an academic year automatically syncs semesters
	req := httptest.NewRequest(http.MethodPost, "/admin/academic-years", strings.NewReader(`{"name":"2027/2028","semester":1,"start_date":"2027-07-12","end_date":"2027-12-20","is_active":true}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	require.NoError(t, handler.AdminCreateAcademicYear(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusCreated, rec.Code)

	var createResp struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &createResp))
	require.Greater(t, createResp.ID, 0)

	var semAYID, semActive int
	var semName string
	require.NoError(t, app.DB.QueryRow(`SELECT academic_year_id, is_active, name FROM semesters WHERE academic_year = '2027/2028'`).Scan(&semAYID, &semActive, &semName))
	assert.Equal(t, createResp.ID, semAYID)
	assert.Equal(t, 1, semActive)
	assert.Equal(t, "Semester Ganjil", semName)

	// Re-activate ID 1 (2026/2027 sem 1) -> semesters must flip active flag accordingly
	req = httptest.NewRequest(http.MethodPost, "/admin/academic-years/1/activate", nil)
	rec = httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues("1")
	require.NoError(t, handler.AdminActivateAcademicYear(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var newSemActive, oldSemActive int
	require.NoError(t, app.DB.QueryRow(`SELECT is_active FROM semesters WHERE academic_year_id = ?`, createResp.ID).Scan(&newSemActive))
	require.NoError(t, app.DB.QueryRow(`SELECT is_active FROM semesters WHERE academic_year_id = 1`).Scan(&oldSemActive))
	assert.Equal(t, 0, newSemActive)
	assert.Equal(t, 1, oldSemActive)

	// 2. PromoteStudents bridge writes student_enrollments & updates students.class_id atomically
	res, _ := app.DB.Exec(`INSERT INTO classes (name) VALUES ('X RPL A'), ('XI RPL A')`)
	_ = res
	var clsX, clsXI int64
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM classes WHERE name = 'X RPL A'`).Scan(&clsX))
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM classes WHERE name = 'XI RPL A'`).Scan(&clsXI))
	res, err := app.DB.Exec(`INSERT INTO students (nis, name, class_id, status) VALUES ('6001', 'Zaki', ?, 'active')`, clsX)
	require.NoError(t, err)
	studID, _ := res.LastInsertId()

	req = httptest.NewRequest(http.MethodPost, "/admin/students/promote", strings.NewReader(fmt.Sprintf(`{"student_ids":[%d],"target_class_id":%d}`, studID, clsXI)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.PromoteStudents(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "true", rec.Header().Get("Deprecation"))

	var updatedClassID, enrollClassID int64
	var enrollStatus string
	require.NoError(t, app.DB.QueryRow(`SELECT class_id FROM students WHERE id = ?`, studID).Scan(&updatedClassID))
	require.NoError(t, app.DB.QueryRow(`SELECT class_id, status FROM student_enrollments WHERE student_id = ? AND academic_year = '2026/2027' AND semester = 1`, studID).Scan(&enrollClassID, &enrollStatus))
	assert.Equal(t, clsXI, updatedClassID)
	assert.Equal(t, clsXI, enrollClassID)
	assert.Equal(t, "active", enrollStatus)

	// 3. Migrate legacy student_points balances idempotently without deleting legacy rows
	res, err = app.DB.Exec(`INSERT INTO students (nis, name, class_id, status) VALUES ('6002', 'Lina', ?, 'active')`, clsXI)
	require.NoError(t, err)
	stud2ID, _ := res.LastInsertId()

	_, err = app.DB.Exec(`INSERT INTO student_points (student_id, points_change, description, recorded_by) VALUES
		(?, 40, 'Lomba', 'admin'), (?, -15, 'Telat', 'admin'),
		(?, -20, 'Pelanggaran', 'admin')`, studID, studID, stud2ID)
	require.NoError(t, err)

	ctx := context.Background()
	require.NoError(t, database.ConsolidatePeriodsAndLegacyPoints(ctx, app.DB, shared.DialectSQLite))
	require.NoError(t, database.ConsolidatePeriodsAndLegacyPoints(ctx, app.DB, shared.DialectSQLite))

	var ach1, viol2, legacyCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COALESCE(SUM(points), 0) FROM student_achievement_points WHERE student_id = ? AND recorded_by = 'legacy-migration-v2'`, studID).Scan(&ach1))
	require.NoError(t, app.DB.QueryRow(`SELECT COALESCE(SUM(points), 0) FROM student_violation_points WHERE student_id = ? AND recorded_by = 'legacy-migration-v2'`, stud2ID).Scan(&viol2))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_points WHERE student_id IN (?, ?)`, studID, stud2ID).Scan(&legacyCnt))
	assert.Equal(t, 25, ach1)
	assert.Equal(t, 20, viol2)
	assert.Equal(t, 3, legacyCnt)
}

func TestV2012_SecondarySargableQueriesAndLeaveTypes(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()
	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()

	res, err := app.DB.Exec(`INSERT INTO staff (nip, name, role) VALUES ('198901', 'Pak Budi', 'Guru')`)
	require.NoError(t, err)
	staffID, _ := res.LastInsertId()

	res, err = app.DB.Exec(`INSERT INTO classes (name) VALUES ('XI TKJ 2')`)
	require.NoError(t, err)
	classID, _ := res.LastInsertId()

	res, err = app.DB.Exec(`INSERT INTO students (nis, name, rfid_uid, class_id, status) VALUES ('7001', 'Nadia', 'RF-7001', ?, 'active')`, classID)
	require.NoError(t, err)
	studID, _ := res.LastInsertId()

	// 1. CheckRateLimit: count only today's UTC rows in student_achievement_points
	nowUTC := time.Now().UTC()
	yesterdayUTC := nowUTC.AddDate(0, 0, -1).Format("2006-01-02 15:04:05")
	todayUTC := nowUTC.Format("2006-01-02 15:04:05")
	_, err = app.DB.Exec(`INSERT INTO student_achievement_points (student_id, points, description, recorded_by, created_at) VALUES (?, 10, 'Kemarin', 'guru_x', ?), (?, 15, 'Hari Ini', 'guru_x', ?)`,
		studID, yesterdayUTC, studID, todayUTC)
	require.NoError(t, err)
	exceeded, todayCnt, err := handler.CheckRateLimit(app.DB, "guru_x", 1)
	require.NoError(t, err)
	assert.True(t, exceeded)
	assert.Equal(t, 1, todayCnt)

	// 2. SubmitAchievement: current-year category cap uses SARGable timestamp range
	res, err = app.DB.Exec(`INSERT INTO achievement_rules (code, category, category_code, name, points, is_active) VALUES ('PREST-01', 'Akademik', 'AKD', 'Juara Kelas', 25, 1)`)
	require.NoError(t, err)
	ruleID, _ := res.LastInsertId()
	_, err = app.DB.Exec(`INSERT INTO student_points (student_id, rule_id, points_change, description, timestamp, recorded_by) VALUES (?, ?, 190, 'Poin Tahun Ini', ?, 'admin'), (?, ?, 150, 'Poin Tahun Lalu', ?, 'admin')`,
		studID, ruleID, todayUTC, studID, ruleID, nowUTC.AddDate(-1, 0, 0).Format("2006-01-02 15:04:05"))
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/api/v2/achievements/submit", strings.NewReader(fmt.Sprintf(`{"student_id":%d,"rule_id":%d,"description":"Test Cap"}`, studID, ruleID)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	require.NoError(t, handler.SubmitAchievement(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusBadRequest, rec.Code) // 190 + 25 > 200 (last year's 150 excluded cleanly)

	// 3. GetEnglishProgressReport: SARGable month boundary on english_quests.date
	res, _ = app.DB.Exec(`INSERT INTO english_quests (date, title, xp_reward) VALUES ('2026-11-30', 'Nov', 10)`)
	qNov, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO english_quests (date, title, xp_reward) VALUES ('2026-12-01', 'Dec 1', 10)`)
	qDec1, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO english_quests (date, title, xp_reward) VALUES ('2026-12-31', 'Dec 31', 10)`)
	qDec2, _ := res.LastInsertId()
	res, _ = app.DB.Exec(`INSERT INTO english_quests (date, title, xp_reward) VALUES ('2027-01-01', 'Jan', 10)`)
	qJan, _ := res.LastInsertId()
	_, err = app.DB.Exec(`INSERT INTO english_submissions (student_id, quest_id, quest_type, status) VALUES (?, ?, 'written', 'approved'), (?, ?, 'written', 'approved'), (?, ?, 'written', 'pending'), (?, ?, 'written', 'approved')`,
		studID, qNov, studID, qDec1, studID, qDec2, studID, qJan)
	require.NoError(t, err)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/english/progress?month=12&year=2026&class_id=%d", classID), nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.GetEnglishProgressReport(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var engResp []struct {
		StudentID int `json:"student_id"`
		Approved  int `json:"approved"`
		TotalSub  int `json:"total_sub"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &engResp))
	require.Len(t, engResp, 1)
	assert.Equal(t, 1, engResp[0].Approved)
	assert.Equal(t, 2, engResp[0].TotalSub)

	// 4. PrayerReport: SARGable YYYY-MM range without strftime
	_, err = app.DB.Exec(`INSERT INTO prayer_logs (rfid_uid, name, prayer_type, date, status) VALUES
		('RF-7001', 'Nadia', 'Dzuhur', '2026-11-30', 'Hadir'),
		('RF-7001', 'Nadia', 'Dzuhur', '2026-12-06', 'Hadir'),
		('RF-7001', 'Nadia', 'Ashar', '2026-12-06', 'PMS'),
		('RF-7001', 'Nadia', 'Dzuhur', '2027-01-01', 'Hadir')`)
	require.NoError(t, err)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/prayer/report?class_id=%d&month=2026-12", classID), nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.PrayerReport(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var prayResp struct {
		Students []struct {
			Dzuhur int `json:"dzuhur"`
			PMS    int `json:"pms"`
		} `json:"students"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &prayResp))
	require.Len(t, prayResp.Students, 1)
	assert.Equal(t, 1, prayResp.Students[0].Dzuhur)
	assert.Equal(t, 1, prayResp.Students[0].PMS)

	// 5. GetHomeroomDashboardData: SARGable leave_type matching without LOWER()
	_, err = app.DB.Exec(`INSERT INTO homeroom_teachers (class_id, staff_id, academic_year, semester) VALUES (?, ?, '2026/2027', 1)`, classID, staffID)
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO student_leave_requests (student_id, leave_type, start_date, end_date, reason, status) VALUES
		(?, 'Sakit', '2026-12-01', '2026-12-01', 'Flu', 'approved'),
		(?, 'izin', '2026-12-02', '2026-12-02', 'Acara', 'approved'),
		(?, 'Sakit', '2026-12-03', '2026-12-03', 'Ditolak', 'rejected')`, studID, studID, studID)
	require.NoError(t, err)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/guru/homeroom/%d", classID), nil)
	rec = httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(staffID))
	c.SetParamNames("class_id")
	c.SetParamValues(strconv.FormatInt(classID, 10))
	require.NoError(t, handler.GetHomeroomDashboardData(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	var hrResp struct {
		Students []struct {
			AttSakit int `json:"att_sakit"`
			AttIzin  int `json:"att_izin"`
		} `json:"students"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &hrResp))
	require.Len(t, hrResp.Students, 1)
	assert.Equal(t, 1, hrResp.Students[0].AttSakit)
	assert.Equal(t, 1, hrResp.Students[0].AttIzin)
}
