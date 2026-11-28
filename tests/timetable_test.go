package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
)

func seedTimetableFixtures(t *testing.T, app *TestApp) (class1ID, class2ID, staff1ID, staff2ID, assign1ID, assign2ID, assign3ID int) {
	t.Helper()

	res, err := app.DB.Exec("INSERT INTO majors (name) VALUES ('RPL')")
	assert.NoError(t, err)
	majorID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XII RPL 1', ?)", majorID)
	assert.NoError(t, err)
	c1, _ := res.LastInsertId()
	class1ID = int(c1)

	res, err = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XII RPL 2', ?)", majorID)
	assert.NoError(t, err)
	c2, _ := res.LastInsertId()
	class2ID = int(c2)

	res, err = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('198001', 'Pak Budi', 'Guru')")
	assert.NoError(t, err)
	s1, _ := res.LastInsertId()
	staff1ID = int(s1)

	res, err = app.DB.Exec("INSERT INTO staff (nip, name, role) VALUES ('198002', 'Bu Sari', 'Guru')")
	assert.NoError(t, err)
	s2, _ := res.LastInsertId()
	staff2ID = int(s2)

	res, err = app.DB.Exec("INSERT INTO subjects (code, name, major_id) VALUES ('WEB-01', 'Pemrograman Web', ?)", majorID)
	assert.NoError(t, err)
	sub1ID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO subjects (code, name, major_id) VALUES ('MTK-01', 'Matematika', ?)", majorID)
	assert.NoError(t, err)
	sub2ID, _ := res.LastInsertId()

	// Assignment 1: Pak Budi -> WEB-01 -> XII RPL 1
	res, err = app.DB.Exec("INSERT INTO teacher_assignments (staff_id, subject_id, class_id) VALUES (?, ?, ?)", staff1ID, sub1ID, class1ID)
	assert.NoError(t, err)
	a1, _ := res.LastInsertId()
	assign1ID = int(a1)

	// Assignment 2: Bu Sari -> MTK-01 -> XII RPL 1 (same class, different teacher)
	res, err = app.DB.Exec("INSERT INTO teacher_assignments (staff_id, subject_id, class_id) VALUES (?, ?, ?)", staff2ID, sub2ID, class1ID)
	assert.NoError(t, err)
	a2, _ := res.LastInsertId()
	assign2ID = int(a2)

	// Assignment 3: Pak Budi -> WEB-01 -> XII RPL 2 (same teacher, different class)
	res, err = app.DB.Exec("INSERT INTO teacher_assignments (staff_id, subject_id, class_id) VALUES (?, ?, ?)", staff1ID, sub1ID, class2ID)
	assert.NoError(t, err)
	a3, _ := res.LastInsertId()
	assign3ID = int(a3)

	return
}

func TestTimetable_CRUDAndConflictDetection(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	class1ID, _, _, _, assign1ID, assign2ID, assign3ID := seedTimetableFixtures(t, app)

	e := echo.New()

	// 1. Invalid time range rejected (400)
	formBad := url.Values{
		"assignment_id": {strconv.Itoa(assign1ID)},
		"day_of_week":   {"1"},
		"start_time":    {"09:00"},
		"end_time":      {"08:00"},
	}
	reqBad := httptest.NewRequest(http.MethodPost, "/admin/timetable/add", strings.NewReader(formBad.Encode()))
	reqBad.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recBad := httptest.NewRecorder()
	assert.NoError(t, handler.AdminAddTimetable(app.DB)(e.NewContext(reqBad, recBad)))
	assert.Equal(t, http.StatusBadRequest, recBad.Code)

	// 2. Valid slot added (Monday 07:30-09:00 for XII RPL 1 / Pak Budi)
	formOK := url.Values{
		"assignment_id": {strconv.Itoa(assign1ID)},
		"day_of_week":   {"1"},
		"start_time":    {"07:30"},
		"end_time":      {"09:00"},
		"room":          {"Lab RPL 1"},
	}
	reqOK := httptest.NewRequest(http.MethodPost, "/admin/timetable/add", strings.NewReader(formOK.Encode()))
	reqOK.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recOK := httptest.NewRecorder()
	assert.NoError(t, handler.AdminAddTimetable(app.DB)(e.NewContext(reqOK, recOK)))
	assert.Equal(t, http.StatusCreated, recOK.Code)

	var createdResp map[string]interface{}
	assert.NoError(t, json.Unmarshal(recOK.Body.Bytes(), &createdResp))
	slotID := int(createdResp["id"].(float64))

	// 3. Class overlap rejected (Bu Sari in XII RPL 1 at 08:30-10:00 on Monday -> 409)
	formClassClash := url.Values{
		"assignment_id": {strconv.Itoa(assign2ID)},
		"day_of_week":   {"1"},
		"start_time":    {"08:30"},
		"end_time":      {"10:00"},
	}
	reqCC := httptest.NewRequest(http.MethodPost, "/admin/timetable/add", strings.NewReader(formClassClash.Encode()))
	reqCC.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recCC := httptest.NewRecorder()
	assert.NoError(t, handler.AdminAddTimetable(app.DB)(e.NewContext(reqCC, recCC)))
	assert.Equal(t, http.StatusConflict, recCC.Code)
	assert.Contains(t, recCC.Body.String(), "Jadwal bentrok di kelas")

	// 4. Teacher overlap rejected (Pak Budi in XII RPL 2 at 08:00-09:30 on Monday -> 409)
	formTeacherClash := url.Values{
		"assignment_id": {strconv.Itoa(assign3ID)},
		"day_of_week":   {"1"},
		"start_time":    {"08:00"},
		"end_time":      {"09:30"},
	}
	reqTC := httptest.NewRequest(http.MethodPost, "/admin/timetable/add", strings.NewReader(formTeacherClash.Encode()))
	reqTC.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recTC := httptest.NewRecorder()
	assert.NoError(t, handler.AdminAddTimetable(app.DB)(e.NewContext(reqTC, recTC)))
	assert.Equal(t, http.StatusConflict, recTC.Code)
	assert.Contains(t, recTC.Body.String(), "Pak Budi sudah mengajar")

	// 5. Back-to-back non-overlapping slot succeeds (09:00-10:30)
	formNext := url.Values{
		"assignment_id": {strconv.Itoa(assign2ID)},
		"day_of_week":   {"1"},
		"start_time":    {"09:00"},
		"end_time":      {"10:30"},
		"room":          {"R.101"},
	}
	reqNext := httptest.NewRequest(http.MethodPost, "/admin/timetable/add", strings.NewReader(formNext.Encode()))
	reqNext.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recNext := httptest.NewRecorder()
	assert.NoError(t, handler.AdminAddTimetable(app.DB)(e.NewContext(reqNext, recNext)))
	assert.Equal(t, http.StatusCreated, recNext.Code)

	// 6. Update slot #1 (without clashing against itself)
	formUpd := url.Values{
		"assignment_id": {strconv.Itoa(assign1ID)},
		"day_of_week":   {"1"},
		"start_time":    {"07:15"},
		"end_time":      {"08:45"},
		"room":          {"Lab RPL 2"},
	}
	reqUpd := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/timetable/update/%d", slotID), strings.NewReader(formUpd.Encode()))
	reqUpd.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	recUpd := httptest.NewRecorder()
	cUpd := e.NewContext(reqUpd, recUpd)
	cUpd.SetParamNames("id")
	cUpd.SetParamValues(strconv.Itoa(slotID))
	assert.NoError(t, handler.AdminUpdateTimetable(app.DB)(cUpd))
	assert.Equal(t, http.StatusOK, recUpd.Code)

	// 7. Filter by class_id returns 2 slots
	reqList := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/admin/timetables?class_id=%d", class1ID), nil)
	recList := httptest.NewRecorder()
	assert.NoError(t, handler.AdminGetTimetables(app.DB)(e.NewContext(reqList, recList)))
	assert.Equal(t, http.StatusOK, recList.Code)

	var slots []handler.TimetableSlot
	assert.NoError(t, json.Unmarshal(recList.Body.Bytes(), &slots))
	assert.Len(t, slots, 2)
	assert.Equal(t, "Lab RPL 2", slots[0].Room)

	// 8. Delete slot #1
	reqDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/admin/timetable/%d", slotID), nil)
	recDel := httptest.NewRecorder()
	cDel := e.NewContext(reqDel, recDel)
	cDel.SetParamNames("id")
	cDel.SetParamValues(strconv.Itoa(slotID))
	assert.NoError(t, handler.AdminDeleteTimetable(app.DB)(cDel))
	assert.Equal(t, http.StatusOK, recDel.Code)
}

func TestTimetable_TeacherAndStudentIntegration(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	class1ID, class2ID, staff1ID, _, assign1ID, _, assign3ID := seedTimetableFixtures(t, app)

	// Seed student in class 1 and student in class 2
	_, err := app.DB.Exec("INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('rf1', '5001', 'Siswa Kelas 1', ?, 'active')", class1ID)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('rf2', '5002', 'Siswa Kelas 2', ?, 'active')", class2ID)
	assert.NoError(t, err)

	var stu1ID int
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM students WHERE nis = '5001'").Scan(&stu1ID))

	// Use today's ISO day of week
	todayISO := int(time.Now().Weekday())
	if todayISO == 0 {
		todayISO = 7
	}

	_, err = app.DB.Exec("INSERT INTO class_timetables (assignment_id, day_of_week, start_time, end_time, room) VALUES (?, ?, '07:30', '09:00', 'Lab 1')", assign1ID, todayISO)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO class_timetables (assignment_id, day_of_week, start_time, end_time, room) VALUES (?, ?, '10:00', '11:30', 'Lab 2')", assign3ID, todayISO)
	assert.NoError(t, err)

	// Create a teacher journal today for assign1ID (XII RPL 1)
	todayStr := time.Now().Format("2006-01-02")
	_, err = app.DB.Exec("INSERT INTO teacher_journals (assignment_id, journal_date, meeting_order, lesson_topic, status) VALUES (?, ?, 1, 'HTML & CSS', 'submitted')", assign1ID, todayStr)
	assert.NoError(t, err)

	e := echo.New()

	// 1. Teacher timetable returns both assignments with journal_filled_today reflected accurately
	reqT := httptest.NewRequest(http.MethodGet, "/api/guru/timetable", nil)
	recT := httptest.NewRecorder()
	cT := e.NewContext(reqT, recT)
	cT.Set("teacher_id", staff1ID)
	assert.NoError(t, handler.GetTeacherTimetable(app.DB)(cT))
	assert.Equal(t, http.StatusOK, recT.Code)

	var tResp struct {
		TodayDay int                     `json:"today_day"`
		Slots    []handler.TimetableSlot `json:"slots"`
	}
	assert.NoError(t, json.Unmarshal(recT.Body.Bytes(), &tResp))
	assert.Equal(t, todayISO, tResp.TodayDay)
	assert.Len(t, tResp.Slots, 2)
	for _, sl := range tResp.Slots {
		assert.True(t, sl.IsToday)
		if sl.AssignmentID == assign1ID {
			assert.True(t, sl.JournalFilledToday)
		} else {
			assert.False(t, sl.JournalFilledToday)
		}
	}

	// 2. Student timetable returns ONLY class 1's slot
	reqS := httptest.NewRequest(http.MethodGet, "/api/student/timetable", nil)
	recS := httptest.NewRecorder()
	cS := e.NewContext(reqS, recS)
	cS.Set("student_id", strconv.Itoa(stu1ID))
	assert.NoError(t, handler.GetStudentTimetable(app.DB)(cS))
	assert.Equal(t, http.StatusOK, recS.Code)

	var sResp struct {
		ClassName string                  `json:"class_name"`
		Slots     []handler.TimetableSlot `json:"slots"`
	}
	assert.NoError(t, json.Unmarshal(recS.Body.Bytes(), &sResp))
	assert.Equal(t, "XII RPL 1", sResp.ClassName)
	assert.Len(t, sResp.Slots, 1)
	assert.Equal(t, "Pemrograman Web", sResp.Slots[0].SubjectName)
}
