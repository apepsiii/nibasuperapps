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

func TestSIAKADPhase4_PKL_ReportCardIntegration(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()
	e.Renderer = &testTemplateRenderer{
		templates: template.Must(template.ParseFS(os.DirFS("."), "views/print/*.html")),
	}

	res, _ := app.DB.Exec("INSERT INTO majors (name) VALUES ('RPL')")
	majorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XII RPL 1', ?)", majorID)
	classID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199005', 'Pak Hendra', 'Guru')")
	mentorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('4001', 'Dewi', ?, 'active')", classID)
	studID, _ := res.LastInsertId()

	// 1. Create DUDI
	req := httptest.NewRequest(http.MethodPost, "/admin/pkl/industries", strings.NewReader(`{"name":"PT Nusantara Tech","address":"Bandung","contact_person":"Bapak Adi","contact_phone":"08123456"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreatePKLIndustry(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)
	var indResp struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &indResp)

	// 2. Place student in DUDI
	placePayload := `{"student_id":` + strconv.FormatInt(studID, 10) + `,"industry_id":` + strconv.Itoa(indResp.ID) + `,"mentor_staff_id":` + strconv.FormatInt(mentorID, 10) + `,"start_date":"2026-07-01","end_date":"2026-10-31"}`
	req = httptest.NewRequest(http.MethodPost, "/admin/pkl/placements", strings.NewReader(placePayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreatePKLPlacement(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 3. Student creates PKL journal
	req = httptest.NewRequest(http.MethodPost, "/api/student/pkl/journals", strings.NewReader(`{"journal_date":"2026-07-05","activity":"Membuat API modul gudang"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.CreateStudentPKLJournal(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)

	// 4. Mentor grades PKL placement
	var placementID int
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM pkl_placements WHERE student_id = ?", studID).Scan(&placementID))
	req = httptest.NewRequest(http.MethodPost, "/api/guru/pkl/placements/"+strconv.Itoa(placementID)+"/grade", strings.NewReader(`{"final_score":94,"predicate":"Sangat Baik","notes":"Disiplin dan cekatan"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(mentorID))
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(placementID))
	assert.NoError(t, handler.GradePKLPlacement(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 5. Verify PKL appears on printed Report Card HTML
	req = httptest.NewRequest(http.MethodGet, "/admin/report-card/print/"+strconv.FormatInt(studID, 10), nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("student_id")
	c.SetParamValues(strconv.FormatInt(studID, 10))
	assert.NoError(t, handler.PrintReportCardPage(app.DB, false)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "PT Nusantara Tech")
	assert.Contains(t, rec.Body.String(), "Sangat Baik")
}
