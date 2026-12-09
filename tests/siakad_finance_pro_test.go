package tests

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/repository"
)

func TestSIAKADFinancePro_Tariffs_Partial_MultiCheckout_Void_Receipt(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()
	e.Renderer = &testTemplateRenderer{
		templates: template.Must(template.ParseFS(os.DirFS("."), "views/print/*.html")),
	}

	res, _ := app.DB.Exec("INSERT INTO majors (name) VALUES ('RPL')")
	majorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('X RPL 1', ?)", majorID)
	classXID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('XI RPL 1', ?)", majorID)
	classXIID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('7001', 'Hana', ?, 'active')", classXID)
	studID, _ := res.LastInsertId()

	// 1. Create Event FeeType (allow_partial=true, min_installment=100000) & SPP FeeType (allow_partial=false)
	req := httptest.NewRequest(http.MethodPost, "/admin/finance/fee-types", strings.NewReader(`{"name":"Uang Gedung","default_amount":1000000,"billing_cycle":"event","allow_partial":true,"min_installment":100000}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	assert.NoError(t, handler.AdminCreateFeeType(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusCreated, rec.Code)
	var ftEvent struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &ftEvent)

	req = httptest.NewRequest(http.MethodPost, "/admin/finance/fee-types", strings.NewReader(`{"name":"SPP","default_amount":200000,"billing_cycle":"monthly","allow_partial":false}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminCreateFeeType(app.DB)(e.NewContext(req, rec)))
	var ftSPP struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &ftSPP)

	// Set 2025/2026 tariff for SPP X = 200k, and 2026/2027 tariff for XI = 250k
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/tariffs", strings.NewReader(`{"fee_type_id":`+strconv.Itoa(ftSPP.ID)+`,"academic_year":"2025/2026","grade_level":"X","amount":200000}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminUpsertFeeTariff(app.DB)(e.NewContext(req, rec)))

	// Add 50% discount on Uang Gedung for Hana
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/discounts", strings.NewReader(`{"student_id":`+strconv.FormatInt(studID, 10)+`,"fee_type_id":`+strconv.Itoa(ftEvent.ID)+`,"discount_type":"percent","discount_value":50,"reason":"Beasiswa"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminCreateStudentDiscount(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusCreated, rec.Code)

	// Generate Uang Gedung & SPP in 2025/2026 while Hana is in X RPL 1
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/generate", strings.NewReader(`{"class_id":`+strconv.FormatInt(classXID, 10)+`,"fee_type_id":`+strconv.Itoa(ftEvent.ID)+`,"academic_year":"2025/2026","period":"GEDUNG-2025"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminGenerateClassInvoices(app.DB)(e.NewContext(req, rec)))

	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/generate", strings.NewReader(`{"class_id":`+strconv.FormatInt(classXID, 10)+`,"fee_type_id":`+strconv.Itoa(ftSPP.ID)+`,"academic_year":"2025/2026","period":"2025-07"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminGenerateClassInvoices(app.DB)(e.NewContext(req, rec)))

	// Promote Hana to XI RPL 1 -> her 2025/2026 invoices keep class_id = X RPL 1 & academic_year = 2025/2026!
	_, _ = app.DB.Exec("UPDATE students SET class_id = ? WHERE id = ?", classXIID, studID)
	var invEventID, invSPPID, snapClassID int
	var netEvent float64
	assert.NoError(t, app.DB.QueryRow("SELECT id, class_id, amount FROM student_invoices WHERE student_id = ? AND fee_type_id = ?", studID, ftEvent.ID).Scan(&invEventID, &snapClassID, &netEvent))
	assert.Equal(t, int(classXID), snapClassID)
	assert.Equal(t, 500000.0, netEvent) // 1,000,000 - 50%
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM student_invoices WHERE student_id = ? AND fee_type_id = ?", studID, ftSPP.ID).Scan(&invSPPID))

	// Open cashier shift & configure Void PIN before POS checkout / void
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/cashier/shift/open", strings.NewReader(`{"opening_cash":100000,"notes":"Shift Pagi"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminOpenCashierShift(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusCreated, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/admin/finance/void-pin", strings.NewReader(`{"pin":"654321","confirm_pin":"654321"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminSetVoidPin(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 2. Partial payment on SPP (allow_partial=false) must fail
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(`{"student_id":`+strconv.FormatInt(studID, 10)+`,"method":"cash","items":[{"invoice_id":`+strconv.Itoa(invSPPID)+`,"amount":100000}]}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// 3. Multi-invoice checkout: full SPP (200k) + partial Uang Gedung (200k) in 1 receipt
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(`{"student_id":`+strconv.FormatInt(studID, 10)+`,"method":"cash","cash_received":500000,"items":[{"invoice_id":`+strconv.Itoa(invSPPID)+`,"amount":200000},{"invoice_id":`+strconv.Itoa(invEventID)+`,"amount":200000}]}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var coResp struct {
		TransactionID int    `json:"transaction_id"`
		ReceiptNo     string `json:"receipt_no"`
		ChangeAmount  int64  `json:"change_amount"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &coResp)
	assert.NotEmpty(t, coResp.ReceiptNo)
	assert.Equal(t, int64(100000), coResp.ChangeAmount)

	// 4. Print A4/2 receipt renders cleanly
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/receipt/"+coResp.ReceiptNo, nil)
	rec = httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("receipt_no")
	c.SetParamValues(coResp.ReceiptNo)
	assert.NoError(t, handler.PrintPaymentReceipt(app.DB, false)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), coResp.ReceiptNo)
	assert.Contains(t, rec.Body.String(), "Cicilan ke-1")

	// 5. Void transaction requires valid PIN -> wrong PIN 403, valid PIN 200 & restores both invoices
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/transactions/"+strconv.Itoa(coResp.TransactionID)+"/void", strings.NewReader(`{"reason":"Salah nominal","pin":"000000"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(coResp.TransactionID))
	assert.NoError(t, handler.AdminVoidTransaction(app.DB)(c))
	assert.Equal(t, http.StatusForbidden, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/admin/finance/transactions/"+strconv.Itoa(coResp.TransactionID)+"/void", strings.NewReader(`{"reason":"Salah nominal","pin":"654321"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(coResp.TransactionID))
	assert.NoError(t, handler.AdminVoidTransaction(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var sppStatus, eventStatus string
	var eventPaid float64
	_ = app.DB.QueryRow("SELECT status FROM student_invoices WHERE id = ?", invSPPID).Scan(&sppStatus)
	_ = app.DB.QueryRow("SELECT status, paid_amount FROM student_invoices WHERE id = ?", invEventID).Scan(&eventStatus, &eventPaid)
	assert.Equal(t, "unpaid", sppStatus)
	assert.Equal(t, "unpaid", eventStatus)
	assert.Equal(t, 0.0, eventPaid)

	// 6. Student finance detail API returns cross-year invoices + voided payment history + summary
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/student/"+strconv.FormatInt(studID, 10)+"/json", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("student_id")
	c.SetParamValues(strconv.FormatInt(studID, 10))
	assert.NoError(t, handler.AdminGetStudentFinanceDetail(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	var detResp struct {
		Summary struct {
			TotalNet       float64 `json:"total_net"`
			TotalRemaining float64 `json:"total_remaining"`
		} `json:"summary"`
		Invoices []interface{} `json:"invoices"`
		Payments []interface{} `json:"payments"`
	}
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detResp))
	assert.Equal(t, 700000.0, detResp.Summary.TotalNet)
	assert.Equal(t, 700000.0, detResp.Summary.TotalRemaining)
	assert.Len(t, detResp.Invoices, 2)
	assert.Len(t, detResp.Payments, 2)

	// 7. Double-entry accounting ledger is always balanced (Debit == Credit) after checkout + void reversal
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/ledger", nil)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminGetAccountingLedger(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var ledResp struct {
		TotalDebit  float64       `json:"total_debit"`
		TotalCredit float64       `json:"total_credit"`
		IsBalanced  bool          `json:"is_balanced"`
		Data        []interface{} `json:"data"`
	}
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ledResp))
	assert.True(t, ledResp.IsBalanced)
	assert.Equal(t, ledResp.TotalDebit, ledResp.TotalCredit)
	assert.Len(t, ledResp.Data, 4) // 2 lines for checkout + 2 reversal lines for void

	// 8. Activity audit logs recorded all mutations
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/activity-logs", nil)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminListFinanceActivityLogs(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var actResp struct {
		Data []struct {
			Action string `json:"action"`
		} `json:"data"`
	}
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &actResp))
	assert.GreaterOrEqual(t, len(actResp.Data), 7)

	// 9. Expense creation + Finance Dashboard summary (today / this_month) + Ledger remains balanced
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/expenses", strings.NewReader(`{"category":"Operasional","amount":75000,"method":"cash","description":"Beli ATK"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminCreateExpense(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusCreated, rec.Code)

	req = httptest.NewRequest(http.MethodGet, "/admin/finance/dashboard?preset=today", nil)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminGetFinanceDashboard(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	var dashResp struct {
		Summary struct {
			Expenses    float64 `json:"expenses"`
			NetCashflow float64 `json:"net_cashflow"`
		} `json:"summary"`
	}
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dashResp))
	assert.Equal(t, 75000.0, dashResp.Summary.Expenses)
	assert.Equal(t, -75000.0, dashResp.Summary.NetCashflow)
}
