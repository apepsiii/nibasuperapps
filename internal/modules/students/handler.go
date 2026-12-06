package students

import (
	"database/sql"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/pkg/qrcode"
)

// Handler exposes HTTP endpoints for Buku Induk Dapodik, validation, CSV export, and digital print.
type Handler struct {
	svc *Service
}

// NewHandler constructs a Buku Induk HTTP handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		svc: NewService(db),
	}
}

func actorFromContext(c echo.Context) iam.ActorContext {
	uid, _ := c.Get("user_id").(int)
	uname, _ := c.Get("user").(string)
	fullName, _ := c.Get("full_name").(string)
	return iam.ActorContext{
		UserID:    uid,
		Username:  uname,
		FullName:  fullName,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

func parseStudentIDParam(c echo.Context) (int, error) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		return 0, errors.New("ID siswa tidak valid")
	}
	return id, nil
}

// GetProfile360 returns the server-side RBAC-projected Student Profile 360° + 7-Day Feed JSON.
func (h *Handler) GetProfile360(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	bundle, err := h.svc.GetProfile360(c.Request().Context(), actorFromContext(c), studentID)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal memuat Student Profile 360°")
	}
	return shared.OK(c, bundle)
}

// RenderProfile360Page renders /admin/student/:id with server-side RBAC data projection.
func (h *Handler) RenderProfile360Page(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return c.Redirect(http.StatusSeeOther, "/admin/academics")
	}
	bundle, err := h.svc.GetProfile360(c.Request().Context(), actorFromContext(c), studentID)
	if errors.Is(err, ErrNotFound) {
		return c.Redirect(http.StatusSeeOther, "/admin/academics")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal memuat profil siswa")
	}

	st := bundle.Student
	qrImage, _ := qrcode.GenerateStudentCard(config.GetDomain(), st.RFIDUID, st.ID, st.NIS, st.Name, st.ClassName)

	var attRate float64
	var workingDays, presentDays, lateDays, permDays, sickDays, alphaDays, totalAbsent int
	if bundle.Attendance != nil {
		attRate = bundle.Attendance.AttendanceRate
		workingDays = bundle.Attendance.WorkingDays
		presentDays = bundle.Attendance.PresentDays
		lateDays = bundle.Attendance.LateDays
		permDays = bundle.Attendance.PermissionDays
		sickDays = bundle.Attendance.SickDays
		alphaDays = bundle.Attendance.AlphaDays
		totalAbsent = bundle.Attendance.TotalAbsentDays
	}

	var totalPts, achPts, violPts int
	if bundle.Pastoral != nil {
		totalPts = bundle.Pastoral.TotalPoints
		achPts = bundle.Pastoral.AchievementPoints
		violPts = bundle.Pastoral.ViolationPoints
	}

	return c.Render(http.StatusOK, "student_detail.html", map[string]any{
		"PageTitle":       "Profil 360° Siswa - " + st.Name,
		"ID":              st.ID,
		"Name":            st.Name,
		"NIS":             st.NIS,
		"NISSiswa":        st.NISN,
		"ClassName":       st.ClassName,
		"MajorName":       st.MajorName,
		"ParentPhone":     st.Phone,
		"ParentName":      st.ParentName,
		"RFID":            st.RFIDUID,
		"Photo":           st.Photo,
		"Status":          st.Status,
		"Birthday":        st.BirthDate,
		"TotalPoints":     totalPts,
		"AchievementPts":  achPts,
		"ViolationPts":    violPts,
		"AttendanceRate":  attRate,
		"WorkingDays":     workingDays,
		"PresentDays":     presentDays,
		"LateDays":        lateDays,
		"PermissionDays":  permDays,
		"SickDays":        sickDays,
		"AlphaDays":       alphaDays,
		"TotalAbsentDays": totalAbsent,
		"QRImage":         template.URL(qrImage),
		"Profile360":      bundle,
	})
}

func (h *Handler) GetBukuInduk(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	bundle, err := h.svc.GetBukuIndukBundle(c.Request().Context(), studentID, false)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal memuat Buku Induk Dapodik")
	}
	return shared.OK(c, bundle)
}

func (h *Handler) UpdateCore(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpdateCoreRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data identitas inti tidak valid")
	}
	bundle, err := h.svc.UpdateCore(c.Request().Context(), actorFromContext(c), studentID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Identitas inti siswa berhasil disimpan")
}

func (h *Handler) UpdateProfile(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req DapodikProfile
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data kependudukan tidak valid")
	}
	bundle, err := h.svc.UpdateProfile(c.Request().Context(), actorFromContext(c), studentID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Data kependudukan & alamat berhasil disimpan")
}

func (h *Handler) UpdateGuardians(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpsertGuardiansRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data orang tua/wali tidak valid")
	}
	bundle, err := h.svc.UpdateGuardians(c.Request().Context(), actorFromContext(c), studentID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Data orang tua & wali berhasil disimpan")
}

func (h *Handler) UpdateRegistration(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req StudentRegistration
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data registrasi tidak valid")
	}
	bundle, err := h.svc.UpdateRegistration(c.Request().Context(), actorFromContext(c), studentID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Data registrasi & riwayat sekolah berhasil disimpan")
}

func (h *Handler) UpsertPeriodic(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req PeriodicRecord
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data periodik tidak valid")
	}
	bundle, err := h.svc.UpsertPeriodicRecord(c.Request().Context(), actorFromContext(c), studentID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Catatan periodik siswa berhasil disimpan")
}

func (h *Handler) DeletePeriodic(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	recordID, err := strconv.Atoi(c.Param("record_id"))
	if err != nil || recordID <= 0 {
		return shared.BadRequest(c, "ID catatan periodik tidak valid")
	}
	if err := h.svc.DeletePeriodicRecord(c.Request().Context(), actorFromContext(c), studentID, recordID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return shared.NotFound(c, "Catatan periodik tidak ditemukan")
		}
		return shared.InternalError(c, "Gagal menghapus catatan periodik")
	}
	return shared.OK(c, map[string]int{"id": recordID}, "Catatan periodik dihapus")
}

func (h *Handler) UpdateWelfare(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req WelfareProgram
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data KIP/PIP tidak valid")
	}
	bundle, err := h.svc.UpdateWelfare(c.Request().Context(), actorFromContext(c), studentID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, bundle, "Data KIP/PIP & kesejahteraan berhasil disimpan")
}

func (h *Handler) ValidateStudent(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	rep, err := h.svc.ValidateStudent(c.Request().Context(), studentID)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal memvalidasi kelengkapan Dapodik")
	}
	return shared.OK(c, rep)
}

func (h *Handler) ValidateBatch(c echo.Context) error {
	classID, _ := strconv.Atoi(c.QueryParam("class_id"))
	status := c.QueryParam("status")
	res, err := h.svc.ValidateBatch(c.Request().Context(), classID, status)
	if err != nil {
		return shared.InternalError(c, "Gagal memvalidasi kelengkapan Dapodik massal")
	}
	return shared.OK(c, res)
}

func (h *Handler) ExportDapodikCSV(c echo.Context) error {
	classID, _ := strconv.Atoi(c.QueryParam("class_id"))
	status := c.QueryParam("status")
	csvBytes, err := h.svc.ExportCSV(c.Request().Context(), classID, status)
	if err != nil {
		return shared.InternalError(c, "Gagal mengekspor data Dapodik CSV")
	}
	filename := "buku_induk_dapodik_" + time.Now().Format("20060102") + ".csv"
	c.Response().Header().Set(echo.HeaderContentDisposition, `attachment; filename="`+filename+`"`)
	return c.Blob(http.StatusOK, "text/csv; charset=utf-8", csvBytes)
}

func (h *Handler) ListFeederSchools(c echo.Context) error {
	items, err := h.svc.ListFeederSchools(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat master sekolah asal")
	}
	return shared.OK(c, items)
}

func (h *Handler) CreateFeederSchool(c echo.Context) error {
	var req CreateFeederSchoolRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data sekolah asal tidak valid")
	}
	created, err := h.svc.CreateFeederSchool(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, created, "Sekolah asal berhasil ditambahkan")
}

func (h *Handler) PrintBukuInduk(c echo.Context) error {
	studentID, err := parseStudentIDParam(c)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	bundle, err := h.svc.GetBukuIndukBundle(c.Request().Context(), studentID, true)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Siswa tidak ditemukan")
	}
	if err != nil {
		return shared.InternalError(c, "Gagal menyiapkan halaman cetak Buku Induk")
	}

	var father, mother, wali *GuardianLink
	for i := range bundle.Guardians {
		g := &bundle.Guardians[i]
		switch g.Relationship {
		case "ayah_kandung", "ayah_tiri":
			if father == nil {
				father = g
			}
		case "ibu_kandung", "ibu_tiri":
			if mother == nil {
				mother = g
			}
		case "wali":
			if wali == nil {
				wali = g
			}
		}
	}

	return c.Render(http.StatusOK, "buku_induk.html", map[string]any{
		"PageTitle":     "Buku Induk Digital - " + bundle.Student.Name,
		"Bundle":        bundle,
		"Student":       bundle.Student,
		"Profile":       bundle.Profile,
		"Registration":  bundle.Registration,
		"Welfare":       bundle.Welfare,
		"SchoolProfile": bundle.SchoolProfile,
		"Father":        father,
		"Mother":        mother,
		"Wali":          wali,
		"PrintedAt":     time.Now().Format("02 January 2006"),
	})
}
