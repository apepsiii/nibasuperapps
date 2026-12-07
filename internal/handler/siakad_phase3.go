package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/xuri/excelize/v2"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/shared"
)

func isHomeroomForClass(db *sql.DB, staffID, classID int, year string, sem int) bool {
	var cnt int
	_ = db.QueryRow(`SELECT COUNT(*) FROM homeroom_teachers WHERE staff_id = ? AND class_id = ? AND academic_year = ? AND semester = ?`,
		staffID, classID, year, sem).Scan(&cnt)
	return cnt > 0
}

// GetHomeroomDashboardData returns subject grade completion matrix and student report card rows for a homeroom class.
func GetHomeroomDashboardData(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		staffID, _ := c.Get("teacher_staff_id").(int)
		classID, err := strconv.Atoi(c.Param("class_id"))
		if err != nil || classID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "class_id tidak valid"})
		}
		year, sem := GetActiveAcademicPeriod(db)
		if !isHomeroomForClass(db, staffID, classID, year, sem) {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Anda bukan wali kelas untuk kelas ini"})
		}

		// 1. Subject grade completion status
		type subProgress struct {
			AssignmentID int    `json:"assignment_id"`
			SubjectName  string `json:"subject_name"`
			TeacherName  string `json:"teacher_name"`
			Submitted    int    `json:"submitted_count"`
			Total        int    `json:"total_students"`
		}
		var totalStudents int
		_ = db.QueryRow(`SELECT COUNT(*) FROM students WHERE class_id = ? AND status = 'active'`, classID).Scan(&totalStudents)

		subRows, err := db.Query(`
			SELECT ta.id, COALESCE(sub.name,''), COALESCE(st.name,''),
				(SELECT COUNT(*) FROM subject_grades sg WHERE sg.assignment_id = ta.id AND sg.status = 'submitted')
			FROM teacher_assignments ta
			JOIN subjects sub ON sub.id = ta.subject_id
			JOIN staff st ON st.id = ta.staff_id
			WHERE ta.class_id = ? AND ta.academic_year = ? AND ta.semester = ?
			ORDER BY sub.name ASC`, classID, year, sem)
		var progress []subProgress
		if err == nil {
			defer subRows.Close()
			for subRows.Next() {
				var sp subProgress
				if subRows.Scan(&sp.AssignmentID, &sp.SubjectName, &sp.TeacherName, &sp.Submitted) == nil {
					sp.Total = totalStudents
					progress = append(progress, sp)
				}
			}
		}
		if progress == nil {
			progress = []subProgress{}
		}

		// 2. Students + auto attendance + saved report card
		sRows, err := db.Query(`
			SELECT s.id, COALESCE(s.nis,''), COALESCE(s.name,''),
				COALESCE(rc.id, 0),
				COALESCE(rc.att_sakit, (SELECT COUNT(*) FROM student_leave_requests lr WHERE lr.student_id = s.id AND lr.status = 'approved' AND lr.leave_type IN ('Sakit', 'sakit'))),
				COALESCE(rc.att_izin, (SELECT COUNT(*) FROM student_leave_requests lr WHERE lr.student_id = s.id AND lr.status = 'approved' AND lr.leave_type IN ('Izin', 'izin'))),
				COALESCE(rc.att_alpa, 0),
				COALESCE(rc.homeroom_note, ''),
				COALESCE(rc.promotion_status, ''),
				COALESCE(rc.status, 'draft'),
				COALESCE(rc.published_at, '')
			FROM students s
			LEFT JOIN report_cards rc ON rc.student_id = s.id AND rc.academic_year = ? AND rc.semester = ?
			WHERE s.class_id = ? AND s.status = 'active'
			ORDER BY s.name ASC`, year, sem, classID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat data siswa wali kelas"})
		}
		defer sRows.Close()

		var cards []models.ReportCard
		for sRows.Next() {
			var rc models.ReportCard
			if sRows.Scan(&rc.StudentID, &rc.StudentNIS, &rc.StudentName, &rc.ID,
				&rc.AttSakit, &rc.AttIzin, &rc.AttAlpa, &rc.HomeroomNote, &rc.PromotionStatus, &rc.Status, &rc.PublishedAt) == nil {
				rc.ClassID = classID
				rc.AcademicYear = year
				rc.Semester = sem
				cards = append(cards, rc)
			}
		}
		if cards == nil {
			cards = []models.ReportCard{}
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":           "success",
			"academic_year":    year,
			"semester":         sem,
			"subject_progress": progress,
			"students":         cards,
		})
	}
}

// SaveHomeroomReportCards saves or publishes report card records for a homeroom class.
func SaveHomeroomReportCards(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		staffID, _ := c.Get("teacher_staff_id").(int)
		classID, err := strconv.Atoi(c.Param("class_id"))
		if err != nil || classID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "class_id tidak valid"})
		}
		year, sem := GetActiveAcademicPeriod(db)
		if !isHomeroomForClass(db, staffID, classID, year, sem) {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Anda bukan wali kelas untuk kelas ini"})
		}

		var req struct {
			Items []models.ReportCard `json:"items"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}

		for _, item := range req.Items {
			if item.StudentID <= 0 {
				continue
			}
			var existingStatus string
			_ = db.QueryRow(`SELECT status FROM report_cards WHERE student_id = ? AND academic_year = ? AND semester = ?`,
				item.StudentID, year, sem).Scan(&existingStatus)
			if existingStatus == "published" {
				return c.JSON(http.StatusConflict, map[string]string{"message": "Rapor yang sudah dipublikasikan terkunci. Buka publikasi terlebih dahulu untuk mengubah."})
			}

			st := item.Status
			if st != "finalized" && st != "published" {
				st = "draft"
			}

			if config.IsMySQL() {
				if st == "published" {
					_, err = db.Exec(`INSERT INTO report_cards (student_id, class_id, academic_year, semester, att_sakit, att_izin, att_alpa, homeroom_note, promotion_status, status, published_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'published', CURRENT_TIMESTAMP)
						ON DUPLICATE KEY UPDATE att_sakit=VALUES(att_sakit), att_izin=VALUES(att_izin), att_alpa=VALUES(att_alpa), homeroom_note=VALUES(homeroom_note), promotion_status=VALUES(promotion_status), status='published', published_at=CURRENT_TIMESTAMP`,
						item.StudentID, classID, year, sem, item.AttSakit, item.AttIzin, item.AttAlpa, item.HomeroomNote, item.PromotionStatus)
				} else {
					_, err = db.Exec(`INSERT INTO report_cards (student_id, class_id, academic_year, semester, att_sakit, att_izin, att_alpa, homeroom_note, promotion_status, status, published_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
						ON DUPLICATE KEY UPDATE att_sakit=VALUES(att_sakit), att_izin=VALUES(att_izin), att_alpa=VALUES(att_alpa), homeroom_note=VALUES(homeroom_note), promotion_status=VALUES(promotion_status), status=VALUES(status), published_at=NULL`,
						item.StudentID, classID, year, sem, item.AttSakit, item.AttIzin, item.AttAlpa, item.HomeroomNote, item.PromotionStatus, st)
				}
			} else {
				if st == "published" {
					_, err = db.Exec(`INSERT INTO report_cards (student_id, class_id, academic_year, semester, att_sakit, att_izin, att_alpa, homeroom_note, promotion_status, status, published_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'published', CURRENT_TIMESTAMP)
						ON CONFLICT(student_id, academic_year, semester) DO UPDATE SET att_sakit=excluded.att_sakit, att_izin=excluded.att_izin, att_alpa=excluded.att_alpa, homeroom_note=excluded.homeroom_note, promotion_status=excluded.promotion_status, status='published', published_at=CURRENT_TIMESTAMP`,
						item.StudentID, classID, year, sem, item.AttSakit, item.AttIzin, item.AttAlpa, item.HomeroomNote, item.PromotionStatus)
				} else {
					_, err = db.Exec(`INSERT INTO report_cards (student_id, class_id, academic_year, semester, att_sakit, att_izin, att_alpa, homeroom_note, promotion_status, status, published_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
						ON CONFLICT(student_id, academic_year, semester) DO UPDATE SET att_sakit=excluded.att_sakit, att_izin=excluded.att_izin, att_alpa=excluded.att_alpa, homeroom_note=excluded.homeroom_note, promotion_status=excluded.promotion_status, status=excluded.status, published_at=NULL`,
						item.StudentID, classID, year, sem, item.AttSakit, item.AttIzin, item.AttAlpa, item.HomeroomNote, item.PromotionStatus, st)
				}
			}
			if err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan rapor: " + err.Error()})
			}
		}

		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Data rapor kelas berhasil disimpan"})
	}
}

// UnpublishHomeroomReportCard unlocks a published report card back to finalized.
func UnpublishHomeroomReportCard(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		if _, err := db.Exec(`UPDATE report_cards SET status = 'finalized', published_at = NULL WHERE id = ?`, id); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuka kunci rapor"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Publikasi rapor dibuka kembali"})
	}
}

type reportCardSubjectRow struct {
	No             int     `json:"no"`
	SubjectName    string  `json:"subject_name"`
	Category       string  `json:"category"`
	FinalScore     float64 `json:"final_score"`
	CompetencyDesc string  `json:"competency_desc"`
}

type reportCardPKLRow struct {
	IndustryName string  `json:"industry_name"`
	Period       string  `json:"period"`
	FinalScore   float64 `json:"final_score"`
	Predicate    string  `json:"predicate"`
	Notes        string  `json:"notes"`
}

// BuildStudentReportCardPayload assembles full Kurikulum Merdeka report card data for view or A4 print.
func BuildStudentReportCardPayload(db *sql.DB, studentID int, year string, sem int) (map[string]interface{}, error) {
	var studentName, studentNIS, className, majorName string
	var classID int
	err := db.QueryRow(`
		SELECT COALESCE(s.name,''), COALESCE(s.nis,''), COALESCE(s.class_id,0), COALESCE(c.name,''), COALESCE(m.name,'')
		FROM students s
		LEFT JOIN classes c ON c.id = s.class_id
		LEFT JOIN majors m ON m.id = c.major_id
		WHERE s.id = ?`, studentID).Scan(&studentName, &studentNIS, &classID, &className, &majorName)
	if err != nil {
		return nil, err
	}

	var homeroomName, homeroomNIP string
	_ = db.QueryRow(`SELECT COALESCE(st.name,''), COALESCE(st.nip,'')
		FROM homeroom_teachers ht JOIN staff st ON st.id = ht.staff_id
		WHERE ht.class_id = ? AND ht.academic_year = ? AND ht.semester = ? LIMIT 1`,
		classID, year, sem).Scan(&homeroomName, &homeroomNIP)

	var rc models.ReportCard
	rc.StudentID = studentID
	rc.ClassID = classID
	rc.AcademicYear = year
	rc.Semester = sem
	rc.Status = "draft"
	_ = db.QueryRow(`SELECT id, att_sakit, att_izin, att_alpa, COALESCE(homeroom_note,''), COALESCE(promotion_status,''), status, COALESCE(published_at,'')
		FROM report_cards WHERE student_id = ? AND academic_year = ? AND semester = ?`,
		studentID, year, sem).Scan(&rc.ID, &rc.AttSakit, &rc.AttIzin, &rc.AttAlpa, &rc.HomeroomNote, &rc.PromotionStatus, &rc.Status, &rc.PublishedAt)

	var subjects []reportCardSubjectRow
	sRows, err := db.Query(`
		SELECT sub.name, COALESCE(sub.category,''), sg.final_score, COALESCE(sg.competency_desc,'')
		FROM subject_grades sg
		JOIN teacher_assignments ta ON ta.id = sg.assignment_id
		JOIN subjects sub ON sub.id = ta.subject_id
		WHERE sg.student_id = ? AND ta.academic_year = ? AND ta.semester = ?
		ORDER BY sub.category ASC, sub.name ASC`, studentID, year, sem)
	if err == nil {
		defer sRows.Close()
		rowNo := 1
		for sRows.Next() {
			var r reportCardSubjectRow
			if sRows.Scan(&r.SubjectName, &r.Category, &r.FinalScore, &r.CompetencyDesc) == nil {
				r.No = rowNo
				rowNo++
				subjects = append(subjects, r)
			}
		}
	}
	if subjects == nil {
		subjects = []reportCardSubjectRow{}
	}

	var ekskuls []models.StudentExtracurricular
	eRows, err := db.Query(`
		SELECT e.name, se.predicate, COALESCE(se.description,'')
		FROM student_extracurriculars se JOIN extracurriculars e ON e.id = se.extracurricular_id
		WHERE se.student_id = ? AND se.academic_year = ? AND se.semester = ?`, studentID, year, sem)
	if err == nil {
		defer eRows.Close()
		for eRows.Next() {
			var ex models.StudentExtracurricular
			if eRows.Scan(&ex.Extracurricular, &ex.Predicate, &ex.Description) == nil {
				ekskuls = append(ekskuls, ex)
			}
		}
	}
	if ekskuls == nil {
		ekskuls = []models.StudentExtracurricular{}
	}

	var p5List []models.P5StudentAssessment
	pRows, err := db.Query(`
		SELECT p.title, a.dimension_scores, COALESCE(a.notes,'')
		FROM p5_student_assessments a JOIN p5_projects p ON p.id = a.project_id
		WHERE a.student_id = ? AND p.academic_year = ? AND p.semester = ?`, studentID, year, sem)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p models.P5StudentAssessment
			if pRows.Scan(&p.ProjectTitle, &p.DimensionScores, &p.Notes) == nil {
				p5List = append(p5List, p)
			}
		}
	}
	if p5List == nil {
		p5List = []models.P5StudentAssessment{}
	}

	// PKL placements (optional, populated once Phase 4 table exists)
	var pklList []reportCardPKLRow
	pklRows, err := db.Query(`
		SELECT COALESCE(i.name,''), COALESCE(p.start_date,''), COALESCE(p.end_date,''), COALESCE(p.final_score,0), COALESCE(p.predicate,''), COALESCE(p.notes,'')
		FROM pkl_placements p LEFT JOIN pkl_industries i ON i.id = p.industry_id
		WHERE p.student_id = ? AND p.academic_year = ?`, studentID, year)
	if err == nil {
		defer pklRows.Close()
		for pklRows.Next() {
			var pk reportCardPKLRow
			var sDate, eDate string
			if pklRows.Scan(&pk.IndustryName, &sDate, &eDate, &pk.FinalScore, &pk.Predicate, &pk.Notes) == nil {
				pk.Period = strings.TrimSpace(sDate + " s/d " + eDate)
				pklList = append(pklList, pk)
			}
		}
	}
	if pklList == nil {
		pklList = []reportCardPKLRow{}
	}

	schoolName := "SMK NIBA"
	_ = db.QueryRow("SELECT setting_value FROM school_settings WHERE setting_key = 'school_name'").Scan(&schoolName)

	return map[string]interface{}{
		"SchoolName":    schoolName,
		"StudentName":   studentName,
		"StudentNIS":    studentNIS,
		"ClassName":     className,
		"MajorName":     majorName,
		"AcademicYear":  year,
		"Semester":      sem,
		"HomeroomName":  homeroomName,
		"HomeroomNIP":   homeroomNIP,
		"ReportCard":    rc,
		"Subjects":      subjects,
		"Ekskuls":       ekskuls,
		"P5Assessments": p5List,
		"PKLList":       pklList,
	}, nil
}

// PrintReportCardPage renders the printable A4 HTML report card.
func PrintReportCardPage(db *sql.DB, studentSelfOnly bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		year, sem := GetActiveAcademicPeriod(db)
		if qy := strings.TrimSpace(c.QueryParam("academic_year")); qy != "" {
			year = qy
		}
		if qs, err := strconv.Atoi(c.QueryParam("semester")); err == nil && (qs == 1 || qs == 2) {
			sem = qs
		}

		var studentID int
		if studentSelfOnly {
			studentID = shared.StudentIDFromContext(c)
		} else {
			studentID, _ = strconv.Atoi(c.Param("student_id"))
		}
		if studentID <= 0 {
			return c.String(http.StatusBadRequest, "Siswa tidak valid")
		}

		data, err := BuildStudentReportCardPayload(db, studentID, year, sem)
		if err != nil {
			return c.String(http.StatusNotFound, "Data siswa tidak ditemukan")
		}
		if studentSelfOnly {
			rc := data["ReportCard"].(models.ReportCard)
			if rc.Status != "published" {
				return c.String(http.StatusForbidden, "Rapor belum dipublikasikan oleh wali kelas")
			}
		}
		return c.Render(http.StatusOK, "report_card.html", data)
	}
}

// ExportHomeroomLegerExcel exports a class-wide Excel leger of all subject final scores.
func ExportHomeroomLegerExcel(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		staffID, _ := c.Get("teacher_staff_id").(int)
		classID, err := strconv.Atoi(c.Param("class_id"))
		if err != nil || classID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "class_id tidak valid"})
		}
		year, sem := GetActiveAcademicPeriod(db)
		if !isHomeroomForClass(db, staffID, classID, year, sem) {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Anda bukan wali kelas untuk kelas ini"})
		}

		type colSub struct {
			AssignID int
			Name     string
		}
		var cols []colSub
		cRows, err := db.Query(`SELECT ta.id, sub.name FROM teacher_assignments ta JOIN subjects sub ON sub.id = ta.subject_id
			WHERE ta.class_id = ? AND ta.academic_year = ? AND ta.semester = ? ORDER BY sub.name ASC`, classID, year, sem)
		if err == nil {
			defer cRows.Close()
			for cRows.Next() {
				var cs colSub
				if cRows.Scan(&cs.AssignID, &cs.Name) == nil {
					cols = append(cols, cs)
				}
			}
		}

		f := excelize.NewFile()
		sheet := "Leger Nilai"
		f.SetSheetName("Sheet1", sheet)
		f.SetCellValue(sheet, "A1", "NIS")
		f.SetCellValue(sheet, "B1", "Nama Siswa")
		for idx, cs := range cols {
			colLetter, _ := excelize.ColumnNumberToName(idx + 3)
			f.SetCellValue(sheet, colLetter+"1", cs.Name)
		}
		avgCol, _ := excelize.ColumnNumberToName(len(cols) + 3)
		f.SetCellValue(sheet, avgCol+"1", "Rata-Rata")

		type legerStudent struct {
			id        int
			nis, name string
		}
		var students []legerStudent
		sRows, err := db.Query(`SELECT id, COALESCE(nis,''), COALESCE(name,'') FROM students WHERE class_id = ? AND status = 'active' ORDER BY name ASC`, classID)
		if err == nil {
			for sRows.Next() {
				var st legerStudent
				if sRows.Scan(&st.id, &st.nis, &st.name) == nil {
					students = append(students, st)
				}
			}
			sRows.Close()
		}

		for idxRow, st := range students {
			rowNum := idxRow + 2
			f.SetCellValue(sheet, fmt.Sprintf("A%d", rowNum), st.nis)
			f.SetCellValue(sheet, fmt.Sprintf("B%d", rowNum), st.name)
			var sum float64
			var cnt int
			for idx, cs := range cols {
				var sc float64
				if db.QueryRow(`SELECT final_score FROM subject_grades WHERE student_id = ? AND assignment_id = ?`, st.id, cs.AssignID).Scan(&sc) == nil {
					colLetter, _ := excelize.ColumnNumberToName(idx + 3)
					f.SetCellValue(sheet, fmt.Sprintf("%s%d", colLetter, rowNum), sc)
					sum += sc
					cnt++
				}
			}
			if cnt > 0 {
				f.SetCellValue(sheet, fmt.Sprintf("%s%d", avgCol, rowNum), fmt.Sprintf("%.2f", sum/float64(cnt)))
			}
		}

		c.Response().Header().Set(echo.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Response().Header().Set(echo.HeaderContentDisposition, fmt.Sprintf(`attachment; filename="leger_kelas_%d.xlsx"`, classID))
		return f.Write(c.Response().Writer)
	}
}

// GetStudentPublishedReportCards returns ONLY published report cards for the authenticated student.
func GetStudentPublishedReportCards(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Unauthorized"})
		}

		rows, err := db.Query(`
			SELECT rc.id, rc.academic_year, rc.semester, COALESCE(c.name,''), rc.att_sakit, rc.att_izin, rc.att_alpa,
				COALESCE(rc.homeroom_note,''), COALESCE(rc.promotion_status,''), COALESCE(rc.published_at,'')
			FROM report_cards rc
			LEFT JOIN classes c ON c.id = rc.class_id
			WHERE rc.student_id = ? AND rc.status = 'published'
			ORDER BY rc.academic_year DESC, rc.semester DESC`, studentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat rapor"})
		}
		defer rows.Close()

		type rcRow struct {
			id, sem, s, i, a               int
			yr, cname, note, promo, pubAt string
		}
		var rcRows []rcRow
		for rows.Next() {
			var r rcRow
			if rows.Scan(&r.id, &r.yr, &r.sem, &r.cname, &r.s, &r.i, &r.a, &r.note, &r.promo, &r.pubAt) == nil {
				rcRows = append(rcRows, r)
			}
		}
		rows.Close()

		var list []map[string]interface{}
		for _, r := range rcRows {
			payload, _ := BuildStudentReportCardPayload(db, studentID, r.yr, r.sem)
			list = append(list, map[string]interface{}{
				"id":               r.id,
				"academic_year":    r.yr,
				"semester":         r.sem,
				"class_name":       r.cname,
				"att_sakit":        r.s,
				"att_izin":         r.i,
				"att_alpa":         r.a,
				"homeroom_note":    r.note,
				"promotion_status": r.promo,
				"published_at":     r.pubAt,
				"detail":           payload,
			})
		}
		if list == nil {
			list = []map[string]interface{}{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}
