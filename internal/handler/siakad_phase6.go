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

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/shared"
)

// EvaluateExamEligibility checks finance arrears, LMS task completion, and active dispensations for a student.
func EvaluateExamEligibility(db *sql.DB, studentID, examPeriodID int) (*models.ExamEligibilityResult, error) {
	var ep models.ExamPeriod
	var act, reqFin, reqGr int
	err := db.QueryRow(`
		SELECT id, academic_year, semester, title, exam_type, COALESCE(start_date,''), COALESCE(end_date,''),
			is_active, require_finance_clear, max_unpaid_amount, require_grade_clear, min_task_completion_pct
		FROM exam_periods WHERE id = ?`, examPeriodID).Scan(
		&ep.ID, &ep.AcademicYear, &ep.Semester, &ep.Title, &ep.ExamType, &ep.StartDate, &ep.EndDate,
		&act, &reqFin, &ep.MaxUnpaidAmount, &reqGr, &ep.MinTaskCompletionPct)
	if err != nil {
		return nil, err
	}
	ep.IsActive = act == 1
	ep.RequireFinanceClear = reqFin == 1
	ep.RequireGradeClear = reqGr == 1

	res := &models.ExamEligibilityResult{
		ExamPeriod: ep,
		FinanceOK:  true,
		GradesOK:   true,
	}

	// 1. Check active override / dispensation
	var bypassFin, bypassGr int
	var reason, expiresAt string
	hasOverride := false
	if db.QueryRow(`SELECT bypass_finance, bypass_grades, COALESCE(reason,''), COALESCE(expires_at,'')
		FROM exam_card_overrides WHERE exam_period_id = ? AND student_id = ?`, examPeriodID, studentID).
		Scan(&bypassFin, &bypassGr, &reason, &expiresAt) == nil {
		today := time.Now().Format("2006-01-02")
		if expiresAt == "" || expiresAt >= today {
			hasOverride = true
			res.HasOverride = true
			res.OverrideReason = reason
		}
	}

	// 2. Finance check (sum unpaid/partial invoices due on or before exam start)
	if ep.StartDate != "" {
		_ = db.QueryRow(`SELECT COALESCE(SUM(amount - paid_amount), 0) FROM student_invoices
			WHERE student_id = ? AND status IN ('unpaid','partial') AND (due_date IS NULL OR due_date <= ?)`,
			studentID, ep.StartDate).Scan(&res.UnpaidAmount)
	} else {
		_ = db.QueryRow(`SELECT COALESCE(SUM(amount - paid_amount), 0) FROM student_invoices
			WHERE student_id = ? AND status IN ('unpaid','partial')`, studentID).Scan(&res.UnpaidAmount)
	}
	if ep.RequireFinanceClear && res.UnpaidAmount > ep.MaxUnpaidAmount {
		if !(hasOverride && bypassFin == 1) {
			res.FinanceOK = false
		}
	}

	// 3. Academic / LMS task completion check for student's class in active period
	var classID int
	_ = db.QueryRow(`SELECT COALESCE(class_id, 0) FROM students WHERE id = ?`, studentID).Scan(&classID)
	var totalTasks, completedTasks int
	if classID > 0 {
		_ = db.QueryRow(`
			SELECT COUNT(a.id),
				SUM(CASE WHEN sub.id IS NOT NULL THEN 1 ELSE 0 END)
			FROM lms_assignments a
			JOIN lms_meetings m ON m.id = a.meeting_id
			JOIN teacher_assignments ta ON ta.id = m.assignment_id
			LEFT JOIN lms_submissions sub ON sub.assignment_id = a.id AND sub.student_id = ?
			WHERE ta.class_id = ? AND ta.academic_year = ? AND ta.semester = ?`,
			studentID, classID, ep.AcademicYear, ep.Semester).Scan(&totalTasks, &completedTasks)
	}
	if totalTasks > 0 {
		res.MissingTasks = totalTasks - completedTasks
		res.TaskCompletionPct = math.Round((float64(completedTasks)/float64(totalTasks))*10000) / 100
		if ep.RequireGradeClear && res.TaskCompletionPct < ep.MinTaskCompletionPct {
			if !(hasOverride && bypassGr == 1) {
				res.GradesOK = false
			}
		}
	} else {
		res.TaskCompletionPct = 100
	}

	// 4. Load exam card if generated
	var card models.ExamCard
	if db.QueryRow(`SELECT id, exam_period_id, student_id, participant_number, COALESCE(room_name,''), COALESCE(seat_number,''), qr_token, COALESCE(issued_at,'')
		FROM exam_cards WHERE exam_period_id = ? AND student_id = ?`, examPeriodID, studentID).
		Scan(&card.ID, &card.ExamPeriodID, &card.StudentID, &card.ParticipantNumber, &card.RoomName, &card.SeatNumber, &card.QRToken, &card.IssuedAt) == nil {
		res.Card = &card
	}

	res.Eligible = res.FinanceOK && res.GradesOK
	return res, nil
}

func AdminCreateExamPeriod(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.ExamPeriod
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Title) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Judul periode ujian wajib diisi"})
		}
		year, sem := GetActiveAcademicPeriod(db)
		if req.AcademicYear == "" {
			req.AcademicYear = year
		}
		if req.Semester != 1 && req.Semester != 2 {
			req.Semester = sem
		}
		if req.ExamType == "" {
			req.ExamType = "SAS"
		}
		if req.MinTaskCompletionPct <= 0 {
			req.MinTaskCompletionPct = 80
		}
		rf, rg := 0, 0
		if req.RequireFinanceClear {
			rf = 1
		}
		if req.RequireGradeClear {
			rg = 1
		}
		if req.IsActive {
			_, _ = db.Exec("UPDATE exam_periods SET is_active = 0")
		}
		act := 0
		if req.IsActive {
			act = 1
		}
		res, err := db.Exec(`INSERT INTO exam_periods (academic_year, semester, title, exam_type, start_date, end_date, is_active, require_finance_clear, max_unpaid_amount, require_grade_clear, min_task_completion_pct)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			req.AcademicYear, req.Semester, strings.TrimSpace(req.Title), req.ExamType, req.StartDate, req.EndDate, act, rf, req.MaxUnpaidAmount, rg, req.MinTaskCompletionPct)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuat periode ujian"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}

func AdminListExamPeriods(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`SELECT id, academic_year, semester, title, exam_type, COALESCE(start_date,''), COALESCE(end_date,''), is_active, require_finance_clear, max_unpaid_amount, require_grade_clear, min_task_completion_pct FROM exam_periods ORDER BY id DESC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat periode ujian"})
		}
		defer rows.Close()
		var list []models.ExamPeriod
		for rows.Next() {
			var ep models.ExamPeriod
			var act, rf, rg int
			if rows.Scan(&ep.ID, &ep.AcademicYear, &ep.Semester, &ep.Title, &ep.ExamType, &ep.StartDate, &ep.EndDate, &act, &rf, &ep.MaxUnpaidAmount, &rg, &ep.MinTaskCompletionPct) == nil {
				ep.IsActive = act == 1
				ep.RequireFinanceClear = rf == 1
				ep.RequireGradeClear = rg == 1
				list = append(list, ep)
			}
		}
		if list == nil {
			list = []models.ExamPeriod{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// AdminGenerateExamCards generates participant numbers, room/seat assignments, and QR tokens for a class.
func AdminGenerateExamCards(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			ExamPeriodID int    `json:"exam_period_id"`
			ClassID      int    `json:"class_id"`
			RoomName     string `json:"room_name"`
			Prefix       string `json:"prefix"`
		}
		if err := c.Bind(&req); err != nil || req.ExamPeriodID <= 0 || req.ClassID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "exam_period_id dan class_id wajib diisi"})
		}
		if strings.TrimSpace(req.Prefix) == "" {
			req.Prefix = "UJ"
		}
		if strings.TrimSpace(req.RoomName) == "" {
			req.RoomName = "Ruang 01"
		}

		rows, err := db.Query(`SELECT id FROM students WHERE class_id = ? AND status = 'active' ORDER BY name ASC`, req.ClassID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat siswa kelas"})
		}
		var sids []int
		for rows.Next() {
			var sid int
			if rows.Scan(&sid) == nil {
				sids = append(sids, sid)
			}
		}
		rows.Close()

		generated := 0
		for idx, sid := range sids {
			partNo := fmt.Sprintf("%s-%d-%03d", req.Prefix, req.ClassID, idx+1)
			seatNo := fmt.Sprintf("%02d", idx+1)
			token := "EXM-" + randomHex(8)
			if config.IsMySQL() {
				_, err = db.Exec(`INSERT INTO exam_cards (exam_period_id, student_id, participant_number, room_name, seat_number, qr_token)
					VALUES (?, ?, ?, ?, ?, ?)
					ON DUPLICATE KEY UPDATE room_name=VALUES(room_name), seat_number=VALUES(seat_number)`,
					req.ExamPeriodID, sid, partNo, req.RoomName, seatNo, token)
			} else {
				_, err = db.Exec(`INSERT INTO exam_cards (exam_period_id, student_id, participant_number, room_name, seat_number, qr_token)
					VALUES (?, ?, ?, ?, ?, ?)
					ON CONFLICT(exam_period_id, student_id) DO UPDATE SET room_name=excluded.room_name, seat_number=excluded.seat_number`,
					req.ExamPeriodID, sid, partNo, req.RoomName, seatNo, token)
			}
			if err == nil {
				generated++
			}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "generated": generated})
	}
}

// AdminGrantExamOverride records an administrative dispensation for a student in an exam period.
func AdminGrantExamOverride(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.ExamCardOverride
		if err := c.Bind(&req); err != nil || req.ExamPeriodID <= 0 || req.StudentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "exam_period_id dan student_id wajib diisi"})
		}
		bf, bg := 0, 0
		if req.BypassFinance {
			bf = 1
		}
		if req.BypassGrades {
			bg = 1
		}
		if strings.TrimSpace(req.ApprovedBy) == "" {
			req.ApprovedBy = "Admin"
		}
		var err error
		if config.IsMySQL() {
			_, err = db.Exec(`INSERT INTO exam_card_overrides (exam_period_id, student_id, bypass_finance, bypass_grades, reason, approved_by, expires_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE bypass_finance=VALUES(bypass_finance), bypass_grades=VALUES(bypass_grades), reason=VALUES(reason), approved_by=VALUES(approved_by), expires_at=VALUES(expires_at)`,
				req.ExamPeriodID, req.StudentID, bf, bg, req.Reason, req.ApprovedBy, req.ExpiresAt)
		} else {
			_, err = db.Exec(`INSERT INTO exam_card_overrides (exam_period_id, student_id, bypass_finance, bypass_grades, reason, approved_by, expires_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(exam_period_id, student_id) DO UPDATE SET bypass_finance=excluded.bypass_finance, bypass_grades=excluded.bypass_grades, reason=excluded.reason, approved_by=excluded.approved_by, expires_at=excluded.expires_at`,
				req.ExamPeriodID, req.StudentID, bf, bg, req.Reason, req.ApprovedBy, req.ExpiresAt)
		}
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan dispensasi"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Dispensasi kartu ujian disimpan"})
	}
}

func getActiveExamPeriodID(db *sql.DB) int {
	var id int
	_ = db.QueryRow(`SELECT id FROM exam_periods WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&id)
	return id
}

// GetStudentExamCardStatus returns the student's eligibility checklist for the active exam period.
func GetStudentExamCardStatus(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		epID, _ := strconv.Atoi(c.QueryParam("exam_period_id"))
		if epID <= 0 {
			epID = getActiveExamPeriodID(db)
		}
		if epID <= 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "active": false})
		}
		res, err := EvaluateExamEligibility(db, studentID, epID)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Periode ujian tidak ditemukan"})
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "active": true, "eligibility": res})
	}
}

// PrintStudentExamCard enforces the server-side eligibility gate before rendering the printable exam card.
func PrintStudentExamCard(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		epID, _ := strconv.Atoi(c.QueryParam("exam_period_id"))
		if epID <= 0 {
			epID = getActiveExamPeriodID(db)
		}
		if epID <= 0 {
			return c.String(http.StatusNotFound, "Tidak ada periode ujian yang aktif")
		}
		elig, err := EvaluateExamEligibility(db, studentID, epID)
		if err != nil {
			return c.String(http.StatusNotFound, "Periode ujian tidak ditemukan")
		}
		if !elig.Eligible {
			return c.String(http.StatusForbidden, "Kartu ujian terkunci: syarat nilai atau keuangan belum terpenuhi")
		}
		if elig.Card == nil {
			return c.String(http.StatusNotFound, "Nomor peserta ujian Anda belum diterbitkan oleh Admin")
		}

		var studentName, studentNIS, className, photo string
		_ = db.QueryRow(`SELECT COALESCE(s.name,''), COALESCE(s.nis,''), COALESCE(c.name,''), COALESCE(s.photo,'')
			FROM students s LEFT JOIN classes c ON c.id = s.class_id WHERE s.id = ?`, studentID).
			Scan(&studentName, &studentNIS, &className, &photo)

		schoolName := "SMK NIBA"
		_ = db.QueryRow("SELECT setting_value FROM school_settings WHERE setting_key = 'school_name'").Scan(&schoolName)

		return c.Render(http.StatusOK, "exam_card.html", map[string]interface{}{
			"SchoolName":  schoolName,
			"StudentName": studentName,
			"StudentNIS":  studentNIS,
			"ClassName":   className,
			"Photo":       photo,
			"ExamPeriod":  elig.ExamPeriod,
			"Card":        elig.Card,
			"HasOverride": elig.HasOverride,
		})
	}
}

// VerifyExamCardQR validates an exam card's qr_token for room proctors.
func VerifyExamCardQR(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		token := strings.TrimSpace(c.Param("token"))
		if token == "" {
			return c.JSON(http.StatusBadRequest, map[string]interface{}{"valid": false, "message": "Token kosong"})
		}
		var epID, studID int
		var partNo, room, seat, sName, sNIS, cName, epTitle string
		err := db.QueryRow(`
			SELECT ec.exam_period_id, ec.student_id, ec.participant_number, COALESCE(ec.room_name,''), COALESCE(ec.seat_number,''),
				COALESCE(s.name,''), COALESCE(s.nis,''), COALESCE(c.name,''), COALESCE(ep.title,'')
			FROM exam_cards ec
			JOIN students s ON s.id = ec.student_id
			LEFT JOIN classes c ON c.id = s.class_id
			JOIN exam_periods ep ON ep.id = ec.exam_period_id
			WHERE ec.qr_token = ?`, token).Scan(&epID, &studID, &partNo, &room, &seat, &sName, &sNIS, &cName, &epTitle)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]interface{}{"valid": false, "message": "Kartu ujian tidak terdaftar"})
		}
		elig, _ := EvaluateExamEligibility(db, studID, epID)
		eligible := elig != nil && elig.Eligible
		return c.JSON(http.StatusOK, map[string]interface{}{
			"valid":              eligible,
			"student_name":       sName,
			"student_nis":        sNIS,
			"class_name":         cName,
			"exam_title":         epTitle,
			"participant_number": partNo,
			"room_name":          room,
			"seat_number":        seat,
		})
	}
}
