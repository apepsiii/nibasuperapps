package handler

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

type wilayahCacheEntry struct {
	data      []byte
	fetchedAt time.Time
}

var (
	wilayahCacheMu sync.RWMutex
	wilayahCache   = make(map[string]wilayahCacheEntry)
	wilayahHTTP    = &http.Client{Timeout: 10 * time.Second}
	wilayahTTL     = 24 * time.Hour
)

const wilayahBaseURL = "https://www.emsifa.com/api-wilayah-indonesia/api"

func proxyWilayah(c echo.Context, path string) error {
	fullURL := wilayahBaseURL + path

	wilayahCacheMu.RLock()
	cached, ok := wilayahCache[fullURL]
	wilayahCacheMu.RUnlock()
	if ok && len(cached.data) > 0 && time.Since(cached.fetchedAt) < wilayahTTL {
		return c.Blob(http.StatusOK, "application/json; charset=utf-8", cached.data)
	}

	req, err := http.NewRequest(http.MethodGet, fullURL, nil)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
	}
	req.Header.Set("User-Agent", "nibasuperapps/1.0")
	resp, err := wilayahHTTP.Do(req)
	if err != nil {
		if ok && len(cached.data) > 0 {
			return c.Blob(http.StatusOK, "application/json; charset=utf-8", cached.data)
		}
		return c.JSON(http.StatusBadGateway, map[string]string{"message": "Gagal mengambil data wilayah: " + err.Error()})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal membaca data wilayah"})
	}
	if resp.StatusCode == http.StatusOK && len(body) > 0 {
		wilayahCacheMu.Lock()
		wilayahCache[fullURL] = wilayahCacheEntry{data: body, fetchedAt: time.Now()}
		wilayahCacheMu.Unlock()
	}
	return c.Blob(resp.StatusCode, "application/json; charset=utf-8", body)
}

func isNumericID(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 20 {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func GetWilayahProvinces() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyWilayah(c, "/provinces.json")
	}
}

func GetWilayahRegencies() echo.HandlerFunc {
	return func(c echo.Context) error {
		id := strings.TrimSpace(c.Param("id"))
		if !isNumericID(id) {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID provinsi tidak valid"})
		}
		return proxyWilayah(c, fmt.Sprintf("/regencies/%s.json", id))
	}
}

func GetWilayahDistricts() echo.HandlerFunc {
	return func(c echo.Context) error {
		id := strings.TrimSpace(c.Param("id"))
		if !isNumericID(id) {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID kabupaten/kota tidak valid"})
		}
		return proxyWilayah(c, fmt.Sprintf("/districts/%s.json", id))
	}
}

func GetWilayahVillages() echo.HandlerFunc {
	return func(c echo.Context) error {
		id := strings.TrimSpace(c.Param("id"))
		if !isNumericID(id) {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID kecamatan tidak valid"})
		}
		return proxyWilayah(c, fmt.Sprintf("/villages/%s.json", id))
	}
}
