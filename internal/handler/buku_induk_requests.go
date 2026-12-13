package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// BukuIndukChangePayload contains the student-editable subset of Buku Induk fields.
type BukuIndukChangePayload struct {
	NIK                string `json:"nik"`
	NISN               string `json:"nisn"`
	Gender             string `json:"gender"`
	BirthPlace         string `json:"birth_place"`
	BirthDate          string `json:"birth_date"`
	Phone              string `json:"phone"`
	Email              string `json:"email"`
	NoKK               string `json:"no_kk"`
	Religion           string `json:"religion"`
	AddressStreet      string `json:"address_street"`
	RT                 string `json:"rt"`
	RW                 string `json:"rw"`
	Kelurahan          string `json:"kelurahan"`
	Kecamatan          string `json:"kecamatan"`
	City               string `json:"city"`
	Province           string `json:"province"`
	PostalCode         string `json:"postal_code"`
	ResidenceType      string `json:"residence_type"`
	TransportationMode string `json:"transportation_mode"`
}

func ensureBukuIndukRequestsTable(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS student_buku_induk_requests (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			student_id INTEGER NOT NULL,
			payload_json TEXT NOT NULL,
			current_snapshot_json TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			admin_note TEXT NOT NULL DEFAULT '',
			reviewed_by TEXT NOT NULL DEFAULT '',
			reviewed_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`)
	return err
}

func loadCurrentBukuIndukPayload(db *sql.DB, studentID int) (BukuIndukChangePayload, error) {
	var p BukuIndukChangePayload
	err := db.QueryRow(`
		SELECT
			COALESCE(s.nik, ''),
			COALESCE(s.nisn, ''),
			COALESCE(s.gender, ''),
			COALESCE(s.birth_place, ''),
			COALESCE(s.birth_date, ''),
			COALESCE(s.phone, ''),
			COALESCE(s.email, ''),
			COALESCE(d.no_kk, ''),
			COALESCE(d.religion, ''),
			COALESCE(d.address_street, ''),
			COALESCE(d.rt, ''),
			COALESCE(d.rw, ''),
			COALESCE(d.kelurahan, ''),
			COALESCE(d.kecamatan, ''),
			COALESCE(d.city, ''),
			COALESCE(d.province, ''),
			COALESCE(d.postal_code, ''),
			COALESCE(d.residence_type, ''),
			COALESCE(d.transportation_mode, '')
		FROM students s
		LEFT JOIN student_dapodik_profiles d ON d.student_id = s.id
		WHERE s.id = ?`, studentID).Scan(
		&p.NIK, &p.NISN, &p.Gender, &p.BirthPlace, &p.BirthDate, &p.Phone, &p.Email,
		&p.NoKK, &p.Religion, &p.AddressStreet, &p.RT, &p.RW, &p.Kelurahan, &p.Kecamatan,
		&p.City, &p.Province, &p.PostalCode, &p.ResidenceType, &p.TransportationMode,
	)
	return p, err
}

// GetStudentBukuIndukRequest returns the student's current Buku Induk snapshot
// plus their latest submission status/history.
func GetStudentBukuIndukRequest(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if err := ensureBukuIndukRequestsTable(db); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		current, err := loadCurrentBukuIndukPayload(db, studentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat data Buku Induk"})
		}

		var latest map[string]any
		var (
			reqID       int
			payloadJSON string
			status      string
			adminNote   string
			createdAt   string
			reviewedAt  string
		)
		err = db.QueryRow(`
			SELECT id, payload_json, status, admin_note, created_at, reviewed_at
			FROM student_buku_induk_requests
			WHERE student_id = ?
			ORDER BY id DESC LIMIT 1`, studentID).Scan(&reqID, &payloadJSON, &status, &adminNote, &createdAt, &reviewedAt)
		if err == nil {
			var parsed BukuIndukChangePayload
			_ = json.Unmarshal([]byte(payloadJSON), &parsed)
			latest = map[string]any{
				"id":          reqID,
				"payload":     parsed,
				"status":      status,
				"admin_note":  adminNote,
				"created_at":  createdAt,
				"reviewed_at": reviewedAt,
			}
		}

		return c.JSON(http.StatusOK, map[string]any{
			"current": current,
			"latest":  latest,
		})
	}
}

// SubmitStudentBukuIndukRequest creates a pending Buku Induk update request for admin verification.
func SubmitStudentBukuIndukRequest(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if err := ensureBukuIndukRequestsTable(db); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		studentID := shared.StudentIDFromContext(c)
		if studentID <= 0 {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Sesi siswa tidak valid"})
		}

		var req BukuIndukChangePayload
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Format data tidak valid"})
		}

		req.NIK = strings.TrimSpace(req.NIK)
		req.NISN = strings.TrimSpace(req.NISN)
		req.Gender = strings.TrimSpace(req.Gender)
		req.BirthPlace = strings.TrimSpace(req.BirthPlace)
		req.BirthDate = strings.TrimSpace(req.BirthDate)
		req.Phone = strings.TrimSpace(req.Phone)
		req.Email = strings.TrimSpace(req.Email)
		req.NoKK = strings.TrimSpace(req.NoKK)
		req.Religion = strings.TrimSpace(req.Religion)
		req.AddressStreet = strings.TrimSpace(req.AddressStreet)
		req.RT = strings.TrimSpace(req.RT)
		req.RW = strings.TrimSpace(req.RW)
		req.Kelurahan = strings.TrimSpace(req.Kelurahan)
		req.Kecamatan = strings.TrimSpace(req.Kecamatan)
		req.City = strings.TrimSpace(req.City)
		req.Province = strings.TrimSpace(req.Province)
		req.PostalCode = strings.TrimSpace(req.PostalCode)
		req.ResidenceType = strings.TrimSpace(req.ResidenceType)
		req.TransportationMode = strings.TrimSpace(req.TransportationMode)

		current, err := loadCurrentBukuIndukPayload(db, studentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membaca data saat ini"})
		}

		payloadBytes, _ := json.Marshal(req)
		currentBytes, _ := json.Marshal(current)

		// Supersede any existing pending request for this student so admin only reviews the latest one.
		_, _ = db.Exec(`DELETE FROM student_buku_induk_requests WHERE student_id = ? AND status = 'pending'`, studentID)

		res, err := db.Exec(`
			INSERT INTO student_buku_induk_requests (student_id, payload_json, current_snapshot_json, status, created_at)
			VALUES (?, ?, ?, 'pending', ?)`,
			studentID, string(payloadBytes), string(currentBytes), time.Now().Format("2006-01-02 15:04:05"))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengirim pengajuan: " + err.Error()})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusOK, map[string]any{
			"status":  "success",
			"id":      id,
			"message": "Pengajuan update Buku Induk berhasil dikirim. Menunggu verifikasi admin.",
		})
	}
}

// ListAdminBukuIndukRequests lists pending (or filtered) student Buku Induk update requests.
func ListAdminBukuIndukRequests(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if err := ensureBukuIndukRequestsTable(db); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		statusFilter := strings.TrimSpace(c.QueryParam("status"))
		if statusFilter == "" {
			statusFilter = "pending"
		}

		rows, err := db.Query(`
			SELECT r.id, r.student_id, s.name, COALESCE(s.nis, ''), COALESCE(cl.name, '-'),
			       r.payload_json, r.current_snapshot_json, r.status, r.admin_note, r.created_at, r.reviewed_at, r.reviewed_by
			FROM student_buku_induk_requests r
			JOIN students s ON s.id = r.student_id
			LEFT JOIN classes cl ON cl.id = s.class_id
			WHERE (? = 'all' OR r.status = ?)
			ORDER BY r.id DESC
			LIMIT 50`, statusFilter, statusFilter)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		defer rows.Close()

		items := make([]map[string]any, 0)
		for rows.Next() {
			var (
				id, studentID int
				name, nis, className string
				payloadJSON, snapJSON string
				status, adminNote, createdAt, reviewedAt, reviewedBy string
			)
			if err := rows.Scan(&id, &studentID, &name, &nis, &className, &payloadJSON, &snapJSON, &status, &adminNote, &createdAt, &reviewedAt, &reviewedBy); err != nil {
				continue
			}
			var payload, current BukuIndukChangePayload
			_ = json.Unmarshal([]byte(payloadJSON), &payload)
			_ = json.Unmarshal([]byte(snapJSON), &current)

			items = append(items, map[string]any{
				"id":          id,
				"student_id":  studentID,
				"name":        name,
				"nis":         nis,
				"class_name":  className,
				"payload":     payload,
				"current":     current,
				"status":      status,
				"admin_note":  adminNote,
				"created_at":  createdAt,
				"reviewed_at": reviewedAt,
				"reviewed_by": reviewedBy,
			})
		}

		var pendingCount int
		_ = db.QueryRow("SELECT COUNT(*) FROM student_buku_induk_requests WHERE status = 'pending'").Scan(&pendingCount)

		return c.JSON(http.StatusOK, map[string]any{
			"pending_count": pendingCount,
			"items":         items,
		})
	}
}

// ApproveBukuIndukRequest applies a pending request to students and student_dapodik_profiles atomically.
func ApproveBukuIndukRequest(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if err := ensureBukuIndukRequestsTable(db); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		reqID, err := strconv.Atoi(c.Param("id"))
		if err != nil || reqID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pengajuan tidak valid"})
		}

		var studentID int
		var payloadJSON, status string
		err = db.QueryRow(`SELECT student_id, payload_json, status FROM student_buku_induk_requests WHERE id = ?`, reqID).
			Scan(&studentID, &payloadJSON, &status)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pengajuan tidak ditemukan"})
		}
		if status != "pending" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Pengajuan sudah diproses sebelumnya"})
		}

		var p BukuIndukChangePayload
		if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Data pengajuan rusak"})
		}

		reviewer := "admin"
		if u, ok := c.Get("user").(string); ok && u != "" {
			reviewer = u
		}
		now := time.Now().Format("2006-01-02 15:04:05")

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		defer tx.Rollback()

		_, err = tx.Exec(`
			UPDATE students
			SET nik = ?, nisn = ?, gender = ?, birth_place = ?, birth_date = ?, phone = ?, email = ?, updated_at = ?
			WHERE id = ?`,
			p.NIK, p.NISN, p.Gender, p.BirthPlace, p.BirthDate, p.Phone, p.Email, now, studentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui data inti siswa: " + err.Error()})
		}

		_, err = tx.Exec(`
			INSERT INTO student_dapodik_profiles
				(student_id, no_kk, religion, address_street, rt, rw, kelurahan, kecamatan, city, province, postal_code, residence_type, transportation_mode, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(student_id) DO UPDATE SET
				no_kk = excluded.no_kk,
				religion = excluded.religion,
				address_street = excluded.address_street,
				rt = excluded.rt,
				rw = excluded.rw,
				kelurahan = excluded.kelurahan,
				kecamatan = excluded.kecamatan,
				city = excluded.city,
				province = excluded.province,
				postal_code = excluded.postal_code,
				residence_type = excluded.residence_type,
				transportation_mode = excluded.transportation_mode,
				updated_at = excluded.updated_at`,
			studentID, p.NoKK, p.Religion, p.AddressStreet, p.RT, p.RW, p.Kelurahan, p.Kecamatan,
			p.City, p.Province, p.PostalCode, p.ResidenceType, p.TransportationMode, now)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui profil Dapodik: " + err.Error()})
		}

		_, err = tx.Exec(`
			UPDATE student_buku_induk_requests
			SET status = 'approved', reviewed_by = ?, reviewed_at = ?
			WHERE id = ?`, reviewer, now, reqID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}

		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]string{
			"status":  "success",
			"message": "Pengajuan diterima dan Buku Induk siswa telah diperbarui.",
		})
	}
}

// RejectBukuIndukRequest marks a pending request as rejected with an optional note.
func RejectBukuIndukRequest(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		if err := ensureBukuIndukRequestsTable(db); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		reqID, err := strconv.Atoi(c.Param("id"))
		if err != nil || reqID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pengajuan tidak valid"})
		}

		var body struct {
			Note string `json:"note"`
		}
		_ = c.Bind(&body)

		reviewer := "admin"
		if u, ok := c.Get("user").(string); ok && u != "" {
			reviewer = u
		}
		now := time.Now().Format("2006-01-02 15:04:05")

		res, err := db.Exec(`
			UPDATE student_buku_induk_requests
			SET status = 'rejected', admin_note = ?, reviewed_by = ?, reviewed_at = ?
			WHERE id = ? AND status = 'pending'`,
			strings.TrimSpace(body.Note), reviewer, now, reqID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pengajuan pending tidak ditemukan"})
		}
		return c.JSON(http.StatusOK, map[string]string{
			"status":  "success",
			"message": "Pengajuan update Buku Induk ditolak.",
		})
	}
}
