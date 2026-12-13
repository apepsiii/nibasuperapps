package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"

	"nibasuperapps/internal/config"
)

type islamicCacheEntry struct {
	data      []byte
	fetchedAt time.Time
}

var (
	islamicDBMu    sync.RWMutex
	islamicDB      *sql.DB
	islamicCacheMu sync.RWMutex
	islamicCache   = make(map[string]islamicCacheEntry)
	islamicHTTP    = &http.Client{Timeout: 12 * time.Second}
)

// SetIslamicDB binds the SQLite/MySQL handle so admin UI overrides stored in
// attendance_settings take effect immediately over config.yaml defaults.
func SetIslamicDB(db *sql.DB) {
	islamicDBMu.Lock()
	islamicDB = db
	islamicDBMu.Unlock()
}

func clearIslamicCache() {
	islamicCacheMu.Lock()
	islamicCache = make(map[string]islamicCacheEntry)
	islamicCacheMu.Unlock()
}

func readIslamicSetting(db *sql.DB, key string) string {
	if db == nil {
		return ""
	}
	var val string
	_ = db.QueryRow("SELECT setting_value FROM attendance_settings WHERE setting_key = ?", key).Scan(&val)
	return strings.TrimSpace(val)
}

func getEffectiveIslamicConfig(db *sql.DB) config.IslamicAPIConfig {
	if db == nil {
		islamicDBMu.RLock()
		db = islamicDB
		islamicDBMu.RUnlock()
	}
	cfg := config.GetIslamicAPIConfig()
	if v := readIslamicSetting(db, "islamic_api_base_url"); v != "" {
		cfg.BaseURL = v
	}
	if v := readIslamicSetting(db, "islamic_api_key"); v != "" {
		cfg.APIKey = v
	}
	if v := readIslamicSetting(db, "islamic_sholat_kode"); v != "" {
		cfg.SholatKode = v
	}
	if v := readIslamicSetting(db, "islamic_latitude"); v != "" {
		cfg.Latitude = v
	}
	if v := readIslamicSetting(db, "islamic_longitude"); v != "" {
		cfg.Longitude = v
	}
	if v := readIslamicSetting(db, "islamic_cache_ttl_minutes"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.CacheTTLMinutes = n
		}
	}
	return cfg
}

func upsertIslamicSetting(db *sql.DB, key, value string) error {
	_, err := db.Exec(`
		INSERT INTO attendance_settings (setting_key, setting_value)
		VALUES (?, ?)
		ON CONFLICT(setting_key) DO UPDATE SET setting_value = excluded.setting_value`, key, value)
	return err
}

// GetIslamicAPISettings returns the effective Muslim Corner API settings for Admin → Pengaturan.
// The API key itself is never returned in plaintext; only has_api_key and masked hint are exposed.
func GetIslamicAPISettings(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		cfg := getEffectiveIslamicConfig(db)
		masked := ""
		if len(cfg.APIKey) > 8 {
			masked = cfg.APIKey[:4] + "••••" + cfg.APIKey[len(cfg.APIKey)-4:]
		} else if cfg.APIKey != "" {
			masked = "••••"
		}
		return c.JSON(http.StatusOK, map[string]any{
			"base_url":          cfg.BaseURL,
			"has_api_key":       strings.TrimSpace(cfg.APIKey) != "",
			"api_key_masked":    masked,
			"sholat_kode":       cfg.SholatKode,
			"latitude":          cfg.Latitude,
			"longitude":         cfg.Longitude,
			"cache_ttl_minutes": cfg.CacheTTLMinutes,
		})
	}
}

// UpdateIslamicAPISettings persists Ahmad Sanusi Open API settings into attendance_settings
// and invalidates the in-memory cache so changes apply immediately without restart.
func UpdateIslamicAPISettings(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			BaseURL         string `json:"base_url"`
			APIKey          string `json:"api_key"`
			SholatKode      string `json:"sholat_kode"`
			Latitude        string `json:"latitude"`
			Longitude       string `json:"longitude"`
			CacheTTLMinutes int    `json:"cache_ttl_minutes"`
		}
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Format request tidak valid"})
		}

		baseURL := strings.TrimSuffix(strings.TrimSpace(req.BaseURL), "/")
		if baseURL == "" {
			baseURL = "https://api.ahmadsanusi.com"
		}
		kode := strings.TrimSpace(req.SholatKode)
		if kode == "" {
			kode = "32.01"
		}
		ttl := req.CacheTTLMinutes
		if ttl <= 0 {
			ttl = 360
		}

		pairs := map[string]string{
			"islamic_api_base_url":      baseURL,
			"islamic_sholat_kode":       kode,
			"islamic_latitude":          strings.TrimSpace(req.Latitude),
			"islamic_longitude":         strings.TrimSpace(req.Longitude),
			"islamic_cache_ttl_minutes": strconv.Itoa(ttl),
		}
		if key := strings.TrimSpace(req.APIKey); key != "" {
			pairs["islamic_api_key"] = key
		}
		for k, v := range pairs {
			if err := upsertIslamicSetting(db, k, v); err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"message": "Gagal menyimpan pengaturan: " + err.Error()})
			}
		}
		clearIslamicCache()
		return c.JSON(http.StatusOK, map[string]string{
			"status":  "success",
			"message": "Pengaturan Muslim Corner API berhasil disimpan dan langsung aktif.",
		})
	}
}

// TestIslamicAPIConnection validates the provided (or saved) Ahmad Sanusi Open API credentials
// by fetching /v1/kalender/hari-ini and returning latency + Hijri date sample.
func TestIslamicAPIConnection(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req struct {
			BaseURL    string `json:"base_url"`
			APIKey     string `json:"api_key"`
			SholatKode string `json:"sholat_kode"`
		}
		_ = c.Bind(&req)

		cfg := getEffectiveIslamicConfig(db)
		baseURL := strings.TrimSuffix(strings.TrimSpace(req.BaseURL), "/")
		if baseURL == "" {
			baseURL = strings.TrimSuffix(strings.TrimSpace(cfg.BaseURL), "/")
		}
		if baseURL == "" {
			baseURL = "https://api.ahmadsanusi.com"
		}
		apiKey := strings.TrimSpace(req.APIKey)
		if apiKey == "" {
			apiKey = strings.TrimSpace(cfg.APIKey)
		}
		if apiKey == "" {
			return c.JSON(http.StatusBadRequest, map[string]any{
				"ok":      false,
				"message": "API Key masih kosong. Masukkan API Key terlebih dahulu.",
			})
		}

		start := time.Now()
		httpReq, err := http.NewRequest(http.MethodGet, baseURL+"/v1/kalender/hari-ini", nil)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]any{"ok": false, "message": err.Error()})
		}
		httpReq.Header.Set("X-API-Key", apiKey)
		httpReq.Header.Set("Accept", "application/json")
		httpReq.Header.Set("User-Agent", "nibasuperapps/1.0")

		resp, err := islamicHTTP.Do(httpReq)
		if err != nil {
			return c.JSON(http.StatusBadGateway, map[string]any{
				"ok":      false,
				"message": "Gagal terhubung ke server: " + err.Error(),
			})
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		latencyMs := time.Since(start).Milliseconds()

		if resp.StatusCode != http.StatusOK {
			return c.JSON(http.StatusBadGateway, map[string]any{
				"ok":         false,
				"status":     resp.StatusCode,
				"latency_ms": latencyMs,
				"message":    fmt.Sprintf("API mengembalikan HTTP %d. Periksa kembali Base URL dan API Key.", resp.StatusCode),
			})
		}

		var parsed struct {
			Data struct {
				HariIni struct {
					Hijri struct {
						Formatted string `json:"formatted"`
					} `json:"hijri"`
				} `json:"hari_ini"`
			} `json:"data"`
		}
		hijri := ""
		if json.Unmarshal(body, &parsed) == nil {
			hijri = parsed.Data.HariIni.Hijri.Formatted
		}

		return c.JSON(http.StatusOK, map[string]any{
			"ok":         true,
			"status":     resp.StatusCode,
			"latency_ms": latencyMs,
			"hijri":      hijri,
			"message":    fmt.Sprintf("Koneksi berhasil (%d ms).", latencyMs),
		})
	}
}

func fetchIslamicAPI(endpointPath string, query url.Values) (int, []byte, error) {
	cfg := getEffectiveIslamicConfig(nil)
	if strings.TrimSpace(cfg.APIKey) == "" {
		return http.StatusServiceUnavailable, nil, fmt.Errorf("API Key Ahmad Sanusi belum diatur (Admin → Pengaturan atau config.yaml)")
	}

	baseURL := strings.TrimSuffix(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.ahmadsanusi.com"
	}

	u := baseURL + endpointPath
	if len(query) > 0 {
		u += "?" + query.Encode()
	}

	ttl := time.Duration(cfg.CacheTTLMinutes) * time.Minute
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}

	islamicCacheMu.RLock()
	cached, exists := islamicCache[u]
	islamicCacheMu.RUnlock()
	if exists && len(cached.data) > 0 && time.Since(cached.fetchedAt) < ttl {
		return http.StatusOK, cached.data, nil
	}

	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return http.StatusInternalServerError, nil, err
	}
	req.Header.Set("X-API-Key", cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "nibasuperapps/1.0")

	resp, err := islamicHTTP.Do(req)
	if err != nil {
		if exists && len(cached.data) > 0 {
			return http.StatusOK, cached.data, nil
		}
		return http.StatusBadGateway, nil, fmt.Errorf("gagal terhubung ke Ahmad Sanusi Open API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return http.StatusInternalServerError, nil, fmt.Errorf("gagal membaca respons API: %w", err)
	}

	if resp.StatusCode == http.StatusOK && len(body) > 0 {
		islamicCacheMu.Lock()
		islamicCache[u] = islamicCacheEntry{
			data:      body,
			fetchedAt: time.Now(),
		}
		islamicCacheMu.Unlock()
	}

	return resp.StatusCode, body, nil
}

func proxyIslamicResponse(c echo.Context, endpointPath string, query url.Values) error {
	status, body, err := fetchIslamicAPI(endpointPath, query)
	if err != nil {
		configured := strings.TrimSpace(getEffectiveIslamicConfig(nil).APIKey) != ""
		return c.JSON(status, map[string]any{
			"configured": configured,
			"message":    err.Error(),
		})
	}
	return c.Blob(status, "application/json; charset=utf-8", body)
}

// GetMuslimStatus exposes non-sensitive configuration status for the Muslim Corner UI.
func GetMuslimStatus() echo.HandlerFunc {
	return func(c echo.Context) error {
		cfg := getEffectiveIslamicConfig(nil)
		return c.JSON(http.StatusOK, map[string]any{
			"configured":  strings.TrimSpace(cfg.APIKey) != "",
			"provider":    "Ahmad Sanusi Open API",
			"sholat_kode": cfg.SholatKode,
			"has_coords":  cfg.Latitude != "" && cfg.Longitude != "",
		})
	}
}

// GetDailyPrayers replaces the legacy equran.id handler with Ahmad Sanusi Open API.
// If the optional query parameter `q` is provided, searches prayers; otherwise lists categories/prayers.
func GetDailyPrayers() echo.HandlerFunc {
	return func(c echo.Context) error {
		q := strings.TrimSpace(c.QueryParam("q"))
		if q != "" {
			vals := url.Values{}
			vals.Set("q", q)
			return proxyIslamicResponse(c, "/v1/doa/search", vals)
		}
		return proxyIslamicResponse(c, "/v1/doa/kategori", nil)
	}
}

func GetMuslimDoaCategories() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyIslamicResponse(c, "/v1/doa/kategori", nil)
	}
}

func GetMuslimDoaByCategory() echo.HandlerFunc {
	return func(c echo.Context) error {
		slug := strings.TrimSpace(c.Param("slug"))
		if slug == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Kategori doa wajib diisi"})
		}
		return proxyIslamicResponse(c, "/v1/doa/kategori/"+url.PathEscape(slug), nil)
	}
}

func SearchMuslimDoa() echo.HandlerFunc {
	return func(c echo.Context) error {
		q := strings.TrimSpace(c.QueryParam("q"))
		vals := url.Values{}
		if q != "" {
			vals.Set("q", q)
		}
		return proxyIslamicResponse(c, "/v1/doa/search", vals)
	}
}

func GetMuslimDoaDetail() echo.HandlerFunc {
	return func(c echo.Context) error {
		id := strings.TrimSpace(c.Param("id"))
		if id == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "ID doa wajib diisi"})
		}
		return proxyIslamicResponse(c, "/v1/doa/"+url.PathEscape(id), nil)
	}
}

func GetMuslimQuranDaily() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyIslamicResponse(c, "/v1/quran/daily", nil)
	}
}

func GetMuslimQuranSurahs() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyIslamicResponse(c, "/v1/quran/surah", nil)
	}
}

func GetMuslimQuranSurahAyahs() echo.HandlerFunc {
	return func(c echo.Context) error {
		surahID := strings.TrimSpace(c.Param("id"))
		if surahID == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nomor surah wajib diisi"})
		}
		return proxyIslamicResponse(c, "/v1/quran/surah/"+url.PathEscape(surahID)+"/ayat", nil)
	}
}

func GetMuslimQuranSurahAudio() echo.HandlerFunc {
	return func(c echo.Context) error {
		surahID := strings.TrimSpace(c.Param("id"))
		if surahID == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"message": "Nomor surah wajib diisi"})
		}
		return proxyIslamicResponse(c, "/v1/quran/audio/surah/"+url.PathEscape(surahID), nil)
	}
}

func GetMuslimHaditsDaily() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyIslamicResponse(c, "/v1/hadits/daily", nil)
	}
}

func GetMuslimPrayerSchedule() echo.HandlerFunc {
	return func(c echo.Context) error {
		cfg := getEffectiveIslamicConfig(nil)
		vals := url.Values{}
		if tgl := strings.TrimSpace(c.QueryParam("tanggal")); tgl != "" {
			vals.Set("tanggal", tgl)
		}
		if cfg.Latitude != "" && cfg.Longitude != "" {
			vals.Set("lat", cfg.Latitude)
			vals.Set("lon", cfg.Longitude)
			return proxyIslamicResponse(c, "/v1/sholat/koordinat", vals)
		}
		kode := strings.TrimSpace(c.QueryParam("kode"))
		if kode == "" {
			kode = cfg.SholatKode
		}
		return proxyIslamicResponse(c, "/v1/sholat/"+url.PathEscape(kode), vals)
	}
}

// GetMuslimPrayerMonth returns a full month of daily prayer times by fanning
// out cached requests per date (capped concurrency) to Ahmad Sanusi Open API.
func GetMuslimPrayerMonth() echo.HandlerFunc {
	return func(c echo.Context) error {
		cfg := getEffectiveIslamicConfig(nil)
		if strings.TrimSpace(cfg.APIKey) == "" {
			return c.JSON(http.StatusServiceUnavailable, map[string]any{
				"configured": false,
				"message":    "API Key Ahmad Sanusi belum diatur di config.yaml (islamic_api.api_key)",
			})
		}

		now := time.Now()
		year := now.Year()
		month := int(now.Month())
		if y := strings.TrimSpace(c.QueryParam("year")); y != "" {
			if _, err := fmt.Sscanf(y, "%d", &year); err != nil || year < 2000 || year > 2100 {
				year = now.Year()
			}
		}
		if m := strings.TrimSpace(c.QueryParam("month")); m != "" {
			if _, err := fmt.Sscanf(m, "%d", &month); err != nil || month < 1 || month > 12 {
				month = int(now.Month())
			}
		}

		daysInMonth := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
		days := make([]json.RawMessage, daysInMonth)
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		var firstErr error
		var errMu sync.Mutex

		for d := 1; d <= daysInMonth; d++ {
			wg.Add(1)
			go func(day int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				dateStr := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
				vals := url.Values{}
				vals.Set("tanggal", dateStr)

				var path string
				if cfg.Latitude != "" && cfg.Longitude != "" {
					vals.Set("lat", cfg.Latitude)
					vals.Set("lon", cfg.Longitude)
					path = "/v1/sholat/koordinat"
				} else {
					path = "/v1/sholat/" + url.PathEscape(cfg.SholatKode)
				}

				status, body, err := fetchIslamicAPI(path, vals)
				if err != nil || status != http.StatusOK {
					errMu.Lock()
					if firstErr == nil {
						if err != nil {
							firstErr = err
						} else {
							firstErr = fmt.Errorf("HTTP %d untuk %s", status, dateStr)
						}
					}
					errMu.Unlock()
					return
				}

				var wrap struct {
					Data json.RawMessage `json:"data"`
				}
				if json.Unmarshal(body, &wrap) == nil && len(wrap.Data) > 0 {
					days[day-1] = wrap.Data
				}
			}(d)
		}
		wg.Wait()

		filtered := make([]json.RawMessage, 0, daysInMonth)
		for _, item := range days {
			if len(item) > 0 {
				filtered = append(filtered, item)
			}
		}
		if len(filtered) == 0 && firstErr != nil {
			return c.JSON(http.StatusBadGateway, map[string]any{
				"configured": true,
				"message":    firstErr.Error(),
			})
		}

		return c.JSON(http.StatusOK, map[string]any{
			"status": "success",
			"year":   year,
			"month":  month,
			"days":   filtered,
		})
	}
}

func GetMuslimQibla() echo.HandlerFunc {
	return func(c echo.Context) error {
		cfg := getEffectiveIslamicConfig(nil)
		if cfg.Latitude != "" && cfg.Longitude != "" {
			vals := url.Values{}
			vals.Set("lat", cfg.Latitude)
			vals.Set("lon", cfg.Longitude)
			return proxyIslamicResponse(c, "/v1/sholat/kiblat/koordinat", vals)
		}
		return proxyIslamicResponse(c, "/v1/sholat/kiblat/"+url.PathEscape(cfg.SholatKode), nil)
	}
}

func GetMuslimCalendarToday() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyIslamicResponse(c, "/v1/kalender/hari-ini", nil)
	}
}

func GetMuslimFastingSchedule() echo.HandlerFunc {
	return func(c echo.Context) error {
		return proxyIslamicResponse(c, "/v1/kalender/puasa", nil)
	}
}
