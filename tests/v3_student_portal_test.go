package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/repository"
	"nibasuperapps/internal/version"
)

// epic8Session carries a real student_session cookie plus the CSRF double-submit
// token so every request travels through StudentAuth and the CSRF middleware
// exactly like the browser client (Epic 8 regression guard: the legacy suite
// set "student_id" on a bare Echo context and never exercised StudentAuth).
type epic8Session struct {
	cookie *http.Cookie
	csrf   *http.Cookie
}

func epic8LoginStudent(t *testing.T, e *echo.Echo, nis, pin string) *epic8Session {
	t.Helper()

	form := url.Values{"nis": {nis}, "pin": {pin}}
	req := httptest.NewRequest(http.MethodPost, "/api/student/login", strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "student login failed: %s", rec.Body.String())

	sess := &epic8Session{}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == handler.StudentSessionCookie && ck.Value != "" {
			sess.cookie = ck
		}
	}
	require.NotNil(t, sess.cookie, "student_session cookie must be issued on login")
	sess.csrf, _ = fetchCSRFCookieAndToken(t, e)
	require.NotNil(t, sess.csrf, "csrf_token cookie must be issued")
	return sess
}

func (s *epic8Session) do(t *testing.T, e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	req.AddCookie(s.cookie)
	if method != http.MethodGet && method != http.MethodHead {
		req.AddCookie(s.csrf)
		req.Header.Set("X-CSRF-Token", s.csrf.Value)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func epic8InsertID(t *testing.T, app *TestApp, query string, args ...any) int64 {
	t.Helper()
	res, err := app.DB.Exec(query, args...)
	require.NoError(t, err)
	id, err := res.LastInsertId()
	require.NoError(t, err)
	return id
}

func epic8Decode(t *testing.T, rec *httptest.ResponseRecorder, out any) {
	t.Helper()
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), out), "body: %s", rec.Body.String())
}

// epic8InvokeAdminCall calls a legacy admin handler directly (no RBAC context)
// purely to seed fixtures through the real business logic.
func epic8InvokeAdminCall(t *testing.T, h echo.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	require.NoError(t, h(echo.New().NewContext(req, rec)))
	return rec
}

func epic8SeedSIAKADFixtures(t *testing.T, app *TestApp) (studentAID, studentBID int64) {
	t.Helper()

	majorID := epic8InsertID(t, app, `INSERT INTO majors (code, name) VALUES ('RPL-E8', 'Rekayasa Perangkat Lunak')`)
	classID := epic8InsertID(t, app, `INSERT INTO classes (name, major_id, grade_level) VALUES ('XI RPL E8', ?, 'XI')`, majorID)
	staffID := epic8InsertID(t, app, `INSERT INTO staff (nip, name, role) VALUES ('198801', 'Pak Mentor E8', 'Guru')`)
	studentAID = epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31001', 'Siswa Epic8 A', ?, 'active')`, classID)
	studentBID = epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31002', 'Siswa Epic8 B', ?, 'active')`, classID)

	// Finance: one unpaid invoice + one receipt per student.
	ftID := epic8InsertID(t, app, `INSERT INTO fee_types (name, default_amount) VALUES ('SPP E8', 200000)`)
	epic8InsertID(t, app, `INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, period, amount, paid_amount, status, due_date)
		VALUES ('INV-E8-A', ?, ?, '2026-11', 200000, 0, 'unpaid', '2026-11-10')`, studentAID, ftID)
	epic8InsertID(t, app, `INSERT INTO payment_transactions (receipt_no, student_id, total_amount, method, paid_at)
		VALUES ('RC-E8-A', ?, 50000, 'cash', '2026-11-01 09:00:00')`, studentAID)
	epic8InsertID(t, app, `INSERT INTO payment_transactions (receipt_no, student_id, total_amount, method, paid_at)
		VALUES ('RC-E8-B', ?, 60000, 'cash', '2026-11-01 09:05:00')`, studentBID)

	// Savings balance for student A.
	rec := epic8InvokeAdminCall(t, handler.AdminSavingsTransaction(app.DB), http.MethodPost, "/admin/finance/savings/transaction",
		fmt.Sprintf(`{"student_id":%d,"tx_type":"deposit","amount":150000,"note":"Setor awal"}`, studentAID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Active exam period requiring a clean finance record.
	rec = epic8InvokeAdminCall(t, handler.AdminCreateExamPeriod(app.DB), http.MethodPost, "/admin/exam-periods",
		`{"title":"E8 SAS","exam_type":"SAS","start_date":"2026-12-01","end_date":"2026-12-10","is_active":true,"require_finance_clear":true,"max_unpaid_amount":0,"require_grade_clear":false,"min_task_completion_pct":0}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	// PKL placement for student A.
	rec = epic8InvokeAdminCall(t, handler.AdminCreatePKLIndustry(app.DB), http.MethodPost, "/admin/pkl/industries",
		`{"name":"PT Epic8 Tech","address":"Bandung","contact_person":"Bapak Adi","contact_phone":"08123456"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var ind struct {
		ID int `json:"id"`
	}
	epic8Decode(t, rec, &ind)
	rec = epic8InvokeAdminCall(t, handler.AdminCreatePKLPlacement(app.DB), http.MethodPost, "/admin/pkl/placements",
		fmt.Sprintf(`{"student_id":%d,"industry_id":%d,"mentor_staff_id":%d,"start_date":"2026-07-01","end_date":"2026-10-31"}`,
			studentAID, ind.ID, staffID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	return studentAID, studentBID
}

// TestV3Epic8_STD001_RealSession_SIAKADAndAlumniEndpoints drives the 11 handlers
// that previously asserted c.Get("student_id").(int) with a genuine
// student_session cookie. Before the fix every one of them received student_id 0.
func TestV3Epic8_STD001_RealSession_SIAKADAndAlumniEndpoints(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	repository.SeedSIAKADDefaults(app.DB)
	e := bootTestRouter(t, app)

	studentAID, _ := epic8SeedSIAKADFixtures(t, app)
	sessA := epic8LoginStudent(t, e, "31001", handler.StudentDefaultPIN)
	sessB := epic8LoginStudent(t, e, "31002", handler.StudentDefaultPIN)

	t.Run("student portal pages render dynamic canonical version without placeholder", func(t *testing.T) {
		expectedVer := version.String()
		for _, p := range []string{"/student/login"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), expectedVer)
			assert.NotContains(t, rec.Body.String(), "__APP_VERSION__")
		}
		appRec := sessA.do(t, e, http.MethodGet, "/student/app", "")
		require.Equal(t, http.StatusOK, appRec.Code)
		assert.Contains(t, appRec.Body.String(), expectedVer)
		assert.NotContains(t, appRec.Body.String(), "__APP_VERSION__")
	})

	t.Run("StudentAuth fails closed", func(t *testing.T) {
		anon := httptest.NewRecorder()
		e.ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/api/student/dashboard", nil))
		assert.Equal(t, http.StatusUnauthorized, anon.Code)

		epic8InsertID(t, app, `INSERT INTO student_sessions (token, student_id, expires_at) VALUES ('epic8-invalid', 'abc', datetime('now','+1 day'))`)
		req := httptest.NewRequest(http.MethodGet, "/api/student/dashboard", nil)
		req.AddCookie(&http.Cookie{Name: handler.StudentSessionCookie, Value: "epic8-invalid"})
		bad := httptest.NewRecorder()
		e.ServeHTTP(bad, req)
		assert.Equal(t, http.StatusUnauthorized, bad.Code, "non-numeric session student_id must be rejected")
	})

	t.Run("dashboard identifies the signed-in student", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/dashboard", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var dash struct {
			Student struct {
				ID  float64 `json:"id"`
				NIS string  `json:"nis"`
			} `json:"student"`
		}
		epic8Decode(t, rec, &dash)
		assert.Equal(t, float64(studentAID), dash.Student.ID)
		assert.Equal(t, "31001", dash.Student.NIS)
	})

	t.Run("1 payment receipt is owner-only", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/student/finance/receipt/RC-E8-A", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "Siswa Epic8 A")
		assert.Contains(t, rec.Body.String(), "RC-E8-A")

		rec = sessA.do(t, e, http.MethodGet, "/student/finance/receipt/RC-E8-B", "")
		assert.Equal(t, http.StatusForbidden, rec.Code, "another student's receipt must be forbidden")
	})

	t.Run("2 invoices belong to the signed-in student", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/invoices", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "INV-E8-A")

		rec = sessB.do(t, e, http.MethodGet, "/api/student/invoices", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "INV-E8-A", "student B must never see student A's invoices")
	})

	t.Run("3 report card print passes the student validity gate", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/student/report-card/print", "")
		assert.NotEqual(t, http.StatusBadRequest, rec.Code, "must not be rejected as invalid student: %s", rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Siswa tidak valid")
	})

	t.Run("4 published report cards list responds for the session", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/report-cards", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"data"`)
	})

	t.Run("5 PKL placement resolves for the session student", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/pkl", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			Placement *struct {
				StudentID int64 `json:"student_id"`
			} `json:"placement"`
		}
		epic8Decode(t, rec, &resp)
		require.NotNil(t, resp.Placement, "placement must be resolved for the signed-in student")
		assert.Equal(t, studentAID, resp.Placement.StudentID)
	})

	t.Run("6 PKL journal is created on the student's placement", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodPost, "/api/student/pkl/journals",
			`{"journal_date":"2026-07-05","activity":"Membuat API modul gudang"}`)
		assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

		var count int
		require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM pkl_journals j JOIN pkl_placements p ON p.id = j.placement_id WHERE p.student_id = ?`, studentAID).Scan(&count))
		assert.Equal(t, 1, count)
	})

	t.Run("7 exam card status evaluates the student's own finance", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/exam-card/status", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			Active     bool `json:"active"`
			Eligibility struct {
				FinanceOK    bool  `json:"finance_ok"`
				UnpaidAmount int64 `json:"unpaid_amount"`
			} `json:"eligibility"`
		}
		epic8Decode(t, rec, &resp)
		assert.True(t, resp.Active)
		assert.False(t, resp.Eligibility.FinanceOK, "student A's unpaid invoice must block finance clearance")
		assert.Equal(t, int64(200000), resp.Eligibility.UnpaidAmount)
	})

	t.Run("8 exam card print is gated by the student's eligibility", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/student/exam-card/print", "")
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "terkunci")
	})

	t.Run("9 savings balance belongs to the session student", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/savings", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			Balance float64 `json:"balance"`
		}
		epic8Decode(t, rec, &resp)
		assert.Equal(t, 150000.0, resp.Balance)

		rec = sessB.do(t, e, http.MethodGet, "/api/student/savings", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		epic8Decode(t, rec, &resp)
		assert.Equal(t, 0.0, resp.Balance, "student B must not inherit student A's balance")
	})

	t.Run("10 alumni tracer read is reachable for an active student", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/alumni-tracer", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				Eligible bool `json:"eligible"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &resp)
		assert.True(t, resp.Success)
		assert.False(t, resp.Data.Eligible, "active students are not alumni")
	})

	t.Run("11 alumni tracer update is rejected by business rule not by session", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodPut, "/api/student/alumni-tracer", `{"current_activity":"bekerja","graduation_year":2026}`)
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Sesi siswa tidak ditemukan")
	})
}

// TestV3Epic8_STD002_AnnouncementReadReceipts_Persist covers the server-side
// read receipts (announcement + portal broadcast), per-student isolation, and
// the Dual-Point v2 summary on the dashboard.
func TestV3Epic8_STD002_AnnouncementReadReceipts_And_PointsV2(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)

	studentAID := epic8InsertID(t, app, `INSERT INTO students (nis, name, status) VALUES ('31101', 'Siswa Notif A', 'active')`)
	epic8InsertID(t, app, `INSERT INTO students (nis, name, status) VALUES ('31102', 'Siswa Notif B', 'active')`)

	annID := epic8InsertID(t, app, `INSERT INTO announcements (title, message, status, created_at) VALUES ('Pengumuman Epic8', 'Isi pengumuman resmi', 'published', '2026-12-01 08:00:00')`)
	userID := epic8InsertID(t, app, `INSERT INTO users (username, password_hash, full_name) VALUES ('epic8_bc_admin', 'x', 'Admin Epic8')`)
	campaignID := epic8InsertID(t, app, `INSERT INTO broadcast_campaigns (title, channel, audience_filter_json, message_template, status, created_by_user_id, created_at)
		VALUES ('Broadcast Epic8', 'portal', '{}', 'Isi broadcast portal', 'completed', ?, '2026-12-02 08:00:00')`, userID)
	epic8InsertID(t, app, `INSERT INTO broadcast_recipients (campaign_id, recipient_type, recipient_id, target_address, status)
		VALUES (?, 'student', ?, 'student:31101', 'sent')`, campaignID, studentAID)

	epic8InsertID(t, app, `INSERT INTO student_achievement_points (student_id, points, description) VALUES (?, 85, 'Juara 1')`, studentAID)
	epic8InsertID(t, app, `INSERT INTO student_violation_points (student_id, points, description) VALUES (?, 5, 'Terlambat')`, studentAID)
	epic8InsertID(t, app, `INSERT INTO english_streaks (student_id, current_streak, longest_streak, total_xp, last_submit_date) VALUES (?, 1, 1, 420, date('now'))`, studentAID)

	sessA := epic8LoginStudent(t, e, "31101", handler.StudentDefaultPIN)
	sessB := epic8LoginStudent(t, e, "31102", handler.StudentDefaultPIN)

	type announcementItem struct {
		ID        float64 `json:"id"`
		Title     string  `json:"title"`
		Message   string  `json:"message"`
		IsRead    bool    `json:"is_read"`
		Source    string  `json:"source"`
		CreatedAt string  `json:"created_at"`
	}
	type dashboard struct {
		Announcements []announcementItem `json:"announcements"`
		PointsV2      struct {
			AchievementPoints int    `json:"achievement_points"`
			ViolationPoints   int    `json:"violation_points"`
			NetScore          int    `json:"net_score"`
			AchievementGrade  string `json:"achievement_grade"`
			ViolationLevel    string `json:"violation_level"`
			EnglishXP         int    `json:"english_xp"`
		} `json:"points_v2"`
	}
	load := func(t *testing.T, s *epic8Session) dashboard {
		t.Helper()
		rec := s.do(t, e, http.MethodGet, "/api/student/dashboard", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var d dashboard
		epic8Decode(t, rec, &d)
		return d
	}

	t.Run("dashboard merges announcements and targeted broadcasts with id and is_read", func(t *testing.T) {
		d := load(t, sessA)
		require.Len(t, d.Announcements, 2)

		assert.Equal(t, "broadcast", d.Announcements[0].Source, "newer broadcast must be listed first")
		assert.Equal(t, float64(campaignID), d.Announcements[0].ID)
		assert.Equal(t, "Broadcast Epic8", d.Announcements[0].Title)
		assert.False(t, d.Announcements[0].IsRead)

		assert.Equal(t, "announcement", d.Announcements[1].Source)
		assert.Equal(t, float64(annID), d.Announcements[1].ID)
		assert.False(t, d.Announcements[1].IsRead)

		// Student B is not a recipient of the campaign.
		db := load(t, sessB)
		require.Len(t, db.Announcements, 1)
		assert.Equal(t, "announcement", db.Announcements[0].Source)
	})

	t.Run("single announcement read receipt persists and stays isolated", func(t *testing.T) {
		path := "/api/student/announcement/" + strconv.FormatInt(annID, 10) + "/read"
		rec := sessA.do(t, e, http.MethodPost, path, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		d := load(t, sessA)
		require.Len(t, d.Announcements, 2)
		assert.True(t, d.Announcements[1].IsRead, "read state must survive a reload")
		assert.False(t, d.Announcements[0].IsRead, "other items stay unread")

		var count int
		require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_announcement_reads WHERE student_id = ? AND announcement_id = ?`, studentAID, annID).Scan(&count))
		assert.Equal(t, 1, count)

		assert.False(t, load(t, sessB).Announcements[0].IsRead, "read receipts are per student")
	})

	t.Run("broadcast read receipt requires targeting", func(t *testing.T) {
		campaignPath := "/api/student/announcement/" + strconv.FormatInt(campaignID, 10) + "/read?source=broadcast"
		rec := sessB.do(t, e, http.MethodPost, campaignPath, "")
		assert.Equal(t, http.StatusNotFound, rec.Code, "non-recipient must not mark a broadcast as read")

		rec = sessA.do(t, e, http.MethodPost, campaignPath, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.True(t, load(t, sessA).Announcements[0].IsRead)
	})

	t.Run("invalid read targets are rejected", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodPost, "/api/student/announcement/999999/read", "")
		assert.Equal(t, http.StatusNotFound, rec.Code)

		rec = sessA.do(t, e, http.MethodPost, "/api/student/announcement/abc/read", "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("read-all marks every reachable item", func(t *testing.T) {
		rec := sessB.do(t, e, http.MethodPost, "/api/student/announcements/read-all", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		d := load(t, sessB)
		require.Len(t, d.Announcements, 1)
		assert.True(t, d.Announcements[0].IsRead)
	})

	t.Run("read receipts require CSRF token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/student/announcement/"+strconv.FormatInt(annID, 10)+"/read", nil)
		req.AddCookie(sessB.cookie)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code, "mutating student endpoints must stay CSRF protected")
	})

	t.Run("dashboard exposes the Dual-Point v2 summary", func(t *testing.T) {
		d := load(t, sessA)
		assert.Equal(t, 85, d.PointsV2.AchievementPoints)
		assert.Equal(t, 5, d.PointsV2.ViolationPoints)
		assert.Equal(t, 80, d.PointsV2.NetScore)
		assert.Equal(t, 420, d.PointsV2.EnglishXP)
		assert.NotEmpty(t, d.PointsV2.AchievementGrade)
		assert.NotEmpty(t, d.PointsV2.ViolationLevel)

		d = load(t, sessB)
		assert.Equal(t, 0, d.PointsV2.AchievementPoints)
		assert.Equal(t, 0, d.PointsV2.NetScore)
	})
}

// TestV3Epic8_Phase1_GatewayCheckout_Agenda_And_DashboardSummary verifies the
// Phase 1 backend contracts used by the upgraded Student Portal UI:
// - Dashboard unpaid_summary, upcoming_agenda_count, portal_mode, and broadcast template rendering
// - Student Payment Gateway order creation/listing + cross-student anti-IDOR
// - Unified student agenda (/api/student/agenda) and LMS notification read-all
func TestV3Epic8_Phase1_GatewayCheckout_Agenda_And_DashboardSummary(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)

	majorID := epic8InsertID(t, app, `INSERT INTO majors (code, name) VALUES ('TKJ-E8', 'Teknik Komputer & Jaringan')`)
	classID := epic8InsertID(t, app, `INSERT INTO classes (name, major_id, grade_level) VALUES ('XI TKJ 1', ?, 'XI')`, majorID)
	staffID := epic8InsertID(t, app, `INSERT INTO staff (nip, name, role) VALUES ('199002', 'Bu Guru E8', 'Guru')`)
	subjID := epic8InsertID(t, app, `INSERT INTO subjects (code, name, category) VALUES ('NET-E8', 'Jaringan Dasar', 'kejuruan')`)
	assignID := epic8InsertID(t, app, `INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, '2026/2027', 1)`, staffID, subjID, classID)

	studentAID := epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31201', 'Siswa Phase1 A', ?, 'active')`, classID)
	studentBID := epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31202', 'Siswa Phase1 B', ?, 'active')`, classID)

	ftID := epic8InsertID(t, app, `INSERT INTO fee_types (name, default_amount) VALUES ('SPP Phase1', 250000)`)
	invAID := epic8InsertID(t, app, `INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, period, amount, paid_amount, status, due_date)
		VALUES ('INV-P1-A', ?, ?, '2026-12', 250000, 50000, 'partial', '2026-12-20')`, studentAID, ftID)
	invBID := epic8InsertID(t, app, `INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, period, amount, paid_amount, status, due_date)
		VALUES ('INV-P1-B', ?, ?, '2026-12', 300000, 0, 'unpaid', '2026-12-20')`, studentBID, ftID)

	today := time.Now().Format("2006-01-02")
	inTwoDays := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	inFiveDays := time.Now().AddDate(0, 0, 5).Format("2006-01-02")

	epic8InsertID(t, app, `INSERT INTO academic_calendar_events (academic_year, semester, title, category, start_date, end_date, is_published)
		VALUES ('2026/2027', 1, 'Ujian Praktik E8', 'exam', ?, ?, 1)`, inTwoDays, inTwoDays)
	epic8InsertID(t, app, `INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date, is_published)
		VALUES (?, 1, 'Routing Statis', ?, 1)`, assignID, inFiveDays)

	userID := epic8InsertID(t, app, `INSERT INTO users (username, password_hash, full_name) VALUES ('epic8_p1_admin', 'x', 'Admin P1')`)
	campID := epic8InsertID(t, app, `INSERT INTO broadcast_campaigns (title, channel, audience_filter_json, message_template, status, created_by_user_id, created_at)
		VALUES ('Tagihan Desember', 'portal', '{}', 'Halo {{nama}} ({{kelas}}), sisa tagihan {{tunggakan}}.', 'completed', ?, CURRENT_TIMESTAMP)`, userID)
	epic8InsertID(t, app, `INSERT INTO broadcast_recipients (campaign_id, recipient_type, recipient_id, target_address, status)
		VALUES (?, 'student', ?, 'student:31201', 'sent')`, campID, studentAID)

	epic8InsertID(t, app, `INSERT INTO notifications (recipient_type, recipient_id, title, message, notif_type, ref_id, is_read)
		VALUES ('student', ?, 'Tugas Baru', 'Kerjakan modul routing', 'assignment', 1, 0)`, studentAID)

	sessA := epic8LoginStudent(t, e, "31201", handler.StudentDefaultPIN)
	sessB := epic8LoginStudent(t, e, "31202", handler.StudentDefaultPIN)

	t.Run("dashboard includes unpaid_summary, upcoming_agenda_count, portal_mode, and rendered broadcast", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/dashboard", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var payload struct {
			PortalMode          string `json:"portal_mode"`
			UpcomingAgendaCount int    `json:"upcoming_agenda_count"`
			UnpaidSummary       struct {
				UnpaidCount       int   `json:"unpaid_count"`
				TotalUnpaidAmount int64 `json:"total_unpaid_amount"`
			} `json:"unpaid_summary"`
			Announcements []struct {
				Source  string `json:"source"`
				Message string `json:"message"`
			} `json:"announcements"`
		}
		epic8Decode(t, rec, &payload)
		assert.Equal(t, "student", payload.PortalMode)
		assert.Equal(t, 1, payload.UnpaidSummary.UnpaidCount)
		assert.Equal(t, int64(200000), payload.UnpaidSummary.TotalUnpaidAmount)
		assert.Equal(t, 2, payload.UpcomingAgendaCount)
		require.NotEmpty(t, payload.Announcements)
		assert.Equal(t, "Halo Siswa Phase1 A (XI TKJ 1), sisa tagihan Rp 200000.", payload.Announcements[0].Message)
	})

	t.Run("student gateway checkout creates order and blocks cross-student IDOR", func(t *testing.T) {
		spoofBody := fmt.Sprintf(`{"provider":"local_sandbox","channel":"qris","payer_id":%d,"items":[{"invoice_id":%d,"amount":300000}]}`, studentBID, invBID)
		rec := sessA.do(t, e, http.MethodPost, "/api/student/finance/gateway/orders", spoofBody)
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

		createBody := fmt.Sprintf(`{"provider":"local_sandbox","channel":"va_bri","items":[{"invoice_id":%d,"amount":200000}]}`, invAID)
		rec = sessA.do(t, e, http.MethodPost, "/api/student/finance/gateway/orders", createBody)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

		var created struct {
			Data struct {
				OrderRef    string `json:"order_ref"`
				Channel     string `json:"channel"`
				VANumber    string `json:"va_number"`
				GrossAmount int64  `json:"gross_amount"`
				TotalAmount int64  `json:"total_amount"`
				Status      string `json:"status"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &created)
		assert.NotEmpty(t, created.Data.OrderRef)
		assert.Equal(t, "va_bri", created.Data.Channel)
		assert.NotEmpty(t, created.Data.VANumber)
		assert.Equal(t, int64(200000), created.Data.GrossAmount)
		assert.Equal(t, "pending", created.Data.Status)

		rec = sessA.do(t, e, http.MethodGet, "/api/student/finance/gateway/orders?limit=10", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var listResp struct {
			Data struct {
				Items []struct {
					OrderRef string `json:"order_ref"`
				} `json:"items"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &listResp)
		require.Len(t, listResp.Data.Items, 1)
		assert.Equal(t, created.Data.OrderRef, listResp.Data.Items[0].OrderRef)

		// Student B does not see Student A's gateway orders.
		rec = sessB.do(t, e, http.MethodGet, "/api/student/finance/gateway/orders?limit=10", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var listB struct {
			Data struct {
				Items []struct {
					OrderRef string `json:"order_ref"`
				} `json:"items"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &listB)
		assert.Empty(t, listB.Data.Items)
	})

	t.Run("unified student agenda and LMS notifications read-all work via session", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, fmt.Sprintf("/api/student/agenda?start=%s&end=%s", today, inFiveDays), "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var events []struct {
			Title     string `json:"title"`
			EventType string `json:"event_type"`
		}
		epic8Decode(t, rec, &events)
		require.Len(t, events, 2)

		rec = sessA.do(t, e, http.MethodPost, "/api/student/notifications/read-all", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		rec = sessA.do(t, e, http.MethodGet, "/api/student/notifications", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var notifs []struct {
			IsRead bool `json:"is_read"`
		}
		epic8Decode(t, rec, &notifs)
		require.Len(t, notifs, 1)
		assert.True(t, notifs[0].IsRead)
	})
}

// TestV3Epic8_Phase2_AcademicHighlights_PKLV2_Ekskul_PointsV2 covers Phase 2:
// - STD-007: GET /api/student/academic-highlights (e-Rapor V2, TP batch, targets, P5 sub-elements, UKK/BNSP)
// - STD-008: GET /api/student/pkl (PKL V2 industry/DUDI/attendance attributes)
// - STD-009: GET/POST /api/student/extracurriculars (+ concurrent quota anti-overbook) & GET /api/student/points/v2
func TestV3Epic8_Phase2_AcademicHighlights_PKLV2_Ekskul_PointsV2(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)

	// Ensure a single active academic year ('2026/2027', semester 1) for Phase 2 queries.
	_, _ = app.DB.Exec(`UPDATE academic_years SET is_active = 0`)
	_, _ = app.DB.Exec(`INSERT OR IGNORE INTO academic_years (name, semester, is_active) VALUES ('2026/2027', 1, 1)`)
	_, _ = app.DB.Exec(`UPDATE academic_years SET is_active = 1 WHERE name = '2026/2027' AND semester = 1`)
	var ayID int64
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM academic_years WHERE name = '2026/2027' AND semester = 1`).Scan(&ayID))

	majorID := epic8InsertID(t, app, `INSERT INTO majors (code, name) VALUES ('RPL-P2', 'Rekayasa Perangkat Lunak')`)
	classID := epic8InsertID(t, app, `INSERT INTO classes (name, major_id, grade_level) VALUES ('XII RPL P2', ?, 'XII')`, majorID)
	staffID := epic8InsertID(t, app, `INSERT INTO staff (nip, name, role) VALUES ('198910', 'Pak Pembina P2', 'Guru')`)
	subjID := epic8InsertID(t, app, `INSERT INTO subjects (code, name, category) VALUES ('PBO-P2', 'Pemrograman Berorientasi Objek', 'kejuruan')`)
	assignID := epic8InsertID(t, app, `INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, '2026/2027', 1)`, staffID, subjID, classID)

	studentAID := epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31301', 'Siswa Phase2 A', ?, 'active')`, classID)
	studentBID := epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31302', 'Siswa Phase2 B', ?, 'active')`, classID)

	// STD-007 fixtures: subject_grades, TP scores, grade targets, P5 sub-elements, external assessments.
	epic8InsertID(t, app, `INSERT INTO subject_grades (student_id, assignment_id, final_score, highest_achievement_desc, lowest_achievement_desc, erapor_sync_status, status)
		VALUES (?, ?, 88.5, 'Sangat menguasai konsep OOP & enkapsulasi', 'Perlu penguatan pada pola desain factory', 'synced', 'published')`, studentAID, assignID)
	tpID := epic8InsertID(t, app, `INSERT INTO learning_objectives (subject_id, academic_year_id, grade_level, phase, element_name, tp_code, description)
		VALUES (?, ?, 'XII', 'F', 'Pemrograman', 'TP-01', 'Menerapkan inheritance dan polymorphism')`, subjID, ayID)
	planID := epic8InsertID(t, app, `INSERT INTO assessment_plans (assignment_id, academic_year_id, assessment_category, title, weight)
		VALUES (?, ?, 'sumatif_lingkup_materi', 'Sumatif OOP 1', 1.0)`, assignID, ayID)
	epic8InsertID(t, app, `INSERT INTO student_tp_scores (student_id, assessment_plan_id, tp_id, score, is_achieved)
		VALUES (?, ?, ?, 90.0, 1)`, studentAID, planID, tpID)
	epic8InsertID(t, app, `INSERT INTO student_grade_targets (student_id, subject_id, academic_year_id, baseline_score, target_score, notes)
		VALUES (?, ?, ?, 75.0, 85.0, 'Target tuntas KKTP')`, studentAID, subjID, ayID)

	p5ID := epic8InsertID(t, app, `INSERT INTO p5_projects (academic_year, semester, title, theme) VALUES ('2026/2027', 1, 'Aplikasi Desa Digital', 'Kebekerjaan')`)
	subElID := epic8InsertID(t, app, `INSERT INTO p5_sub_elements (project_id, dimension_code, element_name, sub_element_name)
		VALUES (?, 'mandiri', 'Regulasi Diri', 'Menunjukkan inisiatif dan bekerja secara mandiri')`, p5ID)
	epic8InsertID(t, app, `INSERT INTO p5_student_sub_element_scores (sub_element_id, student_id, achievement_level, notes)
		VALUES (?, ?, 'SB', 'Aktif memimpin tim')`, subElID, studentAID)

	epic8InsertID(t, app, `INSERT INTO external_assessments (student_id, academic_year_id, assessment_type, title, organizer, score, predicate, certificate_no, assessed_at)
		VALUES (?, ?, 'UKK', 'Uji Kompetensi RPL Level II', 'BNSP / LSP P1', 92.0, 'Kompeten', 'CERT-RPL-001', '2026-11-20')`, studentAID, ayID)

	// STD-008 fixtures: PKL V2 columns.
	indID := epic8InsertID(t, app, `INSERT INTO pkl_industries (name, address, industry_sector, city, mou_number)
		VALUES ('PT Teknologi Bogor', 'Jl. Pajajaran 10', 'Teknologi Informasi', 'Bogor', 'MOU-2026-01')`)
	epic8InsertID(t, app, `INSERT INTO pkl_placements (
		student_id, industry_id, mentor_staff_id, academic_year, start_date, end_date,
		sk_number, dudi_instructor_name, dudi_instructor_phone, dudi_score, school_score, final_score, predicate,
		att_present_days, att_sick_days, att_absent_days, competency_desc, report_signatory
	) VALUES (?, ?, ?, '2026/2027', '2026-07-01', '2026-10-31', 'SK-PKL-09', 'Mas Hendra', '0812999888', 94.0, 88.0, 92.2, 'A', 84, 2, 0, 'Mengembangkan REST API produksi', 'kepsek')`,
		studentAID, indID, staffID)

	// STD-009 fixtures: Extracurriculars (one enrolled, one quota=1 for race test) + Dual-Point V2.
	ekJoinedID := epic8InsertID(t, app, `INSERT INTO extracurriculars (name, coach_staff_id, max_quota, category, schedule_info, is_active)
		VALUES ('IT Club E8', ?, 20, 'teknologi', 'Jumat 15:00', 1)`, staffID)
	ekLimitedID := epic8InsertID(t, app, `INSERT INTO extracurriculars (name, coach_staff_id, max_quota, category, schedule_info, is_active)
		VALUES ('Robotika Kuota 1', ?, 1, 'teknologi', 'Sabtu 09:00', 1)`, staffID)
	epic8InsertID(t, app, `INSERT INTO extracurricular_enrollments (extracurricular_id, student_id, academic_year_id, status)
		VALUES (?, ?, ?, 'active')`, ekJoinedID, studentAID, ayID)
	epic8InsertID(t, app, `INSERT INTO extracurricular_attendances (extracurricular_id, session_date, student_id, status)
		VALUES (?, '2026-11-07', ?, 'H'), (?, '2026-11-14', ?, 'S')`, ekJoinedID, studentAID, ekJoinedID, studentAID)

	achRuleID := epic8InsertID(t, app, `INSERT INTO achievement_rules (code, category, category_code, name, points) VALUES ('ACH-E8', 'Akademik', 'AKD', 'Juara LKS', 80)`)
	violRuleID := epic8InsertID(t, app, `INSERT INTO violation_rules (code, category, category_code, name, points_1) VALUES ('VIO-E8', 'Kedisiplinan', 'DIS', 'Terlambat Apel', 10)`)
	epic8InsertID(t, app, `INSERT INTO student_achievement_points (student_id, rule_id, points, description, recorded_by, academic_year)
		VALUES (?, ?, 80, 'Juara LKS Provinsi', 'Admin', '2026/2027')`, studentAID, achRuleID)
	epic8InsertID(t, app, `INSERT INTO student_violation_points (student_id, rule_id, occurrence, points, description, recorded_by, academic_year)
		VALUES (?, ?, 1, 10, 'Terlambat 1x', 'Admin', '2026/2027')`, studentAID, violRuleID)
	epic8InsertID(t, app, `INSERT INTO student_achievement_points (student_id, rule_id, points, description, recorded_by, academic_year)
		VALUES (?, ?, 25, 'Poin Siswa B', 'Admin', '2026/2027')`, studentBID, achRuleID)

	sessA := epic8LoginStudent(t, e, "31301", handler.StudentDefaultPIN)
	sessB := epic8LoginStudent(t, e, "31302", handler.StudentDefaultPIN)

	t.Run("STD-007 academic-highlights returns e-Rapor TP, targets, P5 sub-elements, and external assessments", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/academic-highlights", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var resp struct {
			Data struct {
				AcademicYear        string `json:"academic_year"`
				Semester            int    `json:"semester"`
				SubjectAchievements []struct {
					SubjectName            string  `json:"subject_name"`
					FinalScore             float64 `json:"final_score"`
					HighestAchievementDesc string  `json:"highest_achievement_desc"`
					LowestAchievementDesc  string  `json:"lowest_achievement_desc"`
					ERaporSyncStatus       string  `json:"erapor_sync_status"`
					TPScores               []struct {
						TPCode     string  `json:"tp_code"`
						Score      float64 `json:"score"`
						IsAchieved bool    `json:"is_achieved"`
					} `json:"tp_scores"`
				} `json:"subject_achievements"`
				GradeTargets []struct {
					SubjectName  string  `json:"subject_name"`
					TargetScore  float64 `json:"target_score"`
					CurrentScore float64 `json:"current_score"`
					Gap          float64 `json:"gap"`
				} `json:"grade_targets"`
				P5SubElements []struct {
					ProjectTitle     string `json:"project_title"`
					AchievementLevel string `json:"achievement_level"`
				} `json:"p5_sub_elements"`
				ExternalAssessments []struct {
					AssessmentType string `json:"assessment_type"`
					CertificateNo  string `json:"certificate_no"`
					Predicate      string `json:"predicate"`
				} `json:"external_assessments"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &resp)
		assert.Equal(t, "2026/2027", resp.Data.AcademicYear)
		require.Len(t, resp.Data.SubjectAchievements, 1)
		assert.Equal(t, "synced", resp.Data.SubjectAchievements[0].ERaporSyncStatus)
		assert.Contains(t, resp.Data.SubjectAchievements[0].HighestAchievementDesc, "OOP")
		require.Len(t, resp.Data.SubjectAchievements[0].TPScores, 1)
		assert.Equal(t, "TP-01", resp.Data.SubjectAchievements[0].TPScores[0].TPCode)

		require.Len(t, resp.Data.GradeTargets, 1)
		assert.Equal(t, 88.5, resp.Data.GradeTargets[0].CurrentScore)
		assert.Equal(t, 3.5, resp.Data.GradeTargets[0].Gap)

		require.Len(t, resp.Data.P5SubElements, 1)
		assert.Equal(t, "SB", resp.Data.P5SubElements[0].AchievementLevel)

		require.Len(t, resp.Data.ExternalAssessments, 1)
		assert.Equal(t, "CERT-RPL-001", resp.Data.ExternalAssessments[0].CertificateNo)
	})

	t.Run("STD-008 PKL endpoint returns V2 DUDI scores, instructor, and attendance", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/pkl", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var resp struct {
			Placement struct {
				IndustrySector      string  `json:"industry_sector"`
				City                string  `json:"city"`
				MoUNumber           string  `json:"mou_number"`
				SKNumber            string  `json:"sk_number"`
				DUDIInstructorName  string  `json:"dudi_instructor_name"`
				DUDIInstructorPhone string  `json:"dudi_instructor_phone"`
				DUDIScore           float64 `json:"dudi_score"`
				SchoolScore         float64 `json:"school_score"`
				FinalScore          float64 `json:"final_score"`
				AttPresentDays      int     `json:"att_present_days"`
				AttSickDays         int     `json:"att_sick_days"`
				CompetencyDesc      string  `json:"competency_desc"`
			} `json:"placement"`
		}
		epic8Decode(t, rec, &resp)
		assert.Equal(t, "Teknologi Informasi", resp.Placement.IndustrySector)
		assert.Equal(t, "Bogor", resp.Placement.City)
		assert.Equal(t, "MOU-2026-01", resp.Placement.MoUNumber)
		assert.Equal(t, "SK-PKL-09", resp.Placement.SKNumber)
		assert.Equal(t, "Mas Hendra", resp.Placement.DUDIInstructorName)
		assert.Equal(t, 94.0, resp.Placement.DUDIScore)
		assert.Equal(t, 88.0, resp.Placement.SchoolScore)
		assert.Equal(t, 84, resp.Placement.AttPresentDays)
		assert.Equal(t, 2, resp.Placement.AttSickDays)
		assert.Contains(t, resp.Placement.CompetencyDesc, "REST API")
	})

	t.Run("STD-009 extracurriculars attendances, self-enroll toggle, and concurrent anti-overbook", func(t *testing.T) {
		body := fmt.Sprintf(`{"extracurricular_id":%d}`, ekLimitedID)
		rec := sessA.do(t, e, http.MethodPost, "/api/student/extracurriculars/enroll", body)
		assert.Equal(t, http.StatusForbidden, rec.Code, "self-enroll must fail when disabled")

		_, err := app.DB.Exec(`INSERT INTO school_settings (setting_key, setting_value) VALUES ('allow_student_ekskul_enroll', 'true')
			ON CONFLICT(setting_key) DO UPDATE SET setting_value = 'true'`)
		require.NoError(t, err)

		// Concurrent race on quota=1 between Student A and Student B.
		var wg sync.WaitGroup
		codes := make([]int, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			codes[0] = sessA.do(t, e, http.MethodPost, "/api/student/extracurriculars/enroll", body).Code
		}()
		go func() {
			defer wg.Done()
			codes[1] = sessB.do(t, e, http.MethodPost, "/api/student/extracurriculars/enroll", body).Code
		}()
		wg.Wait()

		createdCnt, conflictCnt := 0, 0
		for _, c := range codes {
			if c == http.StatusCreated {
				createdCnt++
			} else if c == http.StatusConflict {
				conflictCnt++
			}
		}
		assert.Equal(t, 1, createdCnt, "exactly 1 student may claim the single quota slot: %v", codes)
		assert.Equal(t, 1, conflictCnt, "second student must receive 409 Conflict: %v", codes)

		rec = sessA.do(t, e, http.MethodGet, "/api/student/extracurriculars", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var ekResp struct {
			Data struct {
				CanSelfEnroll bool `json:"can_self_enroll"`
				Enrolled      []struct {
					Name       string `json:"name"`
					Attendance struct {
						Present       int `json:"present"`
						Sick          int `json:"sick"`
						TotalSessions int `json:"total_sessions"`
					} `json:"attendance"`
				} `json:"enrolled"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &ekResp)
		assert.True(t, ekResp.Data.CanSelfEnroll)
		require.NotEmpty(t, ekResp.Data.Enrolled)
		var foundIT bool
		for _, item := range ekResp.Data.Enrolled {
			if item.Name == "IT Club E8" {
				foundIT = true
				assert.Equal(t, 1, item.Attendance.Present)
				assert.Equal(t, 1, item.Attendance.Sick)
				assert.Equal(t, 2, item.Attendance.TotalSessions)
			}
		}
		assert.True(t, foundIT)
	})

	t.Run("STD-009 points/v2 returns authenticated student Dual-Point breakdown", func(t *testing.T) {
		rec := sessA.do(t, e, http.MethodGet, "/api/student/points/v2", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var resp struct {
			Data struct {
				AchievementPoints    int    `json:"achievement_points"`
				ViolationPoints      int    `json:"violation_points"`
				NetScore             int    `json:"net_score"`
				AchievementGrade     string `json:"achievement_grade"`
				ViolationLevel       string `json:"violation_level"`
				AchievementBreakdown []struct {
					Category string `json:"category"`
					Points   int    `json:"points"`
				} `json:"achievement_breakdown"`
				ViolationBreakdown []struct {
					Category string `json:"category"`
					Points   int    `json:"points"`
				} `json:"violation_breakdown"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &resp)
		assert.Equal(t, 80, resp.Data.AchievementPoints)
		assert.Equal(t, 10, resp.Data.ViolationPoints)
		assert.Equal(t, 70, resp.Data.NetScore)
		assert.Contains(t, resp.Data.AchievementGrade, "Pancawaluya Utama")
		assert.Contains(t, resp.Data.ViolationLevel, "Teguran Lisan")
		require.Len(t, resp.Data.AchievementBreakdown, 1)
		assert.Equal(t, "Akademik", resp.Data.AchievementBreakdown[0].Category)
		require.Len(t, resp.Data.ViolationBreakdown, 1)
		assert.Equal(t, "Kedisiplinan", resp.Data.ViolationBreakdown[0].Category)
	})
}

// TestV3Epic8_Phase3_Dapodik_UUPDP_And_AlumniMode verifies Phase 3:
// - STD-010: Dapodik 360° read-only profile, masked guardian phones, KIP/PIP flags, zero raw NIK/No.KK/rekening
// - STD-011: Medical Safety card + active exemptions + CRITICAL UU PDP leak guard (wellbeing/UKS/disciplinary)
// - STD-012: Alumni (graduated) login, Tracer Study GET/PUT, archive reads, and 403 on active-student routes
func TestV3Epic8_Phase3_Dapodik_UUPDP_And_AlumniMode(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	e := bootTestRouter(t, app)

	majorID := epic8InsertID(t, app, `INSERT INTO majors (code, name) VALUES ('TKJ-P3', 'Teknik Komputer & Jaringan')`)
	classID := epic8InsertID(t, app, `INSERT INTO classes (name, major_id, grade_level) VALUES ('XII TKJ P3', ?, 'XII')`, majorID)
	userID := epic8InsertID(t, app, `INSERT INTO users (username, password_hash, full_name) VALUES ('bk_p3_admin', 'x', 'Guru BK P3')`)

	studentID := epic8InsertID(t, app, `
		INSERT INTO students (nis, nisn, nik, name, nickname, gender, birth_place, birth_date, email, class_id, major_id, status)
		VALUES ('31401', '0081234567', '3271019999888877', 'Siswa Phase3 Aktif', 'P3', 'L', 'Bogor', '2008-05-12', 'p3@niba.sch.id', ?, ?, 'active')`,
		classID, majorID)
	graduatedID := epic8InsertID(t, app, `
		INSERT INTO students (nis, nisn, name, class_id, major_id, status)
		VALUES ('31402', '0077654321', 'Alumni Lulus P3', ?, ?, 'graduated')`, classID, majorID)
	epic8InsertID(t, app, `INSERT INTO students (nis, name, class_id, status) VALUES ('31403', 'Siswa Mutasi P3', ?, 'mutasi')`, classID)

	// STD-010 fixtures
	epic8InsertID(t, app, `INSERT INTO student_dapodik_profiles (student_id, no_kk, religion, citizenship, address_street, rt, rw, kelurahan, kecamatan, city, province, postal_code, residence_type, transportation_mode)
		VALUES (?, '3271011122334455', 'Islam', 'WNI', 'Jl. Merdeka No. 9', '01', '02', 'Paledang', 'Bogor Tengah', 'Kota Bogor', 'Jawa Barat', '16122', 'Bersama Orang Tua', 'Angkutan Umum')`, studentID)
	guardID := epic8InsertID(t, app, `INSERT INTO guardians (nik, full_name, phone, is_portal_active) VALUES ('3271010000111122', 'Bapak Wali P3', '081234567890', 1)`)
	epic8InsertID(t, app, `INSERT INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact, is_billing_contact) VALUES (?, ?, 'ayah_kandung', 1, 1)`, studentID, guardID)
	epic8InsertID(t, app, `INSERT INTO student_welfare_programs (student_id, has_kip, kip_number, kip_name, is_pip_eligible, pip_eligibility_reason, pip_bank_account_no)
		VALUES (?, 1, 'KIP-001', 'Siswa P3 KIP', 1, 'Pemegang KIP aktif', '998877665544')`, studentID)

	// STD-011 fixtures: safe medical card + active/inactive exemptions + sensitive UU PDP secrets
	epic8InsertID(t, app, `INSERT INTO student_medical_profiles (student_id, blood_type, rhesus, allergies, chronic_conditions, medication_permission, emergency_notes)
		VALUES (?, 'O', '+', 'Kacang Tanah', 'RAHASIA_KRONIS_MEDIS', 1, 'RAHASIA_EMERGENCY_NOTE')`, studentID)
	tomorrow := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	epic8InsertID(t, app, `INSERT INTO student_activity_exemptions (student_id, exemption_scope, start_date, end_date, reason, issued_by_user_id, is_active)
		VALUES (?, 'pjok', ?, ?, 'Pemulihan cedera engkel', ?, 1)`, studentID, yesterday, tomorrow, userID)
	epic8InsertID(t, app, `INSERT INTO student_activity_exemptions (student_id, exemption_scope, start_date, end_date, reason, issued_by_user_id, is_active)
		VALUES (?, 'upacara', '2025-01-01', '2025-01-10', 'Dispensasi kadaluarsa', ?, 1)`, studentID, userID)

	caseID := epic8InsertID(t, app, `INSERT INTO wellbeing_cases (case_code, student_id, category, sensitivity_tier, status, opened_by_user_id, summary_neutral)
		VALUES ('WB-P3-01', ?, 'safeguarding', 3, 'open', ?, 'RAHASIA_BK_TIER3_SUMMARY')`, studentID, userID)
	epic8InsertID(t, app, `INSERT INTO wellbeing_notes (case_id, author_user_id, note_type, note_body, is_encrypted)
		VALUES (?, ?, 'counseling', 'RAHASIA_BK_TIER1_NOTE', 0)`, caseID, userID)
	epic8InsertID(t, app, `INSERT INTO uks_visit_logs (student_id, complaints, vital_signs, treatment_given, outcome, handled_by_user_id)
		VALUES (?, 'RAHASIA_KELUHAN_UKS_DEMAM', '38.5C', 'Paracetamol', 'rest_at_uks', ?)`, studentID, userID)
	epic8InsertID(t, app, `INSERT INTO student_disciplinary_actions (student_id, action_type, letter_number, start_date, reason, issued_by_user_id)
		VALUES (?, 'sp2', 'SP2-001', ?, 'RAHASIA_SP2_INTERNAL', ?)`, studentID, yesterday, userID)

	// STD-012 fixtures: alumni profile
	epic8InsertID(t, app, `INSERT INTO alumni_profiles (student_id, graduation_year, major_id, current_activity)
		VALUES (?, 2026, ?, 'seeking')`, graduatedID, majorID)

	sessActive := epic8LoginStudent(t, e, "31401", handler.StudentDefaultPIN)

	t.Run("STD-010 profile returns Dapodik 360, masked guardian phone, and KIP/PIP without raw PII", func(t *testing.T) {
		rec := sessActive.do(t, e, http.MethodGet, "/api/student/profile", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		rawBody := rec.Body.String()

		assert.NotContains(t, rawBody, "3271019999888877", "raw student NIK must never leak")
		assert.NotContains(t, rawBody, "3271011122334455", "raw no_kk must never leak")
		assert.NotContains(t, rawBody, "998877665544", "raw PIP bank account must never leak")
		assert.NotContains(t, rawBody, "081234567890", "guardian phone must be masked")

		var prof struct {
			NISN       string `json:"nisn"`
			MajorName  string `json:"major_name"`
			PortalMode string `json:"portal_mode"`
			Dapodik    struct {
				City string `json:"city"`
			} `json:"dapodik_summary"`
			Guardians []struct {
				FullName    string `json:"full_name"`
				PhoneMasked string `json:"phone_masked"`
			} `json:"guardians"`
			Welfare struct {
				HasKIP        bool   `json:"has_kip"`
				IsPIPEligible bool   `json:"is_pip_eligible"`
				KIPName       string `json:"kip_name"`
			} `json:"welfare_badge"`
		}
		epic8Decode(t, rec, &prof)
		assert.Equal(t, "0081234567", prof.NISN)
		assert.Equal(t, "Teknik Komputer & Jaringan", prof.MajorName)
		assert.Equal(t, "student", prof.PortalMode)
		assert.Equal(t, "Kota Bogor", prof.Dapodik.City)
		require.Len(t, prof.Guardians, 1)
		assert.Equal(t, "Bapak Wali P3", prof.Guardians[0].FullName)
		assert.Contains(t, prof.Guardians[0].PhoneMasked, "*")
		assert.True(t, prof.Welfare.HasKIP)
		assert.True(t, prof.Welfare.IsPIPEligible)
		assert.Equal(t, "Siswa P3 KIP", prof.Welfare.KIPName)
	})

	t.Run("STD-011 medical-safety and all student APIs leak zero BK/UKS/disciplinary secrets (UU PDP)", func(t *testing.T) {
		rec := sessActive.do(t, e, http.MethodGet, "/api/student/medical-safety", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

		var med struct {
			Data struct {
				MedicalCard struct {
					BloodType            string `json:"blood_type"`
					Rhesus               string `json:"rhesus"`
					Allergies            string `json:"allergies"`
					MedicationPermission bool   `json:"medication_permission"`
				} `json:"medical_card"`
				ActiveExemptions []struct {
					ExemptionScope string `json:"exemption_scope"`
					Reason         string `json:"reason"`
				} `json:"active_exemptions"`
			} `json:"data"`
		}
		epic8Decode(t, rec, &med)
		assert.Equal(t, "O", med.Data.MedicalCard.BloodType)
		assert.Equal(t, "+", med.Data.MedicalCard.Rhesus)
		assert.Equal(t, "Kacang Tanah", med.Data.MedicalCard.Allergies)
		assert.True(t, med.Data.MedicalCard.MedicationPermission)
		require.Len(t, med.Data.ActiveExemptions, 1)
		assert.Equal(t, "pjok", med.Data.ActiveExemptions[0].ExemptionScope)

		secrets := []string{
			"RAHASIA_BK_TIER3_SUMMARY",
			"RAHASIA_BK_TIER1_NOTE",
			"RAHASIA_KELUHAN_UKS_DEMAM",
			"RAHASIA_SP2_INTERNAL",
			"RAHASIA_KRONIS_MEDIS",
			"RAHASIA_EMERGENCY_NOTE",
		}
		for _, ep := range []string{
			"/api/student/dashboard",
			"/api/student/profile",
			"/api/student/medical-safety",
			"/api/student/academic-highlights",
		} {
			r := sessActive.do(t, e, http.MethodGet, ep, "")
			require.Equal(t, http.StatusOK, r.Code, ep)
			body := r.Body.String()
			for _, sec := range secrets {
				assert.NotContains(t, body, sec, "UU PDP violation: secret %s leaked in %s", sec, ep)
			}
		}
	})

	t.Run("STD-012 alumni login, Tracer Study update, archive access, and 403 on active-student routes", func(t *testing.T) {
		// Inactive / mutasi student remains blocked with 403.
		form := url.Values{"nis": {"31403"}, "pin": {handler.StudentDefaultPIN}}
		req := httptest.NewRequest(http.MethodPost, "/api/student/login", strings.NewReader(form.Encode()))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)

		// Graduated alumni student can log in and gets portal_mode = "alumni".
		sessAlumni := epic8LoginStudent(t, e, "31402", handler.StudentDefaultPIN)

		dashRec := sessAlumni.do(t, e, http.MethodGet, "/api/student/dashboard", "")
		require.Equal(t, http.StatusOK, dashRec.Code)
		var dash struct {
			PortalMode string `json:"portal_mode"`
		}
		epic8Decode(t, dashRec, &dash)
		assert.Equal(t, "alumni", dash.PortalMode)

		// Tracer Study GET & PUT succeed and persist to alumni_profiles.
		trGet := sessAlumni.do(t, e, http.MethodGet, "/api/student/alumni-tracer", "")
		require.Equal(t, http.StatusOK, trGet.Code, trGet.Body.String())

		trPut := sessAlumni.do(t, e, http.MethodPut, "/api/student/alumni-tracer",
			`{"current_activity":"working","institution_or_company":"PT NIBA Digital","position_or_major":"Backend Engineer","is_relevant_to_major":true,"contact_phone":"081122334455","notes":"Siap kerja"}`)
		require.Equal(t, http.StatusOK, trPut.Code, trPut.Body.String())

		var savedAct, savedComp string
		require.NoError(t, app.DB.QueryRow(`SELECT current_activity, institution_or_company FROM alumni_profiles WHERE student_id = ?`, graduatedID).Scan(&savedAct, &savedComp))
		assert.Equal(t, "working", savedAct)
		assert.Equal(t, "PT NIBA Digital", savedComp)

		// Archive routes stay accessible.
		for _, ep := range []string{"/api/student/report-cards", "/api/student/academic-highlights", "/api/student/invoices", "/api/student/profile"} {
			assert.Equal(t, http.StatusOK, sessAlumni.do(t, e, http.MethodGet, ep, "").Code, "archive endpoint %s must work for alumni", ep)
		}

		// Active-student-only routes return 403 Forbidden for alumni.
		blocked := []struct {
			method, path, body string
		}{
			{http.MethodPost, "/api/student/leave-requests", `{}`},
			{http.MethodPost, "/api/student/assignments/submit", `{}`},
			{http.MethodPost, "/api/student/quizzes/submit", `{}`},
			{http.MethodPost, "/api/student/pkl/journals", `{"journal_date":"2026-12-07","activity":"test"}`},
			{http.MethodPost, "/api/student/claims", `{}`},
			{http.MethodPost, "/api/student/extracurriculars/enroll", `{"extracurricular_id":1}`},
			{http.MethodPost, "/api/student/english/submit", `{}`},
		}
		for _, tc := range blocked {
			r := sessAlumni.do(t, e, tc.method, tc.path, tc.body)
			assert.Equal(t, http.StatusForbidden, r.Code, "active-student endpoint %s %s must be blocked for alumni", tc.method, tc.path)
		}
	})
}
