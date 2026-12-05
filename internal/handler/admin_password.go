package handler

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/config"
)

// AdminChangePassword lets the authenticated panel user rotate their password.
// It updates `users.password_hash` for multi-user accounts and synchronizes
// `config.yaml` when the configured primary admin changes their password.
func AdminChangePassword(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			OldPassword     string `json:"old_password" form:"old_password"`
			NewPassword     string `json:"new_password" form:"new_password"`
			ConfirmPassword string `json:"confirm_password" form:"confirm_password"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Data tidak valid"})
		}
		if strings.TrimSpace(req.NewPassword) == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Password baru wajib diisi"})
		}
		if len(req.NewPassword) < 6 {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Password baru minimal 6 karakter"})
		}
		if req.NewPassword != req.ConfirmPassword {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Konfirmasi password tidak cocok"})
		}

		userID, _ := c.Get("user_id").(int)
		username, _ := c.Get("user").(string)
		isConfigAdmin := username == "" || strings.EqualFold(username, config.GetAdminUser())

		valid := false
		if db != nil && userID > 0 {
			var dbHash string
			if err := db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&dbHash); err == nil {
				valid = bcrypt.CompareHashAndPassword([]byte(dbHash), []byte(req.OldPassword)) == nil
			}
		}

		if !valid && isConfigAdmin {
			stored := config.GetAdminPass()
			if strings.HasPrefix(stored, "$2a$") || strings.HasPrefix(stored, "$2b$") || strings.HasPrefix(stored, "$2y$") {
				valid = bcrypt.CompareHashAndPassword([]byte(stored), []byte(req.OldPassword)) == nil
			} else {
				valid = stored == req.OldPassword
			}
		}

		if !valid {
			return c.JSON(http.StatusUnauthorized, map[string]string{"message": "Password lama salah"})
		}

		hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal mengenkripsi password"})
		}

		if db != nil && userID > 0 {
			if _, err := db.Exec(`UPDATE users SET password_hash = ?, must_change_password = 0, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, string(hash), userID); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan password baru"})
			}
		}

		if isConfigAdmin {
			if err := config.UpdateAdminPassword(string(hash)); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan password baru"})
			}
		}
		return c.JSON(http.StatusOK, map[string]string{"message": "Password berhasil diubah"})
	}
}
