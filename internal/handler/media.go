package handler

import (
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v4"
)

// ServeConfiguredMedia preserves the public kiosk URLs for configured files.
func ServeConfiguredMedia(roots ...string) echo.HandlerFunc {
	return func(c echo.Context) error {
		method := c.Request().Method
		if method != http.MethodGet && method != http.MethodHead {
			return c.NoContent(http.StatusMethodNotAllowed)
		}
		name := c.Param("*")
		if name == "" || name == "." || strings.ContainsAny(name, "\\:\x00") || !fs.ValidPath(name) || !filepath.IsLocal(name) || isMediaTemporary(name) {
			return echo.ErrNotFound
		}
		for _, dir := range roots {
			if dir == "" {
				continue
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				continue
			}
			file, err := root.Open(name)
			if err != nil {
				_ = root.Close()
				continue
			}
			info, err := file.Stat()
			if err != nil || !info.Mode().IsRegular() {
				_ = file.Close()
				_ = root.Close()
				continue
			}
			c.Response().Header().Set("X-Content-Type-Options", "nosniff")
			if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
				c.Response().Header().Set("Content-Type", ct)
			}
			http.ServeContent(c.Response(), c.Request(), filepath.Base(name), info.ModTime(), file)
			_ = file.Close()
			_ = root.Close()
			return nil
		}
		return echo.ErrNotFound
	}
}
