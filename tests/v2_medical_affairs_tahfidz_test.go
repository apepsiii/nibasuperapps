package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/handler"
)

func loginStudentCookie(t *testing.T, e *echo.Echo, nis, pin string) *http.Cookie {
	t.Helper()
	form := url.Values{"nis": {nis}, "pin": {pin}}
	req := httptest.NewRequest(http.MethodPost, "/api/student/login", strings.NewReader(form.Encode()))
	req.RemoteAddr = "10.30.2.10:12345"
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e)
	req.AddCookie(csrfCK)
	req.Header.Set("X-CSRF-Token", csrfTok)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "student login failed: %s", rec.Body.String())
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == handler.StudentSessionCookie && ck.Value != "" {
			return ck
		}
	}
	t.Fatalf("missing student session cookie")
	return nil
}

func TestV2Epic5_Medical_EkskulConcurrency_Registers_Disciplinary_Tahfidz_And_Profile360(t *testing.T) {
	t.Setenv("WELLBEING_ENCRYPTION_KEY", generateTestHexKey32(t))

	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	superCK := mustLoginSuperAdmin(t, e)

	pass := "Ep5Pass#2026!"
	createRoleUserViaAPI(t, e, superCK, "ep5_bendahara", "Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, superCK, "ep5_uks", "Petugas UKS", pass, []string{"uks"}, true)
	createRoleUserViaAPI(t, e, superCK, "ep5_kesiswaan", "Waka Kesiswaan", pass, []string{"kesiswaan"}, true)
	createRoleUserViaAPI(t, e, superCK, "ep5_bk", "Guru BK", pass, []string{"bk"}, true)

	bendaharaCK, _, _ := loginTestUser(t, e, "ep5_bendahara", pass)
	uksCK, _, _ := loginTestUser(t, e, "ep5_uks", pass)
	kesiswaanCK, _, _ := loginTestUser(t, e, "ep5_kesiswaan", pass)
	bkCK, _, _ := loginTestUser(t, e, "ep5_bk", pass)

	// Seed class, staff, and 8 students (setupTestApp already seeds an active academic_years row)
	var ayID int
	if qErr := app.DB.QueryRow(`SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&ayID); qErr != nil || ayID <= 0 {
		resAY, ayErr := app.DB.Exec(`INSERT INTO academic_years (name, semester, is_active) VALUES ('2026/2027', 1, 1)`)
		require.NoError(t, ayErr)
		rawAY, _ := resAY.LastInsertId()
		ayID = int(rawAY)
	}
	resCls, err := app.DB.Exec(`INSERT INTO classes (name, grade_level) VALUES ('XI RPL 2', 'XI')`)
	require.NoError(t, err)
	clsID, _ := resCls.LastInsertId()

	tHash, _ := bcrypt.GenerateFromPassword([]byte("guru123"), bcrypt.DefaultCost)
	resStaff, err := app.DB.Exec(`INSERT INTO staff (nip, name, role, password) VALUES ('199011', 'Ustadz Farhan', 'Guru Tahfidz', ?)`, string(tHash))
	require.NoError(t, err)
	staffID, _ := resStaff.LastInsertId()
	teacherCK := loginTestTeacher(t, e, "199011", "guru123")

	studentPINHash, _ := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
	studentIDs := make([]int, 0, 8)
	for i := 1; i <= 8; i++ {
		resStu, err := app.DB.Exec(`
			INSERT INTO students (rfid_uid, nis, name, parent_phone, class_id, status, password)
			VALUES (?, ?, ?, '6281234567890', ?, 'active', ?)
		`, fmt.Sprintf("RF-EP5-%d", i), fmt.Sprintf("2610%d", i), fmt.Sprintf("Siswa Uji %d", i), clsID, string(studentPINHash))
		require.NoError(t, err)
		sid, _ := resStu.LastInsertId()
		studentIDs = append(studentIDs, int(sid))
	}
	targetStudentID := studentIDs[0]

	// =========================================================================
	// 1. V2-020: Medical Centre (UKS) & Exemptions RBAC
	// =========================================================================
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/medical/profiles", bendaharaCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/medical/profiles", superCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodPost, "/admin/medical/visits", bendaharaCK, map[string]any{
		"student_id": targetStudentID, "complaints": "Tes",
	}, true).Code)

	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodPut, fmt.Sprintf("/admin/medical/profiles/%d", targetStudentID), uksCK, map[string]any{
		"blood_type":            "O",
		"rhesus":                "+",
		"allergies":             "Alergi Kacang Parah",
		"chronic_conditions":    "Asma Ringan",
		"medication_permission": true,
		"emergency_notes":       "Siapkan inhaler di ruang UKS",
	}, true).Code)

	visitRec := doAuthRequest(t, e, http.MethodPost, "/admin/medical/visits", uksCK, map[string]any{
		"student_id":      targetStudentID,
		"complaints":      "Pusing di bengkel praktik",
		"vital_signs":     "37.9C",
		"treatment_given": "Istirahat dan air putih",
		"outcome":         "rest_at_uks",
		"notify_parent":   true,
	}, true)
	require.Equal(t, http.StatusCreated, visitRec.Code, visitRec.Body.String())

	today := time.Now().Format("2006-01-02")
	nextWeek := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	exRec := doAuthRequest(t, e, http.MethodPost, "/admin/medical/exemptions", uksCK, map[string]any{
		"student_id":      targetStudentID,
		"exemption_scope": "pjok",
		"start_date":      today,
		"end_date":        nextWeek,
		"reason":          "Pemulihan cedera pergelangan kaki",
	}, true)
	require.Equal(t, http.StatusCreated, exRec.Code, exRec.Body.String())

	// Verify VIEW_SENSITIVE logged when UKS reads medical profile
	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/medical/profiles/%d", targetStudentID), uksCK, nil, true).Code)
	var medAuditCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM unified_audit_logs WHERE action = 'VIEW_SENSITIVE' AND module = 'medical' AND student_id = ?`, targetStudentID).Scan(&medAuditCnt))
	assert.GreaterOrEqual(t, medAuditCnt, 1)

	// =========================================================================
	// 2. V2-021: Ekskul Berkuota Anti-Overbook (Concurrency Test) + Kohort + SP
	// =========================================================================
	resEk, err := app.DB.Exec(`INSERT INTO extracurriculars (name, coach_staff_id, is_active, max_quota) VALUES ('Robotik SMK', ?, 1, 2)`, staffID)
	require.NoError(t, err)
	ekskulID, _ := resEk.LastInsertId()

	// Fire 8 concurrent enrollment requests for max_quota = 2 -> exactly 2 must succeed!
	var wg sync.WaitGroup
	var mu sync.Mutex
	successCount := 0
	quotaFullCount := 0
	for _, sid := range studentIDs {
		wg.Add(1)
		go func(studentID int) {
			defer wg.Done()
			rec := doAuthRequest(t, e, http.MethodPost, "/admin/pastoral/extracurriculars/enroll", kesiswaanCK, map[string]any{
				"extracurricular_id": ekskulID,
				"student_id":         studentID,
				"academic_year_id":   ayID,
			}, true)
			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			case http.StatusCreated:
				successCount++
			case http.StatusConflict:
				quotaFullCount++
			}
		}(sid)
	}
	wg.Wait()

	assert.Equal(t, 2, successCount, "exactly 2 enrollments must succeed under max_quota=2")
	assert.Equal(t, 6, quotaFullCount, "remaining 6 concurrent enrollments must receive 409 Conflict")

	var activeEnrolled int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM extracurricular_enrollments WHERE extracurricular_id = ? AND status = 'active'`, ekskulID).Scan(&activeEnrolled))
	assert.Equal(t, 2, activeEnrolled)

	// Ensure targetStudentID is enrolled (withdraw one if needed, then enroll targetStudentID) and mark attendance
	var firstEnrollID int
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM extracurricular_enrollments WHERE extracurricular_id = ? AND status = 'active' ORDER BY id ASC LIMIT 1`, ekskulID).Scan(&firstEnrollID))
	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/pastoral/extracurriculars/enrollments/%d/withdraw", firstEnrollID), kesiswaanCK, nil, true).Code)

	// Now enroll targetStudentID (unless already the 2nd enrolled)
	enrollTarget := doAuthRequest(t, e, http.MethodPost, "/admin/pastoral/extracurriculars/enroll", kesiswaanCK, map[string]any{
		"extracurricular_id": ekskulID, "student_id": targetStudentID, "academic_year_id": ayID,
	}, true)
	assert.Contains(t, []int{http.StatusCreated, http.StatusConflict}, enrollTarget.Code)

	attRec := doAuthRequest(t, e, http.MethodPost, "/admin/pastoral/extracurriculars/attendances", kesiswaanCK, map[string]any{
		"extracurricular_id": ekskulID,
		"session_date":       today,
		"items": []map[string]any{
			{"student_id": targetStudentID, "status": "H", "notes": "Aktif praktik"},
		},
	}, true)
	require.Equal(t, http.StatusOK, attRec.Code, attRec.Body.String())

	// Custom Register (KIP_PIP)
	var kipRegID int
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM custom_registers WHERE code = 'KIP_PIP'`).Scan(&kipRegID))
	require.Equal(t, http.StatusCreated, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/pastoral/registers/%d/members", kipRegID), kesiswaanCK, map[string]any{
		"student_id": targetStudentID, "notes": "Tahap 1 2026",
	}, true).Code)

	// Disciplinary Action (SP1) & Bendahara isolation
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/pastoral/disciplinary", bendaharaCK, nil, true).Code)
	spRec := doAuthRequest(t, e, http.MethodPost, "/admin/pastoral/disciplinary", kesiswaanCK, map[string]any{
		"student_id":    targetStudentID,
		"action_type":   "sp1",
		"letter_number": "SP1/2026/009",
		"start_date":    today,
		"reason":        "Peringatan disiplin khusus tes",
	}, true)
	require.Equal(t, http.StatusCreated, spRec.Code, spRec.Body.String())

	// =========================================================================
	// 3. V2-022: Tahfidz & Mutabaah (Guru + Student Portal + Profile 360°)
	// =========================================================================
	// Teacher logs Ziyadah & Mutabaah
	require.Equal(t, http.StatusCreated, doAuthRequest(t, e, http.MethodPost, "/api/guru/tahfidz/logs", teacherCK, map[string]any{
		"student_id":      targetStudentID,
		"recorded_date":   today,
		"surah_name":      "An-Naba",
		"ayat_start":      1,
		"ayat_end":        15,
		"juz":             30,
		"submission_type": "ziyadah",
		"quality_grade":   "Mumtaz",
	}, true).Code)

	require.Equal(t, http.StatusCreated, doAuthRequest(t, e, http.MethodPost, "/api/guru/tahfidz/logs", teacherCK, map[string]any{
		"student_id":      targetStudentID,
		"recorded_date":   today,
		"surah_name":      "Sholat Dhuha & Tilawah Pagi",
		"submission_type": "mutabaah",
		"quality_grade":   "Tuntas",
	}, true).Code)

	// Student Portal GET /api/student/tahfidz
	stuCK := loginStudentCookie(t, e, "26101", "123456")
	stuThRec := doAuthRequest(t, e, http.MethodGet, "/api/student/tahfidz", stuCK, nil, true)
	require.Equal(t, http.StatusOK, stuThRec.Code, stuThRec.Body.String())

	var stuThPayload struct {
		Success bool `json:"success"`
		Data    struct {
			TotalEntries  int `json:"total_entries"`
			TotalAyat     int `json:"total_ayat"`
			ZiyadahCount  int `json:"ziyadah_count"`
			MutabaahCount int `json:"mutabaah_count"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(stuThRec.Body.Bytes(), &stuThPayload))
	assert.Equal(t, 2, stuThPayload.Data.TotalEntries)
	assert.Equal(t, 15, stuThPayload.Data.TotalAyat)
	assert.Equal(t, 1, stuThPayload.Data.ZiyadahCount)
	assert.Equal(t, 1, stuThPayload.Data.MutabaahCount)

	// Seed a Wellbeing Tier 3 case on targetStudentID to test Profile 360° leak protection
	bkUserID := 0
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM users WHERE username = 'wb_bk1' OR username = 'ep5_bk' ORDER BY id DESC LIMIT 1`).Scan(&bkUserID))
	require.Equal(t, http.StatusCreated, doAuthRequest(t, e, http.MethodPost, "/admin/wellbeing/cases", bkCK, map[string]any{
		"student_id":        targetStudentID,
		"category":          "safeguarding",
		"sensitivity_tier":  3,
		"summary_neutral":   "Rahasia Safeguarding 360",
		"initial_note_body": "Detail sangat rahasia BK",
	}, true).Code)

	// =========================================================================
	// 4. Profile 360° Server-Side Projection & Privacy Leak Verification
	// =========================================================================
	api360 := fmt.Sprintf("/api/v2/students/%d/profile360", targetStudentID)
	html360 := fmt.Sprintf("/admin/student/%d", targetStudentID)

	// Bendahara & Superadmin: ZERO leak of Wellbeing, Medical, Exemptions, Disciplinary
	for _, restrictedCK := range []*http.Cookie{bendaharaCK, superCK} {
		recJSON := doAuthRequest(t, e, http.MethodGet, api360, restrictedCK, nil, true)
		require.Equal(t, http.StatusOK, recJSON.Code)
		body := recJSON.Body.String()
		assert.NotContains(t, body, "Rahasia Safeguarding 360")
		assert.NotContains(t, body, "Alergi Kacang Parah")
		assert.NotContains(t, body, "Pusing di bengkel praktik")
		assert.NotContains(t, body, "Pemulihan cedera pergelangan kaki")

		recHTML := doAuthRequest(t, e, http.MethodGet, html360, restrictedCK, nil, false)
		require.Equal(t, http.StatusOK, recHTML.Code)
		htmlStr := recHTML.Body.String()
		assert.NotContains(t, htmlStr, "profile360-wellbeing-panel")
		assert.NotContains(t, htmlStr, "profile360-medical-panel")
		assert.NotContains(t, htmlStr, "profile360-exemptions-panel")
		assert.NotContains(t, htmlStr, "Alergi Kacang Parah")
	}

	// Kesiswaan: sees Tahfidz, Disciplinary, CustomRegisters, Extracurriculars, Exemptions;
	// MUST NOT see Wellbeing Tier 3 or UKS visit complaints!
	kesRec := doAuthRequest(t, e, http.MethodGet, api360, kesiswaanCK, nil, true)
	require.Equal(t, http.StatusOK, kesRec.Code)
	kesBody := kesRec.Body.String()
	assert.Contains(t, kesBody, "An-Naba")
	assert.Contains(t, kesBody, "SP1/2026/009")
	assert.Contains(t, kesBody, "KIP_PIP")
	assert.NotContains(t, kesBody, "Rahasia Safeguarding 360")
	assert.NotContains(t, kesBody, "Pusing di bengkel praktik")

	// UKS: sees Medical + UKS visits + Exemptions; MUST NOT see Wellbeing or Disciplinary!
	uksRec := doAuthRequest(t, e, http.MethodGet, api360, uksCK, nil, true)
	require.Equal(t, http.StatusOK, uksRec.Code)
	uksBody := uksRec.Body.String()
	assert.Contains(t, uksBody, "Alergi Kacang Parah")
	assert.Contains(t, uksBody, "Pusing di bengkel praktik")
	assert.Contains(t, uksBody, "Pemulihan cedera pergelangan kaki")
	assert.NotContains(t, uksBody, "Rahasia Safeguarding 360")
	assert.NotContains(t, uksBody, "SP1/2026/009")

	// BK (lead counselor on Tier 3): sees Wellbeing Tier 3 + Emergency Allergies + Tahfidz;
	// MUST NOT see UKS visit log complaints (only medical.emergency.read, not medical.records.read)!
	bkRec := doAuthRequest(t, e, http.MethodGet, api360, bkCK, nil, true)
	require.Equal(t, http.StatusOK, bkRec.Code)
	bkBody := bkRec.Body.String()
	assert.Contains(t, bkBody, "Rahasia Safeguarding 360")
	assert.Contains(t, bkBody, "Alergi Kacang Parah")
	assert.NotContains(t, bkBody, "Pusing di bengkel praktik")
}
