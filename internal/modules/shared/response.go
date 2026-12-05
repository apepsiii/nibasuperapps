package shared

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

// APIError provides a structured machine- and human-readable error payload.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

// APIResponse is the standard JSON response envelope for v2 modular endpoints.
type APIResponse[T any] struct {
	Success bool      `json:"success"`
	Message string    `json:"message,omitempty"`
	Data    T         `json:"data,omitempty"`
	Meta    any       `json:"meta,omitempty"`
	Error   *APIError `json:"error,omitempty"`
}

// PageMeta summarizes cursor pagination metadata alongside APIResponse.Data.
type PageMeta struct {
	NextCursor *int64 `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
	Limit      int    `json:"limit"`
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// OK sends a 200 JSON envelope wrapping data.
func OK[T any](c echo.Context, data T, message ...string) error {
	return c.JSON(http.StatusOK, APIResponse[T]{
		Success: true,
		Message: firstNonEmpty(message...),
		Data:    data,
	})
}

// OKWithMeta sends a 200 JSON envelope wrapping data and supplementary meta.
func OKWithMeta[T any](c echo.Context, data T, meta any, message ...string) error {
	return c.JSON(http.StatusOK, APIResponse[T]{
		Success: true,
		Message: firstNonEmpty(message...),
		Data:    data,
		Meta:    meta,
	})
}

// OKPaginated sends a 200 JSON envelope from a keyset PageResponse.
func OKPaginated[T any](c echo.Context, page PageResponse[T], message ...string) error {
	return OKWithMeta(c, page.Items, PageMeta{
		NextCursor: page.NextCursor,
		HasMore:    page.HasMore,
		Limit:      page.Limit,
	}, message...)
}

// Created sends a 201 JSON envelope wrapping the newly created resource.
func Created[T any](c echo.Context, data T, message ...string) error {
	return c.JSON(http.StatusCreated, APIResponse[T]{
		Success: true,
		Message: firstNonEmpty(message...),
		Data:    data,
	})
}

// Fail sends a structured JSON error envelope with the given HTTP status and code.
func Fail(c echo.Context, status int, code, message string, details ...any) error {
	var det any
	if len(details) > 0 {
		det = details[0]
	}
	return c.JSON(status, APIResponse[any]{
		Success: false,
		Message: message,
		Error: &APIError{
			Code:    code,
			Message: message,
			Details: det,
		},
	})
}

// BadRequest sends a 400 Bad Request JSON error.
func BadRequest(c echo.Context, message string, details ...any) error {
	return Fail(c, http.StatusBadRequest, "BAD_REQUEST", message, details...)
}

// Forbidden sends a 403 Forbidden JSON error.
func Forbidden(c echo.Context, message string) error {
	if message == "" {
		message = "Anda tidak memiliki hak akses ke modul ini"
	}
	return Fail(c, http.StatusForbidden, "FORBIDDEN", message)
}

// NotFound sends a 404 Not Found JSON error.
func NotFound(c echo.Context, message string) error {
	if message == "" {
		message = "Data tidak ditemukan"
	}
	return Fail(c, http.StatusNotFound, "NOT_FOUND", message)
}

// Conflict sends a 409 Conflict JSON error.
func Conflict(c echo.Context, message string) error {
	return Fail(c, http.StatusConflict, "CONFLICT", message)
}

// InternalError sends a 500 Internal Server Error JSON error.
func InternalError(c echo.Context, message string) error {
	if message == "" {
		message = "Terjadi kesalahan internal server"
	}
	return Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", message)
}
