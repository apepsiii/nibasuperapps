package pastoral

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

// Handler exposes HTTP endpoints for Epic 5 Domain D:
// Wellbeing 3-Tier, Medical/UKS & Exemptions, Ekskul berkuota, Custom Registers, Disciplinary, and Tahfidz.
type Handler struct {
	svc *Service
}

// NewHandler constructs a pastoral Handler backed by the default AES-256-GCM Tier 3 cipher.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{svc: NewService(db)}
}

// NewHandlerWithService constructs a pastoral Handler with a provided Service (useful for tests).
func NewHandlerWithService(svc *Service) *Handler {
	return &Handler{svc: svc}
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

func teacherActorFromContext(c echo.Context) iam.ActorContext {
	tid, _ := c.Get("teacher_id").(int)
	tname, _ := c.Get("teacher_name").(string)
	tnip, _ := c.Get("teacher_nip").(string)
	return iam.ActorContext{
		UserID:    tid,
		Username:  tnip,
		FullName:  tname,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

func parsePositiveID(c echo.Context, param string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(c.Param(param)))
	if err != nil || v <= 0 {
		return 0, errors.New("ID tidak valid")
	}
	return v, nil
}

func mapServiceError(c echo.Context, err error, fallbackMsg string) error {
	switch {
	case errors.Is(err, ErrForbidden):
		return shared.Forbidden(c, err.Error())
	case errors.Is(err, ErrNotFound):
		return shared.NotFound(c, err.Error())
	case errors.Is(err, ErrValidation):
		return shared.BadRequest(c, err.Error())
	case errors.Is(err, ErrQuotaFull), errors.Is(err, ErrConflict):
		return shared.Conflict(c, err.Error())
	case errors.Is(err, ErrEncryptionFailure):
		return shared.Fail(c, http.StatusInternalServerError, "ENCRYPTION_ERROR", err.Error())
	default:
		return shared.InternalError(c, fallbackMsg)
	}
}

// --- Shared Picker Options ---

func (h *Handler) ListStudentOptions(c echo.Context) error {
	q := strings.TrimSpace(c.QueryParam("q"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	items, err := h.svc.ListStudentOptions(c.Request().Context(), q, limit)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat daftar siswa")
	}
	return shared.OK(c, items)
}

func (h *Handler) ListWellbeingUserOptions(c echo.Context) error {
	items, err := h.svc.ListWellbeingUserOptions(c.Request().Context())
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat daftar konselor/petugas Wellbeing")
	}
	return shared.OK(c, items)
}

// --- V2-019: Wellbeing Manager (BK 3-Tier + Enkripsi Tier 3 + ACL + Read Audit) ---

func (h *Handler) WellbeingPage(c echo.Context) error {
	return c.Render(http.StatusOK, "wellbeing.html", map[string]any{
		"PageTitle": "Wellbeing & Konseling BK (3-Tier)",
	})
}

func (h *Handler) ListWellbeingCases(c echo.Context) error {
	studentID, _ := strconv.Atoi(c.QueryParam("student_id"))
	tierFilter, _ := strconv.Atoi(c.QueryParam("tier"))
	statusFilter := strings.TrimSpace(c.QueryParam("status"))
	pageReq := shared.ParsePageRequest(c, 30, true)

	page, err := h.svc.ListWellbeingCases(c.Request().Context(), actorFromContext(c), studentID, tierFilter, statusFilter, pageReq)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat daftar kasus Wellbeing")
	}
	return shared.OKPaginated(c, page)
}

func (h *Handler) GetWellbeingCaseDetail(c echo.Context) error {
	caseID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	detail, err := h.svc.GetWellbeingCaseDetail(c.Request().Context(), actorFromContext(c), caseID)
	if err != nil {
		return mapServiceError(c, err, "Gagal memuat detail kasus Wellbeing")
	}
	return shared.OK(c, detail)
}

func (h *Handler) CreateWellbeingCase(c echo.Context) error {
	var req CreateWellbeingCaseRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data kasus Wellbeing tidak valid")
	}
	detail, err := h.svc.CreateWellbeingCase(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err, "Gagal membuka kasus Wellbeing")
	}
	return shared.Created(c, detail, "Kasus Wellbeing berhasil dibuka")
}

func (h *Handler) UpdateWellbeingCase(c echo.Context) error {
	caseID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req UpdateWellbeingCaseRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format pembaruan kasus tidak valid")
	}
	updated, err := h.svc.UpdateWellbeingCase(c.Request().Context(), actorFromContext(c), caseID, req)
	if err != nil {
		return mapServiceError(c, err, "Gagal memperbarui kasus Wellbeing")
	}
	return shared.OK(c, updated, "Kasus Wellbeing diperbarui")
}

func (h *Handler) AddWellbeingNote(c echo.Context) error {
	caseID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req AddWellbeingNoteRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format catatan konseling tidak valid")
	}
	note, err := h.svc.AddWellbeingNote(c.Request().Context(), actorFromContext(c), caseID, req)
	if err != nil {
		return mapServiceError(c, err, "Gagal menyimpan catatan konseling")
	}
	return shared.Created(c, note, "Catatan konseling disimpan")
}

func (h *Handler) GrantWellbeingCaseACL(c echo.Context) error {
	caseID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req GrantWellbeingACLRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format permintaan ACL tidak valid")
	}
	acl, err := h.svc.GrantWellbeingCaseACL(c.Request().Context(), actorFromContext(c), caseID, req)
	if err != nil {
		return mapServiceError(c, err, "Gagal memperbarui ACL kasus")
	}
	return shared.OK(c, acl, "Akses ACL kasus berhasil diberikan")
}

func (h *Handler) RevokeWellbeingCaseACL(c echo.Context) error {
	caseID, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	targetUID, err := parsePositiveID(c, "user_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	acl, err := h.svc.RevokeWellbeingCaseACL(c.Request().Context(), actorFromContext(c), caseID, targetUID)
	if err != nil {
		return mapServiceError(c, err, "Gagal mencabut ACL kasus")
	}
	return shared.OK(c, acl, "Akses ACL kasus dicabut")
}
