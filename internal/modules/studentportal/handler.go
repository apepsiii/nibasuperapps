package studentportal

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// Handler exposes HTTP endpoints for the Student Portal v3.1 modular package.
type Handler struct {
	svc *Service
}

// NewHandler creates a studentportal HTTP handler.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{svc: NewService(db)}
}

// GetAcademicHighlights serves GET /api/student/academic-highlights.
func (h *Handler) GetAcademicHighlights(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	yearName := c.QueryParam("academic_year")
	semester, _ := strconv.Atoi(c.QueryParam("semester"))
	data, err := h.svc.GetAcademicHighlights(c.Request().Context(), studentID, yearName, semester)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": data})
}

// GetExtracurriculars serves GET /api/student/extracurriculars.
func (h *Handler) GetExtracurriculars(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	data, err := h.svc.GetExtracurriculars(c.Request().Context(), studentID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": data})
}

// EnrollExtracurricular serves POST /api/student/extracurriculars/enroll.
func (h *Handler) EnrollExtracurricular(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	var req EnrollExtracurricularRequest
	if err := c.Bind(&req); err != nil {
		return shared.Fail(c, http.StatusBadRequest, "bad_request", "Payload pendaftaran ekskul tidak valid")
	}
	enrollmentID, err := h.svc.EnrollExtracurricular(c.Request().Context(), studentID, req.ExtracurricularID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{
		"status":  "success",
		"message": "Berhasil mendaftar ekstrakurikuler",
		"data":    map[string]any{"enrollment_id": enrollmentID},
	})
}

// GetPointsV2 serves GET /api/student/points/v2.
func (h *Handler) GetPointsV2(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	data, err := h.svc.GetPointsV2(c.Request().Context(), studentID, c.QueryParam("year"))
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": data})
}

// GetProfile serves GET /api/student/profile with Dapodik 360°, guardian contacts, and KIP/PIP status.
func (h *Handler) GetProfile(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	data, err := h.svc.GetProfile360(c.Request().Context(), studentID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, data)
}

// GetMedicalSafety serves GET /api/student/medical-safety (UU PDP safe first-aid & active exemptions).
func (h *Handler) GetMedicalSafety(c echo.Context) error {
	studentID := shared.StudentIDFromContext(c)
	if studentID <= 0 {
		return shared.Fail(c, http.StatusUnauthorized, "unauthorized", "Sesi siswa tidak valid")
	}
	data, err := h.svc.GetMedicalSafety(c.Request().Context(), studentID)
	if err != nil {
		return mapServiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "success", "data": data})
}

func mapServiceError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrValidation):
		return shared.Fail(c, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, ErrForbidden):
		return shared.Fail(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ErrNotFound):
		return shared.Fail(c, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrConflict):
		return shared.Fail(c, http.StatusConflict, "conflict", err.Error())
	default:
		return shared.Fail(c, http.StatusInternalServerError, "internal_error", "Terjadi kesalahan sistem")
	}
}
