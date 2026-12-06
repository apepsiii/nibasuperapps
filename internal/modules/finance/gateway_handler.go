package finance

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/iam"
	"nibasuperapps/internal/modules/shared"
)

func (h *Handler) ListGatewayOrders(c echo.Context) error {
	cursor, _ := strconv.Atoi(c.QueryParam("cursor"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	payerID, _ := strconv.Atoi(c.QueryParam("payer_id"))
	page, err := h.svc.ListGatewayOrders(c.Request().Context(), ListGatewayOrdersFilter{
		PayerType: strings.TrimSpace(c.QueryParam("payer_type")),
		PayerID:   payerID,
		Status:    strings.TrimSpace(c.QueryParam("status")),
		Cursor:    cursor,
		Limit:     limit,
	})
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": page})
}

func (h *Handler) CreateGatewayOrder(c echo.Context) error {
	var req CreateGatewayOrderRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload checkout payment gateway tidak valid")
	}
	order, err := h.svc.CreateGatewayOrder(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": order})
}

func (h *Handler) SimulateSandboxPay(c echo.Context) error {
	orderRef := strings.TrimSpace(c.Param("order_ref"))
	res, err := h.svc.SimulateSandboxPay(c.Request().Context(), actorFromContext(c), orderRef)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": res})
}

func studentIDFromContext(c echo.Context) int {
	switch v := c.Get("student_id").(type) {
	case int:
		return v
	case int64:
		return int(v)
	case string:
		id, _ := strconv.Atoi(strings.TrimSpace(v))
		return id
	default:
		return 0
	}
}

func (h *Handler) StudentListGatewayOrders(c echo.Context) error {
	studentID := studentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	cursor, _ := strconv.Atoi(c.QueryParam("cursor"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	page, err := h.svc.ListGatewayOrders(c.Request().Context(), ListGatewayOrdersFilter{
		PayerType: "student",
		PayerID:   studentID,
		Status:    strings.TrimSpace(c.QueryParam("status")),
		Cursor:    cursor,
		Limit:     limit,
	})
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": page})
}

func (h *Handler) StudentCreateGatewayOrder(c echo.Context) error {
	studentID := studentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	var req CreateGatewayOrderRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload checkout tidak valid")
	}
	// Reject cross-student spoof attempts explicitly
	if req.PayerType != "" && req.PayerType != "student" {
		return shared.Fail(c, http.StatusForbidden, "forbidden", "Tidak diizinkan membayar tagihan pihak lain")
	}
	if req.PayerID > 0 && req.PayerID != studentID {
		return shared.Fail(c, http.StatusForbidden, "forbidden", "Tidak diizinkan membuat order untuk siswa lain")
	}
	req.PayerType = "student"
	req.PayerID = studentID

	order, err := h.svc.CreateGatewayOrder(c.Request().Context(), iam.ActorContext{
		Username:  "student:" + strconv.Itoa(studentID),
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": order})
}

func (h *Handler) PublicCreatePPDBGatewayOrder(c echo.Context) error {
	var req PublicPPDBGatewayOrderRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload pembayaran PPDB tidak valid")
	}
	order, err := h.svc.CreatePublicPPDBGatewayOrder(c.Request().Context(), iam.ActorContext{
		Username:  "ppdb:" + strings.TrimSpace(req.RegNumber),
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "data": order})
}

func (h *Handler) PublicListPPDBGatewayOrders(c echo.Context) error {
	items, err := h.svc.ListPublicPPDBGatewayOrders(c.Request().Context(), c.QueryParam("reg_number"), c.QueryParam("phone"))
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": items})
}

func (h *Handler) HandlePaymentWebhook(c echo.Context) error {
	rawBody, err := io.ReadAll(io.LimitReader(c.Request().Body, 1<<20))
	if err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Gagal membaca body webhook")
	}
	var req WebhookSettlementRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload JSON webhook tidak valid")
	}
	req.RawPayloadStr = string(rawBody)

	sigHeader := c.Request().Header.Get("X-Webhook-Signature")
	if sigHeader == "" {
		sigHeader = c.Request().Header.Get("X-Signature")
	}
	tokenHeader := c.Request().Header.Get("X-Callback-Token")
	if err := h.svc.VerifyWebhookSignature(c.Request().Context(), sigHeader, tokenHeader, rawBody, req); err != nil {
		return mapServiceError(c, err)
	}

	provider := strings.TrimSpace(c.Param("provider"))
	if provider == "" {
		provider = "webhook"
	}
	res, err := h.svc.ProcessWebhookSettlement(c.Request().Context(), iam.ActorContext{
		Username:  "pg-webhook:" + provider,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}, req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": res})
}
