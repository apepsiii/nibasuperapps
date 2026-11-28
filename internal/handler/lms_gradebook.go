package handler

import (
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/xuri/excelize/v2"
)

type gradebookAssignmentMeta struct {
	ID           int    `json:"id"`
	MeetingOrder int    `json:"meeting_order"`
	Title        string `json:"title"`
	MaxPoints    int    `json:"max_points"`
}

type gradebookQuizMeta struct {
	ID           int     `json:"id"`
	MeetingOrder int     `json:"meeting_order"`
	Title        string  `json:"title"`
	PassingScore float64 `json:"passing_score"`
}

type gradebookStudentAssignmentScore struct {
	AssignmentID int      `json:"assignment_id"`
	Title        string   `json:"title"`
	RawScore     *float64 `json:"raw_score"`
	MaxPoints    int      `json:"max_points"`
	PercentScore float64  `json:"percent_score"`
	Status       string   `json:"status"` // graded | submitted | missing
	IsLate       bool     `json:"is_late"`
}

type gradebookStudentQuizScore struct {
	QuizID   int      `json:"quiz_id"`
	Title    string   `json:"title"`
	Score    *float64 `json:"score"`
	Status   string   `json:"status"` // completed | not_attempted
	IsPassed bool     `json:"is_passed"`
}

type gradebookStudentRow struct {
	StudentID        int                               `json:"student_id"`
	NIS              string                            `json:"nis"`
	Name             string                            `json:"name"`
	AssignmentScores []gradebookStudentAssignmentScore `json:"assignment_scores"`
	AssignmentAvg    float64                           `json:"assignment_avg"`
	SubmittedCount   int                               `json:"submitted_count"`
	GradedCount      int                               `json:"graded_count"`
	QuizScores       []gradebookStudentQuizScore       `json:"quiz_scores"`
	QuizAvg          float64                           `json:"quiz_avg"`
	AttHadir         int                               `json:"att_hadir"`
	AttSakit         int                               `json:"att_sakit"`
	AttIzin          int                               `json:"att_izin"`
	AttAlpha         int                               `json:"att_alpha"`
	AttendancePct    float64                           `json:"attendance_pct"`
	FinalScore       float64                           `json:"final_score"`
	Predicate        string                            `json:"predicate"`
}

type gradebookPayload struct {
	Course struct {
		AssignmentID int    `json:"assignment_id"`
		ClassID      int    `json:"class_id"`
		ClassName    string `json:"class_name"`
		SubjectCode  string `json:"subject_code"`
		SubjectName  string `json:"subject_name"`
		TeacherName  string `json:"teacher_name"`
		AcademicYear string `json:"academic_year"`
		Semester     string `json:"semester"`
	} `json:"course"`
	Weights struct {
		Assignment float64 `json:"assignment"`
		Quiz       float64 `json:"quiz"`
		Attendance float64 `json:"attendance"`
	} `json:"weights"`
	Assignments   []gradebookAssignmentMeta `json:"assignments"`
	Quizzes       []gradebookQuizMeta       `json:"quizzes"`
	TotalMeetings int                       `json:"total_meetings"`
	Summary       struct {
		StudentCount      int     `json:"student_count"`
		ClassAvg          float64 `json:"class_avg"`
		PassCount         int     `json:"pass_count"`
		NeedRemedialCount int     `json:"need_remedial_count"`
		HighestScore      float64 `json:"highest_score"`
	} `json:"summary"`
	Rows []gradebookStudentRow `json:"rows"`
}

func roundOneDecimal(val float64) float64 {
	return math.Round(val*10) / 10
}

func gradePredicate(score float64) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 75:
		return "C"
	default:
		return "D"
	}
}

func resolveGradebookWeights(wAssign, wQuiz, wAtt float64, hasAssign, hasQuiz, hasAtt bool) (float64, float64, float64) {
	if wAssign < 0 || wQuiz < 0 || wAtt < 0 || (wAssign+wQuiz+wAtt) <= 0 {
		wAssign, wQuiz, wAtt = 50, 35, 15
	}
	effAssign, effQuiz, effAtt := 0.0, 0.0, 0.0
	if hasAssign {
		effAssign = wAssign
	}
	if hasQuiz {
		effQuiz = wQuiz
	}
	if hasAtt {
		effAtt = wAtt
	}
	sum := effAssign + effQuiz + effAtt
	if sum <= 0 {
		return 0, 0, 0
	}
	return roundOneDecimal((effAssign / sum) * 100),
		roundOneDecimal((effQuiz / sum) * 100),
		roundOneDecimal((effAtt / sum) * 100)
}

func parseWeightParams(c echo.Context) (float64, float64, float64) {
	wAssign, errA := strconv.ParseFloat(c.QueryParam("w_assign"), 64)
	wQuiz, errQ := strconv.ParseFloat(c.QueryParam("w_quiz"), 64)
	wAtt, errT := strconv.ParseFloat(c.QueryParam("w_att"), 64)
	if errA != nil || errQ != nil || errT != nil || (wAssign+wQuiz+wAtt) <= 0 {
		return 50, 35, 15
	}
	if wAssign < 0 || wQuiz < 0 || wAtt < 0 {
		return 50, 35, 15
	}
	return wAssign, wQuiz, wAtt
}

func buildCourseGradebook(db *sql.DB, assignmentID int, rawWAssign, rawWQuiz, rawWAtt float64) (*gradebookPayload, error) {
	var payload gradebookPayload
	payload.Course.AssignmentID = assignmentID

	err := db.QueryRow(`
		SELECT ta.class_id, c.name, s.code, s.name, st.name,
		       COALESCE(ta.academic_year, ''), COALESCE(ta.semester, '')
		FROM teacher_assignments ta
		JOIN classes c ON c.id = ta.class_id
		JOIN subjects s ON s.id = ta.subject_id
		JOIN staff st ON st.id = ta.staff_id
		WHERE ta.id = ?
	`, assignmentID).Scan(
		&payload.Course.ClassID,
		&payload.Course.ClassName,
		&payload.Course.SubjectCode,
		&payload.Course.SubjectName,
		&payload.Course.TeacherName,
		&payload.Course.AcademicYear,
		&payload.Course.Semester,
	)
	if err != nil {
		return nil, err
	}

	// Collect meetings for assignment_id
	mRows, err := db.Query(`SELECT id, meeting_order FROM lms_meetings WHERE assignment_id = ? ORDER BY meeting_order ASC, id ASC`, assignmentID)
	if err != nil {
		return nil, err
	}
	var meetingIDs []int
	for mRows.Next() {
		var mid, morder int
		if mRows.Scan(&mid, &morder) == nil {
			meetingIDs = append(meetingIDs, mid)
		}
	}
	mRows.Close()
	payload.TotalMeetings = len(meetingIDs)

	// Collect assignments in this course
	aRows, err := db.Query(`
		SELECT a.id, m.meeting_order, a.title, COALESCE(a.max_points, 100)
		FROM lms_assignments a
		JOIN lms_meetings m ON m.id = a.meeting_id
		WHERE m.assignment_id = ? AND a.is_active = 1
		ORDER BY m.meeting_order ASC, a.id ASC
	`, assignmentID)
	if err != nil {
		return nil, err
	}
	payload.Assignments = make([]gradebookAssignmentMeta, 0)
	for aRows.Next() {
		var meta gradebookAssignmentMeta
		if aRows.Scan(&meta.ID, &meta.MeetingOrder, &meta.Title, &meta.MaxPoints) == nil {
			if meta.MaxPoints <= 0 {
				meta.MaxPoints = 100
			}
			payload.Assignments = append(payload.Assignments, meta)
		}
	}
	aRows.Close()

	// Collect active quizzes in this course
	qRows, err := db.Query(`
		SELECT q.id, m.meeting_order, q.title, COALESCE(q.passing_score, 75.0)
		FROM lms_quizzes q
		JOIN lms_meetings m ON m.id = q.meeting_id
		WHERE m.assignment_id = ? AND q.is_active = 1
		ORDER BY m.meeting_order ASC, q.id ASC
	`, assignmentID)
	if err != nil {
		return nil, err
	}
	payload.Quizzes = make([]gradebookQuizMeta, 0)
	for qRows.Next() {
		var meta gradebookQuizMeta
		if qRows.Scan(&meta.ID, &meta.MeetingOrder, &meta.Title, &meta.PassingScore) == nil {
			payload.Quizzes = append(payload.Quizzes, meta)
		}
	}
	qRows.Close()

	hasAssign := len(payload.Assignments) > 0
	hasQuiz := len(payload.Quizzes) > 0
	hasAtt := payload.TotalMeetings > 0
	effA, effQ, effT := resolveGradebookWeights(rawWAssign, rawWQuiz, rawWAtt, hasAssign, hasQuiz, hasAtt)
	payload.Weights.Assignment = effA
	payload.Weights.Quiz = effQ
	payload.Weights.Attendance = effT

	// Collect active students in the class
	sRows, err := db.Query(`
		SELECT id, COALESCE(NULLIF(nis, ''), NULLIF(nis_siswa, ''), '-'), name
		FROM students
		WHERE class_id = ? AND status = 'active'
		ORDER BY name ASC
	`, payload.Course.ClassID)
	if err != nil {
		return nil, err
	}
	type stuBasic struct {
		id   int
		nis  string
		name string
	}
	var students []stuBasic
	for sRows.Next() {
		var st stuBasic
		if sRows.Scan(&st.id, &st.nis, &st.name) == nil {
			students = append(students, st)
		}
	}
	sRows.Close()

	// Preload submissions mapped by (student_id, assignment_id)
	type subInfo struct {
		score  sql.NullFloat64
		isLate int
	}
	subMap := make(map[string]subInfo)
	if hasAssign {
		subRows, err := db.Query(`
			SELECT sub.student_id, sub.assignment_id, sub.score, COALESCE(sub.is_late, 0)
			FROM lms_submissions sub
			JOIN lms_assignments a ON a.id = sub.assignment_id
			JOIN lms_meetings m ON m.id = a.meeting_id
			WHERE m.assignment_id = ? AND a.is_active = 1
		`, assignmentID)
		if err != nil {
			return nil, err
		}
		for subRows.Next() {
			var sid, aid, late int
			var sc sql.NullFloat64
			if subRows.Scan(&sid, &aid, &sc, &late) == nil {
				subMap[fmt.Sprintf("%d:%d", sid, aid)] = subInfo{score: sc, isLate: late}
			}
		}
		subRows.Close()
	}

	// Preload quiz attempts mapped by (student_id, quiz_id)
	type quizAttemptInfo struct {
		score    float64
		isPassed int
	}
	attemptMap := make(map[string]quizAttemptInfo)
	if hasQuiz {
		attRows, err := db.Query(`
			SELECT qa.student_id, qa.quiz_id, COALESCE(qa.score, 0), COALESCE(qa.is_passed, 0)
			FROM lms_quiz_attempts qa
			JOIN lms_quizzes q ON q.id = qa.quiz_id
			JOIN lms_meetings m ON m.id = q.meeting_id
			WHERE m.assignment_id = ? AND q.is_active = 1 AND qa.completed_at IS NOT NULL
		`, assignmentID)
		if err != nil {
			return nil, err
		}
		for attRows.Next() {
			var sid, qid, passed int
			var sc float64
			if attRows.Scan(&sid, &qid, &sc, &passed) == nil {
				attemptMap[fmt.Sprintf("%d:%d", sid, qid)] = quizAttemptInfo{score: sc, isPassed: passed}
			}
		}
		attRows.Close()
	}

	// Preload meeting attendances mapped by (student_id, meeting_id)
	attStatusMap := make(map[string]string)
	if hasAtt {
		maRows, err := db.Query(`
			SELECT la.student_id, la.meeting_id, COALESCE(la.status, 'H')
			FROM lms_attendances la
			JOIN lms_meetings m ON m.id = la.meeting_id
			WHERE m.assignment_id = ?
		`, assignmentID)
		if err != nil {
			return nil, err
		}
		for maRows.Next() {
			var sid, mid int
			var st string
			if maRows.Scan(&sid, &mid, &st) == nil {
				attStatusMap[fmt.Sprintf("%d:%d", sid, mid)] = strings.ToUpper(strings.TrimSpace(st))
			}
		}
		maRows.Close()
	}

	payload.Rows = make([]gradebookStudentRow, 0, len(students))
	totalFinalSum := 0.0

	for _, stu := range students {
		row := gradebookStudentRow{
			StudentID:        stu.id,
			NIS:              stu.nis,
			Name:             stu.name,
			AssignmentScores: make([]gradebookStudentAssignmentScore, 0, len(payload.Assignments)),
			QuizScores:       make([]gradebookStudentQuizScore, 0, len(payload.Quizzes)),
		}

		// Assignments
		assignSum := 0.0
		for _, a := range payload.Assignments {
			key := fmt.Sprintf("%d:%d", stu.id, a.ID)
			item := gradebookStudentAssignmentScore{
				AssignmentID: a.ID,
				Title:        a.Title,
				MaxPoints:    a.MaxPoints,
				Status:       "missing",
			}
			if sub, ok := subMap[key]; ok {
				item.IsLate = sub.isLate == 1
				row.SubmittedCount++
				if sub.score.Valid {
					val := sub.score.Float64
					item.RawScore = &val
					pct := (val / float64(a.MaxPoints)) * 100.0
					if pct > 100 {
						pct = 100
					}
					if pct < 0 {
						pct = 0
					}
					item.PercentScore = roundOneDecimal(pct)
					item.Status = "graded"
					row.GradedCount++
					assignSum += pct
				} else {
					item.Status = "submitted"
				}
			}
			row.AssignmentScores = append(row.AssignmentScores, item)
		}
		if hasAssign {
			row.AssignmentAvg = roundOneDecimal(assignSum / float64(len(payload.Assignments)))
		}

		// Quizzes
		quizSum := 0.0
		for _, q := range payload.Quizzes {
			key := fmt.Sprintf("%d:%d", stu.id, q.ID)
			item := gradebookStudentQuizScore{
				QuizID: q.ID,
				Title:  q.Title,
				Status: "not_attempted",
			}
			if att, ok := attemptMap[key]; ok {
				val := roundOneDecimal(att.score)
				item.Score = &val
				item.Status = "completed"
				item.IsPassed = att.isPassed == 1
				quizSum += att.score
			}
			row.QuizScores = append(row.QuizScores, item)
		}
		if hasQuiz {
			row.QuizAvg = roundOneDecimal(quizSum / float64(len(payload.Quizzes)))
		}

		// Attendance
		if hasAtt {
			for _, mid := range meetingIDs {
				st := attStatusMap[fmt.Sprintf("%d:%d", stu.id, mid)]
				if st == "" {
					st = "H"
				}
				switch st {
				case "H":
					row.AttHadir++
				case "S":
					row.AttSakit++
				case "I":
					row.AttIzin++
				case "A":
					row.AttAlpha++
				default:
					row.AttHadir++
				}
			}
			row.AttendancePct = roundOneDecimal((float64(row.AttHadir) / float64(payload.TotalMeetings)) * 100.0)
		}

		// Final Weighted Score
		weightSum := effA + effQ + effT
		if weightSum > 0 {
			final := ((row.AssignmentAvg * effA) + (row.QuizAvg * effQ) + (row.AttendancePct * effT)) / weightSum
			row.FinalScore = roundOneDecimal(final)
		}
		row.Predicate = gradePredicate(row.FinalScore)

		totalFinalSum += row.FinalScore
		if row.FinalScore >= 75 {
			payload.Summary.PassCount++
		} else {
			payload.Summary.NeedRemedialCount++
		}
		if row.FinalScore > payload.Summary.HighestScore {
			payload.Summary.HighestScore = row.FinalScore
		}

		payload.Rows = append(payload.Rows, row)
	}

	payload.Summary.StudentCount = len(payload.Rows)
	if payload.Summary.StudentCount > 0 {
		payload.Summary.ClassAvg = roundOneDecimal(totalFinalSum / float64(payload.Summary.StudentCount))
	}

	return &payload, nil
}

// GetTeacherGradebook returns the unified gradebook matrix for a teacher assignment.
func GetTeacherGradebook(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, err := strconv.Atoi(c.Param("assignment_id"))
		if err != nil || assignmentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID kelas penugasan tidak valid"})
		}

		teacherID := TeacherIDFromCtx(c)
		var ownerCount int
		_ = db.QueryRow("SELECT COUNT(*) FROM teacher_assignments WHERE id = ? AND staff_id = ?", assignmentID, teacherID).Scan(&ownerCount)
		if ownerCount == 0 {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Anda tidak memiliki akses ke kelas ini"})
		}

		wA, wQ, wT := parseWeightParams(c)
		gb, err := buildCourseGradebook(db, assignmentID, wA, wQ, wT)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyusun buku nilai kelas"})
		}

		return c.JSON(http.StatusOK, gb)
	}
}

// ExportTeacherGradebookExcel exports the complete LMS Gradebook of a course as an Excel file.
func ExportTeacherGradebookExcel(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, err := strconv.Atoi(c.Param("assignment_id"))
		if err != nil || assignmentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID kelas penugasan tidak valid"})
		}

		teacherID := TeacherIDFromCtx(c)
		var ownerCount int
		_ = db.QueryRow("SELECT COUNT(*) FROM teacher_assignments WHERE id = ? AND staff_id = ?", assignmentID, teacherID).Scan(&ownerCount)
		if ownerCount == 0 {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Anda tidak memiliki akses ke kelas ini"})
		}

		wA, wQ, wT := parseWeightParams(c)
		gb, err := buildCourseGradebook(db, assignmentID, wA, wQ, wT)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyusun buku nilai Excel"})
		}

		f := excelize.NewFile()
		defer f.Close()
		sheet := "Buku Nilai"
		f.SetSheetName("Sheet1", sheet)

		headerStyle, _ := f.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
			Fill: excelize.Fill{Type: "pattern", Color: []string{"18181B"}, Pattern: 1},
		})
		titleStyle, _ := f.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true, Size: 14},
		})

		f.SetCellValue(sheet, "A1", "BUKU NILAI & REKAP LMS")
		f.SetCellStyle(sheet, "A1", "A1", titleStyle)
		f.SetCellValue(sheet, "A2", fmt.Sprintf("%s (%s) — Kelas %s", gb.Course.SubjectName, gb.Course.SubjectCode, gb.Course.ClassName))
		f.SetCellValue(sheet, "A3", fmt.Sprintf("Guru: %s | Tahun %s Semester %s | Bobot Tugas %.0f%% • Kuis %.0f%% • Presensi %.0f%%",
			gb.Course.TeacherName, gb.Course.AcademicYear, gb.Course.Semester,
			gb.Weights.Assignment, gb.Weights.Quiz, gb.Weights.Attendance))

		headers := []string{"No", "NIS", "Nama Siswa"}
		for i, a := range gb.Assignments {
			headers = append(headers, fmt.Sprintf("T%d: %s", i+1, a.Title))
		}
		headers = append(headers, "Rata-rata Tugas")
		for i, q := range gb.Quizzes {
			headers = append(headers, fmt.Sprintf("K%d: %s", i+1, q.Title))
		}
		headers = append(headers, "Rata-rata Kuis", "Hadir", "S/I/A", "Presensi (%)", "Nilai Akhir", "Predikat")

		for i, htext := range headers {
			cell, _ := excelize.CoordinatesToCellName(i+1, 5)
			f.SetCellValue(sheet, cell, htext)
			f.SetCellStyle(sheet, cell, cell, headerStyle)
		}

		rowNum := 6
		for idx, st := range gb.Rows {
			vals := []interface{}{idx + 1, st.NIS, st.Name}
			for _, as := range st.AssignmentScores {
				if as.RawScore != nil {
					vals = append(vals, as.PercentScore)
				} else if as.Status == "submitted" {
					vals = append(vals, "Menunggu")
				} else {
					vals = append(vals, 0)
				}
			}
			vals = append(vals, st.AssignmentAvg)
			for _, qs := range st.QuizScores {
				if qs.Score != nil {
					vals = append(vals, *qs.Score)
				} else {
					vals = append(vals, 0)
				}
			}
			siaText := fmt.Sprintf("%d/%d/%d", st.AttSakit, st.AttIzin, st.AttAlpha)
			vals = append(vals, st.QuizAvg, st.AttHadir, siaText, st.AttendancePct, st.FinalScore, st.Predicate)

			for i, v := range vals {
				cell, _ := excelize.CoordinatesToCellName(i+1, rowNum)
				f.SetCellValue(sheet, cell, v)
			}
			rowNum++
		}

		f.SetColWidth(sheet, "A", "A", 6)
		f.SetColWidth(sheet, "B", "B", 16)
		f.SetColWidth(sheet, "C", "C", 28)
		if len(headers) > 3 {
			lastCol, _ := excelize.ColumnNumberToName(len(headers))
			f.SetColWidth(sheet, "D", lastCol, 14)
		}

		safeClass := strings.ReplaceAll(gb.Course.ClassName, " ", "_")
		setExcelHeaders(c, "Buku_Nilai_"+safeClass+"_"+time.Now().Format("20060102_150405")+".xlsx")
		return f.Write(c.Response().Writer)
	}
}

// GetStudentGrades returns the logged-in student's LMS grade recap across all subjects.
func GetStudentGrades(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentIDStr := studentIDFromCtx(c)
		studentID, err := strconv.Atoi(studentIDStr)
		if err != nil || studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		var classID int
		var studentName, className string
		err = db.QueryRow(`
			SELECT s.class_id, s.name, COALESCE(c.name, '-')
			FROM students s
			LEFT JOIN classes c ON c.id = s.class_id
			WHERE s.id = ?
		`, studentID).Scan(&classID, &studentName, &className)
		if err != nil || classID <= 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"student_name": studentName,
				"class_name":   className,
				"overall_avg":  0,
				"courses":      []interface{}{},
			})
		}

		// Collect teacher_assignments for student's class
		taRows, err := db.Query(`
			SELECT ta.id
			FROM teacher_assignments ta
			JOIN subjects sub ON sub.id = ta.subject_id
			WHERE ta.class_id = ?
			ORDER BY sub.name ASC
		`, classID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat daftar mata pelajaran"})
		}
		var assignmentIDs []int
		for taRows.Next() {
			var aid int
			if taRows.Scan(&aid) == nil {
				assignmentIDs = append(assignmentIDs, aid)
			}
		}
		taRows.Close()

		type studentCourseGrade struct {
			AssignmentID   int                               `json:"assignment_id"`
			SubjectCode    string                            `json:"subject_code"`
			SubjectName    string                            `json:"subject_name"`
			TeacherName    string                            `json:"teacher_name"`
			TotalMeetings  int                               `json:"total_meetings"`
			AttendancePct  float64                           `json:"attendance_pct"`
			AssignmentAvg  float64                           `json:"assignment_avg"`
			QuizAvg        float64                           `json:"quiz_avg"`
			FinalScore     float64                           `json:"final_score"`
			Predicate      string                            `json:"predicate"`
			Assignments    []gradebookStudentAssignmentScore `json:"assignments"`
			Quizzes        []gradebookStudentQuizScore       `json:"quizzes"`
			Weights        interface{}                       `json:"weights"`
		}

		courses := make([]studentCourseGrade, 0, len(assignmentIDs))
		sumFinal := 0.0
		scoredCourses := 0
		passedCount := 0

		for _, aid := range assignmentIDs {
			gb, err := buildCourseGradebook(db, aid, 50, 35, 15)
			if err != nil {
				continue
			}
			for _, r := range gb.Rows {
				if r.StudentID != studentID {
					continue
				}
				courses = append(courses, studentCourseGrade{
					AssignmentID:  aid,
					SubjectCode:   gb.Course.SubjectCode,
					SubjectName:   gb.Course.SubjectName,
					TeacherName:   gb.Course.TeacherName,
					TotalMeetings: gb.TotalMeetings,
					AttendancePct: r.AttendancePct,
					AssignmentAvg: r.AssignmentAvg,
					QuizAvg:       r.QuizAvg,
					FinalScore:    r.FinalScore,
					Predicate:     r.Predicate,
					Assignments:   r.AssignmentScores,
					Quizzes:       r.QuizScores,
					Weights:       gb.Weights,
				})
				if gb.TotalMeetings > 0 || len(gb.Assignments) > 0 || len(gb.Quizzes) > 0 {
					sumFinal += r.FinalScore
					scoredCourses++
					if r.FinalScore >= 75 {
						passedCount++
					}
				}
				break
			}
		}

		overallAvg := 0.0
		if scoredCourses > 0 {
			overallAvg = roundOneDecimal(sumFinal / float64(scoredCourses))
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"student_name":   studentName,
			"class_name":     className,
			"overall_avg":    overallAvg,
			"scored_courses": scoredCourses,
			"passed_courses": passedCount,
			"courses":        courses,
		})
	}
}
