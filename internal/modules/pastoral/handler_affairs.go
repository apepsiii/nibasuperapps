package pastoral

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
	"nibasuperapps/pkg/utils"
)

// --- V2-021: Ekskul Berkuota, Kohort Khusus (Custom Registers), & Sanksi Formal ---

func (h *Handler) PastoralAffairsPage(c echo.Context) error {
	return c.Render(http.StatusOK, "pastoral_affairs.html", map[string]any{
		"PageTitle": "Ekskul Berkuota, Kohort Khusus & Sanksi Formal",
	})
}

func (h *Handler) ListExtracurricularsWithQuota(c echo.Context) error {
	ayID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	items, err := h.svc.ListExtracurricularsWithQuota(c.Request().Context(), ayID)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat daftar ekstrakurikuler")
	}
	return shared.OK(c, items)
}

func (h *Handler) UpdateExtracurricularQuota(c echo.Context) error {
	ekskulID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpdateExtracurricularQuotaRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data ekstrakurikuler tidak valid")
	}
	if err := h.svc.UpdateExtracurricularQuota(c.Request().Context(), actorFromContext(c), ekskulID, req); err != nil {
		return mapServiceError(c, err, "Gagal memperbarui kuota ekstrakurikuler")
	}
	return shared.OK(c, map[string]any{"id": ekskulID}, "Kuota ekstrakurikuler diperbarui")
}

func (h *Handler) ListExtracurricularEnrollments(c echo.Context) error {
	ekskulID, _ := strconv.Atoi(c.QueryParam("extracurricular_id"))
	studentID, _ := strconv.Atoi(c.QueryParam("student_id"))
	ayID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	status := strings.TrimSpace(c.QueryParam("status"))
	pageReq := shared.ParsePageRequest(c, 50, true)

	page, err := h.svc.ListExtracurricularEnrollments(c.Request().Context(), ekskulID, studentID, ayID, status, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat pendaftaran ekstrakurikuler")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) EnrollExtracurricular(c echo.Context) error {
	var req EnrollExtracurricularRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format pendaftaran ekskul tidak valid")
	}
	res, err := h.svc.EnrollExtracurricular(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err, "Gagal mendaftarkan siswa ke ekstrakurikuler")
	}
	return shared.Created(c, res, "Siswa berhasil didaftarkan ke ekstrakurikuler")
}

func (h *Handler) WithdrawExtracurricular(c echo.Context) error {
	enrollmentID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	if err := h.svc.WithdrawExtracurricular(c.Request().Context(), actorFromContext(c), enrollmentID); err != nil {
		return mapServiceError(c, err, "Gagal mengundurkan siswa dari ekstrakurikuler")
	}
	return shared.OK(c, map[string]any{"id": enrollmentID, "status": "withdrawn"}, "Status kepesertaan ekskul diperbarui")
}

func (h *Handler) ListExtracurricularAttendances(c echo.Context) error {
	ekskulID, _ := strconv.Atoi(c.QueryParam("extracurricular_id"))
	sessionDate := strings.TrimSpace(c.QueryParam("session_date"))
	startDate := strings.TrimSpace(c.QueryParam("start_date"))
	endDate := strings.TrimSpace(c.QueryParam("end_date"))
	pageReq := shared.ParsePageRequest(c, 50, true)

	page, err := h.svc.ListExtracurricularAttendances(c.Request().Context(), ekskulID, sessionDate, startDate, endDate, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat presensi ekstrakurikuler")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) SaveExtracurricularAttendance(c echo.Context) error {
	var req SaveExtracurricularAttendanceRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format presensi ekstrakurikuler tidak valid")
	}
	count, err := h.svc.SaveExtracurricularAttendance(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err, "Gagal menyimpan presensi ekstrakurikuler")
	}
	return shared.OK(c, map[string]any{"saved_count": count}, "Presensi ekstrakurikuler disimpan")
}

// --- Custom Registers ---

func (h *Handler) ListCustomRegisters(c echo.Context) error {
	ayID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	items, err := h.svc.ListCustomRegisters(c.Request().Context(), ayID)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat daftar kohort khusus")
	}
	return shared.OK(c, items)
}

func (h *Handler) CreateCustomRegister(c echo.Context) error {
	var req SaveCustomRegisterRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format kohort tidak valid")
	}
	id, err := h.svc.SaveCustomRegister(c.Request().Context(), actorFromContext(c), 0, req)
	if err != nil {
		return mapServiceError(c, err, "Gagal membuat kohort khusus")
	}
	return shared.Created(c, map[string]any{"id": id}, "Kohort khusus dibuat")
}

func (h *Handler) UpdateCustomRegister(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req SaveCustomRegisterRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format kohort tidak valid")
	}
	if _, err := h.svc.SaveCustomRegister(c.Request().Context(), actorFromContext(c), id, req); err != nil {
		return mapServiceError(c, err, "Gagal memperbarui kohort khusus")
	}
	return shared.OK(c, map[string]any{"id": id}, "Kohort khusus diperbarui")
}

func (h *Handler) ListCustomRegisterMembers(c echo.Context) error {
	regID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	ayID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	items, err := h.svc.ListCustomRegisterMembers(c.Request().Context(), regID, ayID)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat anggota kohort")
	}
	return shared.OK(c, items)
}

func (h *Handler) AddCustomRegisterMember(c echo.Context) error {
	regID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req AddRegisterMemberRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format anggota kohort tidak valid")
	}
	if err := h.svc.AddCustomRegisterMember(c.Request().Context(), actorFromContext(c), regID, req); err != nil {
		return mapServiceError(c, err, "Gagal menambahkan anggota ke kohort")
	}
	return shared.Created(c, map[string]any{"register_id": regID, "student_id": req.StudentID}, "Siswa ditambahkan ke kohort")
}

func (h *Handler) RemoveCustomRegisterMember(c echo.Context) error {
	regID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	studentID, err := parsePositiveID(c, "student_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	ayID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	if err := h.svc.RemoveCustomRegisterMember(c.Request().Context(), actorFromContext(c), regID, studentID, ayID); err != nil {
		return mapServiceError(c, err, "Gagal menghapus anggota kohort")
	}
	return shared.OK(c, map[string]any{"register_id": regID, "student_id": studentID}, "Siswa dikeluarkan dari kohort")
}

// --- Disciplinary Actions ---

func (h *Handler) ListDisciplinaryActions(c echo.Context) error {
	studentID, _ := strconv.Atoi(c.QueryParam("student_id"))
	actionType := strings.TrimSpace(c.QueryParam("action_type"))
	startDate := strings.TrimSpace(c.QueryParam("start_date"))
	endDate := strings.TrimSpace(c.QueryParam("end_date"))
	pageReq := shared.ParsePageRequest(c, 30, true)

	page, err := h.svc.ListDisciplinaryActions(c.Request().Context(), studentID, actionType, startDate, endDate, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat data sanksi formal")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) CreateDisciplinaryAction(c echo.Context) error {
	var req CreateDisciplinaryActionRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format sanksi formal tidak valid")
	}
	item, err := h.svc.CreateDisciplinaryAction(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err, "Gagal menyimpan sanksi formal")
	}
	return shared.Created(c, item, "Sanksi formal berhasil dicatat")
}

func (h *Handler) AcknowledgeDisciplinaryAction(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var body struct {
		ParentAcknowledged bool `json:"parent_acknowledged"`
	}
	if err := c.Bind(&body); err != nil {
		return shared.BadRequest(c, "Format konfirmasi tidak valid")
	}
	if err := h.svc.AcknowledgeDisciplinaryAction(c.Request().Context(), actorFromContext(c), id, body.ParentAcknowledged); err != nil {
		return mapServiceError(c, err, "Gagal memperbarui konfirmasi orang tua")
	}
	return shared.OK(c, map[string]any{"id": id, "parent_acknowledged": body.ParentAcknowledged}, "Konfirmasi orang tua diperbarui")
}

func (h *Handler) UpdateDisciplinaryAction(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req CreateDisciplinaryActionRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format sanksi formal tidak valid")
	}
	item, err := h.svc.UpdateDisciplinaryAction(c.Request().Context(), actorFromContext(c), id, req)
	if err != nil {
		return mapServiceError(c, err, "Gagal memperbarui sanksi formal")
	}
	return shared.OK(c, item, "Sanksi formal diperbarui")
}

func (h *Handler) DeleteDisciplinaryAction(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	if err := h.svc.DeleteDisciplinaryAction(c.Request().Context(), actorFromContext(c), id); err != nil {
		return mapServiceError(c, err, "Gagal menghapus sanksi formal")
	}
	return shared.OK(c, map[string]any{"id": id}, "Sanksi formal dihapus")
}

func (h *Handler) UploadDisciplinaryFile(c echo.Context) error {
	fh, err := c.FormFile("file")
	if err != nil {
		return shared.BadRequest(c, "File wajib dipilih")
	}
	if fh.Size > 10*1024*1024 {
		return shared.BadRequest(c, "Ukuran file maksimal 10MB")
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	switch ext {
	case ".pdf", ".jpg", ".jpeg", ".png", ".webp", ".doc", ".docx":
	default:
		return shared.BadRequest(c, "Format file harus PDF, JPG, PNG, WEBP, atau DOC/DOCX")
	}
	src, err := fh.Open()
	if err != nil {
		return shared.BadRequest(c, "Gagal membaca file upload")
	}
	defer src.Close()
	validated, contentType, err := utils.ValidateDocumentFile(src, fh.Filename, fh.Size, 10*1024*1024)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	kind := strings.ToLower(strings.TrimSpace(c.FormValue("kind")))
	if kind != "evidence" {
		kind = "document"
	}
	key := fmt.Sprintf("disciplinary/%s_%d%s", kind, time.Now().UnixNano(), ext)
	url, err := service.NewStorageService(h.svc.db).UploadFile(c.Request().Context(), key, validated, contentType)
	if err != nil {
		return shared.BadRequest(c, "Gagal mengunggah file: "+err.Error())
	}
	return shared.OK(c, map[string]any{"url": url, "key": key}, "File berhasil diunggah")
}
