package handler

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/models"
)

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

// === PPDB ONLINE ===

func PublicGetActivePPDB(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var p models.PPDBPeriod
		var act int
		err := db.QueryRow(`SELECT id, academic_year, title, is_active, COALESCE(start_date,''), COALESCE(end_date,'')
			FROM ppdb_periods WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&p.ID, &p.AcademicYear, &p.Title, &act, &p.StartDate, &p.EndDate)
		if err != nil {
			return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "period": nil})
		}
		p.IsActive = act == 1
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "period": p})
	}
}

func PublicSubmitPPDB(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.PPDBApplicant
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Name) == "" || req.MajorID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nama lengkap dan jurusan pilihan wajib diisi"})
		}
		if req.PeriodID <= 0 {
			_ = db.QueryRow(`SELECT id FROM ppdb_periods WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&req.PeriodID)
		}
		if req.PeriodID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Tidak ada periode PPDB yang aktif"})
		}
		regNum := fmt.Sprintf("PPDB-%s-%s", time.Now().Format("2006"), randomHex(3))
		res, err := db.Exec(`INSERT INTO ppdb_applicants (period_id, reg_number, name, nisn, phone, origin_school, major_id, attachment_url, status)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending')`,
			req.PeriodID, regNum, strings.TrimSpace(req.Name), strings.TrimSpace(req.NISN), strings.TrimSpace(req.Phone),
			strings.TrimSpace(req.OriginSchool), req.MajorID, strings.TrimSpace(req.AttachmentURL))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan pendaftaran PPDB"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{
			"status":     "success",
			"id":         id,
			"reg_number": regNum,
			"message":    "Pendaftaran PPDB berhasil dikirim",
		})
	}
}

func PublicCheckPPDBStatus(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		reg := strings.TrimSpace(c.QueryParam("reg_number"))
		if reg == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nomor pendaftaran wajib diisi"})
		}
		var a models.PPDBApplicant
		err := db.QueryRow(`
			SELECT a.id, a.period_id, a.reg_number, a.name, COALESCE(a.origin_school,''), a.major_id, COALESCE(m.name,''), a.status
			FROM ppdb_applicants a LEFT JOIN majors m ON m.id = a.major_id
			WHERE a.reg_number = ?`, reg).Scan(&a.ID, &a.PeriodID, &a.RegNumber, &a.Name, &a.OriginSchool, &a.MajorID, &a.MajorName, &a.Status)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Nomor pendaftaran tidak ditemukan"})
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": a})
	}
}

func AdminCreatePPDBPeriod(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req models.PPDBPeriod
		if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Title) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Judul periode PPDB wajib diisi"})
		}
		if strings.TrimSpace(req.AcademicYear) == "" {
			req.AcademicYear, _ = GetActiveAcademicPeriod(db)
		}
		res, err := db.Exec(`INSERT INTO ppdb_periods (academic_year, title, is_active, start_date, end_date) VALUES (?, ?, 1, ?, ?)`,
			req.AcademicYear, strings.TrimSpace(req.Title), strings.TrimSpace(req.StartDate), strings.TrimSpace(req.EndDate))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuat periode PPDB"})
		}
		id, _ := res.LastInsertId()
		return c.JSON(http.StatusCreated, map[string]interface{}{"status": "success", "id": id})
	}
}

func AdminListPPDBApplicants(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query(`
			SELECT a.id, a.period_id, a.reg_number, a.name, COALESCE(a.nisn,''), COALESCE(a.phone,''), COALESCE(a.origin_school,''),
				a.major_id, COALESCE(m.name,''), COALESCE(a.attachment_url,''), a.status, a.converted_student_id, COALESCE(a.created_at,'')
			FROM ppdb_applicants a LEFT JOIN majors m ON m.id = a.major_id
			ORDER BY a.id DESC`)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memuat pendaftar PPDB"})
		}
		defer rows.Close()
		var list []models.PPDBApplicant
		for rows.Next() {
			var a models.PPDBApplicant
			var conv sql.NullInt64
			if rows.Scan(&a.ID, &a.PeriodID, &a.RegNumber, &a.Name, &a.NISN, &a.Phone, &a.OriginSchool,
				&a.MajorID, &a.MajorName, &a.AttachmentURL, &a.Status, &conv, &a.CreatedAt) == nil {
				if conv.Valid {
					v := int(conv.Int64)
					a.ConvertedStudentID = &v
				}
				list = append(list, a)
			}
		}
		if list == nil {
			list = []models.PPDBApplicant{}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": list})
	}
}

func AdminUpdatePPDBStatus(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		var req struct {
			Status string `json:"status"`
		}
		if err := c.Bind(&req); err != nil || id <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload tidak valid"})
		}
		switch req.Status {
		case "pending", "verified", "accepted", "rejected":
		default:
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Status PPDB tidak valid"})
		}
		if _, err := db.Exec(`UPDATE ppdb_applicants SET status = ? WHERE id = ?`, req.Status, id); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memperbarui status"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success"})
	}
}

// AdminConvertPPDBToStudent converts an accepted PPDB applicant into an official student + enrollment once.
func AdminConvertPPDBToStudent(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		var req struct {
			ClassID int    `json:"class_id"`
			NIS     string `json:"nis"`
		}
		if err := c.Bind(&req); err != nil || id <= 0 || req.ClassID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pendaftar dan Kelas tujuan wajib diisi"})
		}

		year, sem := GetActiveAcademicPeriod(db)

		tx, err := db.Begin()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal memulai transaksi"})
		}

		var name, nisn, phone, status string
		var conv sql.NullInt64
		err = tx.QueryRow(`SELECT name, COALESCE(nisn,''), COALESCE(phone,''), status, converted_student_id FROM ppdb_applicants WHERE id = ?`, id).
			Scan(&name, &nisn, &phone, &status, &conv)
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusNotFound, map[string]string{"message": "Pendaftar tidak ditemukan"})
		}
		if conv.Valid && conv.Int64 > 0 {
			tx.Rollback()
			return c.JSON(http.StatusConflict, map[string]string{"message": "Pendaftar sudah dikonversi menjadi siswa"})
		}
		if status != "accepted" {
			tx.Rollback()
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Hanya pendaftar berstatus accepted yang dapat dikonversi"})
		}
		if strings.TrimSpace(req.NIS) == "" {
			req.NIS = nisn
		}

		res, err := tx.Exec(`INSERT INTO students (nis, name, parent_phone, class_id, status) VALUES (?, ?, ?, ?, 'active')`,
			req.NIS, name, phone, req.ClassID)
		if err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membuat data siswa"})
		}
		studID, _ := res.LastInsertId()

		if config.IsMySQL() {
			_, _ = tx.Exec(`INSERT IGNORE INTO student_enrollments (student_id, class_id, academic_year, semester, status) VALUES (?, ?, ?, ?, 'active')`,
				studID, req.ClassID, year, sem)
		} else {
			_, _ = tx.Exec(`INSERT OR IGNORE INTO student_enrollments (student_id, class_id, academic_year, semester, status) VALUES (?, ?, ?, ?, 'active')`,
				studID, req.ClassID, year, sem)
		}

		if _, err := tx.Exec(`UPDATE ppdb_applicants SET converted_student_id = ? WHERE id = ?`, studID, id); err != nil {
			tx.Rollback()
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menautkan ID siswa ke PPDB"})
		}
		if err := tx.Commit(); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal commit konversi"})
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":     "success",
			"student_id": studID,
			"message":    "Pendaftar berhasil dikonversi menjadi siswa aktif",
		})
	}
}
