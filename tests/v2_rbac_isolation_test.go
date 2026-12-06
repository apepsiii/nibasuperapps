package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/config"
	appMiddleware "nibasuperapps/internal/middleware"
	"nibasuperapps/internal/router"
)

func bootTestRouter(t *testing.T, app *TestApp) *echo.Echo {
	t.Helper()
	e := echo.New()
	router.RegisterRoutes(e, app.DB, os.DirFS("."), app)
	return e
}

func fetchCSRFCookieAndToken(t *testing.T, e *echo.Echo, cookies ...*http.Cookie) (*http.Cookie, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "csrf_token" {
			return ck, ck.Value
		}
	}
	t.Fatalf("expected csrf_token cookie from GET /login")
	return nil, ""
}

var loginTestIPSeq uint32

func loginTestUser(t *testing.T, e *echo.Echo, username, password string) (*http.Cookie, int, string) {
	t.Helper()
	seq := atomic.AddUint32(&loginTestIPSeq, 1)
	form := url.Values{
		"username": {username},
		"password": {password},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(form.Encode()))
	req.RemoteAddr = fmt.Sprintf("10.20.%d.%d:12345", (seq/250)%250+1, seq%250+1)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	var sessionCookie *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == config.GetCookieName() && ck.Value != "" {
			sessionCookie = ck
			break
		}
	}
	return sessionCookie, rec.Code, rec.Header().Get("Location")
}

func mustLoginSuperAdmin(t *testing.T, e *echo.Echo) *http.Cookie {
	t.Helper()
	strongPass := "Sup3rAdmin#V2!2026"
	cfg := config.GetConfig()
	origPass := cfg.Auth.AdminPass
	cfg.Auth.AdminPass = strongPass
	t.Cleanup(func() {
		cfg.Auth.AdminPass = origPass
	})

	sess, code, loc := loginTestUser(t, e, config.GetAdminUser(), strongPass)
	require.Equal(t, http.StatusSeeOther, code)
	require.Equal(t, "/admin", loc)
	require.NotNil(t, sess, "superadmin session cookie must be set")
	return sess
}

func doAuthRequest(t *testing.T, e *echo.Echo, method, path string, sessionCookie *http.Cookie, bodyObj any, acceptJSON bool) *httptest.ResponseRecorder {
	t.Helper()
	var bodyReader *bytes.Reader
	if bodyObj != nil {
		raw, err := json.Marshal(bodyObj)
		require.NoError(t, err)
		bodyReader = bytes.NewReader(raw)
	} else {
		bodyReader = bytes.NewReader(nil)
	}

	req := httptest.NewRequest(method, path, bodyReader)
	if bodyObj != nil {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	if acceptJSON {
		req.Header.Set("Accept", echo.MIMEApplicationJSON)
	}
	if sessionCookie != nil {
		req.AddCookie(sessionCookie)
	}

	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		csrfCookie, csrfToken := fetchCSRFCookieAndToken(t, e, sessionCookie)
		req.AddCookie(csrfCookie)
		req.Header.Set("X-CSRF-Token", csrfToken)
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func createRoleUserViaAPI(t *testing.T, e *echo.Echo, adminCookie *http.Cookie, username, fullName, password string, roleCodes []string, active bool) int {
	t.Helper()
	rec := doAuthRequest(t, e, http.MethodPost, "/admin/iam/users", adminCookie, map[string]any{
		"username":   username,
		"full_name":  fullName,
		"email":      username + "@smkniba.sch.id",
		"password":   password,
		"is_active":  active,
		"role_codes": roleCodes,
	}, true)
	require.Equal(t, http.StatusCreated, rec.Code, "failed creating user %s: %s", username, rec.Body.String())

	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	require.Greater(t, resp.Data.ID, 0)
	return resp.Data.ID
}

func TestV2IAM_MultiUserLoginAndControlPanelLifecycle(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	adminCookie := mustLoginSuperAdmin(t, e)

	// 1. Create active user with role bendahara and an inactive user
	pass := "R0lePass#2026!"
	bendaharaID := createRoleUserViaAPI(t, e, adminCookie, "user_bendahara", "Ibu Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, adminCookie, "user_inactive", "Staf Nonaktif", pass, []string{"tu"}, false)

	// 2. Inactive user cannot log in
	inactCookie, inactCode, inactLoc := loginTestUser(t, e, "user_inactive", pass)
	assert.Nil(t, inactCookie)
	assert.Equal(t, http.StatusSeeOther, inactCode)
	assert.Contains(t, inactLoc, "error=inactive")

	// 3. Active bendahara user logs in cleanly and sees its resolved IAM roles/permissions
	bendaharaCookie, bCode, bLoc := loginTestUser(t, e, "user_bendahara", pass)
	require.Equal(t, http.StatusSeeOther, bCode)
	require.Equal(t, "/admin", bLoc)
	require.NotNil(t, bendaharaCookie)

	meRec := doAuthRequest(t, e, http.MethodGet, "/admin/iam/me", bendaharaCookie, nil, true)
	require.Equal(t, http.StatusOK, meRec.Code)
	var meResp struct {
		Data struct {
			Username    string   `json:"username"`
			PrimaryRole string   `json:"primary_role"`
			Roles       []string `json:"roles"`
			Permissions []string `json:"permissions"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(meRec.Body.Bytes(), &meResp))
	assert.Equal(t, "user_bendahara", meResp.Data.Username)
	assert.Contains(t, meResp.Data.Roles, "bendahara")
	assert.Contains(t, meResp.Data.Permissions, "finance.invoices.read")
	assert.NotContains(t, meResp.Data.Permissions, "wellbeing.counseling.read")

	// 4. Superadmin can list users, update user, update role permissions, and list keyset audit logs
	listRec := doAuthRequest(t, e, http.MethodGet, "/admin/iam/users", adminCookie, nil, true)
	require.Equal(t, http.StatusOK, listRec.Code)
	assert.Contains(t, listRec.Body.String(), "user_bendahara")

	updRec := doAuthRequest(t, e, http.MethodPut, "/admin/iam/users/"+strconv.Itoa(bendaharaID), adminCookie, map[string]any{
		"full_name":  "Ibu Bendahara Sekolah",
		"role_codes": []string{"bendahara"},
		"is_active":  true,
	}, true)
	require.Equal(t, http.StatusOK, updRec.Code)
	assert.Contains(t, updRec.Body.String(), "Ibu Bendahara Sekolah")

	// Self-delete guard: superadmin deleting itself must return 400
	var adminID int
	err := app.DB.QueryRow("SELECT id FROM users WHERE username = ?", config.GetAdminUser()).Scan(&adminID)
	require.NoError(t, err)
	selfDelRec := doAuthRequest(t, e, http.MethodDelete, "/admin/iam/users/"+strconv.Itoa(adminID), adminCookie, nil, true)
	assert.Equal(t, http.StatusBadRequest, selfDelRec.Code)

	// Role permissions matrix read & update
	rolesRec := doAuthRequest(t, e, http.MethodGet, "/admin/iam/roles", adminCookie, nil, true)
	require.Equal(t, http.StatusOK, rolesRec.Code)
	var rolesPayload struct {
		Data struct {
			Roles []struct {
				ID          int      `json:"id"`
				Code        string   `json:"code"`
				Permissions []string `json:"permissions"`
			} `json:"roles"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rolesRec.Body.Bytes(), &rolesPayload))
	var tuRoleID int
	var tuPerms []string
	for _, r := range rolesPayload.Data.Roles {
		if r.Code == "tu" {
			tuRoleID = r.ID
			tuPerms = r.Permissions
			break
		}
	}
	require.Greater(t, tuRoleID, 0)
	permUpdRec := doAuthRequest(t, e, http.MethodPut, "/admin/iam/roles/"+strconv.Itoa(tuRoleID)+"/permissions", adminCookie, map[string]any{
		"permission_codes": tuPerms,
	}, true)
	require.Equal(t, http.StatusOK, permUpdRec.Code)

	// Audit log keyset pagination (limit=2)
	audit1 := doAuthRequest(t, e, http.MethodGet, "/admin/iam/audit-logs?limit=2", adminCookie, nil, true)
	require.Equal(t, http.StatusOK, audit1.Code)
	var auditPage1 struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
		Meta struct {
			NextCursor *int64 `json:"next_cursor"`
			HasMore    bool   `json:"has_more"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(audit1.Body.Bytes(), &auditPage1))
	require.Len(t, auditPage1.Data, 2)
	require.True(t, auditPage1.Meta.HasMore)
	require.NotNil(t, auditPage1.Meta.NextCursor)

	audit2 := doAuthRequest(t, e, http.MethodGet, "/admin/iam/audit-logs?limit=2&cursor="+strconv.FormatInt(*auditPage1.Meta.NextCursor, 10), adminCookie, nil, true)
	require.Equal(t, http.StatusOK, audit2.Code)
	var auditPage2 struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(audit2.Body.Bytes(), &auditPage2))
	require.NotEmpty(t, auditPage2.Data)
	assert.Less(t, auditPage2.Data[0].ID, auditPage1.Data[len(auditPage1.Data)-1].ID)

	// School profile & work days sync
	spRec := doAuthRequest(t, e, http.MethodPut, "/admin/school-profile", adminCookie, map[string]any{
		"npsn":                "20269999",
		"school_name":         "SMK NIBA Unggul",
		"school_status":       "Swasta",
		"accreditation_grade": "A",
		"city":                "Kab. Bogor",
		"work_days": []map[string]any{
			{"day_of_week": 1, "day_name": "Senin", "is_work_day": true, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "15:00", "departure_end": "17:30"},
			{"day_of_week": 2, "day_name": "Selasa", "is_work_day": true, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "15:00", "departure_end": "17:30"},
			{"day_of_week": 3, "day_name": "Rabu", "is_work_day": true, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "15:00", "departure_end": "17:30"},
			{"day_of_week": 4, "day_name": "Kamis", "is_work_day": true, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "15:00", "departure_end": "17:30"},
			{"day_of_week": 5, "day_name": "Jumat", "is_work_day": true, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "11:30", "departure_end": "14:00"},
			{"day_of_week": 6, "day_name": "Sabtu", "is_work_day": false, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "12:00", "departure_end": "14:00"},
			{"day_of_week": 7, "day_name": "Minggu", "is_work_day": false, "arrival_start": "06:00", "arrival_end": "07:15", "departure_start": "12:00", "departure_end": "14:00"},
		},
	}, true)
	require.Equal(t, http.StatusOK, spRec.Code, spRec.Body.String())

	var syncedWorkDays string
	err = app.DB.QueryRow("SELECT setting_value FROM school_settings WHERE setting_key = 'work_days'").Scan(&syncedWorkDays)
	require.NoError(t, err)
	assert.Equal(t, "1,2,3,4,5", syncedWorkDays)
}

func TestV2IAM_Strict403RoleIsolation(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	adminCookie := mustLoginSuperAdmin(t, e)
	pass := "Isolate#2026!"

	roles := []string{"bendahara", "sarpras", "bk", "tu", "kepsek"}
	cookies := make(map[string]*http.Cookie, len(roles))
	for _, r := range roles {
		uname := "u_" + r
		createRoleUserViaAPI(t, e, adminCookie, uname, "Pejabat "+strings.ToUpper(r), pass, []string{r}, true)
		ck, code, loc := loginTestUser(t, e, uname, pass)
		require.Equal(t, http.StatusSeeOther, code)
		require.Equal(t, "/admin", loc)
		require.NotNil(t, ck)
		cookies[r] = ck
	}

	assertAllowed := func(roleName, method, path string) {
		t.Helper()
		rec := doAuthRequest(t, e, method, path, cookies[roleName], nil, true)
		assert.NotEqual(t, http.StatusForbidden, rec.Code, "role %s should be allowed on %s %s (got 403: %s)", roleName, method, path, rec.Body.String())
		assert.NotEqual(t, http.StatusUnauthorized, rec.Code, "role %s should stay authenticated on %s %s", roleName, method, path)
	}
	assertForbiddenJSON := func(roleName, method, path string) {
		t.Helper()
		rec := doAuthRequest(t, e, method, path, cookies[roleName], nil, true)
		assert.Equal(t, http.StatusForbidden, rec.Code, "role %s must get 403 on %s %s (got %d: %s)", roleName, method, path, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "FORBIDDEN")
	}

	// Bendahara: allowed on finance invoices & payments, 403 elsewhere
	assertAllowed("bendahara", http.MethodGet, "/admin/finance/invoices")
	assertAllowed("bendahara", http.MethodPost, "/admin/finance/payments")
	assertForbiddenJSON("bendahara", http.MethodGet, "/admin/iam/users")
	assertForbiddenJSON("bendahara", http.MethodGet, "/admin/settings")
	assertForbiddenJSON("bendahara", http.MethodGet, "/admin/backup")
	assertForbiddenJSON("bendahara", http.MethodGet, "/admin/sarpras")
	assertForbiddenJSON("bendahara", http.MethodGet, "/admin/academics")

	// Browser HTML GET on /admin/settings as bendahara renders 403.html instead of JSON
	htmlForbidden := doAuthRequest(t, e, http.MethodGet, "/admin/settings", cookies["bendahara"], nil, false)
	assert.Equal(t, http.StatusForbidden, htmlForbidden.Code)
	assert.Contains(t, htmlForbidden.Body.String(), "ERROR 403")

	// Sarpras: allowed on sarpras & schedules, 403 on finance & IAM
	assertAllowed("sarpras", http.MethodGet, "/admin/sarpras")
	assertAllowed("sarpras", http.MethodGet, "/admin/schedules")
	assertForbiddenJSON("sarpras", http.MethodGet, "/admin/finance/invoices")
	assertForbiddenJSON("sarpras", http.MethodGet, "/admin/iam/users")

	// BK: allowed on points, 403 on finance, sarpras & IAM
	assertAllowed("bk", http.MethodGet, "/admin/points")
	assertForbiddenJSON("bk", http.MethodGet, "/admin/finance/invoices")
	assertForbiddenJSON("bk", http.MethodGet, "/admin/sarpras")
	assertForbiddenJSON("bk", http.MethodGet, "/admin/iam/users")

	// TU: allowed on settings & academics, 403 on finance payments, IAM & backup
	assertAllowed("tu", http.MethodGet, "/admin/settings")
	assertAllowed("tu", http.MethodGet, "/admin/academics")
	assertForbiddenJSON("tu", http.MethodPost, "/admin/finance/payments")
	assertForbiddenJSON("tu", http.MethodGet, "/admin/iam/users")
	assertForbiddenJSON("tu", http.MethodGet, "/admin/backup")

	// Kepsek: allowed on audit logs & finance ledger, 403 on IAM user management & finance payments
	assertAllowed("kepsek", http.MethodGet, "/admin/iam/audit-logs")
	assertAllowed("kepsek", http.MethodGet, "/admin/finance/ledger")
	assertForbiddenJSON("kepsek", http.MethodGet, "/admin/iam/users")
	assertForbiddenJSON("kepsek", http.MethodPost, "/admin/finance/payments")
}

func TestV2IAM_PrivacyWall_WellbeingAndMedical(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	e.GET("/admin/test-wellbeing", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"ok": "counseling"})
	}, appMiddleware.AdminAuth(app.DB), appMiddleware.RequirePermission(app.DB, "wellbeing.counseling.read"))
	e.GET("/admin/test-medical", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"ok": "medical"})
	}, appMiddleware.AdminAuth(app.DB), appMiddleware.RequirePermission(app.DB, "medical.records.read"))

	adminCookie := mustLoginSuperAdmin(t, e)
	pass := "PrivWall#2026!"

	createRoleUserViaAPI(t, e, adminCookie, "p_bendahara", "Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, adminCookie, "p_bk", "Guru BK", pass, []string{"bk"}, true)
	createRoleUserViaAPI(t, e, adminCookie, "p_uks", "Petugas UKS", pass, []string{"uks"}, true)

	bendaharaCK, _, _ := loginTestUser(t, e, "p_bendahara", pass)
	bkCK, _, _ := loginTestUser(t, e, "p_bk", pass)
	uksCK, _, _ := loginTestUser(t, e, "p_uks", pass)

	// Superadmin is blocked from BOTH wellbeing & medical (strict zero-privilege privacy wall)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/test-wellbeing", adminCookie, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/test-medical", adminCookie, nil, true).Code)

	// Bendahara is blocked from BOTH
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/test-wellbeing", bendaharaCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/test-medical", bendaharaCK, nil, true).Code)

	// BK sees wellbeing ONLY, blocked from medical
	assert.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, "/admin/test-wellbeing", bkCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/test-medical", bkCK, nil, true).Code)

	// UKS sees medical ONLY, blocked from wellbeing
	assert.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, "/admin/test-medical", uksCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/test-wellbeing", uksCK, nil, true).Code)

	// Verify ACCESS_DENIED entries were audited into unified_audit_logs
	var deniedCount int
	err := app.DB.QueryRow("SELECT COUNT(*) FROM unified_audit_logs WHERE action = 'ACCESS_DENIED'").Scan(&deniedCount)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, deniedCount, 6)
}
