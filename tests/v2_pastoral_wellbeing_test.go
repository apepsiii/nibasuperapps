package tests

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func generateTestHexKey32(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	_, err := rand.Read(buf)
	require.NoError(t, err)
	return hex.EncodeToString(buf)
}

func TestV2Wellbeing_3Tier_AES256GCM_ACL_And_AuditIsolation(t *testing.T) {
	keyHex := generateTestHexKey32(t)
	t.Setenv("WELLBEING_ENCRYPTION_KEY", keyHex)

	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	superCK := mustLoginSuperAdmin(t, e)

	pass := "WbSec#2026!"
	createRoleUserViaAPI(t, e, superCK, "wb_bendahara", "Staf Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, superCK, "wb_waka", "Waka Kesiswaan", pass, []string{"kesiswaan"}, true)
	createRoleUserViaAPI(t, e, superCK, "wb_kepsek", "Kepala Sekolah", pass, []string{"kepsek"}, true)
	bk1ID := createRoleUserViaAPI(t, e, superCK, "wb_bk1", "Konselor BK Utama", pass, []string{"bk"}, true)
	bk2ID := createRoleUserViaAPI(t, e, superCK, "wb_bk2", "Konselor BK Kedua", pass, []string{"bk"}, true)
	bendaharaID := 0
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM users WHERE username = 'wb_bendahara'`).Scan(&bendaharaID))
	kepsekID := 0
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM users WHERE username = 'wb_kepsek'`).Scan(&kepsekID))

	bendaharaCK, bCode, _ := loginTestUser(t, e, "wb_bendahara", pass)
	require.Equal(t, http.StatusSeeOther, bCode)
	wakaCK, wCode, _ := loginTestUser(t, e, "wb_waka", pass)
	require.Equal(t, http.StatusSeeOther, wCode)
	kepsekCK, kCode, _ := loginTestUser(t, e, "wb_kepsek", pass)
	require.Equal(t, http.StatusSeeOther, kCode)
	bk1CK, bk1Code, _ := loginTestUser(t, e, "wb_bk1", pass)
	require.Equal(t, http.StatusSeeOther, bk1Code)
	bk2CK, bk2Code, _ := loginTestUser(t, e, "wb_bk2", pass)
	require.Equal(t, http.StatusSeeOther, bk2Code)

	resStu, err := app.DB.Exec(`INSERT INTO students (rfid_uid, nis, name, status) VALUES ('RF-WB-1', '26001', 'Alya Putri', 'active')`)
	require.NoError(t, err)
	stuID, _ := resStu.LastInsertId()

	// 1. Superadmin IT & Bendahara must have ZERO access (403 Forbidden) to Wellbeing routes.
	for _, ck := range []*http.Cookie{superCK, bendaharaCK} {
		assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, "/admin/wellbeing/cases", ck, nil, true).Code)
		assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodPost, "/admin/wellbeing/cases", ck, map[string]any{
			"student_id": stuID, "category": "family", "sensitivity_tier": 1,
		}, true).Code)
	}

	// 2. BK1 creates Tier 1, Tier 2, and Tier 3 (Safeguarding) cases.
	t1Rec := doAuthRequest(t, e, http.MethodPost, "/admin/wellbeing/cases", bk1CK, map[string]any{
		"student_id":        stuID,
		"category":          "academic_stress",
		"sensitivity_tier":  1,
		"summary_neutral":   "Pendampingan penyesuaian jadwal belajar",
		"initial_note_body": "Siswa perlu pembinaan manajemen waktu.",
	}, true)
	require.Equal(t, http.StatusCreated, t1Rec.Code, t1Rec.Body.String())

	t2Rec := doAuthRequest(t, e, http.MethodPost, "/admin/wellbeing/cases", bk1CK, map[string]any{
		"student_id":        stuID,
		"category":          "family",
		"sensitivity_tier":  2,
		"summary_neutral":   "Dalam pendampingan konseling BK",
		"initial_note_body": "Sesi konseling pribadi terkait kondisi keluarga.",
	}, true)
	require.Equal(t, http.StatusCreated, t2Rec.Code, t2Rec.Body.String())

	secretTier3 := "KASUS PERLINDUNGAN ANAK RAHASIA: Indikasi kekerasan domestik."
	t3Rec := doAuthRequest(t, e, http.MethodPost, "/admin/wellbeing/cases", bk1CK, map[string]any{
		"student_id":             stuID,
		"category":               "safeguarding",
		"sensitivity_tier":       3,
		"lead_counselor_user_id": bk1ID,
		"summary_neutral":        "Penanganan prioritas tim safeguarding",
		"initial_note_body":      secretTier3,
		"initial_follow_up":      "Koordinasi dinas perlindungan anak",
	}, true)
	require.Equal(t, http.StatusCreated, t3Rec.Code, t3Rec.Body.String())

	var parseID = func(body []byte) int {
		var p struct {
			Data struct {
				Case struct {
					ID int `json:"id"`
				} `json:"case"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(body, &p))
		return p.Data.Case.ID
	}
	t1ID := parseID(t1Rec.Body.Bytes())
	t2ID := parseID(t2Rec.Body.Bytes())
	t3ID := parseID(t3Rec.Body.Bytes())

	// 3. Verify Tier 3 note is encrypted at rest in SQLite (no plaintext in raw DB).
	var storedBody string
	var isEnc int
	require.NoError(t, app.DB.QueryRow(`SELECT note_body, is_encrypted FROM wellbeing_notes WHERE case_id = ?`, t3ID).Scan(&storedBody, &isEnc))
	assert.Equal(t, 1, isEnc)
	assert.Contains(t, storedBody, "v1:")
	assert.NotContains(t, storedBody, "kekerasan domestik")

	// 4. Verify BK1 reads decrypted Tier 3 plaintext + generates VIEW_SENSITIVE audit entry.
	bk1Detail := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), bk1CK, nil, true)
	require.Equal(t, http.StatusOK, bk1Detail.Code)
	assert.Contains(t, bk1Detail.Body.String(), secretTier3)

	var viewAuditCnt int
	require.NoError(t, app.DB.QueryRow(`
		SELECT COUNT(*) FROM unified_audit_logs
		WHERE actor_id = ? AND action = 'VIEW_SENSITIVE' AND module = 'wellbeing' AND entity_id = ?
	`, bk1ID, t3ID).Scan(&viewAuditCnt))
	assert.GreaterOrEqual(t, viewAuditCnt, 1)

	// 5. Waka (non-ACL) can read Tier 1, MUST get 403 on Tier 2 and Tier 3.
	assert.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t1ID), wakaCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t2ID), wakaCK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), wakaCK, nil, true).Code)

	// 6. BK2 (even with wellbeing.safeguarding.read) MUST get 403 on Tier 3 until explicitly added to ACL.
	bk2Denied := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), bk2CK, nil, true)
	assert.Equal(t, http.StatusForbidden, bk2Denied.Code)

	var deniedCnt int
	require.NoError(t, app.DB.QueryRow(`
		SELECT COUNT(*) FROM unified_audit_logs
		WHERE actor_id = ? AND action = 'ACCESS_DENIED' AND module = 'wellbeing' AND entity_id = ?
	`, bk2ID, t3ID).Scan(&deniedCnt))
	assert.GreaterOrEqual(t, deniedCnt, 1)

	// 7. Kepsek cannot read Tier 3 before ACL, and Bendahara cannot be granted ACL.
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), kepsekCK, nil, true).Code)
	grantBendahara := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/wellbeing/cases/%d/acl", t3ID), bk1CK, map[string]any{
		"user_id": bendaharaID, "access_level": "read",
	}, true)
	assert.Equal(t, http.StatusForbidden, grantBendahara.Code, "bendahara must never be eligible for Safeguarding ACL")

	// Grant read ACL to Kepsek and read ACL to BK2 -> both can read, neither can write notes.
	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/wellbeing/cases/%d/acl", t3ID), bk1CK, map[string]any{
		"user_id": kepsekID, "access_level": "read",
	}, true).Code)
	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/wellbeing/cases/%d/acl", t3ID), bk1CK, map[string]any{
		"user_id": bk2ID, "access_level": "read",
	}, true).Code)

	kepsekOK := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), kepsekCK, nil, true)
	assert.Equal(t, http.StatusOK, kepsekOK.Code)
	assert.Contains(t, kepsekOK.Body.String(), secretTier3)

	bk2OK := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), bk2CK, nil, true)
	assert.Equal(t, http.StatusOK, bk2OK.Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/wellbeing/cases/%d/notes", t3ID), bk2CK, map[string]any{
		"note_type": "counseling", "note_body": "Attempt write with read ACL",
	}, true).Code)

	// Revoke BK2 ACL -> blocked again with 403.
	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodDelete, fmt.Sprintf("/admin/wellbeing/cases/%d/acl/%d", t3ID, bk2ID), bk1CK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), bk2CK, nil, true).Code)

	// 8. Fail-closed test: if encryption key is cleared or changed, reading Tier 3 fails closed (never returns ciphertext).
	t.Setenv("WELLBEING_ENCRYPTION_KEY", "")
	failClosedRec := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/wellbeing/cases/%d", t3ID), bk1CK, nil, true)
	assert.Equal(t, http.StatusInternalServerError, failClosedRec.Code)
	assert.NotContains(t, failClosedRec.Body.String(), "v1:")
	assert.NotContains(t, failClosedRec.Body.String(), secretTier3)
}
