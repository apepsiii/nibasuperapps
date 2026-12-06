package finance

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

type Handler struct {
	svc *Service
}

func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		svc: NewService(db),
	}
}

func (h *Handler) Service() *Service {
	return h.svc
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

func mapServiceError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrValidation):
		return shared.Fail(c, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, ErrUnauthorized):
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, ErrForbidden):
		return shared.Fail(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ErrNotFound):
		return shared.Fail(c, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrConflict):
		return shared.Fail(c, http.StatusConflict, "conflict", err.Error())
	default:
		return shared.Fail(c, http.StatusInternalServerError, "internal_error", err.Error())
	}
}

func (h *Handler) ListCOA(c echo.Context) error {
	activeOnly := strings.TrimSpace(c.QueryParam("active_only")) == "1"
	items, err := h.svc.ListCOA(c.Request().Context(), activeOnly)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": items})
}

func (h *Handler) UpsertCOA(c echo.Context) error {
	var req UpsertCOARequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload COA tidak valid")
	}
	item, err := h.svc.UpsertCOA(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": item})
}

func (h *Handler) DeleteCOA(c echo.Context) error {
	code := strings.TrimSpace(c.Param("code"))
	if err := h.svc.DeleteCOA(c.Request().Context(), actorFromContext(c), code); err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}

func (h *Handler) ListBudgets(c echo.Context) error {
	ayID, _ := strconv.Atoi(c.QueryParam("academic_year_id"))
	dept := strings.TrimSpace(c.QueryParam("department"))
	items, err := h.svc.ListBudgets(c.Request().Context(), ayID, dept)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": items})
}

func (h *Handler) CreateBudget(c echo.Context) error {
	var req SaveBudgetRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload RAB tidak valid")
	}
	id, err := h.svc.CreateBudget(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"status": "success", "id": id})
}

func (h *Handler) UpdateBudget(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	var req SaveBudgetRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload RAB tidak valid")
	}
	if err := h.svc.UpdateBudget(c.Request().Context(), actorFromContext(c), id, req); err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}

func (h *Handler) ApproveBudget(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.svc.ApproveBudget(c.Request().Context(), actorFromContext(c), id); err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}

func (h *Handler) DeleteBudget(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.svc.DeleteBudget(c.Request().Context(), actorFromContext(c), id); err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success"})
}
