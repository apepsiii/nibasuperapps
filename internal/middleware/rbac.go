package middleware

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/modules/shared"
)

// RequirePermission enforces fail-closed granular RBAC on an Echo route or group.
// If the authenticated session lacks permCode (or has no valid user_id), it
// logs an ACCESS_DENIED audit entry and returns HTTP 403 Forbidden.
func RequirePermission(db *sql.DB, permCode string) echo.MiddlewareFunc {
	return RequireAnyPermission(db, permCode)
}

// RequireAnyPermission succeeds when the authenticated active user holds at least
// one of the listed permission codes. Otherwise it fails closed with 403 Forbidden.
func RequireAnyPermission(db *sql.DB, permCodes ...string) echo.MiddlewareFunc {
	cleaned := make([]string, 0, len(permCodes))
	for _, p := range permCodes {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if db == nil || len(cleaned) == 0 {
				return echo.NewHTTPError(http.StatusForbidden, "Akses ditolak: konfigurasi izin tidak tersedia")
			}

			userID, ok := c.Get("user_id").(int)
			username, _ := c.Get("user").(string)
			if !ok || userID <= 0 {
				recordAccessDenied(db, c, 0, username, strings.Join(cleaned, "|"))
				return echo.NewHTTPError(http.StatusForbidden, "Sesi tidak memiliki identitas pengguna")
			}

			args := make([]any, 0, 1+len(cleaned))
			args = append(args, userID)
			for _, code := range cleaned {
				args = append(args, code)
			}

			query := fmt.Sprintf(`
				SELECT COUNT(*)
				FROM user_roles ur
				JOIN users u ON u.id = ur.user_id
				JOIN role_permissions rp ON rp.role_id = ur.role_id
				JOIN permissions p ON p.id = rp.permission_id
				WHERE ur.user_id = ? AND u.is_active = 1 AND p.code IN (%s)
			`, shared.Placeholders(len(cleaned)))

			var allowed int
			err := db.QueryRowContext(c.Request().Context(), query, args...).Scan(&allowed)
			if err != nil || allowed == 0 {
				recordAccessDenied(db, c, userID, username, strings.Join(cleaned, "|"))
				return echo.NewHTTPError(http.StatusForbidden, "Anda tidak memiliki hak akses ke modul ini")
			}

			return next(c)
		}
	}
}

func recordAccessDenied(db *sql.DB, c echo.Context, userID int, username, requiredPerms string) {
	if db == nil {
		return
	}
	if username == "" {
		username = "unknown"
	}
	reason := fmt.Sprintf("missing permission [%s] on %s %s", requiredPerms, c.Request().Method, c.Request().URL.Path)
	_, _ = db.ExecContext(c.Request().Context(), `
		INSERT INTO unified_audit_logs (
			actor_type, actor_id, actor_name, action, module, entity_type, entity_id,
			reason, ip_address, user_agent
		) VALUES ('user', ?, ?, 'ACCESS_DENIED', 'rbac', 'route_permission', 0, ?, ?, ?)
	`, userID, username, reason, c.RealIP(), c.Request().UserAgent())
}
