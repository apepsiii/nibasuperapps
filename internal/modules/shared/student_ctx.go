package shared

import (
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

// Context keys used by the student portal authentication middleware.
const (
	StudentIDContextKey     = "student_id"
	StudentStatusContextKey = "student_status"
)

// StudentIDFromContext resolves the authenticated student's numeric ID from the
// Echo context regardless of whether the middleware (or a legacy test double)
// stored it as int, int64, or numeric string. It returns 0 when absent or
// unparseable, which callers must treat as unauthenticated.
func StudentIDFromContext(c echo.Context) int {
	if c == nil {
		return 0
	}
	v := c.Get(StudentIDContextKey)
	switch val := v.(type) {
	case int:
		return val
	case int64:
		return int(val)
	case string:
		id, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			return 0
		}
		return id
	default:
		return 0
	}
}

// StudentStatusFromContext returns the student's lifecycle status (e.g.
// "active", "graduated") stored by StudentAuth, or an empty string when the
// middleware did not populate it.
func StudentStatusFromContext(c echo.Context) string {
	if c == nil {
		return ""
	}
	status, _ := c.Get(StudentStatusContextKey).(string)
	return strings.ToLower(strings.TrimSpace(status))
}

// IsAlumniContext reports whether the authenticated session belongs to a
// graduated student (alumni mode).
func IsAlumniContext(c echo.Context) bool {
	switch StudentStatusFromContext(c) {
	case "graduated", "alumni":
		return true
	default:
		return false
	}
}
