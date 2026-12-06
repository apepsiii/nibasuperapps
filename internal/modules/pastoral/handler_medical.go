package pastoral

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// --- V2-020: Medical Centre (UKS) & Activity Exemptions (PJOK/Bengkel) ---

func (h *Handler) MedicalPage(c echo.Context) error {
	return c.Render(http.StatusOK, "medical.html", map[string]any{
		"PageTitle": "Medical Centre (UKS) & Dispensasi Fisik",
	})
}

func (h *Handler) ListMedicalProfiles(c echo.Context) error {
	search := strings.TrimSpace(c.QueryParam("q"))
	pageReq := shared.ParsePageRequest(c, 50, false)
	page, err := h.svc.ListMedicalProfiles(c.Request().Context(), actorFromContext(c), search, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat profil medis siswa")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) GetMedicalProfile(c echo.Context) error {
	studentID, err := parsePositiveID(c, "student_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	prof, err := h.svc.GetMedicalProfile(c.Request().Context(), actorFromContext(c), studentID)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat profil medis siswa")
	}
	return shared.OK(c, prof)
}

func (h *Handler) UpsertMedicalProfile(c echo.Context) error {
	studentID, err := parsePositiveID(c, "student_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpsertMedicalProfileRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format profil medis tidak valid")
	}
	prof, err := h.svc.UpsertMedicalProfile(c.Request().Context(), actorFromContext(c), studentID, req)
	if err != nil {
		return mapServiceError(c, err, "Gagal menyimpan profil medis")
	}
	return shared.OK(c, prof, "Profil medis UKS disimpan")
}

func (h *Handler) ListUKSVisits(c echo.Context) error {
	studentID, _ := strconv.Atoi(c.QueryParam("student_id"))
	startDate := strings.TrimSpace(c.QueryParam("start_date"))
	endDate := strings.TrimSpace(c.QueryParam("end_date"))
	outcome := strings.TrimSpace(c.QueryParam("outcome"))
	pageReq := shared.ParsePageRequest(c, 30, true)

	page, err := h.svc.ListUKSVisits(c.Request().Context(), actorFromContext(c), studentID, startDate, endDate, outcome, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat log kunjungan UKS")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) CreateUKSVisit(c echo.Context) error {
	var req CreateUKSVisitRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format kunjungan UKS tidak valid")
	}
	visit, err := h.svc.CreateUKSVisit(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err, "Gagal mencatat kunjungan UKS")
	}
	return shared.Created(c, visit, "Kunjungan UKS berhasil dicatat")
}

func (h *Handler) ListActivityExemptions(c echo.Context) error {
	studentID, _ := strconv.Atoi(c.QueryParam("student_id"))
	scope := strings.TrimSpace(c.QueryParam("scope"))
	activeOnly := c.QueryParam("active_only") == "1" || strings.EqualFold(c.QueryParam("active_only"), "true")
	activeOn := strings.TrimSpace(c.QueryParam("active_on"))
	pageReq := shared.ParsePageRequest(c, 30, true)

	page, err := h.svc.ListActivityExemptions(c.Request().Context(), studentID, scope, activeOnly, activeOn, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat daftar dispensasi fisik")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) CreateActivityExemption(c echo.Context) error {
	var req CreateExemptionRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format dispensasi tidak valid")
	}
	ex, err := h.svc.CreateActivityExemption(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err, "Gagal membuat dispensasi fisik")
	}
	return shared.Created(c, ex, "Dispensasi fisik berhasil diterbitkan")
}

func (h *Handler) ToggleActivityExemption(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var body struct {
		IsActive bool `json:"is_active"`
	}
	if err := c.Bind(&body); err != nil {
		return shared.BadRequest(c, "Format pembaruan status tidak valid")
	}
	if err := h.svc.ToggleActivityExemption(c.Request().Context(), actorFromContext(c), id, body.IsActive); err != nil {
		return mapServiceError(c, err, "Gagal memperbarui status dispensasi")
	}
	return shared.OK(c, map[string]any{"id": id, "is_active": body.IsActive}, "Status dispensasi diperbarui")
}
