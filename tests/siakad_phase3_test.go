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
	"nibasuperapps/internal/repository"
)

func TestSIAKADPhase3_Homeroom_ReportCard_Leger(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()
	e.Renderer = &testTemplateRenderer{
		templates: template.Must(template.ParseFS(os.DirFS("."), "views/print/*.html")),
	}

	// Fixtures
	res, _ := app.DB.Exec("INSERT INTO majors (name) VALUES ('DKV')")
	majorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XII DKV 1', ?)", majorID)
	classID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO subjects (code, name, major_id) VALUES ('DG-1', 'Desain Grafis', ?)", majorID)
	subID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199003', 'Bu Rina', 'Guru')")
	hrStaffID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199004', 'Pak Eko', 'Guru')")
	otherStaffID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, '2026/2027', 1)", hrStaffID, subID, classID)
	assignID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('3001', 'Citra', ?, 'active')", classID)
	studID, _ := res.LastInsertId()

	_, _ = app.DB.Exec("INSERT INTO homeroom_teachers (class_id, staff_id, academic_year, semester) VALUES (?, ?, '2026/2027', 1)", classID, hrStaffID)
	_, _ = app.DB.Exec("INSERT INTO subject_grades (student_id, assignment_id, final_score, competency_desc, status) VALUES (?, ?, 92, 'Menguasai layouting', 'submitted')", studID, assignID)

	// 1. Non-homeroom teacher is forbidden
	req := httptest.NewRequest(http.MethodGet, "/api/guru/homeroom/class/"+strconv.FormatInt(classID, 10), nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(otherStaffID))
	c.SetParamNames("class_id")
	c.SetParamValues(strconv.FormatInt(classID, 10))
	assert.NoError(t, handler.GetHomeroomDashboardData(app.DB)(c))
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// 2. Homeroom teacher saves draft first -> student cannot see unpublished report card
	draftPayload := `{"items":[{"student_id":` + strconv.FormatInt(studID, 10) + `,"att_sakit":1,"att_izin":0,"att_alpa":0,"homeroom_note":"Rajin","promotion_status":"Lulus","status":"finalized"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/guru/homeroom/class/"+strconv.FormatInt(classID, 10)+"/report-cards", strings.NewReader(draftPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(hrStaffID))
	c.SetParamNames("class_id")
	c.SetParamValues(strconv.FormatInt(classID, 10))
	assert.NoError(t, handler.SaveHomeroomReportCards(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Student print before publish -> 403
	req = httptest.NewRequest(http.MethodGet, "/student/report-card/print", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.PrintReportCardPage(app.DB, true)(c))
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// 3. Publish report card -> student can view & print
	pubPayload := `{"items":[{"student_id":` + strconv.FormatInt(studID, 10) + `,"att_sakit":1,"att_izin":0,"att_alpa":0,"homeroom_note":"Rajin","promotion_status":"Lulus","status":"published"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/guru/homeroom/class/"+strconv.FormatInt(classID, 10)+"/report-cards", strings.NewReader(pubPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(hrStaffID))
	c.SetParamNames("class_id")
	c.SetParamValues(strconv.FormatInt(classID, 10))
	assert.NoError(t, handler.SaveHomeroomReportCards(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Student API returns 1 published report card
	req = httptest.NewRequest(http.MethodGet, "/api/student/report-cards", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.GetStudentPublishedReportCards(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	var stResp struct{ Data []interface{} `json:"data"` }
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stResp))
	assert.Len(t, stResp.Data, 1)

	// Student print A4 HTML renders 200
	req = httptest.NewRequest(http.MethodGet, "/student/report-card/print", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.PrintReportCardPage(app.DB, true)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Citra")
	assert.Contains(t, rec.Body.String(), "Desain Grafis")

	// 4. Leger Excel export returns valid xlsx
	req = httptest.NewRequest(http.MethodGet, "/api/guru/homeroom/class/"+strconv.FormatInt(classID, 10)+"/leger-excel", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(hrStaffID))
	c.SetParamNames("class_id")
	c.SetParamValues(strconv.FormatInt(classID, 10))
	assert.NoError(t, handler.ExportHomeroomLegerExcel(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Greater(t, rec.Body.Len(), 100)
}
