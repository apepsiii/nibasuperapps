package tests

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/router"
)

func TestUI_TemplatesAndBackendSync(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	// Seed minimal academic + staff + student fixtures
	res, err := app.DB.Exec("INSERT INTO majors (name) VALUES ('RPL')")
	assert.NoError(t, err)
	majorID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XII RPL 1', ?)", majorID)
	assert.NoError(t, err)
	classID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('199001', 'Guru Uji', 'Guru')")
	assert.NoError(t, err)
	staffID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('ui1', '7001', 'Siswa Uji', ?, 'active')", classID)
	assert.NoError(t, err)
	stuID, _ := res.LastInsertId()

	// Create valid teacher session & student session
	teacherToken := "test-teacher-ui-token"
	_, err = app.DB.Exec("INSERT INTO teacher_sessions (token, staff_id, expires_at) VALUES (?, ?, ?)",
		teacherToken, staffID, time.Now().Add(time.Hour))
	assert.NoError(t, err)

	studentToken := "test-student-ui-token"
	_, err = app.DB.Exec("INSERT INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)",
		"student_session_"+studentToken, stuID)
	assert.NoError(t, err)

	e := echo.New()
	router.RegisterRoutes(e, app.DB, os.DirFS("."), app)

	// 1. Render Admin templates (academics.html, attendance.html) through registered TemplateRenderer
	adminCtxData := map[string]interface{}{
		"PageTitle":   "Test Page",
		"Username":    "admin",
		"AppVersion":  "test",
		"BellStatus":  "Normal",
		"CurrentDate": "2026-11-28",
		"Classes": []map[string]interface{}{
			{"ID": classID, "Name": "XII RPL 1", "MajorName": "RPL", "MajorID": majorID, "WAGroupID": "", "StudentCount": 1},
		},
		"Majors": []map[string]interface{}{
			{"ID": majorID, "Name": "RPL"},
		},
		"StaffList": []map[string]interface{}{
			{"ID": staffID, "NIP": "199001", "Name": "Guru Uji", "Role": "Guru", "Phone": "", "Gender": "L", "RFID": "", "Photo": ""},
		},
		"Students":           []interface{}{},
		"PresentStudents":    []interface{}{},
		"AbsentStudents":     []interface{}{},
		"StaffAttendanceList": []interface{}{},
		"StaffAttendanceStats": map[string]interface{}{
			"TotalStaff": 1, "PresentStaff": 0, "OnTimeStaff": 0, "LateStaff": 0, "DepartedStaff": 0, "AbsentStaff": 1,
		},
		"AttendanceSettings": map[string]string{
			"arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "15:00",
		},
		"Stats": map[string]interface{}{
			"TotalSchedules": 0, "NextBell": "-", "OnlineDevices": 0, "TotalDevices": 0,
			"TotalStudents": 1, "TotalStaff": 1, "ActiveStudents": 1, "InactiveStudents": 0,
		},
	}

	var bufAcad bytes.Buffer
	assert.NoError(t, e.Renderer.Render(&bufAcad, "academics.html", adminCtxData, e.NewContext(httptest.NewRequest(http.MethodGet, "/admin/academics", nil), httptest.NewRecorder())))
	acadHTML := bufAcad.String()
	for _, needle := range []string{
		`id="tab-btn-timetable"`,
		`id="academic-tab-timetable"`,
		`id="modal-timetable"`,
		`/admin/timetables`,
		`/admin/timetable/add`,
		`/admin/timetable/update/`,
	} {
		assert.Contains(t, acadHTML, needle)
	}

	var bufAtt bytes.Buffer
	assert.NoError(t, e.Renderer.Render(&bufAtt, "attendance.html", adminCtxData, e.NewContext(httptest.NewRequest(http.MethodGet, "/admin/attendance", nil), httptest.NewRecorder())))
	attHTML := bufAtt.String()
	for _, needle := range []string{
		`id="tab-btn-leaves"`,
		`id="att-tab-leaves"`,
		`/admin/leave-requests`,
	} {
		assert.Contains(t, attHTML, needle)
	}

	// 2. Teacher Dashboard & Class Detail served via HTTP
	reqTD := httptest.NewRequest(http.MethodGet, "/guru/dashboard", nil)
	reqTD.AddCookie(&http.Cookie{Name: handler.TeacherSessionCookie, Value: teacherToken})
	recTD := httptest.NewRecorder()
	e.ServeHTTP(recTD, reqTD)
	assert.Equal(t, http.StatusOK, recTD.Code)
	tdHTML := recTD.Body.String()
	for _, needle := range []string{
		`id="teacher-timetable"`,
		`id="teacherTimetableList"`,
		`/api/guru/timetable`,
		`?tab=gradebook`,
	} {
		assert.Contains(t, tdHTML, needle)
	}

	reqCD := httptest.NewRequest(http.MethodGet, "/guru/class/1", nil)
	reqCD.AddCookie(&http.Cookie{Name: handler.TeacherSessionCookie, Value: teacherToken})
	recCD := httptest.NewRecorder()
	e.ServeHTTP(recCD, reqCD)
	assert.Equal(t, http.StatusOK, recCD.Code)
	cdHTML := recCD.Body.String()
	for _, needle := range []string{
		`id="wsTabGradebook"`,
		`id="gradebookWorkspace"`,
		`id="gradebookTable"`,
		`/api/guru/gradebook/`,
		`/export-excel`,
	} {
		assert.Contains(t, cdHTML, needle)
	}

	// 3. Student Portal served via HTTP
	reqSP := httptest.NewRequest(http.MethodGet, "/student/app", nil)
	reqSP.AddCookie(&http.Cookie{Name: handler.StudentSessionCookie, Value: studentToken})
	recSP := httptest.NewRecorder()
	e.ServeHTTP(recSP, reqSP)
	assert.Equal(t, http.StatusOK, recSP.Code)
	spHTML := recSP.Body.String()
	for _, needle := range []string{
		`id="homeTimetableCard"`,
		`id="homeTodayTimetableList"`,
		`id="studentTTDayPills"`,
		`id="studentWeeklyTimetableList"`,
		`id="stuBelajarTabGrades"`,
		`id="stuBelajarGradesPane"`,
		`id="studentGradesList"`,
		`/api/student/timetable`,
		`/api/student/grades`,
		`/api/student/leave-requests`,
	} {
		assert.Contains(t, spHTML, needle)
	}
}
