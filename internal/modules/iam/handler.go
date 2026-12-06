package iam

import (
	"database/sql"
	"errors"
	"strconv"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// Handler exposes HTTP endpoints for IAM management, audit log, and school profile.
type Handler struct {
	svc *Service
}

// NewHandler constructs an IAM HTTP handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		svc: NewService(db),
	}
}

func actorFromContext(c echo.Context) ActorContext {
	uid, _ := c.Get("user_id").(int)
	uname, _ := c.Get("user").(string)
	fullName, _ := c.Get("full_name").(string)
	return ActorContext{
		UserID:    uid,
		Username:  uname,
		FullName:  fullName,
		IPAddress: c.RealIP(),
		UserAgent: c.Request().UserAgent(),
	}
}

func (h *Handler) GetCurrentUserIAM(c echo.Context) error {
	actor := actorFromContext(c)
	primaryRole, _ := c.Get("role").(string)
	roles, _ := c.Get("roles").([]string)
	dto, err := h.svc.GetCurrentUserIAM(c.Request().Context(), actor, primaryRole, roles)
	if err != nil {
		return shared.InternalError(c, "Gagal memuat profil hak akses")
	}
	return shared.OK(c, dto)
}

func (h *Handler) ListUsers(c echo.Context) error {
	users, err := h.svc.ListUsers(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat daftar pengguna")
	}
	return shared.OK(c, users)
}

func (h *Handler) ListStaffOptions(c echo.Context) error {
	options, err := h.svc.ListStaffOptions(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat daftar staf")
	}
	return shared.OK(c, options)
}

func (h *Handler) CreateUser(c echo.Context) error {
	var req CreateUserRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data pengguna tidak valid")
	}
	created, err := h.svc.CreateUser(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.Created(c, created, "Pengguna berhasil dibuat")
}

func (h *Handler) UpdateUser(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		return shared.BadRequest(c, "ID pengguna tidak valid")
	}
	var req UpdateUserRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data pembaruan tidak valid")
	}
	updated, err := h.svc.UpdateUser(c.Request().Context(), actorFromContext(c), id, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Pengguna tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, updated, "Pengguna berhasil diperbarui")
}

func (h *Handler) DeleteUser(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		return shared.BadRequest(c, "ID pengguna tidak valid")
	}
	err = h.svc.DeleteUser(c.Request().Context(), actorFromContext(c), id)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Pengguna tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, map[string]int{"id": id}, "Pengguna berhasil dihapus")
}

func (h *Handler) ListRolesAndPermissions(c echo.Context) error {
	bundle, err := h.svc.ListRolesAndPermissions(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat daftar role & permission")
	}
	return shared.OK(c, bundle)
}

func (h *Handler) UpdateRolePermissions(c echo.Context) error {
	roleID, err := strconv.Atoi(c.Param("id"))
	if err != nil || roleID <= 0 {
		return shared.BadRequest(c, "ID role tidak valid")
	}
	var req UpdateRolePermissionsRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data hak akses tidak valid")
	}
	updated, err := h.svc.UpdateRolePermissions(c.Request().Context(), actorFromContext(c), roleID, req)
	if errors.Is(err, ErrNotFound) {
		return shared.NotFound(c, "Role tidak ditemukan")
	}
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, updated, "Matriks hak akses role diperbarui")
}

func (h *Handler) ListAuditLogs(c echo.Context) error {
	page := shared.ParsePageRequest(c, shared.DefaultPageLimit, true)
	moduleFilter := c.QueryParam("module")
	actionFilter := c.QueryParam("action")
	res, err := h.svc.ListAuditLogs(c.Request().Context(), page, moduleFilter, actionFilter)
	if err != nil {
		return shared.InternalError(c, "Gagal memuat log audit")
	}
	return shared.OKPaginated(c, res)
}

func (h *Handler) GetSchoolProfile(c echo.Context) error {
	profile, err := h.svc.GetSchoolProfile(c.Request().Context())
	if err != nil {
		return shared.InternalError(c, "Gagal memuat identitas resmi sekolah")
	}
	return shared.OK(c, profile)
}

func (h *Handler) UpdateSchoolProfile(c echo.Context) error {
	var req UpdateSchoolProfileRequest
	if err := c.Bind(&req); err != nil {
		return shared.BadRequest(c, "Format data profil sekolah tidak valid")
	}
	saved, err := h.svc.UpdateSchoolProfile(c.Request().Context(), actorFromContext(c), req)
	if err != nil {
		return shared.BadRequest(c, err.Error())
	}
	return shared.OK(c, saved, "Identitas resmi sekolah berhasil diperbarui")
}
