package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/xuri/excelize/v2"

	"nibasuperapps/internal/handler"
)

func TestLMSGradebook_TeacherStudentAndExcel(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	// Reuse timetable fixture builder: creates XII RPL 1/2, staff1/2, assign1..3
	class1ID, _, staff1ID, staff2ID, assign1ID, _, _ := seedTimetableFixtures(t, app)

	// Add 2 active students in XII RPL 1
	res, err := app.DB.Exec("INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('gb1', '9001', 'Ahmad Fauzi', ?, 'active')", class1ID)
	assert.NoError(t, err)
	stu1, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO students (rfid_uid, nis, name, class_id, status) VALUES ('gb2', '9002', 'Citra Dewi', ?, 'active')", class1ID)
	assert.NoError(t, err)
	stu2, _ := res.LastInsertId()

	// Create 2 meetings under assign1ID
	res, err = app.DB.Exec("INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date, is_published) VALUES (?, 1, 'Pertemuan 1', '2026-08-01', 1)", assign1ID)
	assert.NoError(t, err)
	m1ID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO lms_meetings (assignment_id, meeting_order, title, meeting_date, is_published) VALUES (?, 2, 'Pertemuan 2', '2026-08-08', 1)", assign1ID)
	assert.NoError(t, err)
	m2ID, _ := res.LastInsertId()

	// Attendance: stu1 is H on both, stu2 is A on m2 -> stu1=100%, stu2=50%
	_, err = app.DB.Exec("INSERT INTO lms_attendances (meeting_id, student_id, status) VALUES (?, ?, 'H')", m1ID, stu1)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO lms_attendances (meeting_id, student_id, status) VALUES (?, ?, 'H')", m2ID, stu1)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO lms_attendances (meeting_id, student_id, status) VALUES (?, ?, 'H')", m1ID, stu2)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO lms_attendances (meeting_id, student_id, status) VALUES (?, ?, 'A')", m2ID, stu2)
	assert.NoError(t, err)

	// Create 1 assignment (max_points = 50): stu1 gets 45 (90%), stu2 gets 30 (60%)
	res, err = app.DB.Exec("INSERT INTO lms_assignments (meeting_id, title, max_points, is_active) VALUES (?, 'Tugas Layout Grid', 50, 1)", m1ID)
	assert.NoError(t, err)
	assID, _ := res.LastInsertId()

	_, err = app.DB.Exec("INSERT INTO lms_submissions (assignment_id, student_id, submission_type, score) VALUES (?, ?, 'text', 45)", assID, stu1)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO lms_submissions (assignment_id, student_id, submission_type, score) VALUES (?, ?, 'text', 30)", assID, stu2)
	assert.NoError(t, err)

	// Create 1 quiz: stu1 gets 100, stu2 gets 40
	res, err = app.DB.Exec("INSERT INTO lms_quizzes (meeting_id, title, passing_score, is_active) VALUES (?, 'Kuis Dasar HTML', 75, 1)", m2ID)
	assert.NoError(t, err)
	quizID, _ := res.LastInsertId()

	_, err = app.DB.Exec("INSERT INTO lms_quiz_attempts (quiz_id, student_id, completed_at, score, total_correct, is_passed) VALUES (?, ?, CURRENT_TIMESTAMP, 100, 5, 1)", quizID, stu1)
	assert.NoError(t, err)
	_, err = app.DB.Exec("INSERT INTO lms_quiz_attempts (quiz_id, student_id, completed_at, score, total_correct, is_passed) VALUES (?, ?, CURRENT_TIMESTAMP, 40, 2, 0)", quizID, stu2)
	assert.NoError(t, err)

	e := echo.New()

	// 1. Forbidden if non-owner teacher requests gradebook
	reqForbid := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/guru/gradebook/%d", assign1ID), nil)
	recForbid := httptest.NewRecorder()
	cForbid := e.NewContext(reqForbid, recForbid)
	cForbid.SetParamNames("assignment_id")
	cForbid.SetParamValues(strconv.Itoa(assign1ID))
	cForbid.Set("teacher_id", staff2ID)
	assert.NoError(t, handler.GetTeacherGradebook(app.DB)(cForbid))
	assert.Equal(t, http.StatusForbidden, recForbid.Code)

	// 2. Owner teacher fetches gradebook with default weights (50% assign, 35% quiz, 15% att)
	// Ahmad Fauzi: 90*0.5 + 100*0.35 + 100*0.15 = 45 + 35 + 15 = 95.0 (A)
	// Citra Dewi: 60*0.5 + 40*0.35 + 50*0.15 = 30 + 14 + 7.5 = 51.5 (D)
	reqGB := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/guru/gradebook/%d", assign1ID), nil)
	recGB := httptest.NewRecorder()
	cGB := e.NewContext(reqGB, recGB)
	cGB.SetParamNames("assignment_id")
	cGB.SetParamValues(strconv.Itoa(assign1ID))
	cGB.Set("teacher_id", staff1ID)
	assert.NoError(t, handler.GetTeacherGradebook(app.DB)(cGB))
	assert.Equal(t, http.StatusOK, recGB.Code)

	var gbResp struct {
		Summary struct {
			StudentCount      int     `json:"student_count"`
			PassCount         int     `json:"pass_count"`
			NeedRemedialCount int     `json:"need_remedial_count"`
			HighestScore      float64 `json:"highest_score"`
			ClassAvg          float64 `json:"class_avg"`
		} `json:"summary"`
		Rows []struct {
			NIS           string  `json:"nis"`
			Name          string  `json:"name"`
			AssignmentAvg float64 `json:"assignment_avg"`
			QuizAvg       float64 `json:"quiz_avg"`
			AttendancePct float64 `json:"attendance_pct"`
			FinalScore    float64 `json:"final_score"`
			Predicate     string  `json:"predicate"`
		} `json:"rows"`
	}
	assert.NoError(t, json.Unmarshal(recGB.Body.Bytes(), &gbResp))
	assert.Equal(t, 2, gbResp.Summary.StudentCount)
	assert.Equal(t, 1, gbResp.Summary.PassCount)
	assert.Equal(t, 1, gbResp.Summary.NeedRemedialCount)
	assert.Equal(t, 95.0, gbResp.Summary.HighestScore)
	assert.Equal(t, 73.3, gbResp.Summary.ClassAvg)
	assert.Len(t, gbResp.Rows, 2)

	assert.Equal(t, "Ahmad Fauzi", gbResp.Rows[0].Name)
	assert.Equal(t, 90.0, gbResp.Rows[0].AssignmentAvg)
	assert.Equal(t, 100.0, gbResp.Rows[0].QuizAvg)
	assert.Equal(t, 100.0, gbResp.Rows[0].AttendancePct)
	assert.Equal(t, 95.0, gbResp.Rows[0].FinalScore)
	assert.Equal(t, "A", gbResp.Rows[0].Predicate)

	assert.Equal(t, "Citra Dewi", gbResp.Rows[1].Name)
	assert.Equal(t, 60.0, gbResp.Rows[1].AssignmentAvg)
	assert.Equal(t, 40.0, gbResp.Rows[1].QuizAvg)
	assert.Equal(t, 50.0, gbResp.Rows[1].AttendancePct)
	assert.Equal(t, 51.5, gbResp.Rows[1].FinalScore)
	assert.Equal(t, "D", gbResp.Rows[1].Predicate)

	// 3. Export Excel produces valid xlsx workbook with expected rows
	reqXL := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/guru/gradebook/%d/export-excel", assign1ID), nil)
	recXL := httptest.NewRecorder()
	cXL := e.NewContext(reqXL, recXL)
	cXL.SetParamNames("assignment_id")
	cXL.SetParamValues(strconv.Itoa(assign1ID))
	cXL.Set("teacher_id", staff1ID)
	assert.NoError(t, handler.ExportTeacherGradebookExcel(app.DB)(cXL))
	assert.Equal(t, http.StatusOK, recXL.Code)
	assert.Contains(t, recXL.Header().Get("Content-Type"), "spreadsheetml.sheet")

	xf, err := excelize.OpenReader(bytes.NewReader(recXL.Body.Bytes()))
	assert.NoError(t, err)
	defer xf.Close()
	cellName, err := xf.GetCellValue("Buku Nilai", "C6")
	assert.NoError(t, err)
	assert.Equal(t, "Ahmad Fauzi", cellName)

	// 4. Student transcript endpoint returns grades strictly for logged-in student
	reqStu := httptest.NewRequest(http.MethodGet, "/api/student/grades", nil)
	recStu := httptest.NewRecorder()
	cStu := e.NewContext(reqStu, recStu)
	cStu.Set("student_id", strconv.FormatInt(stu1, 10))
	assert.NoError(t, handler.GetStudentGrades(app.DB)(cStu))
	assert.Equal(t, http.StatusOK, recStu.Code)

	var stuResp struct {
		OverallAvg    float64 `json:"overall_avg"`
		ScoredCourses int     `json:"scored_courses"`
		PassedCourses int     `json:"passed_courses"`
		Courses       []struct {
			SubjectName string  `json:"subject_name"`
			FinalScore  float64 `json:"final_score"`
			Predicate   string  `json:"predicate"`
		} `json:"courses"`
	}
	assert.NoError(t, json.Unmarshal(recStu.Body.Bytes(), &stuResp))
	assert.Equal(t, 95.0, stuResp.OverallAvg)
	assert.Equal(t, 1, stuResp.ScoredCourses)
	assert.Equal(t, 1, stuResp.PassedCourses)
	assert.Len(t, stuResp.Courses, 2)
	// Alphabetical order: Matematika (no activity yet, excluded from overall_avg) then Pemrograman Web (95 A)
	assert.Equal(t, "Matematika", stuResp.Courses[0].SubjectName)
	assert.Equal(t, 0.0, stuResp.Courses[0].FinalScore)
	assert.Equal(t, "Pemrograman Web", stuResp.Courses[1].SubjectName)
	assert.Equal(t, 95.0, stuResp.Courses[1].FinalScore)
	assert.Equal(t, "A", stuResp.Courses[1].Predicate)
}
