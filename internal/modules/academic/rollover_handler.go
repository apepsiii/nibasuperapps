package academic

import (
	"database/sql"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

func (h *Handler) GetRolloverPreflight(c echo.Context) error {
	year := strings.TrimSpace(c.QueryParam("source_year"))
	sem, _ := strconv.Atoi(c.QueryParam("source_semester"))
	res, err := h.svc.GetRolloverPreflight(c.Request().Context(), year, sem)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, res)
}

func (h *Handler) ExecuteRollover(c echo.Context) error {
	var req RolloverExecuteRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload rollover tidak valid")
	}
	res, err := h.svc.ExecuteRollover(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, res, "Penutupan tahun ajaran & rollover berhasil dijalankan")
}

func (h *Handler) ListRolloverLogs(c echo.Context) error {
	page := shared.ParsePageRequest(c, 20, true)
	res, err := h.svc.ListRolloverLogs(c.Request().Context(), page)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OKPaginated(c, res)
}

func (h *Handler) ListAlumni(c echo.Context) error {
	page := shared.ParsePageRequest(c, 25, true)
	gradYear, _ := strconv.Atoi(c.QueryParam("graduation_year"))
	activity := strings.TrimSpace(c.QueryParam("current_activity"))
	q := strings.TrimSpace(c.QueryParam("q"))
	res, err := h.svc.ListAlumni(c.Request().Context(), page, gradYear, activity, q)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OKPaginated(c, res)
}

func (h *Handler) UpsertAlumniProfile(c echo.Context) error {
	var req AlumniProfile
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload profil alumni tidak valid")
	}
	if err := h.svc.UpsertAlumniProfile(c.Request().Context(), actorFromContext(c), req); err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]string{"status": "saved"}, "Data tracer study alumni disimpan")
}

func (h *Handler) GetTracerStats(c echo.Context) error {
	gradYear, _ := strconv.Atoi(c.QueryParam("graduation_year"))
	stats, err := h.svc.GetTracerStats(c.Request().Context(), gradYear)
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, stats)
}

// --- Student / Alumni Self-Service Tracer Study ---

func (h *Handler) StudentGetAlumniTracer(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Forbidden(c, "Sesi siswa tidak ditemukan")
	}
	prof, isGrad, err := h.svc.GetStudentAlumniTracer(c.Request().Context(), studentID)
	if err == sql.ErrNoRows && !isGrad {
		return shared.OK(c, map[string]any{"eligible": false})
	}
	if err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]any{"eligible": isGrad, "profile": prof})
}

func (h *Handler) StudentUpdateAlumniTracer(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Forbidden(c, "Sesi siswa tidak ditemukan")
	}
	var req AlumniProfile
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload tracer study tidak valid")
	}
	if err := h.svc.StudentUpdateAlumniTracer(c.Request().Context(), studentID, req); err != nil {
		return mapServiceError(c, err)
	}
	return shared.OK(c, map[string]string{"status": "updated"}, "Tracer study alumni berhasil diperbarui")
}
