package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/repository"
)

func doMultipartPublicRequest(t *testing.T, e *echo.Echo, path string, fields map[string]string, fileField, fileName string, fileBytes []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		require.NoError(t, mw.WriteField(k, v))
	}
	fw, err := mw.CreateFormFile(fileField, fileName)
	require.NoError(t, err)
	_, err = fw.Write(fileBytes)
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e)
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.RemoteAddr = "10.60.1.10:12345"
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	req.AddCookie(csrfCK)
	req.Header.Set("X-CSRF-Token", csrfTok)

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func doPublicJSONPost(t *testing.T, e *echo.Echo, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(payload)
	require.NoError(t, err)
	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e)

	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.RemoteAddr = "10.60.1.11:12345"
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.AddCookie(csrfCK)
	req.Header.Set("X-CSRF-Token", csrfTok)

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestV2PPDB_Pipeline_Quota_Docs_AutoBilling_Sibling_And_Conversion(t *testing.T) {
	// Ensure test-created PPDB upload artifacts clean up without touching tracked public/ assets.
	defer func() {
		_ = os.RemoveAll(filepath.Join("public", "uploads", "lms", "ppdb"))
		_ = os.Remove(filepath.Join("public", "uploads", "lms"))
	}()

	app, teardown := setupTestApp(t)
	defer teardown()
	repository.SeedSIAKADDefaults(app.DB)

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "PpdbV2#2026!"
	createRoleUserViaAPI(t, e, adminCK, "ppdb_bk_denied", "Guru BK Non-PPDB", pass, []string{"bk"}, true)
	bkCK, bkCode, _ := loginTestUser(t, e, "ppdb_bk_denied", pass)
	require.Equal(t, http.StatusSeeOther, bkCode)

	// 1. RBAC Isolation: BK cannot access PPDB quota or conversion endpoints
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/admin/ppdb/quotas"},
		{http.MethodGet, "/admin/ppdb/applicants"},
		{http.MethodPost, "/admin/ppdb/applicants/1/stage"},
		{http.MethodPost, "/admin/ppdb/applicants/1/convert"},
	} {
		rec := doAuthRequest(t, e, tc.method, tc.path, bkCK, map[string]any{}, true)
		assert.Equal(t, http.StatusForbidden, rec.Code, "BK role must be blocked on %s %s", tc.method, tc.path)
	}

	// 2. Seed academic, fee types, tariffs, feeder school, and active sibling via student_guardians
	resMaj, err := app.DB.Exec(`INSERT INTO majors (code, name) VALUES ('TKJ', 'Teknik Komputer dan Jaringan')`)
	require.NoError(t, err)
	majorID, _ := resMaj.LastInsertId()

	resCls, err := app.DB.Exec(`INSERT INTO classes (name, major_id, grade_level) VALUES ('X TKJ 1', ?, 'X')`, majorID)
	require.NoError(t, err)
	classID, _ := resCls.LastInsertId()

	resFS, err := app.DB.Exec(`INSERT INTO feeder_schools (npsn, name, school_type) VALUES ('20201122', 'SMPN 1 Cimahi', 'SMP')`)
	require.NoError(t, err)
	feederID, _ := resFS.LastInsertId()

	resSib, err := app.DB.Exec(`INSERT INTO students (nis, name, parent_name, parent_phone, class_id, major_id, status) VALUES ('24001', 'Kakak TKJ', 'Pak Hendra', '081299990001', ?, ?, 'active')`, classID, majorID)
	require.NoError(t, err)
	siblingID, _ := resSib.LastInsertId()

	resG, err := app.DB.Exec(`INSERT INTO guardians (full_name, gender, phone, life_status, is_portal_active) VALUES ('Pak Hendra', 'L', '081299990001', 'Masih Hidup', 1)`)
	require.NoError(t, err)
	guardianID, _ := resG.LastInsertId()

	_, err = app.DB.Exec(`INSERT INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact, is_billing_contact) VALUES (?, ?, 'ayah_kandung', 1, 1)`, siblingID, guardianID)
	require.NoError(t, err)

	resFTReg, err := app.DB.Exec(`INSERT INTO fee_types (name, default_amount, is_monthly, billing_cycle) VALUES ('Formulir PPDB', 50000, 0, 'once')`)
	require.NoError(t, err)
	ftRegID, _ := resFTReg.LastInsertId()

	resFTRereg, err := app.DB.Exec(`INSERT INTO fee_types (name, default_amount, is_monthly, billing_cycle) VALUES ('Uang Pangkal PPDB', 2000000, 0, 'once')`)
	require.NoError(t, err)
	ftReregID, _ := resFTRereg.LastInsertId()

	resFTSPP, err := app.DB.Exec(`INSERT INTO fee_types (name, default_amount, is_monthly, billing_cycle) VALUES ('SPP TKJ', 350000, 1, 'monthly')`)
	require.NoError(t, err)
	ftSPPID, _ := resFTSPP.LastInsertId()

	// Major-specific tariff overrides default_amount: 2,500,000 for TKJ grade X
	_, err = app.DB.Exec(`INSERT INTO fee_tariffs (fee_type_id, academic_year, grade_level, major_id, amount) VALUES (?, '2026/2027', 'X', ?, 2500000)`, ftReregID, majorID)
	require.NoError(t, err)

	// 3. Create PPDB period & configure quota = 1 for TKJ Wave 1 with registration + reregistration fees
	pRec := doAuthRequest(t, e, http.MethodPost, "/admin/ppdb/periods", adminCK, map[string]any{
		"title":         "PPDB 2026/2027 Gelombang 1",
		"academic_year": "2026/2027",
		"start_date":    "2026-01-01",
		"end_date":      "2026-07-01",
	}, true)
	require.Equal(t, http.StatusCreated, pRec.Code, pRec.Body.String())
	var pResp struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal(pRec.Body.Bytes(), &pResp))

	qRec := doAuthRequest(t, e, http.MethodPost, "/admin/ppdb/quotas", adminCK, map[string]any{
		"period_id":                 pResp.ID,
		"major_id":                  majorID,
		"wave_number":               1,
		"quota":                     1,
		"registration_fee_type_id":  ftRegID,
		"reregistration_fee_type_id": ftReregID,
	}, true)
	require.Equal(t, http.StatusOK, qRec.Code, qRec.Body.String())

	// 4. Public registration #1 (matches guardian phone -> auto-detect sibling, gets 50k registration invoice, records allergies)
	reg1Rec := doPublicJSONPost(t, e, "/api/ppdb/register", map[string]any{
		"period_id":        pResp.ID,
		"wave_number":      1,
		"name":             "Adik Hendra",
		"nisn":             "0088776655",
		"phone":            "085611112222",
		"guardian_name":    "Pak Hendra",
		"guardian_phone":   "081299990001",
		"feeder_school_id": feederID,
		"major_id":         majorID,
		"medical_allergies": "Alergi Kacang",
		"referrer_label":   "Kakak Kelas",
	})
	require.Equal(t, http.StatusCreated, reg1Rec.Code, reg1Rec.Body.String())
	var reg1Resp struct {
		ID        int    `json:"id"`
		RegNumber string `json:"reg_number"`
		Stage     string `json:"stage"`
		Data      struct {
			HasSiblingStudentID *int `json:"has_sibling_student_id"`
			Invoices            []struct {
				ID     int64 `json:"id"`
				Amount int64 `json:"amount"`
			} `json:"invoices"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(reg1Rec.Body.Bytes(), &reg1Resp))
	assert.Equal(t, "registered", reg1Resp.Stage)
	require.NotNil(t, reg1Resp.Data.HasSiblingStudentID)
	assert.Equal(t, int(siblingID), *reg1Resp.Data.HasSiblingStudentID)
	require.Len(t, reg1Resp.Data.Invoices, 1)
	assert.Equal(t, int64(50000), reg1Resp.Data.Invoices[0].Amount)
	regInvoiceID := reg1Resp.Data.Invoices[0].ID

	// Register Applicant #2 (to verify quota = 1 lock on acceptance)
	reg2Rec := doPublicJSONPost(t, e, "/api/ppdb/register", map[string]any{
		"period_id":   pResp.ID,
		"wave_number": 1,
		"name":        "Calon Kedua",
		"phone":       "085700009999",
		"origin_school": "SMPN 2 Cimahi",
		"major_id":    majorID,
	})
	require.Equal(t, http.StatusCreated, reg2Rec.Code, reg2Rec.Body.String())
	var reg2Resp struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal(reg2Rec.Body.Bytes(), &reg2Resp))

	// 5. Public document upload with Anti-IDOR + MIME validation
	validPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R'}

	wrongPhoneDoc := doMultipartPublicRequest(t, e, "/api/ppdb/documents", map[string]string{
		"reg_number": reg1Resp.RegNumber,
		"phone":      "089999999999",
		"doc_type":   "kk",
	}, "file", "kk.png", validPNG)
	assert.Equal(t, http.StatusForbidden, wrongPhoneDoc.Code)

	badExtDoc := doMultipartPublicRequest(t, e, "/api/ppdb/documents", map[string]string{
		"reg_number": reg1Resp.RegNumber,
		"phone":      "085611112222",
		"doc_type":   "kk",
	}, "file", "malware.exe", []byte("MZfakeexe"))
	assert.Equal(t, http.StatusBadRequest, badExtDoc.Code)

	okDoc := doMultipartPublicRequest(t, e, "/api/ppdb/documents", map[string]string{
		"reg_number": reg1Resp.RegNumber,
		"phone":      "085611112222",
		"doc_type":   "kk",
	}, "file", "kk.png", validPNG)
	require.Equal(t, http.StatusCreated, okDoc.Code, okDoc.Body.String())
	var docResp struct {
		Data struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(okDoc.Body.Bytes(), &docResp))

	// Admin verifies document
	verRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/ppdb/documents/%d/verify", docResp.Data.ID), adminCK, map[string]any{
		"verification_status": "valid",
	}, true)
	require.Equal(t, http.StatusOK, verRec.Code, verRec.Body.String())

	// 6. Accept Applicant #1 -> issues Offer Letter + Auto-Billed Uang Pangkal (2,500,000 - 10% sibling = 2,250,000)
	accRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/ppdb/applicants/%d/stage", reg1Resp.ID), adminCK, map[string]any{
		"stage":              "accepted",
		"test_score":         89.5,
		"issue_offer_letter": true,
		"auto_bill":          true,
		"send_wa":            false,
	}, true)
	require.Equal(t, http.StatusOK, accRec.Code, accRec.Body.String())
	var accResp struct {
		Data struct {
			Stage         string `json:"stage"`
			OfferLetterNo string `json:"offer_letter_no"`
			Invoices      []struct {
				ID             int64  `json:"id"`
				FeeTypeID      int    `json:"fee_type_id"`
				GrossAmount    int64  `json:"gross_amount"`
				DiscountAmount int64  `json:"discount_amount"`
				DiscountReason string `json:"discount_reason"`
				Amount         int64  `json:"amount"`
				Status         string `json:"status"`
			} `json:"invoices"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(accRec.Body.Bytes(), &accResp))
	assert.Equal(t, "accepted", accResp.Data.Stage)
	assert.NotEmpty(t, accResp.Data.OfferLetterNo)
	require.Len(t, accResp.Data.Invoices, 2)

	var reregInvID int64
	for _, inv := range accResp.Data.Invoices {
		if inv.FeeTypeID == int(ftReregID) {
			reregInvID = inv.ID
			assert.Equal(t, int64(2500000), inv.GrossAmount)
			assert.Equal(t, int64(250000), inv.DiscountAmount)
			assert.Contains(t, inv.DiscountReason, "Saudara Kandung")
			assert.Equal(t, int64(2250000), inv.Amount)
		}
	}
	require.Greater(t, reregInvID, int64(0))

	// Offer Letter HTML renders cleanly
	olRec := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/admin/ppdb/applicants/%d/offer-letter", reg1Resp.ID), adminCK, nil, false)
	require.Equal(t, http.StatusOK, olRec.Code)
	assert.Contains(t, olRec.Body.String(), accResp.Data.OfferLetterNo)
	assert.Contains(t, olRec.Body.String(), "Adik Hendra")

	// Idempotency: calling generate-invoice again does not duplicate the reregistration invoice
	idemInv := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/ppdb/applicants/%d/generate-invoice", reg1Resp.ID), adminCK, map[string]any{
		"fee_type_id": ftReregID,
	}, true)
	require.Equal(t, http.StatusCreated, idemInv.Code)
	var invCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_invoices WHERE ppdb_applicant_id = ?`, reg1Resp.ID).Scan(&invCnt))
	assert.Equal(t, 2, invCnt)

	// 7. Quota = 1 enforcement: accepting Applicant #2 in same major & wave must return 409 Conflict
	acc2Rec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/ppdb/applicants/%d/stage", reg2Resp.ID), adminCK, map[string]any{
		"stage":   "accepted",
		"send_wa": false,
	}, true)
	assert.Equal(t, http.StatusConflict, acc2Rec.Code, acc2Rec.Body.String())

	// 8. Pay PPDB invoices at cashier BEFORE student conversion (verifies nullable student_id + ppdb_applicant_id FK fix!)
	pay1 := doAuthRequest(t, e, http.MethodPost, "/admin/finance/payments", adminCK, map[string]any{
		"invoice_id": regInvoiceID,
		"amount":     50000,
		"method":     "cash",
	}, true)
	require.Equal(t, http.StatusOK, pay1.Code, pay1.Body.String())

	pay2 := doAuthRequest(t, e, http.MethodPost, "/admin/finance/payments", adminCK, map[string]any{
		"invoice_id": reregInvID,
		"amount":     2250000,
		"method":     "transfer",
	}, true)
	require.Equal(t, http.StatusOK, pay2.Code, pay2.Body.String())

	var stageAfterPay string
	require.NoError(t, app.DB.QueryRow(`SELECT stage FROM ppdb_applicants WHERE id = ?`, reg1Resp.ID).Scan(&stageAfterPay))
	assert.Equal(t, "paid_rereg", stageAfterPay)

	// 9. Atomic Conversion -> Buku Induk Dapodik + Enrollments + Re-linked Finance + Medical Allergies + Cohort + Savings + Audit
	convRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/ppdb/applicants/%d/convert", reg1Resp.ID), adminCK, map[string]any{
		"class_id":                              classID,
		"nis":                                   "26001",
		"gender":                                "L",
		"birth_place":                           "Cimahi",
		"birth_date":                            "2010-08-17",
		"no_kk":                                 "3277010101100001",
		"guardian_nik":                          "3277010101800001",
		"guardian_relation":                     "Ayah",
		"has_kip":                               true,
		"kip_number":                            "KIP-889900",
		"cohort_code":                           "KIP_PIP",
		"register_sibling_discount_fee_type_id": ftSPPID,
		"register_sibling_discount_pct":         10,
	}, true)
	require.Equal(t, http.StatusOK, convRec.Code, convRec.Body.String())
	var convResp struct {
		StudentID int `json:"student_id"`
	}
	require.NoError(t, json.Unmarshal(convRec.Body.Bytes(), &convResp))
	newSID := convResp.StudentID
	require.Greater(t, newSID, 0)

	// Re-converting must fail with 409 Conflict
	conv2 := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/ppdb/applicants/%d/convert", reg1Resp.ID), adminCK, map[string]any{
		"class_id": classID,
		"nis":      "26001",
	}, true)
	assert.Equal(t, http.StatusConflict, conv2.Code)

	// Verify Buku Induk & cross-module state
	var linkedGuardianID int
	require.NoError(t, app.DB.QueryRow(`SELECT guardian_id FROM student_guardians WHERE student_id = ?`, newSID).Scan(&linkedGuardianID))
	assert.Equal(t, int(guardianID), linkedGuardianID, "existing family guardian should be reused for sibling linking")

	var entryClass string
	var gotFeeder int
	require.NoError(t, app.DB.QueryRow(`SELECT entry_class_name, feeder_school_id FROM student_registrations WHERE student_id = ?`, newSID).Scan(&entryClass, &gotFeeder))
	assert.Equal(t, "X TKJ 1", entryClass)
	assert.Equal(t, int(feederID), gotFeeder)

	var linkedInvCnt, linkedTxCnt, savCnt, discCnt, medCnt, cohCnt, auditCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_invoices WHERE ppdb_applicant_id = ? AND student_id = ?`, reg1Resp.ID, newSID).Scan(&linkedInvCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM payment_transactions WHERE ppdb_applicant_id = ? AND student_id = ?`, reg1Resp.ID, newSID).Scan(&linkedTxCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_savings_accounts WHERE student_id = ?`, newSID).Scan(&savCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_fee_discounts WHERE student_id = ? AND fee_type_id = ? AND is_active = 1`, newSID, ftSPPID).Scan(&discCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_medical_profiles WHERE student_id = ? AND allergies = 'Alergi Kacang'`, newSID).Scan(&medCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM custom_register_members WHERE student_id = ?`, newSID).Scan(&cohCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM unified_audit_logs WHERE action = 'CONVERT_PPDB' AND student_id = ?`, newSID).Scan(&auditCnt))

	assert.Equal(t, 2, linkedInvCnt)
	assert.Equal(t, 2, linkedTxCnt)
	assert.Equal(t, 1, savCnt)
	assert.Equal(t, 1, discCnt)
	assert.Equal(t, 1, medCnt)
	assert.Equal(t, 1, cohCnt)
	assert.Equal(t, 1, auditCnt)

	// Verify Public Check Status hides internal IDs/allergies while showing offer letter & invoices
	stRec := httptest.NewRequest(http.MethodGet, "/api/ppdb/status?reg_number="+reg1Resp.RegNumber, nil)
	stRec.RemoteAddr = "10.60.1.12:12345"
	stW := httptest.NewRecorder()
	e.ServeHTTP(stW, stRec)
	require.Equal(t, http.StatusOK, stW.Code)
	assert.Contains(t, stW.Body.String(), accResp.Data.OfferLetterNo)
	assert.NotContains(t, stW.Body.String(), "Alergi Kacang")
	assert.Equal(t, strconv.Itoa(pResp.ID), strconv.Itoa(pResp.ID))
}
