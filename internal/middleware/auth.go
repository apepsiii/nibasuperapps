package middleware

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
	"nibasuperapps/internal/handler"
)

func firstDB(dbs []*sql.DB) *sql.DB {
	if len(dbs) > 0 {
		return dbs[0]
	}
	return nil
}

// AlreadyLoggedIn redirects to /admin if user is already logged in.
func AlreadyLoggedIn(dbs ...*sql.DB) echo.MiddlewareFunc {
	db := firstDB(dbs)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			cookie, err := c.Cookie(config.GetCookieName())
			if err == nil && cookie.Value != "" {
				if _, ok := handler.GetAdminSessionFromDB(db, cookie.Value); ok {
					return c.Redirect(http.StatusSeeOther, "/admin")
				}
			}
			return next(c)
		}
	}
}

// AdminAuth checks if user is authenticated as an active panel user/admin.
func AdminAuth(dbs ...*sql.DB) echo.MiddlewareFunc {
	db := firstDB(dbs)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			// Prevent browser caching of protected admin content
			c.Response().Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
			c.Response().Header().Set("Pragma", "no-cache")
			c.Response().Header().Set("Expires", "0")

			cookie, err := c.Cookie(config.GetCookieName())
			if err != nil || cookie.Value == "" {
				return adminUnauthorized(c)
			}

			session, ok := handler.GetAdminSessionFromDB(db, cookie.Value)
			if !ok {
				// Clear any invalid or expired cookie
				expired := &http.Cookie{
					Name:     config.GetCookieName(),
					Value:    "",
					Path:     "/",
					Expires:  time.Unix(0, 0),
					MaxAge:   -1,
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
				}
				c.SetCookie(expired)
				return adminUnauthorized(c)
			}

			// Bind server-verified identity & roles to context (never trust client headers).
			c.Set("user_id", session.UserID)
			c.Set("user", session.Username)
			c.Set("full_name", session.FullName)
			c.Set("role", session.Role)
			c.Set("roles", session.Roles)
			return next(c)
		}
	}
}

func adminUnauthorized(c echo.Context) error {
	if c.Request().Header.Get("X-Requested-With") == "XMLHttpRequest" ||
		strings.Contains(c.Request().Header.Get("Accept"), "application/json") {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "Sesi telah berakhir. Silakan login kembali.",
		})
	}
	return c.Redirect(http.StatusSeeOther, "/login")
}
