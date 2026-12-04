package handler

import (
	"database/sql"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
)

// GetEffectiveGradingScheme returns the subject's grading scheme for the period or sensible defaults (40/20/20/20, KKTP 75).
func GetEffectiveGradingScheme(db *sql.DB, subjectID int, academicYear string, semester int) models.GradingScheme {
	scheme := models.GradingScheme{
		SubjectID:      subjectID,
		AcademicYear:   academicYear,
		Semester:       semester,
		WeightLMS:      40,
		WeightPractice: 20,
		WeightSTS:      20,
		WeightSAS:      20,
		KKTP:           75,
	}
	_ = db.QueryRow(`SELECT id, weight_lms, weight_practice, weight_sts, weight_sas, kktp
		FROM grading_schemes WHERE subject_id = ? AND academic_year = ? AND semester = ?`,
		subjectID, academicYear, semester).Scan(
		&scheme.ID, &scheme.WeightLMS, &scheme.WeightPractice, &scheme.WeightSTS, &scheme.WeightSAS, &scheme.KKTP,
	)
	return scheme
}

// ComputeFinalScore calculates weighted final score rounded to 2 decimal places.
func ComputeFinalScore(lms, practice, sts, sas float64, scheme models.GradingScheme) float64 {
	raw := (lms*float64(scheme.WeightLMS) +
		practice*float64(scheme.WeightPractice) +
		sts*float64(scheme.WeightSTS) +
		sas*float64(scheme.WeightSAS)) / 100.0
	return math.Round(raw*100) / 100
}

// AdminListGradingSchemes lists all subjects with their effective grading scheme for the active period.
func AdminListGradingSchemes(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		year, sem := GetActiveAcademicPeriod(db)
		rows, err := db.Query(`SELECT id, name FROM subjects WHERE is_active = 1 ORDER BY name ASC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat mata pelajaran"})
		}
		defer rows.Close()

		var list []models.GradingScheme
		for rows.Next() {
			var subID int
			var subName string
			if err := rows.Scan(&subID, &subName); err == nil {
				sc := GetEffectiveGradingScheme(db, subID, year, sem)
				sc.SubjectName = subName
				list = append(list, sc)
			}
		}
		if list == nil {
			list = []models.GradingScheme{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// AdminUpsertGradingScheme saves component weights and KKTP for a subject, enforcing sum == 100.
func AdminUpsertGradingScheme(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.GradingScheme
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		if req.SubjectID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Mata pelajaran wajib dipilih"})
		}
		totalWeight := req.WeightLMS + req.WeightPractice + req.WeightSTS + req.WeightSAS
		if totalWeight != 100 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Total bobot (LMS + Praktik + STS + SAS) harus tepat 100%"})
		}
		if req.KKTP <= 0 || req.KKTP > 100 {
			req.KKTP = 75
		}
		year, sem := GetActiveAcademicPeriod(db)
		if strings.TrimSpace(req.AcademicYear) != "" {
			year = strings.TrimSpace(req.AcademicYear)
		}
		if req.Semester == 1 || req.Semester == 2 {
			sem = req.Semester
		}

		var err error
		if config.IsMySQL() {
			_, err = db.Exec(`INSERT INTO grading_schemes (subject_id, academic_year, semester, weight_lms, weight_practice, weight_sts, weight_sas, kktp)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE weight_lms = VALUES(weight_lms), weight_practice = VALUES(weight_practice), weight_sts = VALUES(weight_sts), weight_sas = VALUES(weight_sas), kktp = VALUES(kktp)`,
				req.SubjectID, year, sem, req.WeightLMS, req.WeightPractice, req.WeightSTS, req.WeightSAS, req.KKTP)
		} else {
			_, err = db.Exec(`INSERT INTO grading_schemes (subject_id, academic_year, semester, weight_lms, weight_practice, weight_sts, weight_sas, kktp)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(subject_id, academic_year, semester) DO UPDATE SET weight_lms = excluded.weight_lms, weight_practice = excluded.weight_practice, weight_sts = excluded.weight_sts, weight_sas = excluded.weight_sas, kktp = excluded.kktp`,
				req.SubjectID, year, sem, req.WeightLMS, req.WeightPractice, req.WeightSTS, req.WeightSAS, req.KKTP)
		}
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan skema bobot: " + err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Skema bobot nilai berhasil disimpan"})
	}
}

// GetTeacherSubjectGrades returns students in the assignment's class with their subject_grades and effective scheme.
func GetTeacherSubjectGrades(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, err := strconv.Atoi(c.Param("assignment_id"))
		if err != nil || assignmentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "assignment_id tidak valid"})
		}

		var classID, subjectID, sem int
		var year string
		err = db.QueryRow(`SELECT class_id, subject_id, COALESCE(academic_year,'2026/2027'), COALESCE(semester,1)
			FROM teacher_assignments WHERE id = ?`, assignmentID).Scan(&classID, &subjectID, &year, &sem)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Penugasan mengajar tidak ditemukan"})
		}

		scheme := GetEffectiveGradingScheme(db, subjectID, year, sem)

		rows, err := db.Query(`
			SELECT s.id, COALESCE(s.nis,''), COALESCE(s.name,''),
				COALESCE(g.id, 0), COALESCE(g.lms_score, 0), COALESCE(g.practice_score, 0),
				COALESCE(g.sts_score, 0), COALESCE(g.sas_score, 0), COALESCE(g.final_score, 0),
				COALESCE(g.is_overridden, 0), COALESCE(g.competency_desc, ''), COALESCE(g.status, 'draft'),
				COALESCE(g.updated_at, '')
			FROM students s
			LEFT JOIN subject_grades g ON g.student_id = s.id AND g.assignment_id = ?
			WHERE s.class_id = ? AND s.status = 'active'
			ORDER BY s.name ASC`, assignmentID, classID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat daftar nilai siswa"})
		}
		defer rows.Close()

		var list []models.SubjectGrade
		for rows.Next() {
			var sg models.SubjectGrade
			var ov int
			if err := rows.Scan(&sg.StudentID, &sg.StudentNIS, &sg.StudentName, &sg.ID,
				&sg.LMSScore, &sg.PracticeScore, &sg.STSScore, &sg.SASScore, &sg.FinalScore,
				&ov, &sg.CompetencyDesc, &sg.Status, &sg.UpdatedAt); err == nil {
				sg.AssignmentID = assignmentID
				sg.IsOverridden = ov == 1
				list = append(list, sg)
			}
		}
		if list == nil {
			list = []models.SubjectGrade{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status": "success",
			"scheme": scheme,
			"data":   list,
		})
	}
}

// SyncLMSGradesToSubjectGrades aggregates LMS assignment & quiz percentages per student and updates lms_score + final_score.
func SyncLMSGradesToSubjectGrades(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, err := strconv.Atoi(c.Param("assignment_id"))
		if err != nil || assignmentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "assignment_id tidak valid"})
		}

		var classID, subjectID, sem int
		var year string
		if err := db.QueryRow(`SELECT class_id, subject_id, COALESCE(academic_year,'2026/2027'), COALESCE(semester,1)
			FROM teacher_assignments WHERE id = ?`, assignmentID).Scan(&classID, &subjectID, &year, &sem); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Penugasan mengajar tidak ditemukan"})
		}
		scheme := GetEffectiveGradingScheme(db, subjectID, year, sem)

		studentRows, err := db.Query(`SELECT id FROM students WHERE class_id = ? AND status = 'active'`, classID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat siswa kelas"})
		}
		var studentIDs []int
		for studentRows.Next() {
			var sid int
			if studentRows.Scan(&sid) == nil {
				studentIDs = append(studentIDs, sid)
			}
		}
		studentRows.Close()

		synced := 0
		for _, sid := range studentIDs {
			var sumPct float64
			var countItems int

			// Assignment scores (%)
			aRows, err := db.Query(`
				SELECT COALESCE(sub.score, 0), COALESCE(a.max_points, 100)
				FROM lms_assignments a
				JOIN lms_meetings m ON m.id = a.meeting_id
				LEFT JOIN lms_submissions sub ON sub.assignment_id = a.id AND sub.student_id = ? AND sub.score IS NOT NULL
				WHERE m.assignment_id = ?`, sid, assignmentID)
			if err == nil {
				for aRows.Next() {
					var sc float64
					var maxP int
					if aRows.Scan(&sc, &maxP) == nil && maxP > 0 {
						sumPct += (sc / float64(maxP)) * 100.0
						countItems++
					}
				}
				aRows.Close()
			}

			// Quiz scores (%)
			qRows, err := db.Query(`
				SELECT COALESCE(MAX(qa.score), 0)
				FROM lms_quizzes q
				JOIN lms_meetings m ON m.id = q.meeting_id
				LEFT JOIN lms_quiz_attempts qa ON qa.quiz_id = q.id AND qa.student_id = ? AND qa.finished_at IS NOT NULL
				WHERE m.assignment_id = ?
				GROUP BY q.id`, sid, assignmentID)
			if err == nil {
				for qRows.Next() {
					var sc float64
					if qRows.Scan(&sc) == nil {
						sumPct += sc
						countItems++
					}
				}
				qRows.Close()
			}

			lmsAvg := 0.0
			if countItems > 0 {
				lmsAvg = math.Round((sumPct/float64(countItems))*100) / 100
			}

			var prac, sts, sas, curFinal float64
			var ov int
			err = db.QueryRow(`SELECT practice_score, sts_score, sas_score, final_score, is_overridden
				FROM subject_grades WHERE student_id = ? AND assignment_id = ?`, sid, assignmentID).Scan(&prac, &sts, &sas, &curFinal, &ov)
			newFinal := curFinal
			if err != nil || ov == 0 {
				newFinal = ComputeFinalScore(lmsAvg, prac, sts, sas, scheme)
			}

			if config.IsMySQL() {
				_, _ = db.Exec(`INSERT INTO subject_grades (student_id, assignment_id, lms_score, final_score, updated_at)
					VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
					ON DUPLICATE KEY UPDATE lms_score = VALUES(lms_score), final_score = IF(is_overridden=1, final_score, VALUES(final_score)), updated_at = CURRENT_TIMESTAMP`,
					sid, assignmentID, lmsAvg, newFinal)
			} else {
				_, _ = db.Exec(`INSERT INTO subject_grades (student_id, assignment_id, lms_score, final_score, updated_at)
					VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
					ON CONFLICT(student_id, assignment_id) DO UPDATE SET
						lms_score = excluded.lms_score,
						final_score = CASE WHEN subject_grades.is_overridden = 1 THEN subject_grades.final_score ELSE excluded.final_score END,
						updated_at = CURRENT_TIMESTAMP`,
					sid, assignmentID, lmsAvg, newFinal)
			}
			synced++
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":  "success",
			"synced":  synced,
			"message": "Nilai LMS berhasil disinkronkan ke rapor",
		})
	}
}

// SaveTeacherSubjectGrades bulk-saves offline components, optional override, competency description, and status.
func SaveTeacherSubjectGrades(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, err := strconv.Atoi(c.Param("assignment_id"))
		if err != nil || assignmentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "assignment_id tidak valid"})
		}

		var classID, subjectID, sem int
		var year string
		if err := db.QueryRow(`SELECT class_id, subject_id, COALESCE(academic_year,'2026/2027'), COALESCE(semester,1)
			FROM teacher_assignments WHERE id = ?`, assignmentID).Scan(&classID, &subjectID, &year, &sem); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Penugasan mengajar tidak ditemukan"})
		}
		_ = classID
		scheme := GetEffectiveGradingScheme(db, subjectID, year, sem)

		var req struct {
			Items []models.SubjectGrade `json:"items"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}

		for _, item := range req.Items {
			if item.StudentID <= 0 {
				continue
			}
			finalScore := item.FinalScore
			ovVal := 0
			if item.IsOverridden {
				ovVal = 1
			} else {
				finalScore = ComputeFinalScore(item.LMSScore, item.PracticeScore, item.STSScore, item.SASScore, scheme)
			}
			status := item.Status
			if status != "submitted" {
				status = "draft"
			}

			if config.IsMySQL() {
				_, err = tx.Exec(`INSERT INTO subject_grades (student_id, assignment_id, lms_score, practice_score, sts_score, sas_score, final_score, is_overridden, competency_desc, status, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
					ON DUPLICATE KEY UPDATE lms_score=VALUES(lms_score), practice_score=VALUES(practice_score), sts_score=VALUES(sts_score), sas_score=VALUES(sas_score), final_score=VALUES(final_score), is_overridden=VALUES(is_overridden), competency_desc=VALUES(competency_desc), status=VALUES(status), updated_at=CURRENT_TIMESTAMP`,
					item.StudentID, assignmentID, item.LMSScore, item.PracticeScore, item.STSScore, item.SASScore, finalScore, ovVal, strings.TrimSpace(item.CompetencyDesc), status)
			} else {
				_, err = tx.Exec(`INSERT INTO subject_grades (student_id, assignment_id, lms_score, practice_score, sts_score, sas_score, final_score, is_overridden, competency_desc, status, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
					ON CONFLICT(student_id, assignment_id) DO UPDATE SET
						lms_score=excluded.lms_score, practice_score=excluded.practice_score, sts_score=excluded.sts_score, sas_score=excluded.sas_score,
						final_score=excluded.final_score, is_overridden=excluded.is_overridden, competency_desc=excluded.competency_desc, status=excluded.status, updated_at=CURRENT_TIMESTAMP`,
					item.StudentID, assignmentID, item.LMSScore, item.PracticeScore, item.STSScore, item.SASScore, finalScore, ovVal, strings.TrimSpace(item.CompetencyDesc), status)
			}
			if err != nil {
				tx.Rollback()
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan nilai: " + err.Error()})
			}
		}
		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal commit nilai"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Nilai rapor mapel berhasil disimpan"})
	}
}

// === Extracurriculars ===

func AdminListExtracurriculars(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`SELECT e.id, e.name, e.coach_staff_id, COALESCE(s.name,''), e.is_active
			FROM extracurriculars e LEFT JOIN staff s ON s.id = e.coach_staff_id ORDER BY e.name ASC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat ekstrakurikuler"})
		}
		defer rows.Close()

		var list []models.Extracurricular
		for rows.Next() {
			var ex models.Extracurricular
			var coachID sql.NullInt64
			var active int
			if err := rows.Scan(&ex.ID, &ex.Name, &coachID, &ex.CoachName, &active); err == nil {
				if coachID.Valid {
					v := int(coachID.Int64)
					ex.CoachStaffID = &v
				}
				ex.IsActive = active == 1
				list = append(list, ex)
			}
		}
		if list == nil {
			list = []models.Extracurricular{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminCreateExtracurricular(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			Name         string `json:"name"`
			CoachStaffID *int   `json:"coach_staff_id"`
		}
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nama ekstrakurikuler wajib diisi"})
		}
		res, err := db.Exec(`INSERT INTO extracurriculars (name, coach_staff_id, is_active) VALUES (?, ?, 1)`,
			strings.TrimSpace(req.Name), req.CoachStaffID)
		if err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Ekstrakurikuler sudah ada"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}

func AdminDeleteExtracurricular(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		_, _ = db.Exec("DELETE FROM extracurriculars WHERE id = ?", id)
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

func SaveStudentExtracurricular(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.StudentExtracurricular
		if err := c.Bind(&req); err != nil || req.ExtracurricularID <= 0 || req.StudentID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Siswa dan Ekstrakurikuler wajib dipilih"})
		}
		year, sem := GetActiveAcademicPeriod(db)
		if req.AcademicYear == "" {
			req.AcademicYear = year
		}
		if req.Semester != 1 && req.Semester != 2 {
			req.Semester = sem
		}
		if strings.TrimSpace(req.Predicate) == "" {
			req.Predicate = "Baik"
		}
		var err error
		if config.IsMySQL() {
			_, err = db.Exec(`INSERT INTO student_extracurriculars (extracurricular_id, student_id, academic_year, semester, predicate, description)
				VALUES (?, ?, ?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE predicate = VALUES(predicate), description = VALUES(description)`,
				req.ExtracurricularID, req.StudentID, req.AcademicYear, req.Semester, req.Predicate, req.Description)
		} else {
			_, err = db.Exec(`INSERT INTO student_extracurriculars (extracurricular_id, student_id, academic_year, semester, predicate, description)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT(extracurricular_id, student_id, academic_year, semester) DO UPDATE SET predicate = excluded.predicate, description = excluded.description`,
				req.ExtracurricularID, req.StudentID, req.AcademicYear, req.Semester, req.Predicate, req.Description)
		}
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan nilai ekskul"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Nilai ekstrakurikuler disimpan"})
	}
}

func GetClassStudentExtracurriculars(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		classID, _ := strconv.Atoi(c.Param("class_id"))
		year, sem := GetActiveAcademicPeriod(db)
		rows, err := db.Query(`
			SELECT se.id, se.extracurricular_id, e.name, se.student_id, se.academic_year, se.semester, se.predicate, se.description
			FROM student_extracurriculars se
			JOIN extracurriculars e ON e.id = se.extracurricular_id
			JOIN students s ON s.id = se.student_id
			WHERE s.class_id = ? AND se.academic_year = ? AND se.semester = ?
			ORDER BY s.name ASC, e.name ASC`, classID, year, sem)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat ekskul kelas"})
		}
		defer rows.Close()

		var list []models.StudentExtracurricular
		for rows.Next() {
			var item models.StudentExtracurricular
			if err := rows.Scan(&item.ID, &item.ExtracurricularID, &item.Extracurricular, &item.StudentID, &item.AcademicYear, &item.Semester, &item.Predicate, &item.Description); err == nil {
				list = append(list, item)
			}
		}
		if list == nil {
			list = []models.StudentExtracurricular{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// === P5 Projects & Assessments ===

func AdminListP5Projects(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		year, sem := GetActiveAcademicPeriod(db)
		rows, err := db.Query(`SELECT id, academic_year, semester, title, theme, dimensions, description
			FROM p5_projects WHERE academic_year = ? AND semester = ? ORDER BY id DESC`, year, sem)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat proyek P5"})
		}
		defer rows.Close()

		var list []models.P5Project
		for rows.Next() {
			var p models.P5Project
			if err := rows.Scan(&p.ID, &p.AcademicYear, &p.Semester, &p.Title, &p.Theme, &p.Dimensions, &p.Description); err == nil {
				list = append(list, p)
			}
		}
		if list == nil {
			list = []models.P5Project{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminCreateP5Project(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.P5Project
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Title) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Judul proyek P5 wajib diisi"})
		}
		year, sem := GetActiveAcademicPeriod(db)
		if req.AcademicYear == "" {
			req.AcademicYear = year
		}
		if req.Semester != 1 && req.Semester != 2 {
			req.Semester = sem
		}
		res, err := db.Exec(`INSERT INTO p5_projects (academic_year, semester, title, theme, dimensions, description) VALUES (?, ?, ?, ?, ?, ?)`,
			req.AcademicYear, req.Semester, strings.TrimSpace(req.Title), strings.TrimSpace(req.Theme), strings.TrimSpace(req.Dimensions), strings.TrimSpace(req.Description))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuat proyek P5"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}

func AdminDeleteP5Project(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		_, _ = db.Exec("DELETE FROM p5_projects WHERE id = ?", id)
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

func GetClassP5Assessments(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		projectID, _ := strconv.Atoi(c.QueryParam("project_id"))
		classID, _ := strconv.Atoi(c.QueryParam("class_id"))
		if projectID <= 0 || classID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "project_id dan class_id wajib diisi"})
		}
		rows, err := db.Query(`
			SELECT s.id, COALESCE(s.nis,''), COALESCE(s.name,''), COALESCE(a.id, 0), COALESCE(a.dimension_scores, '{}'), COALESCE(a.notes, '')
			FROM students s
			LEFT JOIN p5_student_assessments a ON a.student_id = s.id AND a.project_id = ?
			WHERE s.class_id = ? AND s.status = 'active'
			ORDER BY s.name ASC`, projectID, classID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat penilaian P5"})
		}
		defer rows.Close()

		var list []models.P5StudentAssessment
		for rows.Next() {
			var item models.P5StudentAssessment
			if err := rows.Scan(&item.StudentID, &item.StudentNIS, &item.StudentName, &item.ID, &item.DimensionScores, &item.Notes); err == nil {
				item.ProjectID = projectID
				list = append(list, item)
			}
		}
		if list == nil {
			list = []models.P5StudentAssessment{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func SaveClassP5Assessments(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			ProjectID int                          `json:"project_id"`
			Items     []models.P5StudentAssessment `json:"items"`
		}
		if err := c.Bind(&req); err != nil || req.ProjectID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload P5 tidak valid"})
		}
		for _, item := range req.Items {
			if item.StudentID <= 0 {
				continue
			}
			if strings.TrimSpace(item.DimensionScores) == "" {
				item.DimensionScores = "{}"
			}
			if config.IsMySQL() {
				_, _ = db.Exec(`INSERT INTO p5_student_assessments (project_id, student_id, dimension_scores, notes)
					VALUES (?, ?, ?, ?)
					ON DUPLICATE KEY UPDATE dimension_scores = VALUES(dimension_scores), notes = VALUES(notes)`,
					req.ProjectID, item.StudentID, item.DimensionScores, item.Notes)
			} else {
				_, _ = db.Exec(`INSERT INTO p5_student_assessments (project_id, student_id, dimension_scores, notes)
					VALUES (?, ?, ?, ?)
					ON CONFLICT(project_id, student_id) DO UPDATE SET dimension_scores = excluded.dimension_scores, notes = excluded.notes`,
					req.ProjectID, item.StudentID, item.DimensionScores, item.Notes)
			}
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Penilaian P5 berhasil disimpan"})
	}
}
