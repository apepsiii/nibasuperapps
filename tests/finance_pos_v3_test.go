package tests

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/handler"
	"nibasuperapps/internal/repository"
)

func TestFinancePOS_PreviewGenerate12Months_SequentialSPP_VoidPIN_ShiftClose_ThermalReceipt(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()
	e.Renderer = &testTemplateRenderer{
		templates: template.Must(template.ParseFS(os.DirFS("."), "views/print/*.html")),
	}

	res, err := app.DB.Exec("INSERT INTO majors (name) VALUES ('TKJ')")
	require.NoError(t, err)
	majorID, _ := res.LastInsertId()
	res, err = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('X TKJ 1', ?)", majorID)
	require.NoError(t, err)
	classID, _ := res.LastInsertId()

	res, err = app.DB.Exec("INSERT INTO students (rfid_uid, nis, nisn, name, class_id, status) VALUES ('RFID-9001', '9001', '0099887701', 'Budi Santoso', ?, 'active')", classID)
	require.NoError(t, err)
	studBudi, _ := res.LastInsertId()
	res, err = app.DB.Exec("INSERT INTO students (rfid_uid, nis, nisn, name, class_id, status) VALUES ('RFID-9002', '9002', '0099887702', 'Citra Dewi', ?, 'active')", classID)
	require.NoError(t, err)
	studCitra, _ := res.LastInsertId()
	res, err = app.DB.Exec("INSERT INTO students (rfid_uid, nis, nisn, name, class_id, status) VALUES ('RFID-9003', '9003', '0099887703', 'Deni Pindah', ?, 'active')", classID)
	require.NoError(t, err)
	studDeni, _ := res.LastInsertId()

	// 1. Create Master Monthly FeeType (SPP)
	req := httptest.NewRequest(http.MethodPost, "/admin/finance/fee-types", strings.NewReader(`{"name":"SPP Bulanan","default_amount":300000,"is_monthly":true,"billing_cycle":"monthly","allow_partial":false}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	require.NoError(t, handler.AdminCreateFeeType(app.DB)(e.NewContext(req, rec)))
	require.Equal(t, http.StatusCreated, rec.Code)
	var ftResp struct{ ID int `json:"id"` }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ftResp))

	// 2. Preview Generate 12 Months (Juli-Juni) for grade X
	previewPayload := fmt.Sprintf(`{"academic_year":"2026/2027","grade_level":"X","fee_type_id":%d,"all_12_months":true,"due_day":10}`, ftResp.ID)
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/preview", strings.NewReader(previewPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminPreviewGenerateInvoices(app.DB)(e.NewContext(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)

	var prevResp struct {
		Periods  []struct{ Period string `json:"period"` } `json:"periods"`
		Students []struct {
			StudentID       int   `json:"student_id"`
			NetAmount       int64 `json:"net_amount"`
			NewPeriodsCount int   `json:"new_periods_count"`
		} `json:"students"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &prevResp))
	assert.Len(t, prevResp.Periods, 12)
	assert.Equal(t, "2026-07", prevResp.Periods[0].Period)
	assert.Equal(t, "2027-06", prevResp.Periods[11].Period)
	assert.Len(t, prevResp.Students, 3)

	// 3. Execute Generate with Exception Overrides: Citra discounted to 150,000 (Saudara Kandung), Deni excluded!
	genPayload := fmt.Sprintf(`{
		"academic_year":"2026/2027",
		"grade_level":"X",
		"fee_type_id":%d,
		"all_12_months":true,
		"due_day":10,
		"student_overrides":[
			{"student_id":%d,"include":true,"net_amount":300000,"reason":""},
			{"student_id":%d,"include":true,"net_amount":150000,"reason":"Potongan Saudara Kandung"},
			{"student_id":%d,"include":false}
		]
	}`, ftResp.ID, studBudi, studCitra, studDeni)
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/generate", strings.NewReader(genPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminGenerateClassInvoices(app.DB)(e.NewContext(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)
	var genResp struct{ Created int `json:"created"` }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &genResp))
	assert.Equal(t, 24, genResp.Created) // 2 included students * 12 months

	var deniInvCount int
	_ = app.DB.QueryRow(`SELECT COUNT(*) FROM student_invoices WHERE student_id = ?`, studDeni).Scan(&deniInvCount)
	assert.Equal(t, 0, deniInvCount)

	var citraNet int64
	var citraReason string
	require.NoError(t, app.DB.QueryRow(`SELECT amount, discount_reason FROM student_invoices WHERE student_id = ? AND period = '2026-07'`, studCitra).Scan(&citraNet, &citraReason))
	assert.Equal(t, int64(150000), citraNet)
	assert.Equal(t, "Potongan Saudara Kandung", citraReason)

	// 4. Search student via RFID/Barcode and NISN, then load POS student summary
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/students?q=RFID-9001", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminSearchFinanceStudents(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Budi Santoso")

	req = httptest.NewRequest(http.MethodGet, "/admin/finance/students?q=0099887702", nil)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminSearchFinanceStudents(app.DB)(e.NewContext(req, rec)))
	assert.Contains(t, rec.Body.String(), "Citra Dewi")

	req = httptest.NewRequest(http.MethodGet, "/admin/finance/cashier/student/"+strconv.FormatInt(studBudi, 10), nil)
	rec = httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("student_id")
	c.SetParamValues(strconv.FormatInt(studBudi, 10))
	require.NoError(t, handler.AdminGetCashierStudentSummary(app.DB)(c))
	require.Equal(t, http.StatusOK, rec.Code)

	var posSum struct {
		Student struct {
			TotalUnpaid int64 `json:"total_unpaid"`
		} `json:"student"`
		Invoices []struct {
			ID        int    `json:"id"`
			Period    string `json:"period"`
			IsMonthly bool   `json:"is_monthly"`
			Amount    int64  `json:"amount"`
		} `json:"invoices"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &posSum))
	assert.Equal(t, int64(3600000), posSum.Student.TotalUnpaid)
	require.Len(t, posSum.Invoices, 12)
	assert.True(t, posSum.Invoices[0].IsMonthly)

	invJul := posSum.Invoices[0].ID
	invAgu := posSum.Invoices[1].ID
	invSep := posSum.Invoices[2].ID

	// 5. Checkout WITHOUT open shift MUST be rejected (409 Conflict)
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(fmt.Sprintf(`{"student_id":%d,"method":"cash","items":[{"invoice_id":%d,"amount":300000}]}`, studBudi, invJul)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Open Cashier Shift with 200,000 float
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/cashier/shift/open", strings.NewReader(`{"opening_cash":200000,"notes":"Loket 1"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminOpenCashierShift(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusCreated, rec.Code)

	// 6. Business Rule: Sequential SPP Payment Lock (attempting 2026-09 before 2026-07 fails 400)
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(fmt.Sprintf(`{"student_id":%d,"method":"cash","items":[{"invoice_id":%d,"amount":300000}]}`, studBudi, invSep)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "melompati tunggakan lama")

	// Paying 2026-07 + 2026-08 consecutively with 1,000,000 cash -> 400,000 change!
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(fmt.Sprintf(`{"student_id":%d,"method":"cash","cash_received":1000000,"note":"Titip wali kelas","items":[{"invoice_id":%d,"amount":300000},{"invoice_id":%d,"amount":300000}]}`, studBudi, invJul, invAgu)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)
	var coRes1 struct {
		TransactionID int    `json:"transaction_id"`
		ReceiptNo     string `json:"receipt_no"`
		ChangeAmount  int64  `json:"change_amount"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &coRes1))
	assert.Equal(t, int64(400000), coRes1.ChangeAmount)

	// Now paying 2026-09 via QRIS succeeds
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(fmt.Sprintf(`{"student_id":%d,"method":"qris","items":[{"invoice_id":%d,"amount":300000}]}`, studBudi, invSep)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)
	var coRes2 struct {
		TransactionID int    `json:"transaction_id"`
		ReceiptNo     string `json:"receipt_no"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &coRes2))

	// 7. Thermal 58mm, 80mm, & A5 receipts render properly
	for _, fmtName := range []string{"58mm", "80mm", "a5"} {
		req = httptest.NewRequest(http.MethodGet, "/admin/finance/receipt/"+coRes1.ReceiptNo+"?format="+fmtName, nil)
		rec = httptest.NewRecorder()
		c = e.NewContext(req, rec)
		c.SetParamNames("receipt_no")
		c.SetParamValues(coRes1.ReceiptNo)
		require.NoError(t, handler.PrintPaymentReceipt(app.DB, false)(c))
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), coRes1.ReceiptNo)
		assert.Contains(t, rec.Body.String(), "400.000")
	}

	// 8. Configure Void PIN & Void coRes2 (QRIS 300k), leaving only 600k cash in shift
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/void-pin", strings.NewReader(`{"pin":"998877","confirm_pin":"998877"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminSetVoidPin(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/admin/finance/transactions/"+strconv.Itoa(coRes2.TransactionID)+"/void", strings.NewReader(`{"reason":"Salah channel","pin":"998877"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(coRes2.TransactionID))
	require.NoError(t, handler.AdminVoidTransaction(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 9. Close Shift (expected_cash = 200,000 opening + 600,000 cash_in = 800,000; actual = 800,000 -> variance = 0)
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/cashier/shift/close", strings.NewReader(`{"actual_cash":800000,"notes":"Sesuai laci"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminCloseCashierShift(app.DB)(e.NewContext(req, rec)))
	require.Equal(t, http.StatusOK, rec.Code)
	var closeResp struct {
		Shift struct {
			ID           int    `json:"id"`
			ExpectedCash int64  `json:"expected_cash"`
			ActualCash   int64  `json:"actual_cash"`
			CashVariance int64  `json:"cash_variance"`
			Status       string `json:"status"`
			VoidCount    int    `json:"void_count"`
		} `json:"shift"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &closeResp))
	assert.Equal(t, int64(800000), closeResp.Shift.ExpectedCash)
	assert.Equal(t, int64(800000), closeResp.Shift.ActualCash)
	assert.Equal(t, int64(0), closeResp.Shift.CashVariance)
	assert.Equal(t, "closed", closeResp.Shift.Status)
	assert.Equal(t, 1, closeResp.Shift.VoidCount)

	// Printable shift report renders
	req = httptest.NewRequest(http.MethodGet, "/admin/finance/cashier/shifts/"+strconv.Itoa(closeResp.Shift.ID)+"/print", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(closeResp.Shift.ID))
	require.NoError(t, handler.PrintCashierShiftReport(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Berita Acara")

	// Locked: Checkout after Closing Shift MUST be blocked (409) until new shift opens!
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/checkout", strings.NewReader(fmt.Sprintf(`{"student_id":%d,"method":"cash","items":[{"invoice_id":%d,"amount":300000}]}`, studBudi, invSep)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	require.NoError(t, handler.AdminCheckoutPayments(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusConflict, rec.Code)
}
