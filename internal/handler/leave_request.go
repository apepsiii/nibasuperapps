package handler

import (
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/service"
	"nibasuperapps/pkg/utils"
)

const maxLeaveAttachmentSize = 5 * 1024 * 1024 // 5 MB

var allowedLeaveAttachmentExts = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".pdf":  "application/pdf",
}

func normalizeLeaveType(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "sakit":
		return "Sakit", true
	case "izin":
		return "Izin", true
	case "dispensasi":
		return "Dispensasi", true
	default:
		return "", false
	}
}

func isAllowedLeaveMime(detected string) bool {
	return detected == "image/jpeg" ||
		detected == "image/png" ||
		detected == "image/webp" ||
		detected == "application/pdf"
}

// GetStudentLeaveRequests returns the authenticated student's leave request history.
func GetStudentLeaveRequests(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, err := strconv.Atoi(studentIDFromCtx(c))
		if err != nil || sid <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi tidak valid"})
		}

		rows, err := db.Query(`
			SELECT id, leave_type, start_date, end_date, reason,
			       COALESCE(attachment_url, ''), status, COALESCE(admin_note, ''),
			       COALESCE(reviewed_by, ''), COALESCE(reviewed_at, ''), COALESCE(created_at, '')
			FROM student_leave_requests
			WHERE student_id = ?
			ORDER BY id DESC
			LIMIT 50`, sid)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat riwayat izin"})
		}
		defer rows.Close()

		type LeaveItem struct {
			ID            int    `json:"id"`
			LeaveType     string `json:"leave_type"`
			StartDate     string `json:"start_date"`
			EndDate       string `json:"end_date"`
			Reason        string `json:"reason"`
			AttachmentURL string `json:"attachment_url"`
			Status        string `json:"status"`
			AdminNote     string `json:"admin_note"`
			ReviewedBy    string `json:"reviewed_by"`
			ReviewedAt    string `json:"reviewed_at"`
			CreatedAt     string `json:"created_at"`
		}

		items := make([]LeaveItem, 0)
		for rows.Next() {
			var it LeaveItem
			if rows.Scan(&it.ID, &it.LeaveType, &it.StartDate, &it.EndDate, &it.Reason,
				&it.AttachmentURL, &it.Status, &it.AdminNote, &it.ReviewedBy, &it.ReviewedAt, &it.CreatedAt) == nil {
				items = append(items, it)
			}
		}

		return c.JSON(http.StatusOK, items)
	}
}

// SubmitStudentLeaveRequest creates a new leave/sick request for the authenticated student.
func SubmitStudentLeaveRequest(db *sql.DB, storage *service.StorageService) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, err := strconv.Atoi(studentIDFromCtx(c))
		if err != nil || sid <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi tidak valid"})
		}

		leaveType, ok := normalizeLeaveType(c.FormValue("leave_type"))
		if !ok {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Jenis izin tidak valid (pilih Sakit, Izin, atau Dispensasi)"})
		}

		startStr := strings.TrimSpace(c.FormValue("start_date"))
		endStr := strings.TrimSpace(c.FormValue("end_date"))
		if endStr == "" {
			endStr = startStr
		}
		reason := strings.TrimSpace(c.FormValue("reason"))

		startDate, err1 := time.Parse("2006-01-02", startStr)
		endDate, err2 := time.Parse("2006-01-02", endStr)
		if err1 != nil || err2 != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Format tanggal harus YYYY-MM-DD"})
		}
		if endDate.Before(startDate) {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tanggal selesai tidak boleh sebelum tanggal mulai"})
		}
		days := int(endDate.Sub(startDate).Hours()/24) + 1
		if days > 14 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Maksimal pengajuan adalah 14 hari per permohonan"})
		}
		if reason == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Alasan / keterangan wajib diisi"})
		}
		if len(reason) > 1000 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Alasan terlalu panjang (maksimal 1000 karakter)"})
		}

		// Prevent overlapping pending/approved leave requests
		var overlapCount int
		_ = db.QueryRow(`
			SELECT COUNT(*) FROM student_leave_requests
			WHERE student_id = ? AND status IN ('pending', 'approved')
			  AND start_date <= ? AND end_date >= ?`,
			sid, endStr, startStr).Scan(&overlapCount)
		if overlapCount > 0 {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Sudah ada pengajuan izin yang aktif/disetujui pada rentang tanggal tersebut"})
		}

		attachmentURL := ""
		attachmentKey := ""
		file, ferr := c.FormFile("attachment")
		if ferr == nil && file != nil {
			if file.Size > maxLeaveAttachmentSize {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Ukuran lampiran maksimal 5 MB"})
			}
			ext := strings.ToLower(filepath.Ext(file.Filename))
			expectedMime, allowed := allowedLeaveAttachmentExts[ext]
			if !allowed {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Format lampiran harus JPG, PNG, WEBP, atau PDF"})
			}

			src, oerr := file.Open()
			if oerr != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membaca file lampiran"})
			}
			defer src.Close()

			data, rerr := io.ReadAll(io.LimitReader(src, maxLeaveAttachmentSize+1))
			if rerr != nil || int64(len(data)) > maxLeaveAttachmentSize {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Ukuran lampiran melebihi batas 5 MB"})
			}

			sniffed := http.DetectContentType(data)
			if !isAllowedLeaveMime(sniffed) {
				return c.JSON(http.StatusBadRequest, map[string]string{"message": "Isi file lampiran tidak sesuai format gambar/PDF yang diizinkan"})
			}

			safeName := sanitizeFilenameSegment(file.Filename)
			if safeName == "" {
				safeName = "surat" + ext
			}
			fileKey := fmt.Sprintf("leaves/%d_%d_%s", sid, time.Now().UnixNano(), safeName)

			if storage != nil {
				uploadedURL, uerr := storage.UploadFile(c.Request().Context(), fileKey, bytes.NewReader(data), expectedMime)
				if uerr != nil {
					return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengunggah lampiran"})
				}
				attachmentURL = uploadedURL
				attachmentKey = fileKey
			}
		}

		res, err := db.Exec(`
			INSERT INTO student_leave_requests
				(student_id, leave_type, start_date, end_date, reason, attachment_url, attachment_key, status)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'pending')`,
			sid, leaveType, startStr, endStr, reason, attachmentURL, attachmentKey)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan pengajuan izin"})
		}

		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{
			"id":             id,
			"status":         "pending",
			"attachment_url": attachmentURL,
			"message":        "Pengajuan izin berhasil dikirim dan menunggu persetujuan admin",
		})
	}
}

// CancelStudentLeaveRequest lets a student cancel their own pending leave request.
func CancelStudentLeaveRequest(db *sql.DB, storage *service.StorageService) echo.HandlerFunc {
	return func(c echo.Context) error {
		sid, err := strconv.Atoi(studentIDFromCtx(c))
		if err != nil || sid <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi tidak valid"})
		}
		reqID, err := strconv.Atoi(c.Param("id"))
		if err != nil || reqID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pengajuan tidak valid"})
		}

		var ownerID int
		var status, attachmentKey string
		err = db.QueryRow(`
			SELECT student_id, status, COALESCE(attachment_key, '')
			FROM student_leave_requests WHERE id = ?`, reqID).
			Scan(&ownerID, &status, &attachmentKey)
		if err == sql.ErrNoRows {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pengajuan tidak ditemukan"})
		} else if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memproses pembatalan"})
		}

		if ownerID != sid {
			return c.JSON(http.StatusForbidden, map[string]string{"message": "Anda tidak memiliki akses ke pengajuan ini"})
		}
		if status != "pending" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Hanya pengajuan berstatus menunggu yang dapat dibatalkan"})
		}

		if _, err := db.Exec("DELETE FROM student_leave_requests WHERE id = ? AND student_id = ? AND status = 'pending'", reqID, sid); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membatalkan pengajuan"})
		}

		if storage != nil && attachmentKey != "" {
			_ = storage.DeleteFile(c.Request().Context(), attachmentKey)
		}

		return c.JSON(http.StatusOK, map[string]string{"message": "Pengajuan izin berhasil dibatalkan"})
	}
}

// AdminGetLeaveRequests lists student leave requests with status filter and counts.
func AdminGetLeaveRequests(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		statusFilter := strings.ToLower(strings.TrimSpace(c.QueryParam("status")))
		if statusFilter == "" {
			statusFilter = "pending"
		}

		var pendingCnt, approvedCnt, rejectedCnt int
		_ = db.QueryRow("SELECT COUNT(*) FROM student_leave_requests WHERE status = 'pending'").Scan(&pendingCnt)
		_ = db.QueryRow("SELECT COUNT(*) FROM student_leave_requests WHERE status = 'approved'").Scan(&approvedCnt)
		_ = db.QueryRow("SELECT COUNT(*) FROM student_leave_requests WHERE status = 'rejected'").Scan(&rejectedCnt)

		query := `
			SELECT lr.id, lr.student_id, COALESCE(s.nis, ''), COALESCE(s.name, ''),
			       COALESCE(c.name, '-'), COALESCE(s.parent_phone, ''),
			       lr.leave_type, lr.start_date, lr.end_date, lr.reason,
			       COALESCE(lr.attachment_url, ''), lr.status, COALESCE(lr.admin_note, ''),
			       COALESCE(lr.reviewed_by, ''), COALESCE(lr.reviewed_at, ''), COALESCE(lr.created_at, '')
			FROM student_leave_requests lr
			JOIN students s ON lr.student_id = s.id
			LEFT JOIN classes c ON s.class_id = c.id`

		var args []interface{}
		if statusFilter != "all" {
			query += " WHERE lr.status = ?"
			args = append(args, statusFilter)
		}
		query += " ORDER BY CASE WHEN lr.status = 'pending' THEN 0 ELSE 1 END, lr.id DESC LIMIT 200"

		rows, err := db.Query(query, args...)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat data pengajuan izin"})
		}
		defer rows.Close()

		type AdminLeaveRow struct {
			ID            int    `json:"id"`
			StudentID     int    `json:"student_id"`
			NIS           string `json:"nis"`
			StudentName   string `json:"student_name"`
			ClassName     string `json:"class_name"`
			ParentPhone   string `json:"parent_phone"`
			LeaveType     string `json:"leave_type"`
			StartDate     string `json:"start_date"`
			EndDate       string `json:"end_date"`
			Reason        string `json:"reason"`
			AttachmentURL string `json:"attachment_url"`
			Status        string `json:"status"`
			AdminNote     string `json:"admin_note"`
			ReviewedBy    string `json:"reviewed_by"`
			ReviewedAt    string `json:"reviewed_at"`
			CreatedAt     string `json:"created_at"`
		}

		items := make([]AdminLeaveRow, 0)
		for rows.Next() {
			var r AdminLeaveRow
			if rows.Scan(&r.ID, &r.StudentID, &r.NIS, &r.StudentName, &r.ClassName, &r.ParentPhone,
				&r.LeaveType, &r.StartDate, &r.EndDate, &r.Reason, &r.AttachmentURL, &r.Status,
				&r.AdminNote, &r.ReviewedBy, &r.ReviewedAt, &r.CreatedAt) == nil {
				items = append(items, r)
			}
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"items": items,
			"counts": map[string]int{
				"pending":  pendingCnt,
				"approved": approvedCnt,
				"rejected": rejectedCnt,
			},
		})
	}
}

// AdminApproveLeaveRequest approves a pending leave request, records attendance_logs
// across the requested working days, creates an in-app notification, and sends a WA notice.
func AdminApproveLeaveRequest(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		reqID, err := strconv.Atoi(c.Param("id"))
		if err != nil || reqID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pengajuan tidak valid"})
		}

		var body struct {
			Note string `json:"note" form:"note"`
		}
		_ = c.Bind(&body)
		adminNote := strings.TrimSpace(body.Note)
		if adminNote == "" {
			adminNote = strings.TrimSpace(c.FormValue("note"))
		}

		var (
			studentID     int
			leaveType     string
			startStr      string
			endStr        string
			reason        string
			status        string
			rfid          string
			studentName   string
			parentPhone   string
		)
		err = db.QueryRow(`
			SELECT lr.student_id, lr.leave_type, lr.start_date, lr.end_date, lr.reason, lr.status,
			       COALESCE(s.rfid_uid, ''), COALESCE(s.name, ''), COALESCE(s.parent_phone, '')
			FROM student_leave_requests lr
			JOIN students s ON lr.student_id = s.id
			WHERE lr.id = ?`, reqID).
			Scan(&studentID, &leaveType, &startStr, &endStr, &reason, &status, &rfid, &studentName, &parentPhone)
		if err == sql.ErrNoRows {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pengajuan izin tidak ditemukan"})
		} else if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat pengajuan izin"})
		}

		if status != "pending" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pengajuan ini sudah diproses sebelumnya"})
		}

		startDate, err1 := time.Parse("2006-01-02", startStr)
		endDate, err2 := time.Parse("2006-01-02", endStr)
		if err1 != nil || err2 != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Data tanggal pengajuan tidak valid"})
		}

		attStatus := "Izin"
		if leaveType == "Sakit" {
			attStatus = "Sakit"
		}
		logNote := fmt.Sprintf("[%s Online] %s", leaveType, reason)
		if adminNote != "" {
			logNote += " · Catatan Admin: " + adminNote
		}

		// Determine working dates before starting the transaction so IsWorkingDay
		// never contends for a single-connection SQLite pool while tx is open.
		var workingDates []string
		for d := startDate; !d.After(endDate); d = d.AddDate(0, 0, 1) {
			if ok, _ := IsWorkingDay(db, d); ok {
				workingDates = append(workingDates, d.Format("2006-01-02"))
			}
		}

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}
		defer tx.Rollback()

		nowStr := time.Now().Format("2006-01-02 15:04:05")
		res, err := tx.Exec(`
			UPDATE student_leave_requests
			SET status = 'approved', admin_note = ?, reviewed_by = 'Admin', reviewed_at = ?
			WHERE id = ? AND status = 'pending'`, adminNote, nowStr, reqID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyetujui pengajuan"})
		}
		if affected, _ := res.RowsAffected(); affected == 0 {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Pengajuan sudah diproses"})
		}

		loggedDays := 0
		for _, dateStr := range workingDates {
			var exists int
			_ = tx.QueryRow(`
				SELECT COUNT(*) FROM attendance_logs
				WHERE ((student_id > 0 AND student_id = ?) OR (rfid_uid != '' AND rfid_uid = ?))
				  AND date = ?`, studentID, rfid, dateStr).Scan(&exists)
			if exists > 0 {
				continue
			}

			ts := dateStr + " 07:00:00"
			if _, err := tx.Exec(`
				INSERT INTO attendance_logs
					(student_id, rfid_uid, user_name, user_type, status, method, timestamp, date, note)
				VALUES (?, ?, ?, 'Siswa', ?, 'IZIN_ONLINE', ?, ?, ?)`,
				studentID, rfid, studentName, attStatus, ts, dateStr, logNote); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mencatat log kehadiran"})
			}
			loggedDays++
		}

		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan persetujuan"})
		}

		notifMsg := fmt.Sprintf("Pengajuan %s (%s s.d. %s) telah disetujui.", leaveType, startStr, endStr)
		if adminNote != "" {
			notifMsg += " Catatan: " + adminNote
		}
		createNotification(db, "student", studentID, "Pengajuan "+leaveType+" Disetujui", notifMsg, "leave_approved", reqID)

		if parentPhone != "" {
			waPhone := utils.FormatPhone(parentPhone)
			waMsg := fmt.Sprintf("✅ *Pengajuan %s Disetujui*\nSiswa: *%s*\nTanggal: %s s.d. %s\nKeterangan: %s",
				leaveType, studentName, startStr, endStr, reason)
			if adminNote != "" {
				waMsg += "\nCatatan Admin: " + adminNote
			}
			go func(phone, message string) {
				_ = service.NewWhatsAppService(db).Send(phone, message, "individual")
			}(waPhone, waMsg)
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":      "approved",
			"logged_days": loggedDays,
			"message":     fmt.Sprintf("Pengajuan %s disetujui (%d hari kerja tercatat di presensi)", leaveType, loggedDays),
		})
	}
}

// AdminRejectLeaveRequest rejects a pending leave request, notifies the student, and sends a WA notice.
func AdminRejectLeaveRequest(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		reqID, err := strconv.Atoi(c.Param("id"))
		if err != nil || reqID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pengajuan tidak valid"})
		}

		var body struct {
			Note string `json:"note" form:"note"`
		}
		_ = c.Bind(&body)
		adminNote := strings.TrimSpace(body.Note)
		if adminNote == "" {
			adminNote = strings.TrimSpace(c.FormValue("note"))
		}

		var studentID int
		var leaveType, startStr, endStr, status, studentName, parentPhone string
		err = db.QueryRow(`
			SELECT lr.student_id, lr.leave_type, lr.start_date, lr.end_date, lr.status,
			       COALESCE(s.name, ''), COALESCE(s.parent_phone, '')
			FROM student_leave_requests lr
			JOIN students s ON lr.student_id = s.id
			WHERE lr.id = ?`, reqID).
			Scan(&studentID, &leaveType, &startStr, &endStr, &status, &studentName, &parentPhone)
		if err == sql.ErrNoRows {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pengajuan izin tidak ditemukan"})
		} else if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat pengajuan izin"})
		}
		if status != "pending" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pengajuan ini sudah diproses sebelumnya"})
		}

		nowStr := time.Now().Format("2006-01-02 15:04:05")
		res, err := db.Exec(`
			UPDATE student_leave_requests
			SET status = 'rejected', admin_note = ?, reviewed_by = 'Admin', reviewed_at = ?
			WHERE id = ? AND status = 'pending'`, adminNote, nowStr, reqID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menolak pengajuan"})
		}
		if affected, _ := res.RowsAffected(); affected == 0 {
			return c.JSON(http.StatusConflict, map[string]string{"message": "Pengajuan sudah diproses"})
		}

		notifMsg := fmt.Sprintf("Pengajuan %s (%s s.d. %s) ditolak.", leaveType, startStr, endStr)
		if adminNote != "" {
			notifMsg += " Alasan: " + adminNote
		}
		createNotification(db, "student", studentID, "Pengajuan "+leaveType+" Ditolak", notifMsg, "leave_rejected", reqID)

		if parentPhone != "" {
			waPhone := utils.FormatPhone(parentPhone)
			waMsg := fmt.Sprintf("❌ *Pengajuan %s Ditolak*\nSiswa: *%s*\nTanggal: %s s.d. %s",
				leaveType, studentName, startStr, endStr)
			if adminNote != "" {
				waMsg += "\nAlasan: " + adminNote
			}
			go func(phone, message string) {
				_ = service.NewWhatsAppService(db).Send(phone, message, "individual")
			}(waPhone, waMsg)
		}

		return c.JSON(http.StatusOK, map[string]string{
			"status":  "rejected",
			"message": "Pengajuan izin ditolak",
		})
	}
}
