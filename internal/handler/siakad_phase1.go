package handler

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
)

// GetActiveAcademicPeriod returns the currently active (academic_year, semester) or falls back to 2026/2027 sem 1.
func GetActiveAcademicPeriod(db *sql.DB) (string, int) {
	var year string
	var sem int
	err := db.QueryRow("SELECT name, semester FROM academic_years WHERE is_active = 1 LIMIT 1").Scan(&year, &sem)
	if err != nil || year == "" {
		return "2026/2027", 1
	}
	return year, sem
}

// SyncStudentEnrollment upserts a student's enrollment for the given period.
func SyncStudentEnrollment(db *sql.DB, studentID, classID int, academicYear string, semester int, status string) error {
	if studentID <= 0 || classID <= 0 || academicYear == "" {
		return nil
	}
	if status == "" {
		status = "active"
	}
	if config.IsMySQL() {
		_, err := db.Exec(`INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status)
			VALUES (?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE class_id = VALUES(class_id), status = VALUES(status)`,
			studentID, classID, academicYear, semester, status)
		return err
	}
	_, err := db.Exec(`INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(student_id, academic_year, semester) DO UPDATE SET class_id = excluded.class_id, status = excluded.status`,
		studentID, classID, academicYear, semester, status)
	return err
}

// AdminListAcademicYears returns all configured academic years ordered by newest first.
func AdminListAcademicYears(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`SELECT id, name, semester, is_active, COALESCE(start_date,''), COALESCE(end_date,''), grading_locked, COALESCE(created_at,'')
			FROM academic_years ORDER BY name DESC, semester DESC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat tahun ajaran"})
		}
		defer rows.Close()

		var list []models.AcademicYear
		for rows.Next() {
			var ay models.AcademicYear
			var activeInt, lockedInt int
			if err := rows.Scan(&ay.ID, &ay.Name, &ay.Semester, &activeInt, &ay.StartDate, &ay.EndDate, &lockedInt, &ay.CreatedAt); err == nil {
				ay.IsActive = activeInt == 1
				ay.GradingLocked = lockedInt == 1
				list = append(list, ay)
			}
		}
		if list == nil {
			list = []models.AcademicYear{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

// AdminCreateAcademicYear creates a new academic year + semester entry.
func AdminCreateAcademicYear(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			Name      string `json:"name"`
			Semester  int    `json:"semester"`
			StartDate string `json:"start_date"`
			EndDate   string `json:"end_date"`
			IsActive  bool   `json:"is_active"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || (req.Semester != 1 && req.Semester != 2) {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nama tahun ajaran dan semester (1/2) wajib diisi"})
		}

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}
		if req.IsActive {
			if _, err := tx.Exec("UPDATE academic_years SET is_active = 0"); err != nil {
				tx.Rollback()
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menonaktifkan periode sebelumnya"})
			}
		}
		activeVal := 0
		if req.IsActive {
			activeVal = 1
		}
		res, err := tx.Exec(`INSERT INTO academic_years (name, semester, is_active, start_date, end_date, grading_locked) VALUES (?, ?, ?, ?, ?, 0)`,
			req.Name, req.Semester, activeVal, strings.TrimSpace(req.StartDate), strings.TrimSpace(req.EndDate))
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusConflict, map[string]string{"message": "Tahun ajaran & semester tersebut sudah ada"})
		}
		id, _ := res.LastInsertId()
		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan tahun ajaran"})
		}
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id, "message": "Tahun ajaran berhasil ditambahkan"})
	}
}

// AdminActivateAcademicYear sets the target academic year as the sole active period.
func AdminActivateAcademicYear(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}
		if _, err := tx.Exec("UPDATE academic_years SET is_active = 0"); err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui status"})
		}
		res, err := tx.Exec("UPDATE academic_years SET is_active = 1 WHERE id = ?", id)
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengaktifkan tahun ajaran"})
		}
		if rows, _ := res.RowsAffected(); rows == 0 {
			tx.Rollback()
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Tahun ajaran tidak ditemukan"})
		}
		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan perubahan"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Tahun ajaran aktif berhasil diperbarui"})
	}
}

// AdminToggleAcademicYearLock toggles grading_locked on an academic year.
func AdminToggleAcademicYearLock(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		var locked int
		if err := db.QueryRow("SELECT grading_locked FROM academic_years WHERE id = ?", id).Scan(&locked); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Tahun ajaran tidak ditemukan"})
		}
		next := 1
		if locked == 1 {
			next = 0
		}
		if _, err := db.Exec("UPDATE academic_years SET grading_locked = ? WHERE id = ?", next, id); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengubah kunci nilai"})
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "grading_locked": next == 1})
	}
}

// AdminListHomeroomTeachers lists homeroom teacher assignments for a given or active period.
func AdminListHomeroomTeachers(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		year := strings.TrimSpace(c.QueryParam("academic_year"))
		semStr := strings.TrimSpace(c.QueryParam("semester"))
		activeYear, activeSem := GetActiveAcademicPeriod(db)
		if year == "" {
			year = activeYear
		}
		sem := activeSem
		if parsed, err := strconv.Atoi(semStr); err == nil && (parsed == 1 || parsed == 2) {
			sem = parsed
		}

		rows, err := db.Query(`
			SELECT h.id, h.class_id, COALESCE(cl.name,''), h.staff_id, COALESCE(st.name,''), COALESCE(st.nip,''), h.academic_year, h.semester, COALESCE(h.created_at,'')
			FROM homeroom_teachers h
			LEFT JOIN classes cl ON cl.id = h.class_id
			LEFT JOIN staff st ON st.id = h.staff_id
			WHERE h.academic_year = ? AND h.semester = ?
			ORDER BY cl.name ASC`, year, sem)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat data wali kelas"})
		}
		defer rows.Close()

		var list []models.HomeroomTeacher
		for rows.Next() {
			var ht models.HomeroomTeacher
			if err := rows.Scan(&ht.ID, &ht.ClassID, &ht.ClassName, &ht.StaffID, &ht.StaffName, &ht.StaffNIP, &ht.AcademicYear, &ht.Semester, &ht.CreatedAt); err == nil {
				list = append(list, ht)
			}
		}
		if list == nil {
			list = []models.HomeroomTeacher{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":        "success",
			"academic_year": year,
			"semester":      sem,
			"data":          list,
		})
	}
}

// AdminSetHomeroomTeacher assigns or replaces the homeroom teacher for a class in a period.
func AdminSetHomeroomTeacher(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			ClassID      int    `json:"class_id"`
			StaffID      int    `json:"staff_id"`
			AcademicYear string `json:"academic_year"`
			Semester     int    `json:"semester"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		if req.ClassID <= 0 || req.StaffID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Kelas dan Guru wajib dipilih"})
		}
		activeYear, activeSem := GetActiveAcademicPeriod(db)
		if strings.TrimSpace(req.AcademicYear) == "" {
			req.AcademicYear = activeYear
		}
		if req.Semester != 1 && req.Semester != 2 {
			req.Semester = activeSem
		}

		var err error
		if config.IsMySQL() {
			_, err = db.Exec(`INSERT INTO homeroom_teachers (class_id, staff_id, academic_year, semester)
				VALUES (?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE staff_id = VALUES(staff_id)`,
				req.ClassID, req.StaffID, req.AcademicYear, req.Semester)
		} else {
			_, err = db.Exec(`INSERT INTO homeroom_teachers (class_id, staff_id, academic_year, semester)
				VALUES (?, ?, ?, ?)
				ON CONFLICT(class_id, academic_year, semester) DO UPDATE SET staff_id = excluded.staff_id`,
				req.ClassID, req.StaffID, req.AcademicYear, req.Semester)
		}
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan wali kelas"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Wali kelas berhasil ditetapkan"})
	}
}

// AdminDeleteHomeroomTeacher removes a homeroom teacher mapping.
func AdminDeleteHomeroomTeacher(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID tidak valid"})
		}
		if _, err := db.Exec("DELETE FROM homeroom_teachers WHERE id = ?", id); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menghapus wali kelas"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Penugasan wali kelas dihapus"})
	}
}

// GetTeacherHomeroomStatus returns classes where the authenticated teacher is assigned as Wali Kelas in the active period.
func GetTeacherHomeroomStatus(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		staffID, _ := c.Get("teacher_staff_id").(int)
		if staffID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Unauthorized"})
		}
		activeYear, activeSem := GetActiveAcademicPeriod(db)

		rows, err := db.Query(`
			SELECT h.id, h.class_id, COALESCE(cl.name,''), h.staff_id, h.academic_year, h.semester
			FROM homeroom_teachers h
			JOIN classes cl ON cl.id = h.class_id
			WHERE h.staff_id = ? AND h.academic_year = ? AND h.semester = ?
			ORDER BY cl.name ASC`, staffID, activeYear, activeSem)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memeriksa status wali kelas"})
		}
		defer rows.Close()

		var classes []models.HomeroomTeacher
		for rows.Next() {
			var ht models.HomeroomTeacher
			if err := rows.Scan(&ht.ID, &ht.ClassID, &ht.ClassName, &ht.StaffID, &ht.AcademicYear, &ht.Semester); err == nil {
				classes = append(classes, ht)
			}
		}
		if classes == nil {
			classes = []models.HomeroomTeacher{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":        "success",
			"is_homeroom":   len(classes) > 0,
			"academic_year": activeYear,
			"semester":      activeSem,
			"classes":       classes,
		})
	}
}

// AdminListEnrollments lists student enrollments filtered by academic period and optional class_id.
func AdminListEnrollments(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		year := strings.TrimSpace(c.QueryParam("academic_year"))
		semStr := strings.TrimSpace(c.QueryParam("semester"))
		classIDStr := strings.TrimSpace(c.QueryParam("class_id"))
		activeYear, activeSem := GetActiveAcademicPeriod(db)
		if year == "" {
			year = activeYear
		}
		sem := activeSem
		if parsed, err := strconv.Atoi(semStr); err == nil && (parsed == 1 || parsed == 2) {
			sem = parsed
		}

		query := `
			SELECT e.id, e.student_id, COALESCE(s.nis,''), COALESCE(s.name,''), e.class_id, COALESCE(cl.name,''), e.academic_year, e.semester, e.status, COALESCE(e.created_at,'')
			FROM student_enrollments e
			JOIN students s ON s.id = e.student_id
			LEFT JOIN classes cl ON cl.id = e.class_id
			WHERE e.academic_year = ? AND e.semester = ?`
		args := []interface{}{year, sem}
		if cid, err := strconv.Atoi(classIDStr); err == nil && cid > 0 {
			query += " AND e.class_id = ?"
			args = append(args, cid)
		}
		query += " ORDER BY cl.name ASC, s.name ASC"

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat data rombel"})
		}
		defer rows.Close()

		var list []models.StudentEnrollment
		for rows.Next() {
			var en models.StudentEnrollment
			if err := rows.Scan(&en.ID, &en.StudentID, &en.StudentNIS, &en.StudentName, &en.ClassID, &en.ClassName, &en.AcademicYear, &en.Semester, &en.Status, &en.CreatedAt); err == nil {
				list = append(list, en)
			}
		}
		if list == nil {
			list = []models.StudentEnrollment{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":        "success",
			"academic_year": year,
			"semester":      sem,
			"data":          list,
		})
	}
}

// AdminProcessPromotion processes bulk promotion, retention, graduation, or transfer while preserving enrollment history.
func AdminProcessPromotion(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			StudentIDs         []int  `json:"student_ids"`
			Action             string `json:"action"` // promoted | retained | graduated | transferred
			TargetClassID      int    `json:"target_class_id"`
			TargetAcademicYear string `json:"target_academic_year"`
			TargetSemester     int    `json:"target_semester"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		if len(req.StudentIDs) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pilih minimal satu siswa"})
		}
		switch req.Action {
		case "promoted", "retained":
			if req.TargetClassID <= 0 {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Kelas tujuan wajib dipilih"})
			}
		case "graduated", "transferred":
		default:
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Aksi harus promoted, retained, graduated, atau transferred"})
		}

		activeYear, activeSem := GetActiveAcademicPeriod(db)
		if strings.TrimSpace(req.TargetAcademicYear) == "" {
			req.TargetAcademicYear = activeYear
		}
		if req.TargetSemester != 1 && req.TargetSemester != 2 {
			req.TargetSemester = activeSem
		}

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}

		for _, sid := range req.StudentIDs {
			if sid <= 0 {
				continue
			}
			// Mark previous active enrollment status in current active period
			_, _ = tx.Exec(`UPDATE student_enrollments SET status = ? WHERE student_id = ? AND academic_year = ? AND semester = ?`,
				req.Action, sid, activeYear, activeSem)

			if req.Action == "graduated" || req.Action == "transferred" {
				newStudentStatus := "graduated"
				if req.Action == "transferred" {
					newStudentStatus = "inactive"
				}
				if _, err := tx.Exec(`UPDATE students SET status = ? WHERE id = ?`, newStudentStatus, sid); err != nil {
					tx.Rollback()
					return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui status siswa"})
				}
				continue
			}

			// Promoted or retained: update student's current class_id and insert/update target enrollment
			if _, err := tx.Exec(`UPDATE students SET class_id = ?, status = 'active' WHERE id = ?`, req.TargetClassID, sid); err != nil {
				tx.Rollback()
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memindahkan kelas siswa"})
			}
			if config.IsMySQL() {
				_, err = tx.Exec(`INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status)
					VALUES (?, ?, ?, ?, 'active')
					ON DUPLICATE KEY UPDATE class_id = VALUES(class_id), status = 'active'`,
					sid, req.TargetClassID, req.TargetAcademicYear, req.TargetSemester)
			} else {
				_, err = tx.Exec(`INSERT INTO student_enrollments (student_id, class_id, academic_year, semester, status)
					VALUES (?, ?, ?, ?, 'active')
					ON CONFLICT(student_id, academic_year, semester) DO UPDATE SET class_id = excluded.class_id, status = 'active'`,
					sid, req.TargetClassID, req.TargetAcademicYear, req.TargetSemester)
			}
			if err != nil {
				tx.Rollback()
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat riwayat rombel"})
			}
		}

		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan proses kenaikan kelas"})
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":  "success",
			"message": "Proses rombel siswa berhasil dijalankan",
			"count":   len(req.StudentIDs),
		})
	}
}
