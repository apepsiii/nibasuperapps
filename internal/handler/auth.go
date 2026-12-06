package handler

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/config"
)

type adminSession struct {
	expiresAt time.Time
	userID    int
	username  string
	fullName  string
	role      string
	roles     []string
}

var (
	adminSessions   = make(map[string]*adminSession)
	adminSessionsMu sync.RWMutex
)

func generateAdminSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// AdminSessionInfo is the public view of an authenticated admin/staff session.
type AdminSessionInfo struct {
	UserID   int
	Username string
	FullName string
	Role     string
	Roles    []string
}

// GetAdminSession returns the identity bound to a session token from memory cache.
func GetAdminSession(token string) (AdminSessionInfo, bool) {
	return GetAdminSessionFromDB(nil, token)
}

// GetAdminSessionFromDB resolves a session token from in-memory cache first and
// falls back to the persistent user_sessions table when db is provided.
func GetAdminSessionFromDB(db *sql.DB, token string) (AdminSessionInfo, bool) {
	if token == "" {
		return AdminSessionInfo{}, false
	}

	adminSessionsMu.RLock()
	sess, ok := adminSessions[token]
	adminSessionsMu.RUnlock()
	if ok {
		if time.Now().After(sess.expiresAt) {
			adminSessionsMu.Lock()
			delete(adminSessions, token)
			adminSessionsMu.Unlock()
			if db != nil {
				_, _ = db.Exec(`DELETE FROM user_sessions WHERE token = ?`, token)
			}
			return AdminSessionInfo{}, false
		}
		return AdminSessionInfo{
			UserID:   sess.userID,
			Username: sess.username,
			FullName: sess.fullName,
			Role:     sess.role,
			Roles:    append([]string(nil), sess.roles...),
		}, true
	}

	if db == nil {
		return AdminSessionInfo{}, false
	}

	var (
		userID    int
		username  string
		fullName  string
		isActive  int
		expiresAt time.Time
	)
	err := db.QueryRow(`
		SELECT u.id, u.username, u.full_name, u.is_active, us.expires_at
		FROM user_sessions us
		JOIN users u ON u.id = us.user_id
		WHERE us.token = ?
	`, token).Scan(&userID, &username, &fullName, &isActive, &expiresAt)
	if err != nil {
		return AdminSessionInfo{}, false
	}
	if isActive != 1 || time.Now().After(expiresAt) {
		_, _ = db.Exec(`DELETE FROM user_sessions WHERE token = ?`, token)
		return AdminSessionInfo{}, false
	}

	roles := loadUserRoleCodes(db, userID)
	if len(roles) == 0 {
		return AdminSessionInfo{}, false
	}
	primaryRole := roles[0]

	adminSessionsMu.Lock()
	adminSessions[token] = &adminSession{
		expiresAt: expiresAt,
		userID:    userID,
		username:  username,
		fullName:  fullName,
		role:      primaryRole,
		roles:     roles,
	}
	adminSessionsMu.Unlock()

	return AdminSessionInfo{
		UserID:   userID,
		Username: username,
		FullName: fullName,
		Role:     primaryRole,
		Roles:    roles,
	}, true
}

func ValidateAdminSession(token string) bool {
	_, ok := GetAdminSession(token)
	return ok
}

// ResolveAdminRole looks up the role for an admin username. It fails closed:
// an unknown or inactive account has no role and therefore no privileges.
func ResolveAdminRole(db *sql.DB, username string) string {
	if db == nil || username == "" {
		return ""
	}
	norm := strings.ToLower(strings.TrimSpace(username))

	// Prefer v2 IAM tables when available.
	var userID int
	var isActive int
	if err := db.QueryRow(`SELECT id, is_active FROM users WHERE username = ?`, norm).Scan(&userID, &isActive); err == nil {
		if isActive != 1 {
			return ""
		}
		if roles := loadUserRoleCodes(db, userID); len(roles) > 0 {
			return roles[0]
		}
		return ""
	}

	// Transitional fallback for minimal v1 test schemas without v2 migrations.
	var role string
	var legacyActive bool
	err := db.QueryRow(
		"SELECT role, is_active FROM admin_roles WHERE username = ?",
		username,
	).Scan(&role, &legacyActive)
	if err != nil || !legacyActive {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(role))
}

func loadUserRoleCodes(db *sql.DB, userID int) []string {
	if db == nil || userID <= 0 {
		return nil
	}
	rows, err := db.Query(`
		SELECT r.code
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = ?
		ORDER BY r.id ASC
	`, userID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var roles []string
	for rows.Next() {
		var code string
		if rows.Scan(&code) == nil && code != "" {
			roles = append(roles, strings.ToLower(strings.TrimSpace(code)))
		}
	}
	return roles
}

func init() {
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			now := time.Now()
			adminSessionsMu.Lock()
			for tok, sess := range adminSessions {
				if now.After(sess.expiresAt) {
					delete(adminSessions, tok)
				}
			}
			adminSessionsMu.Unlock()
		}
	}()
}

// Logout terminates the current admin/user session from memory and user_sessions DB.
func Logout(dbs ...*sql.DB) echo.HandlerFunc {
	var db *sql.DB
	if len(dbs) > 0 {
		db = dbs[0]
	}

	return func(c echo.Context) error {
		cookie, err := c.Cookie(config.GetCookieName())
		if err == nil && cookie.Value != "" {
			adminSessionsMu.Lock()
			delete(adminSessions, cookie.Value)
			adminSessionsMu.Unlock()
			if db != nil {
				_, _ = db.Exec(`DELETE FROM user_sessions WHERE token = ?`, cookie.Value)
			}
		}

		expired := &http.Cookie{
			Name:     config.GetCookieName(),
			Value:    "",
			Path:     "/",
			Expires:  time.Unix(0, 0),
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   c.Request().TLS != nil || c.Request().Header.Get("X-Forwarded-Proto") == "https",
		}
		c.SetCookie(expired)

		c.Response().Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
		c.Response().Header().Set("Pragma", "no-cache")
		c.Response().Header().Set("Expires", "0")

		if strings.Contains(c.Request().Header.Get("Accept"), "application/json") || c.Request().Header.Get("X-Requested-With") == "XMLHttpRequest" {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":  "success",
				"message": "Berhasil keluar akun",
			})
		}
		return c.Redirect(http.StatusSeeOther, "/login")
	}
}

// Login authenticates either multi-user accounts in `users` (RBAC) or the
// transitional config.yaml superadmin account.
func Login(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		username := strings.TrimSpace(c.FormValue("username"))
		password := c.FormValue("password")
		if username == "" && strings.Contains(c.Request().Header.Get("Content-Type"), "application/json") {
			var payload struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if err := c.Bind(&payload); err == nil {
				username = strings.TrimSpace(payload.Username)
				password = payload.Password
			}
		}

		wantsJSON := strings.Contains(c.Request().Header.Get("Accept"), "application/json") ||
			strings.Contains(c.Request().Header.Get("Content-Type"), "application/json") ||
			c.Request().Header.Get("X-Requested-With") == "XMLHttpRequest"

		failRedirectOrJSON := func(errCode string, status int, msg string) error {
			if wantsJSON {
				return c.JSON(status, map[string]string{
					"status":  "error",
					"error":   errCode,
					"message": msg,
				})
			}
			return c.Redirect(http.StatusSeeOther, "/login?error="+errCode)
		}

		if username == "" || password == "" {
			return failRedirectOrJSON("1", http.StatusUnauthorized, "Username dan password wajib diisi")
		}

		normUser := strings.ToLower(username)
		cfgAdminUser := strings.ToLower(strings.TrimSpace(config.GetAdminUser()))

		var (
			userID   int
			fullName string
			roles    []string
			authed   bool
		)

		// 1. Transitional check against config.yaml admin account for v2.2 backward compatibility.
		if normUser == cfgAdminUser {
			storedPass := config.GetAdminPass()
			isBcrypt := strings.HasPrefix(storedPass, "$2a$") || strings.HasPrefix(storedPass, "$2b$") || strings.HasPrefix(storedPass, "$2y$")
			cfgMatch := false
			if isBcrypt {
				cfgMatch = bcrypt.CompareHashAndPassword([]byte(storedPass), []byte(password)) == nil
			} else if storedPass == password {
				cfgMatch = true
				slog.Warn("SECURITY WARNING: Admin authenticated using plaintext password. Please update config.yaml with a bcrypt hash!")
			}

			if username == "admin" && (password == "admin123" || storedPass == "admin123") {
				slog.Warn("SECURITY WARNING: Admin is using the default factory password 'admin123'. Change it immediately!")
			}

			if cfgMatch {
				if isDefaultAdminCredential(username, storedPass) {
					slog.Error("SECURITY: Login blocked because admin credentials are still at factory defaults. Update config.yaml before signing in.")
					return failRedirectOrJSON("default_credentials", http.StatusForbidden, "Kredensial default pabrik tidak diizinkan. Perbarui password terlebih dahulu.")
				}

				if db != nil {
					var dbActive int
					var dbFull string
					err := db.QueryRow(`SELECT id, full_name, is_active FROM users WHERE username = ?`, normUser).Scan(&userID, &dbFull, &dbActive)
					if err == nil {
						if dbActive != 1 {
							return failRedirectOrJSON("inactive", http.StatusForbidden, "Akun pengguna tidak aktif")
						}
						fullName = dbFull
						roles = loadUserRoleCodes(db, userID)
					} else {
						// Minimal v1 test schema fallback without `users` table (e.g., TestSEC04).
						if legacyRole := ResolveAdminRole(db, username); legacyRole != "" {
							roles = []string{legacyRole}
						}
						fullName = username
					}
				}
				if len(roles) == 0 {
					slog.Error("SECURITY: Login blocked because no active role is assigned to this account.")
					return failRedirectOrJSON("no_role", http.StatusForbidden, "Akun belum memiliki role aktif")
				}
				authed = true
			}
		}

		// 2. Multi-user RBAC authentication against `users` table.
		if !authed && db != nil {
			var (
				dbID       int
				dbUsername string
				dbHash     string
				dbFullName string
				dbActive   int
			)
			err := db.QueryRow(`
				SELECT id, username, password_hash, full_name, is_active
				FROM users
				WHERE username = ?
			`, normUser).Scan(&dbID, &dbUsername, &dbHash, &dbFullName, &dbActive)
			if err == nil {
				if dbActive != 1 {
					return failRedirectOrJSON("inactive", http.StatusForbidden, "Akun Anda dinonaktifkan oleh administrator")
				}
				if bcrypt.CompareHashAndPassword([]byte(dbHash), []byte(password)) == nil {
					if dbUsername == "admin" && password == "admin123" && isDefaultAdminCredential(username, config.GetAdminPass()) {
						return failRedirectOrJSON("default_credentials", http.StatusForbidden, "Kredensial default pabrik tidak diizinkan")
					}
					roles = loadUserRoleCodes(db, dbID)
					if len(roles) == 0 {
						return failRedirectOrJSON("no_role", http.StatusForbidden, "Akun belum memiliki role aktif")
					}
					userID = dbID
					normUser = dbUsername
					fullName = dbFullName
					authed = true
				}
			}
		}

		if !authed {
			if db != nil {
				_, _ = db.Exec(`
					INSERT INTO unified_audit_logs (
						actor_type, actor_id, actor_name, action, module, entity_type, entity_id,
						reason, ip_address, user_agent
					) VALUES ('user', 0, ?, 'LOGIN_FAILED', 'auth', 'user_session', 0, 'Kredensial tidak valid', ?, ?)
				`, normUser, c.RealIP(), c.Request().UserAgent())
			}
			return failRedirectOrJSON("1", http.StatusUnauthorized, "Username atau password salah")
		}

		token, err := generateAdminSessionToken()
		if err != nil {
			return failRedirectOrJSON("1", http.StatusInternalServerError, "Gagal membuat token sesi")
		}

		expiresAt := time.Now().Add(24 * time.Hour)
		primaryRole := roles[0]

		adminSessionsMu.Lock()
		adminSessions[token] = &adminSession{
			expiresAt: expiresAt,
			userID:    userID,
			username:  normUser,
			fullName:  fullName,
			role:      primaryRole,
			roles:     roles,
		}
		adminSessionsMu.Unlock()

		if db != nil && userID > 0 {
			_, _ = db.Exec(`DELETE FROM user_sessions WHERE expires_at < ?`, time.Now())
			_, _ = db.Exec(`
				INSERT INTO user_sessions (token, user_id, ip_address, user_agent, expires_at)
				VALUES (?, ?, ?, ?, ?)
			`, token, userID, c.RealIP(), c.Request().UserAgent(), expiresAt)
			_, _ = db.Exec(`UPDATE users SET last_login_at = CURRENT_TIMESTAMP WHERE id = ?`, userID)
		}

		cookie := new(http.Cookie)
		cookie.Name = config.GetCookieName()
		cookie.Value = token
		cookie.Path = "/"
		cookie.Expires = expiresAt
		cookie.HttpOnly = true
		cookie.SameSite = http.SameSiteLaxMode
		cookie.Secure = c.Request().TLS != nil || c.Request().Header.Get("X-Forwarded-Proto") == "https"
		c.SetCookie(cookie)

		if wantsJSON {
			return c.JSON(http.StatusOK, map[string]interface{}{
				"status":    "success",
				"message":   "Login berhasil",
				"user_id":   userID,
				"username":  normUser,
				"full_name": fullName,
				"role":      primaryRole,
				"roles":     roles,
			})
		}
		return c.Redirect(http.StatusSeeOther, "/admin")
	}
}

// isDefaultAdminCredential reports whether the configured admin password is
// still one of the well-known factory defaults.
func isDefaultAdminCredential(username, storedPass string) bool {
	if username == "admin" && storedPass == "admin123" {
		return true
	}
	return storedPass == "admin-secret-key-change-me" ||
		storedPass == "change-this-password" ||
		storedPass == "change-this-secret-key" ||
		storedPass == ""
}
