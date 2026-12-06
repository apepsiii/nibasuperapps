package pastoral

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// --- V2-022: Modul Tahfidz & Mutabaah Yaumiyah (Admin, Guru Pembimbing, Portal Siswa) ---

func (h *Handler) TahfidzPage(c echo.Context) error {
	return c.Render(http.StatusOK, "tahfidz.html", map[string]any{
		"PageTitle": "Tahfidz Al-Qur'an & Mutabaah Yaumiyah",
	})
}

func (h *Handler) ListTahfidzLogs(c echo.Context) error {
	studentID, _ := strconv.Atoi(c.QueryParam("student_id"))
	subType := strings.TrimSpace(c.QueryParam("submission_type"))
	startDate := strings.TrimSpace(c.QueryParam("start_date"))
	endDate := strings.TrimSpace(c.QueryParam("end_date"))
	pageReq := shared.ParsePageRequest(c, 40, true)

	page, err := h.svc.ListTahfidzLogs(c.Request().Context(), studentID, subType, startDate, endDate, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat log tahfidz & mutabaah")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) CreateTahfidzLog(c echo.Context) error {
	var req CreateTahfidzLogRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format setoran tahfidz tidak valid")
	}
	item, err := h.svc.CreateTahfidzLog(c.Request().Context(), actorFromContext(c), "user", req)
	if err != nil {
		return mapServiceError(c, err, "Gagal menyimpan setoran tahfidz")
	}
	return shared.Created(c, item, "Setoran tahfidz & mutabaah berhasil dicatat")
}

func (h *Handler) DeleteTahfidzLog(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	if err := h.svc.DeleteTahfidzLog(c.Request().Context(), actorFromContext(c), "user", id); err != nil {
		return mapServiceError(c, err, "Gagal menghapus log tahfidz")
	}
	return shared.OK(c, map[string]any{"id": id}, "Log tahfidz dihapus")
}

func (h *Handler) GetStudentTahfidzSummary(c echo.Context) error {
	studentID, err := parsePositiveID(c, "student_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	sum, err := h.svc.GetStudentTahfidzSummary(c.Request().Context(), studentID)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat rekap tahfidz siswa")
	}
	return shared.OK(c, sum)
}

// --- Teacher Portal Tahfidz Endpoints (/api/guru/tahfidz) ---

func (h *Handler) TeacherCreateTahfidzLog(c echo.Context) error {
	var req CreateTahfidzLogRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format setoran tahfidz tidak valid")
	}
	actor := teacherActorFromContext(c)
	if actor.UserID > 0 {
		tid := actor.UserID
		req.MentorStaffID = &tid
	}
	item, err := h.svc.CreateTahfidzLog(c.Request().Context(), actor, "teacher", req)
	if err != nil {
		return mapServiceError(c, err, "Gagal menyimpan setoran tahfidz")
	}
	return shared.Created(c, item, "Setoran tahfidz dicatat oleh pembimbing")
}

func (h *Handler) TeacherDeleteTahfidzLog(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	if err := h.svc.DeleteTahfidzLog(c.Request().Context(), teacherActorFromContext(c), "teacher", id); err != nil {
		return mapServiceError(c, err, "Gagal menghapus catatan tahfidz")
	}
	return shared.OK(c, map[string]any{"id": id}, "Catatan tahfidz dihapus")
}

// --- Student Portal Tahfidz Endpoint (/api/student/tahfidz) ---

func (h *Handler) StudentGetMyTahfidz(c echo.Context) error {
	var sid int
	switch v := c.Get("student_id").(type) {
	case int:
		sid = v
	case string:
		sid, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if sid <= 0 {
		return shared.Forbidden(c, "Sesi siswa tidak valid")
	}
	sum, err := h.svc.GetStudentTahfidzSummary(c.Request().Context(), sid)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat progres tahfidz siswa")
	}
	return shared.OK(c, sum)
}
