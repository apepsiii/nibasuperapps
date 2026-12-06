package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestV2Profile360_ServerSideProjection_And_AuditLog(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "Pr0j3ct#2026!"
	createRoleUserViaAPI(t, e, adminCK, "p360_bendahara", "Ibu Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, adminCK, "p360_bk", "Ibu Konselor BK", pass, []string{"bk"}, true)

	bendaharaCK, bCode, _ := loginTestUser(t, e, "p360_bendahara", pass)
	require.Equal(t, http.StatusSeeOther, bCode)
	bkCK, bkCode, _ := loginTestUser(t, e, "p360_bk", pass)
	require.Equal(t, http.StatusSeeOther, bkCode)

	// Seed student, attendance, pastoral points, and finance invoice/payment/savings
	resCls, err := app.DB.Exec(`INSERT INTO classes (name, grade_level) VALUES ('XI TKJ 1', 'XI')`)
	require.NoError(t, err)
	clsID, _ := resCls.LastInsertId()

	resStu, err := app.DB.Exec(`
		INSERT INTO students (rfid_uid, nis, nisn, name, class_id, status)
		VALUES ('RF-360-1', '25001', '0099887766', 'Raka Wijaya', ?, 'active')
	`, clsID)
	require.NoError(t, err)
	stuID, _ := resStu.LastInsertId()

	today := time.Now().Format("2006-01-02")
	_, err = app.DB.Exec(`
		INSERT INTO attendance_logs (student_id, rfid_uid, user_name, user_type, status, timestamp, date, method)
		VALUES (?, 'RF-360-1', 'Raka Wijaya', 'Siswa', 'Hadir', ?, ?, 'RFID')
	`, stuID, today+" 06:50:00", today)
	require.NoError(t, err)

	_, err = app.DB.Exec(`
		INSERT INTO student_achievement_points (student_id, points, description, recorded_by, academic_year)
		VALUES (?, 25, 'Juara Lomba LKS Nasional', 'kesiswaan', '2026/2027')
	`, stuID)
	require.NoError(t, err)

	_, err = app.DB.Exec(`
		INSERT INTO student_violation_points (student_id, points, description, recorded_by, academic_year)
		VALUES (?, 10, 'Terlambat Apel Pagi Khusus', 'kesiswaan', '2026/2027')
	`, stuID)
	require.NoError(t, err)

	resFT, err := app.DB.Exec(`INSERT INTO fee_types (name, default_amount) VALUES ('SPP Bulanan', 350000)`)
	require.NoError(t, err)
	ftID, _ := resFT.LastInsertId()

	_, err = app.DB.Exec(`
		INSERT INTO student_invoices (invoice_no, student_id, class_id, academic_year, fee_type_id, period, amount, paid_amount, status)
		VALUES ('INV-360-001', ?, ?, '2026/2027', ?, '2026-12', 350000, 0, 'unpaid')
	`, stuID, clsID, ftID)
	require.NoError(t, err)

	_, err = app.DB.Exec(`INSERT INTO student_savings_accounts (student_id, balance) VALUES (?, 500000)`, stuID)
	require.NoError(t, err)

	_, err = app.DB.Exec(`
		INSERT INTO payment_transactions (receipt_no, student_id, total_amount, method, paid_at)
		VALUES ('KW-360-99', ?, 150000, 'qris', ?)
	`, stuID, today+" 09:00:00")
	require.NoError(t, err)

	apiPath := fmt.Sprintf("/api/v2/students/%d/profile360", stuID)
	htmlPath := fmt.Sprintf("/admin/student/%d", stuID)

	// 1. Bendahara requests Profile 360° JSON:
	//    Must receive finance (350000 unpaid, 500000 savings), MUST NOT receive pastoral/wellbeing/medical/academic/buku_induk.
	bJSONRec := doAuthRequest(t, e, http.MethodGet, apiPath, bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, bJSONRec.Code, bJSONRec.Body.String())

	var bPayload struct {
		Success bool `json:"success"`
		Data    struct {
			ProjectedDomains []string `json:"projected_domains"`
			Finance          *struct {
				UnpaidAmount   float64 `json:"unpaid_amount"`
				SavingsBalance float64 `json:"savings_balance"`
			} `json:"finance"`
			Pastoral     any `json:"pastoral"`
			Wellbeing    any `json:"wellbeing"`
			Medical      any `json:"medical"`
			Academic     any `json:"academic"`
			BukuInduk    any `json:"buku_induk_summary"`
			SevenDayFeed []struct {
				Domain string `json:"domain"`
				Title  string `json:"title"`
			} `json:"seven_day_feed"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(bJSONRec.Body.Bytes(), &bPayload))
	require.True(t, bPayload.Success)
	require.NotNil(t, bPayload.Data.Finance)
	assert.Equal(t, float64(350000), bPayload.Data.Finance.UnpaidAmount)
	assert.Equal(t, float64(500000), bPayload.Data.Finance.SavingsBalance)
	assert.Nil(t, bPayload.Data.Pastoral, "bendahara must not receive pastoral data")
	assert.Nil(t, bPayload.Data.Wellbeing, "bendahara must not receive wellbeing data")
	assert.Nil(t, bPayload.Data.Medical, "bendahara must not receive medical data")
	assert.Nil(t, bPayload.Data.Academic, "bendahara must not receive academic data")
	assert.Nil(t, bPayload.Data.BukuInduk, "bendahara must not receive buku_induk data")
	for _, ev := range bPayload.Data.SevenDayFeed {
		assert.Equal(t, "finance", ev.Domain, "bendahara 7-day feed must only expose permitted finance events")
	}
	assert.NotContains(t, bJSONRec.Body.String(), "Juara Lomba LKS Nasional")

	// Bendahara requests HTML /admin/student/:id -> pastoral/wellbeing/medical panels must NOT exist in HTML
	bHTMLRec := doAuthRequest(t, e, http.MethodGet, htmlPath, bendaharaCK, nil, false)
	require.Equal(t, http.StatusOK, bHTMLRec.Code)
	bHTML := bHTMLRec.Body.String()
	assert.Contains(t, bHTML, "profile360-finance-panel")
	assert.NotContains(t, bHTML, "profile360-wellbeing-panel")
	assert.NotContains(t, bHTML, "profile360-medical-panel")
	assert.NotContains(t, bHTML, "Juara Lomba LKS Nasional")

	// 2. BK Counselor requests Profile 360° JSON:
	//    Must receive pastoral + attendance + buku_induk + wellbeing + emergency medical, MUST NOT receive finance!
	bkJSONRec := doAuthRequest(t, e, http.MethodGet, apiPath, bkCK, nil, true)
	require.Equal(t, http.StatusOK, bkJSONRec.Code, bkJSONRec.Body.String())

	var bkPayload struct {
		Data struct {
			Finance   any `json:"finance"`
			Pastoral  *struct {
				AchievementPoints int `json:"achievement_points"`
				ViolationPoints   int `json:"violation_points"`
			} `json:"pastoral"`
			Wellbeing    any `json:"wellbeing"`
			Medical      any `json:"medical"`
			SevenDayFeed []struct {
				Domain string `json:"domain"`
			} `json:"seven_day_feed"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(bkJSONRec.Body.Bytes(), &bkPayload))
	assert.Nil(t, bkPayload.Data.Finance, "BK role must not receive finance data")
	require.NotNil(t, bkPayload.Data.Pastoral)
	assert.Equal(t, 25, bkPayload.Data.Pastoral.AchievementPoints)
	assert.Equal(t, 10, bkPayload.Data.Pastoral.ViolationPoints)
	assert.NotNil(t, bkPayload.Data.Wellbeing)
	assert.NotNil(t, bkPayload.Data.Medical)
	assert.NotContains(t, bkJSONRec.Body.String(), "KW-360-99")
	for _, ev := range bkPayload.Data.SevenDayFeed {
		assert.NotEqual(t, "finance", ev.Domain, "BK 7-day feed must never leak finance events")
	}

	// 3. Superadmin (IT) requests Profile 360°:
	//    Must have ZERO access to wellbeing and medical (RBAC_AND_PRIVACY_DESIGN.md Lapis 2)
	supJSONRec := doAuthRequest(t, e, http.MethodGet, apiPath, adminCK, nil, true)
	require.Equal(t, http.StatusOK, supJSONRec.Code)
	var supPayload struct {
		Data struct {
			Finance   any `json:"finance"`
			Pastoral  any `json:"pastoral"`
			Wellbeing any `json:"wellbeing"`
			Medical   any `json:"medical"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(supJSONRec.Body.Bytes(), &supPayload))
	assert.NotNil(t, supPayload.Data.Finance)
	assert.NotNil(t, supPayload.Data.Pastoral)
	assert.Nil(t, supPayload.Data.Wellbeing, "superadmin IT must have zero-access to wellbeing")
	assert.Nil(t, supPayload.Data.Medical, "superadmin IT must have zero-access to medical")

	// 4. Verify VIEW_SENSITIVE audit log entries recorded for student_profile_360
	var viewAuditCnt int
	require.NoError(t, app.DB.QueryRow(`
		SELECT COUNT(*) FROM unified_audit_logs
		WHERE action = 'VIEW_SENSITIVE' AND entity_type = 'student_profile_360' AND student_id = ?
	`, stuID).Scan(&viewAuditCnt))
	assert.GreaterOrEqual(t, viewAuditCnt, 3, "every sensitive Profile 360 read must be audited")
}
