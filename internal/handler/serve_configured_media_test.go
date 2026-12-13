package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestServeConfiguredMedia(t *testing.T) {
	configured := t.TempDir()
	fallback := t.TempDir()

	if err := os.WriteFile(filepath.Join(configured, "bell.txt"), []byte("from-configured"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fallback, "bell.txt"), []byte("from-fallback"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fallback, "only-fallback.txt"), []byte("fallback-content"), 0o644); err != nil {
		t.Fatal(err)
	}

	e := echo.New()
	e.Match([]string{http.MethodGet, http.MethodHead}, "/assets/audio/*", ServeConfiguredMedia(configured, fallback))

	t.Run("configured root takes precedence", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/audio/bell.txt", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if rec.Body.String() != "from-configured" {
			t.Fatalf("expected configured content, got %q", rec.Body.String())
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing nosniff header")
		}
	})

	t.Run("fallback used when missing in configured root", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/audio/only-fallback.txt", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "fallback-content" {
			t.Fatalf("expected 200 fallback-content, got %d %q", rec.Code, rec.Body.String())
		}
	})

	t.Run("traversal rejected", func(t *testing.T) {
		for _, path := range []string{"../secret.txt", "..\\secret.txt", "."} {
			req := httptest.NewRequest(http.MethodGet, "/assets/audio/placeholder", nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			c.SetParamNames("*")
			c.SetParamValues(path)
			err := ServeConfiguredMedia(configured, fallback)(c)
			if err != echo.ErrNotFound {
				t.Fatalf("expected ErrNotFound for %q, got %v", path, err)
			}
		}
	})

	t.Run("both missing returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/audio/missing.txt", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
	})

	t.Run("HEAD returns 200 without body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodHead, "/assets/audio/bell.txt", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("expected empty body for HEAD, got %q", rec.Body.String())
		}
	})

	t.Run("Range returns 206 partial content", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/audio/bell.txt", nil)
		req.Header.Set("Range", "bytes=0-3")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusPartialContent {
			t.Fatalf("expected 206, got %d", rec.Code)
		}
		if rec.Body.String() != "from" {
			t.Fatalf("expected partial body 'from', got %q", rec.Body.String())
		}
	})
}
