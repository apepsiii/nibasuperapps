package handler

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/models"
	"nibasuperapps/internal/modules/admissions"
	"nibasuperapps/internal/modules/iam"
)

func ppdbActorFromCtx(c echo.Context) iam.ActorContext {
	uid, _ := c.Get("user_id").(int)
	uname, _ := c.Get("user").(string)
	if uname == "" {
		uname, _ = c.Get("admin_user").(string)
	}
	fullName, _ := c.Get("full_name").(string)
	return iam.ActorContext{
		UserID:    uid,
		Username:  uname,
		FullName:  fullName,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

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
		var req admissions.PublicRegisterRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Payload pendaftaran tidak valid"})
		}
		app, err := admissions.NewService(db, nil).SubmitPublicRegistration(c.Request().Context(), req)
		if err != nil {
			code := http.StatusBadRequest
			if strings.Contains(err.Error(), "penuh") || strings.Contains(err.Error(), "ditutup") {
				code = http.StatusConflict
			}
			return c.JSON(code, map[string]string{"message": err.Error()})
		}
		return c.JSON(http.StatusCreated, map[string]interface{}{
			"status":     "success",
			"id":         app.ID,
			"reg_number": app.RegNumber,
			"stage":      app.Stage,
			"data":       app,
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
		var targetStage string
		switch req.Status {
		case "pending":
			targetStage = admissions.StageRegistered
		case "verified":
			targetStage = admissions.StageTested
		case "accepted":
			targetStage = admissions.StageAccepted
		case "rejected":
			targetStage = admissions.StageRejected
		default:
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Status PPDB tidak valid"})
		}
		detail, err := admissions.NewService(db, nil).AdvanceStage(c.Request().Context(), ppdbActorFromCtx(c), id, admissions.AdvanceStageRequest{
			Stage: targetStage,
		})
		if err != nil {
			code := http.StatusBadRequest
			if strings.Contains(err.Error(), "penuh") || strings.Contains(err.Error(), "dikonversi") {
				code = http.StatusConflict
			} else if strings.Contains(err.Error(), "tidak ditemukan") {
				code = http.StatusNotFound
			}
			return c.JSON(code, map[string]string{"message": err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "success", "data": detail})
	}
}

// AdminConvertPPDBToStudent converts an accepted PPDB applicant into an official student + Buku Induk Dapodik + enrollment once.
func AdminConvertPPDBToStudent(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		var req admissions.ConvertApplicantRequest
		if err := c.Bind(&req); err != nil || id <= 0 || req.ClassID <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID pendaftar dan Kelas tujuan wajib diisi"})
		}
		studID, err := admissions.NewService(db, nil).ConvertApplicantTx(c.Request().Context(), ppdbActorFromCtx(c), id, req)
		if err != nil {
			code := http.StatusBadRequest
			msg := err.Error()
			switch {
			case strings.Contains(msg, "tidak ditemukan"):
				code = http.StatusNotFound
			case strings.Contains(msg, "sudah dikonversi"), strings.Contains(msg, "sudah terdaftar"):
				code = http.StatusConflict
			}
			return c.JSON(code, map[string]string{"message": msg})
		}

		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":     "success",
			"student_id": studID,
			"message":    "Pendaftar berhasil dikonversi menjadi siswa aktif",
		})
	}
}
