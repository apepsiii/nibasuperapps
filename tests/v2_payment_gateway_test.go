package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/modules/finance"
	"nibasuperapps/internal/repository"
)

func TestV2PaymentGateway_Checkout_WebhookHMAC_Idempotency_Journal_And_PPDB(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	repository.SeedSIAKADDefaults(app.DB)

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "PgV2#2026!"
	createRoleUserViaAPI(t, e, adminCK, "pg_bk_denied", "Guru BK Non-Finance", pass, []string{"bk"}, true)
	bkCK, bkCode, _ := loginTestUser(t, e, "pg_bk_denied", pass)
	require.Equal(t, http.StatusSeeOther, bkCode)

	// 1. RBAC Isolation: BK cannot access finance gateway endpoints
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin/finance/gateway/orders"},
		{http.MethodPost, "/admin/finance/gateway/orders"},
		{http.MethodPost, "/admin/finance/gateway/orders/PG-DUMMY/simulate-pay"},
	} {
		rec := doAuthRequest(t, e, tc.method, tc.path, bkCK, map[string]any{}, true)
		assert.Equal(t, http.StatusForbidden, rec.Code, "BK role must be forbidden on %s %s", tc.method, tc.path)
	}

	// 2. Seed student A & B, fee types, and unpaid BIGINT invoices
	pinHash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.MinCost)
	require.NoError(t, err)

	resMaj, err := app.DB.Exec(`INSERT INTO majors (code, name) VALUES ('RPL', 'Rekayasa Perangkat Lunak')`)
	require.NoError(t, err)
	majorID, _ := resMaj.LastInsertId()

	resCls, err := app.DB.Exec(`INSERT INTO classes (name, major_id, grade_level) VALUES ('X RPL 1', ?, 'X')`, majorID)
	require.NoError(t, err)
	classID, _ := resCls.LastInsertId()

	resSA, err := app.DB.Exec(`INSERT INTO students (nis, name, parent_phone, class_id, major_id, password, status) VALUES ('26101', 'Siswa Gateway A', '081122334455', ?, ?, ?, 'active')`,
		classID, majorID, string(pinHash))
	require.NoError(t, err)
	studentAID, _ := resSA.LastInsertId()

	resSB, err := app.DB.Exec(`INSERT INTO students (nis, name, parent_phone, class_id, major_id, password, status) VALUES ('26102', 'Siswa Gateway B', '081122334466', ?, ?, ?, 'active')`,
		classID, majorID, string(pinHash))
	require.NoError(t, err)
	studentBID, _ := resSB.LastInsertId()

	resFT, err := app.DB.Exec(`INSERT INTO fee_types (name, default_amount, is_monthly, billing_cycle) VALUES ('SPP Bulanan', 350000, 1, 'monthly')`)
	require.NoError(t, err)
	ftID, _ := resFT.LastInsertId()

	resInv1, err := app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, academic_year, period, amount, paid_amount, status) VALUES ('INV-PG-1', ?, ?, '2026/2027', 'Juli 2026', 350000, 0, 'unpaid')`, studentAID, ftID)
	require.NoError(t, err)
	inv1ID, _ := resInv1.LastInsertId()

	resInv2, err := app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, academic_year, period, amount, paid_amount, status) VALUES ('INV-PG-2', ?, ?, '2026/2027', 'Agustus 2026', 350000, 0, 'unpaid')`, studentAID, ftID)
	require.NoError(t, err)
	inv2ID, _ := resInv2.LastInsertId()

	// 3. Student A logs in & creates multi-invoice VA BRI order; Student B is blocked from paying Student A's invoice
	ckA := loginStudentCookie(t, e, "26101", "123456")
	ckB := loginStudentCookie(t, e, "26102", "123456")

	badOrder := doAuthRequest(t, e, http.MethodPost, "/api/student/finance/gateway/orders", ckB, map[string]any{
		"provider": "local_sandbox",
		"channel":  "qris",
		"items": []map[string]any{
			{"invoice_id": inv1ID, "amount": 350000},
		},
	}, true)
	assert.Equal(t, http.StatusForbidden, badOrder.Code, "Student B must not create PG order for Student A's invoice")

	createOrderRec := doAuthRequest(t, e, http.MethodPost, "/api/student/finance/gateway/orders", ckA, map[string]any{
		"provider": "midtrans",
		"channel":  "va_bri",
		"items": []map[string]any{
			{"invoice_id": inv1ID, "amount": 350000},
			{"invoice_id": inv2ID, "amount": 350000},
		},
	}, true)
	require.Equal(t, http.StatusCreated, createOrderRec.Code, createOrderRec.Body.String())

	var orderResp struct {
		Data finance.GatewayOrder `json:"data"`
	}
	require.NoError(t, json.Unmarshal(createOrderRec.Body.Bytes(), &orderResp))
	assert.Equal(t, int64(700000), orderResp.Data.GrossAmount)
	assert.Equal(t, int64(4000), orderResp.Data.AdminFee)
	assert.Equal(t, int64(704000), orderResp.Data.TotalAmount)
	assert.Equal(t, "pending", orderResp.Data.Status)
	assert.NotEmpty(t, orderResp.Data.VANumber)
	require.Len(t, orderResp.Data.Items, 2)
	_ = studentBID

	// 4. Fail-Closed Webhook: no secret yet -> 401; with secret but invalid signature -> 401
	webhookBody, _ := json.Marshal(map[string]any{
		"order_ref":   orderResp.Data.OrderRef,
		"status":      "paid",
		"paid_amount": orderResp.Data.TotalAmount,
	})
	whFailNoSec := httptest.NewRequest(http.MethodPost, "/api/webhook/payment/midtrans", bytes.NewReader(webhookBody))
	whFailNoSec.Header.Set("Content-Type", "application/json")
	whFailNoSec.Header.Set("X-Webhook-Signature", "deadbeef")
	whRec1 := httptest.NewRecorder()
	e.ServeHTTP(whRec1, whFailNoSec)
	assert.Equal(t, http.StatusUnauthorized, whRec1.Code)

	secret := "pg_super_secret_hmac_2026"
	_, err = app.DB.Exec(`INSERT OR REPLACE INTO attendance_settings (setting_key, setting_value) VALUES ('payment_gateway_webhook_secret', ?)`, secret)
	require.NoError(t, err)

	whFailSig := httptest.NewRequest(http.MethodPost, "/api/webhook/payment/midtrans", bytes.NewReader(webhookBody))
	whFailSig.Header.Set("Content-Type", "application/json")
	whFailSig.Header.Set("X-Webhook-Signature", "invalidsig")
	whRec2 := httptest.NewRecorder()
	e.ServeHTTP(whRec2, whFailSig)
	assert.Equal(t, http.StatusUnauthorized, whRec2.Code)

	// Valid HMAC signature settles the order atomically
	validSig := finance.ComputeWebhookHMAC(secret, orderResp.Data.OrderRef, "paid", orderResp.Data.TotalAmount)
	whOK := httptest.NewRequest(http.MethodPost, "/api/webhook/payment/midtrans", bytes.NewReader(webhookBody))
	whOK.Header.Set("Content-Type", "application/json")
	whOK.Header.Set("X-Webhook-Signature", validSig)
	whRecOK := httptest.NewRecorder()
	e.ServeHTTP(whRecOK, whOK)
	require.Equal(t, http.StatusOK, whRecOK.Code, whRecOK.Body.String())

	var settleResp struct {
		Data finance.WebhookSettlementResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(whRecOK.Body.Bytes(), &settleResp))
	assert.Equal(t, "paid", settleResp.Data.Status)
	assert.False(t, settleResp.Data.AlreadyPaid)
	assert.Greater(t, settleResp.Data.TransactionID, int64(0))
	assert.NotEmpty(t, settleResp.Data.ReceiptNo)

	// 5. Idempotency: replaying exact webhook must NOT double-credit or double-post journal
	whReplay := httptest.NewRequest(http.MethodPost, "/api/webhook/payment/midtrans", bytes.NewReader(webhookBody))
	whReplay.Header.Set("Content-Type", "application/json")
	whReplay.Header.Set("X-Webhook-Signature", validSig)
	whRecReplay := httptest.NewRecorder()
	e.ServeHTTP(whRecReplay, whReplay)
	require.Equal(t, http.StatusOK, whRecReplay.Code)
	var replayResp struct {
		Data finance.WebhookSettlementResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(whRecReplay.Body.Bytes(), &replayResp))
	assert.True(t, replayResp.Data.AlreadyPaid)

	var paidInvCnt, txCnt, debitSum, creditSum, auditCnt int64
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM student_invoices WHERE id IN (?, ?) AND status = 'paid' AND paid_amount = 350000`, inv1ID, inv2ID).Scan(&paidInvCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM payment_transactions WHERE student_id = ?`, studentAID).Scan(&txCnt))
	require.NoError(t, app.DB.QueryRow(`SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0) FROM finance_journal_entries WHERE tx_ref = ?`, settleResp.Data.ReceiptNo).Scan(&debitSum, &creditSum))
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM unified_audit_logs WHERE action = 'PG_SETTLED'`).Scan(&auditCnt))

	assert.Equal(t, int64(2), paidInvCnt)
	assert.Equal(t, int64(1), txCnt, "replayed webhook must not duplicate payment_transactions")
	assert.Equal(t, int64(700000), debitSum)
	assert.Equal(t, int64(700000), creditSum)
	assert.Equal(t, int64(1), auditCnt)

	// 6. PPDB Applicant (student_id = NULL) Anti-IDOR Checkout + Sandbox Simulate Pay -> stage transitions accepted -> paid_rereg
	resPer, err := app.DB.Exec(`INSERT INTO ppdb_periods (academic_year, title, is_active) VALUES ('2026/2027', 'PPDB Test PG', 1)`)
	require.NoError(t, err)
	perID, _ := resPer.LastInsertId()

	resApp, err := app.DB.Exec(`INSERT INTO ppdb_applicants (period_id, reg_number, name, phone, guardian_phone, major_id, status, stage) VALUES (?, 'PPDB-2026-PG01', 'Calon Online', '085200001111', '081300002222', ?, 'accepted', 'accepted')`, perID, majorID)
	require.NoError(t, err)
	appID, _ := resApp.LastInsertId()

	_, err = app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, ppdb_applicant_id, fee_type_id, academic_year, period, amount, paid_amount, status) VALUES ('INV-PPDB-PG', NULL, ?, ?, '2026/2027', 'PPDB-REREG-G1', 1500000, 0, 'unpaid')`, appID, ftID)
	require.NoError(t, err)

	// Wrong phone rejected with 403
	ppdbWrong := doPublicJSONPost(t, e, "/api/ppdb/gateway/orders", map[string]any{
		"reg_number": "PPDB-2026-PG01",
		"phone":      "089999999999",
		"channel":    "qris",
	})
	assert.Equal(t, http.StatusForbidden, ppdbWrong.Code)

	// Valid PPDB checkout
	ppdbOK := doPublicJSONPost(t, e, "/api/ppdb/gateway/orders", map[string]any{
		"reg_number": "PPDB-2026-PG01",
		"phone":      "081300002222",
		"provider":   "local_sandbox",
		"channel":    "qris",
	})
	require.Equal(t, http.StatusCreated, ppdbOK.Code, ppdbOK.Body.String())
	var ppdbOrd struct {
		Data finance.GatewayOrder `json:"data"`
	}
	require.NoError(t, json.Unmarshal(ppdbOK.Body.Bytes(), &ppdbOrd))
	assert.Equal(t, "ppdb_applicant", ppdbOrd.Data.PayerType)
	assert.Equal(t, int64(1500000), ppdbOrd.Data.GrossAmount)
	assert.Equal(t, int64(0), ppdbOrd.Data.AdminFee)

	// Admin sandbox simulate-pay reconciles invoice & advances stage accepted -> paid_rereg
	simRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/finance/gateway/orders/%s/simulate-pay", ppdbOrd.Data.OrderRef), adminCK, nil, true)
	require.Equal(t, http.StatusOK, simRec.Code, simRec.Body.String())

	var ppdbStage string
	require.NoError(t, app.DB.QueryRow(`SELECT stage FROM ppdb_applicants WHERE id = ?`, appID).Scan(&ppdbStage))
	assert.Equal(t, "paid_rereg", ppdbStage)
}
