package admissions

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
	"nibasuperapps/internal/service"
)

// Handler exposes HTTP endpoints for PPDB Pipeline, Major Quotas, Documents, Auto-Billing, and Student Conversion.
type Handler struct {
	svc *Service
}

// NewHandler builds an Admissions HTTP handler.
func NewHandler(db *sql.DB, storage *service.StorageService) *Handler {
	return &Handler{
		svc: NewService(db, storage),
	}
}

func actorFromContext(c echo.Context) iam.ActorContext {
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

func parsePositiveID(c echo.Context, param string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(c.Param(param)))
	if err != nil || v <= 0 {
		return 0, errors.New("ID tidak valid")
	}
	return v, nil
}

func mapServiceError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrValidation):
		return shared.Fail(c, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, ErrNotFound):
		return shared.Fail(c, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrConflict):
		return shared.Fail(c, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, ErrForbidden):
		return shared.Fail(c, http.StatusForbidden, "forbidden", err.Error())
	default:
		return shared.InternalError(c, err.Error())
	}
}

// --- ADMIN ENDPOINTS ---

func (h *Handler) GetOverview(c echo.Context) error {
	periodID, _ := strconv.Atoi(c.QueryParam("period_id"))
	ov, err := h.svc.GetOverview(c.Request().Context(), periodID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": ov})
}

func (h *Handler) ListReferences(c echo.Context) error {
	refs, err := h.svc.ListReferenceOptions(c.Request().Context())
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": refs})
}

func (h *Handler) ListQuotas(c echo.Context) error {
	periodID, _ := strconv.Atoi(c.QueryParam("period_id"))
	items, err := h.svc.ListQuotas(c.Request().Context(), periodID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": items})
}

func (h *Handler) UpsertQuota(c echo.Context) error {
	var req UpsertQuotaRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload kuota PPDB tidak valid")
	}
	item, err := h.svc.UpsertQuota(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": item})
}

func (h *Handler) ListApplicants(c echo.Context) error {
	periodID, _ := strconv.Atoi(c.QueryParam("period_id"))
	majorID, _ := strconv.Atoi(c.QueryParam("major_id"))
	waveNum, _ := strconv.Atoi(c.QueryParam("wave_number"))
	stage := strings.TrimSpace(c.QueryParam("stage"))
	q := strings.TrimSpace(c.QueryParam("q"))
	pageReq := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)

	page, err := h.svc.ListApplicants(c.Request().Context(), periodID, majorID, waveNum, stage, q, pageReq)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"status":      "success",
		"data":        page.Items,
		"next_cursor": page.NextCursor,
		"has_more":    page.HasMore,
		"limit":       page.Limit,
	})
}

func (h *Handler) GetApplicantDetail(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	detail, err := h.svc.GetApplicantDetail(c.Request().Context(), id)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": detail})
}

func (h *Handler) AdvanceStage(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req AdvanceStageRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload tahap PPDB tidak valid")
	}
	detail, err := h.svc.AdvanceStage(c.Request().Context(), actorFromContext(c), id, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": detail})
}

func (h *Handler) GenerateApplicantInvoice(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req GenerateInvoiceRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload tagihan PPDB tidak valid")
	}
	inv, err := h.svc.GenerateApplicantInvoice(c.Request().Context(), actorFromContext(c), id, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": inv})
}

func (h *Handler) AdminUploadDocument(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	docType := c.FormValue("doc_type")
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return shared.BadRequest(c, "File dokumen wajib diunggah")
	}
	if fh.Size > MaxPPDBDocBytes {
		return shared.BadRequest(c, "Ukuran berkas maksimal 5 MB")
	}
	src, err := fh.Open()
	if err != nil {
		return shared.InternalError(c, "Gagal membaca berkas unggahan")
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, MaxPPDBDocBytes+1))
	if err != nil {
		return shared.InternalError(c, "Gagal membaca isi berkas")
	}
	doc, err := h.svc.AdminUploadDocument(c.Request().Context(), actorFromContext(c), id, docType, fh.Filename, data)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": doc})
}

func (h *Handler) VerifyDocument(c echo.Context) error {
	docID, err := parsePositiveID(c, "doc_id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req VerifyDocumentRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload verifikasi dokumen tidak valid")
	}
	doc, err := h.svc.VerifyDocument(c.Request().Context(), actorFromContext(c), docID, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": doc})
}

func (h *Handler) ConvertApplicant(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	var req ConvertApplicantRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Payload konversi siswa tidak valid")
	}
	studentID, err := h.svc.ConvertApplicantTx(c.Request().Context(), actorFromContext(c), id, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"status":     "success",
		"student_id": studentID,
		"message":    "Pendaftar berhasil dikonversi ke Buku Induk Dapodik & siswa aktif",
	})
}

func (h *Handler) RenderOfferLetter(c echo.Context) error {
	id, err := parsePositiveID(c, "id")
	if err != nil {
		return c.String(http.StatusBadRequest, "ID pendaftar tidak valid")
	}
	data, err := h.svc.GetOfferLetterViewData(c.Request().Context(), id)
	if err != nil {
		return c.String(http.StatusBadRequest, err.Error())
	}
	return c.Render(http.StatusOK, "offer_letter.html", data)
}

// --- PUBLIC ENDPOINTS ---

func (h *Handler) PublicListOptions(c echo.Context) error {
	opts, err := h.svc.PublicListOptions(c.Request().Context())
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": opts})
}

func (h *Handler) PublicRegister(c echo.Context) error {
	var req PublicRegisterRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format pendaftaran PPDB tidak valid")
	}
	app, err := h.svc.SubmitPublicRegistration(c.Request().Context(), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{
		"status":     "success",
		"id":         app.ID,
		"reg_number": app.RegNumber,
		"stage":      app.Stage,
		"data":       app,
		"message":    "Pendaftaran PPDB berhasil dikirim",
	})
}

func (h *Handler) PublicCheckStatus(c echo.Context) error {
	reg := strings.TrimSpace(c.QueryParam("reg_number"))
	res, err := h.svc.PublicCheckStatus(c.Request().Context(), reg)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": res})
}

func (h *Handler) PublicUploadDocument(c echo.Context) error {
	reg := strings.TrimSpace(c.FormValue("reg_number"))
	phone := strings.TrimSpace(c.FormValue("phone"))
	docType := strings.TrimSpace(c.FormValue("doc_type"))
	if reg == "" || phone == "" {
		return shared.BadRequest(c, "reg_number dan phone wajib diisi untuk verifikasi pemilik pendaftaran")
	}
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return shared.BadRequest(c, "File dokumen wajib diunggah")
	}
	if fh.Size > MaxPPDBDocBytes {
		return shared.BadRequest(c, "Ukuran berkas maksimal 5 MB")
	}
	src, err := fh.Open()
	if err != nil {
		return shared.InternalError(c, "Gagal membaca berkas")
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, MaxPPDBDocBytes+1))
	if err != nil {
		return shared.InternalError(c, "Gagal membaca isi berkas")
	}
	doc, err := h.svc.PublicUploadDocument(c.Request().Context(), reg, phone, docType, fh.Filename, data)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": doc})
}
