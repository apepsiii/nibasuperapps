package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/pkg/utils"
)

const (
	// StudentSessionCookie is the cookie name for student portal sessions.
	StudentSessionCookie = "student_session"
	// StudentDefaultPIN is the fallback PIN when a student has not set one yet.
	StudentDefaultPIN = "123456"
	// studentSessionPrefix prefixes session keys stored in attendance_settings.
	studentSessionPrefix = "student_session_"
)

// StudentLogin authenticates a student via NIS (or nis_siswa) + PIN.
// Students with an empty password column use StudentDefaultPIN.
func StudentLogin(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		nis := strings.TrimSpace(c.FormValue("nis"))
		pin := strings.TrimSpace(c.FormValue("pin"))

		if nis == "" || pin == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "NIS dan PIN harus diisi"})
		}

		var (
			id       int
			storedN  string
			name     string
			password string
			status   string
		)
		err := db.QueryRow(
			"SELECT id, nis, name, COALESCE(password,''), COALESCE(status,'active') FROM students WHERE nis = ? OR nis_siswa = ? LIMIT 1",
			nis, nis,
		).Scan(&id, &storedN, &name, &password, &status)

		if err == sql.ErrNoRows {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "NIS atau PIN salah"})
		} else if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Terjadi kesalahan sistem"})
		}

		stLower := strings.ToLower(strings.TrimSpace(status))
		portalMode := "student"
		switch stLower {
		case "", "active", "aktif":
			portalMode = "student"
		case "graduated", "alumni":
			portalMode = "alumni"
		default:
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Akun siswa nonaktif. Hubungi admin sekolah."})
		}

		if password == "" {
			if pin != StudentDefaultPIN {
				return c.JSON(http.StatusUnauthorized, map[string]string{"message": "NIS atau PIN salah"})
			}
		} else if err := bcrypt.CompareHashAndPassword([]byte(password), []byte(pin)); err != nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "NIS atau PIN salah"})
		}

		token := GenerateSessionToken()
		expiresAt := time.Now().Add(7 * 24 * time.Hour)

		// Opportunistic cleanup of expired sessions
		_, _ = db.Exec("DELETE FROM student_sessions WHERE expires_at < ?", time.Now())

		cookie := new(http.Cookie)
		cookie.Name = StudentSessionCookie
		cookie.Value = token
		cookie.Path = "/"
		cookie.Expires = expiresAt
		cookie.HttpOnly = true
		cookie.SameSite = http.SameSiteLaxMode
		cookie.Secure = c.Request().TLS != nil || c.Request().Header.Get("X-Forwarded-Proto") == "https"
		c.SetCookie(cookie)

		// Save session to student_sessions with TTL
		_, err = db.Exec("REPLACE INTO student_sessions (token, student_id, expires_at) VALUES (?, ?, ?)",
			token, id, expiresAt)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan sesi"})
		}

		// Also keep legacy write for transitional safety
		_, _ = db.Exec("REPLACE INTO attendance_settings (setting_key, setting_value) VALUES (?, ?)",
			studentSessionPrefix+token, id)

		return c.JSON(http.StatusOK, map[string]interface{}{
			"message":     "Login berhasil",
			"portal_mode": portalMode,
			"student": map[string]interface{}{
				"id":          id,
				"name":        name,
				"status":      status,
				"portal_mode": portalMode,
			},
		})
	}
}

// StudentLogout clears the student session.
func StudentLogout(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if cookie, err := c.Cookie(StudentSessionCookie); err == nil {
			db.Exec("DELETE FROM student_sessions WHERE token = ?", cookie.Value)
			db.Exec("DELETE FROM attendance_settings WHERE setting_key = ?", studentSessionPrefix+cookie.Value)
		}

		if pCookie, err := c.Cookie(ParentSessionCookie); err == nil {
			db.Exec("DELETE FROM parent_sessions WHERE token = ?", pCookie.Value)
			c.SetCookie(&http.Cookie{
				Name:   ParentSessionCookie,
				Value:  "",
				Path:   "/",
				MaxAge: -1,
			})
		}

		cookie := new(http.Cookie)
		cookie.Name = StudentSessionCookie
		cookie.Value = ""
		cookie.Path = "/"
		cookie.MaxAge = -1
		c.SetCookie(cookie)

		return c.JSON(http.StatusOK, map[string]string{"message": "Logout berhasil"})
	}
}

// StudentAuth guards student portal pages (redirect) and API (401 JSON).
// Epic 8 (STD-001): the session student_id is normalized to int and enriched
// with the student's lifecycle status so downstream handlers can rely on one
// canonical type instead of mixing string/int context assertions.
func StudentAuth(db *sql.DB) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			cookie, err := c.Cookie(StudentSessionCookie)
			if err != nil || cookie.Value == "" {
				return studentUnauthorized(c)
			}

			var studentID string
			var expiresAt time.Time
			err = db.QueryRow("SELECT student_id, expires_at FROM student_sessions WHERE token = ?",
				cookie.Value).Scan(&studentID, &expiresAt)
			if err == nil {
				if time.Now().After(expiresAt) {
					// Expired session
					db.Exec("DELETE FROM student_sessions WHERE token = ?", cookie.Value)
					return studentUnauthorized(c)
				}
			} else {
				// Fallback to legacy attendance_settings
				err = db.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key = ?",
					studentSessionPrefix+cookie.Value).Scan(&studentID)
				if err != nil {
					return studentUnauthorized(c)
				}
			}

			sidInt, convErr := strconv.Atoi(strings.TrimSpace(studentID))
			if convErr != nil || sidInt <= 0 {
				return studentUnauthorized(c)
			}

			// Canonical typed context for every downstream handler; status is
			// best-effort so legacy sessions keep working when the row moved.
			var status string
			_ = db.QueryRow("SELECT COALESCE(status,'active') FROM students WHERE id = ?", sidInt).Scan(&status)

			c.Set(shared.StudentIDContextKey, sidInt)
			c.Set(shared.StudentStatusContextKey, strings.ToLower(strings.TrimSpace(status)))
			return next(c)
		}
	}
}

func studentUnauthorized(c echo.Context) error {
	if strings.HasPrefix(c.Request().URL.Path, "/api/") {
		return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi berakhir, silakan login kembali"})
	}
	return c.Redirect(http.StatusSeeOther, "/student/login")
}

// RequireActiveStudent guards workflows restricted to active students (blocking
// graduated/alumni sessions with 403 Forbidden while keeping archive & Tracer
// Study endpoints accessible). Epic 8 / STD-012.
func RequireActiveStudent() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if shared.IsAlumniContext(c) {
				return c.JSON(http.StatusForbidden, map[string]string{
					"message": "Fitur ini hanya tersedia untuk siswa aktif (Mode Alumni bersifat baca-saja & Tracer Study)",
				})
			}
			return next(c)
		}
	}
}

// studentIDFromCtx keeps legacy v1 call sites compiling while reading the
// canonical int value normalized by StudentAuth (Epic 8 / STD-001).
func studentIDFromCtx(c echo.Context) string {
	if id := shared.StudentIDFromContext(c); id > 0 {
		return strconv.Itoa(id)
	}
	return ""
}

// GetStudentDashboard returns everything the student home page needs in one call.
func GetStudentDashboard(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		// Canonical int ID (Epic 8 / STD-001): string context values from
		// legacy sessions are converted by the shared helper.
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		var (
			rfid, nis, name, photo, password, birthday, parentName, parentPhone, studentStatus string
			classID                                                                            int
			className                                                                          sql.NullString
		)
		// COALESCE(rfid_uid): students created without an RFID card store NULL,
		// which previously failed the Scan and surfaced as a misleading 404.
		err := db.QueryRow(`
			SELECT COALESCE(s.rfid_uid,''), s.nis, s.name, COALESCE(s.photo,''), COALESCE(s.password,''),
			       COALESCE(s.birthday,''), COALESCE(s.parent_name,''), COALESCE(s.parent_phone,''),
			       COALESCE(s.class_id, 0), c.name, COALESCE(s.status, 'active')
			FROM students s
			LEFT JOIN classes c ON s.class_id = c.id
			WHERE s.id = ?`, studentID).
			Scan(&rfid, &nis, &name, &photo, &password, &birthday, &parentName, &parentPhone, &classID, &className, &studentStatus)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
		}
		portalMode := "student"
		switch strings.ToLower(strings.TrimSpace(studentStatus)) {
		case "graduated", "alumni":
			portalMode = "alumni"
		}

		now := time.Now()
		today := now.Format("2006-01-02")

		// --- Today's attendance ---
		timeIn, timeOut, todayStatus := "", "", "Belum Presensi"
		rows, err := db.Query(
			"SELECT status, timestamp FROM attendance_logs WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date = ? ORDER BY timestamp ASC",
			studentID, rfid, today)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var st, ts string
				if rows.Scan(&st, &ts) != nil {
					continue
				}
				timeOnly := ""
				if len(ts) >= 16 {
					timeOnly = ts[11:16]
				}
				switch st {
				case "Datang", "Hadir":
					if timeIn == "" {
						timeIn = timeOnly
						todayStatus = "Hadir"
					}
				case "Terlambat":
					if timeIn == "" {
						timeIn = timeOnly
					}
					todayStatus = "Terlambat"
				case "Sakit":
					if timeIn == "" {
						timeIn = timeOnly
					}
					todayStatus = "Sakit"
				case "Izin":
					if timeIn == "" {
						timeIn = timeOnly
					}
					todayStatus = "Izin"
				case "Pulang":
					timeOut = timeOnly
				}
			}
		}

		// Holiday check (only relevant when no attendance yet)
		holidayName := ""
		if todayStatus == "Belum Presensi" {
			db.QueryRow("SELECT name FROM holidays WHERE date = ?", today).Scan(&holidayName)
		}

		// --- Yesterday's attendance (for insight comparison) ---
		yesterdayDate := now.AddDate(0, 0, -1).Format("2006-01-02")
		yesterdayTimeIn, yesterdayStatus := "", "Belum Presensi"
		yRows, err := db.Query(
			"SELECT status, timestamp FROM attendance_logs WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date = ? ORDER BY timestamp ASC",
			studentID, rfid, yesterdayDate)
		if err == nil {
			defer yRows.Close()
			for yRows.Next() {
				var st, ts string
				if yRows.Scan(&st, &ts) != nil {
					continue
				}
				timeOnly := ""
				if len(ts) >= 16 {
					timeOnly = ts[11:16]
				}
				switch st {
				case "Datang", "Hadir":
					if yesterdayTimeIn == "" {
						yesterdayTimeIn = timeOnly
						yesterdayStatus = "Hadir"
					}
				case "Terlambat":
					if yesterdayTimeIn == "" {
						yesterdayTimeIn = timeOnly
					}
					yesterdayStatus = "Terlambat"
				case "Sakit":
					if yesterdayTimeIn == "" {
						yesterdayTimeIn = timeOnly
					}
					yesterdayStatus = "Sakit"
				case "Izin":
					if yesterdayTimeIn == "" {
						yesterdayTimeIn = timeOnly
					}
					yesterdayStatus = "Izin"
				}
			}
		}

		// --- Total points (attendance legacy + english XP) ---
		totalPoints := 0
		db.QueryRow("SELECT COALESCE(SUM(points_change),0) FROM student_points WHERE student_id = ?",
			studentID).Scan(&totalPoints)
		// Add English Daily Quest XP so the home balance reflects everything.
		var englishXP int
		db.QueryRow("SELECT COALESCE(total_xp,0) FROM english_streaks WHERE student_id = ?", studentID).Scan(&englishXP)
		totalPoints += englishXP

		// --- Pancawaluya dual-track points ---
		var achievementPts, violationPts int
		db.QueryRow("SELECT COALESCE(SUM(points),0) FROM student_achievement_points WHERE student_id = ? AND deleted_at IS NULL", studentID).Scan(&achievementPts)
		db.QueryRow("SELECT COALESCE(SUM(points),0) FROM student_violation_points WHERE student_id = ? AND deleted_at IS NULL", studentID).Scan(&violationPts)
		pancawalaPoints := achievementPts - violationPts
		if pancawalaPoints < 0 {
			pancawalaPoints = 0
		}
		// Dual-Point v2 summary for the home view (STD-002): mirrors the
		// tab Poin payload so Beranda and Poin never disagree.
		netScore := achievementPts - violationPts
		if netScore < 0 {
			netScore = 0
		}
		pointsV2 := map[string]interface{}{
			"achievement_points": achievementPts,
			"violation_points":   violationPts,
			"net_score":          netScore,
			"achievement_grade":  getAchievementGrade(achievementPts),
			"violation_level":    getViolationLevel(violationPts),
			"english_xp":         englishXP,
		}

		// --- Academic year (e.g. "2025/2026") ---
		nowMonth := now.Month()
		nowYear := now.Year()
		var academicYear string
		if nowMonth >= 7 {
			academicYear = fmt.Sprintf("%d/%d", nowYear, nowYear+1)
		} else {
			academicYear = fmt.Sprintf("%d/%d", nowYear-1, nowYear)
		}

		// --- This month mini stats (fix: += to accumulate Datang+Hadir both) ---
		mStart, mEnd := shared.HalfOpenMonthRange(now.Year(), now.Month())
		stats := map[string]int{"present": 0, "late": 0, "sick": 0, "permission": 0, "alpha": 0}
		statRows, err := db.Query(`
			SELECT status, COUNT(DISTINCT date) FROM attendance_logs
			WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid = ? AND rfid_uid != '')) AND date >= ? AND date < ?
			GROUP BY status`, studentID, rfid, mStart[:10], mEnd[:10])
		if err == nil {
			defer statRows.Close()
			for statRows.Next() {
				var st string
				var cnt int
				if statRows.Scan(&st, &cnt) != nil {
					continue
				}
				switch st {
				case "Datang", "Hadir":
					stats["present"] += cnt // += accumulates both statuses
				case "Terlambat":
					stats["late"] += cnt
				case "Sakit":
					stats["sick"] += cnt
				case "Izin":
					stats["permission"] += cnt
				case "Alpha":
					stats["alpha"] += cnt
				}
			}
		}

		// --- Last 5 point history entries ---
		type phItem struct {
			Description  string `json:"description"`
			PointsChange int    `json:"points_change"`
			Timestamp    string `json:"timestamp"`
		}
		pointHistory := []phItem{}
		phRows, phErr := db.Query(
			"SELECT COALESCE(description,''), points_change, timestamp FROM student_points WHERE student_id = ? ORDER BY timestamp DESC LIMIT 5",
			studentID)
		if phErr == nil {
			defer phRows.Close()
			for phRows.Next() {
				var ph phItem
				if phRows.Scan(&ph.Description, &ph.PointsChange, &ph.Timestamp) == nil {
					pointHistory = append(pointHistory, ph)
				}
			}
		}

		// --- Next bell ---
		var nextBell interface{}
		var bellTime, bellLabel string
		nowHM := now.Format("15:04")
		err = db.QueryRow("SELECT time, label FROM schedules WHERE time > ? ORDER BY time ASC LIMIT 1", nowHM).
			Scan(&bellTime, &bellLabel)
		if err != nil {
			err = db.QueryRow("SELECT time, label FROM schedules ORDER BY time ASC LIMIT 1").
				Scan(&bellTime, &bellLabel)
		}
		if err == nil {
			nextBell = map[string]string{"time": bellTime, "label": bellLabel}
		}

		// --- Unpaid finance summary (STD-004, BIGINT Rupiah safe) ---
		var unpaidCount int
		var totalUnpaidAmount int64
		invRows, invErr := db.Query(`
			SELECT COALESCE(amount, 0), COALESCE(paid_amount, 0)
			FROM student_invoices
			WHERE student_id = ? AND status != 'paid' AND amount > paid_amount`, studentID)
		if invErr == nil {
			for invRows.Next() {
				var amt, paid int64
				if invRows.Scan(&amt, &paid) == nil && amt > paid {
					unpaidCount++
					totalUnpaidAmount += amt - paid
				}
			}
			invRows.Close()
		}

		// --- Upcoming 7-day agenda count (STD-005) ---
		agendaEnd := now.AddDate(0, 0, 7).Format("2006-01-02")
		var upcomingAgendaCount, calAgendaCnt, kbmAgendaCnt int
		_ = db.QueryRow(`
			SELECT COUNT(*)
			FROM academic_calendar_events
			WHERE is_published = 1 AND end_date >= ? AND start_date <= ?`,
			today, agendaEnd,
		).Scan(&calAgendaCnt)
		if classID > 0 {
			_ = db.QueryRow(`
				SELECT COUNT(*)
				FROM lms_meetings m
				JOIN teacher_assignments ta ON ta.id = m.assignment_id
				WHERE m.is_published = 1 AND ta.class_id = ? AND m.meeting_date >= ? AND m.meeting_date <= ?`,
				classID, today, agendaEnd,
			).Scan(&kbmAgendaCnt)
		}
		upcomingAgendaCount = calAgendaCnt + kbmAgendaCnt

		// --- Latest announcements + portal broadcasts (STD-002) ---
		// Each item carries id + is_read + source so the UI read-receipt
		// round-trip works after reload (previously id was missing and read
		// state was client-side only).
		type announcementItem struct {
			ID        int    `json:"id"`
			Title     string `json:"title"`
			Message   string `json:"message"`
			CreatedAt string `json:"created_at"`
			IsRead    bool   `json:"is_read"`
			Source    string `json:"source"`
		}
		announcements := []announcementItem{}
		annRows, err := db.Query(`
			SELECT a.id, COALESCE(a.title,''), COALESCE(a.message,''), COALESCE(a.created_at,''),
			       CASE WHEN sar.student_id IS NULL THEN 0 ELSE 1 END
			FROM announcements a
			LEFT JOIN student_announcement_reads sar
				ON sar.announcement_id = a.id AND sar.student_id = ?
			ORDER BY a.created_at DESC
			LIMIT 5`, studentID)
		if err == nil {
			for annRows.Next() {
				var it announcementItem
				var readFlag int
				if annRows.Scan(&it.ID, &it.Title, &it.Message, &it.CreatedAt, &readFlag) == nil {
					it.IsRead = readFlag == 1
					it.Source = "announcement"
					announcements = append(announcements, it)
				}
			}
			annRows.Close()
		}
		bcReplacer := strings.NewReplacer(
			"{{name}}", name,
			"{{nama}}", name,
			"{{student_name}}", name,
			"{{siswa}}", name,
			"{{class_name}}", className.String,
			"{{kelas}}", className.String,
			"{{unpaid_total}}", fmt.Sprintf("Rp %d", totalUnpaidAmount),
			"{{tunggakan}}", fmt.Sprintf("Rp %d", totalUnpaidAmount),
		)
		bcRows, err := db.Query(`
			SELECT bc.id, COALESCE(bc.title,''), COALESCE(bc.message_template,''), COALESCE(bc.created_at,''),
			       CASE WHEN sbr.student_id IS NULL THEN 0 ELSE 1 END
			FROM broadcast_campaigns bc
			JOIN broadcast_recipients br ON br.campaign_id = bc.id
			LEFT JOIN student_broadcast_reads sbr ON sbr.campaign_id = bc.id AND sbr.student_id = ?
			WHERE br.recipient_type = 'student' AND br.recipient_id = ? AND bc.channel = 'portal'
			ORDER BY bc.created_at DESC
			LIMIT 5`, studentID, studentID)
		if err == nil {
			for bcRows.Next() {
				var it announcementItem
				var readFlag int
				if bcRows.Scan(&it.ID, &it.Title, &it.Message, &it.CreatedAt, &readFlag) == nil {
					it.Message = bcReplacer.Replace(it.Message)
					it.IsRead = readFlag == 1
					it.Source = "broadcast"
					announcements = append(announcements, it)
				}
			}
			bcRows.Close()
		}
		sort.SliceStable(announcements, func(i, j int) bool {
			ti, tj := parsePortalTimestamp(announcements[i].CreatedAt), parsePortalTimestamp(announcements[j].CreatedAt)
			if !ti.IsZero() && !tj.IsZero() {
				return ti.After(tj)
			}
			return announcements[i].CreatedAt > announcements[j].CreatedAt
		})
		if len(announcements) > 5 {
			announcements = announcements[:5]
		}

		photoURL := ""
		if photo != "" {
			photoURL = "/assets/photos/" + photo
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"portal_mode": portalMode,
			"student": map[string]interface{}{
				"id":           studentID,
				"nis":          nis,
				"name":         name,
				"class":        className.String,
				"photo":        photoURL,
				"birthday":     birthday,
				"parent_name":  parentName,
				"parent_phone": parentPhone,
				"status":       studentStatus,
			},
			"today": map[string]interface{}{
				"date":         today,
				"status":       todayStatus,
				"time_in":      timeIn,
				"time_out":     timeOut,
				"holiday_name": holidayName,
			},
			"yesterday": map[string]interface{}{
				"date":    yesterdayDate,
				"status":  yesterdayStatus,
				"time_in": yesterdayTimeIn,
			},
			"points":             totalPoints,
			"weighted_score":     totalPoints,
			"pancawaluya_points": pancawalaPoints,
			"violation_points":   violationPts,
			"points_v2":          pointsV2,
			"unpaid_summary": map[string]interface{}{
				"unpaid_count":        unpaidCount,
				"total_unpaid_amount": totalUnpaidAmount,
			},
			"upcoming_agenda_count": upcomingAgendaCount,
			"academic_year":         academicYear,
			"month":                 stats,
			"next_bell":             nextBell,
			"announcements":         announcements,
			"point_history":         pointHistory,
			"using_default_pin":     password == "",
		})
	}
}

// parsePortalTimestamp normalizes the DATETIME/TIMESTAMP text shapes returned
// by SQLite and MySQL so mixed-source portal feeds can be ordered by time.
func parsePortalTimestamp(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

// GetStudentPortalProfile returns the logged-in student's full profile.
func GetStudentPortalProfile(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := studentIDFromCtx(c)

		var (
			nis, nisSiswa, name, photo, birthday, parentName, parentPhone, password string
			className                                                                sql.NullString
		)
		err := db.QueryRow(`
			SELECT s.nis, COALESCE(s.nis_siswa,''), s.name, COALESCE(s.photo,''),
			       COALESCE(s.birthday,''), COALESCE(s.parent_name,''), COALESCE(s.parent_phone,''),
			       COALESCE(s.password,''), c.name
			FROM students s
			LEFT JOIN classes c ON s.class_id = c.id
			WHERE s.id = ?`, studentID).
			Scan(&nis, &nisSiswa, &name, &photo, &birthday, &parentName, &parentPhone, &password, &className)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
		}

		photoURL := ""
		if photo != "" {
			photoURL = "/assets/photos/" + photo
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"nis":               nis,
			"nis_siswa":         nisSiswa,
			"name":              name,
			"class":             className.String,
			"photo":             photoURL,
			"birthday":          birthday,
			"parent_name":       parentName,
			"parent_phone":      parentPhone,
			"using_default_pin": password == "",
		})
	}
}

// ChangeStudentPIN lets a student replace their PIN (old PIN + new PIN).
func ChangeStudentPIN(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := studentIDFromCtx(c)

		type PINRequest struct {
			OldPIN string `json:"old_pin"`
			NewPIN string `json:"new_pin"`
		}
		var req PINRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Data tidak valid"})
		}

		if len(req.NewPIN) < 4 || len(req.NewPIN) > 8 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "PIN baru harus 4-8 digit angka"})
		}
		for _, ch := range req.NewPIN {
			if ch < '0' || ch > '9' {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "PIN baru harus berupa angka"})
			}
		}

		var currentHash string
		err := db.QueryRow("SELECT COALESCE(password,'') FROM students WHERE id = ?", studentID).Scan(&currentHash)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Terjadi kesalahan"})
		}

		if currentHash == "" {
			if req.OldPIN != StudentDefaultPIN {
				return c.JSON(http.StatusUnauthorized, map[string]string{"message": "PIN lama salah"})
			}
		} else if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(req.OldPIN)); err != nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "PIN lama salah"})
		}

		newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPIN), bcrypt.DefaultCost)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengenkripsi PIN"})
		}

		if _, err := db.Exec("UPDATE students SET password = ? WHERE id = ?", string(newHash), studentID); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan PIN baru"})
		}

		return c.JSON(http.StatusOK, map[string]string{"message": "PIN berhasil diubah"})
	}
}

// GetMyQRCard delegates to GetStudentIDCard with the session student's ID.
func GetMyQRCard(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.SetParamNames("id")
		c.SetParamValues(studentIDFromCtx(c))
		return GetStudentIDCard(db)(c)
	}
}

// GetMyCalendar delegates to GetStudentCalendar with the session student's ID.
func GetMyCalendar(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		q := c.QueryParams()
		q.Set("id", studentIDFromCtx(c))
		c.Request().URL.RawQuery = q.Encode()
		return GetStudentCalendar(db)(c)
	}
}

// GetMyPoints delegates to GetStudentPointProfile with the session student's ID.
func GetMyPoints(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.SetParamNames("id")
		c.SetParamValues(studentIDFromCtx(c))
		return GetStudentPointProfile(db)(c)
	}
}

// UpdateStudentPortalProfile lets a student update their own birthday, parent_name, parent_phone.
func UpdateStudentPortalProfile(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := studentIDFromCtx(c)

		type ProfileReq struct {
			Birthday    string `json:"birthday"`
			ParentName  string `json:"parent_name"`
			ParentPhone string `json:"parent_phone"`
		}
		var req ProfileReq
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Data tidak valid"})
		}

		// Build dynamic update
		setClauses := []string{}
		args := []interface{}{}
		if req.Birthday != "" {
			setClauses = append(setClauses, "birthday = ?")
			args = append(args, req.Birthday)
		}
		if req.ParentName != "" {
			setClauses = append(setClauses, "parent_name = ?")
			args = append(args, req.ParentName)
		}
		if req.ParentPhone != "" {
			setClauses = append(setClauses, "parent_phone = ?")
			phone := utils.FormatPhone(req.ParentPhone)
			args = append(args, phone)
		}
		if len(setClauses) == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tidak ada data yang diubah"})
		}
		args = append(args, studentID)
		query := "UPDATE students SET " + strings.Join(setClauses, ", ") + " WHERE id = ?"
		if _, err := db.Exec(query, args...); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan profil"})
		}
		sidInt := shared.StudentIDFromContext(c)
		_, _ = db.Exec(`
			INSERT INTO unified_audit_logs (actor_type, actor_id, actor_name, action, module, entity_type, entity_id, student_id, new_values_json, ip_address, user_agent)
			VALUES ('student', ?, ?, 'STUDENT_PROFILE_UPDATE', 'studentportal', 'students', ?, ?, ?, ?, ?)`,
			sidInt, "student:"+studentID, sidInt, sidInt,
			fmt.Sprintf(`{"birthday":%q,"parent_name":%q}`, req.Birthday, req.ParentName),
			c.RealIP(), c.Request().UserAgent(),
		)
		return c.JSON(http.StatusOK, map[string]string{"message": "Profil berhasil diperbarui"})
	}
}

// UploadStudentPhoto lets a student upload or replace their profile photo.
func UploadStudentPhoto(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := studentIDFromCtx(c)

		// Get student NIS for filename
		var nis, oldPhoto string
		if err := db.QueryRow("SELECT nis, COALESCE(photo, '') FROM students WHERE id = ?", studentID).Scan(&nis, &oldPhoto); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Siswa tidak ditemukan"})
		}

		var photoFile string

		file, err := c.FormFile("photo")
		if err == nil {
			src, err := file.Open()
			if err != nil {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Gagal membuka file"})
			}
			defer src.Close()
			validated, verr := utils.ValidatePhotoFile(src, file.Filename, file.Size)
			if verr != nil {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": verr.Error()})
			}
			ext := utils.GetPhotoExtension(file.Filename)
			filename := utils.SafeUploadFilename("photo", nis, ext)
			dstPath := filepath.Join(config.GetPhotoPath(), filename)
			if err := utils.SaveUploadedFile(validated, dstPath); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan foto"})
			}
			photoFile = filename
		} else {
			// Try base64 captured photo
			captured := c.FormValue("captured_photo")
			if captured == "" {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tidak ada foto yang dikirim"})
			}
			filename := utils.SafeUploadFilename("photo", nis, ".jpg")
			dstPath := filepath.Join(config.GetPhotoPath(), filename)
			if err := utils.SaveBase64Image(captured, dstPath); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan foto"})
			}
			photoFile = filename
		}

		result, err := db.Exec("UPDATE students SET photo = ? WHERE id = ? AND COALESCE(photo, '') = ?", photoFile, studentID, oldPhoto)
		if err != nil {
			_ = os.Remove(filepath.Join(config.GetPhotoPath(), photoFile))
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui data foto"})
		}
		if count, err := result.RowsAffected(); err == nil && count == 0 {
			_ = os.Remove(filepath.Join(config.GetPhotoPath(), photoFile))
			return c.JSON(http.StatusConflict, map[string]string{"message": "Foto berubah. Muat ulang sebelum mengganti foto."})
		}
		removeUnreferencedStudentPhoto(db, oldPhoto)

		return c.JSON(http.StatusOK, map[string]interface{}{
			"message":   "Foto berhasil diperbarui",
			"photo_url": "/assets/photos/" + photoFile,
		})
	}
}

// GetStudentClaimRules returns the list of claimable point rules for students.
// Table DDL lives in versioned migration 006 (Epic 8 / STD-001).
func GetStudentClaimRules(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		type Rule struct {
			ID          int    `json:"id"`
			Category    string `json:"category"`
			Name        string `json:"name"`
			Points      int    `json:"points"`
			Description string `json:"description"`
		}

		rows, err := db.Query("SELECT id, COALESCE(category,'Umum'), COALESCE(name,''), COALESCE(points,0), COALESCE(description,'') FROM point_rules ORDER BY category, name")
		if err != nil {
			return c.JSON(http.StatusOK, []Rule{})
		}
		defer rows.Close()

		var rules []Rule
		for rows.Next() {
			var r Rule
			if err := rows.Scan(&r.ID, &r.Category, &r.Name, &r.Points, &r.Description); err != nil {
				continue
			}
			rules = append(rules, r)
		}
		if rules == nil {
			rules = []Rule{}
		}
		return c.JSON(http.StatusOK, rules)
	}
}

// GetMyClaimsHistory returns the logged-in student's point claims.
// Table DDL lives in versioned migration 006 (Epic 8 / STD-001).
func GetMyClaimsHistory(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)

		type Claim struct {
			ID             int    `json:"id"`
			RuleName       string `json:"rule_name"`
			Points         int    `json:"points"`
			Description    string `json:"description"`
			Evidence       string `json:"evidence"`
			Status         string `json:"status"`
			SubmittedAt    string `json:"submitted_at"`
			RejectionNotes string `json:"rejection_notes"`
		}

		rows, err := db.Query(`
			SELECT pc.id, COALESCE(pr.name, 'Klaim Poin'), COALESCE(pr.points, 0),
			       COALESCE(pc.description,''), COALESCE(pc.evidence,''),
			       COALESCE(pc.status,'pending'), COALESCE(pc.submitted_at,'')
			FROM point_claims pc
			LEFT JOIN point_rules pr ON pc.rule_id = pr.id
			WHERE pc.student_id = ?
			ORDER BY pc.submitted_at DESC`, studentID)
		if err != nil {
			return c.JSON(http.StatusOK, []Claim{})
		}
		defer rows.Close()

		var claims []Claim
		for rows.Next() {
			var cl Claim
			if err := rows.Scan(&cl.ID, &cl.RuleName, &cl.Points, &cl.Description, &cl.Evidence,
				&cl.Status, &cl.SubmittedAt); err != nil {
				continue
			}
			cl.RejectionNotes = ""
			claims = append(claims, cl)
		}
		if claims == nil {
			claims = []Claim{}
		}
		return c.JSON(http.StatusOK, claims)
	}
}

// SubmitStudentClaim lets a student submit a new point claim (with optional photo evidence).
func SubmitStudentClaim(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		ruleIDStr := c.FormValue("rule_id")
		description := strings.TrimSpace(c.FormValue("description"))
		caption := c.FormValue("caption")

		ruleID, err := strconv.Atoi(ruleIDStr)
		if err != nil || ruleID == 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pilih jenis kegiatan terlebih dahulu"})
		}
		if description == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Deskripsi kegiatan harus diisi"})
		}
		if caption != "" {
			description = description + " [" + caption + "]"
		}

		// Ensure claim rule exists before inserting (DDL lives in migration 006).
		var ruleName string
		if err := db.QueryRow("SELECT name FROM point_rules WHERE id = ?", ruleID).Scan(&ruleName); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Jenis kegiatan tidak ditemukan"})
		}

		// Handle evidence upload
		evidencePath := ""
		file, err := c.FormFile("evidence")
		if err == nil {
			src, err := file.Open()
			if err == nil {
				defer src.Close()
				// Get student NIS for filename
				var nis string
				db.QueryRow("SELECT nis FROM students WHERE id = ?", studentID).Scan(&nis)
				ext := utils.GetPhotoExtension(file.Filename)
				filename := utils.SafeUploadFilename("claim", nis, ext)
				dstPath := filepath.Join(config.GetPhotoPath(), filename)
				validated, verr := utils.ValidatePhotoFile(src, file.Filename, file.Size)
				if verr == nil {
					if saveErr := utils.SaveUploadedFile(validated, dstPath); saveErr == nil {
						evidencePath = "/assets/photos/" + filename
					}
				}
			}
		} else if b64 := c.FormValue("evidence_base64"); b64 != "" {
			var nis string
			db.QueryRow("SELECT nis FROM students WHERE id = ?", studentID).Scan(&nis)
			filename := utils.SafeUploadFilename("claim", nis, ".jpg")
			dstPath := filepath.Join(config.GetPhotoPath(), filename)
			if utils.SaveBase64Image(b64, dstPath) == nil {
				evidencePath = "/assets/photos/" + filename
			}
		}

		// Table DDL lives in versioned migration 006 (Epic 8 / STD-001).
		_, err = db.Exec(`
			INSERT INTO point_claims (student_id, rule_id, description, evidence, status)
			VALUES (?, ?, ?, ?, 'pending')`, studentID, ruleID, description, evidencePath)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengajukan klaim: " + err.Error()})
		}

		return c.JSON(http.StatusOK, map[string]string{"message": "Klaim berhasil diajukan, menunggu persetujuan admin"})
	}
}

// MarkAnnouncementRead persists a single read receipt for the logged-in student
// (Epic 8 / STD-002). Sources: "announcement" (default) or "broadcast" for
// portal broadcast campaigns. Non-existent or non-addressed items return 404.
func MarkAnnouncementRead(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		itemID, err := strconv.Atoi(c.Param("id"))
		if err != nil || itemID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pengumuman tidak valid"})
		}

		ins := shared.DetectDialect(db).InsertIgnoreVerb()
		source := strings.TrimSpace(strings.ToLower(c.QueryParam("source")))

		if source == "broadcast" {
			var targeted int
			_ = db.QueryRow(
				`SELECT COUNT(*) FROM broadcast_recipients
				 WHERE campaign_id = ? AND recipient_type = 'student' AND recipient_id = ?`,
				itemID, studentID,
			).Scan(&targeted)
			if targeted == 0 {
				return c.JSON(http.StatusNotFound, map[string]string{"message": "Broadcast tidak ditemukan"})
			}
			if _, err := db.Exec(ins+" INTO student_broadcast_reads (student_id, campaign_id) VALUES (?, ?)",
				studentID, itemID); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan status baca"})
			}
			return c.JSON(http.StatusOK, map[string]string{"message": "ok"})
		}

		var exists int
		_ = db.QueryRow("SELECT COUNT(*) FROM announcements WHERE id = ?", itemID).Scan(&exists)
		if exists == 0 {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pengumuman tidak ditemukan"})
		}
		if _, err := db.Exec(ins+" INTO student_announcement_reads (student_id, announcement_id) VALUES (?, ?)",
			studentID, itemID); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan status baca"})
		}
		return c.JSON(http.StatusOK, map[string]string{"message": "ok"})
	}
}

// MarkAllAnnouncementsRead marks every school announcement and every portal
// broadcast addressed to the logged-in student as read (Epic 8 / STD-002).
func MarkAllAnnouncementsRead(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		ins := shared.DetectDialect(db).InsertIgnoreVerb()

		if _, err := db.Exec(
			ins+" INTO student_announcement_reads (student_id, announcement_id) SELECT ?, id FROM announcements",
			studentID,
		); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menandai pengumuman"})
		}
		if _, err := db.Exec(`
			`+ins+` INTO student_broadcast_reads (student_id, campaign_id)
			SELECT ?, bc.id
			FROM broadcast_campaigns bc
			JOIN broadcast_recipients br ON br.campaign_id = bc.id
			WHERE br.recipient_type = 'student' AND br.recipient_id = ? AND bc.channel = 'portal'`,
			studentID, studentID,
		); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menandai broadcast"})
		}
		return c.JSON(http.StatusOK, map[string]string{"message": "ok"})
	}
}
