package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/repository"
)

func TestSIAKADPhase2_Grading_SyncLMS_Ekskul_P5(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()

	// Fixtures: major, class, subject, staff, assignment, student
	res, _ := app.DB.Exec("INSERT INTO majors (name) VALUES ('RPL')")
	majorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XI RPL 1', ?)", majorID)
	classID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO subjects (code, name, major_id) VALUES ('PBO-1', 'PBO', ?)", majorID)
	subID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199002', 'Pak Dedi', 'Guru')")
	staffID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO teacher_assignments (staff_id, subject_id, class_id, academic_year, semester) VALUES (?, ?, ?, '2026/2027', 1)", staffID, subID, classID)
	assignID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('2001', 'Bima', ?, 'active')", classID)
	studID, _ := res.LastInsertId()

	// 1. Grading scheme validation (must sum to 100)
	req := httptest.NewRequest(http.MethodPost, "/admin/grading-schemes", strings.NewReader(`{"subject_id":`+strconv.FormatInt(subID, 10)+`,"weight_lms":50,"weight_practice":20,"weight_sts":20,"weight_sas":20}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	assert.NoError(t, handler.AdminUpsertGradingScheme(app.DB)(c))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/admin/grading-schemes", strings.NewReader(`{"subject_id":`+strconv.FormatInt(subID, 10)+`,"weight_lms":50,"weight_practice":20,"weight_sts":15,"weight_sas":15,"kktp":78}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminUpsertGradingScheme(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 2. Seed LMS meeting + assignment + graded submission (80/100)
	res, err := app.DB.Exec("INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date) VALUES (?, 1, 'Pertemuan 1', '2026-08-01')", assignID)
	assert.NoError(t, err)
	meetID, _ := res.LastInsertId()
	res, err = app.DB.Exec("INSERT INTO lms_assignments (meeting_id, title, max_points) VALUES (?, 'Tugas 1', 100)", meetID)
	assert.NoError(t, err)
	lmsAssignID, _ := res.LastInsertId()
	_, err = app.DB.Exec("INSERT INTO lms_submissions (assignment_id, student_id, score) VALUES (?, ?, 80)", lmsAssignID, studID)
	assert.NoError(t, err)

	// Sync LMS -> subject_grades
	req = httptest.NewRequest(http.MethodPost, "/api/guru/subject-grades/"+strconv.FormatInt(assignID, 10)+"/sync-lms", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("assignment_id")
	c.SetParamValues(strconv.FormatInt(assignID, 10))
	assert.NoError(t, handler.SyncLMSGradesToSubjectGrades(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var lmsScore, finalScore float64
	err = app.DB.QueryRow("SELECT lms_score, final_score FROM subject_grades WHERE student_id = ? AND assignment_id = ?", studID, assignID).Scan(&lmsScore, &finalScore)
	assert.NoError(t, err)
	assert.Equal(t, 80.0, lmsScore)
	assert.Equal(t, 40.0, finalScore) // 80 * 50% = 40

	// Save offline scores & verify weighted calculation (80*0.5 + 90*0.2 + 80*0.15 + 100*0.15 = 40 + 18 + 12 + 15 = 85)
	savePayload := `{"items":[{"student_id":` + strconv.FormatInt(studID, 10) + `,"lms_score":80,"practice_score":90,"sts_score":80,"sas_score":100,"is_overridden":false,"competency_desc":"Sangat baik dalam OOP","status":"submitted"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/guru/subject-grades/"+strconv.FormatInt(assignID, 10), strings.NewReader(savePayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("assignment_id")
	c.SetParamValues(strconv.FormatInt(assignID, 10))
	assert.NoError(t, handler.SaveTeacherSubjectGrades(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	err = app.DB.QueryRow("SELECT final_score FROM subject_grades WHERE student_id = ? AND assignment_id = ?", studID, assignID).Scan(&finalScore)
	assert.NoError(t, err)
	assert.Equal(t, 85.0, finalScore)

	// 3. Extracurricular & P5
	req = httptest.NewRequest(http.MethodPost, "/admin/extracurriculars", strings.NewReader(`{"name":"Pramuka"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreateExtracurricular(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)
	var exResp struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &exResp)

	req = httptest.NewRequest(http.MethodPost, "/api/guru/extracurriculars/student", strings.NewReader(`{"extracurricular_id":`+strconv.Itoa(exResp.ID)+`,"student_id":`+strconv.FormatInt(studID, 10)+`,"predicate":"Sangat Baik","description":"Aktif"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.SaveStudentExtracurricular(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/admin/p5-projects", strings.NewReader(`{"title":"Kewirausahaan Digital","theme":"Kewirausahaan","dimensions":"Kreatif,Mandiri"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreateP5Project(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)
}
