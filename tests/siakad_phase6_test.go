package tests

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/models"
	"nibasuperapps/internal/repository"
)

func TestSIAKADPhase6_ExamCard_Gate_Override_QR(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()
	e.Renderer = &testTemplateRenderer{
		templates: template.Must(template.ParseFS(os.DirFS("."), "views/print/*.html")),
	}

	// Fixtures: major, class, subject, staff, assignment, student, LMS assignment
	res, _ := app.DB.Exec("INSERT INTO majors (name) VALUES ('RPL')")
	majorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XI RPL 2', ?)", majorID)
	classID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO subjects (code, name, major_id) VALUES ('BD-1', 'Basis Data', ?)", majorID)
	subID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199006', 'Pak Agus', 'Guru')")
	staffID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, '2026/2027', 1)", staffID, subID, classID)
	assignID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date) VALUES (?, 1, 'M1', '2026-08-01')", assignID)
	meetID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO lms_assignments (meeting_id, title, max_points) VALUES (?, 'Tugas Wajib', 100)", meetID)
	lmsAssignID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('6001', 'Gita', ?, 'active')", classID)
	studID, _ := res.LastInsertId()

	// Unpaid invoice 200,000
	res, _ = app.DB.Exec("INSERT INTO fee_types (name, default_amount) VALUES ('SPP', 200000)")
	ftID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO student_invoices (student_id, fee_type_id, period, amount, paid_amount, status, due_date) VALUES (?, ?, '2026-11', 200000, 0, 'unpaid', '2026-11-10')", studID, ftID)
	invID, _ := res.LastInsertId()

	// 1. Create active ExamPeriod requiring both finance & grade clear
	req := httptest.NewRequest(http.MethodPost, "/admin/exam-periods", strings.NewReader(`{"title":"SAS Ganjil 2026","exam_type":"SAS","start_date":"2026-12-01","end_date":"2026-12-10","is_active":true,"require_finance_clear":true,"max_unpaid_amount":0,"require_grade_clear":true,"min_task_completion_pct":80}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreateExamPeriod(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)
	var epResp struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &epResp)

	// Generate exam cards for class
	req = httptest.NewRequest(http.MethodPost, "/admin/exam-cards/generate", strings.NewReader(`{"exam_period_id":`+strconv.Itoa(epResp.ID)+`,"class_id":`+strconv.FormatInt(classID, 10)+`,"room_name":"Lab 1","prefix":"SAS"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminGenerateExamCards(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 2. Both finance & grades fail -> Print returns 403 Forbidden
	elig, err := handler.EvaluateExamEligibility(app.DB, int(studID), epResp.ID)
	assert.NoError(t, err)
	assert.False(t, elig.Eligible)
	assert.False(t, elig.FinanceOK)
	assert.False(t, elig.GradesOK)

	req = httptest.NewRequest(http.MethodGet, "/student/exam-card/print", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.PrintStudentExamCard(app.DB)(c))
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// 3. Submit LMS task (grades OK), still unpaid (finance fails) -> still 403
	_, _ = app.DB.Exec("INSERT INTO lms_submissions (assignment_id, student_id, score) VALUES (?, ?, 90)", lmsAssignID, studID)
	elig, err = handler.EvaluateExamEligibility(app.DB, int(studID), epResp.ID)
	assert.NoError(t, err)
	assert.True(t, elig.GradesOK)
	assert.False(t, elig.FinanceOK)
	assert.False(t, elig.Eligible)

	// 4. Grant dispensation (bypass_finance) -> Eligible & Print returns 200
	req = httptest.NewRequest(http.MethodPost, "/admin/exam-cards/override", strings.NewReader(`{"exam_period_id":`+strconv.Itoa(epResp.ID)+`,"student_id":`+strconv.FormatInt(studID, 10)+`,"bypass_finance":true,"reason":"Cicilan disetujui"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminGrantExamOverride(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodGet, "/student/exam-card/print", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.PrintStudentExamCard(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Gita")
	assert.Contains(t, rec.Body.String(), "Lab 1")

	// 5. Verify QR token endpoint returns valid: true
	var qrToken string
	assert.NoError(t, app.DB.QueryRow("SELECT qr_token FROM exam_cards WHERE student_id = ? AND exam_period_id = ?", studID, epResp.ID).Scan(&qrToken))
	req = httptest.NewRequest(http.MethodGet, "/api/exam-verify/"+qrToken, nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("token")
	c.SetParamValues(qrToken)
	assert.NoError(t, handler.VerifyExamCardQR(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	var vResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &vResp)
	assert.Equal(t, true, vResp["valid"])

	// Also verify paying invoice directly works without override
	_, _ = app.DB.Exec("DELETE FROM exam_card_overrides WHERE student_id = ?", studID)
	_, _ = app.DB.Exec("UPDATE student_invoices SET paid_amount = 200000, status = 'paid' WHERE id = ?", invID)
	elig, err = handler.EvaluateExamEligibility(app.DB, int(studID), epResp.ID)
	assert.NoError(t, err)
	assert.True(t, elig.Eligible)
	_ = models.ExamCard{}
}
