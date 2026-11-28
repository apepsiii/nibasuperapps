package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// TimetableSlot represents a single weekly lesson schedule entry joined with
// teacher assignment, subject, class, and teacher metadata.
type TimetableSlot struct {
	ID                 int    `json:"id"`
	AssignmentID       int    `json:"assignment_id"`
	DayOfWeek          int    `json:"day_of_week"`
	DayName            string `json:"day_name"`
	StartTime          string `json:"start_time"`
	EndTime            string `json:"end_time"`
	Room               string `json:"room"`
	Notes              string `json:"notes"`
	ClassID            int    `json:"class_id"`
	ClassName          string `json:"class_name"`
	StaffID            int    `json:"staff_id"`
	StaffName          string `json:"staff_name"`
	SubjectID          int    `json:"subject_id"`
	SubjectCode        string `json:"subject_code"`
	SubjectName        string `json:"subject_name"`
	BannerURL          string `json:"banner_url"`
	AcademicYear       string `json:"academic_year"`
	Semester           int    `json:"semester"`
	IsToday            bool   `json:"is_today"`
	JournalFilledToday bool   `json:"journal_filled_today,omitempty"`
}

func dayOfWeekISO(t time.Time) int {
	wd := int(t.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

func dayNameIndo(day int) string {
	switch day {
	case 1:
		return "Senin"
	case 2:
		return "Selasa"
	case 3:
		return "Rabu"
	case 4:
		return "Kamis"
	case 5:
		return "Jumat"
	case 6:
		return "Sabtu"
	case 7:
		return "Minggu"
	default:
		return "-"
	}
}

func parseTimetableInput(c echo.Context) (assignmentID int, day int, startTime, endTime, room, notes string, errMsg string) {
	var body struct {
		AssignmentID int    `json:"assignment_id" form:"assignment_id"`
		DayOfWeek    int    `json:"day_of_week" form:"day_of_week"`
		StartTime    string `json:"start_time" form:"start_time"`
		EndTime      string `json:"end_time" form:"end_time"`
		Room         string `json:"room" form:"room"`
		Notes        string `json:"notes" form:"notes"`
	}
	_ = c.Bind(&body)

	assignmentID = body.AssignmentID
	if assignmentID == 0 {
		assignmentID, _ = strconv.Atoi(strings.TrimSpace(c.FormValue("assignment_id")))
	}
	day = body.DayOfWeek
	if day == 0 {
		day, _ = strconv.Atoi(strings.TrimSpace(c.FormValue("day_of_week")))
	}
	startTime = strings.TrimSpace(body.StartTime)
	if startTime == "" {
		startTime = strings.TrimSpace(c.FormValue("start_time"))
	}
	endTime = strings.TrimSpace(body.EndTime)
	if endTime == "" {
		endTime = strings.TrimSpace(c.FormValue("end_time"))
	}
	room = strings.TrimSpace(body.Room)
	if room == "" {
		room = strings.TrimSpace(c.FormValue("room"))
	}
	notes = strings.TrimSpace(body.Notes)
	if notes == "" {
		notes = strings.TrimSpace(c.FormValue("notes"))
	}

	if assignmentID <= 0 {
		return 0, 0, "", "", "", "", "Penugasan guru & mapel wajib dipilih"
	}
	if day < 1 || day > 7 {
		return 0, 0, "", "", "", "", "Hari tidak valid (1 = Senin s.d. 7 = Minggu)"
	}

	tStart, err1 := time.Parse("15:04", startTime)
	tEnd, err2 := time.Parse("15:04", endTime)
	if err1 != nil || err2 != nil {
		return 0, 0, "", "", "", "", "Format jam harus HH:MM (contoh: 07:30)"
	}
	if !tEnd.After(tStart) {
		return 0, 0, "", "", "", "", "Jam selesai harus lebih besar dari jam mulai"
	}
	startTime = tStart.Format("15:04")
	endTime = tEnd.Format("15:04")
	return assignmentID, day, startTime, endTime, room, notes, ""
}

// checkTimetableConflict ensures neither the class nor the teacher already has
// an overlapping schedule slot on the same day_of_week.
func checkTimetableConflict(db *sql.DB, excludeID, assignmentID, day int, startTime, endTime string) (string, int, error) {
	var classID, staffID int
	var className, staffName string
	err := db.QueryRow(`
		SELECT ta.class_id, ta.staff_id, COALESCE(c.name,''), COALESCE(st.name,'')
		FROM teacher_assignments ta
		JOIN classes c ON c.id = ta.class_id
		JOIN staff st ON st.id = ta.staff_id
		WHERE ta.id = ?`, assignmentID).Scan(&classID, &staffID, &className, &staffName)
	if err == sql.ErrNoRows {
		return "Penugasan guru/mapel tidak ditemukan", http.StatusBadRequest, nil
	} else if err != nil {
		return "Gagal memvalidasi penugasan", http.StatusInternalServerError, err
	}

	// Check class overlap: existing.start_time < newEnd AND existing.end_time > newStart
	var clashSubject, clashStart, clashEnd string
	err = db.QueryRow(`
		SELECT COALESCE(sub.name,''), ct.start_time, ct.end_time
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN subjects sub ON sub.id = ta.subject_id
		WHERE ct.id != ? AND ct.day_of_week = ? AND ta.class_id = ?
		  AND ct.start_time < ? AND ct.end_time > ?
		LIMIT 1`, excludeID, day, classID, endTime, startTime).
		Scan(&clashSubject, &clashStart, &clashEnd)
	if err == nil {
		return fmt.Sprintf("Jadwal bentrok di kelas %s (%s %s-%s)", className, clashSubject, clashStart, clashEnd), http.StatusConflict, nil
	} else if err != sql.ErrNoRows {
		return "Gagal mengecek bentrok kelas", http.StatusInternalServerError, err
	}

	// Check teacher overlap
	var clashClass string
	err = db.QueryRow(`
		SELECT COALESCE(c.name,''), ct.start_time, ct.end_time
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		WHERE ct.id != ? AND ct.day_of_week = ? AND ta.staff_id = ?
		  AND ct.start_time < ? AND ct.end_time > ?
		LIMIT 1`, excludeID, day, staffID, endTime, startTime).
		Scan(&clashClass, &clashStart, &clashEnd)
	if err == nil {
		return fmt.Sprintf("Guru %s sudah mengajar di kelas %s pada %s-%s", staffName, clashClass, clashStart, clashEnd), http.StatusConflict, nil
	} else if err != sql.ErrNoRows {
		return "Gagal mengecek bentrok guru", http.StatusInternalServerError, err
	}

	return "", 0, nil
}

func queryTimetables(db *sql.DB, where string, args ...interface{}) ([]TimetableSlot, error) {
	todayDay := dayOfWeekISO(time.Now())
	q := `
		SELECT ct.id, ct.assignment_id, ct.day_of_week, ct.start_time, ct.end_time,
		       COALESCE(ct.room, ''), COALESCE(ct.notes, ''),
		       ta.class_id, COALESCE(c.name, '-'),
		       ta.staff_id, COALESCE(st.name, '-'),
		       ta.subject_id, COALESCE(sub.code, ''), COALESCE(sub.name, '-'),
		       COALESCE(NULLIF(ta.banner_url,''), NULLIF(sub.banner_url,''), ''),
		       COALESCE(sub.category, ''), COALESCE(ta.academic_year, ''), COALESCE(ta.semester, 1)
		FROM class_timetables ct
		JOIN teacher_assignments ta ON ta.id = ct.assignment_id
		JOIN classes c ON c.id = ta.class_id
		JOIN staff st ON st.id = ta.staff_id
		JOIN subjects sub ON sub.id = ta.subject_id`
	if where != "" {
		q += " WHERE " + where
	}
	q += " ORDER BY ct.day_of_week ASC, ct.start_time ASC, c.name ASC"

	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	slots := make([]TimetableSlot, 0)
	for rows.Next() {
		var s TimetableSlot
		var category string
		if rows.Scan(&s.ID, &s.AssignmentID, &s.DayOfWeek, &s.StartTime, &s.EndTime,
			&s.Room, &s.Notes, &s.ClassID, &s.ClassName, &s.StaffID, &s.StaffName,
			&s.SubjectID, &s.SubjectCode, &s.SubjectName, &s.BannerURL, &category,
			&s.AcademicYear, &s.Semester) == nil {
			if s.BannerURL == "" {
				s.BannerURL = DefaultBannerForSubject(category, s.SubjectCode, s.SubjectName)
			}
			s.DayName = dayNameIndo(s.DayOfWeek)
			s.IsToday = s.DayOfWeek == todayDay
			slots = append(slots, s)
		}
	}
	return slots, nil
}

// AdminGetTimetables returns weekly timetable slots filterable by class_id, staff_id, or day_of_week.
func AdminGetTimetables(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var conds []string
		var args []interface{}

		if cid, err := strconv.Atoi(strings.TrimSpace(c.QueryParam("class_id"))); err == nil && cid > 0 {
			conds = append(conds, "ta.class_id = ?")
			args = append(args, cid)
		}
		if sid, err := strconv.Atoi(strings.TrimSpace(c.QueryParam("staff_id"))); err == nil && sid > 0 {
			conds = append(conds, "ta.staff_id = ?")
			args = append(args, sid)
		}
		if day, err := strconv.Atoi(strings.TrimSpace(c.QueryParam("day"))); err == nil && day >= 1 && day <= 7 {
			conds = append(conds, "ct.day_of_week = ?")
			args = append(args, day)
		}

		slots, err := queryTimetables(db, strings.Join(conds, " AND "), args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat jadwal pelajaran"})
		}
		return c.JSON(http.StatusOK, slots)
	}
}

// AdminAddTimetable creates a new weekly timetable slot after checking for class & teacher conflicts.
func AdminAddTimetable(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		assignmentID, day, startTime, endTime, room, notes, errMsg := parseTimetableInput(c)
		if errMsg != "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": errMsg})
		}

		if conflictMsg, code, err := checkTimetableConflict(db, 0, assignmentID, day, startTime, endTime); err != nil || conflictMsg != "" {
			if code == 0 {
				code = http.StatusInternalServerError
			}
			return c.JSON(code, map[string]string{"message": conflictMsg})
		}

		res, err := db.Exec(`
			INSERT INTO class_timetables (assignment_id, day_of_week, start_time, end_time, room, notes)
			VALUES (?, ?, ?, ?, ?, ?)`, assignmentID, day, startTime, endTime, room, notes)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan slot jadwal"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{
			"id":      id,
			"status":  "success",
			"message": "Slot jadwal pelajaran berhasil ditambahkan",
		})
	}
}

// AdminUpdateTimetable updates an existing weekly timetable slot.
func AdminUpdateTimetable(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID jadwal tidak valid"})
		}

		assignmentID, day, startTime, endTime, room, notes, errMsg := parseTimetableInput(c)
		if errMsg != "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": errMsg})
		}

		if conflictMsg, code, err := checkTimetableConflict(db, id, assignmentID, day, startTime, endTime); err != nil || conflictMsg != "" {
			if code == 0 {
				code = http.StatusInternalServerError
			}
			return c.JSON(code, map[string]string{"message": conflictMsg})
		}

		res, err := db.Exec(`
			UPDATE class_timetables
			SET assignment_id = ?, day_of_week = ?, start_time = ?, end_time = ?, room = ?, notes = ?
			WHERE id = ?`, assignmentID, day, startTime, endTime, room, notes, id)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui slot jadwal"})
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Slot jadwal tidak ditemukan"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Slot jadwal pelajaran diperbarui"})
	}
}

// AdminDeleteTimetable deletes a weekly timetable slot.
func AdminDeleteTimetable(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID jadwal tidak valid"})
		}
		if _, err := db.Exec("DELETE FROM class_timetables WHERE id = ?", id); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menghapus slot jadwal"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Slot jadwal pelajaran dihapus"})
	}
}

// GetTeacherTimetable returns the authenticated teacher's weekly timetable,
// annotating today's slots with whether a teacher_journal has already been created today.
func GetTeacherTimetable(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		teacherID := TeacherIDFromCtx(c)
		if teacherID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi guru tidak valid"})
		}

		slots, err := queryTimetables(db, "ta.staff_id = ?", teacherID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat jadwal mengajar"})
		}

		todayStr := time.Now().Format("2006-01-02")
		filledMap := make(map[int]bool)
		jRows, jErr := db.Query(`
			SELECT tj.assignment_id
			FROM teacher_journals tj
			JOIN teacher_assignments ta ON ta.id = tj.assignment_id
			WHERE ta.staff_id = ? AND tj.journal_date = ?`, teacherID, todayStr)
		if jErr == nil {
			defer jRows.Close()
			for jRows.Next() {
				var aid int
				if jRows.Scan(&aid) == nil {
					filledMap[aid] = true
				}
			}
		}

		for i := range slots {
			if slots[i].IsToday {
				slots[i].JournalFilledToday = filledMap[slots[i].AssignmentID]
			}
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"today_day":  dayOfWeekISO(time.Now()),
			"today_name": dayNameIndo(dayOfWeekISO(time.Now())),
			"slots":      slots,
		})
	}
}

// GetStudentTimetable returns the weekly lesson timetable for the authenticated student's class.
func GetStudentTimetable(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, err := strconv.Atoi(studentIDFromCtx(c))
		if err != nil || sid <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		var classID sql.NullInt64
		var className sql.NullString
		err = db.QueryRow(`
			SELECT s.class_id, COALESCE(c.name, '-')
			FROM students s
			LEFT JOIN classes c ON c.id = s.class_id
			WHERE s.id = ?`, sid).Scan(&classID, &className)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
		}

		if !classID.Valid || classID.Int64 <= 0 {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"today_day":  dayOfWeekISO(time.Now()),
				"today_name": dayNameIndo(dayOfWeekISO(time.Now())),
				"class_name": className.String,
				"slots":      []TimetableSlot{},
			})
		}

		slots, err := queryTimetables(db, "ta.class_id = ?", classID.Int64)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat jadwal pelajaran"})
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"today_day":  dayOfWeekISO(time.Now()),
			"today_name": dayNameIndo(dayOfWeekISO(time.Now())),
			"class_name": className.String,
			"slots":      slots,
		})
	}
}
