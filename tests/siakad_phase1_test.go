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

func TestSIAKADPhase1_AcademicYears_Homeroom_Enrollments(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	e := echo.New()

	// 1. Seed default academic year & verify only 1 active
	repository.SeedSIAKADDefaults(app.DB)
	var activeCount int
	err := app.DB.QueryRow("SELECT COUNT(*) FROM academic_years WHERE is_active = 1").Scan(&activeCount)
	assert.NoError(t, err)
	assert.Equal(t, 1, activeCount)

	// 2. Create a new academic year (2027/2028 sem 1) and activate it
	req := httptest.NewRequest(http.MethodPost, "/admin/academic-years", strings.NewReader(`{"name":"2027/2028","semester":1,"is_active":true}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreateAcademicYear(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)

	err = app.DB.QueryRow("SELECT COUNT(*) FROM academic_years WHERE is_active = 1").Scan(&activeCount)
	assert.NoError(t, err)
	assert.Equal(t, 1, activeCount)

	var activeName string
	err = app.DB.QueryRow("SELECT name FROM academic_years WHERE is_active = 1").Scan(&activeName)
	assert.NoError(t, err)
	assert.Equal(t, "2027/2028", activeName)

	// 3. Setup class, staff, students, and test Homeroom Teacher assignment
	res, err := app.DB.Exec("INSERT INTO majors (name) VALUES ('TKJ')")
	assert.NoError(t, err)
	majorID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('X TKJ 1', ?)", majorID)
	assert.NoError(t, err)
	c1ID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XI TKJ 1', ?)", majorID)
	assert.NoError(t, err)
	c2ID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199001', 'Bu Ani', 'Guru')")
	assert.NoError(t, err)
	staffID, _ := res.LastInsertId()

	hrPayload := `{"class_id":` + strconv.FormatInt(c1ID, 10) + `,"staff_id":` + strconv.FormatInt(staffID, 10) + `}`
	req = httptest.NewRequest(http.MethodPost, "/admin/homeroom-teachers", strings.NewReader(hrPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminSetHomeroomTeacher(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Verify /api/guru/homeroom-status
	req = httptest.NewRequest(http.MethodGet, "/api/guru/homeroom-status", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set("teacher_staff_id", int(staffID))
	assert.NoError(t, handler.GetTeacherHomeroomStatus(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	var hrResp struct {
		IsHomeroom bool `json:"is_homeroom"`
		Classes    []struct {
			ClassID   int    `json:"class_id"`
			ClassName string `json:"class_name"`
		} `json:"classes"`
	}
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &hrResp))
	assert.True(t, hrResp.IsHomeroom)
	assert.Len(t, hrResp.Classes, 1)
	assert.Equal(t, "X TKJ 1", hrResp.Classes[0].ClassName)

	// 4. Seed active students in X TKJ 1, run backfill, then promote to XI TKJ 1
	res, err = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('1001', 'Siswa Satu', ?, 'active')", c1ID)
	assert.NoError(t, err)
	s1ID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('1002', 'Siswa Dua', ?, 'active')", c1ID)
	assert.NoError(t, err)
	s2ID, _ := res.LastInsertId()

	repository.SeedSIAKADDefaults(app.DB)
	var enrollCount int
	err = app.DB.QueryRow("SELECT COUNT(*) FROM student_enrollments WHERE class_id = ? AND academic_year = '2027/2028'", c1ID).Scan(&enrollCount)
	assert.NoError(t, err)
	assert.Equal(t, 2, enrollCount)

	// Promote student 1 to XI TKJ 1 in 2028/2029 sem 1
	promoPayload := `{"student_ids":[` + strconv.FormatInt(s1ID, 10) + `],"action":"promoted","target_class_id":` + strconv.FormatInt(c2ID, 10) + `,"target_academic_year":"2028/2029","target_semester":1}`
	req = httptest.NewRequest(http.MethodPost, "/admin/enrollments/promote", strings.NewReader(promoPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminProcessPromotion(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Graduate student 2
	gradPayload := `{"student_ids":[` + strconv.FormatInt(s2ID, 10) + `],"action":"graduated"}`
	req = httptest.NewRequest(http.MethodPost, "/admin/enrollments/promote", strings.NewReader(gradPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminProcessPromotion(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Verify student 1 class_id updated & historical enrollment preserved
	var s1Class int
	err = app.DB.QueryRow("SELECT class_id FROM students WHERE id = ?", s1ID).Scan(&s1Class)
	assert.NoError(t, err)
	assert.Equal(t, int(c2ID), s1Class)

	var s2Status string
	err = app.DB.QueryRow("SELECT status FROM students WHERE id = ?", s2ID).Scan(&s2Status)
	assert.NoError(t, err)
	assert.Equal(t, "graduated", s2Status)
}
