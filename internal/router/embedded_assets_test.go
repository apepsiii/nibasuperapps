package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v4"
)

func TestServeEmbeddedAssets(t *testing.T) {
	memFS := fstest.MapFS{
		"public/assets/icons/lifestyle/house.svg": &fstest.MapFile{
			Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="5"/></svg>`),
		},
		"public/assets/banners/general.svg": &fstest.MapFile{
			Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`),
		},
		"public/manifest.json": &fstest.MapFile{
			Data: []byte(`{"name":"SMK NIBA Super Apps"}`),
		},
		"public/sw.js": &fstest.MapFile{
			Data: []byte(`self.addEventListener('fetch', () => {});`),
		},
		"public/assets/pwa/icon-192.png": &fstest.MapFile{
			Data: []byte("\x89PNG\r\n\x1a\n"),
		},
		"public/assets/pwa/favicon.ico": &fstest.MapFile{
			Data: []byte{0x00, 0x00, 0x01, 0x00},
		},
	}

	diskDir := t.TempDir()
	diskIconDir := filepath.Join(diskDir, "icons", "lifestyle")
	if err := os.MkdirAll(diskIconDir, 0o755); err != nil {
		t.Fatalf("mkdir diskIconDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(diskIconDir, "disk-only.svg"), []byte(`<svg id="disk"/>`), 0o644); err != nil {
		t.Fatalf("write disk-only.svg: %v", err)
	}

	e := echo.New()
	mediaMethods := []string{http.MethodGet, http.MethodHead}
	e.Match(mediaMethods, "/manifest.json", serveEmbeddedStaticFile(memFS, "public/manifest.json", filepath.Join(diskDir, "missing-manifest.json"), "application/manifest+json; charset=utf-8"))
	e.Match(mediaMethods, "/favicon.ico", serveEmbeddedStaticFile(memFS, "public/assets/pwa/favicon.ico", filepath.Join(diskDir, "missing-favicon.ico"), "image/x-icon"))
	swHandler := serveEmbeddedStaticFile(memFS, "public/sw.js", filepath.Join(diskDir, "missing-sw.js"), "application/javascript; charset=utf-8")
	e.Match(mediaMethods, "/sw.js", func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-cache")
		c.Response().Header().Set("Service-Worker-Allowed", "/")
		return swHandler(c)
	})
	e.Match(mediaMethods, "/assets/icons/*", serveEmbeddedStaticDir(memFS, "public/assets/icons", filepath.Join(diskDir, "icons")))
	e.Match(mediaMethods, "/assets/banners/*", serveEmbeddedStaticDir(memFS, "public/assets/banners", filepath.Join(diskDir, "missing-banners")))
	e.Match(mediaMethods, "/assets/pwa/*", serveEmbeddedStaticDir(memFS, "public/assets/pwa", filepath.Join(diskDir, "missing-pwa")))

	t.Run("embedded icon fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/icons/lifestyle/house.svg", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get(echo.HeaderContentType); !strings.Contains(ct, "image/svg+xml") {
			t.Fatalf("Content-Type = %q, want image/svg+xml", ct)
		}
		if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q, want nosniff", nosniff)
		}
		if !strings.Contains(rec.Body.String(), `<circle r="5"/>`) {
			t.Fatalf("unexpected body: %q", rec.Body.String())
		}
	})

	t.Run("embedded banner fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/banners/general.svg", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `<rect width="10" height="10"/>`) {
			t.Fatalf("unexpected body: %q", rec.Body.String())
		}
	})

	t.Run("embedded manifest fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/manifest.json", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get(echo.HeaderContentType); !strings.Contains(ct, "application/manifest+json") {
			t.Fatalf("Content-Type = %q, want application/manifest+json", ct)
		}
		if !strings.Contains(rec.Body.String(), "SMK NIBA Super Apps") {
			t.Fatalf("unexpected body: %q", rec.Body.String())
		}
	})

	t.Run("embedded sw.js fallback and headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("Cache-Control = %q, want no-cache", cc)
		}
		if swScope := rec.Header().Get("Service-Worker-Allowed"); swScope != "/" {
			t.Fatalf("Service-Worker-Allowed = %q, want /", swScope)
		}
		if ct := rec.Header().Get(echo.HeaderContentType); !strings.Contains(ct, "application/javascript") {
			t.Fatalf("Content-Type = %q, want application/javascript", ct)
		}
	})

	t.Run("embedded pwa png fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/pwa/icon-192.png", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get(echo.HeaderContentType); !strings.Contains(ct, "image/png") {
			t.Fatalf("Content-Type = %q, want image/png", ct)
		}
	})

	t.Run("embedded favicon.ico fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/favicon.ico", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get(echo.HeaderContentType); !strings.Contains(ct, "image/x-icon") {
			t.Fatalf("Content-Type = %q, want image/x-icon", ct)
		}
	})

	t.Run("disk priority", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/icons/lifestyle/disk-only.svg", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `<svg id="disk"/>`) {
			t.Fatalf("unexpected body: %q", rec.Body.String())
		}
	})

	t.Run("head request has empty body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodHead, "/assets/icons/lifestyle/house.svg", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("HEAD body length = %d, want 0", rec.Body.Len())
		}
	})

	t.Run("traversal rejected with 404", func(t *testing.T) {
		for _, target := range []string{
			"/assets/icons/../../etc/passwd",
			`/assets/icons/lifestyle\house.svg`,
			"/assets/icons/missing.svg",
		} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %q status = %d, want 404", target, rec.Code)
			}
		}
	})
}
