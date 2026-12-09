package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestERPImprovementsV3_IDCardQR_FeeCode_DisciplinaryCRUD_HRDocUpdate_SystemReset(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	// Seed class, student, and staff
	resCls, err := app.DB.Exec(`INSERT INTO classes (name, grade_level) VALUES ('XII RPL 1', 'XII')`)
	require.NoError(t, err)
	clsID, _ := resCls.LastInsertId()

	resStu, err := app.DB.Exec(`
		INSERT INTO students (rfid_uid, nis, nisn, name, class_id, status)
		VALUES ('RF-V3-001', '26001', '0088776655', 'Nadia Putri', ?, 'active')
	`, clsID)
	require.NoError(t, err)
	stuID, _ := resStu.LastInsertId()

	resStaff, err := app.DB.Exec(`INSERT INTO staff (nip, name, role, password) VALUES ('198801012015011001', 'Pak Budi Santoso', 'Guru Produktif', 'hash')`)
	require.NoError(t, err)
	staffID, _ := resStaff.LastInsertId()

	// 1. Student ID Card QR must render data:image/png;base64 and NOT #ZgotmplZ
	idCardRec := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/student/idcard/%d", stuID), adminCK, nil, false)
	require.Equal(t, http.StatusOK, idCardRec.Code, idCardRec.Body.String())
	idCardHTML := idCardRec.Body.String()
	assert.Contains(t, idCardHTML, "data:image/png;base64,")
	assert.NotContains(t, idCardHTML, "#ZgotmplZ")

	// 2. Finance Fee Type unique code enforcement
	ft1Rec := doAuthRequest(t, e, http.MethodPost, "/admin/finance/fee-types", adminCK, map[string]any{
		"code":           "spp-bulanan",
		"name":           "SPP Bulanan 2026",
		"default_amount": 350000,
		"is_recurring":   true,
	}, true)
	require.Equal(t, http.StatusCreated, ft1Rec.Code, ft1Rec.Body.String())
	var ft1Resp struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(ft1Rec.Body.Bytes(), &ft1Resp))
	assert.Equal(t, "SPP-BULANAN", ft1Resp.Code)

	ftDupRec := doAuthRequest(t, e, http.MethodPost, "/admin/finance/fee-types", adminCK, map[string]any{
		"code":           "SPP-BULANAN",
		"name":           "Duplikat SPP",
		"default_amount": 400000,
		"is_recurring":   true,
	}, true)
	assert.Equal(t, http.StatusConflict, ftDupRec.Code, ftDupRec.Body.String())

	// 3. Pastoral Disciplinary Create -> Update (with evidence_url & document_url) -> Delete
	discCreateRec := doAuthRequest(t, e, http.MethodPost, "/admin/pastoral/disciplinary", adminCK, map[string]any{
		"student_id":    stuID,
		"action_type":   "SP1",
		"reason":        "Terlambat 5x berturut-turut",
		"start_date":    "2026-08-10",
		"issued_date":   "2026-08-10",
		"academic_year": "2026/2027",
		"evidence_url":  "/uploads/bukti1.jpg",
		"document_url":  "/uploads/sp1.pdf",
	}, true)
	require.Equal(t, http.StatusCreated, discCreateRec.Code, discCreateRec.Body.String())
	var discCreateResp struct {
		Data struct {
			ID          int64  `json:"id"`
			EvidenceURL string `json:"evidence_url"`
			DocumentURL string `json:"document_url"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(discCreateRec.Body.Bytes(), &discCreateResp))
	require.NotZero(t, discCreateResp.Data.ID)
	assert.Equal(t, "/uploads/bukti1.jpg", discCreateResp.Data.EvidenceURL)
	assert.Equal(t, "/uploads/sp1.pdf", discCreateResp.Data.DocumentURL)

	discUpdRec := doAuthRequest(t, e, http.MethodPut, fmt.Sprintf("/admin/pastoral/disciplinary/%d", discCreateResp.Data.ID), adminCK, map[string]any{
		"student_id":    stuID,
		"action_type":   "SP2",
		"reason":        "Revisi alasan SP2",
		"start_date":    "2026-08-11",
		"issued_date":   "2026-08-11",
		"academic_year": "2026/2027",
		"status":        "active",
		"evidence_url":  "/uploads/bukti2.jpg",
		"document_url":  "/uploads/sp2.pdf",
	}, true)
	require.Equal(t, http.StatusOK, discUpdRec.Code, discUpdRec.Body.String())

	var updatedType, updatedEv string
	err = app.DB.QueryRow(`SELECT action_type, COALESCE(evidence_url,'') FROM student_disciplinary_actions WHERE id = ?`, discCreateResp.Data.ID).Scan(&updatedType, &updatedEv)
	require.NoError(t, err)
	assert.Equal(t, "sp2", updatedType)
	assert.Equal(t, "/uploads/bukti2.jpg", updatedEv)

	discDelRec := doAuthRequest(t, e, http.MethodDelete, fmt.Sprintf("/admin/pastoral/disciplinary/%d", discCreateResp.Data.ID), adminCK, nil, true)
	require.Equal(t, http.StatusOK, discDelRec.Code, discDelRec.Body.String())

	// 4. HR Staff Document Create -> Update
	hrDocCreateRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/hr/staff/%d/documents", staffID), adminCK, map[string]any{
		"doc_type": "SK_GTT",
		"title":    "SK Mengajar Ganjil",
		"file_url": "/uploads/sk_awal.pdf",
	}, true)
	require.Equal(t, http.StatusCreated, hrDocCreateRec.Code, hrDocCreateRec.Body.String())
	var hrDocResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(hrDocCreateRec.Body.Bytes(), &hrDocResp))
	require.NotZero(t, hrDocResp.Data.ID)

	hrDocUpdRec := doAuthRequest(t, e, http.MethodPut, fmt.Sprintf("/admin/hr/staff/%d/documents/%d", staffID, hrDocResp.Data.ID), adminCK, map[string]any{
		"doc_type": "SK_TETAP",
		"title":    "SK Mengajar Revisi",
		"file_url": "/uploads/sk_revisi.pdf",
	}, true)
	require.Equal(t, http.StatusOK, hrDocUpdRec.Code, hrDocUpdRec.Body.String())

	var docTitle, docFile string
	err = app.DB.QueryRow(`SELECT title, file_url FROM staff_documents WHERE id = ?`, hrDocResp.Data.ID).Scan(&docTitle, &docFile)
	require.NoError(t, err)
	assert.Equal(t, "SK Mengajar Revisi", docTitle)
	assert.Equal(t, "/uploads/sk_revisi.pdf", docFile)

	// 5. Settings Multi-Choice Reset Data: reject bad confirmation, succeed on exact "DELETE"
	_, err = app.DB.Exec(`INSERT INTO student_achievement_points (student_id, points, description, recorded_by, academic_year) VALUES (?, 50, 'Prestasi Uji', 'admin', '2026/2027')`, stuID)
	require.NoError(t, err)

	badResetRec := doAuthRequest(t, e, http.MethodPost, "/admin/settings/reset-data", adminCK, map[string]any{
		"targets":      []string{"points"},
		"confirmation": "HAPUS",
	}, true)
	assert.Equal(t, http.StatusBadRequest, badResetRec.Code, badResetRec.Body.String())

	okResetRec := doAuthRequest(t, e, http.MethodPost, "/admin/settings/reset-data", adminCK, map[string]any{
		"targets":      []string{"points"},
		"confirmation": "DELETE",
	}, true)
	require.Equal(t, http.StatusOK, okResetRec.Code, okResetRec.Body.String())

	var pointCnt, studentCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_achievement_points`).Scan(&pointCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM students`).Scan(&studentCnt))
	assert.Equal(t, 0, pointCnt, "points table should be cleared")
	assert.Equal(t, 1, studentCnt, "students table must NOT be cleared when only points target was selected")
}
